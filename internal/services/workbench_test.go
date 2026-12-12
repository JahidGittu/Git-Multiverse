package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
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

	// 2. Third-party cloned repo with HTTPS & active JahidGittu -> owned by JahidGittu, no fake ExpectedAccount, flagged 403 Risk
	repoThird := filepath.Join(root, "hero-resources")
	_ = os.MkdirAll(repoThird, 0755)
	runGitTestCmd(t, "", "init", repoThird)
	runGitTestCmd(t, repoThird, "remote", "add", "origin", "https://github.com/ProgrammingHero1/hero-resources.git")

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

	gotThird, ok := byBase["hero-resources"]
	if !ok {
		t.Fatalf("missing hero-resources in scan results: %+v", results)
	}
	if gotThird.OwnerAccount != "JahidGittu" || gotThird.ExpectedAccount != "" || gotThird.Status != "https-403-risk" || gotThird.IssueTag != "Shared Login" {
		t.Fatalf("unexpected 3rd-party repo scan result: %+v", gotThird)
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
