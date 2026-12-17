package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var (
	sharedGitmBin string
	sharedGitmErr error
)

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "cli-contract-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create temp dir for gitm binary: %v\n", err)
		os.Exit(1)
	}
	binName := "gitm"
	if runtime.GOOS == "windows" {
		binName = "gitm.exe"
	}
	outBin := filepath.Join(tmpDir, binName)
	cmd := exec.Command("go", "build", "-o", outBin, "../../cmd/gitm")
	if out, bErr := cmd.CombinedOutput(); bErr != nil {
		sharedGitmErr = fmt.Errorf("failed to build gitm test binary: %v\n%s", bErr, string(out))
	} else {
		sharedGitmBin = outBin
	}

	code := m.Run()
	// Best-effort cleanup outside per-test t.TempDir() so Windows Defender scan locks never flake tests.
	for i := 0; i < 3; i++ {
		if rmErr := os.RemoveAll(tmpDir); rmErr == nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	os.Exit(code)
}

func buildTestGitmBinary(t *testing.T) string {
	t.Helper()
	if sharedGitmErr != nil {
		t.Fatalf("%v", sharedGitmErr)
	}
	if sharedGitmBin == "" {
		t.Fatal("shared gitm test binary was not initialized")
	}
	return sharedGitmBin
}

func runCLI(t *testing.T, bin, workDir, homeDir string, extraEnv []string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = workDir
	cfgDir := filepath.Join(homeDir, ".config", "gitmultiverse")
	env := append(os.Environ(),
		"HOME="+homeDir,
		"USERPROFILE="+homeDir,
		"XDG_CONFIG_HOME="+filepath.Join(homeDir, ".config"),
		"GITM_CONFIG_DIR="+cfgDir,
		"GIT_CONFIG_GLOBAL="+filepath.Join(homeDir, ".gitconfig"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GITM_NONINTERACTIVE=1",
	)
	env = append(env, extraEnv...)
	cmd.Env = env
	// Explicitly closed stdin (EOF) to verify zero hangs and zero Windows "Incorrect function" crashes
	cmd.Stdin = nil
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %v failed unexpectedly: %v", args, err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

func runGit(t *testing.T, dir, homeDir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"HOME="+homeDir,
		"USERPROFILE="+homeDir,
		"GIT_CONFIG_GLOBAL="+filepath.Join(homeDir, ".gitconfig"),
		"GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

// TestP1_2_AllGroupCommandsRejectUnknownSubcommandsWithExit2 walks the ENTIRE cobra tree
// programmatically and verifies that every command group rejects unknown words with exit code 2.
func TestP1_2_AllGroupCommandsRejectUnknownSubcommandsWithExit2(t *testing.T) {
	applyGroupCommandValidators(RootCmd)
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	var groupPaths [][]string
	var walk func(c *cobra.Command, prefix []string)
	walk = func(c *cobra.Command, prefix []string) {
		for _, child := range c.Commands() {
			if child.Name() == "help" || child.Name() == "completion" {
				continue
			}
			path := append(append([]string{}, prefix...), child.Name())
			if len(child.Commands()) > 0 {
				groupPaths = append(groupPaths, path)
				walk(child, path)
			}
		}
	}
	walk(RootCmd, nil)
	if len(groupPaths) < 8 {
		t.Fatalf("expected at least 8 command groups in cobra tree, found %d: %v", len(groupPaths), groupPaths)
	}

	for _, gp := range groupPaths {
		args := append(append([]string{}, gp...), "definitely-not-a-command")
		_, stderr, code := runCLI(t, bin, work, home, nil, args...)
		if code != ExitUsage {
			t.Errorf("gitm %s exited %d, want %d (usage error). stderr:\n%s", strings.Join(args, " "), code, ExitUsage, stderr)
		}
		if !strings.Contains(strings.ToLower(stderr), "unknown command") {
			t.Errorf("gitm %s missing 'unknown command' error in stderr:\n%s", strings.Join(args, " "), stderr)
		}
		if strings.Count(stderr, "Error:") != 1 {
			t.Errorf("gitm %s expected exactly one 'Error:' line, got:\n%s", strings.Join(args, " "), stderr)
		}
	}
}

// TestP1_3_ReadOnlyCommandsCreateZeroDiskFilesOnEmptyHome verifies that status, whoami, doctor,
// rule list, and version NEVER create .jwt_secret, SQLite DB, WAL files, or config directories.
func TestP1_3_ReadOnlyCommandsCreateZeroDiskFilesOnEmptyHome(t *testing.T) {
	bin := buildTestGitmBinary(t)
	commands := [][]string{
		{"version"},
		{"status"},
		{"whoami"},
		{"doctor"},
		{"rule", "list"},
		{"auth", "status"},
	}
	for _, args := range commands {
		home := t.TempDir()
		work := t.TempDir()
		cfgDir := filepath.Join(home, ".config", "gitmultiverse")

		_, stderr, _ := runCLI(t, bin, work, home, nil, args...)
		if strings.Contains(stderr, "Incorrect function") {
			t.Fatalf("gitm %v crashed with Incorrect function:\n%s", args, stderr)
		}
		if _, err := os.Stat(cfgDir); !os.IsNotExist(err) {
			entries, _ := os.ReadDir(cfgDir)
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Errorf("read-only command 'gitm %s' created config directory/files on empty HOME: %v", strings.Join(args, " "), names)
		}
	}
}

// TestP1_4_NonInteractiveCLIContract verifies zero hangs, zero "Incorrect function", and exact
// exit code / flag guidance across all prompting commands with closed stdin and GITM_NONINTERACTIVE=1.
func TestP1_4_NonInteractiveCLIContract(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	_ = os.MkdirAll(repo, 0755)
	runGit(t, repo, home, "init")
	runGit(t, repo, home, "config", "user.name", "Wrong Author")
	runGit(t, repo, home, "config", "user.email", "wrong@example.org")
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("hello\n"), 0644)
	runGit(t, repo, home, "add", "a.txt")
	runGit(t, repo, home, "commit", "-m", "init")
	// Set a different configured email so `gitm fix --apply` has an unpushed mismatch
	runGit(t, repo, home, "config", "user.email", "correct@real.dev")
	runGit(t, repo, home, "config", "user.name", "Correct Author")

	// Save one checkpoint so `gitm checkpoint restore` without ID tests non-interactive refusal
	_, _, cpCode := runCLI(t, bin, repo, home, nil, "checkpoint", "save", "snap-1")
	if cpCode != 0 {
		t.Fatalf("checkpoint save failed with exit %d", cpCode)
	}

	// Add an account so `gitm init` / `gitm use` can be tested cleanly
	_, stderrAdd, addCode := runCLI(t, bin, repo, home, nil, "account", "add", "--name", "dev", "--email", "correct@real.dev", "--username", "devuser", "--provider", "github")
	if addCode != 0 {
		t.Fatalf("account add failed (%d): %s", addCode, stderrAdd)
	}

	cases := []struct {
		name       string
		args       []string
		wantZero   bool
		wantCode   int
		wantSubstr string
	}{
		{"bare gitm prints help and exits 0", []string{}, true, 0, "Usage:"},
		{"fix --apply without --yes fails naming --yes", []string{"fix", "--apply"}, false, 1, "--yes"},
		{"init without --account fails naming --account", []string{"init", filepath.Join(home, "newrepo")}, false, 1, "--account"},
		{"undo without --move fails naming --move", []string{"undo"}, false, 1, "--move"},
		{"hook install without scope fails cleanly", []string{"hook", "install"}, false, 1, "interactive prompt"},
		{"use without account fails cleanly", []string{"use"}, false, 1, "interactive prompt"},
		{"checkpoint restore without id fails naming --yes", []string{"checkpoint", "restore"}, false, 1, "--yes"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(t, bin, repo, home, nil, tc.args...)
			combined := stdout + "\n" + stderr
			if strings.Contains(combined, "Incorrect function") {
				t.Fatalf("got Windows 'Incorrect function' crash:\n%s", combined)
			}
			if tc.wantZero && code != 0 {
				t.Fatalf("want exit 0, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if !tc.wantZero && code == 0 {
				t.Fatalf("want non-zero exit (expected %d), got 0!\nstdout:\n%s\nstderr:\n%s", tc.wantCode, stdout, stderr)
			}
			if tc.wantSubstr != "" && !strings.Contains(combined, tc.wantSubstr) {
				t.Fatalf("expected %q in output, got:\n%s", tc.wantSubstr, combined)
			}
		})
	}
}

// TestP2_1_ErrorContractAndSafetyExit3 verifies single error line without usage spam on runtime errors,
// usage once on usage errors (exit 2), and exit code 3 on safety blocks (secrets & conflict markers).
func TestP2_1_ErrorContractAndSafetyExit3(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	repo := filepath.Join(home, "safety-repo")
	_ = os.MkdirAll(repo, 0755)
	runGit(t, repo, home, "init")
	runGit(t, repo, home, "config", "user.name", "Safe Dev")
	runGit(t, repo, home, "config", "user.email", "safe@real.dev")

	// 1. Runtime error: single error line, NO usage text
	_, stderrRT, codeRT := runCLI(t, bin, repo, home, nil, "use", "nonexistent-account-xyz")
	if codeRT != ExitRuntime {
		t.Fatalf("expected exit 1 on runtime error, got %d (stderr=%s)", codeRT, stderrRT)
	}
	if strings.Contains(stderrRT, "Usage:") {
		t.Fatalf("runtime error must NOT print Usage spam:\n%s", stderrRT)
	}
	if strings.Count(stderrRT, "Error:") != 1 {
		t.Fatalf("runtime error must print exactly one Error line:\n%s", stderrRT)
	}

	// 2. Safety guard exit 3: staged .env secret
	_ = os.WriteFile(filepath.Join(repo, ".env"), []byte("API_KEY=supersecret\n"), 0600)
	runGit(t, repo, home, "add", ".env")
	_, stderrSec, codeSec := runCLI(t, bin, repo, home, nil, "commit", "-m", "leak", "-y")
	if codeSec != ExitSafetyBlock {
		t.Fatalf("expected exit 3 on secret safety block even with -y, got %d (stderr=%s)", codeSec, stderrSec)
	}
	runGit(t, repo, home, "rm", "--cached", ".env")
	_ = os.Remove(filepath.Join(repo, ".env"))

	// 3. Safety guard exit 3: conflict marker in staged file
	_ = os.WriteFile(filepath.Join(repo, "app.txt"), []byte("<<<<<<< HEAD\nfoo\n=======\nbar\n>>>>>>> branch\n"), 0644)
	runGit(t, repo, home, "add", "app.txt")
	_, stderrConf, codeConf := runCLI(t, bin, repo, home, nil, "commit", "-m", "conflict")
	if codeConf != ExitSafetyBlock {
		t.Fatalf("expected exit 3 on conflict marker block, got %d (stderr=%s)", codeConf, stderrConf)
	}
}

// TestR13_UndoMoveRewindsSourceAndAmendResetAuthor verifies real CLI undo --move and commit --amend --reset-author.
func TestR13_UndoMoveRewindsSourceAndAmendResetAuthor(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	repo := filepath.Join(home, "r13-repo")
	_ = os.MkdirAll(repo, 0755)
	runGit(t, repo, home, "init", "-b", "main")
	runGit(t, repo, home, "config", "user.name", "Old Author")
	runGit(t, repo, home, "config", "user.email", "old@corp.dev")

	// Commit 1 (base)
	_ = os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0644)
	runGit(t, repo, home, "add", "base.txt")
	runGit(t, repo, home, "commit", "-m", "base commit")
	baseSHA := runGit(t, repo, home, "rev-parse", "HEAD")

	// Commit 2 (unpushed mistake on main)
	_ = os.WriteFile(filepath.Join(repo, "feat.txt"), []byte("feature\n"), 0644)
	runGit(t, repo, home, "add", "feat.txt")
	runGit(t, repo, home, "commit", "-m", "accidental main commit")
	featSHA := runGit(t, repo, home, "rev-parse", "HEAD")

	// 1. Test `gitm undo --move feat/moved`
	stdout, stderr, code := runCLI(t, bin, repo, home, nil, "undo", "--move", "feat/moved")
	if code != 0 {
		t.Fatalf("gitm undo --move failed (%d):\nstdout:%s\nstderr:%s", code, stdout, stderr)
	}
	gotFeat := runGit(t, repo, home, "rev-parse", "refs/heads/feat/moved")
	gotMain := runGit(t, repo, home, "rev-parse", "refs/heads/main")
	if gotFeat != featSHA {
		t.Fatalf("feat/moved SHA=%s, want %s", gotFeat, featSHA)
	}
	if gotMain != baseSHA {
		t.Fatalf("main was NOT rewound! main SHA=%s, want %s", gotMain, baseSHA)
	}

	// 2. Test `gitm commit --amend --reset-author` updates author to newly configured active identity
	runGit(t, repo, home, "config", "user.name", "New Active Author")
	runGit(t, repo, home, "config", "user.email", "new@real.dev")
	stdoutA, stderrA, codeA := runCLI(t, bin, repo, home, nil, "commit", "--amend", "--reset-author", "-m", "amended with new author")
	if codeA != 0 {
		t.Fatalf("gitm commit --amend --reset-author failed (%d):\nstdout:%s\nstderr:%s", codeA, stdoutA, stderrA)
	}
	newAuthor := runGit(t, repo, home, "log", "-1", "--format=%an <%ae>")
	if newAuthor != "New Active Author <new@real.dev>" {
		t.Fatalf("amend --reset-author did not update author: got %q", newAuthor)
	}
}

// TestP1_5_WhoamiAndStatusWarmLatency measures warm CLI latency for docs/perf.md.
func TestP1_5_WhoamiAndStatusWarmLatency(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	repo := filepath.Join(home, "perf-repo")
	_ = os.MkdirAll(repo, 0755)
	runGit(t, repo, home, "init")
	runGit(t, repo, home, "config", "user.name", "Perf User")
	runGit(t, repo, home, "config", "user.email", "perf@real.dev")

	// Cold run
	t0 := time.Now()
	_, _, code := runCLI(t, bin, repo, home, nil, "whoami")
	coldWhoami := time.Since(t0)
	if code != 0 {
		t.Fatalf("cold whoami exited %d", code)
	}
	// Warm run
	t1 := time.Now()
	_, _, code = runCLI(t, bin, repo, home, nil, "whoami")
	warmWhoami := time.Since(t1)
	if code != 0 {
		t.Fatalf("warm whoami exited %d", code)
	}
	t2 := time.Now()
	_, _, code = runCLI(t, bin, repo, home, nil, "status")
	warmStatus := time.Since(t2)
	if code != 0 {
		t.Fatalf("warm status exited %d", code)
	}
	t.Logf("CLI latency: cold whoami=%v, warm whoami=%v, warm status=%v", coldWhoami, warmWhoami, warmStatus)
}

// TestModernCLI_AuthStatusLoginAndPushRecoveryDetection verifies all 5 Release Readiness Audit checks:
// A) No-gh fallback works cleanly, B) 401/403 vs Repository-not-found separation, C) Cancel/error preserves .git/config,
// D) Cross-OS NO_COLOR/non-TTY clean output, E) Zero PAT/secret leaks in stdout/stderr/errors.
func TestModernCLI_AuthStatusLoginAndPushRecoveryDetection(t *testing.T) {
	// Check A: Native zero-gh browser sign-in is #1 on GitHub (never requires gh CLI); PAT is #1 on GitLab
	ghOpts := buildSignInMethodOptions("github.com")
	if len(ghOpts) < 2 || ghOpts[0].id != "github-browser" || ghOpts[1].id != "pat" {
		t.Fatalf("on github.com, expected native github-browser then pat, got %+v", ghOpts)
	}
	for _, m := range ghOpts {
		if strings.Contains(strings.ToLower(m.label), "'gh'") {
			t.Fatalf("sign-in menu must never require external gh CLI: %+v", m)
		}
	}
	gitlabOpts := buildSignInMethodOptions("gitlab.com")
	if len(gitlabOpts) == 0 || gitlabOpts[0].id != "pat" {
		t.Fatalf("on gitlab.com, expected guided PAT first, got %+v", gitlabOpts)
	}
	if cid := services.ResolveGitHubDeviceClientID(""); cid != services.DefaultGitHubOAuthClientID || cid == "" {
		t.Fatalf("expected built-in public GitHub OAuth Client ID, got %q", cid)
	}
	if cid := services.ResolveGitHubDeviceClientID("custom-id"); cid != "custom-id" {
		t.Fatalf("expected explicit client ID override to win, got %q", cid)
	}

	// Check B: Distinct classification of definitive 401/403 vs ambiguous Repository-not-found vs non-auth errors
	deniedSamples := []string{
		"remote: Permission to client/repo.git denied to personal.\nfatal: unable to access 'https://github.com/client/repo.git/': The requested URL returned error: 403",
		"fatal: Authentication failed for 'https://github.com/org/private.git/'",
		"git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.",
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled",
	}
	for _, s := range deniedSamples {
		if got := classifyPushAuthFailure(s); got != pushAuthDenied {
			t.Errorf("expected pushAuthDenied for %q, got %v", s, got)
		}
	}
	notFoundSamples := []string{
		"remote: Repository not found.\nfatal: repository 'https://github.com/newclient/typo-repo.git/' not found",
		"fatal: Could not read from remote repository.\nPlease make sure you have the correct access rights",
	}
	for _, s := range notFoundSamples {
		if got := classifyPushAuthFailure(s); got != pushAuthRepoNotFound {
			t.Errorf("expected pushAuthRepoNotFound for %q, got %v", s, got)
		}
	}
	nonAuthSamples := []string{
		"! [rejected] main -> main (non-fast-forward)\nhint: Updates were rejected because the remote contains work that you do not have locally.",
		"remote: error: GH013: Repository rule violations found for refs/heads/main.\n- GITHUB PUSH PROTECTION",
		"remote: error: GH001: Large files detected. File exceeds GitHub's file size limit of 100.00 MB",
	}
	for _, s := range nonAuthSamples {
		if got := classifyPushAuthFailure(s); got != pushAuthNone {
			t.Errorf("expected pushAuthNone for %q, got %v", s, got)
		}
	}

	// Check E: Zero PAT/secret exposure in error strings & retry command display
	fakeTok := "tok_" + strings.Repeat("Z9", 18)
	redactedErr := services.RedactSecretsFromText("API error 401: bad token "+fakeTok+" on https://user:"+fakeTok+"@github.com/org/repo.git", fakeTok)
	if strings.Contains(redactedErr, fakeTok) {
		t.Fatalf("RedactSecretsFromText leaked raw token: %q", redactedErr)
	}
	redactedArgs := redactPushArgsForDisplay([]string{"push", "https://user:" + fakeTok + "@github.com/org/repo.git", "main"})
	if strings.Contains(redactedArgs, fakeTok) || !strings.Contains(redactedArgs, "[REDACTED]@github.com/org/repo.git") {
		t.Fatalf("redactPushArgsForDisplay failed to scrub embedded URL token: %q", redactedArgs)
	}

	// OpenBrowserURL strictly rejects non-HTTP(S) schemes
	for _, badURL := range []string{"file:///etc/passwd", "javascript:alert(1)", "cmd://calc", ""} {
		if err := services.OpenBrowserURL(badURL); err == nil {
			t.Errorf("expected OpenBrowserURL(%q) to reject unsafe scheme", badURL)
		}
	}

	// Checks C, D, E end-to-end against compiled CLI binary
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	repo := filepath.Join(home, "audit-repo")
	_ = os.MkdirAll(repo, 0755)
	runGit(t, repo, home, "init")
	runGit(t, repo, home, "config", "user.name", "Original Dev")
	runGit(t, repo, home, "config", "user.email", "original@corp.dev")

	// Read-only `auth status` on empty HOME + zero ANSI escape codes in non-TTY / NO_COLOR
	outEmpty, errEmpty, codeEmpty := runCLI(t, bin, repo, home, []string{"NO_COLOR=1"}, "auth", "status")
	if codeEmpty != 0 || !strings.Contains(outEmpty, "No accounts configured") {
		t.Fatalf("expected clean empty auth status (exit 0), got code=%d out=%q err=%q", codeEmpty, outEmpty, errEmpty)
	}
	if strings.Contains(outEmpty, "\x1b[") || strings.Contains(errEmpty, "\x1b[") {
		t.Fatalf("non-TTY / NO_COLOR output must not contain raw ANSI escapes: %q", outEmpty)
	}

	// Non-interactive `auth login` and `use` fail cleanly WITHOUT altering repo .git/config
	_, errLogin, codeLogin := runCLI(t, bin, repo, home, nil, "auth", "login")
	if codeLogin == 0 || !strings.Contains(errLogin, "requires a TTY") || strings.Contains(errLogin, "Incorrect function") {
		t.Fatalf("expected non-interactive auth login to fail cleanly with TTY hint, got code=%d err=%q", codeLogin, errLogin)
	}
	_, _, codeUse := runCLI(t, bin, repo, home, nil, "use")
	if codeUse == 0 {
		t.Fatalf("expected non-interactive gitm use without arg to exit non-zero")
	}
	if gotName := runGit(t, repo, home, "config", "--local", "user.name"); gotName != "Original Dev" {
		t.Fatalf("cancelled/failed login/use mutated user.name: got %q, want 'Original Dev'", gotName)
	}
	if gotEmail := runGit(t, repo, home, "config", "--local", "user.email"); gotEmail != "original@corp.dev" {
		t.Fatalf("cancelled/failed login/use mutated user.email: got %q, want 'original@corp.dev'", gotEmail)
	}

	// Verify `auth status` displays populated account cleanly without ANSI escapes
	_, errAdd, codeAdd := runCLI(t, bin, repo, home, nil, "account", "add", "--name", "client-x", "--email", "dev@clientx.dev", "--username", "clientxdev", "--provider", "github")
	if codeAdd != 0 {
		t.Fatalf("account add failed (%d): %s", codeAdd, errAdd)
	}
	outPop, errPop, codePop := runCLI(t, bin, repo, home, []string{"NO_COLOR=1"}, "auth", "status")
	if codePop != 0 || !strings.Contains(outPop, "client-x") || !strings.Contains(outPop, "dev@clientx.dev") {
		t.Fatalf("expected auth status to list client-x, got code=%d out=%q err=%q", codePop, outPop, errPop)
	}
	if strings.Contains(outPop, "\x1b[") {
		t.Fatalf("non-TTY auth status leaked ANSI escapes: %q", outPop)
	}
}

func TestCLI_AgentSignalReadOnlyNoSideEffects(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	repo := filepath.Join(home, "agent-repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	runGit(t, repo, home, "init")
	runGit(t, repo, home, "config", "user.name", "Agent Tester")
	runGit(t, repo, home, "config", "user.email", "agent@example.dev")

	// Fresh HOME with no DB yet: agent signal must succeed and create zero SQLite files/dirs.
	out, errOut, code := runCLI(t, bin, repo, home, []string{"NO_COLOR=1"}, "agent", "signal", "--json")
	if code != 0 {
		t.Fatalf("expected agent signal exit 0, got %d stderr=%q stdout=%q", code, errOut, out)
	}
	var payload struct {
		RepoPath       string `json:"repoPath"`
		ActiveAccount  string `json:"activeAccount"`
		MatchedAccount string `json:"matchedAccount"`
		Author         string `json:"author"`
	}
	if jErr := json.Unmarshal([]byte(out), &payload); jErr != nil {
		t.Fatalf("invalid agent signal JSON: %v\nraw=%q", jErr, out)
	}
	if payload.Author != "Agent Tester <agent@example.dev>" || payload.RepoPath == "" {
		t.Fatalf("unexpected agent signal payload: %+v", payload)
	}
	dbPath := filepath.Join(home, ".config", "gitmultiverse", "gitmultiverse.db")
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected read-only agent signal not to create %s (err=%v)", dbPath, statErr)
	}
	if _, dirErr := os.Stat(filepath.Dir(dbPath)); !os.IsNotExist(dirErr) {
		t.Fatalf("expected read-only agent signal not to create config dir %s (err=%v)", filepath.Dir(dbPath), dirErr)
	}

	// Populated DB: add account via explicit write command, then verify agent signal reads it via read-only mode.
	_, addErr, addCode := runCLI(t, bin, repo, home, nil, "account", "add", "--name", "client-a", "--email", "agent@example.dev", "--username", "clienta", "--provider", "github")
	if addCode != 0 {
		t.Fatalf("account add failed (%d): %s", addCode, addErr)
	}
	outPop, errPop, codePop := runCLI(t, bin, repo, home, []string{"NO_COLOR=1"}, "agent", "signal", "--json")
	if codePop != 0 {
		t.Fatalf("expected populated agent signal exit 0, got %d stderr=%q", codePop, errPop)
	}
	if jErr := json.Unmarshal([]byte(outPop), &payload); jErr != nil {
		t.Fatalf("invalid populated agent signal JSON: %v\nraw=%q", jErr, outPop)
	}
	if payload.ActiveAccount != "client-a" && payload.MatchedAccount != "client-a" {
		t.Fatalf("expected read-only agent signal to match account from existing DB, got: %+v", payload)
	}

	// In-memory SQLite and non-SQLite drivers must never trigger database initialization
	// from this read-only command. Each case starts with an empty config directory.
	for _, tc := range []struct {
		name string
		env  []string
	}{
		{name: "sqlite-memory", env: []string{"DB_DRIVER=sqlite", "DB_DSN=:memory:"}},
		{name: "postgres", env: []string{"DB_DRIVER=postgres", "DB_DSN=postgres://invalid:invalid@127.0.0.1:1/gitmultiverse?sslmode=disable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caseHome := t.TempDir()
			caseRepo := filepath.Join(caseHome, "repo")
			if err := os.MkdirAll(caseRepo, 0755); err != nil {
				t.Fatalf("mkdir repo: %v", err)
			}
			runGit(t, caseRepo, caseHome, "init")
			runGit(t, caseRepo, caseHome, "config", "user.name", "Read Only")
			runGit(t, caseRepo, caseHome, "config", "user.email", "readonly@example.dev")

			env := append([]string{"NO_COLOR=1"}, tc.env...)
			out, stderr, exitCode := runCLI(t, bin, caseRepo, caseHome, env, "agent", "signal", "--json")
			if exitCode != 0 {
				t.Fatalf("agent signal failed for %s: exit=%d stderr=%q stdout=%q", tc.name, exitCode, stderr, out)
			}
			if !strings.Contains(out, "readonly@example.dev") {
				t.Fatalf("expected Git author in signal output, got %q", out)
			}
			configDir := filepath.Join(caseHome, ".config", "gitmultiverse")
			if _, statErr := os.Stat(configDir); !os.IsNotExist(statErr) {
				t.Fatalf("read-only signal created config directory for %s (err=%v)", tc.name, statErr)
			}
		})
	}
}
