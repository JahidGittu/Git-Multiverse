package services

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/pkg/detection"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrVaultKeyMissing indicates the local master key file does not exist yet on read/decrypt.
	ErrVaultKeyMissing = errors.New("vault master key does not exist")
	// ErrBoundCredentialUnavailable signals that an explicitly bound account cannot satisfy HTTPS auth and Git should abort fail-closed.
	ErrBoundCredentialUnavailable = errors.New("bound account credential unavailable")
)

// GetOrCreateDeviceMasterKey loads or provisions a 256-bit OS-sealed local master key in
// ~/.config/gitmultiverse/.master_key (or GITMULTIVERSE_MASTER_KEY if set).
func GetOrCreateDeviceMasterKey() (string, error) {
	return getOrCreateDeviceMasterKey()
}

// DecryptSSHPrivateKey decrypts a stored SSH private key using the device master key first,
// falling back cleanly to legacy user-ID-derived encryption if needed.
func DecryptSSHPrivateKey(encrypted, legacyUserID string) (string, error) {
	if encrypted == "" || encrypted == "imported-public-only" {
		return "", nil
	}
	mk, err := loadDeviceMasterKey()
	if err == nil {
		if enc, eErr := NewEncryptionService(mk); eErr == nil {
			if plain, dErr := enc.Decrypt(encrypted); dErr == nil {
				return plain, nil
			}
		}
	} else if !errors.Is(err, ErrVaultKeyMissing) {
		return "", fmt.Errorf("vault master key unavailable: %w", err)
	}
	if legacyUserID != "" {
		if enc, eErr := NewEncryptionService(legacyUserID); eErr == nil {
			if plain, dErr := enc.Decrypt(encrypted); dErr == nil {
				return plain, nil
			}
		}
	}
	return "", errors.New("failed to decrypt SSH private key with device master key")
}

// MigrateLegacySSHKeys upgrades legacy user-ID-encrypted SSH keys to the OS-sealed device master key.
func MigrateLegacySSHKeys(db *gorm.DB, ctx context.Context, userID uuid.UUID) (int, error) {
	if db == nil {
		return 0, errors.New("database is required")
	}
	mk, err := getOrCreateDeviceMasterKey()
	if err != nil {
		return 0, err
	}
	enc, err := NewEncryptionService(mk)
	if err != nil {
		return 0, err
	}
	var keys []models.SSHKey
	q := db.WithContext(ctx)
	if userID != uuid.Nil {
		q = q.Where("user_id = ?", userID)
	}
	if err := q.Find(&keys).Error; err != nil {
		return 0, err
	}
	migrated := 0
	for _, k := range keys {
		if k.EncryptedPrivateKey == "" || k.EncryptedPrivateKey == "imported-public-only" {
			continue
		}
		if _, err := enc.Decrypt(k.EncryptedPrivateKey); err == nil {
			continue // Already encrypted under device master key
		}
		legacyEnc, lErr := NewEncryptionService(k.UserID.String())
		if lErr != nil {
			continue
		}
		plain, pErr := legacyEnc.Decrypt(k.EncryptedPrivateKey)
		if pErr != nil || plain == "" {
			continue
		}
		reSealed, rErr := enc.Encrypt(plain)
		if rErr != nil {
			return migrated, rErr
		}
		if uErr := db.WithContext(ctx).Model(&models.SSHKey{}).Where("id = ?", k.ID).Update("encrypted_private_key", reSealed).Error; uErr != nil {
			return migrated, uErr
		}
		migrated++
	}
	return migrated, nil
}

func masterKeyPathNoCreate() string {
	return filepath.Join(config.Dir(), ".master_key")
}

func resolveMasterKeyPath() (string, error) {
	dir := config.Dir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create config directory: %w", err)
	}
	return filepath.Join(dir, ".master_key"), nil
}

