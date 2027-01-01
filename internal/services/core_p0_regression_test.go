package services

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"golang.org/x/crypto/ssh"
)

func TestR1_Argon2idBackupFormatAndLegacyDecrypt(t *testing.T) {
	plain := []byte(`{"accounts":[{"name":"personal"}]}`)
	enc, err := encrypt(plain, "StrongPassphrase!123")
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	if !bytes.HasPrefix(enc, []byte(backupMagicV4)) {
		t.Fatalf("expected GMV4 Argon2id backup header, got %q", string(enc[:4]))
	}
	dec, err := decrypt(enc, "StrongPassphrase!123")
	if err != nil {
		t.Fatalf("decrypt(GMV4) failed: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatalf("GMV4 decrypted mismatch: got %q", string(dec))
	}
	if _, err := decrypt(enc, "WrongPassphrase"); err == nil {
		t.Fatalf("expected wrong passphrase to fail closed")
	}
}

func TestR2_VaultV2WholeFileMACNoDowngradePQDefaultAndEnvRunGuard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(home, ".config", "gitmultiverse"))

	// Create a classical SSH keypair in ~/.ssh to verify PQ-only default does NOT auto-enroll it
	sshDir := filepath.Join(home, ".ssh")
	_ = os.MkdirAll(sshDir, 0700)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sshPub, _ := ssh.NewPublicKey(pub)
	pemBlock, _ := ssh.MarshalPrivateKey(priv, "local-ssh")
	_ = os.WriteFile(filepath.Join(sshDir, "id_ed25519"), pem.EncodeToMemory(pemBlock), 0600)
	_ = os.WriteFile(filepath.Join(sshDir, "id_ed25519.pub"), ssh.MarshalAuthorizedKey(sshPub), 0644)

	repoDir := filepath.Join(home, "r2-vault")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)
	envPath := filepath.Join(repoDir, ".env")
	_ = os.WriteFile(envPath, []byte("DB_PASS=secret_one\nAPI_KEY=secret_two\n"), 0600)

	res, err := LockEnvFile(repoDir, envPath, "", nil, false)
	if err != nil {
		t.Fatalf("LockEnvFile v2 failed: %v", err)
	}
	// 1. PQ-only default: classical ~/.ssh/id_ed25519.pub must NOT be silently enrolled!
	if res.RecipientCount != 1 {
		t.Fatalf("expected strictly 1 PQ recipient by default (no silent classical SSH downgrade), got %d: %v", res.RecipientCount, res.Recipients)
	}
	if res.CryptoMode != "pq-only" {
		t.Fatalf("expected PQ-only recipient mode by default, got %q", res.CryptoMode)
	}
	vaultRaw, _ := os.ReadFile(res.VaultFile)
	vaultStr := string(vaultRaw)
	if !strings.Contains(vaultStr, envVaultVersion2Header) || !strings.Contains(vaultStr, envVaultMACPrefix) || !strings.Contains(vaultStr, envEncValueV2Prefix) {
		t.Fatalf("expected VER=2 + MAC + enc:v2: headers in vault:\n%s", vaultStr)
	}

	// 2. Tamper test A: deleting a variable line breaks whole-file MAC -> fail closed!
	tamperDeleted := filepath.Join(repoDir, ".env.del.gitm")
	lines := strings.Split(vaultStr, "\n")
	var withoutAPI []string
	for _, ln := range lines {
		if strings.HasPrefix(ln, "API_KEY=") {
			continue
		}
		withoutAPI = append(withoutAPI, ln)
	}
	_ = os.WriteFile(tamperDeleted, []byte(strings.Join(withoutAPI, "\n")), 0600)
	if _, _, _, err := DecryptVaultEntries(tamperDeleted, nil); err == nil {
		t.Fatalf("expected deleting a line from VER=2 vault to fail whole-file MAC check")
	}

	// 3. Tamper test B: injecting plaintext NODE_OPTIONS=... must fail closed in BOTH DecryptVaultEntries AND RunWithVaultEnv!
	tamperPlain := filepath.Join(repoDir, ".env.inject.gitm")
	_ = os.WriteFile(tamperPlain, []byte(vaultStr+"\nNODE_OPTIONS=--require=/tmp/evil.js\n"), 0600)
	if _, _, _, err := DecryptVaultEntries(tamperPlain, nil); err == nil {
		t.Fatalf("expected plaintext injection in .env.gitm to fail closed")
	}
	if _, err := RunWithVaultEnv(context.Background(), tamperPlain, []string{"echo", "hi"}, false, nil); err == nil {
		t.Fatalf("expected RunWithVaultEnv on tampered .env.gitm to fail closed (never fall back to plaintext!)")
	}

	// 4. Dangerous env variable guard in RunWithVaultEnv (even when legitimately encrypted)
	dangerEnv := filepath.Join(repoDir, ".env.danger")
	_ = os.WriteFile(dangerEnv, []byte("LD_PRELOAD=/tmp/evil.so\nNODE_OPTIONS=--inspect\nSAFE=1\n"), 0600)
	dangerRes, err := LockEnvFile(repoDir, dangerEnv, "", nil, false)
	if err != nil {
		t.Fatalf("lock danger env failed: %v", err)
	}
	code, err := RunWithVaultEnv(context.Background(), dangerRes.VaultFile, []string{"echo", "hi"}, false, nil)
	if err == nil || code != 3 {
		t.Fatalf("expected RunWithVaultEnv to block LD_PRELOAD/NODE_OPTIONS with exit 3, got code=%d err=%v", code, err)
	}

	// 5. Security-relevant metadata headers are authenticated before values are decrypted.
	for i, headerPrefix := range []string{envVaultRecipSpecPref, envVaultFmtPrefix} {
		lines := strings.Split(vaultStr, "\n")
		changed := false
		for lineIndex := range lines {
			if strings.HasPrefix(lines[lineIndex], headerPrefix) {
				lines[lineIndex] = headerPrefix + "tampered"
				changed = true
				break
			}
		}
		if !changed {
			t.Fatalf("expected %s header in generated V2 vault", headerPrefix)
		}
		tamperedHeaderPath := filepath.Join(repoDir, "metadata-header-tamper-"+string(rune('a'+i))+".gitm")
		if err := os.WriteFile(tamperedHeaderPath, []byte(strings.Join(lines, "\n")), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, _, tamperErr := DecryptVaultEntries(tamperedHeaderPath, nil); tamperErr == nil || !strings.Contains(tamperErr.Error(), "whole-file MAC") {
			t.Fatalf("expected tampered %s header to fail whole-file MAC verification, got: %v", headerPrefix, tamperErr)
		}
	}

	// 6. DEK slot cap (>16 slots refused)
	excessSlots := strings.Repeat("AAAA|", 17) + "AAAA"
	if _, err := unwrapDEKWithAge(excessSlots, nil); err == nil || !strings.Contains(err.Error(), "max 16") {
		t.Fatalf("expected >16 DEK slots to be refused cleanly, got: %v", err)
	}
}

