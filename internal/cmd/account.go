package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

// accountCmd represents the account command
var accountCmd = &cobra.Command{
	Use:     "account",
	Aliases: []string{"acc"},
	Short:   "Manage Git accounts",
	Long:  `Manage multiple Git accounts for different repositories and organizations.`,
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("Use one of the subcommands: add, list, update, delete, set-default")
	},
}

// accountAddCmd represents the account add command
var accountAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a new Git account",
	Long: `Add a new Git account to GitMultiverse.

Example:
  gitm account add --name personal --email user@example.com --username myuser --provider github
  gitm account add --name work --email work@company.com --username workuser --provider github --default`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		email, _ := cmd.Flags().GetString("email")
		username, _ := cmd.Flags().GetString("username")
		provider, _ := cmd.Flags().GetString("provider")
		isDefault, _ := cmd.Flags().GetBool("default")
		sshKeyName, _ := cmd.Flags().GetString("ssh-key")
		gpgKey, _ := cmd.Flags().GetString("gpg-key")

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
	Long:  "Update an existing Git account's details.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		accountID := args[0]

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		// Parse UUID
		id, err := uuid.Parse(accountID)
		if err != nil {
			return fmt.Errorf("invalid account ID: %w", err)
		}

		// Find account
		account, err := accountRepo.FindByID(ctx, id)
		if err != nil {
			return fmt.Errorf("account not found: %w", err)
		}

		// Update fields if provided
		if name, _ := cmd.Flags().GetString("name"); name != "" {
			account.Name = name
		}
		if email, _ := cmd.Flags().GetString("email"); email != "" {
			account.Email = email
		}
		if username, _ := cmd.Flags().GetString("username"); username != "" {
			account.Username = username
		}
		if provider, _ := cmd.Flags().GetString("provider"); provider != "" {
			account.Provider = provider
		}

		account.UpdatedAt = time.Now()

		// Save updates
		if err := accountRepo.Update(ctx, account); err != nil {
			return fmt.Errorf("failed to update account: %w", err)
		}

		fmt.Printf("✅ Account '%s' updated successfully!\n", account.Name)
		return nil
	},
}

// accountDeleteCmd represents the account delete command
var accountDeleteCmd = &cobra.Command{
	Use:     "delete [account-id]",
	Aliases: []string{"del"},
	Short:   "Delete a Git account",
	Long:  "Delete a Git account from GitMultiverse.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		accountID := args[0]
		force, _ := cmd.Flags().GetBool("force")

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		// Parse UUID
		id, err := uuid.Parse(accountID)
		if err != nil {
			return fmt.Errorf("invalid account ID: %w", err)
		}

		// Find account
		account, err := accountRepo.FindByID(ctx, id)
		if err != nil {
			return fmt.Errorf("account not found: %w", err)
		}

		// Confirm deletion
		if !force {
			fmt.Printf("Are you sure you want to delete account '%s' (%s)? [y/N]: ", account.Name, account.Email)
			var response string
			_, _ = fmt.Scanln(&response)
			if strings.ToLower(response) != "y" && strings.ToLower(response) != "yes" {
				fmt.Println("Deletion cancelled.")
				return nil
			}
		}

		// Delete account
		if err := accountRepo.Delete(ctx, id); err != nil {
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
	Long:  "Set a Git account as the default account for repositories that don't match any pattern.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		accountID := args[0]

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		accountRepo := repository.NewAccountRepository(db)
		ctx := context.Background()

		// Parse UUID
		id, err := uuid.Parse(accountID)
		if err != nil {
			return fmt.Errorf("invalid account ID: %w", err)
		}

		// Find account
		account, err := accountRepo.FindByID(ctx, id)
		if err != nil {
			return fmt.Errorf("account not found: %w", err)
		}

		// Set as default
		if err := accountRepo.SetDefault(ctx, id, account.UserID); err != nil {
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

	_ = accountAddCmd.MarkFlagRequired("name")
	_ = accountAddCmd.MarkFlagRequired("email")
	_ = accountAddCmd.MarkFlagRequired("username")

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
