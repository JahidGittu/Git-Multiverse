package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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

const (
	// GitHubVaultRepoName is the private per-user repository used for zero-server multi-device sync.
	GitHubVaultRepoName        = "gitmultiverse-sync-vault"
	defaultGitHubVaultAPIBase  = "https://api.github.com"
	maxGitHubVaultJSONBytes    = 4 * 1024 * 1024
	maxGitHubVaultPayloadBytes = 24 * 1024 * 1024
)

var (
	githubVaultStateMu sync.Mutex
	githubVaultTesting *GitHubVaultClient // Used exclusively by same-package unit tests
)

// GitHubVaultDeviceRecord stores strictly PUBLIC post-quantum recipient metadata for a signed-in device.
// Private keys NEVER leave the device.
type GitHubVaultDeviceRecord struct {
	DeviceID        string    `json:"deviceId"`
	DeviceName      string    `json:"deviceName"`
	AgeRecipient    string    `json:"ageRecipient"`
	EnvAgeRecipient string    `json:"envAgeRecipient,omitempty"`
	HostSlotHash    string    `json:"hostSlotHash,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// GitHubVaultManifestBlob is stored alongside encrypted .gmshelf files so inbox listings
// stay fast (~1 KB JSON) without downloading multi-megabyte .gmshelf blobs prematurely.
type GitHubVaultManifestBlob struct {
	Manifest     ShelfManifest `json:"manifest"`
	SnapshotPath string        `json:"snapshotPath"`
	SizeBytes    int64         `json:"sizeBytes"`
}

// GitHubVaultSnapshotSummary describes an encrypted snapshot waiting on GitHub Private Vault.
type GitHubVaultSnapshotSummary struct {
	AccountName      string        `json:"accountName"`
	AccountUsername  string        `json:"accountUsername"`
	SnapshotPath     string        `json:"snapshotPath"`
	Manifest         ShelfManifest `json:"manifest"`
	SizeBytes        int64         `json:"sizeBytes"`
	FromOtherDevice  bool          `json:"fromOtherDevice"`
	LocalMatchPath   string        `json:"localMatchPath,omitempty"`
	LocalMatchBranch string        `json:"localMatchBranch,omitempty"`
}

// AutoSyncRunSummary summarizes an automatic or manual multi-device sync sweep.
type AutoSyncRunSummary struct {
	SyncedRepos  []SmartSyncResult            `json:"syncedRepos,omitempty"`
	SkippedRepos []string                     `json:"skippedRepos,omitempty"`
	Errors       []string                     `json:"errors,omitempty"`
	Incoming     []GitHubVaultSnapshotSummary `json:"incoming,omitempty"`
	DeviceCount  int                          `json:"deviceCount"`
}

type githubSyncAccountCreds struct {
	Account  models.Account
	Username string
	Token    string
}

// GitHubVaultClient speaks strictly to api.github.com (or an explicit localhost httptest server)
// using an authenticated GitHub account token with fail-closed private-repository enforcement.
type GitHubVaultClient struct {
	apiBase    string
	httpClient *http.Client
}

func newGitHubVaultClient() *GitHubVaultClient {
	if githubVaultTesting != nil {
		return githubVaultTesting
	}
	baseParsed, _ := url.Parse(defaultGitHubVaultAPIBase)
	allowedHost := ""
	if baseParsed != nil {
		allowedHost = strings.ToLower(baseParsed.Hostname())
	}
	return &GitHubVaultClient{
		apiBase: defaultGitHubVaultAPIBase,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects contacting GitHub Vault API")
				}
				host := strings.ToLower(req.URL.Hostname())
				if host != allowedHost {
					return fmt.Errorf("refusing cross-host redirect to %q", host)
				}
				if req.URL.Scheme != "https" {
					return fmt.Errorf("refusing non-HTTPS redirect scheme %q", req.URL.Scheme)
				}
				return nil
			},
		},
	}
}

func newGitHubVaultClientWithBase(baseURL string, client *http.Client) (*GitHubVaultClient, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); (ip == nil || !ip.IsLoopback()) && host != "localhost" {
		return nil, fmt.Errorf("custom GitHub Vault base URL restricted to loopback tests, got %q", host)
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &GitHubVaultClient{
		apiBase:    strings.TrimRight(u.String(), "/"),
		httpClient: client,
	}, nil
}

func sanitizeGitHubVaultSegment(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "default"
	}
	if len(out) > 96 {
		out = out[:96]
	}
	return out
}

func isAllowedVaultFileRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
}

// ValidateSafeGitHubVaultSubpath restricts vault object keys strictly to safe 2-segment keys
// inside devices/, manifests/, or snapshots/ with no path traversal.
func ValidateSafeGitHubVaultSubpath(rel string) (string, error) {
	clean := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"), "/")
	parts := strings.Split(clean, "/")
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid GitHub Vault object path %q", rel)
	}
	switch parts[0] {
	case "devices", "manifests", "snapshots":
	default:
		return "", fmt.Errorf("disallowed GitHub Vault folder %q", parts[0])
	}
	file := parts[1]
	if file == "" || file == "." || file == ".." || strings.Contains(file, "..") {
		return "", fmt.Errorf("invalid GitHub Vault filename %q", rel)
	}
	for _, r := range file {
		if !isAllowedVaultFileRune(r) {
			return "", fmt.Errorf("disallowed character in GitHub Vault filename %q", rel)
		}
	}
	return parts[0] + "/" + file, nil
}

func (c *GitHubVaultClient) doAPI(ctx context.Context, method, apiPath, token string, reqBody any, accept string) (int, []byte, error) {
	if strings.TrimSpace(token) == "" {
		return 0, nil, errors.New("GitHub access token is required for multi-device vault sync")
	}
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	fullURL := strings.TrimRight(c.apiBase, "/") + apiPath
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	req.Header.Set("User-Agent", "GitMultiverse-Sync")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if accept != "" {
		req.Header.Set("Accept", accept)
	} else {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	capBytes := int64(maxGitHubVaultJSONBytes)
	if strings.Contains(accept, "raw") {
		capBytes = maxCompressedArchiveCap + 1024*1024
	}
	rawResp, rErr := io.ReadAll(io.LimitReader(resp.Body, capBytes))
	if rErr != nil {
		return resp.StatusCode, nil, rErr
	}
	return resp.StatusCode, rawResp, nil
}

func formatGitHubAPIError(status int, body []byte) string {
	var parsed struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &parsed) == nil && strings.TrimSpace(parsed.Message) != "" {
		return fmt.Sprintf("GitHub API HTTP %d: %s", status, strings.TrimSpace(parsed.Message))
	}
	return fmt.Sprintf("GitHub API HTTP %d", status)
}

func (c *GitHubVaultClient) resolveAuthenticatedLogin(ctx context.Context, fallbackUser, token string) (string, error) {
	status, body, err := c.doAPI(ctx, http.MethodGet, "/user", token, nil, "")
	if err != nil {
		if validGitHubHandleRe.MatchString(strings.TrimSpace(fallbackUser)) {
			return strings.TrimSpace(fallbackUser), nil
		}
		return "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", fmt.Errorf("GitHub vault auth failed (%s) — re-authenticate with 'gitm auth login'", formatGitHubAPIError(status, body))
	}
	if status == http.StatusOK {
		var u struct {
			Login string `json:"login"`
		}
		if json.Unmarshal(body, &u) == nil && validGitHubHandleRe.MatchString(strings.TrimSpace(u.Login)) {
			return strings.TrimSpace(u.Login), nil
		}
	}
	clean := strings.TrimSpace(fallbackUser)
	if !validGitHubHandleRe.MatchString(clean) {
		return "", fmt.Errorf("unable to resolve valid GitHub username (%s)", formatGitHubAPIError(status, body))
	}
	return clean, nil
}

// CheckPrivateVaultRepo verifies whether <owner>/gitmultiverse-sync-vault exists and is strictly private.
// Fails closed if the repository exists with public visibility.
func (c *GitHubVaultClient) CheckPrivateVaultRepo(ctx context.Context, owner, token string) (exists bool, resolvedOwner string, err error) {
	login, err := c.resolveAuthenticatedLogin(ctx, owner, token)
	if err != nil {
		return false, "", err
	}
	repoAPI := fmt.Sprintf("/repos/%s/%s", url.PathEscape(login), GitHubVaultRepoName)
	status, body, err := c.doAPI(ctx, http.MethodGet, repoAPI, token, nil, "")
	if err != nil {
		return false, login, err
	}
	switch status {
	case http.StatusOK:
		var repo struct {
			Private bool `json:"private"`
		}
		if jErr := json.Unmarshal(body, &repo); jErr != nil {
			return false, login, fmt.Errorf("invalid GitHub repository response: %w", jErr)
		}
		if !repo.Private {
			return true, login, fmt.Errorf("SECURITY BLOCK: %s/%s is PUBLIC on GitHub; make it private before syncing encrypted workspaces", login, GitHubVaultRepoName)
		}
		return true, login, nil
	case http.StatusNotFound:
		return false, login, nil
	default:
		return false, login, fmt.Errorf("check GitHub sync vault failed: %s", formatGitHubAPIError(status, body))
	}
}

// EnsurePrivateVaultRepo locates or auto-creates the user's private <login>/gitmultiverse-sync-vault repo.
func (c *GitHubVaultClient) EnsurePrivateVaultRepo(ctx context.Context, owner, token string) (string, error) {
	exists, login, err := c.CheckPrivateVaultRepo(ctx, owner, token)
	if err != nil {
		return "", err
	}
	if exists {
		return login, nil
	}
	status, body, err := c.doAPI(ctx, http.MethodPost, "/user/repos", token, map[string]any{
		"name":        GitHubVaultRepoName,
		"private":     true,
		"auto_init":   true,
		"description": "GitMultiverse end-to-end encrypted multi-device workspace & .env sync vault (PQ age)",
	}, "")
	if err != nil {
		return "", err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		if status == http.StatusForbidden || status == http.StatusNotFound {
			return "", fmt.Errorf("GitHub token lacks private repo creation permission (%s) — re-sign in with 'gitm auth login'", formatGitHubAPIError(status, body))
		}
		return "", fmt.Errorf("create private GitHub vault failed: %s", formatGitHubAPIError(status, body))
	}
	var created struct {
		Private bool `json:"private"`
	}
	if jErr := json.Unmarshal(body, &created); jErr != nil || !created.Private {
		return "", fmt.Errorf("SECURITY BLOCK: created %s/%s was not confirmed private", login, GitHubVaultRepoName)
	}
	return login, nil
}

type githubContentsItem struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	SHA      string `json:"sha"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
}

