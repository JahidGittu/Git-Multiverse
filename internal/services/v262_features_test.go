package services

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

func generateTestEd25519PubString(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("ssh.NewPublicKey: %v", err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
}

func TestOriginOwnershipClassifier_ExternalVsBoundVsFork(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	runGitTestCmd(t, "", "config", "--global", "user.name", "JahidDev")
	runGitTestCmd(t, "", "config", "--global", "user.email", "jahid@personal.dev")

	personal := models.Account{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      "personal",
		Username:  "JahidGittu",
		Email:     "jahid@personal.dev",
		Provider:  models.ProviderGitHub,
		IsDefault: true,
		IsActive:  true,
	}
	work := models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "work",
		Username:    "jahid-work",
		Email:       "jahid@acme-work.com",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsActive:    true,
	}
	if err := db.Create(&personal).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&work).Error; err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()

	// 1. Third-party external repo with plain git clone (global identity, no local binding, no URL rule)
	repoExt := filepath.Join(root, "cool-oss")
	_ = os.MkdirAll(repoExt, 0755)
	runGitTestCmd(t, "", "init", repoExt)
	runGitTestCmd(t, repoExt, "remote", "add", "origin", "https://github.com/external-org/cool-oss.git")
	runGitTestCmd(t, repoExt, "-c", "user.name=OSS Maintainer", "-c", "user.email=maintainer@external.org", "commit", "--allow-empty", "-m", "initial upstream commit")
	runGitTestCmd(t, repoExt, "-c", "user.name=github-actions[bot]", "-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com", "commit", "--allow-empty", "-m", "chore: release notes")

	// 2. User's own casually cloned repo (remote owner matches Username)
	repoMine := filepath.Join(root, "my-cli")
	_ = os.MkdirAll(repoMine, 0755)
	runGitTestCmd(t, "", "init", repoMine)
	runGitTestCmd(t, repoMine, "remote", "add", "origin", "https://github.com/JahidGittu/my-cli.git")

	// 3. Client org repo explicitly bound via SwitchProfile (ScopeLocal -> work)
	repoBound := filepath.Join(root, "client-portal")
	_ = os.MkdirAll(repoBound, 0755)
	runGitTestCmd(t, "", "init", repoBound)
	runGitTestCmd(t, repoBound, "remote", "add", "origin", "https://github.com/secret-client/portal.git")
	if _, err := SwitchProfile(db, ctx, userID, "work", ScopeLocal, repoBound); err != nil {
		t.Fatalf("SwitchProfile(ScopeLocal): %v", err)
	}

	// 4. Fork repo: origin=third-party upstream, secondary remote "myfork"=JahidGittu
	repoFork := filepath.Join(root, "next-fork")
	_ = os.MkdirAll(repoFork, 0755)
	runGitTestCmd(t, "", "init", repoFork)
	runGitTestCmd(t, repoFork, "remote", "add", "origin", "https://github.com/vercel/next.js.git")
	runGitTestCmd(t, repoFork, "remote", "add", "myfork", "https://github.com/JahidGittu/next.js.git")

	results, err := ScanRepositories(db, ctx, root)
	if err != nil {
		t.Fatalf("ScanRepositories: %v", err)
	}
	byName := make(map[string]RepoScanResult, len(results))
	for _, r := range results {
		byName[filepath.Base(r.Path)] = r
	}

	gotExt := byName["cool-oss"]
	if !gotExt.IsExternalOrigin || gotExt.OriginOwnership != "external" || gotExt.RemoteOwner != "external-org" || gotExt.OwnerAccount != "" || gotExt.InheritedAccount != "personal" {
		t.Fatalf("expected external repo classification, got %+v", gotExt)
	}
	if gotExt.RepoAuthorName != "OSS Maintainer" || gotExt.RepoAuthorEmail != "maintainer@external.org" {
		t.Fatalf("expected human RepoAuthor preferring non-bot over github-actions[bot], got name=%q email=%q", gotExt.RepoAuthorName, gotExt.RepoAuthorEmail)
	}

	gotMine := byName["my-cli"]
	if gotMine.IsExternalOrigin || gotMine.OriginOwnership != "account-match" || gotMine.OwnerAccount != "personal" {
		t.Fatalf("expected personal account-match, got %+v", gotMine)
	}

	gotBound := byName["client-portal"]
	if gotBound.IsExternalOrigin || gotBound.OriginOwnership != "bound" || gotBound.OwnerAccount != "work" || gotBound.IdentitySource != "local" {
		t.Fatalf("expected bound client-portal -> work, got %+v", gotBound)
	}

	gotFork := byName["next-fork"]
	if gotFork.IsExternalOrigin || gotFork.OriginOwnership != "fork" || gotFork.OwnerAccount != "personal" {
		t.Fatalf("expected fork owned by personal, got %+v", gotFork)
	}
}

