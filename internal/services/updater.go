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
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// UpdateTargetKind distinguishes Desktop GUI installer updates from CLI (`gitm`) binary updates.
type UpdateTargetKind string

const (
	UpdateTargetDesktop UpdateTargetKind = "desktop"
	UpdateTargetCLI     UpdateTargetKind = "cli"
)

const (
	defaultReleasesAPI    = "https://api.github.com/repos/JahidGittu/Git-Multiverse/releases/latest"
	defaultWebLatestURL   = "https://github.com/JahidGittu/Git-Multiverse/releases/latest"
	defaultWebReleasesURL = "https://github.com/JahidGittu/Git-Multiverse/releases"
	maxManifestBytes      = 2 << 20   // 2 MiB
	maxAssetBytes         = 150 << 20 // 150 MiB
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

// DesktopUpdateState tracks VS Code-style in-app background download & staged restart readiness.
type DesktopUpdateState struct {
	State                string `json:"state"` // idle | checking | available | downloading | ready | installing | error
	CurrentVersion       string `json:"currentVersion"`
	LatestVersion        string `json:"latestVersion"`
	UpdateAvailable      bool   `json:"updateAvailable"`
	SupportsInAppInstall bool   `json:"supportsInAppInstall"`
	AssetName            string `json:"assetName,omitempty"`
	DownloadURL          string `json:"downloadUrl,omitempty"`
	ReleaseURL           string `json:"releaseUrl,omitempty"`
	ReleaseNotes         string `json:"releaseNotes,omitempty"`
	BytesDownloaded      int64  `json:"bytesDownloaded,omitempty"`
	TotalBytes           int64  `json:"totalBytes,omitempty"`
	Percent              int    `json:"percent,omitempty"`
	VerifiedSHA256       string `json:"verifiedSha256,omitempty"`
	ErrorMessage         string `json:"errorMessage,omitempty"`
	Message              string `json:"message,omitempty"`
}

type stagedDesktopUpdateMeta struct {
	Version      string `json:"version"`
	SHA256       string `json:"sha256"`
	AssetName    string `json:"assetName"`
	DownloadedAt string `json:"downloadedAt"`
}

var (
	desktopUpdateMu    sync.Mutex
	desktopUpdateState DesktopUpdateState
)

func desktopStagedPath(destBinaryPath string) string {
	return filepath.Clean(destBinaryPath + ".staged")
}

func desktopStagedMetaPath(destBinaryPath string) string {
	return filepath.Clean(destBinaryPath + ".staged.meta.json")
}

func supportsInAppDesktopSwap() bool {
	return runtime.GOOS == "windows"
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return strings.ToLower(hex.EncodeToString(h.Sum(nil))), nil
}

func isValidWindowsPEFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.Size() < 1024 {
		return false
	}
	var hdr [2]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return false
	}
	return hdr[0] == 'M' && hdr[1] == 'Z'
}

func readValidStagedMeta(currentVersion, destBinaryPath string) (*stagedDesktopUpdateMeta, string, bool) {
	if strings.TrimSpace(destBinaryPath) == "" {
		return nil, "", false
	}
	stagedPath := desktopStagedPath(destBinaryPath)
	metaPath := desktopStagedMetaPath(destBinaryPath)
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, "", false
	}
	var meta stagedDesktopUpdateMeta
	if json.Unmarshal(raw, &meta) != nil || strings.TrimSpace(meta.Version) == "" || len(meta.SHA256) != 64 {
		return nil, "", false
	}
	if CompareSemver(meta.Version, currentVersion) <= 0 {
		// Already running target or newer version -> discard stale stage files
		_ = os.Remove(stagedPath)
		_ = os.Remove(metaPath)
		return nil, "", false
	}
	actual, err := fileSHA256Hex(stagedPath)
	if err != nil || actual != strings.ToLower(strings.TrimSpace(meta.SHA256)) {
		return nil, "", false
	}
	return &meta, stagedPath, true
}

