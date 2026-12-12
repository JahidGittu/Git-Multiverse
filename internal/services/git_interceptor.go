package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/pkg/detection"
	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrNoAccountsConfigured is returned when no accounts exist for detection.
var ErrNoAccountsConfigured = errors.New("no accounts configured")

// GitInterceptor wraps git commands to automatically detect and configure accounts
type GitInterceptor struct {
	db  *gorm.DB
	cfg *config.Config
}

// NewGitInterceptor creates a new GitInterceptor instance
func NewGitInterceptor(db *gorm.DB, cfg *config.Config) *GitInterceptor {
	return &GitInterceptor{
		db:  db,
		cfg: cfg,
	}
}

// NeedsDBForCommand reports whether args dispatch to clone, init, commit, or push after global Git options.
func NeedsDBForCommand(args []string) bool {
	sub, _ := parseLeadingGlobalGitFlags(args)
	return sub == "clone" || sub == "init" || sub == "commit" || sub == "push"
}

var globalGitValueFlags = map[string]bool{
	"-C": true, "-c": true, "--git-dir": true, "--work-tree": true,
	"--namespace": true, "--super-prefix": true, "--config-env": true,
	"--exec-path": true, "--list-cmds": true,
}

func parseLeadingGlobalGitFlags(args []string) (subcmd string, rest []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--help" || arg == "-h" || arg == "--version" || arg == "-v" {
			return "", nil
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && globalGitValueFlags[arg] && i+1 < len(args) {
				i++
			}
			continue
		}
		return arg, args[i+1:]
	}
	return "", nil
}

// InterceptCommand intercepts git commands and handles clone/init operations safely.
func (gi *GitInterceptor) InterceptCommand(args []string) error {
	if len(args) == 0 {
		return gi.passthroughCommand(nil)
	}

	subcmd, rest := parseLeadingGlobalGitFlags(args)
	switch subcmd {
	case "clone":
		for _, a := range rest {
			if a == "--help" || a == "-h" {
				return gi.passthroughCommand(args)
			}
		}
		return gi.handleCloneCommand(rest)
	case "init":
		for _, a := range rest {
			if a == "--help" || a == "-h" {
				return gi.passthroughCommand(args)
			}
		}
		return gi.handleInitCommand(args, rest)
	case "commit":
		for _, a := range rest {
			if a == "--help" || a == "-h" {
				return gi.passthroughCommand(args)
			}
		}
		return gi.handleCommitCommand(args, rest)
	case "push":
		for _, a := range rest {
			if a == "--help" || a == "-h" {
				return gi.passthroughCommand(args)
			}
		}
		return gi.handlePushCommand(args, rest)
	default:
		return gi.passthroughCommand(args)
	}
}

// ParseCloneArgs splits git clone arguments into the repository URL, optional target directory,
// and remaining flags without swallowing URLs behind boolean flags like --recurse-submodules or --bare.
func ParseCloneArgs(args []string) (repoURL string, targetPath string, otherArgs []string) {
	valueFlags := map[string]bool{
		"-b": true, "--branch": true,
		"-o": true, "--origin": true,
		"-u": true, "--upload-pack": true,
		"--template": true,
		"-c":         true, "--config": true,
		"--config-env": true,
		"--bundle-uri": true,
		"-j": true, "--jobs": true,
		"--depth":            true,
		"--shallow-since":    true,
		"--shallow-exclude":  true,
		"--separate-git-dir": true,
		"--reference":        true, "--reference-if-able": true,
		"--filter":        true,
		"--server-option": true,
	}

	endOfFlags := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !endOfFlags && arg == "--" {
			endOfFlags = true
			continue
		}
		if !endOfFlags && strings.HasPrefix(arg, "-") {
			otherArgs = append(otherArgs, arg)
			if strings.Contains(arg, "=") {
				continue
			}
			if valueFlags[arg] && i+1 < len(args) {
				otherArgs = append(otherArgs, args[i+1])
				i++
			}
			continue
		}
		if repoURL == "" {
			repoURL = arg
		} else if targetPath == "" {
			targetPath = arg
		} else {
			otherArgs = append(otherArgs, arg)
		}
	}
	return repoURL, targetPath, otherArgs
}

