package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
)

func TestCLI_AuthRefreshNonInteractiveContracts(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	// Add an account so account lookup succeeds and tests focus on auth refresh guards
	_, stderrAdd, addCode := runCLI(
		t, bin, work, home, nil,
		"account", "add", "--name", "PTTABD", "--email", "pttabd@example.com", "--username", "PTTABD", "--provider", "github",
	)
	if addCode != 0 {
		t.Fatalf("account add failed (%d): %s", addCode, stderrAdd)
	}

	// 1. Bare `auth refresh` without `--token` or `--show-url` in non-interactive mode must fail cleanly
	stdout, stderr, code := runCLI(t, bin, work, home, nil, "auth", "refresh", "PTTABD")
	combined := stdout + "\n" + stderr
	if code == 0 || strings.Contains(combined, "Incorrect function") || !strings.Contains(combined, "--token") {
		t.Fatalf("expected clean exit 1 naming --token guidance, got code=%d:\n%s", code, combined)
	}

	// 2. Requesting sensitive delete_repo scope without --yes must fail before hitting network
	stdout2, stderr2, code2 := runCLI(t, bin, work, home, nil, "auth", "refresh", "PTTABD", "-s", "delete_repo", "--token", "ghp_dummy")
	combined2 := stdout2 + "\n" + stderr2
	if code2 == 0 || !strings.Contains(combined2, "--yes") || !strings.Contains(combined2, "delete_repo") {
		t.Fatalf("expected sensitive confirmation error naming --yes and delete_repo, got code=%d:\n%s", code2, combined2)
	}
}

func TestCLI_AuthRefreshShowURLAndTokenUpgradeEndToEnd(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GITM_CONFIG_DIR", cfgDir)

	cfg := config.NewConfig()
	db, err := config.InitializeDB(cfg)
	if err != nil {
		t.Fatalf("InitializeDB: %v", err)
	}
	ctx := context.Background()
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		t.Fatalf("FindOrCreateGuest: %v", err)
	}
	acc := &models.Account{
		UserID:      user.ID,
		Name:        "PTTABD",
		Username:    "PTTABD",
		Email:       "pttabd@example.com",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsActive:    true,
	}
	if err := repository.NewAccountRepository(db).Create(ctx, acc); err != nil {
		t.Fatalf("create account: %v", err)
	}
	oldTok := "ghp_InitialSafeToken0001"
	if err := services.StorePATWithScopes(db, ctx, user.ID, acc.ID, models.ProviderGitHub, acc.Username, oldTok, "pat", "repo, read:org"); err != nil {
		t.Fatalf("StorePATWithScopes: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}

	// 1. `--show-url --json` prints scope plan, pre-filled PAT URL, and copyable gh CLI command cleanly
	stdout, stderr, code := runCLI(
		t, bin, work, home, nil,
		"auth", "refresh", "PTTABD", "-s", "workflow,admin:public_key", "--show-url", "--json",
	)
	if code != 0 {
		t.Fatalf("auth refresh --show-url --json failed (%d):\nstdout:%s\nstderr:%s", code, stdout, stderr)
	}
	var preview authRefreshPreviewJSON
	if err := json.Unmarshal([]byte(stdout), &preview); err != nil {
		t.Fatalf("unmarshal preview JSON failed: %v\nraw:\n%s", err, stdout)
	}
	if preview.AccountName != "PTTABD" ||
		!strings.Contains(preview.PATCreateURL, "workflow") ||
		!strings.Contains(preview.PATCreateURL, "admin%3Apublic_key") ||
		preview.GHCommand != "gh auth refresh -h github.com -s repo,read:org,workflow,admin:public_key" {
		t.Fatalf("unexpected --show-url preview payload: %+v", preview)
	}

	// 2. End-to-end mock GitHub `--token` refresh verifies account ownership + updates encrypted vault + rejects mismatch
	newTok := "gho_RefreshedCLI999888"
	wrongTok := "gho_WrongAccount777666"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer " + newTok:
			w.Header().Set("X-OAuth-Scopes", "repo, read:org, workflow, delete_repo")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "PTTABD"})
		case "Bearer " + wrongTok:
			w.Header().Set("X-OAuth-Scopes", "repo, workflow")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "OtherAccount"})
		default:
			w.Header().Set("X-OAuth-Scopes", "repo, read:org")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "PTTABD"})
		}
	}))
	defer srv.Close()

	// Wrong browser account token must be rejected without modifying the stored token
	_, stderrWrong, codeWrong := runCLI(
		t, bin, work, home, []string{"GITM_GITHUB_API_BASE=" + srv.URL},
		"auth", "refresh", "PTTABD", "-s", "workflow", "--token", wrongTok,
	)
	if codeWrong == 0 || !strings.Contains(stderrWrong, "OtherAccount") {
		t.Fatalf("expected mismatch error referencing OtherAccount, got code=%d stderr=%s", codeWrong, stderrWrong)
	}

	// Valid upgraded token including explicit --yes for opt-in delete_repo succeeds and outputs structured JSON
	stdoutUp, stderrUp, codeUp := runCLI(
		t, bin, work, home, []string{"GITM_GITHUB_API_BASE=" + srv.URL},
		"auth", "refresh", "PTTABD", "-s", "workflow,delete_repo", "--token", newTok, "--yes", "--json",
	)
	if codeUp != 0 {
		t.Fatalf("auth refresh --token failed (%d):\nstdout:%s\nstderr:%s", codeUp, stdoutUp, stderrUp)
	}
	if strings.Contains(stdoutUp, newTok) {
		t.Fatalf("stdout leaked raw refreshed token!")
	}
	var refreshed services.TokenPermissionRefreshResult
	if err := json.Unmarshal([]byte(stdoutUp), &refreshed); err != nil {
		t.Fatalf("unmarshal refresh result failed: %v\nraw:\n%s", err, stdoutUp)
	}
	if refreshed.AuthenticatedAs != "PTTABD" ||
		strings.Join(refreshed.AddedScopes, ",") != "workflow,delete_repo" {
		t.Fatalf("unexpected CLI refresh result: %+v", refreshed)
	}
}
