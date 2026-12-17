package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"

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
		verbose, _ := cmd.Flags().GetBool("verbose")
		format, _ := cmd.Flags().GetString("format")
		strict, _ := cmd.Flags().GetBool("strict")
		accountArg, _ := cmd.Flags().GetString("account")

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		if strings.TrimSpace(accountArg) != "" {
			matched, mErr := resolveAccountByArg(context.Background(), db, accountArg)
			if mErr != nil || matched == nil {
				if format == "email" || format == "name" {
					return nil
				}
				if format == "json" {
					fmt.Println("null")
					return nil
				}
				return mErr
			}
			switch format {
			case "email":
				fmt.Print(matched.Email)
				return nil
			case "name":
				fmt.Print(matched.Name)
				return nil
			case "json":
				b, _ := json.Marshal(struct {
					Account string `json:"account"`
					Email   string `json:"email"`
					Name    string `json:"name"`
				}{
					Account: matched.Name,
					Email:   matched.Email,
					Name:    matched.AuthorName(),
				})
				fmt.Println(string(b))
				return nil
			default:
				fmt.Printf("%s <%s>\n", matched.Name, matched.Email)
				return nil
			}
		}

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

		cfg := config.NewConfig()
		interceptor := services.NewGitInterceptor(db, cfg)

		var account *models.Account
		var pattern *models.Pattern
		var confidence float64
		if strict {
			account, pattern, confidence, err = interceptor.DetectAccountStrict(url)
		} else {
			account, pattern, confidence, err = interceptor.DetectAccount(url)
		}
		if err != nil {
			// Check if it's just no accounts configured
			if errors.Is(err, services.ErrNoAccountsConfigured) {
				if format == "email" || format == "name" {
					return nil // Hook: output nothing when no accounts
				}
				fmt.Println("⚠️  No accounts configured yet.")
				fmt.Println("\nUse 'gitm account add' to add your first account.")
				return nil
			}
			return fmt.Errorf("detection failed: %w", err)
		}
		if account == nil {
			if format == "email" || format == "name" {
				return nil
			}
			if format == "json" {
				fmt.Println("null")
				return nil
			}
			fmt.Println("No explicit account rule matched this repository URL (strict mode).")
			return nil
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
	Args: cobra.MaximumNArgs(2),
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
		autoShadow, _ := cmd.Flags().GetBool("auto-shadow")
		externalClone, _ := cmd.Flags().GetBool("external")
		explicitAcc, _ := cmd.Flags().GetString("account")

		if externalClone && strings.TrimSpace(explicitAcc) != "" {
			return fmt.Errorf("cannot combine --external with --account")
		}

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		cfg := config.NewConfig()
		interceptor := services.NewGitInterceptor(db, cfg)

		if externalClone {
			_, targetPath, otherArgs := services.ParseCloneArgs(args)
			if err := interceptor.CloneUnassigned(url, targetPath, otherArgs); err != nil {
				return fmt.Errorf("clone failed: %w", err)
			}
			fmt.Println("\n✅ Repository cloned as External / Unassigned (no personal identity locked).")
			fmt.Println("   Run 'gitm use <account>' inside the folder later if you fork or decide to push.")
			return nil
		}

		// Get all accounts
		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		user, uErr := repository.NewUserRepository(db).FindGuest(ctx)
		if uErr != nil {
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
		chooseExternal := false
		showAccountInfo := true
		urlUsername := extractUsernameFromURL(url)
		exactMatchAccount := findExactUsernameMatch(accounts, urlUsername)
		strictAcc, _, strictConf, _ := interceptor.DetectAccountStrict(url)

		// CASE 0: Explicit --account override
		if explicitAcc != "" {
			matched, mErr := resolveAccountByArg(ctx, db, explicitAcc)
			if mErr != nil {
				return mErr
			}
			selectedAccount = matched
			fmt.Printf("\n✅ Using specified account: %s (%s)\n", selectedAccount.Name, selectedAccount.Email)
			showAccountInfo = false
		} else if exactMatchAccount != nil {
			selectedAccount = exactMatchAccount
			fmt.Printf("\n✅ Exact username match found! Using account: %s (%s)\n",
				selectedAccount.Name, selectedAccount.Email)
			showAccountInfo = false
		} else if strictAcc != nil && strictConf >= 0.80 {
			selectedAccount = strictAcc
			fmt.Printf("\n✅ High confidence rule match (%.0f%%). Using account: %s (%s)\n",
				strictConf*100, selectedAccount.Name, selectedAccount.Email)
			showAccountInfo = false
		} else if len(accounts) == 1 && urlUsername == "" {
			selectedAccount = &accounts[0]
			fmt.Printf("\n✅ Using your only configured account: %s (%s)\n",
				selectedAccount.Name, selectedAccount.Email)
			showAccountInfo = false
		} else if skipSelect {
			return fmt.Errorf("no account rule matched %s across %d account(s) — pass '--external' for third-party read-only clone, '--account <name>' to bind, or add an auto-switch rule", url, len(accounts))
		} else if detectedAccount != nil && err == nil {
			if confidence >= 0.90 {
				selectedAccount = detectedAccount
				fmt.Printf("\n✅ High confidence match (%.0f%%). Using account: %s (%s)\n",
					confidence*100, selectedAccount.Name, selectedAccount.Email)
				showAccountInfo = false
			} else if urlUsername != "" && confidence < 0.80 {
				fmt.Printf("\n⚠️  Owner '@%s' does not match any saved account or rule.\n", urlUsername)
				selectedAccount, chooseExternal, err = showAccountOrExternalMenuInteractive(accounts, nil, 0, len(accounts))
				if err != nil {
					return err
				}
			} else {
				if confidence < 0.70 {
					fmt.Printf("\n⚠️  Low confidence match (%.0f%%). Please select an account or External:\n", confidence*100)
				}
				selectedAccount, chooseExternal, err = showAccountOrExternalMenuInteractive(accounts, detectedAccount, confidence, -1)
				if err != nil {
					return err
				}
			}
		} else {
			fmt.Println("\n⚠️  Could not auto-detect account. Choose an account or External / Unassigned:")
			defaultIdx := -1
			if urlUsername != "" {
				defaultIdx = len(accounts)
			}
			selectedAccount, chooseExternal, err = showAccountOrExternalMenuInteractive(accounts, nil, 0, defaultIdx)
			if err != nil {
				return err
			}
		}

		if chooseExternal {
			_, targetPath, otherArgs := services.ParseCloneArgs(args)
			if err := interceptor.CloneUnassigned(url, targetPath, otherArgs); err != nil {
				return fmt.Errorf("clone failed: %w", err)
			}
			fmt.Println("\n✅ Repository cloned as External / Unassigned (no personal identity locked).")
			fmt.Println("   Run 'gitm use <account>' inside the folder later if you fork or decide to push.")
			return nil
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

		// Add directory rule if --auto-rule and enable .env auto-shadow if --auto-shadow
		clonedPath := resolveClonePath(args)
		if autoRule && clonedPath != "" {
			var fullAcc *models.Account
			var loadedAcc models.Account
			if db.WithContext(ctx).Preload("SSHKey").First(&loadedAcc, "id = ?", selectedAccount.ID).Error == nil {
				fullAcc = &loadedAcc
			} else {
				fullAcc = selectedAccount
			}
			if err := services.AddDirectoryRuleForAccount(clonedPath, fullAcc); err != nil {
				fmt.Printf("\n⚠️  Clone OK, but auto-rule failed: %v\n", err)
			} else {
				fmt.Printf("\n✅ Directory rule added: %s → %s\n", clonedPath, selectedAccount.Name)
			}
		}
		if autoShadow && clonedPath != "" {
			if err := services.SetAutoShadowEnabled(clonedPath, true); err == nil {
				if !services.IsGlobalHookInstalled() {
					_ = services.InstallRepoPreCommitHook(clonedPath)
				}
			}
		}
		if syncCfg := services.LoadSyncConfig(); syncCfg.AutoWatchNewRepos && clonedPath != "" {
			_ = services.AddWatchedRepoToSyncConfig(clonedPath)
		}

		fmt.Printf("\n✅ Repository cloned successfully with account '%s' configured!\n", selectedAccount.Name)
		return nil
	},
}

// executeCloneWithAccount executes git clone and configures the selected account
func executeCloneWithAccount(interceptor *services.GitInterceptor, args []string, account *models.Account) error {
	url, targetPath, otherArgs := services.ParseCloneArgs(args)
	if url == "" {
		return fmt.Errorf("url is required for git clone")
	}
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
	url, targetPath, _ := services.ParseCloneArgs(args)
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
	parsed := pkgGit.ParseURL(url)
	repoName := parsed.Repo
	if repoName == "" {
		trimmed := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
		repoName = filepath.Base(trimmed)
	}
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
	detectCmd.Flags().Bool("strict", false, "Only return accounts matching an explicit pattern/domain/org rule (skip fallback defaults)")
	detectCmd.Flags().String("account", "", "Look up configured email/identity directly by bound account profile name")
	cloneCmd.Flags().BoolP("verbose", "v", false, "Show verbose output during clone")
	cloneCmd.Flags().BoolP("skip-select", "y", false, "Skip account selection and use auto-detected account")
	cloneCmd.Flags().Bool("auto-rule", false, "Add directory rule so identity auto-applies when entering the cloned folder")
	cloneCmd.Flags().Bool("auto-shadow", true, "Automatically enable zero-command .env -> .env.gitm shadow protection on clone")
	cloneCmd.Flags().Bool("external", false, "Clone third-party repository as External / Unassigned without locking any account")
	cloneCmd.Flags().StringP("account", "a", "", "Account profile name or email to use explicitly")
}

// extractUsernameFromURL extracts the username/owner from a git URL (HTTPS or SCP SSH).
func extractUsernameFromURL(url string) string {
	parsed := pkgGit.ParseURL(url)
	if parsed.IsValid && parsed.Owner != "" {
		return strings.ToLower(parsed.Owner)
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

// showAccountOrExternalMenuInteractive displays arrow-key account selection plus External / Unassigned.
func showAccountOrExternalMenuInteractive(accounts []models.Account, detectedAccount *models.Account, confidence float64, explicitDefaultIdx int) (*models.Account, bool, error) {
	defaultIdx := explicitDefaultIdx
	if defaultIdx < 0 {
		defaultIdx = 0
		if detectedAccount != nil {
			for i, acc := range accounts {
				if acc.ID == detectedAccount.ID {
					defaultIdx = i
					break
				}
			}
		}
	}

	msg := "Select account or External / Unassigned:"
	if detectedAccount != nil && confidence > 0 {
		msg = fmt.Sprintf("Select account (↑↓ arrows, Enter to confirm) — Suggested: %s (%.0f%%):", detectedAccount.Name, confidence*100)
	}

	selected, chooseExternal, err := SelectAccountOrExternal(accounts, msg, defaultIdx)
	if err != nil {
		if IsInterrupt(err) {
			return nil, false, err
		}
		return nil, false, err
	}
	if chooseExternal {
		return nil, true, nil
	}

	fmt.Printf("\n✅ Selected: %s <%s>\n", selected.Name, selected.Email)
	return selected, false, nil
}