func sanitizeCloneFlags(otherArgs []string) ([]string, error) {
	blockedFlags := map[string]bool{
		"-u": true, "--upload-pack": true, "--template": true, "--config-env": true,
	}
	var clean []string
	for i := 0; i < len(otherArgs); i++ {
		a := otherArgs[i]
		low := strings.ToLower(a)
		if low == "-c" || low == "--config" {
			if i+1 >= len(otherArgs) {
				return nil, fmt.Errorf("missing config value after %s", a)
			}
			kv := strings.ToLower(otherArgs[i+1])
			if strings.HasPrefix(kv, "core.sshcommand=") ||
				strings.HasPrefix(kv, "core.fsmonitor=") ||
				strings.HasPrefix(kv, "credential.helper=") ||
				strings.HasPrefix(kv, "core.hookspath=") ||
				strings.HasPrefix(kv, "protocol.") {
				return nil, fmt.Errorf("disallowed git config override during managed clone: %s", otherArgs[i+1])
			}
			clean = append(clean, a, otherArgs[i+1])
			i++
			continue
		}
		if strings.HasPrefix(low, "--config=") || strings.HasPrefix(low, "-c=") {
			val := strings.SplitN(low, "=", 2)[1]
			if strings.HasPrefix(val, "core.sshcommand=") ||
				strings.HasPrefix(val, "core.fsmonitor=") ||
				strings.HasPrefix(val, "credential.helper=") ||
				strings.HasPrefix(val, "core.hookspath=") ||
				strings.HasPrefix(val, "protocol.") {
				return nil, fmt.Errorf("disallowed git config override during managed clone: %s", a)
			}
		}
		flagName := strings.SplitN(low, "=", 2)[0]
		if blockedFlags[flagName] {
			return nil, fmt.Errorf("flag %s is blocked during managed clone for security", flagName)
		}
		clean = append(clean, a)
	}
	return clean, nil
}

// handleInitCommand handles the git init command cleanly including -b main flag parsing and interactive account selection.
func (gi *GitInterceptor) handleInitCommand(fullArgs, initArgs []string) error {
	if err := gi.passthroughCommand(fullArgs); err != nil {
		return err
	}
	return gi.completeInitCommand(fullArgs, initArgs)
}

// handleCloneCommand handles the git clone command with automatic account detection
func (gi *GitInterceptor) handleCloneCommand(args []string) error {
	url, targetPath, otherArgs := ParseCloneArgs(args)

	if url == "" {
		return gi.passthroughCommand(append([]string{"clone"}, args...))
	}
	if gi.db == nil {
		return errors.New("GitMultiverse database unavailable for account detection")
	}

	account, pattern, confidence, err := gi.detectAccountInternal(url)
	if err != nil {
		return err
	}

	err = gi.executeGitCloneForAccount(url, targetPath, otherArgs, account)
	if err != nil {
		return err
	}

	repoPath, err := gi.getRepoPath(url, targetPath, otherArgs)
	if err != nil {
		return err
	}

	err = gi.configureGitRepo(repoPath, account)
	if err != nil {
		return err
	}

	err = gi.logCloneOperation(account, url, pattern, confidence, repoPath)
	if err != nil {
		return err
	}

	return nil
}

// DetectAccount detects which account should be used for a given URL (exported version)
func (gi *GitInterceptor) DetectAccount(url string) (*models.Account, *models.Pattern, float64, error) {
	return gi.detectAccountInternalForUser(uuid.Nil, url)
}

// DetectAccountForUser detects which account belongs to userID should be used for a given URL.
func (gi *GitInterceptor) DetectAccountForUser(userID uuid.UUID, url string) (*models.Account, *models.Pattern, float64, error) {
	return gi.detectAccountInternalForUser(userID, url)
}

