package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

// runAccountAddInteractive prompts for account details (arrow keys, input fields, and optional inline PAT).
func runAccountAddInteractive() (name, email, username, provider string, isDefault bool, token string, err error) {
	if !IsInteractiveTTY() {
		return "", "", "", "", false, "", fmt.Errorf("non-interactive mode requires flags: gitm account add --name <name> --email <email> --username <user>")
	}
	fmt.Println("\n  Add Git Account (use arrow keys ↑↓ to select, Enter to confirm)")

	name, err = InputString("Profile name (e.g. personal, work):", "", true)
	if err != nil {
		return "", "", "", "", false, "", err
	}

	email, err = InputString("Email (Git commit author email):", "", true)
	if err != nil {
		return "", "", "", "", false, "", err
	}

	username, err = InputString("Username (Git provider username):", "", true)
	if err != nil {
		return "", "", "", "", false, "", err
	}

	provider, err = SelectOptionWithValue("Provider:", []string{"github", "gitlab", "bitbucket", "other"}, "github")
	if err != nil {
		return "", "", "", "", false, "", err
	}
	if provider == "other" {
		provider = "generic"
	}

	if tok, pErr := InputPassword("Personal Access Token (optional, Enter to skip):", false); pErr == nil {
		token = strings.TrimSpace(tok)
	}

	isDefault, err = Confirm("Set as default account?", false)
	if err != nil {
		return "", "", "", "", false, "", err
	}

	return name, email, username, provider, isDefault, token, nil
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
			"Manage stored PAT/OAuth credentials",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{accountAddCmd, accountListCmd, accountUpdateCmd, accountDeleteCmd, accountSetDefaultCmd, accountCredentialCmd}
		return children[idx].RunE(children[idx], nil)
	},
}

