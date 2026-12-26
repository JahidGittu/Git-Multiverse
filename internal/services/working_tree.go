package services

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// WorkingTreeFile describes a single dirty, staged, or untracked path in a repo.
type WorkingTreeFile struct {
	Path      string `json:"path"`
	OrigPath  string `json:"origPath,omitempty"`
	Code      string `json:"code"`
	Status    string `json:"status"`
	Staged    bool   `json:"staged"`
	Unstaged  bool   `json:"unstaged"`
	Sensitive bool   `json:"sensitive"`
	Oversized bool   `json:"oversized"`
}

// WorkingTreeStatus captures branch, upstream, and modified-file readiness for the workbench.
type WorkingTreeStatus struct {
	RepoPath        string            `json:"repoPath"`
	CurrentBranch   string            `json:"currentBranch"`
	Upstream        string            `json:"upstream,omitempty"`
	AheadCount      int               `json:"aheadCount"`
	BehindCount     int               `json:"behindCount"`
	DetachedHEAD    bool              `json:"detachedHead"`
	Files           []WorkingTreeFile `json:"files"`
	StagedCount     int               `json:"stagedCount"`
	UnstagedCount   int               `json:"unstagedCount"`
	UntrackedCount  int               `json:"untrackedCount"`
	ConflictedCount int               `json:"conflictedCount"`
	InProgressOp    string            `json:"inProgressOp,omitempty"`
	Clean           bool              `json:"clean"`
	CanUndoCommit   bool              `json:"canUndoCommit"`
}

// RepoOpState describes in-progress Git merge/rebase/cherry-pick/revert operations and unmerged paths.
type RepoOpState struct {
	GitDir        string   `json:"gitDir"`
	InMerge       bool     `json:"inMerge"`
	InRebase      bool     `json:"inRebase"`
	InCherryPick  bool     `json:"inCherryPick"`
	InRevert      bool     `json:"inRevert"`
	InBisect      bool     `json:"inBisect"`
	DetachedHEAD  bool     `json:"detachedHead"`
	UnmergedPaths []string `json:"unmergedPaths,omitempty"`
}

// OperationName returns the active in-progress operation label, or empty if none.
func (s *RepoOpState) OperationName() string {
	if s == nil {
		return ""
	}
	switch {
	case s.InMerge:
		return "merge"
	case s.InRebase:
		return "rebase"
	case s.InCherryPick:
		return "cherry-pick"
	case s.InRevert:
		return "revert"
	case s.InBisect:
		return "bisect"
	default:
		return ""
	}
}

// ConflictMarkerFinding identifies a leftover Git conflict marker in staged or tracked changes.
type ConflictMarkerFinding struct {
	File    string `json:"file"`
	LineNum int    `json:"lineNum"`
	Marker  string `json:"marker"`
}

// InspectRepoOpState detects in-progress merge/rebase/cherry-pick/revert operations and unmerged index paths
// using ResolveGitDir so linked worktrees and submodules are handled accurately.
func InspectRepoOpState(repoPath string) (*RepoOpState, error) {
	info, err := pkgGit.ResolveGitDir(repoPath)
	if err != nil {
		return nil, err
	}
	st := &RepoOpState{GitDir: info.GitDir}
	exists := func(name string) bool {
		_, sErr := os.Stat(filepath.Join(info.GitDir, name))
		return sErr == nil
	}
	st.InMerge = exists("MERGE_HEAD")
	st.InCherryPick = exists("CHERRY_PICK_HEAD")
	st.InRevert = exists("REVERT_HEAD")
	st.InRebase = exists("rebase-merge") || exists("rebase-apply")
	st.InBisect = exists("BISECT_LOG")
	if pkgGit.SafeReadOnly(info.TopLevel, "symbolic-ref", "--short", "-q", "HEAD").Run() != nil {
		st.DetachedHEAD = true
	}

	if raw, pErr := pkgGit.SafeReadOnly(info.TopLevel, "-c", "core.quotepath=false", "status", "--porcelain=v1", "-z").Output(); pErr == nil && len(raw) > 0 {
		entries := bytes.Split(raw, []byte{0})
		for i := 0; i < len(entries); i++ {
			rec := entries[i]
			if len(rec) < 4 {
				continue
			}
			x, y := rec[0], rec[1]
			relPath := filepath.ToSlash(string(rec[3:]))
			if (x == 'R' || x == 'C' || y == 'R' || y == 'C') && i+1 < len(entries) {
				i++
			}
			if (x == 'U' || y == 'U') || (x == 'A' && y == 'A') || (x == 'D' && y == 'D') {
				st.UnmergedPaths = append(st.UnmergedPaths, relPath)
			}
		}
	}
	return st, nil
}

