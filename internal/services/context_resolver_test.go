package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func seedTestWorkspaceAccounts(t *testing.T, db *gorm.DB, userID uuid.UUID) (personal, work, client models.Account) {
	t.Helper()
	personal = models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "personal",
		DisplayName: "Personal Account",
		Username:    "jahid-personal",
		Email:       "personal@example.com",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
		IsActive:    true,
	}
	work = models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "work",
		DisplayName: "Work Account",
		Username:    "acme-corp",
		Email:       "dev@acme-corp.example",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsActive:    true,
	}
	client = models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "client-acct",
		DisplayName: "Client Account",
		Username:    "client-org",
		Email:       "contractor@client-org.example",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsActive:    true,
	}
	for _, acc := range []models.Account{personal, work, client} {
		if err := db.Create(&acc).Error; err != nil {
			t.Fatalf("seed account %s: %v", acc.Name, err)
		}
	}
	return personal, work, client
}

func initCommittedGitRepo(t *testing.T, dir, name, email string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("MkdirAll %s: %v", dir, err)
	}
	runGitTestCmd(t, "", "init", "-b", "main", dir)
	runGitTestCmd(t, dir, "config", "user.name", name)
	runGitTestCmd(t, dir, "config", "user.email", email)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test\n"), 0644); err != nil {
		t.Fatalf("WriteFile README.md: %v", err)
	}
	runGitTestCmd(t, dir, "add", "README.md")
	runGitTestCmd(t, dir, "commit", "-m", "initial commit")
}

func TestContextResolver_PathBoundarySeparatesSimilarPrefixes(t *testing.T) {
	// Lexical segment-boundary guard: D:/Work/ABC must never match D:/Work/ABC-Other.
	if ok, _ := pathBoundaryMatchDepthWithCase("D:/Work/ABC-Other/repo", "D:/Work/ABC", true); ok {
		t.Fatalf("expected D:/Work/ABC-Other/repo NOT to match D:/Work/ABC")
	}
	if ok, depth := pathBoundaryMatchDepthWithCase("d:/work/abc/sub/repo", "D:/Work/ABC", true); !ok || depth == 0 {
		t.Fatalf("expected case-insensitive segment match for sub-path, got ok=%v depth=%d", ok, depth)
	}

	db, userID, home := setupTestEnvAndDB(t)
	ctx := context.Background()
	_, _, _ = seedTestWorkspaceAccounts(t, db, userID)

	workRoot := filepath.Join(home, "ABC")
	clientRoot := filepath.Join(workRoot, "client-sub")
	siblingRoot := filepath.Join(home, "ABC-Other")

	workRepo := filepath.Join(workRoot, "api")
	clientRepo := filepath.Join(clientRoot, "portal")
	siblingRepo := filepath.Join(siblingRoot, "site")
	initCommittedGitRepo(t, workRepo, "Work Dev", "dev@acme-corp.example")
	initCommittedGitRepo(t, clientRepo, "Client Dev", "contractor@client-org.example")
	initCommittedGitRepo(t, siblingRepo, "Global Dev", "other@example.com")

	if _, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:               "Work Boundary",
		Kind:               models.WorkspaceKindOrganization,
		RootPath:           workRoot,
		DefaultAccountName: "work",
		SyncPolicyHint:     models.WorkspaceSyncIsolated,
	}); err != nil {
		t.Fatalf("CreateWorkspace work: %v", err)
	}
	if _, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:               "Client Sub Boundary",
		Kind:               models.WorkspaceKindClient,
		RootPath:           clientRoot,
		DefaultAccountName: "client-acct",
		SyncPolicyHint:     models.WorkspaceSyncIsolated,
	}); err != nil {
		t.Fatalf("CreateWorkspace client: %v", err)
	}

	// Sibling folder ABC-Other must NOT inherit ABC workspace.
	resSib, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: siblingRepo})
	if err != nil {
		t.Fatalf("ResolveRepoContext sibling: %v", err)
	}
	if resSib.Workspace != nil && (resSib.Workspace.Slug == "work-boundary" || resSib.Workspace.Slug == "client-sub-boundary") {
		t.Fatalf("sibling repo %s falsely matched %s workspace", siblingRepo, resSib.Workspace.Slug)
	}

	// Repo inside ABC matches Work Boundary.
	resWork, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{
		RepoDir:              workRepo,
		RequireSensitiveAuth: true,
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext work: %v", err)
	}
	if resWork.Workspace == nil || resWork.Workspace.Slug != "work-boundary" || resWork.AccountName != "work" {
		t.Fatalf("expected work-boundary + work, got ws=%+v acct=%s", resWork.Workspace, resWork.AccountName)
	}

	// Nested client-sub inside ABC picks deeper Client Sub Boundary.
	resClient, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{
		RepoDir:              clientRepo,
		RequireSensitiveAuth: true,
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext client: %v", err)
	}
	if resClient.Workspace == nil || resClient.Workspace.Slug != "client-sub-boundary" || resClient.AccountName != "client-acct" {
		t.Fatalf("expected client-sub-boundary + client-acct, got ws=%+v acct=%s", resClient.Workspace, resClient.AccountName)
	}
}

