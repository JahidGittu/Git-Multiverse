package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"

	"github.com/spf13/cobra"
)

// detectCmd represents the detect command
var detectCmd = &cobra.Command{
	Use:   "detect [url]",
	Short: "Detect which account would be used for a URL",
	Long: `Detect which Git account would be automatically selected for a given repository URL.

Run without URL to use current repo's remote.origin.url (if in a Git repo).
Examples:
  gitm detect https://github.com/myorg/myrepo.git
  gitm detect  # uses current repo's remote`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		url := ""
		if len(args) > 0 {
			url = args[0]
		}
		if url == "" {
			// Try to get URL from current repo
			if u := getGitRemoteURL("."); u != "" {
				url = u
			} else {
				var err error
				url, err = InputString("Repository URL (e.g. https://github.com/org/repo.git):", "", true)
				if err != nil {
					if IsInterrupt(err) {
						fmt.Println("\n  Cancelled.")
						return nil
					}
					return err
				}
			}
		}
		verbose, _ := cmd.Flags().GetBool("verbose")
		format, _ := cmd.Flags().GetString("format")

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		cfg := config.NewConfig()
		interceptor := services.NewGitInterceptor(db, cfg)

		// Detect account using the exported method
		account, pattern, confidence, err := interceptor.DetectAccount(url)
		if err != nil {
			// Check if it's just no accounts configured
			if errors.Is(err, services.ErrNoAccountsConfigured) {
				if format == "email" {
					return nil // Hook: output nothing when no accounts
				}
				fmt.Println("⚠️  No accounts configured yet.")
				fmt.Println("\nUse 'gitm account add' to add your first account.")
				return nil
			}
			return fmt.Errorf("detection failed: %w", err)
		}

		// Machine-friendly output for hooks
		switch format {
		case "email":
			fmt.Print(account.Email)
			return nil
		case "name":
			fmt.Print(account.Name)
			return nil
		case "json":
			b, _ := json.Marshal(struct {
				Account string `json:"account"`
				Email   string `json:"email"`
				Name    string `json:"name"`
			}{
				Account: account.Name,
				Email:   account.Email,
				Name:    account.AuthorName(),
			})
			fmt.Println(string(b))
			return nil
		}

		// Display results (default format)
		fmt.Println("\n🔍 Detection Results:")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Printf("URL:       %s\n", url)
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Printf("Account:   %s\n", account.Name)
		fmt.Printf("Email:     %s\n", account.Email)
		fmt.Printf("Username:  %s\n", account.Username)
		fmt.Printf("Provider:  %s\n", account.Provider)
		fmt.Printf("Type:      %s\n", account.AccountType)
		fmt.Printf("Default:   %v\n", account.IsDefault)
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

		// Confidence indicator
		confidenceStr := fmt.Sprintf("%.1f%%", confidence*100)
		if confidence >= 0.9 {
			fmt.Printf("Confidence: 🟢 %s (High)\n", confidenceStr)
		} else if confidence >= 0.6 {
			fmt.Printf("Confidence: 🟡 %s (Medium)\n", confidenceStr)
		} else {
			fmt.Printf("Confidence: 🔴 %s (Low - using fallback)\n", confidenceStr)
		}

		if verbose && pattern != nil {
			fmt.Println("\n📋 Matched Pattern:")
			fmt.Printf("  Type:     %s\n", pattern.PatternType)
			fmt.Printf("  Pattern:  %s\n", pattern.Pattern)
			fmt.Printf("  Priority: %d/10\n", pattern.Priority)
		}

		fmt.Println("\n✅ This account will be automatically configured when you clone this repository.")
		return nil
	},
}