// resolveAccountCategory normalizes explicit --type values or infers work/shared/personal from profile labels.
func resolveAccountCategory(explicitType, name, displayName string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(explicitType))
	switch t {
	case "":
		hint := strings.ToLower(strings.TrimSpace(name + " " + displayName))
		for _, kw := range []string{"client", "shared", "freelance", "contract", "agency"} {
			if strings.Contains(hint, kw) {
				return models.AccountTypeShared, nil
			}
		}
		for _, kw := range []string{"work", "office", "corp", "company", "employer", "enterprise"} {
			if strings.Contains(hint, kw) {
				return models.AccountTypeWork, nil
			}
		}
		return models.AccountTypePersonal, nil
	case models.AccountTypePersonal, "home", "self":
		return models.AccountTypePersonal, nil
	case models.AccountTypeWork, "office", "corp", "company":
		return models.AccountTypeWork, nil
	case models.AccountTypeShared, "client", "freelance", "agency":
		return models.AccountTypeShared, nil
	default:
		return "", fmt.Errorf("invalid account type %q: must be personal, work, or shared", explicitType)
	}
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
		displayName, _ := cmd.Flags().GetString("display-name")
		email, _ := cmd.Flags().GetString("email")
		username, _ := cmd.Flags().GetString("username")
		provider, _ := cmd.Flags().GetString("provider")
		accountType, _ := cmd.Flags().GetString("type")
		isDefault, _ := cmd.Flags().GetBool("default")
		sshKeyName, _ := cmd.Flags().GetString("ssh-key")
		gpgKey, _ := cmd.Flags().GetString("gpg-key")
		token, _ := cmd.Flags().GetString("token")

		// Interactive mode when required flags omitted
		if name == "" || email == "" || username == "" {
			var tokPrompt string
			var err error
			name, email, username, provider, isDefault, tokPrompt, err = runAccountAddInteractive()
			if err != nil {
				return err
			}
			if token == "" {
				token = tokPrompt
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

		if displayName == "" {
			displayName = name
		}
		resolvedType, typeErr := resolveAccountCategory(accountType, name, displayName)
		if typeErr != nil {
			return typeErr
		}

		// Create account
		account := &models.Account{
			UserID:      user.ID,
			Name:        name,
			DisplayName: displayName,
			Email:       email,
			Username:    username,
			Provider:    provider,
			AccountType: resolvedType,
			GPGKeyID:    gpgKey,
			IsDefault:   isDefault,
			Settings: models.MapJSON{
				"displayName": displayName,
			},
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

		// Create sensible default detection patterns (avoid generic consumer email domains like gmail.com)
		patternRepo := repository.NewPatternRepository(db)
		if username != "" {
			_ = patternRepo.Create(ctx, &models.Pattern{
				AccountID:   account.ID,
				PatternType: models.PatternTypeOrg,
				Pattern:     strings.ToLower(username),
				Priority:    8,
				IsEnabled:   true,
			})
		}
		domain := extractDomain(email)
		if domain != "" && !isConsumerEmailDomain(domain) {
			_ = patternRepo.Create(ctx, &models.Pattern{
				AccountID:   account.ID,
				PatternType: models.PatternTypeDomain,
				Pattern:     domain,
				Priority:    6,
				IsEnabled:   true,
			})
		}

		if token != "" {
			if err := services.StorePAT(db, ctx, user.ID, account.ID, provider, username, token, "pat"); err != nil {
				fmt.Printf("⚠️  Account created, but failed to store PAT: %v\n", err)
			} else {
				fmt.Println("   HTTPS Auth: encrypted PAT saved (403-ready via !gitm credential)")
			}
		}

		fmt.Printf("✅ Account '%s' added successfully!\n", name)
		fmt.Printf("   Email: %s\n", email)
		fmt.Printf("   Username: %s\n", username)
		fmt.Printf("   Provider: %s\n", provider)
		fmt.Printf("   Category: %s\n", account.AccountType)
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
		asJSON, _ := cmd.Flags().GetBool("json")

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		// Get primary guest user deterministically
		user, uErr := repository.NewUserRepository(db).FindGuest(context.Background())
		if uErr != nil {
			if asJSON {
				fmt.Println("[]")
				return nil
			}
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
			if asJSON {
				fmt.Println("[]")
				return nil
			}
			fmt.Println("No accounts configured yet.")
			fmt.Println("\nUse 'gitm account add' to add your first account.")
			return nil
		}

		if asJSON {
			resp := make([]models.AccountResponse, 0, len(accounts))
			for i := range accounts {
				resp = append(resp, accounts[i].ToResponse())
			}
			raw, mErr := json.MarshalIndent(resp, "", "  ")
			if mErr != nil {
				return mErr
			}
			fmt.Println(string(raw))
			return nil
		}

		ids := make([]uuid.UUID, 0, len(accounts))
		for _, a := range accounts {
			ids = append(ids, a.ID)
		}
		hasPAT := services.HasPATMap(db, context.Background(), ids)

		fmt.Println("\n📋 Configured Git Accounts:")
		fmt.Println(strings.Repeat("─", 92))
		fmt.Printf("%-8s %-15s %-26s %-15s %-8s %-7s\n", "ID", "Name", "Email", "Username", "PAT", "Default")
		fmt.Println(strings.Repeat("─", 92))

		for _, acc := range accounts {
			defaultMark := ""
			if acc.IsDefault {
				defaultMark = "★"
			}
			patMark := "—"
			if hasPAT[acc.ID] {
				patMark = "✓"
			}
			shortID := acc.ID.String()[:8]
			fmt.Printf("%-8s %-15s %-26s %-15s %-8s %-7s\n",
				shortID,
				truncate(acc.Name, 15),
				truncate(acc.Email, 26),
				truncate(acc.Username, 15),
				patMark,
				defaultMark,
			)
		}

		fmt.Println(strings.Repeat("─", 92))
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
			account, err = resolveAccountByArg(ctx, db, args[0])
			if err != nil {
				return err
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
		accountType, _ := cmd.Flags().GetString("type")

		// Interactive mode when no flags
		if name == "" && email == "" && username == "" && provider == "" && accountType == "" {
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
		if accountType != "" {
			resolvedType, typeErr := resolveAccountCategory(accountType, name, "")
			if typeErr != nil {
				return typeErr
			}
			account.AccountType = resolvedType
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
			account, err = resolveAccountByArg(ctx, db, accountID)
			if err != nil {
				return err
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

		if err := services.RemoveAccountCompletely(db, ctx, account.ID); err != nil {
			return fmt.Errorf("failed to delete account: %w", err)
		}

		fmt.Printf("✅ Account '%s' deleted cleanly (DB, patterns, credentials, exclusive SSH keys)!\n", account.Name)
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
			account, err = resolveAccountByArg(ctx, db, accountID)
			if err != nil {
				return err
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
	accountCmd.AddCommand(accountImportCmd)
	accountCmd.AddCommand(accountCredentialCmd)
	RootCmd.AddCommand(importCmd)
	accountCredentialCmd.AddCommand(accountCredentialSetCmd, accountCredentialRemoveCmd, accountCredentialStatusCmd)

	// Account add flags
	accountAddCmd.Flags().StringP("name", "n", "", "Account name (e.g., personal, work)")
	accountAddCmd.Flags().String("display-name", "", "Commit author display name (defaults to profile name)")
	accountAddCmd.Flags().StringP("email", "e", "", "Git email address")
	accountAddCmd.Flags().StringP("username", "u", "", "Git username")
	accountAddCmd.Flags().StringP("provider", "p", "github", "Git provider (github, gitlab, bitbucket)")
	accountAddCmd.Flags().String("type", "", "Account category (personal, work, shared; auto-inferred from name if omitted)")
	accountAddCmd.Flags().StringP("ssh-key", "k", "", "SSH key name")
	accountAddCmd.Flags().BoolP("default", "d", false, "Set as default account")
	accountAddCmd.Flags().StringP("gpg-key", "g", "", "GPG key ID for commit signing")
	accountAddCmd.Flags().String("token", "", "Personal Access Token to store in encrypted credential vault")
	accountListCmd.Flags().Bool("json", false, "Output configured accounts as JSON")
	accountCredentialSetCmd.Flags().String("token", "", "Personal Access Token (omit for masked prompt)")

	// Account update flags
	accountUpdateCmd.Flags().StringP("name", "n", "", "New account name")
	accountUpdateCmd.Flags().StringP("email", "e", "", "New Git email address")
	accountUpdateCmd.Flags().StringP("username", "u", "", "New Git username")
	accountUpdateCmd.Flags().StringP("provider", "p", "", "New Git provider")
	accountUpdateCmd.Flags().String("type", "", "New account category (personal, work, shared)")

	// Account delete flags
	accountDeleteCmd.Flags().BoolP("force", "f", false, "Force deletion without confirmation")
}

func resolveAccountByArg(ctx context.Context, db *gorm.DB, arg string) (*models.Account, error) {
	accountRepo := repository.NewAccountRepository(db)
	if id, err := uuid.Parse(arg); err == nil {
		acc, err := accountRepo.FindByID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("account not found: %w", err)
		}
		return acc, nil
	}
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		return nil, fmt.Errorf("failed to resolve user: %w", err)
	}
	accounts, err := accountRepo.FindByUserID(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to search accounts: %w", err)
	}
	lower := strings.ToLower(strings.TrimSpace(arg))
	for i := range accounts {
		a := &accounts[i]
		if strings.ToLower(a.Name) == lower ||
			strings.ToLower(a.Email) == lower ||
			strings.HasPrefix(strings.ToLower(a.ID.String()), lower) {
			return a, nil
		}
	}
	return nil, fmt.Errorf("account not found matching %q", arg)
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
		return strings.ToLower(parts[1])
	}
	return ""
}

func isConsumerEmailDomain(domain string) bool {
	switch strings.ToLower(domain) {
	case "gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com",
		"yahoo.com", "icloud.com", "me.com", "proton.me", "protonmail.com",
		"users.noreply.github.com", "noreply.github.com":
		return true
	default:
		return false
	}
}

var accountCredentialCmd = &cobra.Command{
	Use:   "credential",
	Short: "Manage encrypted HTTPS PAT/OAuth tokens for accounts",
	RunE: func(cmd *cobra.Command, args []string) error {
		idx, err := SelectOption("Credential Vault Action:", []string{
			"Store/Update PAT for an account",
			"Check stored credential status",
			"Remove stored token for an account",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{accountCredentialSetCmd, accountCredentialStatusCmd, accountCredentialRemoveCmd}
		return children[idx].RunE(children[idx], nil)
	},
}

var accountCredentialSetCmd = &cobra.Command{
	Use:   "set [account-name]",
	Short: "Store an encrypted Personal Access Token for an account",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		accounts, err := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)
		if err != nil || len(accounts) == 0 {
			return fmt.Errorf("no accounts found; add one with 'gitm account add'")
		}
		var target *models.Account
		if len(args) > 0 {
			for i := range accounts {
				if strings.EqualFold(accounts[i].Name, args[0]) || strings.EqualFold(accounts[i].Username, args[0]) || strings.EqualFold(accounts[i].Email, args[0]) {
					target = &accounts[i]
					break
				}
			}
			if target == nil {
				return fmt.Errorf("account '%s' not found", args[0])
			}
		} else {
			target, err = SelectAccount(accounts, "Select account for PAT/token:", 0)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}

		token, _ := cmd.Flags().GetString("token")
		if token == "" {
			token, err = InputPassword(fmt.Sprintf("Enter PAT/token for %s (%s):", target.Name, target.Provider), true)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}

		if err := services.StorePAT(db, ctx, user.ID, target.ID, target.Provider, target.Username, token, "pat"); err != nil {
			return err
		}
		fmt.Printf("✅ Encrypted token stored for %s (%s) — %s\n", target.Name, target.Username, services.MaskPAT(token))
		return nil
	},
}

var accountCredentialRemoveCmd = &cobra.Command{
	Use:   "remove [account-name]",
	Short: "Remove stored encrypted token for an account",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		accounts, err := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)
		if err != nil || len(accounts) == 0 {
			return fmt.Errorf("no accounts configured")
		}
		var target *models.Account
		if len(args) > 0 {
			for i := range accounts {
				if strings.EqualFold(accounts[i].Name, args[0]) {
					target = &accounts[i]
					break
				}
			}
		} else {
			target, err = SelectAccount(accounts, "Select account to remove stored token from:", 0)
			if err != nil {
				return err
			}
		}
		if target == nil {
			return fmt.Errorf("account not found")
		}
		if err := services.DeletePAT(db, ctx, target.ID); err != nil {
			return err
		}
		fmt.Printf("✅ Removed stored credential for %s\n", target.Name)
		return nil
	},
}

var accountCredentialStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show stored HTTPS token status for all accounts",
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		accounts, err := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(accounts))
		for _, a := range accounts {
			ids = append(ids, a.ID)
		}
		hasPAT := services.HasPATMap(db, ctx, ids)
		fmt.Println("\n🔐 Account HTTPS Credential Vault Status:")
		for _, acc := range accounts {
			status := "not stored"
			if hasPAT[acc.ID] {
				if tok, e := services.GetPAT(db, ctx, acc.ID); e == nil {
					status = "stored (" + services.MaskPAT(tok) + ")"
				} else {
					status = "stored (locked)"
				}
			}
			fmt.Printf("  • %-18s %-15s %s\n", acc.Name, acc.Provider, status)
		}
		return nil
	},
}

