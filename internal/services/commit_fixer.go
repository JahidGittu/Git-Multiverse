package services

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
)

type MismatchedCommit struct {
	Hash          string `json:"hash"`
	AuthorName    string `json:"authorName"`
	AuthorEmail   string `json:"authorEmail"`
	Subject       string `json:"subject"`
	IsPushed      bool   `json:"isPushed"`
	IsSigned      bool   `json:"isSigned,omitempty"`
	ExpectedName  string `json:"expectedName"`
	ExpectedEmail string `json:"expectedEmail"`
}

// SignedCommitInfo identifies a cryptographically signed commit that would lose its signature on rewrite.
type SignedCommitInfo struct {
	Hash    string `json:"hash"`
	Status  string `json:"status"`
	Subject string `json:"subject"`
}

// FixCommitOptions controls signature preservation when rewriting unpushed commits (R10).
type FixCommitOptions struct {
	Limit           int
	StripSignatures bool
	Resign          bool
}

// FindSignedCommitsInRange inspects target commit hashes and returns any commits carrying a GPG or SSH signature.
func FindSignedCommitsInRange(repoPath string, hashes []string) ([]SignedCommitInfo, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	var signed []SignedCommitInfo
	for _, h := range hashes {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		rawObj, err := pkgGit.SafeReadOnly(repoPath, "cat-file", "-p", h).Output()
		if err != nil {
			continue
		}
		// Header stops at first blank line
		header := string(rawObj)
		if idx := strings.Index(header, "\n\n"); idx >= 0 {
			header = header[:idx]
		}
		hasGPGSig := strings.Contains(header, "\ngpgsig ") || strings.HasPrefix(header, "gpgsig ")
		sigStatus := "N"
		subject := ""
		if logOut, lErr := pkgGit.SafeReadOnly(repoPath, "log", "-1", "--format=%G?|%s", h).Output(); lErr == nil {
			parts := strings.SplitN(strings.TrimSpace(string(logOut)), "|", 2)
			if len(parts) >= 1 && strings.TrimSpace(parts[0]) != "" {
				sigStatus = strings.TrimSpace(parts[0])
			}
			if len(parts) == 2 {
				subject = parts[1]
			}
		}
		if hasGPGSig || (sigStatus != "" && sigStatus != "N") {
			if sigStatus == "N" || sigStatus == "" {
				sigStatus = "SIGNED"
			}
			signed = append(signed, SignedCommitInfo{
				Hash:    h,
				Status:  sigStatus,
				Subject: subject,
			})
		}
	}
	return signed, nil
}

// FindMismatchedCommits checks recent commits against the current git identity.
// Only flags commits where the author doesn't match the currently configured identity.
func FindMismatchedCommits(repoPath string, limit int) ([]MismatchedCommit, error) {
	if limit <= 0 {
		limit = 20
	}

	currentName, _ := pkgGit.SafeReadOnly(repoPath, "config", "user.name").Output()
	currentEmail, _ := pkgGit.SafeReadOnly(repoPath, "config", "user.email").Output()
	expectedName := strings.TrimSpace(string(currentName))
	expectedEmail := strings.TrimSpace(string(currentEmail))

	if expectedEmail == "" {
		return nil, fmt.Errorf("no git identity configured in this repo. Run 'gitm use <account>' first")
	}

	logFmt := "--format=%H|%an|%ae|%s"
	out, err := pkgGit.SafeReadOnly(repoPath, "log", logFmt, "-n", strconv.Itoa(limit)).Output()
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
		signedInfo, _ := FindSignedCommitsInRange(repoPath, []string{hash})

		mismatched = append(mismatched, MismatchedCommit{
			Hash:          hash,
			AuthorName:    name,
			AuthorEmail:   email,
			Subject:       subject,
			IsPushed:      isPushed,
			IsSigned:      len(signedInfo) > 0,
			ExpectedName:  expectedName,
			ExpectedEmail: expectedEmail,
		})
	}

	return mismatched, nil
}

