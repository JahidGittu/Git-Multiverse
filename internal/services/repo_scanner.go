package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"gorm.io/gorm"
)

// RepoScanResult holds the result of scanning a single repository
type RepoScanResult struct {
	Path        string `json:"path"`
	RemoteURL   string `json:"remoteUrl"`
	UserName    string `json:"userName"`
	UserEmail   string `json:"userEmail"`
	AccountName string `json:"accountName"`
	Status      string `json:"status"`
	HasIssue    bool   `json:"hasIssue"`
}

// ScanRepositories walks a directory tree, finds all git repos,
// checks their identity configuration, and cross-references with known accounts.
func ScanRepositories(db *gorm.DB, ctx context.Context, rootPath string) ([]RepoScanResult, error) {
	if rootPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		rootPath = home
	}

	var results []RepoScanResult
	maxDepth := 4

	userRepo := repository.NewUserRepository(db)
	user, _ := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")

	var accounts []models.Account
	if user != nil {
		accountRepo := repository.NewAccountRepository(db)
		accounts, _ = accountRepo.FindByUserID(ctx, user.ID)
	}

	_ = filepath.WalkDir(rootPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		// Skip hidden dirs and common non-repo dirs
		if d.IsDir() {
			name := d.Name()
			if name == "node_modules" || name == ".cache" || name == "AppData" ||
				name == "Library" || name == ".local" || name == "vendor" || name == "__pycache__" {
				return filepath.SkipDir
			}
			// Depth check
			rel, _ := filepath.Rel(rootPath, path)
			depth := len(strings.Split(rel, string(filepath.Separator)))
			if depth > maxDepth {
				return filepath.SkipDir
			}
		}

		// Only look for .git directories
		if d.IsDir() && d.Name() == ".git" {
			repoPath := filepath.Dir(path)
			result := scanSingleRepo(repoPath, accounts)
			results = append(results, result)
			return filepath.SkipDir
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

	// Get remote URL
	if out, err := runGitInDir(repoPath, "config", "--get", "remote.origin.url"); err == nil {
		result.RemoteURL = strings.TrimSpace(out)
	}

	// Get configured user.name
	if out, err := runGitInDir(repoPath, "config", "--local", "user.name"); err == nil {
		result.UserName = strings.TrimSpace(out)
	} else {
		// Fall back to global
		if out, err := exec.Command("git", "config", "--global", "user.name").Output(); err == nil {
			result.UserName = strings.TrimSpace(string(out))
		}
	}

	// Get configured user.email
	if out, err := runGitInDir(repoPath, "config", "--local", "user.email"); err == nil {
		result.UserEmail = strings.TrimSpace(out)
	} else {
		if out, err := exec.Command("git", "config", "--global", "user.email").Output(); err == nil {
			result.UserEmail = strings.TrimSpace(string(out))
		}
	}

	// Match against known accounts
	matched := false
	for _, acc := range accounts {
		if strings.EqualFold(acc.Email, result.UserEmail) {
			result.AccountName = acc.Name
			matched = true
			break
		}
	}

	// Determine status
	if result.UserEmail == "" {
		result.Status = "no-identity"
		result.HasIssue = true
	} else if !matched {
		result.Status = "unknown-identity"
		result.HasIssue = true
	} else {
		result.Status = "ok"
	}

	return result
}

func runGitInDir(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
