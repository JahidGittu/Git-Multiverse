package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/pkg/detection"
	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
	"gorm.io/gorm"
)

// RepoScanResult holds the result of scanning a single repository
type RepoScanResult struct {
	Path              string `json:"path"`
	RemoteURL         string `json:"remoteUrl"`
	UserName          string `json:"userName"`
	UserEmail         string `json:"userEmail"`
	AccountName       string `json:"accountName"`
	ExpectedAccount   string `json:"expectedAccount,omitempty"`
	OwnerAccount      string `json:"ownerAccount,omitempty"`
	Namespace         string `json:"namespace,omitempty"`
	Status            string `json:"status"`
	HasIssue          bool   `json:"hasIssue"`
	IssueTag          string `json:"issueTag,omitempty"`
	IssueReason       string `json:"issueReason,omitempty"`
	FixID             string `json:"fixId,omitempty"`
	FixLabel          string `json:"fixLabel,omitempty"`
	SecondaryFixID    string `json:"secondaryFixId,omitempty"`
	SecondaryFixLabel string `json:"secondaryFixLabel,omitempty"`
}

// ScanRepositories walks a directory tree, finds all git repos (including worktree/submodule .git files),
// checks their effective identity configuration (respecting includeIf rules), and cross-references accounts.
func ScanRepositories(db *gorm.DB, ctx context.Context, rootPath string) ([]RepoScanResult, error) {
	if rootPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		rootPath = home
	}

	var repoPaths []string
	maxDepth := 4

	var accounts []models.Account
	if db != nil {
		userRepo := repository.NewUserRepository(db)
		user, _ := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
		if user != nil {
			accountRepo := repository.NewAccountRepository(db)
			accounts, _ = accountRepo.FindByUserID(ctx, user.ID)
		}
	}

	_ = filepath.WalkDir(rootPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if d.IsDir() {
			name := d.Name()
			lowerName := strings.ToLower(name)
			if name == "node_modules" || name == ".cache" || name == "AppData" ||
				name == "Library" || name == ".local" || name == "vendor" || name == "__pycache__" ||
				name == "$Recycle.Bin" || name == "System Volume Information" ||
				name == ".tmp" || name == ".codex" || name == ".gemini" || name == ".npm" ||
				name == ".cargo" || name == ".rustup" || name == ".gradle" ||
				name == ".pub-cache" || name == ".pyenv" || name == ".conda" ||
				name == ".venv" || name == "venv" || name == ".dart_tool" ||
				lowerName == "flutter" || (lowerName != ".git" && strings.HasSuffix(lowerName, ".git")) {
				return filepath.SkipDir
			}
			// Skip Python / SDK version directories like "3.13.9" containing internal cache repos
			if len(name) >= 3 && name[0] >= '0' && name[0] <= '9' && strings.Contains(name, ".") {
				return filepath.SkipDir
			}
			if name != ".git" {
				rel, err := filepath.Rel(rootPath, path)
				if err == nil && rel != "." {
					depth := len(strings.Split(rel, string(filepath.Separator)))
					if depth > maxDepth {
						return filepath.SkipDir
					}
				}
			}
		}

		if d.Name() == ".git" {
			repoPaths = append(repoPaths, filepath.Dir(path))
			if d.IsDir() {
				return filepath.SkipDir
			}
		}

		return nil
	})

	if len(repoPaths) == 0 {
		return []RepoScanResult{}, nil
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
				results[idx] = scanSingleRepoWithSystem(repoPaths[idx], accounts, sysHasHelper)
			}
		}()
	}
	for i := range repoPaths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	return results, nil
}

func scanSingleRepo(repoPath string, accounts []models.Account) RepoScanResult {
	return scanSingleRepoWithSystem(repoPath, accounts, hasSystemCredentialHelper())
}