func TestContextResolver_LinkedWorktreeResolvesMainBinding(t *testing.T) {
	db, userID, home := setupTestEnvAndDB(t)
	ctx := context.Background()
	_, _, _ = seedTestWorkspaceAccounts(t, db, userID)

	if _, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:               "Client Alpha",
		Kind:               models.WorkspaceKindClient,
		DefaultAccountName: "work",
		SyncPolicyHint:     models.WorkspaceSyncIsolated,
	}); err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}

	mainRepo := filepath.Join(home, "repos", "fintech-core")
	initCommittedGitRepo(t, mainRepo, "Work Dev", "dev@acme-corp.example")

	if _, err := AssignRepoToWorkspace(ctx, db, userID, mainRepo, "client-alpha", "work", false); err != nil {
		t.Fatalf("AssignRepoToWorkspace: %v", err)
	}

	wtDir := filepath.Join(home, "worktrees", "fintech-hotfix")
	runGitTestCmd(t, mainRepo, "worktree", "add", wtDir, "-b", "hotfix/auth")

	res, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{
		RepoDir:              wtDir,
		RequireSensitiveAuth: true,
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext worktree: %v", err)
	}
	if !res.IsLinkedWorktree {
		t.Fatalf("expected IsLinkedWorktree=true for %s", wtDir)
	}
	if res.Workspace == nil || res.Workspace.Slug != "client-alpha" || res.WorkspaceSource != "repo-binding" {
		t.Fatalf("expected worktree to inherit client-alpha via repo-binding, got ws=%+v source=%s", res.Workspace, res.WorkspaceSource)
	}
	if res.AccountName != "work" {
		t.Fatalf("expected account 'work', got %q", res.AccountName)
	}
}