// FindStagedConflictMarkers scans staged additions (and optionally tracked working-tree diffs for `commit -a`)
// for Git conflict markers (`<<<<<<<`, `>>>>>>>`, `|||||||`). Does NOT false-positive on lone Markdown `=======` underlines.
func FindStagedConflictMarkers(repoPath string, includeTrackedWorktree bool) ([]ConflictMarkerFinding, error) {
	info, err := pkgGit.ResolveGitDir(repoPath)
	if err != nil {
		return nil, err
	}
	var findings []ConflictMarkerFinding
	seen := make(map[string]bool)

	scanDiffOutput := func(args ...string) {
		out, _ := pkgGit.SafeReadOnly(info.TopLevel, args...).Output()
		if len(out) == 0 {
			return
		}
		curFile := ""
		curLine := 0
		for _, ln := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
			if strings.HasPrefix(ln, "+++ b/") {
				curFile = strings.TrimPrefix(ln, "+++ b/")
				continue
			}
			if strings.HasPrefix(ln, "@@ ") {
				// Parse +start[,count]
				if plusIdx := strings.Index(ln, " +"); plusIdx >= 0 {
					rest := ln[plusIdx+2:]
					if sp := strings.IndexAny(rest, ", "); sp >= 0 {
						rest = rest[:sp]
					}
					if n, nErr := strconv.Atoi(rest); nErr == nil {
						curLine = n - 1
					}
				}
				continue
			}
			if strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++ ") {
				curLine++
				body := ln[1:]
				marker := matchConflictMarkerLine(body)
				if marker != "" {
					key := fmt.Sprintf("%s:%d:%s", curFile, curLine, marker)
					if !seen[key] {
						seen[key] = true
						findings = append(findings, ConflictMarkerFinding{
							File:    curFile,
							LineNum: curLine,
							Marker:  marker,
						})
					}
				}
			}
		}
	}

	scanDiffOutput("diff", "--cached", "--no-color", "-U0", "--no-ext-diff")
	if includeTrackedWorktree {
		scanDiffOutput("diff", "--no-color", "-U0", "--no-ext-diff")
	}
	return findings, nil
}

func matchConflictMarkerLine(line string) string {
	trimmedRight := strings.TrimRight(line, " \t\r")
	if strings.HasPrefix(line, "<<<<<<<") && (len(trimmedRight) == 7 || line[7] == ' ' || line[7] == '\t') {
		return "<<<<<<<"
	}
	if strings.HasPrefix(line, ">>>>>>>") && (len(trimmedRight) == 7 || line[7] == ' ' || line[7] == '\t') {
		return ">>>>>>>"
	}
	if strings.HasPrefix(line, "|||||||") && (len(trimmedRight) == 7 || line[7] == ' ' || line[7] == '\t') {
		return "|||||||"
	}
	return ""
}

// RepoBranchInfo represents a local branch with optional upstream ahead/behind counts.
type RepoBranchInfo struct {
	Name     string `json:"name"`
	Current  bool   `json:"current"`
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
}

// SafeCommitResult summarizes a guarded commit attempt.
type SafeCommitResult struct {
	Success     bool   `json:"success"`
	CommitHash  string `json:"commitHash,omitempty"`
	Summary     string `json:"summary"`
	AuthorName  string `json:"authorName,omitempty"`
	AuthorEmail string `json:"authorEmail,omitempty"`
	BlockedBy   string `json:"blockedBy,omitempty"` // "identity" | "secret" | "empty" | "lock"
}

// SafePushResult summarizes a pre-flight checked push attempt.
type SafePushResult struct {
	Success    bool                  `json:"success"`
	Summary    string                `json:"summary"`
	BlockedBy  string                `json:"blockedBy,omitempty"` // "identity" | "secret" | "large-file" | "auth-403" | "non-fast-forward" | "lock" | "detached"
	Inspection *RepoConfigInspection `json:"inspection,omitempty"`
}

// SafeSyncResult captures pull --rebase --autostash outcomes including conflict pause state.
type SafeSyncResult struct {
	Success  bool   `json:"success"`
	Summary  string `json:"summary"`
	Conflict bool   `json:"conflict"`
}

func validateWorkingRepo(repoPath string) (string, error) {
	safeDir, err := ValidateSafeDirectoryPath(repoPath)
	if err != nil {
		return "", err
	}
	if !IsGitRepositoryDir(safeDir) {
		return "", fmt.Errorf("not a Git repository: %s", safeDir)
	}
	return safeDir, nil
}

