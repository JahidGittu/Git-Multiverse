package cmd

import (
	"context"
	"fmt"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var scanCmd = &cobra.Command{
	Use:   "scan [path]",
	Short: "Scan repositories and verify identity configuration",
	Long:  "Walk a directory tree, find all Git repositories, and check if their identity configuration matches your GitMultiverse accounts.",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var roots []string
		if len(args) > 0 && args[0] != "" {
			roots = []string{args[0]}
		} else {
			if _, err := services.ValidateSafeDirectoryPath("."); err == nil {
				roots = []string{"."}
			} else {
				roots = services.ResolveDefaultWorkspaceRoots()
			}
		}

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return fmt.Errorf("database init failed: %w", err)
		}

		results, err := services.ScanRepositoriesMulti(db, context.Background(), roots)
		if err != nil {
			return fmt.Errorf("scan failed: %w", err)
		}

		if len(results) == 0 {
			fmt.Println("No Git repositories found.")
			return nil
		}

		issues := 0
		for _, r := range results {
			if r.HasIssue {
				issues++
			}
		}

		fmt.Printf("Found %d repositories (%d with issues)\n\n", len(results), issues)

		for _, r := range results {
			status := "OK"
			color := "\033[32m"
			if r.HasIssue {
				status = r.Status
				color = "\033[31m"
			}
			fmt.Printf("  %s[%s]\033[0m %s\n", color, status, r.Path)
			if r.UserEmail != "" {
				fmt.Printf("         Identity: %s <%s>\n", r.UserName, r.UserEmail)
			}
			if r.AccountName != "" {
				fmt.Printf("         Account:  %s\n", r.AccountName)
			}
			if r.RemoteURL != "" {
				fmt.Printf("         Remote:   %s\n", r.RemoteURL)
			}
		}

		if issues > 0 {
			fmt.Printf("\n%d repository(ies) have identity issues.\n", issues)
			return fmt.Errorf("%d repository(ies) have identity issues", issues)
		}

		return nil
	},
}

func init() {
	RootCmd.AddCommand(scanCmd)
}