func TestContextResolver_ConflictMultiRemoteAndFailClosed(t *testing.T) {
	db, userID, home := setupTestEnvAndDB(t)
	ctx := context.Background()
	_, _, _ = seedTestWorkspaceAccounts(t, db, userID)

	if _, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:               "Org Conflict",
		Kind:               models.WorkspaceKindOrganization,
		DefaultAccountName: "work",
		SyncPolicyHint:     models.WorkspaceSyncIsolated,
	}); err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}

	// 1. Conflicting DB binding ('work') vs local .git/config ('personal') must fail closed.
	conflictRepo := filepath.Join(home, "repos", "conflict-repo")
	initCommittedGitRepo(t, conflictRepo, "Work Dev", "dev@acme-corp.example")
	if _, err := AssignRepoToWorkspace(ctx, db, userID, conflictRepo, "org-conflict", "work", false); err != nil {
		t.Fatalf("AssignRepoToWorkspace: %v", err)
	}
	runGitTestCmd(t, conflictRepo, "config", "--local", "gitmultiverse.account", "personal")

	resConflict, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{
		RepoDir:              conflictRepo,
		RequireSensitiveAuth: true,
	})
	if !errors.Is(err, ErrAmbiguousContext) {
		t.Fatalf("expected ErrAmbiguousContext on conflicting binding/config, got err=%v res=%+v", err, resConflict)
	}
	if !resConflict.Ambiguous || len(resConflict.Candidates) < 2 {
		t.Fatalf("expected Ambiguous=true with candidates, got %+v", resConflict)
	}

	// 2. Unbound multi-remote repo with distinct account owners -> fail closed, hints include both remotes.
	multiRemoteRepo := filepath.Join(home, "repos", "multi-remote")
	initCommittedGitRepo(t, multiRemoteRepo, "Dev", "dev@acme-corp.example")
	runGitTestCmd(t, multiRemoteRepo, "remote", "add", "origin", "https://github.com/jahid-personal/oss-tool.git")
	runGitTestCmd(t, multiRemoteRepo, "remote", "add", "upstream", "https://github.com/acme-corp/oss-tool.git")

	resMulti, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{
		RepoDir:              multiRemoteRepo,
		RequireSensitiveAuth: true,
	})
	if !errors.Is(err, ErrAmbiguousContext) {
		t.Fatalf("expected ErrAmbiguousContext on multi-remote mismatch, got err=%v", err)
	}
	if len(resMulti.Hints) < 2 {
		t.Fatalf("expected remote hints for origin and upstream, got %v", resMulti.Hints)
	}

	// 3. Unbound single-remote provisional hint must fail closed on RequireSensitiveAuth.
	provisionalRepo := filepath.Join(home, "repos", "casual-clone")
	initCommittedGitRepo(t, provisionalRepo, "Dev", "personal@example.com")
	runGitTestCmd(t, provisionalRepo, "remote", "add", "origin", "https://github.com/jahid-personal/notes.git")

	resProv, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{
		RepoDir:              provisionalRepo,
		RequireSensitiveAuth: true,
	})
	if !errors.Is(err, ErrUnresolvedContext) {
		t.Fatalf("expected ErrUnresolvedContext on provisional remote-owner-hint only, got err=%v res=%+v", err, resProv)
	}
	if !resProv.IsProvisionalHint || resProv.AccountSource != "remote-owner-hint" {
		t.Fatalf("expected remote-owner-hint diagnostic, got source=%s prov=%v", resProv.AccountSource, resProv.IsProvisionalHint)
	}
}

func TestContextResolver_MembershipRevocationAndExpiry(t *testing.T) {
	db, userID, home := setupTestEnvAndDB(t)
	ctx := context.Background()
	_, _, _ = seedTestWorkspaceAccounts(t, db, userID)

	wsSummary, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:               "Client Beta",
		Kind:               models.WorkspaceKindClient,
		DefaultAccountName: "client-acct",
		SyncPolicyHint:     models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID, err := uuid.Parse(wsSummary.ID)
	if err != nil {
		t.Fatalf("uuid.Parse: %v", err)
	}

	repo := filepath.Join(home, "repos", "beta-service")
	initCommittedGitRepo(t, repo, "Client Dev", "contractor@client-org.example")
	if _, err := AssignRepoToWorkspace(ctx, db, userID, repo, "client-beta", "client-acct", false); err != nil {
		t.Fatalf("AssignRepoToWorkspace: %v", err)
	}

	// Active membership resolves cleanly.
	if _, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: repo, RequireSensitiveAuth: true}); err != nil {
		t.Fatalf("expected active membership to resolve cleanly, got: %v", err)
	}

	// Expired membership fails access-denied even for explicit workspace lookups.
	past := time.Now().UTC().Add(-time.Hour)
	if err := UpdateWorkspaceMembershipStatus(ctx, db, wsID, userID, models.MembershipStatusActive, &past); err != nil {
		t.Fatalf("UpdateWorkspaceMembershipStatus expired time: %v", err)
	}
	if _, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: repo}); !errors.Is(err, ErrContextAccessDenied) {
		t.Fatalf("expected ErrContextAccessDenied when membership ExpiresAt is in the past, got %v", err)
	}

	// Revoked membership fails access-denied.
	if err := UpdateWorkspaceMembershipStatus(ctx, db, wsID, userID, models.MembershipStatusRevoked, nil); err != nil {
		t.Fatalf("UpdateWorkspaceMembershipStatus revoked: %v", err)
	}
	if _, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: repo, ExplicitWorkspace: "client-beta"}); !errors.Is(err, ErrContextAccessDenied) {
		t.Fatalf("expected ErrContextAccessDenied when membership is revoked, got %v", err)
	}
}

