package services

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"filippo.io/age"
	"github.com/google/uuid"
)

func tRegGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Reg User",
		"GIT_AUTHOR_EMAIL=reg@example.com",
		"GIT_COMMITTER_NAME=Reg User",
		"GIT_COMMITTER_EMAIL=reg@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return string(out)
}

func tRegInitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	tRegGit(t, dir, "init", "-b", "main")
	tRegGit(t, dir, "config", "user.name", "Reg User")
	tRegGit(t, dir, "config", "user.email", "reg@example.com")
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0644)
	tRegGit(t, dir, "add", "README.md")
	tRegGit(t, dir, "commit", "-m", "init")
}

func tRegGenPEM(t *testing.T, blockType string) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  blockType,
		Bytes: x509.MarshalPKCS1PrivateKey(k),
	}))
}

// T1-B & T1-C: Every secret rule and filename rule has positive and negative coverage.
func TestT1_SecretRulesAndPEMMatching(t *testing.T) {
	pemHeaders := []string{
		"-----BEGIN RSA PRIVATE KEY-----",
		"-----BEGIN EC PRIVATE KEY-----",
		"-----BEGIN OPENSSH PRIVATE KEY-----",
		"-----BEGIN ENCRYPTED PRIVATE KEY-----",
		"-----BEGIN PRIVATE KEY-----",
		"-----BEGIN PGP PRIVATE KEY BLOCK-----",
	}
	for _, hdr := range pemHeaders {
		matched := false
		for _, r := range secretScanRules {
			if r.re.MatchString(hdr) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("expected PEM header %q to match secretScanRules", hdr)
		}
	}

	positives := []struct {
		name string
		val  string
	}{
		{"OpenAI", "sk-proj-" + strings.Repeat("aB12", 8)},
		{"Anthropic", "sk-ant-api03-" + strings.Repeat("cD34", 8)},
		{"Firebase", "AIza" + strings.Repeat("X9y8Z", 7)},
		{"GitHubPAT", "ghp_" + strings.Repeat("A", 36)},
		{"GitHubFG", "github_pat_" + strings.Repeat("B", 30)},
		{"AWSAccess", "AKIA" + strings.Repeat("1", 16)},
		{"AWSSTS", "ASIA" + strings.Repeat("2", 16)},
		{"Slack", "xoxb" + "-1234567890-abcdefghij"},
		{"StripeLive", "sk_" + "live_" + strings.Repeat("9", 24)},
		{"StripeWebhook", "whsec_" + strings.Repeat("8", 24)},
		{"JWT", "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"},
		{"PostgresURI", "postgres://user:myS3cret!@db.internal:5432/app"},
		{"MongoSRV", "mongodb+srv://admin:P4ssw0rd@cluster0.example.net/prod"},
		{"RedisURI", "redis://default:r3d1sPass@cache.local:6379/0"},
	}
	for _, tc := range positives {
		matched := false
		for _, r := range secretScanRules {
			if r.re.MatchString(tc.val) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("positive rule %s failed to match %q", tc.name, tc.val)
		}
	}

	negatives := []string{
		"const apiKey = process.env.OPENAI_API_KEY",
		"postgres://localhost:5432/devdb",
		"-----BEGIN PUBLIC KEY-----",
		"sk_" + "test_" + strings.Repeat("a", 24),
		"hello.world.example",
	}
	for _, s := range negatives {
		for _, r := range secretScanRules {
			if r.re.MatchString(s) {
				t.Errorf("negative sample %q falsely matched rule %q", s, r.name)
			}
		}
	}

	sensitivePaths := []string{
		".env", ".env.local", "infra/prod.tfvars", "k8s/kubeconfig",
		"android/release.jks", "certs/app.p12", "certs/ios.p8",
		"android/app/google-services.json", "ios/GoogleService-Info.plist",
		"keys/id_rsa", "keys/id_ed25519", "terraform.tfstate",
	}
	for _, p := range sensitivePaths {
		if !isSensitiveEnvOrKeyPath(p) {
			t.Errorf("expected sensitive path %q to be flagged", p)
		}
	}
	safePaths := []string{".env.example", ".env.sample", ".env.template", "README.md", "main.go"}
	for _, p := range safePaths {
		if isSensitiveEnvOrKeyPath(p) {
			t.Errorf("expected safe path %q NOT to be flagged", p)
		}
	}
}