// DetectAccountStrict detects an account only when an explicit pattern/domain/org rule matches
// with non-fallback confidence (never falling back to an unrelated global default account).
func (gi *GitInterceptor) DetectAccountStrict(url string) (*models.Account, *models.Pattern, float64, error) {
	parsed := pkgGit.ParseURL(url)
	if !parsed.IsValid {
		return nil, nil, 0, fmt.Errorf("invalid git URL: %s", url)
	}
	if gi.db == nil {
		return nil, nil, 0, errors.New("database unavailable")
	}

	var accounts []models.Account
	result := gi.db.Preload("Patterns").Where("is_active = ?", true).Find(&accounts)
	if result.Error != nil {
		return nil, nil, 0, result.Error
	}
	if len(accounts) == 0 {
		return nil, nil, 0, ErrNoAccountsConfigured
	}

	var allPatterns []models.Pattern
	for _, acc := range accounts {
		allPatterns = append(allPatterns, acc.Patterns...)
	}

	det := detection.NewDetector(allPatterns, accounts)
	res := det.Detect(url)
	if res.Account != nil && res.Pattern != nil {
		return res.Account, res.Pattern, res.Confidence, nil
	}
	return nil, nil, 0, nil
}

// detectAccountInternal uses unified pkg/git URL parsing and pkg/detection scoring.
func (gi *GitInterceptor) detectAccountInternal(url string) (*models.Account, *models.Pattern, float64, error) {
	return gi.detectAccountInternalForUser(uuid.Nil, url)
}

func (gi *GitInterceptor) detectAccountInternalForUser(userID uuid.UUID, url string) (*models.Account, *models.Pattern, float64, error) {
	parsed := pkgGit.ParseURL(url)
	if !parsed.IsValid {
		return nil, nil, 0, fmt.Errorf("invalid git URL: %s", url)
	}

	if gi.db == nil {
		return nil, nil, 0, errors.New("database unavailable")
	}
	var accounts []models.Account
	q := gi.db.Preload("Patterns").Where("is_active = ?", true)
	if userID != uuid.Nil {
		q = q.Where("user_id = ?", userID)
	}
	result := q.Find(&accounts)
	if result.Error != nil {
		return nil, nil, 0, result.Error
	}
	if len(accounts) == 0 {
		return nil, nil, 0, ErrNoAccountsConfigured
	}

	var allPatterns []models.Pattern
	for _, acc := range accounts {
		allPatterns = append(allPatterns, acc.Patterns...)
	}

	detector := detection.NewDetector(allPatterns, accounts)
	res := detector.Detect(url)
	if res.Account != nil {
		return res.Account, res.Pattern, res.Confidence, nil
	}

	// Fallback: first default or first active account
	for i := range accounts {
		if accounts[i].IsDefault {
			return &accounts[i], nil, 0.5, nil
		}
	}
	return &accounts[0], nil, 0.3, nil
}