func sanitizeRepoRelPath(absRepo, rawRel string) (string, error) {
	trimmed := strings.TrimSpace(strings.Trim(rawRel, `"`))
	if trimmed == "" {
		return "", fmt.Errorf("file path is required")
	}
	slash := strings.TrimPrefix(filepath.ToSlash(trimmed), "./")
	if strings.HasPrefix(slash, "/") || strings.Contains(slash, ":") || strings.HasPrefix(slash, ".git/") || slash == ".git" {
		return "", fmt.Errorf("unsafe repository path: %q", rawRel)
	}
	cleaned := filepath.Clean(filepath.FromSlash(slash))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes repository: %q", rawRel)
	}
	joined := filepath.Join(absRepo, cleaned)
	relCheck, rErr := filepath.Rel(absRepo, joined)
	if rErr != nil || strings.HasPrefix(relCheck, "..") {
		return "", fmt.Errorf("path outside repository: %q", rawRel)
	}
	return filepath.ToSlash(cleaned), nil
}

func sanitizeRepoRelPaths(absRepo string, relPaths []string) ([]string, error) {
	out := make([]string, 0, len(relPaths))
	seen := make(map[string]bool, len(relPaths))
	for _, p := range relPaths {
		clean, err := sanitizeRepoRelPath(absRepo, p)
		if err != nil {
			return nil, err
		}
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out, nil
}

// EnsureUndoSafetyRef creates a lightweight recovery ref under refs/gitm-undo/ before history-changing actions.
func EnsureUndoSafetyRef(repoPath, label string) string {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return ""
	}
	headOut, hErr := HiddenCmd("git", "-C", absPath, "rev-parse", "--verify", "-q", "HEAD").Output()
	if hErr != nil {
		return ""
	}
	sha := strings.TrimSpace(string(headOut))
	if sha == "" {
		return ""
	}
	safeLabel := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, strings.TrimSpace(label))
	if safeLabel == "" {
		safeLabel = "snapshot"
	}
	refName := fmt.Sprintf("refs/gitm-undo/%d-%s", time.Now().UTC().UnixNano(), safeLabel)
	_ = HiddenCmd("git", "-C", absPath, "update-ref", refName, sha).Run()

	// Prune older safety snapshots beyond the newest 15
	if refsOut, rErr := HiddenCmd("git", "-C", absPath, "for-each-ref", "--sort=-committerdate", "--format=%(refname)", "refs/gitm-undo/").Output(); rErr == nil {
		lines := strings.Split(strings.TrimSpace(string(refsOut)), "\n")
		for i := 15; i < len(lines); i++ {
			if old := strings.TrimSpace(lines[i]); old != "" {
				_ = HiddenCmd("git", "-C", absPath, "update-ref", "-d", old).Run()
			}
		}
	}
	return refName
}

// GetRepoWorkingTree inspects current branch, upstream drift, and dirty/staged/untracked files cleanly.
func GetRepoWorkingTree(repoPath string) (*WorkingTreeStatus, error) {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return nil, err
	}
	st := &WorkingTreeStatus{
		RepoPath: absPath,
		Files:    []WorkingTreeFile{},
	}

	if opState, opErr := InspectRepoOpState(absPath); opErr == nil && opState != nil {
		st.InProgressOp = opState.OperationName()
	}

	if brOut, err := pkgGit.SafeReadOnly(absPath, "symbolic-ref", "--short", "-q", "HEAD").Output(); err == nil {
		st.CurrentBranch = strings.TrimSpace(string(brOut))
	} else {
		st.DetachedHEAD = true
		if revOut, rErr := pkgGit.SafeReadOnly(absPath, "rev-parse", "--short", "HEAD").Output(); rErr == nil {
			st.CurrentBranch = "detached@" + strings.TrimSpace(string(revOut))
		}
	}

	if upOut, err := HiddenCmd("git", "-C", absPath, "rev-parse", "--abbrev-ref", "@{u}").Output(); err == nil {
		st.Upstream = strings.TrimSpace(string(upOut))
		if cntOut, cErr := HiddenCmd("git", "-C", absPath, "rev-list", "--left-right", "--count", "@{u}...HEAD").Output(); cErr == nil {
			parts := strings.Fields(string(cntOut))
			if len(parts) == 2 {
				st.BehindCount, _ = strconv.Atoi(parts[0])
				st.AheadCount, _ = strconv.Atoi(parts[1])
			}
		}
	} else if _, rErr := HiddenCmd("git", "-C", absPath, "for-each-ref", "--count=1", "refs/remotes/").Output(); rErr == nil {
		if cntOut, cErr := HiddenCmd("git", "-C", absPath, "rev-list", "--count", "HEAD", "--not", "--remotes").Output(); cErr == nil {
			st.AheadCount, _ = strconv.Atoi(strings.TrimSpace(string(cntOut)))
		}
	}

	if _, pErr := HiddenCmd("git", "-C", absPath, "rev-parse", "--verify", "-q", "HEAD~1").Output(); pErr == nil {
		st.CanUndoCommit = true
	}

	raw, pErr := HiddenCmd("git", "-C", absPath, "-c", "core.quotepath=false", "status", "--porcelain=v1", "-z").Output()
	if pErr == nil && len(raw) > 0 {
		entries := bytes.Split(raw, []byte{0})
		for i := 0; i < len(entries); i++ {
			rec := entries[i]
			if len(rec) < 4 {
				continue
			}
			x, y := rec[0], rec[1]
			relPath := string(rec[3:])
			origPath := ""
			if (x == 'R' || x == 'C' || y == 'R' || y == 'C') && i+1 < len(entries) {
				origPath = string(entries[i+1])
				i++
			}
			code := string([]byte{x, y})
			isConflict := (x == 'U' || y == 'U') || (x == 'A' && y == 'A') || (x == 'D' && y == 'D')
			isUntracked := x == '?' && y == '?'
			staged := !isUntracked && !isConflict && x != ' '
			unstaged := isUntracked || isConflict || y != ' '

			statusLabel := "modified"
			switch {
			case isConflict:
				statusLabel = "conflicted"
				st.ConflictedCount++
			case isUntracked:
				statusLabel = "untracked"
				st.UntrackedCount++
			case x == 'R' || y == 'R':
				statusLabel = "renamed"
			case x == 'D' || y == 'D':
				statusLabel = "deleted"
			case x == 'A':
				statusLabel = "added"
			}
			if staged {
				st.StagedCount++
			}
			if unstaged && !isUntracked && !isConflict {
				st.UnstagedCount++
			}

			slashRel := filepath.ToSlash(relPath)
			st.Files = append(st.Files, WorkingTreeFile{
				Path:      slashRel,
				OrigPath:  filepath.ToSlash(origPath),
				Code:      code,
				Status:    statusLabel,
				Staged:    staged,
				Unstaged:  unstaged,
				Sensitive: isSensitiveRepoPath(absPath, slashRel, staged),
				Oversized: stagedOrDiskSize(absPath, slashRel) >= largeBlobWarningBytes,
			})
		}
	}
	st.Clean = len(st.Files) == 0
	return st, nil
}

