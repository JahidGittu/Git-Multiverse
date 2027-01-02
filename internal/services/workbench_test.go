package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func setupTestEnvAndDB(t *testing.T) (*gorm.DB, uuid.UUID, string) {
	t.Helper()
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", tmpHome)
	t.Setenv("GITM_SKIP_OS_CRED_SCAN", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(tmpHome, ".gitconfig"))
	t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(tmpHome, ".gitconfig.system"))

	dbPath := filepath.Join(tmpHome, "test.db")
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
	db, err := config.InitializeDB(cfg)
	if err != nil {
		t.Fatalf("InitializeDB: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	testEmail := "user@test.local"
	user := models.User{
		ID:       uuid.New(),
		Email:    &testEmail,
		FullName: "Test User",
		IsGuest:  true,
		IsActive: true,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return db, user.ID, tmpHome
}

func runGitTestCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %s (%v)", args, dir, string(out), err)
	}
	return strings.TrimSpace(string(out))
}

func TestEncryption_ED25519AndSaltedPBKDF2(t *testing.T) {
	_, _, _ = setupTestEnvAndDB(t)

	enc, err := NewEncryptionService("device-secret-key")
	if err != nil {
		t.Fatalf("NewEncryptionService: %v", err)
	}

	privPEM, pubKey, fp, err := enc.GenerateSSHKeyPair("ed25519", 0)
	if err != nil {
		t.Fatalf("GenerateSSHKeyPair(ed25519): %v", err)
	}
	if !strings.Contains(privPEM, "BEGIN PRIVATE KEY") || !strings.HasPrefix(pubKey, "ssh-ed25519 ") || !strings.HasPrefix(fp, "SHA256:") {
		t.Fatalf("unexpected generated ed25519 key outputs: pub=%q fp=%q", pubKey, fp)
	}

	diskPath, err := WriteSSHKeyToDisk("id_ed25519_test", privPEM, pubKey)
	if err != nil {
		t.Fatalf("WriteSSHKeyToDisk: %v", err)
	}
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected private key on disk at %s: %v", diskPath, err)
	}

	salt, err := GenerateRandomSalt()
	if err != nil || len(salt) != 16 {
		t.Fatalf("GenerateRandomSalt failed: %v", err)
	}
	salted, err := NewSaltedEncryptionService("strong-pass", salt)
	if err != nil {
		t.Fatalf("NewSaltedEncryptionService: %v", err)
	}
	ct, err := salted.Encrypt("ghp_super_secret_token_123")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	pt, err := salted.Decrypt(ct)
	if err != nil || pt != "ghp_super_secret_token_123" {
		t.Fatalf("Decrypt mismatch: got %q err=%v", pt, err)
	}
}

func TestCredentialStore_EncryptResolveNamespaceAndPattern(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	accA := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "JahidGittu",
		Email:    "jahid@example.com",
		Username: "JahidGittu",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}
	accB := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "codegittu",
		Email:    "codegittu@example.com",
		Username: "codegittu",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}
	if err := db.Create(&accA).Error; err != nil {
		t.Fatalf("create accA: %v", err)
	}
	if err := db.Create(&accB).Error; err != nil {
		t.Fatalf("create accB: %v", err)
	}

	// Org pattern for PTTABD mapped to JahidGittu
	if err := db.Create(&models.Pattern{
		ID:          uuid.New(),
		AccountID:   accA.ID,
		PatternType: models.PatternTypeOrg,
		Pattern:     "pttabd",
		Priority:    9,
		IsEnabled:   true,
	}).Error; err != nil {
		t.Fatalf("create pattern: %v", err)
	}

	if err := StorePAT(db, ctx, userID, accA.ID, "github", "JahidGittu", "ghp_token_jahid", "pat"); err != nil {
		t.Fatalf("StorePAT accA: %v", err)
	}
	if err := StorePAT(db, ctx, userID, accB.ID, "github", "codegittu", "ghp_token_code", "pat"); err != nil {
		t.Fatalf("StorePAT accB: %v", err)
	}

	gotA, err := GetPAT(db, ctx, accA.ID)
	if err != nil || gotA != "ghp_token_jahid" {
		t.Fatalf("GetPAT mismatch: %q %v", gotA, err)
	}
	if !HasPAT(db, ctx, accA.ID) {
		t.Fatal("HasPAT expected true")
	}

	// Wire format round-trip
	wire := FormatGitCredentialStream(map[string]string{
		"protocol": "https",
		"host":     "github.com",
		"path":     "PTTABD/repo.git",
	})
	parsed, err := ParseGitCredentialStream(strings.NewReader(wire))
	if err != nil || parsed["host"] != "github.com" || parsed["path"] != "PTTABD/repo.git" {
		t.Fatalf("ParseGitCredentialStream mismatch: %+v %v", parsed, err)
	}

	// Repo 1: matches PTTABD org pattern even though no namespace set
	repoOrg := filepath.Join(tmpHome, "repo-org")
	runGitTestCmd(t, "", "init", repoOrg)
	u, sec, resolvedAcc, err := ResolveCredentialForURL(db, ctx, userID, "github.com", "PTTABD/Module-7.git", repoOrg)
	if err != nil || u != "JahidGittu" || sec != "ghp_token_jahid" || resolvedAcc.ID != accA.ID {
		t.Fatalf("org resolution failed: u=%q sec=%q err=%v", u, sec, err)
	}

	// Repo 2: explicitly bound to codegittu via credential.namespace
	repoCode := filepath.Join(tmpHome, "repo-code")
	runGitTestCmd(t, "", "init", repoCode)
	runGitTestCmd(t, repoCode, "config", "--local", "credential.namespace", "gitmultiverse:codegittu")
	u2, sec2, resolvedAcc2, err := ResolveCredentialForURL(db, ctx, userID, "github.com", "PTTABD/other.git", repoCode)
	if err != nil || u2 != "codegittu" || sec2 != "ghp_token_code" || resolvedAcc2.ID != accB.ID {
		t.Fatalf("namespace override resolution failed: u=%q sec=%q err=%v", u2, sec2, err)
	}

	if err := DeletePAT(db, ctx, accB.ID); err != nil {
		t.Fatalf("DeletePAT: %v", err)
	}
	if HasPAT(db, ctx, accB.ID) {
		t.Fatal("HasPAT expected false after DeletePAT")
	}
}

