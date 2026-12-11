package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init [path]",
	Short: "Initialize a new Git repository with a bound identity and credential scope",
	Long: `Initialize a new Git repository, guard against initializing inside asset subfolders
(such as images/ or assets/), and bind the chosen GitMultiverse profile (user.name,
user.email, credential.namespace, credential.username).

Examples:
  gitm init
  gitm init .`,
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		userRepo := repository.NewUserRepository(db)
		user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
		if err != nil {
			return fmt.Errorf("no user found. please add an account first (gitm account add)")
		}

		accountRepo := repository.NewAccountRepository(db)
		accounts, err := accountRepo.FindByUserID(context.Background(), user.ID)
		if err != nil {
			return fmt.Errorf("failed to list accounts: %w", err)
		}
		if len(accounts) == 0 {
			return fmt.Errorf("no accounts configured. use 'gitm account add' first")
		}

		targetPath := "."
		if len(args) >= 1 && strings.TrimSpace(args[0]) != "" {
			targetPath = args[0]
		}
		absTarget, _ := filepath.Abs(targetPath)
		base := strings.ToLower(filepath.Base(absTarget))
		if base == "images" || base == "img" || base == "assets" || base == "css" || base == "js" || base == "static" {
			parent := filepath.Dir(absTarget)
			if _, statErr := os.Stat(filepath.Join(parent, ".git")); os.IsNotExist(statErr) {
				fmt.Printf("\n  ⚠️  Notice: '%s' looks like an asset subfolder of '%s'.\n", absTarget, parent)
				ok, cErr := Confirm(fmt.Sprintf("Initialize Git in parent folder '%s' instead?", parent), true)
				if cErr == nil && ok {
					targetPath = parent
				}
			}
		}

		defaultIdx := 0
		for i, acc := range accounts {
			if acc.IsDefault {
				defaultIdx = i
				break
			}
		}
		selectedAcc, err := SelectAccount(accounts, "Select account for this repository:", defaultIdx)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}

		fmt.Printf("\n  Initializing '%s' with %s (%s)...\n", targetPath, selectedAcc.Name, selectedAcc.AuthorName())
		gitInit := exec.Command("git", "init", targetPath)
		gitInit.Stdout = os.Stdout
		gitInit.Stderr = os.Stderr
		if err := gitInit.Run(); err != nil {
			return fmt.Errorf("git init failed: %w", err)
		}

		res, err := services.SwitchProfile(db, context.Background(), user.ID, selectedAcc.Name, services.ScopeLocal, targetPath)
		if err != nil {
			return fmt.Errorf("failed to bind local identity: %w", err)
		}

		fmt.Println("\n✅ Repository initialized & profile bound!")
		fmt.Printf("   Path:     %s\n", targetPath)
		fmt.Printf("   Identity: %s <%s>\n", res.DisplayName, res.Email)
		if res.CredentialHelper {
			fmt.Println("   HTTPS:    !gitm credential helper configured")
		}
		return nil
	},
}

func init() {
	RootCmd.AddCommand(initCmd)
}
