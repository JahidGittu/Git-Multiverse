package services

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
)

const (
	checkpointRefPrefix       = "refs/gitm-checkpoints/"
	maxCheckpointsPerRepo     = 20
	maxCheckpointAge          = 24 * time.Hour
	checkpointPruneMinBatch   = 5
)

// CheckpointInfo represents a non-destructive pre-AI restore point stored outside branch history.
type CheckpointInfo struct {
	ID            string    `json:"id"`
	Ref           string    `json:"ref"`
	WorktreeID    string    `json:"worktreeId,omitempty"`
	LegacyFlat    bool      `json:"legacyFlat,omitempty"`
	Commit        string    `json:"commit"`
	Message       string    `json:"message"`
	Branch        string    `json:"branch"`
	CreatedAt     time.Time `json:"createdAt"`
	BeforeRestore bool      `json:"beforeRestore"`
}

// CheckpointRestoreOptions controls cross-worktree and selective-path checkpoint restores.
type CheckpointRestoreOptions struct {
	Force bool
	Paths []string
}

// CheckpointRestoreResult summarizes a working-tree rollback to a saved checkpoint.
type CheckpointRestoreResult struct {
	RestoredRef      string   `json:"restoredRef"`
	RestoredMessage  string   `json:"restoredMessage"`
	SafetyUndoRef    string   `json:"safetyUndoRef,omitempty"`
	RemovedUntracked int      `json:"removedUntracked"`
	RestoredPaths    []string `json:"restoredPaths,omitempty"`
}

