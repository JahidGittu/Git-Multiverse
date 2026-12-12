package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var patternCmd = &cobra.Command{
	Use:   "pattern",
	Short: "Manage URL/org/domain auto-detection patterns",
	Long: `Manage URL, org, domain, and regex patterns used by 'gitm clone' and 'gitm detect'
to automatically select the right Git account.`,
}

var patternListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all enabled URL detection patterns",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		accounts, _ := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)
		acctNames := make(map[uuid.UUID]string, len(accounts))
		for _, a := range accounts {
			acctNames[a.ID] = a.Name
		}

		patterns, err := repository.NewPatternRepository(db).FindAllEnabledByUserID(ctx, user.ID)
		if err != nil {
			return err
		}
		if len(patterns) == 0 {
			fmt.Println("No URL detection patterns configured yet.")
			return nil
		}
		for _, p := range patterns {
			owner := acctNames[p.AccountID]
			if owner == "" {
				owner = p.AccountID.String()[:8]
			}
			fmt.Printf("  [%s] %s  (type=%s priority=%d id=%s -> %s)\n",
				p.PatternType, p.Pattern, p.PatternType, p.Priority, p.ID.String(), owner)
		}
		return nil
	},
}

var patternAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a URL detection pattern for an account",
	RunE: func(cmd *cobra.Command, args []string) error {
		acctArg, _ := cmd.Flags().GetString("account")
		patType, _ := cmd.Flags().GetString("type")
		patVal, _ := cmd.Flags().GetString("pattern")
		priority, _ := cmd.Flags().GetInt("priority")

		if strings.TrimSpace(acctArg) == "" || strings.TrimSpace(patVal) == "" {
			return fmt.Errorf("--account and --pattern are required")
		}
		switch patType {
		case models.PatternTypeOrg, models.PatternTypeDomain, models.PatternTypeRegex, models.PatternTypePath:
		default:
			return fmt.Errorf("invalid pattern type %q (expected org, domain, regex, or path)", patType)
		}

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return err
		}
		ctx := context.Background()
		acc, err := resolveAccountByArg(ctx, db, acctArg)
		if err != nil {
			return err
		}

		p := &models.Pattern{
			AccountID:   acc.ID,
			PatternType: patType,
			Pattern:     strings.TrimSpace(patVal),
			Priority:    priority,
			IsEnabled:   true,
		}
		if err := repository.NewPatternRepository(db).Create(ctx, p); err != nil {
			return err
		}
		fmt.Printf("✅ Added pattern [%s] %s -> %s (id=%s)\n", p.PatternType, p.Pattern, acc.Name, p.ID.String())
		return nil
	},
}

var patternRemoveCmd = &cobra.Command{
	Use:   "remove",
	Short: "Remove a URL detection pattern by ID",
	RunE: func(cmd *cobra.Command, args []string) error {
		idStr, _ := cmd.Flags().GetString("id")
		if idStr == "" && len(args) > 0 {
			idStr = args[0]
		}
		uid, err := uuid.Parse(strings.TrimSpace(idStr))
		if err != nil {
			return fmt.Errorf("valid pattern UUID is required (--id)")
		}
		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return err
		}
		if err := repository.NewPatternRepository(db).Delete(context.Background(), uid); err != nil {
			return err
		}
		fmt.Printf("✅ Removed pattern %s\n", uid.String())
		return nil
	},
}

func init() {
	patternAddCmd.Flags().String("account", "", "Target account name or email")
	patternAddCmd.Flags().String("type", models.PatternTypeOrg, "Pattern type (org, domain, regex, path)")
	patternAddCmd.Flags().String("pattern", "", "Pattern expression or org/domain name")
	patternAddCmd.Flags().Int("priority", 8, "Rule priority (1-10)")

	patternRemoveCmd.Flags().String("id", "", "Pattern UUID to delete")

	patternCmd.AddCommand(patternListCmd, patternAddCmd, patternRemoveCmd)
	RootCmd.AddCommand(patternCmd)
}
