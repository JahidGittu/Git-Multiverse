package services

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/pkg/detection"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"gorm.io/gorm"
)

var semverDirRegex = regexp.MustCompile(`^\d+\.\d+(\.\d+)*$`)

var scannerSkipDirs = map[string]bool{
	"node_modules": true, ".cache": true, "appdata": true, "library": true,
	".local": true, "vendor": true, "__pycache__": true, "$recycle.bin": true,
	"system volume information": true, ".tmp": true, ".codex": true, ".gemini": true,
	".npm": true, ".cargo": true, ".rustup": true, ".gradle": true, ".pub-cache": true,
	".pyenv": true, ".conda": true, ".venv": true, "venv": true, ".dart_tool": true,
	".vscode": true, ".antigravity": true, ".cursor": true, ".idea": true,
	"windows": true, "program files": true, "program files (x86)": true, "programdata": true,
	"downloads": true, "onedrivetemp": true, "$sysreset": true, "chocolatey": true,
	".nuget": true, ".m2": true, ".oh-my-zsh": true, "scoop": true,
	"temp": true, "tmp": true, "dist": true, "build": true, "target": true, "pods": true,
	"recovery": true, "perflogs": true, "msocache": true, "windows.old": true,
	"programw6432": true,
}

func isWholeDriveSystemDir(parentPath, name string) bool {
	lower := strings.ToLower(name)
	cleanParent := filepath.Clean(parentPath)
	isRootDir := cleanParent == "/" || (len(cleanParent) <= 3 && strings.HasSuffix(cleanParent, `\`))
	if !isRootDir {
		return false
	}
	switch lower {
	case "proc", "sys", "dev", "run", "snap", "boot", "sbin", "bin", "usr", "var", "etc", "lib", "lib64", "lib32", "cores", "system", "private", "intel", "amd", "nvidia":
		return true
	}
	return false
}

func isGoModuleCacheDir(dirPath string) bool {
	if st, err := os.Stat(filepath.Join(dirPath, "pkg", "mod")); err == nil && st.IsDir() {
		return true
	}
	return false
}

// IsExcludedScanPath enforces consistent hidden/OS/IDE/SDK/cache/junction directory exclusions
// shared across repository scanning and local Git config discovery.
func IsExcludedScanPath(name, fullPath string) bool {
	if name == "" || name == ".git" {
		return false
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	lowerName := strings.ToLower(name)
	if scannerSkipDirs[lowerName] || semverDirRegex.MatchString(name) {
		return true
	}
	if lowerName == "flutter" && isFlutterSDKDir(fullPath) {
		return true
	}
	if lowerName == "go" && isGoModuleCacheDir(fullPath) {
		return true
	}
	if pkgGit.IsSymlinkOrJunction(fullPath) {
		return true
	}
	return false
}

func isFlutterSDKDir(dirPath string) bool {
	if _, err := os.Stat(filepath.Join(dirPath, "bin", "cache")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dirPath, "packages", "flutter_tools")); err == nil {
		return true
	}
	return false
}

// RepoScanResult holds the result of scanning a single repository
type RepoScanResult struct {
	Path                  string   `json:"path"`
	RemoteURL             string   `json:"remoteUrl"`
	UserName              string   `json:"userName"`
	UserEmail             string   `json:"userEmail"`
	AccountName           string   `json:"accountName"`
	ExpectedAccount       string   `json:"expectedAccount,omitempty"`
	OwnerAccount          string   `json:"ownerAccount,omitempty"`
	OriginOwnership       string   `json:"originOwnership,omitempty"` // bound | account-match | fork | external | local-only | unbound
	IsExternalOrigin      bool     `json:"isExternalOrigin,omitempty"`
	RemoteOwner           string   `json:"remoteOwner,omitempty"`
	InheritedAccount      string   `json:"inheritedAccount,omitempty"`
	RepoAuthorName        string   `json:"repoAuthorName,omitempty"`
	RepoAuthorEmail       string   `json:"repoAuthorEmail,omitempty"`
	IdentitySource        string   `json:"identitySource,omitempty"` // local | includeIf | global | none
	Namespace             string   `json:"namespace,omitempty"`
	Status                string   `json:"status"`
	HasIssue              bool     `json:"hasIssue"`
	IssueTag              string   `json:"issueTag,omitempty"`
	IssueReason           string   `json:"issueReason,omitempty"`
	FixID                 string   `json:"fixId,omitempty"`
	FixLabel              string   `json:"fixLabel,omitempty"`
	SecondaryFixID        string   `json:"secondaryFixId,omitempty"`
	SecondaryFixLabel     string   `json:"secondaryFixLabel,omitempty"`
	Branch                string   `json:"branch,omitempty"`
	Protocol              string   `json:"protocol,omitempty"`
	DirtyCount            int      `json:"dirtyCount"`
	UnpushedCount         int      `json:"unpushedCount"`
	UnpushedMismatchCount int      `json:"unpushedMismatchCount"`
	HasIndexLock          bool     `json:"hasIndexLock"`
	StagedSensitiveCount  int      `json:"stagedSensitiveCount"`
	OversizedCount        int      `json:"oversizedCount"`
	SSHSigningEnabled     bool     `json:"sshSigningEnabled"`
	EnvDriftCount         int      `json:"envDriftCount,omitempty"`
	EnvDriftFiles         []string `json:"envDriftFiles,omitempty"`
	HasEnvVault           bool     `json:"hasEnvVault,omitempty"`
}

// ScanRepositories walks a directory tree, finds all git repos (including worktree/submodule .git files and bare repos),
// checks their effective identity configuration (respecting includeIf and gitmultiverse.account rules), and cross-references accounts.
func ScanRepositories(db *gorm.DB, ctx context.Context, rootPath string) ([]RepoScanResult, error) {
	if rootPath == "" {
		return ScanRepositoriesMulti(db, ctx, nil)
	}
	return ScanRepositoriesMulti(db, ctx, []string{rootPath})
}

// ResolveDefaultWorkspaceRoots returns sensible existing developer workspace directories
// under $HOME instead of blindly ingesting ~/.cache, ~/.vscode, or arbitrary user folders.
func ResolveDefaultWorkspaceRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	candidates := []string{
		"_Projects", "Projects", "projects",
		"Code", "code", "Workspace", "workspace", "Workspaces",
		"Repos", "repos", "Dev", "dev", "src",
		"Desktop", "Documents",
	}
	var found []string
	seen := make(map[string]bool)
	for _, sub := range candidates {
		p := filepath.Join(home, sub)
		info, err := os.Stat(p)
		if err != nil || !info.IsDir() {
			continue
		}
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		found = append(found, clean)
	}
	return found
}

// DiscoverGitReposOptions configures bounded multi-drive or folder-scoped .git repository discovery.
type DiscoverGitReposOptions struct {
	Roots         []string `json:"roots,omitempty"`
	ScanAllDrives bool     `json:"scanAllDrives,omitempty"`
	MaxDepth      int      `json:"maxDepth,omitempty"`
	MaxDirs       int      `json:"maxDirs,omitempty"`
}

// DiscoverGitRepos safely crawls either all local drives (ScanAllDrives) or specific folders
// using IsExcludedScanPath + symlink cycle guards and returns classified RepoScanResult entries.
func DiscoverGitRepos(db *gorm.DB, ctx context.Context, opts DiscoverGitReposOptions) ([]RepoScanResult, error) {
	roots := opts.Roots
	maxDepth := opts.MaxDepth
	maxDirs := opts.MaxDirs
	if opts.ScanAllDrives {
		roots = ListAvailableScanDrives()
		if maxDepth <= 0 {
			maxDepth = 6
		}
		if maxDirs <= 0 {
			maxDirs = 100000
		}
	} else {
		if len(roots) == 0 {
			roots = ResolveDefaultWorkspaceRoots()
		}
		if maxDepth <= 0 {
			maxDepth = 7
		}
		if maxDirs <= 0 {
			maxDirs = 50000
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
	}
	return scanRepositoriesMultiWithLimits(db, ctx, roots, maxDepth, maxDirs)
}

// ScanRepositoriesMulti scans one or more root folders concurrently with symlink cycle protection and deterministic issue sorting.
func ScanRepositoriesMulti(db *gorm.DB, ctx context.Context, roots []string) ([]RepoScanResult, error) {
	if len(roots) == 0 {
		roots = ResolveDefaultWorkspaceRoots()
	}
	return scanRepositoriesMultiWithLimits(db, ctx, roots, 5, 0)
}

func collectGitRepoPaths(ctx context.Context, roots []string, maxDepth, maxDirs int) []string {
	var repoPaths []string
	seenRepos := make(map[string]bool)
	visitedDirs := make(map[string]bool)
	visitedCount := 0

	addRepo := func(repoDir string) {
		canonical := filepath.Clean(repoDir)
		if r, err := filepath.EvalSymlinks(canonical); err == nil && r != "" {
			canonical = filepath.Clean(r)
		}
		key := canonical
		if runtime.GOOS == "windows" {
			key = strings.ToLower(canonical)
		}
		if !seenRepos[key] {
			seenRepos[key] = true
			repoPaths = append(repoPaths, repoDir)
		}
	}

	type walkNode struct {
		path  string
		depth int
	}

	for _, rawRoot := range roots {
		cleanRoot := strings.TrimSpace(rawRoot)
		if cleanRoot == "" {
			continue
		}
		if exp, eErr := expandHomePath(cleanRoot); eErr == nil {
			cleanRoot = exp
		}
		if info, sErr := os.Stat(cleanRoot); sErr != nil || !info.IsDir() {
			continue
		}

		queue := []walkNode{{path: cleanRoot, depth: 0}}
		for len(queue) > 0 {
			if ctx != nil && ctx.Err() != nil {
				break
			}
			if maxDirs > 0 && visitedCount >= maxDirs {
				break
			}
			cur := queue[0]
			queue = queue[1:]

			realCur := filepath.Clean(cur.path)
			if r, rErr := filepath.EvalSymlinks(realCur); rErr == nil && r != "" {
				realCur = filepath.Clean(r)
			}
			vKey := realCur
			if runtime.GOOS == "windows" {
				vKey = strings.ToLower(realCur)
			}
			if visitedDirs[vKey] {
				continue
			}
			visitedDirs[vKey] = true
			visitedCount++

			entries, rErr := os.ReadDir(cur.path)
			if rErr != nil {
				continue
			}

			hasDotGit := false
			for _, ent := range entries {
				if ent.Name() == ".git" {
					hasDotGit = true
					break
				}
			}
			if hasDotGit {
				if pkgGit.IsValidGitWorktree(cur.path) {
					addRepo(cur.path)
				}
				continue
			}
			if strings.HasSuffix(strings.ToLower(cur.path), ".git") {
				continue
			}
			if cur.depth >= maxDepth {
				continue
			}

			for _, ent := range entries {
				name := ent.Name()
				lowerName := strings.ToLower(name)
				full := filepath.Join(cur.path, name)
				if !ent.IsDir() || IsExcludedScanPath(name, full) || isWholeDriveSystemDir(cur.path, name) {
					continue
				}
				if strings.HasSuffix(lowerName, ".git") {
					continue
				}
				queue = append(queue, walkNode{path: full, depth: cur.depth + 1})
			}
		}
	}
	return repoPaths
}

func scanRepositoriesMultiWithLimits(db *gorm.DB, ctx context.Context, roots []string, maxDepth, maxDirs int) ([]RepoScanResult, error) {
	if len(roots) == 0 {
		return []RepoScanResult{}, nil
	}

	var accounts []models.Account
	if db != nil {
		userRepo := repository.NewUserRepository(db)
		user, _ := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
		if user != nil {
			accountRepo := repository.NewAccountRepository(db)
			accounts, _ = accountRepo.FindByUserID(ctx, user.ID)
		}
	}

	repoPaths := collectGitRepoPaths(ctx, roots, maxDepth, maxDirs)
	if len(repoPaths) == 0 {
		return []RepoScanResult{}, nil
	}

	var sharedDetector *detection.Detector
	if len(accounts) > 0 {
		var allPatterns []models.Pattern
		for _, a := range accounts {
			allPatterns = append(allPatterns, a.Patterns...)
		}
		sharedDetector = detection.NewDetector(allPatterns, accounts)
	}

	sysHasHelper := hasSystemCredentialHelper()
	results := make([]RepoScanResult, len(repoPaths))
	workers := 8
	if len(repoPaths) < workers {
		workers = len(repoPaths)
	}
	jobs := make(chan int, len(repoPaths))
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				results[idx] = scanSingleRepoWithDetector(ctx, repoPaths[idx], accounts, sharedDetector, sysHasHelper)
			}
		}()
	}
	for i := range repoPaths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		ti, tj := scanIssueTier(results[i].Status), scanIssueTier(results[j].Status)
		if ti != tj {
			return ti < tj
		}
		bi := strings.ToLower(filepath.Base(results[i].Path))
		bj := strings.ToLower(filepath.Base(results[j].Path))
		if bi != bj {
			return bi < bj
		}
		return strings.ToLower(results[i].Path) < strings.ToLower(results[j].Path)
	})

	return results, nil
}

func scanIssueTier(status string) int {
	switch status {
	case "no-identity", "unknown-identity", "remote-mismatch", "wrong-folder":
		return 0
	case "https-403-risk", "ssh-403-risk":
		return 1
	default:
		return 2
	}
}

func scanSingleRepoWithDetector(ctx context.Context, repoPath string, accounts []models.Account, sharedDet *detection.Detector, sysHasHelper bool) RepoScanResult {
	result := RepoScanResult{
		Path:   repoPath,
		Status: "ok",
	}

	var credHelpers []string
	var sshCmd, acctHint, remotePushURL string
	var ignoreMismatch, allowAccount, ignoreWrongFolder string
	var commitGPGSign, gpgFormat string
	var isMarkedExternal, localUserEmailSet bool
	var allRemoteURLs []string

	runCtx := ctx
	if runCtx == nil {
		runCtx = context.Background()
	}
	cctx, cancel := context.WithTimeout(runCtx, 8*time.Second)
	defer cancel()

	processConfigEntry := func(scope, key, val string) {
		switch key {
		case "remote.origin.url":
			result.RemoteURL = val
			if val != "" {
				allRemoteURLs = append(allRemoteURLs, val)
			}
		case "remote.origin.pushurl":
			remotePushURL = val
			if val != "" {
				allRemoteURLs = append(allRemoteURLs, val)
			}
		case "user.name":
			result.UserName = val
		case "user.email":
			result.UserEmail = val
			if (scope == "local" || scope == "worktree") && strings.TrimSpace(val) != "" {
				localUserEmailSet = true
			}
		case "credential.namespace":
			result.Namespace = val
		case "gitmultiverse.account":
			acctHint = val
		case "credential.helper":
			credHelpers = append(credHelpers, val)
		case "core.sshcommand":
			sshCmd = val
		case "commit.gpgsign":
			commitGPGSign = val
		case "gpg.format":
			gpgFormat = val
		case "gitmultiverse.ignoremismatch":
			ignoreMismatch = val
		case "gitmultiverse.allowaccount":
			allowAccount = val
		case "gitmultiverse.ignorewrongfolder":
			ignoreWrongFolder = val
		case "gitmultiverse.external":
			isMarkedExternal = strings.EqualFold(val, "true")
		default:
			if strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".url") && val != "" {
				if result.RemoteURL == "" {
					result.RemoteURL = val
				}
				allRemoteURLs = append(allRemoteURLs, val)
			}
		}
	}

	cmd := HiddenCmdCtx(cctx, "git", "-C", repoPath, "config", "--show-scope", "--list", "-z")
	if outBytes, err := cmd.Output(); err == nil {
		tokens := strings.Split(string(outBytes), "\x00")
		for i := 0; i < len(tokens); {
			if tokens[i] == "" {
				i++
				continue
			}
			var scope, keyVal string
			if strings.Contains(tokens[i], "\t") && strings.IndexByte(tokens[i], '\t') < 24 {
				parts := strings.SplitN(tokens[i], "\t", 2)
				i++
				if len(parts) < 2 {
					continue
				}
				scope = strings.TrimSpace(parts[0])
				keyVal = parts[1]
			} else if i+1 < len(tokens) {
				scope = strings.TrimSpace(tokens[i])
				keyVal = tokens[i+1]
				i += 2
			} else {
				break
			}
			key, val := splitGitConfigKeyValue(keyVal)
			processConfigEntry(scope, strings.ToLower(key), strings.TrimSpace(val))
		}
	} else {
		result.RemoteURL = getPrimaryOrAnyRemoteURL(repoPath)
		if result.RemoteURL != "" {
			allRemoteURLs = append(allRemoteURLs, result.RemoteURL)
		}
		result.UserName = readGitConfigValue(repoPath, "user.name")
		result.UserEmail = readGitConfigValue(repoPath, "user.email")
		result.Namespace = readGitConfigValue(repoPath, "credential.namespace")
		acctHint = readGitConfigValue(repoPath, "gitmultiverse.account")
		if out, err := runGitInDir(repoPath, "config", "--get-all", "credential.helper"); err == nil {
			for _, h := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
				if t := strings.TrimSpace(h); t != "" || len(credHelpers) > 0 {
					credHelpers = append(credHelpers, t)
				}
			}
		}
		sshCmd = readGitConfigValue(repoPath, "core.sshCommand")
		commitGPGSign = readGitConfigValue(repoPath, "commit.gpgsign")
		if strings.EqualFold(commitGPGSign, "true") {
			gpgFormat = readGitConfigValue(repoPath, "gpg.format")
		}
		ignoreMismatch = readGitConfigValue(repoPath, "gitmultiverse.ignoreMismatch")
		allowAccount = readGitConfigValue(repoPath, "gitmultiverse.allowAccount")
		ignoreWrongFolder = readGitConfigValue(repoPath, "gitmultiverse.ignoreWrongFolder")
		isMarkedExternal = strings.EqualFold(readGitConfigValue(repoPath, "gitmultiverse.external"), "true")
	}

	effectiveRemote := result.RemoteURL
	if remotePushURL != "" {
		effectiveRemote = remotePushURL
	}
	credIsolated := isCredentialHelperChainIsolatedWithSystem(credHelpers, sysHasHelper)
	lowerRemote := strings.ToLower(strings.TrimSpace(effectiveRemote))
	isHTTPSRemote := strings.HasPrefix(lowerRemote, "https://") || strings.HasPrefix(lowerRemote, "http://")
	parsedRemote := pkgGit.ParseURL(effectiveRemote)
	isSSHRemote := parsedRemote.IsValid && parsedRemote.Protocol == "ssh"
	sshIsolated := isSSHRemote && (strings.Contains(parsedRemote.Host, "-") || strings.Contains(strings.ToLower(sshCmd), "identitiesonly") || strings.Contains(sshCmd, " -i "))

	// Cross-check pattern detection against remote URL when present (ignore weak default fallback for ownership)
	var patternExpected *models.Account
	if effectiveRemote != "" && len(accounts) > 0 {
		det := sharedDet
		if det == nil {
			var allPatterns []models.Pattern
			for _, a := range accounts {
				allPatterns = append(allPatterns, a.Patterns...)
			}
			det = detection.NewDetector(allPatterns, accounts)
		}
		if res := det.Detect(effectiveRemote); res != nil && res.Account != nil && res.Pattern != nil {
			patternExpected = res.Account
		}
		if patternExpected == nil {
			parsed := pkgGit.ParseURL(effectiveRemote)
			if parsed.Owner != "" {
				for i := range accounts {
					if strings.EqualFold(parsed.Owner, accounts[i].Username) || strings.EqualFold(parsed.Owner, accounts[i].Name) {
						patternExpected = &accounts[i]
						break
					}
				}
			}
		}
	}

	// Resolve matchedAccount safely even when multiple client org accounts share the same commit email!
	var matchedAccount *models.Account
	nsSlug := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(result.Namespace, "gitmultiverse:")))
	if acctHint != "" {
		for i := range accounts {
			if strings.EqualFold(accounts[i].Name, acctHint) {
				matchedAccount = &accounts[i]
				break
			}
		}
	}
	if matchedAccount == nil && nsSlug != "" {
		for i := range accounts {
			if strings.EqualFold(safeProfileFilenameSlug(accounts[i].Name), nsSlug) || strings.EqualFold(accounts[i].Name, nsSlug) {
				matchedAccount = &accounts[i]
				break
			}
		}
	}
	if matchedAccount == nil && result.UserEmail != "" {
		if patternExpected != nil && strings.EqualFold(patternExpected.Email, result.UserEmail) {
			matchedAccount = patternExpected
		} else {
			for i := range accounts {
				if strings.EqualFold(accounts[i].Email, result.UserEmail) {
					matchedAccount = &accounts[i]
					break
				}
			}
		}
	}
	if matchedAccount != nil {
		result.AccountName = matchedAccount.Name
	}
	isMismatchIgnored := strings.EqualFold(strings.TrimSpace(ignoreMismatch), "true") ||
		(allowAccount != "" && matchedAccount != nil && strings.EqualFold(allowAccount, matchedAccount.Name))
	identityScope := detectEffectiveIdentitySourceWithLocalFlag(cctx, repoPath, acctHint, nsSlug, isMismatchIgnored, result.UserEmail, localUserEmailSet)
	result.IdentitySource = identityScope

	classifyRepoOriginOwnership(
		&result,
		effectiveRemote,
		allRemoteURLs,
		parsedRemote,
		accounts,
		sharedDet,
		matchedAccount,
		&patternExpected,
		acctHint,
		nsSlug,
		identityScope,
		isMismatchIgnored,
		isMarkedExternal,
	)

	defaultAcctName := ""
	for _, a := range accounts {
		if a.IsDefault {
			defaultAcctName = a.Name
			break
		}
	}
	if defaultAcctName == "" && len(accounts) > 0 {
		defaultAcctName = accounts[0].Name
	}

	isPlaceholder := isPlaceholderName(result.UserName) || isPlaceholderEmail(result.UserEmail)
	wrongFolder := WrongFolderWarning{}
	if !strings.EqualFold(strings.TrimSpace(ignoreWrongFolder), "true") {
		wrongFolder = detectWrongFolderInit(repoPath)
	}

	switch {
	case wrongFolder.Detected:
		result.Status = "wrong-folder"
		result.HasIssue = true
		result.IssueTag = "Subfolder .git"
		result.IssueReason = "Git initialized inside asset subfolder '" + filepath.Base(repoPath) + "/' instead of project root"
		result.FixID = "move-repo-up"
		result.FixLabel = "Move .git Up"
		result.SecondaryFixID = "ignore-wrong-folder"
		result.SecondaryFixLabel = "Trust Folder"
	case isMarkedExternal && result.IsExternalOrigin:
		result.Status = "ok"
		result.HasIssue = false
	case result.UserEmail == "":
		result.Status = "no-identity"
		result.HasIssue = true
		result.IssueTag = "Missing Email"
		result.IssueReason = "Git email is empty — commits won't show who made them"
		if target := result.ExpectedAccount; target != "" {
			result.FixID = "bind-account-https"
			result.FixLabel = "Use " + target
		} else if defaultAcctName != "" {
			result.ExpectedAccount = defaultAcctName
			result.FixID = "bind-account-https"
			result.FixLabel = "Use " + defaultAcctName
		}
	case isPlaceholder:
		result.Status = "unknown-identity"
		result.HasIssue = true
		result.IssueTag = "Fake Email"
		result.IssueReason = "Fake placeholder 'Your Name' overrides your real Git account"
		result.FixID = "unset-local-identity"
		result.FixLabel = "Remove Placeholder"
	case len(accounts) > 0 && patternExpected != nil && matchedAccount != nil && patternExpected.ID != matchedAccount.ID && !isMismatchIgnored:
		result.Status = "remote-mismatch"
		result.HasIssue = true
		result.IssueTag = "Wrong Account"
		result.IssueReason = "Repo belongs to " + patternExpected.Name + ", but currently committing as " + matchedAccount.Name
		result.FixID = "bind-account-https"
		result.FixLabel = "Switch to " + patternExpected.Name
		result.SecondaryFixID = "allow-repo-mismatch"
		result.SecondaryFixLabel = "Keep " + matchedAccount.Name
	case len(accounts) > 0 && matchedAccount == nil && !isMismatchIgnored:
		result.Status = "unknown-identity"
		result.HasIssue = true
		result.IssueTag = "Unlinked Email"
		result.IssueReason = "Commit email '" + result.UserEmail + "' does not match any saved account"
		if target := result.ExpectedAccount; target != "" {
			result.FixID = "bind-account-https"
			result.FixLabel = "Use " + target
		} else if defaultAcctName != "" {
			result.ExpectedAccount = defaultAcctName
			result.FixID = "bind-account-https"
			result.FixLabel = "Use " + defaultAcctName
		}
		result.SecondaryFixID = "allow-repo-mismatch"
		result.SecondaryFixLabel = "Keep Email"
	case isHTTPSRemote && !credIsolated && countDistinctHostLogins(accounts, parsedRemote.Host) > 1:
		result.Status = "https-403-risk"
		result.HasIssue = true
		result.IssueTag = "Shared Login"
		result.IssueReason = "Shared Windows login across accounts may block pushes (enables separate logins PC-wide)"
		result.FixID = "enable-gitm-credential"
		result.FixLabel = "Turn On Separate Logins"
	case isSSHRemote && !sshIsolated && hasMultiKeySSHConflict(accounts) && matchedAccount != nil && matchedAccount.SSHKeyID != nil:
		result.Status = "ssh-403-risk"
		result.HasIssue = true
		result.IssueTag = "Shared SSH Key"
		result.IssueReason = "SSH remote uses a shared host key instead of this account's dedicated SSH key"
		result.ExpectedAccount = matchedAccount.Name
		result.FixID = "bind-account-https"
		result.FixLabel = "Use Repo SSH Key"
	case len(accounts) == 0:
		result.Status = "unlinked"
		result.HasIssue = false
	default:
		result.Status = "ok"
	}

	if parsedRemote.IsValid && parsedRemote.Protocol != "" {
		result.Protocol = parsedRemote.Protocol
	}
	if strings.EqualFold(commitGPGSign, "true") && strings.EqualFold(gpgFormat, "ssh") {
		result.SSHSigningEnabled = true
	}
	expectedAuthorEmail := result.UserEmail
	if matchedAccount != nil && strings.TrimSpace(matchedAccount.Email) != "" {
		expectedAuthorEmail = matchedAccount.Email
	}
	readRepoLiveTelemetry(cctx, repoPath, expectedAuthorEmail, &result)

	return result
}

func readExternalRepoAuthor(ctx context.Context, repoPath string) (string, string) {
	out, err := HiddenCmdCtx(ctx, "git", "-C", repoPath, "log", "-n", "10", "--no-merges", "--format=%an%x00%ae").Output()
	if err != nil {
		return "", ""
	}
	var fallbackName, fallbackEmail string
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x00", 2)
		name := strings.TrimSpace(parts[0])
		email := ""
		if len(parts) > 1 {
			email = strings.TrimSpace(parts[1])
		}
		if name == "" && email == "" {
			continue
		}
		if fallbackName == "" && fallbackEmail == "" {
			fallbackName = name
			fallbackEmail = email
		}
		lowerName := strings.ToLower(name)
		lowerEmail := strings.ToLower(email)
		if !strings.Contains(lowerName, "[bot]") && !strings.Contains(lowerEmail, "[bot]@") {
			return name, email
		}
	}
	return fallbackName, fallbackEmail
}

func readRepoLiveTelemetry(ctx context.Context, repoPath, expectedEmail string, result *RepoScanResult) {
	if result == nil || repoPath == "" {
		return
	}
	if locked, _, _, _ := CheckRepoIndexLock(repoPath); locked {
		result.HasIndexLock = true
	}
	if driftFiles, hasVault := CheckRepoEnvDrift(repoPath); hasVault || len(driftFiles) > 0 {
		result.HasEnvVault = hasVault
		result.EnvDriftFiles = driftFiles
		result.EnvDriftCount = len(driftFiles)
	}

	if branch := fastReadBranchFromGitHEAD(repoPath); branch != "" {
		result.Branch = branch
	} else if bOut, err := HiddenCmdCtx(ctx, "git", "-C", repoPath, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		b := strings.TrimSpace(string(bOut))
		if b != "" && b != "HEAD" {
			result.Branch = b
		}
	}

	if result.IsExternalOrigin {
		result.RepoAuthorName, result.RepoAuthorEmail = readExternalRepoAuthor(ctx, repoPath)
	}

	if stOut, err := HiddenCmdCtx(ctx, "git", "-C", repoPath, "--no-optional-locks", "status", "--porcelain", "--untracked-files=no").Output(); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(stOut), "\r\n", "\n"), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			result.DirtyCount++
			if len(line) > 3 && (line[0] == 'A' || line[0] == 'M' || line[0] == 'R') {
				rel := strings.TrimSpace(line[3:])
				if line[0] == 'R' && strings.Contains(rel, " -> ") {
					parts := strings.SplitN(rel, " -> ", 2)
					rel = strings.TrimSpace(parts[1])
				}
				rel = strings.Trim(rel, `"`)
				if isSensitiveRepoPath(repoPath, rel, true) {
					result.StagedSensitiveCount++
				}
				if stagedOrDiskSize(repoPath, rel) >= largeBlobWarningBytes {
					result.OversizedCount++
				}
			}
		}
	}

	if result.RemoteURL == "" {
		return
	}
	remRefs, rErr := HiddenCmdCtx(ctx, "git", "-C", repoPath, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes/").Output()
	if rErr != nil || strings.TrimSpace(string(remRefs)) == "" {
		return
	}
	logOut, lErr := HiddenCmdCtx(ctx, "git", "-C", repoPath, "log", "HEAD", "--not", "--remotes", "--no-merges", "-n", "30", "--format=%ae").Output()
	if lErr != nil {
		return
	}
	trimmedExpected := strings.TrimSpace(expectedEmail)
	for _, line := range strings.Split(strings.TrimSpace(string(logOut)), "\n") {
		authorEmail := strings.TrimSpace(line)
		if authorEmail == "" && result.UnpushedCount == 0 {
			continue
		}
		result.UnpushedCount++
		isFake := authorEmail == "" || isPlaceholderEmail(authorEmail)
		if isFake || (trimmedExpected != "" && !strings.EqualFold(authorEmail, trimmedExpected)) {
			result.UnpushedMismatchCount++
		}
	}
}

