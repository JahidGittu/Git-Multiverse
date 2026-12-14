package services

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestParseDotEnv_MultilineAndFidelity(t *testing.T) {
	raw := "# Header comment\r\nexport API_KEY=\"secret_123\" # inline note\r\nPEM_KEY=\"-----BEGIN KEY-----\nLINE1\nLINE2\n-----END KEY-----\"\r\nSINGLE='raw $literal value'\r\nEMPTY=\r\n"
	entries, eol, err := ParseDotEnv([]byte(raw))
	if err != nil {
		t.Fatalf("ParseDotEnv failed: %v", err)
	}
	if eol != "\r\n" {
		t.Fatalf("expected CRLF detection, got %q", eol)
	}
	got := map[string]EnvEntry{}
	for _, e := range entries {
		if e.Kind == "var" {
			got[e.Key] = e
		}
	}
	if got["API_KEY"].Value != "secret_123" || !got["API_KEY"].HasExport || got["API_KEY"].InlineComment != "# inline note" {
		t.Fatalf("API_KEY parse mismatch: %+v", got["API_KEY"])
	}
	if !strings.Contains(got["PEM_KEY"].Value, "\nLINE1\nLINE2\n") {
		t.Fatalf("multiline PEM value corrupted: %q", got["PEM_KEY"].Value)
	}
	if got["SINGLE"].Value != "raw $literal value" {
		t.Fatalf("single quote parse mismatch: %q", got["SINGLE"].Value)
	}
	ser := SerializeDotEnv(entries, eol)
	reparsed, _, err := ParseDotEnv([]byte(ser))
	if err != nil {
		t.Fatalf("reparse failed: %v", err)
	}
	if len(reparsed) != len(entries) {
		t.Fatalf("round-trip entry count mismatch: %d vs %d", len(reparsed), len(entries))
	}
}

