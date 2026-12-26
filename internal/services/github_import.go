package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var providerHTTPClient = &http.Client{Timeout: 30 * time.Second}

type GitHubUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type GitHubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

type GitHubOrg struct {
	Login string `json:"login"`
}

type GitHubSSHKey struct {
	ID    int    `json:"id"`
	Key   string `json:"key"`
	Title string `json:"title"`
}

type GitLabUser struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
}

type ImportResult struct {
	AccountsCreated    int       `json:"accountsCreated"`
	PatternsCreated    int       `json:"patternsCreated"`
	OrgsImported       []string  `json:"orgsImported"`
	Emails             []string  `json:"emails"`
	SSHKeysFound       int       `json:"sshKeysFound"`
	PrimaryAccountID   uuid.UUID `json:"primaryAccountId,omitempty"`
	PrimaryAccountName string    `json:"primaryAccountName,omitempty"`
}

// ImportFromGitHub fetches the user profile, emails, organizations, and SSH
// keys from the GitHub API and creates corresponding GitMultiverse accounts
// and detection patterns.
func ImportFromGitHub(db *gorm.DB, ctx context.Context, userID uuid.UUID, token string) (*ImportResult, error) {
	result := &ImportResult{}
	token = strings.TrimSpace(token)

	user, headers, err := githubGetWithHeaders[GitHubUser](token, "https://api.github.com/user")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitHub profile: %w", err)
	}
	grantedScopes := strings.Join(ParseGitHubScopes(headers.Get("X-OAuth-Scopes")), ", ")

	emails, _ := githubGetList[GitHubEmail](token, "https://api.github.com/user/emails")
	for _, e := range emails {
		if e.Verified {
			result.Emails = append(result.Emails, e.Email)
		}
	}

	primaryEmail := strings.TrimSpace(user.Email)
	for _, e := range emails {
		if e.Primary && e.Verified {
			primaryEmail = e.Email
			break
		}
	}

	if primaryEmail == "" && len(result.Emails) > 0 {
		primaryEmail = result.Emails[0]
	}
	if primaryEmail == "" && strings.TrimSpace(user.Login) != "" {
		if user.ID > 0 {
			primaryEmail = fmt.Sprintf("%d+%s@users.noreply.github.com", user.ID, user.Login)
		} else {
			primaryEmail = fmt.Sprintf("%s@users.noreply.github.com", user.Login)
		}
	}

	displayName := user.Name
	if displayName == "" {
		displayName = user.Login
	}

	var existing models.Account
	err = db.Where("user_id = ? AND provider = ? AND (account_type = 'personal' OR LOWER(name) = LOWER(?)) AND username = ?", userID, "github", user.Login, user.Login).First(&existing).Error
	if err != nil {
		account := models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        user.Login,
			DisplayName: displayName,
			Email:       primaryEmail,
			Username:    user.Login,
			Provider:    "github",
			AccountType: "personal",
			IsActive:    true,
			Settings: models.MapJSON{
				"displayName": displayName,
				"importedVia": "oauth",
			},
		}
		if cErr := db.Create(&account).Error; cErr != nil {
			return nil, fmt.Errorf("create GitHub account '%s': %w", user.Login, cErr)
		}
		result.AccountsCreated++
		existing = account

		pattern := models.Pattern{
			ID:          uuid.New(),
			AccountID:   account.ID,
			PatternType: models.PatternTypeOrg,
			Pattern:     strings.ToLower(user.Login),
			Priority:    9,
			IsEnabled:   true,
		}
		if pErr := db.Create(&pattern).Error; pErr == nil {
			result.PatternsCreated++
		}
	} else if existing.DisplayName == "" && displayName != "" {
		existing.DisplayName = displayName
		_ = db.Model(&existing).Update("display_name", displayName).Error
	}

	// Persist encrypted credential for gitm credential helper if token provided
	if existing.ID != uuid.Nil {
		result.PrimaryAccountID = existing.ID
		result.PrimaryAccountName = existing.Name
	}
	if existing.ID != uuid.Nil && token != "" {
		if err := StorePATWithScopes(db, ctx, userID, existing.ID, "github", user.Login, token, "oauth", grantedScopes); err != nil {
			return nil, fmt.Errorf("save GitHub token for %s: %w", existing.Name, err)
		}
	}

	orgs, _ := githubGetList[GitHubOrg](token, "https://api.github.com/user/orgs?per_page=100")
	for _, org := range orgs {
		result.OrgsImported = append(result.OrgsImported, org.Login)

		var orgAccount models.Account
		err := db.Where("user_id = ? AND provider = ? AND name = ?", userID, "github", "github-"+org.Login).First(&orgAccount).Error
		if err != nil {
			orgAcc := models.Account{
				ID:          uuid.New(),
				UserID:      userID,
				Name:        "github-" + org.Login,
				DisplayName: displayName,
				Email:       primaryEmail,
				Username:    user.Login,
				Provider:    "github",
				AccountType: "work",
				IsActive:    true,
				Settings: models.MapJSON{
					"organization": org.Login,
					"importedVia":  "oauth",
				},
			}
			if err := db.Create(&orgAcc).Error; err == nil {
				result.AccountsCreated++
				orgAccount = orgAcc

				orgPattern := models.Pattern{
					ID:          uuid.New(),
					AccountID:   orgAcc.ID,
					PatternType: models.PatternTypeOrg,
					Pattern:     strings.ToLower(org.Login),
					Priority:    8,
					IsEnabled:   true,
				}
				if err := db.Create(&orgPattern).Error; err == nil {
					result.PatternsCreated++
				}
			}
		}
		if orgAccount.ID != uuid.Nil && token != "" {
			if err := StorePATWithScopes(db, ctx, userID, orgAccount.ID, "github", user.Login, token, "oauth", grantedScopes); err != nil {
				return nil, fmt.Errorf("save GitHub org token for %s: %w", orgAccount.Name, err)
			}
		}
	}

	sshKeys, _ := githubGetList[GitHubSSHKey](token, "https://api.github.com/user/keys")
	result.SSHKeysFound = len(sshKeys)
	if len(sshKeys) > 0 && existing.ID != uuid.Nil && existing.SSHKeyID == nil {
		if localKeys, err := DiscoverSSHKeys(); err == nil && len(localKeys) > 0 {
			remoteCanonical := make(map[string]bool, len(sshKeys))
			for _, rk := range sshKeys {
				if canon := SSHPublicKeyCanonical(rk.Key); canon != "" {
					remoteCanonical[canon] = true
				}
			}
			for _, lk := range localKeys {
				canon := SSHPublicKeyCanonical(lk.PublicKey)
				if canon == "" || !remoteCanonical[canon] {
					continue
				}
				var savedKey models.SSHKey
				if err := db.WithContext(ctx).Where("user_id = ? AND fingerprint = ?", userID, lk.Fingerprint).First(&savedKey).Error; err != nil {
					lk.UserID = userID
					lk.EncryptedPrivateKey = "imported-public-only"
					if db.WithContext(ctx).Create(&lk).Error == nil {
						savedKey = lk
					}
				}
				if savedKey.ID != uuid.Nil {
					_ = db.WithContext(ctx).Model(&existing).Update("ssh_key_id", savedKey.ID).Error
					existing.SSHKeyID = &savedKey.ID
					break
				}
			}
		}
	}

	return result, nil
}