// GetDesktopUpdateState returns the live VS Code-style updater snapshot for header pill & System view.
func GetDesktopUpdateState(currentVersion, exePath string) DesktopUpdateState {
	curClean := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	desktopUpdateMu.Lock()
	st := desktopUpdateState
	desktopUpdateMu.Unlock()

	if st.State == "" {
		st = DesktopUpdateState{
			State:                "idle",
			CurrentVersion:       curClean,
			SupportsInAppInstall: supportsInAppDesktopSwap(),
		}
	}
	st.CurrentVersion = curClean
	st.SupportsInAppInstall = supportsInAppDesktopSwap()

	if st.State != "downloading" && st.State != "installing" {
		if meta, _, ok := readValidStagedMeta(curClean, exePath); ok {
			st.State = "ready"
			st.LatestVersion = meta.Version
			st.UpdateAvailable = true
			st.AssetName = meta.AssetName
			st.VerifiedSHA256 = meta.SHA256
			st.Percent = 100
			st.ErrorMessage = ""
			if st.Message == "" {
				st.Message = fmt.Sprintf("Update v%s ready — restart to apply.", meta.Version)
			}
			desktopUpdateMu.Lock()
			desktopUpdateState = st
			desktopUpdateMu.Unlock()
		}
	}
	return st
}

// CheckDesktopUpdateState queries GitHub Releases and updates shared DesktopUpdateState without clobbering active downloads.
func CheckDesktopUpdateState(ctx context.Context, currentVersion, exePath string) (*UpdateCheckResult, DesktopUpdateState, error) {
	curClean := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	desktopUpdateMu.Lock()
	curState := desktopUpdateState
	desktopUpdateMu.Unlock()

	if curState.State == "downloading" || curState.State == "installing" {
		return &UpdateCheckResult{
			CurrentVersion:  curClean,
			LatestVersion:   curState.LatestVersion,
			UpdateAvailable: curState.UpdateAvailable,
			ReleaseURL:      curState.ReleaseURL,
			ReleaseNotes:    curState.ReleaseNotes,
			AssetName:       curState.AssetName,
			DownloadURL:     curState.DownloadURL,
		}, curState, nil
	}

	info, err := CheckForUpdatesForTarget(ctx, curClean, UpdateTargetDesktop)
	if err != nil {
		return nil, GetDesktopUpdateState(curClean, exePath), err
	}

	desktopUpdateMu.Lock()
	defer desktopUpdateMu.Unlock()

	next := DesktopUpdateState{
		State:                "idle",
		CurrentVersion:       info.CurrentVersion,
		LatestVersion:        info.LatestVersion,
		UpdateAvailable:      info.UpdateAvailable,
		SupportsInAppInstall: supportsInAppDesktopSwap(),
		AssetName:            info.AssetName,
		DownloadURL:          info.DownloadURL,
		ReleaseURL:           info.ReleaseURL,
		ReleaseNotes:         info.ReleaseNotes,
	}
	if info.UpdateAvailable {
		if meta, _, ok := readValidStagedMeta(info.CurrentVersion, exePath); ok && CompareSemver(meta.Version, info.LatestVersion) >= 0 {
			next.State = "ready"
			next.LatestVersion = meta.Version
			next.AssetName = meta.AssetName
			next.VerifiedSHA256 = meta.SHA256
			next.Percent = 100
			next.Message = fmt.Sprintf("Update v%s ready — restart to apply.", meta.Version)
		} else {
			next.State = "available"
			next.Message = fmt.Sprintf("GitMultiverse v%s is available.", info.LatestVersion)
		}
	} else {
		next.Message = fmt.Sprintf("Up to date (v%s).", info.CurrentVersion)
	}
	desktopUpdateState = next
	return info, next, nil
}

