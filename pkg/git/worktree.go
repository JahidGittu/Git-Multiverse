package git

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// IsValidGitWorktree strictly checks whether dir itself is an intact Git working tree root.
// It inspects only dir/.git directly via Lstat (never walking parent directories), validates
// core Git structure (HEAD, objects/, refs/ or packed-refs, or a valid worktree/submodule gitdir:),
// rejects symlinks/NTFS junctions, and rejects bare archive directories lacking a working tree.
func IsValidGitWorktree(dir string) bool {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return false
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return false
	}
	absDir = filepath.Clean(absDir)

	dirInfo, lErr := os.Lstat(absDir)
	if lErr != nil || !dirInfo.IsDir() || IsSymlinkOrJunction(absDir) {
		return false
	}

	dotGit := filepath.Join(absDir, ".git")
	dotInfo, dErr := os.Lstat(dotGit)
	if dErr != nil || IsSymlinkOrJunction(dotGit) {
		return false
	}

	if dotInfo.IsDir() {
		return isValidDotGitDir(dotGit)
	}
	if dotInfo.Mode().IsRegular() {
		return isValidDotGitPointerFile(absDir, dotGit)
	}
	return false
}

// ResolveGitWorktreeRoot returns the canonical Git working tree root if dir itself is a valid
// worktree OR is a regular non-symlink subdirectory inside an intact Git working tree.
// Bare repositories, broken .git stubs, and unrelated folders return ("", false).
func ResolveGitWorktreeRoot(dir string) (string, bool) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return "", false
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return "", false
	}
	absDir = filepath.Clean(absDir)

	if IsValidGitWorktree(absDir) {
		return absDir, true
	}
	if IsSymlinkOrJunction(absDir) {
		return "", false
	}
	info, sErr := os.Lstat(absDir)
	if sErr != nil || !info.IsDir() {
		return "", false
	}

	cmd := exec.Command("git", "-C", absDir, "rev-parse", "--show-toplevel")
	hideWindow(cmd)
	out, gErr := cmd.Output()
	if gErr != nil {
		return "", false
	}
	top := filepath.Clean(strings.TrimSpace(string(out)))
	if top == "" || !IsValidGitWorktree(top) {
		return "", false
	}
	return top, true
}

func isValidDotGitDir(dotGit string) bool {
	headInfo, err := os.Lstat(filepath.Join(dotGit, "HEAD"))
	if err != nil || !headInfo.Mode().IsRegular() {
		return false
	}
	objInfo, err := os.Lstat(filepath.Join(dotGit, "objects"))
	if err != nil || !objInfo.IsDir() {
		return false
	}
	hasRefsDir := false
	if refsInfo, rErr := os.Lstat(filepath.Join(dotGit, "refs")); rErr == nil && refsInfo.IsDir() {
		hasRefsDir = true
	}
	hasPackedRefs := false
	if prInfo, pErr := os.Lstat(filepath.Join(dotGit, "packed-refs")); pErr == nil && prInfo.Mode().IsRegular() {
		hasPackedRefs = true
	}
	if !hasRefsDir && !hasPackedRefs {
		return false
	}
	if isConfigDeclaredBare(filepath.Join(dotGit, "config")) {
		return false
	}
	return true
}

func isValidDotGitPointerFile(worktreeRoot, dotGitFile string) bool {
	data, err := os.ReadFile(dotGitFile)
	if err != nil || len(data) > 8192 {
		return false
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(strings.ToLower(line), "gitdir:") {
		return false
	}
	target := strings.TrimSpace(line[len("gitdir:"):])
	if target == "" {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(worktreeRoot, target)
	}
	target = filepath.Clean(target)
	tInfo, tErr := os.Lstat(target)
	if tErr != nil || !tInfo.IsDir() || IsSymlinkOrJunction(target) {
		return false
	}
	headInfo, hErr := os.Lstat(filepath.Join(target, "HEAD"))
	if hErr != nil || !headInfo.Mode().IsRegular() {
		return false
	}
	if oInfo, oErr := os.Lstat(filepath.Join(target, "objects")); oErr == nil && oInfo.IsDir() {
		return true
	}
	if cInfo, cErr := os.Lstat(filepath.Join(target, "commondir")); cErr == nil && cInfo.Mode().IsRegular() {
		return true
	}
	return false
}

func isConfigDeclaredBare(configPath string) bool {
	data, err := os.ReadFile(configPath)
	if err != nil || len(data) == 0 {
		return false
	}
	inCore := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			inCore = sec == "core"
			continue
		}
		if inCore {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "bare") {
				val := strings.ToLower(strings.TrimSpace(parts[1]))
				return val == "true" || val == "yes" || val == "1"
			}
		}
	}
	return false
}
