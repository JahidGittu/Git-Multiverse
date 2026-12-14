package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var backupCmd = &cobra.Command{
	Use:   "backup",
	Short: "Export all accounts, patterns, and settings",
	Long: `Create a backup of all GitMultiverse data for migration or safekeeping.

Examples:
  gitm backup --output ~/gitmultiverse-backup.json
  gitm backup --include-keys --password "mypassword" --output ~/backup.enc`,
	RunE: func(cmd *cobra.Command, args []string) error {
		output, _ := cmd.Flags().GetString("output")
		password, _ := cmd.Flags().GetString("password")
		includeKeys, _ := cmd.Flags().GetBool("include-keys")
		withoutTokens, _ := cmd.Flags().GetBool("without-tokens")

		if includeKeys && password == "" {
			var err error
			password, err = InputPassword("Encryption password (required for keys/tokens):", true)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}

		// Default backup goes to config dir (safer than current directory)
		if output == "" || output == "gitmultiverse-backup.json" {
			output = filepath.Join(getConfigDir(), "gitmultiverse-backup.json")
		}

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return err
		}

		userRepo := repository.NewUserRepository(db)
		user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
		if err != nil {
			return err
		}

		// R6: Never silently drop HTTPS PATs when --include-keys is omitted.
		if !includeKeys {
			if excluded := services.ListAccountsWithStoredPATs(db, context.Background(), user.ID); len(excluded) > 0 && !withoutTokens {
				return fmt.Errorf("backup would omit stored HTTPS tokens for %d account(s) [%s] (pass --include-keys --password <pw> to include them, or --without-tokens explicitly)", len(excluded), strings.Join(excluded, ", "))
			}
		}

		backup, err := services.CreateBackup(db, context.Background(), user.ID, includeKeys)
		if err != nil {
			return err
		}

		if err := services.SaveBackup(backup, output, password); err != nil {
			return err
		}

		// R6: Post-backup verify step (re-read and decrypt header/contents)
		verified, vErr := services.LoadBackup(output, password)
		if vErr != nil {
			return fmt.Errorf("backup verification failed: %w", vErr)
		}

		fmt.Printf("Backup saved & verified: %s\n", output)
		fmt.Printf("  Accounts: %d\n", len(verified.Accounts))
		fmt.Printf("  Patterns: %d\n", len(verified.Patterns))
		fmt.Printf("  Rules:    %d\n", len(verified.Rules))
		if includeKeys {
			fmt.Printf("  Tokens:   %d\n", len(verified.Credentials))
			fmt.Printf("  SSH Keys: %d\n", len(verified.SSHKeys))
			if verified.EnvVaultIdentity != "" {
				fmt.Println("  Env Vault Identity: included (post-quantum)")
			}
		}
		if password != "" {
			fmt.Println("  Encrypted: yes (Argon2id GMV4)")
		}
		return nil
	},
}

var restoreCmd = &cobra.Command{
	Use:   "restore",
	Short: "Import accounts and settings from a backup",
	Long: `Restore GitMultiverse data from a previous backup file.

Examples:
  gitm restore --input ~/gitmultiverse-backup.json
  gitm restore --input ~/backup.enc --password "mypassword"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		input, _ := cmd.Flags().GetString("input")
		password, _ := cmd.Flags().GetString("password")

		if input == "" {
			var err error
			input, err = InputString("Backup file path (e.g. ~/gitmultiverse-backup.json):", "", true)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return err
		}

		userRepo := repository.NewUserRepository(db)
		user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
		if err != nil {
			return err
		}

		force, _ := cmd.Flags().GetBool("force")
		if !force {
			ok, err := Confirm("Restore will merge or overwrite existing accounts. Continue?", false)
			if err != nil || !ok {
				fmt.Println("Restore cancelled.")
				return nil
			}
		}

		backup, err := services.LoadBackup(input, password)
		if err != nil && password == "" {
			// Prompt masked password if backup appears encrypted
			if pw, pErr := InputPassword("Backup appears encrypted. Enter decryption password:", true); pErr == nil {
				backup, err = services.LoadBackup(input, pw)
			}
		}
		if err != nil {
			return err
		}

		if err := services.RestoreBackup(db, context.Background(), user.ID, backup); err != nil {
			return err
		}

		fmt.Printf("Restore complete from: %s\n", input)
		fmt.Printf("  Accounts: %d\n", len(backup.Accounts))
		fmt.Printf("  Patterns: %d\n", len(backup.Patterns))
		fmt.Printf("  Rules:    %d\n", len(backup.Rules))
		if len(backup.SSHKeys) > 0 {
			fmt.Printf("  SSH Keys: %d\n", len(backup.SSHKeys))
		}
		return nil
	},
}

func init() {
	backupCmd.Flags().String("output", "gitmultiverse-backup.json", "Output file path")
	backupCmd.Flags().String("password", "", "Encrypt backup with password")
	backupCmd.Flags().Bool("include-keys", false, "Include SSH keys, HTTPS tokens, and .env vault identity (requires --password)")
	backupCmd.Flags().Bool("without-tokens", false, "Explicitly confirm omitting stored HTTPS tokens when --include-keys is false")

	restoreCmd.Flags().String("input", "", "Input backup file path (omit for interactive)")
	restoreCmd.Flags().String("password", "", "Decrypt backup with password")
	restoreCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	RootCmd.AddCommand(backupCmd, restoreCmd)
}