func escapeVaultContentPath(validRel string) string {
	parts := strings.Split(validRel, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func (c *GitHubVaultClient) getFileContents(ctx context.Context, owner, relPath, token string) (sha string, data []byte, found bool, err error) {
	safeRel, err := ValidateSafeGitHubVaultSubpath(relPath)
	if err != nil {
		return "", nil, false, err
	}
	apiPath := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), GitHubVaultRepoName, escapeVaultContentPath(safeRel))
	status, body, err := c.doAPI(ctx, http.MethodGet, apiPath, token, nil, "")
	if err != nil {
		return "", nil, false, err
	}
	if status == http.StatusNotFound {
		return "", nil, false, nil
	}
	if status != http.StatusOK {
		return "", nil, false, fmt.Errorf("read %s from GitHub vault failed: %s", safeRel, formatGitHubAPIError(status, body))
	}
	var item githubContentsItem
	if jErr := json.Unmarshal(body, &item); jErr != nil {
		return "", nil, false, fmt.Errorf("decode GitHub vault file %s: %w", safeRel, jErr)
	}
	if strings.EqualFold(item.Encoding, "base64") && item.Content != "" {
		cleanB64 := strings.ReplaceAll(strings.ReplaceAll(item.Content, "\n", ""), "\r", "")
		decoded, dErr := base64.StdEncoding.DecodeString(cleanB64)
		if dErr != nil {
			return item.SHA, nil, true, fmt.Errorf("decode base64 vault file %s: %w", safeRel, dErr)
		}
		return item.SHA, decoded, true, nil
	}
	// Large files (>1MB) return empty content in metadata JSON; fetch raw bytes directly.
	rawStatus, rawBody, rErr := c.doAPI(ctx, http.MethodGet, apiPath, token, nil, "application/vnd.github.raw+json")
	if rErr != nil {
		return item.SHA, nil, true, rErr
	}
	if rawStatus != http.StatusOK {
		return item.SHA, nil, true, fmt.Errorf("download raw %s failed: %s", safeRel, formatGitHubAPIError(rawStatus, rawBody))
	}
	return item.SHA, rawBody, true, nil
}