func TestCommitFixer_RootAndMultiCommit(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	repo := filepath.Join(tmpHome, "fixer-repo")
	runGitTestCmd(t, "", "init", repo)

	// Commit 1 (root) & Commit 2 with wrong email
	runGitTestCmd(t, repo, "config", "--local", "user.name", "Your Name")
	runGitTestCmd(t, repo, "config", "--local", "user.email", "wrong@example.com")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, repo, "add", ".")
	runGitTestCmd(t, repo, "commit", "-m", "initial root commit")

	if err := os.WriteFile(filepath.Join(repo, "b.txt"), []byte("two\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, repo, "add", ".")
	runGitTestCmd(t, repo, "commit", "-m", "second commit")

	// Switch repo identity to target
	runGitTestCmd(t, repo, "config", "--local", "user.name", "Jahid Hossen")
	runGitTestCmd(t, repo, "config", "--local", "user.email", "jahid@example.com")

	mismatched, err := FindMismatchedCommits(repo, 20)
	if err != nil {
		t.Fatalf("FindMismatchedCommits: %v", err)
	}
	if len(mismatched) != 2 {
		t.Fatalf("expected 2 mismatched commits, got %d", len(mismatched))
	}

	fixed, err := FixMismatchedCommits(repo, "Jahid Hossen", "jahid@example.com", 20)
	if err != nil {
		t.Fatalf("FixMismatchedCommits: %v", err)
	}
	if fixed != 2 {
		t.Fatalf("expected 2 fixed commits, got %d", fixed)
	}

	remaining, err := FindMismatchedCommits(repo, 20)
	if err != nil {
		t.Fatalf("FindMismatchedCommits after fix: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected 0 remaining mismatched commits, got %d", len(remaining))
	}
}

func TestRescue_InspectAndFixes(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	// Create Responsive/index.html and mistakenly init inside Responsive/images
	parentDir := filepath.Join(tmpHome, "Responsive")
	imagesDir := filepath.Join(parentDir, "images")
	if err := os.MkdirAll(imagesDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentDir, "index.html"), []byte("<h1>Hi</h1>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(imagesDir, "hero.png"), []byte("img"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, "", "init", imagesDir)
	runGitTestCmd(t, imagesDir, "config", "--local", "user.name", "Your Name")
	runGitTestCmd(t, imagesDir, "config", "--local", "user.email", "your.email@example.com")
	runGitTestCmd(t, imagesDir, "remote", "add", "origin", "https://github.com/PTTABD/Grid-Practice.git")
	runGitTestCmd(t, "", "config", "--global", "user.name", "JahidGittu")
	runGitTestCmd(t, "", "config", "--global", "user.email", "jahid@example.com")

	if err := db.Create(&models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "JahidGittu",
		Email:    "jahid@example.com",
		Username: "JahidGittu",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	errSample := "remote: Permission to PTTABD/Grid-Practice.git denied to codegittu.\nfatal: unable to access: The requested URL returned error: 403"
	insp, err := AnalyzeAndDiagnoseError(db, ctx, userID, imagesDir, errSample)
	if err != nil {
		t.Fatalf("AnalyzeAndDiagnoseError: %v", err)
	}
	if !insp.WrongFolder.Detected {
		t.Fatal("expected WrongFolder.Detected to be true for images/ subfolder")
	}

	foundIDs := map[string]bool{}
	for _, iss := range insp.Issues {
		foundIDs[iss.ID] = true
	}
	if !foundIDs["error-403-wrong-transport-user"] {
		t.Fatalf("expected 403 transport diagnosis, got issues: %+v", insp.Issues)
	}
	if !foundIDs["local-placeholder-override"] {
		t.Fatalf("expected local placeholder diagnosis, got issues: %+v", insp.Issues)
	}

	// Fix 1: unset local placeholder override
	res1, err := ApplyRescueFix(db, ctx, userID, imagesDir, "unset-local-identity", nil)
	if err != nil || !res1.Success {
		t.Fatalf("unset-local-identity failed: %v", err)
	}
	if res1.UpdatedInspection.EffectiveEmail != "jahid@example.com" {
		t.Fatalf("expected effective email jahid@example.com after unset, got %q", res1.UpdatedInspection.EffectiveEmail)
	}

	// Fix 2: move .git up to Responsive/
	res2, err := ApplyRescueFix(db, ctx, userID, imagesDir, "move-repo-up", nil)
	if err != nil || !res2.Success {
		t.Fatalf("move-repo-up failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parentDir, ".git")); err != nil {
		t.Fatalf("expected .git moved to %s: %v", parentDir, err)
	}
	if _, err := os.Stat(filepath.Join(imagesDir, ".git")); !os.IsNotExist(err) {
		t.Fatalf("expected old .git in %s to be moved", imagesDir)
	}
}

func TestUninstallCleanup_RemovesManagedPreservesPersonal(t *testing.T) {
	db, _, tmpHome := setupTestEnvAndDB(t)

	// Ensure DB handle is closed before deleting ~/.config/gitmultiverse
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}

	// Personal settings that MUST survive uninstall
	runGitTestCmd(t, "", "config", "--global", "user.name", "Real User")
	runGitTestCmd(t, "", "config", "--global", "user.email", "real@example.com")
	runGitTestCmd(t, "", "config", "--global", "--add", "credential.helper", "manager")
	runGitTestCmd(t, "", "config", "--global", "includeIf.gitdir/i:C:/KeepMe/.path", filepath.ToSlash(filepath.Join(tmpHome, ".gitconfig-keep")))

	// GitMultiverse-managed git config entries that MUST be removed
	runGitTestCmd(t, "", "config", "--global", "--add", "credential.helper", "!gitm credential")
	runGitTestCmd(t, "", "config", "--global", "credential.namespace", "gitmultiverse:work")
	runGitTestCmd(t, "", "config", "--global", "gitmultiverse.account", "work")

	profilesDir := filepath.Join(tmpHome, ".config", "gitmultiverse", "profiles")
	if err := os.MkdirAll(profilesDir, 0755); err != nil {
		t.Fatalf("mkdir profiles: %v", err)
	}
	profileFile := filepath.Join(profilesDir, "work.gitconfig")
	if err := os.WriteFile(profileFile, []byte("[user]\n\tname = Work\n"), 0644); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	_ = os.WriteFile(filepath.Join(tmpHome, ".config", "gitmultiverse", "gitmultiverse.db"), []byte("db"), 0644)
	_ = os.WriteFile(filepath.Join(tmpHome, ".config", "gitmultiverse", ".jwt_secret"), []byte("sec"), 0600)
	runGitTestCmd(t, "", "config", "--global", "includeIf.gitdir/i:C:/WorkRepos/.path", filepath.ToSlash(profileFile))

	if err := InstallGlobalPreCommitHook(); err != nil {
		t.Fatalf("InstallGlobalPreCommitHook: %v", err)
	}

	// ~/.ssh/config with both managed and adjacent manual Host blocks
	sshDir := filepath.Join(tmpHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatalf("mkdir .ssh: %v", err)
	}
	sshConfig := "# GitMultiverse: github.com-work\n" +
		"Host github.com-work\n" +
		"  HostName github.com\n" +
		"  User git\n" +
		"  IdentityFile ~/.ssh/id_work\n" +
		"  IdentitiesOnly yes\n" +
		"Host myserver\n" +
		"  HostName 10.0.0.5\n" +
		"  User admin\n"
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(sshConfig), 0600); err != nil {
		t.Fatalf("write ssh config: %v", err)
	}

	// PowerShell profile + .bashrc
	psDir := filepath.Join(tmpHome, "Documents", "WindowsPowerShell")
	_ = os.MkdirAll(psDir, 0755)
	psProfile := filepath.Join(psDir, "Microsoft.PowerShell_profile.ps1")
	_ = os.WriteFile(psProfile, []byte("$env:MY_VAR = \"keep\"\n\n# GitMultiverse prompt\n$env:PATH = \"C:\\GitMultiverse\\bin;$env:PATH\"; gitm prompt --install powershell | Invoke-Expression\n"), 0644)

	bashrc := filepath.Join(tmpHome, ".bashrc")
	_ = os.WriteFile(bashrc, []byte("alias ll='ls -la'\n\nexport PATH=\"/tmp/gitmultiverse/bin:$PATH\" # GitMultiverse\n"), 0644)

	res := CleanupGitMultiverseArtifacts()
	if len(res.RemainingPaths) > 0 {
		t.Fatalf("expected clean config removal, remaining: %v", res.RemainingPaths)
	}

	// Verify ~/.config/gitmultiverse deleted
	if _, err := os.Stat(filepath.Join(tmpHome, ".config", "gitmultiverse")); !os.IsNotExist(err) {
		t.Fatalf("expected ~/.config/gitmultiverse to be removed")
	}

	// Verify personal Git identity preserved
	if got := runGitTestCmd(t, "", "config", "--global", "user.email"); got != "real@example.com" {
		t.Fatalf("expected personal user.email preserved, got %q", got)
	}

	// Verify credential.helper kept manager but dropped gitm credential
	helpers := runGitTestCmd(t, "", "config", "--global", "--get-all", "credential.helper")
	if !strings.Contains(helpers, "manager") || strings.Contains(helpers, "gitm credential") {
		t.Fatalf("unexpected credential.helper after cleanup: %q", helpers)
	}

	// Verify global list has no profiles/work.gitconfig, no gitmultiverse.account, no credential.namespace, but keeps .gitconfig-keep
	globalList := runGitTestCmd(t, "", "config", "--global", "--list")
	if strings.Contains(globalList, "work.gitconfig") ||
		strings.Contains(globalList, "gitmultiverse.account") ||
		strings.Contains(globalList, "gitmultiverse:work") ||
		strings.Contains(globalList, "core.hookspath") {
		t.Fatalf("managed entries leaked in global git config:\n%s", globalList)
	}
	if !strings.Contains(globalList, ".gitconfig-keep") {
		t.Fatalf("expected manual includeIf .gitconfig-keep preserved:\n%s", globalList)
	}

	// Verify SSH config
	sshAfterBytes, err := os.ReadFile(filepath.Join(sshDir, "config"))
	if err != nil {
		t.Fatalf("read ssh config after cleanup: %v", err)
	}
	sshAfter := string(sshAfterBytes)
	if strings.Contains(sshAfter, "github.com-work") || strings.Contains(sshAfter, "# GitMultiverse:") {
		t.Fatalf("managed SSH block remained:\n%s", sshAfter)
	}
	if !strings.Contains(sshAfter, "Host myserver") || !strings.Contains(sshAfter, "10.0.0.5") {
		t.Fatalf("personal SSH block was damaged:\n%s", sshAfter)
	}

	// Verify shell profiles
	psAfterBytes, _ := os.ReadFile(psProfile)
	if strings.Contains(string(psAfterBytes), "GitMultiverse") || !strings.Contains(string(psAfterBytes), "MY_VAR") {
		t.Fatalf("PowerShell profile cleanup wrong:\n%s", string(psAfterBytes))
	}
	bashAfterBytes, _ := os.ReadFile(bashrc)
	if strings.Contains(string(bashAfterBytes), "GitMultiverse") || !strings.Contains(string(bashAfterBytes), "alias ll") {
		t.Fatalf(".bashrc cleanup wrong:\n%s", string(bashAfterBytes))
	}
}

func TestImportGitAccounts_MultiSourceAndPlaceholderFilter(t *testing.T) {
	_, userID, tmpHome := setupTestEnvAndDB(t)

	// 1. Global identity
	runGitTestCmd(t, "", "config", "--global", "user.name", "JahidGittu")
	runGitTestCmd(t, "", "config", "--global", "user.email", "jahid@real.dev")

	// 2. Second account via .gitconfig-work & includeIf
	workCfg := filepath.Join(tmpHome, ".gitconfig-work")
	if err := os.WriteFile(workCfg, []byte("[user]\n\tname = Work Dev\n\temail = work@company.org\n"), 0644); err != nil {
		t.Fatalf("write work cfg: %v", err)
	}
	runGitTestCmd(t, "", "config", "--global", "includeIf.gitdir/i:"+filepath.ToSlash(filepath.Join(tmpHome, "Work"))+"/.path", filepath.ToSlash(workCfg))

	// 3. Real per-repo account & placeholder repo account
	realRepo := filepath.Join(tmpHome, "Projects", "MetaApp")
	_ = os.MkdirAll(realRepo, 0755)
	runGitTestCmd(t, realRepo, "init")
	runGitTestCmd(t, realRepo, "config", "--local", "user.name", "metainfinitybd")
	runGitTestCmd(t, realRepo, "config", "--local", "user.email", "ceo.metainfinity@gmail.com")

	placeholderRepo := filepath.Join(tmpHome, "Projects", "Placeholder")
	_ = os.MkdirAll(placeholderRepo, 0755)
	runGitTestCmd(t, placeholderRepo, "init")
	runGitTestCmd(t, placeholderRepo, "config", "--local", "user.name", "Your Name")
	runGitTestCmd(t, placeholderRepo, "config", "--local", "user.email", "your.email@example.com")

	// 4. SSH pub keys (1 real email, 1 placeholder email, 1 machine hostname without TLD)
	sshDir := filepath.Join(tmpHome, ".ssh")
	_ = os.MkdirAll(sshDir, 0700)
	_ = os.WriteFile(filepath.Join(sshDir, "id_rsa_msjanata.pub"), []byte("ssh-rsa AAAAB3Nza janata.ceo@gmail.com\n"), 0644)
	_ = os.WriteFile(filepath.Join(sshDir, "id_rsa_personal.pub"), []byte("ssh-rsa AAAAB3Nza your_personal_email@email.com\n"), 0644)
	_ = os.WriteFile(filepath.Join(sshDir, "id_rsa.pub"), []byte("ssh-rsa AAAAB3Nza usama@DESKTOP-HOST\n"), 0644)

	// 5. GitHub CLI hosts.yml user (e.g. PTTABD)
	ghDir := filepath.Join(tmpHome, "GitHub CLI")
	_ = os.MkdirAll(ghDir, 0755)
	_ = os.WriteFile(filepath.Join(ghDir, "hosts.yml"), []byte("github.com:\n    git_protocol: https\n    users:\n        PTTABD:\n    user: PTTABD\n"), 0644)

	accounts, err := ImportGitAccounts(userID)
	if err != nil {
		t.Fatalf("ImportGitAccounts: %v", err)
	}

	gotEmails := map[string]bool{}
	for _, a := range accounts {
		gotEmails[strings.ToLower(a.Email)] = true
	}

	for _, want := range []string{"jahid@real.dev", "work@company.org", "ceo.metainfinity@gmail.com", "janata.ceo@gmail.com", "pttabd@users.noreply.github.com"} {
		if !gotEmails[want] {
			t.Fatalf("expected discovered account email %s, got %+v", want, accounts)
		}
	}
	for _, unwanted := range []string{"your.email@example.com", "your_personal_email@email.com", "usama@desktop-host"} {
		if gotEmails[unwanted] {
			t.Fatalf("did not expect placeholder/hostname email %s in %+v", unwanted, accounts)
		}
	}
	if len(accounts) != 5 {
		t.Fatalf("expected exactly 5 deduplicated real accounts, got %d: %+v", len(accounts), accounts)
	}
}

func TestScanRepositories_AccountOwnershipAndSync(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	runGitTestCmd(t, "", "config", "--global", "user.name", "JahidGittu")
	runGitTestCmd(t, "", "config", "--global", "user.email", "jahid@real.dev")
	runGitTestCmd(t, "", "config", "--global", "credential.helper", "manager")

	jahidAcc := models.Account{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      "JahidGittu",
		Username:  "JahidGittu",
		Email:     "jahid@real.dev",
		Provider:  models.ProviderGitHub,
		IsDefault: true,
		IsActive:  true,
	}
	pttaAcc := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "PTTABD",
		Username: "PTTABD",
		Email:    "pttabd@users.noreply.github.com",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}
	if err := db.Create(&jahidAcc).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&pttaAcc).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Pattern{
		ID:          uuid.New(),
		AccountID:   pttaAcc.ID,
		PatternType: models.PatternTypeOrg,
		Pattern:     "pttabd",
		Priority:    8,
		IsEnabled:   true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	root := filepath.Join(tmpHome, "Workspace")
	// 1. PTTABD repo currently committing as JahidGittu -> should be owned by PTTABD and flagged Wrong Acct
	repoPTT := filepath.Join(root, "mistimukh")
	_ = os.MkdirAll(repoPTT, 0755)
	runGitTestCmd(t, "", "init", repoPTT)
	runGitTestCmd(t, repoPTT, "remote", "add", "origin", "https://github.com/PTTABD/mistimukh.git")

	// 2. Third-party cloned repo with HTTPS & active JahidGittu -> classified External ('ProgrammingHero1'), excluded from JahidGittu OwnerAccount, still flags 403 Risk
	repoThird := filepath.Join(root, "hero-resources")
	_ = os.MkdirAll(repoThird, 0755)
	runGitTestCmd(t, "", "init", repoThird)
	runGitTestCmd(t, repoThird, "remote", "add", "origin", "https://github.com/ProgrammingHero1/hero-resources.git")

	// 2b. User's own repo cloned with plain git clone (no local binding) -> matched as account-match under JahidGittu
	repoOwn := filepath.Join(root, "portfolio")
	_ = os.MkdirAll(repoOwn, 0755)
	runGitTestCmd(t, "", "init", repoOwn)
	runGitTestCmd(t, repoOwn, "remote", "add", "origin", "https://github.com/JahidGittu/portfolio.git")

	// 3. Subfolder images/.git inside Responsive/ -> owned by PTTABD, flagged Subfolder
	respParent := filepath.Join(root, "Responsive")
	respImages := filepath.Join(respParent, "images")
	_ = os.MkdirAll(respImages, 0755)
	_ = os.WriteFile(filepath.Join(respParent, "index.html"), []byte("<h1>Hi</h1>"), 0644)
	runGitTestCmd(t, "", "init", respImages)
	runGitTestCmd(t, respImages, "remote", "add", "origin", "https://github.com/PTTABD/responsive.git")

	results, err := ScanRepositories(db, ctx, root)
	if err != nil {
		t.Fatalf("ScanRepositories: %v", err)
	}
	byBase := map[string]RepoScanResult{}
	for _, r := range results {
		byBase[filepath.Base(r.Path)] = r
	}

	gotPTT, ok := byBase["mistimukh"]
	if !ok {
		t.Fatalf("missing mistimukh in scan results: %+v", results)
	}
	if gotPTT.OwnerAccount != "PTTABD" || gotPTT.Status != "remote-mismatch" || gotPTT.IssueTag != "Wrong Account" || gotPTT.FixID != "bind-account-https" {
		t.Fatalf("unexpected PTTABD repo scan result: %+v", gotPTT)
	}
	if gotPTT.IsExternalOrigin || gotPTT.OriginOwnership != "account-match" {
		t.Fatalf("expected mistimukh to be account-match, got %+v", gotPTT)
	}

	gotThird, ok := byBase["hero-resources"]
	if !ok {
		t.Fatalf("missing hero-resources in scan results: %+v", results)
	}
	if !gotThird.IsExternalOrigin || gotThird.OriginOwnership != "external" || gotThird.RemoteOwner != "ProgrammingHero1" {
		t.Fatalf("expected hero-resources external owner ProgrammingHero1, got %+v", gotThird)
	}
	if gotThird.OwnerAccount != "" || gotThird.InheritedAccount != "JahidGittu" || gotThird.ExpectedAccount != "" || gotThird.Status != "https-403-risk" || gotThird.IssueTag != "Shared Login" {
		t.Fatalf("unexpected 3rd-party repo scan result: %+v", gotThird)
	}

	gotOwn, ok := byBase["portfolio"]
	if !ok {
		t.Fatalf("missing portfolio in scan results: %+v", results)
	}
	if gotOwn.IsExternalOrigin || gotOwn.OriginOwnership != "account-match" || gotOwn.OwnerAccount != "JahidGittu" {
		t.Fatalf("expected portfolio owned by JahidGittu via account-match, got %+v", gotOwn)
	}

	gotSub, ok := byBase["images"]
	if !ok {
		t.Fatalf("missing images in scan results: %+v", results)
	}
	if gotSub.OwnerAccount != "PTTABD" || gotSub.Status != "wrong-folder" || gotSub.IssueTag != "Subfolder .git" || gotSub.FixID != "move-repo-up" {
		t.Fatalf("unexpected wrong-folder repo scan result: %+v", gotSub)
	}

	// Verify expanded plain-English error diagnosis for common Git failure messages (401 auth, remote ahead)
	diag401, err := AnalyzeAndDiagnoseError(db, ctx, userID, repoPTT, "fatal: Authentication failed for 'https://github.com/PTTABD/mistimukh.git/' (401)")
	if err != nil || len(diag401.Issues) == 0 || diag401.Issues[0].ID != "error-auth-rejected" {
		t.Fatalf("expected error-auth-rejected diagnosis, got %+v err=%v", diag401, err)
	}
	diagPull, err := AnalyzeAndDiagnoseError(db, ctx, userID, repoPTT, "! [rejected] main -> main (non-fast-forward) error: failed to push some refs")
	if err != nil || len(diagPull.Issues) == 0 || diagPull.Issues[0].ID != "error-non-fast-forward" {
		t.Fatalf("expected error-non-fast-forward diagnosis, got %+v err=%v", diagPull, err)
	}
}

func TestCredentialResolution_FailClosedAndCRLFSanitized(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	personal := models.Account{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      "personal",
		Email:     "personal@dev.local",
		Username:  "personalUser",
		Provider:  models.ProviderGitHub,
		IsActive:  true,
		IsDefault: true,
	}
	work := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "work",
		Email:    "work@corp.local",
		Username: "workUser",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}
	if err := db.Create(&personal).Error; err != nil {
		t.Fatalf("create personal: %v", err)
	}
	if err := db.Create(&work).Error; err != nil {
		t.Fatalf("create work: %v", err)
	}
	if err := StorePAT(db, ctx, userID, personal.ID, models.ProviderGitHub, "personalUser", "ghp_personal_secret", "pat"); err != nil {
		t.Fatalf("StorePAT: %v", err)
	}

	repoWork := filepath.Join(tmpHome, "projects", "corp-repo")
	runGitTestCmd(t, "", "init", repoWork)
	runGitTestCmd(t, repoWork, "remote", "add", "origin", "https://github.com/personalUser/repo.git")
	runGitTestCmd(t, repoWork, "config", "--local", "credential.namespace", "gitmultiverse:work")

	oldWD, _ := os.Getwd()
	_ = os.Chdir(repoWork)
	defer func() { _ = os.Chdir(oldWD) }()

	if _, _, _, err := ResolveCredentialForURL(db, ctx, userID, "github.com", "personalUser/repo.git", repoWork); err == nil {
		t.Fatal("expected ResolveCredentialForURL to fail closed when explicitly bound account 'work' has no token")
	}

	stream := FormatGitCredentialStream(map[string]string{
		"protocol": "https",
		"host":     "github.com",
		"username": "user\nevil=1",
		"password": "tok\r\nquit=1",
	})
	if strings.Contains(stream, "evil=1") && strings.Contains(stream, "\nevil=1") {
		t.Fatalf("newline injection not sanitized in credential stream: %q", stream)
	}
	if strings.Contains(stream, "tok\r\n") {
		t.Fatalf("CRLF injection not sanitized in credential stream: %q", stream)
	}
}