// StartDesktopUpdateDownload begins a non-blocking background download + SHA-256 verification.
func StartDesktopUpdateDownload(currentVersion, destBinaryPath string) DesktopUpdateState {
	curClean := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	desktopUpdateMu.Lock()
	if desktopUpdateState.State == "downloading" || desktopUpdateState.State == "installing" {
		st := desktopUpdateState
		desktopUpdateMu.Unlock()
		return st
	}
	if meta, _, ok := readValidStagedMeta(curClean, destBinaryPath); ok {
		st := DesktopUpdateState{
			State:                "ready",
			CurrentVersion:       curClean,
			LatestVersion:        meta.Version,
			UpdateAvailable:      true,
			SupportsInAppInstall: supportsInAppDesktopSwap(),
			AssetName:            meta.AssetName,
			VerifiedSHA256:       meta.SHA256,
			Percent:              100,
			ReleaseURL:           desktopUpdateState.ReleaseURL,
			Message:              fmt.Sprintf("Update v%s ready — restart to apply.", meta.Version),
		}
		desktopUpdateState = st
		desktopUpdateMu.Unlock()
		return st
	}
	desktopUpdateState.State = "downloading"
	desktopUpdateState.CurrentVersion = curClean
	desktopUpdateState.SupportsInAppInstall = supportsInAppDesktopSwap()
	desktopUpdateState.BytesDownloaded = 0
	desktopUpdateState.TotalBytes = 0
	desktopUpdateState.Percent = 1
	desktopUpdateState.ErrorMessage = ""
	desktopUpdateState.Message = "Preparing download..."
	snap := desktopUpdateState
	desktopUpdateMu.Unlock()

	go func() {
		_, _ = StageDesktopUpdate(context.Background(), curClean, destBinaryPath)
	}()
	return snap
}

type downloadProgressWriter struct {
	totalBytes int64
	written    int64
	lastPct    int
	onProgress func(written, total int64, pct int)
}

func (pw *downloadProgressWriter) Write(p []byte) (int, error) {
	n := len(p)
	pw.written += int64(n)
	if pw.totalBytes > 0 && pw.onProgress != nil {
		pct := int((pw.written * 100) / pw.totalBytes)
		if pct > 99 {
			pct = 99
		}
		if pct < 1 {
			pct = 1
		}
		if pct != pw.lastPct {
			pw.lastPct = pct
			pw.onProgress(pw.written, pw.totalBytes, pct)
		}
	}
	return n, nil
}

