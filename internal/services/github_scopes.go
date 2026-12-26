package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	githubScopeFormatRe = regexp.MustCompile(`^[a-z0-9:_-]{1,64}$`)
	defaultSafeScopes   = []string{"repo", "read:user", "user:email", "read:org"}
	sensitiveScopeSet   = map[string]bool{
		"delete_repo":     true,
		"admin:org":       true,
		"admin:enterprise": true,
		"delete:packages": true,
		"admin:gpg_key":   true,
		"site_admin":      true,
	}
)

// GitHubScopeInfo describes a curated GitHub OAuth / classic PAT permission scope.
type GitHubScopeInfo struct {
	Scope       string `json:"scope"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Category    string `json:"category"` // core | workflow | ssh | extended | dangerous
	Recommended bool   `json:"recommended"`
	Sensitive   bool   `json:"sensitive"`
}

// GitHubTokenInspectReport contains the parsed metadata returned by GET /user.
type GitHubTokenInspectReport struct {
	Valid           bool     `json:"valid"`
	HTTPStatus      int      `json:"httpStatus"`
	AuthenticatedAs string   `json:"authenticatedAs,omitempty"`
	TokenKind       string   `json:"tokenKind"`
	FineGrained     bool     `json:"fineGrained"`
	Scopes          []string `json:"scopes"`
	ExpiresAt       string   `json:"expiresAt,omitempty"`
	Message         string   `json:"message"`
}

// AccountPermissionStatus describes the cached and optionally live-verified permissions for a saved account.
type AccountPermissionStatus struct {
	AccountID        string   `json:"accountId"`
	AccountName      string   `json:"accountName"`
	Username         string   `json:"username"`
	Provider         string   `json:"provider"`
	HasToken         bool     `json:"hasToken"`
	TokenKind        string   `json:"tokenKind"`
	TokenType        string   `json:"tokenType"`
	Masked           string   `json:"masked,omitempty"`
	CachedScopes     []string `json:"cachedScopes"`
	LiveScopes       []string `json:"liveScopes,omitempty"`
	EffectiveScopes  []string `json:"effectiveScopes"`
	MissingCore      []string `json:"missingCore,omitempty"`
	SensitiveGranted []string `json:"sensitiveGranted,omitempty"`
	LiveChecked      bool     `json:"liveChecked"`
	Valid            bool     `json:"valid"`
	FineGrained      bool     `json:"fineGrained"`
	ExpiresAt        string   `json:"expiresAt,omitempty"`
	AuthenticatedAs  string   `json:"authenticatedAs,omitempty"`
	UsernameMatch    bool     `json:"usernameMatch"`
	Message          string   `json:"message"`
}

// TokenPermissionRefreshResult summarizes the scope delta and vault update after refreshing an account token.
type TokenPermissionRefreshResult struct {
	AccountID        string   `json:"accountId"`
	AccountName      string   `json:"accountName"`
	Username         string   `json:"username"`
	AuthenticatedAs  string   `json:"authenticatedAs"`
	TokenKind        string   `json:"tokenKind"`
	BeforeScopes     []string `json:"beforeScopes"`
	RequestedScopes  []string `json:"requestedScopes"`
	GrantedScopes    []string `json:"grantedScopes"`
	AddedScopes      []string `json:"addedScopes"`
	MissingScopes    []string `json:"missingScopes,omitempty"`
	SensitiveGranted []string `json:"sensitiveGranted,omitempty"`
	FineGrained      bool     `json:"fineGrained"`
	ExpiresAt        string   `json:"expiresAt,omitempty"`
	Masked           string   `json:"masked"`
	Message          string   `json:"message"`
}

// DefaultGitHubSafeScopes returns a fresh slice containing the least-privilege default scopes
// requested during standard sign-in. Destructive scopes like delete_repo are never included.
func DefaultGitHubSafeScopes() []string {
	out := make([]string, len(defaultSafeScopes))
	copy(out, defaultSafeScopes)
	return out
}

// DefaultGitHubScopeCatalog returns GitMultiverse's curated permission catalog with plain-English guidance.
func DefaultGitHubScopeCatalog() []GitHubScopeInfo {
	return []GitHubScopeInfo{
		{
			Scope:       "repo",
			Label:       "Full Repository Access",
			Description: "Clone, commit, push, and manage public and private repositories.",
			Category:    "core",
			Recommended: true,
		},
		{
			Scope:       "read:user",
			Label:       "Read User Profile",
			Description: "Verify your GitHub handle and display name safely.",
			Category:    "core",
			Recommended: true,
		},
		{
			Scope:       "user:email",
			Label:       "Read Verified Emails",
			Description: "Auto-match verified commit author email addresses.",
			Category:    "core",
			Recommended: true,
		},
		{
			Scope:       "read:org",
			Label:       "Read Organizations",
			Description: "Discover and route GitHub organization workspaces.",
			Category:    "core",
			Recommended: true,
		},
		{
			Scope:       "workflow",
			Label:       "GitHub Actions Workflows",
			Description: "Required by GitHub to push changes under .github/workflows/.",
			Category:    "workflow",
		},
		{
			Scope:       "admin:public_key",
			Label:       "Manage SSH Public Keys",
			Description: "Allows one-click SSH key upload from Accounts & Rules -> SSH Keys.",
			Category:    "ssh",
		},
		{
			Scope:       "gist",
			Label:       "Gists",
			Description: "Create and read GitHub Gists from CLI tools and integrations.",
			Category:    "extended",
		},
		{
			Scope:       "delete_repo",
			Label:       "Delete Repositories",
			Description: "Opt-in only: permits permanent repository deletion. Off by default for safety.",
			Category:    "dangerous",
			Sensitive:   true,
		},
	}
}

// ClassifyGitHubTokenKind inspects well-known GitHub token prefixes without logging raw secrets.
func ClassifyGitHubTokenKind(token string) string {
	t := strings.TrimSpace(token)
	switch {
	case t == "":
		return "none"
	case strings.HasPrefix(t, "github_pat_"):
		return "fine-grained"
	case strings.HasPrefix(t, "gho_"):
		return "oauth"
	case strings.HasPrefix(t, "ghp_"):
		return "classic-pat"
	case strings.HasPrefix(t, "ghu_"):
		return "user-to-server"
	case strings.HasPrefix(t, "ghs_"):
		return "server-to-server"
	default:
		return "pat"
	}
}

func canonicalScopeOrder() map[string]int {
	cat := DefaultGitHubScopeCatalog()
	order := make(map[string]int, len(cat))
	for idx, item := range cat {
		order[item.Scope] = idx
	}
	return order
}

func sortScopesCanonical(scopes []string) []string {
	order := canonicalScopeOrder()
	sort.Slice(scopes, func(i, j int) bool {
		oi, okI := order[scopes[i]]
		oj, okJ := order[scopes[j]]
		switch {
		case okI && okJ:
			return oi < oj
		case okI:
			return true
		case okJ:
			return false
		default:
			return scopes[i] < scopes[j]
		}
	})
	return scopes
}

// ParseGitHubScopes parses comma- or whitespace-separated OAuth scopes, deduplicates them,
// and orders known catalog scopes deterministically before alphabetical custom scopes.
func ParseGitHubScopes(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	seen := make(map[string]bool, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		s := strings.ToLower(strings.TrimSpace(f))
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return sortScopesCanonical(out)
}

// ValidateGitHubScopes flattens, normalizes, deduplicates, and validates OAuth scope identifiers
// against strict character rules to prevent URL parameter or header injection.
func ValidateGitHubScopes(scopes []string) ([]string, error) {
	joined := strings.Join(scopes, ",")
	parsed := ParseGitHubScopes(joined)
	for _, s := range parsed {
		if !githubScopeFormatRe.MatchString(s) {
			return nil, fmt.Errorf("invalid GitHub OAuth scope %q (allowed characters: a-z, 0-9, ':', '_', '-')", s)
		}
	}
	return parsed, nil
}

// SensitiveScopesIn returns any high-impact/destructive scopes present in the slice.
func SensitiveScopesIn(scopes []string) []string {
	out := []string{}
	for _, s := range ParseGitHubScopes(strings.Join(scopes, ",")) {
		if sensitiveScopeSet[s] {
			out = append(out, s)
		}
	}
	return out
}

// HasSensitiveScope reports whether any destructive/high-privilege scope is present.
func HasSensitiveScope(scopes []string) bool {
	return len(SensitiveScopesIn(scopes)) > 0
}

// MergeGitHubScopes merges current granted scopes with requested additions and removals.
// When exact is false (default upgrade behavior) and current is empty, DefaultGitHubSafeScopes
// is used as the safe baseline so adding e.g. 'workflow' never drops core 'repo' access.
func MergeGitHubScopes(current, add, remove []string, exact bool) ([]string, error) {
	curClean, err := ValidateGitHubScopes(current)
	if err != nil {
		return nil, err
	}
	addClean, err := ValidateGitHubScopes(add)
	if err != nil {
		return nil, err
	}
	remClean, err := ValidateGitHubScopes(remove)
	if err != nil {
		return nil, err
	}

	remSet := make(map[string]bool, len(remClean))
	for _, r := range remClean {
		remSet[r] = true
	}

	mergedSet := make(map[string]bool)
	if exact {
		base := addClean
		if len(base) == 0 {
			base = curClean
		}
		for _, s := range base {
			if !remSet[s] {
				mergedSet[s] = true
			}
		}
		if len(mergedSet) == 0 {
			return nil, errors.New("at least one GitHub OAuth scope must remain selected")
		}
	} else {
		base := curClean
		if len(base) == 0 {
			base = DefaultGitHubSafeScopes()
		}
		for _, s := range base {
			if !remSet[s] {
				mergedSet[s] = true
			}
		}
		for _, s := range addClean {
			if !remSet[s] {
				mergedSet[s] = true
			}
		}
		if len(mergedSet) == 0 {
			for _, s := range DefaultGitHubSafeScopes() {
				mergedSet[s] = true
			}
		}
	}

	out := make([]string, 0, len(mergedSet))
	for s := range mergedSet {
		out = append(out, s)
	}
	return sortScopesCanonical(out), nil
}

// BuildGitHubNewPATURL builds a pre-filled classic GitHub PAT creation link with validated scopes.
func BuildGitHubNewPATURL(scopes []string, description string) (string, error) {
	clean, err := ValidateGitHubScopes(scopes)
	if err != nil {
		return "", err
	}
	if len(clean) == 0 {
		clean = DefaultGitHubSafeScopes()
	}
	desc := strings.TrimSpace(description)
	if desc == "" {
		desc = "GitMultiverse"
	}
	q := url.Values{}
	q.Set("description", desc)
	q.Set("scopes", strings.Join(clean, ","))
	return "https://github.com/settings/tokens/new?" + q.Encode(), nil
}

// StartGitHubDeviceFlowWithScopes validates requested scopes (falling back to DefaultGitHubSafeScopes
// when empty) and initiates GitHub's browser OAuth Device Flow.
func StartGitHubDeviceFlowWithScopes(clientID string, scopes []string) (*DeviceCodeResponse, []string, error) {
	clean, err := ValidateGitHubScopes(scopes)
	if err != nil {
		return nil, nil, err
	}
	if len(clean) == 0 {
		clean = DefaultGitHubSafeScopes()
	}
	resp, err := StartGitHubDeviceFlow(clientID, clean)
	if err != nil {
		return nil, nil, err
	}
	return resp, clean, nil
}

// StartGitHubDeviceFlowCodeOnlyWithScopes initiates Device Flow with validated scopes without opening a browser.
func StartGitHubDeviceFlowCodeOnlyWithScopes(clientID string, scopes []string) (*DeviceCodeResponse, []string, error) {
	clean, err := ValidateGitHubScopes(scopes)
	if err != nil {
		return nil, nil, err
	}
	if len(clean) == 0 {
		clean = DefaultGitHubSafeScopes()
	}
	resp, err := StartGitHubDeviceFlowCodeOnly(clientID, clean)
	if err != nil {
		return nil, nil, err
	}
	return resp, clean, nil
}

// InspectGitHubToken calls GitHub's /user endpoint and returns live token status, identity, and granted scopes.
func InspectGitHubToken(token string) GitHubTokenInspectReport {
	return InspectGitHubTokenAt("https://api.github.com", token)
}

// InspectGitHubTokenAt inspects a token against apiBase (defaults to https://api.github.com).
func InspectGitHubTokenAt(apiBase, token string) GitHubTokenInspectReport {
	token = strings.TrimSpace(token)
	kind := ClassifyGitHubTokenKind(token)
	if token == "" {
		return GitHubTokenInspectReport{
			Valid:     false,
			TokenKind: "none",
			Message:   "No GitHub token stored",
		}
	}
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = "https://api.github.com"
	}

	req, err := http.NewRequest(http.MethodGet, base+"/user", nil)
	if err != nil {
		return GitHubTokenInspectReport{
			Valid:     false,
			TokenKind: kind,
			Message:   RedactSecretsFromText(err.Error(), token),
		}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return GitHubTokenInspectReport{
			Valid:     false,
			TokenKind: kind,
			Message:   "Network error: " + RedactSecretsFromText(err.Error(), token),
		}
	}
	defer func() { _ = resp.Body.Close() }()

	scopes := ParseGitHubScopes(resp.Header.Get("X-OAuth-Scopes"))
	exp := strings.TrimSpace(resp.Header.Get("GitHub-Authentication-Token-Expiration"))
	fineGrained := kind == "fine-grained" && len(scopes) == 0

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return GitHubTokenInspectReport{
			Valid:      false,
			HTTPStatus: resp.StatusCode,
			TokenKind:  kind,
			ExpiresAt:  exp,
			Scopes:     scopes,
			Message:    fmt.Sprintf("GitHub rejected token (HTTP %d)", resp.StatusCode),
		}
	}

	var u struct {
		Login string `json:"login"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &u)
	}

	msg := "Token active on GitHub"
	if u.Login != "" {
		msg = fmt.Sprintf("Token active for @%s", u.Login)
	}
	if fineGrained {
		msg += " (fine-grained PAT; permissions managed per-repository in GitHub Settings)"
	} else if len(scopes) > 0 {
		msg += fmt.Sprintf(" (%d scope(s))", len(scopes))
	} else {
		msg += " (no X-OAuth-Scopes header returned)"
	}
	if exp != "" {
		msg += " · expires " + exp
	}

	return GitHubTokenInspectReport{
		Valid:           true,
		HTTPStatus:      resp.StatusCode,
		AuthenticatedAs: u.Login,
		TokenKind:       kind,
		FineGrained:     fineGrained,
		Scopes:          scopes,
		ExpiresAt:       exp,
		Message:         msg,
	}
}