// ImportFromGitLab fetches the user profile from GitLab and creates a
// GitMultiverse account with the appropriate detection pattern.
func ImportFromGitLab(db *gorm.DB, ctx context.Context, userID uuid.UUID, token string) (*ImportResult, error) {
	result := &ImportResult{}
	token = strings.TrimSpace(token)

	user, err := gitlabGet[GitLabUser](token, "https://gitlab.com/api/v4/user")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitLab profile: %w", err)
	}

	user.Email = strings.TrimSpace(user.Email)
	if user.Email == "" && strings.TrimSpace(user.Username) != "" {
		user.Email = user.Username + "@users.noreply.gitlab.com"
	}
	if user.Email != "" {
		result.Emails = append(result.Emails, user.Email)
	}

	displayName := user.Name
	if displayName == "" {
		displayName = user.Username
	}

	var existing models.Account
	err = db.Where("user_id = ? AND provider = ? AND username = ?", userID, "gitlab", user.Username).First(&existing).Error
	if err != nil {
		account := models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        "gitlab-" + user.Username,
			DisplayName: displayName,
			Email:       user.Email,
			Username:    user.Username,
			Provider:    "gitlab",
			AccountType: "personal",
			IsActive:    true,
			Settings: models.MapJSON{
				"displayName": displayName,
				"importedVia": "oauth",
			},
		}
		if err := db.Create(&account).Error; err == nil {
			result.AccountsCreated++
			existing = account

			pattern := models.Pattern{
				ID:          uuid.New(),
				AccountID:   account.ID,
				PatternType: models.PatternTypeOrg,
				Pattern:     strings.ToLower(user.Username),
				Priority:    9,
				IsEnabled:   true,
			}
			if err := db.Create(&pattern).Error; err == nil {
				result.PatternsCreated++
			}
		}
	}
	if existing.ID != uuid.Nil {
		result.PrimaryAccountID = existing.ID
		result.PrimaryAccountName = existing.Name
	}
	if existing.ID != uuid.Nil && token != "" {
		if err := StorePAT(db, ctx, userID, existing.ID, "gitlab", user.Username, token, "oauth"); err != nil {
			return nil, fmt.Errorf("save GitLab token for %s: %w", existing.Name, err)
		}
	}

	return result, nil
}