// StageDesktopUpdate downloads the Desktop release asset in the background, verifies SHA-256
// and binary integrity, and stages it at `<destBinaryPath>.staged` ready for clean restart swap.
func StageDesktopUpdate(ctx context.Context, currentVersion, destBinaryPath string) (*DesktopUpdateState, error) {
	setError := func(err error, relURL string) (*DesktopUpdateState, error) {
		desktopUpdateMu.Lock()
		desktopUpdateState.State = "error"
		desktopUpdateState.ErrorMessage = err.Error()
		desktopUpdateState.Message = err.Error()
		if relURL != "" {
			desktopUpdateState.ReleaseURL = relURL
		}
		st := desktopUpdateState
		desktopUpdateMu.Unlock()
		return &st, err
	}

	info, err := CheckForUpdatesForTarget(ctx, currentVersion, UpdateTargetDesktop)
	if err != nil {
		return setError(err, "")
	}
	if !info.UpdateAvailable {
		desktopUpdateMu.Lock()
		desktopUpdateState = DesktopUpdateState{
			State:                "idle",
			CurrentVersion:       info.CurrentVersion,
			LatestVersion:        info.LatestVersion,
			UpdateAvailable:      false,
			SupportsInAppInstall: supportsInAppDesktopSwap(),
			ReleaseURL:           info.ReleaseURL,
			Message:              fmt.Sprintf("Already on latest version (v%s).", info.CurrentVersion),
		}
		st := desktopUpdateState
		desktopUpdateMu.Unlock()
		return &st, nil
	}
	if info.DownloadURL == "" || info.ChecksumURL == "" {
		return setError(fmt.Errorf("release v%s lacks a verifiable asset or checksums.txt", info.LatestVersion), info.ReleaseURL)
	}
	if !supportsInAppDesktopSwap() {
		return setError(fmt.Errorf("in-app binary swap is Windows-only; download %s from Releases", info.AssetName), info.ReleaseURL)
	}

	expectedHash, err := fetchAssetChecksum(ctx, info.ChecksumURL, info.AssetName)
	if err != nil {
		return setError(err, info.ReleaseURL)
	}

	if meta, _, ok := readValidStagedMeta(info.CurrentVersion, destBinaryPath); ok &&
		CompareSemver(meta.Version, info.LatestVersion) >= 0 && meta.SHA256 == expectedHash {
		desktopUpdateMu.Lock()
		desktopUpdateState = DesktopUpdateState{
			State:                "ready",
			CurrentVersion:       info.CurrentVersion,
			LatestVersion:        info.LatestVersion,
			UpdateAvailable:      true,
			SupportsInAppInstall: true,
			AssetName:            info.AssetName,
			DownloadURL:          info.DownloadURL,
			ReleaseURL:           info.ReleaseURL,
			ReleaseNotes:         info.ReleaseNotes,
			VerifiedSHA256:       expectedHash,
			Percent:              100,
			Message:              fmt.Sprintf("Update v%s ready — restart to apply.", info.LatestVersion),
		}
		st := desktopUpdateState
		desktopUpdateMu.Unlock()
		return &st, nil
	}

	desktopUpdateMu.Lock()
	desktopUpdateState.State = "downloading"
	desktopUpdateState.CurrentVersion = info.CurrentVersion
	desktopUpdateState.LatestVersion = info.LatestVersion
	desktopUpdateState.UpdateAvailable = true
	desktopUpdateState.AssetName = info.AssetName
	desktopUpdateState.DownloadURL = info.DownloadURL
	desktopUpdateState.ReleaseURL = info.ReleaseURL
	desktopUpdateState.ReleaseNotes = info.ReleaseNotes
	desktopUpdateState.Message = fmt.Sprintf("Downloading v%s...", info.LatestVersion)
	desktopUpdateMu.Unlock()

	dlTmp := filepath.Clean(destBinaryPath + ".dl.tmp")
	_ = os.Remove(dlTmp)
	dlFile, err := os.OpenFile(dlTmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return setError(fmt.Errorf("cannot write update to %s (run as administrator or download manually): %w", filepath.Dir(destBinaryPath), err), info.ReleaseURL)
	}
	cleanupTmp := true
	defer func() {
		_ = dlFile.Close()
		if cleanupTmp {
			_ = os.Remove(dlTmp)
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return setError(err, info.ReleaseURL)
	}
	req.Header.Set("User-Agent", "GitMultiverse/"+info.CurrentVersion)
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return setError(err, info.ReleaseURL)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return setError(fmt.Errorf("download failed with HTTP %d", resp.StatusCode), info.ReleaseURL)
	}

	hasher := sha256.New()
	pw := &downloadProgressWriter{
		totalBytes: resp.ContentLength,
		onProgress: func(written, total int64, pct int) {
			desktopUpdateMu.Lock()
			desktopUpdateState.BytesDownloaded = written
			desktopUpdateState.TotalBytes = total
			desktopUpdateState.Percent = pct
			desktopUpdateState.Message = fmt.Sprintf("Downloading v%s (%d%%)...", info.LatestVersion, pct)
			desktopUpdateMu.Unlock()
		},
	}
	if _, err := io.Copy(io.MultiWriter(dlFile, hasher, pw), io.LimitReader(resp.Body, maxAssetBytes)); err != nil {
		return setError(err, info.ReleaseURL)
	}
	if err := dlFile.Close(); err != nil {
		return setError(err, info.ReleaseURL)
	}

	actualHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	if actualHash != expectedHash {
		return setError(fmt.Errorf("SHA-256 verification failed for %s", info.AssetName), info.ReleaseURL)
	}
	if runtime.GOOS == "windows" && !isValidWindowsPEFile(dlTmp) {
		return setError(fmt.Errorf("downloaded update %s failed PE executable check", info.AssetName), info.ReleaseURL)
	}

	stagedPath := desktopStagedPath(destBinaryPath)
	_ = os.Remove(stagedPath)
	if err := os.Rename(dlTmp, stagedPath); err != nil {
		return setError(fmt.Errorf("cannot stage update binary: %w", err), info.ReleaseURL)
	}
	cleanupTmp = false
	_ = os.Chmod(stagedPath, 0755)

	meta := stagedDesktopUpdateMeta{
		Version:      info.LatestVersion,
		SHA256:       actualHash,
		AssetName:    info.AssetName,
		DownloadedAt: time.Now().UTC().Format(time.RFC3339),
	}
	rawMeta, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(desktopStagedMetaPath(destBinaryPath), rawMeta, 0600); err != nil {
		_ = os.Remove(stagedPath)
		return setError(err, info.ReleaseURL)
	}

	desktopUpdateMu.Lock()
	desktopUpdateState = DesktopUpdateState{
		State:                "ready",
		CurrentVersion:       info.CurrentVersion,
		LatestVersion:        info.LatestVersion,
		UpdateAvailable:      true,
		SupportsInAppInstall: true,
		AssetName:            info.AssetName,
		DownloadURL:          info.DownloadURL,
		ReleaseURL:           info.ReleaseURL,
		ReleaseNotes:         info.ReleaseNotes,
		BytesDownloaded:      pw.written,
		TotalBytes:           pw.written,
		Percent:              100,
		VerifiedSHA256:       actualHash,
		Message:              fmt.Sprintf("Update v%s ready — restart to apply.", info.LatestVersion),
	}
	st := desktopUpdateState
	desktopUpdateMu.Unlock()
	return &st, nil
}