func TestSwitchProfile_TokenlessHTTPSRegistersCredentialHelper(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	runGitTestCmd(t, "", "config", "--global", "credential.helper", "manager")

	work := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "work-tokenless",
		Username: "work-user",
		Email:    "work@company.com",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}
	if err := db.Create(&work).Error; err != nil {
		t.Fatal(err)
	}

	repoDir := filepath.Join(t.TempDir(), "tokenless-repo")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)

	res, err := SwitchProfile(db, ctx, userID, work.Name, ScopeLocal, repoDir)
	if err != nil {
		t.Fatalf("SwitchProfile failed: %v", err)
	}
	if !res.CredentialHelper {
		t.Fatalf("expected tokenless HTTPS SwitchProfile to enable !gitm credential helper, got CredentialHelper=false (warnings=%v)", res.Warnings)
	}
	out, err := HiddenCmd("git", "config", "--global", "--get-all", "credential.helper").Output()
	if err != nil {
		t.Fatalf("read global credential.helper: %v", err)
	}
	helpers := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	if !isCredentialHelperChainIsolated(helpers) {
		t.Fatalf("expected isolated global credential helper chain, got %q", string(out))
	}
}

func TestMultiDriveDiscoverGitRepos_ExclusionsAndSyncScopeAllowlist(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	simRoot := t.TempDir()
	app1 := filepath.Join(simRoot, "Projects", "app1")
	org2 := filepath.Join(simRoot, "Clients", "org2")
	ignoredNode := filepath.Join(simRoot, "Projects", "node_modules", "bad-pkg")
	for _, d := range []string{app1, org2, ignoredNode} {
		_ = os.MkdirAll(d, 0755)
		runGitTestCmd(t, "", "init", d)
		runGitTestCmd(t, d, "config", "user.name", "Test")
		runGitTestCmd(t, d, "config", "user.email", "test@example.com")
	}
	_ = os.WriteFile(filepath.Join(app1, "main.go"), []byte("package main\n"), 0644)
	_ = os.WriteFile(filepath.Join(org2, "main.go"), []byte("package main\n"), 0644)

	discovered, err := DiscoverGitRepos(db, ctx, DiscoverGitReposOptions{
		Roots:    []string{simRoot},
		MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("DiscoverGitRepos failed: %v", err)
	}
	if len(discovered) != 2 {
		t.Fatalf("expected 2 valid repos (excluding node_modules), got %d (%+v)", len(discovered), discovered)
	}

	syncFolder := filepath.Join(t.TempDir(), "sync-inbox")
	_ = os.MkdirAll(syncFolder, 0755)
	cfg := SyncConfig{
		Policy:            RoutingPolicyFolder,
		SyncFolder:        syncFolder,
		SyncScope:         "selected",
		WatchedRepos:      []string{app1},
		AutoWatchNewRepos: true,
	}
	if err := SaveSyncConfig(cfg); err != nil {
		t.Fatalf("SaveSyncConfig: %v", err)
	}

	sum, err := AutoSyncWatchedRepos(ctx, db, userID, []string{app1, org2}, false)
	if err != nil {
		t.Fatalf("AutoSyncWatchedRepos failed: %v", err)
	}
	if len(sum.SyncedRepos) != 1 || sum.SyncedRepos[0].Manifest.RepoName != "app1" {
		t.Fatalf("expected ONLY approved repo app1 to sync, got %+v (errors=%v)", sum.SyncedRepos, sum.Errors)
	}
	if len(sum.SkippedRepos) != 1 || sum.SkippedRepos[0] != "org2" {
		t.Fatalf("expected unapproved repo org2 skipped cleanly, got skipped=%v", sum.SkippedRepos)
	}
}

func TestLiveEnvDriftDetection_PlaintextVsVault(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "env-drift-repo")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)

	envPath := filepath.Join(repoDir, ".env")
	_ = os.WriteFile(envPath, []byte("API_KEY=initial_secret\n"), 0600)

	if _, err := LockEnvFile(repoDir, ".env", "", nil, true); err != nil {
		t.Fatalf("LockEnvFile: %v", err)
	}
	drift1, hasVault1 := CheckRepoEnvDrift(repoDir)
	if !hasVault1 || len(drift1) != 0 {
		t.Fatalf("expected hasVault=true and zero drift right after lock, got hasVault=%v drift=%v", hasVault1, drift1)
	}

	_ = os.WriteFile(envPath, []byte("API_KEY=changed_secret\nNEW_VAR=1\n"), 0600)
	drift2, hasVault2 := CheckRepoEnvDrift(repoDir)
	if !hasVault2 || len(drift2) != 1 || drift2[0] != ".env" {
		t.Fatalf("expected .env drift detected after edit, got hasVault=%v drift=%v", hasVault2, drift2)
	}
	sums, err := InspectRepoEnvFiles(repoDir)
	if err != nil {
		t.Fatalf("InspectRepoEnvFiles: %v", err)
	}
	foundDriftFlag := false
	for _, s := range sums {
		if s.Name == ".env" {
			foundDriftFlag = s.DriftFromPlaintext
		}
	}
	if !foundDriftFlag {
		t.Fatalf("expected .env EnvFileSummary.DriftFromPlaintext=true, got %+v", sums)
	}
}

