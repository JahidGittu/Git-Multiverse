package cmd

import (
	"context"
	"fmt"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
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

		backup, err := services.CreateBackup(db, context.Background(), user.ID, includeKeys)
		if err != nil {
			return err
		}

		if err := services.SaveBackup(backup, output, password); err != nil {
			return err
		}

		fmt.Printf("Backup saved to: %s\n", output)
		fmt.Printf("  Accounts: %d\n", len(backup.Accounts))
		fmt.Printf("  Patterns: %d\n", len(backup.Patterns))
		fmt.Printf("  Rules:    %d\n", len(backup.Rules))
		if includeKeys {
			fmt.Printf("  SSH Keys: %d\n", len(backup.SSHKeys))
		}
		if password != "" {
			fmt.Println("  Encrypted: yes")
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

		backup, err := services.LoadBackup(input, password)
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
	backupCmd.Flags().Bool("include-keys", false, "Include SSH keys in backup (requires --password)")

	restoreCmd.Flags().String("input", "", "Input backup file path")
	restoreCmd.Flags().String("password", "", "Decrypt backup with password")
	_ = restoreCmd.MarkFlagRequired("input")

	RootCmd.AddCommand(backupCmd, restoreCmd)
}
