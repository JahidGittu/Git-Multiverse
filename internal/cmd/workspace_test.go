package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cliWorkspaceSummaryJSON struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Slug               string `json:"slug"`
	Kind               string `json:"kind"`
	RootPath           string `json:"rootPath"`
	DefaultAccountName string `json:"defaultAccountName"`
	SyncPolicyHint     string `json:"syncPolicyHint"`
	IsDefaultPersonal  bool   `json:"isDefaultPersonal"`
	Role               string `json:"role"`
	MembershipStatus   string `json:"membershipStatus"`
}

type cliRepoContextJSON struct {
	CanonicalRoot     string `json:"canonicalRoot"`
	IsGitRepo         bool   `json:"isGitRepo"`
	IsLinkedWorktree  bool   `json:"isLinkedWorktree"`
	WorkspaceSource   string `json:"workspaceSource"`
	AccountName       string `json:"accountName"`
	AccountSource     string `json:"accountSource"`
	IsExternal        bool   `json:"isExternal"`
	IsProvisionalHint bool   `json:"isProvisionalHint"`
	Ambiguous         bool   `json:"ambiguous"`
	Workspace         *struct {
		Slug           string `json:"slug"`
		Kind           string `json:"kind"`
		SyncPolicyHint string `json:"syncPolicyHint"`
	} `json:"workspace"`
}

