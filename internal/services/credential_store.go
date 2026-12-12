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
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/pkg/detection"
	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GetOrCreateDeviceMasterKey loads or provisions a 256-bit local master key in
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
	if mk, err := getOrCreateDeviceMasterKey(); err == nil {
		if enc, eErr := NewEncryptionService(mk); eErr == nil {
			if plain, dErr := enc.Decrypt(encrypted); dErr == nil {
				return plain, nil
			}
		}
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

// getOrCreateDeviceMasterKey loads or provisions a 256-bit local master key in
// ~/.config/gitmultiverse/.master_key (or GITMULTIVERSE_MASTER_KEY if set).
func getOrCreateDeviceMasterKey() (string, error) {
	if envKey := strings.TrimSpace(os.Getenv("GITMULTIVERSE_MASTER_KEY")); envKey != "" {
		return envKey, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for master key: %w", err)
	}
	dir := filepath.Join(home, ".config", "gitmultiverse")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create config directory: %w", err)
	}
	keyPath := filepath.Join(dir, ".master_key")
	if data, err := os.ReadFile(keyPath); err == nil {
		key := strings.TrimSpace(string(data))
		if len(key) >= 32 {
			return key, nil
		}
		return "", fmt.Errorf("device master key at %s appears corrupted; refusing to overwrite existing vault key", keyPath)
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read device master key: %w", err)
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate random device master key: %w", err)
	}
	key := hex.EncodeToString(raw)
	if err := os.WriteFile(keyPath, []byte(key), 0600); err != nil {
		return "", fmt.Errorf("persist device master key: %w", err)
	}
	return key, nil
}