// cloneCmd represents the enhanced clone command with interactive account selection
var cloneCmd = &cobra.Command{
	Use:   "clone [url] [path]",
	Short: "Clone a repository with automatic account configuration",
	Long: `Clone a Git repository and automatically configure the correct Git account.

This command wraps 'git clone' and automatically sets the correct user.email,
user.name, and SSH key based on the repository URL.

You will be shown all your configured accounts and can select which one to use,
or accept the auto-detected account.

Example:
  gitm clone https://github.com/myorg/myrepo.git
  gitm clone git@github.com:company/project.git ./my-project
  gitm clone --verbose https://github.com/user/repo.git`,
		RunE: func(cmd *cobra.Command, args []string) error {
		url := ""
		if len(args) >= 1 {
			url = args[0]
		}
		if url == "" {
			var err error
			url, err = InputString("Repository URL (e.g. https://github.com/org/repo.git):", "", true)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			args = []string{url}
		}

		verbose, _ := cmd.Flags().GetBool("verbose")
		skipSelect, _ := cmd.Flags().GetBool("skip-select")
		autoRule, _ := cmd.Flags().GetBool("auto-rule")

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		cfg := config.NewConfig()
		interceptor := services.NewGitInterceptor(db, cfg)

		// Get all accounts
		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		var user models.User
		result := db.Where("is_guest = ?", true).First(&user)
		if result.Error != nil {
			fmt.Println("⚠️  No user configured yet.")
			fmt.Println("\nUse 'gitm account add' to add your first account.")
			return nil
		}

		accounts, err := accountRepo.FindByUserID(ctx, user.ID)
		if err != nil {
			return fmt.Errorf("failed to fetch accounts: %w", err)
		}

		if len(accounts) == 0 {
			fmt.Println("⚠️  No accounts configured yet.")
			fmt.Println("\nUse 'gitm account add' to add your first account.")
			return nil
		}

		// Detect recommended account
		detectedAccount, _, confidence, err := interceptor.DetectAccount(url)

		var selectedAccount *models.Account
		showAccountInfo := true

		// CASE 1: Only one account configured - use it directly
		if len(accounts) == 1 {
			selectedAccount = &accounts[0]
			fmt.Printf("\n✅ Using your only configured account: %s (%s)\n",
				selectedAccount.Name, selectedAccount.Email)
			showAccountInfo = false
		} else if skipSelect {
			// Skip selection flag used
			if err != nil || detectedAccount == nil {
				selectedAccount = &accounts[0]
				fmt.Printf("\n⚠️  No auto-detection match. Using first account: %s\n", selectedAccount.Name)
			} else {
				selectedAccount = detectedAccount
				fmt.Printf("\n✅ Using auto-detected account: %s\n", selectedAccount.Name)
			}
		} else {
			// Extract username from URL for exact matching
			urlUsername := extractUsernameFromURL(url)

			// CASE 2: Check for exact username match (100% match)
			exactMatchAccount := findExactUsernameMatch(accounts, urlUsername)
			if exactMatchAccount != nil {
				selectedAccount = exactMatchAccount
				fmt.Printf("\n✅ Exact username match found! Using account: %s (%s)\n",
					selectedAccount.Name, selectedAccount.Email)
				showAccountInfo = false
			} else if detectedAccount != nil && err == nil {
				// CASE 3: High confidence (>= 90%) - use auto-detected account directly
				if confidence >= 0.90 {
					selectedAccount = detectedAccount
					fmt.Printf("\n✅ High confidence match (%.0f%%). Using account: %s (%s)\n",
						confidence*100, selectedAccount.Name, selectedAccount.Email)
					showAccountInfo = false
				} else if confidence >= 0.70 {
					// CASE 4: Medium confidence (70-90%) - show selection menu
					selectedAccount = showAccountSelectionMenuInteractive(accounts, detectedAccount, confidence)
				} else {
					// CASE 5: Low confidence (< 70%) - show selection menu
					fmt.Printf("\n⚠️  Low confidence match (%.0f%%). Please select an account:\n", confidence*100)
					selectedAccount = showAccountSelectionMenuInteractive(accounts, detectedAccount, confidence)
				}
			} else {
				// No detection possible - show all accounts
				fmt.Println("\n⚠️  Could not auto-detect account. Please select one:")
				selectedAccount = showAccountSelectionMenuInteractive(accounts, nil, 0)
			}
		}

		// Show account information if not already shown
		if showAccountInfo {
			fmt.Printf("\n📋 Account Information:\n")
			fmt.Printf("   Name:     %s\n", selectedAccount.Name)
			fmt.Printf("   Email:    %s\n", selectedAccount.Email)
			fmt.Printf("   Username: %s\n", selectedAccount.Username)
			fmt.Printf("   Provider: %s\n", selectedAccount.Provider)
		}

		if verbose {
			fmt.Printf("\n🔧 Clone Configuration:\n")
			fmt.Printf("   URL:      %s\n", url)
			fmt.Printf("   Account:  %s\n", selectedAccount.Name)
			fmt.Printf("   Email:    %s\n", selectedAccount.Email)
			fmt.Printf("   Username: %s\n", selectedAccount.Username)
			fmt.Println()
		}

		// Execute clone through interceptor with selected account
		// args already contains [url, path] without the command name
		if err := executeCloneWithAccount(interceptor, args, selectedAccount); err != nil {
			return fmt.Errorf("clone failed: %w", err)
		}

		// Add directory rule if --auto-rule
		if autoRule {
			clonedPath := resolveClonePath(args)
			if clonedPath != "" {
				if err := services.AddDirectoryRule(clonedPath, selectedAccount.Name, selectedAccount.Email, selectedAccount.Username); err != nil {
					fmt.Printf("\n⚠️  Clone OK, but auto-rule failed: %v\n", err)
				} else {
					fmt.Printf("\n✅ Directory rule added: %s → %s\n", clonedPath, selectedAccount.Name)
				}
			}
		}

		fmt.Printf("\n✅ Repository cloned successfully with account '%s' configured!\n", selectedAccount.Name)
		return nil
	},
}

