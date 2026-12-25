package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/pkg/git"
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

// lookupAccountDeterministic resolves an account by exact UUID -> exact name -> exact email -> exact username.
// Never relies on a flat OR query that could return an unintended profile on collisions (P1-6).
func lookupAccountDeterministic(db *gorm.DB, ctx context.Context, userID uuid.UUID, query string) (*models.Account, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("account name is required")
	}
	if parsedID, err := uuid.Parse(q); err == nil {
		var acc models.Account
		if db.WithContext(ctx).Preload("SSHKey").Where("user_id = ? AND id = ?", userID, parsedID).First(&acc).Error == nil {
			return &acc, nil
		}
	}
	for _, col := range []string{"name", "email", "username"} {
		var acc models.Account
		if db.WithContext(ctx).Preload("SSHKey").Where("user_id = ? AND LOWER("+col+") = LOWER(?)", userID, q).First(&acc).Error == nil {
			return &acc, nil
		}
	}
	return nil, fmt.Errorf("account '%s' not found. Run 'gitm account list' to see available accounts", query)
}

// ApplyAccountToRepoConfig atomically writes OR unsets EVERY identity-bound Git config key
// (user.name, user.email, credential.*, core.sshCommand, user.signingkey, gpg.format, commit.gpgsign)
// so switching accounts leaves ZERO stale settings from a previous account (R10 + P1-6).
func ApplyAccountToRepoConfig(repoDir string, account *models.Account, localConfigScope string) (sshAlias string, gpgKey string, err error) {
	if account == nil {
		return "", "", fmt.Errorf("account cannot be nil")
	}
	if localConfigScope == "" {
		localConfigScope = "--local"
	}
	authorName := account.AuthorName()
	safeName := safeProfileFilenameSlug(account.Name)

	existingSingle, existingCounts, hasExistingCfg := readScopedGitConfigMap(repoDir, localConfigScope)

	setOrFail := func(key, val string) error {
		lk := strings.ToLower(strings.TrimSpace(key))
		if hasExistingCfg && existingCounts[lk] == 1 && existingSingle[lk] == val {
			return nil
		}
		if out, cErr := runGitCombinedInDir(repoDir, "config", localConfigScope, key, val); cErr != nil {
			return fmt.Errorf("set %s: %s (%w)", key, out, cErr)
		}
		return nil
	}
	unsetKey := func(key string) {
		lk := strings.ToLower(strings.TrimSpace(key))
		if hasExistingCfg && existingCounts[lk] == 0 {
			return
		}
		_, _ = runGitCombinedInDir(repoDir, "config", localConfigScope, "--unset-all", key)
	}

	if err := setOrFail("user.name", authorName); err != nil {
		return "", "", err
	}
	if err := setOrFail("user.email", account.Email); err != nil {
		return "", "", err
	}
	if err := setOrFail("gitmultiverse.account", account.Name); err != nil {
		return "", "", err
	}
	unsetKey("gitmultiverse.external")
	if err := setOrFail("credential.namespace", "gitmultiverse:"+safeName); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(account.Username) != "" {
		_ = setOrFail("credential.username", strings.TrimSpace(account.Username))
	} else {
		unsetKey("credential.username")
	}

	// Atomically set or unset core.sshCommand
	sshCommandSet := false
	if account.SSHKey != nil {
		ensureSSHKeyMaterialOnDisk(account.SSHKey)
		addSSHKeyToAgent(account.SSHKey.Name)
		host := providerDefaultHost(account.Provider)
		if alias, aErr := EnsureSSHHostBlock(host, safeName, account.SSHKey.Name); aErr == nil {
			sshAlias = alias
		}
		if home, hErr := os.UserHomeDir(); hErr == nil {
			keyPath := filepath.ToSlash(filepath.Join(home, ".ssh", strings.TrimSpace(account.SSHKey.Name)))
			if _, statErr := os.Stat(filepath.FromSlash(keyPath)); statErr == nil {
				_ = setOrFail("core.sshCommand", fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes", POSIXSingleQuote(keyPath)))
				sshCommandSet = true
			}
		}
	}
	if !sshCommandSet {
		unsetKey("core.sshCommand")
	}

	// Atomically set or unset signing keys/format so switching from a signed account to an unsigned account leaves zero leftovers.
	gpgKey = account.GPGKeyID
	if gpgKey == "" {
		gpgKey = getAccountGPGKey(*account)
	}
	if gpgKey != "" {
		unsetKey("gpg.format")
		_ = setOrFail("user.signingkey", gpgKey)
		_ = setOrFail("commit.gpgsign", "true")
	} else if account.SSHKey != nil && strings.TrimSpace(account.SSHKey.PublicKey) != "" {
		_ = setOrFail("gpg.format", "ssh")
		_ = setOrFail("user.signingkey", strings.TrimSpace(account.SSHKey.PublicKey))
		unsetKey("commit.gpgsign")
	} else {
		unsetKey("user.signingkey")
		unsetKey("gpg.format")
		unsetKey("commit.gpgsign")
	}
	return sshAlias, gpgKey, nil
}

// SwitchProfile activates a Git identity by account ID, name, email, or username.
// Atomically sets or unsets git config user.name/email, credential.*, core.sshCommand, and signing config.
func SwitchProfile(db *gorm.DB, ctx context.Context, userID uuid.UUID, accountName string, scope SwitchScope, directory string) (*SwitchResult, error) {
	accPtr, err := lookupAccountDeterministic(db, ctx, userID, accountName)
	if err != nil {
		return nil, err
	}
	account := *accPtr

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
		if out, err := git.Safe("", "config", "--global", "user.name", authorName).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("set global user.name: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		if out, err := git.Safe("", "config", "--global", "user.email", account.Email).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("set global user.email: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		if strings.TrimSpace(account.Username) != "" {
			_ = git.Safe("", "config", "--global", "credential.username", strings.TrimSpace(account.Username)).Run()
		} else {
			_ = git.Safe("", "config", "--global", "--unset-all", "credential.username").Run()
		}
		_ = git.Safe("", "config", "--global", "credential.namespace", "gitmultiverse:"+safeName).Run()
		_ = git.Safe("", "config", "--global", "gitmultiverse.account", account.Name).Run()

		if account.SSHKey != nil {
			result.SSHKey = account.SSHKey.Name
			ensureSSHKeyMaterialOnDisk(account.SSHKey)
			addSSHKeyToAgent(account.SSHKey.Name)
			host := providerDefaultHost(account.Provider)
			if alias, aErr := EnsureSSHHostBlock(host, safeName, account.SSHKey.Name); aErr == nil {
				result.SSHHostAlias = alias
			}
		}
		gpgKey := account.GPGKeyID
		if gpgKey == "" {
			gpgKey = getAccountGPGKey(account)
		}
		if gpgKey != "" {
			result.GPGKey = gpgKey
			_ = git.Safe("", "config", "--global", "--unset-all", "gpg.format").Run()
			_ = git.Safe("", "config", "--global", "user.signingkey", gpgKey).Run()
			_ = git.Safe("", "config", "--global", "commit.gpgsign", "true").Run()
		} else {
			_ = git.Safe("", "config", "--global", "--unset-all", "user.signingkey").Run()
			_ = git.Safe("", "config", "--global", "--unset-all", "gpg.format").Run()
			_ = git.Safe("", "config", "--global", "--unset-all", "commit.gpgsign").Run()
		}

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
		if account.SSHKey != nil {
			result.SSHKey = account.SSHKey.Name
			ensureSSHKeyMaterialOnDisk(account.SSHKey)
			addSSHKeyToAgent(account.SSHKey.Name)
			host := providerDefaultHost(account.Provider)
			if alias, aErr := EnsureSSHHostBlock(host, safeName, account.SSHKey.Name); aErr == nil {
				result.SSHHostAlias = alias
			}
		}
		// Warn if an explicit local override inside absDir shadows includeIf
		if hasLocalUserConfig(absDir) {
			result.Warnings = append(result.Warnings,
				fmt.Sprintf("Repository '%s' has local user.name/user.email overrides that take precedence over directory includeIf rules. Run 'gitm rescue' or unset local overrides if needed.", absDir))
		}
	default:
		result.Scope = string(ScopeLocal)
		// Fast regular `.git` dir check avoids 2+ rev-parse subprocesses in standard repos.
		dotInfo, dotErr := os.Lstat(filepath.Join(absDir, ".git"))
		isStdRepoDir := dotErr == nil && dotInfo.IsDir()
		if !isStdRepoDir {
			if _, err := runGitInDir(absDir, "rev-parse", "--git-dir"); err != nil {
				return nil, fmt.Errorf("directory '%s' is not a git repository (use --scope dir or --scope global instead)", absDir)
			}
			// Linked worktree safety: use --worktree config if inside a secondary worktree so sibling worktrees aren't overwritten.
			if isLinkedWorktree(absDir) {
				if _, wErr := runGitCombinedInDir(absDir, "config", "extensions.worktreeConfig", "true"); wErr == nil {
					localConfigScope = "--worktree"
				}
			}
		} else if !git.IsValidGitWorktree(absDir) {
			return nil, fmt.Errorf("directory '%s' is not a git repository (use --scope dir or --scope global instead)", absDir)
		}
		result.Directory = absDir
		sshAlias, gpgKey, applyErr := ApplyAccountToRepoConfig(absDir, &account, localConfigScope)
		if applyErr != nil {
			return nil, applyErr
		}
		if account.SSHKey != nil {
			result.SSHKey = account.SSHKey.Name
		}
		result.SSHHostAlias = sshAlias
		result.GPGKey = gpgKey
	}

	// Ensure gitm credential helper is registered whenever a stored PAT exists OR when
	// the account/repo uses HTTPS without SSH-only isolation (preventing tokenless GCM fallback).
	shouldEnableCredHelper := result.HasStoredToken || (account.SSHKeyID == nil && result.SSHKey == "")
	if !shouldEnableCredHelper && scope == ScopeLocal && absDir != "" {
		if rURL := strings.ToLower(strings.TrimSpace(getPrimaryOrAnyRemoteURL(absDir))); strings.HasPrefix(rURL, "http://") || strings.HasPrefix(rURL, "https://") {
			shouldEnableCredHelper = true
		}
	}
	if shouldEnableCredHelper {
		if err := fixGitCredentialHelper(); err == nil {
			result.CredentialHelper = true
		} else {
			result.Warnings = append(result.Warnings, "Could not register global credential.helper (!gitm credential): "+err.Error())
		}
	}

	now := ctx.Value("now")
	if now == nil {
		db.WithContext(ctx).Model(&account).Update("last_used", gorm.Expr("CURRENT_TIMESTAMP"))
	}

	return result, nil
}

func runGitCombinedInDir(dir string, args ...string) (string, error) {
	cmd := git.Safe(dir, args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func readScopedGitConfigMap(repoDir, scopeFlag string) (map[string]string, map[string]int, bool) {
	args := []string{"config", scopeFlag, "--list", "-z"}
	if repoDir != "" {
		args = append([]string{"-C", repoDir}, args...)
	}
	outBytes, err := HiddenCmd("git", args...).Output()
	if err != nil {
		return nil, nil, false
	}
	vals := make(map[string]string)
	counts := make(map[string]int)
	for _, rec := range strings.Split(string(outBytes), "\x00") {
		if rec == "" {
			continue
		}
		k, v := splitGitConfigKeyValue(rec)
		lk := strings.ToLower(k)
		if lk == "" {
			continue
		}
		vals[lk] = v
		counts[lk]++
	}
	return vals, counts, true
}

func isLinkedWorktree(dir string) bool {
	if info, err := os.Lstat(filepath.Join(dir, ".git")); err == nil && info.IsDir() {
		return false
	}
	info, err := git.ResolveGitDir(dir)
	if err != nil || info == nil {
		return false
	}
	return info.IsLinkedWorktree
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
	markerStart := fmt.Sprintf("# BEGIN GitMultiverse: %s", alias)
	markerEnd := fmt.Sprintf("# END GitMultiverse: %s", alias)
	block := fmt.Sprintf("\n%s\nHost %s\n  HostName %s\n  User git\n  IdentityFile %s\n  IdentitiesOnly yes\n%s\n",
		markerStart, alias, hostName, quotedIdentity, markerEnd)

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

// LookupSSHConfigHostAlias inspects ~/.ssh/config and reports whether `host` is an explicit
// Host alias block, returning its configured HostName if found (R14).
func LookupSSHConfigHostAlias(host string) (isAlias bool, realHostName string) {
	host = strings.TrimSpace(host)
	if host == "" {
		return false, ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false, ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return false, ""
	}
	inMatch := false
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if strings.EqualFold(fields[0], "Host") {
			if inMatch {
				return true, realHostName
			}
			for _, pat := range fields[1:] {
				if pat == "*" || strings.ContainsAny(pat, "*?") {
					continue
				}
				if strings.EqualFold(pat, host) {
					inMatch = true
					break
				}
			}
			continue
		}
		if inMatch && strings.EqualFold(fields[0], "HostName") {
			realHostName = strings.Trim(fields[1], `"'`)
		}
	}
	return inMatch, realHostName
}

// IsSSHConfigHostAlias reports true if `host` is explicitly configured as a Host block in ~/.ssh/config.
func IsSSHConfigHostAlias(host string) bool {
	ok, _ := LookupSSHConfigHostAlias(host)
	return ok
}

// EnsureGitCredentialHelper guarantees global !gitm credential helper isolation.
func EnsureGitCredentialHelper() error {
	return fixGitCredentialHelper()
}

func fixGitCredentialHelperIfNeeded(repoPath string, account *models.Account) error {
	if account == nil {
		return nil
	}
	if account.SSHKeyID == nil {
		return fixGitCredentialHelper()
	}
	if repoPath != "" {
		rURL := strings.ToLower(strings.TrimSpace(getPrimaryOrAnyRemoteURL(repoPath)))
		if strings.HasPrefix(rURL, "http://") || strings.HasPrefix(rURL, "https://") {
			return fixGitCredentialHelper()
		}
	}
	return nil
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

// GetCurrentIdentity returns the effective git identity from the current working directory.
func GetCurrentIdentity() (name, email, account string) {
	return GetCurrentIdentityInDir("")
}

// GetCurrentIdentityInDir returns the effective git identity for dir (or cwd if empty).
func GetCurrentIdentityInDir(dir string) (name, email, account string) {
	if outBytes, err := git.SafeReadOnly(dir, "config", "--list", "-z").Output(); err == nil {
		var ns string
		for _, rec := range strings.Split(string(outBytes), "\x00") {
			if rec == "" {
				continue
			}
			k, v := splitGitConfigKeyValue(rec)
			switch strings.ToLower(k) {
			case "user.name":
				name = strings.TrimSpace(v)
			case "user.email":
				email = strings.TrimSpace(v)
			case "gitmultiverse.account":
				account = strings.TrimSpace(v)
			case "credential.namespace":
				ns = strings.TrimSpace(v)
			}
		}
		if account == "" && ns != "" {
			account = strings.TrimPrefix(ns, "gitmultiverse:")
		}
		return name, email, account
	}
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
// Preserves custom ports and keeps existing ~/.ssh/config Host aliases untouched (R14).
func RewriteRemoteToSSH(remoteURL, sshHostAlias string) (string, error) {
	parsed := git.ParseURL(remoteURL)
	if !parsed.IsValid || parsed.Owner == "" || parsed.Repo == "" {
		return "", fmt.Errorf("cannot parse remote URL '%s'", remoteURL)
	}
	host := parsed.Host
	if IsSSHConfigHostAlias(host) {
		// Keep user's existing ~/.ssh/config Host alias verbatim.
	} else if sshHostAlias != "" {
		if !ValidateSimpleIdentifier(strings.TrimSpace(sshHostAlias)) {
			return "", fmt.Errorf("invalid SSH host alias %q", sshHostAlias)
		}
		host = strings.TrimSpace(sshHostAlias)
	}
	repoPath := strings.TrimPrefix(parsed.Path, "/")
	if repoPath == "" {
		repoPath = parsed.Owner + "/" + parsed.Repo
	}
	if parsed.Port != "" && host == parsed.Host {
		return fmt.Sprintf("ssh://git@%s:%s/%s.git", host, parsed.Port, repoPath), nil
	}
	return fmt.Sprintf("git@%s:%s.git", host, repoPath), nil
}

// RewriteRemoteToHTTPS converts an SSH or host-alias remote URL to standard HTTPS,
// strictly preserving the real host (gitlab.com, bitbucket.org, dev.azure.com, self-hosted hosts)
// and resolving ~/.ssh/config Host aliases back to their real HostName (R14).
func RewriteRemoteToHTTPS(remoteURL, fallbackProviderHost string) (string, error) {
	parsed := git.ParseURL(remoteURL)
	if !parsed.IsValid || parsed.Owner == "" || parsed.Repo == "" {
		return "", fmt.Errorf("cannot parse remote URL '%s'", remoteURL)
	}
	host := strings.TrimSpace(parsed.Host)
	port := strings.TrimSpace(parsed.Port)

	// 1. If the existing host is an ~/.ssh/config Host alias with a HostName, resolve to the real HostName.
	if isAlias, realHost := LookupSSHConfigHostAlias(host); isAlias && realHost != "" {
		host = realHost
	} else {
		// 2. Strip GitMultiverse-generated provider alias suffix (e.g. gitlab.com-work -> gitlab.com)
		for _, known := range []string{"github.com", "gitlab.com", "bitbucket.org", "dev.azure.com"} {
			if strings.HasPrefix(strings.ToLower(host), known+"-") {
				host = known
				break
			}
		}
	}
	// 3. Only use fallbackProviderHost when the original URL had no host at all.
	if host == "" && strings.TrimSpace(fallbackProviderHost) != "" {
		host = strings.TrimSpace(fallbackProviderHost)
		host = strings.TrimPrefix(host, "https://")
		host = strings.TrimPrefix(host, "http://")
		if idx := strings.IndexByte(host, '/'); idx >= 0 {
			host = host[:idx]
		}
	}
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\`'\"$;|&<>") {
		return "", fmt.Errorf("invalid target host %q", host)
	}
	repoPath := strings.TrimPrefix(parsed.Path, "/")
	if repoPath == "" {
		repoPath = parsed.Owner + "/" + parsed.Repo
	}
	// Preserve custom HTTPS/HTTP port (ignore standard SSH port 22)
	hostWithPort := host
	if port != "" && port != "22" && port != "443" && (parsed.Protocol == "https" || parsed.Protocol == "http") {
		hostWithPort = host + ":" + port
	}
	return fmt.Sprintf("https://%s/%s.git", hostWithPort, repoPath), nil
}
