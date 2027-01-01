package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

func TestValidateSSHKeyName_BlocksTraversalAndReservedNames(t *testing.T) {
	bad := []string{
		"",
		"../id_ed25519",
		`..\..\evil`,
		"a/b",
		"authorized_keys",
		"known_hosts",
		"config",
		"id ed25519",
	}
	for _, name := range bad {
		if err := ValidateSSHKeyName(name); err == nil {
			t.Errorf("expected ValidateSSHKeyName(%q) to fail", name)
		}
	}
	for _, good := range []string{"id_ed25519_work", "company.key-1"} {
		if err := ValidateSSHKeyName(good); err != nil {
			t.Errorf("expected ValidateSSHKeyName(%q) to pass, got %v", good, err)
		}
	}
}

func TestLoadBackup_FailsClosedWhenPasswordGivenForPlaintext(t *testing.T) {
	dir := t.TempDir()
	plainPath := filepath.Join(dir, "plain.json")
	plainData := BackupData{
		Version:  "2.1",
		Accounts: []BackupAccount{{Name: "personal", Email: "p@example.com"}},
	}
	if err := SaveBackup(&plainData, plainPath, ""); err != nil {
		t.Fatalf("SaveBackup plaintext: %v", err)
	}

	// Passing a password must NEVER bypass encryption and silently accept plaintext JSON
	if _, err := LoadBackup(plainPath, "MySecretPass!1"); err == nil {
		t.Fatal("expected LoadBackup(plain.json, nonEmptyPassword) to fail closed")
	}

	// Loading without a password should still work cleanly
	if loaded, err := LoadBackup(plainPath, ""); err != nil || len(loaded.Accounts) != 1 {
		t.Fatalf("expected plaintext LoadBackup with empty password to work, got err=%v", err)
	}
}

func TestResolveCredentialForURL_FailsClosedWhenBoundTokenMissing(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	acc := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "client-bound",
		Username: "clientuser",
		Email:    "client@example.com",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}
	if err := db.Create(&acc).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}

	repoDir := filepath.Join(tmpHome, "BoundRepo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "--local", "gitmultiverse.account", "client-bound")
	runGitTestCmd(t, repoDir, "config", "--local", "credential.namespace", "gitmultiverse:client-bound")
	runGitTestCmd(t, repoDir, "remote", "add", "origin", "https://github.com/clientorg/app.git")

	_, _, _, err := ResolveCredentialForURL(db, ctx, userID, "github.com", "clientorg/app.git", repoDir)
	if !errors.Is(err, ErrBoundCredentialUnavailable) {
		t.Fatalf("expected ErrBoundCredentialUnavailable when bound repo has no PAT, got: %v", err)
	}
}

func TestParseGitCredentialStream_PreservesAttributes(t *testing.T) {
	stream := "protocol=https\nhost=github.com\npath=org/repo.git\nusername=alice\n\n"
	attrs, err := ParseGitCredentialStream(strings.NewReader(stream))
	if err != nil {
		t.Fatalf("ParseGitCredentialStream: %v", err)
	}
	if attrs["protocol"] != "https" || attrs["host"] != "github.com" || attrs["path"] != "org/repo.git" || attrs["username"] != "alice" {
		t.Fatalf("unexpected parsed attributes: %+v", attrs)
	}
}

func TestScanRepositoriesMulti_MultiRootAndDeterministicTiebreak(t *testing.T) {
	db, _, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	rootA := filepath.Join(t.TempDir(), "DriveC")
	rootB := filepath.Join(t.TempDir(), "DriveD")
	r1 := filepath.Join(rootA, "zeta-app")
	r2 := filepath.Join(rootB, "alpha-app")
	for _, r := range []string{r1, r2} {
		if err := os.MkdirAll(r, 0755); err != nil {
			t.Fatalf("mkdir %s: %v", r, err)
		}
		runGitTestCmd(t, "", "init", r)
	}

	results, err := ScanRepositoriesMulti(db, ctx, []string{rootA, rootB})
	if err != nil {
		t.Fatalf("ScanRepositoriesMulti: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 repos across both roots, got %d: %+v", len(results), results)
	}
	if filepath.Base(results[0].Path) != "alpha-app" || filepath.Base(results[1].Path) != "zeta-app" {
		t.Fatalf("expected deterministic basename sort [alpha-app, zeta-app], got [%s, %s]",
			filepath.Base(results[0].Path), filepath.Base(results[1].Path))
	}
}

