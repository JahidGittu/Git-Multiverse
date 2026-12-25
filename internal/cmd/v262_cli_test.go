package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
)

func TestV262_OrgRepoHookBlocksWrongEmailAndEmptyForceEnvAborts(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")
	_ = os.MkdirAll(cfgDir, 0755)
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Personal Dev\n\temail = personal@gmail.com\n[credential]\n\thelper = manager\n"), 0644)

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", cfgDir)
	t.Setenv("GITM_NONINTERACTIVE", "1")
	t.Setenv("GITM_SYNC_FOREGROUND", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	db, err := initDB()
	if err != nil {
		t.Fatalf("initDB failed: %v", err)
	}
	if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
		defer func() { _ = sqlDB.Close() }()
	}
	ctx := context.Background()
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		t.Fatalf("FindOrCreateGuest: %v", err)
	}
	workAcc := &models.Account{
		UserID:      user.ID,
		Name:        "work",
		DisplayName: "Work Dev",
		Username:    "work-dev",
		Email:       "work@acme-client.com",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsDefault:   true,
	}
	if err := repository.NewAccountRepository(db).Create(ctx, workAcc); err != nil {
		t.Fatalf("create work account: %v", err)
	}

	binDir := filepath.Join(tmp, "bin")
	_ = os.MkdirAll(binDir, 0755)
	exeName := "gitm"
	if runtime.GOOS == "windows" {
		exeName = "gitm.exe"
	}
	gitmBin := filepath.Join(binDir, exeName)
	sharedBin := buildTestGitmBinary(t)
	rawBin, rErr := os.ReadFile(sharedBin)
	if rErr != nil {
		t.Fatalf("read shared gitm binary: %v", rErr)
	}
	if wErr := os.WriteFile(gitmBin, rawBin, 0755); wErr != nil {
		t.Fatalf("write temp gitm: %v", wErr)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	repoDir := filepath.Join(tmp, "org-api")
	_ = os.MkdirAll(repoDir, 0755)

	// 1. Tokenless `gitm init` attached to an arbitrary client org URL (no URL pattern in DB)
	if out, iErr := exec.Command(gitmBin, "init", repoDir, "--account", "work", "--remote", "https://github.com/acme-client/org-api.git", "--yes").CombinedOutput(); iErr != nil {
		t.Fatalf("gitm init failed: %v\n%s", iErr, string(out))
	}

	// Verify tokenless init STILL configured global !gitm credential helper isolation
	credOut, _ := exec.Command("git", "config", "--global", "--get-all", "credential.helper").Output()
	if !strings.Contains(string(credOut), "gitm credential") {
		t.Fatalf("expected tokenless init to isolate global credential.helper (!gitm credential), got:\n%s", string(credOut))
	}

	// 2. Spoof wrong local email behind gitm's back and attempt raw `git commit` on org repo -> MUST BLOCK!
	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("API_SECRET=v262_secret_1\n"), 0600)
	_ = os.WriteFile(filepath.Join(repoDir, "app.go"), []byte("package main\n"), 0644)
	if out, gErr := exec.Command("git", "-C", repoDir, "add", ".").CombinedOutput(); gErr != nil {
		t.Fatalf("git add failed: %v\n%s", gErr, string(out))
	}
	_ = exec.Command("git", "-C", repoDir, "config", "--local", "user.email", "intruder@gmail.com").Run()
	spoofOut, spoofErr := exec.Command("git", "-C", repoDir, "commit", "-m", "spoof attempt").CombinedOutput()
	if spoofErr == nil {
		t.Fatalf("SECURITY FAILURE: pre-commit allowed wrong commit email on bound org repo without URL pattern:\n%s", string(spoofOut))
	}
	if !strings.Contains(string(spoofOut), "mismatch detected") {
		t.Fatalf("expected clear mismatch diagnostic, got:\n%s", string(spoofOut))
	}

	// Restore bound `work` identity -> commit succeeds cleanly with .env.gitm encrypted
	cUse := exec.Command(gitmBin, "use", "work")
	cUse.Dir = repoDir
	if uOut, uErr := cUse.CombinedOutput(); uErr != nil {
		t.Fatalf("gitm use work failed: %v\n%s", uErr, string(uOut))
	}
	if out, cErr := exec.Command("git", "-C", repoDir, "commit", "-m", "initial commit").CombinedOutput(); cErr != nil {
		t.Fatalf("valid commit failed: %v\n%s", cErr, string(out))
	}

	// 3. `git add -f .env && git commit` when .env.gitm already up to date -> MUST ABORT (no empty commit!)
	headBefore, _ := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
	if out, fErr := exec.Command("git", "-C", repoDir, "add", "-f", ".env").CombinedOutput(); fErr != nil {
		t.Fatalf("git add -f .env failed: %v\n%s", fErr, string(out))
	}
	leakOut, leakErr := exec.Command("git", "-C", repoDir, "commit", "-m", "empty leak").CombinedOutput()
	if leakErr == nil {
		t.Fatalf("expected git add -f .env && git commit with unchanged .env.gitm to abort cleanly instead of empty commit:\n%s", string(leakOut))
	}
	headAfter, _ := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
	if strings.TrimSpace(string(headBefore)) != strings.TrimSpace(string(headAfter)) {
		t.Fatalf("expected zero empty commit created, HEAD changed %s -> %s", strings.TrimSpace(string(headBefore)), strings.TrimSpace(string(headAfter)))
	}

	// 4. Edit .env on disk WITHOUT git add and run `gitm commit -m "update env"` -> succeeds on try 1 AND triggers sync when configured!
	syncFolder := filepath.Join(tmp, "sync-folder")
	_ = os.MkdirAll(syncFolder, 0755)
	if err := services.SaveSyncConfig(services.SyncConfig{
		Policy:       services.RoutingPolicyFolder,
		SyncFolder:   syncFolder,
		AutoOnCommit: true,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}); err != nil {
		t.Fatalf("SaveSyncConfig: %v", err)
	}

	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("API_SECRET=v262_updated_2\n"), 0600)
	cCommit := exec.Command(gitmBin, "commit", "-m", "feat: update env via gitm commit")
	cCommit.Dir = repoDir
	commitOut, cErr := cCommit.CombinedOutput()
	if cErr != nil {
		t.Fatalf("gitm commit with edited .env failed: %v\n%s", cErr, string(commitOut))
	}
	if !strings.Contains(string(commitOut), "Auto-encrypted .env.gitm") {
		t.Fatalf("expected gitm commit output to note Auto-encrypted .env.gitm, got:\n%s", string(commitOut))
	}
	snaps, sErr := services.ListSyncFolderSnapshots(syncFolder)
	if sErr != nil || len(snaps) == 0 {
		t.Fatalf("expected AutoOnCommit on `gitm commit` to produce a .gmshelf bundle in %s (snaps=%+v err=%v output=%s)", syncFolder, snaps, sErr, string(commitOut))
	}
}

