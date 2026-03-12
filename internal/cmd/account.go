package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/AlecAivazis/survey/v2"
	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

// runAccountAddInteractive prompts for account details (arrow keys, input fields).
func runAccountAddInteractive() (name, email, username, provider string, isDefault bool, err error) {
	fmt.Println("\n  Add Git Account (use arrow keys ↑↓ to select, Enter to confirm)")

	if err := survey.AskOne(&survey.Input{
		Message: "Profile name:",
		Help:    "e.g. personal, work, github-org",
	}, &name, survey.WithValidator(survey.Required)); err != nil {
		return "", "", "", "", false, err
	}

	if err := survey.AskOne(&survey.Input{
		Message: "Email:",
		Help:    "Git commit author email",
	}, &email, survey.WithValidator(survey.Required)); err != nil {
		return "", "", "", "", false, err
	}

	if err := survey.AskOne(&survey.Input{
		Message: "Username:",
		Help:    "Git provider username",
	}, &username, survey.WithValidator(survey.Required)); err != nil {
		return "", "", "", "", false, err
	}

	provider, err = SelectOptionWithValue("Provider:", []string{"github", "gitlab", "bitbucket", "other"}, "github")
	if err != nil {
		return "", "", "", "", false, err
	}
	if provider == "other" {
		provider = "generic"
	}

	if err := survey.AskOne(&survey.Confirm{
		Message: "Set as default account?",
		Default: false,
	}, &isDefault); err != nil {
		return "", "", "", "", false, err
	}

	return name, email, username, provider, isDefault, nil
}

// accountCmd represents the account command
var accountCmd = &cobra.Command{
	Use:     "account",
	Aliases: []string{"acc"},
	Short:   "Manage Git accounts",
	Long:  `Manage multiple Git accounts for different repositories and organizations.

Run without subcommand for interactive menu (↑↓ arrow keys).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("\n  📋 Account Management (↑↓ select, Enter to run)")
		idx, err := SelectOption("What would you like to do?", []string{
			"Add a new account",
			"List all accounts",
			"Update an account",
			"Delete an account",
			"Set default account",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{accountAddCmd, accountListCmd, accountUpdateCmd, accountDeleteCmd, accountSetDefaultCmd}
		return children[idx].RunE(children[idx], nil)
	},
}

// accountAddCmd represents the account add command
var accountAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a new Git account",
	Long: `Add a new Git account to GitMultiverse.

Run without flags for interactive mode (arrow keys, prompts).
Example (flags):
  gitm account add --name personal --email user@example.com --username myuser --provider github
  gitm account add  # interactive: prompts for name, email, username, provider`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		email, _ := cmd.Flags().GetString("email")
		username, _ := cmd.Flags().GetString("username")
		provider, _ := cmd.Flags().GetString("provider")
		isDefault, _ := cmd.Flags().GetBool("default")
		sshKeyName, _ := cmd.Flags().GetString("ssh-key")
		gpgKey, _ := cmd.Flags().GetString("gpg-key")

		// Interactive mode when required flags omitted
		if name == "" || email == "" || username == "" {
			var err error
			name, email, username, provider, isDefault, err = runAccountAddInteractive()
			if err != nil {
				return err
			}
		}

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		// Get or create guest user
		userRepo := repository.NewUserRepository(db)
		ctx := context.Background()
		user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return fmt.Errorf("failed to get user: %w", err)
		}

		// Create account
		account := &models.Account{
			UserID:      user.ID,
			Name:        name,
			Email:       email,
			Username:    username,
			Provider:    provider,
			AccountType: models.AccountTypePersonal,
			GPGKeyID:    gpgKey,
			IsDefault:   isDefault,
			Settings:    models.MapJSON{},
		}

		// Link SSH key if provided
		if sshKeyName != "" {
			sshKeyRepo := repository.NewSSHKeyRepository(db)
			// Try to find by name (simplified - would need better lookup in production)
			keys, _ := sshKeyRepo.FindByUserID(ctx, user.ID)
			for _, key := range keys {
				if key.Name == sshKeyName {
					account.SSHKeyID = &key.ID
					break
				}
			}
		}

		// Save account
		accountRepo := repository.NewAccountRepository(db)
		if err := accountRepo.Create(ctx, account); err != nil {
			return fmt.Errorf("failed to create account: %w", err)
		}

		// Create default pattern for the account based on email domain
		patternRepo := repository.NewPatternRepository(db)
		domain := extractDomain(email)
		if domain != "" {
			pattern := &models.Pattern{
				AccountID:   account.ID,
				PatternType: models.PatternTypeDomain,
				Pattern:     domain,
				Priority:    5,
				IsEnabled:   true,
			}
			_ = patternRepo.Create(ctx, pattern)
		}

		fmt.Printf("✅ Account '%s' added successfully!\n", name)
		fmt.Printf("   Email: %s\n", email)
		fmt.Printf("   Username: %s\n", username)
		fmt.Printf("   Provider: %s\n", provider)
		if isDefault {
			fmt.Println("   Set as: default account")
		}

		return nil
	},
}