func TestR2_VaultCryptoModeClassification(t *testing.T) {
	hybridID, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	sshSpec := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
	hybridSpec := hybridID.Recipient().String()

	tests := []struct {
		name  string
		specs []string
		want  string
	}{
		{name: "hybrid only", specs: []string{hybridSpec}, want: "pq-only"},
		{name: "hybrid plus ssh", specs: []string{hybridSpec, sshSpec}, want: "mixed-pq-non-pq"},
		{name: "ssh only", specs: []string{sshSpec}, want: "non-pq-only"},
		{name: "legacy metadata missing", specs: nil, want: "unknown"},
		{name: "unrecognized recipient", specs: []string{"recipient-format-not-recognized"}, want: "unknown"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyVaultCryptoMode(tc.specs); got != tc.want {
				t.Fatalf("classifyVaultCryptoMode(%v) = %q, want %q", tc.specs, got, tc.want)
			}
		})
	}
}

func TestR4_DiagnosticsRedactsTokensPEMsAndHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	fakePAT := "ghp" + "_" + strings.Repeat("a", 36)
	sample := strings.Join([]string{
		"remote: https://" + fakePAT + "@github.com/org/repo.git",
		"uri: postgres://admin:TopSecretDBPass@db.internal:5432/prod",
		"jwt: eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c",
		"-----BEGIN OPENSSH PRIVATE KEY-----",
		"b3BlbnNzaC1rZXktdjEAAAAABG5vbmU=",
		"-----END OPENSSH PRIVATE KEY-----",
		"path: " + filepath.Join(home, "Projects", "secret-repo"),
	}, "\n")

	sanitized := sanitizeBundleText(sample)
	for _, leaked := range []string{
		fakePAT[:14],
		"TopSecretDBPass",
		"SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV",
		"b3BlbnNzaC1rZXktdjE",
		home,
	} {
		if strings.Contains(sanitized, leaked) {
			t.Fatalf("sanitizeBundleText leaked %q:\n%s", leaked, sanitized)
		}
	}
}

func TestR5_HookNoNoVerifyAndAgentStrictMode(t *testing.T) {
	script := PreCommitHookScript()
	if strings.Contains(script, "--no-verify") {
		t.Fatalf("PreCommitHookScript must not print --no-verify bypass hints:\n%s", script)
	}
	if !strings.Contains(script, "GITM_STRICT") {
		t.Fatalf("PreCommitHookScript must enforce GITM_STRICT=1 when gitm missing")
	}

	// Agent strict mode blocks destructive git commands deterministically
	blocked := []struct {
		sub  string
		args []string
	}{
		{"push", []string{"--force", "origin", "main"}},
		{"push", []string{"-f", "origin", "main"}},
		{"push", []string{"origin", "+HEAD:main"}},
		{"reset", []string{"--hard", "HEAD~1"}},
		{"clean", []string{"-fd"}},
		{"commit", []string{"--amend", "-m", "rewrite"}},
	}
	for _, tc := range blocked {
		if err := CheckAgentStrictCommand(tc.sub, tc.args); err == nil {
			t.Fatalf("expected CheckAgentStrictCommand to block git %s %v", tc.sub, tc.args)
		}
	}
	if err := CheckAgentStrictCommand("push", []string{"origin", "feature"}); err != nil {
		t.Fatalf("expected safe git push to be allowed: %v", err)
	}
	if err := CheckAgentStrictCommand("commit", []string{"-m", "safe"}); err != nil {
		t.Fatalf("expected normal commit to be allowed: %v", err)
	}
}

