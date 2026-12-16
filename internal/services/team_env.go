package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RepoTeammateKey describes a discovered repository collaborator or contributor and their SSH key readiness.
type RepoTeammateKey struct {
	Username     string   `json:"username"`
	AvatarURL    string   `json:"avatarUrl,omitempty"`
	Role         string   `json:"role,omitempty"`
	Source       string   `json:"source"` // github-collab | git-log | vault
	SSHKeys      []string `json:"sshKeys,omitempty"`
	KeyTypes     []string `json:"keyTypes,omitempty"`
	Fingerprints []string `json:"fingerprints,omitempty"`
	Ready        bool     `json:"ready"`
	AlreadyIn    bool     `json:"alreadyIn,omitempty"`
	IsSelf       bool     `json:"isSelf,omitempty"`
	Reason       string   `json:"reason,omitempty"`
}

// RepoTeammatesDiscovery summarizes teammates eligible for .env.gitm encrypted sharing.
type RepoTeammatesDiscovery struct {
	RepoOwner  string            `json:"repoOwner,omitempty"`
	RepoName   string            `json:"repoName,omitempty"`
	Provider   string            `json:"provider,omitempty"`
	SourceNote string            `json:"sourceNote,omitempty"`
	Teammates  []RepoTeammateKey `json:"teammates"`
}

var noreplyGitHubHandleRe = regexp.MustCompile(`^(?:\d+\+)?([A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?)@users\.noreply\.github\.com$`)

type githubCollabAPIItem struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
	RoleName  string `json:"role_name"`
}

// DiscoverRepoTeammates resolves collaborators from the remote repository (via GitHub Collaborators API
// with safe git-history/vault fallback) and fetches each collaborator's SSH Ed25519 readiness.
func DiscoverRepoTeammates(ctx context.Context, db *gorm.DB, userID uuid.UUID, repoDir string, allowRSA bool) (*RepoTeammatesDiscovery, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	remoteURL := getPrimaryOrAnyRemoteURL(root)
	parsed := pkgGit.ParseURL(remoteURL)
	out := &RepoTeammatesDiscovery{
		RepoOwner: parsed.Owner,
		RepoName:  strings.TrimSuffix(parsed.Repo, ".git"),
		Provider:  parsed.Provider,
		Teammates: []RepoTeammateKey{},
	}

	selfHandles := collectLocalSelfGitHubHandles(ctx, db, userID, root)
	vaultSpecs, vaultLabels := collectAllRepoVaultRecipients(root)
	vaultSpecSet := make(map[string]bool, len(vaultSpecs)+len(vaultLabels))
	for _, s := range vaultSpecs {
		vaultSpecSet[strings.TrimSpace(s)] = true
	}
	for _, l := range vaultLabels {
		vaultSpecSet[strings.TrimSpace(l)] = true
	}

	byHandle := make(map[string]*RepoTeammateKey)
	var handleOrder []string
	upsertCandidate := func(login, avatarURL, role, source string) {
		login = strings.TrimSpace(strings.TrimPrefix(login, "@"))
		if !validGitHubHandleRe.MatchString(login) {
			return
		}
		low := strings.ToLower(login)
		if cur, exists := byHandle[low]; exists {
			if cur.AvatarURL == "" && avatarURL != "" {
				cur.AvatarURL = avatarURL
			}
			if cur.Role == "" && role != "" {
				cur.Role = role
			}
			return
		}
		item := &RepoTeammateKey{
			Username:  login,
			AvatarURL: avatarURL,
			Role:      role,
			Source:    source,
			IsSelf:    selfHandles[low],
		}
		byHandle[low] = item
		handleOrder = append(handleOrder, low)
	}

	// 1. Primary: GitHub Collaborators API when repo remote is GitHub and an authenticated token is available.
	var notes []string
	if parsed.IsValid && strings.EqualFold(parsed.Provider, "github") && out.RepoOwner != "" && out.RepoName != "" {
		token := resolveTokenForRepoTeammateDiscovery(ctx, db, userID, root)
		if token != "" {
			collabs, apiErr := fetchGitHubRepoCollaborators(ctx, out.RepoOwner, out.RepoName, token)
			if apiErr == nil && len(collabs) > 0 {
				for _, c := range collabs {
					role := strings.TrimSpace(c.RoleName)
					if role == "" {
						role = "collaborator"
					}
					upsertCandidate(c.Login, c.AvatarURL, role, "github-collab")
				}
				notes = append(notes, fmt.Sprintf("Loaded %d collaborator(s) from GitHub %s/%s", len(collabs), out.RepoOwner, out.RepoName))
			} else if apiErr != nil {
				notes = append(notes, fmt.Sprintf("GitHub collaborator API unavailable (%v); showing git history fallback", apiErr))
			}
		} else {
			notes = append(notes, "Sign in with a GitHub account token to list full repo collaborators automatically; showing git history / vault fallback")
		}
		if out.RepoOwner != "" {
			upsertCandidate(out.RepoOwner, "", "owner", "git-log")
		}
	}

	// 2. Fallback: GitHub noreply logins from recent commits in local repo history.
	if logOut, lErr := pkgGit.SafeReadOnly(root, "log", "-n", "100", "--format=%ae").Output(); lErr == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(logOut), "\r\n", "\n"), "\n") {
			email := strings.ToLower(strings.TrimSpace(line))
			if m := noreplyGitHubHandleRe.FindStringSubmatch(email); len(m) == 2 {
				upsertCandidate(m[1], "", "contributor", "git-log")
			}
		}
	}

	const maxResolve = 30
	if len(handleOrder) > maxResolve {
		handleOrder = handleOrder[:maxResolve]
	}

	// 3. Resolve SSH public keys for each candidate in bounded parallel workers.
	if len(handleOrder) > 0 {
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for _, low := range handleOrder {
			cand := byHandle[low]
			wg.Add(1)
			go func(t *RepoTeammateKey) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				keys, kErr := FetchGitHubSSHRecipients(ctx, t.Username, allowRSA)
				if kErr != nil {
					t.Reason = "Could not fetch github.com/" + t.Username + ".keys"
					return
				}
				if len(keys) == 0 {
					if allowRSA {
						t.Reason = "No public SSH keys on GitHub profile"
					} else {
						t.Reason = "No SSH Ed25519 key on GitHub profile"
					}
					return
				}
				seenTypes := make(map[string]bool)
				for _, k := range keys {
					t.SSHKeys = append(t.SSHKeys, k.PublicKey)
					t.Fingerprints = append(t.Fingerprints, k.Fingerprint)
					if !seenTypes[k.KeyType] {
						seenTypes[k.KeyType] = true
						t.KeyTypes = append(t.KeyTypes, k.KeyType)
					}
					expectedLbl := k.KeyType + ":" + k.Fingerprint
					if vaultSpecSet[strings.TrimSpace(k.PublicKey)] || vaultSpecSet[expectedLbl] || vaultSpecSet["github:"+t.Username] {
						t.AlreadyIn = true
					}
				}
				t.Ready = true
			}(cand)
		}
		wg.Wait()
	}

	results := make([]RepoTeammateKey, 0, len(handleOrder))
	for _, low := range handleOrder {
		results = append(results, *byHandle[low])
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].IsSelf != results[j].IsSelf {
			return !results[i].IsSelf
		}
		if results[i].Ready != results[j].Ready {
			return results[i].Ready
		}
		return strings.ToLower(results[i].Username) < strings.ToLower(results[j].Username)
	})
	out.Teammates = results
	out.SourceNote = strings.Join(notes, " · ")
	return out, nil
}

