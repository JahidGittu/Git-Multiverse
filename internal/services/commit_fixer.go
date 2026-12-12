package services

import (
	"bytes"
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

	pushedHashes := getPushedHashes(repoPath)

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

		if strings.EqualFold(email, expectedEmail) {
			continue
		}

		isPushed := pushedHashes[hash]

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

// FixMismatchedCommits rewrites author info ONLY on explicit unpushed non-merge commits.
// Never rewrites pushed commits or teammate commits pulled across merge commits.
func FixMismatchedCommits(repoPath, correctName, correctEmail string, limit int) (int, error) {
	if err := HiddenCmd("git", "-C", repoPath, "rev-parse", "--verify", "HEAD").Run(); err != nil {
		return 0, nil // unborn HEAD has nothing to rewrite
	}
	mismatched, err := FindMismatchedCommits(repoPath, limit)
	if err != nil {
		return 0, err
	}

	mismatchedUnpushed := make(map[string]bool)
	for _, c := range mismatched {
		if !c.IsPushed && !strings.EqualFold(c.AuthorEmail, correctEmail) {
			mismatchedUnpushed[c.Hash] = true
		}
	}
	if len(mismatchedUnpushed) == 0 {
		return 0, nil
	}

	// Narrow target commits strictly to non-merge commits reachable from HEAD and NOT reachable from any remote ref.
	var unpushedCmd *bytes.Buffer
	out, revErr := HiddenCmd("git", "-C", repoPath, "rev-list", "--no-merges", "HEAD", "--not", "--remotes").Output()
	_ = unpushedCmd
	if revErr != nil {
		return 0, fmt.Errorf("failed to compute unpushed commits: %w", revErr)
	}

	var targetHashes []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		h := strings.TrimSpace(line)
		if h != "" && mismatchedUnpushed[h] {
			targetHashes = append(targetHashes, h)
		}
	}
	if len(targetHashes) == 0 {
		return 0, nil
	}

	// oldestUnpushed is the last item in rev-list (newest-first) output
	oldestTarget := targetHashes[len(targetHashes)-1]
	revRange := oldestTarget + "^..HEAD"
	if err := HiddenCmd("git", "-C", repoPath, "rev-parse", "--verify", oldestTarget+"^").Run(); err != nil {
		revRange = "HEAD"
	}

	if err := ensureCleanWorktreeForRewrite(repoPath); err != nil {
		return 0, err
	}

	// Strictly allowlist ONLY explicit target commit hashes — immune to pushed or teammate commits inside merge ranges!
	filterScript := `case " $GITM_TARGET_HASHES " in *" $GIT_COMMIT "*) export GIT_AUTHOR_NAME="$GITM_EXPECTED_NAME"; export GIT_AUTHOR_EMAIL="$GITM_EXPECTED_EMAIL"; export GIT_COMMITTER_NAME="$GITM_EXPECTED_NAME"; export GIT_COMMITTER_EMAIL="$GITM_EXPECTED_EMAIL";; esac`

	cmd := HiddenCmd("git", "-C", repoPath, "filter-branch", "-f",
		"--env-filter", filterScript,
		revRange)
	cmd.Env = append(os.Environ(),
		"FILTER_BRANCH_SQUELCH_WARNING=1",
		"GITM_TARGET_HASHES="+strings.Join(targetHashes, " "),
		"GITM_EXPECTED_NAME="+correctName,
		"GITM_EXPECTED_EMAIL="+correctEmail,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("rewrite failed: %s\n%w", string(output), err)
	}
	cleanFilterBranchRefs(repoPath)

	return len(targetHashes), nil
}
