package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
)

func initSimpleGitRepoForSecurityTest(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	runGitTestCmd(t, "", "init", dir)
	runGitTestCmd(t, dir, "config", "user.name", "Sec Tester")
	runGitTestCmd(t, dir, "config", "user.email", "sec@real.dev")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Test Repo\n"), 0644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGitTestCmd(t, dir, "add", "README.md")
	runGitTestCmd(t, dir, "commit", "-m", "init")
}

func TestP0_DefaultDenySyncScopeAndAuthorizeSync(t *testing.T) {
	tmpHome := t.TempDir()
	setIsolatedDeviceHome(t, tmpHome)

	if _, err := EnsureDeviceIdentity(); err != nil {
		t.Fatalf("EnsureDeviceIdentity: %v", err)
	}

	approvedRepo := filepath.Join(tmpHome, "Projects", "approved-app")
	unapprovedRepo := filepath.Join(tmpHome, "Projects", "unapproved-app")
	initSimpleGitRepoForSecurityTest(t, approvedRepo)
	initSimpleGitRepoForSecurityTest(t, unapprovedRepo)

	syncFolder := filepath.Join(tmpHome, "SyncInbox")
	_ = os.MkdirAll(syncFolder, 0755)
	ctx := context.Background()

	// Fresh default config must deny everything.
	defaultCfg := LoadSyncConfig()
	if IsRepoWatchedForSync(defaultCfg, approvedRepo) {
		t.Fatalf("expected fresh default SyncConfig to deny %s", approvedRepo)
	}

	cases := []struct {
		name          string
		cfg           SyncConfig
		expectWatched bool
	}{
		{
			name: "paused mode rejects even watched repo while keeping allowlist",
			cfg: SyncConfig{
				Policy:       "paused",
				SyncScope:    "selected",
				WatchedRepos: []string{approvedRepo},
				SyncFolder:   syncFolder,
			},
			expectWatched: true,
		},
		{
			name: "all scope rejected by default-deny boundary",
			cfg: SyncConfig{
				Policy:     "folder",
				SyncScope:  "all",
				SyncFolder: syncFolder,
			},
			expectWatched: false,
		},
		{
			name: "workspace scope blocked until v3 membership exists",
			cfg: SyncConfig{
				Policy:     "folder",
				SyncScope:  "workspace",
				SyncFolder: syncFolder,
			},
			expectWatched: false,
		},
		{
			name: "selected scope with empty allowlist denies",
			cfg: SyncConfig{
				Policy:     "folder",
				SyncScope:  "selected",
				SyncFolder: syncFolder,
			},
			expectWatched: false,
		},
	}

	for _, tc := range cases {
		if got := IsRepoWatchedForSync(tc.cfg, approvedRepo); got != tc.expectWatched {
			t.Fatalf("%s: expected IsRepoWatchedForSync == %v, got %v", tc.name, tc.expectWatched, got)
		}
		if err := AuthorizeSync(tc.cfg, approvedRepo, "", false); err == nil {
			t.Fatalf("%s: expected AuthorizeSync to return error", tc.name)
		}
		if _, err := RouteSmartSync(ctx, ShelfExportOptions{
			RepoDir:    approvedRepo,
			Passphrase: "Pass#Regression1",
		}, tc.cfg, ""); err == nil {
			t.Fatalf("%s: expected RouteSmartSync to fail closed", tc.name)
		}
	}

	// Even with AllowOneOffUnwatched=true, paused mode must stay strictly blocked.
	pausedCfg := SyncConfig{
		Policy:         "paused",
		SyncScope:    "selected",
		WatchedRepos: []string{approvedRepo},
		SyncFolder:   syncFolder,
	}
	if err := AuthorizeSync(pausedCfg, approvedRepo, "", true); err == nil {
		t.Fatalf("expected paused config to block even AllowOneOffUnwatched=true")
	}

	// Valid selected config with non-empty allowlist allows only approvedRepo by default.
	validCfg := SyncConfig{
		Policy:         "folder",
		SyncScope:    "selected",
		WatchedRepos: []string{approvedRepo},
		SyncFolder:   syncFolder,
	}
	if err := SaveSyncConfig(validCfg); err != nil {
		t.Fatalf("SaveSyncConfig: %v", err)
	}
	reloaded := LoadSyncConfig()
	if !IsRepoWatchedForSync(reloaded, approvedRepo) {
		t.Fatalf("expected approvedRepo %s to be watched after SaveSyncConfig", approvedRepo)
	}
	if IsRepoWatchedForSync(reloaded, unapprovedRepo) {
		t.Fatalf("expected unapprovedRepo %s NOT to be watched", unapprovedRepo)
	}

	// Unapproved repo fails closed unless explicitly marked AllowOneOffUnwatched=true.
	if _, err := RouteSmartSync(ctx, ShelfExportOptions{
		RepoDir:    unapprovedRepo,
		Passphrase: "Pass#Regression1",
	}, reloaded, ""); err == nil {
		t.Fatalf("expected unapproved repo to fail closed when AllowOneOffUnwatched is false")
	}

	if res, err := RouteSmartSync(ctx, ShelfExportOptions{
		RepoDir:              unapprovedRepo,
		Passphrase:           "Pass#Regression1",
		AllowOneOffUnwatched: true,
	}, reloaded, ""); err != nil || res.RouteUsed != "sync-folder" {
		t.Fatalf("expected explicit one-off unapproved sync to succeed, got res=%+v err=%v", res, err)
	}

	if res, err := RouteSmartSync(ctx, ShelfExportOptions{
		RepoDir:    approvedRepo,
		Passphrase: "Pass#Regression1",
	}, reloaded, ""); err != nil || res.RouteUsed != "sync-folder" {
		t.Fatalf("expected approved repo sync to succeed, got res=%+v err=%v", res, err)
	}
}

