package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

func TestStage7_ActivityInsightsRedactionHealthScoreAndSafeCleaner(t *testing.T) {
	db, ownerID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsRoot := filepath.Join(tmpHome, "Stage7Org")
	healthyRepo := filepath.Join(wsRoot, "api-healthy")
	riskyRepo := filepath.Join(wsRoot, "billing-risky")
	initCommittedGitRepo(t, healthyRepo, "Dev", "dev@stage7.example")
	initCommittedGitRepo(t, riskyRepo, "Dev", "dev@stage7.example")

	wsSum, err := CreateWorkspace(ctx, db, ownerID, CreateWorkspaceInput{
		Name:           "Stage7 Studio",
		Kind:           models.WorkspaceKindOrganization,
		RootPath:       wsRoot,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID, _ := uuid.Parse(wsSum.ID)

	// Bind healthyRepo to an account & ignore its .env -> high score; leave riskyRepo with unignored .env + leftover .gmshelf + conflict sidecar!
	_, workAcc, _ := seedTestWorkspaceAccounts(t, db, ownerID)
	if _, err := AssignRepoToWorkspace(ctx, db, ownerID, healthyRepo, wsSum.Slug, workAcc.Name, false); err != nil {
		t.Fatalf("AssignRepoToWorkspace: %v", err)
	}
	if err := os.WriteFile(filepath.Join(riskyRepo, ".env"), []byte("STRIPE_LIVE=sk_live_never_leak_9999\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Create cleanable conflict sidecar + leftover .gmshelf artifact inside riskyRepo AND a sensitive source file that MUST NEVER be deleted!
	conflictDir := filepath.Join(riskyRepo, ".gitmultiverse", "conflicts", "snap001")
	_ = os.MkdirAll(conflictDir, 0755)
	_ = os.WriteFile(filepath.Join(conflictDir, "app.go"), []byte("// conflict copy\n"), 0644)
	leftoverShelf := filepath.Join(riskyRepo, "old-handoff.gmshelf")
	_ = os.WriteFile(leftoverShelf, []byte("encrypted-dummy-blob"), 0600)
	importantSrc := filepath.Join(riskyRepo, "main.go")
	_ = os.WriteFile(importantSrc, []byte("package main\nfunc main(){}\n"), 0644)

	// Also insert an AuditLog containing a secret-like field name + fake PAT to confirm redaction!
	_ = db.Create(&models.AuditLog{
		ID:           uuid.New(),
		UserID:       &ownerID,
		Action:       "workspace.test.event",
		ResourceType: models.ScopeTypeWorkspace,
		ResourceID:   &wsID,
		NewValue: models.MapJSON{
			"token": "ghp_" + strings.Repeat("Z", 36),
			"note":  "postgres://admin:supersecret@db.internal:5432/prod",
		},
		Status: "success",
	}).Error

	// 1. Insights must redact credentials & reflect valid stats
	insights, err := GetWorkspaceActivityInsights(ctx, db, ownerID, wsSum.Slug, 20)
	if err != nil {
		t.Fatalf("GetWorkspaceActivityInsights: %v", err)
	}
	if insights.TotalAuditEvents < 1 || len(insights.RecentEvents) < 1 {
		t.Fatalf("expected recorded audit event in insights, got %+v", insights)
	}
	for _, ev := range insights.RecentEvents {
		if strings.Contains(ev.Summary, "ghp_") || strings.Contains(ev.Summary, "supersecret") {
			t.Fatalf("SECURITY VIOLATION: activity insight leaked raw credential/secret: %q", ev.Summary)
		}
	}

	// 2. Project Health detects unignored .env, leftover shelf, and conflict sidecars
	health, err := InspectWorkspaceProjectHealth(ctx, db, ownerID, wsSum.Slug, nil)
	if err != nil {
		t.Fatalf("InspectWorkspaceProjectHealth: %v", err)
	}
	if len(health.Projects) != 2 {
		t.Fatalf("expected 2 discovered repos under wsRoot, got %d", len(health.Projects))
	}
	var healthyScore, riskyScore int
	for _, p := range health.Projects {
		if p.RepoName == "api-healthy" {
			healthyScore = p.HealthScore
		}
		if p.RepoName == "billing-risky" {
			riskyScore = p.HealthScore
			if !p.HasPlaintextEnv || p.PlaintextIgnored || p.ConflictSidecars != 1 || p.LeftoverShelfCount != 1 {
				t.Fatalf("expected billing-risky hygiene findings, got %+v", p)
			}
		}
	}
	if healthyScore <= riskyScore {
		t.Fatalf("expected healthyRepo score (%d) > riskyRepo score (%d)", healthyScore, riskyScore)
	}

	// 3. Cleaner dry-run preview finds ONLY conflict sidecar + .gmshelf (NEVER source files or .env!)
	prev, err := PreviewWorkspaceCleanup(ctx, db, ownerID, wsSum.Slug, nil, 0)
	if err != nil {
		t.Fatalf("PreviewWorkspaceCleanup: %v", err)
	}
	if prev.ArtifactCount != 2 {
		t.Fatalf("expected exactly 2 cleanable artifacts, got %d (%+v)", prev.ArtifactCount, prev.CleanableItems)
	}

	// 4. Attempting to delete source code, .env, .git/config, or outside paths MUST FAIL CLOSED!
	for _, forbidden := range []string{
		importantSrc,
		filepath.Join(riskyRepo, ".env"),
		filepath.Join(riskyRepo, ".git", "config"),
		filepath.Join(tmpHome, "outside.txt"),
	} {
		if _, cErr := ExecuteWorkspaceCleanup(ctx, db, ownerID, wsSum.Slug, nil, []string{forbidden}); cErr == nil {
			t.Fatalf("SECURITY VIOLATION: cleaner accepted forbidden target %q!", forbidden)
		}
	}

	// 5. Cross-tenant user Bob CANNOT inspect insights/health/preview or clean Alice's workspace!
	bobID := uuid.New()
	_ = db.Exec("INSERT INTO users (id, email, full_name, is_guest, is_active) VALUES (?, ?, ?, 0, 1)", bobID.String(), "bob@stage7.example", "Bob")
	if _, bErr := GetWorkspaceActivityInsights(ctx, db, bobID, wsSum.Slug, 10); bErr == nil {
		t.Fatalf("SECURITY VIOLATION: cross-tenant Bob read insights")
	}
	if _, bErr := InspectWorkspaceProjectHealth(ctx, db, bobID, wsSum.Slug, nil); bErr == nil {
		t.Fatalf("SECURITY VIOLATION: cross-tenant Bob ran project health")
	}
	if _, bErr := ExecuteWorkspaceCleanup(ctx, db, bobID, wsSum.Slug, nil, []string{leftoverShelf}); bErr == nil {
		t.Fatalf("SECURITY VIOLATION: cross-tenant Bob executed cleanup")
	}

	// 6. Owner cleans previewed temp artifacts cleanly -> main.go and .env stay untouched!
	targetPaths := []string{conflictDir, leftoverShelf}
	cleanRes, err := ExecuteWorkspaceCleanup(ctx, db, ownerID, wsSum.Slug, nil, targetPaths)
	if err != nil {
		t.Fatalf("ExecuteWorkspaceCleanup: %v", err)
	}
	if cleanRes.RemovedCount != 2 {
		t.Fatalf("expected RemovedCount=2, got %+v", cleanRes)
	}
	if _, statErr := os.Stat(importantSrc); statErr != nil {
		t.Fatalf("main.go was deleted unexpectedly!")
	}
	if _, statErr := os.Stat(filepath.Join(riskyRepo, ".env")); statErr != nil {
		t.Fatalf(".env was deleted unexpectedly!")
	}
	if _, statErr := os.Stat(leftoverShelf); !os.IsNotExist(statErr) {
		t.Fatalf("expected leftover .gmshelf removed, got statErr=%v", statErr)
	}
}