func (c *GitHubVaultClient) putFileContents(ctx context.Context, owner, relPath, token, message string, content []byte, knownSHA string) error {
	safeRel, err := ValidateSafeGitHubVaultSubpath(relPath)
	if err != nil {
		return err
	}
	sha := knownSHA
	if sha == "" {
		existingSHA, _, found, gErr := c.getFileContents(ctx, owner, safeRel, token)
		if gErr == nil && found {
			sha = existingSHA
		}
	}
	payload := map[string]any{
		"message": message,
		"content": base64.StdEncoding.EncodeToString(content),
	}
	if sha != "" {
		payload["sha"] = sha
	}
	apiPath := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), GitHubVaultRepoName, escapeVaultContentPath(safeRel))
	status, body, err := c.doAPI(ctx, http.MethodPut, apiPath, token, payload, "")
	if err != nil {
		return err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return fmt.Errorf("write %s to GitHub vault failed: %s", safeRel, formatGitHubAPIError(status, body))
	}
	return nil
}

func (c *GitHubVaultClient) deleteFileContents(ctx context.Context, owner, relPath, token, message, knownSHA string) error {
	safeRel, err := ValidateSafeGitHubVaultSubpath(relPath)
	if err != nil {
		return err
	}
	sha := knownSHA
	if sha == "" {
		existingSHA, _, found, gErr := c.getFileContents(ctx, owner, safeRel, token)
		if gErr != nil {
			return gErr
		}
		if !found {
			return nil
		}
		sha = existingSHA
	}
	payload := map[string]any{
		"message": message,
		"sha":     sha,
	}
	apiPath := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), GitHubVaultRepoName, escapeVaultContentPath(safeRel))
	status, body, err := c.doAPI(ctx, http.MethodDelete, apiPath, token, payload, "")
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return nil
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return fmt.Errorf("delete %s from GitHub vault failed: %s", safeRel, formatGitHubAPIError(status, body))
	}
	return nil
}

func (c *GitHubVaultClient) listFolderContents(ctx context.Context, owner, folder, token string) ([]githubContentsItem, error) {
	switch folder {
	case "devices", "manifests", "snapshots":
	default:
		return nil, fmt.Errorf("invalid GitHub vault folder %q", folder)
	}
	apiPath := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), GitHubVaultRepoName, folder)
	status, body, err := c.doAPI(ctx, http.MethodGet, apiPath, token, nil, "")
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list %s in GitHub vault failed: %s", folder, formatGitHubAPIError(status, body))
	}
	var items []githubContentsItem
	if jErr := json.Unmarshal(body, &items); jErr != nil {
		return nil, jErr
	}
	return items, nil
}