func TestP0_CloneStrictIdentityRejectsSilentDefaultFallback(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	setIsolatedDeviceHome(t, tmpHome)

	ctx := context.Background()
	accRepo := repository.NewAccountRepository(db)

	if err := accRepo.Create(ctx, &models.Account{
		UserID:      userID,
		Name:        "alice",
		DisplayName: "Alice Work",
		Username:    "alice-dev",
		Email:       "alice@real.dev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsDefault:   true,
	}); err != nil {
		t.Fatalf("create alice account: %v", err)
	}
	if err := accRepo.Create(ctx, &models.Account{
		UserID:      userID,
		Name:        "bob",
		DisplayName: "Bob Personal",
		Username:    "bob-dev",
		Email:       "bob@real.dev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   false,
	}); err != nil {
		t.Fatalf("create bob account: %v", err)
	}

	interceptor := NewGitInterceptor(db, config.NewConfig())
	err := interceptor.InterceptCommand([]string{
		"clone",
		"https://github.com/stranger-org/thirdparty-repo.git",
		filepath.Join(tmpHome, "stranger-clone"),
	})
	if err == nil {
		t.Fatalf("expected multi-account external clone without match to fail closed instead of falling back to IsDefault account")
	}

	// Single-account setup with explicit IsDefault may still resolve cleanly.
	dbSingle, userSingle, homeSingle := setupTestEnvAndDB(t)
	setIsolatedDeviceHome(t, homeSingle)
	if err := repository.NewAccountRepository(dbSingle).Create(ctx, &models.Account{
		UserID:      userSingle,
		Name:        "solo",
		DisplayName: "Solo Dev",
		Username:    "solo-dev",
		Email:       "solo@real.dev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
	}); err != nil {
		t.Fatalf("create solo account: %v", err)
	}

	srcRepo := filepath.Join(homeSingle, "local-src")
	dstRepo := filepath.Join(homeSingle, "local-dst")
	initSimpleGitRepoForSecurityTest(t, srcRepo)

	singleInterceptor := NewGitInterceptor(dbSingle, config.NewConfig())
	if err := singleInterceptor.InterceptCommand([]string{"clone", srcRepo, dstRepo}); err != nil {
		t.Fatalf("expected single explicit-default local clone to succeed cleanly, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dstRepo, ".git")); statErr != nil {
		t.Fatalf("expected cloned .git directory in %s: %v", dstRepo, statErr)
	}
}

func TestP1_DeviceTrustRegistryLifecycleAndTamperQuarantine(t *testing.T) {
	tmpHome := t.TempDir()
	setIsolatedDeviceHome(t, tmpHome)

	if _, err := EnsureDeviceIdentity(); err != nil {
		t.Fatalf("EnsureDeviceIdentity: %v", err)
	}
	if _, err := EnsureLocalEnvIdentity(); err != nil {
		t.Fatalf("EnsureLocalEnvIdentity: %v", err)
	}

	id1, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity #1: %v", err)
	}
	id2, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity #2: %v", err)
	}
	peerRecip1 := id1.Recipient().String()
	peerRecip2 := id2.Recipient().String()

	// 1. Newly seen remote device must start pending and stay excluded from recipients.
	if _, err := ReconcileGitHubVaultDevices([]GitHubVaultDeviceRecord{
		{
			DeviceID:     "peer-laptop-b",
			DeviceName:   "Laptop B",
			AgeRecipient: peerRecip1,
		},
	}); err != nil {
		t.Fatalf("ReconcileGitHubVaultDevices initial: %v", err)
	}

	recs, err := ListDeviceTrustRecords()
	if err != nil {
		t.Fatalf("ListDeviceTrustRecords: %v", err)
	}
	var found *DeviceTrustRecord
	for i := range recs {
		if recs[i].DeviceID == "peer-laptop-b" {
			found = &recs[i]
			break
		}
	}
	if found == nil || found.TrustStatus != DeviceTrustStatusPending {
		t.Fatalf("expected unseen remote device in pending state, got %+v", found)
	}
	if slices.Contains(CollectTrustedDeviceAgeRecipients(), peerRecip1) {
		t.Fatalf("pending remote device key must NOT be included in CollectTrustedDeviceAgeRecipients")
	}

	// 2. Explicit approval trusts peerRecip1.
	if err := ApproveTrustedDevice("peer-laptop-b"); err != nil {
		t.Fatalf("ApproveTrustedDevice: %v", err)
	}
	if !slices.Contains(CollectTrustedDeviceAgeRecipients(), peerRecip1) {
		t.Fatalf("expected approved peerRecip1 in CollectTrustedDeviceAgeRecipients")
	}

	// 3. Remote key mutation on a trusted device triggers quarantine + TamperAlert!
	if _, err := ReconcileGitHubVaultDevices([]GitHubVaultDeviceRecord{
		{
			DeviceID:     "peer-laptop-b",
			DeviceName:   "Laptop B",
			AgeRecipient: peerRecip2,
		},
	}); err != nil {
		t.Fatalf("ReconcileGitHubVaultDevices key-swap: %v", err)
	}

	recsAfterTamper, err := ListDeviceTrustRecords()
	if err != nil {
		t.Fatalf("ListDeviceTrustRecords after tamper: %v", err)
	}
	found = nil
	for i := range recsAfterTamper {
		if recsAfterTamper[i].DeviceID == "peer-laptop-b" {
			found = &recsAfterTamper[i]
			break
		}
	}
	if found == nil || found.TrustStatus != DeviceTrustStatusPending || strings.TrimSpace(found.TamperAlert) == "" {
		t.Fatalf("expected key-swapped device quarantined to pending with TamperAlert, got %+v", found)
	}
	activeRecips := CollectTrustedDeviceAgeRecipients()
	if slices.Contains(activeRecips, peerRecip1) || slices.Contains(activeRecips, peerRecip2) {
		t.Fatalf("expected quarantined device keys excluded from recipients, got %v", activeRecips)
	}

	// 4. Re-approve verified key, then revoke permanently.
	if err := ApproveTrustedDevice("peer-laptop-b"); err != nil {
		t.Fatalf("re-approve peer-laptop-b: %v", err)
	}
	if !slices.Contains(CollectTrustedDeviceAgeRecipients(), peerRecip2) {
		t.Fatalf("expected re-approved peerRecip2 in CollectTrustedDeviceAgeRecipients")
	}
	if err := RevokeTrustedDevice("peer-laptop-b"); err != nil {
		t.Fatalf("RevokeTrustedDevice: %v", err)
	}
	if slices.Contains(CollectTrustedDeviceAgeRecipients(), peerRecip2) {
		t.Fatalf("expected revoked device excluded from CollectTrustedDeviceAgeRecipients")
	}

	// Subsequent remote vault syncs must NOT resurrect a revoked device.
	if _, err := ReconcileGitHubVaultDevices([]GitHubVaultDeviceRecord{
		{
			DeviceID:     "peer-laptop-b",
			DeviceName:   "Laptop B",
			AgeRecipient: peerRecip2,
		},
	}); err != nil {
		t.Fatalf("ReconcileGitHubVaultDevices after revoke: %v", err)
	}
	recsFinal, err := ListDeviceTrustRecords()
	if err != nil {
		t.Fatalf("ListDeviceTrustRecords final: %v", err)
	}
	found = nil
	for i := range recsFinal {
		if recsFinal[i].DeviceID == "peer-laptop-b" {
			found = &recsFinal[i]
			break
		}
	}
	if found == nil || found.TrustStatus != DeviceTrustStatusRevoked {
		t.Fatalf("expected revoked device to remain permanently revoked across syncs, got %+v", found)
	}
	if slices.Contains(CollectTrustedDeviceAgeRecipients(), peerRecip2) {
		t.Fatalf("revoked device must remain excluded after re-sync")
	}
}