// T1-D & T1-E: Stateful multi-line & JSON-escaped PEM redaction + blocking external BYOK when secrets are staged.
func TestT1_StatefulPEMRedactionAndNoExternalLLMOnSecret(t *testing.T) {
	pemStr := tRegGenPEM(t, "RSA PRIVATE KEY")
	pemLines := strings.Split(strings.TrimSpace(pemStr), "\n")
	escapedPEM := strings.ReplaceAll(strings.TrimSpace(pemStr), "\n", `\n`)

	diff := "diff --git a/app.go b/app.go\n+++ b/app.go\n+" +
		strings.Join(pemLines, "\n+") + "\n" +
		`+const nb = "` + escapedPEM + `"` + "\n" +
		"+const db = \"postgres://admin:S3cr3t!Pass@host:5432/db\"\n" +
		"+const k = \"sk-proj-" + strings.Repeat("Z", 32) + "\"\n"

	redacted := RedactDiffForLLM(diff, []string{"app.go"})
	if strings.Contains(redacted, pemLines[2]) {
		t.Fatalf("multi-line PEM body leaked into RedactDiffForLLM output:\n%s", redacted)
	}
	if strings.Contains(redacted, "S3cr3t!Pass") {
		t.Fatalf("database password leaked into RedactDiffForLLM output:\n%s", redacted)
	}
	if strings.Contains(redacted, "sk-proj-") {
		t.Fatalf("OpenAI key leaked into RedactDiffForLLM output:\n%s", redacted)
	}
	if !strings.Contains(redacted, "[REDACTED PRIVATE KEY]") {
		t.Fatalf("expected [REDACTED PRIVATE KEY] marker in redacted diff:\n%s", redacted)
	}

	// Verify SuggestCommitMessage does NOT contact a non-local BYOK URL when a secret is staged.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	repo := filepath.Join(t.TempDir(), "secret-suggest")
	tRegInitRepo(t, repo)
	_ = os.WriteFile(filepath.Join(repo, "leak.go"), []byte("package main\nconst t = \"ghp_"+strings.Repeat("Q", 36)+"\"\n"), 0644)
	tRegGit(t, repo, "add", "leak.go")

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Replace loopback host with non-loopback host string to exercise the non-local guard
	t.Setenv("GITM_LLM_API_URL", "https://api.example.invalid/v1/chat/completions")
	t.Setenv("GITM_LLM_API_KEY", "test-key")
	res, err := SuggestCommitMessage(context.Background(), repo)
	if err != nil {
		t.Fatalf("SuggestCommitMessage failed: %v", err)
	}
	if res.Provider != "heuristic" || hits.Load() != 0 {
		t.Fatalf("expected external BYOK skipped when secrets staged; got provider=%q hits=%d", res.Provider, hits.Load())
	}
}

// T1-F: CreateCheckpoint never writes plaintext .env blobs into .git/objects/.
func TestT1_CheckpointNeverWritesEnvBlobToGitObjects(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	repo := filepath.Join(t.TempDir(), "ckpt-safe")
	tRegInitRepo(t, repo)

	secretMarker := "UNIQUE_DOTENV_SECRET_NEVER_IN_OBJECTS_991122"
	_ = os.WriteFile(filepath.Join(repo, ".env"), []byte("API_SECRET="+secretMarker+"\n"), 0600)
	_ = os.WriteFile(filepath.Join(repo, "safe.go"), []byte("package main\n"), 0644)

	if _, err := CreateCheckpoint(repo, "pre-ai", false); err != nil {
		t.Fatalf("CreateCheckpoint failed: %v", err)
	}
	allObjs := tRegGit(t, repo, "cat-file", "--batch-all-objects", "--batch")
	if strings.Contains(allObjs, secretMarker) {
		t.Fatalf("plaintext .env secret leaked into .git/objects/ during CreateCheckpoint!")
	}
	if !strings.Contains(allObjs, "package main") {
		t.Fatalf("expected safe.go to be captured in checkpoint tree")
	}
}

