package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrNoAccountsConfigured is returned when no accounts exist for detection.
var ErrNoAccountsConfigured = errors.New("no accounts configured")

// GitInterceptor wraps git commands to automatically detect and configure accounts
type GitInterceptor struct {
	db  *gorm.DB
	cfg *config.Config
}

// NewGitInterceptor creates a new GitInterceptor instance
func NewGitInterceptor(db *gorm.DB, cfg *config.Config) *GitInterceptor {
	return &GitInterceptor{
		db:  db,
		cfg: cfg,
	}
}

// InterceptCommand intercepts git commands and handles clone operations specially
func (gi *GitInterceptor) InterceptCommand(args []string) error {
	if len(args) == 0 {
		return gi.passthroughCommand(nil)
	}

	switch args[0] {
	case "clone":
		return gi.handleCloneCommand(args[1:])
	case "init":
		return gi.handleInitCommand(args[1:])
	default:
		return gi.passthroughCommand(args)
	}
}

// handleInitCommand handles the git init command
func (gi *GitInterceptor) handleInitCommand(args []string) error {
	// Execute actual git init first
	err := gi.passthroughCommand(append([]string{"init"}, args...))
	if err != nil {
		return err
	}

	// Auto-configure if AutoPermissions is enabled
	if gi.cfg.Features.AutoPermissions {
		var defaultAccount models.Account
		result := gi.db.Where("is_default = ? AND is_active = ?", true, true).First(&defaultAccount)
		if result.Error == nil {
			repoPath, _ := os.Getwd()
			return gi.configureGitRepo(repoPath, &defaultAccount)
		}
	}

	return nil
}

// handleCloneCommand handles the git clone command with automatic account detection
func (gi *GitInterceptor) handleCloneCommand(args []string) error {
	// Parse arguments
	var url string
	var targetPath string
	var otherArgs []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") {
			otherArgs = append(otherArgs, arg)
			// Handle flags with values
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				otherArgs = append(otherArgs, args[i+1])
				i++
			}
		} else if url == "" {
			url = arg
		} else if targetPath == "" {
			targetPath = arg
		} else {
			otherArgs = append(otherArgs, arg)
		}
	}

	if url == "" {
		return fmt.Errorf("url is required for git clone")
	}

	// Detect which account should be used
	account, pattern, confidence, err := gi.detectAccountInternal(url)
	if err != nil {
		return err
	}

	// Execute actual git clone
	err = gi.executeGitClone(url, targetPath, otherArgs)
	if err != nil {
		return err
	}

	// Determine repository path
	repoPath, err := gi.getRepoPath(url, targetPath)
	if err != nil {
		return err
	}

	// Configure local git config
	err = gi.configureGitRepo(repoPath, account)
	if err != nil {
		return err
	}

	// Log the clone operation
	err = gi.logCloneOperation(account, url, pattern, confidence, repoPath)
	if err != nil {
		return err
	}

	return nil
}

// DetectAccount detects which account should be used for a given URL (exported version)
func (gi *GitInterceptor) DetectAccount(url string) (*models.Account, *models.Pattern, float64, error) {
	return gi.detectAccountInternal(url)
}

// detectAccountInternal is the internal implementation
func (gi *GitInterceptor) detectAccountInternal(url string) (*models.Account, *models.Pattern, float64, error) {
	// Parse URL to extract components for detection
	components, err := parseGitURL(url)
	if err != nil {
		return nil, nil, 0, err
	}

	// Get all active accounts
	var accounts []models.Account
	result := gi.db.Preload("Patterns").Where("is_active = ?", true).Find(&accounts)
	if result.Error != nil {
		return nil, nil, 0, result.Error
	}

	if len(accounts) == 0 {
		return nil, nil, 0, ErrNoAccountsConfigured
	}

	// Find best matching account
	var bestAccount *models.Account
	var bestPattern *models.Pattern
	var bestConfidence float64 = 0

	for _, account := range accounts {
		for _, pattern := range account.Patterns {
			if !pattern.IsEnabled {
				continue
			}

			confidence := gi.matchPattern(pattern, components)
			if confidence > bestConfidence {
				bestConfidence = confidence
				bestAccount = &account
				bestPattern = &pattern
			}
		}
	}

	// If no pattern matches, use default account
	if bestAccount == nil {
		var defaultAccount models.Account
		result := gi.db.Where("is_default = ? AND is_active = ?", true, true).First(&defaultAccount)
		if result.Error == nil {
			bestAccount = &defaultAccount
			bestConfidence = 0.5
		} else {
			// Fallback to first account
			bestAccount = &accounts[0]
			bestConfidence = 0.3
		}
	}

	return bestAccount, bestPattern, bestConfidence, nil
}

