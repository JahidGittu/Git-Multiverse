package services

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

type stubProRelay struct {
	hits int
}

func (s *stubProRelay) IsConfigured() bool { return true }
func (s *stubProRelay) PushSnapshot(_ context.Context, _ ShelfManifest, _ []byte) error {
	s.hits++
	return nil
}
func (s *stubProRelay) ListInbox(_ context.Context) ([]ShelfManifest, error) { return nil, nil }

func TestStage5_WorkspaceSyncAllowlistEnvBlockAndScopedDevices(t *testing.T) {
	db, ownerID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	// Seed approved client workspace + personal unrelated device in global ring.
	wsRoot := filepath.Join(tmpHome, "ClientWork")
	repoDir := filepath.Join(wsRoot, "billing-service")
	initCommittedGitRepo(t, repoDir, "Client Dev", "dev@client.example")

	wsSum, err := CreateWorkspace(ctx, db, ownerID, CreateWorkspaceInput{
		Name:           "Client Confidential",
		Kind:           models.WorkspaceKindClient,
		RootPath:       wsRoot,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}

	// Register a global personal peer device NOT enrolled inside Client Confidential.
	foreignDevID, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity foreign: %v", err)
	}
	personalOnlyDir := filepath.Join(tmpHome, ".config", "gitmultiverse")
	_ = os.MkdirAll(personalOnlyDir, 0700)
	deviceTrustMu.Lock()
	reg := loadDeviceTrustRegistryLocked()
	reg["foreign-personal-laptop"] = DeviceTrustRecord{
		DeviceID:     "foreign-personal-laptop",
		DeviceName:   "Personal Gaming Rig",
		Source:       "github-vault",
		AgeRecipient: foreignDevID.Recipient().String(),
		TrustStatus:  DeviceTrustStatusTrusted,
	}
	_ = saveDeviceTrustRegistryLocked(reg)
	deviceTrustMu.Unlock()

	// Enroll a legitimate Client Workspace device (second PQ identity to verify isolation!).
	teamDevID, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity team: %v", err)
	}
	if _, eErr := EnrollWorkspaceDevice(ctx, db, ownerID, wsSum.Slug, ownerID, "ws-client-dev-2", "Team Laptop B", "", teamDevID.Recipient().String(), false); eErr != nil {
		t.Fatalf("EnrollWorkspaceDevice: %v", eErr)
	}
	if aErr := ApproveEnrolledVaultDevice(ctx, db, ownerID, wsSum.Slug, "ws-client-dev-2"); aErr != nil {
		t.Fatalf("ApproveEnrolledVaultDevice: %v", aErr)
	}

	// 1. Register a stub ProRelay + Personal OneDrive sync folder -> isolated workspace must block BOTH!
	relay := &stubProRelay{}
	RegisterProRelayProvider(relay)
	defer RegisterProRelayProvider(nil)

	personalOneDrive := filepath.Join(tmpHome, "PersonalOneDrive")
	approvedClientFolder := filepath.Join(tmpHome, "ApprovedClientFolder")
	_ = os.MkdirAll(personalOneDrive, 0755)
	_ = os.MkdirAll(approvedClientFolder, 0755)

	if _, sErr := RouteSmartSync(ctx, ShelfExportOptions{
		DB:      db,
		UserID:  ownerID,
		RepoDir: repoDir,
	}, SyncConfig{
		Policy:       RoutingPolicyAuto,
		SyncFolder:   personalOneDrive,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}, ""); sErr == nil {
		t.Fatalf("SECURITY VIOLATION: isolated workspace fell back to ProRelay or unapproved personalOneDrive!")
	}
	if relay.hits != 0 {
		t.Fatalf("SECURITY VIOLATION: isolated workspace hit ProRelay %d times", relay.hits)
	}
	if snaps, _ := ListSyncFolderSnapshots(personalOneDrive); len(snaps) != 0 {
		t.Fatalf("SECURITY VIOLATION: wrote %d snapshot(s) into unapproved personalOneDrive", len(snaps))
	}

	// 2. Explicitly disallow .env in handoff (default) -> IncludeEnv=true refuses clearly.
	if _, uErr := UpsertWorkspaceSyncPolicy(ctx, db, ownerID, wsSum.Slug, UpsertWorkspaceSyncRouteInput{
		AllowedDestinations: []string{models.SyncRouteSyncFolder},
		AllowedSyncFolders:  []string{approvedClientFolder},
		AllowProRelay:       false,
		AllowEnvInHandoff:   false,
	}); uErr != nil {
		t.Fatalf("UpsertWorkspaceSyncPolicy: %v", uErr)
	}
	if _, sErr := RouteSmartSync(ctx, ShelfExportOptions{
		DB:         db,
		UserID:     ownerID,
		RepoDir:    repoDir,
		IncludeEnv: true,
	}, SyncConfig{
		Policy:       RoutingPolicyFolder,
		SyncFolder:   approvedClientFolder,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}, ""); sErr == nil || !strings.Contains(sErr.Error(), ".env") {
		t.Fatalf("expected AllowEnvInHandoff=false to block IncludeEnv=true, got: %v", sErr)
	}

	// Unallowlisted folder even when sync-folder route enabled -> refuses!
	if _, sErr := RouteSmartSync(ctx, ShelfExportOptions{
		DB:      db,
		UserID:  ownerID,
		RepoDir: repoDir,
	}, SyncConfig{
		Policy:       RoutingPolicyFolder,
		SyncFolder:   personalOneDrive,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}, ""); sErr == nil {
		t.Fatalf("expected unapproved personalOneDrive outside AllowedSyncFolders to be refused")
	}

	// 3. Approved folder succeeds cleanly -> foreign personal device key CANNOT decrypt ciphertext!
	res, err := RouteSmartSync(ctx, ShelfExportOptions{
		DB:      db,
		UserID:  ownerID,
		RepoDir: repoDir,
	}, SyncConfig{
		Policy:       RoutingPolicyFolder,
		SyncFolder:   approvedClientFolder,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}, "")
	if err != nil || res.RouteUsed != "sync-folder" {
		t.Fatalf("expected approved folder sync success, got %+v err=%v", res, err)
	}

	txs, txErr := ListSyncTransferSessions(ctx, db, ownerID, wsSum.Slug, repoDir, 10)
	if txErr != nil || len(txs) == 0 || txs[0].Status != models.TransferStatusCompleted {
		t.Fatalf("expected completed SyncTransferSession recorded, got %+v err=%v", txs, txErr)
	}

	snaps, _ := ListSyncFolderSnapshots(approvedClientFolder)
	if len(snaps) != 1 {
		t.Fatalf("expected 1 snapshot in approvedClientFolder, got %d", len(snaps))
	}
	cipherRaw, _ := os.ReadFile(snaps[0].Path)
	// Foreign non-workspace device identity must FAIL to unwrap .gmshelf!
	if _, decErr := decryptBytesWithAgeSlots(cipherRaw, []age.Identity{foreignDevID}, maxCompressedArchiveCap); decErr == nil {
		t.Fatalf("SECURITY VIOLATION: global unrelated personal device unwrapped confidential client .gmshelf!")
	}
	// Enrolled workspace Team Laptop B device identity SUCCEEDS in unwrapping!
	if _, decErr := decryptBytesWithAgeSlots(cipherRaw, []age.Identity{teamDevID}, maxCompressedArchiveCap); decErr != nil {
		t.Fatalf("expected enrolled workspace device to unwrap client .gmshelf, got: %v", decErr)
	}
}

