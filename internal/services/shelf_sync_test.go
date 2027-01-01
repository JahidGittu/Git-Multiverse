package services

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShelfBundle_ExportImportSecurityAndStrictDotGitOnly(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	// Create source Git repo with commit, unpushed file, AND .env (which must stay strictly excluded from code tar)
	srcRepo := filepath.Join(tmpHome, "Projects", "demo-shelf")
	_ = os.MkdirAll(filepath.Join(srcRepo, "src"), 0755)
	runGitTestCmd(t, "", "init", srcRepo)
	runGitTestCmd(t, srcRepo, "config", "user.name", "Laptop A")
	runGitTestCmd(t, srcRepo, "config", "user.email", "laptop@real.dev")
	_ = os.WriteFile(filepath.Join(srcRepo, "README.md"), []byte("# Shelf\n"), 0644)
	runGitTestCmd(t, srcRepo, "add", "README.md")
	runGitTestCmd(t, srcRepo, "commit", "-m", "initial")

	_ = os.WriteFile(filepath.Join(srcRepo, "src", "feature.go"), []byte("package src\n// wip\n"), 0644)
	_ = os.WriteFile(filepath.Join(srcRepo, ".env"), []byte("RAW_SECRET=never_in_code_tar\n"), 0600)

	outShelf := filepath.Join(tmpHome, "demo.gmshelf")
	expRes, err := ExportRepoShelfBundle(ctx, ShelfExportOptions{
		RepoDir:    srcRepo,
		OutPath:    outShelf,
		Passphrase: "SyncPassword#2026",
		IncludeEnv: false,
	})
	if err != nil {
		t.Fatalf("ExportRepoShelfBundle failed: %v", err)
	}

	rawArchive, _ := os.ReadFile(outShelf)
	if strings.Contains(string(rawArchive), "RAW_SECRET") || strings.Contains(string(rawArchive), "never_in_code_tar") {
		t.Fatalf("plaintext .env secret leaked inside exported .gmshelf bytes!")
	}

	// Reject unpacking into pre-existing populated non-.git folder
	nonGitTarget := filepath.Join(tmpHome, "Projects", "populated-non-git")
	_ = os.MkdirAll(nonGitTarget, 0755)
	_ = os.WriteFile(filepath.Join(nonGitTarget, "important.txt"), []byte("keep"), 0644)
	if _, err := ImportRepoShelfBundle(ctx, db, userID, outShelf, nonGitTarget, "SyncPassword#2026", true); err == nil {
		t.Fatalf("expected import into pre-existing non-.git folder to fail closed")
	}

	// Clean unpack into new Laptop-B target creates valid .git repo & restores uncommitted file
	dstRepo := filepath.Join(tmpHome, "Projects", "demo-shelf-laptopB")
	impRes, err := ImportRepoShelfBundle(ctx, db, userID, outShelf, dstRepo, "SyncPassword#2026", true)
	if err != nil {
		t.Fatalf("ImportRepoShelfBundle failed: %v", err)
	}
	if impRes.FilesRestored < 1 || impRes.Manifest.SnapshotID != expRes.Manifest.SnapshotID {
		t.Fatalf("unexpected import result: %+v", impRes)
	}
	wipBytes, _ := os.ReadFile(filepath.Join(dstRepo, "src", "feature.go"))
	if !strings.Contains(string(wipBytes), "// wip") {
		t.Fatalf("expected untracked WIP feature.go restored cleanly, got %q", string(wipBytes))
	}
	if _, envStat := os.Lstat(filepath.Join(dstRepo, ".env")); !os.IsNotExist(envStat) {
		t.Fatalf("expected IncludeEnv=false NOT to materialize .env on target")
	}
}