func loadDeviceMasterKey() (string, error) {
	if envKey := strings.TrimSpace(os.Getenv("GITMULTIVERSE_MASTER_KEY")); envKey != "" {
		if len(envKey) < 16 {
			return "", errors.New("GITMULTIVERSE_MASTER_KEY must be at least 16 characters")
		}
		return envKey, nil
	}
	keyPath := masterKeyPathNoCreate()
	if fi, lErr := os.Lstat(keyPath); lErr == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing symlink device master key at %s", keyPath)
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", ErrVaultKeyMissing
		}
		return "", fmt.Errorf("read device master key: %w", err)
	}
	plain, needsReseal, uErr := unsealMasterKeyFromStorage(string(data))
	if uErr != nil {
		return "", fmt.Errorf("device master key at %s invalid: %w", keyPath, uErr)
	}
	if needsReseal {
		if sealed, sErr := sealMasterKeyForStorage(plain); sErr == nil && sealed != "" {
			_ = os.WriteFile(keyPath, []byte(sealed), 0600)
		}
	}
	return plain, nil
}

// getOrCreateDeviceMasterKey loads or provisions a 256-bit local master key in
// ~/.config/gitmultiverse/.master_key (or GITMULTIVERSE_MASTER_KEY if set).
func getOrCreateDeviceMasterKey() (string, error) {
	key, err := loadDeviceMasterKey()
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, ErrVaultKeyMissing) {
		return "", err
	}

	keyPath, err := resolveMasterKeyPath()
	if err != nil {
		return "", err
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate random device master key: %w", err)
	}
	plainKey := hex.EncodeToString(raw)
	toPersist, sErr := sealMasterKeyForStorage(plainKey)
	if sErr != nil {
		return "", fmt.Errorf("seal device master key: %w", sErr)
	}
	if wErr := writeExclusivePrivateFile(keyPath, []byte(toPersist)); wErr != nil {
		if os.IsExist(wErr) {
			return loadDeviceMasterKey()
		}
		return "", fmt.Errorf("persist device master key: %w", wErr)
	}
	return plainKey, nil
}

// StorePAT encrypts and upserts a Personal Access Token or OAuth token for an account.
func StorePAT(db *gorm.DB, ctx context.Context, userID, accountID uuid.UUID, provider, username, token, tokenType string) error {
	return StorePATWithScopes(db, ctx, userID, accountID, provider, username, token, tokenType, "")
}

// StorePATWithScopes encrypts and upserts a Personal Access Token or OAuth token along with normalized scope metadata.
func StorePATWithScopes(db *gorm.DB, ctx context.Context, userID, accountID uuid.UUID, provider, username, token, tokenType, scopes string) error {
	if db == nil {
		return errors.New("database is required")
	}
	if accountID == uuid.Nil {
		return errors.New("account ID is required")
	}
	if strings.ContainsAny(token, "\r\n\x00") {
		return errors.New("token contains invalid control characters")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("token cannot be empty")
	}
	if tokenType == "" {
		tokenType = "pat"
	}
	if provider == "" {
		provider = models.ProviderGitHub
	}

	masterKey, err := getOrCreateDeviceMasterKey()
	if err != nil {
		return err
	}
	salt, err := GenerateRandomSalt()
	if err != nil {
		return fmt.Errorf("generate salt: %w", err)
	}
	encSvc, err := NewSaltedEncryptionService(masterKey, salt)
	if err != nil {
		return fmt.Errorf("initialize encryption: %w", err)
	}
	encrypted, err := encSvc.Encrypt(token)
	if err != nil {
		return fmt.Errorf("encrypt token: %w", err)
	}

	normalizedScopes := strings.Join(ParseGitHubScopes(scopes), ", ")
	cred := models.AccountCredential{
		ID:             uuid.New(),
		AccountID:      accountID,
		UserID:         userID,
		Provider:       strings.ToLower(provider),
		Username:       strings.TrimSpace(username),
		EncryptedToken: encrypted,
		Salt:           hex.EncodeToString(salt),
		TokenType:      tokenType,
		Scopes:         normalizedScopes,
	}

	return db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "account_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"user_id",
				"provider",
				"username",
				"encrypted_token",
				"salt",
				"token_type",
				"scopes",
				"updated_at",
			}),
		}).
		Create(&cred).Error
}

