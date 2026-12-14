package cmd

import (
	"context"
	"fmt"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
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
			if err != nil {
				return err
			}
			if len(accounts) == 0 {
				if !IsInteractiveTTY() {
					return errNonInteractivePrompt("Select account to use")
				}
				acc, cErr := connectAccountInteractiveCLI(context.Background(), db, user, "", "")
				if cErr != nil {
					if IsInterrupt(cErr) {
						fmt.Println("\n  Cancelled.")
						return nil
					}
					return cErr
				}
				accountName = acc.Name
			} else {
				acc, addNew, selErr := SelectAccountOrAdd(accounts, "Select account to use:", 0)
				if selErr != nil {
					if IsInterrupt(selErr) {
						fmt.Println("\n  Cancelled.")
						return nil
					}
					return selErr
				}
				if addNew {
					acc, selErr = connectAccountInteractiveCLI(context.Background(), db, user, "", "")
					if selErr != nil {
						if IsInterrupt(selErr) {
							fmt.Println("\n  Cancelled.")
							return nil
						}
						return selErr
					}
				}
				accountName = acc.Name
			}
		}

		result, err := services.SwitchProfile(db, context.Background(), user.ID, accountName, scope, dir)
		if err != nil {
			return err
		}

		fmt.Println()
		uiSuccess(fmt.Sprintf("Switched to %s (%s <%s>)", uiBold(result.Account), result.DisplayName, result.Email))
		uiKV("Scope", result.Scope)
		if result.SSHKey != "" {
			sshVal := result.SSHKey
			if result.SSHHostAlias != "" {
				sshVal += fmt.Sprintf(" (Host alias: %s)", result.SSHHostAlias)
			}
			uiKV("SSH Key", sshVal)
		}
		if result.CredentialHelper {
			uiKV("HTTPS", "!gitm credential helper bound (scoped by namespace & path)")
		} else if !result.HasStoredToken {
			uiKV("HTTPS", "no saved token yet — run 'gitm auth login' for 403-free HTTPS push")
		}
		if result.GPGKey != "" {
			uiKV("GPG Key", result.GPGKey+" (signing enabled)")
		}
		if result.Directory != "" {
			uiKV("Path", result.Directory)
		}
		for _, w := range result.Warnings {
			uiWarn(w)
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
