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

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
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
	{"OpenAI API Key", regexp.MustCompile(`sk-proj-[A-Za-z0-9_-]{20,}`)},
	{"Anthropic API Key", regexp.MustCompile(`sk-ant-(?:api\d+-)?[A-Za-z0-9_-]{20,}`)},
	{"Firebase / Google API Key", regexp.MustCompile(`AIza[0-9A-Za-z\-_]{35}`)},
	{"AWS Access Key", regexp.MustCompile(`(?:AKIA|ASIA)[0-9A-Z]{16}`)},
	{"Slack Token", regexp.MustCompile(`xox[baprs]-[0-9A-Za-z-]{10,}`)},
	{"Stripe Live Key", regexp.MustCompile(`(?:sk|rk)[-_]live[-_][A-Za-z0-9]{16,}`)},
	{"Stripe Webhook Secret", regexp.MustCompile(`whsec_[A-Za-z0-9]{20,}`)},
	{"JWT Token", regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{10,}`)},
	{"Database URI Credentials", regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql|mongodb(?:\+srv)?|redis|rediss)://[^/\s:@]+:[^/\s@]+@[^\s"'` + "`" + `<>]+`)},
	{"Private Key Header", regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)},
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
	switch low {
	case ".master_key", "id_rsa", "id_ed25519", "id_ecdsa",
		"kubeconfig", "google-services.json", "googleservice-info.plist",
		"terraform.tfstate", "terraform.tfstate.backup":
		return true
	}
	for _, ext := range []string{".pem", ".p12", ".pfx", ".p8", ".jks", ".keystore", ".tfvars"} {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	return false
}

