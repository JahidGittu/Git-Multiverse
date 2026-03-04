package cmd

import (
	"context"
	"fmt"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var fixFlag bool

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Diagnose and fix Git configuration issues",
	Long:  "Run comprehensive diagnostics on your Git setup: installation, SSH keys, PATH, credentials, and GitMultiverse configuration.",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return fmt.Errorf("database init failed: %w", err)
		}

		ctx := context.Background()
		results := services.RunDiagnostics(db, ctx)

		passes := 0
		issues := 0

		fmt.Println("GitMultiverse Configuration Doctor")
		fmt.Println("==================================")
		fmt.Println()

		for _, r := range results {
			icon := "\033[32m✓\033[0m"
			if r.Status == "fail" {
				icon = "\033[31m✗\033[0m"
				issues++
			} else if r.Status == "warn" {
				icon = "\033[33m!\033[0m"
				issues++
			} else if r.Status == "info" {
				icon = "\033[34mi\033[0m"
				passes++
			} else {
				passes++
			}

			fmt.Printf("  %s  %-30s %s\n", icon, r.Name, r.Message)

			if fixFlag && r.CanAutoFix && r.Status != "pass" {
				if err := services.FixDiagnostic(db, ctx, r.Name); err != nil {
					fmt.Printf("     \033[31m→ Auto-fix failed: %s\033[0m\n", err)
				} else {
					fmt.Printf("     \033[32m→ Auto-fixed!\033[0m\n")
				}
			}
		}

		fmt.Printf("\n%d passed, %d issues\n", passes, issues)

		if issues > 0 && !fixFlag {
			fmt.Println("\nRun 'gitm doctor --fix' to auto-fix where possible.")
		}

		return nil
	},
}

func init() {
	doctorCmd.Flags().BoolVar(&fixFlag, "fix", false, "Auto-fix issues where possible")
	RootCmd.AddCommand(doctorCmd)
}