// PrepareStagedRestartCommand re-verifies the staged update binary's SHA-256 right before
// exit and builds the shell-free relaunch command (`<staged> --finish-update ...`).
func PrepareStagedRestartCommand(currentVersion, destBinaryPath string) (*exec.Cmd, string, error) {
	if !supportsInAppDesktopSwap() {
		return nil, "", errors.New("in-app restart updater is supported on Windows single-binary installs")
	}
	cleanDest := sanitizeControlRunes(filepath.Clean(destBinaryPath))
	meta, stagedPath, ok := readValidStagedMeta(strings.TrimPrefix(strings.TrimSpace(currentVersion), "v"), cleanDest)
	if !ok {
		return nil, "", errors.New("no verified staged update ready to install")
	}
	cleanStaged := sanitizeControlRunes(filepath.Clean(stagedPath))
	cleanSHA := sanitizeHexToken64(meta.SHA256)
	if cleanSHA == "" {
		return nil, "", errors.New("staged update metadata missing valid SHA-256")
	}
	desktopUpdateMu.Lock()
	desktopUpdateState.State = "installing"
	desktopUpdateState.Message = fmt.Sprintf("Restarting to apply v%s...", meta.Version)
	desktopUpdateMu.Unlock()

	cmd := HiddenCmd(cleanStaged, "--finish-update", "--target", cleanDest, "--wait-pid", strconv.Itoa(os.Getpid()), "--sha256", cleanSHA)
	return cmd, meta.Version, nil
}

func sanitizeControlRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0 || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
}

func sanitizeHexToken64(s string) string {
	const hexChars = "0123456789abcdef"
	lower := strings.ToLower(strings.TrimSpace(s))
	if len(lower) != 64 {
		return ""
	}
	var b strings.Builder
	b.Grow(64)
	for i := 0; i < 64; i++ {
		idx := strings.IndexByte(hexChars, lower[i])
		if idx < 0 {
			return ""
		}
		b.WriteByte(hexChars[idx])
	}
	return b.String()
}

// ValidateFinishUpdateParams ensures `--finish-update` can ONLY overwrite `GitMultiverse.exe`
// inside the exact same directory as `selfExe` and strictly matches `expectedSHA`.
func ValidateFinishUpdateParams(selfExe, targetExe, expectedSHA string) (string, string, error) {
	cleanSelf := sanitizeControlRunes(filepath.Clean(strings.TrimSpace(selfExe)))
	cleanTarget := sanitizeControlRunes(filepath.Clean(strings.TrimSpace(targetExe)))
	cleanSHA := sanitizeHexToken64(expectedSHA)
	if cleanSelf == "" || cleanTarget == "" || cleanSHA == "" {
		return "", "", errors.New("invalid finish-update parameters")
	}
	if !strings.EqualFold(filepath.Dir(cleanSelf), filepath.Dir(cleanTarget)) {
		return "", "", errors.New("refusing update target outside staged executable directory")
	}
	base := filepath.Base(cleanTarget)
	if !strings.EqualFold(base, "GitMultiverse.exe") && !strings.EqualFold(base, "GitMultiverse") {
		return "", "", fmt.Errorf("refusing unexpected update binary name %q", base)
	}
	actualSHA, err := fileSHA256Hex(cleanSelf)
	if err != nil {
		return "", "", fmt.Errorf("cannot verify staged binary: %w", err)
	}
	if actualSHA != cleanSHA {
		return "", "", fmt.Errorf("staged binary SHA-256 mismatch (got %s, expected %s)", actualSHA, cleanSHA)
	}
	return cleanSelf, cleanTarget, nil
}

