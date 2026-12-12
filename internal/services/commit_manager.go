package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CommitInfo represents a single Git commit with identity details.
type CommitInfo struct {
	Hash           string `json:"hash"`
	ShortHash      string `json:"shortHash"`
	AuthorName     string `json:"authorName"`
	AuthorEmail    string `json:"authorEmail"`
	CommitterName  string `json:"committerName"`
	CommitterEmail string `json:"committerEmail"`
	Subject        string `json:"subject"`
	Date           string `json:"date"`
	IsPushed       bool   `json:"isPushed"`
}

// ReauthorResult holds the outcome of a re-author operation.
type ReauthorResult struct {
	CommitsChanged int    `json:"commitsChanged"`
	NewName        string `json:"newName"`
	NewEmail       string `json:"newEmail"`
	ForcePushHint  bool   `json:"forcePushHint"`
}

// ListCommits returns recent commits from a repository.
func ListCommits(repoPath string, limit int) ([]CommitInfo, error) {
	if limit <= 0 {
		limit = 50
	}
	if repoPath == "" {
		repoPath = "."
	}

	logFmt := "--format=%H%x1f%h%x1f%an%x1f%ae%x1f%cn%x1f%ce%x1f%s%x1f%aI"
	out, err := HiddenCmd("git", "-C", repoPath, "log", logFmt, "-n", strconv.Itoa(limit)).Output()
	if err != nil {
		return nil, fmt.Errorf("not a git repository or no commits found")
	}

	pushedHashes := getPushedHashes(repoPath)

	commits := []CommitInfo{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 8)
		if len(parts) < 8 {
			continue
		}

		commits = append(commits, CommitInfo{
			Hash:           parts[0],
			ShortHash:      parts[1],
			AuthorName:     parts[2],
			AuthorEmail:    parts[3],
			CommitterName:  parts[4],
			CommitterEmail: parts[5],
			Subject:        parts[6],
			Date:           parts[7],
			IsPushed:       pushedHashes[parts[0]],
		})
	}

	return commits, nil
}

// RewordCommit changes the message of a single commit.
// Only works safely on local history (guards dirty working trees when filter-branch runs).
func RewordCommit(repoPath, hash, newMessage string) error {
	if repoPath == "" {
		repoPath = "."
	}
	if newMessage == "" {
		return fmt.Errorf("message cannot be empty")
	}

	headHash, _ := HiddenCmd("git", "-C", repoPath, "rev-parse", "HEAD").Output()
	if strings.TrimSpace(string(headHash)) == hash {
		cmd := HiddenCmd("git", "-C", repoPath, "commit", "--amend", "--allow-empty", "-m", newMessage)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("amend failed: %s", strings.TrimSpace(string(output)))
		}
		return nil
	}

	if err := ensureCleanWorktreeForRewrite(repoPath); err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp("", "gitm-reword-*.txt")
	if err != nil {
		return fmt.Errorf("create temp message file: %w", err)
	}
	tmpPath := filepath.ToSlash(tmpFile.Name())
	_, writeErr := tmpFile.WriteString(newMessage)
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpFile.Name()) }()
	if writeErr != nil {
		return fmt.Errorf("write temp message file: %w", writeErr)
	}

	msgFilterScript := `if [ "$GIT_COMMIT" = "$GITM_TARGET_COMMIT" ]; then cat "$GITM_MSG_FILE"; else cat; fi`

	cmd := HiddenCmd("git", "-C", repoPath, "filter-branch", "-f",
		"--msg-filter", msgFilterScript,
		"HEAD")
	cmd.Env = append(os.Environ(),
		"FILTER_BRANCH_SQUELCH_WARNING=1",
		"GITM_TARGET_COMMIT="+hash,
		"GITM_MSG_FILE="+tmpPath,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("reword failed: %s", strings.TrimSpace(string(output)))
	}

	cleanFilterBranchRefs(repoPath)
	return nil
}

// ReauthorCommit changes the author identity of a single commit.
func ReauthorCommit(repoPath, hash, newName, newEmail string) error {
	if repoPath == "" {
		repoPath = "."
	}

	headHash, _ := HiddenCmd("git", "-C", repoPath, "rev-parse", "HEAD").Output()
	if strings.TrimSpace(string(headHash)) == hash {
		cmd := HiddenCmd("git", "-C", repoPath, "commit", "--amend", "--allow-empty", "--no-edit",
			"--author", fmt.Sprintf("%s <%s>", newName, newEmail))
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("amend failed: %s", strings.TrimSpace(string(output)))
		}
		return nil
	}

	if err := ensureCleanWorktreeForRewrite(repoPath); err != nil {
		return err
	}

	filterScript := `if [ "$GIT_COMMIT" = "$GITM_TARGET_COMMIT" ]; then export GIT_AUTHOR_NAME="$GITM_NEW_NAME"; export GIT_AUTHOR_EMAIL="$GITM_NEW_EMAIL"; export GIT_COMMITTER_NAME="$GITM_NEW_NAME"; export GIT_COMMITTER_EMAIL="$GITM_NEW_EMAIL"; fi`

	cmd := HiddenCmd("git", "-C", repoPath, "filter-branch", "-f",
		"--env-filter", filterScript, "HEAD")
	cmd.Env = append(os.Environ(),
		"FILTER_BRANCH_SQUELCH_WARNING=1",
		"GITM_TARGET_COMMIT="+hash,
		"GITM_NEW_NAME="+newName,
		"GITM_NEW_EMAIL="+newEmail,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("reauthor failed: %s", strings.TrimSpace(string(output)))
	}

	cleanFilterBranchRefs(repoPath)
	return nil
}