func TestValidateSSHKeyName_TraversalRejected(t *testing.T) {
	invalid := []string{"", ".", "..", "../id_rsa", "sub/key", `sub\key`, "C:key", "bad\x00key"}
	for _, n := range invalid {
		if err := ValidateSSHKeyName(n); err == nil {
			t.Errorf("ValidateSSHKeyName(%q) should fail", n)
		}
	}
	if err := ValidateSSHKeyName("id_ed25519_work"); err != nil {
		t.Errorf("ValidateSSHKeyName(valid) failed: %v", err)
	}
}

func TestCollaboratorOverrides_AllowMismatchAndTrustFolder(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	personal := models.Account{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      "JahidGittu",
		Email:     "jahid@real.dev",
		Username:  "JahidGittu",
		Provider:  models.ProviderGitHub,
		IsActive:  true,
		IsDefault: true,
	}
	clientOrg := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "ClientOrg",
		Email:    "client@agency.dev",
		Username: "ClientOrg",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}
	_ = db.Create(&personal).Error
	_ = db.Create(&clientOrg).Error
	_ = db.Create(&models.Pattern{
		ID:          uuid.New(),
		AccountID:   clientOrg.ID,
		PatternType: models.PatternTypeOrg,
		Pattern:     "clientorg",
		Priority:    8,
		IsEnabled:   true,
	}).Error
	_ = StorePAT(db, ctx, userID, personal.ID, models.ProviderGitHub, "JahidGittu", "ghp_collab_pat_token", "pat")

	runGitTestCmd(t, "", "config", "--global", "credential.helper", "!gitm credential")
	runGitTestCmd(t, "", "config", "--global", "credential.useHttpPath", "true")

	repoSub := filepath.Join(tmpHome, "Projects", "Site", "images")
	_ = os.MkdirAll(filepath.Join(tmpHome, "Projects", "Site"), 0755)
	_ = os.WriteFile(filepath.Join(tmpHome, "Projects", "Site", "index.html"), []byte("<h1>hi</h1>"), 0644)
	runGitTestCmd(t, "", "init", repoSub)
	runGitTestCmd(t, repoSub, "remote", "add", "origin", "https://github.com/ClientOrg/site.git")
	runGitTestCmd(t, repoSub, "config", "--local", "user.name", "JahidGittu")
	runGitTestCmd(t, repoSub, "config", "--local", "user.email", "jahid@real.dev")
	runGitTestCmd(t, repoSub, "config", "--local", "credential.namespace", "gitmultiverse:JahidGittu")

	inspBefore, err := InspectRepoConfig(db, ctx, userID, repoSub)
	if err != nil {
		t.Fatalf("InspectRepoConfig: %v", err)
	}
	if len(inspBefore.Issues) < 2 {
		t.Fatalf("expected both wrong-folder and remote-account-mismatch issues, got %+v", inspBefore.Issues)
	}

	if _, err := ApplyRescueFix(db, ctx, userID, repoSub, "allow-repo-mismatch", map[string]string{"account": "JahidGittu"}); err != nil {
		t.Fatalf("allow-repo-mismatch: %v", err)
	}
	if _, err := ApplyRescueFix(db, ctx, userID, repoSub, "ignore-wrong-folder", nil); err != nil {
		t.Fatalf("ignore-wrong-folder: %v", err)
	}

	inspAfter, err := InspectRepoConfig(db, ctx, userID, repoSub)
	if err != nil {
		t.Fatalf("InspectRepoConfig after overrides: %v", err)
	}
	if len(inspAfter.Issues) != 0 {
		t.Fatalf("expected 0 issues after collaborator & trust-folder overrides, got %+v", inspAfter.Issues)
	}
}