func TestV262_PostCommitHookSyncAndCloneAutoShadow(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")
	_ = os.MkdirAll(cfgDir, 0755)
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Global Dev\n\temail = global@acme-personal.dev\n"), 0644)

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", cfgDir)
	t.Setenv("GITM_NONINTERACTIVE", "1")
	t.Setenv("GITM_SYNC_FOREGROUND", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))

	db, err := initDB()
	if err != nil {
		t.Fatalf("initDB failed: %v", err)
	}
	if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
		defer func() { _ = sqlDB.Close() }()
	}
	ctx := context.Background()
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		t.Fatalf("FindOrCreateGuest: %v", err)
	}
	acc := &models.Account{
		UserID:      user.ID,
		Name:        "personal",
		DisplayName: "Personal Dev",
		Username:    "personal-dev",
		Email:       "personal@acme-personal.dev",
		Provider:    models.ProviderGitHub,
		IsDefault:   true,
	}
	if err := repository.NewAccountRepository(db).Create(ctx, acc); err != nil {
		t.Fatalf("create account: %v", err)
	}

	binDir := filepath.Join(tmp, "bin")
	_ = os.MkdirAll(binDir, 0755)
	exeName := "gitm"
	if runtime.GOOS == "windows" {
		exeName = "gitm.exe"
	}
	gitmBin := filepath.Join(binDir, exeName)
	sharedBin := buildTestGitmBinary(t)
	rawBin, rErr := os.ReadFile(sharedBin)
	if rErr != nil {
		t.Fatalf("read shared gitm binary: %v", rErr)
	}
	if wErr := os.WriteFile(gitmBin, rawBin, 0755); wErr != nil {
		t.Fatalf("write temp gitm: %v", wErr)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// Prepare a local bare upstream repo so `gitm clone` works completely offline
	bareDir := filepath.Join(tmp, "upstream.git")
	seedDir := filepath.Join(tmp, "seed")
	_ = exec.Command("git", "init", "--bare", bareDir).Run()
	_ = exec.Command("git", "init", seedDir).Run()
	_ = exec.Command("git", "-C", seedDir, "config", "user.name", "Seed").Run()
	_ = exec.Command("git", "-C", seedDir, "config", "user.email", "seed@acme-personal.dev").Run()
	_ = os.WriteFile(filepath.Join(seedDir, "README.md"), []byte("# Hello\n"), 0644)
	_ = exec.Command("git", "-C", seedDir, "add", ".").Run()
	_ = exec.Command("git", "-C", seedDir, "commit", "-m", "seed").Run()
	_ = exec.Command("git", "-C", seedDir, "branch", "-M", "main").Run()
	_ = exec.Command("git", "-C", seedDir, "remote", "add", "origin", bareDir).Run()
	if out, pErr := exec.Command("git", "-C", seedDir, "push", "-u", "origin", "main").CombinedOutput(); pErr != nil {
		t.Fatalf("seed push failed: %v\n%s", pErr, string(out))
	}

	clonedDir := filepath.Join(tmp, "cloned-app")
	syncFolder := filepath.Join(tmp, "hook-sync-folder")
	_ = os.MkdirAll(syncFolder, 0755)
	if err := services.SaveSyncConfig(services.SyncConfig{
		Policy:            services.RoutingPolicyFolder,
		SyncFolder:        syncFolder,
		AutoOnCommit:      true,
		SyncScope:         "selected",
		AutoWatchNewRepos: true,
	}); err != nil {
		t.Fatalf("SaveSyncConfig: %v", err)
	}

	// `gitm clone` enables --auto-shadow=true, installs hooks, and respects AutoWatchNewRepos!
	if out, cErr := exec.Command(gitmBin, "clone", bareDir, clonedDir, "--account", "personal", "-y").CombinedOutput(); cErr != nil {
		t.Fatalf("gitm clone failed: %v\n%s", cErr, string(out))
	}
	if !services.IsAutoShadowEnabled(clonedDir) {
		t.Fatalf("expected cloned repo to enable autoShadowEnv automatically")
	}

	// Verify raw `git commit` triggers `post-commit` hook -> syncs .gmshelf automatically!
	_ = os.WriteFile(filepath.Join(clonedDir, "feature.txt"), []byte("hook sync test\n"), 0644)
	_ = exec.Command("git", "-C", clonedDir, "add", "feature.txt").Run()
	if out, gErr := exec.Command("git", "-C", clonedDir, "commit", "-m", "feat: hook trigger").CombinedOutput(); gErr != nil {
		t.Fatalf("git commit in cloned repo failed: %v\n%s", gErr, string(out))
	}
	snaps, sErr := services.ListSyncFolderSnapshots(syncFolder)
	if sErr != nil || len(snaps) == 0 {
		t.Fatalf("expected post-commit hook AutoOnCommit to write encrypted .gmshelf to %s (snaps=%+v err=%v)", syncFolder, snaps, sErr)
	}

	// Verify `gitm clone --external` clones without locking personal account or email!
	extDst := filepath.Join(tmp, "third-party-ext")
	if out, eErr := exec.Command(gitmBin, "clone", bareDir, extDst, "--external").CombinedOutput(); eErr != nil {
		t.Fatalf("gitm clone --external failed: %v\n%s", eErr, string(out))
	}
	extFlagOut, _ := exec.Command("git", "-C", extDst, "config", "--local", "--get", "gitmultiverse.external").Output()
	if strings.TrimSpace(string(extFlagOut)) != "true" {
		t.Fatalf("expected gitmultiverse.external=true on --external clone, got %q", string(extFlagOut))
	}
	acctOut, _ := exec.Command("git", "-C", extDst, "config", "--local", "--get", "gitmultiverse.account").Output()
	if strings.TrimSpace(string(acctOut)) != "" {
		t.Fatalf("expected zero gitmultiverse.account on --external clone, got %q", string(acctOut))
	}

	// Verify -y on unmatched external owner fails closed even in 1-account setup!
	if out, uErr := exec.Command(gitmBin, "clone", "https://github.com/torvalds/linux.git", filepath.Join(tmp, "fail-unmatched"), "-y").CombinedOutput(); uErr == nil {
		t.Fatalf("expected -y on unmatched third-party owner to fail closed instead of locking personal account; output:\n%s", string(out))
	} else if !strings.Contains(string(out), "--external") {
		t.Fatalf("expected error guidance mentioning --external, got:\n%s", string(out))
	}

	// Verify conflicting --external + --account rejected cleanly
	if out, cErr := exec.Command(gitmBin, "clone", bareDir, filepath.Join(tmp, "conflict-ext"), "--external", "--account", "personal").CombinedOutput(); cErr == nil {
		t.Fatalf("expected --external with --account to fail cleanly, got:\n%s", string(out))
	}
}