func TestCompareSemverAndCheckForUpdates(t *testing.T) {
	if CompareSemver("2.1.0", "2.0.0") != 1 || CompareSemver("v2.1.0", "2.1.0") != 0 || CompareSemver("1.9.9", "2.0.0") != -1 {
		t.Fatalf("CompareSemver regression")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"tag_name": "v2.2.0",
			"html_url": "https://github.com/JahidGittu/Git-Multiverse/releases/tag/v2.2.0",
			"body":     "New release",
			"assets": []map[string]string{
				{"name": "checksums.txt", "browser_download_url": "https://example.invalid/checksums.txt"},
			},
		})
	}))
	defer srv.Close()
	t.Setenv("GITM_UPDATE_API_URL", srv.URL)

	res, err := CheckForUpdates(context.Background(), "2.1.0")
	if err != nil {
		t.Fatalf("CheckForUpdates: %v", err)
	}
	if !res.UpdateAvailable || res.LatestVersion != "2.2.0" {
		t.Fatalf("unexpected update result: %+v", res)
	}
}

func TestBuildSupportBundle_RedactsSecretsAndHome(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	repo := filepath.Join(tmpHome, "MySecretRepo")
	_ = os.MkdirAll(repo, 0755)
	runGitTestCmd(t, "", "init", repo)
	runGitTestCmd(t, repo, "remote", "add", "origin", "https://user:ghp_secret123456@github.com/org/repo.git")

	bundle, err := BuildSupportBundle(db, ctx, userID, repo, "2.1.0")
	if err != nil {
		t.Fatalf("BuildSupportBundle: %v", err)
	}
	if strings.Contains(bundle.SummaryText, "ghp_secret123456") {
		t.Fatalf("support bundle leaked inline remote credential!")
	}
	if strings.Contains(bundle.SummaryText, tmpHome) {
		t.Fatalf("support bundle should redact home directory prefix, got:\n%s", bundle.SummaryText)
	}
	if bundle.AppVersion != "2.1.0" || bundle.CreatedAt == "" {
		t.Fatalf("missing bundle metadata: %+v", bundle)
	}
}

func TestMasterKeyReadOnlyLoadDoesNotCreate(t *testing.T) {
	_, _, _ = setupTestEnvAndDB(t)
	keyPath, err := resolveMasterKeyPath()
	if err != nil {
		t.Fatalf("resolveMasterKeyPath: %v", err)
	}
	_ = os.Remove(keyPath)
	if _, err := loadDeviceMasterKey(); err == nil {
		t.Fatal("expected read-only loadDeviceMasterKey() to fail when .master_key is missing")
	}
	if _, statErr := os.Stat(keyPath); !os.IsNotExist(statErr) {
		t.Fatal("expected loadDeviceMasterKey() not to create .master_key on read path")
	}
	mk, err := GetOrCreateDeviceMasterKey()
	if err != nil || len(mk) < 16 {
		t.Fatalf("GetOrCreateDeviceMasterKey: err=%v len=%d", err, len(mk))
	}
	loaded, err := loadDeviceMasterKey()
	if err != nil || loaded != mk {
		t.Fatalf("loadDeviceMasterKey roundtrip mismatch: got=%q want=%q err=%v", loaded, mk, err)
	}
	_ = time.Now()
}

