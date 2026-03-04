package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/spf13/cobra"
)

// initCmd represents the init command for the standalone CLI (`gitm init`)
// It mirrors the behavior of the richer CLI in the unified GitMultiverse.exe,
// so users always get the same experience.
var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize a new Git repository with a selected identity",
	Long: `Initialize a new Git repository and interactively select which GitMultiverse
account to use for the local Git configuration (user.name / user.email).

Examples:
  gitm init
  gitm init .`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		// Get / create guest user
		userRepo := repository.NewUserRepository(db)
		user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
		if err != nil {
			return fmt.Errorf("no user found. please add an account first (gitm account add)")
		}

		// Get accounts for that user
		accountRepo := repository.NewAccountRepository(db)
		accounts, err := accountRepo.FindByUserID(context.Background(), user.ID)
		if err != nil {
			return fmt.Errorf("failed to list accounts: %w", err)
		}

		if len(accounts) == 0 {
			return fmt.Errorf("no accounts configured. use 'gitm account add' first")
		}

		// Interactive selection
		fmt.Println()
		fmt.Println("🚀 Initialize repo with identity")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		for i, acc := range accounts {
			defaultMark := ""
			if acc.IsDefault {
				defaultMark = " (default)"
			}
			fmt.Printf("  [%d] %s <%s>%s\n", i+1, acc.Name, acc.Email, defaultMark)
		}
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Print("  Choose [1]: ")

		var choice int
		_, _ = fmt.Scanln(&choice)
		if choice < 1 || choice > len(accounts) {
			choice = 1
		}
		selectedAcc := accounts[choice-1]

		// Determine target path (optional arg)
		targetPath := "."
		if len(args) >= 1 && strings.TrimSpace(args[0]) != "" {
			targetPath = args[0]
		}

		// Run `git init`
		fmt.Println()
		fmt.Printf("  Initializing '%s' with %s...\n", targetPath, selectedAcc.Name)
		gitInit := exec.Command("git", "init", targetPath)
		gitInit.Stdout = os.Stdout
		gitInit.Stderr = os.Stderr
		if err := gitInit.Run(); err != nil {
			return fmt.Errorf("git init failed: %w", err)
		}

		// Configure local identity in that repo
		fmt.Println("  Configuring local identity...")

		cfgEmail := exec.Command("git", "-C", targetPath, "config", "user.email", selectedAcc.Email)
		if err := cfgEmail.Run(); err != nil {
			return fmt.Errorf("failed to set user.email: %w", err)
		}

		cfgName := exec.Command("git", "-C", targetPath, "config", "user.name", selectedAcc.Name)
		if err := cfgName.Run(); err != nil {
			return fmt.Errorf("failed to set user.name: %w", err)
		}

		fmt.Println()
		fmt.Println("✅ Repository initialized successfully!")
		fmt.Printf("   Path:     %s\n", targetPath)
		fmt.Printf("   Identity: %s <%s>\n", selectedAcc.Name, selectedAcc.Email)

		return nil
	},
}

func init() {
	RootCmd.AddCommand(initCmd)
}