func TestParseCloneArgs_BooleanFlagsAndTargetDir(t *testing.T) {
	url, target, extra := ParseCloneArgs([]string{"--recurse-submodules", "--bare", "-b", "main", "https://github.com/org/repo.git", "my-folder"})
	if url != "https://github.com/org/repo.git" || target != "my-folder" {
		t.Fatalf("unexpected ParseCloneArgs result: url=%q target=%q extra=%v", url, target, extra)
	}
	if len(extra) != 4 {
		t.Fatalf("expected 4 extra flag items, got %v", extra)
	}
}

func TestSystemHelperEmptyReset_DetectedAndCleaned(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	sysCfg := filepath.Join(tmpHome, ".gitconfig.system")
	_ = os.WriteFile(sysCfg, []byte("[credential]\n\thelper = manager\n"), 0644)

	readHelpers := func() []string {
		out, _ := exec.Command("git", "config", "--get-all", "credential.helper").Output()
		lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		return lines
	}

	// Without empty reset before !gitm credential, system helper preempts !gitm credential
	runGitTestCmd(t, "", "config", "--global", "credential.helper", "!gitm credential")
	if isCredentialHelperChainIsolated(readHelpers()) {
		t.Fatal("expected unisolated chain when system credential.helper precedes !gitm credential without empty reset")
	}

	// Fix resets chain with empty helper before !gitm credential
	_ = fixGitCredentialHelper()
	if !isCredentialHelperChainIsolated(readHelpers()) {
		t.Fatalf("expected isolated chain after empty helper reset + !gitm credential, helpers=%v", readHelpers())
	}

	// Uninstall cleanup must remove BOTH `!gitm credential` AND the empty reset `^$`
	_ = CleanupGitMultiverseArtifacts()
	out, _ := exec.Command("git", "config", "--global", "--get-all", "credential.helper").Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("expected empty global credential.helper after uninstall cleanup, got %q", string(out))
	}
}