// parseGitURL parses a git URL and extracts meaningful components
func parseGitURL(url string) (map[string]string, error) {
	components := make(map[string]string)

	// Clean URL: remove protocols and user if present for basic domain/path analysis
	cleanURL := url
	if strings.Contains(cleanURL, "://") {
		parts := strings.SplitN(cleanURL, "://", 2)
		if len(parts) > 1 {
			cleanURL = parts[1]
		}
	}
	if strings.Contains(cleanURL, "@") {
		parts := strings.SplitN(cleanURL, "@", 2)
		if len(parts) > 1 {
			cleanURL = parts[1]
		}
	}

	// Extract domain (handling port numbers)
	domainRegex := regexp.MustCompile(`^([\w.-]+)(?::\d+)?(?:/|:|$)`)
	if domainMatch := domainRegex.FindStringSubmatch(cleanURL); domainMatch != nil {
		components["domain"] = strings.ToLower(domainMatch[1])
	}

	// Extract organization and repository
	// Handle scp-like syntax: domain:org/repo.git
	// Handle URL-like syntax: domain/org/repo.git
	pathPart := cleanURL
	if domain, exists := components["domain"]; exists {
		pathPart = strings.TrimPrefix(pathPart, domain)
		pathPart = strings.TrimPrefix(pathPart, ":")
		pathPart = strings.TrimPrefix(pathPart, "/")
	}

	pathParts := strings.Split(pathPart, "/")
	if len(pathParts) >= 2 {
		components["org"] = strings.ToLower(pathParts[0])
		repoName := pathParts[len(pathParts)-1]
		components["repo"] = strings.ToLower(strings.TrimSuffix(repoName, ".git"))
	} else if len(pathParts) == 1 && pathParts[0] != "" {
		components["repo"] = strings.ToLower(strings.TrimSuffix(pathParts[0], ".git"))
	}

	// Determine provider
	if domain, exists := components["domain"]; exists {
		switch {
		case strings.Contains(domain, "github"):
			components["provider"] = models.ProviderGitHub
		case strings.Contains(domain, "gitlab"):
			components["provider"] = models.ProviderGitLab
		case strings.Contains(domain, "bitbucket"):
			components["provider"] = models.ProviderBitbucket
		default:
			components["provider"] = models.ProviderCustom
		}
	}

	return components, nil
}

// matchPattern determines how well a pattern matches the URL components
func (gi *GitInterceptor) matchPattern(pattern models.Pattern, components map[string]string) float64 {
	switch pattern.PatternType {
	case models.PatternTypeDomain:
		if domain, exists := components["domain"]; exists && strings.Contains(domain, pattern.Pattern) {
			return 0.9 * (float64(pattern.Priority) / 10.0)
		}
	case models.PatternTypeOrg:
		if org, exists := components["org"]; exists && strings.Contains(org, pattern.Pattern) {
			return 0.8 * (float64(pattern.Priority) / 10.0)
		}
	case models.PatternTypePath:
		if repo, exists := components["repo"]; exists && strings.Contains(repo, pattern.Pattern) {
			return 0.7 * (float64(pattern.Priority) / 10.0)
		}
	case models.PatternTypeEmail:
		// Email pattern is used for explicit matches
		return 0.6 * (float64(pattern.Priority) / 10.0)
	case models.PatternTypeRegex:
		if matched, err := regexp.MatchString(pattern.Pattern, components["domain"]+"/"+components["org"]+"/"+components["repo"]); err == nil && matched {
			return 0.95 * (float64(pattern.Priority) / 10.0)
		}
	}

	return 0.0
}

