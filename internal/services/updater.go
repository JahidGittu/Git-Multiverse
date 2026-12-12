package services

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultReleasesAPI = "https://api.github.com/repos/JahidGittu/Git-Multiverse/releases/latest"
	maxManifestBytes   = 2 << 20   // 2 MiB
	maxAssetBytes      = 150 << 20 // 150 MiB
)

// UpdateCheckResult summarizes whether a newer GitMultiverse release is available on GitHub.
type UpdateCheckResult struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
	DownloadURL     string `json:"downloadUrl,omitempty"`
	ChecksumURL     string `json:"checksumUrl,omitempty"`
}

// UpdateApplyResult describes the outcome of downloading and verifying a self-update.
type UpdateApplyResult struct {
	Updated          bool   `json:"updated"`
	OldVersion       string `json:"oldVersion"`
	NewVersion       string `json:"newVersion"`
	InstalledPath    string `json:"installedPath"`
	ChecksumVerified bool   `json:"checksumVerified"`
	Message          string `json:"message"`
}

type githubReleasePayload struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Body    string `json:"body"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

var updateHTTPClient = &http.Client{Timeout: 45 * time.Second}

// CheckForUpdates queries GitHub Releases for the latest stable GitMultiverse release.
func CheckForUpdates(ctx context.Context, currentVersion string) (*UpdateCheckResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	endpoint := os.Getenv("GITM_UPDATE_API_URL")
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultReleasesAPI
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GitMultiverse/"+strings.TrimPrefix(currentVersion, "v"))

	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("update check failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("GitHub releases returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var rel githubReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxManifestBytes)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("invalid release metadata: %w", err)
	}

	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	cur := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	out := &UpdateCheckResult{
		CurrentVersion:  cur,
		LatestVersion:   latest,
		UpdateAvailable: CompareSemver(latest, cur) > 0,
		ReleaseURL:      rel.HTMLURL,
		ReleaseNotes:    strings.TrimSpace(rel.Body),
	}

	var checksumURL string
	for _, asset := range rel.Assets {
		lower := strings.ToLower(asset.Name)
		if lower == "checksums.txt" || strings.HasSuffix(lower, "_checksums.txt") {
			checksumURL = asset.BrowserDownloadURL
		}
		if matchesPlatformDesktopAsset(lower, runtime.GOOS, runtime.GOARCH) && out.DownloadURL == "" {
			out.AssetName = asset.Name
			out.DownloadURL = asset.BrowserDownloadURL
		}
	}
	out.ChecksumURL = checksumURL
	return out, nil
}

func matchesPlatformDesktopAsset(lowerName, goos, goarch string) bool {
	if strings.HasSuffix(lowerName, ".sha256") || strings.Contains(lowerName, "checksum") || strings.HasSuffix(lowerName, ".sig") {
		return false
	}
	switch goos {
	case "windows":
		return strings.Contains(lowerName, "windows") && strings.Contains(lowerName, goarch) && strings.HasSuffix(lowerName, ".exe") && !strings.Contains(lowerName, "cli")
	case "darwin":
		return (strings.Contains(lowerName, "darwin") || strings.Contains(lowerName, "macos")) && (strings.Contains(lowerName, goarch) || strings.Contains(lowerName, "universal")) && strings.HasSuffix(lowerName, ".tar.gz")
	case "linux":
		return strings.Contains(lowerName, "linux") && strings.Contains(lowerName, goarch) && (strings.HasSuffix(lowerName, ".appimage") || strings.HasSuffix(lowerName, ".tar.gz")) && !strings.Contains(lowerName, "cli")
	default:
		return false
	}
}

// PerformSelfUpdate downloads the matching executable asset when checksum verification is available,
// verifies its SHA-256 digest against checksums.txt, and atomically swaps the binary.
func PerformSelfUpdate(ctx context.Context, currentVersion, destBinaryPath string) (*UpdateApplyResult, error) {
	info, err := CheckForUpdates(ctx, currentVersion)
	if err != nil {
		return nil, err
	}
	if !info.UpdateAvailable {
		return &UpdateApplyResult{
			Updated:       false,
			OldVersion:    info.CurrentVersion,
			NewVersion:    info.LatestVersion,
			InstalledPath: destBinaryPath,
			Message:       fmt.Sprintf("Already on latest version (%s).", info.CurrentVersion),
		}, nil
	}
	if info.DownloadURL == "" || info.ChecksumURL == "" {
		return nil, fmt.Errorf("release %s lacks a verifiable asset or checksums.txt — download manually from %s", info.LatestVersion, info.ReleaseURL)
	}
	if runtime.GOOS != "windows" {
		return nil, fmt.Errorf("automated archive extraction update is Windows single-exe only; download %s from %s", info.AssetName, info.ReleaseURL)
	}

	expectedHash, err := fetchAssetChecksum(ctx, info.ChecksumURL, info.AssetName)
	if err != nil {
		return nil, err
	}

	tmpDir := filepath.Dir(destBinaryPath)
	if tmpDir == "" || tmpDir == "." {
		tmpDir = os.TempDir()
	}
	tmpFile, err := os.CreateTemp(tmpDir, "gitm-update-*.tmp")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		_ = tmpFile.Close()
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GitMultiverse/"+info.CurrentVersion)
	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(resp.Body, maxAssetBytes)); err != nil {
		return nil, err
	}
	if err := tmpFile.Close(); err != nil {
		return nil, err
	}
	actualHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	if actualHash != expectedHash {
		return nil, fmt.Errorf("SHA-256 verification failed for %s (got %s, expected %s)", info.AssetName, actualHash, expectedHash)
	}
	_ = os.Chmod(tmpPath, 0755)

	oldPath := destBinaryPath + ".old"
	_ = os.Remove(oldPath)
	if _, statErr := os.Stat(destBinaryPath); statErr == nil {
		if rErr := os.Rename(destBinaryPath, oldPath); rErr != nil {
			return nil, fmt.Errorf("cannot stage current binary for swap: %w", rErr)
		}
	}
	if rErr := os.Rename(tmpPath, destBinaryPath); rErr != nil {
		_ = os.Rename(oldPath, destBinaryPath)
		return nil, fmt.Errorf("failed to activate updated binary: %w", rErr)
	}
	cleanupTmp = false
	_ = os.Remove(oldPath)

	return &UpdateApplyResult{
		Updated:          true,
		OldVersion:       info.CurrentVersion,
		NewVersion:       info.LatestVersion,
		InstalledPath:    destBinaryPath,
		ChecksumVerified: true,
		Message:          fmt.Sprintf("Updated to %s (%s SHA-256 verified). Restart GitMultiverse to finish.", info.LatestVersion, info.AssetName),
	}, nil
}

func fetchAssetChecksum(ctx context.Context, checksumURL, assetName string) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch checksums.txt: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksums.txt returned HTTP %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, maxManifestBytes))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && strings.EqualFold(filepath.Base(fields[1]), assetName) && len(fields[0]) == 64 {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("checksum entry for %s missing in checksums.txt", assetName)
}

// CompareSemver compares two semantic version strings (ignoring leading 'v' and pre-release suffixes).
// Returns 1 if a > b, -1 if a < b, 0 if equal.
func CompareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if dash := strings.IndexByte(v, '-'); dash >= 0 {
		v = v[:dash]
	}
	if plus := strings.IndexByte(v, '+'); plus >= 0 {
		v = v[:plus]
	}
	segs := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(segs); i++ {
		n, err := strconv.Atoi(segs[i])
		if err == nil && n >= 0 {
			out[i] = n
		}
	}
	return out
}