func missingCoreScopesFor(scopes []string) []string {
	have := make(map[string]bool, len(scopes))
	for _, s := range scopes {
		have[s] = true
	}
	var missing []string
	for _, core := range DefaultGitHubSafeScopes() {
		if !have[core] {
			missing = append(missing, core)
		}
	}
	return missing
}

func scopeDiff(before, after []string) (added, missing []string) {
	beforeSet := make(map[string]bool, len(before))
	for _, s := range before {
		beforeSet[s] = true
	}
	afterSet := make(map[string]bool, len(after))
	for _, s := range after {
		afterSet[s] = true
		if !beforeSet[s] {
			added = append(added, s)
		}
	}
	for _, s := range before {
		if !afterSet[s] {
			missing = append(missing, s)
		}
	}
	return sortScopesCanonical(added), sortScopesCanonical(missing)
}

func parseTokenExpirationHeader(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05 MST",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02T15:04:05Z07:00",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

// InspectAccountPermissionStatus inspects cached (and optionally live) token permissions for an account.
// When live is false, zero network requests are made.
func InspectAccountPermissionStatus(db *gorm.DB, ctx context.Context, userID, accountID uuid.UUID, live bool) (*AccountPermissionStatus, error) {
	return InspectAccountPermissionStatusAt(db, ctx, "https://api.github.com", userID, accountID, live)
}

// InspectAccountPermissionStatusAt supports explicit GitHub API bases for offline unit tests.
func InspectAccountPermissionStatusAt(db *gorm.DB, ctx context.Context, apiBase string, userID, accountID uuid.UUID, live bool) (*AccountPermissionStatus, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	var acc models.Account
	if err := db.WithContext(ctx).Where("id = ? AND user_id = ?", accountID, userID).First(&acc).Error; err != nil {
		return nil, fmt.Errorf("account not found: %w", err)
	}

	out := &AccountPermissionStatus{
		AccountID:        acc.ID.String(),
		AccountName:      acc.Name,
		Username:         acc.Username,
		Provider:         acc.Provider,
		TokenKind:        "none",
		CachedScopes:     []string{},
		EffectiveScopes:  []string{},
		MissingCore:      []string{},
		SensitiveGranted: []string{},
		UsernameMatch:    true,
		Message:          "No token stored for this account",
	}

	var cred models.AccountCredential
	if err := db.WithContext(ctx).Where("account_id = ?", accountID).First(&cred).Error; err != nil {
		return out, nil
	}

	out.HasToken = true
	out.TokenType = cred.TokenType
	out.CachedScopes = ParseGitHubScopes(cred.Scopes)
	out.EffectiveScopes = out.CachedScopes
	out.SensitiveGranted = SensitiveScopesIn(out.EffectiveScopes)
	if cred.ExpiresAt != nil {
		out.ExpiresAt = cred.ExpiresAt.UTC().Format(time.RFC3339)
	}

	pat, decErr := GetPAT(db, ctx, accountID)
	if decErr != nil {
		out.TokenKind = "locked"
		out.Valid = false
		out.Message = "Stored token could not be decrypted on this device (.master_key mismatch)"
		return out, nil
	}
	out.Masked = MaskPAT(pat)
	out.TokenKind = ClassifyGitHubTokenKind(pat)
	out.FineGrained = out.TokenKind == "fine-grained"

	if !live {
		out.Valid = true
		if len(out.CachedScopes) > 0 {
			out.MissingCore = missingCoreScopesFor(out.CachedScopes)
			out.Message = fmt.Sprintf("Cached permissions (%d scope(s)) — run live verify to check GitHub", len(out.CachedScopes))
		} else if out.FineGrained {
			out.Message = "Fine-grained PAT stored (permissions managed per-repository in GitHub Settings)"
		} else {
			out.Message = "Token stored (click Verify Token Live to inspect GitHub scopes)"
		}
		return out, nil
	}

	if !strings.EqualFold(acc.Provider, models.ProviderGitHub) {
		th := CheckTokenHealth(acc.Provider, pat)
		out.LiveChecked = true
		out.Valid = th.Valid
		out.ExpiresAt = th.ExpiresAt
		out.LiveScopes = ParseGitHubScopes(th.Scopes)
		if len(out.LiveScopes) > 0 {
			out.EffectiveScopes = out.LiveScopes
		}
		out.Message = th.Message
		return out, nil
	}

	rep := InspectGitHubTokenAt(apiBase, pat)
	out.LiveChecked = true
	out.Valid = rep.Valid
	out.TokenKind = rep.TokenKind
	out.FineGrained = rep.FineGrained
	out.AuthenticatedAs = rep.AuthenticatedAs
	if rep.ExpiresAt != "" {
		out.ExpiresAt = rep.ExpiresAt
	}
	out.LiveScopes = rep.Scopes
	if len(rep.Scopes) > 0 {
		out.EffectiveScopes = rep.Scopes
		out.MissingCore = missingCoreScopesFor(rep.Scopes)
		out.SensitiveGranted = SensitiveScopesIn(rep.Scopes)
	} else if !rep.FineGrained && rep.Valid {
		out.EffectiveScopes = []string{}
	}
	if out.CachedScopes == nil {
		out.CachedScopes = []string{}
	}
	if out.EffectiveScopes == nil {
		out.EffectiveScopes = []string{}
	}

	if rep.Valid && acc.Username != "" && rep.AuthenticatedAs != "" {
		out.UsernameMatch = strings.EqualFold(acc.Username, rep.AuthenticatedAs)
	}
	out.Message = rep.Message
	if rep.Valid && !out.UsernameMatch {
		out.Message += fmt.Sprintf(" (WARNING: token belongs to @%s, account expects @%s)", rep.AuthenticatedAs, acc.Username)
	}

	if rep.Valid {
		updates := map[string]any{
			"scopes":     strings.Join(rep.Scopes, ", "),
			"updated_at": time.Now().UTC(),
		}
		if parsedExp := parseTokenExpirationHeader(rep.ExpiresAt); parsedExp != nil {
			updates["expires_at"] = parsedExp
		}
		_ = db.WithContext(ctx).Model(&models.AccountCredential{}).Where("account_id = ?", accountID).Updates(updates).Error
		out.CachedScopes = rep.Scopes
	}

	return out, nil
}

// ApplyRefreshedGitHubToken verifies newToken against GitHub, enforces target account ownership so
// another browser session cannot overwrite the wrong account's vault entry, and persists updated scopes.
func ApplyRefreshedGitHubToken(
	db *gorm.DB,
	ctx context.Context,
	userID, accountID uuid.UUID,
	requestedScopes []string,
	newToken, tokenType string,
) (*TokenPermissionRefreshResult, error) {
	return ApplyRefreshedGitHubTokenAt(db, ctx, "https://api.github.com", userID, accountID, requestedScopes, newToken, tokenType)
}

// ApplyRefreshedGitHubTokenAt is the mockable API-base version of ApplyRefreshedGitHubToken.
func ApplyRefreshedGitHubTokenAt(
	db *gorm.DB,
	ctx context.Context,
	apiBase string,
	userID, accountID uuid.UUID,
	requestedScopes []string,
	newToken, tokenType string,
) (*TokenPermissionRefreshResult, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	cleanReq, err := ValidateGitHubScopes(requestedScopes)
	if err != nil {
		return nil, err
	}
	newToken = strings.TrimSpace(newToken)
	if newToken == "" {
		return nil, errors.New("refreshed GitHub token cannot be empty")
	}
	if tokenType == "" {
		tokenType = "oauth"
	}

	var acc models.Account
	if err := db.WithContext(ctx).Where("id = ? AND user_id = ?", accountID, userID).First(&acc).Error; err != nil {
		return nil, fmt.Errorf("target account not found: %w", err)
	}
	if !strings.EqualFold(acc.Provider, models.ProviderGitHub) {
		return nil, fmt.Errorf("permission scope refresh currently supports GitHub accounts (got %q)", acc.Provider)
	}

	var existingCred models.AccountCredential
	var beforeScopes []string
	if err := db.WithContext(ctx).Where("account_id = ?", accountID).First(&existingCred).Error; err == nil {
		beforeScopes = ParseGitHubScopes(existingCred.Scopes)
	}

	rep := InspectGitHubTokenAt(apiBase, newToken)
	if !rep.Valid {
		return nil, fmt.Errorf("refreshed token rejected: %s", rep.Message)
	}
	if acc.Username != "" && rep.AuthenticatedAs != "" && !strings.EqualFold(acc.Username, rep.AuthenticatedAs) {
		return nil, fmt.Errorf(
			"authorized GitHub user '@%s' does not match target account '%s' (@%s) — switch GitHub user in your browser or paste a token for @%s (no stored token was overwritten)",
			rep.AuthenticatedAs, acc.Name, acc.Username, acc.Username,
		)
	}

	joinedScopes := strings.Join(rep.Scopes, ", ")
	if err := StorePATWithScopes(db, ctx, userID, acc.ID, models.ProviderGitHub, acc.Username, newToken, tokenType, joinedScopes); err != nil {
		return nil, fmt.Errorf("store refreshed token: %w", err)
	}
	if parsedExp := parseTokenExpirationHeader(rep.ExpiresAt); parsedExp != nil {
		_ = db.WithContext(ctx).Model(&models.AccountCredential{}).Where("account_id = ?", acc.ID).Update("expires_at", parsedExp).Error
	}

	added, _ := scopeDiff(beforeScopes, rep.Scopes)
	var missing []string
	if !rep.FineGrained && len(cleanReq) > 0 {
		_, missing = scopeDiff(cleanReq, rep.Scopes)
	}
	sensitive := SensitiveScopesIn(rep.Scopes)

	msg := fmt.Sprintf("Updated token permissions for %s (@%s)", acc.Name, rep.AuthenticatedAs)
	if rep.FineGrained {
		msg = fmt.Sprintf("Saved fine-grained PAT for %s (@%s)", acc.Name, rep.AuthenticatedAs)
	} else if len(missing) > 0 {
		msg += fmt.Sprintf(" · Note: requested scope(s) [%s] not present in granted header", strings.Join(missing, ", "))
	} else if len(added) > 0 {
		msg += fmt.Sprintf(" · Added: %s", strings.Join(added, ", "))
	}

	if beforeScopes == nil {
		beforeScopes = []string{}
	}
	if cleanReq == nil {
		cleanReq = []string{}
	}
	granted := rep.Scopes
	if granted == nil {
		granted = []string{}
	}
	if added == nil {
		added = []string{}
	}
	if missing == nil {
		missing = []string{}
	}
	if sensitive == nil {
		sensitive = []string{}
	}
	return &TokenPermissionRefreshResult{
		AccountID:        acc.ID.String(),
		AccountName:      acc.Name,
		Username:         acc.Username,
		AuthenticatedAs:  rep.AuthenticatedAs,
		TokenKind:        rep.TokenKind,
		BeforeScopes:     beforeScopes,
		RequestedScopes:  cleanReq,
		GrantedScopes:    granted,
		AddedScopes:      added,
		MissingScopes:    missing,
		SensitiveGranted: sensitive,
		FineGrained:      rep.FineGrained,
		ExpiresAt:        rep.ExpiresAt,
		Masked:           MaskPAT(newToken),
		Message:          msg,
	}, nil
}

// GHCLIAvailable reports whether the official GitHub CLI (`gh`) binary is available on PATH.
func GHCLIAvailable() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

// BuildGHRefreshCommand validates requested scopes and builds the exact `gh auth refresh` argv
// plus printable shell command without invoking any shell interpolation.
func BuildGHRefreshCommand(scopes []string) ([]string, string, error) {
	clean, err := ValidateGitHubScopes(scopes)
	if err != nil {
		return nil, "", err
	}
	if len(clean) == 0 {
		clean = DefaultGitHubSafeScopes()
	}
	joined := strings.Join(clean, ",")
	args := []string{"auth", "refresh", "-h", "github.com", "-s", joined}
	return args, "gh " + strings.Join(args, " "), nil
}