func TestDesktopStagedUpdater_VerifySwapAndGuards(t *testing.T) {
	t.Cleanup(func() {
		desktopUpdateMu.Lock()
		desktopUpdateState = DesktopUpdateState{}
		desktopUpdateMu.Unlock()
	})

	dir := t.TempDir()
	exeName := "GitMultiverse"
	if runtime.GOOS == "windows" {
		exeName = "GitMultiverse.exe"
	}
	targetExe := filepath.Join(dir, exeName)
	if err := os.WriteFile(targetExe, []byte("OLD-BINARY"), 0755); err != nil {
		t.Fatalf("write targetExe: %v", err)
	}

	stagedPayload := append([]byte("MZ"), make([]byte, 2048)...)
	copy(stagedPayload[256:], []byte("NEW-VERIFIED-BINARY-V3013"))
	sum := sha256.Sum256(stagedPayload)
	expectedSHA := hex.EncodeToString(sum[:])

	stagedPath := desktopStagedPath(targetExe)
	if err := os.WriteFile(stagedPath, stagedPayload, 0755); err != nil {
		t.Fatalf("write stagedPath: %v", err)
	}

	// Security guard: refuse mismatched directory, unexpected filename, and bad SHA-256
	if _, _, err := ValidateFinishUpdateParams(stagedPath, filepath.Join(t.TempDir(), exeName), expectedSHA); err == nil {
		t.Fatalf("expected error for cross-directory target")
	}
	if _, _, err := ValidateFinishUpdateParams(stagedPath, filepath.Join(dir, "evil.exe"), expectedSHA); err == nil {
		t.Fatalf("expected error for non-GitMultiverse binary name")
	}
	if _, _, err := ValidateFinishUpdateParams(stagedPath, targetExe, strings.Repeat("0", 64)); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}

	// Atomic swap replaces targetExe cleanly after waitFn runs
	waited := false
	if err := SwapTargetExecutableAfterPID(stagedPath, targetExe, expectedSHA, 12345, func() { waited = true }); err != nil {
		t.Fatalf("SwapTargetExecutableAfterPID failed: %v", err)
	}
	if !waited {
		t.Fatalf("expected waitFn to execute before swap")
	}
	gotBytes, err := os.ReadFile(targetExe)
	if err != nil || !strings.Contains(string(gotBytes), "NEW-VERIFIED-BINARY-V3013") {
		t.Fatalf("targetExe was not replaced cleanly: err=%v len=%d", err, len(gotBytes))
	}
	CleanupStagedUpdateArtifacts(targetExe)
	if _, statErr := os.Stat(stagedPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected staged binary cleaned up")
	}

	// End-to-end StageDesktopUpdate HTTP download + SHA-256 + PE verification
	assetName := "GitMultiverse-Windows-" + runtime.GOARCH + "-3.0.99.exe"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v3.0.99",
				"html_url": srv.URL + "/releases/tag/v3.0.99",
				"body":     "Release v3.0.99 notes",
				"assets": []map[string]string{
					{"name": assetName, "browser_download_url": srv.URL + "/dl/" + assetName},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/checksums.txt"},
				},
			})
		case "/checksums.txt":
			_, _ = w.Write([]byte(expectedSHA + "  " + assetName + "\n"))
		case "/dl/" + assetName:
			_, _ = w.Write(stagedPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("GITM_UPDATE_API_URL", srv.URL+"/latest")

	info, st, cErr := CheckDesktopUpdateState(context.Background(), "3.0.12", targetExe)
	if cErr != nil || !info.UpdateAvailable || st.State != "available" {
		t.Fatalf("CheckDesktopUpdateState unexpected: info=%+v st=%+v err=%v", info, st, cErr)
	}

	if runtime.GOOS == "windows" {
		stagedRes, sErr := StageDesktopUpdate(context.Background(), "3.0.12", targetExe)
		if sErr != nil || stagedRes.State != "ready" || stagedRes.Percent != 100 || stagedRes.VerifiedSHA256 != expectedSHA {
			t.Fatalf("StageDesktopUpdate failed: res=%+v err=%v", stagedRes, sErr)
		}
		cmd, ver, pErr := PrepareStagedRestartCommand("3.0.12", targetExe)
		if pErr != nil || ver != "3.0.99" || cmd == nil || len(cmd.Args) < 6 {
			t.Fatalf("PrepareStagedRestartCommand failed: cmd=%v ver=%q err=%v", cmd, ver, pErr)
		}
	// Tamper detection right before restart
	_ = os.WriteFile(desktopStagedPath(targetExe), []byte("MZtampered"), 0755)
	if _, _, tErr := PrepareStagedRestartCommand("3.0.12", targetExe); tErr == nil {
		t.Fatalf("expected PrepareStagedRestartCommand to refuse tampered staged binary")
	}
	}

	// Verify 403 rate-limit fallback resolves tag + asset via /releases/latest redirect + checksums.txt
	expectedFallbackAsset := assetName
	switch runtime.GOOS {
	case "darwin":
		archTok := runtime.GOARCH
		if archTok == "amd64" {
			archTok = "x86_64"
		}
		expectedFallbackAsset = "GitMultiverse-Desktop-macOS-" + archTok + "-3.0.99.tar.gz"
	case "linux":
		expectedFallbackAsset = "GitMultiverse-Desktop-Linux-" + runtime.GOARCH + "-3.0.99.tar.gz"
	}
	var webSrv *httptest.Server
	webSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/latest":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		case "/releases/latest":
			http.Redirect(w, r, webSrv.URL+"/releases/tag/v3.0.99", http.StatusFound)
		case "/releases/download/v3.0.99/checksums.txt":
			lines := []string{
				expectedSHA + "  GitMultiverse-Linux-amd64-3.0.99.tar.gz",
				expectedSHA + "  GitMultiverse-macOS-arm64-3.0.99.tar.gz",
				expectedSHA + "  " + assetName,
				expectedSHA + "  " + expectedFallbackAsset,
			}
			_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer webSrv.Close()
	t.Setenv("GITM_UPDATE_API_URL", webSrv.URL+"/api/latest")
	t.Setenv("GITM_UPDATE_WEB_LATEST_URL", webSrv.URL+"/releases/latest")

	fbInfo, err := CheckForUpdatesForTarget(context.Background(), "3.0.14", UpdateTargetDesktop)
	if err != nil {
		t.Fatalf("rate-limit web redirect fallback failed: %v", err)
	}
	if !fbInfo.UpdateAvailable || fbInfo.LatestVersion != "3.0.99" || fbInfo.AssetName != expectedFallbackAsset || !strings.HasSuffix(fbInfo.DownloadURL, "/"+expectedFallbackAsset) {
		t.Fatalf("unexpected fallback result (want %q): %+v", expectedFallbackAsset, fbInfo)
	}

	// Verify platform asset matrix across Windows, macOS (arm64 & Intel x86_64), and Linux never picks CLI bundles.
	if !matchesPlatformDesktopAsset("gitmultiverse-windows-amd64-3.0.99.exe", "windows", "amd64") ||
		matchesPlatformDesktopAsset("gitmultiverse-windows-amd64-3.0.99.zip", "windows", "amd64") ||
		!matchesPlatformDesktopAsset("gitmultiverse-desktop-macos-arm64-3.0.99.tar.gz", "darwin", "arm64") ||
		!matchesPlatformDesktopAsset("gitmultiverse-desktop-macos-x86_64-3.0.99.tar.gz", "darwin", "amd64") ||
		matchesPlatformDesktopAsset("gitmultiverse-macos-arm64-3.0.99.tar.gz", "darwin", "arm64") ||
		!matchesPlatformDesktopAsset("gitmultiverse-desktop-linux-amd64-3.0.99.tar.gz", "linux", "amd64") ||
		matchesPlatformDesktopAsset("gitmultiverse-linux-amd64-3.0.99.tar.gz", "linux", "amd64") {
		t.Fatalf("matchesPlatformDesktopAsset cross-platform regression")
	}
}