// SyncDevicePublicKeyRing ensures the private vault repo exists, registers this laptop's PUBLIC
// post-quantum keys under devices/<deviceId>.json, and caches all other devices' public keys locally.
func (c *GitHubVaultClient) SyncDevicePublicKeyRing(ctx context.Context, owner, token string) ([]string, error) {
	login, err := c.EnsurePrivateVaultRepo(ctx, owner, token)
	if err != nil {
		return nil, err
	}
	dev, err := EnsureDeviceIdentity()
	if err != nil {
		return nil, err
	}
	envRecip := ""
	if localID, lErr := EnsureLocalEnvIdentity(); lErr == nil && localID != nil {
		envRecip = localID.Recipient().String()
	}

	devRel := fmt.Sprintf("devices/%s.json", sanitizeGitHubVaultSegment(dev.DeviceID))
	existingSHA, existingRaw, found, _ := c.getFileContents(ctx, login, devRel, token)
	needUpload := !found
	if found {
		var prev GitHubVaultDeviceRecord
		if json.Unmarshal(existingRaw, &prev) != nil ||
			prev.AgeRecipient != dev.AgeRecipient ||
			prev.EnvAgeRecipient != envRecip ||
			prev.DeviceName != dev.DeviceName ||
			(dev.HostSlotHash != "" && prev.HostSlotHash != dev.HostSlotHash) {
			needUpload = true
		}
	}
	if needUpload {
		rec := GitHubVaultDeviceRecord{
			DeviceID:        dev.DeviceID,
			DeviceName:      dev.DeviceName,
			AgeRecipient:    dev.AgeRecipient,
			EnvAgeRecipient: envRecip,
			HostSlotHash:    dev.HostSlotHash,
			UpdatedAt:       time.Now().UTC(),
		}
		rawRec, _ := json.MarshalIndent(rec, "", "  ")
		if pErr := c.putFileContents(ctx, login, devRel, token, fmt.Sprintf("chore(device): register %s public PQ key", dev.DeviceName), rawRec, existingSHA); pErr != nil {
			return nil, pErr
		}
	}

	items, err := c.listFolderContents(ctx, login, "devices", token)
	if err != nil {
		return nil, err
	}
	type vaultDeviceEntry struct {
		fileName string
		fileSHA  string
		rec      GitHubVaultDeviceRecord
		valid    bool
	}
	var jsonItems []githubContentsItem
	for _, it := range items {
		if (it.Type == "" || it.Type == "file") && strings.HasSuffix(strings.ToLower(it.Name), ".json") {
			jsonItems = append(jsonItems, it)
		}
	}
	fetched := make([]vaultDeviceEntry, len(jsonItems))
	if len(jsonItems) > 0 {
		jobs := make(chan int, len(jsonItems))
		workers := 4
		if len(jsonItems) < workers {
			workers = len(jsonItems)
		}
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					it := jsonItems[idx]
					fileSHA, raw, ok, gErr := c.getFileContents(ctx, login, "devices/"+it.Name, token)
					if gErr != nil || !ok {
						continue
					}
					var rec GitHubVaultDeviceRecord
					if json.Unmarshal(raw, &rec) != nil || strings.TrimSpace(rec.DeviceID) == "" {
						continue
					}
					fetched[idx] = vaultDeviceEntry{
						fileName: it.Name,
						fileSHA:  fileSHA,
						rec:      rec,
						valid:    true,
					}
				}
			}()
		}
		for i := range jsonItems {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	deviceTrustMu.Lock()
	localReg := loadDeviceTrustRegistryLocked()
	deviceTrustMu.Unlock()
	trustedByID := make(map[string]bool, len(localReg))
	revokedByID := make(map[string]bool, len(localReg))
	for id, lr := range localReg {
		switch lr.TrustStatus {
		case DeviceTrustStatusTrusted:
			trustedByID[id] = true
		case DeviceTrustStatusRevoked:
			revokedByID[id] = true
		}
	}

	slottedHostNames := make(map[string]bool)
	if dev.HostSlotHash != "" && strings.TrimSpace(dev.DeviceName) != "" {
		slottedHostNames[strings.ToLower(strings.TrimSpace(dev.DeviceName))] = true
	}
	newestBySlot := make(map[string]vaultDeviceEntry)
	for _, e := range fetched {
		if !e.valid || e.rec.DeviceID == dev.DeviceID {
			continue
		}
		nameKey := strings.ToLower(strings.TrimSpace(e.rec.DeviceName))
		slot := strings.TrimSpace(e.rec.HostSlotHash)
		if slot != "" {
			if nameKey != "" {
				slottedHostNames[nameKey] = true
			}
			prev, ok := newestBySlot[slot]
			if !ok || e.rec.UpdatedAt.After(prev.rec.UpdatedAt) {
				newestBySlot[slot] = e
			}
		}
	}

	newestUnslottedByName := make(map[string]vaultDeviceEntry)
	for _, e := range fetched {
		if !e.valid || e.rec.DeviceID == dev.DeviceID || strings.TrimSpace(e.rec.HostSlotHash) != "" {
			continue
		}
		if trustedByID[e.rec.DeviceID] || revokedByID[e.rec.DeviceID] {
			continue
		}
		nameKey := strings.ToLower(strings.TrimSpace(e.rec.DeviceName))
		if nameKey == "" || slottedHostNames[nameKey] {
			continue
		}
		prev, ok := newestUnslottedByName[nameKey]
		if !ok || e.rec.UpdatedAt.After(prev.rec.UpdatedAt) {
			newestUnslottedByName[nameKey] = e
		}
	}

	var discoveredRecords []GitHubVaultDeviceRecord
	for _, e := range fetched {
		if !e.valid {
			continue
		}
		rec := e.rec
		if rec.DeviceID == dev.DeviceID {
			discoveredRecords = append(discoveredRecords, rec)
			continue
		}
		slot := strings.TrimSpace(rec.HostSlotHash)
		nameKey := strings.ToLower(strings.TrimSpace(rec.DeviceName))
		selfNameKey := strings.ToLower(strings.TrimSpace(dev.DeviceName))

		shouldPrune := false
		switch {
		case dev.HostSlotHash != "" && slot == dev.HostSlotHash:
			// Reinstall on THIS exact physical OS profile slot.
			shouldPrune = true
		case slot != "" && newestBySlot[slot].rec.DeviceID != rec.DeviceID && !trustedByID[rec.DeviceID] && !revokedByID[rec.DeviceID]:
			// Older non-trusted entry sharing an identical non-empty physical HostSlotHash.
			shouldPrune = true
		case slot == "" && !trustedByID[rec.DeviceID] && !revokedByID[rec.DeviceID]:
			if selfNameKey != "" && nameKey == selfNameKey {
				// Pre-v3.0.11 unslotted entry from this computer's hostname.
				shouldPrune = true
			} else if slottedHostNames[nameKey] {
				// Pre-v3.0.11 ghost from a peer machine that has already upgraded to HostSlotHash.
				shouldPrune = true
			} else if newest, ok := newestUnslottedByName[nameKey]; ok && newest.rec.DeviceID != rec.DeviceID {
				// Older duplicate among multiple unslotted entries for the same peer hostname.
				shouldPrune = true
			}
		}

		if shouldPrune {
			if dErr := c.deleteFileContents(ctx, login, "devices/"+e.fileName, token, fmt.Sprintf("chore(device): prune stale duplicate key %s (%s)", rec.DeviceID, rec.DeviceName), e.fileSHA); dErr == nil {
				removeLocalTrustEntry(rec.DeviceID)
				continue
			}
		}
		discoveredRecords = append(discoveredRecords, rec)
	}
	trustedPeers, err := ReconcileGitHubVaultDevices(discoveredRecords)
	if err != nil {
		return nil, err
	}
	ring := make([]string, 0, len(trustedPeers)+2)
	seen := make(map[string]bool)
	for _, k := range append([]string{dev.AgeRecipient, envRecip}, trustedPeers...) {
		t := strings.TrimSpace(k)
		if t != "" && !seen[t] {
			seen[t] = true
			ring = append(ring, t)
		}
	}
	return ring, nil
}

func isEncryptedShelfBlob(b []byte) bool {
	return bytes.HasPrefix(b, []byte(ageSlotsEnvelopeMagic)) || bytes.HasPrefix(b, []byte("age-encryption.org/"))
}

