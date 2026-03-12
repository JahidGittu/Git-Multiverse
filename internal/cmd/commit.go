package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var commitCmd = &cobra.Command{
	Use:   "commit",
	Short: "Browse and manage commit identities and messages",
	Long: `Commit management tools for viewing, renaming, and re-authoring
Git commits. Change identity on a single commit or bulk-rewrite
all commits matching an old email.

Run without subcommand for interactive menu (↑↓ arrow keys).
Examples:
  gitm commit list
  gitm commit list --last 30
  gitm commit rename <hash> --message "New message"
  gitm commit reauth <hash> --name "Name" --email "email@example.com"
  gitm commit reauth-all --old-email "wrong@email.com" --name "Correct" --email "correct@email.com"
  gitm commit reauth-all --name "Name" --email "email@example.com"   # rewrite ALL commits`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("\n  📝 Commit Management (↑↓ select, Enter to run)")
		idx, err := SelectOption("What would you like to do?", []string{
			"List recent commits",
			"Rename commit message",
			"Re-author single commit",
			"Bulk re-author commits",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{commitListCmd, commitRenameCmd, commitReauthCmd, commitReauthAllCmd}
		return children[idx].RunE(children[idx], nil)
	},
}

var commitListCmd = &cobra.Command{
	Use:   "list",
	Short: "List recent commits with author details",
	RunE: func(cmd *cobra.Command, args []string) error {
		last, _ := cmd.Flags().GetInt("last")
		repoPath, _ := cmd.Flags().GetString("repo")

		commits, err := services.ListCommits(repoPath, last)
		if err != nil {
			return err
		}

		if len(commits) == 0 {
			fmt.Println("No commits found.")
			return nil
		}

		fmt.Printf("%-10s %-25s %-30s %s\n", "HASH", "AUTHOR", "EMAIL", "MESSAGE")
		fmt.Println(strings.Repeat("-", 100))

		for _, c := range commits {
			pushed := " "
			if c.IsPushed {
				pushed = "P"
			}
			name := c.AuthorName
			if len(name) > 23 {
				name = name[:23] + ".."
			}
			email := c.AuthorEmail
			if len(email) > 28 {
				email = email[:28] + ".."
			}
			subject := c.Subject
			if len(subject) > 40 {
				subject = subject[:40] + ".."
			}
			fmt.Printf("%s %s %-25s %-30s %s\n", c.ShortHash, pushed, name, email, subject)
		}

		fmt.Printf("\n%d commit(s) shown. P = pushed to remote.\n", len(commits))
		return nil
	},
}

var commitRenameCmd = &cobra.Command{
	Use:     "rename [hash]",
	Aliases: []string{"reword"},
	Short:   "Change the message of a commit",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		repoPath, _ := cmd.Flags().GetString("repo")
		if repoPath == "" {
			repoPath = "."
		}

		hash := ""
		if len(args) > 0 {
			hash = args[0]
		}
		if hash == "" {
			commits, err := services.ListCommits(repoPath, 30)
			if err != nil {
				return err
			}
			if len(commits) == 0 {
				return fmt.Errorf("no commits found")
			}
			options := make([]string, len(commits))
			for i, c := range commits {
				pushed := " "
				if c.IsPushed {
					pushed = "P"
				}
				options[i] = fmt.Sprintf("%s %s %s - %s", c.ShortHash, pushed, c.AuthorEmail, truncate(c.Subject, 35))
			}
			idx, selErr := SelectOption("Select commit to rename:", options, 0)
			if selErr != nil {
				if IsInterrupt(selErr) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return selErr
			}
			hash = commits[idx].Hash
		}

		message, _ := cmd.Flags().GetString("message")

		if message == "" {
		fmt.Println()
		fmt.Println("📝 Rename commit message")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Printf("  Commit: %s\n", shortHash(hash))
			fmt.Println()
			fmt.Print("  Enter new message (e.g. fix: correct typo): ")
			reader := bufio.NewReader(os.Stdin)
			line, _ := reader.ReadString('\n')
			message = strings.TrimSpace(line)
			if message == "" {
				return fmt.Errorf("message cannot be empty")
			}
			fmt.Println()
		}

		if err := services.RewordCommit(repoPath, hash, message); err != nil {
			return err
		}

		fmt.Printf("✅ Commit %s message updated.\n", shortHash(hash))
		fmt.Println("   If pushed, run: git push --force")
		return nil
	},
}