func uploadGitHubKeyEndpoint(token, title, publicKey, endpoint, emptyErrMsg, failPrefix string) error {
	if strings.TrimSpace(token) == "" {
		return fmt.Errorf("%s", emptyErrMsg)
	}
	if strings.TrimSpace(publicKey) == "" {
		return fmt.Errorf("SSH public key cannot be empty")
	}
	if strings.TrimSpace(title) == "" {
		title = "GitMultiverse"
	}
	payload, _ := json.Marshal(map[string]string{
		"title": title,
		"key":   strings.TrimSpace(publicKey),
	})
	req, err := http.NewRequest("POST", endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == 422 && strings.Contains(string(body), "already in use") {
		return nil
	}
	return fmt.Errorf("%s (%d): %s", failPrefix, resp.StatusCode, strings.TrimSpace(string(body)))
}

// UploadSSHPublicKeyToGitHub uploads a public SSH authentication key to the authenticated GitHub user's account.
func UploadSSHPublicKeyToGitHub(token, title, publicKey string) error {
	return uploadGitHubKeyEndpoint(
		token, title, publicKey,
		"https://api.github.com/user/keys",
		"GitHub access token is required to upload an SSH key",
		"GitHub SSH key upload failed",
	)
}

// UploadSSHSigningKeyToGitHub uploads an SSH commit-signing key so signed commits show the GitHub 'Verified' badge.
func UploadSSHSigningKeyToGitHub(token, title, publicKey string) error {
	return uploadGitHubKeyEndpoint(
		token, title, publicKey,
		"https://api.github.com/user/ssh_signing_keys",
		"GitHub access token is required to upload an SSH signing key",
		"GitHub SSH signing key upload failed",
	)
}

// CheckTokenHealth probes GitHub or GitLab user endpoints to check whether a saved token is valid and reads expiry headers if returned.
type TokenHealthResult struct {
	Valid     bool   `json:"valid"`
	Username  string `json:"username,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	Scopes    string `json:"scopes,omitempty"`
	Message   string `json:"message"`
}

func CheckTokenHealth(provider, token string) TokenHealthResult {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return TokenHealthResult{Valid: false, Message: "No token stored"}
	}
	prov := strings.ToLower(strings.TrimSpace(provider))
	endpoint := "https://api.github.com/user"
	if prov == models.ProviderGitLab {
		endpoint = "https://gitlab.com/api/v4/user"
	} else if prov != models.ProviderGitHub && prov != "" {
		return TokenHealthResult{Valid: true, Message: "Token stored (live expiry check supported for GitHub/GitLab)"}
	}
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return TokenHealthResult{Valid: false, Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return TokenHealthResult{Valid: false, Message: "Network error: " + err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	exp := strings.TrimSpace(resp.Header.Get("GitHub-Authentication-Token-Expiration"))
	scopes := strings.TrimSpace(resp.Header.Get("X-OAuth-Scopes"))
	if resp.StatusCode == 200 {
		msg := "Token active"
		if exp != "" {
			msg = "Token active (expires " + exp + ")"
		}
		return TokenHealthResult{Valid: true, ExpiresAt: exp, Scopes: scopes, Message: msg}
	}
	return TokenHealthResult{Valid: false, ExpiresAt: exp, Scopes: scopes, Message: fmt.Sprintf("Server rejected token (HTTP %d)", resp.StatusCode)}
}

// RedactSecretsFromText replaces any occurrence of provided secrets and embedded URL credentials
// inside text so tokens/PATs can never leak into terminal logs or error messages.
func RedactSecretsFromText(text string, secrets ...string) string {
	out := RedactURLCredentials(text)
	for _, sec := range secrets {
		s := strings.TrimSpace(sec)
		if len(s) >= 6 {
			out = strings.ReplaceAll(out, s, "[REDACTED]")
		}
	}
	return out
}

// RedactURLCredentials strips user:pass@ or token@ embedded inside http(s):// URLs.
func RedactURLCredentials(text string) string {
	if !strings.Contains(text, "://") || !strings.Contains(text, "@") {
		return text
	}
	var b strings.Builder
	rem := text
	for {
		idx := strings.Index(rem, "://")
		if idx < 0 {
			b.WriteString(rem)
			break
		}
		b.WriteString(rem[:idx+3])
		rem = rem[idx+3:]
		// Find end of authority (first '/', ' ', '\t', '\n', '\r', '\'', '"')
		authEnd := strings.IndexAny(rem, "/ \t\r\n'\"")
		authority := rem
		rest := ""
		if authEnd >= 0 {
			authority = rem[:authEnd]
			rest = rem[authEnd:]
		}
		if at := strings.LastIndex(authority, "@"); at >= 0 {
			b.WriteString("[REDACTED]@")
			b.WriteString(authority[at+1:])
		} else {
			b.WriteString(authority)
		}
		rem = rest
	}
	return b.String()
}

func githubGetWithHeaders[T any](token, url string) (*T, http.Header, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("%s", RedactSecretsFromText(err.Error(), token))
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("%s", RedactSecretsFromText(err.Error(), token))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, nil, fmt.Errorf("API error %d: %s", resp.StatusCode, RedactSecretsFromText(strings.TrimSpace(string(body)), token))
	}

	var result T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, nil, err
	}
	return &result, resp.Header.Clone(), nil
}

func githubGetList[T any](token, url string) ([]T, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("API error %d", resp.StatusCode)
	}

	var result []T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}

func gitlabGet[T any](token, url string) (*T, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("%s", RedactSecretsFromText(err.Error(), token))
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s", RedactSecretsFromText(err.Error(), token))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, RedactSecretsFromText(strings.TrimSpace(string(body)), token))
	}

	var result T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}