func fastReadBranchFromGitHEAD(repoPath string) string {
	dotGit := filepath.Join(repoPath, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return ""
	}
	gitDir := dotGit
	if !info.IsDir() {
		rawPtr, rErr := os.ReadFile(dotGit)
		if rErr != nil {
			return ""
		}
		line := strings.TrimSpace(string(rawPtr))
		if !strings.HasPrefix(strings.ToLower(line), "gitdir:") {
			return ""
		}
		target := strings.TrimSpace(line[len("gitdir:"):])
		if target == "" {
			return ""
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(repoPath, target)
		}
		gitDir = filepath.Clean(target)
	}
	headBytes, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(headBytes))
	if strings.HasPrefix(head, "ref: refs/heads/") {
		return strings.TrimPrefix(head, "ref: refs/heads/")
	}
	return ""
}

func hasSystemCredentialHelper() bool {
	sysOut, _ := HiddenCmd("git", "config", "--system", "--get-all", "credential.helper").Output()
	return strings.TrimSpace(string(sysOut)) != ""
}

// IsCredentialHelperChainIsolated reports whether Git's credential.helper chain
// places GitMultiverse's helper cleanly before any leaking system/manager fallback.
func IsCredentialHelperChainIsolated(helpers []string) bool {
	return isCredentialHelperChainIsolated(helpers)
}

