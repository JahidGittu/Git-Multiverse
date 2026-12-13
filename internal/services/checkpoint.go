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

	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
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
	Commit        string    `json:"commit"`
	Message       string    `json:"message"`
	Branch        string    `json:"branch"`
	CreatedAt     time.Time `json:"createdAt"`
	BeforeRestore bool      `json:"beforeRestore"`
}

// CheckpointRestoreResult summarizes a working-tree rollback to a saved checkpoint.
type CheckpointRestoreResult struct {
	RestoredRef      string `json:"restoredRef"`
	RestoredMessage  string `json:"restoredMessage"`
	SafetyUndoRef    string `json:"safetyUndoRef,omitempty"`
	RemovedUntracked int    `json:"removedUntracked"`
}

// CreateCheckpoint snapshots current tracked edits and non-ignored untracked files under
// refs/gitm-checkpoints/ using an isolated temporary index (zero working-tree / HEAD / branch mutation).
// Sensitive .env* and private key files are never captured into Git objects even if unignored.
func CreateCheckpoint(repoDir, label string, beforeRestore bool) (*CheckpointInfo, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	if locked, stale, _, _ := CheckRepoIndexLock(root); locked && !stale {
		return nil, errors.New("repository has an active .git/index.lock; wait for running git command to finish")
	}

	tmpDir, err := os.MkdirTemp("", "gitm-ckpt-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tempIdx := filepath.Join(tmpDir, "index")
	// Seed temporary index from HEAD if repo has commits so staging stays deterministic
	hasHEAD := HiddenCmd("git", "-C", root, "rev-parse", "--verify", "HEAD").Run() == nil
	envIdx := append(os.Environ(), "GIT_INDEX_FILE="+tempIdx)

	if hasHEAD {
		rtCmd := HiddenCmd("git", "-C", root, "read-tree", "HEAD")
		rtCmd.Env = envIdx
		if out, rErr := rtCmd.CombinedOutput(); rErr != nil {
			return nil, fmt.Errorf("read-tree HEAD for checkpoint: %s (%w)", strings.TrimSpace(string(out)), rErr)
		}
	}

	// Stage non-ignored working tree changes cleanly into isolated temp index with retry on AV locks
	var addErr error
	for attempt := 0; attempt < 3; attempt++ {
		addCmd := HiddenCmd("git", "-C", root, "add", "-A")
		addCmd.Env = envIdx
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

	// Strip unignored sensitive plaintext .env / keys from checkpoint object graph before write-tree
	lsCmd := HiddenCmd("git", "-C", root, "ls-files", "-z")
	lsCmd.Env = envIdx
	if stagedOut, lErr := lsCmd.Output(); lErr == nil {
		var toUnstage []string
		for _, rec := range strings.Split(string(stagedOut), "\x00") {
			if rec == "" {
				continue
			}
			if isSensitiveRepoPath(root, rec, false) {
				toUnstage = append(toUnstage, rec)
			}
		}
		if len(toUnstage) > 0 {
			rmArgs := append([]string{"-C", root, "rm", "--cached", "--ignore-unmatch", "-q", "--"}, toUnstage...)
			rmCmd := HiddenCmd("git", rmArgs...)
			rmCmd.Env = envIdx
			_ = rmCmd.Run()
		}
	}

	wtCmd := HiddenCmd("git", "-C", root, "write-tree")
	wtCmd.Env = envIdx
	treeOut, err := wtCmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("write checkpoint tree: %s (%w)", strings.TrimSpace(string(treeOut)), err)
	}
	treeSHA := strings.TrimSpace(string(treeOut))

	branchName := "HEAD"
	if brOut, bErr := HiddenCmd("git", "-C", root, "symbolic-ref", "--short", "-q", "HEAD").Output(); bErr == nil {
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
	fullMsg := fmt.Sprintf("%s\n\nGitm-Branch: %s%s", msg, branchName, kindFlag)

	commitArgs := []string{"-C", root, "commit-tree", treeSHA}
	if hasHEAD {
		if headSHA, hErr := HiddenCmd("git", "-C", root, "rev-parse", "HEAD").Output(); hErr == nil && strings.TrimSpace(string(headSHA)) != "" {
			commitArgs = append(commitArgs, "-p", strings.TrimSpace(string(headSHA)))
		}
	}
	commitArgs = append(commitArgs, "-m", fullMsg)
	ctCmd := HiddenCmd("git", commitArgs...)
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
	refName := checkpointRefPrefix + cpID
	if out, uErr := HiddenCmd("git", "-C", root, "update-ref", refName, commitSHA).CombinedOutput(); uErr != nil {
		return nil, fmt.Errorf("save checkpoint ref: %s (%w)", strings.TrimSpace(string(out)), uErr)
	}

	_, _ = PruneCheckpoints(root, maxCheckpointsPerRepo, maxCheckpointAge)

	return &CheckpointInfo{
		ID:            cpID,
		Ref:           refName,
		Commit:        commitSHA,
		Message:       msg,
		Branch:        branchName,
		CreatedAt:     now,
		BeforeRestore: beforeRestore,
	}, nil
}

// ListCheckpoints returns saved pre-AI checkpoints in newest-first order.
func ListCheckpoints(repoDir string) ([]CheckpointInfo, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	out, err := HiddenCmd("git", "-C", root, "for-each-ref",
		"--sort=-committerdate",
		"--format=%(refname)\t%(objectname)\t%(committerdate:unix)\t%(contents:subject)\t%(contents:body)",
		checkpointRefPrefix).Output()
	if err != nil {
		return nil, nil
	}
	var list []CheckpointInfo
	for _, block := range strings.Split(strings.TrimSpace(string(out)), "\n") {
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
		id := strings.TrimPrefix(ref, checkpointRefPrefix)
		unixSec, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		body := ""
		if len(parts) == 5 {
			body = parts[4]
		}
		branch := extractHeaderTrailer(body, "Gitm-Branch:")
		beforeRestore := strings.EqualFold(extractHeaderTrailer(body, "Gitm-Before-Restore:"), "true")
		list = append(list, CheckpointInfo{
			ID:            id,
			Ref:           ref,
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

// RestoreCheckpoint restores the repository working tree back to the exact checkpoint tree
// WITHOUT moving HEAD or polluting commits, capturing an automatic "Before Restore" snapshot first
// and cleaning up non-ignored untracked files added after the checkpoint (never touching .env).
func RestoreCheckpoint(repoDir, idOrRef string) (*CheckpointRestoreResult, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	list, err := ListCheckpoints(root)
	if err != nil {
		return nil, err
	}
	var target *CheckpointInfo
	needle := strings.TrimSpace(idOrRef)
	for i := range list {
		if needle == "" || list[i].ID == needle || list[i].Ref == needle || strings.HasPrefix(list[i].ID, needle) || strings.HasPrefix(list[i].Commit, needle) {
			target = &list[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("checkpoint %q not found", idOrRef)
	}

	// Capture safety undo snapshot BEFORE altering any files on disk
	undoCP, _ := CreateCheckpoint(root, "Before restore -> "+target.ID, true)
	undoRef := ""
	if undoCP != nil {
		undoRef = undoCP.ID
	}

	// Collect files present in the checkpoint tree
	cpFiles := make(map[string]bool)
	if treeOut, tErr := HiddenCmd("git", "-C", root, "ls-tree", "-r", "--name-only", "-z", target.Commit).Output(); tErr == nil {
		for _, f := range strings.Split(string(treeOut), "\x00") {
			if f != "" {
				cpFiles[filepath.ToSlash(f)] = true
			}
		}
	}

	// Remove non-ignored untracked files introduced AFTER checkpoint (preserving .env / sensitive files)
	removedUntracked := 0
	if untOut, uErr := HiddenCmd("git", "-C", root, "ls-files", "--others", "--exclude-standard", "-z").Output(); uErr == nil {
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
	if trkOut, trErr := HiddenCmd("git", "-C", root, "ls-files", "-z").Output(); trErr == nil {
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
		if out, rErr := HiddenCmd("git", "-C", root, "checkout", target.Commit, "--", ".").CombinedOutput(); rErr != nil {
			return nil, fmt.Errorf("restore checkpoint working files: %s (%w)", strings.TrimSpace(string(out)), rErr)
		}
		if HiddenCmd("git", "-C", root, "rev-parse", "--verify", "HEAD").Run() == nil {
			_ = HiddenCmd("git", "-C", root, "reset", "-q", "HEAD", "--").Run()
		}
	}

	return &CheckpointRestoreResult{
		RestoredRef:      target.ID,
		RestoredMessage:  target.Message,
		SafetyUndoRef:    undoRef,
		RemovedUntracked: removedUntracked,
	}, nil
}

// PruneCheckpoints deletes checkpoints exceeding maxCount or older than maxAge,
// triggering bounded unreachable loose-object GC when several refs are removed.
func PruneCheckpoints(repoDir string, maxCount int, maxAge time.Duration) (int, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return 0, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	list, err := ListCheckpoints(root)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().UTC().Add(-maxAge)
	pruned := 0
	for i, cp := range list {
		overLimit := maxCount > 0 && i >= maxCount
		tooOld := maxAge > 0 && !cp.CreatedAt.IsZero() && cp.CreatedAt.Before(cutoff)
		if overLimit || tooOld {
			if HiddenCmd("git", "-C", root, "update-ref", "-d", cp.Ref).Run() == nil {
				pruned++
			}
		}
	}
	if pruned >= checkpointPruneMinBatch {
		_ = HiddenCmd("git", "-C", root, "prune", "--expire=1.hour.ago").Run()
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