func TestDiscoverSSHKeys_PopulatesFingerprintAndType(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	enc, err := NewEncryptionService("test-master-key")
	if err != nil {
		t.Fatalf("NewEncryptionService: %v", err)
	}
	_, pub, wantFP, err := enc.GenerateSSHKeyPair("ed25519", 0)
	if err != nil {
		t.Fatalf("GenerateSSHKeyPair: %v", err)
	}
	sshDir := filepath.Join(tmpHome, ".ssh")
	_ = os.MkdirAll(sshDir, 0700)
	_ = os.WriteFile(filepath.Join(sshDir, "id_ed25519_work.pub"), []byte(pub), 0644)

	keys, err := DiscoverSSHKeys()
	if err != nil || len(keys) != 1 {
		t.Fatalf("DiscoverSSHKeys failed: keys=%+v err=%v", keys, err)
	}
	if keys[0].KeyType != "ed25519" || keys[0].Fingerprint != wantFP {
		t.Fatalf("unexpected SSH key metadata: got type=%q fp=%q want fp=%q", keys[0].KeyType, keys[0].Fingerprint, wantFP)
	}
}

func TestRemoveAccount_PreservesImportedUserSSHKey(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	sshDir := filepath.Join(tmpHome, ".ssh")
	_ = os.MkdirAll(sshDir, 0700)
	privUserPath := filepath.Join(sshDir, "id_ed25519")
	_ = os.WriteFile(privUserPath, []byte("USER-ORIGINAL-KEY"), 0600)
	_ = os.WriteFile(privUserPath+".pub", []byte("ssh-ed25519 AAAA user@pc"), 0644)

	importedKey := models.SSHKey{
		ID:                  uuid.New(),
		UserID:              userID,
		Name:                "id_ed25519",
		PublicKey:           "ssh-ed25519 AAAA user@pc",
		EncryptedPrivateKey: "imported-public-only",
		Fingerprint:         "SHA256:test",
		KeyType:             "ed25519",
	}
	_ = db.Create(&importedKey).Error

	acc := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "imported",
		Email:    "user@pc",
		Username: "userpc",
		Provider: models.ProviderGitHub,
		SSHKeyID: &importedKey.ID,
		IsActive: true,
	}
	_ = db.Create(&acc).Error

	if err := RemoveAccountCompletely(db, ctx, acc.ID); err != nil {
		t.Fatalf("RemoveAccountCompletely: %v", err)
	}
	if _, err := os.Stat(privUserPath); err != nil {
		t.Fatalf("expected pre-existing user SSH key on disk to remain untouched: %v", err)
	}
}

func TestCommitFixes_UpstreamlessRemoteBranchMarkedPushed(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	bare := filepath.Join(tmpHome, "remote.git")
	work := filepath.Join(tmpHome, "work")
	runGitTestCmd(t, "", "init", "--bare", bare)
	runGitTestCmd(t, "", "init", work)
	runGitTestCmd(t, work, "remote", "add", "origin", bare)
	runGitTestCmd(t, work, "config", "--local", "user.name", "Wrong User")
	runGitTestCmd(t, work, "config", "--local", "user.email", "wrong@example.com")
	_ = os.WriteFile(filepath.Join(work, "a.txt"), []byte("1"), 0644)
	runGitTestCmd(t, work, "add", ".")
	runGitTestCmd(t, work, "commit", "-m", "pushed without -u")
	runGitTestCmd(t, work, "push", "origin", "HEAD:refs/heads/main")
	runGitTestCmd(t, work, "fetch", "origin")

	// Switch expected identity without setting upstream tracking branch (@{u})
	runGitTestCmd(t, work, "config", "--local", "user.name", "Real User")
	runGitTestCmd(t, work, "config", "--local", "user.email", "real@company.com")
	_ = os.WriteFile(filepath.Join(work, "b.txt"), []byte("2"), 0644)
	runGitTestCmd(t, work, "config", "--local", "user.email", "wrong@example.com")
	runGitTestCmd(t, work, "add", ".")
	runGitTestCmd(t, work, "commit", "-m", "unpushed local")
	runGitTestCmd(t, work, "config", "--local", "user.email", "real@company.com")

	mismatched, err := FindMismatchedCommits(work, 10)
	if err != nil {
		t.Fatalf("FindMismatchedCommits: %v", err)
	}
	if len(mismatched) != 2 {
		t.Fatalf("expected 2 mismatched commits, got %+v", mismatched)
	}
	var foundPushed, foundUnpushed bool
	for _, c := range mismatched {
		if c.Subject == "pushed without -u" && c.IsPushed {
			foundPushed = true
		}
		if c.Subject == "unpushed local" && !c.IsPushed {
			foundUnpushed = true
		}
	}
	if !foundPushed || !foundUnpushed {
		t.Fatalf("expected remote-ref pushed detection without @{u}: %+v", mismatched)
	}
}

