package services

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
)

// SecretMatch represents a redacted secret candidate discovered in staged or unpushed changes.
type SecretMatch struct {
	File     string `json:"file"`
	LineNum  int    `json:"lineNum"`
	RuleName string `json:"ruleName"`
	Snippet  string `json:"snippet"`
}

// LargeFileWarning represents a blob exceeding the GitHub pre-push size threshold.
type LargeFileWarning struct {
	File      string `json:"file"`
	SizeBytes int64  `json:"sizeBytes"`
}

// RepoSafetyReport summarizes pre-commit / pre-push safety and health checks for a repo.
type RepoSafetyReport struct {
	EnvFiles          []string           `json:"envFiles,omitempty"`
	LargeFiles        []LargeFileWarning `json:"largeFiles,omitempty"`
	SecretFindings    []SecretMatch      `json:"secretFindings,omitempty"`
	IndexLocked       bool               `json:"indexLocked"`
	IndexLockStale    bool               `json:"indexLockStale"`
	IndexLockPath     string             `json:"indexLockPath,omitempty"`
	DetachedHEAD      bool               `json:"detachedHead"`
	UpstreamTracking  bool               `json:"upstreamTracking"`
	CurrentBranch     string             `json:"currentBranch,omitempty"`
	UnpushedTagNames  []string           `json:"unpushedTagNames,omitempty"`
	PhantomDiffCount  int                `json:"phantomDiffCount"`
	MissingLongPaths  bool               `json:"missingLongPaths"`
}

const largeBlobWarningBytes int64 = 95 * 1024 * 1024