// accountListCmd represents the account list command
var accountListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all Git accounts",
	Long:  "List all configured Git accounts with their details.",
	RunE: func(cmd *cobra.Command, args []string) error {
		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		// Get user (for now, get the first guest user)
		var user models.User
		result := db.Where("is_guest = ?", true).First(&user)
		if result.Error != nil {
			// No users yet
			fmt.Println("No accounts configured yet.")
			fmt.Println("\nUse 'gitm account add' to add your first account.")
			return nil
		}

		accountRepo := repository.NewAccountRepository(db)
		accounts, err := accountRepo.FindByUserID(context.Background(), user.ID)
		if err != nil {
			return fmt.Errorf("failed to list accounts: %w", err)
		}

		if len(accounts) == 0 {
			fmt.Println("No accounts configured yet.")
			fmt.Println("\nUse 'gitm account add' to add your first account.")
			return nil
		}

		fmt.Println("\n📋 Configured Git Accounts:")
		fmt.Println(strings.Repeat("─", 80))
		fmt.Printf("%-5s %-15s %-25s %-15s %-10s\n", "ID", "Name", "Email", "Username", "Default")
		fmt.Println(strings.Repeat("─", 80))

		for _, acc := range accounts {
			defaultMark := ""
			if acc.IsDefault {
				defaultMark = "★"
			}
			shortID := acc.ID.String()[:8]
			fmt.Printf("%-5s %-15s %-25s %-15s %-10s\n",
				shortID,
				truncate(acc.Name, 15),
				truncate(acc.Email, 25),
				truncate(acc.Username, 15),
				defaultMark,
			)
		}

		fmt.Println(strings.Repeat("─", 80))
		fmt.Printf("\nTotal: %d account(s)\n", len(accounts))
		fmt.Println("\nUse 'gitm account update <id>' to modify an account")
		fmt.Println("Use 'gitm account set-default <id>' to set the default account")

		return nil
	},
}

// accountUpdateCmd represents the account update command
var accountUpdateCmd = &cobra.Command{
	Use:   "update [account-id]",
	Short: "Update a Git account",
	Long:  "Update an existing Git account. Run without ID for interactive selection (↑↓ arrow keys).",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		var account *models.Account
		if len(args) > 0 {
			id, parseErr := uuid.Parse(args[0])
			if parseErr != nil {
				return fmt.Errorf("invalid account ID: %w", parseErr)
			}
			account, err = accountRepo.FindByID(ctx, id)
			if err != nil {
				return fmt.Errorf("account not found: %w", err)
			}
		} else {
			userRepo := repository.NewUserRepository(db)
			user, uErr := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
			if uErr != nil {
				return fmt.Errorf("failed to get user: %w", uErr)
			}
			accounts, aErr := accountRepo.FindByUserID(ctx, user.ID)
			if aErr != nil || len(accounts) == 0 {
				return fmt.Errorf("no accounts. Add one with: gitm account add")
			}
			account, err = SelectAccount(accounts, "Select account to update:", 0)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}

		name, _ := cmd.Flags().GetString("name")
		email, _ := cmd.Flags().GetString("email")
		username, _ := cmd.Flags().GetString("username")
		provider, _ := cmd.Flags().GetString("provider")

		// Interactive mode when no flags
		if name == "" && email == "" && username == "" && provider == "" {
			fmt.Printf("\n  Update account: %s <%s>\n", account.Name, account.Email)
			if n, e := InputString("Profile name (Enter to keep current)", account.Name, false); e == nil {
				name = n
			} else if IsInterrupt(e) {
				fmt.Println("\n  Cancelled.")
				return nil
			} else {
				return e
			}
			if e, err := InputString("Email (Enter to keep current)", account.Email, false); err == nil {
				email = e
			} else if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			} else {
				return err
			}
			if u, e := InputString("Username (Enter to keep current)", account.Username, false); e == nil {
				username = u
			} else if IsInterrupt(e) {
				fmt.Println("\n  Cancelled.")
				return nil
			} else {
				return e
			}
			prov, e := SelectOptionWithValue("Provider:", []string{"github", "gitlab", "bitbucket", "other"}, account.Provider)
			if e != nil {
				if IsInterrupt(e) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return e
			}
			if prov == "other" {
				provider = "generic"
			} else {
				provider = prov
			}
		}

		if name != "" {
			account.Name = name
		}
		if email != "" {
			account.Email = email
		}
		if username != "" {
			account.Username = username
		}
		if provider != "" {
			account.Provider = provider
		}

		account.UpdatedAt = time.Now()

		if err := accountRepo.Update(ctx, account); err != nil {
			return fmt.Errorf("failed to update account: %w", err)
		}

		fmt.Printf("\n✅ Account '%s' updated successfully!\n", account.Name)
		return nil
	},
}