func TestR6_BackupIncludesPQEnvVaultIdentityCrossMachine(t *testing.T) {
	homeA := t.TempDir()
	t.Setenv("HOME", homeA)
	t.Setenv("USERPROFILE", homeA)
	t.Setenv("APPDATA", filepath.Join(homeA, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(homeA, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(homeA, ".config", "gitmultiverse"))

	repoDir := filepath.Join(homeA, "app")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)
	envFile := filepath.Join(repoDir, ".env")
	_ = os.WriteFile(envFile, []byte("SECRET_TOKEN=cross-machine-pq-ok\n"), 0600)

	lockRes, err := LockEnvFile(repoDir, envFile, "", nil, false)
	if err != nil {
		t.Fatalf("LockEnvFile on machine A failed: %v", err)
	}
	rawID, err := ExportLocalEnvIdentityRaw()
	if err != nil || rawID == "" {
		t.Fatalf("ExportLocalEnvIdentityRaw failed: err=%v", err)
	}

	// Simulate fresh machine B with NO local identity
	homeB := t.TempDir()
	t.Setenv("HOME", homeB)
	t.Setenv("USERPROFILE", homeB)
	t.Setenv("APPDATA", filepath.Join(homeB, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(homeB, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(homeB, ".config", "gitmultiverse"))

	// Without restoring identity, machine B cannot decrypt machine A's vault
	if _, _, _, err := DecryptVaultEntries(lockRes.VaultFile, nil); err == nil {
		t.Fatalf("machine B should not decrypt vault before restoring PQ identity")
	}

	if err := RestoreLocalEnvIdentityRaw(rawID); err != nil {
		t.Fatalf("RestoreLocalEnvIdentityRaw on machine B failed: %v", err)
	}
	entries, _, dek, err := DecryptVaultEntries(lockRes.VaultFile, nil)
	if err != nil {
		t.Fatalf("machine B failed to decrypt vault after restoring PQ identity: %v", err)
	}
	zeroByteSlice(dek)
	found := false
	for _, e := range entries {
		if e.Key == "SECRET_TOKEN" && e.Value == "cross-machine-pq-ok" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected restored PQ identity to decrypt SECRET_TOKEN cleanly")
	}
}

func TestR7_CheckpointsWorktreeIsolatedSelectiveAndBeforeRestore(t *testing.T) {
	base := t.TempDir()
	wtA := filepath.Join(base, "wt-a")
	wtB := filepath.Join(base, "wt-b")
	_ = os.MkdirAll(wtA, 0755)
	runGitTestCmd(t, "", "init", wtA)
	runGitTestCmd(t, wtA, "config", "user.name", "Tester")
	runGitTestCmd(t, wtA, "config", "user.email", "tester@real.dev")

	_ = os.WriteFile(filepath.Join(wtA, "a.txt"), []byte("v1-a\n"), 0644)
	_ = os.WriteFile(filepath.Join(wtA, "b.txt"), []byte("v1-b\n"), 0644)
	runGitTestCmd(t, wtA, "add", ".")
	runGitTestCmd(t, wtA, "commit", "-m", "initial")

	runGitTestCmd(t, wtA, "worktree", "add", "-b", "feat-b", wtB)

	// Save checkpoint in wtA and wtB
	_ = os.WriteFile(filepath.Join(wtA, "a.txt"), []byte("wtA-saved\n"), 0644)
	_ = os.WriteFile(filepath.Join(wtA, "b.txt"), []byte("wtA-b-saved\n"), 0644)
	cpA, err := CreateCheckpoint(wtA, "save-A", false)
	if err != nil {
		t.Fatalf("CreateCheckpoint wtA failed: %v", err)
	}
	if cpA.WorktreeID == "" || !strings.Contains(cpA.Ref, "/"+cpA.WorktreeID+"/") {
		t.Fatalf("expected worktree-namespaced ref, got %+v", cpA)
	}

	_ = os.WriteFile(filepath.Join(wtB, "a.txt"), []byte("wtB-saved\n"), 0644)
	cpB, err := CreateCheckpoint(wtB, "save-B", false)
	if err != nil {
		t.Fatalf("CreateCheckpoint wtB failed: %v", err)
	}
	if cpB.WorktreeID == cpA.WorktreeID {
		t.Fatalf("linked worktrees must receive distinct WorktreeIDs: both %q", cpA.WorktreeID)
	}

	// Listing in wtA must not include wtB's checkpoint
	listA, err := ListCheckpoints(wtA)
	if err != nil {
		t.Fatal(err)
	}
	for _, cp := range listA {
		if cp.ID == cpB.ID {
			t.Fatalf("wtA ListCheckpoints leaked wtB checkpoint %s", cpB.ID)
		}
	}

	// Restoring wtB's checkpoint from wtA must fail closed without --force
	if _, err := RestoreCheckpoint(wtA, cpB.ID); err == nil {
		t.Fatalf("expected cross-worktree restore in wtA using wtB checkpoint to be refused without --force")
	}

	// Mutate both a.txt and b.txt in wtA, then selectively restore ONLY a.txt
	_ = os.WriteFile(filepath.Join(wtA, "a.txt"), []byte("wtA-broken\n"), 0644)
	_ = os.WriteFile(filepath.Join(wtA, "b.txt"), []byte("wtA-b-keep\n"), 0644)

	diffOut, err := DiffCheckpoint(wtA, cpA.ID)
	if err != nil || !strings.Contains(diffOut, "wtA-broken") {
		t.Fatalf("DiffCheckpoint failed: err=%v out=%s", err, diffOut)
	}

	selRes, err := RestoreCheckpointWithOptions(wtA, cpA.ID, CheckpointRestoreOptions{Paths: []string{"a.txt"}})
	if err != nil {
		t.Fatalf("selective restore failed: %v", err)
	}
	if selRes.SafetyUndoRef == "" {
		t.Fatalf("expected automatic before-restore safety checkpoint ID")
	}
	gotA, _ := os.ReadFile(filepath.Join(wtA, "a.txt"))
	gotB, _ := os.ReadFile(filepath.Join(wtA, "b.txt"))
	if strings.TrimSpace(string(gotA)) != "wtA-saved" {
		t.Fatalf("a.txt not restored selectively: %q", string(gotA))
	}
	if strings.TrimSpace(string(gotB)) != "wtA-b-keep" {
		t.Fatalf("b.txt was unexpectedly modified during selective restore of a.txt: %q", string(gotB))
	}

	// Verify BeforeRestore flag is properly parsed as true on the undo backup checkpoint
	listAfter, _ := ListCheckpoints(wtA)
	foundBeforeRestore := false
	for _, cp := range listAfter {
		if cp.ID == selRes.SafetyUndoRef && cp.BeforeRestore {
			foundBeforeRestore = true
		}
	}
	if !foundBeforeRestore {
		t.Fatalf("expected automatic safety undo checkpoint %s to have BeforeRestore=true", selRes.SafetyUndoRef)
	}
}

func TestR8_ConflictMarkersAndInProgressMergeBlockedNoMarkdownFP(t *testing.T) {
	repoDir := t.TempDir()
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "user.name", "Tester")
	runGitTestCmd(t, repoDir, "config", "user.email", "tester@real.dev")

	// 1. Markdown file with lone ======= underline must NOT false-positive!
	mdPath := filepath.Join(repoDir, "README.md")
	_ = os.WriteFile(mdPath, []byte("Project Title\n=======\n\nAll good.\n"), 0644)
	runGitTestCmd(t, repoDir, "add", "README.md")
	if markers, err := FindStagedConflictMarkers(repoDir, false); err != nil || len(markers) != 0 {
		t.Fatalf("Markdown ======= underline caused false positive: err=%v markers=%+v", err, markers)
	}
	runGitTestCmd(t, repoDir, "commit", "-m", "initial")

	// 2. Real merge conflict leaves MERGE_HEAD + unmerged paths + markers
	runGitTestCmd(t, repoDir, "checkout", "-b", "branch-a")
	_ = os.WriteFile(filepath.Join(repoDir, "conflict.txt"), []byte("from-a\n"), 0644)
	runGitTestCmd(t, repoDir, "add", "conflict.txt")
	runGitTestCmd(t, repoDir, "commit", "-m", "a")

	runGitTestCmd(t, repoDir, "checkout", "-")
	_ = os.WriteFile(filepath.Join(repoDir, "conflict.txt"), []byte("from-main\n"), 0644)
	runGitTestCmd(t, repoDir, "add", "conflict.txt")
	runGitTestCmd(t, repoDir, "commit", "-m", "main")

	// Trigger merge conflict (expected non-zero exit)
	_ = pkgGit.Safe(repoDir, "merge", "branch-a").Run()

	opState, err := InspectRepoOpState(repoDir)
	if err != nil {
		t.Fatalf("InspectRepoOpState failed: %v", err)
	}
	if !opState.InMerge || len(opState.UnmergedPaths) == 0 {
		t.Fatalf("expected InMerge=true and unmerged paths, got %+v", opState)
	}

	// Stage the conflicted file STILL containing <<<<<<< markers
	runGitTestCmd(t, repoDir, "add", "conflict.txt")
	markers, err := FindStagedConflictMarkers(repoDir, false)
	if err != nil || len(markers) == 0 {
		t.Fatalf("expected conflict markers to be detected after git add of unresolved file, got err=%v markers=%+v", err, markers)
	}
}

func TestR9_EnvLockPreservesTeammatesByteIdenticalAndRejectsNonDotEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(home, ".config", "gitmultiverse"))

	repoDir := filepath.Join(home, "env-r9")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)

	// 1. Non-dotenv files (*.tfvars, *.json, *.yaml) must be refused with seal guidance
	tfvars := filepath.Join(repoDir, "secrets.tfvars")
	_ = os.WriteFile(tfvars, []byte("db_pass = \"abc\"\n"), 0600)
	if _, err := LockEnvFile(repoDir, tfvars, "", nil, false); err == nil || !strings.Contains(err.Error(), "gitm env seal") {
		t.Fatalf("expected LockEnvFile to refuse .tfvars with 'gitm env seal' guidance, got: %v", err)
	}

	// 2. Byte-identical golden round-trip: UTF-8 BOM + CRLF + inner LF PEM + single quotes + EMPTY= + comments
	golden := "\xef\xbb\xbf# Header comment\r\nexport API_KEY=\"secret_123\" # inline note\r\nPEM_KEY=\"-----BEGIN KEY-----\nLINE1\nLINE2\n-----END KEY-----\"\r\nSINGLE='raw $literal value'\r\nEMPTY=\r\n"
	envPath := filepath.Join(repoDir, ".env")
	_ = os.WriteFile(envPath, []byte(golden), 0600)

	teammateID, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	teammatePub := teammateID.Recipient().String()

	res1, err := LockEnvFile(repoDir, envPath, "", []string{teammatePub}, false)
	if err != nil {
		t.Fatalf("initial LockEnvFile with teammate failed: %v", err)
	}

	// 3. Re-lock and rotate WITHOUT --to must PRESERVE teammate!
	res2, err := LockEnvFile(repoDir, envPath, res1.VaultFile, nil, false)
	if err != nil {
		t.Fatalf("re-lock failed: %v", err)
	}
	specsAfterLock, _ := ReadVaultRecipientSpecs(res2.VaultFile)
	hasTeammate := false
	for _, s := range specsAfterLock {
		if s == teammatePub {
			hasTeammate = true
		}
	}
	if !hasTeammate {
		t.Fatalf("re-lock silently evicted teammate %s! remaining=%v", teammatePub, specsAfterLock)
	}

	resRot, err := RotateEnvFile(repoDir, res2.VaultFile, nil, true, nil)
	if err != nil {
		t.Fatalf("RotateEnvFile failed: %v", err)
	}
	specsAfterRot, _ := ReadVaultRecipientSpecs(resRot.VaultFile)
	hasTeammate = false
	for _, s := range specsAfterRot {
		if s == teammatePub {
			hasTeammate = true
		}
	}
	if !hasTeammate {
		t.Fatalf("RotateEnvFile silently evicted teammate %s! remaining=%v", teammatePub, specsAfterRot)
	}

	// Explicit --remove must remove teammate and report RemovedRecipients
	resRem, err := RotateEnvFileWithOptions(repoDir, resRot.VaultFile, EnvLockOptions{
		RemoveRecipients: []string{teammatePub},
		IncludeLocal:     true,
	})
	if err != nil {
		t.Fatalf("RotateEnvFileWithOptions --remove failed: %v", err)
	}
	if len(resRem.RemovedRecipients) == 0 {
		t.Fatalf("expected RemovedRecipients to list evicted teammate")
	}

	// Unlock must be 100% byte-identical to golden!
	outPlain := filepath.Join(repoDir, ".env.unlocked")
	if _, _, err := UnlockEnvFile(resRem.VaultFile, outPlain, true, nil); err != nil {
		t.Fatalf("UnlockEnvFile failed: %v", err)
	}
	gotBytes, _ := os.ReadFile(outPlain)
	if string(gotBytes) != golden {
		t.Fatalf("round-trip NOT byte-identical!\nwant: %q\ngot:  %q", golden, string(gotBytes))
	}
}