// IsCredentialHelperChainIsolatedWithSystem checks credential helper isolation using a pre-checked system helper flag.
func IsCredentialHelperChainIsolatedWithSystem(helpers []string, sysHasHelper bool) bool {
	return isCredentialHelperChainIsolatedWithSystem(helpers, sysHasHelper)
}

func isCredentialHelperChainIsolated(helpers []string) bool {
	return isCredentialHelperChainIsolatedWithSystem(helpers, hasSystemCredentialHelper())
}

func isCredentialHelperChainIsolatedWithSystem(helpers []string, sysHasHelper bool) bool {
	hasGitm := false
	hasResetBeforeGitm := false
	for _, h := range helpers {
		trimmed := strings.TrimSpace(h)
		if trimmed == "" && !hasGitm {
			hasResetBeforeGitm = true
		}
		if strings.Contains(trimmed, "gitm credential") {
			hasGitm = true
			break
		}
	}
	if !hasGitm {
		return false
	}
	if sysHasHelper {
		return hasResetBeforeGitm
	}
	return true
}

func runGitInDir(dir string, args ...string) (string, error) {
	cmd := HiddenCmd("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func countDistinctHostLogins(accounts []models.Account, host string) int {
	provider := hostToProvider(host)
	distinct := make(map[string]bool)
	for _, a := range accounts {
		if provider != "" && !accountMatchesHostProvider(a.Provider, provider) && !customAccountMatchesHost(&a, host) {
			continue
		}
		login := strings.ToLower(strings.TrimSpace(a.Username))
		if login == "" {
			login = strings.ToLower(strings.TrimSpace(a.Name))
		}
		if login == "" {
			login = strings.ToLower(strings.TrimSpace(a.Email))
		}
		if login != "" {
			distinct[login] = true
		}
	}
	return len(distinct)
}

func hasMultiKeySSHConflict(accounts []models.Account) bool {
	seen := make(map[string]bool)
	for _, a := range accounts {
		if a.SSHKeyID != nil {
			seen[a.SSHKeyID.String()] = true
		}
	}
	return len(seen) > 1
}

func detectEffectiveIdentitySourceWithLocalFlag(ctx context.Context, repoPath, acctHint, nsSlug string, isMismatchIgnored bool, effectiveEmail string, localUserEmailSet bool) string {
	if acctHint != "" || nsSlug != "" || isMismatchIgnored || localUserEmailSet {
		return "local"
	}
	if fastID := FastReadRepoIdentity(repoPath); fastID != nil {
		if fastID.Scope == "includeIf" || fastID.Scope == "local" || fastID.Scope == "worktree" {
			return fastID.Scope
		}
		if fastID.Scope == "global" && fastID.UserEmail != "" {
			return "global"
		}
	}
	if out, err := HiddenCmdCtx(ctx, "git", "-C", repoPath, "config", "--local", "--get", "user.email").Output(); err == nil && strings.TrimSpace(string(out)) != "" {
		return "local"
	}
	if strings.TrimSpace(effectiveEmail) != "" {
		return "global"
	}
	return "none"
}

func classifyRepoOriginOwnership(
	result *RepoScanResult,
	effectiveRemote string,
	allRemoteURLs []string,
	parsedRemote *pkgGit.GitURL,
	accounts []models.Account,
	sharedDet *detection.Detector,
	matchedAccount *models.Account,
	patternExpected **models.Account,
	acctHint, nsSlug, identityScope string,
	isMismatchIgnored bool,
	isMarkedExternal bool,
) {
	if result == nil {
		return
	}
	if parsedRemote != nil && parsedRemote.Owner != "" {
		result.RemoteOwner = parsedRemote.Owner
	}
	explicitLocalBinding := acctHint != "" || nsSlug != "" || identityScope == "local" || identityScope == "includeIf" || identityScope == "worktree"

	if isMarkedExternal && !explicitLocalBinding {
		result.IsExternalOrigin = true
		result.OriginOwnership = "external"
		result.OwnerAccount = ""
		*patternExpected = nil
		if matchedAccount != nil {
			result.InheritedAccount = matchedAccount.Name
		}
		return
	}

	if isMismatchIgnored && matchedAccount != nil {
		result.OwnerAccount = matchedAccount.Name
		result.OriginOwnership = "bound"
		*patternExpected = nil
		return
	}

	if *patternExpected != nil {
		result.ExpectedAccount = (*patternExpected).Name
		result.OwnerAccount = (*patternExpected).Name
		if explicitLocalBinding {
			result.OriginOwnership = "bound"
		} else {
			result.OriginOwnership = "account-match"
		}
		return
	}

	if explicitLocalBinding && matchedAccount != nil {
		result.OwnerAccount = matchedAccount.Name
		result.OriginOwnership = "bound"
		return
	}

	if strings.TrimSpace(effectiveRemote) == "" {
		result.OriginOwnership = "local-only"
		if matchedAccount != nil {
			result.OwnerAccount = matchedAccount.Name
		}
		return
	}

	if len(allRemoteURLs) > 1 && len(accounts) > 0 {
		for _, rURL := range allRemoteURLs {
			if strings.EqualFold(strings.TrimSpace(rURL), strings.TrimSpace(effectiveRemote)) {
				continue
			}
			p := pkgGit.ParseURL(rURL)
			if sharedDet != nil {
				if res := sharedDet.Detect(rURL); res != nil && res.Account != nil && res.Pattern != nil {
					result.OwnerAccount = res.Account.Name
					result.ExpectedAccount = res.Account.Name
					result.OriginOwnership = "fork"
					return
				}
			}
			if p.Owner != "" {
				for i := range accounts {
					if strings.EqualFold(p.Owner, accounts[i].Username) || strings.EqualFold(p.Owner, accounts[i].Name) {
						result.OwnerAccount = accounts[i].Name
						result.ExpectedAccount = accounts[i].Name
						result.OriginOwnership = "fork"
						return
					}
				}
			}
		}
	}

	if parsedRemote != nil && parsedRemote.IsValid && parsedRemote.Owner != "" {
		result.IsExternalOrigin = true
		result.OriginOwnership = "external"
		result.OwnerAccount = ""
		if matchedAccount != nil {
			result.InheritedAccount = matchedAccount.Name
		}
		return
	}

	result.OriginOwnership = "unbound"
	if matchedAccount != nil {
		result.OwnerAccount = matchedAccount.Name
	}
}
