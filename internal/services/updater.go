package services

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// UpdateTargetKind distinguishes Desktop GUI installer updates from CLI (`gitm`) binary updates.
type UpdateTargetKind string

const (
	UpdateTargetDesktop UpdateTargetKind = "desktop"
	UpdateTargetCLI     UpdateTargetKind = "cli"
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
	VerifiedSHA256   string `json:"verifiedSha256,omitempty"`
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

// CheckForUpdates queries GitHub Releases for the latest stable GitMultiverse Desktop release.
func CheckForUpdates(ctx context.Context, currentVersion string) (*UpdateCheckResult, error) {
	return CheckForUpdatesForTarget(ctx, currentVersion, UpdateTargetDesktop)
}

// CheckForUpdatesForTarget queries GitHub Releases and selects strictly the asset matching target (Desktop vs CLI).
func CheckForUpdatesForTarget(ctx context.Context, currentVersion string, target UpdateTargetKind) (*UpdateCheckResult, error) {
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
	if ghTok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); ghTok != "" {
		req.Header.Set("Authorization", "Bearer "+ghTok)
	}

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
		matched := false
		if target == UpdateTargetCLI {
			matched = matchesPlatformCLIAsset(lower, runtime.GOOS, runtime.GOARCH)
		} else {
			matched = matchesPlatformDesktopAsset(lower, runtime.GOOS, runtime.GOARCH)
		}
		if matched && out.DownloadURL == "" {
			out.AssetName = asset.Name
			out.DownloadURL = asset.BrowserDownloadURL
		}
	}
	out.ChecksumURL = checksumURL
	return out, nil
}

// matchesPlatformCLIAsset strictly matches CLI release archives from .goreleaser.yml
// (e.g. GitMultiverse-Windows-amd64-2.5.2.zip or gitm-windows-amd64.zip), NEVER Desktop .exe installers.
func matchesPlatformCLIAsset(lowerName, goos, goarch string) bool {
	if strings.HasSuffix(lowerName, ".sha256") || strings.Contains(lowerName, "checksum") || strings.HasSuffix(lowerName, ".sig") || strings.Contains(lowerName, "desktop") {
		return false
	}
	switch goos {
	case "windows":
		return strings.Contains(lowerName, "windows") && strings.Contains(lowerName, goarch) && strings.HasSuffix(lowerName, ".zip")
	case "darwin":
		return (strings.Contains(lowerName, "darwin") || strings.Contains(lowerName, "macos")) && strings.Contains(lowerName, goarch) && strings.HasSuffix(lowerName, ".tar.gz")
	case "linux":
		return strings.Contains(lowerName, "linux") && strings.Contains(lowerName, goarch) && strings.HasSuffix(lowerName, ".tar.gz")
	default:
		return false
	}
}

func matchesPlatformDesktopAsset(lowerName, goos, goarch string) bool {
	if strings.HasSuffix(lowerName, ".sha256") || strings.Contains(lowerName, "checksum") || strings.HasSuffix(lowerName, ".sig") {
		return false
	}
	switch goos {
	case "windows":
		return strings.Contains(lowerName, "windows") && strings.Contains(lowerName, goarch) && strings.HasSuffix(lowerName, ".exe") && !strings.Contains(lowerName, "cli") && !strings.HasPrefix(lowerName, "gitm")
	case "darwin":
		return (strings.Contains(lowerName, "darwin") || strings.Contains(lowerName, "macos")) && (strings.Contains(lowerName, goarch) || strings.Contains(lowerName, "universal")) && strings.HasSuffix(lowerName, ".tar.gz")
	case "linux":
		return strings.Contains(lowerName, "linux") && strings.Contains(lowerName, goarch) && (strings.HasSuffix(lowerName, ".appimage") || strings.HasSuffix(lowerName, ".tar.gz")) && !strings.Contains(lowerName, "cli")
	default:
		return false
	}
}

// PerformSelfUpdate downloads and swaps the Desktop GUI executable on Windows.
func PerformSelfUpdate(ctx context.Context, currentVersion, destBinaryPath string) (*UpdateApplyResult, error) {
	return performVerifiedUpdate(ctx, currentVersion, destBinaryPath, UpdateTargetDesktop)
}

// PerformCLISelfUpdate strictly downloads the CLI archive for the current OS/arch, verifies SHA-256
// against checksums.txt, extracts ONLY the `gitm` binary, pre-flights `<staged> --version` to prove
// it is the CLI binary, and atomically replaces destBinaryPath using a PID-scoped `.old.<pid>` backup.
func PerformCLISelfUpdate(ctx context.Context, currentVersion, destBinaryPath string) (*UpdateApplyResult, error) {
	return performVerifiedUpdate(ctx, currentVersion, destBinaryPath, UpdateTargetCLI)
}