func TestR10_AtomicAccountSwitchUnsetsStaleSigningAndSSHConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sshDir := filepath.Join(home, ".ssh")
	_ = os.MkdirAll(sshDir, 0700)

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sshPub, _ := ssh.NewPublicKey(pub)
	pubStr := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
	pemBlock, _ := ssh.MarshalPrivateKey(priv, "acct-a")
	_ = os.WriteFile(filepath.Join(sshDir, "id_acct_a"), pem.EncodeToMemory(pemBlock), 0600)

	repoDir := filepath.Join(home, "switch-r10")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)

	accA := &models.Account{
		Name:        "work-signed",
		DisplayName: "Work Signed",
		Email:       "work@corp.dev",
		Username:    "workuser",
		Provider:    "github",
		SSHKey:      &models.SSHKey{Name: "id_acct_a", PublicKey: pubStr},
	}
	accB := &models.Account{
		Name:        "personal-plain",
		DisplayName: "Personal Plain",
		Email:       "me@personal.dev",
		Username:    "",
		Provider:    "github",
	}

	if _, _, err := ApplyAccountToRepoConfig(repoDir, accA, "--local"); err != nil {
		t.Fatalf("apply accA failed: %v", err)
	}
	if _, _, err := ApplyAccountToRepoConfig(repoDir, accB, "--local"); err != nil {
		t.Fatalf("apply accB failed: %v", err)
	}

	out, _ := pkgGit.SafeReadOnly(repoDir, "config", "--local", "--list").Output()
	cfgText := string(out)
	for _, staleKey := range []string{"user.signingkey=", "gpg.format=", "commit.gpgsign=", "core.sshcommand=", "credential.username="} {
		if strings.Contains(strings.ToLower(cfgText), staleKey) {
			t.Fatalf("stale key %q leaked from accA after switching to accB:\n%s", staleKey, cfgText)
		}
	}
	if !strings.Contains(cfgText, "user.email=me@personal.dev") {
		t.Fatalf("expected accB user.email in local config:\n%s", cfgText)
	}
}