func TestWorkingTree_StageDiffCommitPushUndoAndGitignore(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	bare := filepath.Join(tmpHome, "origin.git")
	work := filepath.Join(tmpHome, "proj")
	runGitTestCmd(t, "", "init", "--bare", bare)
	runGitTestCmd(t, "", "init", "-b", "main", work)
	runGitTestCmd(t, work, "remote", "add", "origin", bare)
	runGitTestCmd(t, work, "config", "--local", "user.name", "JahidGittu")
	runGitTestCmd(t, work, "config", "--local", "user.email", "jahid@example.com")
	_ = os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\nfunc main() {}\n"), 0644)
	runGitTestCmd(t, work, "add", ".")
	runGitTestCmd(t, work, "commit", "-m", "init commit")
	runGitTestCmd(t, work, "push", "-u", "origin", "main")

	if err := db.Create(&models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "JahidGittu",
		Email:    "jahid@example.com",
		Username: "JahidGittu",
		Provider: models.ProviderGitHub,
		IsActive: true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// Modify main.go and add sensitive .env.local
	_ = os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\nfunc main() { println(\"hi\") }\n"), 0644)
	_ = os.WriteFile(filepath.Join(work, ".env.local"), []byte("API_SECRET=123456\n"), 0644)

	wt, err := GetRepoWorkingTree(work)
	if err != nil {
		t.Fatalf("GetRepoWorkingTree: %v", err)
	}
	if wt.Clean || len(wt.Files) != 2 || wt.CurrentBranch != "main" {
		t.Fatalf("unexpected working tree status: %+v", wt)
	}
	var sawSensitive bool
	for _, f := range wt.Files {
		if f.Path == ".env.local" && f.Sensitive {
			sawSensitive = true
		}
	}
	if !sawSensitive {
		t.Fatalf("expected .env.local marked sensitive: %+v", wt.Files)
	}

	diffOut, err := GetRepoFileDiff(work, "main.go", false)
	if err != nil || !strings.Contains(diffOut, "+func main()") {
		t.Fatalf("expected unified diff for main.go, got %q err=%v", diffOut, err)
	}

	// Staging .env.local -> SafeCommitRepo must block with secret reason
	if err := StageRepoFiles(work, []string{".env.local", "main.go"}); err != nil {
		t.Fatalf("StageRepoFiles: %v", err)
	}
	blockedSec, err := SafeCommitRepo(db, ctx, userID, work, "should block", false, false)
	if err != nil || blockedSec.Success || blockedSec.BlockedBy != "secret" {
		t.Fatalf("expected secret block on .env.local commit, got %+v err=%v", blockedSec, err)
	}

	// AddFileToRepoGitignore keeps disk file intact and unstages .env.local
	if err := AddFileToRepoGitignore(work, ".env.local"); err != nil {
		t.Fatalf("AddFileToRepoGitignore: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(work, ".env.local")); statErr != nil {
		t.Fatalf("expected .env.local to remain on disk: %v", statErr)
	}

	// Placeholder identity must block commit cleanly
	runGitTestCmd(t, work, "config", "--local", "user.email", "your.email@example.com")
	blockedID, err := SafeCommitRepo(db, ctx, userID, work, "blocked id", true, false)
	if err != nil || blockedID.Success || blockedID.BlockedBy != "identity" {
		t.Fatalf("expected placeholder identity block, got %+v err=%v", blockedID, err)
	}

	// Valid identity commits cleanly (with stageAll=true staging main.go & .gitignore)
	runGitTestCmd(t, work, "config", "--local", "user.email", "jahid@example.com")
	okCommit, err := SafeCommitRepo(db, ctx, userID, work, "feat: add greeting", true, false)
	if err != nil || !okCommit.Success || okCommit.CommitHash == "" {
		t.Fatalf("SafeCommitRepo failed: %+v err=%v", okCommit, err)
	}

	// UndoLastCommitSoft snapshots refs/gitm-undo/ and resets HEAD~1 keeping edits staged
	undoMsg, err := UndoLastCommitSoft(work)
	if err != nil || undoMsg == "" {
		t.Fatalf("UndoLastCommitSoft failed: %v", err)
	}
	refsCmd := HiddenCmd("git", "-C", work, "for-each-ref", "refs/gitm-undo/")
	if refsOut, rErr := refsCmd.Output(); rErr != nil || strings.TrimSpace(string(refsOut)) == "" {
		t.Fatalf("expected safety ref under refs/gitm-undo/, got %q err=%v", string(refsOut), rErr)
	}

	// Commit again and push safely to bare origin
	if ok2, err := SafeCommitRepo(db, ctx, userID, work, "feat: recommit", false, false); err != nil || !ok2.Success {
		t.Fatalf("recommit failed: %+v err=%v", ok2, err)
	}
	pushRes, err := SafePushRepo(db, ctx, userID, work, false)
	if err != nil || !pushRes.Success {
		t.Fatalf("SafePushRepo failed: %+v err=%v", pushRes, err)
	}

	// Branch switching & creation
	if err := SwitchOrCreateBranch(work, "feat/cockpit", true); err != nil {
		t.Fatalf("SwitchOrCreateBranch: %v", err)
	}
	branches, err := ListRepoBranches(work)
	if err != nil || len(branches) < 2 {
		t.Fatalf("ListRepoBranches unexpected: %+v err=%v", branches, err)
	}
	var currentFeat bool
	for _, b := range branches {
		if b.Name == "feat/cockpit" && b.Current {
			currentFeat = true
		}
	}
	if !currentFeat {
		t.Fatalf("expected feat/cockpit active, got %+v", branches)
	}
}

func TestResolveAccountAuthReadiness_SSHConfigAndKeys(t *testing.T) {
	_, userID, tmpHome := setupTestEnvAndDB(t)
	sshDir := filepath.Join(tmpHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(sshDir, "id_ed25519_work"), []byte("PRIVATE"), 0600)
	_ = os.WriteFile(filepath.Join(sshDir, "id_ed25519_work.pub"), []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKey work@company.com\n"), 0644)
	_ = os.WriteFile(filepath.Join(sshDir, "config"), []byte("Host github.com-work\n  HostName github.com\n  User git\n  IdentityFile ~/.ssh/id_ed25519_work\n  IdentitiesOnly yes\n"), 0600)

	acc := models.Account{
		ID:       uuid.New(),
		UserID:   userID,
		Name:     "work",
		Username: "work-user",
		Email:    "work@company.com",
		Provider: models.ProviderGitHub,
	}
	readiness := ResolveAccountAuthReadiness([]models.Account{acc}, nil, map[uuid.UUID]bool{})
	got := readiness[acc.ID]
	if !got.SSHReady || got.SSHKeyName != "id_ed25519_work" || !strings.Contains(got.AuthSummary, "SSH Ready") {
		t.Fatalf("expected SSHReady for matched ssh config/key, got %+v", got)
	}
}

func TestParseConfigWaterfall_MultiInsteadOfNotOverridden(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	cfgPath := filepath.Join(tmpHome, ".gitconfig")
	content := `[user]
	name = Dev
	email = dev@example.com
[url "git@github.com-work:WorkOrg/"]
	insteadOf = https://github.com/WorkOrg/
[url "git@github.com-pers:PersOrg/"]
	insteadOf = https://github.com/PersOrg/
`
	if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(tmpHome, "repo")
	runGitTestCmd(t, "", "init", repoDir)

	insp, err := InspectRepoConfig(db, context.Background(), userID, repoDir)
	if err != nil {
		t.Fatalf("InspectRepoConfig: %v", err)
	}
	for _, entry := range insp.Waterfall {
		if strings.Contains(strings.ToLower(entry.Key), ".insteadof") && entry.OverriddenBy != "" {
			t.Fatalf("multi-valued insteadOf key incorrectly marked overridden: %+v", entry)
		}
	}
}

func TestDetectWrongFolderInit_StandaloneScriptsNoFalsePositive(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	standaloneScripts := filepath.Join(tmpHome, "ArchiveFolder", "scripts")
	if err := os.MkdirAll(standaloneScripts, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(standaloneScripts, "deploy.sh"), []byte("echo ok\n"), 0755)
	runGitTestCmd(t, "", "init", standaloneScripts)

	wf := detectWrongFolderInit(standaloneScripts)
	if wf.Detected {
		t.Fatalf("expected no wrong-folder warning for standalone scripts/ with empty parent project markers, got %+v", wf)
	}
}

func TestNonTTY_AIFirewall_BlocksEnvUnlessCI(t *testing.T) {
	db, _, tmpHome := setupTestEnvAndDB(t)
	repoDir := filepath.Join(tmpHome, "ai-repo")
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "--local", "user.name", "Agent User")
	runGitTestCmd(t, repoDir, "config", "--local", "user.email", "agent@company.com")
	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("SECRET_KEY=topsecret\n"), 0644)
	runGitTestCmd(t, repoDir, "add", ".env")

	// Simulate headless AI agent: non-TTY prompt disabled, NOT running inside CI
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("CI", "")
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITM_CI", "")

	gi := NewGitInterceptor(db, config.NewConfig())
	err := gi.InterceptCommand([]string{"-C", repoDir, "commit", "-m", "oops leak"})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked commit") {
		t.Fatalf("expected headless AI-agent commit with staged .env to be blocked, got err=%v", err)
	}

	// Verify explicit CI mode bypasses interactive stall properly
	t.Setenv("GITM_CI", "1")
	if !IsCIEnv() {
		t.Fatal("expected IsCIEnv() == true when GITM_CI=1")
	}
}

