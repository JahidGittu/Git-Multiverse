package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

This command shows you which account GitMultiverse would use without actually cloning the repository.

Example:
  gitm detect https://github.com/myorg/myrepo.git
  gitm detect git@github.com:company/project.git`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		url := args[0]
		verbose, _ := cmd.Flags().GetBool("verbose")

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
			if err.Error() == "no accounts configured" {
				fmt.Println("⚠️  No accounts configured yet.")
				fmt.Println("\nUse 'gitm account add' to add your first account.")
				return nil
			}
			return fmt.Errorf("detection failed: %w", err)
		}

		// Display results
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
		if len(args) < 1 {
			return fmt.Errorf("url is required")
		}

		url := args[0]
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
					selectedAccount = showAccountSelectionMenu(accounts, detectedAccount, confidence)
				} else {
					// CASE 5: Low confidence (< 70%) - show selection menu
					fmt.Printf("\n⚠️  Low confidence match (%.0f%%). Please select an account:\n", confidence*100)
					selectedAccount = showAccountSelectionMenu(accounts, detectedAccount, confidence)
				}
			} else {
				// No detection possible - show all accounts
				fmt.Println("\n⚠️  Could not auto-detect account. Please select one:")
				selectedAccount = showAccountSelectionMenu(accounts, nil, 0)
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

// showAccountSelectionMenu displays interactive account selection and returns selected account
func showAccountSelectionMenu(accounts []models.Account, detectedAccount *models.Account, confidence float64) *models.Account {
	fmt.Println()
	fmt.Println("📋 Select account for clone")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	for i, acc := range accounts {
		marker := "  "
		if detectedAccount != nil && acc.ID == detectedAccount.ID {
			marker = "👉"
		}
		fmt.Printf("  %s [%d] %-15s %-25s (%s)\n",
			marker, i+1, acc.Name, acc.Email, acc.Provider)
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("  👉 = Auto-detected from URL")
	fmt.Println()

	if detectedAccount != nil && confidence > 0 {
		confidenceStr := fmt.Sprintf("%.0f%%", confidence*100)
		fmt.Printf("  Auto-detection: %s → Recommended: %s <%s>\n\n", confidenceStr, detectedAccount.Name, detectedAccount.Email)
	}

	reader := bufio.NewReader(os.Stdin)
	fmt.Print("  Choose [number] or Enter for recommended: ")
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(input)

	if input == "" {
		// Use detected account or first account
		if detectedAccount != nil {
			fmt.Printf("\n✅ Using recommended account: %s\n", detectedAccount.Name)
			return detectedAccount
		}
		fmt.Printf("\n✅ Using first account: %s\n", accounts[0].Name)
		return &accounts[0]
	}

	// Parse selection
	selection, err := strconv.Atoi(input)
	if err != nil || selection < 1 || selection > len(accounts) {
		fmt.Printf("\n⚠️  Invalid selection '%s'. Using first account.\n", input)
		return &accounts[0]
	}

	fmt.Printf("\n✅ Selected account: %s\n", accounts[selection-1].Name)
	return &accounts[selection-1]
}