func TestR11_ProviderHostsSSHMarkersAndPowerShellProfileClean(t *testing.T) {
	// 1. providerToHosts("other") must never return all 4 major providers
	if hosts := providerToHosts("other"); len(hosts) != 0 {
		t.Fatalf("providerToHosts('other') returned %v; want empty", hosts)
	}
	if hosts := providerToHosts("unknown-provider", "git.internal.corp"); len(hosts) != 1 || hosts[0] != "git.internal.corp" {
		t.Fatalf("providerToHosts('unknown', 'git.internal.corp') = %v", hosts)
	}
	if hosts := providerToHosts("github"); len(hosts) != 1 || hosts[0] != "github.com" {
		t.Fatalf("providerToHosts('github') = %v", hosts)
	}

	// 2. removeSSHConfigEntry must preserve hand-written SSH blocks referencing the same key
	sshDir := t.TempDir()
	sshCfg := `# My personal manual block
Host my-bastion
  HostName bastion.example.net
  User ops
  IdentityFile ~/.ssh/id_shared

# BEGIN GitMultiverse: github.com-work
Host github.com-work
  HostName github.com
  User git
  IdentityFile ~/.ssh/id_shared
  IdentitiesOnly yes
# END GitMultiverse: github.com-work
`
	cfgPath := filepath.Join(sshDir, "config")
	_ = os.WriteFile(cfgPath, []byte(sshCfg), 0600)
	removeSSHConfigEntry(sshDir, "id_shared")
	afterBytes, _ := os.ReadFile(cfgPath)
	after := string(afterBytes)
	if !strings.Contains(after, "Host my-bastion") {
		t.Fatalf("removeSSHConfigEntry deleted hand-written SSH block!\n%s", after)
	}
	if strings.Contains(after, "Host github.com-work") {
		t.Fatalf("removeSSHConfigEntry failed to delete GitMultiverse-managed block!\n%s", after)
	}

	// 3. cleanPowerShellProfile must NOT leave dangling closing braces
	psProfile := filepath.Join(t.TempDir(), "Microsoft.PowerShell_profile.ps1")
	psContent := `$env:EDITOR = "code"

# GitMultiverse prompt integration
function prompt {
    $gm = & gitm prompt --shell pwsh 2>$null
    "$gm PS $($executionContext.SessionState.Path.CurrentLocation)> "
}

Write-Host "Profile ready"
`
	_ = os.WriteFile(psProfile, []byte(psContent), 0644)
	if !cleanPowerShellProfile(psProfile) {
		t.Fatalf("cleanPowerShellProfile returned false")
	}
	cleanedPSBytes, _ := os.ReadFile(psProfile)
	cleanedPS := string(cleanedPSBytes)
	if strings.Contains(cleanedPS, "}") || strings.Contains(cleanedPS, "gitm prompt") {
		t.Fatalf("cleanPowerShellProfile left dangling brace or gitm snippet:\n%s", cleanedPS)
	}
	if !strings.Contains(cleanedPS, `Write-Host "Profile ready"`) {
		t.Fatalf("cleanPowerShellProfile removed unrelated user lines:\n%s", cleanedPS)
	}
	if runtime.GOOS == "windows" {
		if pwsh, err := exec.LookPath("pwsh"); err == nil {
			checkScript := `$errs = $null; [System.Management.Automation.Language.Parser]::ParseFile('` + strings.ReplaceAll(psProfile, `'`, `''`) + `', [ref]$null, [ref]$errs) | Out-Null; if ($errs.Count -gt 0) { $errs | ForEach-Object { Write-Error $_.Message }; exit 1 }`
			checkCmd := exec.Command(pwsh, "-NoProfile", "-Command", checkScript)
			if out, err := checkCmd.CombinedOutput(); err != nil {
				t.Fatalf("PowerShell AST syntax validation failed on cleaned profile: %v\n%s\nProfile:\n%s", err, string(out), cleanedPS)
			}
		}
	}
}