// executeCloneWithAccount executes git clone and configures the selected account
func executeCloneWithAccount(interceptor *services.GitInterceptor, args []string, account *models.Account) error {
	// Parse arguments to extract URL, target path, and other args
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

	// Use CloneWithAccount to clone with the specifically selected account
	return interceptor.CloneWithAccount(url, targetPath, otherArgs, account)
}

// getGitRemoteURL returns remote.origin.url for the given path (must be a git repo root or subdir).
func getGitRemoteURL(repoPath string) string {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return ""
	}
	out, err := exec.Command("git", "-C", abs, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// resolveClonePath computes the absolute path of the cloned repo from clone args [url, targetPath?].
func resolveClonePath(args []string) string {
	var url, targetPath string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
			}
			continue
		}
		if url == "" {
			url = arg
		} else if targetPath == "" {
			targetPath = arg
			break
		}
	}
	if url == "" {
		return ""
	}
	if targetPath != "" {
		abs, err := filepath.Abs(targetPath)
		if err != nil {
			return ""
		}
		return abs
	}
	repoName := strings.TrimSuffix(filepath.Base(url), ".git")
	abs, err := filepath.Abs(repoName)
	if err != nil {
		return ""
	}
	return abs
}

func init() {
	RootCmd.AddCommand(detectCmd)
	RootCmd.AddCommand(cloneCmd)

	detectCmd.Flags().BoolP("verbose", "v", false, "Show detailed detection information")
	detectCmd.Flags().String("format", "", "Output format for hooks: email (output only email), name, json")
	cloneCmd.Flags().BoolP("verbose", "v", false, "Show verbose output during clone")
	cloneCmd.Flags().BoolP("skip-select", "y", false, "Skip account selection and use auto-detected account")
	cloneCmd.Flags().Bool("auto-rule", false, "Add directory rule so identity auto-applies when entering the cloned folder")
}

// extractUsernameFromURL extracts the username from a git URL
// Examples:
//   - https://github.com/username/repo.git → username
//   - git@github.com:username/repo.git → username
//   - ssh://git@github.com/username/repo.git → username
func extractUsernameFromURL(url string) string {
	// Remove protocol prefix
	url = strings.TrimPrefix(url, "https://")
	url = strings.TrimPrefix(url, "http://")
	url = strings.TrimPrefix(url, "ssh://")
	url = strings.TrimPrefix(url, "git@")

	// Split by common delimiters
	var parts []string
	if strings.Contains(url, ":") {
		// SSH format: github.com:username/repo.git
		parts = strings.SplitN(url, ":", 2)
		if len(parts) == 2 {
			url = parts[1]
		}
	}

	// Split by /
	parts = strings.Split(url, "/")
	if len(parts) >= 2 {
		// Return the username part (second element after domain)
		username := parts[1]
		// Remove .git suffix if present
		username = strings.TrimSuffix(username, ".git")
		return strings.ToLower(username)
	}

	return ""
}

// findExactUsernameMatch finds an account with exact username match from URL
func findExactUsernameMatch(accounts []models.Account, urlUsername string) *models.Account {
	if urlUsername == "" {
		return nil
	}

	for i := range accounts {
		if strings.EqualFold(accounts[i].Username, urlUsername) {
			return &accounts[i]
		}
	}
	return nil
}

// showAccountSelectionMenuInteractive displays arrow-key account selection and returns selected account
func showAccountSelectionMenuInteractive(accounts []models.Account, detectedAccount *models.Account, confidence float64) *models.Account {
	defaultIdx := 0
	if detectedAccount != nil {
		for i, acc := range accounts {
			if acc.ID == detectedAccount.ID {
				defaultIdx = i
				break
			}
		}
	}

	msg := "Select account for clone:"
	if detectedAccount != nil && confidence > 0 {
		msg = fmt.Sprintf("Select account (↑↓ arrows, Enter to confirm) — Recommended: %s (%.0f%%):", detectedAccount.Name, confidence*100)
	}

	selected, err := SelectAccount(accounts, msg, defaultIdx)
	if err != nil {
		// Fallback to first or detected
		if detectedAccount != nil {
			return detectedAccount
		}
		return &accounts[0]
	}

	fmt.Printf("\n✅ Selected: %s <%s>\n", selected.Name, selected.Email)
	return selected
}
