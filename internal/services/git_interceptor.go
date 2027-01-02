package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/pkg/detection"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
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
	// R5: Enforce GITM_AGENT_STRICT=1 blocking destructive agent commands before passthrough or dispatch.
	if IsAgentStrictMode() {
		if strictErr := CheckAgentStrictCommand(subcmd, rest); strictErr != nil {
			fmt.Fprintf(os.Stderr, "\n  [GitMultiverse Agent Guard] %v\n\n", strictErr)
			return strictErr
		}
	}

	switch subcmd {
	case "clone":
		for _, a := range rest {
			if a == "--help" || a == "-h" {
				return gi.passthroughCommand(args)
			}
		}
		return gi.handleCloneCommandWithFullArgs(args, rest)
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
		"--revision":         true,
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

// sanitizeCloneFlags enforces a strict allowlist of safe `git clone` flags,
// rejecting all `-c`/`--config` (including compact `-ckey=val`), `-u`/`--upload-pack`,
// `--template`, `--config-env`, and any unknown option.
func sanitizeCloneFlags(otherArgs []string) ([]string, error) {
	allowedNoValue := map[string]bool{
		"--single-branch": true, "--no-single-branch": true,
		"--recurse-submodules": true, "--recursive": true,
		"--shallow-submodules": true, "--no-shallow-submodules": true,
		"--remote-submodules": true, "--no-remote-submodules": true,
		"--also-filter-submodules": true, "--reject-shallow": true, "--no-reject-shallow": true,
		"--no-tags": true, "--mirror": true, "--bare": true,
		"--quiet": true, "-q": true, "--verbose": true, "-v": true,
		"--progress": true, "--no-checkout": true, "-n": true,
		"--sparse": true, "--no-sparse": true,
		"--dissociate": true, "--no-hardlinks": true,
		"--shared": true, "-s": true, "--local": true, "-l": true,
	}
	allowedWithValue := map[string]bool{
		"--depth": true, "--revision": true, "--branch": true, "-b": true,
		"--filter": true, "--origin": true, "-o": true,
		"--jobs": true, "-j": true, "--shallow-since": true,
		"--shallow-exclude": true, "--reference": true, "--reference-if-able": true,
	}
	var clean []string
	for i := 0; i < len(otherArgs); i++ {
		a := otherArgs[i]
		low := strings.ToLower(strings.TrimSpace(a))
		if low == "" {
			continue
		}
		// Explicitly block config injection (-c, -cfoo=bar, --config, --config-env), upload-pack (-u), template
		if low == "-c" || strings.HasPrefix(low, "-c") && !strings.HasPrefix(low, "--") ||
			low == "--config" || strings.HasPrefix(low, "--config=") ||
			low == "--config-env" || strings.HasPrefix(low, "--config-env=") ||
			low == "-u" || strings.HasPrefix(low, "-u") && !strings.HasPrefix(low, "--") ||
			low == "--upload-pack" || strings.HasPrefix(low, "--upload-pack=") ||
			low == "--template" || strings.HasPrefix(low, "--template=") {
			return nil, fmt.Errorf("disallowed git clone flag blocked for security: %s", a)
		}
		if eqIdx := strings.IndexByte(low, '='); eqIdx > 0 {
			flagName := low[:eqIdx]
			if allowedWithValue[flagName] || flagName == "--recurse-submodules" {
				clean = append(clean, a)
				continue
			}
			return nil, fmt.Errorf("clone flag %q is not on the managed clone allowlist", flagName)
		}
		if allowedNoValue[low] {
			clean = append(clean, a)
			continue
		}
		if allowedWithValue[low] {
			if i+1 >= len(otherArgs) {
				return nil, fmt.Errorf("missing value after clone flag %s", a)
			}
			val := otherArgs[i+1]
			if strings.HasPrefix(strings.TrimSpace(val), "-") {
				return nil, fmt.Errorf("unsafe value %q for clone flag %s", val, a)
			}
			clean = append(clean, a, val)
			i++
			continue
		}
		return nil, fmt.Errorf("clone flag %q is not on the managed clone allowlist", a)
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

func hasLeadingDashCArg(fullArgs []string) bool {
	for i := 0; i < len(fullArgs); i++ {
		arg := fullArgs[i]
		if arg == "-C" || (strings.HasPrefix(arg, "-C") && len(arg) > 2) {
			return true
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && globalGitValueFlags[arg] && i+1 < len(fullArgs) {
				i++
			}
			continue
		}
		break
	}
	return false
}

// handleCloneCommand handles the git clone command with automatic account detection
func (gi *GitInterceptor) handleCloneCommand(args []string) error {
	return gi.handleCloneCommandWithFullArgs(append([]string{"clone"}, args...), args)
}

func (gi *GitInterceptor) handleCloneCommandWithFullArgs(fullArgs, args []string) error {
	url, targetPath, otherArgs := ParseCloneArgs(args)

	if url == "" {
		return gi.passthroughCommand(fullArgs)
	}
	if gi.db == nil {
		return errors.New("GitMultiverse database unavailable for account detection")
	}

	baseDir := ""
	if hasLeadingDashCArg(fullArgs) {
		baseDir = resolveGitRepoDirFromArgs(fullArgs)
	}

	account, pattern, confidence, err := gi.DetectAccountStrict(url)
	if err != nil {
		return err
	}
	if account == nil {
		var useExternal bool
		account, confidence, useExternal, err = gi.resolveSafeFallbackAccountForClone(url)
		if err != nil {
			return err
		}
		if useExternal {
			parsed := pkgGit.ParseURL(url)
			fmt.Fprintf(os.Stderr, "\n  [GitMultiverse] Owner '@%s' does not match your saved account — cloning as External / Unassigned (no personal identity locked). Run 'gitm use <account>' later if needed.\n\n", parsed.Owner)
			return gi.cloneUnassignedInDir(baseDir, url, targetPath, otherArgs)
		}
	}

	err = gi.executeGitCloneInDir(baseDir, url, targetPath, otherArgs, account)
	if err != nil {
		return err
	}

	repoPath, err := gi.resolveClonedRepoPath(baseDir, url, targetPath, otherArgs)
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

// resolveSafeFallbackAccountForClone resolves an account without silent cross-account fallback:
// permits exact repository owner/username match, routes single-account unmatched remote URLs
// cleanly as External / Unassigned (no personal identity lock), permits local ownerless single-account clones,
// and fails closed across ambiguous multiple accounts.
func (gi *GitInterceptor) resolveSafeFallbackAccountForClone(url string) (*models.Account, float64, bool, error) {
	parsed := pkgGit.ParseURL(url)
	if !parsed.IsValid {
		return nil, 0, false, fmt.Errorf("invalid git URL: %s", url)
	}
	if gi.db == nil {
		return nil, 0, false, errors.New("database unavailable")
	}
	var accounts []models.Account
	if err := gi.db.Where("is_active = ?", true).Find(&accounts).Error; err != nil {
		return nil, 0, false, err
	}
	if len(accounts) == 0 {
		return nil, 0, false, ErrNoAccountsConfigured
	}
	if parsed.Owner != "" {
		var ownerMatches []models.Account
		for _, a := range accounts {
			if parsed.Provider != "" && a.Provider != "" && !strings.EqualFold(a.Provider, parsed.Provider) {
				continue
			}
			if strings.EqualFold(parsed.Owner, a.Username) || strings.EqualFold(parsed.Owner, a.Name) {
				ownerMatches = append(ownerMatches, a)
			}
		}
		if len(ownerMatches) == 1 {
			m := ownerMatches[0]
			return &m, 0.92, false, nil
		}
		if len(ownerMatches) > 1 {
			return nil, 0, false, fmt.Errorf("ambiguous clone: multiple accounts match owner %q — use 'gitm clone %s --account <name>'", parsed.Owner, url)
		}
		if len(accounts) == 1 {
			return nil, 0, true, nil
		}
		return nil, 0, false, fmt.Errorf("no account rule matched %s — choose explicitly via 'gitm clone %s --account <name>', pass '--external', or add an auto-switch rule", url, url)
	}
	if len(accounts) == 1 && accounts[0].IsDefault {
		acc := accounts[0]
		return &acc, 0.60, false, nil
	}
	return nil, 0, false, fmt.Errorf("no account rule matched %s — choose explicitly via 'gitm clone %s --account <name>' or add an auto-switch rule", url, url)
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
	return gi.executeGitCloneInDir("", url, targetPath, otherArgs, account)
}

func (gi *GitInterceptor) executeGitCloneInDir(baseDir, url, targetPath string, otherArgs []string, account *models.Account) error {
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

	cmd := pkgGit.SafeWithBinary(resolveRealGitBinary(), baseDir, cmdArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	return cmd.Run()
}

// getRepoPath determines the repository path from URL and target path.
func (gi *GitInterceptor) getRepoPath(url, targetPath string, otherArgs ...[]string) (string, error) {
	return gi.resolveClonedRepoPath("", url, targetPath, otherArgs...)
}

func (gi *GitInterceptor) resolveClonedRepoPath(baseDir, url, targetPath string, otherArgs ...[]string) (string, error) {
	resolveTarget := func(p string) (string, error) {
		if strings.TrimSpace(baseDir) != "" && !filepath.IsAbs(p) {
			return joinRepoDir(baseDir, p), nil
		}
		return filepath.Abs(p)
	}
	if targetPath != "" {
		return resolveTarget(targetPath)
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
		return resolveTarget(name)
	}
	trimmed := strings.TrimRight(url, "/")
	if !isBareOrMirror {
		trimmed = strings.TrimSuffix(trimmed, ".git")
	}
	repoName := filepath.Base(trimmed)
	return resolveTarget(repoName)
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
		cmd := pkgGit.SafeWithBinary(gitBin, repoPath, cmdArgs...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		err := cmd.Run()
		if err != nil {
			return fmt.Errorf("failed to configure git repo: %s - %v", stderr.String(), err)
		}
	}

	_ = fixGitCredentialHelperIfNeeded(repoPath, account)
	_, _ = pkgGit.SafeWithBinary(gitBin, repoPath, "config", "--local", "--unset-all", "gitmultiverse.external").CombinedOutput()
	return nil
}

// logCloneOperation logs the clone operation to the history (supporting nil account for external clones).
func (gi *GitInterceptor) logCloneOperation(account *models.Account, url string, pattern *models.Pattern, confidence float64, repoPath string) error {
	if gi.db == nil {
		return nil
	}
	parsed := pkgGit.ParseURL(url)

	strPtr := func(s string) *string { return &s }
	floatPtr := func(f float64) *float64 { return &f }

	userRepo := repository.NewUserRepository(gi.db)
	user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")

	var accountID *uuid.UUID
	if account != nil {
		accountID = &account.ID
	}

	cloneHistory := models.CloneHistory{
		ID:                uuid.New(),
		UserID:            user.ID,
		AccountID:         accountID,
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

	if account != nil {
		now := time.Now()
		result = gi.db.Model(&models.Account{}).Where("id = ?", account.ID).Update("last_used", &now)
		if result.Error != nil {
			return fmt.Errorf("failed to update account last used: %w", result.Error)
		}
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
	cmd := pkgGit.SafeWithBinary(resolveRealGitBinary(), "", args...)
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
	repoPath, err := gi.getRepoPath(url, targetPath, otherArgs)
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

// CloneUnassigned clones a third-party/external repository without locking any personal account identity.
// Sets only the local marker gitmultiverse.external=true so Workspace & Overview show it under External / Cloned.
func (gi *GitInterceptor) CloneUnassigned(url, targetPath string, otherArgs []string) error {
	return gi.cloneUnassignedInDir("", url, targetPath, otherArgs)
}

func (gi *GitInterceptor) cloneUnassignedInDir(baseDir, url, targetPath string, otherArgs []string) error {
	if err := gi.executeGitCloneInDir(baseDir, url, targetPath, otherArgs, nil); err != nil {
		return err
	}

	repoPath, err := gi.resolveClonedRepoPath(baseDir, url, targetPath, otherArgs)
	if err != nil {
		return err
	}

	gitBin := resolveRealGitBinary()
	if out, cErr := pkgGit.SafeWithBinary(gitBin, repoPath, "config", "--local", "gitmultiverse.external", "true").CombinedOutput(); cErr != nil {
		return fmt.Errorf("mark cloned repository external: %s (%w)", strings.TrimSpace(string(out)), cErr)
	}

	return gi.logCloneOperation(nil, url, nil, 0, repoPath)
}