// isSensitiveRepoPath verifies whether a repo-relative file carries sensitive plaintext secrets,
// allowing .env.gitm / .env.sealed ONLY when their contents prove cryptographic encryption,
// and flagging .npmrc files that embed an _authToken.
func isSensitiveRepoPath(repoDir, relPath string, preferStaged bool) bool {
	low := strings.ToLower(filepath.Base(strings.TrimSpace(relPath)))
	slash := filepath.ToSlash(strings.TrimSpace(relPath))

	if low == ".npmrc" && repoDir != "" {
		checkNpmrc := func(data []byte) bool {
			return strings.Contains(string(data), "_authToken")
		}
		if preferStaged {
			if out, err := pkgGit.SafeReadOnly(repoDir, "show", ":"+slash).Output(); err == nil {
				return checkNpmrc(out)
			}
		}
		if raw, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(slash))); err == nil {
			return checkNpmrc(raw)
		}
		if out, err := pkgGit.SafeReadOnly(repoDir, "show", "HEAD:"+slash).Output(); err == nil {
			return checkNpmrc(out)
		}
		return false
	}

	if !isSensitiveEnvOrKeyPath(relPath) {
		return false
	}
	if !strings.HasSuffix(low, ".gitm") && !strings.HasSuffix(low, ".sealed") {
		return true
	}
	if repoDir != "" && preferStaged {
		if out, err := pkgGit.SafeReadOnly(repoDir, "show", ":"+slash).Output(); err == nil {
			return !HasEncryptedVaultStructure(out)
		}
	}
	if repoDir != "" {
		// Check HEAD blob BEFORE disk when inspecting commits so replaced disk copies cannot hide committed plaintext.
		if !preferStaged {
			if out, err := pkgGit.SafeReadOnly(repoDir, "show", "HEAD:"+slash).Output(); err == nil {
				return !HasEncryptedVaultStructure(out)
			}
		}
		diskPath := filepath.Join(repoDir, filepath.FromSlash(slash))
		if HasEncryptedVaultStructureFile(diskPath) {
			return false
		}
		if out, err := pkgGit.SafeReadOnly(repoDir, "show", "HEAD:"+slash).Output(); err == nil {
			return !HasEncryptedVaultStructure(out)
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

// isGitProcessRunningFn allows deterministic unit testing without parallel-package git TOCTOU races.
var isGitProcessRunningFn = IsGitProcessRunning

// SetGitProcessRunningCheckForTest overrides the git-process liveness check for deterministic tests
// and returns a restore function.
func SetGitProcessRunningCheckForTest(fn func() bool) func() {
	prev := isGitProcessRunningFn
	if fn == nil {
		isGitProcessRunningFn = IsGitProcessRunning
	} else {
		isGitProcessRunningFn = fn
	}
	return func() { isGitProcessRunningFn = prev }
}

// CheckRepoIndexLock reports whether .git/index.lock exists and whether it is safe to auto-clear.
func CheckRepoIndexLock(repoPath string) (locked bool, stale bool, lockPath string, age time.Duration) {
	if strings.TrimSpace(repoPath) == "" {
		repoPath = "."
	}
	absPath, _ := filepath.Abs(repoPath)
	out, err := pkgGit.SafeReadOnly(absPath, "rev-parse", "--path-format=absolute", "--git-path", "index.lock").Output()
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
	if age > 15*time.Second && !isGitProcessRunningFn() {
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
	if isGitProcessRunningFn() {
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

func isEncryptedVaultPath(relPath string) bool {
	if !isSensitiveEnvOrKeyPath(relPath) {
		return false
	}
	low := strings.ToLower(filepath.Base(strings.TrimSpace(relPath)))
	return strings.HasSuffix(low, ".gitm") || strings.HasSuffix(low, ".sealed")
}

func isBase64ArmorBodyLine(trimmed string) bool {
	if len(trimmed) == 0 || len(trimmed) > 76 || strings.ContainsAny(trimmed, " \t=:") {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		isB64 := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '='
		if !isB64 {
			return false
		}
	}
	return true
}

func isEncryptedVaultCiphertextLine(repoDir, relPath, line string, preferStaged bool, inAgeArmor bool, verifiedCache map[string]bool) bool {
	if !isEncryptedVaultPath(relPath) {
		return false
	}
	if preferStaged && repoDir != "" {
		verified, seen := verifiedCache[relPath]
		if !seen {
			verified = !isSensitiveRepoPath(repoDir, relPath, true)
			verifiedCache[relPath] = verified
		}
		if !verified {
			return false
		}
	}

	t := strings.TrimSpace(line)
	if strings.HasPrefix(t, envVaultDEKPrefix) ||
		strings.HasPrefix(t, envVaultMACPrefix) ||
		strings.HasPrefix(t, envVaultMetaPrefix) ||
		strings.HasPrefix(t, envVaultRecipSpecPref) {
		return true
	}
	if eqIdx := strings.IndexByte(t, '='); eqIdx > 0 {
		val := strings.Trim(strings.TrimSpace(t[eqIdx+1:]), `"`)
		if strings.HasPrefix(val, envEncValueV3Prefix) ||
			strings.HasPrefix(val, envEncValueV2Prefix) ||
			strings.HasPrefix(val, envEncValuePrefix) {
			return true
		}
	}
	return inAgeArmor && isBase64ArmorBodyLine(t)
}

func scanPatchDiffForSecrets(diffText, repoDir string, preferStaged bool) []SecretMatch {
	var findings []SecretMatch
	verifiedCache := make(map[string]bool)
	curFile := ""
	lineNum := 0
	inAgeArmor := false

	for _, line := range strings.Split(strings.ReplaceAll(diffText, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "+++ b/") {
			curFile = strings.TrimPrefix(line, "+++ b/")
			inAgeArmor = false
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
			inAgeArmor = false
			continue
		}
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			lineNum++
			added := line[1:]
			trimmed := strings.TrimSpace(added)
			if trimmed == "-----BEGIN AGE ENCRYPTED FILE-----" {
				inAgeArmor = true
				continue
			}
			if trimmed == "-----END AGE ENCRYPTED FILE-----" {
				inAgeArmor = false
				continue
			}
			if isEncryptedVaultCiphertextLine(repoDir, curFile, added, preferStaged, inAgeArmor, verifiedCache) {
				continue
			}
			for _, rule := range secretScanRules {
				if m := rule.re.FindString(added); m != "" {
					findings = append(findings, SecretMatch{
						File:     curFile,
						LineNum:  lineNum,
						RuleName: rule.name,
						Snippet:  MaskPAT(m),
					})
				}
			}
		}
	}
	return findings
}

// InspectRepoPreCommitSafety scans staged changes for .env/private keys, >95MB blobs, and hardcoded secrets.
func InspectRepoPreCommitSafety(repoPath string) (*RepoSafetyReport, error) {
	if strings.TrimSpace(repoPath) == "" {
		repoPath = "."
	}
	absPath, _ := filepath.Abs(repoPath)
	rep := &RepoSafetyReport{}
	rep.IndexLocked, rep.IndexLockStale, rep.IndexLockPath, _ = CheckRepoIndexLock(absPath)

	namesOut, err := pkgGit.SafeReadOnly(absPath, "diff", "--cached", "--name-only", "--diff-filter=ACMR").Output()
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

	diffOut, dErr := pkgGit.SafeReadOnly(absPath, "diff", "--cached", "-U0", "--no-color").Output()
	if dErr == nil {
		rep.SecretFindings = append(rep.SecretFindings, scanPatchDiffForSecrets(string(diffOut), absPath, true)...)
	}

	return rep, nil
}

func stagedOrDiskSize(repoDir, relPath string) int64 {
	if lsOut, err := pkgGit.SafeReadOnly(repoDir, "ls-files", "-s", "--", relPath).Output(); err == nil {
		fields := strings.Fields(strings.TrimSpace(string(lsOut)))
		if len(fields) >= 2 && len(fields[1]) >= 40 {
			if szOut, sErr := pkgGit.SafeReadOnly(repoDir, "cat-file", "-s", fields[1]).Output(); sErr == nil {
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

// InspectRepoPrePushSafety inspects unpushed commits (actual commit objects & diffs, including
// committed-then-deleted blobs), locks, detached HEAD state, and unpushed tags.
func InspectRepoPrePushSafety(repoPath string) (*RepoSafetyReport, error) {
	if strings.TrimSpace(repoPath) == "" {
		repoPath = "."
	}
	absPath, _ := filepath.Abs(repoPath)
	rep := &RepoSafetyReport{}
	rep.IndexLocked, rep.IndexLockStale, rep.IndexLockPath, _ = CheckRepoIndexLock(absPath)

	if brOut, err := pkgGit.SafeReadOnly(absPath, "symbolic-ref", "--short", "-q", "HEAD").Output(); err == nil {
		rep.CurrentBranch = strings.TrimSpace(string(brOut))
	} else {
		rep.DetachedHEAD = true
	}

	if _, uErr := pkgGit.SafeReadOnly(absPath, "rev-parse", "--abbrev-ref", "@{u}").Output(); uErr == nil {
		rep.UpstreamTracking = true
	}

	// Scan ACTUAL unpushed Git objects (`rev-list --objects` + `cat-file --batch-check`) so blobs
	// committed and subsequently removed via `git rm` are still caught before push.
	revSpec := []string{"HEAD", "--not", "--remotes"}
	if rep.UpstreamTracking {
		revSpec = []string{"@{u}..HEAD"}
	}

	revObjArgs := append([]string{"rev-list", "--objects"}, revSpec...)
	seenFiles := make(map[string]bool)
	seenLarge := make(map[string]bool)
	var blobLines []string
	blobPathBySHA := make(map[string]string)
	if objOut, err := pkgGit.SafeReadOnly(absPath, revObjArgs...).Output(); err == nil {
		for _, ln := range strings.Split(strings.ReplaceAll(string(objOut), "\r\n", "\n"), "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" {
				continue
			}
			parts := strings.SplitN(ln, " ", 2)
			if len(parts) < 2 || parts[1] == "" {
				continue
			}
			sha, rel := parts[0], filepath.ToSlash(strings.TrimSpace(parts[1]))
			if rel == "" {
				continue
			}
			blobPathBySHA[sha] = rel
			blobLines = append(blobLines, sha)
		}
	}

	if len(blobLines) > 0 {
		batchCmd := pkgGit.SafeReadOnly(absPath, "cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize)")
		batchCmd.Stdin = strings.NewReader(strings.Join(blobLines, "\n") + "\n")
		if metaOut, mErr := batchCmd.Output(); mErr == nil {
			for _, ln := range strings.Split(strings.ReplaceAll(string(metaOut), "\r\n", "\n"), "\n") {
				fields := strings.Fields(ln)
				if len(fields) < 3 || fields[1] != "blob" {
					continue
				}
				sha := fields[0]
				rel := blobPathBySHA[sha]
				sz, _ := strconv.ParseInt(fields[2], 10, 64)
				if sz >= largeBlobWarningBytes && !seenLarge[rel] {
					seenLarge[rel] = true
					rep.LargeFiles = append(rep.LargeFiles, LargeFileWarning{File: rel, SizeBytes: sz})
				}
				if !seenFiles[rel] {
					low := strings.ToLower(filepath.Base(rel))
					if isSensitiveEnvOrKeyPath(rel) {
						if strings.HasSuffix(low, ".gitm") || strings.HasSuffix(low, ".sealed") {
							if blobData, bErr := pkgGit.SafeReadOnly(absPath, "cat-file", "-p", sha).Output(); bErr == nil && !HasEncryptedVaultStructure(blobData) {
								seenFiles[rel] = true
								rep.EnvFiles = append(rep.EnvFiles, rel)
							}
						} else {
							seenFiles[rel] = true
							rep.EnvFiles = append(rep.EnvFiles, rel)
						}
					} else if low == ".npmrc" {
						if blobData, bErr := pkgGit.SafeReadOnly(absPath, "cat-file", "-p", sha).Output(); bErr == nil && strings.Contains(string(blobData), "_authToken") {
							seenFiles[rel] = true
							rep.EnvFiles = append(rep.EnvFiles, rel)
						}
					}
				}
			}
		}
	}

	// Scan unpushed commit patch diffs for hardcoded secrets (catching secrets added even if later deleted).
	patchArgs := append([]string{"log", "-p", "-U0", "--no-color"}, revSpec...)
	if diffOut, dErr := pkgGit.SafeReadOnly(absPath, patchArgs...).Output(); dErr == nil {
		rep.SecretFindings = append(rep.SecretFindings, scanPatchDiffForSecrets(string(diffOut), absPath, false)...)
	}

	// Detect lightweight/annotated tags pointing at HEAD not yet pushed to origin
	if tagsOut, tErr := pkgGit.SafeReadOnly(absPath, "tag", "--points-at", "HEAD").Output(); tErr == nil {
		for _, tag := range strings.Split(strings.ReplaceAll(string(tagsOut), "\r\n", "\n"), "\n") {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			if remOut, rErr := pkgGit.Safe(absPath, "ls-remote", "--tags", "origin", "refs/tags/"+tag).Output(); rErr == nil {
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

	if out, stErr := pkgGit.SafeReadOnly(absPath, "status", "--porcelain", "--untracked-files=no").Output(); stErr == nil && strings.TrimSpace(string(out)) != "" {
		return "", fmt.Errorf("commit or stash your uncommitted edits first before scrubbing unpushed history")
	}

	revRange := ""
	if _, uErr := pkgGit.SafeReadOnly(absPath, "rev-parse", "--verify", "--quiet", "@{u}").Output(); uErr == nil {
		if cntOut, cErr := pkgGit.SafeReadOnly(absPath, "rev-list", "--count", "@{u}..HEAD").Output(); cErr == nil {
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
	fbCmd := pkgGit.Safe(absPath, "filter-branch", "--force", "--index-filter", indexFilter, "--prune-empty", "--", revRange)
	fbCmd.Env = append(os.Environ(), "FILTER_BRANCH_SQUELCH_WARNING=1")
	if out, err := fbCmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("scrub unpushed file failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	// Clean filter-branch original ref backup
	if origRefs, rErr := pkgGit.SafeReadOnly(absPath, "for-each-ref", "--format=%(refname)", "refs/original/").Output(); rErr == nil {
		for _, ref := range strings.Split(strings.ReplaceAll(string(origRefs), "\r\n", "\n"), "\n") {
			ref = strings.TrimSpace(ref)
			if ref != "" {
				_ = pkgGit.Safe(absPath, "update-ref", "-d", ref).Run()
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