// GetPAT decrypts and returns the stored PAT/OAuth token for an account.
func GetPAT(db *gorm.DB, ctx context.Context, accountID uuid.UUID) (string, error) {
	if db == nil {
		return "", errors.New("database is required")
	}
	var cred models.AccountCredential
	if err := db.WithContext(ctx).Where("account_id = ?", accountID).First(&cred).Error; err != nil {
		return "", err
	}
	salt, err := hex.DecodeString(cred.Salt)
	if err != nil {
		return "", fmt.Errorf("decode credential salt: %w", err)
	}
	masterKey, err := loadDeviceMasterKey()
	if err != nil {
		return "", err
	}
	encSvc, err := NewSaltedEncryptionService(masterKey, salt)
	if err != nil {
		return "", err
	}
	return encSvc.Decrypt(cred.EncryptedToken)
}

// HasPAT checks whether an encrypted token is stored for an account.
func HasPAT(db *gorm.DB, ctx context.Context, accountID uuid.UUID) bool {
	if db == nil || accountID == uuid.Nil {
		return false
	}
	var count int64
	if err := db.WithContext(ctx).Model(&models.AccountCredential{}).Where("account_id = ?", accountID).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

// HasPATMap returns a lookup map of accountID -> hasStoredToken in a single query.
func HasPATMap(db *gorm.DB, ctx context.Context, accountIDs []uuid.UUID) map[uuid.UUID]bool {
	out := make(map[uuid.UUID]bool, len(accountIDs))
	if db == nil || len(accountIDs) == 0 {
		return out
	}
	var creds []models.AccountCredential
	if err := db.WithContext(ctx).Select("account_id").Where("account_id IN ?", accountIDs).Find(&creds).Error; err != nil {
		return out
	}
	for _, c := range creds {
		out[c.AccountID] = true
	}
	return out
}

// DeletePAT removes any stored credential for an account.
func DeletePAT(db *gorm.DB, ctx context.Context, accountID uuid.UUID) error {
	if db == nil || accountID == uuid.Nil {
		return nil
	}
	return db.WithContext(ctx).Where("account_id = ?", accountID).Delete(&models.AccountCredential{}).Error
}

// MaskPAT returns a redacted display string suitable for logs and UI status.
func MaskPAT(token string) string {
	token = strings.TrimSpace(token)
	if len(token) <= 8 {
		return "••••••••"
	}
	return token[:4] + "••••" + token[len(token)-4:]
}

// hostToProvider normalizes a Git remote hostname to a GitMultiverse provider name.
func hostToProvider(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if idx := strings.IndexByte(h, ':'); idx > 0 {
		h = h[:idx]
	}
	switch {
	case h == "github.com" || strings.HasSuffix(h, ".github.com") || h == "github" || strings.HasPrefix(h, "github."):
		return models.ProviderGitHub
	case h == "gitlab.com" || strings.HasSuffix(h, ".gitlab.com") || h == "gitlab" || strings.HasPrefix(h, "gitlab.") || strings.Contains(h, ".gitlab."):
		return models.ProviderGitLab
	case h == "bitbucket.org" || strings.HasSuffix(h, ".bitbucket.org") || h == "bitbucket" || strings.HasPrefix(h, "bitbucket."):
		return models.ProviderBitbucket
	case h == "dev.azure.com" || strings.HasSuffix(h, ".visualstudio.com") || h == "azure":
		return "azure"
	case h == "gitea" || strings.HasPrefix(h, "gitea.") || strings.Contains(h, ".gitea.") || h == "gogs" || strings.HasPrefix(h, "gogs."):
		return models.ProviderGitea
	default:
		return h
	}
}

func accountMatchesHostProvider(accProvider, hostProvider string) bool {
	if hostProvider == "" || accProvider == "" {
		return true
	}
	if strings.EqualFold(accProvider, hostProvider) {
		return true
	}
	if strings.EqualFold(accProvider, models.ProviderCustom) {
		// Custom accounts match non-public self-hosted hosts cleanly, never blindly matching github.com unless explicit pattern matches.
		return hostProvider != models.ProviderGitHub && hostProvider != models.ProviderGitLab && hostProvider != models.ProviderBitbucket
	}
	return strings.EqualFold(hostToProvider(accProvider), hostProvider)
}

func customAccountMatchesHost(acc *models.Account, host string) bool {
	if acc == nil {
		return false
	}
	lowHost := strings.ToLower(strings.TrimSpace(host))
	if lowHost == "" {
		return false
	}
	for _, p := range acc.Patterns {
		if !p.IsEnabled {
			continue
		}
		if p.PatternType == models.PatternTypeDomain && strings.EqualFold(strings.TrimSpace(p.Pattern), lowHost) {
			return true
		}
	}
	return false
}

// ImportGHTokenForAccount fetches an active HTTPS token from GitHub CLI (`gh`) for a user if signed in.
func ImportGHTokenForAccount(username string) (string, error) {
	return ImportGHTokenForHostAndUser("github.com", username)
}

// ImportGHTokenForHostAndUser fetches an active HTTPS token from GitHub CLI scoped cleanly to hostname and user.
func ImportGHTokenForHostAndUser(hostname, username string) (string, error) {
	args := []string{"auth", "token"}
	if cleanHost := strings.TrimSpace(hostname); cleanHost != "" {
		args = append(args, "--hostname", cleanHost)
	}
	if cleanUser := strings.TrimSpace(username); cleanUser != "" {
		args = append(args, "--user", cleanUser)
	}
	out, err := HiddenCmd("gh", args...).Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("GitHub CLI (gh) is not installed on this device — paste a Personal Access Token (PAT) or use Browser OAuth instead")
		}
		msg := err.Error()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			msg = strings.TrimSpace(string(exitErr.Stderr))
		}
		return "", fmt.Errorf("GitHub CLI token unavailable: %s", msg)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", errors.New("GitHub CLI returned an empty token")
	}
	if strings.ContainsAny(tok, " \t\r\n\x00") {
		return "", errors.New("GitHub CLI returned malformed token output")
	}
	return tok, nil
}