func performVerifiedUpdate(ctx context.Context, currentVersion, destBinaryPath string, target UpdateTargetKind) (*UpdateApplyResult, error) {
	info, err := CheckForUpdatesForTarget(ctx, currentVersion, target)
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
		return nil, fmt.Errorf("release %s lacks a verifiable %s asset or checksums.txt — download manually from %s", info.LatestVersion, target, info.ReleaseURL)
	}
	if target == UpdateTargetDesktop && runtime.GOOS != "windows" {
		return nil, fmt.Errorf("automated desktop update is Windows single-exe only; download %s from %s", info.AssetName, info.ReleaseURL)
	}

	expectedHash, err := fetchAssetChecksum(ctx, info.ChecksumURL, info.AssetName)
	if err != nil {
		return nil, err
	}

	tmpDir := filepath.Dir(destBinaryPath)
	if tmpDir == "" || tmpDir == "." {
		tmpDir = os.TempDir()
	}
	dlFile, err := os.CreateTemp(tmpDir, "gitm-update-dl-*.tmp")
	if err != nil {
		return nil, err
	}
	dlPath := dlFile.Name()
	defer func() {
		_ = dlFile.Close()
		_ = os.Remove(dlPath)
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
	if _, err := io.Copy(io.MultiWriter(dlFile, hasher), io.LimitReader(resp.Body, maxAssetBytes)); err != nil {
		return nil, err
	}
	if err := dlFile.Close(); err != nil {
		return nil, err
	}
	actualHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	if actualHash != expectedHash {
		return nil, fmt.Errorf("SHA-256 verification failed for %s (got %s, expected %s)", info.AssetName, actualHash, expectedHash)
	}

	// Stage the extracted (for CLI archive) or raw (for Desktop .exe) replacement binary at destBinaryPath + ".new"
	stagedPath := destBinaryPath + ".new"
	_ = os.Remove(stagedPath)
	cleanupStaged := true
	defer func() {
		if cleanupStaged {
			_ = os.Remove(stagedPath)
		}
	}()

	if target == UpdateTargetCLI {
		wantBin := "gitm"
		if runtime.GOOS == "windows" {
			wantBin = "gitm.exe"
		}
		if strings.HasSuffix(strings.ToLower(info.AssetName), ".zip") {
			if err := extractSingleBinaryFromZip(dlPath, wantBin, stagedPath); err != nil {
				return nil, fmt.Errorf("extract %s from %s: %w", wantBin, info.AssetName, err)
			}
		} else if strings.HasSuffix(strings.ToLower(info.AssetName), ".tar.gz") {
			if err := extractSingleBinaryFromTarGz(dlPath, wantBin, stagedPath); err != nil {
				return nil, fmt.Errorf("extract %s from %s: %w", wantBin, info.AssetName, err)
			}
		} else {
			return nil, fmt.Errorf("refusing unsupported CLI asset format %q (expected .zip or .tar.gz)", info.AssetName)
		}
		_ = os.Chmod(stagedPath, 0755)

		// T3-2: Pre-flight verification — run `<staged> --version` and require CLI identification!
		if err := verifyStagedCLIBinary(ctx, stagedPath); err != nil {
			return nil, err
		}
	} else {
		// Copy verified desktop executable into stagedPath
		if err := copyFileExact(dlPath, stagedPath, 0755); err != nil {
			return nil, err
		}
	}

	// T3-3: Safe PID-scoped swap + rollback + stale `.old.*` cleanup
	cleanupStaleOldBinaries(destBinaryPath)
	oldPath := fmt.Sprintf("%s.old.%d", destBinaryPath, os.Getpid())
	_ = os.Remove(oldPath)
	hadExisting := false
	if _, statErr := os.Stat(destBinaryPath); statErr == nil {
		hadExisting = true
		if rErr := os.Rename(destBinaryPath, oldPath); rErr != nil {
			return nil, fmt.Errorf("cannot stage current binary for swap: %w", rErr)
		}
	}
	if rErr := os.Rename(stagedPath, destBinaryPath); rErr != nil {
		if hadExisting {
			_ = os.Rename(oldPath, destBinaryPath)
		}
		return nil, fmt.Errorf("failed to activate updated binary: %w", rErr)
	}
	cleanupStaged = false
	_ = os.Remove(oldPath) // Best-effort; on Windows running exe may remain until next startup cleanup

	return &UpdateApplyResult{
		Updated:          true,
		OldVersion:       info.CurrentVersion,
		NewVersion:       info.LatestVersion,
		InstalledPath:    destBinaryPath,
		ChecksumVerified: true,
		VerifiedSHA256:   actualHash,
		Message:          fmt.Sprintf("Updated to v%s (%s · SHA-256 %s verified).", info.LatestVersion, info.AssetName, actualHash[:16]),
	}, nil
}

func verifyStagedCLIBinary(ctx context.Context, stagedPath string) error {
	// Allow headroom on Windows where Defender/SmartScreen inspects newly extracted PE binaries.
	vCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(vCtx, stagedPath, "--version")
	cmd.Env = append(os.Environ(), "GITM_NONINTERACTIVE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if vCtx.Err() != nil {
			return fmt.Errorf("pre-flight check failed: timed out waiting for '--version' (%w)", vCtx.Err())
		}
		return fmt.Errorf("pre-flight check failed: downloaded binary rejected '--version' (%v): %s", err, strings.TrimSpace(string(out)))
	}
	low := strings.ToLower(strings.TrimSpace(string(out)))
	if !strings.Contains(low, "gitm") {
		return fmt.Errorf("pre-flight check failed: downloaded binary is not the gitm CLI (got %q)", strings.TrimSpace(string(out)))
	}
	return nil
}

func extractSingleBinaryFromZip(zipPath, targetName, destPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Base(f.Name), targetName) {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer func() { _ = rc.Close() }()
			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, io.LimitReader(rc, maxAssetBytes))
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		}
	}
	return fmt.Errorf("binary %q not found inside archive", targetName)
}

func extractSingleBinaryFromTarGz(tgzPath, targetName, destPath string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gr.Close() }()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && strings.EqualFold(filepath.Base(hdr.Name), targetName) {
			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, io.LimitReader(tr, maxAssetBytes))
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		}
	}
	return fmt.Errorf("binary %q not found inside tar.gz archive", targetName)
}

func copyFileExact(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func cleanupStaleOldBinaries(destBinaryPath string) {
	matches, _ := filepath.Glob(destBinaryPath + ".old.*")
	for _, m := range matches {
		_ = os.Remove(m)
	}
	_ = os.Remove(destBinaryPath + ".old")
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
