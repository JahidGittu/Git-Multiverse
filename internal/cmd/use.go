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
	Use:     "use [account-name]",
	Aliases: []string{"switch"},
	Short:   "Switch your active Git identity and transport credentials",
	Long: `Switch your entire Git identity and HTTPS/SSH transport binding in one command.
Sets user.name (author display name), user.email, credential.namespace,
credential.username, registers !gitm credential helper (if a token is stored),
isolates SSH Host config, and configures commit signing if set up.

Run without account name for interactive selection (arrow keys).
Examples:
  gitm use work              # switch in current repo
  gitm switch personal       # alias for 'gitm use'
  gitm use personal --global # switch globally
  gitm use work --dir ~/work # register directory includeIf rule`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var accountName string
		if len(args) > 0 {
			accountName = args[0]
		}
		global, _ := cmd.Flags().GetBool("global")
		dir, _ := cmd.Flags().GetString("dir")
		scopeFlag, _ := cmd.Flags().GetString("scope")

		scope := services.ScopeLocal
		switch scopeFlag {
		case "global":
			scope = services.ScopeGlobal
		case "dir":
			scope = services.ScopeDir
		case "local", "":
			if global {
				scope = services.ScopeGlobal
			} else if dir != "" {
				scope = services.ScopeDir
			}
		default:
			return fmt.Errorf("invalid --scope %q (use local, global, or dir)", scopeFlag)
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

		if accountName == "" {
			accountRepo := repository.NewAccountRepository(db)
			accounts, err := accountRepo.FindByUserID(context.Background(), user.ID)
			if err != nil || len(accounts) == 0 {
				return fmt.Errorf("no accounts. Add one with: gitm account add")
			}
			acc, err := SelectAccount(accounts, "Select account to use:", 0)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			accountName = acc.Name
		}

		result, err := services.SwitchProfile(db, context.Background(), user.ID, accountName, scope, dir)
		if err != nil {
			return err
		}

		fmt.Printf("\n✅ Switched to: %s (%s <%s>)\n", result.Account, result.DisplayName, result.Email)
		fmt.Printf("   Scope:   %s\n", result.Scope)
		if result.SSHKey != "" {
			fmt.Printf("   SSH Key: %s", result.SSHKey)
			if result.SSHHostAlias != "" {
				fmt.Printf(" (Host alias: %s)", result.SSHHostAlias)
			}
			fmt.Println()
		}
		if result.CredentialHelper {
			fmt.Println("   HTTPS:   !gitm credential helper bound (scoped by namespace & path)")
		} else if !result.HasStoredToken {
			fmt.Println("   HTTPS:   (no stored PAT/OAuth token yet — run 'gitm account credential set' for 403-free HTTPS push)")
		}
		if result.GPGKey != "" {
			fmt.Printf("   GPG Key: %s (signing enabled)\n", result.GPGKey)
		}
		if result.Directory != "" {
			fmt.Printf("   Path:    %s\n", result.Directory)
		}
		for _, w := range result.Warnings {
			fmt.Printf("   ⚠ %s\n", w)
		}
		return nil
	},
}

func init() {
	useCmd.Flags().Bool("global", false, "Apply identity globally")
	useCmd.Flags().String("dir", "", "Target directory (creates includeIf rule when combined with --scope dir or without local repo)")
	useCmd.Flags().String("scope", "", "Scope: local, global, or dir")
	RootCmd.AddCommand(useCmd)
}
