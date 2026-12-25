package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
)

func setupAppTest(t *testing.T, bootMode string) (*App, string) {
	t.Helper()
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", tmpHome)
	t.Setenv("GITM_SKIP_OS_CRED_SCAN", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(tmpHome, ".gitconfig"))
	t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(tmpHome, ".gitconfig.system"))

	cfg := &config.Config{
		Database: config.DatabaseConfig{
			Driver: "sqlite",
			DSN:    filepath.Join(tmpHome, "test.db"),
		},
		Security: config.SecurityConfig{
			JWTSecret: "test-secret",
			HashCost:  4,
		},
	}
	db, err := config.InitializeDB(cfg)
	if err != nil {
		t.Fatalf("InitializeDB: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	return NewApp(db, cfg, bootMode, bootMode == "installer"), tmpHome
}

func TestNewAppAndBootMode(t *testing.T) {
	appDefault, _ := setupAppTest(t, "")
	if got := appDefault.GetBootMode(); got != "workbench" {
		t.Fatalf("expected default bootMode workbench, got %q", got)
	}

	appInstaller, _ := setupAppTest(t, "installer")
	if got := appInstaller.GetBootMode(); got != "installer" {
		t.Fatalf("expected installer bootMode, got %q", got)
	}
}

func TestDiscoverSetupAccounts_MultiSourceAndSaveDedup(t *testing.T) {
	app, tmpHome := setupAppTest(t, "installer")
	user, err := app.getGuestUser()
	if err != nil {
		t.Fatalf("getGuestUser: %v", err)
	}

	// 1. Pre-saved vault account (matches JahidGittu)
	saved := app.saveImportedAccountIfNew(app.safeCtx(), user.ID, models.Account{
		Name:        "personal",
		DisplayName: "Jahid Hossen",
		Username:    "JahidGittu",
		Email:       "jahid.hossen.me@gmail.com",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
	})
	if !saved {
		t.Fatalf("expected initial saved account to be inserted")
	}

	// 2. Global gitconfig (same email -> must dedupe against saved account)
	gitconfig := "[user]\n\tname = JahidGittu\n\temail = jahid.hossen.me@gmail.com\n"
	if err := os.WriteFile(filepath.Join(tmpHome, ".gitconfig"), []byte(gitconfig), 0644); err != nil {
		t.Fatalf("write .gitconfig: %v", err)
	}

	// 3. GitHub CLI hosts.yml containing both JahidGittu (should dedupe) and PTTABD (should appear)
	ghDir := filepath.Join(tmpHome, "GitHub CLI")
	if err := os.MkdirAll(ghDir, 0755); err != nil {
		t.Fatalf("mkdir ghDir: %v", err)
	}
	hostsYML := "github.com:\n    users:\n        JahidGittu:\n        PTTABD:\n"
	if err := os.WriteFile(filepath.Join(ghDir, "hosts.yml"), []byte(hostsYML), 0644); err != nil {
		t.Fatalf("write hosts.yml: %v", err)
	}

	// 4. SSH pub key containing metainfinitybd
	sshDir := filepath.Join(tmpHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0755); err != nil {
		t.Fatalf("mkdir .ssh: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_ed25519_meta.pub"), []byte("ssh-ed25519 AAAA ceo.metainfinity@gmail.com\n"), 0644); err != nil {
		t.Fatalf("write pub key: %v", err)
	}

	found, err := app.DiscoverSetupAccounts()
	if err != nil {
		t.Fatalf("DiscoverSetupAccounts failed: %v", err)
	}

	emails := make(map[string]string)
	for _, a := range found {
		src, _ := a.Settings["source"].(string)
		emails[strings.ToLower(a.Email)] = src
	}

	if len(found) != 3 {
		t.Fatalf("expected 3 deduplicated accounts (JahidGittu, PTTABD, metainfinity), got %d: %+v", len(found), emails)
	}
	if _, ok := emails["jahid.hossen.me@gmail.com"]; !ok {
		t.Errorf("missing saved account jahid.hossen.me@gmail.com")
	}
	if emails["pttabd@users.noreply.github.com"] != "github-cli" {
		t.Errorf("expected PTTABD source=github-cli, got %q", emails["pttabd@users.noreply.github.com"])
	}
	if emails["ceo.metainfinity@gmail.com"] != "ssh-key" {
		t.Errorf("expected metainfinity source=ssh-key, got %q", emails["ceo.metainfinity@gmail.com"])
	}

	// Saving again (case-insensitive email) must NOT create duplicates
	dup := app.saveImportedAccountIfNew(app.safeCtx(), user.ID, models.Account{
		Name:     "dup",
		Username: "JahidGittu",
		Email:    "JAHID.HOSSEN.ME@GMAIL.COM",
		Provider: models.ProviderGitHub,
	})
	if dup {
		t.Errorf("expected case-insensitive duplicate email to be skipped")
	}

	// Adding new manual account succeeds and creates org pattern
	manual := app.saveImportedAccountIfNew(app.safeCtx(), user.ID, models.Account{
		Name:     "github-takepcssoftware",
		Username: "takepcssoftware",
		Email:    "takepcssoftware@users.noreply.github.com",
		Provider: models.ProviderGitHub,
	})
	if !manual {
		t.Errorf("expected new manual account to be saved")
	}

	allAccounts, err := repository.NewAccountRepository(app.db).FindByUserID(app.safeCtx(), user.ID)
	if err != nil || len(allAccounts) != 2 {
		t.Fatalf("expected 2 saved DB accounts after manual add, got %d (err=%v)", len(allAccounts), err)
	}
}

func TestWorkbenchUIStatePersistenceAndClamping(t *testing.T) {
	tmpDir := t.TempDir()
	stateFile := filepath.Join(tmpDir, "workbench_state.json")
	t.Setenv("GITM_UI_STATE_FILE", stateFile)

	// Initial load uses sane design-matched defaults
	def := LoadWorkbenchUIState()
	if def.WindowWidth != 1280 || def.WindowHeight != 820 || def.ZoomLevel != 1.0 || !def.ExplorerOpen || def.Theme != "light" || def.ActiveTab != "overview" {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	// Out-of-range values clamp cleanly when persisted
	if err := SaveWorkbenchUIState(WorkbenchUIState{
		VisualSpecVersion: currentVisualSpecVersion,
		WindowWidth:       1500,
		WindowHeight:      920,
		Maximized:         true,
		ZoomLevel:         2.5,
		Theme:             "dark",
		Density:           "compact",
		CodeFontSize:      15,
		ExplorerOpen:      false,
		OutputOpen:        true,
		ActiveTab:         "rules",
		ActiveRepo:        `C:\Projects\Demo`,
		ReposSub:          "clone",
	}); err != nil {
		t.Fatalf("SaveWorkbenchUIState: %v", err)
	}

	loaded := LoadWorkbenchUIState()
	if loaded.WindowWidth != 1500 || loaded.WindowHeight != 920 || !loaded.Maximized || loaded.Theme != "dark" || loaded.Density != "compact" || loaded.CodeFontSize != 15 {
		t.Fatalf("expected saved window bounds 1500x920 maximized + dark theme, got %+v", loaded)
	}
	if loaded.ZoomLevel != 1.60 {
		t.Fatalf("expected clamped zoom 1.60, got %v", loaded.ZoomLevel)
	}
	if loaded.ExplorerOpen || !loaded.OutputOpen || loaded.ActiveTab != "rules" || loaded.ReposSub != "clone" || loaded.SystemSub != "general" {
		t.Fatalf("expected persisted layout/tab/subtab, got %+v", loaded)
	}
}

func TestOpenInFileExplorer_Validation(t *testing.T) {
	app, tmpHome := setupAppTest(t, "workbench")

	if err := app.OpenInFileExplorer("   "); err == nil {
		t.Fatalf("expected error for empty path")
	}

	missing := filepath.Join(tmpHome, "does-not-exist")
	if err := app.OpenInFileExplorer(missing); err == nil {
		t.Fatalf("expected error for missing path %s", missing)
	}
}