func TestDiscoverRepoTeammates_GitHubAPIAndRotation(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	sarahPub := generateTestEd25519PubString(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme-org/team-app/collaborators":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"login": "self-user", "role_name": "admin"},
				{"login": "sarah-dev", "role_name": "write"},
				{"login": "nokey-bob", "role_name": "read"},
			})
		case "/sarah-dev.keys":
			_, _ = w.Write([]byte(sarahPub + "\n"))
		case "/self-user.keys":
			_, _ = w.Write([]byte(sarahPub + "\n"))
		case "/nokey-bob.keys":
			_, _ = w.Write([]byte(""))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("GITM_GITHUB_API_URL", srv.URL)
	t.Setenv("GITM_GITHUB_URL", srv.URL)

	selfAcc := models.Account{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      "work",
		Username:  "self-user",
		Email:     "self@acme-org.dev",
		Provider:  models.ProviderGitHub,
		IsDefault: true,
		IsActive:  true,
	}
	if err := db.Create(&selfAcc).Error; err != nil {
		t.Fatal(err)
	}
	if err := StorePAT(db, ctx, userID, selfAcc.ID, models.ProviderGitHub, selfAcc.Username, "ghp_testtoken1234567890", "test"); err != nil {
		t.Fatalf("StorePAT: %v", err)
	}

	repoDir := filepath.Join(t.TempDir(), "team-app")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "remote", "add", "origin", "https://github.com/acme-org/team-app.git")
	_, _ = SwitchProfile(db, ctx, userID, "work", ScopeLocal, repoDir)
	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("DB_PASS=team_secret\n"), 0600)

	disc1, err := DiscoverRepoTeammates(ctx, db, userID, repoDir, false)
	if err != nil {
		t.Fatalf("DiscoverRepoTeammates failed: %v", err)
	}
	byUser := map[string]RepoTeammateKey{}
	for _, tm := range disc1.Teammates {
		byUser[tm.Username] = tm
	}
	if !byUser["self-user"].IsSelf {
		t.Fatalf("expected self-user marked IsSelf=true, got %+v", byUser["self-user"])
	}
	if !byUser["sarah-dev"].Ready || len(byUser["sarah-dev"].SSHKeys) != 1 || byUser["sarah-dev"].AlreadyIn {
		t.Fatalf("expected sarah-dev ready=true & alreadyIn=false, got %+v", byUser["sarah-dev"])
	}
	if byUser["nokey-bob"].Ready || byUser["nokey-bob"].Reason == "" {
		t.Fatalf("expected nokey-bob ready=false with reason, got %+v", byUser["nokey-bob"])
	}

	// Lock .env sharing specifically with sarah-dev
	if _, err := LockEnvFileWithOptions(repoDir, ".env", "", EnvLockOptions{
		ExtraRecipients: byUser["sarah-dev"].SSHKeys,
		IncludeLocal:    true,
		EnsureIgnore:    true,
	}); err != nil {
		t.Fatalf("LockEnvFileWithOptions with teammate: %v", err)
	}

	disc2, err := DiscoverRepoTeammates(ctx, db, userID, repoDir, false)
	if err != nil {
		t.Fatalf("DiscoverRepoTeammates #2 failed: %v", err)
	}
	var sarahAfter *RepoTeammateKey
	for i := range disc2.Teammates {
		if disc2.Teammates[i].Username == "sarah-dev" {
			sarahAfter = &disc2.Teammates[i]
		}
	}
	if sarahAfter == nil || !sarahAfter.AlreadyIn {
		t.Fatalf("expected sarah-dev AlreadyIn=true after locking .env.gitm, got %+v", sarahAfter)
	}

	// Remove sarah-dev via ReplaceRecipients: true -> Sarah must no longer be marked AlreadyIn
	if _, err := RotateEnvFileWithOptions(repoDir, filepath.Join(repoDir, ".env.gitm"), EnvLockOptions{
		ReplaceRecipients: true,
		IncludeLocal:      true,
	}); err != nil {
		t.Fatalf("RotateEnvFileWithOptions revoke: %v", err)
	}
	disc3, err := DiscoverRepoTeammates(ctx, db, userID, repoDir, false)
	if err != nil {
		t.Fatalf("DiscoverRepoTeammates #3 failed: %v", err)
	}
	for _, tm := range disc3.Teammates {
		if tm.Username == "sarah-dev" && tm.AlreadyIn {
			t.Fatalf("expected sarah-dev AlreadyIn=false after rotation removal, got %+v", tm)
		}
	}
}