// PushEncryptedSnapshot uploads a pre-encrypted PQ .gmshelf bundle and tiny manifest index JSON
// to the user's private GitHub vault repository. Refuses plaintext payloads or public repos.
func (c *GitHubVaultClient) PushEncryptedSnapshot(ctx context.Context, owner, token string, manifest ShelfManifest, cipherBytes []byte) error {
	if !isEncryptedShelfBlob(cipherBytes) {
		return errors.New("SECURITY BLOCK: refusing to upload unencrypted snapshot to GitHub vault")
	}
	if len(cipherBytes) > maxGitHubVaultPayloadBytes {
		return fmt.Errorf("snapshot exceeds %d MiB GitHub Vault limit (%d bytes)", maxGitHubVaultPayloadBytes/(1024*1024), len(cipherBytes))
	}
	login, err := c.EnsurePrivateVaultRepo(ctx, owner, token)
	if err != nil {
		return err
	}
	slotKey := sanitizeGitHubVaultSegment(manifest.RepoFingerprint) + "--" + sanitizeGitHubVaultSegment(manifest.DeviceID)
	snapRel := fmt.Sprintf("snapshots/%s.gmshelf", slotKey)
	manRel := fmt.Sprintf("manifests/%s.json", slotKey)

	if err := c.putFileContents(ctx, login, snapRel, token, fmt.Sprintf("sync(shelf): %s #%s from %s", manifest.RepoName, manifest.SnapshotID, manifest.DeviceName), cipherBytes, ""); err != nil {
		return err
	}
	blobMeta := GitHubVaultManifestBlob{
		Manifest:     manifest,
		SnapshotPath: snapRel,
		SizeBytes:    int64(len(cipherBytes)),
	}
	manBytes, _ := json.MarshalIndent(blobMeta, "", "  ")
	return c.putFileContents(ctx, login, manRel, token, fmt.Sprintf("sync(manifest): %s #%s", manifest.RepoName, manifest.SnapshotID), manBytes, "")
}

// ListIncomingSnapshots reads fast manifest index JSONs from <owner>/gitmultiverse-sync-vault.
func (c *GitHubVaultClient) ListIncomingSnapshots(ctx context.Context, owner, token, currentDeviceID, accName, accUser string) ([]GitHubVaultSnapshotSummary, error) {
	exists, login, err := c.CheckPrivateVaultRepo(ctx, owner, token)
	if err != nil || !exists {
		return nil, err
	}
	items, err := c.listFolderContents(ctx, login, "manifests", token)
	if err != nil {
		return nil, err
	}
	var manItems []githubContentsItem
	for _, it := range items {
		if strings.HasSuffix(strings.ToLower(it.Name), ".json") {
			manItems = append(manItems, it)
		}
	}
	outSlots := make([]*GitHubVaultSnapshotSummary, len(manItems))
	if len(manItems) > 0 {
		jobs := make(chan int, len(manItems))
		workers := 4
		if len(manItems) < workers {
			workers = len(manItems)
		}
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					it := manItems[idx]
					_, raw, ok, gErr := c.getFileContents(ctx, login, "manifests/"+it.Name, token)
					if gErr != nil || !ok {
						continue
					}
					var meta GitHubVaultManifestBlob
					if json.Unmarshal(raw, &meta) != nil || meta.SnapshotPath == "" {
						continue
					}
					if _, vErr := ValidateSafeGitHubVaultSubpath(meta.SnapshotPath); vErr != nil {
						continue
					}
					outSlots[idx] = &GitHubVaultSnapshotSummary{
						AccountName:     accName,
						AccountUsername: login,
						SnapshotPath:    meta.SnapshotPath,
						Manifest:        meta.Manifest,
						SizeBytes:       meta.SizeBytes,
						FromOtherDevice: currentDeviceID == "" || meta.Manifest.DeviceID != currentDeviceID,
					}
				}
			}()
		}
		for i := range manItems {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}
	out := make([]GitHubVaultSnapshotSummary, 0, len(manItems))
	for _, slot := range outSlots {
		if slot != nil {
			out = append(out, *slot)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Manifest.CreatedAt.After(out[j].Manifest.CreatedAt)
	})
	return out, nil
}

// DownloadSnapshotBytes securely fetches encrypted .gmshelf bytes from the verified private vault.
func (c *GitHubVaultClient) DownloadSnapshotBytes(ctx context.Context, owner, token, snapshotPath string) ([]byte, error) {
	exists, login, err := c.CheckPrivateVaultRepo(ctx, owner, token)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("%s/%s does not exist on GitHub", login, GitHubVaultRepoName)
	}
	safeRel, err := ValidateSafeGitHubVaultSubpath(snapshotPath)
	if err != nil {
		return nil, err
	}
	_, raw, found, err := c.getFileContents(ctx, login, safeRel, token)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("snapshot %s not found in %s/%s", safeRel, login, GitHubVaultRepoName)
	}
	if !isEncryptedShelfBlob(raw) {
		return nil, fmt.Errorf("SECURITY BLOCK: downloaded %s is not a valid age/GMSV1-encrypted .gmshelf payload", safeRel)
	}
	return raw, nil
}

func resolveGitHubTokenForAccount(ctx context.Context, db *gorm.DB, acc *models.Account) string {
	if acc == nil {
		return ""
	}
	if db != nil {
		if tok, err := GetPAT(db, ctx, acc.ID); err == nil && strings.TrimSpace(tok) != "" {
			return strings.TrimSpace(tok)
		}
	}
	if acc.Username != "" {
		if tok, err := ImportGHTokenForAccount(acc.Username); err == nil && strings.TrimSpace(tok) != "" {
			return strings.TrimSpace(tok)
		}
	}
	return ""
}

func resolveAllGitHubTokensForVaultCleanup(ctx context.Context, db *gorm.DB, userID uuid.UUID) []githubSyncAccountCreds {
	if db == nil {
		return nil
	}
	accounts, err := repository.NewAccountRepository(db).FindByUserID(ctx, userID)
	if err != nil {
		return nil
	}
	var out []githubSyncAccountCreds
	for _, acc := range accounts {
		if !strings.EqualFold(acc.Provider, models.ProviderGitHub) {
			continue
		}
		tok := resolveGitHubTokenForAccount(ctx, db, &acc)
		if tok == "" {
			continue
		}
		user := strings.TrimSpace(acc.Username)
		if user == "" {
			user = strings.TrimSpace(acc.Name)
		}
		out = append(out, githubSyncAccountCreds{
			Account:  acc,
			Username: user,
			Token:    tok,
		})
	}
	return out
}