// GetRepoFileDiff returns a safe unified diff (or untracked file preview) capped for snappy UI rendering.
func GetRepoFileDiff(repoPath, relPath string, staged bool) (string, error) {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return "", err
	}
	cleanRel, err := sanitizeRepoRelPath(absPath, relPath)
	if err != nil {
		return "", err
	}

	args := []string{"-C", absPath, "-c", "core.quotepath=false", "diff", "--no-color"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", filepath.FromSlash(cleanRel))
	out, dErr := HiddenCmd("git", args...).Output()
	text := strings.TrimRight(string(bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n"))), "\n")

	if dErr == nil && text == "" && !staged {
		diskPath := filepath.Join(absPath, filepath.FromSlash(cleanRel))
		// R17: Stat BEFORE reading! Never os.ReadFile huge untracked files (OOM protection).
		const maxUntrackedStatBytes int64 = 1 * 1024 * 1024 // 1 MiB
		const maxPreviewBytes int64 = 24 * 1024
		const binaryProbeBytes = 8 * 1024
		if info, sErr := os.Stat(diskPath); sErr == nil && !info.IsDir() {
			if info.Size() > maxUntrackedStatBytes {
				mb := float64(info.Size()) / (1024 * 1024)
				return fmt.Sprintf("--- /dev/null\n+++ b/%s\n@@ [large file, %.1f MB (%d bytes), not previewed] @@", cleanRel, mb, info.Size()), nil
			}
			f, oErr := os.Open(diskPath)
			if oErr == nil {
				raw, rErr := io.ReadAll(io.LimitReader(f, maxPreviewBytes+1))
				_ = f.Close()
				if rErr == nil {
					probe := raw[:minInt(len(raw), binaryProbeBytes)]
					if bytes.IndexByte(probe, 0) >= 0 || !utf8.Valid(probe) {
						return fmt.Sprintf("--- /dev/null\n+++ b/%s\n@@ [binary file preview omitted: %d bytes] @@", cleanRel, info.Size()), nil
					}
					truncated := int64(len(raw)) > maxPreviewBytes || info.Size() > maxPreviewBytes
					if int64(len(raw)) > maxPreviewBytes {
						raw = raw[:maxPreviewBytes]
					}
					lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
					var sb strings.Builder
					fmt.Fprintf(&sb, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", cleanRel, len(lines))
					for i, ln := range lines {
						if i >= 260 {
							sb.WriteString("... (untracked preview truncated)\n")
							break
						}
						sb.WriteByte('+')
						sb.WriteString(ln)
						sb.WriteByte('\n')
					}
					if truncated {
						sb.WriteString("... (file exceeds 24 KB preview limit)\n")
					}
					return strings.TrimRight(sb.String(), "\n"), nil
				}
			}
		}
	}

	const maxDiffBytes = 64 * 1024
	if len(text) > maxDiffBytes {
		text = text[:maxDiffBytes] + "\n... (diff truncated at 64 KB for readability)"
	}
	if text == "" {
		return "(No textual diff available for this file selection.)", nil
	}
	return text, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// StageRepoFiles stages specific relative paths (or all changes if relPaths is empty).
func StageRepoFiles(repoPath string, relPaths []string) error {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return err
	}
	if len(relPaths) == 0 {
		if out, err := runGitCombinedInDir(absPath, "add", "-A"); err != nil {
			return fmt.Errorf("stage all failed: %s (%w)", out, err)
		}
		return nil
	}
	clean, err := sanitizeRepoRelPaths(absPath, relPaths)
	if err != nil {
		return err
	}
	args := append([]string{"add", "-A", "--"}, clean...)
	if out, err := runGitCombinedInDir(absPath, args...); err != nil {
		return fmt.Errorf("stage failed: %s (%w)", out, err)
	}
	return nil
}

// UnstageRepoFiles removes paths from the index cleanly (even on unborn initial commits).
func UnstageRepoFiles(repoPath string, relPaths []string) error {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return err
	}
	unborn := HiddenCmd("git", "-C", absPath, "rev-parse", "--verify", "-q", "HEAD").Run() != nil
	if len(relPaths) == 0 {
		if unborn {
			out, rErr := runGitCombinedInDir(absPath, "rm", "--cached", "-r", "-q", ".")
			if rErr != nil {
				return fmt.Errorf("unstage all failed: %s (%w)", out, rErr)
			}
			return nil
		}
		if out, rErr := runGitCombinedInDir(absPath, "reset", "-q", "HEAD"); rErr != nil {
			return fmt.Errorf("unstage all failed: %s (%w)", out, rErr)
		}
		return nil
	}
	clean, err := sanitizeRepoRelPaths(absPath, relPaths)
	if err != nil {
		return err
	}
	if unborn {
		args := append([]string{"rm", "--cached", "-r", "-q", "--"}, clean...)
		if out, rErr := runGitCombinedInDir(absPath, args...); rErr != nil {
			return fmt.Errorf("unstage failed: %s (%w)", out, rErr)
		}
		return nil
	}
	args := append([]string{"reset", "-q", "HEAD", "--"}, clean...)
	if out, rErr := runGitCombinedInDir(absPath, args...); rErr != nil {
		return fmt.Errorf("unstage failed: %s (%w)", out, rErr)
	}
	return nil
}

// DiscardRepoFiles discards explicit working-tree modifications or untracked files safely.
func DiscardRepoFiles(repoPath string, relPaths []string) (int, error) {
	if len(relPaths) == 0 {
		return 0, fmt.Errorf("select at least one file to discard")
	}
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return 0, err
	}
	clean, err := sanitizeRepoRelPaths(absPath, relPaths)
	if err != nil {
		return 0, err
	}
	st, err := GetRepoWorkingTree(absPath)
	if err != nil {
		return 0, err
	}
	statusMap := make(map[string]WorkingTreeFile, len(st.Files))
	for _, f := range st.Files {
		statusMap[f.Path] = f
	}
	discarded := 0
	for _, rel := range clean {
		f, ok := statusMap[rel]
		if !ok {
			continue
		}
		if f.Status == "untracked" {
			if out, cErr := runGitCombinedInDir(absPath, "clean", "-fd", "--", rel); cErr != nil {
				return discarded, fmt.Errorf("remove untracked '%s' failed: %s (%w)", rel, out, cErr)
			}
			discarded++
			continue
		}
		if f.Staged {
			_ = UnstageRepoFiles(absPath, []string{rel})
		}
		if out, cErr := runGitCombinedInDir(absPath, "checkout", "--", rel); cErr != nil {
			return discarded, fmt.Errorf("discard '%s' failed: %s (%w)", rel, out, cErr)
		}
		discarded++
	}
	return discarded, nil
}

// AddFileToRepoGitignore unstages a path if staged and appends it to <repo>/.gitignore cleanly.
func AddFileToRepoGitignore(repoPath, relPath string) error {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return err
	}
	cleanRel, err := sanitizeRepoRelPath(absPath, relPath)
	if err != nil {
		return err
	}
	_ = UnstageRepoFiles(absPath, []string{cleanRel})
	appendIgnorePatternIfMissing(absPath, cleanRel)
	return nil
}

