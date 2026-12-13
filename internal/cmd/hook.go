package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var hookCmd = &cobra.Command{
	Use:   "hook",
	Short: "Manage Git pre-commit identity validation hooks",
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("\n  🪝 Pre-commit Hooks (↑↓ select, Enter to run)")
		idx, err := SelectOption("What would you like to do?", []string{
			"Install hook",
			"Remove hook",
			"Check hook status",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{hookInstallCmd, hookRemoveCmd, hookStatusCmd}
		return children[idx].RunE(children[idx], nil)
	},
}

var hookInstallCmd = &cobra.Command{
	Use:   "install [--global | --repo <path>]",
	Short: "Install pre-commit identity validation hook",
	RunE: func(cmd *cobra.Command, args []string) error {
		global, _ := cmd.Flags().GetBool("global")
		repoPath, _ := cmd.Flags().GetString("repo")

		if !global && repoPath == "" {
			idx, err := SelectOption("Install hook:", []string{"Current repository", "Globally (all repos)"}, 0)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			if idx == 1 {
				global = true
			}
		}

		if global {
			if err := services.InstallGlobalPreCommitHook(); err != nil {
				return err
			}
			fmt.Println("✅ Global pre-commit identity guard installed & core.hooksPath configured!")
			return nil
		}

		if repoPath == "" {
			repoPath = "."
		}
		if err := services.InstallRepoPreCommitHook(repoPath); err != nil {
			return err
		}
		fmt.Println("✅ Repository pre-commit identity guard installed!")
		return nil
	},
}

var hookRemoveCmd = &cobra.Command{
	Use:   "remove [--global | --repo <path>]",
	Short: "Remove pre-commit identity validation hook",
	RunE: func(cmd *cobra.Command, args []string) error {
		global, _ := cmd.Flags().GetBool("global")
		repoPath, _ := cmd.Flags().GetString("repo")

		if !global && repoPath == "" {
			idx, err := SelectOption("Remove hook from:", []string{"Current repository", "Global"}, 0)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			if idx == 1 {
				global = true
			}
		}

		if global {
			if err := services.RemoveGlobalPreCommitHook(); err != nil {
				return err
			}
			fmt.Println("✅ Global pre-commit identity guard removed.")
			return nil
		}
		if repoPath == "" {
			repoPath = "."
		}
		if err := services.RemoveRepoPreCommitHook(repoPath); err != nil {
			return err
		}
		fmt.Println("✅ Repository pre-commit identity guard removed.")
		return nil
	},
}

var hookStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Check if hook is installed",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return fmt.Errorf("database not available: %w", err)
		}
		userRepo := repository.NewUserRepository(db)
		user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
		if err != nil {
			return fmt.Errorf("failed to get user: %w", err)
		}
		accRepo := repository.NewAccountRepository(db)
		accounts, err := accRepo.FindByUserID(context.Background(), user.ID)
		if err != nil {
			return fmt.Errorf("failed to list accounts: %w", err)
		}

		fmt.Printf("Accounts configured: %d\n", len(accounts))
		for _, acc := range accounts {
			def := ""
			if acc.IsDefault {
				def = " (default)"
			}
			fmt.Printf("  • %s <%s> [%s]%s\n", acc.Name, acc.Email, acc.Provider, def)

			for _, p := range acc.Patterns {
				fmt.Printf("    → %s: %s\n", p.PatternType, p.Pattern)
			}
		}

		if services.IsGlobalHookInstalled() {
			fmt.Println("\nGlobal pre-commit hook: installed & active (core.hooksPath configured)")
		} else {
			fmt.Println("\nGlobal pre-commit hook: not active")
		}
		if services.IsRepoHookInstalled(".") {
			fmt.Println("Current repository hook: installed")
		} else {
			fmt.Println("Current repository hook: not installed")
		}
		return nil
	},
}

func init() {
	hookInstallCmd.Flags().Bool("global", false, "Install hook globally")
	hookInstallCmd.Flags().String("repo", "", "Repository path")
	hookRemoveCmd.Flags().Bool("global", false, "Remove global hook")
	hookRemoveCmd.Flags().String("repo", "", "Repository path")

	hookCmd.AddCommand(hookInstallCmd, hookRemoveCmd, hookStatusCmd)
	RootCmd.AddCommand(hookCmd)

	removeUserCmd := &cobra.Command{
		Use:     "remove-user",
		Aliases: []string{"rm-user"},
		Hidden:  true,
		Short:   "Completely remove Git accounts from this device (never touches repos/projects)",
		Long: `Removes ALL Git account data managed by GitMultiverse from your device:
  - Account identity profiles and encrypted tokens from database
  - SSH keys from database AND from ~/.ssh/ filesystem
  - Global .gitconfig user.name / user.email entries
  - Windows Credential Manager / macOS Keychain / Linux credential store entries
  - Detection patterns, clone history, audit logs, sessions
  - App config directory (~/.config/gitmultiverse/)

This NEVER deletes:
  - Your Git repositories or project files
  - Your code, commits, branches, or working trees
  - Repository-level .git/config files`,
		RunE: func(cmd *cobra.Command, args []string) error {
			yesFlag, _ := cmd.Flags().GetBool("yes")
			if !yesFlag {
				fmt.Println()
				fmt.Println("🗑️  GitMultiverse Complete Account Removal")
				fmt.Println(strings.Repeat("━", 44))
				fmt.Println()
				fmt.Println("  WILL REMOVE from this device:")
				fmt.Println("    • Account identity profiles & vault tokens (database)")
				fmt.Println("    • GitMultiverse-generated SSH keys (pre-existing user keys kept)")
				fmt.Println("    • Global .gitconfig (user.name, user.email) & managed rules/hooks")
				fmt.Println("    • Stored credentials (Credential Manager)")
				fmt.Println("    • Patterns, clone history, audit logs")
				fmt.Println("    • Sessions, team memberships")
				fmt.Println("    • App config (~/.config/gitmultiverse/)")
				fmt.Println()
				fmt.Println("  WILL NOT TOUCH:")
				fmt.Println("    ✓ Your Git repositories and project files")
				fmt.Println("    ✓ Your code, commits, branches")
				fmt.Println("    ✓ Repository-level .git/config")
				fmt.Println()
				fmt.Println(strings.Repeat("━", 44))
				fmt.Print("  Type 'DELETE' to confirm (or Enter to cancel): ")

				var confirm string
				_, _ = fmt.Scanln(&confirm)
				if confirm != "DELETE" {
					fmt.Println()
					fmt.Println("  Cancelled. No data was removed.")
					return nil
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

			fmt.Println()
			fmt.Println("  Removing all account data...")

			if err := services.RemoveUserCompletely(db, context.Background(), user.ID); err != nil {
				return fmt.Errorf("removal failed: %w", err)
			}
			if sqlDB, sErr := db.DB(); sErr == nil {
				_ = sqlDB.Close()
			}
			_ = services.CleanupGitMultiverseArtifacts()

			fmt.Println()
			fmt.Println("✅ Done. All Git accounts removed from this device.")
			fmt.Println("   Your repositories and project files are untouched.")
			return nil
		},
	}
	removeUserCmd.Flags().BoolP("yes", "y", false, "Skip interactive DELETE confirmation")
	RootCmd.AddCommand(removeUserCmd)
}