func resolveAllGitHubSyncCredentials(ctx context.Context, db *gorm.DB, userID uuid.UUID, preferredAccount string) []githubSyncAccountCreds {
	if db == nil {
		return nil
	}
	accounts, err := repository.NewAccountRepository(db).FindByUserID(ctx, userID)
	if err != nil {
		return nil
	}
	pref := strings.TrimSpace(preferredAccount)
	var out []githubSyncAccountCreds
	for _, acc := range accounts {
		if !strings.EqualFold(acc.Provider, models.ProviderGitHub) {
			continue
		}
		if pref != "" && !strings.EqualFold(acc.Name, pref) && !strings.EqualFold(acc.Username, pref) && !strings.EqualFold(acc.Email, pref) {
			continue
		}
		tok := resolveGitHubTokenForAccount(ctx, db, &acc)
		if tok == "" {
			continue
		}
		user := strings.TrimSpace(acc.Username)
		if user == "" {
			user = strings.TrimSpace(acc.Name)
		}
		out = append(out, githubSyncAccountCreds{
			Account:  acc,
			Username: user,
			Token:    tok,
		})
	}
	if len(out) <= 1 || pref != "" {
		return out
	}
	// Never spray device keys across secondary/client GitHub accounts when no explicit account was chosen:
	// stick strictly to the single default GitHub account.
	for _, cand := range out {
		if cand.Account.IsDefault {
			return []githubSyncAccountCreds{cand}
		}
	}
	return []githubSyncAccountCreds{out[0]}
}

func resolveGitHubSyncCredentialForRepo(ctx context.Context, db *gorm.DB, userID uuid.UUID, repoDir, preferredAccount string) (*githubSyncAccountCreds, error) {
	if db == nil {
		return nil, errors.New("database is required for GitHub vault sync")
	}
	all := resolveAllGitHubSyncCredentials(ctx, db, userID, "")
	if len(all) == 0 {
		return nil, errors.New("no authenticated GitHub account with stored token found (sign in via 'gitm auth login')")
	}
	matchAccount := func(target string) *githubSyncAccountCreds {
		t := strings.TrimSpace(target)
		if t == "" {
			return nil
		}
		for i := range all {
			if strings.EqualFold(all[i].Account.Name, t) ||
				strings.EqualFold(all[i].Username, t) ||
				strings.EqualFold(all[i].Account.Email, t) {
				c := all[i]
				return &c
			}
		}
		return nil
	}

	if pref := strings.TrimSpace(preferredAccount); pref != "" {
		if m := matchAccount(pref); m != nil {
			return m, nil
		}
		return nil, fmt.Errorf("configured GitHub sync account %q has no active token", pref)
	}

	if strings.TrimSpace(repoDir) != "" {
		if insp, iErr := InspectRepoConfig(db, ctx, userID, repoDir); iErr == nil && insp != nil {
			if m := matchAccount(insp.ActiveAccount); m != nil {
				return m, nil
			}
			if m := matchAccount(insp.MatchedAccount); m != nil {
				return m, nil
			}
			if m := matchAccount(insp.EffectiveEmail); m != nil {
				return m, nil
			}
			if insp.ActiveAccount != "" {
				return nil, fmt.Errorf("repo account %q has no authenticated GitHub token for private vault sync", insp.ActiveAccount)
			}
		}
	}

	for i := range all {
		if all[i].Account.IsDefault {
			c := all[i]
			return &c, nil
		}
	}
	c := all[0]
	return &c, nil
}

// SyncGitHubDeviceRing registers the current machine's public PQ age keys across all signed-in
// GitHub accounts (or a specific account) and caches peer device keys locally for auto-encryption.
func SyncGitHubDeviceRing(ctx context.Context, db *gorm.DB, userID uuid.UUID, preferredAccount string) ([]string, error) {
	creds := resolveAllGitHubSyncCredentials(ctx, db, userID, preferredAccount)
	if len(creds) == 0 {
		return nil, errors.New("no authenticated GitHub account available for device ring sync")
	}
	client := newGitHubVaultClient()
	var merged []string
	seen := make(map[string]bool)
	var firstErr error
	for _, cr := range creds {
		keys, err := client.SyncDevicePublicKeyRing(ctx, cr.Username, cr.Token)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, k := range keys {
			if !seen[k] {
				seen[k] = true
				merged = append(merged, k)
			}
		}
	}
	if len(merged) == 0 && firstErr != nil {
		return nil, firstErr
	}
	// ReconcileGitHubVaultDevices already caches strictly trusted, non-revoked keys.
	return merged, nil
}

// ListGitHubVaultSnapshots discovers encrypted workspace snapshots uploaded from your other devices,
// matching them by RepoFingerprint against local workspace & watched checkouts for 1-click resume.
func ListGitHubVaultSnapshots(ctx context.Context, db *gorm.DB, userID uuid.UUID, cfg SyncConfig) ([]GitHubVaultSnapshotSummary, error) {
	return ListGitHubVaultSnapshotsWithLocalMatch(ctx, db, userID, cfg, nil)
}