// accountDeleteCmd represents the account delete command
var accountDeleteCmd = &cobra.Command{
	Use:     "delete [account-id]",
	Aliases: []string{"del"},
	Short:   "Delete a Git account",
	Long:  "Delete a Git account from GitMultiverse. Run without ID for interactive selection.",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var accountID string
		if len(args) > 0 {
			accountID = args[0]
		}
		force, _ := cmd.Flags().GetBool("force")

		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		var account *models.Account
		if accountID != "" {
			id, err := uuid.Parse(accountID)
			if err != nil {
				return fmt.Errorf("invalid account ID: %w", err)
			}
			account, err = accountRepo.FindByID(ctx, id)
			if err != nil {
				return fmt.Errorf("account not found: %w", err)
			}
		} else {
			userRepo := repository.NewUserRepository(db)
			user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
			if err != nil {
				return fmt.Errorf("failed to get user: %w", err)
			}
			accounts, err := accountRepo.FindByUserID(ctx, user.ID)
			if err != nil || len(accounts) == 0 {
				return fmt.Errorf("no accounts to delete. Add one with: gitm account add")
			}
			account, err = SelectAccount(accounts, "Select account to delete:", 0)
			if err != nil {
				return err
			}
		}

		if !force {
			ok, err := Confirm(fmt.Sprintf("Delete account '%s' (%s)?", account.Name, account.Email), false)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Println("Deletion cancelled.")
				return nil
			}
		}

		if err := accountRepo.Delete(ctx, account.ID); err != nil {
			return fmt.Errorf("failed to delete account: %w", err)
		}

		fmt.Printf("✅ Account '%s' deleted successfully!\n", account.Name)
		return nil
	},
}

// accountSetDefaultCmd represents the set-default command
var accountSetDefaultCmd = &cobra.Command{
	Use:   "set-default [account-id]",
	Short: "Set an account as default",
	Long:  "Set a Git account as the default account for repositories that don't match any pattern. Run without ID for interactive selection.",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var accountID string
		if len(args) > 0 {
			accountID = args[0]
		}

		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		var account *models.Account
		if accountID != "" {
			id, err := uuid.Parse(accountID)
			if err != nil {
				return fmt.Errorf("invalid account ID: %w", err)
			}
			account, err = accountRepo.FindByID(ctx, id)
			if err != nil {
				return fmt.Errorf("account not found: %w", err)
			}
		} else {
			userRepo := repository.NewUserRepository(db)
			user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
			if err != nil {
				return fmt.Errorf("failed to get user: %w", err)
			}
			accounts, err := accountRepo.FindByUserID(ctx, user.ID)
			if err != nil || len(accounts) == 0 {
				return fmt.Errorf("no accounts. Add one with: gitm account add")
			}
			account, err = SelectAccount(accounts, "Select account to set as default:", 0)
			if err != nil {
				return err
			}
		}

		if err := accountRepo.SetDefault(ctx, account.ID, account.UserID); err != nil {
			return fmt.Errorf("failed to set default account: %w", err)
		}

		fmt.Printf("✅ Account '%s' is now the default account!\n", account.Name)
		return nil
	},
}

func init() {
	RootCmd.AddCommand(accountCmd)
	accountCmd.AddCommand(accountAddCmd)
	accountCmd.AddCommand(accountListCmd)
	accountCmd.AddCommand(accountUpdateCmd)
	accountCmd.AddCommand(accountDeleteCmd)
	accountCmd.AddCommand(accountSetDefaultCmd)

	// Account add flags
	accountAddCmd.Flags().StringP("name", "n", "", "Account name (e.g., personal, work)")
	accountAddCmd.Flags().StringP("email", "e", "", "Git email address")
	accountAddCmd.Flags().StringP("username", "u", "", "Git username")
	accountAddCmd.Flags().StringP("provider", "p", "github", "Git provider (github, gitlab, bitbucket)")
	accountAddCmd.Flags().StringP("ssh-key", "k", "", "SSH key name")
	accountAddCmd.Flags().BoolP("default", "d", false, "Set as default account")
	accountAddCmd.Flags().StringP("gpg-key", "g", "", "GPG key ID for commit signing")

	// Account update flags
	accountUpdateCmd.Flags().StringP("name", "n", "", "New account name")
	accountUpdateCmd.Flags().StringP("email", "e", "", "New Git email address")
	accountUpdateCmd.Flags().StringP("username", "u", "", "New Git username")
	accountUpdateCmd.Flags().StringP("provider", "p", "", "New Git provider")

	// Account delete flags
	accountDeleteCmd.Flags().BoolP("force", "f", false, "Force deletion without confirmation")
}

// initDB initializes the database connection
func initDB() (*gorm.DB, error) {
	cfg := config.NewConfig()
	db, err := config.InitializeDB(cfg)
	if err != nil {
		return nil, err
	}
	return db, nil
}

// truncate truncates a string to a maximum length
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

// extractDomain extracts the domain from an email address
func extractDomain(email string) string {
	parts := strings.Split(email, "@")
	if len(parts) == 2 {
		return parts[1]
	}
	return ""
}
