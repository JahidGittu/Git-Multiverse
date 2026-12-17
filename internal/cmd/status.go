package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show current Git identity, auth isolation, and system status",
	Long: `Display a comprehensive overview of the active Git identity, precedence scope
(local vs includeIf vs global), credential helper isolation, rules, and system health.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// P1-5: Fast-path reads .git/config & includeIf directly in Go (avoids 6+ redundant git subprocess spawns).
		fast := services.FastReadRepoIdentity(".")

		fmt.Println("GitMultiverse Status")
		fmt.Println("====================")
		fmt.Println()

		if fast.UserName != "" || fast.UserEmail != "" {
			fmt.Printf("  Identity:    %s <%s>\n", fast.UserName, fast.UserEmail)
		} else {
			fmt.Println("  Identity:    (not configured)")
		}
		if fast.Account != "" {
			fmt.Printf("  Account:     %s\n", fast.Account)
		}

		scopeLabel := fast.Scope
		if fast.OriginFile != "" {
			scopeLabel = fmt.Sprintf("%s (%s)", fast.Scope, fast.OriginFile)
		}
		fmt.Printf("  Scope:       %s\n", scopeLabel)

		helperStr := strings.Join(fast.CredHelpers, ", ")
		if helperStr == "" {
			helperStr = "(none)"
		}
		fmt.Printf("  Cred Helper: %s (useHttpPath=%s)\n", helperStr, defaultStr(fast.UseHTTPPath, "false"))

		if fast.SigningKey != "" {
			sign := "disabled"
			if strings.EqualFold(fast.CommitSign, "true") {
				sign = "enabled"
			}
			fmt.Printf("  Signing:     %s (%s)\n", fast.SigningKey, sign)
		} else {
			fmt.Println("  Signing:     (not configured)")
		}

		rules, _ := services.ListDirectoryRules()
		fmt.Printf("  Dir Rules:   %d active\n", len(rules))

		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if err == nil && db != nil {
			userRepo := repository.NewUserRepository(db)
			if user, uErr := userRepo.FindGuest(context.Background()); uErr == nil {
				accountRepo := repository.NewAccountRepository(db)
				if accounts, aErr := accountRepo.FindByUserID(context.Background(), user.ID); aErr == nil {
					fmt.Printf("  Accounts:    %d configured\n", len(accounts))
				} else {
					fmt.Printf("  Accounts:    (error: %v)\n", aErr)
				}
				if resCtx, rErr := services.ResolveRepoContext(context.Background(), db, user.ID, services.ContextResolveRequest{RepoDir: "."}); rErr == nil && resCtx != nil && resCtx.Workspace != nil {
					fmt.Printf("  Workspace:   %s [%s] (via %s)\n", resCtx.Workspace.Name, resCtx.Workspace.Kind, resCtx.WorkspaceSource)
				}
			} else {
				fmt.Println("  Accounts:    0 configured")
			}
		} else {
			fmt.Println("  Accounts:    0 configured (run 'gitm account import' or 'gitm account add')")
		}

		fmt.Println()
		fmt.Printf("  CLI Version: %s\n", Version)
		return nil
	},
}

func defaultStr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func init() {
	RootCmd.AddCommand(statusCmd)
}