// executeGitClone runs the actual git clone command
func (gi *GitInterceptor) executeGitClone(url, targetPath string, otherArgs []string) error {
	// Build git clone command
	cmdArgs := []string{"clone"}
	cmdArgs = append(cmdArgs, otherArgs...)
	cmdArgs = append(cmdArgs, url)
	if targetPath != "" {
		cmdArgs = append(cmdArgs, targetPath)
	}

	cmd := exec.Command("git", cmdArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	return cmd.Run()
}

// getRepoPath determines the repository path from URL and target path
func (gi *GitInterceptor) getRepoPath(url, targetPath string) (string, error) {
	if targetPath != "" {
		return filepath.Abs(targetPath)
	}

	// Extract repo name from URL
	repoName := strings.TrimSuffix(filepath.Base(url), ".git")

	return filepath.Abs(repoName)
}

// configureGitRepo configures local git config for the repository
func (gi *GitInterceptor) configureGitRepo(repoPath string, account *models.Account) error {
	// Configure user email and name
	commands := [][]string{
		{"config", "--local", "user.email", account.Email},
		{"config", "--local", "user.name", account.Name},
	}

	// Configure signing key if available
	if account.SSHKeyID != nil {
		var sshKey models.SSHKey
		result := gi.db.First(&sshKey, "id = ?", account.SSHKeyID)
		if result.Error == nil && sshKey.PublicKey != "" {
			commands = append(commands, []string{"config", "--local", "user.signingkey", sshKey.PublicKey})
		}
	}

	for _, cmdArgs := range commands {
		cmd := exec.Command("git", cmdArgs...)
		cmd.Dir = repoPath
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		err := cmd.Run()
		if err != nil {
			return fmt.Errorf("failed to configure git repo: %s - %v", stderr.String(), err)
		}
	}

	return nil
}

// logCloneOperation logs the clone operation to the history
func (gi *GitInterceptor) logCloneOperation(account *models.Account, url string, pattern *models.Pattern, confidence float64, repoPath string) error {
	// Parse URL components to extract provider and repo name
	components, err := parseGitURL(url)
	if err != nil {
		return err
	}

	// Helper to create string pointers
	strPtr := func(s string) *string { return &s }
	floatPtr := func(f float64) *float64 { return &f }

	// Get actual user ID
	userRepo := repository.NewUserRepository(gi.db)
	user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")

	// Create clone history entry
	cloneHistory := models.CloneHistory{
		UserID:            user.ID,
		AccountID:         &account.ID,
		URL:               url,
		RepositoryName:    strPtr(components["repo"]),
		Provider:          strPtr(components["provider"]),
		DetectedPatternID: getPatternID(pattern),
		ConfidenceScore:   floatPtr(confidence),
	}

	result := gi.db.Create(&cloneHistory)
	if result.Error != nil {
		return fmt.Errorf("failed to log clone operation: %w", result.Error)
	}

	// Update last used timestamp for account
	now := time.Now()
	result = gi.db.Model(&models.Account{}).Where("id = ?", account.ID).Update("last_used", &now)
	if result.Error != nil {
		return fmt.Errorf("failed to update account last used: %w", result.Error)
	}

	return nil
}

// getPatternID safely gets the pattern ID or returns nil
func getPatternID(pattern *models.Pattern) *uuid.UUID {
	if pattern != nil {
		return &pattern.ID
	}
	return nil
}

// passthroughCommand passes the command to the real git
func (gi *GitInterceptor) passthroughCommand(args []string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	return cmd.Run()
}

// CloneWithAccount clones a repository using a specific account instead of auto-detecting
func (gi *GitInterceptor) CloneWithAccount(url, targetPath string, otherArgs []string, account *models.Account) error {
	// Execute actual git clone
	err := gi.executeGitClone(url, targetPath, otherArgs)
	if err != nil {
		return err
	}

	// Determine repository path
	repoPath, err := gi.getRepoPath(url, targetPath)
	if err != nil {
		return err
	}

	// Configure local git config with the specified account
	err = gi.configureGitRepo(repoPath, account)
	if err != nil {
		return err
	}

	// Log the clone operation
	err = gi.logCloneOperation(account, url, nil, 1.0, repoPath)
	if err != nil {
		return err
	}

	return nil
}