// SafeCommitRepo validates identity, stale index.lock, staged files, and .env/secret rules before committing.
func SafeCommitRepo(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoPath, message string, stageAll, allowMismatch bool) (*SafeCommitResult, error) {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return nil, err
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		return &SafeCommitResult{BlockedBy: "empty", Summary: "Enter a commit message before committing."}, nil
	}
	if locked, stale, lockPath, _ := CheckRepoIndexLock(absPath); locked {
		if stale {
			if _, cErr := ClearStaleIndexLock(absPath); cErr != nil {
				return &SafeCommitResult{BlockedBy: "lock", Summary: cErr.Error()}, nil
			}
		} else {
			return &SafeCommitResult{
				BlockedBy: "lock",
				Summary:   fmt.Sprintf("Another Git process holds %s right now.", lockPath),
			}, nil
		}
	}

	insp, iErr := InspectRepoConfig(db, ctx, userID, absPath)
	if iErr != nil {
		return nil, iErr
	}
	effName := strings.TrimSpace(insp.EffectiveName)
	effEmail := strings.TrimSpace(insp.EffectiveEmail)
	if isMissingOrPlaceholderGitIdentity(effName, effEmail) {
		return &SafeCommitResult{
			BlockedBy: "identity",
			Summary:   "No valid Git author identity is configured for this repository. Select an account above first.",
		}, nil
	}
	if !allowMismatch {
		for _, iss := range insp.Issues {
			if iss.ID == "remote-account-mismatch" {
				return &SafeCommitResult{
					BlockedBy: "identity",
					Summary:   iss.RootCause,
				}, nil
			}
		}
	}

	// R8: Refuse committing while unresolved merge/rebase/cherry-pick/revert conflicts exist.
	if opState, opErr := InspectRepoOpState(absPath); opErr == nil && opState != nil && len(opState.UnmergedPaths) > 0 {
		opLabel := opState.OperationName()
		if opLabel == "" {
			opLabel = "merge/rebase"
		}
		return &SafeCommitResult{
			BlockedBy: "conflict",
			Summary:   fmt.Sprintf("Blocked commit during %s: %d unresolved conflicted file(s): %s. Resolve conflicts before committing.", opLabel, len(opState.UnmergedPaths), strings.Join(opState.UnmergedPaths, ", ")),
		}, nil
	}

	if stageAll {
		if sErr := StageRepoFiles(absPath, nil); sErr != nil {
			return nil, sErr
		}
	}

	if IsAutoShadowEnabled(absPath) {
		if _, shErr := AutoShadowRepoEnvFiles(absPath, AutoShadowOptions{StageEncrypted: true}); shErr != nil {
			return &SafeCommitResult{
				BlockedBy: "secret",
				Summary:   fmt.Sprintf("Auto-shadow .env encryption failed: %v", shErr),
			}, nil
		}
	}

	// Verify there are actually staged changes before invoking git commit
	wt, wErr := GetRepoWorkingTree(absPath)
	if wErr != nil {
		return nil, wErr
	}
	if wt.ConflictedCount > 0 {
		return &SafeCommitResult{
			BlockedBy: "conflict",
			Summary:   fmt.Sprintf("Blocked commit: %d file(s) still have unresolved merge conflicts.", wt.ConflictedCount),
		}, nil
	}
	if wt.StagedCount == 0 {
		return &SafeCommitResult{
			BlockedBy: "empty",
			Summary:   "No staged files to commit. Stage modified files or use Commit All.",
		}, nil
	}

	// R8: Scan staged additions for leftover conflict markers (<<<<<<< / >>>>>>> / |||||||).
	if markers, mErr := FindStagedConflictMarkers(absPath, false); mErr == nil && len(markers) > 0 {
		first := markers[0]
		return &SafeCommitResult{
			BlockedBy: "conflict",
			Summary:   fmt.Sprintf("Blocked commit: unresolved conflict marker (%s) in %s line %d. Resolve conflict markers before committing.", first.Marker, first.File, first.LineNum),
		}, nil
	}

	safety, sErr := InspectRepoPreCommitSafety(absPath)
	if sErr == nil && safety != nil {
		if len(safety.EnvFiles) > 0 {
			return &SafeCommitResult{
				BlockedBy: "secret",
				Summary:   fmt.Sprintf("Blocked staged secret/env file: %s (click Ignore in .gitignore before committing)", strings.Join(safety.EnvFiles, ", ")),
			}, nil
		}
		if len(safety.SecretFindings) > 0 {
			first := safety.SecretFindings[0]
			return &SafeCommitResult{
				BlockedBy: "secret",
				Summary:   fmt.Sprintf("Blocked staged %s in %s line %d (%s)", first.RuleName, first.File, first.LineNum, first.Snippet),
			}, nil
		}
	}

	out, cErr := runGitCombinedInDir(absPath, "-c", "user.name="+effName, "-c", "user.email="+effEmail, "commit", "-m", msg)
	if cErr != nil {
		return nil, fmt.Errorf("commit failed: %s (%w)", out, cErr)
	}
	hashOut, _ := HiddenCmd("git", "-C", absPath, "rev-parse", "--short", "HEAD").Output()
	shortHash := strings.TrimSpace(string(hashOut))
	return &SafeCommitResult{
		Success:     true,
		CommitHash:  shortHash,
		AuthorName:  effName,
		AuthorEmail: effEmail,
		Summary:     fmt.Sprintf("Committed %s as %s <%s>", shortHash, effName, effEmail),
	}, nil
}