func TestContextResolver_RestrictiveWinsSyncIsolation(t *testing.T) {
	ctx := context.Background()

	// Setup fake GitHub API server matching personal token to verify isolated Client workspace NEVER leaks to it.
	srv, fake := newFakeGitHubVaultHTTPServer(t, "jahid-personal", "gho_personal_token_only")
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
	seedGitHubAccountForVaultTest(t, db, userID, "personal", "jahid-personal", "personal@example.com", "gho_personal_token_only")
	workAcc := models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "work",
		DisplayName: "Work Account",
		Username:    "acme-corp",
		Email:       "dev@acme-corp.example",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsActive:    true,
	}
	if err := db.Create(&workAcc).Error; err != nil {
		t.Fatalf("seed work account: %v", err)
	}

	// Subcase A: Workspace with SyncPolicyHint = "paused" blocks outbound sync even when repo is in WatchedRepos.
	if _, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:               "Paused Sandbox",
		Kind:               models.WorkspaceKindOrganization,
		DefaultAccountName: "work",
		SyncPolicyHint:     models.WorkspaceSyncPaused,
	}); err != nil {
		t.Fatalf("CreateWorkspace paused: %v", err)
	}
	pausedRepo := filepath.Join(home, "paused-repo")
	initCommittedGitRepo(t, pausedRepo, "Work Dev", "dev@acme-corp.example")
	if _, err := AssignRepoToWorkspace(ctx, db, userID, pausedRepo, "paused-sandbox", "work", false); err != nil {
		t.Fatalf("AssignRepoToWorkspace paused: %v", err)
	}
	syncFolder := filepath.Join(home, "sync-folder")
	_ = os.MkdirAll(syncFolder, 0755)
	if _, err := AuthorizeSyncWithContext(ctx, db, userID, SyncConfig{
		Policy:       RoutingPolicyFolder,
		SyncFolder:   syncFolder,
		SyncScope:    "selected",
		WatchedRepos: []string{pausedRepo},
	}, pausedRepo, "", false); err == nil || !strings.Contains(strings.ToLower(err.Error()), "paused") {
		t.Fatalf("expected paused workspace policy to block sync, got: %v", err)
	}

	// Subcase B & C: Isolated Client workspace refuses cross-account GitHub vault sync AND refuses silent Personal fallback.
	if _, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:               "Client Isolated",
		Kind:               models.WorkspaceKindClient,
		DefaultAccountName: "work",
		SyncPolicyHint:     models.WorkspaceSyncIsolated,
	}); err != nil {
		t.Fatalf("CreateWorkspace isolated: %v", err)
	}
	clientRepo := filepath.Join(home, "client-iso-repo")
	initCommittedGitRepo(t, clientRepo, "Work Dev", "dev@acme-corp.example")
	if _, err := AssignRepoToWorkspace(ctx, db, userID, clientRepo, "client-isolated", "work", false); err != nil {
		t.Fatalf("AssignRepoToWorkspace isolated: %v", err)
	}

	// Explicit mismatch (GitHubAccount="personal" vs bound "work") blocked immediately by AuthorizeSyncWithContext.
	if _, err := AuthorizeSyncWithContext(ctx, db, userID, SyncConfig{
		Policy:        RoutingPolicyGitHub,
		GitHubAccount: "personal",
		SyncScope:     "selected",
		WatchedRepos:  []string{clientRepo},
	}, clientRepo, "", false); err == nil || !strings.Contains(strings.ToLower(err.Error()), "isolated") {
		t.Fatalf("expected isolated workspace to block mismatched GitHubAccount='personal', got: %v", err)
	}

	// Subcase C1: Repo bound to `work` (no token) must never silently fall back to `personal` token.
	if _, err := RouteSmartSync(ctx, ShelfExportOptions{
		DB:      db,
		UserID:  userID,
		RepoDir: clientRepo,
	}, SyncConfig{
		Policy:       RoutingPolicyGitHub,
		SyncScope:    "selected",
		WatchedRepos: []string{clientRepo},
	}, ""); err == nil || (!strings.Contains(strings.ToLower(err.Error()), "no authenticated github token") && !strings.Contains(strings.ToLower(err.Error()), "isolated")) {
		t.Fatalf("expected RouteSmartSync to refuse falling back to Personal GitHub vault, got: %v", err)
	}

	// Subcase C2: Account-less repo inside an isolated Client workspace must ALSO be blocked by Restrictive-Wins (`personalLeakRisk`)
	// even if `personal` is the only authenticated GitHub account in the DB.
	if _, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:           "Client NoDefault",
		Kind:           models.WorkspaceKindClient,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	}); err != nil {
		t.Fatalf("CreateWorkspace no-default: %v", err)
	}
	clientEmptyRepo := filepath.Join(home, "client-empty-repo")
	initCommittedGitRepo(t, clientEmptyRepo, "Contractor", "dev@client-only.example")
	if _, err := AssignRepoToWorkspace(ctx, db, userID, clientEmptyRepo, "client-nodefault", "", false); err != nil {
		t.Fatalf("AssignRepoToWorkspace no-default: %v", err)
	}
	if _, err := RouteSmartSync(ctx, ShelfExportOptions{
		DB:      db,
		UserID:  userID,
		RepoDir: clientEmptyRepo,
	}, SyncConfig{
		Policy:       RoutingPolicyGitHub,
		SyncScope:    "selected",
		WatchedRepos: []string{clientEmptyRepo},
	}, ""); err == nil || !strings.Contains(strings.ToLower(err.Error()), "isolated") {
		t.Fatalf("expected RouteSmartSync personalLeakRisk block on isolated Client workspace, got: %v", err)
	}

	fake.mu.Lock()
	hits := fake.hitCount
	fake.mu.Unlock()
	if hits != 0 {
		t.Fatalf("SECURITY VIOLATION: isolated client workspace hit personal GitHub vault API %d times", hits)
	}

	_ = pkgGit.Safe(clientRepo, "status")
}

