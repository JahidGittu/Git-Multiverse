package cmd

import (
	"context"
	"fmt"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var useCmd = &cobra.Command{
	Use:   "use <account-name>",
	Short: "Switch your active Git identity",
	Long: `Switch your entire Git identity in one command.
Sets user.name, user.email, loads the SSH key into ssh-agent,
and configures GPG signing if set up.

Examples:
  gitm use work              # switch in current repo
  gitm use personal --global # switch globally
  gitm use work --dir ~/projects/company`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		accountName := args[0]
		global, _ := cmd.Flags().GetBool("global")
		dir, _ := cmd.Flags().GetString("dir")

		scope := services.ScopeLocal
		if global {
			scope = services.ScopeGlobal
		} else if dir != "" {
			scope = services.ScopeDir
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

		result, err := services.SwitchProfile(db, context.Background(), user.ID, accountName, scope, dir)
		if err != nil {
			return err
		}

		fmt.Printf("Switched to: %s <%s>\n", result.Account, result.Email)
		fmt.Printf("Scope: %s\n", result.Scope)
		if result.SSHKey != "" {
			fmt.Printf("SSH Key: %s (loaded into agent)\n", result.SSHKey)
		}
		if result.GPGKey != "" {
			fmt.Printf("GPG Key: %s (signing enabled)\n", result.GPGKey)
		}
		if result.Directory != "" {
			fmt.Printf("Directory: %s\n", result.Directory)
		}
		return nil
	},
}

func init() {
	useCmd.Flags().Bool("global", false, "Apply identity globally")
	useCmd.Flags().String("dir", "", "Apply identity to a specific directory")
	RootCmd.AddCommand(useCmd)
}