// CreateCheckpoint snapshots current tracked edits and non-ignored untracked files under
// refs/gitm-checkpoints/<worktree-id>/ using an isolated temporary index (zero working-tree / HEAD / branch mutation).
// Sensitive .env* and private key files are never captured into Git objects even if unignored.
func CreateCheckpoint(repoDir, label string, beforeRestore bool) (*CheckpointInfo, error) {
	gitInfo, err := pkgGit.ResolveGitDir(repoDir)
	if err != nil {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	root := gitInfo.TopLevel
	if locked, stale, _, _ := CheckRepoIndexLock(root); locked && !stale {
		return nil, errors.New("repository has an active .git/index.lock; wait for running git command to finish")
	}

	tmpParent := gitInfo.GitDir
	if tmpParent == "" {
		tmpParent = os.TempDir()
	}
	tmpDir, err := os.MkdirTemp(tmpParent, "gitm-ckpt-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if resolvedTmp, rErr := filepath.EvalSymlinks(tmpDir); rErr == nil && resolvedTmp != "" {
		tmpDir = resolvedTmp
	}
	tempIdx := filepath.ToSlash(filepath.Join(tmpDir, "index"))
	// Seed temporary index from HEAD if repo has commits so staging stays deterministic
	hasHEAD := pkgGit.SafeReadOnly(root, "rev-parse", "--verify", "HEAD").Run() == nil
	envIdx := append(os.Environ(), "GIT_INDEX_FILE="+tempIdx)

	if hasHEAD {
		var rtErr error
		for attempt := 0; attempt < 3; attempt++ {
			_ = os.MkdirAll(tmpDir, 0700)
			rtCmd := pkgGit.Safe(root, "read-tree", "HEAD")
			rtCmd.Env = envIdx
			if out, rErr := rtCmd.CombinedOutput(); rErr != nil {
				rtErr = fmt.Errorf("read-tree HEAD for checkpoint: %s (%w)", strings.TrimSpace(string(out)), rErr)
				if attempt < 2 && (strings.Contains(string(out), "index.lock") || strings.Contains(string(out), "Unable to create")) {
					time.Sleep(time.Duration(120*(attempt+1)) * time.Millisecond)
					continue
				}
				break
			}
			rtErr = nil
			break
		}
		if rtErr != nil {
			return nil, rtErr
		}
		// Strip any sensitive files already tracked in HEAD from tempIdx before writing tree
		lsHead := pkgGit.Safe(root, "ls-files", "-z")
		lsHead.Env = envIdx
		if headFiles, lErr := lsHead.Output(); lErr == nil {
			var headSensitive []string
			for _, rec := range strings.Split(string(headFiles), "\x00") {
				if rec != "" && isSensitiveRepoPath(root, rec, false) {
					headSensitive = append(headSensitive, rec)
				}
			}
			if len(headSensitive) > 0 {
				rmArgs := append([]string{"rm", "--cached", "--ignore-unmatch", "-q", "--"}, headSensitive...)
				rmCmd := pkgGit.Safe(root, rmArgs...)
				rmCmd.Env = envIdx
				_ = rmCmd.Run()
			}
		}
	}

	// T1-F: Filter out sensitive files BEFORE indexing so plaintext .env/key blobs NEVER enter .git/objects/.
	var safeToAdd []string
	var safeToRemove []string
	if stOut, sErr := pkgGit.SafeReadOnly(root, "status", "--porcelain", "-z", "--untracked-files=all").Output(); sErr == nil {
		recs := strings.Split(string(stOut), "\x00")
		for i := 0; i < len(recs); i++ {
			rec := recs[i]
			if len(rec) <= 3 {
				continue
			}
			xy := rec[:2]
			rel := filepath.ToSlash(rec[3:])
			if xy[0] == 'R' || xy[0] == 'C' || xy[1] == 'R' || xy[1] == 'C' {
				// Porcelain -z rename/copy puts original path in the next NUL record
				if i+1 < len(recs) {
					origRel := filepath.ToSlash(recs[i+1])
					if origRel != "" {
						safeToRemove = append(safeToRemove, origRel)
					}
					i++
				}
			}
			if rel == "" || isSensitiveRepoPath(root, rel, false) {
				continue
			}
			absFile := filepath.Join(root, filepath.FromSlash(rel))
			if info, statErr := os.Lstat(absFile); statErr != nil {
				if os.IsNotExist(statErr) {
					safeToRemove = append(safeToRemove, rel)
				}
				continue
			} else if info.IsDir() {
				continue
			}
			safeToAdd = append(safeToAdd, rel)
		}
	}

	if len(safeToRemove) > 0 {
		rmCmd := pkgGit.Safe(root, "update-index", "--force-remove", "-z", "--stdin")
		rmCmd.Env = envIdx
		rmCmd.Stdin = strings.NewReader(strings.Join(safeToRemove, "\x00") + "\x00")
		_ = rmCmd.Run()
	}

	if len(safeToAdd) > 0 {
		var addErr error
		for attempt := 0; attempt < 3; attempt++ {
			addCmd := pkgGit.Safe(root, "update-index", "--add", "--replace", "-z", "--stdin")
			addCmd.Env = envIdx
			addCmd.Stdin = strings.NewReader(strings.Join(safeToAdd, "\x00") + "\x00")
			if out, errAdd := addCmd.CombinedOutput(); errAdd != nil {
				addErr = fmt.Errorf("stage checkpoint tree: %s (%w)", strings.TrimSpace(string(out)), errAdd)
				time.Sleep(120 * time.Millisecond)
				continue
			}
			addErr = nil
			break
		}
		if addErr != nil {
			return nil, addErr
		}
	}

	var treeOut []byte
	var wtErr error
	for attempt := 0; attempt < 4; attempt++ {
		wtCmd := pkgGit.Safe(root, "write-tree")
		wtCmd.Env = envIdx
		out, errWT := wtCmd.CombinedOutput()
		if errWT == nil {
			treeOut = out
			wtErr = nil
			break
		}
		wtErr = fmt.Errorf("write checkpoint tree: %s (%w)", strings.TrimSpace(string(out)), errWT)
		if attempt < 3 && (strings.Contains(string(out), "index.lock") || strings.Contains(string(out), "Unable to create")) {
			time.Sleep(time.Duration(120*(attempt+1)) * time.Millisecond)
			continue
		}
		break
	}
	if wtErr != nil {
		return nil, wtErr
	}
	treeSHA := strings.TrimSpace(string(treeOut))

	branchName := "HEAD"
	if brOut, bErr := pkgGit.SafeReadOnly(root, "symbolic-ref", "--short", "-q", "HEAD").Output(); bErr == nil {
		if b := strings.TrimSpace(string(brOut)); b != "" {
			branchName = b
		}
	}
	msg := strings.TrimSpace(label)
	if msg == "" {
		msg = fmt.Sprintf("Safety checkpoint on %s", branchName)
	}
	kindFlag := ""
	if beforeRestore {
		kindFlag = "\nGitm-Before-Restore: true"
	}
	fullMsg := fmt.Sprintf("%s\n\nGitm-Branch: %s\nGitm-Worktree-ID: %s%s", msg, branchName, gitInfo.WorktreeID, kindFlag)

	commitArgs := []string{"commit-tree", treeSHA}
	if hasHEAD {
		if headSHA, hErr := pkgGit.SafeReadOnly(root, "rev-parse", "HEAD").Output(); hErr == nil && strings.TrimSpace(string(headSHA)) != "" {
			commitArgs = append(commitArgs, "-p", strings.TrimSpace(string(headSHA)))
		}
	}
	commitArgs = append(commitArgs, "-m", fullMsg)
	ctCmd := pkgGit.Safe(root, commitArgs...)
	ctCmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=GitMultiverse Checkpoint",
		"GIT_AUTHOR_EMAIL=checkpoint@local.gitmultiverse",
		"GIT_COMMITTER_NAME=GitMultiverse Checkpoint",
		"GIT_COMMITTER_EMAIL=checkpoint@local.gitmultiverse",
	)
	commitOut, err := ctCmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("create checkpoint commit: %s (%w)", strings.TrimSpace(string(commitOut)), err)
	}
	commitSHA := strings.TrimSpace(string(commitOut))

	now := time.Now().UTC()
	idSuffix := randomShortHex(4)
	cpID := fmt.Sprintf("%d-%s", now.UnixNano()/int64(time.Millisecond), idSuffix)
	refName := checkpointRefPrefix + gitInfo.WorktreeID + "/" + cpID
	if out, uErr := pkgGit.Safe(root, "update-ref", refName, commitSHA).CombinedOutput(); uErr != nil {
		return nil, fmt.Errorf("save checkpoint ref: %s (%w)", strings.TrimSpace(string(out)), uErr)
	}

	_, _ = PruneCheckpoints(root, maxCheckpointsPerRepo, maxCheckpointAge)

	return &CheckpointInfo{
		ID:            cpID,
		Ref:           refName,
		WorktreeID:    gitInfo.WorktreeID,
		Commit:        commitSHA,
		Message:       msg,
		Branch:        branchName,
		CreatedAt:     now,
		BeforeRestore: beforeRestore,
	}, nil
}