// SafePushRepo validates pre-push safety and runs a non-hanging git push with 403 auto-diagnosis on failure.
func SafePushRepo(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoPath string, allowOverride bool) (*SafePushResult, error) {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return nil, err
	}
	if locked, stale, lockPath, _ := CheckRepoIndexLock(absPath); locked {
		if stale {
			if _, cErr := ClearStaleIndexLock(absPath); cErr != nil {
				return &SafePushResult{BlockedBy: "lock", Summary: cErr.Error()}, nil
			}
		} else {
			return &SafePushResult{BlockedBy: "lock", Summary: fmt.Sprintf("Active Git lock present: %s", lockPath)}, nil
		}
	}

	safety, sErr := InspectRepoPrePushSafety(absPath)
	if sErr == nil && safety != nil {
		if safety.DetachedHEAD {
			return &SafePushResult{
				BlockedBy: "detached",
				Summary:   "Repository is in detached HEAD state. Switch or create a branch first.",
			}, nil
		}
		if len(safety.EnvFiles) > 0 {
			return &SafePushResult{
				BlockedBy: "secret",
				Summary:   fmt.Sprintf("Blocked push: unpushed secret file %s would leak (use Scrub in Identity & Auth).", strings.Join(safety.EnvFiles, ", ")),
			}, nil
		}
		if len(safety.LargeFiles) > 0 {
			return &SafePushResult{
				BlockedBy: "large-file",
				Summary:   fmt.Sprintf("Blocked push: unpushed file %s exceeds 95 MB GitHub limit.", safety.LargeFiles[0].File),
			}, nil
		}
	}

	if !allowOverride {
		if mismatched, mErr := FindMismatchedCommits(absPath, 30); mErr == nil {
			unpushed := 0
			expEmail := ""
			for _, m := range mismatched {
				if !m.IsPushed {
					unpushed++
					expEmail = m.ExpectedEmail
				}
			}
			if unpushed > 0 {
				return &SafePushResult{
					BlockedBy: "identity",
					Summary:   fmt.Sprintf("%d unpushed commit(s) use a wrong email instead of <%s>. Fix emails in Identity & Auth first.", unpushed, expEmail),
				}, nil
			}
		}
	}

	pushArgs := []string{"-C", absPath, "push"}
	if safety != nil && !safety.UpstreamTracking && safety.CurrentBranch != "" {
		pushArgs = append(pushArgs, "-u", "origin", safety.CurrentBranch)
	}
	cmd := HiddenCmd("git", pushArgs...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	outBytes, pErr := cmd.CombinedOutput()
	outText := strings.TrimSpace(string(outBytes))
	if pErr == nil {
		summary := "Pushed commits to remote."
		if safety != nil && safety.CurrentBranch != "" {
			summary = fmt.Sprintf("Pushed branch %s cleanly.", safety.CurrentBranch)
		}
		return &SafePushResult{Success: true, Summary: summary}, nil
	}

	low := strings.ToLower(outText)
	blocked := "push-error"
	switch {
	case strings.Contains(low, "gh013") || strings.Contains(low, "push protection") || strings.Contains(low, "push declined due to repository rule violations"):
		blocked = "secret"
	case strings.Contains(low, "gh001") || strings.Contains(low, "exceeds github's file size limit") || strings.Contains(low, "large files detected"):
		blocked = "large-file"
	case strings.Contains(low, "gh006") ||
		strings.Contains(low, "protected branch") ||
		strings.Contains(low, "changes must be made through a pull request") ||
		strings.Contains(low, "required status check"):
		blocked = "protected-branch"
	case strings.Contains(low, "saml") ||
		strings.Contains(low, "sso") ||
		strings.Contains(low, "403") ||
		strings.Contains(low, "401") ||
		strings.Contains(low, "http basic: access denied") ||
		strings.Contains(low, "resource not accessible by personal access token") ||
		strings.Contains(low, "not allowed to push") ||
		strings.Contains(low, "not allowed to upload") ||
		strings.Contains(low, "permission") ||
		strings.Contains(low, "authentication failed") ||
		strings.Contains(low, "could not read username"):
		blocked = "auth-403"
	case strings.Contains(low, "non-fast-forward") || strings.Contains(low, "fetch first") || (strings.Contains(low, "[rejected]") && !strings.Contains(low, "[remote rejected]")):
		blocked = "non-fast-forward"
	}
	insp, _ := AnalyzeAndDiagnoseError(db, ctx, userID, absPath, outText)
	return &SafePushResult{
		Success:    false,
		BlockedBy:  blocked,
		Summary:    outText,
		Inspection: insp,
	}, nil
}