func TestConfigSQLiteV6MigrationIdempotent(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "legacy_v5.db")

	cfg := &config.Config{
		Database: config.DatabaseConfig{
			Driver: "sqlite",
			DSN:    dbPath,
		},
		Security: config.SecurityConfig{
			JWTSecret: "test-secret",
			HashCost:  4,
		},
	}

	// Initialize fresh DB -> should reach user_version 7 and create v3..v7 tables.
	db1, err := config.InitializeDB(cfg)
	if err != nil {
		t.Fatalf("InitializeDB #1: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, cErr := db1.DB(); cErr == nil {
			_ = sqlDB.Close()
		}
	})
	var uv int
	if err := db1.Raw("PRAGMA user_version").Scan(&uv).Error; err != nil {
		t.Fatalf("PRAGMA user_version: %v", err)
	}
	if uv != 7 {
		t.Fatalf("expected SQLite user_version=7, got %d", uv)
	}

	// Simulate an older v5 DB by dropping v6/v7 tables and downgrading user_version to 5.
	newerTables := []string{
		"telemetry_receipts",
		"telemetry_events",
		"sync_transfer_sessions",
		"workspace_sync_routes",
	}
	for _, tbl := range newerTables {
		if err := db1.Exec("DROP TABLE IF EXISTS " + tbl).Error; err != nil {
			t.Fatalf("drop %s: %v", tbl, err)
		}
	}
	if err := db1.Exec("PRAGMA user_version = 5").Error; err != nil {
		t.Fatalf("downgrade user_version: %v", err)
	}
	if sqlDB, err := db1.DB(); err == nil {
		_ = sqlDB.Close()
	}

	// Re-open -> InitializeDB must upgrade v5 -> v7 idempotently and restore all sync & telemetry tables.
	db2, err := config.InitializeDB(cfg)
	if err != nil {
		t.Fatalf("InitializeDB #2 upgrade: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, cErr := db2.DB(); cErr == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db2.Raw("PRAGMA user_version").Scan(&uv).Error; err != nil {
		t.Fatalf("PRAGMA user_version after upgrade: %v", err)
	}
	if uv != 7 {
		t.Fatalf("expected upgraded SQLite user_version=7, got %d", uv)
	}
	expectedTables := append([]string{
		"workspaces", "workspace_memberships", "workspace_repo_bindings",
		"signed_manifest_versions", "workspace_signer_keys", "role_bindings",
		"project_grants", "workspace_projects", "workspace_team_members", "workspace_teams",
		"enrolled_vault_devices", "workspace_vaults", "vault_access_requests", "vault_access_leases",
	}, newerTables...)
	for _, tbl := range expectedTables {
		var name string
		if err := db2.Raw("SELECT name FROM sqlite_master WHERE type='table' AND name = ?", tbl).Scan(&name).Error; err != nil || name != tbl {
			t.Fatalf("expected table %s to exist after v7 migration, got name=%q err=%v", tbl, name, err)
		}
	}
}