func TestLocalMatchAnnotation_And_TriggerAutoOnCommitSync(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsRoot := t.TempDir()
	localCheckout := filepath.Join(wsRoot, "checkout-copy")
	_ = os.MkdirAll(localCheckout, 0755)
	runGitTestCmd(t, "", "init", localCheckout)
	runGitTestCmd(t, localCheckout, "config", "user.name", "Test")
	runGitTestCmd(t, localCheckout, "config", "user.email", "test@example.com")
	_ = os.WriteFile(filepath.Join(localCheckout, "README.md"), []byte("hello"), 0644)
	runGitTestCmd(t, localCheckout, "add", "README.md")
	runGitTestCmd(t, localCheckout, "commit", "-m", "init")

	fp := computeRepoFingerprint(localCheckout)
	summaries := []GitHubVaultSnapshotSummary{
		{
			AccountName: "work",
			Manifest: ShelfManifest{
				RepoFingerprint: fp,
				RepoName:        "checkout-copy",
			},
		},
	}
	annotateSnapshotsWithLocalMatches(summaries, SyncConfig{}, []string{wsRoot})
	if summaries[0].LocalMatchPath == "" {
		t.Fatalf("expected annotateSnapshotsWithLocalMatches to match %s cleanly", localCheckout)
	}

	// Default paused -> instant no-op
	if synced, err := TriggerAutoOnCommitSync(ctx, db, userID, localCheckout); err != nil || synced {
		t.Fatalf("expected TriggerAutoOnCommitSync paused no-op, got synced=%v err=%v", synced, err)
	}

	syncDir := filepath.Join(t.TempDir(), "auto-commit-sync")
	_ = os.MkdirAll(syncDir, 0755)
	if err := SaveSyncConfig(SyncConfig{
		Policy:       RoutingPolicyFolder,
		SyncFolder:   syncDir,
		AutoOnCommit: true,
		SyncScope:    "selected",
		WatchedRepos: []string{localCheckout},
	}); err != nil {
		t.Fatalf("SaveSyncConfig: %v", err)
	}

	synced, err := TriggerAutoOnCommitSync(ctx, db, userID, localCheckout)
	if err != nil || !synced {
		t.Fatalf("expected TriggerAutoOnCommitSync to sync watched repo, got synced=%v err=%v", synced, err)
	}
	// Immediate second call within debounce window -> skipped
	synced2, err2 := TriggerAutoOnCommitSync(ctx, db, userID, localCheckout)
	if err2 != nil || synced2 {
		t.Fatalf("expected rapid repeat within debounce window skipped, got synced=%v err=%v", synced2, err2)
	}
}

