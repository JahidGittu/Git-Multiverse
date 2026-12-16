package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/spf13/cobra"
)

var commitCmd = &cobra.Command{
	Use:   "commit",
	Short: "Create identity-safe commits or manage existing commit history",
	Long: `Smart commit wrapper and commit history manager.
When called with -m / -a / --amend, GitMultiverse validates author email and
scans staged changes for .env files, hardcoded tokens, or >95MB files BEFORE Git
caches author identity — prompting to switch or unstage in one click.

Run without flags/subcommand for interactive menu (↑↓ arrow keys).
Examples:
  gitm commit -m "feat: add checkout"
  gitm commit -a -m "fix: header alignment"
  gitm commit list
  gitm commit reauth-all --old-email "wrong@email.com" --name "Correct" --email "correct@email.com"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		msgFlag, _ := cmd.Flags().GetString("message")
		allFlag, _ := cmd.Flags().GetBool("all")
		amendFlag, _ := cmd.Flags().GetBool("amend")
		resetAuthorFlag, _ := cmd.Flags().GetBool("reset-author")
		noVerify, _ := cmd.Flags().GetBool("no-verify")
		yesFlag, _ := cmd.Flags().GetBool("yes")
		allowSecrets, _ := cmd.Flags().GetBool("allow-secrets")
		allowConflictMarkers, _ := cmd.Flags().GetBool("allow-conflict-markers")
		suggestFlag, _ := cmd.Flags().GetBool("suggest")

		// T1-E: Pre-commit safety check MUST run BEFORE invoking any external/BYOK LLM via --suggest.
		if suggestFlag && !allowSecrets {
			if safety, sErr := services.InspectRepoPreCommitSafety("."); sErr == nil && safety != nil {
				if len(safety.EnvFiles) > 0 || len(safety.SecretFindings) > 0 {
					for _, envF := range safety.EnvFiles {
						fmt.Printf("\n  🛑 Blocked before AI suggest: sensitive file staged: %s\n", envF)
					}
					for _, sec := range safety.SecretFindings {
						fmt.Printf("\n  🛑 Blocked before AI suggest: [%s] in %s:%d (%s)\n", sec.RuleName, sec.File, sec.LineNum, sec.Snippet)
					}
					return newSafetyBlockError("commit blocked by pre-commit safety guard before LLM suggest (unstage/encrypt secrets or pass --allow-secrets explicitly)")
				}
			}
		}

		if suggestFlag && msgFlag == "" {
			sug, sErr := services.SuggestCommitMessage(cmd.Context(), ".")
			if sErr != nil {
				return sErr
			}
			if sug.FromUnstaged {
				fmt.Printf("\n  Suggested message [%s, from unstaged working-tree diff]: %s\n", sug.Provider, sug.Message)
			} else {
				fmt.Printf("\n  Suggested message [%s]: %s\n", sug.Provider, sug.Message)
			}
			if services.IsNonInteractiveEnv() || yesFlag {
				msgFlag = sug.Message
			} else {
				edited, iErr := InputString("Confirm/edit commit message:", sug.Message, true)
				if iErr != nil {
					return iErr
				}
				msgFlag = edited
			}
		}

		if msgFlag != "" || allFlag || amendFlag {
			return runSafeCommitCLI(msgFlag, allFlag, amendFlag, resetAuthorFlag, noVerify, yesFlag, allowSecrets, allowConflictMarkers)
		}

		if !IsInteractiveTTY() {
			return fmt.Errorf("non-interactive mode requires -m \"message\", --suggest, or a subcommand (list, rename, reauth, reauth-all)")
		}

		fmt.Println("\n  📝 Commit Management (↑↓ select, Enter to run)")
		idx, err := SelectOption("What would you like to do?", []string{
			"Create a new identity-safe commit (-m)",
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
		if idx == 0 {
			msg, mErr := InputString("Commit message:", "", true)
			if mErr != nil {
				return mErr
			}
			return runSafeCommitCLI(msg, false, false, false, false, false, false, false)
		}
		children := []*cobra.Command{commitListCmd, commitRenameCmd, commitReauthCmd, commitReauthAllCmd}
		return children[idx-1].RunE(children[idx-1], nil)
	},
}

func runSafeCommitCLI(message string, stageAll, amend, resetAuthor, noVerify, yesFlag, allowSecrets, allowConflictMarkers bool) error {
	if locked, stale, lockPath, _ := services.CheckRepoIndexLock("."); locked && stale && !services.IsNonInteractiveEnv() {
		if yesFlag || confirmInteractiveSimple(fmt.Sprintf("Found stale lock (%s). Remove cleanly?", lockPath), true) {
			if _, err := services.ClearStaleIndexLock("."); err != nil {
				return err
			}
		}
	}

	if db, dbErr := initDB(); dbErr == nil {
		ctx := context.Background()
		user, uErr := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if uErr == nil {
			insp, iErr := services.InspectRepoConfig(db, ctx, user.ID, ".")
			if iErr == nil && insp.IsGitRepo {
				emailLow := strings.ToLower(strings.TrimSpace(insp.EffectiveEmail))
				nameLow := strings.ToLower(strings.TrimSpace(insp.EffectiveName))
				isPlaceholder := emailLow == "" || nameLow == "" || nameLow == "your name" ||
					strings.HasPrefix(emailLow, "your.email@") || strings.HasSuffix(emailLow, "@example.com")
				needsBind := isPlaceholder || (insp.MatchedAccount != "" && !strings.EqualFold(insp.ActiveAccount, insp.MatchedAccount))
				if needsBind && !yesFlag && !services.IsNonInteractiveEnv() {
					accounts, _ := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)
					if len(accounts) > 0 {
						defaultIdx := 0
						promptMsg := "Choose GitMultiverse account for this commit:"
						if isPlaceholder {
							promptMsg = fmt.Sprintf("Repo uses placeholder/missing identity (%s). Choose account:", insp.EffectiveEmail)
						} else if insp.MatchedAccount != "" {
							promptMsg = fmt.Sprintf("Repo remote matches '%s', currently '%s'. Select account:", insp.MatchedAccount, insp.ActiveAccount)
							for i, a := range accounts {
								if strings.EqualFold(a.Name, insp.MatchedAccount) {
									defaultIdx = i
									break
								}
							}
						}
						if sel, selErr := SelectAccount(accounts, promptMsg, defaultIdx); selErr == nil {
							if _, swErr := services.SwitchProfile(db, ctx, user.ID, sel.Name, services.ScopeLocal, "."); swErr == nil {
								fmt.Printf("  ✅ Bound commit author to %s <%s>\n", sel.AuthorName(), sel.Email)
							}
						}
					}
				}
			}
		}
	}

	// R8: Never commit unresolved merge/rebase/cherry-pick/revert conflicts or leftover conflict markers.
	if opState, opErr := services.InspectRepoOpState("."); opErr == nil && opState != nil && len(opState.UnmergedPaths) > 0 {
		opLabel := opState.OperationName()
		if opLabel == "" {
			opLabel = "conflict"
		}
		return newSafetyBlockError(fmt.Sprintf("commit blocked during in-progress %s: unresolved conflicted file(s): %s. Resolve conflicts and stage resolved files before committing", opLabel, strings.Join(opState.UnmergedPaths, ", ")))
	}
	if !allowConflictMarkers {
		if markers, mErr := services.FindStagedConflictMarkers(".", stageAll); mErr == nil && len(markers) > 0 {
			for _, mk := range markers {
				fmt.Printf("\n  🛑 Conflict marker (%s) detected in %s:%d\n", mk.Marker, mk.File, mk.LineNum)
			}
			first := markers[0]
			return newSafetyBlockError(fmt.Sprintf("commit blocked by conflict-marker guard: unresolved %s in %s:%d (resolve conflicts or pass --allow-conflict-markers explicitly)", first.Marker, first.File, first.LineNum))
		}
	}

	// T1-A: Secret and sensitive-file guards ALWAYS fail closed. Neither -y, CI=true,
	// GITM_NONINTERACTIVE=1, nor --no-verify bypasses them; only explicit --allow-secrets does.
	if !allowSecrets {
		if services.IsAutoShadowEnabled(".") {
			if shRes, shErr := services.AutoShadowRepoEnvFiles(".", services.AutoShadowOptions{StageEncrypted: true}); shErr != nil {
				return newSafetyBlockError(fmt.Sprintf("auto-shadow .env encryption failed: %v", shErr))
			} else if shRes != nil && (len(shRes.Created) > 0 || len(shRes.Updated) > 0 || len(shRes.UnstagedPlain) > 0) {
				changed := append([]string{}, shRes.Created...)
				changed = append(changed, shRes.Updated...)
				if len(changed) > 0 {
					fmt.Printf("\n  🔐 Auto-encrypted %s -> committed safely (disk .env kept gitignored)\n", strings.Join(changed, ", "))
				}
			}
		}
		if safety, sErr := services.InspectRepoPreCommitSafety("."); sErr == nil && safety != nil {
			var blockedEnv []string
			for _, envF := range safety.EnvFiles {
				fmt.Printf("\n  🛑 Sensitive file staged: %s (must not be committed!)\n", envF)
				if !yesFlag && IsInteractiveTTY() {
					if confirmInteractiveSimple(fmt.Sprintf("Unstage '%s' & add to .gitignore (keeps disk file)?", envF), true) {
						_ = services.AddFileToRepoGitignore(".", envF)
						continue
					}
				}
				blockedEnv = append(blockedEnv, envF)
			}
			if len(blockedEnv) > 0 {
				return newSafetyBlockError(fmt.Sprintf("commit blocked by safety guard: sensitive file(s) staged: %s (unstage, run 'gitm env lock', or pass --allow-secrets explicitly)", strings.Join(blockedEnv, ", ")))
			}

			if !noVerify {
				var blockedLarge []string
				for _, lf := range safety.LargeFiles {
					mb := float64(lf.SizeBytes) / (1024 * 1024)
					fmt.Printf("\n  ⚠️  Staged file >95MB: %s (%.1f MB — GitHub blocks >100MB)\n", lf.File, mb)
					if !yesFlag && IsInteractiveTTY() {
						if confirmInteractiveSimple(fmt.Sprintf("Unstage '%s' so future push is not blocked?", lf.File), true) {
							_ = pkgGit.Safe(".", "reset", "HEAD", "--", lf.File).Run()
							continue
						}
					}
					blockedLarge = append(blockedLarge, lf.File)
				}
				if len(blockedLarge) > 0 {
					return newSafetyBlockError(fmt.Sprintf("commit blocked by safety guard: oversized file(s) >95MB staged: %s (unstage or pass --allow-secrets)", strings.Join(blockedLarge, ", ")))
				}
			}

			if len(safety.SecretFindings) > 0 {
				for _, sec := range safety.SecretFindings {
					fmt.Printf("\n  🛑 Secret pattern [%s] detected in %s:%d (%s)\n", sec.RuleName, sec.File, sec.LineNum, sec.Snippet)
				}
				first := safety.SecretFindings[0]
				return newSafetyBlockError(fmt.Sprintf("commit blocked by safety guard: %s detected in %s:%d (remove secret or pass --allow-secrets explicitly)", first.RuleName, first.File, first.LineNum))
			}
		}
	}

	var shadowRes *services.AutoShadowResult
	if !allowSecrets && services.IsAutoShadowEnabled(".") {
		if sr, sErr := services.AutoShadowRepoEnvFiles(".", services.AutoShadowOptions{StageEncrypted: true}); sErr == nil && sr != nil {
			shadowRes = sr
			if sr.EmptyAfterUnstage {
				return newSafetyBlockError("blocked plaintext .env from commit history (.env kept safely on disk; .env.gitm is already up to date — nothing left to commit)")
			}
			if len(sr.Created) > 0 || len(sr.Updated) > 0 {
				changed := append([]string{}, sr.Created...)
				changed = append(changed, sr.Updated...)
				fmt.Printf("  🔐 [GitMultiverse] Auto-encrypted %s (plaintext .env stays gitignored on disk)\n", strings.Join(changed, ", "))
			}
		}
	}

	if !stageAll && !amend {
		if wt, wErr := services.GetRepoWorkingTree("."); wErr == nil && wt.StagedCount == 0 {
			if shadowRes != nil && len(shadowRes.UnstagedPlain) > 0 {
				return newSafetyBlockError("blocked plaintext .env from commit history (.env kept safely on disk)")
			}
			if wt.Clean {
				return fmt.Errorf("working tree is clean — nothing to commit")
			}
			return fmt.Errorf("no files are staged to commit (%d modified/untracked file(s)). Stage with 'git add <file>' or run 'gitm commit -am \"%s\"'", len(wt.Files), message)
		}
	}

	gitArgs := []string{"commit"}
	if stageAll {
		gitArgs = append(gitArgs, "-a")
	}
	if amend {
		gitArgs = append(gitArgs, "--amend")
		if resetAuthor {
			gitArgs = append(gitArgs, "--reset-author")
		}
	} else if resetAuthor {
		gitArgs = append(gitArgs, "--reset-author")
	}
	if noVerify {
		gitArgs = append(gitArgs, "--no-verify")
	}
	if message != "" {
		gitArgs = append(gitArgs, "-m", message)
	}
	c := exec.Command("git", gitArgs...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Env = append(os.Environ(), "GITM_SKIP_POST_COMMIT_SYNC=1")
	// R13: When --reset-author is passed, bind author and committer explicitly from the active Git config/account.
	if resetAuthor {
		activeNameOut, _ := pkgGit.SafeReadOnly(".", "config", "user.name").Output()
		activeEmailOut, _ := pkgGit.SafeReadOnly(".", "config", "user.email").Output()
		activeName := strings.TrimSpace(string(activeNameOut))
		activeEmail := strings.TrimSpace(string(activeEmailOut))
		if activeName != "" && activeEmail != "" {
			c.Env = append(c.Env,
				"GIT_AUTHOR_NAME="+activeName,
				"GIT_AUTHOR_EMAIL="+activeEmail,
				"GIT_COMMITTER_NAME="+activeName,
				"GIT_COMMITTER_EMAIL="+activeEmail,
			)
		}
	}
	if err := c.Run(); err != nil {
		return err
	}
	nameOut, _ := pkgGit.SafeReadOnly(".", "config", "user.name").Output()
	emailOut, _ := pkgGit.SafeReadOnly(".", "config", "user.email").Output()
	fmt.Printf("  ✅ Committed [%s · %s]\n", strings.TrimSpace(string(nameOut)), strings.TrimSpace(string(emailOut)))

	// Debounced AutoOnCommit sync (instant no-op if paused or disabled or unwatched)
	if syncCfg := services.LoadSyncConfig(); syncCfg.AutoOnCommit && syncCfg.Policy != services.RoutingPolicyPaused {
		if syncDB, dErr := initDB(); dErr == nil && syncDB != nil {
			if u, uErr := repository.NewUserRepository(syncDB).FindOrCreateGuest(context.Background(), "GitMultiverse User"); uErr == nil && u != nil {
				if synced, _ := services.TriggerAutoOnCommitSync(context.Background(), syncDB, u.ID, "."); synced {
					fmt.Println("  ☁️  [GitMultiverse] Synced encrypted snapshot across peer devices")
				}
			}
		}
	}
	return nil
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
	commitCmd.Flags().StringP("message", "m", "", "Commit message")
	commitCmd.Flags().BoolP("all", "a", false, "Stage modified tracked files (-a)")
	commitCmd.Flags().Bool("amend", false, "Amend the previous commit")
	commitCmd.Flags().Bool("reset-author", false, "Reset commit author and committer to the active account when amending")
	commitCmd.Flags().Bool("no-verify", false, "Pass --no-verify to git commit (does not bypass secret protection)")
	commitCmd.Flags().BoolP("yes", "y", false, "Skip non-safety confirmations (never bypasses secret protection)")
	commitCmd.Flags().Bool("allow-secrets", false, "Explicitly override secret/sensitive-file commit protection")
	commitCmd.Flags().Bool("allow-conflict-markers", false, "Explicitly override conflict-marker commit protection")
	commitCmd.Flags().Bool("suggest", false, "Draft a redacted commit message via local Ollama/BYOK or file heuristic")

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
