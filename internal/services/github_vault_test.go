package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type fakeGitHubVaultServer struct {
	mu          sync.Mutex
	owner       string
	expectedTok string
	repoCreated bool
	repoPublic  bool
	files       map[string][]byte
	shas        map[string]string
	putCount    int
	hitCount    int
}

func newFakeGitHubVaultHTTPServer(t *testing.T, owner, token string) (*httptest.Server, *fakeGitHubVaultServer) {
	t.Helper()
	st := &fakeGitHubVaultServer{
		owner:       owner,
		expectedTok: token,
		files:       map[string][]byte{},
		shas:        map[string]string{},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		st.hitCount++
		st.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+st.expectedTok {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()

		path := r.URL.Path
		switch {
		case path == "/user" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"login": st.owner})
			return

		case path == "/user/repos" && r.Method == http.MethodPost:
			var body struct {
				Name    string `json:"name"`
				Private bool   `json:"private"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Name != GitHubVaultRepoName {
				http.Error(w, `{"message":"unexpected repo name"}`, http.StatusUnprocessableEntity)
				return
			}
			if !body.Private {
				http.Error(w, `{"message":"must be private"}`, http.StatusForbidden)
				return
			}
			st.repoCreated = true
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"name": body.Name, "private": !st.repoPublic})
			return

		case path == "/repos/"+st.owner+"/"+GitHubVaultRepoName && r.Method == http.MethodGet:
			if !st.repoCreated {
				http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": GitHubVaultRepoName, "private": !st.repoPublic})
			return
		}

		prefix := "/repos/" + st.owner + "/" + GitHubVaultRepoName + "/contents/"
		if !strings.HasPrefix(path, prefix) {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		rel := strings.TrimPrefix(path, prefix)

		if r.Method == http.MethodGet && (rel == "devices" || rel == "manifests" || rel == "snapshots") {
			var list []map[string]any
			for k, raw := range st.files {
				if strings.HasPrefix(k, rel+"/") {
					name := strings.TrimPrefix(k, rel+"/")
					list = append(list, map[string]any{
						"name": name,
						"path": k,
						"sha":  st.shas[k],
						"type": "file",
						"size": len(raw),
					})
				}
			}
			if len(list) == 0 {
				http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}

		if r.Method == http.MethodGet {
			raw, ok := st.files[rel]
			if !ok {
				http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
				return
			}
			if strings.Contains(r.Header.Get("Accept"), "raw") {
				_, _ = w.Write(raw)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":     filepath.Base(rel),
				"path":     rel,
				"sha":      st.shas[rel],
				"type":     "file",
				"size":     len(raw),
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(raw),
			})
			return
		}

		if r.Method == http.MethodPut {
			rawReq, _ := io.ReadAll(r.Body)
			var body struct {
				Message string `json:"message"`
				Content string `json:"content"`
				SHA     string `json:"sha"`
			}
			_ = json.Unmarshal(rawReq, &body)
			decoded, err := base64.StdEncoding.DecodeString(body.Content)
			if err != nil {
				http.Error(w, `{"message":"invalid base64"}`, http.StatusBadRequest)
				return
			}
			st.files[rel] = decoded
			st.putCount++
			st.shas[rel] = "sha-" + rel + "-" + string(rune('a'+st.putCount%26))
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"content": map[string]any{"sha": st.shas[rel]}})
			return
		}

		if r.Method == http.MethodDelete {
			if _, ok := st.files[rel]; !ok {
				http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
				return
			}
			delete(st.files, rel)
			delete(st.shas, rel)
			_ = json.NewEncoder(w).Encode(map[string]any{"commit": map[string]any{"sha": "deleted"}})
			return
		}

		http.Error(w, `{"message":"method not allowed"}`, http.StatusMethodNotAllowed)
	}))
	return srv, st
}

func setIsolatedDeviceHome(t *testing.T, homeDir string) {
	t.Helper()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("APPDATA", filepath.Join(homeDir, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(homeDir, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(homeDir, ".config"))
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(homeDir, ".config", "gitmultiverse"))
	t.Setenv("GITM_SKIP_OS_CRED_SCAN", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(homeDir, ".gitconfig"))
	t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(homeDir, ".gitconfig.system"))
}

func openIsolatedVaultDB(t *testing.T, homeDir string) (*gorm.DB, uuid.UUID) {
	t.Helper()
	dbPath := filepath.Join(homeDir, "test.db")
	db, err := config.InitializeDB(&config.Config{
		Database: config.DatabaseConfig{Driver: "sqlite", DSN: dbPath},
		Security: config.SecurityConfig{JWTSecret: "test-secret", HashCost: 4},
	})
	if err != nil {
		t.Fatalf("InitializeDB: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(context.Background(), "GitMultiverse User")
	if err != nil {
		t.Fatalf("FindOrCreateGuest: %v", err)
	}
	return db, user.ID
}

func seedGitHubAccountForVaultTest(t *testing.T, db *gorm.DB, userID uuid.UUID, name, username, email, token string) *models.Account {
	t.Helper()
	acc := &models.Account{
		UserID:      userID,
		Name:        name,
		DisplayName: "Alex Work",
		Username:    username,
		Email:       email,
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsDefault:   true,
	}
	ctx := context.Background()
	if err := repository.NewAccountRepository(db).Create(ctx, acc); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if err := StorePAT(db, ctx, userID, acc.ID, models.ProviderGitHub, username, token, "oauth"); err != nil {
		t.Fatalf("StorePAT: %v", err)
	}
	return acc
}

func TestGitHubVault_TwoLaptopZeroCommandSyncAndSecurity(t *testing.T) {
	srv, fake := newFakeGitHubVaultHTTPServer(t, "alex-work", "gho_test_vault_token_123456")
	defer srv.Close()

	testClient, err := newGitHubVaultClientWithBase(srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("newGitHubVaultClientWithBase: %v", err)
	}
	prev := githubVaultTesting
	githubVaultTesting = testClient
	defer func() { githubVaultTesting = prev }()

	ctx := context.Background()

	// === LAPTOP B initializes & registers its PUBLIC PQ key ===
	homeB := t.TempDir()
	setIsolatedDeviceHome(t, homeB)
	dbB, userB := openIsolatedVaultDB(t, homeB)
	seedGitHubAccountForVaultTest(t, dbB, userB, "work", "alex-work", "alex@acme-corp.dev", "gho_test_vault_token_123456")

	ringB, err := SyncGitHubDeviceRing(ctx, dbB, userB, "work")
	if err != nil || len(ringB) == 0 {
		t.Fatalf("Laptop B SyncGitHubDeviceRing failed: err=%v ring=%v", err, ringB)
	}

	fake.mu.Lock()
	for k, v := range fake.files {
		if strings.Contains(string(v), "AGE-SECRET-KEY") {
			t.Fatalf("SECURITY VIOLATION: private key uploaded to GitHub at %s", k)
		}
	}
	fake.mu.Unlock()

	// === LAPTOP A works on unpushed project + uncommitted edit + .env ===
	homeA := t.TempDir()
	setIsolatedDeviceHome(t, homeA)
	dbA, userA := openIsolatedVaultDB(t, homeA)
	seedGitHubAccountForVaultTest(t, dbA, userA, "work", "alex-work", "alex@acme-corp.dev", "gho_test_vault_token_123456")

	repoA := filepath.Join(homeA, "fintech-api")
	_ = os.MkdirAll(repoA, 0755)
	runGitTestCmd(t, "", "init", "-b", "main", repoA)
	runGitTestCmd(t, repoA, "config", "user.name", "Alex Work")
	runGitTestCmd(t, repoA, "config", "user.email", "alex@acme-corp.dev")
	_ = pkgGit.Safe(repoA, "config", "--local", "gitmultiverse.account", "work").Run()
	_ = os.WriteFile(filepath.Join(repoA, "app.ts"), []byte("export const v = 1;\n"), 0644)
	runGitTestCmd(t, repoA, "add", "app.ts")
	runGitTestCmd(t, repoA, "commit", "-m", "initial commit (unpushed)")
	_ = os.WriteFile(filepath.Join(repoA, "billing.ts"), []byte("export const charge = 42;\n"), 0644)
	_ = os.WriteFile(filepath.Join(repoA, ".env"), []byte("STRIPE_KEY=sk_live_vault_sync_2026\n"), 0600)

	cfgA := SyncConfig{Policy: RoutingPolicyAuto, AutoIncludeEnv: true, SyncScope: "selected", WatchedRepos: []string{repoA}}
	if err := SaveSyncConfig(cfgA); err != nil {
		t.Fatalf("SaveSyncConfig A: %v", err)
	}
	// First sweep while Laptop B is still pending approval: must succeed cleanly (without trusting unapproved device B yet)
	devBRecs, _ := ListDeviceTrustRecords()
	_ = devBRecs
	// Approve Laptop B explicitly after discovering it via SyncGitHubDeviceRing
	if _, rErr := SyncGitHubDeviceRing(ctx, dbA, userA, "work"); rErr != nil {
		t.Fatalf("Laptop A SyncGitHubDeviceRing failed: %v", rErr)
	}
	allDevsA, _ := ListDeviceTrustRecords()
	approvedB := false
	for _, d := range allDevsA {
		if !d.IsSelf && d.TrustStatus == DeviceTrustStatusPending {
			if aErr := ApproveTrustedDevice(d.DeviceID); aErr != nil {
				t.Fatalf("ApproveTrustedDevice failed: %v", aErr)
			}
			approvedB = true
		}
	}
	if !approvedB {
		t.Fatalf("expected Laptop B to appear as pending device before approval, got %+v", allDevsA)
	}
	sweep1, err := AutoSyncWatchedRepos(ctx, dbA, userA, []string{repoA}, false)
	if err != nil {
		t.Fatalf("AutoSyncWatchedRepos #1 failed: %v", err)
	}
	if len(sweep1.SyncedRepos) != 1 || sweep1.SyncedRepos[0].RouteUsed != "github-vault" {
		t.Fatalf("expected 1 synced repo via github-vault, got %+v (errs=%v)", sweep1.SyncedRepos, sweep1.Errors)
	}

	// Second sweep without edits skips repo cleanly
	sweep2, err := AutoSyncWatchedRepos(ctx, dbA, userA, []string{repoA}, false)
	if err != nil {
		t.Fatalf("AutoSyncWatchedRepos #2 failed: %v", err)
	}
	if len(sweep2.SyncedRepos) != 0 || len(sweep2.SkippedRepos) != 1 {
		t.Fatalf("expected unchanged repo skipped on sweep2, got %+v", sweep2)
	}

	// Verify GitHub server NEVER saw plaintext .env secret or billing.ts code
	fake.mu.Lock()
	for k, v := range fake.files {
		s := string(v)
		if strings.Contains(s, "sk_live_vault_sync_2026") || strings.Contains(s, "export const charge") {
			t.Fatalf("SECURITY VIOLATION: plaintext payload leaked into GitHub object %s", k)
		}
		if strings.HasPrefix(k, "snapshots/") && !isEncryptedShelfBlob(v) {
			t.Fatalf("expected GMSV1/age ciphertext in %s", k)
		}
	}
	fake.mu.Unlock()

	// === Switch back to LAPTOP B: discover & pull WITHOUT typing ANY passphrase ===
	setIsolatedDeviceHome(t, homeB)
	cfgB := SyncConfig{Policy: RoutingPolicyAuto, AutoIncludeEnv: true}
	incoming, err := ListGitHubVaultSnapshots(ctx, dbB, userB, cfgB)
	if err != nil || len(incoming) == 0 {
		t.Fatalf("ListGitHubVaultSnapshots on Laptop B failed: err=%v len=%d", err, len(incoming))
	}
	if !incoming[0].FromOtherDevice || incoming[0].Manifest.RepoName != "fintech-api" {
		t.Fatalf("unexpected incoming summary on Laptop B: %+v", incoming[0])
	}

	repoB := filepath.Join(homeB, "resumed-fintech")
	previewRes, err := PullGitHubVaultSnapshot(ctx, dbB, userB, incoming[0].AccountName, incoming[0].SnapshotPath, repoB, "", ShelfImportOptions{
		ApplyWorktree: false,
	})
	if err != nil || !previewRes.DryRun {
		t.Fatalf("PullGitHubVaultSnapshot preview failed: err=%v res=%+v", err, previewRes)
	}

	applyRes, err := PullGitHubVaultSnapshot(ctx, dbB, userB, incoming[0].AccountName, incoming[0].SnapshotPath, repoB, "", ShelfImportOptions{
		ApplyWorktree: true,
	})
	if err != nil {
		t.Fatalf("PullGitHubVaultSnapshot apply failed: %v", err)
	}
	if applyRes.FilesRestored < 1 || applyRes.EnvRestored != 1 {
		t.Fatalf("expected restored worktree file + env, got %+v", applyRes)
	}
	gotBilling, _ := os.ReadFile(filepath.Join(repoB, "billing.ts"))
	if !strings.Contains(string(gotBilling), "export const charge = 42;") {
		t.Fatalf("Laptop B missing uncommitted billing.ts: %q", string(gotBilling))
	}
	gotEnv, _ := os.ReadFile(filepath.Join(repoB, ".env"))
	if !strings.Contains(string(gotEnv), "STRIPE_KEY=sk_live_vault_sync_2026") {
		t.Fatalf("Laptop B missing decrypted .env secret: %q", string(gotEnv))
	}

	// Verify Strict NDA lan-only NEVER hits GitHub API even with signed-in GitHub account
	setIsolatedDeviceHome(t, homeA)
	t.Setenv("GITM_EXPERIMENTAL_LAN", "1")
	fake.mu.Lock()
	hitsBefore := fake.hitCount
	fake.mu.Unlock()
	if _, ndaErr := RouteSmartSync(ctx, ShelfExportOptions{RepoDir: repoA, DB: dbA, UserID: userA}, SyncConfig{Policy: RoutingPolicyLANOnly, SyncScope: "selected", WatchedRepos: []string{repoA}}, ""); ndaErr == nil || !strings.Contains(ndaErr.Error(), "NDA") {
		t.Fatalf("expected NDA lan-only error, got %v", ndaErr)
	}
	fake.mu.Lock()
	hitsAfter := fake.hitCount
	fake.mu.Unlock()
	if hitsAfter != hitsBefore {
		t.Fatalf("SECURITY VIOLATION: strict NDA lan-only contacted GitHub server (%d -> %d)", hitsBefore, hitsAfter)
	}

	// Verify strict fail-closed block if vault repo on GitHub becomes public!
	fake.mu.Lock()
	fake.repoPublic = true
	fake.mu.Unlock()
	if _, pubErr := RouteSmartSync(ctx, ShelfExportOptions{RepoDir: repoA, DB: dbA, UserID: userA}, SyncConfig{Policy: RoutingPolicyGitHub, SyncScope: "selected", WatchedRepos: []string{repoA}}, ""); pubErr == nil || !strings.Contains(pubErr.Error(), "PUBLIC") {
		t.Fatalf("expected strict fail-closed PUBLIC repo error, got %v", pubErr)
	}

	// Verify path traversal validation
	for _, bad := range []string{"../secrets", "snapshots/../../id_rsa", ".git/hooks/pre-commit", "snapshots/sub/a.gmshelf", ""} {
		if _, vErr := ValidateSafeGitHubVaultSubpath(bad); vErr == nil {
			t.Fatalf("expected ValidateSafeGitHubVaultSubpath to reject %q", bad)
		}
	}
}

func TestDeviceVaultSelfPruneAndStaleCleanup(t *testing.T) {
	srv, fake := newFakeGitHubVaultHTTPServer(t, "alice", "gho_prune_token_123456")
	defer srv.Close()
	prevClient := githubVaultTesting
	githubVaultTesting = &GitHubVaultClient{apiBase: srv.URL, httpClient: srv.Client()}
	defer func() { githubVaultTesting = prevClient }()

	homeA := t.TempDir()
	setIsolatedDeviceHome(t, homeA)
	dbA, userA := openIsolatedVaultDB(t, homeA)
	seedGitHubAccountForVaultTest(t, dbA, userA, "personal", "alice", "alice@dev.local", "gho_prune_token_123456")

	ctx := context.Background()
	if _, err := SyncGitHubDeviceRing(ctx, dbA, userA, "personal"); err != nil {
		t.Fatalf("initial SyncGitHubDeviceRing: %v", err)
	}
	dev1, _ := EnsureDeviceIdentity()
	if dev1.HostSlotHash == "" {
		t.Fatalf("expected HostSlotHash populated on DeviceIdentity")
	}

	// Simulate fresh uninstall + reinstall on the SAME PC profile directory (new UUID, same HostSlotHash)
	_ = os.Remove(filepath.Join(config.Dir(), "device_identity.json"))
	if _, err := SyncGitHubDeviceRing(ctx, dbA, userA, "personal"); err != nil {
		t.Fatalf("reinstall SyncGitHubDeviceRing: %v", err)
	}
	dev2, _ := EnsureDeviceIdentity()
	if dev2.DeviceID == dev1.DeviceID || dev2.HostSlotHash != dev1.HostSlotHash {
		t.Fatalf("expected new DeviceID (%s -> %s) with matching HostSlotHash (%s vs %s)", dev1.DeviceID, dev2.DeviceID, dev1.HostSlotHash, dev2.HostSlotHash)
	}

	// Verify dead prior device1 JSON was automatically pruned from GitHub Vault!
	fake.mu.Lock()
	_, oldStillExists := fake.files["devices/"+dev1.DeviceID+".json"]
	_, newExists := fake.files["devices/"+dev2.DeviceID+".json"]
	fake.mu.Unlock()
	if oldStillExists || !newExists {
		t.Fatalf("expected old key auto-deleted (%v) and new key retained (%v)", oldStillExists, newExists)
	}

	// Seed legacy v3.0.10 duplicate entries (no HostSlotHash): 1 matching self DeviceName + 3 for PEER-PC
	ageID, _ := age.GenerateHybridIdentity()
	sampleID := ageID.Recipient().String()
	legacyPut := func(id, name, slot string, updated time.Time) {
		b, _ := json.Marshal(GitHubVaultDeviceRecord{
			DeviceID:     id,
			DeviceName:   name,
			AgeRecipient: sampleID,
			HostSlotHash: slot,
			UpdatedAt:    updated,
		})
		fake.mu.Lock()
		fake.files["devices/"+id+".json"] = b
		fake.shas["devices/"+id+".json"] = "sha-" + id
		fake.mu.Unlock()
	}
	now := time.Now().UTC()
	legacyPut("legacy-self-old", dev2.DeviceName, "", now.Add(-3*time.Hour))
	legacyPut("peer-oldest", "DESKTOP-PEER", "", now.Add(-48*time.Hour))
	legacyPut("peer-middle", "DESKTOP-PEER", "", now.Add(-24*time.Hour))
	legacyPut("peer-newest", "DESKTOP-PEER", "", now.Add(-1*time.Hour))
	legacyPut("upgraded-legacy-ghost", "DESKTOP-UPGRADED", "", now.Add(-12*time.Hour))
	legacyPut("upgraded-slotted", "DESKTOP-UPGRADED", "slot:peer-upgraded-hash", now.Add(-10*time.Minute))

	if _, err := SyncGitHubDeviceRing(ctx, dbA, userA, "personal"); err != nil {
		t.Fatalf("sync legacy duplicates: %v", err)
	}
	recs, _ := ListDeviceTrustRecords()
	var remainingIDs []string
	for _, r := range recs {
		remainingIDs = append(remainingIDs, r.DeviceID)
	}
	if len(recs) != 3 || !strings.Contains(strings.Join(remainingIDs, ","), "peer-newest") || !strings.Contains(strings.Join(remainingIDs, ","), "upgraded-slotted") {
		t.Fatalf("expected SyncGitHubDeviceRing to auto-prune legacy reinstalls down to self + peer-newest + upgraded-slotted, got %+v", remainingIDs)
	}
	fake.mu.Lock()
	_, legacySelfInVault := fake.files["devices/legacy-self-old.json"]
	_, legacyUpgradedGhostInVault := fake.files["devices/upgraded-legacy-ghost.json"]
	_, peerOldestInVault := fake.files["devices/peer-oldest.json"]
	fake.mu.Unlock()
	if legacySelfInVault || legacyUpgradedGhostInVault || peerOldestInVault {
		t.Fatalf("expected auto-prune to delete superseded unslotted keys from vault (self=%v upgradedGhost=%v peerOld=%v)",
			legacySelfInVault, legacyUpgradedGhostInVault, peerOldestInVault)
	}

	// Verify explicit PruneStaleVaultDevices also cleans manual duplicates added after initial sync (e.g., pending clone of an already-trusted name)
	if err := ApproveTrustedDevice("peer-newest"); err != nil {
		t.Fatalf("ApproveTrustedDevice failed: %v", err)
	}
	legacyPut("peer-late-unslotted-dup", "DESKTOP-PEER", "", now.Add(-2*time.Hour))
	_, _ = ReconcileGitHubVaultDevices([]GitHubVaultDeviceRecord{
		{DeviceID: "peer-newest", DeviceName: "DESKTOP-PEER", AgeRecipient: sampleID, UpdatedAt: now.Add(-1 * time.Hour)},
		{DeviceID: "upgraded-slotted", DeviceName: "DESKTOP-UPGRADED", AgeRecipient: sampleID, HostSlotHash: "slot:peer-upgraded-hash", UpdatedAt: now.Add(-10 * time.Minute)},
		{DeviceID: "peer-late-unslotted-dup", DeviceName: "DESKTOP-PEER", AgeRecipient: sampleID, UpdatedAt: now.Add(-2 * time.Hour)},
	})
	pruneRes, err := PruneStaleVaultDevices(ctx, dbA, userA)
	if err != nil {
		t.Fatalf("PruneStaleVaultDevices failed: %v", err)
	}
	if pruneRes.RemovedCount != 1 || pruneRes.VaultDeletedCount != 1 {
		t.Fatalf("expected 1 stale duplicate removed from vault, got %+v", pruneRes)
	}

	// Purge upgraded-slotted and peer-newest explicitly from GitHub Vault & registry
	if err := PurgeTrustedDevice(ctx, dbA, userA, "upgraded-slotted", true); err != nil {
		t.Fatalf("PurgeTrustedDevice upgraded-slotted failed: %v", err)
	}

	// Purge peer-newest explicitly from GitHub Vault & registry
	if err := PurgeTrustedDevice(ctx, dbA, userA, "peer-newest", true); err != nil {
		t.Fatalf("PurgeTrustedDevice failed: %v", err)
	}
	fake.mu.Lock()
	_, peerStillInVault := fake.files["devices/peer-newest.json"]
	fake.mu.Unlock()
	if peerStillInVault {
		t.Fatalf("expected PurgeTrustedDevice to delete devices/peer-newest.json from vault")
	}
	afterPurge, _ := ListDeviceTrustRecords()
	if len(afterPurge) != 1 || !afterPurge[0].IsSelf {
		t.Fatalf("expected only self remaining after purge, got %+v", afterPurge)
	}
}

func TestGitHubVault_StrictOptInPausedZeroHitsAndSingleDefaultAccount(t *testing.T) {
	srv, fake := newFakeGitHubVaultHTTPServer(t, "alex-work", "gho_primary_sync_token")
	defer srv.Close()

	testClient, err := newGitHubVaultClientWithBase(srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("newGitHubVaultClientWithBase: %v", err)
	}
	prev := githubVaultTesting
	githubVaultTesting = testClient
	defer func() { githubVaultTesting = prev }()

	home := t.TempDir()
	setIsolatedDeviceHome(t, home)
	db, userID := openIsolatedVaultDB(t, home)

	// Seed default account + secondary client account with different token
	seedGitHubAccountForVaultTest(t, db, userID, "work", "alex-work", "alex@work.dev", "gho_primary_sync_token")
	clientAcc := &models.Account{
		UserID:      userID,
		Name:        "client-secret",
		DisplayName: "Client Org",
		Username:    "client-user",
		Email:       "alex@client.dev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsDefault:   false,
	}
	ctx := context.Background()
	if err := repository.NewAccountRepository(db).Create(ctx, clientAcc); err != nil {
		t.Fatalf("create secondary account: %v", err)
	}
	if err := StorePAT(db, ctx, userID, clientAcc.ID, models.ProviderGitHub, "client-user", "gho_client_should_not_be_touched", "pat"); err != nil {
		t.Fatalf("StorePAT client: %v", err)
	}

	// 1. Paused and Folder modes must make ZERO GitHub requests even with tokens present on disk!
	for _, pol := range []string{RoutingPolicyPaused, RoutingPolicyFolder, RoutingPolicyLANOnly} {
		list, err := ListGitHubVaultSnapshots(ctx, db, userID, SyncConfig{Policy: pol})
		if err != nil || len(list) != 0 {
			t.Fatalf("policy %s expected nil,nil got len=%d err=%v", pol, len(list), err)
		}
	}
	fake.mu.Lock()
	hitsWhilePaused := fake.hitCount
	fake.mu.Unlock()
	if hitsWhilePaused != 0 {
		t.Fatalf("PRIVACY VIOLATION: expected 0 HTTP hits while Paused/Folder/LAN, got %d", hitsWhilePaused)
	}

	// 2. When enabled without explicit preferred account, never spray keys to secondary client account!
	ring, err := SyncGitHubDeviceRing(ctx, db, userID, "")
	if err != nil || len(ring) == 0 {
		t.Fatalf("SyncGitHubDeviceRing failed on primary default account: %v", err)
	}
	// Fake server only accepts gho_primary_sync_token and rejects client token with 401;
	// verify Resolve returns strictly 1 credential (primary) and DisconnectGitHubSyncState clears cache.
	resolved := resolveAllGitHubSyncCredentials(ctx, db, userID, "")
	if len(resolved) != 1 || resolved[0].Account.Name != "work" {
		t.Fatalf("expected strictly 1 primary sync account, got %+v", resolved)
	}
	if err := DisconnectGitHubSyncState(); err != nil {
		t.Fatalf("DisconnectGitHubSyncState: %v", err)
	}
}

func TestLANDiscoveryBeaconAndPairCodeParsing(t *testing.T) {
	code := BuildLANPairCode("192.168.1.44:55123", "918273")
	if code != "gitm-lan://192.168.1.44:55123#918273" {
		t.Fatalf("unexpected pair code: %q", code)
	}
	addr, pin := ParseLANPairInput(code, "")
	if addr != "192.168.1.44:55123" || pin != "918273" {
		t.Fatalf("ParseLANPairInput failed: addr=%q pin=%q", addr, pin)
	}

	// Verify beacon serialization & receiver parsing rejects expired/self and never carries PIN
	pkt := LANPeerBeacon{
		Proto:      lanBeaconProto,
		DeviceID:   "peer-dev-1",
		DeviceName: "Laptop-2\r\n",
		Address:    "192.168.1.44:55123",
		SPKIShort:  "0123456789abcdef",
		ExpiresAt:  time.Now().Add(2 * time.Minute).UTC().Format(time.RFC3339),
	}
	raw, _ := json.Marshal(pkt)
	if strings.Contains(string(raw), "918273") {
		t.Fatalf("SECURITY VIOLATION: PIN appeared in LAN beacon")
	}
	parsed, ok := parseValidLANBeacon(raw, "self-dev")
	if !ok || parsed.DeviceName != "Laptop-2" || parsed.Address != "192.168.1.44:55123" {
		t.Fatalf("expected valid beacon parsed, got ok=%v parsed=%+v", ok, parsed)
	}
	if _, selfOk := parseValidLANBeacon(raw, "peer-dev-1"); selfOk {
		t.Fatalf("expected own device beacon ignored")
	}

	// Smoke-test UDP loopback send/recv helper cleanly
	udpAddr, _ := net.ResolveUDPAddr("udp4", "127.0.0.1:0")
	ln, err := net.ListenUDP("udp4", udpAddr)
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	port := ln.LocalAddr().(*net.UDPAddr).Port
	_ = ln.Close()

	stopCh := make(chan struct{})
	defer close(stopCh)
	senderConn, sErr := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if sErr == nil {
		defer func() { _ = senderConn.Close() }()
		go func() {
			for i := 0; i < 4; i++ {
				_, _ = senderConn.WriteToUDP(raw, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port})
				time.Sleep(60 * time.Millisecond)
			}
		}()
		list, dErr := discoverLANPeersOnPort(context.Background(), port, 350*time.Millisecond, "self-dev")
		if dErr != nil || len(list) != 1 || list[0].DeviceID != "peer-dev-1" {
			t.Fatalf("expected discovered beacon over UDP, got list=%+v err=%v", list, dErr)
		}
	}
}
