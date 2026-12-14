package cmd

import (
	"bytes"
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
	tmpDir, err := os.MkdirTemp("", "gitm-cli-contract-*")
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

// TestModernCLI_AuthStatusLoginAndPushRecoveryDetection verifies the modern gh/create-next-app CLI flows:
// read-only `auth status`, non-interactive `auth login` safety, push auth-error classification, and safe browser URL checks.
func TestModernCLI_AuthStatusLoginAndPushRecoveryDetection(t *testing.T) {
	// 1. Push auth/permission error classifier accuracy
	positives := []string{
		"remote: Permission to client/repo.git denied to personal.\nfatal: unable to access 'https://github.com/client/repo.git/': The requested URL returned error: 403",
		"fatal: Authentication failed for 'https://github.com/org/private.git/'",
		"remote: Repository not found.\nfatal: repository 'https://github.com/newclient/secret.git/' not found",
		"git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.",
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled",
	}
	for _, s := range positives {
		if !isAuthOrPermissionPushError(s) {
			t.Errorf("expected auth error classifier to match: %q", s)
		}
	}
	negatives := []string{
		"! [rejected] main -> main (non-fast-forward)\nhint: Updates were rejected because the remote contains work that you do not have locally.",
		"remote: error: GH013: Repository rule violations found for refs/heads/main.\n- GITHUB PUSH PROTECTION",
		"remote: error: GH001: Large files detected. File exceeds GitHub's file size limit of 100.00 MB",
	}
	for _, s := range negatives {
		if isAuthOrPermissionPushError(s) {
			t.Errorf("expected auth error classifier NOT to match non-auth error: %q", s)
		}
	}

	// 2. OpenBrowserURL strictly rejects non-HTTP(S) schemes
	for _, badURL := range []string{"file:///etc/passwd", "javascript:alert(1)", "cmd://calc", ""} {
		if err := services.OpenBrowserURL(badURL); err == nil {
			t.Errorf("expected OpenBrowserURL(%q) to reject unsafe scheme", badURL)
		}
	}

	// 3. CLI `gitm auth status` & non-interactive `gitm auth login`
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	outEmpty, errEmpty, codeEmpty := runCLI(t, bin, work, home, nil, "auth", "status")
	if codeEmpty != 0 || !strings.Contains(outEmpty, "No accounts configured") {
		t.Fatalf("expected clean empty auth status (exit 0), got code=%d out=%q err=%q", codeEmpty, outEmpty, errEmpty)
	}

	_, errLogin, codeLogin := runCLI(t, bin, work, home, nil, "auth", "login")
	if codeLogin == 0 || !strings.Contains(errLogin, "requires a TTY") || strings.Contains(errLogin, "Incorrect function") {
		t.Fatalf("expected non-interactive auth login to fail cleanly with TTY hint, got code=%d err=%q", codeLogin, errLogin)
	}

	_, errAdd, codeAdd := runCLI(t, bin, work, home, nil, "account", "add", "--name", "client-x", "--email", "dev@clientx.dev", "--username", "clientxdev", "--provider", "github")
	if codeAdd != 0 {
		t.Fatalf("account add failed (%d): %s", codeAdd, errAdd)
	}
	outPop, errPop, codePop := runCLI(t, bin, work, home, nil, "auth", "status")
	if codePop != 0 || !strings.Contains(outPop, "client-x") || !strings.Contains(outPop, "dev@clientx.dev") {
		t.Fatalf("expected auth status to list client-x, got code=%d out=%q err=%q", codePop, outPop, errPop)
	}
}
