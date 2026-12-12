package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SwitchScope string

const (
	ScopeLocal  SwitchScope = "local"
	ScopeGlobal SwitchScope = "global"
	ScopeDir    SwitchScope = "dir"
)

type SwitchResult struct {
	Account          string   `json:"account"`
	DisplayName      string   `json:"displayName"`
	Email            string   `json:"email"`
	Scope            string   `json:"scope"`
	SSHKey           string   `json:"sshKey"`
	SSHHostAlias     string   `json:"sshHostAlias,omitempty"`
	GPGKey           string   `json:"gpgKey"`
	Directory        string   `json:"directory"`
	CredentialHelper bool     `json:"credentialHelperConfigured"`
	HasStoredToken   bool     `json:"hasStoredToken"`
	Warnings         []string `json:"warnings,omitempty"`
}

// SwitchProfile activates a Git identity by account name, username, or email.
// Sets git config user.name/email, binds credential.namespace/username & gitm credential
// helper, loads/isolates SSH keys, and configures GPG/SSH commit signing.
func SwitchProfile(db *gorm.DB, ctx context.Context, userID uuid.UUID, accountName string, scope SwitchScope, directory string) (*SwitchResult, error) {
	var account models.Account
	err := db.WithContext(ctx).Preload("SSHKey").
		Where("user_id = ? AND (LOWER(name) = LOWER(?) OR LOWER(email) = LOWER(?) OR LOWER(username) = LOWER(?))", userID, accountName, accountName, accountName).
		First(&account).Error
	if err != nil {
		return nil, fmt.Errorf("account '%s' not found. Run 'gitm account list' to see available accounts", accountName)
	}

	authorName := account.AuthorName()
	safeName := safeProfileFilenameSlug(account.Name)
	localConfigScope := "--local"

	result := &SwitchResult{
		Account:        account.Name,
		DisplayName:    authorName,
		Email:          account.Email,
		Scope:          string(scope),
		HasStoredToken: HasPAT(db, ctx, account.ID),
	}

	targetDir := directory
	if targetDir == "" {
		targetDir = "."
	}
	absDir, _ := filepath.Abs(targetDir)

	switch scope {
	case ScopeGlobal:
		if out, err := HiddenCmd("git", "config", "--global", "user.name", authorName).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("set global user.name: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		if out, err := HiddenCmd("git", "config", "--global", "user.email", account.Email).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("set global user.email: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		if account.Username != "" {
			_ = HiddenCmd("git", "config", "--global", "credential.username", account.Username).Run()
		}
		_ = HiddenCmd("git", "config", "--global", "credential.namespace", "gitmultiverse:"+safeName).Run()
		_ = HiddenCmd("git", "config", "--global", "gitmultiverse.account", account.Name).Run()
		// Best-effort sync GitHub CLI (`gh`) when switching global profile if installed.
		if strings.EqualFold(account.Provider, models.ProviderGitHub) && account.Username != "" {
			if _, ghErr := exec.LookPath("gh"); ghErr == nil {
				_ = HiddenCmd("gh", "auth", "switch", "--user", account.Username).Run()
			}
		}
	case ScopeDir:
		result.Directory = absDir
		if err := AddDirectoryRuleForAccount(absDir, &account); err != nil {
			return nil, err
		}
		// Warn if an explicit local override inside absDir shadows includeIf
		if hasLocalUserConfig(absDir) {
			result.Warnings = append(result.Warnings,
				fmt.Sprintf("Repository '%s' has local user.name/user.email overrides that take precedence over directory includeIf rules. Run 'gitm rescue' or unset local overrides if needed.", absDir))
		}
	default:
		result.Scope = string(ScopeLocal)
		if _, err := runGitInDir(absDir, "rev-parse", "--git-dir"); err != nil {
			return nil, fmt.Errorf("directory '%s' is not a git repository (use --scope dir or --scope global instead)", absDir)
		}
		// Linked worktree safety: use --worktree config if inside a secondary worktree so sibling worktrees aren't overwritten.
		if isLinkedWorktree(absDir) {
			if _, wErr := runGitCombinedInDir(absDir, "config", "extensions.worktreeConfig", "true"); wErr == nil {
				localConfigScope = "--worktree"
			}
		}
		result.Directory = absDir
		if out, err := runGitCombinedInDir(absDir, "config", localConfigScope, "user.name", authorName); err != nil {
			return nil, fmt.Errorf("set local user.name: %s (%w)", out, err)
		}
		if out, err := runGitCombinedInDir(absDir, "config", localConfigScope, "user.email", account.Email); err != nil {
			return nil, fmt.Errorf("set local user.email: %s (%w)", out, err)
		}
		if account.Username != "" {
			_, _ = runGitCombinedInDir(absDir, "config", localConfigScope, "credential.username", account.Username)
		}
		_, _ = runGitCombinedInDir(absDir, "config", localConfigScope, "credential.namespace", "gitmultiverse:"+safeName)
		_, _ = runGitCombinedInDir(absDir, "config", localConfigScope, "gitmultiverse.account", account.Name)
	}

	// Ensure gitm credential helper is registered if a stored PAT exists for this account.
	if result.HasStoredToken {
		if err := fixGitCredentialHelper(); err == nil {
			result.CredentialHelper = true
		} else {
			result.Warnings = append(result.Warnings, "Could not register global credential.helper (!gitm credential): "+err.Error())
		}
	}

	if account.SSHKey != nil {
		result.SSHKey = account.SSHKey.Name
		ensureSSHKeyMaterialOnDisk(account.SSHKey)
		addSSHKeyToAgent(account.SSHKey.Name)
		host := providerDefaultHost(account.Provider)
		if alias, err := EnsureSSHHostBlock(host, safeName, account.SSHKey.Name); err == nil {
			result.SSHHostAlias = alias
		}
		// Set core.sshCommand on local/worktree repos using POSIX single-quoted paths
		if scope != ScopeGlobal && scope != ScopeDir {
			if home, hErr := os.UserHomeDir(); hErr == nil {
				keyPath := filepath.ToSlash(filepath.Join(home, ".ssh", strings.TrimSpace(account.SSHKey.Name)))
				if _, statErr := os.Stat(filepath.FromSlash(keyPath)); statErr == nil {
					_, _ = runGitCombinedInDir(absDir, "config", localConfigScope, "core.sshCommand", fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes", POSIXSingleQuote(keyPath)))
				}
			}
		}
	}

	gpgKey := account.GPGKeyID
	if gpgKey == "" {
		gpgKey = getAccountGPGKey(account)
	}
	if gpgKey != "" {
		result.GPGKey = gpgKey
		configureGPGSigning(gpgKey, scope, absDir, localConfigScope)
	} else if account.SSHKey != nil && account.SSHKey.PublicKey != "" && scope != ScopeGlobal && scope != ScopeDir {
		_, _ = runGitCombinedInDir(absDir, "config", localConfigScope, "gpg.format", "ssh")
		_, _ = runGitCombinedInDir(absDir, "config", localConfigScope, "user.signingkey", account.SSHKey.PublicKey)
	}

	now := ctx.Value("now")
	if now == nil {
		db.WithContext(ctx).Model(&account).Update("last_used", gorm.Expr("CURRENT_TIMESTAMP"))
	}

	return result, nil
}

func runGitCombinedInDir(dir string, args ...string) (string, error) {
	cmd := HiddenCmd("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func isLinkedWorktree(dir string) bool {
	gitDir, err1 := runGitInDir(dir, "rev-parse", "--path-format=absolute", "--git-dir")
	commonDir, err2 := runGitInDir(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err1 != nil || err2 != nil || gitDir == "" || commonDir == "" {
		return false
	}
	return !pathsEqualOS(gitDir, commonDir)
}

func hasLocalUserConfig(dir string) bool {
	if _, err := runGitInDir(dir, "rev-parse", "--git-dir"); err != nil {
		return false
	}
	_, errEmail := runGitInDir(dir, "config", "--local", "user.email")
	_, errName := runGitInDir(dir, "config", "--local", "user.name")
	return errEmail == nil || errName == nil
}

func ensureSSHKeyMaterialOnDisk(sshKey *models.SSHKey) {
	if sshKey == nil || sshKey.Name == "" || ValidateSSHKeyName(sshKey.Name) != nil {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	keyPath := filepath.Join(home, ".ssh", sshKey.Name)
	if _, err := os.Stat(keyPath); err == nil {
		return
	}
	if sshKey.EncryptedPrivateKey == "" || sshKey.EncryptedPrivateKey == "imported-public-only" {
		return
	}
	// Restore using unified device master key first, falling back to legacy user.ID key if needed.
	if plain, err := DecryptSSHPrivateKey(sshKey.EncryptedPrivateKey, sshKey.UserID.String()); err == nil && plain != "" {
		_, _ = WriteSSHKeyToDisk(sshKey.Name, plain, sshKey.PublicKey)
	}
}

func addSSHKeyToAgent(keyName string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	keyPath := filepath.Join(home, ".ssh", keyName)
	if _, err := os.Stat(keyPath); err != nil {
		return
	}
	_ = HiddenCmd("ssh-add", keyPath).Run()
}

// EnsureSSHHostBlock writes or updates an isolated Host alias in ~/.ssh/config
// with IdentitiesOnly yes so SSH never offers wrong keys for another account.
func EnsureSSHHostBlock(hostName, profileSlug, keyName string) (string, error) {
	hostName = strings.TrimSpace(hostName)
	profileSlug = safeProfileFilenameSlug(profileSlug)
	keyName = strings.TrimSpace(keyName)
	if hostName == "" || keyName == "" || !ValidateSimpleIdentifier(hostName) || !ValidateSimpleIdentifier(profileSlug) {
		return "", fmt.Errorf("unsafe host or profile slug for SSH config")
	}
	if strings.ContainsAny(hostName, " \t\r\n\x00") || strings.ContainsAny(profileSlug, " \t\r\n\x00") {
		return "", fmt.Errorf("host and slug cannot contain whitespace or control characters")
	}
	if err := ValidateSSHKeyName(keyName); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		return "", err
	}
	keyPath := filepath.Join(sshDir, keyName)
	if _, err := os.Stat(keyPath); err != nil {
		return "", fmt.Errorf("private key %s missing on disk", keyPath)
	}

	alias := fmt.Sprintf("%s-%s", hostName, strings.ToLower(profileSlug))
	configPath := filepath.Join(sshDir, "config")
	existing := ""
	if data, err := os.ReadFile(configPath); err == nil {
		existing = string(data)
	}

	// Exact line-level Host alias match (avoid prefix collisions like github.com-work matching github.com-work2)
	for _, ln := range strings.Split(strings.ReplaceAll(existing, "\r\n", "\n"), "\n") {
		if strings.EqualFold(strings.TrimSpace(ln), "Host "+alias) {
			return alias, nil
		}
	}

	quotedIdentity := filepath.ToSlash(keyPath)
	if strings.ContainsRune(quotedIdentity, ' ') {
		quotedIdentity = `"` + quotedIdentity + `"`
	}
	marker := fmt.Sprintf("# GitMultiverse: %s", alias)
	block := fmt.Sprintf("\n%s\nHost %s\n  HostName %s\n  User git\n  IdentityFile %s\n  IdentitiesOnly yes\n",
		marker, alias, hostName, quotedIdentity)

	f, err := os.OpenFile(configPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(block); err != nil {
		return "", err
	}
	return alias, nil
}

func providerDefaultHost(provider string) string {
	switch strings.ToLower(provider) {
	case models.ProviderGitLab:
		return "gitlab.com"
	case models.ProviderBitbucket:
		return "bitbucket.org"
	default:
		return "github.com"
	}
}

func getAccountGPGKey(account models.Account) string {
	if account.Settings == nil {
		return ""
	}
	if gpg, ok := account.Settings["gpgKeyID"].(string); ok {
		return gpg
	}
	return ""
}

func configureGPGSigning(keyID string, scope SwitchScope, dir, localConfigScope string) {
	if scope == ScopeGlobal {
		_ = HiddenCmd("git", "config", "--global", "user.signingkey", keyID).Run()
		_ = HiddenCmd("git", "config", "--global", "commit.gpgsign", "true").Run()
		return
	}
	if dir != "" {
		if localConfigScope == "" {
			localConfigScope = "--local"
		}
		_, _ = runGitCombinedInDir(dir, "config", localConfigScope, "user.signingkey", keyID)
		_, _ = runGitCombinedInDir(dir, "config", localConfigScope, "commit.gpgsign", "true")
	}
}

// GetCurrentIdentity returns the effective git identity from the current working directory.
func GetCurrentIdentity() (name, email, account string) {
	return GetCurrentIdentityInDir("")
}

// GetCurrentIdentityInDir returns the effective git identity for dir (or cwd if empty).
func GetCurrentIdentityInDir(dir string) (name, email, account string) {
	name = readGitConfigValue(dir, "user.name")
	email = readGitConfigValue(dir, "user.email")
	account = readGitConfigValue(dir, "gitmultiverse.account")
	if account == "" {
		ns := readGitConfigValue(dir, "credential.namespace")
		account = strings.TrimPrefix(ns, "gitmultiverse:")
	}
	return name, email, account
}

// RewriteRemoteToSSH converts an HTTPS remote URL into an SSH URL using optional SSH Host alias.
func RewriteRemoteToSSH(remoteURL, sshHostAlias string) (string, error) {
	parsed := git.ParseURL(remoteURL)
	if !parsed.IsValid || parsed.Owner == "" || parsed.Repo == "" {
		return "", fmt.Errorf("cannot parse remote URL '%s'", remoteURL)
	}
	host := parsed.Host
	if sshHostAlias != "" {
		if !ValidateSimpleIdentifier(strings.TrimSpace(sshHostAlias)) {
			return "", fmt.Errorf("invalid SSH host alias %q", sshHostAlias)
		}
		host = strings.TrimSpace(sshHostAlias)
	}
	repoPath := strings.TrimPrefix(parsed.Path, "/")
	if repoPath == "" {
		repoPath = parsed.Owner + "/" + parsed.Repo
	}
	return fmt.Sprintf("git@%s:%s.git", host, repoPath), nil
}

// RewriteRemoteToHTTPS converts an SSH or custom host-alias remote URL back to standard HTTPS.
func RewriteRemoteToHTTPS(remoteURL, providerHost string) (string, error) {
	parsed := git.ParseURL(remoteURL)
	if !parsed.IsValid || parsed.Owner == "" || parsed.Repo == "" {
		return "", fmt.Errorf("cannot parse remote URL '%s'", remoteURL)
	}
	host := strings.TrimSpace(providerHost)
	if host != "" {
		host = strings.TrimPrefix(host, "https://")
		host = strings.TrimPrefix(host, "http://")
		if idx := strings.IndexByte(host, '/'); idx >= 0 {
			host = host[:idx]
		}
	} else {
		host = parsed.Host
		for _, known := range []string{"github.com", "gitlab.com", "bitbucket.org", "dev.azure.com"} {
			if strings.HasPrefix(strings.ToLower(host), known+"-") {
				host = known
				break
			}
		}
	}
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\`'\"$;|&<>") {
		return "", fmt.Errorf("invalid target host %q", host)
	}
	repoPath := strings.TrimPrefix(parsed.Path, "/")
	if repoPath == "" {
		repoPath = parsed.Owner + "/" + parsed.Repo
	}
	return fmt.Sprintf("https://%s/%s.git", host, repoPath), nil
}