// SafeSyncRepo runs pull --rebase --autostash safely after clearing stale locks.
func SafeSyncRepo(repoPath string) (*SafeSyncResult, error) {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return nil, err
	}
	if locked, stale, lockPath, _ := CheckRepoIndexLock(absPath); locked {
		if stale {
			if _, cErr := ClearStaleIndexLock(absPath); cErr != nil {
				return nil, cErr
			}
		} else {
			return &SafeSyncResult{Summary: fmt.Sprintf("Active Git lock present: %s", lockPath)}, nil
		}
	}
	_ = EnsureUndoSafetyRef(absPath, "pre-sync")
	cmd := HiddenCmd("git", "-C", absPath, "pull", "--rebase", "--autostash")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	outBytes, pErr := cmd.CombinedOutput()
	outText := strings.TrimSpace(string(outBytes))
	if pErr != nil {
		low := strings.ToLower(outText)
		if strings.Contains(low, "conflict") || strings.Contains(low, "could not apply") {
			return &SafeSyncResult{
				Success:  false,
				Conflict: true,
				Summary:  "Sync paused due to a merge conflict. Resolve conflicts or run `git rebase --abort`.",
			}, nil
		}
		return &SafeSyncResult{Success: false, Summary: outText}, nil
	}
	if outText == "" {
		outText = "Branch is up to date."
	}
	return &SafeSyncResult{Success: true, Summary: outText}, nil
}