func scanSingleRepoWithSystem(repoPath string, accounts []models.Account, sysHasHelper bool) RepoScanResult {
	result := RepoScanResult{
		Path:   repoPath,
		Status: "ok",
	}

	var credHelpers []string
	var sshCmd string
	var ignoreMismatch, allowAccount, ignoreWrongFolder string

	if out, err := runGitInDir(repoPath, "config", "--get-regexp", "-z", `^(remote\.[^.]+\.url|user\.name|user\.email|credential\.namespace|credential\.helper|core\.sshcommand|gitmultiverse\.ignoremismatch|gitmultiverse\.allowaccount|gitmultiverse\.ignorewrongfolder)$`); err == nil {
		for _, rec := range strings.Split(out, "\x00") {
			if rec == "" {
				continue
			}
			parts := strings.SplitN(rec, "\n", 2)
			key := strings.ToLower(strings.TrimSpace(parts[0]))
			val := ""
			if len(parts) > 1 {
				val = strings.TrimSpace(parts[1])
			}
			switch key {
			case "remote.origin.url":
				result.RemoteURL = val
			case "user.name":
				result.UserName = val
			case "user.email":
				result.UserEmail = val
			case "credential.namespace":
				result.Namespace = val
			case "credential.helper":
				credHelpers = append(credHelpers, val)
			case "core.sshcommand":
				sshCmd = val
			case "gitmultiverse.ignoremismatch":
				ignoreMismatch = val
			case "gitmultiverse.allowaccount":
				allowAccount = val
			case "gitmultiverse.ignorewrongfolder":
				ignoreWrongFolder = val
			default:
				if result.RemoteURL == "" && strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".url") && val != "" {
					result.RemoteURL = val
				}
			}
		}
	} else {
		result.RemoteURL = getPrimaryOrAnyRemoteURL(repoPath)
		if out, err := runGitInDir(repoPath, "config", "--get", "user.name"); err == nil {
			result.UserName = strings.TrimSpace(out)
		}
		if out, err := runGitInDir(repoPath, "config", "--get", "user.email"); err == nil {
			result.UserEmail = strings.TrimSpace(out)
		}
		if out, err := runGitInDir(repoPath, "config", "--get", "credential.namespace"); err == nil {
			result.Namespace = strings.TrimSpace(out)
		}
		if out, err := runGitInDir(repoPath, "config", "--get-all", "credential.helper"); err == nil {
			rawLines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
			if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
				rawLines = rawLines[:len(rawLines)-1]
			}
			for _, h := range rawLines {
				credHelpers = append(credHelpers, strings.TrimSpace(h))
			}
		}
		sshCmd = readGitConfigValue(repoPath, "core.sshCommand")
		ignoreMismatch = readGitConfigValue(repoPath, "gitmultiverse.ignoreMismatch")
		allowAccount = readGitConfigValue(repoPath, "gitmultiverse.allowAccount")
		ignoreWrongFolder = readGitConfigValue(repoPath, "gitmultiverse.ignoreWrongFolder")
	}

	credIsolated := isCredentialHelperChainIsolatedWithSystem(credHelpers, sysHasHelper)
	lowerRemote := strings.ToLower(strings.TrimSpace(result.RemoteURL))
	isHTTPSRemote := strings.HasPrefix(lowerRemote, "https://") || strings.HasPrefix(lowerRemote, "http://")
	parsedRemote := pkgGit.ParseURL(result.RemoteURL)
	isSSHRemote := parsedRemote.IsValid && parsedRemote.Protocol == "ssh"
	sshIsolated := isSSHRemote && (strings.Contains(parsedRemote.Host, "-") || strings.Contains(strings.ToLower(sshCmd), "identitiesonly") || strings.Contains(sshCmd, " -i "))

	var matchedAccount *models.Account
	for i := range accounts {
		if strings.EqualFold(accounts[i].Email, result.UserEmail) && result.UserEmail != "" {
			matchedAccount = &accounts[i]
			result.AccountName = accounts[i].Name
			break
		}
	}

	// Cross-check pattern detection against remote URL when present (ignore weak default fallback for ownership)
	var patternExpected *models.Account
	if result.RemoteURL != "" && len(accounts) > 0 {
		var allPatterns []models.Pattern
		for _, a := range accounts {
			allPatterns = append(allPatterns, a.Patterns...)
		}
		det := detection.NewDetector(allPatterns, accounts)
		if res := det.Detect(result.RemoteURL); res != nil && res.Account != nil {
			isDefaultFallback := len(res.MatchedCriteria) == 1 && res.MatchedCriteria[0] == "default_account"
			if !isDefaultFallback {
				patternExpected = res.Account
			}
		}
		if patternExpected == nil {
			parsed := pkgGit.ParseURL(result.RemoteURL)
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
	if isCollabTrusted := strings.EqualFold(strings.TrimSpace(ignoreMismatch), "true") ||
		(allowAccount != "" && matchedAccount != nil && strings.EqualFold(allowAccount, matchedAccount.Name)); isCollabTrusted && matchedAccount != nil {
		result.OwnerAccount = matchedAccount.Name
		patternExpected = nil
	} else if patternExpected != nil {
		result.ExpectedAccount = patternExpected.Name
		result.OwnerAccount = patternExpected.Name
	} else if result.AccountName != "" {
		result.OwnerAccount = result.AccountName
	}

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

	isPlaceholder := strings.Contains(strings.ToLower(result.UserName), "your name") ||
		strings.Contains(strings.ToLower(result.UserEmail), "your.email@") ||
		strings.Contains(strings.ToLower(result.UserEmail), "example.com")
	wrongFolder := WrongFolderWarning{}
	if !strings.EqualFold(strings.TrimSpace(ignoreWrongFolder), "true") {
		wrongFolder = detectWrongFolderInit(repoPath)
	}
	isMismatchIgnored := strings.EqualFold(strings.TrimSpace(ignoreMismatch), "true") ||
		(allowAccount != "" && matchedAccount != nil && strings.EqualFold(allowAccount, matchedAccount.Name))

	switch {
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
	case wrongFolder.Detected:
		result.Status = "wrong-folder"
		result.HasIssue = true
		result.IssueTag = "Subfolder .git"
		result.IssueReason = "Git initialized inside asset subfolder '" + filepath.Base(repoPath) + "/' instead of project root"
		result.FixID = "move-repo-up"
		result.FixLabel = "Move .git Up"
		result.SecondaryFixID = "ignore-wrong-folder"
		result.SecondaryFixLabel = "Trust Folder"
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
	case isHTTPSRemote && !credIsolated && len(accounts) > 1:
		result.Status = "https-403-risk"
		result.HasIssue = true
		result.IssueTag = "Shared Login"
		result.IssueReason = "Shared Windows login across accounts may block pushes (enables separate logins PC-wide)"
		result.FixID = "enable-gitm-credential"
		result.FixLabel = "Turn On Separate Logins"
	case isSSHRemote && !sshIsolated && len(accounts) > 1 && matchedAccount != nil && matchedAccount.SSHKeyID != nil:
		result.Status = "ssh-403-risk"
		result.HasIssue = true
		result.IssueTag = "Shared SSH Key"
		result.IssueReason = "SSH remote has no repo-specific key or IdentitiesOnly config yet"
		result.ExpectedAccount = matchedAccount.Name
		result.FixID = "bind-account-https"
		result.FixLabel = "Use Repo SSH Key"
	case len(accounts) == 0:
		result.Status = "unlinked"
		result.HasIssue = false
	default:
		result.Status = "ok"
	}

	return result
}

func hasSystemCredentialHelper() bool {
	sysOut, _ := HiddenCmd("git", "config", "--system", "--get-all", "credential.helper").Output()
	return strings.TrimSpace(string(sysOut)) != ""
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
