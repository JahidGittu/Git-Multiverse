package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGitForTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %s (%v)", args, string(out), err)
	}
}

func TestIsValidGitWorktree_StrictValidation(t *testing.T) {
	tmp := t.TempDir()

	// 1. Plain directory without .git -> rejected
	plain := filepath.Join(tmp, "plain-folder")
	if err := os.MkdirAll(plain, 0755); err != nil {
		t.Fatal(err)
	}
	if IsValidGitWorktree(plain) {
		t.Fatalf("expected plain directory without .git to return false")
	}

	// 2. Empty fake .git directory (broken stub) -> rejected
	fakeStub := filepath.Join(tmp, "fake-stub")
	if err := os.MkdirAll(filepath.Join(fakeStub, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if IsValidGitWorktree(fakeStub) {
		t.Fatalf("expected empty .git stub to return false")
	}

	// 3. Broken .git pointer file pointing nowhere -> rejected
	brokenWorktree := filepath.Join(tmp, "broken-wt")
	if err := os.MkdirAll(brokenWorktree, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(brokenWorktree, ".git"), []byte("gitdir: ./does-not-exist\n"), 0644)
	if IsValidGitWorktree(brokenWorktree) {
		t.Fatalf("expected dangling .git pointer file to return false")
	}

	// 4. Bare repository -> rejected from working-tree project list
	bare := filepath.Join(tmp, "mirror.git")
	runGitForTest(t, tmp, "init", "--bare", bare)
	if IsValidGitWorktree(bare) {
		t.Fatalf("expected bare repository to return false for IsValidGitWorktree")
	}
	if _, ok := ResolveGitWorktreeRoot(bare); ok {
		t.Fatalf("expected bare repository to return false for ResolveGitWorktreeRoot")
	}

	// 5. Real intact repository + subfolder separation
	realRepo := filepath.Join(tmp, "real-app")
	runGitForTest(t, tmp, "init", realRepo)
	subDir := filepath.Join(realRepo, "src", "components")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	if !IsValidGitWorktree(realRepo) {
		t.Fatalf("expected valid repository root %s to return true", realRepo)
	}
	if IsValidGitWorktree(subDir) {
		t.Fatalf("expected plain subfolder %s inside repo to return false for strict IsValidGitWorktree", subDir)
	}
	resolved, ok := ResolveGitWorktreeRoot(subDir)
	wantRepo, wantErr := filepath.EvalSymlinks(realRepo)
	if wantErr != nil {
		wantRepo = realRepo
	}
	gotRepo, gotErr := filepath.EvalSymlinks(resolved)
	if gotErr != nil {
		gotRepo = resolved
	}
	fiGot, stGotErr := os.Stat(resolved)
	fiWant, stWantErr := os.Stat(realRepo)
	sameDir := stGotErr == nil && stWantErr == nil && os.SameFile(fiGot, fiWant)
	if !ok || (!sameDir && filepath.Clean(gotRepo) != filepath.Clean(wantRepo)) {
		t.Fatalf("expected ResolveGitWorktreeRoot(%s) == %s, got %q (ok=%v)", subDir, wantRepo, resolved, ok)
	}

	// 6. Real linked worktree (.git file pointing cleanly to .git/worktrees/...)
	_ = os.WriteFile(filepath.Join(realRepo, "README.md"), []byte("# app\n"), 0644)
	runGitForTest(t, realRepo, "config", "user.name", "Tester")
	runGitForTest(t, realRepo, "config", "user.email", "tester@real.dev")
	runGitForTest(t, realRepo, "add", "README.md")
	runGitForTest(t, realRepo, "commit", "-m", "init")
	wtDir := filepath.Join(tmp, "real-app-wt")
	runGitForTest(t, realRepo, "worktree", "add", "-b", "feat/x", wtDir)
	if !IsValidGitWorktree(wtDir) {
		t.Fatalf("expected valid linked worktree %s to return true", wtDir)
	}
}