func TestUntrustedTarGuard_RejectsSymlinksTraversalAndGitHooks(t *testing.T) {
	badPaths := []string{
		"../outside.txt",
		"foo/.git/hooks/post-checkout",
		"sub/.GIT./config",
		"sub/GIT~1/hooks/pre-commit",
		"sub/CON.txt",
		"/etc/passwd",
	}
	for _, p := range badPaths {
		if _, err := ValidateUntrustedArchivePath(p); err == nil {
			t.Fatalf("expected ValidateUntrustedArchivePath(%q) to reject dangerous path", p)
		}
	}

	// Craft malicious tar.gz containing a symlink -> block extraction
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{
		Name:     "evil-link",
		Typeflag: tar.TypeSymlink,
		Linkname: "../../../../etc/passwd",
		Mode:     0777,
	})
	_ = tw.Close()
	_ = gw.Close()

	tmpTarget := t.TempDir()
	if _, err := unpackSafeTarGz(tmpTarget, buf.Bytes()); err == nil {
		t.Fatalf("expected unpackSafeTarGz to reject symlink tar entry cleanly")
	}
}

func TestSmartSyncRouter_NDALANOnlyAndPinBruteForceLockout(t *testing.T) {
	t.Setenv("GITM_EXPERIMENTAL_LAN", "1")
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	// Initialize valid git repo
	repoDir := filepath.Join(tmpHome, "Projects", "nda-repo")
	_ = os.MkdirAll(repoDir, 0755)
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "user.name", "LAN Dev")
	runGitTestCmd(t, repoDir, "config", "user.email", "lan@real.dev")
	_ = os.WriteFile(filepath.Join(repoDir, "app.go"), []byte("package main\n"), 0644)
	runGitTestCmd(t, repoDir, "add", "app.go")
	runGitTestCmd(t, repoDir, "commit", "-m", "init")

	// Start TLS LAN Receiver on loopback with single-use PIN
	recvRoot := filepath.Join(tmpHome, "Projects", "Received")
	_ = os.MkdirAll(recvRoot, 0755)
	sess, err := StartLANReceiver(ctx, db, userID, recvRoot, "Pass#LAN", true)
	if err != nil {
		t.Fatalf("StartLANReceiver failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// 3 bad PIN attempts permanently lock/destroy the ephemeral pairing PIN
	for i := 0; i < 3; i++ {
		if _, pErr := PairWithLANPeer(ctx, sess.Address, "000000"); pErr == nil {
			t.Fatalf("expected wrong PIN #%d to fail", i+1)
		}
	}
	if _, pErr := PairWithLANPeer(ctx, sess.Address, sess.PairingPIN); pErr == nil {
		t.Fatalf("expected PIN to be locked/destroyed after 3 failed attempts")
	}

	// Start fresh session -> valid PIN succeeds -> Direct LAN RouteSmartSync succeeds!
	_ = sess.Close()
	sess2, err := StartLANReceiver(ctx, db, userID, recvRoot, "Pass#LAN", true)
	if err != nil {
		t.Fatalf("StartLANReceiver #2 failed: %v", err)
	}
	defer func() { _ = sess2.Close() }()

	peer, err := PairWithLANPeer(ctx, sess2.Address, sess2.PairingPIN)
	if err != nil || peer.TLSSPKIHash == "" {
		t.Fatalf("PairWithLANPeer valid PIN failed: %+v err=%v", peer, err)
	}

	// Test Strict NDA LAN-Only fails closed if Sync Folder exists but no peer reachable
	syncDir := filepath.Join(tmpHome, "OneDriveWork")
	_ = os.MkdirAll(syncDir, 0755)
	if _, rErr := RouteSmartSync(ctx, ShelfExportOptions{RepoDir: repoDir, Passphrase: "Pass#LAN"}, SyncConfig{
		Policy:       RoutingPolicyLANOnly,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
		SyncFolder:   syncDir,
	}, "127.0.0.1:1"); rErr == nil {
		t.Fatalf("expected LAN-Only NDA policy to refuse cloud sync folder fallback when LAN peer unreachable")
	}

	// Test Live Direct LAN delivery succeeds on paired peer
	res, err := RouteSmartSync(ctx, ShelfExportOptions{RepoDir: repoDir, Passphrase: "Pass#LAN"}, SyncConfig{
		Policy:       RoutingPolicyAuto,
		SyncScope:    "selected",
		WatchedRepos: []string{repoDir},
		SyncFolder:   syncDir,
	}, sess2.Address)
	if err != nil || res.RouteUsed != "lan-direct" {
		t.Fatalf("expected RouteUsed='lan-direct', got %+v err=%v", res, err)
	}
	if len(sess2.Received()) != 1 {
		t.Fatalf("expected 1 received repo manifest on receiver, got %d", len(sess2.Received()))
	}

	// Test Auto fallback writes cleanly to Sync Folder with 5-snapshot retention when LAN offline
	for i := 0; i < 7; i++ {
		resF, fErr := RouteSmartSync(ctx, ShelfExportOptions{RepoDir: repoDir, Passphrase: "Pass#LAN"}, SyncConfig{
			Policy:       RoutingPolicyFolder,
			SyncScope:    "selected",
			WatchedRepos: []string{repoDir},
			SyncFolder:   syncDir,
		}, "")
		if fErr != nil || resF.RouteUsed != "sync-folder" {
			t.Fatalf("folder fallback #%d failed: %+v err=%v", i, resF, fErr)
		}
	}
	snaps, err := ListSyncFolderSnapshots(syncDir)
	if err != nil || len(snaps) != maxFolderSnapshotsPerRepo {
		t.Fatalf("expected 5 retained folder snapshots after 7 pushes, got %d err=%v", len(snaps), err)
	}

	// Verify resolveSafeLANTargetDir strips traversal/flag/control bytes using strict alphabet allowlist
	badTarget, bErr := resolveSafeLANTargetDir(recvRoot, "../../--upload-pack=evil/repo\x00\n")
	if bErr != nil {
		t.Fatalf("resolveSafeLANTargetDir unexpected error: %v", bErr)
	}
	rel, relErr := filepath.Rel(recvRoot, badTarget)
	if relErr != nil || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, "/\\ \x00\n") {
		t.Fatalf("expected sanitized target strictly inside recvRoot, got target=%q rel=%q err=%v", badTarget, rel, relErr)
	}
}

