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
	Hash            string `json:"hash"`
	ShortHash       string `json:"shortHash"`
	AuthorName      string `json:"authorName"`
	AuthorEmail     string `json:"authorEmail"`
	CommitterName   string `json:"committerName"`
	CommitterEmail  string `json:"committerEmail"`
	Subject         string `json:"subject"`
	FullMessage     string `json:"fullMessage,omitempty"`
	SignatureStatus string `json:"signatureStatus,omitempty"`
	Date            string `json:"date"`
	IsPushed        bool   `json:"isPushed"`
}

// ReauthorResult holds the outcome of a re-author operation.
type ReauthorResult struct {
	CommitsChanged int    `json:"commitsChanged"`
	NewName        string `json:"newName"`
	NewEmail       string `json:"newEmail"`
	ForcePushHint  bool   `json:"forcePushHint"`
}

// ListCommits returns recent commits from a repository cleanly (returning empty slice on unborn HEAD).
func ListCommits(repoPath string, limit int) ([]CommitInfo, error) {
	if limit <= 0 {
		limit = 50
	}
	if repoPath == "" {
		repoPath = "."
	}
	if err := HiddenCmd("git", "-C", repoPath, "rev-parse", "--git-dir").Run(); err != nil {
		return nil, fmt.Errorf("not a git repository")
	}
	if err := HiddenCmd("git", "-C", repoPath, "rev-parse", "--verify", "HEAD").Run(); err != nil {
		// Unborn repository with zero commits yet
		return []CommitInfo{}, nil
	}

	logFmt := "--format=%H%x1f%h%x1f%an%x1f%ae%x1f%cn%x1f%ce%x1f%G?%x1f%s%x1f%aI"
	out, err := HiddenCmd("git", "-C", repoPath, "log", logFmt, "-n", strconv.Itoa(limit)).Output()
	if err != nil {
		return nil, fmt.Errorf("failed to inspect commits: %w", err)
	}

	pushedHashes := getPushedHashes(repoPath)

	commits := []CommitInfo{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 9)
		if len(parts) < 9 {
			continue
		}

		commits = append(commits, CommitInfo{
			Hash:            parts[0],
			ShortHash:       parts[1],
			AuthorName:      parts[2],
			AuthorEmail:     parts[3],
			CommitterName:   parts[4],
			CommitterEmail:  parts[5],
			SignatureStatus: parts[6],
			Subject:         parts[7],
			Date:            parts[8],
			IsPushed:        pushedHashes[parts[0]],
		})
	}

	return commits, nil
}

// GetCommitFullMessage loads the complete multi-line commit message (%B) before editing.
func GetCommitFullMessage(repoPath, hash string) (string, error) {
	if repoPath == "" {
		repoPath = "."
	}
	fullHash, err := resolveReachableCommit(repoPath, hash)
	if err != nil {
		return "", err
	}
	out, err := HiddenCmd("git", "-C", repoPath, "log", "-n", "1", "--format=%B", fullHash).Output()
	if err != nil {
		return "", fmt.Errorf("read commit message: %w", err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func resolveReachableCommit(repoPath, hashOrRef string) (string, error) {
	h := strings.TrimSpace(hashOrRef)
	if h == "" {
		return "", fmt.Errorf("commit hash is required")
	}
	out, err := HiddenCmd("git", "-C", repoPath, "rev-parse", "--verify", h+"^{commit}").Output()
	if err != nil {
		return "", fmt.Errorf("commit '%s' not found", h)
	}
	full := strings.TrimSpace(string(out))
	if err := HiddenCmd("git", "-C", repoPath, "merge-base", "--is-ancestor", full, "HEAD").Run(); err != nil {
		return "", fmt.Errorf("commit '%s' is not reachable from current HEAD", h)
	}
	return full, nil
}

func ensureNoStagedChanges(repoPath string) error {
	if err := HiddenCmd("git", "-C", repoPath, "diff", "--cached", "--quiet").Run(); err != nil {
		return fmt.Errorf("you have staged changes ready to commit — commit or reset them before amending HEAD")
	}
	return nil
}

// RewordCommit changes the message of a single commit cleanly.
func RewordCommit(repoPath, hash, newMessage string) error {
	if repoPath == "" {
		repoPath = "."
	}
	if strings.TrimSpace(newMessage) == "" {
		return fmt.Errorf("message cannot be empty")
	}
	fullHash, err := resolveReachableCommit(repoPath, hash)
	if err != nil {
		return err
	}

	headOut, _ := HiddenCmd("git", "-C", repoPath, "rev-parse", "HEAD").Output()
	if strings.TrimSpace(string(headOut)) == fullHash {
		if err := ensureNoStagedChanges(repoPath); err != nil {
			return err
		}
		cmd := HiddenCmd("git", "-C", repoPath, "commit", "--amend", "--allow-empty", "--no-verify", "-F", "-")
		cmd.Stdin = strings.NewReader(newMessage)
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
		"GITM_TARGET_COMMIT="+fullHash,
		"GITM_MSG_FILE="+tmpPath,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("reword failed: %s", strings.TrimSpace(string(output)))
	}

	cleanFilterBranchRefs(repoPath)
	return nil
}

// ReauthorCommit changes the author identity of a single commit cleanly.
func ReauthorCommit(repoPath, hash, newName, newEmail string) error {
	if repoPath == "" {
		repoPath = "."
	}
	fullHash, err := resolveReachableCommit(repoPath, hash)
	if err != nil {
		return err
	}

	headOut, _ := HiddenCmd("git", "-C", repoPath, "rev-parse", "HEAD").Output()
	if strings.TrimSpace(string(headOut)) == fullHash {
		if err := ensureNoStagedChanges(repoPath); err != nil {
			return err
		}
		cmd := HiddenCmd("git", "-C", repoPath, "commit", "--amend", "--allow-empty", "--no-edit", "--no-verify",
			"--author", fmt.Sprintf("%s <%s>", newName, newEmail))
		cmd.Env = append(os.Environ(),
			"GIT_COMMITTER_NAME="+newName,
			"GIT_COMMITTER_EMAIL="+newEmail,
		)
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
		"GITM_TARGET_COMMIT="+fullHash,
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

	var targetRefs []string
	if brOut, bErr := HiddenCmd("git", "-C", repoPath, "for-each-ref", "--format=%(refname)", "refs/heads/").Output(); bErr == nil {
		for _, r := range strings.Split(strings.TrimSpace(string(brOut)), "\n") {
			if rt := strings.TrimSpace(r); rt != "" {
				targetRefs = append(targetRefs, rt)
			}
		}
	}
	if _, dErr := HiddenCmd("git", "-C", repoPath, "symbolic-ref", "--quiet", "HEAD").Output(); dErr != nil {
		// Detached HEAD (e.g. inside submodule) -> include HEAD explicitly
		targetRefs = append(targetRefs, "HEAD")
	}
	if len(targetRefs) == 0 {
		targetRefs = []string{"HEAD"}
	}

	args := append([]string{"-C", repoPath, "filter-branch", "-f", "--env-filter", filterScript, "--"}, targetRefs...)
	cmd := HiddenCmd("git", args...)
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