func getPrimaryOrAnyRemoteURL(dir string) string {
	if u := readGitConfigValue(dir, "remote.origin.url"); u != "" {
		return u
	}
	args := []string{}
	if dir != "" {
		args = append(args, "-C", dir)
	}
	args = append(args, "config", "--get-regexp", `^remote\.[^.]+\.url$`)
	out, err := HiddenCmd("git", args...).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] != "" {
			return fields[1]
		}
	}
	return ""
}

func readGitConfigValue(dir, key string) string {
	out, err := pkgGit.SafeReadOnly(dir, "config", "--get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func repoMatchesTargetHost(repoDir, targetHost string) bool {
	if targetHost == "" || repoDir == "" {
		return true
	}
	out, err := pkgGit.SafeReadOnly(repoDir, "config", "--get-regexp", `^remote\..+\.(url|pushurl)$`).Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		// Repo has no configured remotes yet (e.g. local-config unit tests or pre-remote repo) -> allow local binding
		return true
	}
	normTarget := strings.ToLower(strings.TrimSpace(targetHost))
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		parsed := pkgGit.ParseURL(fields[1])
		if parsed.IsValid && parsed.Host != "" && strings.EqualFold(parsed.Host, normTarget) {
			return true
		}
	}
	return false
}

// ResolveCredentialForURL determines which GitMultiverse account and encrypted token
// should authenticate an HTTPS Git operation against (host, urlPath, repoDir).
func ResolveCredentialForURL(db *gorm.DB, ctx context.Context, userID uuid.UUID, host, urlPath, repoDir string) (string, string, *models.Account, error) {
	return ResolveCredentialForURLWithUsername(db, ctx, userID, host, urlPath, "", repoDir)
}