var commitReauthCmd = &cobra.Command{
	Use:     "reauth [hash]",
	Aliases: []string{"reauthor"},
	Short:   "Change the author identity of a single commit",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		repoPath, _ := cmd.Flags().GetString("repo")
		if repoPath == "" {
			repoPath = "."
		}

		hash := ""
		if len(args) > 0 {
			hash = args[0]
		}
		if hash == "" {
			commits, err := services.ListCommits(repoPath, 30)
			if err != nil {
				return err
			}
			if len(commits) == 0 {
				return fmt.Errorf("no commits found")
			}
			options := make([]string, len(commits))
			for i, c := range commits {
				pushed := " "
				if c.IsPushed {
					pushed = "P"
				}
				options[i] = fmt.Sprintf("%s %s %s - %s", c.ShortHash, pushed, c.AuthorEmail, truncate(c.Subject, 35))
			}
			idx, selErr := SelectOption("Select commit to re-author:", options, 0)
			if selErr != nil {
				if IsInterrupt(selErr) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return selErr
			}
			hash = commits[idx].Hash
		}

		name, _ := cmd.Flags().GetString("name")
		email, _ := cmd.Flags().GetString("email")

		if name == "" || email == "" {
			// Try to select from existing accounts first
			db, dbErr := config.InitializeDB(config.NewConfig())
			if dbErr == nil {
				userRepo := repository.NewUserRepository(db)
				user, uErr := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
				if uErr == nil {
					accountRepo := repository.NewAccountRepository(db)
					accounts, aErr := accountRepo.FindByUserID(context.Background(), user.ID)
					if aErr == nil && len(accounts) > 0 {
						acc, selErr := SelectAccount(accounts, "Select account for re-author:", 0)
						if selErr != nil {
							if IsInterrupt(selErr) {
								fmt.Println("\n  Cancelled.")
								return nil
							}
						} else {
							name, email = acc.Name, acc.Email
						}
					}
				}
			}
			if name == "" || email == "" {
				fmt.Println()
				fmt.Println("👤 Re-author commit identity")
				fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
				fmt.Printf("  Commit: %s\n", shortHash(hash))
				fmt.Println()
				reader := bufio.NewReader(os.Stdin)
				if name == "" {
					fmt.Print("  Author name (e.g. Jahid Hossen): ")
					line, _ := reader.ReadString('\n')
					name = strings.TrimSpace(line)
				}
				if email == "" {
					fmt.Print("  Author email (e.g. jahid@example.com): ")
					line, _ := reader.ReadString('\n')
					email = strings.TrimSpace(line)
				}
				fmt.Println()
				if name == "" || email == "" {
					return fmt.Errorf("name and email are required")
				}
			}
		}

		if err := services.ReauthorCommit(repoPath, hash, name, email); err != nil {
			return err
		}

		fmt.Printf("✅ Commit %s re-authored to %s <%s>\n", shortHash(hash), name, email)
		fmt.Println("   If pushed, run: git push --force")
		return nil
	},
}