// FixMismatchedCommits rewrites author info ONLY on explicit unpushed non-merge commits.
// Never rewrites pushed commits or strips cryptographic signatures silently.
func FixMismatchedCommits(repoPath, correctName, correctEmail string, limit int) (int, error) {
	return FixMismatchedCommitsWithOptions(repoPath, correctName, correctEmail, FixCommitOptions{Limit: limit})
}

// FixMismatchedCommitsWithOptions rewrites unpushed mismatched commits while guarding signed commits (R10).
func FixMismatchedCommitsWithOptions(repoPath, correctName, correctEmail string, opts FixCommitOptions) (int, error) {
	if err := pkgGit.SafeReadOnly(repoPath, "rev-parse", "--verify", "HEAD").Run(); err != nil {
		return 0, nil // unborn HEAD has nothing to rewrite
	}
	mismatched, err := FindMismatchedCommits(repoPath, opts.Limit)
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
	out, revErr := pkgGit.SafeReadOnly(repoPath, "rev-list", "--no-merges", "HEAD", "--not", "--remotes").Output()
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

	// oldestTarget is the last item in rev-list (newest-first) output; rewriting it also rewrites all descendant commits up to HEAD!
	oldestTarget := targetHashes[len(targetHashes)-1]
	revRange := oldestTarget + "^..HEAD"
	if err := pkgGit.SafeReadOnly(repoPath, "rev-parse", "--verify", oldestTarget+"^").Run(); err != nil {
		revRange = "HEAD"
	}

	// R10: Check ALL commits in the rewritten range (not just targetHashes) for cryptographic signatures!
	rangeOut, _ := pkgGit.SafeReadOnly(repoPath, "rev-list", revRange).Output()
	var rangeHashes []string
	for _, line := range strings.Split(strings.TrimSpace(string(rangeOut)), "\n") {
		if h := strings.TrimSpace(line); h != "" {
			rangeHashes = append(rangeHashes, h)
		}
	}
	if len(rangeHashes) == 0 {
		rangeHashes = targetHashes
	}
	signedCommits, _ := FindSignedCommitsInRange(repoPath, rangeHashes)
	if len(signedCommits) > 0 && !opts.StripSignatures && !opts.Resign {
		var labels []string
		for _, sc := range signedCommits {
			short := sc.Hash
			if len(short) > 8 {
				short = short[:8]
			}
			labels = append(labels, fmt.Sprintf("%s (%s)", short, sc.Subject))
		}
		return 0, fmt.Errorf("refusing to rewrite %d signed commit(s) [%s] because rewriting strips cryptographic signatures; pass --strip-signatures to discard signatures or --resign if local signing is configured", len(signedCommits), strings.Join(labels, ", "))
	}

	if err := ensureCleanWorktreeForRewrite(repoPath); err != nil {
		return 0, err
	}

	// Strictly allowlist ONLY explicit target commit hashes — immune to pushed or teammate commits inside merge ranges!
	filterScript := `case " $GITM_TARGET_HASHES " in *" $GIT_COMMIT "*) export GIT_AUTHOR_NAME="$GITM_EXPECTED_NAME"; export GIT_AUTHOR_EMAIL="$GITM_EXPECTED_EMAIL"; export GIT_COMMITTER_NAME="$GITM_EXPECTED_NAME"; export GIT_COMMITTER_EMAIL="$GITM_EXPECTED_EMAIL";; esac`

	fbArgs := []string{"filter-branch", "-f", "--env-filter", filterScript}
	if opts.Resign {
		signingKeyOut, _ := pkgGit.SafeReadOnly(repoPath, "config", "user.signingkey").Output()
		if strings.TrimSpace(string(signingKeyOut)) == "" {
			return 0, fmt.Errorf("cannot --resign: no user.signingkey is configured in this repository")
		}
		fbArgs = append(fbArgs, "--commit-filter", `git commit-tree -S "$@"`)
	}
	fbArgs = append(fbArgs, revRange)

	cmd := pkgGit.Safe(repoPath, fbArgs...)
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