// SwapTargetExecutableAfterPID waits for the previous GUI process via waitFn, then atomically replaces targetExe.
func SwapTargetExecutableAfterPID(selfExe, targetExe, expectedSHA string, oldPID int, waitFn func()) error {
	cleanSelf, cleanTarget, err := ValidateFinishUpdateParams(selfExe, targetExe, expectedSHA)
	if err != nil {
		return err
	}
	if waitFn != nil {
		waitFn()
	}

	tmpNew := cleanTarget + ".swap.tmp"
	oldBackup := fmt.Sprintf("%s.old.%d", cleanTarget, oldPID)
	var lastErr error
	for attempt := 0; attempt < 25; attempt++ {
		_ = os.Remove(tmpNew)
		if cErr := copyFileExact(cleanSelf, tmpNew, 0755); cErr != nil {
			lastErr = cErr
			time.Sleep(200 * time.Millisecond)
			continue
		}
		_ = os.Remove(oldBackup)
		hadOld := false
		if _, stErr := os.Stat(cleanTarget); stErr == nil {
			hadOld = true
			if rErr := os.Rename(cleanTarget, oldBackup); rErr != nil {
				lastErr = rErr
				_ = os.Remove(tmpNew)
				time.Sleep(200 * time.Millisecond)
				continue
			}
		}
		if rErr := os.Rename(tmpNew, cleanTarget); rErr != nil {
			if hadOld {
				_ = os.Rename(oldBackup, cleanTarget)
			}
			_ = os.Remove(tmpNew)
			lastErr = rErr
			time.Sleep(200 * time.Millisecond)
			continue
		}
		_ = os.Remove(oldBackup)
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("timed out replacing running executable %s: %w", cleanTarget, lastErr)
	}
	return nil
}

// CleanupStagedUpdateArtifacts removes temporary `.staged`, `.dl.tmp`, and leftover `.old.*` files next to exePath.
func CleanupStagedUpdateArtifacts(exePath string) {
	if strings.TrimSpace(exePath) == "" {
		return
	}
	clean := filepath.Clean(exePath)
	_ = os.Remove(desktopStagedPath(clean))
	_ = os.Remove(desktopStagedMetaPath(clean))
	_ = os.Remove(clean + ".dl.tmp")
	_ = os.Remove(clean + ".swap.tmp")
	cleanupStaleOldBinaries(clean)
}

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
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			if endpoint == defaultReleasesAPI || strings.TrimSpace(os.Getenv("GITM_UPDATE_WEB_LATEST_URL")) != "" {
				if webRes, wErr := checkUpdatesViaWebRedirect(reqCtx, strings.TrimPrefix(strings.TrimSpace(currentVersion), "v"), target); wErr == nil {
					return webRes, nil
				}
			}
		}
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

func isAllowedTestingOverrideURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	return (u.Scheme == "http" || u.Scheme == "https") && (host == "localhost" || (ip != nil && ip.IsLoopback()))
}

func sanitizeSemverTagStrict(tag string) string {
	t := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	t = strings.TrimPrefix(t, "V")
	parts := strings.Split(t, ".")
	if len(parts) != 3 {
		return ""
	}
	for _, p := range parts {
		if p == "" || len(p) > 6 {
			return ""
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return ""
			}
		}
	}
	return parts[0] + "." + parts[1] + "." + parts[2]
}