func collectLocalSelfGitHubHandles(ctx context.Context, db *gorm.DB, userID uuid.UUID, repoRoot string) map[string]bool {
	self := make(map[string]bool)
	_, _, activeAcct := GetCurrentIdentityInDir(repoRoot)
	if db == nil {
		return self
	}
	var accs []models.Account
	q := db.WithContext(ctx)
	if userID != uuid.Nil {
		q = q.Where("user_id = ?", userID)
	}
	if q.Find(&accs).Error != nil {
		return self
	}
	for _, a := range accs {
		if activeAcct != "" && !strings.EqualFold(a.Name, activeAcct) {
			continue
		}
		if strings.EqualFold(a.Provider, models.ProviderGitHub) && strings.TrimSpace(a.Username) != "" {
			self[strings.ToLower(strings.TrimSpace(a.Username))] = true
		}
	}
	if len(self) == 0 {
		for _, a := range accs {
			if strings.EqualFold(a.Provider, models.ProviderGitHub) && strings.TrimSpace(a.Username) != "" {
				self[strings.ToLower(strings.TrimSpace(a.Username))] = true
			}
		}
	}
	return self
}

func collectAllRepoVaultRecipients(repoRoot string) (specs, labels []string) {
	entries, err := os.ReadDir(repoRoot)
	if err != nil {
		return nil, nil
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		low := strings.ToLower(ent.Name())
		if low == ".env.gitm" || (strings.HasPrefix(low, ".env.") && strings.HasSuffix(low, ".gitm")) {
			sp, lb := ReadVaultRecipientSpecs(filepath.Join(repoRoot, ent.Name()))
			specs = append(specs, sp...)
			labels = append(labels, lb...)
		}
	}
	return specs, labels
}

func resolveTokenForRepoTeammateDiscovery(ctx context.Context, db *gorm.DB, userID uuid.UUID, repoRoot string) string {
	if db != nil {
		if userID == uuid.Nil {
			if u, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User"); err == nil && u != nil {
				userID = u.ID
			}
		}
		if creds, err := resolveGitHubSyncCredentialForRepo(ctx, db, userID, repoRoot, ""); err == nil && creds != nil && creds.Token != "" {
			return creds.Token
		}
		all := resolveAllGitHubSyncCredentials(ctx, db, userID, "")
		if len(all) > 0 && all[0].Token != "" {
			return all[0].Token
		}
	}
	return ""
}

func fetchGitHubRepoCollaborators(ctx context.Context, owner, repo, token string) ([]githubCollabAPIItem, error) {
	apiBase := strings.TrimRight(strings.TrimSpace(os.Getenv("GITM_GITHUB_API_URL")), "/")
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/collaborators?per_page=100", apiBase, url.PathEscape(owner), url.PathEscape(repo))
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GitMultiverse-TeamEnv")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, rErr := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if rErr != nil {
		return nil, rErr
	}
	var out []githubCollabAPIItem
	if jErr := json.Unmarshal(body, &out); jErr != nil {
		return nil, jErr
	}
	return out, nil
}
