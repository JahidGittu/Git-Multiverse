package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var ruleCmd = &cobra.Command{
	Use:   "rule",
	Short: "Manage directory-based identity rules",
	Long: `Automatically apply the right Git identity based on directory.
Uses git's native includeIf to switch identity per folder.

Run without subcommand for interactive menu (↑↓ arrow keys).
Examples:
  gitm rule add --dir ~/work --account work-github
  gitm rule add --dir ~/personal --account personal
  gitm rule list
  gitm rule remove --dir ~/work`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("\n  📁 Directory Rules (↑↓ select, Enter to run)")
		idx, err := SelectOption("What would you like to do?", []string{
			"Add a rule",
			"List all rules",
			"Remove a rule",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{ruleAddCmd, ruleListCmd, ruleRemoveCmd}
		return children[idx].RunE(children[idx], nil)
	},
}

var ruleAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a directory identity rule",
	Long:  "Add a directory-based identity rule. Run without flags for interactive mode (arrow keys, prompts).",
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

		if len(accounts) == 0 {
			return fmt.Errorf("no accounts. Add one with: gitm account add")
		}

		// Interactive mode when flags omitted
		if dir == "" || accountName == "" {
			wd, wdErr := os.Getwd()
			if wdErr != nil {
				wd = "."
			}
			var dErr error
			if dir == "" {
				dir, dErr = InputString("Directory path (e.g. ~/work, ~/projects):", wd, true)
				if dErr != nil {
					if IsInterrupt(dErr) {
						fmt.Println("\n  Cancelled.")
						return nil
					}
					return dErr
				}
			}
			if accountName == "" {
				acc, aErr := SelectAccount(accounts, "Select account for this directory:", 0)
				if aErr != nil {
					if IsInterrupt(aErr) {
						fmt.Println("\n  Cancelled.")
						return nil
					}
					return aErr
				}
				accountName = acc.Name
			}
		} else {
			// Validate account exists
			var found bool
			for _, acc := range accounts {
				if acc.Name == accountName || acc.Email == accountName {
					accountName = acc.Name
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("account '%s' not found", accountName)
			}
		}

		var acc *models.Account
		for i := range accounts {
			if accounts[i].Name == accountName || accounts[i].Email == accountName {
				acc = &accounts[i]
				break
			}
		}
		if acc == nil {
			return fmt.Errorf("account '%s' not found", accountName)
		}
		// Preload SSHKey so `gitm rule add` produces the exact same profile config as `gitm init`/`use`/`clone` (P1-6).
		var fullAcc models.Account
		if db.WithContext(context.Background()).Preload("SSHKey").Where("id = ?", acc.ID).First(&fullAcc).Error == nil {
			acc = &fullAcc
		}

		if err := services.AddDirectoryRuleForAccount(dir, acc); err != nil {
			return err
		}
		fmt.Printf("✅ Rule added: %s → %s (%s <%s>)\n", dir, acc.Name, acc.AuthorName(), acc.Email)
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
			missingTag := ""
			if !r.Exists {
				missingTag = " [MISSING]"
			}
			fmt.Printf("  %s%s\n", r.Directory, missingTag)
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
	Long:  "Remove a directory rule. Run without --dir for interactive selection.",
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, _ := cmd.Flags().GetString("dir")

		if dir == "" {
			rules, err := services.ListDirectoryRules()
			if err != nil || len(rules) == 0 {
				return fmt.Errorf("no directory rules to remove")
			}
			options := make([]string, len(rules))
			for i, r := range rules {
				options[i] = fmt.Sprintf("%s → %s", r.Directory, r.AccountName)
			}
			idx, err := SelectOption("Select rule to remove:", options, 0)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			dir = rules[idx].Directory
		}

		if err := services.RemoveDirectoryRule(dir); err != nil {
			return err
		}
		fmt.Printf("✅ Rule removed for: %s\n", dir)
		return nil
	},
}

func init() {
	ruleAddCmd.Flags().String("dir", "", "Directory path (omit for interactive)")
	ruleAddCmd.Flags().String("account", "", "Account name (omit for interactive)")

	ruleRemoveCmd.Flags().String("dir", "", "Directory path to remove (omit for interactive)")

	rulePruneCmd.Flags().Bool("dry-run", false, "Only show rules pointing to missing directories without deleting")
	rulePruneCmd.Flags().BoolP("yes", "y", false, "Prune stale directory rules without confirmation")

	ruleCmd.AddCommand(ruleAddCmd, ruleListCmd, ruleRemoveCmd, rulePruneCmd)
	RootCmd.AddCommand(ruleCmd)
}

var rulePruneCmd = &cobra.Command{
	Use:   "prune",
	Short: "Remove directory rules whose folders no longer exist",
	RunE: func(cmd *cobra.Command, args []string) error {
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		yesFlag, _ := cmd.Flags().GetBool("yes")
		rules, err := services.ListDirectoryRules()
		if err != nil {
			return err
		}
		var stale []services.DirectoryRule
		for _, r := range rules {
			if st, sErr := os.Stat(r.Directory); sErr != nil || !st.IsDir() {
				stale = append(stale, r)
			}
		}
		if len(stale) == 0 {
			fmt.Println("✅ All directory rules point to existing folders.")
			return nil
		}
		fmt.Printf("Found %d stale directory rule(s):\n", len(stale))
		for _, r := range stale {
			fmt.Printf("  - %s (account: %s)\n", r.Directory, r.AccountName)
		}
		if dryRun {
			return nil
		}
		if !yesFlag {
			ok, cErr := Confirm(fmt.Sprintf("Remove %d stale rule(s)?", len(stale)), true)
			if cErr != nil || !ok {
				fmt.Println("Cancelled.")
				return nil
			}
		}
		removed := 0
		for _, r := range stale {
			if err := services.RemoveDirectoryRule(r.Directory); err == nil {
				removed++
			}
		}
		fmt.Printf("✅ Pruned %d stale directory rule(s).\n", removed)
		return nil
	},
}
