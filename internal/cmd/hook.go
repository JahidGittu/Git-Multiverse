package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

const preCommitHookScript = `#!/bin/sh
# GitMultiverse Pre-Commit Identity Validator
# Ensures you're committing with the correct Git identity

CONFIGURED_EMAIL=$(git config user.email)
CONFIGURED_NAME=$(git config user.name)

if [ -z "$CONFIGURED_EMAIL" ]; then
    echo ""
    echo "  [GitMultiverse] ERROR: No Git identity configured for this repository."
    echo "  Run: gitm detect $(git config --get remote.origin.url)"
    echo ""
    exit 1
fi

REMOTE_URL=$(git config --get remote.origin.url 2>/dev/null)
if [ -n "$REMOTE_URL" ]; then
    DETECTED=$(gitm detect "$REMOTE_URL" --format email 2>/dev/null)
    if [ -n "$DETECTED" ] && [ "$DETECTED" != "$CONFIGURED_EMAIL" ]; then
        echo ""
        echo "  [GitMultiverse] WARNING: Identity mismatch detected!"
        echo "  Current:  $CONFIGURED_NAME <$CONFIGURED_EMAIL>"
        echo "  Expected: $DETECTED"
        echo ""
        echo "  To fix, run: gitm detect $REMOTE_URL"
        echo "  To force commit: git commit --no-verify"
        echo ""
        exit 1
    fi
fi
`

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
			return installGlobalHook()
		}

		if repoPath == "" {
			repoPath = "."
		}
		return installRepoHook(repoPath)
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
			return removeGlobalHook()
		}
		if repoPath == "" {
			repoPath = "."
		}
		return removeRepoHook(repoPath)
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

		// Check global hook
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("failed to get home directory: %w", err)
		}
		globalHook := filepath.Join(home, ".config", "git", "hooks", "pre-commit")
		if fileContainsGitMultiverse(globalHook) {
			fmt.Println("\nGlobal pre-commit hook: installed")
		} else {
			fmt.Println("\nGlobal pre-commit hook: not installed")
		}

		return nil
	},
}

func installGlobalHook() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	hooksDir := filepath.Join(home, ".config", "git", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		return fmt.Errorf("failed to create hooks directory: %w", err)
	}

	// Set core.hooksPath
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := os.WriteFile(hookPath, []byte(preCommitHookScript), 0755); err != nil {
		return fmt.Errorf("failed to write hook: %w", err)
	}

	fmt.Printf("Pre-commit hook installed globally at: %s\n", hookPath)
	fmt.Println("Note: Set 'git config --global core.hooksPath ~/.config/git/hooks' to activate.")
	return nil
}

func installRepoHook(repoPath string) error {
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		return err
	}

	hooksDir := filepath.Join(absPath, ".git", "hooks")
	if _, err := os.Stat(hooksDir); os.IsNotExist(err) {
		return fmt.Errorf("not a git repository: %s", absPath)
	}

	hookPath := filepath.Join(hooksDir, "pre-commit")

	// Check if hook already exists
	if data, err := os.ReadFile(hookPath); err == nil {
		if strings.Contains(string(data), "GitMultiverse") {
			fmt.Println("Hook already installed.")
			return nil
		}
		// Append to existing hook
		combined := string(data) + "\n" + preCommitHookScript
		if err := os.WriteFile(hookPath, []byte(combined), 0755); err != nil {
			return fmt.Errorf("failed to update hook: %w", err)
		}
		fmt.Printf("GitMultiverse hook appended to existing pre-commit hook at: %s\n", hookPath)
		return nil
	}

	if err := os.WriteFile(hookPath, []byte(preCommitHookScript), 0755); err != nil {
		return fmt.Errorf("failed to write hook: %w", err)
	}

	fmt.Printf("Pre-commit hook installed at: %s\n", hookPath)
	return nil
}

func removeGlobalHook() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get home directory: %w", err)
	}
	hookPath := filepath.Join(home, ".config", "git", "hooks", "pre-commit")
	if removeErr := os.Remove(hookPath); removeErr != nil {
		if os.IsNotExist(removeErr) {
			fmt.Println("No global hook found.")
			return nil
		}
		return removeErr
	}
	fmt.Println("Global pre-commit hook removed.")
	return nil
}

func removeRepoHook(repoPath string) error {
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		return fmt.Errorf("failed to resolve path: %w", err)
	}
	hookPath := filepath.Join(absPath, ".git", "hooks", "pre-commit")

	data, err := os.ReadFile(hookPath)
	if err != nil {
		fmt.Println("No pre-commit hook found.")
		return nil
	}

	if !strings.Contains(string(data), "GitMultiverse") {
		fmt.Println("No GitMultiverse hook found in this repository.")
		return nil
	}

	if err := os.Remove(hookPath); err != nil {
		return err
	}
	fmt.Println("Pre-commit hook removed.")
	return nil
}

func fileContainsGitMultiverse(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "GitMultiverse")
}

func init() {
	hookInstallCmd.Flags().Bool("global", false, "Install hook globally")
	hookInstallCmd.Flags().String("repo", "", "Repository path")
	hookRemoveCmd.Flags().Bool("global", false, "Remove global hook")
	hookRemoveCmd.Flags().String("repo", "", "Repository path")

	hookCmd.AddCommand(hookInstallCmd, hookRemoveCmd, hookStatusCmd)
	RootCmd.AddCommand(hookCmd)

	RootCmd.AddCommand(&cobra.Command{
		Use:     "remove-user",
		Aliases: []string{"rm-user"},
		Short: "Completely remove Git accounts from this device (never touches repos/projects)",
		Long: `Removes ALL Git account data managed by GitMultiverse from your device:
  - Account identity profiles from database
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
			fmt.Println()
			fmt.Println("🗑️  GitMultiverse Complete Account Removal")
			fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			fmt.Println()
			fmt.Println("  WILL REMOVE from this device:")
			fmt.Println("    • Account identity profiles (database)")
			fmt.Println("    • SSH keys (database + ~/.ssh/)")
			fmt.Println("    • Global .gitconfig (user.name, user.email)")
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
			fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			fmt.Print("  Type 'DELETE' to confirm (or Enter to cancel): ")

			var confirm string
			_, _ = fmt.Scanln(&confirm)
			if confirm != "DELETE" {
				fmt.Println()
				fmt.Println("  Cancelled. No data was removed.")
				return nil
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

			fmt.Println()
			fmt.Println("✅ Done. All Git accounts removed from this device.")
			fmt.Println("   Your repositories and project files are untouched.")
			return nil
		},
	})
}
