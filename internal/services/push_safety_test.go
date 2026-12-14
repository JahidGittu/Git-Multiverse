package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runTestGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestInspectRepoPreCommitSafety_DetectsEnvAndSecretPattern(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	repoDir := filepath.Join(tmpHome, "safety-repo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	runTestGitCmd(t, repoDir, "init")
	runTestGitCmd(t, repoDir, "config", "user.name", "Test User")
	runTestGitCmd(t, repoDir, "config", "user.email", "test@example.com")

	if err := os.WriteFile(filepath.Join(repoDir, ".env"), []byte("API_KEY=local-only\n"), 0644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".env.example"), []byte("API_KEY=placeholder\n"), 0644); err != nil {
		t.Fatalf("write .env.example: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "app.js"), []byte("const tok = 'ghp_ExampleFakeToken1234567890abcd';\n"), 0644); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	runTestGitCmd(t, repoDir, "add", ".env", ".env.example", "app.js")

	rep, err := InspectRepoPreCommitSafety(repoDir)
	if err != nil {
		t.Fatalf("InspectRepoPreCommitSafety failed: %v", err)
	}
	if len(rep.EnvFiles) != 1 || rep.EnvFiles[0] != ".env" {
		t.Fatalf("expected only .env flagged (not .env.example), got %v", rep.EnvFiles)
	}
	if len(rep.SecretFindings) == 0 {
		t.Fatalf("expected GitHub PAT pattern detected in app.js")
	}
	if strings.Contains(rep.SecretFindings[0].Snippet, "ExampleFakeToken1234567890abcd") {
		t.Fatalf("secret snippet must be redacted, got raw leak: %s", rep.SecretFindings[0].Snippet)
	}
}

func TestCheckAndClearStaleIndexLock(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	repoDir := filepath.Join(tmpHome, "lock-repo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	runTestGitCmd(t, repoDir, "init")

	lockPath := filepath.Join(repoDir, ".git", "index.lock")
	if err := os.WriteFile(lockPath, []byte("locked"), 0644); err != nil {
		t.Fatalf("write index.lock: %v", err)
	}
	staleTime := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(lockPath, staleTime, staleTime); err != nil {
		t.Fatalf("chtimes index.lock: %v", err)
	}

	locked, _, gotPath, age := CheckRepoIndexLock(repoDir)
	if !locked || age < time.Minute || gotPath == "" {
		t.Fatalf("expected locked index.lock with age >= 1m, got locked=%v path=%q age=%v", locked, gotPath, age)
	}

	origCheck := isGitProcessRunningFn
	t.Cleanup(func() { isGitProcessRunningFn = origCheck })

	// 1. Refuse clearing while a git process is active.
	isGitProcessRunningFn = func() bool { return true }
	if _, err := ClearStaleIndexLock(repoDir); err == nil {
		t.Fatalf("expected ClearStaleIndexLock to refuse while a git process is running")
	}
	if _, statErr := os.Stat(lockPath); statErr != nil {
		t.Fatalf("index.lock must remain when git process is active: %v", statErr)
	}

	// 2. Clear cleanly once no git process is running.
	isGitProcessRunningFn = func() bool { return false }
	if _, err := ClearStaleIndexLock(repoDir); err != nil {
		t.Fatalf("ClearStaleIndexLock failed: %v", err)
	}
	if _, statErr := os.Stat(lockPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected index.lock removed after ClearStaleIndexLock")
	}
}

func TestScrubUnpushedFile_RemovesCommitKeepsDiskFileAndIgnores(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	bareDir := filepath.Join(tmpHome, "remote.git")
	repoDir := filepath.Join(tmpHome, "work-repo")
	if err := os.MkdirAll(bareDir, 0755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	runTestGitCmd(t, bareDir, "init", "--bare")
	runTestGitCmd(t, repoDir, "init", "-b", "main")
	runTestGitCmd(t, repoDir, "config", "user.name", "Test User")
	runTestGitCmd(t, repoDir, "config", "user.email", "test@example.com")
	runTestGitCmd(t, repoDir, "remote", "add", "origin", "file://"+filepath.ToSlash(bareDir))

	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Demo\n"), 0644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runTestGitCmd(t, repoDir, "add", "README.md")
	runTestGitCmd(t, repoDir, "commit", "-m", "initial commit")
	runTestGitCmd(t, repoDir, "push", "-u", "origin", "main")

	envContent := "SECRET_DB_PASS=keep-me-on-disk\n"
	if err := os.WriteFile(filepath.Join(repoDir, ".env"), []byte(envContent), 0644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	runTestGitCmd(t, repoDir, "add", ".env")
	runTestGitCmd(t, repoDir, "commit", "-m", "accidental env commit")

	cleaned, err := ScrubUnpushedFile(repoDir, ".env")
	if err != nil {
		t.Fatalf("ScrubUnpushedFile failed: %v", err)
	}
	if cleaned != ".env" {
		t.Fatalf("expected cleaned=.env, got %q", cleaned)
	}

	diskBytes, err := os.ReadFile(filepath.Join(repoDir, ".env"))
	if err != nil || string(diskBytes) != envContent {
		t.Fatalf("expected .env preserved intact on disk, got %q err=%v", string(diskBytes), err)
	}
	giBytes, err := os.ReadFile(filepath.Join(repoDir, ".gitignore"))
	if err != nil || !strings.Contains(string(giBytes), ".env") {
		t.Fatalf("expected .env added to .gitignore, got %q err=%v", string(giBytes), err)
	}
	treeFiles := runTestGitCmd(t, repoDir, "ls-tree", "-r", "--name-only", "HEAD")
	if strings.Contains(treeFiles, ".env") {
		t.Fatalf("expected .env scrubbed from HEAD tree, still saw:\n%s", treeFiles)
	}
	if !strings.Contains(treeFiles, "README.md") {
		t.Fatalf("expected README.md preserved in HEAD tree, got:\n%s", treeFiles)
	}
}

func TestDiagnoseExtendedGitErrors(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	repoDir := filepath.Join(tmpHome, "diag-repo")
	_ = os.MkdirAll(repoDir, 0755)
	runTestGitCmd(t, repoDir, "init")

	cases := []struct {
		name     string
		errText  string
		wantID   string
		wantFile string
	}{
		{
			name:     "GH013 Push Protection",
			errText:  `remote: error: GH013: Repository rule violations found for refs/heads/main. path: "config/.env"`,
			wantID:   "error-gh013-secret",
			wantFile: "config/.env",
		},
		{
			name:     "GH001 Large File",
			errText:  `remote: error: File assets/video.mp4 is 142.10 MB; this exceeds GitHub's file size limit of 100.00 MB (GH001)`,
			wantID:   "error-gh001-large-file",
			wantFile: "assets/video.mp4",
		},
		{
			name:    "Index Lock",
			errText: `fatal: Unable to create 'C:/proj/.git/index.lock': File exists. Another git process seems to be running`,
			wantID:  "error-index-lock",
		},
		{
			name:    "SAML Enforcement",
			errText: `remote: The 'MyOrg' organization has enabled or enforced SAML SSO. protected by organization SAML enforcement. https://github.com/orgs/MyOrg/sso?authorization_request=abc`,
			wantID:  "error-saml-sso",
		},
		{
			name:    "Workflow Scope",
			errText: `refusing to allow an OAuth App to create or update workflow .github/workflows/ci.yml without ` + "`workflow`" + ` scope`,
			wantID:  "error-workflow-scope",
		},
		{
			name:    "CRLF and LongPaths",
			errText: `error: invalid path 'deep/long/path' Filename too long`,
			wantID:  "error-longpaths-crlf",
		},
		{
			name:    "Detached HEAD",
			errText: `HEAD detached at abc1234`,
			wantID:  "error-detached-head",
		},
		{
			name:    "SSH Port 22 Blocked",
			errText: `ssh: connect to host github.com port 22: Connection timed out`,
			wantID:  "error-ssh-port22",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			insp, err := AnalyzeAndDiagnoseError(db, context.Background(), userID, repoDir, tc.errText)
			if err != nil {
				t.Fatalf("AnalyzeAndDiagnoseError failed: %v", err)
			}
			found := false
			for _, iss := range insp.Issues {
				if iss.ID == tc.wantID {
					found = true
					if tc.wantFile != "" && iss.Params["file"] != tc.wantFile {
						t.Fatalf("expected file param %q, got %+v", tc.wantFile, iss.Params)
					}
					break
				}
			}
			if !found {
				t.Fatalf("expected diagnosis ID %q in %+v", tc.wantID, insp.Issues)
			}
		})
	}
}

func TestParseInitTargetDir_HandlesBranchFlagsAndCFlag(t *testing.T) {
	_, _, tmpHome := setupTestEnvAndDB(t)
	origWD, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	workRoot := filepath.Join(tmpHome, "workspace")
	if err := os.MkdirAll(workRoot, 0755); err != nil {
		t.Fatalf("mkdir workRoot: %v", err)
	}
	if err := os.Chdir(workRoot); err != nil {
		t.Fatalf("chdir workRoot: %v", err)
	}

	if !NeedsDBForCommand([]string{"commit", "-m", "hi"}) || !NeedsDBForCommand([]string{"push", "origin", "main"}) {
		t.Fatalf("expected NeedsDBForCommand=true for commit and push")
	}

	// Regression: `git init -b main` must resolve to CWD (workRoot), NEVER `<CWD>/main`
	got1 := resolveRealPathWithAncestor(parseInitTargetDir([]string{"init", "-b", "main"}, []string{"-b", "main"}))
	want1 := resolveRealPathWithAncestor(workRoot)
	if filepath.Clean(got1) != filepath.Clean(want1) {
		t.Fatalf("git init -b main resolved to %q, expected %q", got1, want1)
	}

	got2 := resolveRealPathWithAncestor(parseInitTargetDir([]string{"init", "--initial-branch=main", "my-app"}, []string{"--initial-branch=main", "my-app"}))
	want2 := resolveRealPathWithAncestor(filepath.Join(workRoot, "my-app"))
	if filepath.Clean(got2) != filepath.Clean(want2) {
		t.Fatalf("git init --initial-branch=main my-app resolved to %q, expected %q", got2, want2)
	}

	customDir := filepath.Join(tmpHome, "custom-c-dir")
	_ = os.MkdirAll(customDir, 0755)
	got3 := resolveRealPathWithAncestor(parseInitTargetDir([]string{"-C", customDir, "init", "-b", "develop"}, []string{"-b", "develop"}))
	want3 := resolveRealPathWithAncestor(customDir)
	if filepath.Clean(got3) != filepath.Clean(want3) {
		t.Fatalf("git -C %s init -b develop resolved to %q, expected %q", customDir, got3, want3)
	}
}

func TestToggleSSHSigningAndPort443(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	sshDir := filepath.Join(tmpHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatalf("mkdir .ssh: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_ed25519.pub"), []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKey test@example.com\n"), 0644); err != nil {
		t.Fatalf("write id_ed25519.pub: %v", err)
	}

	repoDir := filepath.Join(tmpHome, "sign-repo")
	_ = os.MkdirAll(repoDir, 0755)
	runTestGitCmd(t, repoDir, "init")

	resOn, err := ApplyRescueFix(db, context.Background(), userID, repoDir, "enable-ssh-signing", nil)
	if err != nil || !resOn.Success {
		t.Fatalf("enable-ssh-signing failed: %+v err=%v", resOn, err)
	}
	if got := readGitConfigValue(repoDir, "gpg.format"); got != "ssh" {
		t.Fatalf("expected gpg.format=ssh, got %q", got)
	}
	if got := readGitConfigValue(repoDir, "commit.gpgsign"); got != "true" {
		t.Fatalf("expected commit.gpgsign=true, got %q", got)
	}

	if _, err := ApplyRescueFix(db, context.Background(), userID, repoDir, "disable-ssh-signing", nil); err != nil {
		t.Fatalf("disable-ssh-signing failed: %v", err)
	}
	if got := readGitConfigValue(repoDir, "commit.gpgsign"); got != "false" {
		t.Fatalf("expected commit.gpgsign=false after disable, got %q", got)
	}

	if _, err := ApplyRescueFix(db, context.Background(), userID, repoDir, "enable-ssh-port443", nil); err != nil {
		t.Fatalf("enable-ssh-port443 failed: %v", err)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(sshDir, "config"))
	if err != nil || !strings.Contains(string(cfgBytes), "ssh.github.com") || !strings.Contains(string(cfgBytes), "Port 443") {
		t.Fatalf("expected ssh.github.com:443 block in ~/.ssh/config, got %q err=%v", string(cfgBytes), err)
	}
}