// checkUpdatesViaWebRedirect bypasses GitHub's 60 req/hr unauthenticated REST API quota by resolving
// `github.com/<owner>/<repo>/releases/latest` -> 302 tag URL + `checksums.txt`.
func checkUpdatesViaWebRedirect(ctx context.Context, cur string, target UpdateTargetKind) (*UpdateCheckResult, error) {
	webURL := defaultWebLatestURL
	downloadBase := defaultWebReleasesURL + "/download"
	releaseTagBase := defaultWebReleasesURL + "/tag"

	if override := strings.TrimSpace(os.Getenv("GITM_UPDATE_WEB_LATEST_URL")); override != "" {
		if !isAllowedTestingOverrideURL(override) {
			return nil, errors.New("invalid test web redirect URL")
		}
		u, _ := url.Parse(override)
		origin := u.Scheme + "://" + u.Host
		webURL = override
		downloadBase = origin + "/releases/download"
		releaseTagBase = origin + "/releases/tag"
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	noRedir := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, webURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GitMultiverse/"+cur)
	resp, err := noRedir.Do(req)
	if err != nil {
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return nil, fmt.Errorf("expected redirect from %s, got HTTP %d", webURL, resp.StatusCode)
	}
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	if loc == "" {
		return nil, errors.New("missing Location header on releases/latest redirect")
	}
	locURL, err := url.Parse(loc)
	if err != nil {
		return nil, err
	}
	segs := strings.Split(strings.Trim(locURL.Path, "/"), "/")
	if len(segs) == 0 {
		return nil, errors.New("empty release redirect path")
	}
	latest := sanitizeSemverTagStrict(segs[len(segs)-1])
	if latest == "" {
		return nil, fmt.Errorf("unrecognized release tag in redirect: %q", segs[len(segs)-1])
	}

	tag := "v" + latest
	checksumURL := fmt.Sprintf("%s/%s/checksums.txt", downloadBase, tag)
	out := &UpdateCheckResult{
		CurrentVersion:  cur,
		LatestVersion:   latest,
		UpdateAvailable: CompareSemver(latest, cur) > 0,
		ReleaseURL:      fmt.Sprintf("%s/%s", releaseTagBase, tag),
		ChecksumURL:     checksumURL,
	}

	csReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return out, nil
	}
	csReq.Header.Set("User-Agent", "GitMultiverse/"+cur)
	csResp, err := updateHTTPClient.Do(csReq)
	if err != nil {
		return out, nil
	}
	defer func() { _ = csResp.Body.Close() }()
	if csResp.StatusCode == http.StatusOK {
		scanner := bufio.NewScanner(io.LimitReader(csResp.Body, maxManifestBytes))
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) < 2 {
				continue
			}
			name := filepath.Base(fields[1])
			lower := strings.ToLower(name)
			matched := false
			if target == UpdateTargetCLI {
				matched = matchesPlatformCLIAsset(lower, runtime.GOOS, runtime.GOARCH)
			} else {
				matched = matchesPlatformDesktopAsset(lower, runtime.GOOS, runtime.GOARCH)
			}
			if matched {
				out.AssetName = name
				out.DownloadURL = fmt.Sprintf("%s/%s/%s", downloadBase, tag, name)
				break
			}
		}
	}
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
	archMatches := func() bool {
		if strings.Contains(lowerName, goarch) {
			return true
		}
		if goarch == "amd64" && strings.Contains(lowerName, "x86_64") {
			return true
		}
		return false
	}
	switch goos {
	case "windows":
		isBareGitm := strings.HasPrefix(lowerName, "gitm-") || strings.HasPrefix(lowerName, "gitm_") || lowerName == "gitm.exe"
		return strings.Contains(lowerName, "windows") && strings.Contains(lowerName, goarch) && strings.HasSuffix(lowerName, ".exe") && !strings.Contains(lowerName, "cli") && !isBareGitm
	case "darwin":
		return (strings.Contains(lowerName, "darwin") || strings.Contains(lowerName, "macos")) &&
			strings.Contains(lowerName, "desktop") &&
			(archMatches() || strings.Contains(lowerName, "universal")) &&
			strings.HasSuffix(lowerName, ".tar.gz")
	case "linux":
		return strings.Contains(lowerName, "linux") &&
			strings.Contains(lowerName, "desktop") &&
			archMatches() &&
			(strings.HasSuffix(lowerName, ".appimage") || strings.HasSuffix(lowerName, ".tar.gz")) &&
			!strings.Contains(lowerName, "cli")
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