// ListRepoBranches lists local branches cleanly with active indicator and ahead/behind telemetry.
func ListRepoBranches(repoPath string) ([]RepoBranchInfo, error) {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return nil, err
	}
	out, err := HiddenCmd("git", "-C", absPath, "for-each-ref", "--format=%(HEAD)\t%(refname:short)\t%(upstream:short)\t%(upstream:track,nobracket)", "refs/heads/").Output()
	if err != nil {
		return nil, err
	}
	var branches []RepoBranchInfo
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		name := ""
		if len(cols) >= 2 {
			name = strings.TrimSpace(cols[1])
		}
		if name == "" {
			continue
		}
		info := RepoBranchInfo{
			Name:    name,
			Current: strings.TrimSpace(cols[0]) == "*",
		}
		if len(cols) >= 3 {
			info.Upstream = strings.TrimSpace(cols[2])
		}
		if len(cols) >= 4 {
			track := strings.TrimSpace(cols[3])
			for _, part := range strings.Split(track, ",") {
				fields := strings.Fields(strings.TrimSpace(part))
				if len(fields) == 2 {
					n, _ := strconv.Atoi(fields[1])
					switch fields[0] {
					case "ahead":
						info.Ahead = n
					case "behind":
						info.Behind = n
					}
				}
			}
		}
		branches = append(branches, info)
	}
	return branches, nil
}

// SwitchOrCreateBranch checks out an existing branch or creates a new branch cleanly.
func SwitchOrCreateBranch(repoPath, branchName string, createNew bool) error {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return err
	}
	cleanBranch := strings.TrimSpace(branchName)
	if cleanBranch == "" || strings.ContainsAny(cleanBranch, " \t\r\n~^:?*[\\") || strings.HasPrefix(cleanBranch, "-") {
		return fmt.Errorf("invalid branch name: %q", branchName)
	}
	args := []string{"switch"}
	if createNew {
		args = append(args, "-c")
	}
	args = append(args, cleanBranch)
	if out, err := runGitCombinedInDir(absPath, args...); err != nil {
		return fmt.Errorf("branch switch failed: %s (%w)", out, err)
	}
	return nil
}

// UndoLastCommitSoft snapshots a recovery ref and undoes HEAD~1 while keeping all files staged.
func UndoLastCommitSoft(repoPath string) (string, error) {
	absPath, err := validateWorkingRepo(repoPath)
	if err != nil {
		return "", err
	}
	if err := HiddenCmd("git", "-C", absPath, "rev-parse", "--verify", "-q", "HEAD~1").Run(); err != nil {
		return "", fmt.Errorf("cannot undo the initial commit of a repository safely")
	}
	EnsureUndoSafetyRef(absPath, "pre-soft-undo")
	if out, err := runGitCombinedInDir(absPath, "reset", "--soft", "HEAD~1"); err != nil {
		return "", fmt.Errorf("soft undo failed: %s (%w)", out, err)
	}
	return "Undid last commit cleanly — your file changes remain staged.", nil
}
