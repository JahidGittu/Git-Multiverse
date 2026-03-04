package services

import (
	"fmt"
	"os/exec"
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

	logFmt := "--format=%H|%h|%an|%ae|%cn|%ce|%s|%aI"
	out, err := exec.Command("git", "-C", repoPath, "log", logFmt, "-n", strconv.Itoa(limit)).Output()
	if err != nil {
		return nil, fmt.Errorf("not a git repository or no commits found")
	}

	pushedHashes := getPushedHashes(repoPath)

	var commits []CommitInfo
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 8)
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
// Only works on unpushed commits (HEAD or recent).
func RewordCommit(repoPath, hash, newMessage string) error {
	if repoPath == "" {
		repoPath = "."
	}
	if newMessage == "" {
		return fmt.Errorf("message cannot be empty")
	}

	headHash, _ := exec.Command("git", "-C", repoPath, "rev-parse", "HEAD").Output()
	if strings.TrimSpace(string(headHash)) == hash {
		cmd := exec.Command("git", "-C", repoPath, "commit", "--amend", "-m", newMessage)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("amend failed: %s", strings.TrimSpace(string(output)))
		}
		return nil
	}

	envScript := fmt.Sprintf(
		`if [ "$GIT_COMMIT" = "%s" ]; then echo "%s" > /tmp/gitmultiverse_reword_msg; fi`,
		hash, strings.ReplaceAll(newMessage, `"`, `\"`),
	)
	msgFilterScript := fmt.Sprintf(
		`if [ "$GIT_COMMIT" = "%s" ]; then cat /tmp/gitmultiverse_reword_msg; else cat; fi`,
		hash,
	)

	cmd := exec.Command("git", "-C", repoPath, "filter-branch", "-f",
		"--env-filter", envScript,
		"--msg-filter", msgFilterScript,
		"HEAD")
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

	headHash, _ := exec.Command("git", "-C", repoPath, "rev-parse", "HEAD").Output()
	if strings.TrimSpace(string(headHash)) == hash {
		cmd := exec.Command("git", "-C", repoPath, "commit", "--amend", "--no-edit",
			"--author", fmt.Sprintf("%s <%s>", newName, newEmail))
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("amend failed: %s", strings.TrimSpace(string(output)))
		}
		return nil
	}

	filterScript := fmt.Sprintf(
		`if [ "$GIT_COMMIT" = "%s" ]; then export GIT_AUTHOR_NAME="%s"; export GIT_AUTHOR_EMAIL="%s"; export GIT_COMMITTER_NAME="%s"; export GIT_COMMITTER_EMAIL="%s"; fi`,
		hash, newName, newEmail, newName, newEmail,
	)

	cmd := exec.Command("git", "-C", repoPath, "filter-branch", "-f",
		"--env-filter", filterScript, "HEAD")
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

	var filterScript string
	if oldEmail == "" {
		filterScript = fmt.Sprintf(
			`export GIT_AUTHOR_NAME="%s"; export GIT_AUTHOR_EMAIL="%s"; export GIT_COMMITTER_NAME="%s"; export GIT_COMMITTER_EMAIL="%s"`,
			newName, newEmail, newName, newEmail,
		)
	} else {
		filterScript = fmt.Sprintf(
			`if [ "$GIT_AUTHOR_EMAIL" = "%s" ]; then export GIT_AUTHOR_NAME="%s"; export GIT_AUTHOR_EMAIL="%s"; export GIT_COMMITTER_NAME="%s"; export GIT_COMMITTER_EMAIL="%s"; fi`,
			oldEmail, newName, newEmail, newName, newEmail,
		)
	}

	cmd := exec.Command("git", "-C", repoPath, "filter-branch", "-f",
		"--env-filter", filterScript, "--", "--all")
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

func getPushedHashes(repoPath string) map[string]bool {
	tracking, _ := exec.Command("git", "-C", repoPath, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}").Output()
	t := strings.TrimSpace(string(tracking))
	if t == "" {
		return nil
	}
	pushed, _ := exec.Command("git", "-C", repoPath, "log", "--format=%H", t).Output()
	m := make(map[string]bool)
	for _, h := range strings.Split(strings.TrimSpace(string(pushed)), "\n") {
		if h != "" {
			m[h] = true
		}
	}
	return m
}

func cleanFilterBranchRefs(repoPath string) {
	refs, _ := exec.Command("git", "-C", repoPath, "for-each-ref", "--format=%(refname)", "refs/original/").Output()
	for _, ref := range strings.Split(strings.TrimSpace(string(refs)), "\n") {
		if ref != "" {
			_ = exec.Command("git", "-C", repoPath, "update-ref", "-d", ref).Run()
		}
	}
}