// ListAllCheckpoints returns all saved checkpoints across all worktrees and legacy flat refs.
func ListAllCheckpoints(repoDir string) ([]CheckpointInfo, error) {
	gitInfo, err := pkgGit.ResolveGitDir(repoDir)
	if err != nil {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	root := gitInfo.TopLevel
	out, err := pkgGit.SafeReadOnly(root, "for-each-ref",
		"--sort=-committerdate",
		"--format=%(refname)%09%(objectname)%09%(committerdate:unix)%09%(contents:subject)%09%(contents:body)%00",
		checkpointRefPrefix).Output()
	if err != nil {
		return nil, nil
	}
	var list []CheckpointInfo
	for _, block := range strings.Split(string(out), "\x00") {
		block = strings.TrimLeft(block, "\r\n")
		if strings.TrimSpace(block) == "" {
			continue
		}
		parts := strings.SplitN(block, "\t", 5)
		if len(parts) < 4 {
			continue
		}
		ref := strings.TrimSpace(parts[0])
		if !strings.HasPrefix(ref, checkpointRefPrefix) {
			continue
		}
		suffix := strings.TrimPrefix(ref, checkpointRefPrefix)
		wtID := ""
		id := suffix
		legacyFlat := true
		if slashIdx := strings.IndexByte(suffix, '/'); slashIdx > 0 {
			wtID = suffix[:slashIdx]
			id = suffix[slashIdx+1:]
			legacyFlat = false
		}
		unixSec, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		body := ""
		if len(parts) == 5 {
			body = parts[4]
		}
		branch := extractHeaderTrailer(body, "Gitm-Branch:")
		if wtID == "" {
			wtID = extractHeaderTrailer(body, "Gitm-Worktree-ID:")
		}
		beforeRestore := strings.EqualFold(extractHeaderTrailer(body, "Gitm-Before-Restore:"), "true")
		list = append(list, CheckpointInfo{
			ID:            id,
			Ref:           ref,
			WorktreeID:    wtID,
			LegacyFlat:    legacyFlat,
			Commit:        strings.TrimSpace(parts[1]),
			Message:       strings.TrimSpace(parts[3]),
			Branch:        branch,
			CreatedAt:     time.Unix(unixSec, 0).UTC(),
			BeforeRestore: beforeRestore,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].ID > list[j].ID
	})
	return list, nil
}

// ListCheckpoints returns saved pre-AI checkpoints for the current worktree (plus legacy flat refs read-only).
func ListCheckpoints(repoDir string) ([]CheckpointInfo, error) {
	gitInfo, err := pkgGit.ResolveGitDir(repoDir)
	if err != nil {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	all, err := ListAllCheckpoints(gitInfo.TopLevel)
	if err != nil {
		return nil, err
	}
	out := make([]CheckpointInfo, 0, len(all))
	for _, cp := range all {
		if cp.LegacyFlat || cp.WorktreeID == "" || cp.WorktreeID == gitInfo.WorktreeID {
			out = append(out, cp)
		}
	}
	return out, nil
}

// CountLegacyFlatCheckpoints counts legacy v2.5.1 flat refs/gitm-checkpoints/<id> refs in a repository.
func CountLegacyFlatCheckpoints(repoDir string) (int, error) {
	all, err := ListAllCheckpoints(repoDir)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, cp := range all {
		if cp.LegacyFlat {
			count++
		}
	}
	return count, nil
}

// DiffCheckpoint returns a textual diff between a saved checkpoint tree and the current working tree.
func DiffCheckpoint(repoDir, idOrRef string) (string, error) {
	gitInfo, err := pkgGit.ResolveGitDir(repoDir)
	if err != nil {
		return "", fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	root := gitInfo.TopLevel
	all, err := ListAllCheckpoints(root)
	if err != nil {
		return "", err
	}
	target := findCheckpointTarget(all, gitInfo.WorktreeID, idOrRef)
	if target == nil {
		return "", fmt.Errorf("checkpoint %q not found", idOrRef)
	}
	out, dErr := pkgGit.SafeReadOnly(root, "diff", "--no-color", "--stat", "--patch", target.Commit).CombinedOutput()
	if dErr != nil && len(out) == 0 {
		return "", fmt.Errorf("diff checkpoint %s: %w", target.ID, dErr)
	}
	const maxDiffOut = 128 * 1024
	text := string(out)
	if len(text) > maxDiffOut {
		text = text[:maxDiffOut] + "\n... (diff truncated at 128 KB)"
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Sprintf("Working tree matches checkpoint %s (%s) with no tracked diffs.", target.ID, target.Message), nil
	}
	return text, nil
}

func findCheckpointTarget(all []CheckpointInfo, currentWTID, idOrRef string) *CheckpointInfo {
	needle := strings.TrimSpace(idOrRef)
	if needle == "" {
		for i := range all {
			if all[i].LegacyFlat || all[i].WorktreeID == "" || all[i].WorktreeID == currentWTID {
				return &all[i]
			}
		}
		return nil
	}
	// Prefer exact match in current worktree first
	for i := range all {
		if all[i].WorktreeID == currentWTID && (all[i].ID == needle || all[i].Ref == needle) {
			return &all[i]
		}
	}
	// Then exact match anywhere (enables cross-worktree detection!)
	for i := range all {
		if all[i].ID == needle || all[i].Ref == needle {
			return &all[i]
		}
	}
	// Prefix match in current worktree first
	for i := range all {
		if (all[i].LegacyFlat || all[i].WorktreeID == "" || all[i].WorktreeID == currentWTID) &&
			(strings.HasPrefix(all[i].ID, needle) || strings.HasPrefix(all[i].Commit, needle)) {
			return &all[i]
		}
	}
	// Prefix match across other worktrees
	for i := range all {
		if strings.HasPrefix(all[i].ID, needle) || strings.HasPrefix(all[i].Commit, needle) {
			return &all[i]
		}
	}
	return nil
}

// RestoreCheckpoint restores the repository working tree back to the exact checkpoint tree
// WITHOUT moving HEAD or polluting commits, capturing an automatic "Before Restore" snapshot first
// and cleaning up non-ignored untracked files added after the checkpoint (never touching .env).
func RestoreCheckpoint(repoDir, idOrRef string) (*CheckpointRestoreResult, error) {
	return RestoreCheckpointWithOptions(repoDir, idOrRef, CheckpointRestoreOptions{})
}

// RestoreCheckpointWithOptions restores either the whole working tree or specific paths from a checkpoint.
// Refuses restoring checkpoints from another worktree unless opts.Force is true.
func RestoreCheckpointWithOptions(repoDir, idOrRef string, opts CheckpointRestoreOptions) (*CheckpointRestoreResult, error) {
	gitInfo, err := pkgGit.ResolveGitDir(repoDir)
	if err != nil {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	root := gitInfo.TopLevel
	all, err := ListAllCheckpoints(root)
	if err != nil {
		return nil, err
	}
	target := findCheckpointTarget(all, gitInfo.WorktreeID, idOrRef)
	if target == nil {
		return nil, fmt.Errorf("checkpoint %q not found", idOrRef)
	}
	if target.WorktreeID != "" && target.WorktreeID != gitInfo.WorktreeID && !opts.Force {
		return nil, fmt.Errorf("checkpoint %s belongs to a different worktree (%s, current worktree is %s); pass --force to restore across worktrees", target.ID, target.WorktreeID, gitInfo.WorktreeID)
	}

	// Capture safety undo snapshot BEFORE altering any files on disk — fail closed if backup fails.
	undoCP, uErr := CreateCheckpoint(root, "Before restore -> "+target.ID, true)
	if uErr != nil {
		return nil, fmt.Errorf("failed to create automatic before-restore checkpoint (restore aborted to protect working tree): %w", uErr)
	}
	undoRef := undoCP.ID

	// Collect files present in the checkpoint tree
	cpFiles := make(map[string]bool)
	if treeOut, tErr := pkgGit.SafeReadOnly(root, "ls-tree", "-r", "--name-only", "-z", target.Commit).Output(); tErr == nil {
		for _, f := range strings.Split(string(treeOut), "\x00") {
			if f != "" {
				cpFiles[filepath.ToSlash(f)] = true
			}
		}
	}

	// Selective path restore mode (`gitm checkpoint restore <id> -- <path>...`)
	if len(opts.Paths) > 0 {
		cleanPaths, pErr := sanitizeRepoRelPaths(root, opts.Paths)
		if pErr != nil {
			return nil, pErr
		}
		var toCheckout []string
		for _, rel := range cleanPaths {
			if cpFiles[rel] {
				toCheckout = append(toCheckout, rel)
			} else {
				// Also support directory prefix matching
				prefix := rel + "/"
				matchedDir := false
				for f := range cpFiles {
					if strings.HasPrefix(f, prefix) {
						matchedDir = true
						break
					}
				}
				if matchedDir {
					toCheckout = append(toCheckout, rel)
				} else {
					return nil, fmt.Errorf("path %q was not present in checkpoint %s", rel, target.ID)
				}
			}
		}
		checkoutArgs := append([]string{"checkout", target.Commit, "--"}, toCheckout...)
		if out, rErr := pkgGit.Safe(root, checkoutArgs...).CombinedOutput(); rErr != nil {
			return nil, fmt.Errorf("selective restore from checkpoint %s: %s (%w)", target.ID, strings.TrimSpace(string(out)), rErr)
		}
		if pkgGit.SafeReadOnly(root, "rev-parse", "--verify", "HEAD").Run() == nil {
			resetArgs := append([]string{"reset", "-q", "HEAD", "--"}, toCheckout...)
			_ = pkgGit.Safe(root, resetArgs...).Run()
		}
		return &CheckpointRestoreResult{
			RestoredRef:     target.ID,
			RestoredMessage: target.Message,
			SafetyUndoRef:   undoRef,
			RestoredPaths:   toCheckout,
		}, nil
	}

	// Full working-tree restore: remove non-ignored untracked files introduced AFTER checkpoint (preserving .env / sensitive files)
	removedUntracked := 0
	if untOut, uErr := pkgGit.SafeReadOnly(root, "ls-files", "--others", "--exclude-standard", "-z").Output(); uErr == nil {
		for _, f := range strings.Split(string(untOut), "\x00") {
			if f == "" {
				continue
			}
			slash := filepath.ToSlash(f)
			if cpFiles[slash] || isSensitiveRepoPath(root, slash, false) {
				continue
			}
			absFile := filepath.Join(root, filepath.FromSlash(slash))
			if rmErr := os.Remove(absFile); rmErr == nil {
				removedUntracked++
			}
		}
	}

	// Remove tracked files created after checkpoint (not in checkpoint tree)
	if trkOut, trErr := pkgGit.SafeReadOnly(root, "ls-files", "-z").Output(); trErr == nil {
		for _, f := range strings.Split(string(trkOut), "\x00") {
			if f == "" {
				continue
			}
			slash := filepath.ToSlash(f)
			if !cpFiles[slash] && !isSensitiveRepoPath(root, slash, false) {
				_ = os.Remove(filepath.Join(root, filepath.FromSlash(slash)))
			}
		}
	}

	// Restore every file from checkpoint commit strictly onto the working tree without moving HEAD
	if len(cpFiles) > 0 {
		if out, rErr := pkgGit.Safe(root, "checkout", target.Commit, "--", ".").CombinedOutput(); rErr != nil {
			return nil, fmt.Errorf("restore checkpoint working files: %s (%w)", strings.TrimSpace(string(out)), rErr)
		}
		if pkgGit.SafeReadOnly(root, "rev-parse", "--verify", "HEAD").Run() == nil {
			_ = pkgGit.Safe(root, "reset", "-q", "HEAD", "--").Run()
		}
	}

	return &CheckpointRestoreResult{
		RestoredRef:      target.ID,
		RestoredMessage:  target.Message,
		SafetyUndoRef:    undoRef,
		RemovedUntracked: removedUntracked,
	}, nil
}

// PruneCheckpoints deletes checkpoints belonging to the CURRENT worktree exceeding maxCount or older than maxAge,
// triggering bounded unreachable loose-object GC when several refs are removed.
// Never deletes checkpoints belonging to another linked worktree.
func PruneCheckpoints(repoDir string, maxCount int, maxAge time.Duration) (int, error) {
	gitInfo, err := pkgGit.ResolveGitDir(repoDir)
	if err != nil {
		return 0, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	root := gitInfo.TopLevel
	all, err := ListAllCheckpoints(root)
	if err != nil {
		return 0, err
	}
	var list []CheckpointInfo
	for _, cp := range all {
		if cp.WorktreeID == gitInfo.WorktreeID {
			list = append(list, cp)
		}
	}
	cutoff := time.Now().UTC().Add(-maxAge)
	pruned := 0
	for i, cp := range list {
		overLimit := maxCount > 0 && i >= maxCount
		tooOld := maxAge > 0 && !cp.CreatedAt.IsZero() && cp.CreatedAt.Before(cutoff)
		if overLimit || tooOld {
			if pkgGit.Safe(root, "update-ref", "-d", cp.Ref).Run() == nil {
				pruned++
			}
		}
	}
	if pruned >= checkpointPruneMinBatch {
		_ = pkgGit.Safe(root, "prune", "--expire=1.hour.ago").Run()
	}
	return pruned, nil
}

func extractHeaderTrailer(body, prefix string) string {
	for _, ln := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	return ""
}

func randomShortHex(numBytes int) string {
	b := make([]byte, numBytes)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}