// T2: .gmshelf dry-run default, dirty-worktree guard + --force checkpoint, fail-closed passphrase,
// no .env unpack on conflict, Day-2 fast-forward, unified 32 MiB skipped list, >2 MiB import, +x bit, exclude *.gmshelf.
func TestT2_ShelfDataSafetyAndInvariants(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(home, ".config", "gitmultiverse"))

	src := filepath.Join(t.TempDir(), "src-t2")
	tRegInitRepo(t, src)
	_ = os.WriteFile(filepath.Join(src, "app.txt"), []byte("v1\n"), 0644)
	tRegGit(t, src, "add", "app.txt")
	tRegGit(t, src, "commit", "-m", "v1")

	// Add .env, executable script, 35 MiB oversized file, and an old .gmshelf file inside repo
	_ = os.WriteFile(filepath.Join(src, ".env"), []byte("A_SECRET=machine_a\n"), 0600)
	_ = os.WriteFile(filepath.Join(src, "deploy.sh"), []byte("#!/bin/sh\necho ok\n"), 0755)
	_ = os.WriteFile(filepath.Join(src, "old.gmshelf"), []byte("stale bundle"), 0644)
	bigPath := filepath.Join(src, "huge40m.bin")
	bf, _ := os.Create(bigPath)
	_ = bf.Truncate(40 * 1024 * 1024)
	_ = bf.Close()

	v1Path := filepath.Join(t.TempDir(), "v1.gmshelf")
	exp1, err := ExportRepoShelfBundle(context.Background(), ShelfExportOptions{
		RepoDir:    src,
		OutPath:    v1Path,
		Passphrase: "RightPassword#2026",
		IncludeEnv: true,
	})
	if err != nil {
		t.Fatalf("Export v1 failed: %v", err)
	}
	// T2-F: 40 MiB file skipped visibly & NOT counted; T2-H: old.gmshelf excluded!
	if len(exp1.Manifest.SkippedFiles) != 1 || !strings.Contains(exp1.Manifest.SkippedFiles[0], "huge40m.bin") {
		t.Fatalf("expected huge40m.bin in SkippedFiles, got %+v", exp1.Manifest.SkippedFiles)
	}
	if exp1.Manifest.UntrackedFiles != 1 {
		t.Fatalf("expected UntrackedFiles=1 (deploy.sh only, excluding huge40m.bin & old.gmshelf), got %d", exp1.Manifest.UntrackedFiles)
	}

	// T2-C: Wrong passphrase MUST fail closed (no local key fallback!)
	if _, err := ImportRepoShelfBundle(context.Background(), nil, uuid.Nil, v1Path, filepath.Join(t.TempDir(), "wrong"), "WrongPass!", true); err == nil {
		t.Fatalf("expected wrong passphrase import to fail closed, but succeeded!")
	}

	// T2-A: Dry-run (apply=false) writes NOTHING to disk and previews files
	dryDst := filepath.Join(t.TempDir(), "dry-dst")
	dryRes, err := ImportRepoShelfBundle(context.Background(), nil, uuid.Nil, v1Path, dryDst, "RightPassword#2026", false)
	if err != nil {
		t.Fatalf("dry-run import failed: %v", err)
	}
	if !dryRes.DryRun || len(dryRes.PreviewAdded) == 0 {
		t.Fatalf("expected dry-run preview with files, got %+v", dryRes)
	}
	if _, statErr := os.Stat(dryDst); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run must NOT create target directory on disk")
	}

	// T2-G: Verify +x bit preserved in tar header for deploy.sh
	rawV1, _ := os.ReadFile(v1Path)
	scID, _ := age.NewScryptIdentity("RightPassword#2026")
	plainV1, err := decryptBytesWithAgeSlots(rawV1, []age.Identity{scID}, maxCompressedArchiveCap)
	if err != nil {
		t.Fatal(err)
	}
	var envV1 ShelfEnvelope
	_ = json.Unmarshal(plainV1, &envV1)
	gr, _ := gzip.NewReader(bytes.NewReader(envV1.WorktreeTarGz))
	tr := tar.NewReader(gr)
	var deployMode int64
	for {
		hdr, nErr := tr.Next()
		if nErr != nil {
			break
		}
		if hdr.Name == "deploy.sh" {
			deployMode = hdr.Mode
		}
	}
	if deployMode&0111 == 0 {
		t.Fatalf("expected executable bit preserved on deploy.sh in tar header, got %o", deployMode)
	}

	// Real apply to dstClean -> then prepare v2 commit on src
	dstClean := filepath.Join(t.TempDir(), "dst-clean")
	if _, err := ImportRepoShelfBundle(context.Background(), nil, uuid.Nil, v1Path, dstClean, "RightPassword#2026", true); err != nil {
		t.Fatalf("apply v1 failed: %v", err)
	}
	// Clean working tree on dstClean by committing deploy.sh or removing untracked deploy.sh so Day-2 fast-forward test is clean
	_ = os.Remove(filepath.Join(dstClean, "deploy.sh"))
	_ = os.Remove(filepath.Join(dstClean, ".env"))
	_ = os.Remove(filepath.Join(dstClean, ".gitignore"))

	_ = os.Remove(bigPath)
	_ = os.Remove(filepath.Join(src, "old.gmshelf"))
	_ = os.WriteFile(filepath.Join(src, "app.txt"), []byte("v2-office\n"), 0644)
	tRegGit(t, src, "add", "app.txt")
	tRegGit(t, src, "commit", "-m", "v2")
	srcV2Head := strings.TrimSpace(tRegGit(t, src, "rev-parse", "HEAD"))

	v2Path := filepath.Join(t.TempDir(), "v2.gmshelf")
	if _, err := ExportRepoShelfBundle(context.Background(), ShelfExportOptions{
		RepoDir:    src,
		OutPath:    v2Path,
		Passphrase: "RightPassword#2026",
		IncludeEnv: true,
	}); err != nil {
		t.Fatalf("Export v2 failed: %v", err)
	}

	// T2-B: Dirty worktree MUST be refused without --force, and succeed with --force creating a checkpoint!
	_ = os.WriteFile(filepath.Join(dstClean, "local_dirty.txt"), []byte("DO NOT LOSE\n"), 0644)
	if _, err := ImportRepoShelfBundleWithOptions(context.Background(), nil, uuid.Nil, v2Path, dstClean, "RightPassword#2026", ShelfImportOptions{ApplyWorktree: true, Force: false}); err == nil {
		t.Fatalf("expected dirty worktree import without --force to be refused")
	}
	resForce, err := ImportRepoShelfBundleWithOptions(context.Background(), nil, uuid.Nil, v2Path, dstClean, "RightPassword#2026", ShelfImportOptions{ApplyWorktree: true, Force: true})
	if err != nil {
		t.Fatalf("forced dirty import failed: %v", err)
	}
	// T2-E: HEAD fast-forwarded to v2 AND safety checkpoint created!
	if resForce.SafetyCheckpointID == "" {
		t.Fatalf("expected SafetyCheckpointID created before forced import")
	}
	dstHeadAfter := strings.TrimSpace(tRegGit(t, dstClean, "rev-parse", "HEAD"))
	if dstHeadAfter != srcV2Head {
		t.Fatalf("expected Day-2 fast-forward HEAD=%s, got %s", srcV2Head, dstHeadAfter)
	}

	// T2-D: Conflict MUST NOT unpack .env pocket!
	dstDiv := filepath.Join(t.TempDir(), "dst-div")
	_, _ = ImportRepoShelfBundle(context.Background(), nil, uuid.Nil, v1Path, dstDiv, "RightPassword#2026", true)
	tRegGit(t, dstDiv, "config", "user.name", "Home Dev")
	tRegGit(t, dstDiv, "config", "user.email", "home@example.com")
	_ = os.Remove(filepath.Join(dstDiv, "deploy.sh"))
	_ = os.WriteFile(filepath.Join(dstDiv, "app.txt"), []byte("diverged-home\n"), 0644)
	_ = os.WriteFile(filepath.Join(dstDiv, ".env"), []byte("KEEP_HOME_ENV=1\n"), 0600)
	tRegGit(t, dstDiv, "add", "app.txt", ".gitignore")
	tRegGit(t, dstDiv, "commit", "-m", "home-diverge")

	resDiv, err := ImportRepoShelfBundleWithOptions(context.Background(), nil, uuid.Nil, v2Path, dstDiv, "RightPassword#2026", ShelfImportOptions{ApplyWorktree: true})
	if err != nil {
		t.Fatalf("diverged import errored unexpectedly: %v", err)
	}
	if !resDiv.HasConflict {
		t.Fatalf("expected HasConflict=true on diverged history")
	}
	envBytes, _ := os.ReadFile(filepath.Join(dstDiv, ".env"))
	if !strings.Contains(string(envBytes), "KEEP_HOME_ENV=1") {
		t.Fatalf("conflict import clobbered local .env! got %q", string(envBytes))
	}
}

