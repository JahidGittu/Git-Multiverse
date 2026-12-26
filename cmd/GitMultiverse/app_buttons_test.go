package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
)

func runGitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := services.HiddenCmd("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func boolPtr(b bool) *bool { return &b }

func TestAppAllButtonRPCs_EndToEnd(t *testing.T) {
	app, tmpHome := setupAppTest(t, "workbench")
	t.Setenv("LOCALAPPDATA", tmpHome)
	t.Setenv("GITM_UI_STATE_FILE", filepath.Join(tmpHome, "ui-state.json"))

	// Write a minimal global gitconfig first
	if err := os.WriteFile(filepath.Join(tmpHome, ".gitconfig"), []byte("[user]\n\tname = Init User\n\temail = init@example.com\n"), 0644); err != nil {
		t.Fatalf("write .gitconfig: %v", err)
	}

	// 1. Accounts CRUD + Single Default Invariant + Duplicate Name Guard (0 PATs initially)
	jahid, err := app.CreateAccount(models.CreateAccountInput{
		Name:        "JahidGittu",
		DisplayName: "Jahid Hossen",
		Email:       "jahid.hossen.me@gmail.com",
		Username:    "JahidGittu",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
	})
	if err != nil {
		t.Fatalf("CreateAccount JahidGittu: %v", err)
	}
	if _, err := app.CreateAccount(models.CreateAccountInput{
		Name:        "JahidGittu",
		Email:       "dup@example.com",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
	}); err == nil {
		t.Fatalf("expected duplicate account name error")
	}

	pttabd, err := app.CreateAccount(models.CreateAccountInput{
		Name:        "PTTABD",
		DisplayName: "PTTABD Work",
		Email:       "pttabd@example.com",
		Username:    "PTTABD",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsDefault:   true, // should atomically replace JahidGittu as single default
	})
	if err != nil {
		t.Fatalf("CreateAccount PTTABD: %v", err)
	}
	accs, err := app.GetAccounts()
	if err != nil || len(accs) != 2 {
		t.Fatalf("GetAccounts expected 2 accounts, got %d (err=%v)", len(accs), err)
	}
	defaultCount := 0
	for _, a := range accs {
		if a.IsDefault {
			defaultCount++
		}
	}
	if defaultCount != 1 {
		t.Fatalf("expected strictly 1 default account after CreateAccount(IsDefault:true), got %d", defaultCount)
	}

	// UpdateAccount switching IsDefault back to JahidGittu must unset PTTABD
	if _, err := app.UpdateAccount(jahid.ID.String(), models.UpdateAccountInput{IsDefault: boolPtr(true)}); err != nil {
		t.Fatalf("UpdateAccount IsDefault: %v", err)
	}
	accs, _ = app.GetAccounts()
	for _, a := range accs {
		if a.ID == pttabd.ID && a.IsDefault {
			t.Fatalf("expected PTTABD.IsDefault=false after UpdateAccount set JahidGittu default")
		}
	}

	msjanata, err := app.CreateAccount(models.CreateAccountInput{
		Name:        "msjanata",
		DisplayName: "MS Janata",
		Email:       "janata.ceo@gmail.com",
		Username:    "msjanata",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
	})
	if err != nil {
		t.Fatalf("CreateAccount msjanata: %v", err)
	}

	// 2. Create real git repositories in tmpHome
	repoRoot := filepath.Join(tmpHome, "Projects", "demo-app")
	if err := os.MkdirAll(repoRoot, 0755); err != nil {
		t.Fatalf("mkdir repoRoot: %v", err)
	}
	runGitTest(t, repoRoot, "init")
	runGitTest(t, repoRoot, "config", "user.name", "Your Name")
	runGitTest(t, repoRoot, "config", "user.email", "your.email@example.com")
	runGitTest(t, repoRoot, "remote", "add", "origin", "https://github.com/PTTABD/demo-app.git")
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("# Demo\n"), 0644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitTest(t, repoRoot, "add", "README.md")
	runGitTest(t, repoRoot, "commit", "-m", "initial commit")
	runGitTest(t, repoRoot, "commit", "--allow-empty", "-m", "second wrong commit")

	// Subfolder wrong git-init test repo
	parentProj := filepath.Join(tmpHome, "Practice", "Responsive")
	subImg := filepath.Join(parentProj, "images")
	if err := os.MkdirAll(subImg, 0755); err != nil {
		t.Fatalf("mkdir subImg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(parentProj, "index.html"), []byte("<h1>Hi</h1>\n"), 0644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	runGitTest(t, subImg, "init")

	// 3. Control Center & Rescue buttons WITH ZERO SAVED PATs (critical regression test!)
	if res, err := app.ApplyRescueFix(repoRoot, "bind-account-https", map[string]string{
		"account":     "PTTABD",
		"clearCached": "true",
	}); err != nil || !res.Success {
		t.Fatalf("ApplyRescueFix(bind-account-https) with 0 PATs failed: res=%+v err=%v", res, err)
	}
	insp, err := app.InspectRepoConfig(repoRoot)
	if err != nil || insp.ActiveAccount != "PTTABD" {
		t.Fatalf("expected active account PTTABD after Switch fix, got %q (err=%v)", insp.ActiveAccount, err)
	}

	if res, err := app.ApplyRescueFix("", "enable-gitm-credential", map[string]string{"clearCached": "true"}); err != nil || !res.Success {
		t.Fatalf("ApplyRescueFix(enable-gitm-credential) with 0 PATs failed: res=%+v err=%v", res, err)
	}
	if _, err := app.ApplyRescueFix(repoRoot, "clear-os-credential", map[string]string{"target": "git:https://nonexistent.invalid"}); err != nil {
		t.Fatalf("idempotent clear-os-credential should not fail: %v", err)
	}
	if res, err := app.ApplyRescueFix(subImg, "move-repo-up", nil); err != nil || !res.Success {
		t.Fatalf("move-repo-up failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parentProj, ".git")); err != nil {
		t.Fatalf("expected .git moved up to parentProj: %v", err)
	}
	if _, err := app.ApplyRescueFix(repoRoot, "allow-repo-mismatch", map[string]string{"account": "PTTABD"}); err != nil {
		t.Fatalf("allow-repo-mismatch failed: %v", err)
	}
	if _, err := app.AnalyzeError(repoRoot, "remote: Permission to PTTABD/demo-app.git denied to JahidGittu. fatal: unable to access 'https://github.com/PTTABD/demo-app.git/': The requested URL returned error: 403"); err != nil {
		t.Fatalf("AnalyzeError 403 failed: %v", err)
	}

	// 4. WorkspaceView buttons: switch local/global/dir, unset, hooks, commit reword/reauthor/bulk
	if _, err := app.SwitchProfile(msjanata.Name, "local", repoRoot); err != nil {
		t.Fatalf("SwitchProfile local failed: %v", err)
	}
	if _, err := app.SwitchProfile(jahid.Name, "global", ""); err != nil {
		t.Fatalf("SwitchProfile global failed: %v", err)
	}
	if _, err := app.GetStatus(repoRoot); err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if _, err := app.UnsetRepoConfig(repoRoot, "local", "user.email"); err != nil {
		t.Fatalf("UnsetRepoConfig failed: %v", err)
	}
	if err := app.InstallHook("local", repoRoot); err != nil {
		t.Fatalf("InstallHook local failed: %v", err)
	}
	if hs, err := app.GetHookStatus(repoRoot); err != nil || !hs.RepoInstalled {
		t.Fatalf("expected local hook installed, got %+v err=%v", hs, err)
	}
	if err := app.RemoveHook("local", repoRoot); err != nil {
		t.Fatalf("RemoveHook local failed: %v", err)
	}
	if err := app.InstallHook("global", ""); err != nil {
		t.Fatalf("InstallHook global failed: %v", err)
	}

	commits, err := app.ListCommits(repoRoot, 20)
	if err != nil || len(commits) < 2 {
		t.Fatalf("ListCommits failed: %d err=%v", len(commits), err)
	}
	if err := app.RewordCommit(repoRoot, commits[0].Hash, "updated head message"); err != nil {
		t.Fatalf("RewordCommit failed: %v", err)
	}
	commits, err = app.ListCommits(repoRoot, 20)
	if err != nil || len(commits) < 2 || commits[0].Subject != "updated head message" {
		t.Fatalf("expected updated head message after RewordCommit, got %+v err=%v", commits, err)
	}
	if err := app.ReauthorCommit(repoRoot, commits[0].Hash, "Jahid Hossen", "jahid.hossen.me@gmail.com"); err != nil {
		t.Fatalf("ReauthorCommit failed: %v", err)
	}
	if _, err := app.BulkReauthor(repoRoot, "your.email@example.com", "PTTABD Work", "pttabd@example.com", true); err != nil {
		t.Fatalf("BulkReauthor failed: %v", err)
	}

	// 5. Credential Vault & SSH Keys
	masked, err := app.StoreAccountCredential(jahid.ID.String(), "ghp_ExampleTestToken1234567890abcd", "pat")
	if err != nil || masked == "" {
		t.Fatalf("StoreAccountCredential failed: %v", err)
	}
	if st, err := app.GetAccountCredentialStatus(jahid.ID.String()); err != nil || !st.HasToken {
		t.Fatalf("GetAccountCredentialStatus failed: %+v err=%v", st, err)
	}
	sshKey, err := app.GenerateSSHKey("id_ed25519_btn_test", "ed25519")
	if err != nil {
		t.Fatalf("GenerateSSHKey failed: %v", err)
	}
	if keys, err := app.GetSSHKeys(); err != nil || len(keys) == 0 {
		t.Fatalf("GetSSHKeys failed: %v", err)
	}

	// 6. Auto-Switch Rules & Patterns
	pat, err := app.CreatePattern(models.CreatePatternInput{
		AccountID:   pttabd.ID.String(),
		PatternType: "org",
		Pattern:     "pttabd",
		Priority:    9,
		IsEnabled:   true,
	})
	if err != nil {
		t.Fatalf("CreatePattern failed: %v", err)
	}
	if det, err := app.DetectAccount("https://github.com/PTTABD/website.git"); err != nil || det.Account.Name != "PTTABD" || det.IsFallbackOnly {
		t.Fatalf("DetectAccount failed: %+v err=%v", det, err)
	}
	if detExt, err := app.DetectAccount("https://github.com/torvalds/linux.git"); err != nil || !detExt.IsFallbackOnly || detExt.RemoteOwner != "torvalds" {
		t.Fatalf("expected DetectAccount on unmatched third-party URL to flag IsFallbackOnly=true & RemoteOwner=torvalds, got %+v err=%v", detExt, err)
	}
	ruleFolder := filepath.Join(tmpHome, "WorkRepos")
	if err := os.MkdirAll(ruleFolder, 0755); err != nil {
		t.Fatalf("mkdir ruleFolder: %v", err)
	}
	if err := app.AddDirectoryRule(ruleFolder, "PTTABD"); err != nil {
		t.Fatalf("AddDirectoryRule failed: %v", err)
	}
	if rules, err := app.GetDirectoryRules(); err != nil || len(rules) == 0 {
		t.Fatalf("GetDirectoryRules failed: %v", err)
	}
	if err := app.RemoveDirectoryRule(ruleFolder); err != nil {
		t.Fatalf("RemoveDirectoryRule failed: %v", err)
	}
	if err := app.DeletePattern(pat.ID.String()); err != nil {
		t.Fatalf("DeletePattern failed: %v", err)
	}

	// 7. Clone & Init Repository (including cloning when Destination Folder is an existing non-empty parent!)
	bareRemote := filepath.Join(tmpHome, "bare-origin", "myrepo.git")
	if err := os.MkdirAll(filepath.Dir(bareRemote), 0755); err != nil {
		t.Fatalf("mkdir bare: %v", err)
	}
	runGitTest(t, tmpHome, "init", "--bare", bareRemote)
	parentCloneContainer := filepath.Join(tmpHome, "ExistingParent")
	if err := os.MkdirAll(parentCloneContainer, 0755); err != nil {
		t.Fatalf("mkdir parentCloneContainer: %v", err)
	}
	_ = os.WriteFile(filepath.Join(parentCloneContainer, "existing-file.txt"), []byte("keep"), 0644)
	cloneMsg, err := app.CloneRepository("file://"+filepath.ToSlash(bareRemote), parentCloneContainer, "JahidGittu")
	if err != nil {
		t.Fatalf("CloneRepository into existing parent failed: %v", err)
	}
	if !strings.Contains(cloneMsg, "myrepo") {
		t.Fatalf("expected clone into parent/myrepo, got %q", cloneMsg)
	}
	if _, err := app.GetCloneHistory(); err != nil {
		t.Fatalf("GetCloneHistory failed: %v", err)
	}
	extDst := filepath.Join(tmpHome, "ExtClones", "linux-mirror")
	extMsg, extErr := app.CloneRepository("file://"+filepath.ToSlash(bareRemote), extDst, "__external__")
	if extErr != nil || !strings.Contains(extMsg, "external / unassigned") {
		t.Fatalf("CloneRepository(__external__) failed: %q err=%v", extMsg, extErr)
	}
	if acctOut, _ := services.HiddenCmd("git", "-C", extDst, "config", "--local", "--get", "gitmultiverse.account").Output(); strings.TrimSpace(string(acctOut)) != "" {
		t.Fatalf("expected __external__ clone to keep gitmultiverse.account empty, got %q", string(acctOut))
	}
	if extFlag, _ := services.HiddenCmd("git", "-C", extDst, "config", "--local", "--get", "gitmultiverse.external").Output(); strings.TrimSpace(string(extFlag)) != "true" {
		t.Fatalf("expected __external__ clone to mark gitmultiverse.external=true, got %q", string(extFlag))
	}
	newInitDir := filepath.Join(tmpHome, "Projects", "brand-new-repo")
	if st, err := app.InitRepository(newInitDir, "JahidGittu"); err != nil || st.Inspection == nil || !st.Inspection.IsGitRepo {
		t.Fatalf("InitRepository failed: %+v err=%v", st, err)
	}
	if _, err := app.InitRepository(tmpHome, "JahidGittu"); err == nil {
		t.Fatalf("expected InitRepository on $HOME to be rejected")
	}

	// 8. GuardHealth: Diagnostics + Backup (unencrypted metadata & encrypted secrets) + Restore + Clear App Data
	if _, err := app.RunDiagnostics(); err != nil {
		t.Fatalf("RunDiagnostics failed: %v", err)
	}
	if err := app.FixDiagnostic("global-git-config"); err != nil {
		t.Fatalf("FixDiagnostic(global-git-config) failed: %v", err)
	}
	backupNoSecrets := filepath.Join(tmpHome, "backup-meta.json")
	if _, err := app.CreateBackup(backupNoSecrets, "", false); err != nil {
		t.Fatalf("CreateBackup metadata-only without password failed: %v", err)
	}
	backupEncrypted := filepath.Join(tmpHome, "backup-full.gmv2")
	if _, err := app.CreateBackup(backupEncrypted, "S3cr3tPass!", true); err != nil {
		t.Fatalf("CreateBackup encrypted failed: %v", err)
	}

	// Stats, ScanRepositories, SystemInfo, AuditLogs
	if st, err := app.GetDashboardStats(); err != nil || st.TotalAccounts < 3 {
		t.Fatalf("GetDashboardStats failed: %+v err=%v", st, err)
	}
	if scanned, err := app.ScanRepositories(filepath.Join(tmpHome, "Projects")); err != nil || len(scanned) == 0 {
		t.Fatalf("ScanRepositories failed: len=%d err=%v", len(scanned), err)
	}
	if _, err := app.GetSystemInfo(); err != nil {
		t.Fatalf("GetSystemInfo failed: %v", err)
	}
	if _, err := app.GetAuditLogs(); err != nil {
		t.Fatalf("GetAuditLogs failed: %v", err)
	}

	// Cleanup credential/SSH key & RemoveUserCompletely (Clear App Data) without corrupting open DB
	if err := app.DeleteAccountCredential(jahid.ID.String()); err != nil {
		t.Fatalf("DeleteAccountCredential failed: %v", err)
	}
	if err := app.DeleteSSHKey(sshKey.ID.String()); err != nil {
		t.Fatalf("DeleteSSHKey failed: %v", err)
	}
	if err := app.RemoveUserCompletely(); err != nil {
		t.Fatalf("RemoveUserCompletely (Clear App Data in-process) failed: %v", err)
	}
	// Verify DB connection remains healthy immediately after Clear App Data and RestoreBackup restores state!
	afterWipeAccs, err := app.GetAccounts()
	if err != nil || len(afterWipeAccs) != 0 {
		t.Fatalf("expected 0 accounts and healthy DB after Clear App Data, got %d err=%v", len(afterWipeAccs), err)
	}
	if restRes, err := app.RestoreBackup(backupEncrypted, "S3cr3tPass!"); err != nil || restRes.AccountsCount != 3 {
		t.Fatalf("RestoreBackup after Clear App Data failed: %+v err=%v", restRes, err)
	}
	if err := app.RemoveHook("global", ""); err != nil {
		t.Fatalf("RemoveHook global cleanup failed: %v", err)
	}
}

func TestScanRepositories_ConcurrentOrderAndLabel(t *testing.T) {
	app, tmpHome := setupAppTest(t, "workbench")
	if err := os.WriteFile(filepath.Join(tmpHome, ".gitconfig"), []byte("[user]\n\tname = JahidGittu\n\temail = jahid.hossen.me@gmail.com\n"), 0644); err != nil {
		t.Fatalf("write .gitconfig: %v", err)
	}
	if _, err := app.CreateAccount(models.CreateAccountInput{
		Name:        "JahidGittu",
		Email:       "jahid.hossen.me@gmail.com",
		Username:    "JahidGittu",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
	}); err != nil {
		t.Fatalf("CreateAccount 1: %v", err)
	}
	if _, err := app.CreateAccount(models.CreateAccountInput{
		Name:        "PTTABD",
		Email:       "pttabd@example.com",
		Username:    "PTTABD",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
	}); err != nil {
		t.Fatalf("CreateAccount 2: %v", err)
	}

	scanRoot := filepath.Join(tmpHome, "Workspace10")
	for i := 0; i < 10; i++ {
		dir := filepath.Join(scanRoot, fmt.Sprintf("repo-%02d", i))
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		runGitTest(t, dir, "init")
		runGitTest(t, dir, "config", "user.email", "jahid.hossen.me@gmail.com")
		runGitTest(t, dir, "remote", "add", "origin", fmt.Sprintf("https://github.com/JahidGittu/proj-%02d.git", i))
	}

	scanned, err := app.ScanRepositories(scanRoot)
	if err != nil {
		t.Fatalf("ScanRepositories failed: %v", err)
	}
	if len(scanned) != 10 {
		t.Fatalf("expected 10 repos, got %d", len(scanned))
	}
	for i, r := range scanned {
		wantSuffix := fmt.Sprintf("repo-%02d", i)
		if filepath.Base(r.Path) != wantSuffix {
			t.Fatalf("index %d order mismatch: expected %s, got %s", i, wantSuffix, r.Path)
		}
		if r.Status == "https-403-risk" && r.FixLabel != "Turn On Separate Logins" {
			t.Fatalf("expected updated FixLabel 'Turn On Separate Logins', got %q", r.FixLabel)
		}
	}
}

func TestAppV22OverhaulRPCs(t *testing.T) {
	app, tmpHome := setupAppTest(t, "workbench")
	t.Setenv("LOCALAPPDATA", tmpHome)
	t.Setenv("GITM_UI_STATE_FILE", filepath.Join(tmpHome, "ui-state.json"))

	gitCfgPath := filepath.Join(tmpHome, ".gitconfig")
	if err := os.WriteFile(gitCfgPath, []byte("[user]\n\tname = Init User\n\temail = init@example.com\n"), 0644); err != nil {
		t.Fatalf("write .gitconfig: %v", err)
	}

	// Seed default account + test ImportSelectedAccounts (only selected imported + token saved)
	importedCount, err := app.ImportSelectedAccounts([]SetupAccountSelection{
		{
			Name:        "JahidGittu",
			DisplayName: "Jahid Hossen",
			Username:    "JahidGittu",
			Email:       "jahid.hossen.me@gmail.com",
			Provider:    "github",
			AccountType: "personal",
			Token:       "ghp_test_wizard_import_token_123456",
			IsDefault:   true,
			Selected:    true,
		},
		{
			Name:        "SkippedAccount",
			DisplayName: "Skipped User",
			Username:    "SkippedAccount",
			Email:       "skipped@example.com",
			Provider:    "github",
			AccountType: "personal",
			Selected:    false,
		},
	})
	if err != nil {
		t.Fatalf("ImportSelectedAccounts failed: %v", err)
	}
	if importedCount != 1 {
		t.Fatalf("expected ImportSelectedAccounts to import 1 account, got %d", importedCount)
	}
	accs, err := app.GetAccounts()
	if err != nil || len(accs) != 1 || accs[0].Name != "JahidGittu" {
		t.Fatalf("expected only JahidGittu after ImportSelectedAccounts, got %+v err=%v", accs, err)
	}
	if credStatus, err := app.GetAccountCredentialStatus(accs[0].ID.String()); err != nil || !credStatus.HasToken {
		t.Fatalf("expected stored token for imported account, got %+v err=%v", credStatus, err)
	}

	// Setup bare remote + repo with upstream tracking, dirty working tree, and wrong-email unpushed commit
	bareDir := filepath.Join(tmpHome, "bare-live.git")
	runGitTest(t, tmpHome, "init", "--bare", bareDir)

	liveRoot := filepath.Join(tmpHome, "LiveProjects")
	repoDir := filepath.Join(liveRoot, "live-telemetry-repo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	runGitTest(t, repoDir, "init")
	runGitTest(t, repoDir, "config", "user.name", "JahidGittu")
	runGitTest(t, repoDir, "config", "user.email", "jahid.hossen.me@gmail.com")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("init\n"), 0644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitTest(t, repoDir, "add", "README.md")
	runGitTest(t, repoDir, "commit", "-m", "initial clean commit")
	runGitTest(t, repoDir, "remote", "add", "origin", "file://"+filepath.ToSlash(bareDir))
	runGitTest(t, repoDir, "push", "-u", "origin", "HEAD")

	// Point origin to HTTPS URL so scanner classifies HTTPS + unpushed mismatch + dirty file
	runGitTest(t, repoDir, "remote", "set-url", "origin", "https://github.com/JahidGittu/live-telemetry-repo.git")
	if err := os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("wip\n"), 0644); err != nil {
		t.Fatalf("write feature.txt: %v", err)
	}
	runGitTest(t, repoDir, "add", "feature.txt")
	runGitTest(t, repoDir, "-c", "user.name=Wrong Name", "-c", "user.email=wrong@example.com", "commit", "-m", "mismatched local commit")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("modified tracked file\n"), 0644); err != nil {
		t.Fatalf("modify README.md: %v", err)
	}

	scanned, err := app.ScanRepositories(liveRoot)
	if err != nil || len(scanned) != 1 {
		t.Fatalf("ScanRepositories failed: len=%d err=%v", len(scanned), err)
	}
	r := scanned[0]
	if r.Branch == "" || !strings.EqualFold(r.Protocol, "https") {
		t.Fatalf("expected non-empty Branch and HTTPS Protocol, got Branch=%q Protocol=%q", r.Branch, r.Protocol)
	}
	if r.DirtyCount < 1 || r.UnpushedCount != 1 || r.UnpushedMismatchCount != 1 {
		t.Fatalf("expected DirtyCount>=1 UnpushedCount=1 UnpushedMismatchCount=1, got dirty=%d unpushed=%d mismatch=%d",
			r.DirtyCount, r.UnpushedCount, r.UnpushedMismatchCount)
	}

	// PreviewConfigAction for switch-repo, switch-remote-ssh, switch-remote-https
	for _, action := range []string{"switch-repo", "switch-remote-ssh", "switch-remote-https"} {
		prev, err := app.PreviewConfigAction(repoDir, action, "JahidGittu", "local")
		if err != nil {
			t.Fatalf("PreviewConfigAction(%s) failed: %v", action, err)
		}
		if prev == nil || prev.ActionTitle == "" || len(prev.Changes) == 0 {
			t.Fatalf("expected non-empty ConfigPreviewResult for %s, got %+v", action, prev)
		}
	}

	// Attach an SSH key to JahidGittu, then test bidirectional remote protocol toggle: HTTPS -> SSH -> HTTPS
	sshKey, err := app.GenerateSSHKey("id_ed25519_live", "ed25519")
	if err != nil {
		t.Fatalf("GenerateSSHKey failed: %v", err)
	}
	sshKeyID := sshKey.ID.String()
	if _, err := app.UpdateAccount(accs[0].ID.String(), models.UpdateAccountInput{SSHKeyID: &sshKeyID}); err != nil {
		t.Fatalf("UpdateAccount SSHKeyID failed: %v", err)
	}
	if fixSSH, err := app.ApplyRescueFix(repoDir, "switch-remote-ssh", map[string]string{"account": "JahidGittu"}); err != nil || !fixSSH.Success {
		t.Fatalf("ApplyRescueFix(switch-remote-ssh) failed: %+v err=%v", fixSSH, err)
	}
	sshRemote := runGitTest(t, repoDir, "remote", "get-url", "origin")
	if !strings.HasPrefix(sshRemote, "git@") {
		t.Fatalf("expected SSH remote URL after switch-remote-ssh, got %q", sshRemote)
	}
	if fixHTTPS, err := app.ApplyRescueFix(repoDir, "switch-remote-https", nil); err != nil || !fixHTTPS.Success {
		t.Fatalf("ApplyRescueFix(switch-remote-https) failed: %+v err=%v", fixHTTPS, err)
	}
	httpsRemote := runGitTest(t, repoDir, "remote", "get-url", "origin")
	if !strings.HasPrefix(httpsRemote, "https://github.com/JahidGittu/") {
		t.Fatalf("expected HTTPS remote URL after switch-remote-https, got %q", httpsRemote)
	}

	// Clean dirty working-tree change before rewriting unpushed commit author emails
	runGitTest(t, repoDir, "checkout", "--", "README.md")

	// BatchFixUnpushedEmails fixes the unpushed mismatched commit email
	fixedCount, err := app.BatchFixUnpushedEmails([]string{repoDir})
	if err != nil {
		t.Fatalf("BatchFixUnpushedEmails failed: %v", err)
	}
	if fixedCount != 1 {
		t.Fatalf("expected BatchFixUnpushedEmails to fix 1 repo, got %d", fixedCount)
	}
	afterFixScan, err := app.ScanRepositories(liveRoot)
	if err != nil || len(afterFixScan) != 1 || afterFixScan[0].UnpushedMismatchCount != 0 {
		t.Fatalf("expected UnpushedMismatchCount=0 after BatchFixUnpushedEmails, got %+v err=%v", afterFixScan, err)
	}

	// Directory rules: MatchDirectoryRuleForPath + PruneStaleDirectoryRules
	validDir := filepath.Join(tmpHome, "ValidWork")
	staleDir := filepath.Join(tmpHome, "StaleWork")
	if err := os.MkdirAll(validDir, 0755); err != nil {
		t.Fatalf("mkdir validDir: %v", err)
	}
	if err := os.MkdirAll(staleDir, 0755); err != nil {
		t.Fatalf("mkdir staleDir: %v", err)
	}
	if err := app.AddDirectoryRule(validDir, "JahidGittu"); err != nil {
		t.Fatalf("AddDirectoryRule validDir: %v", err)
	}
	if err := app.AddDirectoryRule(staleDir, "JahidGittu"); err != nil {
		t.Fatalf("AddDirectoryRule staleDir: %v", err)
	}
	matched, err := app.MatchDirectoryRuleForPath(filepath.Join(validDir, "sub-project"))
	if err != nil || matched == nil || matched.AccountName != "JahidGittu" {
		t.Fatalf("expected MatchDirectoryRuleForPath to match JahidGittu, got %+v err=%v", matched, err)
	}
	if err := os.RemoveAll(staleDir); err != nil {
		t.Fatalf("remove staleDir: %v", err)
	}
	pruned, err := app.PruneStaleDirectoryRules()
	if err != nil || pruned != 1 {
		t.Fatalf("expected PruneStaleDirectoryRules=1, got %d err=%v", pruned, err)
	}

	// v2.3.0 RPCs: InspectRepoSafety, ClearRepoIndexLock, ToggleRepoSSHSigning, SubmitAuthPickerSelection
	safetyRep, err := app.InspectRepoSafety(repoDir)
	if err != nil || safetyRep == nil || safetyRep.DetachedHEAD {
		t.Fatalf("InspectRepoSafety unexpected: %+v err=%v", safetyRep, err)
	}
	lockFile := filepath.Join(repoDir, ".git", "index.lock")
	if err := os.WriteFile(lockFile, []byte("stale"), 0644); err != nil {
		t.Fatalf("write lockFile: %v", err)
	}
	past := time.Now().Add(-2 * time.Minute)
	_ = os.Chtimes(lockFile, past, past)
	restoreGitCheck := services.SetGitProcessRunningCheckForTest(func() bool { return false })
	cleared, err := app.ClearRepoIndexLock(repoDir)
	restoreGitCheck()
	if err != nil || cleared == "" {
		t.Fatalf("ClearRepoIndexLock failed: %q err=%v", cleared, err)
	}
	if resSignOn, err := app.ToggleRepoSSHSigning(repoDir, true, "JahidGittu"); err != nil || !resSignOn.Success {
		t.Fatalf("ToggleRepoSSHSigning(true) failed: %+v err=%v", resSignOn, err)
	}
	if resSignOff, err := app.ToggleRepoSSHSigning(repoDir, false, ""); err != nil || !resSignOff.Success {
		t.Fatalf("ToggleRepoSSHSigning(false) failed: %+v err=%v", resSignOff, err)
	}
	if err := app.SubmitAuthPickerSelection(repoDir, "github.com", "JahidGittu", "ghp_NewPickerToken1234567890abcd"); err != nil {
		t.Fatalf("SubmitAuthPickerSelection failed: %v", err)
	}

	// v2.4.0 Working Tree & Daily Cockpit RPCs
	_ = os.WriteFile(filepath.Join(repoDir, "cockpit.txt"), []byte("hello cockpit\n"), 0644)
	wt, err := app.GetWorkingTree(repoDir)
	if err != nil || wt == nil || wt.Clean {
		t.Fatalf("GetWorkingTree expected dirty file, got %+v err=%v", wt, err)
	}
	diffPreview, err := app.GetFileDiff(repoDir, "cockpit.txt", false)
	if err != nil || !strings.Contains(diffPreview, "hello cockpit") {
		t.Fatalf("GetFileDiff unexpected: %q err=%v", diffPreview, err)
	}
	if err := app.StageRepoFiles(repoDir, []string{"cockpit.txt"}); err != nil {
		t.Fatalf("StageRepoFiles failed: %v", err)
	}
	commitRes, err := app.SafeCommitRepo(repoDir, "feat: v2.4 cockpit test commit", false, true)
	if err != nil || commitRes == nil || !commitRes.Success {
		t.Fatalf("SafeCommitRepo failed: %+v err=%v", commitRes, err)
	}
	if _, err := app.UndoLastCommitSoft(repoDir); err != nil {
		t.Fatalf("UndoLastCommitSoft failed: %v", err)
	}
	if err := app.UnstageRepoFiles(repoDir, []string{"cockpit.txt"}); err != nil {
		t.Fatalf("UnstageRepoFiles failed: %v", err)
	}
	if _, err := app.DiscardRepoFiles(repoDir, []string{"cockpit.txt"}); err != nil {
		t.Fatalf("DiscardRepoFiles failed: %v", err)
	}
	branches, err := app.ListRepoBranches(repoDir)
	if err != nil || len(branches) == 0 {
		t.Fatalf("ListRepoBranches failed: %+v err=%v", branches, err)
	}

	// RemoveUserCompletelyWithOptions(false): wipes DB accounts while keeping ~/.gitconfig entries intact
	sentinelCfg := "[user]\n\tname = Init User\n\temail = init@example.com\n[credential]\n\thelper = !gitm credential\n"
	if err := os.WriteFile(gitCfgPath, []byte(sentinelCfg), 0644); err != nil {
		t.Fatalf("write sentinel .gitconfig: %v", err)
	}
	if err := app.RemoveUserCompletelyWithOptions(false); err != nil {
		t.Fatalf("RemoveUserCompletelyWithOptions(false) failed: %v", err)
	}
	postWipeAccs, err := app.GetAccounts()
	if err != nil || len(postWipeAccs) != 0 {
		t.Fatalf("expected 0 accounts after RemoveUserCompletelyWithOptions(false), got %d err=%v", len(postWipeAccs), err)
	}
	afterCfgBytes, err := os.ReadFile(gitCfgPath)
	if err != nil || !strings.Contains(string(afterCfgBytes), "!gitm credential") {
		t.Fatalf("expected ~/.gitconfig credential helper preserved when revertGitConfig=false, got %q err=%v", string(afterCfgBytes), err)
	}
}


func TestAppStrictDotGitContainment_P0(t *testing.T) {
	app, tmpHome := setupAppTest(t, "p0gitonly")

	// SetScanRoots must reject unsafe $HOME or Downloads roots
	if err := app.SetScanRoots([]string{tmpHome}); err == nil {
		t.Fatalf("expected SetScanRoots to reject user home root %s", tmpHome)
	}
	dlDir := filepath.Join(tmpHome, "Downloads")
	_ = os.MkdirAll(dlDir, 0755)
	if err := app.SetScanRoots([]string{dlDir}); err == nil {
		t.Fatalf("expected SetScanRoots to reject Downloads root %s", dlDir)
	}

	// Valid subfolder root inside home succeeds
	wsDir := filepath.Join(tmpHome, "Projects")
	_ = os.MkdirAll(wsDir, 0755)
	if err := app.SetScanRoots([]string{wsDir}); err != nil {
		t.Fatalf("expected SetScanRoots(%s) to succeed, got %v", wsDir, err)
	}

	// Stale/plain ActiveRepo is automatically pruned when reading GetWorkbenchState
	plainDir := filepath.Join(wsDir, "plain-not-git")
	_ = os.MkdirAll(plainDir, 0755)
	if err := app.SaveWorkbenchState(WorkbenchUIState{ActiveRepo: plainDir}); err != nil {
		t.Fatalf("SaveWorkbenchState failed: %v", err)
	}
	if st := app.GetWorkbenchState(); st.ActiveRepo != "" {
		t.Fatalf("expected stale plain folder ActiveRepo to be pruned, got %q", st.ActiveRepo)
	}

	// GetStatus rejects plain non-.git directory cleanly
	if _, err := app.GetStatus(plainDir); err == nil {
		t.Fatalf("expected GetStatus(%s) on plain non-.git dir to return error", plainDir)
	}
}


func TestAppEnvVaultCheckpointsAndSuggest_RPC(t *testing.T) {
	app, tmpHome := setupAppTest(t, "envckpt")

	repoDir := filepath.Join(tmpHome, "Projects", "rpc-env-ckpt")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTest(t, tmpHome, "init", repoDir)
	runGitTest(t, repoDir, "config", "user.name", "RPC Tester")
	runGitTest(t, repoDir, "config", "user.email", "rpc@real.dev")
	_ = os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0644)
	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("API_SECRET=rpc_test_secret\n"), 0600)
	runGitTest(t, repoDir, "add", "main.go")
	runGitTest(t, repoDir, "commit", "-m", "init")

	// 1. Inspect / Lock / Reveal / Unlock .env via App RPC
	envs, err := app.InspectRepoEnvFiles(repoDir)
	if err != nil || len(envs) != 1 || envs[0].Name != ".env" {
		t.Fatalf("InspectRepoEnvFiles failed: %+v err=%v", envs, err)
	}
	if strings.Contains(envs[0].Keys[0].MaskedValue, "rpc_test_secret") {
		t.Fatalf("InspectRepoEnvFiles leaked secret in masked preview")
	}
	lockRes, err := app.LockRepoEnvFile(repoDir, ".env", nil)
	if err != nil || lockRes.VarCount != 1 {
		t.Fatalf("LockRepoEnvFile failed: %+v err=%v", lockRes, err)
	}
	revealed, err := app.RevealRepoEnvFile(repoDir, ".env.gitm")
	if err != nil || len(revealed) == 0 {
		t.Fatalf("RevealRepoEnvFile failed: %+v err=%v", revealed, err)
	}
	if _, err := app.UnlockRepoEnvFile(repoDir, ".env.gitm", true); err != nil {
		t.Fatalf("UnlockRepoEnvFile failed: %v", err)
	}

	// 2. Checkpoints Create / List / Restore via App RPC
	cp, err := app.CreateCheckpoint(repoDir, "Before edit")
	if err != nil || cp.ID == "" {
		t.Fatalf("CreateCheckpoint failed: %+v err=%v", cp, err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n// broken edit\n"), 0644)
	list, err := app.ListCheckpoints(repoDir)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListCheckpoints failed: %+v err=%v", list, err)
	}
	rRes, err := app.RestoreCheckpoint(repoDir, cp.ID)
	if err != nil || rRes.SafetyUndoRef == "" {
		t.Fatalf("RestoreCheckpoint failed: %+v err=%v", rRes, err)
	}
	restoredMain, _ := os.ReadFile(filepath.Join(repoDir, "main.go"))
	if !strings.Contains(string(restoredMain), "func main()") {
		t.Fatalf("expected restored main.go contents, got %q", string(restoredMain))
	}

	// 3. SuggestCommitMessage on staged edit
	_ = os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\nfunc main() { println(1) }\n"), 0644)
	runGitTest(t, repoDir, "add", "main.go")
	sug, err := app.SuggestCommitMessage(repoDir)
	if err != nil || sug.Message == "" {
		t.Fatalf("SuggestCommitMessage failed: %+v err=%v", sug, err)
	}
}


func TestAppDeviceShelfAndSyncConfig_RPC(t *testing.T) {
	app, tmpHome := setupAppTest(t, "shelf_rpc")

	// Default routing policy is strictly Paused
	cfg := app.GetSyncConfig()
	if cfg.Policy != services.RoutingPolicyPaused {
		t.Fatalf("expected default RoutingPolicy='paused', got %+v", cfg)
	}

	syncDir := filepath.Join(tmpHome, "CloudSync")
	_ = os.MkdirAll(syncDir, 0755)
	// P0 safety: cannot enable active policy without approved projects allowlist
	if err := app.SaveSyncConfig(services.SyncConfig{Policy: services.RoutingPolicyFolder, SyncFolder: syncDir}); err == nil {
		t.Fatalf("expected SaveSyncConfig without approved watchedRepos to fail closed")
	}

	repoDir := filepath.Join(tmpHome, "Projects", "shelf-app")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTest(t, tmpHome, "init", repoDir)
	runGitTest(t, repoDir, "config", "user.name", "Shelf Tester")
	runGitTest(t, repoDir, "config", "user.email", "shelf@real.dev")
	_ = os.WriteFile(filepath.Join(repoDir, "app.txt"), []byte("hello shelf"), 0644)
	runGitTest(t, repoDir, "add", "app.txt")
	runGitTest(t, repoDir, "commit", "-m", "init")
	_ = os.WriteFile(filepath.Join(repoDir, "draft.txt"), []byte("unsaved draft"), 0644)

	if err := app.SaveSyncConfig(services.SyncConfig{
		Policy:       services.RoutingPolicyFolder,
		SyncFolder:   syncDir,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
	}); err != nil {
		t.Fatalf("SaveSyncConfig with selected project failed: %v", err)
	}

	// Export and Import .gmshelf bundle via App RPC
	outBundle := filepath.Join(tmpHome, "export.gmshelf")
	expRes, err := app.ExportRepoShelfBundle(repoDir, outBundle, "Pass#Shelf1", false)
	if err != nil || expRes.SizeBytes == 0 {
		t.Fatalf("ExportRepoShelfBundle failed: %+v err=%v", expRes, err)
	}

	destRepo := filepath.Join(tmpHome, "Projects", "shelf-app-restored")
	impRes, err := app.ImportRepoShelfBundle(outBundle, destRepo, "Pass#Shelf1", true)
	if err != nil || impRes.FilesRestored < 1 {
		t.Fatalf("ImportRepoShelfBundle failed: %+v err=%v", impRes, err)
	}

	// Unapproved destRepo must be rejected by SendSmartSync allowlist check!
	if _, blockErr := app.SendSmartSync(destRepo, "Pass#Shelf1", "", false); blockErr == nil {
		t.Fatalf("expected SendSmartSync on unapproved repo %s to fail closed", destRepo)
	}

	// SendSmartSync routes approved repoDir to mapped SyncFolder when policy == folder
	syncRes, err := app.SendSmartSync(repoDir, "Pass#Shelf1", "", false)
	if err != nil || syncRes.RouteUsed != "sync-folder" {
		t.Fatalf("SendSmartSync folder route failed: %+v err=%v", syncRes, err)
	}
	snaps, err := app.ListSyncFolderSnapshots()
	if err != nil || len(snaps) != 1 {
		t.Fatalf("ListSyncFolderSnapshots failed: %+v err=%v", snaps, err)
	}
}

func TestAppScanRepositories_IncludesInitialAndAssignedRepos(t *testing.T) {
	app, tmpHome := setupAppTest(t, "workbench")
	t.Setenv("LOCALAPPDATA", tmpHome)
	t.Setenv("GITM_UI_STATE_FILE", filepath.Join(tmpHome, "ui-state.json"))

	// Create a valid git repo outside standard ~/Projects default folders
	customRepo := filepath.Join(tmpHome, "IsolatedCustomDir", "direct-repo")
	if err := os.MkdirAll(customRepo, 0755); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, tmpHome, "init", customRepo)
	runGitTest(t, customRepo, "config", "user.name", "Direct Tester")
	runGitTest(t, customRepo, "config", "user.email", "direct@example.com")
	_ = os.WriteFile(filepath.Join(customRepo, "README.md"), []byte("hi\n"), 0644)
	runGitTest(t, customRepo, "add", "README.md")
	runGitTest(t, customRepo, "commit", "-m", "init")

	app.InitialRepo = customRepo
	scanned, err := app.ScanRepositories("")
	if err != nil {
		t.Fatalf("ScanRepositories(\"\") failed: %v", err)
	}
	wantReal, evalErr := filepath.EvalSymlinks(customRepo)
	if evalErr != nil || wantReal == "" {
		wantReal = customRepo
	}
	wantClean := filepath.Clean(wantReal)
	found := false
	for _, r := range scanned {
		gotReal, gErr := filepath.EvalSymlinks(r.Path)
		if gErr != nil || gotReal == "" {
			gotReal = r.Path
		}
		if strings.EqualFold(filepath.Clean(gotReal), wantClean) || strings.EqualFold(filepath.Clean(r.Path), filepath.Clean(customRepo)) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected initialRepoPath %s (resolved %s) in ScanRepositories(\"\"), got %+v", customRepo, wantClean, scanned)
	}

	info, err := app.GetSystemInfo()
	if err != nil || strings.TrimSpace(info.CLIPath) == "" {
		t.Fatalf("expected non-empty SystemInfo.CLIPath, got %+v err=%v", info, err)
	}
}
