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

func TestCompareSaveAndCreateRepoEnvironments(t *testing.T) {
	tmp := t.TempDir()
	runGitTestCmd(t, tmp, "init")

	if err := CreateRepoEnvProfile(tmp, ".env.development", map[string]string{
		"DATABASE_URL": "postgres://localhost/dev",
		"PORT":         "3000",
	}); err != nil {
		t.Fatalf("CreateRepoEnvProfile dev: %v", err)
	}
	if err := CreateRepoEnvProfile(tmp, ".env.production", map[string]string{
		"DATABASE_URL": "postgres://prod.example.com/db",
		"PORT":         "3000",
		"SENTRY_DSN":   "https://sentry.example/1",
	}); err != nil {
		t.Fatalf("CreateRepoEnvProfile prod: %v", err)
	}

	if err := SaveRepoEnvProfileVar(tmp, ".env.development", "PORT", "4000"); err != nil {
		t.Fatalf("SaveRepoEnvProfileVar: %v", err)
	}
	if err := CreateRepoEnvProfile(tmp, "../outside.env", nil); err == nil {
		t.Fatal("expected traversal filename rejected")
	}
	if err := SaveRepoEnvProfileVar(tmp, ".env.gitm", "KEY", "val"); err == nil {
		t.Fatal("expected editing .env.gitm as plaintext rejected")
	}

	rep, err := CompareRepoEnvironments(tmp)
	if err != nil {
		t.Fatalf("CompareRepoEnvironments: %v", err)
	}
	if len(rep.Profiles) != 2 || len(rep.Rows) != 3 {
		t.Fatalf("unexpected compare shape: %+v", rep)
	}
	rowByKey := map[string]EnvCompareRow{}
	for _, r := range rep.Rows {
		rowByKey[r.Key] = r
	}
	if rowByKey["DATABASE_URL"].RowStatus != "different" || rowByKey["SENTRY_DSN"].RowStatus != "partial" {
		t.Fatalf("expected DATABASE_URL=different and SENTRY_DSN=partial, got %+v", rowByKey)
	}
	// Ensure zero raw values leak into serialized report fields
	for _, r := range rep.Rows {
		for _, c := range r.Cells {
			if strings.Contains(c.Digest, "postgres://") || strings.Contains(c.Digest, "sentry.example") {
				t.Fatalf("raw env value leaked into digest: %+v", c)
			}
		}
	}
}

func TestConflictParsingResolutionGraphRevertAndRuleSimulation(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	runGitTestCmd(t, "", "config", "--global", "user.name", "Test Dev")
	runGitTestCmd(t, "", "config", "--global", "user.email", "dev@example.dev")

	acc := models.Account{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      "work",
		Username:  "devuser",
		Email:     "expected@company.dev",
		Provider:  models.ProviderGitHub,
		IsDefault: true,
		IsActive:  true,
	}
	if err := db.Create(&acc).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	if err := db.Create(&models.Pattern{
		ID:          uuid.New(),
		AccountID:   acc.ID,
		PatternType: models.PatternTypeOrg,
		Pattern:     "devuser",
		Priority:    9,
		IsEnabled:   true,
	}).Error; err != nil {
		t.Fatalf("create pattern: %v", err)
	}

	repo := filepath.Join(tmpHome, "demo-ux-repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	runGitTestCmd(t, repo, "init")
	runGitTestCmd(t, repo, "config", "user.name", "Test Dev")
	runGitTestCmd(t, repo, "config", "user.email", "dev@example.dev")
	runGitTestCmd(t, repo, "remote", "add", "origin", "https://github.com/devuser/demo-ux-repo.git")

	conflictFile := filepath.Join(repo, "app.ts")
	_ = os.WriteFile(conflictFile, []byte("const x = 1;\n"), 0644)
	_ = os.WriteFile(filepath.Join(repo, ".env"), []byte("API_SECRET=real-secret\n"), 0644)
	runGitTestCmd(t, repo, "add", "app.ts")
	runGitTestCmd(t, repo, "commit", "-m", "initial")

	// Simulate rules: should flag plaintext .env + identity mismatch without committing or mutating
	sim, err := SimulateRepoRules(db, ctx, userID, repo)
	if err != nil {
		t.Fatalf("SimulateRepoRules: %v", err)
	}
	if sim.WouldBlock < 2 || sim.IdentityOK {
		t.Fatalf("expected Simulation to catch both .env and email mismatch cleanly: %+v", sim)
	}
	_ = os.Remove(filepath.Join(repo, ".env"))

	// Verify remotes + commit graph + revert
	remotes, err := GetRepoRemotes(repo)
	if err != nil || len(remotes) != 1 || remotes[0].Protocol != "https" {
		t.Fatalf("unexpected remotes: %+v err=%v", remotes, err)
	}
	graph, err := ListCommitGraph(repo, 10)
	if err != nil || len(graph) != 1 {
		t.Fatalf("unexpected commit graph: %+v err=%v", graph, err)
	}

	_ = os.WriteFile(conflictFile, []byte("const x = 2;\n"), 0644)
	runGitTestCmd(t, repo, "add", "app.ts")
	runGitTestCmd(t, repo, "commit", "-m", "second")
	if err := RevertRepoCommit(repo, "HEAD"); err != nil {
		t.Fatalf("RevertRepoCommit: %v", err)
	}

	// Parse & resolve 3-way conflict markers cleanly
	_ = os.WriteFile(conflictFile, []byte("<<<<<<< HEAD\nconst route = '/a';\n=======\nconst route = '/b';\n>>>>>>> feature\n"), 0644)
	detail, err := GetConflictFileDetail(repo, "app.ts")
	if err != nil || len(detail.Hunks) != 1 || detail.Hunks[0].CurrentLabel != "HEAD" {
		t.Fatalf("GetConflictFileDetail: %+v err=%v", detail, err)
	}
	if err := ResolveConflictFile(repo, "app.ts", "incoming", ""); err != nil {
		t.Fatalf("ResolveConflictFile: %v", err)
	}
	after, _ := os.ReadFile(conflictFile)
	if strings.TrimSpace(string(after)) != "const route = '/b';" {
		t.Fatalf("expected resolved incoming content, got %q", string(after))
	}
}

func TestSessionPasscodeHashAndDeleteRepoGuard(t *testing.T) {
	hash, err := HashSessionPasscode("secret-99")
	if err != nil {
		t.Fatalf("HashSessionPasscode: %v", err)
	}
	if !VerifySessionPasscode(hash, "secret-99") || VerifySessionPasscode(hash, "wrong") {
		t.Fatal("VerifySessionPasscode mismatch")
	}

	tmp := t.TempDir()
	repo := filepath.Join(tmp, "removable-repo")
	_ = os.MkdirAll(repo, 0755)
	runGitTestCmd(t, repo, "init")

	if err := DeleteLocalRepositoryDir(repo, "wrong-name"); err == nil {
		t.Fatal("expected confirmation name mismatch error")
	}
	if err := DeleteLocalRepositoryDir(repo, "removable-repo"); err != nil {
		t.Fatalf("DeleteLocalRepositoryDir: %v", err)
	}
	if _, err := os.Stat(repo); !os.IsNotExist(err) {
		t.Fatalf("expected %s deleted", repo)
	}
}
