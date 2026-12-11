package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var reportCmd = &cobra.Command{
	Use:   "report [path]",
	Short: "Generate repository identity health report",
	Long: `Scan a directory tree for Git repositories and produce a health report:
  - Summary (total repos, issues count)
  - Table of each repo with identity status
  - Suggested fixes for mismatches

Use for team onboarding, audits, or before bulk operations.

Examples:
  gitm report
  gitm report ~/projects
  gitm report --format json`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		rootPath := ""
		if len(args) > 0 {
			rootPath = args[0]
		}
		if rootPath == "" {
			rootPath = "."
		}

		format, _ := cmd.Flags().GetString("format")

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return fmt.Errorf("database init failed: %w", err)
		}

		results, err := services.ScanRepositories(db, context.Background(), rootPath)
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

		if format == "json" {
			return printReportJSON(results, issues)
		}

		// Default: human-readable report
		fmt.Println()
		fmt.Println("GitMultiverse Repository Health Report")
		fmt.Println("======================================")
		fmt.Println()
		fmt.Printf("  Total repos:   %d\n", len(results))
		fmt.Printf("  With issues:   %d\n", issues)
		fmt.Printf("  Healthy:       %d\n", len(results)-issues)
		fmt.Println()
		fmt.Println("Repositories:")
		fmt.Println(strings.Repeat("─", 90))
		fmt.Printf("%-50s %-12s %-30s\n", "PATH", "STATUS", "IDENTITY")
		fmt.Println(strings.Repeat("─", 90))

		for _, r := range results {
			path := r.Path
			if len(path) > 48 {
				path = "..." + path[len(path)-45:]
			}
			identity := r.UserName + " <" + r.UserEmail + ">"
			if len(identity) > 28 {
				identity = identity[:26] + ".."
			}
			if identity == " <>" {
				identity = "(none)"
			}
			status := r.Status
			if r.HasIssue {
				status = "⚠ " + status
			} else {
				status = "✓ " + status
			}
			fmt.Printf("%-50s %-12s %-30s\n", path, status, identity)
		}

		fmt.Println(strings.Repeat("─", 90))
		fmt.Println()

		if issues > 0 {
			fmt.Println("Suggested fixes:")
			fmt.Println()
			for _, r := range results {
				if !r.HasIssue {
					continue
				}
				switch r.Status {
				case "no-identity":
					fmt.Printf("  %s\n", r.Path)
					fmt.Println("    → Run: gitm detect <remote-url> then gitm use <account>")
					if r.RemoteURL != "" {
						fmt.Printf("    → Or:  gitm use <account> && git config user.email\n")
					}
				case "unknown-identity":
					fmt.Printf("  %s\n", r.Path)
					fmt.Printf("    → Identity %s <%s> not in GitMultiverse\n", r.UserName, r.UserEmail)
					fmt.Println("    → Add account: gitm account add --name <name> --email " + r.UserEmail)
					fmt.Println("    → Or switch:   gitm use <existing-account>")
				}
				fmt.Println()
			}
		}

		return nil
	},
}

func printReportJSON(results []services.RepoScanResult, issues int) error {
	payload := struct {
		Total  int                       `json:"total"`
		Issues int                       `json:"issues"`
		Repos  []services.RepoScanResult `json:"repos"`
	}{
		Total:  len(results),
		Issues: issues,
		Repos:  results,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func init() {
	reportCmd.Flags().String("format", "text", "Output format: text or json")
	RootCmd.AddCommand(reportCmd)
}