var commitReauthAllCmd = &cobra.Command{
	Use:     "reauth-all",
	Aliases: []string{"reauthor-all"},
	Short:   "Bulk-rewrite author identity on matching commits",
	Long: `Rewrite the author on all commits matching --old-email.
If --old-email is omitted, ALL commits in the repo are rewritten.

This rewrites Git history. If commits are already pushed,
you must use --force and then 'git push --force' afterwards.

Examples:
  gitm commit reauth-all --old-email wrong@email.com --name "Correct" --email correct@email.com
  gitm commit reauth-all --name "Name" --email me@email.com          # rewrite every commit
  gitm commit reauth-all --old-email wrong@email.com --name "New" --email new@email.com --force`,
	RunE: func(cmd *cobra.Command, args []string) error {
		oldEmail, _ := cmd.Flags().GetString("old-email")
		name, _ := cmd.Flags().GetString("name")
		email, _ := cmd.Flags().GetString("email")
		repoPath, _ := cmd.Flags().GetString("repo")
		force, _ := cmd.Flags().GetBool("force")

		if name == "" || email == "" {
			// Try to select from existing accounts first
			db, dbErr := config.InitializeDB(config.NewConfig())
			if dbErr == nil {
				userRepo := repository.NewUserRepository(db)
				user, uErr := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
				if uErr == nil {
					accountRepo := repository.NewAccountRepository(db)
					accounts, aErr := accountRepo.FindByUserID(context.Background(), user.ID)
					if aErr == nil && len(accounts) > 0 {
						acc, selErr := SelectAccount(accounts, "Select account for bulk re-author:", 0)
						if selErr != nil {
							if IsInterrupt(selErr) {
								fmt.Println("\n  Cancelled.")
								return nil
							}
						} else {
							name, email = acc.Name, acc.Email
						}
					}
				}
			}
			if name == "" || email == "" {
				fmt.Println()
				fmt.Println("👥 Bulk re-author commits")
				fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
				fmt.Println("  Rewrites author identity on matching commits.")
				if oldEmail != "" {
					fmt.Printf("  Matching: %s\n", oldEmail)
				} else {
					fmt.Println("  Matching: ALL commits")
				}
				fmt.Println()
				reader := bufio.NewReader(os.Stdin)
				if name == "" {
					fmt.Print("  New author name (e.g. Jahid Hossen): ")
					line, _ := reader.ReadString('\n')
					name = strings.TrimSpace(line)
				}
				if email == "" {
					fmt.Print("  New author email (e.g. jahid@example.com): ")
					line, _ := reader.ReadString('\n')
					email = strings.TrimSpace(line)
				}
				fmt.Println()
				if name == "" || email == "" {
					return fmt.Errorf("name and email are required")
				}
			}
		}

		result, err := services.BulkReauthor(repoPath, oldEmail, name, email, force)
		if err != nil {
			return err
		}

		if result.CommitsChanged == 0 {
			fmt.Println("No matching commits found.")
			return nil
		}

		fmt.Printf("✅ Rewrote %d commit(s) to %s <%s>\n", result.CommitsChanged, result.NewName, result.NewEmail)
		if result.ForcePushHint {
			fmt.Println("\n   Some were pushed. Run: git push --force")
		}
		return nil
	},
}

// shortHash returns up to 8 chars of hash, safe for short hashes.
func shortHash(h string) string {
	if len(h) <= 8 {
		return h
	}
	return h[:8]
}

func init() {
	commitListCmd.Flags().Int("last", 50, "Number of commits to show")
	commitListCmd.Flags().String("repo", "", "Repository path (default: current directory)")

	commitRenameCmd.Flags().String("message", "", "New commit message")
	commitRenameCmd.Flags().String("repo", "", "Repository path")

	commitReauthCmd.Flags().String("name", "", "New author name")
	commitReauthCmd.Flags().String("email", "", "New author email")
	commitReauthCmd.Flags().String("repo", "", "Repository path")

	commitReauthAllCmd.Flags().String("old-email", "", "Match commits by this email (omit to match all)")
	commitReauthAllCmd.Flags().String("name", "", "New author name")
	commitReauthAllCmd.Flags().String("email", "", "New author email")
	commitReauthAllCmd.Flags().String("repo", "", "Repository path")
	commitReauthAllCmd.Flags().Bool("force", false, "Allow rewriting pushed commits")

	commitCmd.AddCommand(commitListCmd)
	commitCmd.AddCommand(commitRenameCmd)
	commitCmd.AddCommand(commitReauthCmd)
	commitCmd.AddCommand(commitReauthAllCmd)

	RootCmd.AddCommand(commitCmd)
}