func TestShelfManifestSanitizers_RejectOptionAndPathInjection(t *testing.T) {
	if got := sanitizeShelfBranchName("--upload-pack=evil"); got != "main" {
		t.Fatalf("expected option branch rejected to main, got %q", got)
	}
	if got := sanitizeShelfBranchName("feat/../HEAD"); got != "main" {
		t.Fatalf("expected traversal branch rejected to main, got %q", got)
	}
	if got := sanitizeShelfBranchName("feature/stage5-sync"); got != "feature/stage5-sync" {
		t.Fatalf("expected valid branch preserved, got %q", got)
	}

	validSHA := strings.Repeat("a1", 20)
	if got := sanitizeGitHexSHA(strings.ToUpper(validSHA)); got != validSHA {
		t.Fatalf("expected valid 40-char SHA normalized, got %q", got)
	}
	if got := sanitizeGitHexSHA("--is-ancestor"); got != "" {
		t.Fatalf("expected option flag SHA rejected, got %q", got)
	}
	if got := sanitizeGitHexSHA("not-hex-123"); got != "" {
		t.Fatalf("expected non-hex SHA rejected, got %q", got)
	}

	if got := sanitizeShelfSlugToken("../--evil\x00dev", "peer", 32); strings.ContainsAny(got, "./\\\x00-") && strings.HasPrefix(got, "-") {
		t.Fatalf("expected safe device slug, got %q", got)
	}
	if got := sanitizeShelfSlugToken("...---", "snap", 16); got != "snap" {
		t.Fatalf("expected fallback for punctuation-only slug, got %q", got)
	}
}