// ListGitHubVaultSnapshotsWithLocalMatch populates LocalMatchPath/LocalMatchBranch against extra local roots.
func ListGitHubVaultSnapshotsWithLocalMatch(ctx context.Context, db *gorm.DB, userID uuid.UUID, cfg SyncConfig, extraRoots []string) ([]GitHubVaultSnapshotSummary, error) {
	// Strict Opt-In Privacy Guard: never touch GitHub or register devices remotely while Sync is paused or local-only.
	if cfg.Policy != RoutingPolicyAuto && cfg.Policy != RoutingPolicyGitHub {
		return nil, nil
	}
	creds := resolveAllGitHubSyncCredentials(ctx, db, userID, cfg.GitHubAccount)
	if len(creds) == 0 {
		return nil, nil
	}
	dev, err := EnsureDeviceIdentity()
	if err != nil {
		return nil, err
	}
	client := newGitHubVaultClient()
	// Also refresh device ring opportunistically so new laptops discover peers quickly
	_, _ = SyncGitHubDeviceRing(ctx, db, userID, cfg.GitHubAccount)

	var all []GitHubVaultSnapshotSummary
	for _, cr := range creds {
		items, lErr := client.ListIncomingSnapshots(ctx, cr.Username, cr.Token, dev.DeviceID, cr.Account.Name, cr.Username)
		if lErr != nil {
			continue
		}
		all = append(all, items...)
	}
	if len(all) > 0 {
		annotateSnapshotsWithLocalMatches(all, cfg, extraRoots)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].Manifest.CreatedAt.After(all[j].Manifest.CreatedAt)
	})
	return all, nil
}

func annotateSnapshotsWithLocalMatches(items []GitHubVaultSnapshotSummary, cfg SyncConfig, extraRoots []string) {
	type localCheckout struct {
		path   string
		branch string
	}
	candidatePaths := make([]string, 0, len(cfg.WatchedRepos)+8)
	candidatePaths = append(candidatePaths, cfg.WatchedRepos...)
	var searchRoots []string
	searchRoots = append(searchRoots, extraRoots...)
	searchRoots = append(searchRoots, ResolveDefaultWorkspaceRoots()...)
	if len(searchRoots) > 0 {
		candidatePaths = append(candidatePaths, collectGitRepoPaths(context.Background(), searchRoots, 5, 10000)...)
	}
	byFingerprint := make(map[string]localCheckout)
	seen := make(map[string]bool)
	for _, p := range candidatePaths {
		root, ok := pkgGit.ResolveGitWorktreeRoot(p)
		if !ok {
			continue
		}
		key := normalizeWatchedRepoKey(root)
		if seen[key] {
			continue
		}
		seen[key] = true
		fp := computeRepoFingerprint(root)
		if fp == "" {
			continue
		}
		br := ""
		if bOut, bErr := pkgGit.SafeReadOnly(root, "symbolic-ref", "--short", "-q", "HEAD").Output(); bErr == nil {
			br = strings.TrimSpace(string(bOut))
		}
		byFingerprint[fp] = localCheckout{path: root, branch: br}
	}
	for i := range items {
		fp := strings.TrimSpace(items[i].Manifest.RepoFingerprint)
		if fp == "" {
			continue
		}
		if match, ok := byFingerprint[fp]; ok {
			items[i].LocalMatchPath = match.path
			items[i].LocalMatchBranch = match.branch
		}
	}
}

// PullGitHubVaultSnapshot downloads, decrypts, and previews/applies a snapshot from GitHub Private Vault.
func PullGitHubVaultSnapshot(ctx context.Context, db *gorm.DB, userID uuid.UUID, accountName, snapshotPath, targetDir, passphrase string, opts ShelfImportOptions) (*ShelfImportResult, error) {
	cfg := LoadSyncConfig()
	if cfg.Policy == RoutingPolicyLANOnly {
		return nil, errors.New("strict NDA policy (lan-only): GitHub Vault pull is disabled")
	}
	if err := ValidatePullTargetAgainstWorkspace(ctx, db, userID, targetDir, models.SyncRouteGitHubVault, accountName); err != nil {
		return nil, err
	}
	cr, err := resolveGitHubSyncCredentialForRepo(ctx, db, userID, targetDir, accountName)
	if err != nil {
		return nil, err
	}
	client := newGitHubVaultClient()
	cipherBytes, err := client.DownloadSnapshotBytes(ctx, cr.Username, cr.Token, snapshotPath)
	if err != nil {
		return nil, err
	}
	impRes, impErr := ApplyEncryptedShelfBytesWithOptions(ctx, db, userID, cipherBytes, targetDir, passphrase, opts)
	if db != nil && impRes != nil && opts.ApplyWorktree {
		status := models.TransferStatusCompleted
		if impRes.HasConflict {
			status = models.TransferStatusConflicted
		}
		var wsIDPtr *uuid.UUID
		if ctxRes, rErr := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: targetDir}); rErr == nil && ctxRes != nil && ctxRes.Workspace != nil {
			id := ctxRes.Workspace.ID
			wsIDPtr = &id
		}
		if tx := StartSyncTransferSession(ctx, db, wsIDPtr, targetDir, impRes.Manifest, models.TransferDirInbound, models.SyncRouteGitHubVault, snapshotPath, cipherBytes); tx != nil {
			AdvanceSyncTransferSession(ctx, db, tx, int64(len(cipherBytes)), status, impRes.ConflictDetail)
		}
	}
	return impRes, impErr
}

func computeRepoSyncDigest(repoDir string, includeEnv bool) string {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return ""
	}
	h := sha256.New()
	if headOut, err := pkgGit.SafeReadOnly(root, "rev-parse", "HEAD").Output(); err == nil {
		h.Write(bytes.TrimSpace(headOut))
	}
	if brOut, err := pkgGit.SafeReadOnly(root, "symbolic-ref", "--short", "-q", "HEAD").Output(); err == nil {
		h.Write(bytes.TrimSpace(brOut))
	}
	if stOut, err := pkgGit.SafeReadOnly(root, "status", "--porcelain", "-uall").Output(); err == nil {
		h.Write(stOut)
	}
	if includeEnv {
		for name, content := range collectSafePlaintextEnvFiles(root) {
			_, _ = fmt.Fprintf(h, "\x00%s=%s", name, content)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func loadSyncDigestCache() map[string]string {
	dir, err := shelfConfigDir()
	if err != nil {
		return map[string]string{}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "sync_digests.json"))
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func saveSyncDigestCache(cache map[string]string) {
	dir, err := shelfConfigDir()
	if err != nil {
		return
	}
	b, _ := json.MarshalIndent(cache, "", "  ")
	_ = writePrivateFileAtomic(filepath.Join(dir, "sync_digests.json"), b)
}

func repoHasLocalOrUnpushedState(repoDir string) bool {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return false
	}
	if stOut, err := pkgGit.SafeReadOnly(root, "status", "--porcelain").Output(); err == nil && len(bytes.TrimSpace(stOut)) > 0 {
		return true
	}
	if aheadOut, err := pkgGit.SafeReadOnly(root, "rev-list", "--count", "@{u}..HEAD").Output(); err == nil && strings.TrimSpace(string(aheadOut)) != "0" {
		return true
	}
	// If no upstream remote exists yet at all, repo lives ONLY on this machine!
	if pkgGit.SafeReadOnly(root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}").Run() != nil {
		return true
	}
	return false
}

