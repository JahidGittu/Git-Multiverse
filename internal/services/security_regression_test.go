package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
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