func TestCleanup_RestoresDefaultHelperWhenSystemEmpty(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return
	}
	_, _, tmpHome := setupTestEnvAndDB(t)
	t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(tmpHome, "no-such-system-config"))
	runGitTestCmd(t, "", "config", "--global", "credential.helper", "")
	runGitTestCmd(t, "", "config", "--global", "--add", "credential.helper", "!gitm credential")

	_ = CleanupGitMultiverseArtifacts()
	out, err := exec.Command("git", "config", "--global", "--get-all", "credential.helper").Output()
	if err != nil {
		t.Fatalf("git config get-all after cleanup: %v", err)
	}
	got := strings.TrimSpace(string(out))
	if strings.Contains(got, "gitm") {
		t.Fatalf("expected gitm helper removed, got %q", got)
	}
	if runtime.GOOS == "windows" && hasWindowsCredentialManager() && !strings.Contains(got, "manager") {
		t.Fatalf("expected fallback manager restored when system config has no helper, got %q", got)
	}
}

func TestDetectWrongFolderInit_IntentionalImagesRepoNoFalsePositive(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)

	// Case 1: Parent has index.html, images/ has dedicated asset remote URL (site-images.git)
	parent1 := filepath.Join(tmpHome, "Site1")
	img1 := filepath.Join(parent1, "images")
	_ = os.MkdirAll(img1, 0755)
	_ = os.WriteFile(filepath.Join(parent1, "index.html"), []byte("<h1>Site1</h1>"), 0644)
	runGitTestCmd(t, "", "init", img1)
	runGitTestCmd(t, img1, "remote", "add", "origin", "https://github.com/JahidGittu/site-images.git")
	if wf := detectWrongFolderInit(img1); wf.Detected {
		t.Fatalf("expected no false wrong-folder alert for dedicated site-images remote, got %+v", wf)
	}

	// Case 2: Parent has index.html, images/ has already been pushed to bare origin
	parent2 := filepath.Join(tmpHome, "Site2")
	img2 := filepath.Join(parent2, "images")
	bare := filepath.Join(tmpHome, "cdn.git")
	_ = os.MkdirAll(img2, 0755)
	_ = os.WriteFile(filepath.Join(parent2, "index.html"), []byte("<h1>Site2</h1>"), 0644)
	runGitTestCmd(t, "", "init", "--bare", bare)
	runGitTestCmd(t, "", "init", "-b", "main", img2)
	runGitTestCmd(t, img2, "config", "--local", "user.name", "Designer")
	runGitTestCmd(t, img2, "config", "--local", "user.email", "designer@company.com")
	_ = os.WriteFile(filepath.Join(img2, "hero.png"), []byte("png"), 0644)
	runGitTestCmd(t, img2, "add", ".")
	runGitTestCmd(t, img2, "commit", "-m", "chore: upload cdn assets")
	runGitTestCmd(t, img2, "remote", "add", "origin", bare)
	runGitTestCmd(t, img2, "push", "-u", "origin", "main")
	if wf := detectWrongFolderInit(img2); wf.Detected {
		t.Fatalf("expected no wrong-folder alert for already-pushed images repo, got %+v", wf)
	}

	// Case 3: Subfolder has its own README.md (intentional standalone asset repo)
	parent3 := filepath.Join(tmpHome, "Site3")
	assets3 := filepath.Join(parent3, "assets")
	_ = os.MkdirAll(assets3, 0755)
	_ = os.WriteFile(filepath.Join(parent3, "package.json"), []byte(`{"name":"site3"}`), 0644)
	_ = os.WriteFile(filepath.Join(assets3, "README.md"), []byte("# Brand Assets\n"), 0644)
	runGitTestCmd(t, "", "init", assets3)
	if wf := detectWrongFolderInit(assets3); wf.Detected {
		t.Fatalf("expected no wrong-folder alert when assets/ contains own README.md, got %+v", wf)
	}
}

func TestNoFalse403_SameGitHubUsernameMultiProfile(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	runGitTestCmd(t, "", "config", "--global", "user.name", "Jahid Hossen")
	runGitTestCmd(t, "", "config", "--global", "user.email", "jahid@real.dev")
	runGitTestCmd(t, "", "config", "--global", "credential.helper", "manager")

	// Two profiles sharing identical GitHub login username "JahidGittu" (personal + org)
	_ = db.Create(&models.Account{
		ID: uuid.New(), UserID: userID, Name: "JahidGittu", Username: "JahidGittu",
		Email: "jahid@real.dev", Provider: models.ProviderGitHub, IsDefault: true, IsActive: true,
	}).Error
	_ = db.Create(&models.Account{
		ID: uuid.New(), UserID: userID, Name: "github-PTTABD", Username: "JahidGittu",
		Email: "jahid@real.dev", Provider: models.ProviderGitHub, IsActive: true,
	}).Error

	root := filepath.Join(tmpHome, "Workspace")
	repoDir := filepath.Join(root, "my-project")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "remote", "add", "origin", "https://github.com/JahidGittu/my-project.git")

	scanRes, err := ScanRepositories(db, ctx, root)
	if err != nil || len(scanRes) != 1 {
		t.Fatalf("ScanRepositories failed: %+v err=%v", scanRes, err)
	}
	if scanRes[0].HasIssue || scanRes[0].Status != "ok" {
		t.Fatalf("expected clean Status='ok' for same-username multi-profile HTTPS repo, got %+v", scanRes[0])
	}

	insp, err := InspectRepoConfig(db, ctx, userID, repoDir)
	if err != nil {
		t.Fatalf("InspectRepoConfig: %v", err)
	}
	for _, iss := range insp.Issues {
		if iss.ID == "multi-account-https-risk" || iss.ID == "os-cached-credential" {
			t.Fatalf("expected no false shared-login issue when all host logins match: %+v", insp.Issues)
		}
	}
}

func TestPlaceholderEmail_RealExampleDomainAllowed(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	runGitTestCmd(t, "", "config", "--global", "user.name", "Alice Dev")
	runGitTestCmd(t, "", "config", "--global", "user.email", "alice@example.com")

	_ = db.Create(&models.Account{
		ID: uuid.New(), UserID: userID, Name: "Alice", Username: "alice",
		Email: "alice@example.com", Provider: models.ProviderGitHub, IsDefault: true, IsActive: true,
	}).Error

	root := filepath.Join(tmpHome, "Projects")
	repoDir := filepath.Join(root, "alice-app")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)

	scanRes, err := ScanRepositories(db, ctx, root)
	if err != nil || len(scanRes) != 1 || scanRes[0].HasIssue {
		t.Fatalf("expected alice@example.com matching saved account to stay green, got %+v err=%v", scanRes, err)
	}
}