var secretScanRules = []struct {
	name string
	re   *regexp.Regexp
}{
	{"GitHub PAT", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{16,}`)},
	{"GitHub Fine-Grained PAT", regexp.MustCompile(`github_pat_[A-Za-z0-9_]{22,}`)},
	{"GitLab PAT", regexp.MustCompile(`glpat-[A-Za-z0-9\-_]{16,}`)},
	{"AWS Access Key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{"Live API Secret", regexp.MustCompile(`sk[-_]live[-_][A-Za-z0-9]{16,}`)},
	{"Private Key Header", regexp.MustCompile(`-----BEGIN (?:RSA|OPENSSH|EC|DSA|PGP|PRIVATE) KEY-----`)},
}

func isSensitiveEnvOrKeyPath(relPath string) bool {
	low := strings.ToLower(filepath.Base(strings.TrimSpace(relPath)))
	if low == "" {
		return false
	}
	if low == ".env" || strings.HasPrefix(low, ".env.") {
		if strings.HasSuffix(low, ".example") || strings.HasSuffix(low, ".sample") || strings.HasSuffix(low, ".template") {
			return false
		}
		return true
	}
	if low == ".master_key" || low == "id_rsa" || low == "id_ed25519" || low == "id_ecdsa" {
		return true
	}
	return strings.HasSuffix(low, ".pem") || strings.HasSuffix(low, ".p12") || strings.HasSuffix(low, ".pfx")
}

// isSensitiveRepoPath verifies whether a repo-relative file carries sensitive plaintext secrets,
// allowing .env.gitm / .env.sealed ONLY when their contents prove cryptographic encryption.
func isSensitiveRepoPath(repoDir, relPath string, preferStaged bool) bool {
	if !isSensitiveEnvOrKeyPath(relPath) {
		return false
	}
	low := strings.ToLower(filepath.Base(strings.TrimSpace(relPath)))
	if !strings.HasSuffix(low, ".gitm") && !strings.HasSuffix(low, ".sealed") {
		return true
	}
	slash := filepath.ToSlash(strings.TrimSpace(relPath))
	if repoDir != "" && preferStaged {
		if out, err := HiddenCmd("git", "-C", repoDir, "show", ":"+slash).Output(); err == nil {
			return !IsVerifiedEncryptedVaultContent(out)
		}
	}
	if repoDir != "" {
		diskPath := filepath.Join(repoDir, filepath.FromSlash(slash))
		if IsVerifiedEncryptedVaultFile(diskPath) {
			return false
		}
		if out, err := HiddenCmd("git", "-C", repoDir, "show", "HEAD:"+slash).Output(); err == nil {
			return !IsVerifiedEncryptedVaultContent(out)
		}
	}
	return true
}

// IsGitRepositoryDir strictly reports whether dir itself is an intact Git working tree root.
// It delegates to pkg/git.IsValidGitWorktree so plain subdirectories, broken stubs, and bare archives return false.
func IsGitRepositoryDir(dir string) bool {
	return pkgGit.IsValidGitWorktree(dir)
}

// IsGitProcessRunning checks whether a live `git` process is currently executing on this OS.
func IsGitProcessRunning() bool {
	if runtime.GOOS == "windows" {
		out, err := HiddenCmd("tasklist", "/FI", "IMAGENAME eq git.exe", "/NH").Output()
		if err != nil {
			return false
		}
		return strings.Contains(strings.ToLower(string(out)), "git.exe")
	}
	out, err := HiddenCmd("pgrep", "-x", "git").Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// CheckRepoIndexLock reports whether .git/index.lock exists and whether it is safe to auto-clear.
func CheckRepoIndexLock(repoPath string) (locked bool, stale bool, lockPath string, age time.Duration) {
	if strings.TrimSpace(repoPath) == "" {
		repoPath = "."
	}
	absPath, _ := filepath.Abs(repoPath)
	out, err := HiddenCmd("git", "-C", absPath, "rev-parse", "--path-format=absolute", "--git-path", "index.lock").Output()
	if err == nil {
		lockPath = strings.TrimSpace(string(out))
	}
	if lockPath == "" {
		lockPath = filepath.Join(absPath, ".git", "index.lock")
	}
	info, statErr := os.Stat(lockPath)
	if statErr != nil {
		return false, false, lockPath, 0
	}
	age = time.Since(info.ModTime())
	if age > 15*time.Second && !IsGitProcessRunning() {
		stale = true
	}
	return true, stale, lockPath, age
}

// ClearStaleIndexLock deletes an orphaned .git/index.lock after confirming no git process is active.
func ClearStaleIndexLock(repoPath string) (string, error) {
	locked, _, lockPath, age := CheckRepoIndexLock(repoPath)
	if !locked {
		return "", fmt.Errorf("no .git/index.lock found")
	}
	if IsGitProcessRunning() {
		return "", fmt.Errorf("another git process is actively running right now; wait for it to finish before clearing index.lock")
	}
	if age < 5*time.Second {
		return "", fmt.Errorf("index.lock was created %v ago; wait a few seconds before removing", age.Round(time.Second))
	}
	if err := os.Remove(lockPath); err != nil {
		return "", fmt.Errorf("failed to remove %s: %w", lockPath, err)
	}
	return lockPath, nil
}

// InspectRepoPreCommitSafety scans staged changes for .env/private keys, >95MB blobs, and hardcoded secrets.
func InspectRepoPreCommitSafety(repoPath string) (*RepoSafetyReport, error) {
	if strings.TrimSpace(repoPath) == "" {
		repoPath = "."
	}
	absPath, _ := filepath.Abs(repoPath)
	rep := &RepoSafetyReport{}
	rep.IndexLocked, rep.IndexLockStale, rep.IndexLockPath, _ = CheckRepoIndexLock(absPath)

	namesOut, err := HiddenCmd("git", "-C", absPath, "diff", "--cached", "--name-only", "--diff-filter=ACMR").Output()
	if err == nil {
		for _, rel := range strings.Split(strings.ReplaceAll(string(namesOut), "\r\n", "\n"), "\n") {
			rel = strings.TrimSpace(rel)
			if rel == "" {
				continue
			}
			if isSensitiveRepoPath(absPath, rel, true) {
				rep.EnvFiles = append(rep.EnvFiles, rel)
			}
			if sz := stagedOrDiskSize(absPath, rel); sz >= largeBlobWarningBytes {
				rep.LargeFiles = append(rep.LargeFiles, LargeFileWarning{File: rel, SizeBytes: sz})
			}
		}
	}

	diffOut, dErr := HiddenCmd("git", "-C", absPath, "diff", "--cached", "-U0", "--no-color").Output()
	if dErr == nil {
		curFile := ""
		lineNum := 0
		for _, line := range strings.Split(strings.ReplaceAll(string(diffOut), "\r\n", "\n"), "\n") {
			if strings.HasPrefix(line, "+++ b/") {
				curFile = strings.TrimPrefix(line, "+++ b/")
				continue
			}
			if strings.HasPrefix(line, "@@ ") {
				if idx := strings.Index(line, "+"); idx >= 0 {
					numPart := strings.SplitN(line[idx+1:], " ", 2)[0]
					numPart = strings.SplitN(numPart, ",", 2)[0]
					if n, pErr := strconv.Atoi(numPart); pErr == nil {
						lineNum = n - 1
					}
				}
				continue
			}
			if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
				lineNum++
				added := line[1:]
				for _, rule := range secretScanRules {
					if m := rule.re.FindString(added); m != "" {
						rep.SecretFindings = append(rep.SecretFindings, SecretMatch{
							File:     curFile,
							LineNum:  lineNum,
							RuleName: rule.name,
							Snippet:  MaskPAT(m),
						})
					}
				}
			}
		}
	}

	return rep, nil
}

func stagedOrDiskSize(repoDir, relPath string) int64 {
	if lsOut, err := HiddenCmd("git", "-C", repoDir, "ls-files", "-s", "--", relPath).Output(); err == nil {
		fields := strings.Fields(strings.TrimSpace(string(lsOut)))
		if len(fields) >= 2 && len(fields[1]) >= 40 {
			if szOut, sErr := HiddenCmd("git", "-C", repoDir, "cat-file", "-s", fields[1]).Output(); sErr == nil {
				if sz, pErr := strconv.ParseInt(strings.TrimSpace(string(szOut)), 10, 64); pErr == nil {
					return sz
				}
			}
		}
	}
	if info, err := os.Stat(filepath.Join(repoDir, filepath.FromSlash(relPath))); err == nil {
		return info.Size()
	}
	return 0
}

// InspectRepoPrePushSafety inspects unpushed commits, locks, detached HEAD state, and unpushed tags.
func InspectRepoPrePushSafety(repoPath string) (*RepoSafetyReport, error) {
	if strings.TrimSpace(repoPath) == "" {
		repoPath = "."
	}
	absPath, _ := filepath.Abs(repoPath)
	rep := &RepoSafetyReport{}
	rep.IndexLocked, rep.IndexLockStale, rep.IndexLockPath, _ = CheckRepoIndexLock(absPath)

	if brOut, err := HiddenCmd("git", "-C", absPath, "symbolic-ref", "--short", "-q", "HEAD").Output(); err == nil {
		rep.CurrentBranch = strings.TrimSpace(string(brOut))
	} else {
		rep.DetachedHEAD = true
	}

	if _, uErr := HiddenCmd("git", "-C", absPath, "rev-parse", "--abbrev-ref", "@{u}").Output(); uErr == nil {
		rep.UpstreamTracking = true
	}

	// Scan unpushed commits for .env/keys or >95MB blobs
	revArgs := []string{"-C", absPath, "log", "HEAD", "--not", "--remotes", "--name-only", "--pretty=format:"}
	if rep.UpstreamTracking {
		revArgs = []string{"-C", absPath, "log", "@{u}..HEAD", "--name-only", "--pretty=format:"}
	}
	seenFiles := make(map[string]bool)
	if out, err := HiddenCmd("git", revArgs...).Output(); err == nil {
		for _, f := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
			f = strings.TrimSpace(f)
			if f == "" || seenFiles[f] {
				continue
			}
			seenFiles[f] = true
			if isSensitiveRepoPath(absPath, f, false) {
				rep.EnvFiles = append(rep.EnvFiles, f)
			}
			if sz := stagedOrDiskSize(absPath, f); sz >= largeBlobWarningBytes {
				rep.LargeFiles = append(rep.LargeFiles, LargeFileWarning{File: f, SizeBytes: sz})
			}
		}
	}

	// Detect lightweight/annotated tags pointing at HEAD not yet pushed to origin
	if tagsOut, tErr := HiddenCmd("git", "-C", absPath, "tag", "--points-at", "HEAD").Output(); tErr == nil {
		for _, tag := range strings.Split(strings.ReplaceAll(string(tagsOut), "\r\n", "\n"), "\n") {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			if remOut, rErr := HiddenCmd("git", "-C", absPath, "ls-remote", "--tags", "origin", "refs/tags/"+tag).Output(); rErr == nil {
				if strings.TrimSpace(string(remOut)) == "" {
					rep.UnpushedTagNames = append(rep.UnpushedTagNames, tag)
				}
			}
		}
	}

	if runtime.GOOS == "windows" && readGitConfigValue(absPath, "core.longpaths") == "" {
		rep.MissingLongPaths = true
	}

	return rep, nil
}

// ScrubUnpushedFile removes relPath ONLY from unpushed commits while keeping the local disk copy intact and adding it to .gitignore.
func ScrubUnpushedFile(repoPath, relPath string) (string, error) {
	if strings.TrimSpace(repoPath) == "" {
		repoPath = "."
	}
	absPath, _ := filepath.Abs(repoPath)
	cleanRel := filepath.ToSlash(strings.TrimSpace(relPath))
	if cleanRel == "" || strings.HasPrefix(cleanRel, "/") || strings.Contains(cleanRel, "..") {
		return "", fmt.Errorf("invalid relative file path: %q", relPath)
	}

	if out, stErr := HiddenCmd("git", "-C", absPath, "status", "--porcelain", "--untracked-files=no").Output(); stErr == nil && strings.TrimSpace(string(out)) != "" {
		return "", fmt.Errorf("commit or stash your uncommitted edits first before scrubbing unpushed history")
	}

	revRange := ""
	if _, uErr := HiddenCmd("git", "-C", absPath, "rev-parse", "--verify", "--quiet", "@{u}").Output(); uErr == nil {
		if cntOut, cErr := HiddenCmd("git", "-C", absPath, "rev-list", "--count", "@{u}..HEAD").Output(); cErr == nil {
			if n, _ := strconv.Atoi(strings.TrimSpace(string(cntOut))); n == 0 {
				return "", fmt.Errorf("'%s' appears in already-pushed commits; rotate/revoke secrets and force-push explicitly", cleanRel)
			}
		}
		revRange = "@{u}..HEAD"
	} else {
		revRange = "HEAD"
	}

	diskPath := filepath.Join(absPath, filepath.FromSlash(cleanRel))
	var backup []byte
	hadDiskFile := false
	if raw, rErr := os.ReadFile(diskPath); rErr == nil {
		backup = raw
		hadDiskFile = true
	}

	indexFilter := fmt.Sprintf("git rm --cached --ignore-unmatch -r -- %s", POSIXSingleQuote(cleanRel))
	fbCmd := HiddenCmd("git", "-C", absPath, "filter-branch", "--force", "--index-filter", indexFilter, "--prune-empty", "--", revRange)
	fbCmd.Env = append(os.Environ(), "FILTER_BRANCH_SQUELCH_WARNING=1")
	if out, err := fbCmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("scrub unpushed file failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	// Clean filter-branch original ref backup
	if origRefs, rErr := HiddenCmd("git", "-C", absPath, "for-each-ref", "--format=%(refname)", "refs/original/").Output(); rErr == nil {
		for _, ref := range strings.Split(strings.ReplaceAll(string(origRefs), "\r\n", "\n"), "\n") {
			ref = strings.TrimSpace(ref)
			if ref != "" {
				_ = HiddenCmd("git", "-C", absPath, "update-ref", "-d", ref).Run()
			}
		}
	}

	// Restore local disk copy and ensure .gitignore ignores it cleanly
	if hadDiskFile {
		_ = os.MkdirAll(filepath.Dir(diskPath), 0755)
		_ = os.WriteFile(diskPath, backup, 0644)
	}
	appendIgnorePatternIfMissing(absPath, cleanRel)

	return cleanRel, nil
}

func appendIgnorePatternIfMissing(repoDir, pattern string) {
	giPath := filepath.Join(repoDir, ".gitignore")
	existing, _ := os.ReadFile(giPath)
	for _, line := range strings.Split(strings.ReplaceAll(string(existing), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == pattern {
			return
		}
	}
	prefix := ""
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		prefix = "\n"
	}
	_ = os.WriteFile(giPath, append(existing, []byte(prefix+pattern+"\n")...), 0644)
}