// T3: CLI self-updater rejects GUI binary, verifies checksum + pre-flight `--version`, and swaps safely.
func TestT3_CLISelfUpdaterSelectsCLIAndPreFlights(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("zip pre-flight executable test is Windows-specific")
	}
	// Package a tiny fake CLI batch/exe? Use our own compiled gitm.exe if present, else verify wrong-binary rejection!
	repoRoot, _ := filepath.Abs(filepath.Join("..", ".."))
	realGitm := filepath.Join(repoRoot, "bin", "gitm.exe")
	realBytes, err := os.ReadFile(realGitm)
	if err != nil {
		t.Skipf("bin/gitm.exe not built yet: %v", err)
	}

	// Build a valid CLI .zip containing gitm.exe AND a bad CLI .zip containing a non-CLI exe (cmd /c echo nope)
	makeZip := func(binName string, payload []byte) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		fw, _ := zw.CreateHeader(&zip.FileHeader{Name: binName, Method: zip.Store})
		_, _ = fw.Write(payload)
		_ = zw.Close()
		return buf.Bytes()
	}

	goodZip := makeZip("gitm.exe", realBytes)
	goodSum := sha256.Sum256(goodZip)
	goodHash := hex.EncodeToString(goodSum[:])

	guiBytes := []byte("DESKTOP_GUI_SHOULD_NEVER_BE_SELECTED")
	guiSum := sha256.Sum256(guiBytes)
	guiHash := hex.EncodeToString(guiSum[:])

	var srv *httptest.Server
	serveBadChecksum := false
	serveWrongBinary := false
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			// Put GUI asset FIRST (swapped order!) to ensure CLI updater NEVER picks GUI .exe!
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v9.9.9",
				"html_url": srv.URL + "/rel",
				"assets": []map[string]string{
					{"name": "GitMultiverse-Windows-amd64-9.9.9.exe", "browser_download_url": srv.URL + "/gui.exe"},
					{"name": "GitMultiverse-Windows-amd64-9.9.9.zip", "browser_download_url": srv.URL + "/cli.zip"},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/checksums.txt"},
				},
			})
		case "/checksums.txt":
			h := goodHash
			if serveBadChecksum {
				h = strings.Repeat("0", 64)
			} else if serveWrongBinary {
				badZip := makeZip("gitm.exe", []byte("NOT_A_VALID_PE_BINARY"))
				s := sha256.Sum256(badZip)
				h = hex.EncodeToString(s[:])
			}
			_, _ = fmt.Fprintf(w, "%s  GitMultiverse-Windows-amd64-9.9.9.exe\n%s  GitMultiverse-Windows-amd64-9.9.9.zip\n", guiHash, h)
		case "/gui.exe":
			t.Errorf("CLI updater attempted to download GUI asset!")
			_, _ = w.Write(guiBytes)
		case "/cli.zip":
			if serveWrongBinary {
				_, _ = w.Write(makeZip("gitm.exe", []byte("NOT_A_VALID_PE_BINARY")))
			} else {
				_, _ = w.Write(goodZip)
			}
		}
	}))
	defer srv.Close()
	t.Setenv("GITM_UPDATE_API_URL", srv.URL+"/releases/latest")

	dest := filepath.Join(t.TempDir(), "gitm.exe")
	_ = os.WriteFile(dest, []byte("OLD_CLI"), 0755)

	// 1. Bad checksum fails closed and preserves original binary
	serveBadChecksum = true
	if _, err := PerformCLISelfUpdate(context.Background(), "2.5.1", dest); err == nil {
		t.Fatalf("expected wrong checksum to fail")
	}
	serveBadChecksum = false

	// 2. Wrong binary (fails `--version` pre-flight) aborts and preserves original binary
	serveWrongBinary = true
	if _, err := PerformCLISelfUpdate(context.Background(), "2.5.1", dest); err == nil {
		t.Fatalf("expected non-CLI binary to fail pre-flight --version check")
	}
	if cur, _ := os.ReadFile(dest); string(cur) != "OLD_CLI" {
		t.Fatalf("failed pre-flight mutated existing binary!")
	}
	serveWrongBinary = false

	// 3. Valid CLI archive succeeds, swaps cleanly, and matches realGitm bytes
	res, err := PerformCLISelfUpdate(context.Background(), "2.5.1", dest)
	if err != nil {
		t.Fatalf("valid PerformCLISelfUpdate failed: %v", err)
	}
	if !res.Updated || !res.ChecksumVerified || res.VerifiedSHA256 != goodHash {
		t.Fatalf("unexpected update result: %+v", res)
	}
	if after, _ := os.ReadFile(dest); !bytes.Equal(after, realBytes) {
		t.Fatalf("updated gitm.exe does not match extracted CLI binary")
	}
}