func TestWorkspaceCLI_ReadOnlyEmptyHomeZeroDiskWrites(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	workDir := t.TempDir()
	repoDir := filepath.Join(workDir, "sample-repo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repoDir, home, "init")

	for _, args := range [][]string{
		{"workspace", "list", "--json"},
		{"workspace", "resolve", "--json", repoDir},
		{"workspace", "authz", "check", "--workspace", "acme", "--action", "vault.secret.decrypt", "--json"},
		{"workspace", "device", "list", "acme", "--json"},
		{"workspace", "vault", "status", "acme", "--json"},
		{"workspace", "lease", "list", "acme", "--json"},
		{"workspace", "sync-policy", "get", "acme", "--json"},
		{"workspace", "sync-policy", "transfers", "--json"},
		{"workspace", "insights", "acme", "--json"},
		{"workspace", "health", "acme", "--json"},
		{"workspace", "clean", "acme", "--json"},
	} {
		stdout, stderr, code := runCLI(t, bin, workDir, home, nil, args...)
		if code != 0 {
			t.Fatalf("%v exited %d: stderr=%s stdout=%s", args, code, stderr, stdout)
		}
		if strings.TrimSpace(stdout) == "" {
			t.Fatalf("%v produced empty JSON stdout", args)
		}
	}

	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatalf("ReadDir(home): %v", err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("read-only workspace commands created disk files on empty HOME: %v", names)
	}
}

func TestWorkspaceCLI_UnknownSubcommandExits2(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()

	_, _, code := runCLI(t, bin, home, home, nil, "workspace", "unknown-action")
	if code != 2 {
		t.Fatalf("expected exit 2 for unknown 'gitm workspace' subcommand, got %d", code)
	}
}

func TestWorkspaceCLI_ReadOnlyDBWithAccountDoesNotFailWithReadonlyWrite(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	repoDir := filepath.Join(t.TempDir(), "sample-repo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create an account so SQLite DB exists, while no workspaces row has been persisted yet.
	if stdout, stderr, code := runCLI(t, bin, home, home, nil,
		"account", "add", "--name", "dev", "--email", "dev@example.com", "--username", "devuser", "--provider", "github"); code != 0 {
		t.Fatalf("account add failed: code=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	if stdout, stderr, code := runCLI(t, bin, repoDir, home, nil, "init", repoDir, "--account", "dev"); code != 0 {
		t.Fatalf("init failed: code=%d stderr=%s stdout=%s", code, stderr, stdout)
	}

	for _, args := range [][]string{
		{"workspace", "list", "--json"},
		{"workspace", "resolve", "--json", repoDir},
		{"workspace", "sync-policy", "get", "personal", "--json"},
		{"workspace", "device", "list", "personal", "--json"},
		{"workspace", "vault", "status", "personal", "--json"},
		{"workspace", "lease", "list", "personal", "--json"},
		{"workspace", "insights", "personal", "--json"},
		{"workspace", "health", "personal", "--json"},
		{"workspace", "clean", "personal", "--json"},
	} {
		stdout, stderr, code := runCLI(t, bin, repoDir, home, nil, args...)
		if code != 0 {
			t.Fatalf("%v exited %d on existing DB without persisted workspaces: stderr=%s stdout=%s", args, code, stderr, stdout)
		}
		if strings.TrimSpace(stdout) == "" {
			t.Fatalf("%v produced empty JSON output", args)
		}
	}
}

func TestWorkspaceCLI_CreateAssignResolveSensitiveEndToEnd(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	// 1. Add account profile cleanly
	_, stderrAdd, codeAdd := runCLI(
		t, bin, work, home, nil,
		"account", "add",
		"--name", "work-client",
		"--email", "dev@client-acme.example",
		"--username", "clientdev",
		"--provider", "github",
	)
	if codeAdd != 0 {
		t.Fatalf("account add failed (%d): %s", codeAdd, stderrAdd)
	}

	// 2. Create workspace with folder boundary + isolated sync hint
	wsRoot := filepath.Join(work, "ClientAcme")
	if err := os.MkdirAll(wsRoot, 0755); err != nil {
		t.Fatal(err)
	}
	outCreate, errCreate, codeCreate := runCLI(
		t, bin, work, home, nil,
		"workspace", "create", "Client Acme",
		"--kind", "client",
		"--root", wsRoot,
		"--account", "work-client",
		"--sync", "isolated",
		"--json",
	)
	if codeCreate != 0 {
		t.Fatalf("workspace create failed (%d): stdout=%s stderr=%s", codeCreate, outCreate, errCreate)
	}
	var created cliWorkspaceSummaryJSON
	if err := json.Unmarshal([]byte(outCreate), &created); err != nil {
		t.Fatalf("unmarshal workspace create JSON: %v\nraw: %s", err, outCreate)
	}
	if created.Slug != "client-acme" || created.Kind != "client" || created.SyncPolicyHint != "isolated" {
		t.Fatalf("unexpected workspace created JSON: %+v", created)
	}

	// 3. List workspaces includes personal (auto-created) + client-acme
	outList, errList, codeList := runCLI(t, bin, work, home, nil, "workspace", "list", "--json")
	if codeList != 0 {
		t.Fatalf("workspace list failed (%d): %s", codeList, errList)
	}
	var list []cliWorkspaceSummaryJSON
	if err := json.Unmarshal([]byte(outList), &list); err != nil {
		t.Fatalf("unmarshal workspace list JSON: %v\nraw: %s", err, outList)
	}
	if len(list) < 2 {
		t.Fatalf("expected >= 2 workspaces, got %d: %+v", len(list), list)
	}

	// 4. Inside workspace root resolves deterministically even with --sensitive
	insideRepo := filepath.Join(wsRoot, "backend-api")
	if err := os.MkdirAll(insideRepo, 0755); err != nil {
		t.Fatal(err)
	}
	runGit(t, insideRepo, home, "init")
	outInside, errInside, codeInside := runCLI(t, bin, work, home, nil, "workspace", "resolve", "--sensitive", "--json", insideRepo)
	if codeInside != 0 {
		t.Fatalf("workspace resolve --sensitive inside root failed (%d): out=%s err=%s", codeInside, outInside, errInside)
	}
	var resInside cliRepoContextJSON
	if err := json.Unmarshal([]byte(outInside), &resInside); err != nil {
		t.Fatalf("unmarshal resolve inside JSON: %v", err)
	}
	if resInside.Workspace == nil || resInside.Workspace.Slug != "client-acme" || resInside.WorkspaceSource != "workspace-root" || resInside.AccountName != "work-client" {
		t.Fatalf("expected client-acme + work-client via workspace-root, got %+v", resInside)
	}

	// 5. Repo outside workspace root with remote owner hint only fails closed on --sensitive until assigned
	outsideRepo := filepath.Join(work, "unassigned-clone")
	if err := os.MkdirAll(outsideRepo, 0755); err != nil {
		t.Fatal(err)
	}
	runGit(t, outsideRepo, home, "init")
	runGit(t, outsideRepo, home, "remote", "add", "origin", "https://github.com/clientdev/unassigned-clone.git")

	outUnbound, _, codeUnbound := runCLI(t, bin, work, home, nil, "workspace", "resolve", "--sensitive", "--json", outsideRepo)
	if codeUnbound == 0 {
		t.Fatalf("expected --sensitive to fail closed for unbound remote-hint repo, stdout=%s", outUnbound)
	}

	// 6. Explicit `gitm workspace assign` makes it resolve cleanly with --sensitive
	_, errAssign, codeAssign := runCLI(
		t, bin, work, home, nil,
		"workspace", "assign", outsideRepo,
		"--workspace", "client-acme",
		"--account", "work-client",
	)
	if codeAssign != 0 {
		t.Fatalf("workspace assign failed (%d): %s", codeAssign, errAssign)
	}

	outBound, errBound, codeBound := runCLI(t, bin, work, home, nil, "workspace", "resolve", "--sensitive", "--json", outsideRepo)
	if codeBound != 0 {
		t.Fatalf("workspace resolve --sensitive after assign failed (%d): out=%s err=%s", codeBound, outBound, errBound)
	}
	var resBound cliRepoContextJSON
	if err := json.Unmarshal([]byte(outBound), &resBound); err != nil {
		t.Fatalf("unmarshal resolve bound JSON: %v", err)
	}
	if resBound.Workspace == nil || resBound.Workspace.Slug != "client-acme" || resBound.WorkspaceSource != "repo-binding" || resBound.AccountName != "work-client" || resBound.IsProvisionalHint {
		t.Fatalf("expected client-acme + work-client via repo-binding (non-provisional), got %+v", resBound)
	}
}

func TestWorkspaceCLI_Stage2GovernanceAndManifestEndToEnd(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	wsRoot := filepath.Join(work, "OrgCo")
	repoDir := filepath.Join(wsRoot, "core-api")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repoDir, home, "init")

	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "create", "Org Co", "--kind", "organization", "--root", wsRoot, "--sync", "isolated"); code != 0 {
		t.Fatalf("workspace create failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "team", "create", "org-co", "Platform Team"); code != 0 {
		t.Fatalf("workspace team create failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "project", "create", "org-co", "Billing Service", "--tier", "production"); code != 0 {
		t.Fatalf("workspace project create failed (%d): %s", code, stderr)
	}

	// Owner without explicit vault.secret_reader must be DENIED vault.secret.decrypt.
	outDeny, _, codeDeny := runCLI(t, bin, work, home, nil, "workspace", "authz", "check", "--workspace", "org-co", "--action", "vault.secret.decrypt", "--strict", "--json")
	if codeDeny == 0 || !strings.Contains(outDeny, "DENY_SEPARATION_OF_DUTIES_VAULT") {
		t.Fatalf("expected owner decrypt denial with DENY_SEPARATION_OF_DUTIES_VAULT, got code=%d out=%s", codeDeny, outDeny)
	}

	// Explicitly bind vault.secret_reader -> authz check --strict succeeds!
	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "role", "bind", "org-co", "--role", "vault.secret_reader", "--effect", "allow"); code != 0 {
		t.Fatalf("workspace role bind failed (%d): %s", code, stderr)
	}
	outAllow, stderrAllow, codeAllow := runCLI(t, bin, work, home, nil, "workspace", "authz", "check", "--workspace", "org-co", "--action", "vault.secret.decrypt", "--strict", "--json")
	if codeAllow != 0 || !strings.Contains(outAllow, `"decision": "ALLOW"`) {
		t.Fatalf("expected ALLOW after vault.secret_reader bind, got code=%d out=%s err=%s", codeAllow, outAllow, stderrAllow)
	}

	// Init two signers (governance + recovery), sign 2-of-2 manifest to repo, and verify strictly.
	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "manifest", "init-signer", "org-co", "--label", "gov", "--role", "governance"); code != 0 {
		t.Fatalf("init-signer gov failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "manifest", "init-signer", "org-co", "--label", "rec", "--role", "recovery"); code != 0 {
		t.Fatalf("init-signer rec failed (%d): %s", code, stderr)
	}
	if outSign, stderrSign, codeSign := runCLI(t, bin, work, home, nil, "workspace", "manifest", "sign", "org-co", "--threshold", "2", "--export-repo", repoDir, "--json"); codeSign != 0 {
		t.Fatalf("manifest sign failed (%d): out=%s err=%s", codeSign, outSign, stderrSign)
	}

	outVerify, errVerify, codeVerify := runCLI(t, bin, work, home, nil, "workspace", "manifest", "verify", repoDir, "--json")
	if codeVerify != 0 || !strings.Contains(outVerify, `"threshold": 2`) {
		t.Fatalf("manifest verify failed (%d): out=%s err=%s", codeVerify, outVerify, errVerify)
	}
}

func TestWorkspaceCLI_Stage4VaultV3LeaseAndOffboardEndToEnd(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	wsRoot := filepath.Join(work, "ProdSec")
	repoDir := filepath.Join(wsRoot, "checkout-api")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repoDir, home, "init")
	if err := os.WriteFile(filepath.Join(repoDir, ".env.production"), []byte("STRIPE_KEY=sk_live_cli_v3_999\n"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "create", "Prod Sec", "--kind", "organization", "--root", wsRoot, "--sync", "isolated"); code != 0 {
		t.Fatalf("workspace create failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "device", "enroll", "prod-sec", "--json"); code != 0 {
		t.Fatalf("workspace device enroll failed (%d): %s", code, stderr)
	}
	outLock, errLock, codeLock := runCLI(
		t, bin, work, home, nil,
		"workspace", "vault", "lock", "prod-sec", repoDir,
		"--file", ".env.production",
		"--tier", "production",
		"--json",
	)
	if codeLock != 0 || !strings.Contains(outLock, `"classification": "production"`) {
		t.Fatalf("workspace vault lock failed (%d): out=%s err=%s", codeLock, outLock, errLock)
	}

	// Without Break-Glass Lease: --require-lease --strict fails closed!
	outDeny, _, codeDeny := runCLI(
		t, bin, work, home, nil,
		"workspace", "authz", "check",
		"--workspace", "prod-sec",
		"--action", "vault.secret.decrypt",
		"--resource-type", "vault",
		"--env", "production",
		"--require-lease",
		"--strict",
		"--json",
	)
	if codeDeny == 0 || !strings.Contains(outDeny, "DENY_ACCESS_LEASE_REQUIRED") {
		t.Fatalf("expected DENY_ACCESS_LEASE_REQUIRED before lease, got code=%d out=%s", codeDeny, outDeny)
	}

	// Request -> Approve -> AuthZ ALLOW -> Revoke -> AuthZ DENY!
	outReq, errReq, codeReq := runCLI(
		t, bin, work, home, nil,
		"workspace", "lease", "request", "prod-sec",
		"--tier", "production",
		"--permission", "vault.secret.decrypt",
		"--duration", "30",
		"--reason", "cli deploy",
		"--json",
	)
	if codeReq != 0 {
		t.Fatalf("lease request failed (%d): %s", codeReq, errReq)
	}
	var reqJSON struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(outReq), &reqJSON); err != nil || reqJSON.ID == "" {
		t.Fatalf("unmarshal lease request ID: %v raw=%s", err, outReq)
	}

	outApp, errApp, codeApp := runCLI(t, bin, work, home, nil, "workspace", "lease", "approve", "prod-sec", "--request", reqJSON.ID, "--json")
	if codeApp != 0 {
		t.Fatalf("lease approve failed (%d): out=%s err=%s", codeApp, outApp, errApp)
	}
	var leaseJSON struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(outApp), &leaseJSON); err != nil || leaseJSON.ID == "" {
		t.Fatalf("unmarshal approved lease ID: %v raw=%s", err, outApp)
	}

	outAllow, errAllow, codeAllow := runCLI(
		t, bin, work, home, nil,
		"workspace", "authz", "check",
		"--workspace", "prod-sec",
		"--action", "vault.secret.decrypt",
		"--resource-type", "vault",
		"--env", "production",
		"--require-lease",
		"--strict",
		"--json",
	)
	if codeAllow != 0 || !strings.Contains(outAllow, "ALLOW_ACCESS_LEASE") {
		t.Fatalf("expected ALLOW_ACCESS_LEASE after approval, got code=%d out=%s err=%s", codeAllow, outAllow, errAllow)
	}

	if _, stderrRev, codeRev := runCLI(t, bin, work, home, nil, "workspace", "lease", "revoke", "prod-sec", "--lease", leaseJSON.ID); codeRev != 0 {
		t.Fatalf("lease revoke failed (%d): %s", codeRev, stderrRev)
	}
	outAfterRev, _, codeAfterRev := runCLI(
		t, bin, work, home, nil,
		"workspace", "authz", "check",
		"--workspace", "prod-sec",
		"--action", "vault.secret.decrypt",
		"--resource-type", "vault",
		"--env", "production",
		"--require-lease",
		"--strict",
		"--json",
	)
	if codeAfterRev == 0 || !strings.Contains(outAfterRev, "DENY_ACCESS_LEASE_REQUIRED") {
		t.Fatalf("expected DENY_ACCESS_LEASE_REQUIRED after revoke, got code=%d out=%s", codeAfterRev, outAfterRev)
	}

	outRot, errRot, codeRot := runCLI(
		t, bin, work, home, nil,
		"workspace", "vault", "rotate", "prod-sec", repoDir,
		"--vault-file", ".env.production.gitm",
		"--json",
	)
	if codeRot != 0 || !strings.Contains(outRot, `"secretVersion": 2`) {
		t.Fatalf("workspace vault rotate failed (%d): out=%s err=%s", codeRot, outRot, errRot)
	}
}

func TestWorkspaceCLI_Stage5SyncPolicyRefreshAndConflictKeepBothEndToEnd(t *testing.T) {
	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	wsRoot := filepath.Join(work, "Stage5Org")
	srcRepo := filepath.Join(wsRoot, "app-a")
	dstRepo := filepath.Join(work, "app-b")
	syncFolder := filepath.Join(work, "ApprovedSync")
	_ = os.MkdirAll(srcRepo, 0755)
	_ = os.MkdirAll(syncFolder, 0755)
	runGit(t, srcRepo, home, "init")
	runGit(t, srcRepo, home, "config", "user.name", "Dev A")
	runGit(t, srcRepo, home, "config", "user.email", "a@example.com")
	_ = os.WriteFile(filepath.Join(srcRepo, "app.go"), []byte("package main\n// base\n"), 0644)
	runGit(t, srcRepo, home, "add", "app.go")
	runGit(t, srcRepo, home, "commit", "-m", "base")

	runGit(t, work, home, "clone", srcRepo, dstRepo)
	runGit(t, dstRepo, home, "config", "user.name", "Dev B")
	runGit(t, dstRepo, home, "config", "user.email", "b@example.com")

	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "create", "Stage5 Org", "--kind", "organization", "--root", wsRoot, "--sync", "isolated"); code != 0 {
		t.Fatalf("workspace create failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, bin, work, home, nil, "workspace", "manifest", "sign", "stage5-org", "--export-repo", srcRepo, "--json"); code != 0 {
		t.Fatalf("manifest sign failed (%d): %s", code, stderr)
	}
	outSet, errSet, codeSet := runCLI(
		t, bin, work, home, nil,
		"workspace", "sync-policy", "set", "stage5-org",
		"--destinations", "github-vault,sync-folder",
		"--folders", syncFolder,
		"--require-fresh-manifest",
		"--json",
	)
	if codeSet != 0 || !strings.Contains(outSet, `"requireFreshManifest": true`) {
		t.Fatalf("sync-policy set failed (%d): out=%s err=%s", codeSet, outSet, errSet)
	}
	outRef, errRef, codeRef := runCLI(
		t, bin, work, home, nil,
		"workspace", "sync-policy", "refresh", "stage5-org",
		"--repo", srcRepo,
		"--json",
	)
	if codeRef != 0 || !strings.Contains(outRef, `"manifestValid": true`) {
		t.Fatalf("sync-policy refresh failed (%d): out=%s err=%s", codeRef, outRef, errRef)
	}

	// Colliding edits -> dry-run reports conflict -> apply --force --conflict=keep-both preserves local edit!
	_ = os.WriteFile(filepath.Join(srcRepo, "app.go"), []byte("package main\n// edited A\n"), 0644)
	bundlePath := filepath.Join(work, "handoff.gmshelf")
	if _, stderrExp, codeExp := runCLI(t, bin, srcRepo, home, nil, "shelf", "export", "-o", bundlePath, "--passphrase", "Stage5#Pass"); codeExp != 0 {
		t.Fatalf("shelf export failed (%d): %s", codeExp, stderrExp)
	}
	_ = os.WriteFile(filepath.Join(dstRepo, "app.go"), []byte("package main\n// KEEP B LOCAL\n"), 0644)

	outDry, errDry, codeDry := runCLI(t, bin, work, home, nil, "shelf", "import", bundlePath, dstRepo, "--passphrase", "Stage5#Pass")
	if codeDry != 0 || !strings.Contains(outDry, "Conflicting files (1)") || !strings.Contains(outDry, "app.go") {
		t.Fatalf("expected dry-run conflict output for app.go, code=%d out=%s err=%s", codeDry, outDry, errDry)
	}
	outKeep, errKeep, codeKeep := runCLI(t, bin, work, home, nil, "shelf", "import", bundlePath, dstRepo, "--passphrase", "Stage5#Pass", "--apply", "--force", "--conflict", "keep-both")
	if codeKeep != 0 || !strings.Contains(outKeep, "Saved incoming colliding files") {
		t.Fatalf("shelf import keep-both failed (%d): out=%s err=%s", codeKeep, outKeep, errKeep)
	}
	bBytes, _ := os.ReadFile(filepath.Join(dstRepo, "app.go"))
	if !strings.Contains(string(bBytes), "KEEP B LOCAL") {
		t.Fatalf("CLI keep-both clobbered local file! got %q", string(bBytes))
	}

	// Stage 7: insights, health, clean dry-run -> clean --apply
	outIns, errIns, codeIns := runCLI(t, bin, work, home, nil, "workspace", "insights", "stage5-org", "--json")
	if codeIns != 0 || !strings.Contains(outIns, `"workspaceSlug": "stage5-org"`) {
		t.Fatalf("workspace insights failed (%d): out=%s err=%s", codeIns, outIns, errIns)
	}
	outHealth, errHealth, codeHealth := runCLI(t, bin, work, home, nil, "workspace", "health", "stage5-org", "--repo", dstRepo, "--json")
	if codeHealth != 0 || !strings.Contains(outHealth, `"averageScore"`) {
		t.Fatalf("workspace health failed (%d): out=%s err=%s", codeHealth, outHealth, errHealth)
	}
	outDryClean, errDryClean, codeDryClean := runCLI(t, bin, work, home, nil, "workspace", "clean", "stage5-org", "--repo", dstRepo, "--json")
	if codeDryClean != 0 || !strings.Contains(outDryClean, `"artifactCount": 1`) {
		t.Fatalf("workspace clean dry-run failed (%d): out=%s err=%s", codeDryClean, outDryClean, errDryClean)
	}
	outDoClean, errDoClean, codeDoClean := runCLI(t, bin, work, home, nil, "workspace", "clean", "stage5-org", "--repo", dstRepo, "--apply", "--json")
	if codeDoClean != 0 || !strings.Contains(outDoClean, `"removedCount": 1`) {
		t.Fatalf("workspace clean --apply failed (%d): out=%s err=%s", codeDoClean, outDoClean, errDoClean)
	}
}

func TestResolveAccountCategory_UnitAndCLI(t *testing.T) {
	if got, err := resolveAccountCategory("", "personal", "Alex"); err != nil || got != "personal" {
		t.Fatalf("expected personal, got %q err=%v", got, err)
	}
	if got, err := resolveAccountCategory("", "work", "Alex"); err != nil || got != "work" {
		t.Fatalf("expected inferred work, got %q err=%v", got, err)
	}
	if got, err := resolveAccountCategory("", "acme-client", "Acme"); err != nil || got != "shared" {
		t.Fatalf("expected inferred shared for client, got %q err=%v", got, err)
	}
	if got, err := resolveAccountCategory("client", "main", "Main"); err != nil || got != "shared" {
		t.Fatalf("expected explicit client->shared, got %q err=%v", got, err)
	}
	if _, err := resolveAccountCategory("bogus", "x", "x"); err == nil {
		t.Fatalf("expected error on invalid --type")
	}

	bin := buildTestGitmBinary(t)
	home := t.TempDir()
	work := t.TempDir()

	if _, stderr, code := runCLI(t, bin, work, home, nil, "account", "add", "--name", "corp-dev", "--email", "a@corp.dev", "--username", "acorp", "--type", "work"); code != 0 {
		t.Fatalf("account add --type work failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, bin, work, home, nil, "account", "add", "--name", "freelance-hub", "--email", "a@free.dev", "--username", "afree"); code != 0 {
		t.Fatalf("account add inferred shared failed (%d): %s", code, stderr)
	}
	if _, _, code := runCLI(t, bin, work, home, nil, "account", "add", "--name", "bad", "--email", "b@x.dev", "--username", "bx", "--type", "invalid"); code == 0 {
		t.Fatalf("expected non-zero exit for invalid --type")
	}
	outList, stderrList, codeList := runCLI(t, bin, work, home, nil, "account", "list", "--json")
	if codeList != 0 {
		t.Fatalf("account list --json failed (%d): %s", codeList, stderrList)
	}
	if !strings.Contains(outList, `"account_type": "work"`) || !strings.Contains(outList, `"account_type": "shared"`) {
		t.Fatalf("expected work and shared account types in list JSON, got:\n%s", outList)
	}
}