// ResolveCredentialForURLWithUsername resolves credentials honoring an optional explicit username attribute.
func ResolveCredentialForURLWithUsername(db *gorm.DB, ctx context.Context, userID uuid.UUID, host, urlPath, requestedUser, repoDir string) (string, string, *models.Account, error) {
	if db == nil {
		return "", "", nil, errors.New("database is required")
	}
	cleanHost := strings.TrimSpace(host)
	if cleanHost == "" {
		return "", "", nil, errors.New("target host is required for credential resolution")
	}
	provider := hostToProvider(cleanHost)

	if repoDir == "" {
		if wd, err := os.Getwd(); err == nil {
			repoDir = wd
		}
	}

	// Load candidate accounts for user (or all accounts in local solo mode if userID == uuid.Nil).
	var accounts []models.Account
	q := db.WithContext(ctx).Preload("Patterns").Preload("SSHKey")
	if userID != uuid.Nil {
		q = q.Where("user_id = ?", userID)
	}
	if err := q.Find(&accounts).Error; err != nil {
		return "", "", nil, fmt.Errorf("load accounts: %w", err)
	}
	if len(accounts) == 0 {
		return "", "", nil, errors.New("no accounts configured in GitMultiverse")
	}

	ids := make([]uuid.UUID, 0, len(accounts))
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	hasToken := HasPATMap(db, ctx, ids)

	tryReturn := func(acc *models.Account) (string, string, *models.Account, bool, error) {
		if acc == nil || !hasToken[acc.ID] {
			return "", "", nil, false, nil
		}
		secret, err := GetPAT(db, ctx, acc.ID)
		if err != nil || secret == "" {
			return "", "", nil, false, err
		}
		uname := acc.Username
		if uname == "" {
			uname = acc.Name
		}
		return uname, secret, acc, true, nil
	}

	isProviderOK := func(acc *models.Account) bool {
		if acc == nil {
			return false
		}
		return accountMatchesHostProvider(acc.Provider, provider) || customAccountMatchesHost(acc, cleanHost)
	}

	// Ignore CWD repo-local bindings if repoDir belongs strictly to a different host (e.g. git clone https://gitlab.com from inside a github.com repo).
	allowRepoLocalBindings := repoMatchesTargetHost(repoDir, cleanHost)

	// 1. Explicit repo binding via credential.namespace or gitmultiverse.account (fail closed — never fall back to another account!)
	if allowRepoLocalBindings {
		bindings := []string{}
		if ns := readGitConfigValue(repoDir, "credential.namespace"); ns != "" {
			bindings = append(bindings, ns)
		}
		if acct := readGitConfigValue(repoDir, "gitmultiverse.account"); acct != "" {
			bindings = append(bindings, acct)
		}
		for _, rawBinding := range bindings {
			nsLower := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(rawBinding, "gitmultiverse:")))
			if nsLower == "" {
				continue
			}
			for i := range accounts {
				a := &accounts[i]
				slug := strings.ToLower(safeProfileFilenameSlug(a.Name))
				if strings.EqualFold(a.Name, nsLower) ||
					slug == nsLower ||
					strings.EqualFold(a.Username, nsLower) ||
					strings.EqualFold(a.Email, nsLower) ||
					strings.EqualFold(a.ID.String(), nsLower) {
					if !isProviderOK(a) {
						return "", "", nil, fmt.Errorf("%w: repo is bound to '%s' (%s), which does not match host %s", ErrBoundCredentialUnavailable, a.Name, a.Provider, cleanHost)
					}
					if u, s, acc, ok, err := tryReturn(a); ok {
						return u, s, acc, nil
					} else if err != nil {
						return "", "", a, fmt.Errorf("%w: failed to decrypt saved token for bound account '%s': %v", ErrBoundCredentialUnavailable, a.Name, err)
					}
					return "", "", a, fmt.Errorf("%w: repo is bound to '%s', which has no saved token yet (add PAT or switch remote to SSH)", ErrBoundCredentialUnavailable, a.Name)
				}
			}
			return "", "", nil, fmt.Errorf("%w: repo references unknown account binding %q", ErrBoundCredentialUnavailable, rawBinding)
		}
	}

	// 2. Explicit username (from URL/credential stdin or repo config) on matching provider
	reqUser := strings.TrimSpace(requestedUser)
	if reqUser == "" && allowRepoLocalBindings {
		reqUser = readGitConfigValue(repoDir, "credential.username")
	}
	if reqUser != "" {
		for i := range accounts {
			a := &accounts[i]
			if (strings.EqualFold(a.Username, reqUser) || strings.EqualFold(a.Name, reqUser) || strings.EqualFold(a.Email, reqUser)) &&
				isProviderOK(a) {
				if u, s, acc, ok, _ := tryReturn(a); ok {
					return u, s, acc, nil
				}
				return "", "", a, fmt.Errorf("%w: configured username '%s' matched account '%s' with no saved token", ErrBoundCredentialUnavailable, reqUser, a.Name)
			}
		}
	}

	// 3. Pattern detection from URL (and remote URL if urlPath is empty)
	targetURL := ""
	trimmedPath := strings.TrimPrefix(urlPath, "/")
	if trimmedPath != "" {
		targetURL = fmt.Sprintf("https://%s/%s", cleanHost, trimmedPath)
	} else if allowRepoLocalBindings {
		targetURL = getPrimaryOrAnyRemoteURL(repoDir)
	}
	if targetURL != "" {
		var allPatterns []models.Pattern
		for _, a := range accounts {
			allPatterns = append(allPatterns, a.Patterns...)
		}
		det := detection.NewDetector(allPatterns, accounts)
		if res := det.Detect(targetURL); res != nil && res.Account != nil && res.Pattern != nil && isProviderOK(res.Account) {
			if u, s, acc, ok, _ := tryReturn(res.Account); ok {
				return u, s, acc, nil
			}
		}
		// Direct owner match against account username/name on matching provider (outside pattern guard)
		parsed := pkgGit.ParseURL(targetURL)
		if parsed.Owner != "" {
			for i := range accounts {
				a := &accounts[i]
				if (strings.EqualFold(a.Username, parsed.Owner) || strings.EqualFold(a.Name, parsed.Owner)) &&
					isProviderOK(a) {
					if u, s, acc, ok, _ := tryReturn(a); ok {
						return u, s, acc, nil
					}
				}
			}
		}
	}

	// 4. Match active repo user.email on matching provider
	if allowRepoLocalBindings {
		cfgEmail := readGitConfigValue(repoDir, "user.email")
		if cfgEmail != "" {
			for i := range accounts {
				a := &accounts[i]
				if strings.EqualFold(a.Email, cfgEmail) && isProviderOK(a) {
					if u, s, acc, ok, _ := tryReturn(a); ok {
						return u, s, acc, nil
					}
				}
			}
		}
	}

	// 5. Fallback: if provider has a single token-backed account (or a default one matching provider)
	var tokenCandidates []*models.Account
	for i := range accounts {
		a := &accounts[i]
		if isProviderOK(a) && hasToken[a.ID] {
			tokenCandidates = append(tokenCandidates, a)
		}
	}
	if len(tokenCandidates) == 1 {
		if u, s, acc, ok, _ := tryReturn(tokenCandidates[0]); ok {
			return u, s, acc, nil
		}
	}
	for _, a := range tokenCandidates {
		if a.IsDefault {
			if u, s, acc, ok, _ := tryReturn(a); ok {
				return u, s, acc, nil
			}
		}
	}

	return "", "", nil, fmt.Errorf("no matching stored token found for %s (hint: bind a repo profile with 'gitm switch <account>' or store a token with 'gitm account credential set')", cleanHost)
}

