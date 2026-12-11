package services

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type MismatchedCommit struct {
	Hash         string `json:"hash"`
	AuthorName   string `json:"authorName"`
	AuthorEmail  string `json:"authorEmail"`
	Subject      string `json:"subject"`
	IsPushed     bool   `json:"isPushed"`
	ExpectedName string `json:"expectedName"`
	ExpectedEmail string `json:"expectedEmail"`
}

// FindMismatchedCommits checks recent commits against the current git identity.
// Only flags commits where the author doesn't match the currently configured identity.
func FindMismatchedCommits(repoPath string, limit int) ([]MismatchedCommit, error) {
	if limit <= 0 {
		limit = 20
	}

	currentName, _ := HiddenCmd("git", "-C", repoPath, "config", "user.name").Output()
	currentEmail, _ := HiddenCmd("git", "-C", repoPath, "config", "user.email").Output()
	expectedName := strings.TrimSpace(string(currentName))
	expectedEmail := strings.TrimSpace(string(currentEmail))

	if expectedEmail == "" {
		return nil, fmt.Errorf("no git identity configured in this repo. Run 'gitm use <account>' first")
	}

	logFmt := "--format=%H|%an|%ae|%s"
	out, err := HiddenCmd("git", "-C", repoPath, "log", logFmt, "-n", strconv.Itoa(limit)).Output()
	if err != nil {
		return nil, fmt.Errorf("not a git repository or no commits found")
	}

	trackingBranch, _ := HiddenCmd("git", "-C", repoPath, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}").Output()
	tracking := strings.TrimSpace(string(trackingBranch))

	var pushedHashes map[string]bool
	if tracking != "" {
		pushed, _ := HiddenCmd("git", "-C", repoPath, "log", "--format=%H", tracking).Output()
		pushedHashes = make(map[string]bool)
		for _, h := range strings.Split(strings.TrimSpace(string(pushed)), "\n") {
			if h != "" {
				pushedHashes[h] = true
			}
		}
	}

	mismatched := []MismatchedCommit{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 4)
		if len(parts) < 4 {
			continue
		}

		hash, name, email, subject := parts[0], parts[1], parts[2], parts[3]

		if email == expectedEmail {
			continue
		}

		isPushed := false
		if pushedHashes != nil {
			isPushed = pushedHashes[hash]
		}

		mismatched = append(mismatched, MismatchedCommit{
			Hash:          hash,
			AuthorName:    name,
			AuthorEmail:   email,
			Subject:       subject,
			IsPushed:      isPushed,
			ExpectedName:  expectedName,
			ExpectedEmail: expectedEmail,
		})
	}

	return mismatched, nil
}

// FixMismatchedCommits rewrites author info on unpushed commits only.
// Uses git rebase with env-filter for safety.
func FixMismatchedCommits(repoPath, correctName, correctEmail string, limit int) (int, error) {
	mismatched, err := FindMismatchedCommits(repoPath, limit)
	if err != nil {
		return 0, err
	}

	fixable := 0
	for _, c := range mismatched {
		if !c.IsPushed {
			fixable++
		}
	}

	if fixable == 0 {
		return 0, nil
	}

	// mismatched is ordered newest-first (from git log); find the oldest unpushed commit.
	var oldestUnpushed string
	for i := len(mismatched) - 1; i >= 0; i-- {
		if !mismatched[i].IsPushed {
			oldestUnpushed = mismatched[i].Hash
			break
		}
	}

	if oldestUnpushed == "" {
		return 0, nil
	}

	// Determine revision range safely (handle root commit which has no parent ^)
	revRange := oldestUnpushed + "^..HEAD"
	if err := HiddenCmd("git", "-C", repoPath, "rev-parse", "--verify", oldestUnpushed+"^").Run(); err != nil {
		revRange = "HEAD"
	}

	filterScript := `if [ "$GIT_AUTHOR_EMAIL" != "$GITM_EXPECTED_EMAIL" ]; then export GIT_AUTHOR_NAME="$GITM_EXPECTED_NAME"; export GIT_AUTHOR_EMAIL="$GITM_EXPECTED_EMAIL"; export GIT_COMMITTER_NAME="$GITM_EXPECTED_NAME"; export GIT_COMMITTER_EMAIL="$GITM_EXPECTED_EMAIL"; fi`

	cmd := HiddenCmd("git", "-C", repoPath, "filter-branch", "-f",
		"--env-filter", filterScript,
		revRange)
	cmd.Env = append(os.Environ(),
		"FILTER_BRANCH_SQUELCH_WARNING=1",
		"GITM_EXPECTED_NAME="+correctName,
		"GITM_EXPECTED_EMAIL="+correctEmail,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("rewrite failed: %s\n%w", string(output), err)
	}
	cleanFilterBranchRefs(repoPath)

	return fixable, nil
}
