package cmd

import (
	"bytes"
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

func TestZeroCommand_GitCommitAutoShadowsDotEnvEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")
	_ = os.MkdirAll(cfgDir, 0755)
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Global Dev\n\temail = global@example.com\n"), 0644)

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", cfgDir)
	t.Setenv("GITM_NONINTERACTIVE", "1")
	t.Setenv("GITM_SYNC_FOREGROUND", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	// Seed a real account in the isolated DB
	db, err := initDB()
	if err != nil {
		t.Fatalf("initDB failed: %v", err)
	}
	sqlDB, _ := db.DB()
	if sqlDB != nil {
		defer func() { _ = sqlDB.Close() }()
	}
	ctx := context.Background()
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		t.Fatalf("FindOrCreateGuest: %v", err)
	}
	acc := &models.Account{
		UserID:      user.ID,
		Name:        "work",
		DisplayName: "Alex Work",
		Username:    "alex-work",
		Email:       "alex@acme-corp.dev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsDefault:   true,
	}
	if err := repository.NewAccountRepository(db).Create(ctx, acc); err != nil {
		t.Fatalf("create account: %v", err)
	}

	// Copy shared compiled gitm binary from TestMain so pre-commit hook executes real `gitm env auto-shadow --stage` quickly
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
		t.Fatalf("read shared gitm binary failed: %v", rErr)
	}
	if wErr := os.WriteFile(gitmBin, rawBin, 0755); wErr != nil {
		t.Fatalf("write temp gitm binary failed: %v", wErr)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	repoDir := filepath.Join(tmp, "fintech-api")
	_ = os.MkdirAll(repoDir, 0755)

	// 1. Run real `gitm init --yes --account work`
	initCmdExec := exec.Command(gitmBin, "init", repoDir, "--account", "work", "--yes")
	if out, iErr := initCmdExec.CombinedOutput(); iErr != nil {
		t.Fatalf("gitm init failed: %v\n%s", iErr, string(out))
	}

	// 2. Developer creates .env + code file and runs normal `git add .` + normal `git commit`
	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("STRIPE_KEY=sk_live_hook_zero_cmd\n"), 0600)
	_ = os.WriteFile(filepath.Join(repoDir, "server.ts"), []byte("export const port = 8080;\n"), 0644)

	runGitCmd := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		out, gErr := c.CombinedOutput()
		if gErr != nil {
			t.Fatalf("git %v failed: %v\n%s", args, gErr, string(out))
		}
		return string(out)
	}

	runGitCmd("add", ".")
	commitOut := runGitCmd("commit", "-m", "feat: stripe setup")
	if !strings.Contains(commitOut, "Auto-encrypted .env.gitm") {
		t.Fatalf("expected commit hook output to mention Auto-encrypted .env.gitm, got:\n%s", commitOut)
	}

	// Verify HEAD contains .env.gitm + .gitignore + server.ts, and ZERO plaintext .env
	tree := runGitCmd("ls-tree", "-r", "--name-only", "HEAD")
	if strings.Contains("\n"+tree+"\n", "\n.env\n") {
		t.Fatalf("SECURITY VIOLATION: plaintext .env was committed:\n%s", tree)
	}
	if !strings.Contains(tree, ".env.gitm") || !strings.Contains(tree, ".gitignore") {
		t.Fatalf("expected .env.gitm and .gitignore committed, got:\n%s", tree)
	}

	// Verify committed .env.gitm blob is MAC-verified encrypted & has no plaintext
	blob := runGitCmd("show", "HEAD:.env.gitm")
	if !services.HasEncryptedVaultStructure([]byte(blob)) || strings.Contains(blob, "sk_live_hook_zero_cmd") {
		t.Fatalf("invalid or leaking HEAD:.env.gitm:\n%s", blob)
	}

	// Verify disk .env is still present untouched for local dev
	diskEnv, err := os.ReadFile(filepath.Join(repoDir, ".env"))
	if err != nil || !strings.Contains(string(diskEnv), "sk_live_hook_zero_cmd") {
		t.Fatalf("expected plaintext .env preserved on disk, got err=%v content=%q", err, string(diskEnv))
	}

	// Verify commit author email matched bound `work` account
	authorEmail := strings.TrimSpace(runGitCmd("log", "-1", "--format=%ae"))
	if authorEmail != "alex@acme-corp.dev" {
		t.Fatalf("expected commit author alex@acme-corp.dev, got %q", authorEmail)
	}

	// 3. Second commit with UNCHANGED .env must NOT churn .env.gitm
	vaultBefore, _ := os.ReadFile(filepath.Join(repoDir, ".env.gitm"))
	_ = os.WriteFile(filepath.Join(repoDir, "server.ts"), []byte("export const port = 9090;\n"), 0644)
	runGitCmd("add", "server.ts")
	commitOut2 := runGitCmd("commit", "-m", "chore: update port")
	if strings.Contains(commitOut2, "Auto-encrypted") {
		t.Fatalf("expected unchanged .env not to re-encrypt or churn, got:\n%s", commitOut2)
	}
	vaultAfter, _ := os.ReadFile(filepath.Join(repoDir, ".env.gitm"))
	if !bytes.Equal(vaultBefore, vaultAfter) {
		t.Fatalf("expected byte-identical .env.gitm on second commit")
	}
}