func TestR12_EnvShareSecureContextUnfurlersConcurrencyAndCLIFetch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Over LAN without GITM_EXPERIMENTAL_LAN=1 must fail closed
	t.Setenv("GITM_EXPERIMENTAL_LAN", "")
	t.Setenv("GITM_CONFIG_DIR", t.TempDir())
	if _, err := StartBotProofShareServerWithOptions(ctx, []byte("A=1\n"), EnvShareOptions{
		MaxViews: 1, TTL: time.Minute, LoopbackOnly: false, UseTLS: true,
	}); err == nil {
		t.Fatalf("expected LAN env share to fail closed without GITM_EXPERIMENTAL_LAN=1")
	}

	// 2. Over LAN with GITM_EXPERIMENTAL_LAN=1 and plain HTTP (no --insecure-lan) must refuse
	t.Setenv("GITM_EXPERIMENTAL_LAN", "1")
	if _, err := StartBotProofShareServerWithOptions(ctx, []byte("A=1\n"), EnvShareOptions{
		MaxViews: 1, TTL: time.Minute, LoopbackOnly: false, UseTLS: false, InsecureLAN: false,
	}); err == nil {
		t.Fatalf("expected plain HTTP LAN env share without --insecure-lan to be refused")
	}

	// 3. Ephemeral HTTPS + SPKI pin + CLI fetch works end-to-end
	sessTLS, err := StartBotProofShareServerWithOptions(ctx, []byte("TOP_SECRET=ephemeral_tls_42\n"), EnvShareOptions{
		MaxViews: 1, TTL: time.Minute, LoopbackOnly: true, UseTLS: true,
	})
	if err != nil {
		t.Fatalf("StartBotProofShareServerWithOptions HTTPS failed: %v", err)
	}
	defer func() { _ = sessTLS.Close() }()
	if sessTLS.SPKIPin == "" || !strings.HasPrefix(sessTLS.URL, "https://") {
		t.Fatalf("expected HTTPS URL and SPKIPin, got url=%q pin=%q", sessTLS.URL, sessTLS.SPKIPin)
	}
	// Wrong pin must fail closed without burning view
	if _, err := FetchBotProofShareURL(ctx, sessTLS.URL, "sha256/wrongpin"); err == nil {
		t.Fatalf("expected wrong SPKI pin to fail closed")
	}
	if sessTLS.ViewsUsed() != 0 {
		t.Fatalf("wrong pin burned a view!")
	}
	plain, err := FetchBotProofShareURL(ctx, sessTLS.URL, sessTLS.SPKIPin)
	if err != nil {
		t.Fatalf("FetchBotProofShareURL with valid SPKI pin failed: %v", err)
	}
	if string(plain) != "TOP_SECRET=ephemeral_tls_42\n" {
		t.Fatalf("decrypted share payload mismatch: %q", string(plain))
	}

	// 4. 50 concurrent reveals on a 1-view link: EXACTLY ONE succeeds, unfurler bots get 403
	sessConc, err := StartBotProofShareServer(ctx, []byte("CONC=1\n"), 1, time.Minute, true)
	if err != nil {
		t.Fatalf("StartBotProofShareServer failed: %v", err)
	}
	defer func() { _ = sessConc.Close() }()
	baseURL := strings.Split(sessConc.URL, "#")[0]

	// HTML checks crypto.subtle BEFORE fetch('/reveal')
	getResp, err := http.Get(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	htmlBuf := new(bytes.Buffer)
	_, _ = htmlBuf.ReadFrom(getResp.Body)
	_ = getResp.Body.Close()
	if !strings.Contains(htmlBuf.String(), "window.crypto.subtle") {
		t.Fatalf("share HTML must check window.crypto.subtle before calling POST /reveal")
	}

	// Slackbot POST /reveal even with reveal token must get 403 without burning view
	botReq, _ := http.NewRequest(http.MethodPost, baseURL+"/reveal", nil)
	botReq.Header.Set("User-Agent", "Slackbot-LinkExpanding 1.0")
	botReq.Header.Set("X-GitM-Reveal", sessConc.RevealToken)
	botResp, err := http.DefaultClient.Do(botReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = botResp.Body.Close()
	if botResp.StatusCode != http.StatusForbidden || sessConc.ViewsUsed() != 0 {
		t.Fatalf("expected Slackbot 403 & 0 views used, got status=%d views=%d", botResp.StatusCode, sessConc.ViewsUsed())
	}

	var okCount atomic.Int32
	var wg sync.WaitGroup
	startCh := make(chan struct{})
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			req, _ := http.NewRequest(http.MethodPost, baseURL+"/reveal", nil)
			req.Header.Set("X-GitM-Reveal", sessConc.RevealToken)
			resp, rErr := http.DefaultClient.Do(req)
			if rErr != nil {
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				okCount.Add(1)
			}
		}()
	}
	close(startCh)
	wg.Wait()
	if okCount.Load() != 1 {
		t.Fatalf("expected EXACTLY 1 successful reveal out of 50 concurrent POSTs, got %d", okCount.Load())
	}
}

