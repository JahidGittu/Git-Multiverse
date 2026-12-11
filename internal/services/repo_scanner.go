package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/pkg/detection"
	"gorm.io/gorm"
)

// RepoScanResult holds the result of scanning a single repository
type RepoScanResult struct {
	Path        string `json:"path"`
	RemoteURL   string `json:"remoteUrl"`
	UserName    string `json:"userName"`
	UserEmail   string `json:"userEmail"`
	AccountName string `json:"accountName"`
	Namespace   string `json:"namespace,omitempty"`
	Status      string `json:"status"`
	HasIssue    bool   `json:"hasIssue"`
	IssueReason string `json:"issueReason,omitempty"`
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

	results := []RepoScanResult{}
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
			repoPath := filepath.Dir(path)
			result := scanSingleRepo(repoPath, accounts)
			results = append(results, result)
			if d.IsDir() {
				return filepath.SkipDir
			}
		}

		return nil
	})

	return results, nil
}

func scanSingleRepo(repoPath string, accounts []models.Account) RepoScanResult {
	result := RepoScanResult{
		Path:   repoPath,
		Status: "ok",
	}

	if out, err := runGitInDir(repoPath, "config", "--get-regexp", "-z", `^(remote\.origin\.url|user\.name|user\.email|credential\.namespace)$`); err == nil {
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
			}
		}
	} else {
		if out, err := runGitInDir(repoPath, "config", "--get", "remote.origin.url"); err == nil {
			result.RemoteURL = strings.TrimSpace(out)
		}

		// Query effective configuration without --local/--global so includeIf rules are honored.
		if out, err := runGitInDir(repoPath, "config", "--get", "user.name"); err == nil {
			result.UserName = strings.TrimSpace(out)
		}
		if out, err := runGitInDir(repoPath, "config", "--get", "user.email"); err == nil {
			result.UserEmail = strings.TrimSpace(out)
		}
		if out, err := runGitInDir(repoPath, "config", "--get", "credential.namespace"); err == nil {
			result.Namespace = strings.TrimSpace(out)
		}
	}

	var matchedAccount *models.Account
	for i := range accounts {
		if strings.EqualFold(accounts[i].Email, result.UserEmail) && result.UserEmail != "" {
			matchedAccount = &accounts[i]
			result.AccountName = accounts[i].Name
			break
		}
	}

	// Cross-check pattern detection against remote URL when present
	var patternExpected *models.Account
	if result.RemoteURL != "" && len(accounts) > 0 {
		var allPatterns []models.Pattern
		for _, a := range accounts {
			allPatterns = append(allPatterns, a.Patterns...)
		}
		det := detection.NewDetector(allPatterns, accounts)
		if res := det.Detect(result.RemoteURL); res != nil {
			patternExpected = res.Account
		}
	}

	isPlaceholder := strings.Contains(strings.ToLower(result.UserName), "your name") ||
		strings.Contains(strings.ToLower(result.UserEmail), "your.email@") ||
		strings.Contains(strings.ToLower(result.UserEmail), "example.com")
	wrongFolder := detectWrongFolderInit(repoPath)

	switch {
	case result.UserEmail == "":
		result.Status = "no-identity"
		result.HasIssue = true
		result.IssueReason = "No Git email configured"
	case isPlaceholder:
		result.Status = "unknown-identity"
		result.HasIssue = true
		result.IssueReason = "Placeholder 'Your Name' overrides your Git profile"
	case wrongFolder.Detected:
		result.Status = "wrong-folder"
		result.HasIssue = true
		result.IssueReason = "Git initialized inside subfolder '" + filepath.Base(repoPath) + "/'"
	case len(accounts) > 0 && matchedAccount == nil:
		result.Status = "unknown-identity"
		result.HasIssue = true
		result.IssueReason = "Email '" + result.UserEmail + "' does not match any saved profile"
	case len(accounts) > 0 && patternExpected != nil && matchedAccount != nil && patternExpected.ID != matchedAccount.ID:
		result.Status = "remote-mismatch"
		result.HasIssue = true
		result.IssueReason = "Remote belongs to " + patternExpected.Name + ", currently using " + matchedAccount.Name
	case len(accounts) == 0:
		result.Status = "unlinked"
		result.HasIssue = false
	default:
		result.Status = "ok"
	}

	return result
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