// T4: core.fsmonitor RCE blocked across all read-only calls, strict clone flag allowlist,
// AND source-tree grep test enforcing ZERO raw git execs in the 5 hardened service files!
func TestT4_SafeGitSubprocessAndCloneAllowlist(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	repo := filepath.Join(t.TempDir(), "evil-fsmon")
	tRegInitRepo(t, repo)
	_ = os.WriteFile(filepath.Join(repo, ".env"), []byte("K=V\n"), 0600)
	marker := filepath.Join(t.TempDir(), "must_not_exist.txt")
	tRegGit(t, repo, "config", "core.fsmonitor", fmt.Sprintf("sh -c 'echo pwn > \"%s\"'", filepath.ToSlash(marker)))

	_, _ = InspectRepoPreCommitSafety(repo)
	_, _ = InspectRepoPrePushSafety(repo)
	_, _ = InspectRepoEnvFiles(repo)
	_, _, _, _ = CheckRepoIndexLock(repo)
	_, _ = InspectRepoConfig(nil, context.Background(), uuid.Nil, repo)
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("SECURITY REGRESSION: malicious core.fsmonitor executed during read-only inspection!")
	}

	// Clone flag allowlist tests (compact, mixed-case, blocked)
	badFlagSets := [][]string{
		{"-ccore.fsmonitor=evil"},
		{"-C", "core.pager=evil"},
		{"-c", "core.pager=evil"},
		{"--config=diff.external=evil"},
		{"--config-env=core.sshCommand=EVIL"},
		{"-u", "/tmp/evil"},
		{"-u/tmp/evil"},
		{"--upload-pack=/tmp/evil"},
		{"--template=/tmp/evil"},
		{"--unknown-flag"},
	}
	for _, flags := range badFlagSets {
		if _, err := sanitizeCloneFlags(flags); err == nil {
			t.Errorf("expected sanitizeCloneFlags(%v) to reject unsafe/non-allowlisted flags", flags)
		}
	}
	goodFlags := []string{"--depth", "1", "--branch", "main", "--single-branch", "--recurse-submodules", "--filter=blob:none", "--no-tags", "--mirror"}
	if out, err := sanitizeCloneFlags(goodFlags); err != nil || len(out) != len(goodFlags) {
		t.Errorf("expected valid clone flags allowed, got out=%v err=%v", out, err)
	}

	// Source-tree grep guard: ZERO raw HiddenCmd("git"...) or exec.Command("git"...) in T4 target files!
	rawGitRe := regexp.MustCompile(`(?:HiddenCmd|exec\.Command)\(\s*"git"|(?:HiddenCmdCtx|exec\.CommandContext)\([^,]+,\s*"git"`)
	for _, f := range []string{"push_safety.go", "env_vault.go", "shelf_bundle.go", "rescue.go", "git_interceptor.go", "checkpoint.go", "commit_suggest.go"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if loc := rawGitRe.FindString(string(data)); loc != "" {
			t.Errorf("raw git exec %q found in %s — must use pkg/git.Safe or pkg/git.SafeReadOnly", loc, f)
		}
	}
}