func TestStage0_ExternalUnassignedCloneAndPromoteLifecycle(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	setIsolatedDeviceHome(t, tmpHome)
	ctx := context.Background()

	if err := repository.NewAccountRepository(db).Create(ctx, &models.Account{
		UserID:      userID,
		Name:        "solo",
		DisplayName: "Solo Dev",
		Username:    "solo-dev",
		Email:       "solo@real.dev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
	}); err != nil {
		t.Fatalf("create solo account: %v", err)
	}

	interceptor := NewGitInterceptor(db, config.NewConfig())

	// 1. Single-account unmatched remote owner resolves cleanly as external unassigned (no identity lock!)
	acc, _, useExternal, err := interceptor.resolveSafeFallbackAccountForClone("https://github.com/torvalds/linux.git")
	if err != nil || !useExternal || acc != nil {
		t.Fatalf("expected single-account unmatched remote URL to resolve useExternal=true & acc=nil, got acc=%v useExternal=%v err=%v", acc, useExternal, err)
	}

	// 2. CloneUnassigned sets gitmultiverse.external=true without local user.name/email/account
	srcRepo := filepath.Join(tmpHome, "Projects", "src-ext")
	initSimpleGitRepoForSecurityTest(t, srcRepo)

	scanRoot := filepath.Join(tmpHome, "Cloned")
	_ = os.MkdirAll(scanRoot, 0755)
	dstRepo := filepath.Join(scanRoot, "thirdparty-repo")
	if err := interceptor.CloneUnassigned(srcRepo, dstRepo, nil); err != nil {
		t.Fatalf("CloneUnassigned failed: %v", err)
	}

	extMarker, _ := exec.Command("git", "-C", dstRepo, "config", "--local", "--get", "gitmultiverse.external").Output()
	if strings.TrimSpace(string(extMarker)) != "true" {
		t.Fatalf("expected gitmultiverse.external=true, got %q", string(extMarker))
	}
	for _, key := range []string{"gitmultiverse.account", "user.email", "user.name"} {
		out, _ := exec.Command("git", "-C", dstRepo, "config", "--local", "--get", key).Output()
		if strings.TrimSpace(string(out)) != "" {
			t.Fatalf("expected local %s unset on CloneUnassigned, got %q", key, string(out))
		}
	}

	// 3. Scanner classifies it as external & clean (no false Missing Email issue!)
	scanned, sErr := ScanRepositories(db, ctx, scanRoot)
	if sErr != nil || len(scanned) != 1 {
		t.Fatalf("ScanRepositories failed: %+v err=%v", scanned, sErr)
	}
	if !scanned[0].IsExternalOrigin || scanned[0].OriginOwnership != "external" || scanned[0].OwnerAccount != "" || scanned[0].HasIssue {
		t.Fatalf("expected clean unassigned external classification, got %+v", scanned[0])
	}

	// 4. Binding an account later clears gitmultiverse.external and promotes to bound!
	if _, swErr := SwitchProfile(db, ctx, userID, "solo", ScopeLocal, dstRepo); swErr != nil {
		t.Fatalf("SwitchProfile promote failed: %v", swErr)
	}
	extAfter, _ := exec.Command("git", "-C", dstRepo, "config", "--local", "--get", "gitmultiverse.external").Output()
	if strings.TrimSpace(string(extAfter)) != "" {
		t.Fatalf("expected gitmultiverse.external unset after binding account, got %q", string(extAfter))
	}
	promoted, pErr := ScanRepositories(db, ctx, scanRoot)
	if pErr != nil || len(promoted) != 1 {
		t.Fatalf("ScanRepositories after promote failed: %+v err=%v", promoted, pErr)
	}
	if promoted[0].IsExternalOrigin || promoted[0].OriginOwnership != "bound" || promoted[0].OwnerAccount != "solo" {
		t.Fatalf("expected promoted bound solo repo, got %+v", promoted[0])
	}
}