func TestEnvVault_LockUnlockRotateRunAndPushSafety(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	repoDir := filepath.Join(tmpHome, "Projects", "env-demo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "user.name", "Env Tester")
	runGitTestCmd(t, repoDir, "config", "user.email", "env@real.dev")

	plainPath := filepath.Join(repoDir, ".env")
	plainBody := "DB_PASS=super-secret-value\nSTRIPE_KEY=demo_vault_token_value_12345\n"
	if err := os.WriteFile(plainPath, []byte(plainBody), 0600); err != nil {
		t.Fatal(err)
	}

	// Lock .env -> .env.gitm + .gitignore
	res, err := LockEnvFile(repoDir, ".env", "", nil, true)
	if err != nil {
		t.Fatalf("LockEnvFile failed: %v", err)
	}
	if res.VarCount != 2 || !res.GitignoreAdded {
		t.Fatalf("unexpected lock result: %+v", res)
	}
	vaultBytes, err := os.ReadFile(res.VaultFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(vaultBytes), "super-secret-value") || strings.Contains(string(vaultBytes), "demo_vault_token") {
		t.Fatalf("plaintext leaked inside .env.gitm:\n%s", string(vaultBytes))
	}
	if !IsVerifiedEncryptedVaultContent(vaultBytes) {
		t.Fatalf("expected .env.gitm to pass IsVerifiedEncryptedVaultContent")
	}

	// Encrypted .env.gitm must pass pre-commit safety cleanly, while fake plaintext .env.gitm must BLOCK
	runGitTestCmd(t, repoDir, "add", ".env.gitm", ".gitignore")
	safety, err := InspectRepoPreCommitSafety(repoDir)
	if err != nil {
		t.Fatalf("InspectRepoPreCommitSafety: %v", err)
	}
	if len(safety.EnvFiles) != 0 || len(safety.SecretFindings) != 0 {
		t.Fatalf("expected valid encrypted .env.gitm to pass safety cleanly, got %+v", safety)
	}

	// Fake unencrypted secret inside .env.gitm force-staged -> must still be flagged sensitive!
	fakeVault := filepath.Join(repoDir, ".env.fake.gitm")
	_ = os.WriteFile(fakeVault, []byte("DB_PASS=plaintext_leak\n"), 0600)
	runGitTestCmd(t, repoDir, "add", "-f", ".env.fake.gitm")
	fakeSafety, _ := InspectRepoPreCommitSafety(repoDir)
	if len(fakeSafety.EnvFiles) == 0 {
		t.Fatalf("expected fake unencrypted .env.fake.gitm to be flagged sensitive!")
	}
	runGitTestCmd(t, repoDir, "rm", "--cached", ".env.fake.gitm")
	_ = os.Remove(fakeVault)

	// Rotate DEK and unlock cleanly
	if _, err := RotateEnvFile(repoDir, res.VaultFile, nil, true, nil); err != nil {
		t.Fatalf("RotateEnvFile failed: %v", err)
	}
	_ = os.Remove(plainPath)
	_, unlockedVars, err := UnlockEnvFile(res.VaultFile, plainPath, false, nil)
	if err != nil || unlockedVars != 2 {
		t.Fatalf("UnlockEnvFile failed: count=%d err=%v", unlockedVars, err)
	}
	restored, _ := os.ReadFile(plainPath)
	if !strings.Contains(string(restored), "super-secret-value") {
		t.Fatalf("expected restored secret after rotate+unlock, got %q", string(restored))
	}

	// InspectRepoEnvFiles returns masked UI values only
	summaries, err := InspectRepoEnvFiles(repoDir)
	if err != nil || len(summaries) < 2 {
		t.Fatalf("InspectRepoEnvFiles failed: %+v err=%v", summaries, err)
	}
	for _, s := range summaries {
		for _, k := range s.Keys {
			if strings.Contains(k.MaskedValue, "super-secret") || strings.Contains(k.MaskedValue, "demo_vault_") {
				t.Fatalf("InspectRepoEnvFiles exposed secret in masked preview: %+v", k)
			}
		}
	}

	// RunWithVaultEnv injects secrets strictly in RAM when .env deleted from disk
	_ = os.Remove(plainPath)
	outMarker := filepath.Join(tmpHome, "ram_env_out.txt")
	var printArgs []string
	if runtime.GOOS == "windows" {
		printArgs = []string{"cmd", "/c", "echo %DB_PASS%> " + outMarker}
	} else {
		printArgs = []string{"sh", "-c", "printf '%s' \"$DB_PASS\" > '" + outMarker + "'"}
	}
	code, err := RunWithVaultEnv(context.Background(), res.VaultFile, printArgs, false, nil)
	if err != nil || code != 0 {
		t.Fatalf("RunWithVaultEnv failed: code=%d err=%v", code, err)
	}
	if _, statErr := os.Lstat(plainPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected RAM-only RunWithVaultEnv NOT to materialize .env on disk")
	}
	ramOut, _ := os.ReadFile(outMarker)
	if strings.TrimSpace(string(ramOut)) != "super-secret-value" {
		t.Fatalf("expected child process to receive DB_PASS cleanly, got %q", string(ramOut))
	}

	// Materialize-ephemeral temporarily creates .env while child runs and deletes on exit
	var ephArgs []string
	if runtime.GOOS == "windows" {
		ephArgs = []string{"cmd", "/c", "if exist " + plainPath + " echo OK> " + outMarker}
	} else {
		ephArgs = []string{"sh", "-c", "test -f '" + plainPath + "' && printf OK > '" + outMarker + "'"}
	}
	if eCode, eErr := RunWithVaultEnv(context.Background(), res.VaultFile, ephArgs, true, nil); eErr != nil || eCode != 0 {
		t.Fatalf("RunWithVaultEnv ephemeral failed: code=%d err=%v", eCode, eErr)
	}
	if _, statErr := os.Lstat(plainPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected ephemeral .env to be automatically deleted after child exit")
	}
	ephOut, _ := os.ReadFile(outMarker)
	if strings.TrimSpace(string(ephOut)) != "OK" {
		t.Fatalf("expected child to observe temporary .env on disk, got %q", string(ephOut))
	}
}

func TestEnvVault_SymlinkTrapRejectedAndSealOpenSSHPassphrase(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	// 1. Symlink trap defense (when OS permits symlinks; skip gracefully if Windows unprivileged)
	secretTarget := filepath.Join(tmpHome, "id_secret.txt")
	_ = os.WriteFile(secretTarget, []byte("FOO=bar\n"), 0600)
	symlinkEnv := filepath.Join(tmpHome, ".env")
	if err := os.Symlink(secretTarget, symlinkEnv); err == nil {
		if _, lErr := LockEnvFile(tmpHome, symlinkEnv, filepath.Join(tmpHome, ".env.gitm"), nil, false); lErr == nil {
			t.Fatalf("expected symlinked .env to be rejected cleanly")
		}
	}

	// 2. Generate passphrase-protected OpenSSH Ed25519 key in ~/.ssh and mock github.com/<user>.keys
	sshDir := filepath.Join(tmpHome, ".ssh")
	_ = os.MkdirAll(sshDir, 0700)
	pubEd, privEd, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pubEd)
	if err != nil {
		t.Fatal(err)
	}
	pubLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))

	passphrase := []byte("Passphrase4Test!")
	pemBlock, err := ssh.MarshalPrivateKeyWithPassphrase(privEd, "test@teammate", passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_ed25519"), pem.EncodeToMemory(pemBlock), 0600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(sshDir, "id_ed25519.pub"), []byte(pubLine+"\n"), 0644)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/teammate.keys" {
			_, _ = w.Write([]byte("ssh-rsa AAAAB3NzaC1yc2EAweakLegacyKey ignored\n" + pubLine + "\n"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("GITM_GITHUB_URL", srv.URL)

	cands, err := FetchGitHubSSHRecipients(context.Background(), "teammate", false)
	if err != nil || len(cands) != 1 || cands[0].KeyType != "ssh-ed25519" {
		t.Fatalf("expected strictly 1 filtered ssh-ed25519 candidate, got %+v err=%v", cands, err)
	}

	armored, _, err := SealEnvToRecipients([]byte("TEAM_TOKEN=topsecret_99\n"), []string{cands[0].PublicKey})
	if err != nil {
		t.Fatalf("SealEnvToRecipients failed: %v", err)
	}
	if strings.Contains(armored, "topsecret_99") {
		t.Fatalf("plaintext leaked inside armored sealed output")
	}

	// Fail fast cleanly in non-TTY when no passphrase provided; succeed when passphrase env supplied
	t.Setenv("GITM_NONINTERACTIVE", "1")
	t.Setenv("GITM_SSH_PASSPHRASE", "")
	if _, decErr := OpenSealedEnv([]byte(armored), nil); decErr == nil {
		// Wait: note EnsureLocalEnvIdentity wasn't a recipient, only teammate's passphrase-locked SSH key was!
		t.Fatalf("expected non-TTY open without passphrase to fail fast cleanly")
	}
	t.Setenv("GITM_SSH_PASSPHRASE", string(passphrase))
	opened, err := OpenSealedEnv([]byte(armored), nil)
	if err != nil || !strings.Contains(string(opened), "TEAM_TOKEN=topsecret_99") {
		t.Fatalf("expected OpenSealedEnv with passphrase env to decrypt cleanly, got %q err=%v", string(opened), err)
	}
}

func TestBotProofShareServer_CrawlersDoNotBurnView(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sess, err := StartBotProofShareServer(ctx, []byte("SECRET_URL=postgres://user:pass@host/db\n"), 1, 2*time.Minute, true)
	if err != nil {
		t.Fatalf("StartBotProofShareServer failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Strip #fragment (browsers never send #fragment to servers; simulate preview bot GET hits)
	baseURL := strings.Split(sess.URL, "#")[0]
	for i := 0; i < 3; i++ {
		resp, gErr := http.Get(baseURL)
		if gErr != nil {
			t.Fatalf("bot GET #%d failed: %v", i, gErr)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected GET preview page 200 without burning view, got %d", resp.StatusCode)
		}
	}
	if sess.ViewsUsed() != 0 {
		t.Fatalf("Slack/preview bot GETs must consume 0 views, got %d", sess.ViewsUsed())
	}

	// Bare POST without X-GitM-Reveal header must be rejected without burning a view (R12)
	if badPost, bErr := http.Post(baseURL+"/reveal", "application/json", nil); bErr == nil {
		_ = badPost.Body.Close()
		if badPost.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for POST missing X-GitM-Reveal, got %d", badPost.StatusCode)
		}
	}
	if sess.ViewsUsed() != 0 {
		t.Fatalf("rejected POST without X-GitM-Reveal must consume 0 views, got %d", sess.ViewsUsed())
	}

	// Human explicit POST reveal with X-GitM-Reveal consumes the single view cleanly
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/reveal", nil)
	req.Header.Set("X-GitM-Reveal", sess.RevealToken)
	postResp, pErr := http.DefaultClient.Do(req)
	if pErr != nil {
		t.Fatalf("reveal POST failed: %v", pErr)
	}
	var payload struct {
		Nonce     string `json:"nonce"`
		Cipher    string `json:"ciphertext"`
		ViewsLeft int32  `json:"viewsLeft"`
	}
	_ = json.NewDecoder(postResp.Body).Decode(&payload)
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK || payload.Cipher == "" || payload.ViewsLeft != 0 {
		t.Fatalf("unexpected reveal response status=%d payload=%+v", postResp.StatusCode, payload)
	}
	if sess.ViewsUsed() != 1 {
		t.Fatalf("expected 1 consumed view, got %d", sess.ViewsUsed())
	}

	// Subsequent POST after self-burn must be rejected/closed cleanly
	<-sess.WaitExpired
	if post2, p2Err := http.Post(baseURL+"/reveal", "application/json", nil); p2Err == nil {
		_ = post2.Body.Close()
		if post2.StatusCode == http.StatusOK {
			t.Fatalf("second reveal after view exhaustion must not return 200 OK")
		}
	}
}

func TestVaultAndSeal_MixedPQAndSSHRecipients(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(home, ".config", "gitmultiverse"))
	t.Setenv("GITM_NONINTERACTIVE", "1")
	t.Setenv("GITM_SSH_PASSPHRASE", "")

	localID, err := EnsureLocalEnvIdentity()
	if err != nil {
		t.Fatalf("EnsureLocalEnvIdentity failed: %v", err)
	}

	// Create a distinct teammate ssh-ed25519 keypair outside HOME first
	teammateHome := t.TempDir()
	teammateSSHDir := filepath.Join(teammateHome, ".ssh")
	if err := os.MkdirAll(teammateSSHDir, 0700); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	sshPubStr := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
	privPEM, err := ssh.MarshalPrivateKey(priv, "teammate-unencrypted")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(teammateSSHDir, "id_ed25519"), pem.EncodeToMemory(privPEM), 0600); err != nil {
		t.Fatal(err)
	}

	// Lock .env simultaneously to BOTH local PQ HybridIdentity + teammate SSH Ed25519 key
	repoDir := filepath.Join(home, "mixed-env-repo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	envPath := filepath.Join(repoDir, ".env")
	vaultPath := filepath.Join(repoDir, ".env.gitm")
	if err := os.WriteFile(envPath, []byte("STRIPE_KEY=demo_mixed_pq_ssh_token\n"), 0600); err != nil {
		t.Fatal(err)
	}

	lockRes, err := LockEnvFile(repoDir, envPath, vaultPath, []string{sshPubStr}, false)
	if err != nil {
		t.Fatalf("LockEnvFile with mixed PQ+SSH recipients failed: %v", err)
	}
	if len(lockRes.Recipients) < 2 {
		t.Fatalf("expected >= 2 recipients recorded, got %+v", lockRes.Recipients)
	}
	if !IsVerifiedEncryptedVaultFile(vaultPath) {
		t.Fatalf("expected .env.gitm to verify cleanly")
	}

	// 1. Unlock using ONLY local PQ identity
	outLocal := filepath.Join(home, "out_local.env")
	if _, n, uErr := UnlockEnvFile(vaultPath, outLocal, true, nil); uErr != nil || n == 0 {
		t.Fatalf("UnlockEnvFile via local PQ key failed (n=%d): %v", n, uErr)
	}
	rawLocal, _ := os.ReadFile(outLocal)
	if !strings.Contains(string(rawLocal), "STRIPE_KEY=demo_mixed_pq_ssh_token") {
		t.Fatalf("local PQ unlock content mismatch: %q", string(rawLocal))
	}

	// 2. Also SealEnvToRecipients mixing PQ Hybrid + SSH Ed25519 and verify BOTH can decrypt!
	armored, _, sErr := SealEnvToRecipients([]byte("DB_URL=postgres://pq+ssh@ok\n"), []string{localID.Recipient().String(), sshPubStr})
	if sErr != nil {
		t.Fatalf("SealEnvToRecipients mixed PQ+SSH failed: %v", sErr)
	}
	if !IsVerifiedEncryptedVaultContent([]byte(armored)) {
		t.Fatalf("expected mixed sealed output to satisfy IsVerifiedEncryptedVaultContent")
	}

	plain1, err := OpenSealedEnv([]byte(armored), nil)
	if err != nil || !strings.Contains(string(plain1), "postgres://pq+ssh@ok") {
		t.Fatalf("OpenSealedEnv via PQ failed: %v %q", err, string(plain1))
	}

	// Switch identity environment to teammate SSH-only and verify BOTH .env.gitm and .env.sealed open
	t.Setenv("HOME", teammateHome)
	t.Setenv("USERPROFILE", teammateHome)
	t.Setenv("LOCALAPPDATA", filepath.Join(teammateHome, "AppData", "Local"))
	t.Setenv("APPDATA", filepath.Join(teammateHome, "AppData", "Roaming"))
	t.Setenv("GITM_CONFIG_DIR", filepath.Join(teammateHome, ".config", "gitmultiverse"))

	plain2, err := OpenSealedEnv([]byte(armored), nil)
	if err != nil || !strings.Contains(string(plain2), "postgres://pq+ssh@ok") {
		t.Fatalf("OpenSealedEnv via teammate SSH failed: %v %q", err, string(plain2))
	}
	outPeer := filepath.Join(teammateHome, "out_peer.env")
	if _, n, uErr := UnlockEnvFile(vaultPath, outPeer, true, nil); uErr != nil || n == 0 {
		t.Fatalf("UnlockEnvFile via teammate SSH key failed (n=%d): %v", n, uErr)
	}
	rawPeer, _ := os.ReadFile(outPeer)
	if !strings.Contains(string(rawPeer), "STRIPE_KEY=demo_mixed_pq_ssh_token") {
		t.Fatalf("teammate SSH unlock content mismatch: %q", string(rawPeer))
	}
}