func TestStage5_OfflineTrustRefreshAndFreshManifestGate(t *testing.T) {
	db, ownerID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsRoot := filepath.Join(tmpHome, "FreshOrg")
	repoDir := filepath.Join(wsRoot, "core-api")
	initCommittedGitRepo(t, repoDir, "Org Dev", "org@example.com")
	syncFolder := filepath.Join(tmpHome, "OrgFolder")
	_ = os.MkdirAll(syncFolder, 0755)

	wsSum, err := CreateWorkspace(ctx, db, ownerID, CreateWorkspaceInput{
		Name:           "Fresh Manifest Org",
		Kind:           models.WorkspaceKindOrganization,
		RootPath:       wsRoot,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}

	if _, uErr := UpsertWorkspaceSyncPolicy(ctx, db, ownerID, wsSum.Slug, UpsertWorkspaceSyncRouteInput{
		AllowedDestinations:  []string{models.SyncRouteSyncFolder},
		AllowedSyncFolders:   []string{syncFolder},
		RequireFreshManifest: true,
	}); uErr != nil {
		t.Fatalf("UpsertWorkspaceSyncPolicy: %v", uErr)
	}

	// No manifest yet -> RouteSmartSync must FAIL CLOSED!
	if _, sErr := RouteSmartSync(ctx, ShelfExportOptions{
		DB:      db,
		UserID:  ownerID,
		RepoDir: repoDir,
	}, SyncConfig{
		Policy:       RoutingPolicyFolder,
		SyncFolder:   syncFolder,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}, ""); sErr == nil || !strings.Contains(strings.ToLower(sErr.Error()), "manifest") {
		t.Fatalf("expected missing fresh manifest fail-closed error, got: %v", sErr)
	}

	// Issue fresh signed manifest + export to repo -> RefreshWorkspaceTrustBeforeSync succeeds & sync unblocks!
	if _, mErr := IssueSignedWorkspaceManifest(ctx, db, ownerID, wsSum.Slug, IssueManifestOptions{
		Threshold:       1,
		TTLHours:        24,
		ExportToRepoDir: repoDir,
	}); mErr != nil {
		t.Fatalf("IssueSignedWorkspaceManifest: %v", mErr)
	}
	tr, trErr := RefreshWorkspaceTrustBeforeSync(ctx, db, ownerID, wsSum.Slug, repoDir)
	if trErr != nil || !tr.ManifestValid || tr.ManifestSequence != 1 {
		t.Fatalf("expected valid manifest #1 on trust refresh, got %+v err=%v", tr, trErr)
	}

	if res, sErr := RouteSmartSync(ctx, ShelfExportOptions{
		DB:      db,
		UserID:  ownerID,
		RepoDir: repoDir,
	}, SyncConfig{
		Policy:       RoutingPolicyFolder,
		SyncFolder:   syncFolder,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}, ""); sErr != nil || res.RouteUsed != "sync-folder" {
		t.Fatalf("expected sync allowed once valid fresh manifest present, got %+v err=%v", res, sErr)
	}

	// Tamper repo manifest JSON on disk -> RefreshWorkspaceTrustBeforeSync must reject!
	manifestFile := filepath.Join(repoDir, ".gitmultiverse", "workspace-manifest.json")
	raw, _ := os.ReadFile(manifestFile)
	tampered := strings.Replace(string(raw), wsSum.Slug, "hijacked-org", 1)
	_ = os.WriteFile(manifestFile, []byte(tampered), 0644)
	if _, badTrErr := RefreshWorkspaceTrustBeforeSync(ctx, db, ownerID, wsSum.Slug, repoDir); badTrErr == nil {
		t.Fatalf("SECURITY VIOLATION: expected tampered workspace-manifest.json to fail trust refresh!")
	}
}

func TestStage5_DivergentWorktreeConflictPreservationNoSilentOverwrite(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	// Create shared repo at C1 and clone to Laptop B at same HEAD C1.
	src := filepath.Join(tmpHome, "laptopA", "app")
	initCommittedGitRepo(t, src, "Dev A", "a@example.com")
	_ = os.WriteFile(filepath.Join(src, "shared.go"), []byte("package main\nvar v = 0\n"), 0644)
	runGitTestCmd(t, src, "add", "shared.go")
	runGitTestCmd(t, src, "commit", "-m", "add shared.go")

	dst := filepath.Join(tmpHome, "laptopB", "app")
	runGitTestCmd(t, "", "clone", src, dst)
	runGitTestCmd(t, dst, "config", "user.name", "Dev B")
	runGitTestCmd(t, dst, "config", "user.email", "b@example.com")

	// Laptop A makes uncommitted edits to shared.go + new_only_a.txt + .env
	_ = os.WriteFile(filepath.Join(src, "shared.go"), []byte("package main\nvar v = 1 // from Laptop A\n"), 0644)
	_ = os.WriteFile(filepath.Join(src, "new_only_a.txt"), []byte("added on A\n"), 0644)
	_ = os.WriteFile(filepath.Join(src, ".env"), []byte("API_KEY=from_A\n"), 0600)

	shelfPath := filepath.Join(tmpHome, "handoff.gmshelf")
	expRes, err := ExportRepoShelfBundle(ctx, ShelfExportOptions{
		RepoDir:    src,
		OutPath:    shelfPath,
		Passphrase: "ConflictSafe#2026",
		IncludeEnv: true,
	})
	if err != nil {
		t.Fatalf("ExportRepoShelfBundle: %v", err)
	}
	if expRes.Manifest.BaseHeadSHA == "" || expRes.Manifest.WorktreeDigests["shared.go"] == "" {
		t.Fatalf("expected BaseHeadSHA and WorktreeDigests populated, got %+v", expRes.Manifest)
	}

	// Laptop B ALSO modifies uncommitted shared.go AND keeps its own .env!
	_ = os.WriteFile(filepath.Join(dst, "shared.go"), []byte("package main\nvar v = 2 // KEEP LAPTOP B WORK\n"), 0644)
	_ = os.WriteFile(filepath.Join(dst, ".env"), []byte("API_KEY=keep_B\n"), 0600)

	// 1. Dry-run preview detects conflict on shared.go without touching disk.
	dry, err := ImportRepoShelfBundleWithOptions(ctx, nil, uuid.Nil, shelfPath, dst, "ConflictSafe#2026", ShelfImportOptions{
		ApplyWorktree: false,
	})
	if err != nil {
		t.Fatalf("dry-run import: %v", err)
	}
	if !dry.HasConflict || len(dry.ConflictFiles) != 1 || dry.ConflictFiles[0] != "shared.go" {
		t.Fatalf("expected dry-run ConflictFiles=['shared.go'], got %+v", dry)
	}

	// 2. Abort-safe refuses overwriting colliding local edit even with Force=true.
	aborted, err := ImportRepoShelfBundleWithOptions(ctx, nil, uuid.Nil, shelfPath, dst, "ConflictSafe#2026", ShelfImportOptions{
		ApplyWorktree:    true,
		Force:            true,
		ConflictStrategy: models.ShelfConflictAbortSafe,
	})
	if err != nil || !aborted.HasConflict || aborted.SafetyCheckpointID == "" {
		t.Fatalf("expected abort-safe with checkpoint and HasConflict=true, got %+v err=%v", aborted, err)
	}
	localShared, _ := os.ReadFile(filepath.Join(dst, "shared.go"))
	if !strings.Contains(string(localShared), "KEEP LAPTOP B WORK") {
		t.Fatalf("abort-safe overwrote local edit! got %q", string(localShared))
	}

	// 3. Keep-both restores new_only_a.txt, preserves local shared.go & .env, and saves incoming shared.go cleanly!
	kept, err := ImportRepoShelfBundleWithOptions(ctx, nil, uuid.Nil, shelfPath, dst, "ConflictSafe#2026", ShelfImportOptions{
		ApplyWorktree:    true,
		Force:            true,
		ConflictStrategy: models.ShelfConflictKeepBoth,
	})
	if err != nil || !kept.HasConflict || kept.SavedConflictDir == "" || kept.FilesRestored != 1 {
		t.Fatalf("expected keep-both to save sidecar & restore 1 clean file, got %+v err=%v", kept, err)
	}
	localSharedAfter, _ := os.ReadFile(filepath.Join(dst, "shared.go"))
	if !strings.Contains(string(localSharedAfter), "KEEP LAPTOP B WORK") {
		t.Fatalf("keep-both overwrote local edit! got %q", string(localSharedAfter))
	}
	incomingSaved, _ := os.ReadFile(filepath.Join(kept.SavedConflictDir, "shared.go"))
	if !strings.Contains(string(incomingSaved), "from Laptop A") {
		t.Fatalf("expected incoming shared.go preserved under %s, got %q", kept.SavedConflictDir, string(incomingSaved))
	}
	newOnly, _ := os.ReadFile(filepath.Join(dst, "new_only_a.txt"))
	if !strings.Contains(string(newOnly), "added on A") {
		t.Fatalf("expected non-colliding new_only_a.txt restored, got %q", string(newOnly))
	}
	envAfter, _ := os.ReadFile(filepath.Join(dst, ".env"))
	if !strings.Contains(string(envAfter), "keep_B") {
		t.Fatalf("keep-both clobbered local .env during conflict! got %q", string(envAfter))
	}
}

func TestStage5_CrossTenantIsolationAndResumableTransferMatrix(t *testing.T) {
	db, aliceID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	bobID := uuid.New()
	if err := db.Exec(
		"INSERT INTO users (id, email, full_name, is_guest, is_active) VALUES (?, ?, ?, 0, 1)",
		bobID.String(), "bob@tenant2.example", "Bob",
	).Error; err != nil {
		t.Fatalf("insert bob: %v", err)
	}

	wsAlice, err := CreateWorkspace(ctx, db, aliceID, CreateWorkspaceInput{
		Name:           "Alice Top Secret",
		Kind:           models.WorkspaceKindClient,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace alice: %v", err)
	}
	wsID, _ := uuid.Parse(wsAlice.ID)

	// Cross-tenant matrix: Bob targeting Alice's workspace by UUID OR slug must fail closed.
	for _, targetIdent := range []string{wsAlice.ID, wsAlice.Slug} {
		if _, gErr := GetWorkspaceSyncPolicy(ctx, db, bobID, targetIdent); gErr == nil {
			t.Fatalf("SECURITY VIOLATION: Bob read Alice sync policy via %q", targetIdent)
		}
		if _, uErr := UpsertWorkspaceSyncPolicy(ctx, db, bobID, targetIdent, UpsertWorkspaceSyncRouteInput{
			AllowedDestinations: []string{models.SyncRouteSyncFolder},
		}); uErr == nil {
			t.Fatalf("SECURITY VIOLATION: Bob mutated Alice sync policy via %q", targetIdent)
		}
		if _, rErr := RefreshWorkspaceTrustBeforeSync(ctx, db, bobID, targetIdent, ""); rErr == nil {
			t.Fatalf("SECURITY VIOLATION: Bob refreshed Alice workspace trust via %q", targetIdent)
		}
	}

	// Standard Workspace Member inside Alice's workspace ALSO cannot alter workspace sync route settings!
	charlieID := uuid.New()
	_ = db.Exec("INSERT INTO users (id, email, full_name, is_guest, is_active) VALUES (?, ?, ?, 0, 1)", charlieID.String(), "charlie@example", "Charlie")
	_ = db.Create(&models.WorkspaceMembership{
		ID:          uuid.New(),
		WorkspaceID: wsID,
		UserID:      charlieID,
		Role:        models.WorkspaceRoleMember,
		Status:      models.MembershipStatusActive,
	}).Error
	if _, mErr := UpsertWorkspaceSyncPolicy(ctx, db, charlieID, wsAlice.Slug, UpsertWorkspaceSyncRouteInput{
		AllowedDestinations: []string{models.SyncRouteProRelay},
		AllowProRelay:       true,
	}); mErr == nil {
		t.Fatalf("SECURITY VIOLATION: standard member altered workspace sync route policy!")
	}

	// Resumable Transfer Session lifecycle check.
	payload := []byte("encrypted-shelf-blob-demo")
	sum := sha256.Sum256(payload)
	tx := StartSyncTransferSession(ctx, db, &wsID, filepath.Join(tmpHome, "repo"), ShelfManifest{
		SnapshotID:      "snap1234",
		RepoFingerprint: "fp-demo-1",
		BaseHeadSHA:     "deadbeef",
		VectorClock:     map[string]uint64{"dev1": 3},
	}, models.TransferDirOutbound, models.SyncRouteGitHubVault, "alice/gitmultiverse-sync-vault", payload)
	if tx == nil || tx.Status != models.TransferStatusTransferring {
		t.Fatalf("expected active TransferStatusTransferring session, got %+v", tx)
	}
	resumable, fErr := FindResumableSyncTransfer(ctx, db, "fp-demo-1", hex.EncodeToString(sum[:]))
	if fErr != nil || resumable == nil || resumable.TransferID != tx.TransferID {
		t.Fatalf("expected resumable transfer match, got %+v err=%v", resumable, fErr)
	}
	AdvanceSyncTransferSession(ctx, db, tx, int64(len(payload)), models.TransferStatusCompleted, "")
	list, _ := ListSyncTransferSessions(ctx, db, aliceID, wsAlice.Slug, "", 10)
	if len(list) == 0 || list[0].Status != models.TransferStatusCompleted || list[0].ConfirmedBytes != int64(len(payload)) {
		t.Fatalf("expected completed transfer after resume, got %+v", list)
	}
}

// --- Stage 5 Fuzz Targets (Spec Sec. 13) ---

func FuzzInspectVaultMetadataHeader(f *testing.F) {
	validMeta, _ := json.Marshal(VaultObjectMetadata{
		SchemaVersion:  "3.0",
		VaultID:        "v-1",
		WorkspaceID:    "ws-1",
		EnvironmentID:  "production",
		Classification: "production",
		PolicyVersion:  1,
		SecretVersion:  2,
		KeyEpoch:       1,
	})
	f.Add("# GITM-VAULT-VER=3\n# GITM-META=" + base64.StdEncoding.EncodeToString(validMeta) + "\nDB_PASS=enc:v3:abc\n")
	f.Add("# GITM-VAULT-VER=2\nFOO=enc:v2:bar\n")
	f.Add("# GITM-META=not-valid-base64!!!\n")
	f.Add("")
	f.Fuzz(func(t *testing.T, raw string) {
		meta, _, err := inspectVaultMetadataFromRaw([]byte(raw))
		if err != nil || meta == nil {
			return
		}
		if strings.TrimSpace(meta.VaultID) == "" || strings.TrimSpace(meta.WorkspaceID) == "" {
			t.Fatalf("inspectVaultMetadataFromRaw returned metadata with empty VaultID or WorkspaceID: %+v", meta)
		}
	})
}

func FuzzVerifySignedWorkspaceManifestJSON(f *testing.F) {
	f.Add(`{"payload":{"schemaVersion":"gitm-manifest/1","workspaceId":"ws-1","sequence":1,"threshold":1,"expiresAt":"2099-01-01T00:00:00Z"},"canonicalDigest":"abc","signatures":[]}`)
	f.Add(`{}`)
	f.Add(`not-json`)
	f.Fuzz(func(t *testing.T, rawJSON string) {
		var env SignedWorkspaceManifest
		if err := json.Unmarshal([]byte(rawJSON), &env); err != nil {
			return
		}
		validCount, err := VerifySignedWorkspaceManifest(&env, nil, time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC))
		if err == nil && len(env.Signatures) == 0 {
			t.Fatalf("VerifySignedWorkspaceManifest accepted unsigned manifest! validCount=%d", validCount)
		}
	})
}

func FuzzSanitizeAllowedSyncDestinations(f *testing.F) {
	f.Add("lan-direct,github-vault", false)
	f.Add("github-vault,pro-relay", false)
	f.Add("sync-folder,pro-relay", true)
	f.Add("../evil,ssh://bad", false)
	f.Fuzz(func(t *testing.T, csv string, allowProRelay bool) {
		dests := strings.Split(csv, ",")
		out, err := sanitizeAllowedDestinations(dests, allowProRelay)
		if err != nil {
			return
		}
		for _, d := range out {
			if d == models.SyncRouteProRelay && !allowProRelay {
				t.Fatalf("sanitizeAllowedDestinations leaked pro-relay when allowProRelay=false: %v", out)
			}
		}
	})
}
