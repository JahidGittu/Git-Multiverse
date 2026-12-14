package cmd

import (
	"fmt"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var fixCmd = &cobra.Command{
	Use:   "fix",
	Short: "Detect and fix wrong-identity commits",
	Long: `Scans recent commits for identity mismatches and optionally rewrites
the author on unpushed commits to match the correct account.

Examples:
  gitm fix              # scan for mismatches
  gitm fix --apply      # rewrite unpushed commits
  gitm fix --last 10    # check last 10 commits`,
	RunE: func(cmd *cobra.Command, args []string) error {
		apply, _ := cmd.Flags().GetBool("apply")
		yes, _ := cmd.Flags().GetBool("yes")
		stripSigs, _ := cmd.Flags().GetBool("strip-signatures")
		resign, _ := cmd.Flags().GetBool("resign")
		last, _ := cmd.Flags().GetInt("last")
		repoPath, _ := cmd.Flags().GetString("repo")
		if repoPath == "" {
			repoPath = "."
		}

		mismatched, err := services.FindMismatchedCommits(repoPath, last)
		if err != nil {
			return err
		}

		if len(mismatched) == 0 {
			fmt.Println("All recent commits match the configured identity.")
			return nil
		}

		unpushed := 0
		pushed := 0
		for _, c := range mismatched {
			if c.IsPushed {
				pushed++
			} else {
				unpushed++
			}
		}

		fmt.Printf("Found %d mismatched commit(s):\n\n", len(mismatched))

		for _, c := range mismatched {
			status := "UNPUSHED (fixable)"
			if c.IsPushed {
				status = "PUSHED (cannot rewrite)"
			}
			if c.IsSigned {
				status += " [SIGNED]"
			}
			fmt.Printf("  %s %s\n", shortHash(c.Hash), c.Subject)
			fmt.Printf("    Author:   %s <%s>\n", c.AuthorName, c.AuthorEmail)
			fmt.Printf("    Expected: %s <%s>\n", c.ExpectedName, c.ExpectedEmail)
			fmt.Printf("    Status:   %s\n\n", status)
		}

		if unpushed > 0 {
			fmt.Printf("Summary: %d fixable (unpushed), %d already pushed\n", unpushed, pushed)
		}

		if !apply {
			if unpushed > 0 {
				fmt.Println("\nRun 'gitm fix --apply' to rewrite unpushed commits.")
			}
			return nil
		}

		if unpushed == 0 {
			fmt.Println("No unpushed commits to fix.")
			return nil
		}

		if !yes {
			if !IsInteractiveTTY() {
				return fmt.Errorf("non-interactive mode requires --yes to rewrite %d unpushed commit(s): run 'gitm fix --apply --yes'", unpushed)
			}
			ok, cErr := Confirm(fmt.Sprintf("Rewrite %d unpushed commit(s) with correct identity?", unpushed), false)
			if cErr != nil {
				if IsInterrupt(cErr) {
					fmt.Println("Fix cancelled.")
					return nil
				}
				return cErr
			}
			if !ok {
				fmt.Println("Fix cancelled.")
				return nil
			}
		}

		expectedName := mismatched[0].ExpectedName
		expectedEmail := mismatched[0].ExpectedEmail

		fixed, err := services.FixMismatchedCommitsWithOptions(repoPath, expectedName, expectedEmail, services.FixCommitOptions{
			Limit:           last,
			StripSignatures: stripSigs,
			Resign:          resign,
		})
		if err != nil {
			if strings.Contains(err.Error(), "signed commit") {
				return newSafetyBlockError(err.Error())
			}
			return err
		}

		fmt.Printf("\nRewrote %d commit(s) to %s <%s>\n", fixed, expectedName, expectedEmail)
		return nil
	},
}

func init() {
	fixCmd.Flags().Bool("apply", false, "Rewrite unpushed commits with correct identity")
	fixCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt when applying rewrite")
	fixCmd.Flags().Bool("strip-signatures", false, "Explicitly discard GPG/SSH commit signatures when rewriting")
	fixCmd.Flags().Bool("resign", false, "Re-sign rewritten commits using the repo's configured signing key")
	fixCmd.Flags().Int("last", 20, "Number of recent commits to check")
	fixCmd.Flags().String("repo", "", "Repository path (default: current directory)")
	RootCmd.AddCommand(fixCmd)
}