func TestFastBranchReadAndIdempotentAccountSwitch(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	accA := models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "acctA",
		DisplayName: "Author A",
		Username:    "author-a",
		Email:       "a@example.com",
		Provider:    models.ProviderGitHub,
		IsDefault:   true,
		IsActive:    true,
	}
	accB := models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "acctB",
		DisplayName: "Author B",
		Username:    "author-b",
		Email:       "b@example.com",
		Provider:    models.ProviderGitHub,
		IsActive:    true,
	}
	if err := db.Create(&accA).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&accB).Error; err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	repoDir := filepath.Join(root, "fast-repo")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", "-b", "feature/fast-qa", repoDir)
	runGitTestCmd(t, repoDir, "remote", "add", "origin", "https://github.com/author-a/fast-repo.git")
	runGitTestCmd(t, repoDir, "-c", "user.name=Init", "-c", "user.email=a@example.com", "commit", "--allow-empty", "-m", "init")

	if gotBranch := fastReadBranchFromGitHEAD(repoDir); gotBranch != "feature/fast-qa" {
		t.Fatalf("fastReadBranchFromGitHEAD = %q, want feature/fast-qa", gotBranch)
	}
	if gotEmpty := fastReadBranchFromGitHEAD(root); gotEmpty != "" {
		t.Fatalf("fastReadBranchFromGitHEAD on non-git dir = %q, want empty", gotEmpty)
	}

	if _, err := SwitchProfile(db, ctx, userID, "acctA", ScopeLocal, repoDir); err != nil {
		t.Fatalf("SwitchProfile acctA #1: %v", err)
	}
	// Idempotent re-apply must preserve exact local config and fixGitCredentialHelper chain
	if _, err := SwitchProfile(db, ctx, userID, "acctA", ScopeLocal, repoDir); err != nil {
		t.Fatalf("SwitchProfile acctA #2 (idempotent): %v", err)
	}
	if err := fixGitCredentialHelper(); err != nil {
		t.Fatalf("fixGitCredentialHelper idempotent pass: %v", err)
	}

	results, err := ScanRepositories(db, ctx, root)
	if err != nil || len(results) != 1 {
		t.Fatalf("ScanRepositories failed: len=%d err=%v", len(results), err)
	}
	if results[0].Branch != "feature/fast-qa" || results[0].IdentitySource != "local" || results[0].AccountName != "acctA" {
		t.Fatalf("unexpected scan result after idempotent switch: %+v", results[0])
	}

	// Switch to acctB and verify clean atomic overwrite
	if _, err := SwitchProfile(db, ctx, userID, "acctB", ScopeLocal, repoDir); err != nil {
		t.Fatalf("SwitchProfile acctB: %v", err)
	}
	name, email, acct := GetCurrentIdentityInDir(repoDir)
	if name != "Author B" || email != "b@example.com" || acct != "acctB" {
		t.Fatalf("GetCurrentIdentityInDir after switching to acctB = (%q, %q, %q)", name, email, acct)
	}
}