// StorePAT encrypts and upserts a Personal Access Token or OAuth token for an account.
func StorePAT(db *gorm.DB, ctx context.Context, userID, accountID uuid.UUID, provider, username, token, tokenType string) error {
	if db == nil {
		return errors.New("database is required")
	}
	if accountID == uuid.Nil {
		return errors.New("account ID is required")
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

	cred := models.AccountCredential{
		ID:             uuid.New(),
		AccountID:      accountID,
		UserID:         userID,
		Provider:       strings.ToLower(provider),
		Username:       strings.TrimSpace(username),
		EncryptedToken: encrypted,
		Salt:           hex.EncodeToString(salt),
		TokenType:      tokenType,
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
	masterKey, err := getOrCreateDeviceMasterKey()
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
	case h == "github.com" || strings.HasSuffix(h, ".github.com"):
		return models.ProviderGitHub
	case h == "gitlab.com" || strings.Contains(h, "gitlab"):
		return models.ProviderGitLab
	case h == "bitbucket.org" || strings.Contains(h, "bitbucket"):
		return models.ProviderBitbucket
	case strings.Contains(h, "gitea") || strings.Contains(h, "gogs"):
		return models.ProviderGitea
	default:
		return h
	}
}

func accountMatchesHostProvider(accProvider, hostProvider string) bool {
	if hostProvider == "" || accProvider == "" {
		return true
	}
	if strings.EqualFold(accProvider, hostProvider) || strings.EqualFold(accProvider, models.ProviderCustom) {
		return true
	}
	return strings.EqualFold(hostToProvider(accProvider), hostProvider)
}

// ImportGHTokenForAccount fetches an active HTTPS token from GitHub CLI (`gh`) for a user if signed in.
func ImportGHTokenForAccount(username string) (string, error) {
	args := []string{"auth", "token"}
	if strings.TrimSpace(username) != "" {
		args = append(args, "--user", strings.TrimSpace(username))
	}
	out, err := HiddenCmd("gh", args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("GitHub CLI token unavailable: %s", msg)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", errors.New("GitHub CLI returned an empty token")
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
	args := []string{}
	if dir != "" {
		args = append(args, "-C", dir)
	}
	args = append(args, "config", "--get", key)
	out, err := HiddenCmd("git", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ResolveCredentialForURL determines which GitMultiverse account and encrypted token
// should authenticate an HTTPS Git operation against (host, urlPath, repoDir).
func ResolveCredentialForURL(db *gorm.DB, ctx context.Context, userID uuid.UUID, host, urlPath, repoDir string) (string, string, *models.Account, error) {
	if db == nil {
		return "", "", nil, errors.New("database is required")
	}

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

	// 1. Explicit repo binding via credential.namespace or gitmultiverse.account (fail closed — never fall back to another account!)
	namespace := readGitConfigValue(repoDir, "credential.namespace")
	if namespace == "" {
		namespace = readGitConfigValue(repoDir, "gitmultiverse.account")
	}
	if namespace != "" {
		nsLower := strings.ToLower(strings.TrimPrefix(namespace, "gitmultiverse:"))
		for i := range accounts {
			a := &accounts[i]
			if strings.EqualFold(a.Name, nsLower) ||
				strings.EqualFold(a.Username, nsLower) ||
				strings.EqualFold(a.Email, nsLower) ||
				strings.EqualFold(a.ID.String(), nsLower) {
				if u, s, acc, ok, err := tryReturn(a); ok {
					return u, s, acc, nil
				} else if err != nil {
					return "", "", a, fmt.Errorf("failed to decrypt saved token for bound account '%s': %w", a.Name, err)
				}
				return "", "", a, fmt.Errorf("repo is bound to '%s', which has no saved token yet (add PAT or switch remote to SSH)", a.Name)
			}
		}
	}

	// 2. Explicit credential.username in local/effective Git config
	provider := hostToProvider(host)
	cfgUser := readGitConfigValue(repoDir, "credential.username")
	if cfgUser != "" {
		for i := range accounts {
			a := &accounts[i]
			if (strings.EqualFold(a.Username, cfgUser) || strings.EqualFold(a.Name, cfgUser) || strings.EqualFold(a.Email, cfgUser)) &&
				accountMatchesHostProvider(a.Provider, provider) {
				if u, s, acc, ok, _ := tryReturn(a); ok {
					return u, s, acc, nil
				}
				return "", "", a, fmt.Errorf("configured credential.username '%s' matched account '%s' with no saved token", cfgUser, a.Name)
			}
		}
	}

	// 3. Pattern detection from URL (and remote URL if urlPath is empty)
	targetURL := ""
	if host != "" {
		trimmedPath := strings.TrimPrefix(urlPath, "/")
		if trimmedPath != "" {
			targetURL = fmt.Sprintf("https://%s/%s", host, trimmedPath)
		} else {
			targetURL = getPrimaryOrAnyRemoteURL(repoDir)
		}
	}
	if targetURL != "" {
		var allPatterns []models.Pattern
		for _, a := range accounts {
			allPatterns = append(allPatterns, a.Patterns...)
		}
		det := detection.NewDetector(allPatterns, accounts)
		if res := det.Detect(targetURL); res != nil && res.Account != nil {
			if u, s, acc, ok, _ := tryReturn(res.Account); ok {
				return u, s, acc, nil
			}
			// Also check direct owner match against account username/name
			parsed := pkgGit.ParseURL(targetURL)
			if parsed.Owner != "" {
				for i := range accounts {
					a := &accounts[i]
					if (strings.EqualFold(a.Username, parsed.Owner) || strings.EqualFold(a.Name, parsed.Owner)) &&
						accountMatchesHostProvider(a.Provider, provider) {
						if u, s, acc, ok, _ := tryReturn(a); ok {
							return u, s, acc, nil
						}
					}
				}
			}
		}
	}

	// 4. Match active repo user.email on matching provider
	cfgEmail := readGitConfigValue(repoDir, "user.email")
	if cfgEmail != "" {
		for i := range accounts {
			a := &accounts[i]
			if strings.EqualFold(a.Email, cfgEmail) && accountMatchesHostProvider(a.Provider, provider) {
				if u, s, acc, ok, _ := tryReturn(a); ok {
					return u, s, acc, nil
				}
			}
		}
	}

	// 5. Fallback: if provider has a single token-backed account (or a default one)
	var tokenCandidates []*models.Account
	for i := range accounts {
		a := &accounts[i]
		if accountMatchesHostProvider(a.Provider, provider) && hasToken[a.ID] {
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

	return "", "", nil, fmt.Errorf("no matching stored token found for %s (hint: bind a repo profile with 'gitm switch <account>' or store a token with 'gitm account credential set')", host)
}

// ParseGitCredentialStream parses Git credential helper stdin lines ("key=value\n").
func ParseGitCredentialStream(r io.Reader) (map[string]string, error) {
	attrs := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if line == "" {
			break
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
// sanitizing CR/LF/NUL characters to prevent credential directive injection.
func FormatGitCredentialStream(attrs map[string]string) string {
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
			sv := sanitize(v)
			if sv != "" {
				b.WriteString(sanitize(k))
				b.WriteByte('=')
				b.WriteString(sv)
				b.WriteByte('\n')
				seen[k] = true
			}
		}
	}
	for k, v := range attrs {
		if !seen[k] {
			sv := sanitize(v)
			if sv != "" {
				b.WriteString(sanitize(k))
				b.WriteByte('=')
				b.WriteString(sv)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}