func TestShelfWatchAndUnwatchCommands(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")
	_ = os.MkdirAll(cfgDir, 0755)
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Watch Dev\n\temail = watch@dev.local\n"), 0644)

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", cfgDir)
	t.Setenv("GITM_NONINTERACTIVE", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	gitmBin := buildTestGitmBinary(t)
	repoA := filepath.Join(tmp, "repo-a")
	repoB := filepath.Join(tmp, "repo-b")
	plainDir := filepath.Join(tmp, "not-a-repo")
	for _, d := range []string{repoA, repoB, plainDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", repoA).CombinedOutput(); err != nil {
		t.Fatalf("git init repoA: %v\n%s", err, string(out))
	}
	if out, err := exec.Command("git", "init", repoB).CombinedOutput(); err != nil {
		t.Fatalf("git init repoB: %v\n%s", err, string(out))
	}

	// Non-git folder must be refused cleanly
	if out, err := exec.Command(gitmBin, "shelf", "watch", plainDir).CombinedOutput(); err == nil {
		t.Fatalf("expected shelf watch to refuse non-Git folder %s; output:\n%s", plainDir, string(out))
	}

	// Watch repoA -> enables selected scope and adds repoA
	if out, err := exec.Command(gitmBin, "shelf", "watch", repoA).CombinedOutput(); err != nil {
		t.Fatalf("shelf watch repoA failed: %v\n%s", err, string(out))
	}
	cfg := services.LoadSyncConfig()
	if cfg.SyncScope != "selected" || !services.IsRepoWatchedForSync(cfg, repoA) {
		t.Fatalf("expected repoA watched under selected scope, got %+v", cfg)
	}

	// Watch repoB + verify --list shows both
	if out, err := exec.Command(gitmBin, "shelf", "watch", repoB).CombinedOutput(); err != nil {
		t.Fatalf("shelf watch repoB failed: %v\n%s", err, string(out))
	}
	listOut, err := exec.Command(gitmBin, "shelf", "watch", "--list").CombinedOutput()
	if err != nil {
		t.Fatalf("shelf watch --list failed: %v\n%s", err, string(listOut))
	}
	if !strings.Contains(string(listOut), "repo-a") || !strings.Contains(string(listOut), "repo-b") {
		t.Fatalf("expected both repos in shelf watch --list output:\n%s", string(listOut))
	}

	// Remove repoA via `--remove` and repoB via `unwatch`
	if out, err := exec.Command(gitmBin, "shelf", "watch", "--remove", repoA).CombinedOutput(); err != nil {
		t.Fatalf("shelf watch --remove repoA failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(gitmBin, "shelf", "unwatch", repoB).CombinedOutput(); err != nil {
		t.Fatalf("shelf unwatch repoB failed: %v\n%s", err, string(out))
	}
	cfgAfter := services.LoadSyncConfig()
	if services.IsRepoWatchedForSync(cfgAfter, repoA) || services.IsRepoWatchedForSync(cfgAfter, repoB) {
		t.Fatalf("expected both repos removed from WatchedRepos, got %+v", cfgAfter)
	}
}