// ParseGitCredentialStream parses Git credential helper stdin lines ("key=value\n").
func ParseGitCredentialStream(r io.Reader) (map[string]string, error) {
	attrs := make(map[string]string)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if line == "" {
			break
		}
		if strings.ContainsRune(line, '\x00') {
			return nil, errors.New("invalid NUL byte in credential stream")
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		attrs[line[:idx]] = line[idx+1:]
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return attrs, nil
}

// FormatGitCredentialStream serializes key=value pairs in Git credential helper wire format,
// sanitizing CR/LF/NUL and invalid keys to prevent credential directive injection.
func FormatGitCredentialStream(attrs map[string]string) string {
	sanitizeKey := func(k string) string {
		k = strings.NewReplacer("\r", "", "\n", "", "\x00", "", "=", "").Replace(k)
		return strings.TrimSpace(k)
	}
	sanitize := func(s string) string {
		s = strings.ReplaceAll(s, "\r", "")
		s = strings.ReplaceAll(s, "\n", "")
		s = strings.ReplaceAll(s, "\x00", "")
		return s
	}
	order := []string{"protocol", "host", "path", "username", "password"}
	var b strings.Builder
	seen := make(map[string]bool)
	for _, k := range order {
		if v, ok := attrs[k]; ok {
			sk := sanitizeKey(k)
			sv := sanitize(v)
			if sk != "" && sv != "" {
				b.WriteString(sk)
				b.WriteByte('=')
				b.WriteString(sv)
				b.WriteByte('\n')
				seen[k] = true
			}
		}
	}
	for k, v := range attrs {
		if !seen[k] {
			sk := sanitizeKey(k)
			sv := sanitize(v)
			if sk != "" && sv != "" {
				b.WriteString(sk)
				b.WriteByte('=')
				b.WriteString(sv)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}