func TestStrictDotGitContainment_P0Hardening(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	// 1. ResolveDefaultWorkspaceRoots must NOT fall back to scanning raw $HOME
	if roots := ResolveDefaultWorkspaceRoots(); len(roots) != 0 {
		t.Fatalf("expected empty ResolveDefaultWorkspaceRoots on empty home without $HOME fallback, got %+v", roots)
	}
	// Put a real repo directly under tmpHome AND verify ScanRepositories(db, ctx, "") skips tmpHome wild-walk
	rogueHomeRepo := filepath.Join(tmpHome, "stray-home-repo")
	runGitTestCmd(t, "", "init", rogueHomeRepo)
	emptyScan, err := ScanRepositories(db, ctx, "")
	if err != nil || len(emptyScan) != 0 {
		t.Fatalf("expected no $HOME fallback scan when no workspace dirs exist, got %+v err=%v", emptyScan, err)
	}

	// 2. Inside valid workspace root, admit ONLY intact .git repos (block plain dirs, fake stubs, dangling pointers, bare archives, and hidden/cache dirs)
	wsRoot := filepath.Join(tmpHome, "Projects")
	validRepo := filepath.Join(wsRoot, "good-app")
	runGitTestCmd(t, "", "init", validRepo)

	// Non-git plain folder + subdirectory inside valid repo
	plainDir := filepath.Join(wsRoot, "notes-no-git")
	_ = os.MkdirAll(plainDir, 0755)
	_ = os.WriteFile(filepath.Join(plainDir, "todo.txt"), []byte("hi"), 0644)
	validSubdir := filepath.Join(validRepo, "src", "pages")
	_ = os.MkdirAll(validSubdir, 0755)

	// Fake empty .git stub
	fakeStub := filepath.Join(wsRoot, "broken-stub")
	_ = os.MkdirAll(filepath.Join(fakeStub, ".git"), 0755)

	// Dangling .git pointer file
	dangling := filepath.Join(wsRoot, "dangling-wt")
	_ = os.MkdirAll(dangling, 0755)
	_ = os.WriteFile(filepath.Join(dangling, ".git"), []byte("gitdir: ./missing-target\n"), 0644)

	// Bare archive mirror
	bareMirror := filepath.Join(wsRoot, "archive-mirror.git")
	runGitTestCmd(t, wsRoot, "init", "--bare", bareMirror)

	// Clones hidden inside .vscode / .antigravity / Downloads / node_modules
	for _, hiddenSub := range []string{".vscode", ".antigravity", "Downloads", "node_modules"} {
		clutterRepo := filepath.Join(wsRoot, hiddenSub, "clutter-clone")
		runGitTestCmd(t, "", "init", clutterRepo)
	}

	// Wrong-folder subfolder .git with NO local/global email (must NOT mask behind "Missing Email")
	_ = HiddenCmd("git", "config", "--global", "--unset-all", "user.email").Run()
	parentSite := filepath.Join(wsRoot, "landing-site")
	_ = os.MkdirAll(parentSite, 0755)
	_ = os.WriteFile(filepath.Join(parentSite, "index.html"), []byte("<h1>Site</h1>"), 0644)
	imgSubRepo := filepath.Join(parentSite, "images")
	runGitTestCmd(t, "", "init", imgSubRepo)

	results, err := ScanRepositories(db, ctx, wsRoot)
	if err != nil {
		t.Fatalf("ScanRepositories failed: %v", err)
	}
	found := map[string]RepoScanResult{}
	for _, r := range results {
		found[filepath.Base(r.Path)] = r
	}
	if len(found) != 2 {
		t.Fatalf("expected strictly [good-app, images], got %d results: %+v", len(found), results)
	}
	if _, ok := found["good-app"]; !ok {
		t.Fatalf("expected good-app in results, got %+v", found)
	}
	if imgRes, ok := found["images"]; !ok || imgRes.Status != "wrong-folder" || imgRes.IssueTag != "Subfolder .git" {
		t.Fatalf("expected subfolder images/ to surface wrong-folder instead of masking as no-identity, got %+v", imgRes)
	}

	// IsGitRepositoryDir and InspectRepoConfig must reject plain folders, fake stubs, bare mirrors, and non-.git subdirs
	if IsGitRepositoryDir(plainDir) || IsGitRepositoryDir(validSubdir) || IsGitRepositoryDir(fakeStub) || IsGitRepositoryDir(dangling) || IsGitRepositoryDir(bareMirror) {
		t.Fatalf("IsGitRepositoryDir unexpectedly accepted invalid directory")
	}
	for _, bad := range []string{plainDir, fakeStub, dangling, bareMirror} {
		insp, iErr := InspectRepoConfig(db, ctx, userID, bad)
		if iErr != nil || insp.IsGitRepo {
			t.Fatalf("expected IsGitRepo=false for %s, got %+v err=%v", bad, insp, iErr)
		}
	}
}

func TestParseCloneArgs_DepthFilterSparseAndRevision(t *testing.T) {
	url, target, extra := ParseCloneArgs([]string{
		"--depth", "5",
		"--filter=blob:none",
		"--sparse",
		"--revision", "main",
		"-b", "feat/clean",
		"https://github.com/org/repo.git",
		"dest-dir",
	})
	if url != "https://github.com/org/repo.git" || target != "dest-dir" {
		t.Fatalf("unexpected url=%q target=%q extra=%v", url, target, extra)
	}
	clean, err := sanitizeCloneFlags(extra)
	if err != nil {
		t.Fatalf("sanitizeCloneFlags rejected valid flags %v: %v", extra, err)
	}
	if len(clean) != 8 {
		t.Fatalf("expected 8 sanitized clone flag tokens, got %v", clean)
	}
}

func TestGitInterceptor_LeadingDashCCloneSetsIdentityInTargetDir(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	if err := db.Create(&models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "solo",
		DisplayName: "Solo Dev",
		Username:    "solo-dev",
		Email:       "solo@example.dev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsActive:    true,
		IsDefault:   true,
	}).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}

	srcRepo := filepath.Join(tmpHome, "src-repo")
	initSimpleGitRepoForSecurityTest(t, srcRepo)

	parentDir := filepath.Join(tmpHome, "work-root")
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		t.Fatalf("mkdir parentDir: %v", err)
	}

	gi := NewGitInterceptor(db, config.NewConfig())
	if err := gi.InterceptCommand([]string{"-C", parentDir, "clone", "--depth", "1", "--sparse", srcRepo, "cloned-app"}); err != nil {
		t.Fatalf("InterceptCommand -C clone failed: %v", err)
	}

	expectedRepo := filepath.Join(parentDir, "cloned-app")
	if _, err := os.Stat(filepath.Join(expectedRepo, ".git")); err != nil {
		t.Fatalf("expected .git inside %s: %v", expectedRepo, err)
	}
	emailOut, _ := HiddenCmd(resolveRealGitBinary(), "-C", expectedRepo, "config", "--local", "user.email").Output()
	if strings.TrimSpace(string(emailOut)) != "solo@example.dev" {
		t.Fatalf("expected local user.email solo@example.dev, got %q", strings.TrimSpace(string(emailOut)))
	}
}

func TestShellGitWrapperConflict_DetectedAndCleanedSafely(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	psDir := filepath.Join(tmpHome, "Documents", "WindowsPowerShell")
	if err := os.MkdirAll(psDir, 0755); err != nil {
		t.Fatalf("mkdir psDir: %v", err)
	}
	psPath := filepath.Join(psDir, "Microsoft.PowerShell_profile.ps1")
	profileBody := "$env:EDITOR = 'code'\nfunction git {\n    if ($args[0] -eq \"clone\") {\n        git.exe smart-clone @($args | Select-Object -Skip 1)\n    }\n    else {\n        git.exe @args\n    }\n}\nSet-Alias -Name ll -Value Get-ChildItem\n"
	if err := os.WriteFile(psPath, []byte(profileBody), 0600); err != nil {
		t.Fatalf("write ps profile: %v", err)
	}
	runGitTestCmd(t, "", "config", "--global", "alias.smart-clone", "!f() { git clone \"$1\" \"$2\"; }; f")

	diag := checkShellGitWrapperConflict()
	if diag.Status != "warn" || !diag.CanAutoFix {
		t.Fatalf("expected warn + CanAutoFix=true for legacy smart-clone wrapper, got %+v", diag)
	}

	if err := fixShellGitWrapperConflict(); err != nil {
		t.Fatalf("fixShellGitWrapperConflict failed: %v", err)
	}

	afterData, err := os.ReadFile(psPath)
	if err != nil {
		t.Fatalf("read cleaned ps profile: %v", err)
	}
	afterStr := string(afterData)
	if strings.Contains(afterStr, "smart-clone") {
		t.Fatalf("expected smart-clone wrapper removed from %s, still found:\n%s", psPath, afterStr)
	}
	if !strings.Contains(afterStr, "$env:EDITOR = 'code'") || !strings.Contains(afterStr, "Set-Alias -Name ll -Value Get-ChildItem") {
		t.Fatalf("expected unrelated user profile settings preserved, got:\n%s", afterStr)
	}

	diagAfter := checkShellGitWrapperConflict()
	if diagAfter.Status != "pass" {
		t.Fatalf("expected pass after fixShellGitWrapperConflict, got %+v", diagAfter)
	}
}