func TestR14_RemoteHostHandlingPreservesProvidersAndCustomAliases(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sshDir := filepath.Join(home, ".ssh")
	_ = os.MkdirAll(sshDir, 0700)
	_ = os.WriteFile(filepath.Join(sshDir, "config"), []byte(`
Host my-corp-alias
  HostName git.internal.corp
  User git
  IdentityFile ~/.ssh/id_corp
`), 0600)

	cases := []struct {
		in   string
		want string
	}{
		{"git@gitlab.com:team/app.git", "https://gitlab.com/team/app.git"},
		{"git@bitbucket.org:org/repo.git", "https://bitbucket.org/org/repo.git"},
		{"git@github.com-work:org/proj.git", "https://github.com/org/proj.git"},
		{"git@my-corp-alias:sec/tool.git", "https://git.internal.corp/sec/tool.git"},
	}
	for _, tc := range cases {
		got, err := RewriteRemoteToHTTPS(tc.in, "github.com")
		if err != nil {
			t.Fatalf("RewriteRemoteToHTTPS(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("RewriteRemoteToHTTPS(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Custom ~/.ssh/config Host alias must be kept untouched by RewriteRemoteToSSH
	gotSSH, err := RewriteRemoteToSSH("git@my-corp-alias:sec/tool.git", "github.com-work")
	if err != nil {
		t.Fatalf("RewriteRemoteToSSH custom alias error: %v", err)
	}
	if gotSSH != "git@my-corp-alias:sec/tool.git" {
		t.Fatalf("RewriteRemoteToSSH clobbered custom SSH alias: got %q", gotSSH)
	}
}

func TestR17_LargeUntrackedFileNoOOMInDiffPreview(t *testing.T) {
	repoDir := t.TempDir()
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "user.name", "Tester")
	runGitTestCmd(t, repoDir, "config", "user.email", "tester@real.dev")

	// Create a 300 MB sparse untracked file
	bigPath := filepath.Join(repoDir, "huge.bin")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(300 * 1024 * 1024); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	var memBefore, memAfter runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&memBefore)

	preview, err := GetRepoFileDiff(repoDir, "huge.bin", false)
	if err != nil {
		t.Fatalf("GetRepoFileDiff on 300 MB sparse file failed: %v", err)
	}
	runtime.ReadMemStats(&memAfter)

	if !strings.Contains(strings.ToLower(preview), "large file") || !strings.Contains(preview, "not previewed") {
		t.Fatalf("expected large-file metadata notice, got %q", preview)
	}
	if memAfter.TotalAlloc-memBefore.TotalAlloc > 32*1024*1024 {
		t.Fatalf("excessive allocation reading 300 MB untracked file: %d bytes", memAfter.TotalAlloc-memBefore.TotalAlloc)
	}
}

func TestP1_13_CleanRepoInheritingGlobalIdentityHasZeroPlaceholderIssues(t *testing.T) {
	if isPlaceholderName("") {
		t.Fatalf("isPlaceholderName(\"\") must be false")
	}
	if isPlaceholderEmail("") {
		t.Fatalf("isPlaceholderEmail(\"\") must be false")
	}
	if !isPlaceholderName("Your Name") || !isPlaceholderEmail("you@example.com") {
		t.Fatalf("known placeholders must still be detected")
	}
	if !isMissingOrPlaceholderGitIdentity("", "") {
		t.Fatalf("empty effective identity must still be flagged by isMissingOrPlaceholderGitIdentity")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	runGitTestCmd(t, "", "config", "--global", "user.name", "Real Developer")
	runGitTestCmd(t, "", "config", "--global", "user.email", "dev@real-company.org")

	repoDir := filepath.Join(home, "clean-repo")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)

	insp, err := InspectRepoConfig(nil, context.Background(), models.Account{}.ID, repoDir)
	if err != nil {
		t.Fatalf("InspectRepoConfig failed: %v", err)
	}
	for _, iss := range insp.Issues {
		if iss.ID == "local-placeholder-override" || iss.Severity == "critical" {
			t.Fatalf("clean repo inheriting valid global identity produced false critical/placeholder issue: %+v", iss)
		}
	}
}

func FuzzValidateUntrustedArchivePath(f *testing.F) {
	f.Add("src/main.go")
	f.Add("../escape.txt")
	f.Add(".git/hooks/pre-commit")
	f.Add(".git /hooks/evil")
	f.Add(".git../config")
	f.Add("GIT~1/config")
	f.Add("file.txt:Zone.Identifier")
	f.Add(`\\server\share\evil`)
	f.Fuzz(func(t *testing.T, path string) {
		cleaned, err := ValidateUntrustedArchivePath(path)
		if err != nil {
			return
		}
		if strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, ":") {
			t.Fatalf("ValidateUntrustedArchivePath allowed dangerous path %q -> %q", path, cleaned)
		}
		for _, seg := range strings.Split(cleaned, "/") {
			if seg == ".." {
				t.Fatalf("ValidateUntrustedArchivePath allowed traversal segment %q -> %q", path, cleaned)
			}
			low := strings.ToLower(strings.TrimRight(seg, " ."))
			if low == ".git" {
				t.Fatalf("ValidateUntrustedArchivePath allowed .git segment %q -> %q", path, cleaned)
			}
		}
	})
}

func FuzzSanitizeBundleText(f *testing.F) {
	f.Add("https://" + "ghp" + "_" + strings.Repeat("a", 36) + "@github.com/org/repo.git")
	f.Add("postgres://user:pass@host:5432/db")
	f.Add("-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----")
	f.Fuzz(func(t *testing.T, input string) {
		_ = sanitizeBundleText(input)
	})
}