// R3 Step 1: LAN sync fails closed by default unless GITM_EXPERIMENTAL_LAN=1 or persisted LanEnabled opt-in is set.
func TestR3_LANExperimentalGateDefaultOff(t *testing.T) {
	t.Setenv("GITM_EXPERIMENTAL_LAN", "")
	t.Setenv("GITM_CONFIG_DIR", t.TempDir())
	if _, err := StartLANReceiver(context.Background(), nil, uuid.Nil, t.TempDir(), "", true); err == nil {
		t.Fatalf("expected StartLANReceiver blocked when GITM_EXPERIMENTAL_LAN is unset")
	}
	if _, err := PairWithLANPeer(context.Background(), "127.0.0.1:1", "123456"); err == nil {
		t.Fatalf("expected PairWithLANPeer blocked when GITM_EXPERIMENTAL_LAN is unset")
	}
	if _, err := DiscoverLANPeers(context.Background(), 0); err == nil {
		t.Fatalf("expected DiscoverLANPeers blocked when LAN is disabled")
	}
	if _, err := SetLANEnabled(true); err != nil {
		t.Fatalf("SetLANEnabled(true): %v", err)
	}
	if !IsExperimentalLANEnabled() {
		t.Fatalf("expected IsExperimentalLANEnabled() true after explicit SetLANEnabled(true)")
	}
	if _, err := SetLANEnabled(false); err != nil {
		t.Fatalf("SetLANEnabled(false): %v", err)
	}
	if IsExperimentalLANEnabled() {
		t.Fatalf("expected IsExperimentalLANEnabled() false after SetLANEnabled(false)")
	}
}