var accountImportCmd = &cobra.Command{
	Use:   "import",
	Short: "Discover and import existing Git accounts and SSH keys on this PC",
	Long: `Scans global/local Git configs, includeIf profiles, GitHub CLI (gh), Credential Manager,
and ~/.ssh public keys to import any new identities cleanly into your vault.`,
	RunE: runAccountImport,
}

var importCmd = &cobra.Command{
	Use:   "import",
	Short: "Discover and import existing Git accounts and SSH keys on this PC",
	RunE:  runAccountImport,
}

func runAccountImport(_ *cobra.Command, _ []string) error {
	db, err := initDB()
	if err != nil {
		return err
	}
	ctx := context.Background()
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		return err
	}
	discovered, err := services.ImportGitAccounts(user.ID)
	if err != nil {
		return err
	}
	accRepo := repository.NewAccountRepository(db)
	patRepo := repository.NewPatternRepository(db)
	existing, _ := accRepo.FindByUserID(ctx, user.ID)
	seenEmail := make(map[string]bool)
	for _, a := range existing {
		seenEmail[strings.ToLower(strings.TrimSpace(a.Email))] = true
	}

	imported := 0
	for _, acc := range discovered {
		key := strings.ToLower(strings.TrimSpace(acc.Email))
		if key == "" || seenEmail[key] {
			continue
		}
		seenEmail[key] = true
		acc.UserID = user.ID
		acc.IsActive = true
		if err := accRepo.Create(ctx, &acc); err == nil {
			imported++
			fmt.Printf("  + Imported %s <%s> [%s]\n", acc.Name, acc.Email, acc.Provider)
			if acc.Username != "" {
				_ = patRepo.Create(ctx, &models.Pattern{
					AccountID:   acc.ID,
					PatternType: models.PatternTypeOrg,
					Pattern:     strings.ToLower(acc.Username),
					Priority:    8,
					IsEnabled:   true,
				})
			}
		}
	}

	keysImported := 0
	if sshKeys, kErr := services.DiscoverSSHKeys(); kErr == nil {
		sshRepo := repository.NewSSHKeyRepository(db)
		existingKeys, _ := sshRepo.FindByUserID(ctx, user.ID)
		seenFP := make(map[string]bool)
		seenKeyNames := make(map[string]bool)
		for _, k := range existingKeys {
			if k.Fingerprint != "" {
				seenFP[k.Fingerprint] = true
			}
			seenKeyNames[strings.ToLower(k.Name)] = true
		}
		for _, k := range sshKeys {
			if services.ValidateSSHKeyName(k.Name) != nil {
				continue
			}
			if (k.Fingerprint != "" && seenFP[k.Fingerprint]) || seenKeyNames[strings.ToLower(k.Name)] {
				continue
			}
			k.UserID = user.ID
			k.EncryptedPrivateKey = "imported-public-only"
			if sshRepo.Create(ctx, &k) == nil {
				keysImported++
			}
		}
	}

	fmt.Printf("\n✅ Import complete: %d new account(s), %d new SSH key(s) added.\n", imported, keysImported)
	return nil
}