// BulkReauthor changes the author identity on all commits matching an old identity.
// If oldEmail is empty, rewrites ALL commits. Warns about pushed commits.
func BulkReauthor(repoPath, oldEmail, newName, newEmail string, forcePushed bool) (*ReauthorResult, error) {
	if repoPath == "" {
		repoPath = "."
	}

	commits, err := ListCommits(repoPath, 9999)
	if err != nil {
		return nil, err
	}

	matchCount := 0
	hasPushed := false
	for _, c := range commits {
		match := oldEmail == "" || strings.EqualFold(c.AuthorEmail, oldEmail)
		if match {
			matchCount++
			if c.IsPushed {
				hasPushed = true
			}
		}
	}

	if matchCount == 0 {
		return &ReauthorResult{CommitsChanged: 0, NewName: newName, NewEmail: newEmail}, nil
	}

	if hasPushed && !forcePushed {
		return nil, fmt.Errorf("found %d matching commit(s) that are already pushed. Use --force to rewrite them (requires force-push afterwards)", matchCount)
	}
	if err := ensureCleanWorktreeForRewrite(repoPath); err != nil {
		return nil, err
	}

	var filterScript string
	if oldEmail == "" {
		filterScript = `export GIT_AUTHOR_NAME="$GITM_NEW_NAME"; export GIT_AUTHOR_EMAIL="$GITM_NEW_EMAIL"; export GIT_COMMITTER_NAME="$GITM_NEW_NAME"; export GIT_COMMITTER_EMAIL="$GITM_NEW_EMAIL"`
	} else {
		filterScript = `CUR_LOWER=$(printf '%s' "$GIT_AUTHOR_EMAIL" | tr '[:upper:]' '[:lower:]'); TARGET_LOWER=$(printf '%s' "$GITM_OLD_EMAIL" | tr '[:upper:]' '[:lower:]'); if [ "$CUR_LOWER" = "$TARGET_LOWER" ]; then export GIT_AUTHOR_NAME="$GITM_NEW_NAME"; export GIT_AUTHOR_EMAIL="$GITM_NEW_EMAIL"; export GIT_COMMITTER_NAME="$GITM_NEW_NAME"; export GIT_COMMITTER_EMAIL="$GITM_NEW_EMAIL"; fi`
	}

	cmd := HiddenCmd("git", "-C", repoPath, "filter-branch", "-f",
		"--env-filter", filterScript, "--", "--all")
	cmd.Env = append(os.Environ(),
		"FILTER_BRANCH_SQUELCH_WARNING=1",
		"GITM_OLD_EMAIL="+oldEmail,
		"GITM_NEW_NAME="+newName,
		"GITM_NEW_EMAIL="+newEmail,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("bulk reauthor failed: %s", strings.TrimSpace(string(output)))
	}

	cleanFilterBranchRefs(repoPath)

	return &ReauthorResult{
		CommitsChanged: matchCount,
		NewName:        newName,
		NewEmail:       newEmail,
		ForcePushHint:  hasPushed,
	}, nil
}

func ensureCleanWorktreeForRewrite(repoPath string) error {
	out, err := HiddenCmd("git", "-C", repoPath, "status", "--porcelain").Output()
	if err == nil && strings.TrimSpace(string(out)) != "" {
		return fmt.Errorf("you have uncommitted changes — commit or stash them first before rewriting history")
	}
	return nil
}

// getPushedHashes returns all commit hashes already reachable from upstream @{u} OR any refs/remotes/* branch.
func getPushedHashes(repoPath string) map[string]bool {
	m := make(map[string]bool)
	if tracking, err := HiddenCmd("git", "-C", repoPath, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}").Output(); err == nil {
		if t := strings.TrimSpace(string(tracking)); t != "" {
			if pushed, pErr := HiddenCmd("git", "-C", repoPath, "log", "--format=%H", t).Output(); pErr == nil {
				for _, h := range strings.Split(strings.TrimSpace(string(pushed)), "\n") {
					if h != "" {
						m[h] = true
					}
				}
			}
		}
	}
	if remRefs, err := HiddenCmd("git", "-C", repoPath, "for-each-ref", "--format=%(refname)", "refs/remotes/").Output(); err == nil && strings.TrimSpace(string(remRefs)) != "" {
		if pushedRem, pErr := HiddenCmd("git", "-C", repoPath, "log", "--format=%H", "--remotes").Output(); pErr == nil {
			for _, h := range strings.Split(strings.TrimSpace(string(pushedRem)), "\n") {
				if h != "" {
					m[h] = true
				}
			}
		}
	}
	return m
}

func cleanFilterBranchRefs(repoPath string) {
	refs, _ := HiddenCmd("git", "-C", repoPath, "for-each-ref", "--format=%(refname)", "refs/original/").Output()
	for _, ref := range strings.Split(strings.TrimSpace(string(refs)), "\n") {
		if ref != "" {
			_ = HiddenCmd("git", "-C", repoPath, "update-ref", "-d", ref).Run()
		}
	}
}