// AutoSyncWatchedRepos checks each active repo with local-only/unpushed changes and automatically
// syncs modified snapshots via Adaptive Smart Routing (LAN -> GitHub Private Vault -> Sync Folder).
func AutoSyncWatchedRepos(ctx context.Context, db *gorm.DB, userID uuid.UUID, repoPaths []string, force bool) (*AutoSyncRunSummary, error) {
	cfg := LoadSyncConfig()
	if cfg.Policy == RoutingPolicyPaused || !strings.EqualFold(strings.TrimSpace(cfg.SyncScope), "selected") || len(cfg.WatchedRepos) == 0 {
		return &AutoSyncRunSummary{}, nil
	}
	var devRing []string
	if cfg.Policy == RoutingPolicyAuto || cfg.Policy == RoutingPolicyGitHub {
		devRing, _ = SyncGitHubDeviceRing(ctx, db, userID, cfg.GitHubAccount)
	}
	githubVaultStateMu.Lock()
	cache := loadSyncDigestCache()
	githubVaultStateMu.Unlock()

	summary := &AutoSyncRunSummary{DeviceCount: len(devRing)}
	for _, repoPath := range repoPaths {
		root, ok := pkgGit.ResolveGitWorktreeRoot(repoPath)
		if !ok {
			continue
		}
		if !IsRepoWatchedForSync(cfg, root) {
			summary.SkippedRepos = append(summary.SkippedRepos, filepath.Base(root))
			continue
		}
		if !force && !repoHasLocalOrUnpushedState(root) {
			summary.SkippedRepos = append(summary.SkippedRepos, filepath.Base(root))
			continue
		}
		fp := computeRepoFingerprint(root)
		digest := computeRepoSyncDigest(root, cfg.AutoIncludeEnv) + "|" + cfg.Policy
		if !force && fp != "" && cache[fp] == digest {
			summary.SkippedRepos = append(summary.SkippedRepos, filepath.Base(root))
			continue
		}
		res, sErr := RouteSmartSync(ctx, ShelfExportOptions{
			RepoDir:    root,
			IncludeEnv: cfg.AutoIncludeEnv,
			DB:         db,
			UserID:     userID,
		}, cfg, "")
		if sErr != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", filepath.Base(root), sErr))
			continue
		}
		summary.SyncedRepos = append(summary.SyncedRepos, *res)
		if fp != "" {
			githubVaultStateMu.Lock()
			cache[fp] = digest
			saveSyncDigestCache(cache)
			githubVaultStateMu.Unlock()
		}
	}
	if cfg.Policy == RoutingPolicyAuto || cfg.Policy == RoutingPolicyGitHub {
		if incoming, iErr := ListGitHubVaultSnapshots(ctx, db, userID, cfg); iErr == nil {
			summary.Incoming = incoming
		}
	}
	return summary, nil
}

const autoCommitSyncDebounceWindow = 2 * time.Second

func isRebaseOperationInProgress(repoRoot string) bool {
	gdOut, err := pkgGit.SafeReadOnly(repoRoot, "rev-parse", "--git-dir").Output()
	if err != nil {
		return false
	}
	gitDir := strings.TrimSpace(string(gdOut))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repoRoot, gitDir)
	}
	for _, sub := range []string{"rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD"} {
		if _, sErr := os.Stat(filepath.Join(gitDir, sub)); sErr == nil {
			return true
		}
	}
	return false
}

func loadSyncDebounceMap() map[string]int64 {
	dir, err := shelfConfigDir()
	if err != nil {
		return map[string]int64{}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "sync_debounce.json"))
	if err != nil {
		return map[string]int64{}
	}
	out := map[string]int64{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func saveSyncDebounceMap(m map[string]int64) {
	dir, err := shelfConfigDir()
	if err != nil {
		return
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	_ = writePrivateFileAtomic(filepath.Join(dir, "sync_debounce.json"), b)
}

// TriggerAutoOnCommitSync runs a debounced, bounded AutoOnCommit snapshot push for a single committed repo.
// Returns (true, nil) when a snapshot was uploaded, or (false, nil) when paused, unwatched, debounced, or unchanged.
func TriggerAutoOnCommitSync(ctx context.Context, db *gorm.DB, userID uuid.UUID, repoDir string) (bool, error) {
	cfg := LoadSyncConfig()
	if cfg.Policy == RoutingPolicyPaused || !cfg.AutoOnCommit {
		return false, nil
	}
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return false, nil
	}
	if !IsRepoWatchedForSync(cfg, root) {
		return false, nil
	}
	if isRebaseOperationInProgress(root) {
		return false, nil
	}

	debounceKey := normalizeWatchedRepoKey(root)
	nowMs := time.Now().UnixMilli()
	githubVaultStateMu.Lock()
	deb := loadSyncDebounceMap()
	lastMs := deb[debounceKey]
	if nowMs-lastMs < autoCommitSyncDebounceWindow.Milliseconds() {
		githubVaultStateMu.Unlock()
		return false, nil
	}
	deb[debounceKey] = nowMs
	saveSyncDebounceMap(deb)
	githubVaultStateMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	syncCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sum, err := AutoSyncWatchedRepos(syncCtx, db, userID, []string{root}, false)
	if err != nil {
		return false, err
	}
	if sum != nil && len(sum.Errors) > 0 && len(sum.SyncedRepos) == 0 {
		return false, errors.New(sum.Errors[0])
	}
	return sum != nil && len(sum.SyncedRepos) > 0, nil
}