func (gi *GitInterceptor) executeGitCloneForAccount(url, targetPath string, otherArgs []string, account *models.Account) error {
	parsed := pkgGit.ParseURL(url)
	if !parsed.IsValid {
		if parsed.Error != nil {
			return parsed.Error
		}
		return fmt.Errorf("invalid repository URL: %s", url)
	}
	cleanOtherArgs, err := sanitizeCloneFlags(otherArgs)
	if err != nil {
		return err
	}
	if strings.HasPrefix(strings.TrimSpace(targetPath), "-") {
		return fmt.Errorf("unsafe target clone path: %s", targetPath)
	}
	cmdArgs := []string{"clone"}
	if account != nil {
		safeName := safeProfileFilenameSlug(account.Name)
		if parsed.Protocol == "https" || strings.HasPrefix(strings.ToLower(url), "http") {
			cmdArgs = append(cmdArgs, "-c", "credential.helper=", "-c", "credential.helper=!gitm credential", "-c", "credential.useHttpPath=true")
			if safeName != "" {
				cmdArgs = append(cmdArgs, "-c", "credential.namespace=gitmultiverse:"+safeName)
			}
			if account.Username != "" {
				cmdArgs = append(cmdArgs, "-c", "credential.username="+account.Username)
			}
		} else if account.SSHKeyID != nil && gi.db != nil {
			var sshKey models.SSHKey
			if gi.db.First(&sshKey, "id = ?", account.SSHKeyID).Error == nil && ValidateSSHKeyName(sshKey.Name) == nil {
				if home, hErr := os.UserHomeDir(); hErr == nil {
					keyFile := filepath.Join(home, ".ssh", strings.TrimSpace(sshKey.Name))
					if _, statErr := os.Stat(keyFile); statErr == nil {
						sshCmd := fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes", POSIXSingleQuote(filepath.ToSlash(keyFile)))
						cmdArgs = append(cmdArgs, "-c", "core.sshCommand="+sshCmd)
					}
				}
			}
		}
	}
	cmdArgs = append(cmdArgs, cleanOtherArgs...)
	cmdArgs = append(cmdArgs, "--", parsed.Original)
	if targetPath != "" {
		cmdArgs = append(cmdArgs, targetPath)
	}

	cmd := exec.Command(resolveRealGitBinary(), cmdArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	return cmd.Run()
}

// getRepoPath determines the repository path from URL and target path.
func (gi *GitInterceptor) getRepoPath(url, targetPath string, otherArgs ...[]string) (string, error) {
	if targetPath != "" {
		return filepath.Abs(targetPath)
	}

	isBareOrMirror := false
	if len(otherArgs) > 0 {
		for _, a := range otherArgs[0] {
			if a == "--bare" || a == "--mirror" {
				isBareOrMirror = true
				break
			}
		}
	}

	parsed := pkgGit.ParseURL(url)
	if parsed.IsValid && parsed.Repo != "" {
		name := parsed.Repo
		if isBareOrMirror && !strings.HasSuffix(name, ".git") {
			name += ".git"
		}
		return filepath.Abs(name)
	}
	trimmed := strings.TrimRight(url, "/")
	if !isBareOrMirror {
		trimmed = strings.TrimSuffix(trimmed, ".git")
	}
	repoName := filepath.Base(trimmed)
	return filepath.Abs(repoName)
}

// configureGitRepo configures local git config for the repository
func (gi *GitInterceptor) configureGitRepo(repoPath string, account *models.Account) error {
	authorName := account.AuthorName()
	commands := [][]string{
		{"config", "--local", "user.email", account.Email},
		{"config", "--local", "user.name", authorName},
		{"config", "--local", "gitmultiverse.account", account.Name},
	}
	if safeName := safeProfileFilenameSlug(account.Name); safeName != "" {
		commands = append(commands, []string{"config", "--local", "credential.namespace", "gitmultiverse:" + safeName})
	}
	if account.Username != "" {
		commands = append(commands, []string{"config", "--local", "credential.username", account.Username})
	}
	if account.GPGKeyID != "" {
		commands = append(commands,
			[]string{"config", "--local", "user.signingkey", account.GPGKeyID},
			[]string{"config", "--local", "commit.gpgsign", "true"},
		)
	}
	if account.SSHKeyID != nil && gi.db != nil {
		var sshKey models.SSHKey
		if gi.db.First(&sshKey, "id = ?", account.SSHKeyID).Error == nil {
			if ValidateSSHKeyName(sshKey.Name) == nil {
				if home, hErr := os.UserHomeDir(); hErr == nil {
					keyFile := filepath.Join(home, ".ssh", strings.TrimSpace(sshKey.Name))
					if _, statErr := os.Stat(keyFile); statErr == nil {
						sshCmd := fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes", POSIXSingleQuote(filepath.ToSlash(keyFile)))
						commands = append(commands, []string{"config", "--local", "core.sshCommand", sshCmd})
					}
				}
			}
			if account.GPGKeyID == "" && sshKey.PublicKey != "" {
				commands = append(commands,
					[]string{"config", "--local", "gpg.format", "ssh"},
					[]string{"config", "--local", "user.signingkey", sshKey.PublicKey},
				)
			}
		}
	}

	gitBin := resolveRealGitBinary()
	for _, cmdArgs := range commands {
		cmd := HiddenCmd(gitBin, cmdArgs...)
		cmd.Dir = repoPath
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		err := cmd.Run()
		if err != nil {
			return fmt.Errorf("failed to configure git repo: %s - %v", stderr.String(), err)
		}
	}

	return nil
}

// logCloneOperation logs the clone operation to the history
func (gi *GitInterceptor) logCloneOperation(account *models.Account, url string, pattern *models.Pattern, confidence float64, repoPath string) error {
	parsed := pkgGit.ParseURL(url)

	strPtr := func(s string) *string { return &s }
	floatPtr := func(f float64) *float64 { return &f }

	userRepo := repository.NewUserRepository(gi.db)
	user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")

	cloneHistory := models.CloneHistory{
		ID:                uuid.New(),
		UserID:            user.ID,
		AccountID:         &account.ID,
		URL:               url,
		RepositoryName:    strPtr(parsed.Repo),
		Provider:          strPtr(parsed.Provider),
		DetectedPatternID: getPatternID(pattern),
		ConfidenceScore:   floatPtr(confidence),
		LocalPath:         strPtr(repoPath),
	}

	result := gi.db.Create(&cloneHistory)
	if result.Error != nil {
		return fmt.Errorf("failed to log clone operation: %w", result.Error)
	}

	// Update last used timestamp for account
	now := time.Now()
	result = gi.db.Model(&models.Account{}).Where("id = ?", account.ID).Update("last_used", &now)
	if result.Error != nil {
		return fmt.Errorf("failed to update account last used: %w", result.Error)
	}

	return nil
}

// getPatternID safely gets the pattern ID or returns nil
func getPatternID(pattern *models.Pattern) *uuid.UUID {
	if pattern != nil {
		return &pattern.ID
	}
	return nil
}

// PassthroughGitBinary passes commands directly to the real git binary, preventing self-recursion.
func PassthroughGitBinary(args []string) error {
	cmd := exec.Command(resolveRealGitBinary(), args...)
	cmd.Env = append(os.Environ(), "GITM_PASSTHROUGH=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	return cmd.Run()
}

// passthroughCommand passes the command to the real git binary, preventing self-recursion.
func (gi *GitInterceptor) passthroughCommand(args []string) error {
	return PassthroughGitBinary(args)
}

// resolveRealGitBinary finds the actual system git executable, skipping GitMultiverse shim directories.
func resolveRealGitBinary() string {
	selfExe, _ := os.Executable()
	selfDir := strings.ToLower(filepath.Dir(selfExe))
	gitName := "git"
	if runtime.GOOS == "windows" {
		gitName = "git.exe"
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		cleanDir := strings.ToLower(filepath.Clean(dir))
		if cleanDir == "" || cleanDir == selfDir || strings.Contains(cleanDir, "gitmultiverse") {
			continue
		}
		candidate := filepath.Join(dir, gitName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	if runtime.GOOS == "windows" {
		for _, p := range []string{
			`C:\Program Files\Git\cmd\git.exe`,
			`C:\Program Files (x86)\Git\cmd\git.exe`,
		} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return "git"
}

// CloneWithAccount clones a repository using a specific account instead of auto-detecting
func (gi *GitInterceptor) CloneWithAccount(url, targetPath string, otherArgs []string, account *models.Account) error {
	// Execute actual git clone with per-account credential/SSH overrides
	err := gi.executeGitCloneForAccount(url, targetPath, otherArgs, account)
	if err != nil {
		return err
	}

	// Determine repository path
	repoPath, err := gi.getRepoPath(url, targetPath)
	if err != nil {
		return err
	}

	// Configure local git config with the specified account
	err = gi.configureGitRepo(repoPath, account)
	if err != nil {
		return err
	}

	// Log the clone operation
	err = gi.logCloneOperation(account, url, nil, 1.0, repoPath)
	if err != nil {
		return err
	}

	return nil
}
