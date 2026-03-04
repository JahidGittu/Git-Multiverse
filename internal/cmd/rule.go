package cmd

import (
	"context"
	"fmt"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var ruleCmd = &cobra.Command{
	Use:   "rule",
	Short: "Manage directory-based identity rules",
	Long: `Automatically apply the right Git identity based on directory.
Uses git's native includeIf to switch identity per folder.

Examples:
  gitm rule add --dir ~/work --account work-github
  gitm rule add --dir ~/personal --account personal
  gitm rule list
  gitm rule remove --dir ~/work`,
}

var ruleAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a directory identity rule",
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, _ := cmd.Flags().GetString("dir")
		accountName, _ := cmd.Flags().GetString("account")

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

		accountRepo := repository.NewAccountRepository(db)
		accounts, err := accountRepo.FindByUserID(context.Background(), user.ID)
		if err != nil {
			return err
		}

		var found bool
		for _, acc := range accounts {
			if acc.Name == accountName || acc.Email == accountName {
				if err := services.AddDirectoryRule(dir, acc.Name, acc.Email, acc.Name); err != nil {
					return err
				}
				fmt.Printf("Rule added: %s -> %s <%s>\n", dir, acc.Name, acc.Email)
				found = true
				break
			}
		}

		if !found {
			return fmt.Errorf("account '%s' not found", accountName)
		}
		return nil
	},
}

var ruleListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all directory identity rules",
	RunE: func(cmd *cobra.Command, args []string) error {
		rules, err := services.ListDirectoryRules()
		if err != nil {
			return err
		}

		if len(rules) == 0 {
			fmt.Println("No directory rules configured.")
			fmt.Println("Add one with: gitm rule add --dir ~/work --account work-github")
			return nil
		}

		fmt.Println("Directory Identity Rules:")
		fmt.Println()
		for _, r := range rules {
			fmt.Printf("  %s\n", r.Directory)
			fmt.Printf("    Account: %s\n", r.AccountName)
			if r.Email != "" {
				fmt.Printf("    Email:   %s\n", r.Email)
			}
			fmt.Println()
		}
		return nil
	},
}

var ruleRemoveCmd = &cobra.Command{
	Use:   "remove",
	Short: "Remove a directory identity rule",
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, _ := cmd.Flags().GetString("dir")
		if err := services.RemoveDirectoryRule(dir); err != nil {
			return err
		}
		fmt.Printf("Rule removed for: %s\n", dir)
		return nil
	},
}

func init() {
	ruleAddCmd.Flags().String("dir", "", "Directory path (required)")
	ruleAddCmd.Flags().String("account", "", "Account name (required)")
	_ = ruleAddCmd.MarkFlagRequired("dir")
	_ = ruleAddCmd.MarkFlagRequired("account")

	ruleRemoveCmd.Flags().String("dir", "", "Directory path to remove rule for")
	_ = ruleRemoveCmd.MarkFlagRequired("dir")

	ruleCmd.AddCommand(ruleAddCmd, ruleListCmd, ruleRemoveCmd)
	RootCmd.AddCommand(ruleCmd)
}
