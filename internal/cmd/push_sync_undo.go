package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

var pushCmd = &cobra.Command{
	Use:   "push [git push arguments...]",
	Short: "Pre-checked git push (verifies emails, secrets/large files, live auth & 403 recovery)",
	Long: `Smart push wrapper that prevents common GitHub/GitLab push blockers BEFORE upload:
- Clears stale .git/index.lock if crashed earlier
- Warns & fixes unpushed wrong-email commits before pushing
- Warns if .env secrets or >95MB files exist in unpushed commits (avoiding GH013/GH001)
- Triggers live interactive or GUI auth mid-push if a token is missing
- Automatically diagnoses any failed push stderr via 'gitm rescue'

Examples:
  gitm push
  gitm push -u origin main
  gitm push --follow-tags`,
	DisableFlagParsing: false,
	RunE: func(cmd *cobra.Command, args []string) error {
		yesFlag, _ := cmd.Flags().GetBool("yes")
		forceLease, _ := cmd.Flags().GetBool("force-with-lease")
		tagsFlag, _ := cmd.Flags().GetBool("tags")
		followTags, _ := cmd.Flags().GetBool("follow-tags")
		setUpstream, _ := cmd.Flags().GetBool("set-upstream")
		skipCheck, _ := cmd.Flags().GetBool("no-verify")
		allowSecrets, _ := cmd.Flags().GetBool("allow-secrets")

		if locked, stale, lockPath, _ := services.CheckRepoIndexLock("."); locked && stale && !yesFlag && !services.IsNonInteractiveEnv() {
			if confirmInteractiveSimple(fmt.Sprintf("Found stale lock (%s) with no running Git. Remove it?", lockPath), true) {
				if _, err := services.ClearStaleIndexLock("."); err != nil {
					return err
				}
				fmt.Println("  ✅ Cleared stale index.lock")
			}
		}

		if !skipCheck {
			if mismatched, mErr := services.FindMismatchedCommits(".", 30); mErr == nil {
				unpushedMismatch := 0
				var expName, expEmail string
				for _, m := range mismatched {
					if !m.IsPushed {
						unpushedMismatch++
						expName = m.ExpectedName
						expEmail = m.ExpectedEmail
					}
				}
				if unpushedMismatch > 0 && expEmail != "" {
					fmt.Printf("\n  ⚠️  Pre-push alert: %d unpushed commit(s) have a mismatched email instead of <%s>.\n", unpushedMismatch, expEmail)
					fixIt := yesFlag
					if !yesFlag && !services.IsNonInteractiveEnv() {
						fixIt = confirmInteractiveSimple("Fix those unpushed commit email(s) before pushing?", true)
					}
					if fixIt {
						fixed, fErr := services.FixMismatchedCommits(".", expName, expEmail, 30)
						if fErr != nil {
							fmt.Printf("  ⚠️  Could not auto-fix commits: %v\n", fErr)
						} else if fixed > 0 {
							fmt.Printf("  ✅ Rewrote %d unpushed commit(s) to %s <%s>\n", fixed, expName, expEmail)
						}
					}
				}
			}

			if safety, sErr := services.InspectRepoPrePushSafety("."); sErr == nil && safety != nil {
				if safety.DetachedHEAD {
					fmt.Println("\n  ⚠️  You are in detached HEAD state. Run 'gitm undo' to save your commits onto a branch first.")
				}
				if !allowSecrets {
					var blockedEnv []string
					for _, envF := range safety.EnvFiles {
						fmt.Printf("\n  🛑 Unpushed sensitive file detected: %s (risk of GitHub GH013 block!)\n", envF)
						if !yesFlag && !services.IsNonInteractiveEnv() {
							if confirmInteractiveSimple(fmt.Sprintf("Scrub '%s' from unpushed commits (keeping local disk file) & ignore it?", envF), true) {
								if _, scErr := services.ScrubUnpushedFile(".", envF); scErr != nil {
									return scErr
								}
								fmt.Printf("  ✅ Scrubbed '%s' from unpushed history and added to .gitignore\n", envF)
								continue
							}
						}
						blockedEnv = append(blockedEnv, envF)
					}
					if len(blockedEnv) > 0 {
						return newSafetyBlockError(fmt.Sprintf("push blocked by safety guard: unpushed sensitive file(s): %s (scrub unpushed history or pass --allow-secrets explicitly)", strings.Join(blockedEnv, ", ")))
					}
					if len(safety.SecretFindings) > 0 {
						for _, sec := range safety.SecretFindings {
							fmt.Printf("\n  🛑 Unpushed secret [%s] detected in %s:%d (%s)\n", sec.RuleName, sec.File, sec.LineNum, sec.Snippet)
						}
						first := safety.SecretFindings[0]
						return newSafetyBlockError(fmt.Sprintf("push blocked by safety guard: unpushed %s detected in %s:%d (scrub/rotate or pass --allow-secrets explicitly)", first.RuleName, first.File, first.LineNum))
					}
					var blockedLarge []string
					for _, lf := range safety.LargeFiles {
						mb := float64(lf.SizeBytes) / (1024 * 1024)
						fmt.Printf("\n  ⚠️  Large file >95MB detected in unpushed commits: %s (%.1f MB — GitHub blocks >100MB)\n", lf.File, mb)
						if !yesFlag && !services.IsNonInteractiveEnv() {
							if confirmInteractiveSimple(fmt.Sprintf("Remove '%s' from unpushed commits (keeping disk copy) & ignore it?", lf.File), false) {
								if _, scErr := services.ScrubUnpushedFile(".", lf.File); scErr != nil {
									return scErr
								}
								fmt.Printf("  ✅ Removed large blob '%s' from unpushed history\n", lf.File)
								continue
							}
						}
						blockedLarge = append(blockedLarge, lf.File)
					}
					if len(blockedLarge) > 0 {
						return fmt.Errorf("push blocked by safety guard: unpushed file(s) >95MB: %s (scrub or pass --allow-secrets explicitly)", strings.Join(blockedLarge, ", "))
					}
				}
				if len(safety.UnpushedTagNames) > 0 && !tagsFlag && !followTags && !yesFlag && !services.IsNonInteractiveEnv() {
					if confirmInteractiveSimple(fmt.Sprintf("HEAD has local tag(s) [%s] not pushed yet. Include --follow-tags?", strings.Join(safety.UnpushedTagNames, ", ")), true) {
						followTags = true
					}
				}
			}
		}

		gitArgs := []string{"push"}
		if forceLease {
			gitArgs = append(gitArgs, "--force-with-lease")
		}
		if tagsFlag {
			gitArgs = append(gitArgs, "--tags")
		}
		if followTags {
			gitArgs = append(gitArgs, "--follow-tags")
		}
		if setUpstream {
			gitArgs = append(gitArgs, "-u")
		}
		gitArgs = append(gitArgs, args...)

		var stderrBuf bytes.Buffer
		gitCmd := exec.Command("git", gitArgs...)
		gitCmd.Stdin = os.Stdin
		gitCmd.Stdout = os.Stdout
		gitCmd.Stderr = io.MultiWriter(os.Stderr, &stderrBuf)
		err := gitCmd.Run()
		if err == nil {
			return nil
		}

		errText := stderrBuf.String()
		if (strings.Contains(strings.ToLower(errText), "non-fast-forward") || strings.Contains(strings.ToLower(errText), "fetch first")) &&
			!yesFlag && !services.IsNonInteractiveEnv() {
			if confirmInteractiveSimple("\nRemote branch has newer commits. Run safe 'git pull --rebase --autostash' and retry push?", true) {
				if sErr := runSafeSync(".", false); sErr != nil {
					return sErr
				}
				retryCmd := exec.Command("git", gitArgs...)
				retryCmd.Stdin = os.Stdin
				retryCmd.Stdout = os.Stdout
				retryCmd.Stderr = os.Stderr
				return retryCmd.Run()
			}
		}

		// Auto-diagnose failure cleanly with plain-English remediation hints
		if db, dbErr := initDB(); dbErr == nil {
			ctx := context.Background()
			user, uErr := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
			if uErr == nil {
				if insp, iErr := services.AnalyzeAndDiagnoseError(db, ctx, user.ID, ".", errText); iErr == nil && len(insp.Issues) > 0 {
					top := insp.Issues[0]
					uiErrorBox("[GitMultiverse Rescue] "+top.Title, top.RootCause, top.FixCommand)
				}

				// Interactive self-healing auth recovery on 403/401/private-404:
				// Show clear error FIRST, distinguish real 401/403 from possible repo-not-found typos,
				// and guarantee zero config mutations if the user cancels.
				if failKind := classifyPushAuthFailure(errText); failKind != pushAuthNone && IsInteractiveTTY() && !yesFlag && !services.IsNonInteractiveEnv() {
					if recovered, recErr := recoverPushAuthInteractive(ctx, db, user, gitArgs, failKind); recErr == nil && recovered {
						return nil
					}
				}
			}
		}
		return err
	},
}

type pushAuthFailureKind int

const (
	pushAuthNone pushAuthFailureKind = iota
	pushAuthDenied
	pushAuthRepoNotFound
)

// classifyPushAuthFailure distinguishes definitive 401/403/SSH auth failures from ambiguous
// "Repository not found" (which may be a misspelled/nonexistent remote URL OR a private repo
// owned by another account), while never misclassifying GH013/GH001/non-fast-forward errors.
func classifyPushAuthFailure(stderr string) pushAuthFailureKind {
	low := strings.ToLower(stderr)
	if strings.Contains(low, "gh013") || strings.Contains(low, "gh001") || strings.Contains(low, "push protection") {
		return pushAuthNone
	}
	deniedSignals := []string{
		"returned error: 403",
		"http 403",
		"denied to ",
		"permission denied (publickey)",
		"returned error: 401",
		"http 401",
		"authentication failed",
		"invalid username or token",
		"invalid username or password",
		"could not read username",
		"no stored credential",
	}
	for _, sig := range deniedSignals {
		if strings.Contains(low, sig) {
			return pushAuthDenied
		}
	}
	notFoundSignals := []string{
		"repository not found",
		"could not read from remote repository",
	}
	for _, sig := range notFoundSignals {
		if strings.Contains(low, sig) {
			return pushAuthRepoNotFound
		}
	}
	return pushAuthNone
}

// redactPushArgsForDisplay sanitizes any URL credentials inside git push arguments before printing.
func redactPushArgsForDisplay(args []string) string {
	safe := make([]string, len(args))
	for i, a := range args {
		safe[i] = services.RedactURLCredentials(a)
	}
	return strings.Join(safe, " ")
}

// recoverPushAuthInteractive offers an inline gh-style auth fix (sign in new account, switch
// existing account, or update token), permanently binds the repo only after auth succeeds, and retries git push once.
func recoverPushAuthInteractive(ctx context.Context, db *gorm.DB, user *models.User, gitArgs []string, failKind pushAuthFailureKind) (bool, error) {
	remoteHost := "github.com"
	remoteOwner := ""
	remoteRaw := ""
	if out, rErr := pkgGit.SafeReadOnly(".", "remote", "get-url", "origin").Output(); rErr == nil {
		if raw := strings.TrimSpace(string(out)); raw != "" {
			remoteRaw = services.RedactURLCredentials(raw)
			parsed := pkgGit.ParseURL(raw)
			if parsed.Host != "" {
				remoteHost = parsed.Host
			}
			remoteOwner = parsed.Owner
		}
	}

	accountRepo := repository.NewAccountRepository(db)
	accounts, _ := accountRepo.FindByUserID(ctx, user.ID)

	ownerAlreadySaved := false
	for _, a := range accounts {
		if remoteOwner != "" && (strings.EqualFold(a.Username, remoteOwner) || strings.EqualFold(a.Name, remoteOwner)) {
			ownerAlreadySaved = true
			break
		}
	}

	type recoveryChoice struct {
		id    string
		label string
	}
	var choices []recoveryChoice

	if failKind == pushAuthRepoNotFound {
		fmt.Println()
		uiWarn(uiBold("Repository not found — check whether the remote URL is misspelled or belongs to another account:"))
		if remoteRaw != "" {
			uiKV("Remote URL", remoteRaw)
		}
		uiKV("Note", "GitHub/GitLab return 'Repository not found' both for nonexistent URLs and for private repos under a different account.")
		choices = append(choices, recoveryChoice{
			id:    "cancel",
			label: "Cancel and check remote URL / create repository first (no config changes)",
		})
	}

	if remoteOwner != "" && !ownerAlreadySaved {
		choices = append(choices, recoveryChoice{
			id:    "signin-new",
			label: fmt.Sprintf("Sign in to '%s' (or another new account via Browser / PAT) & retry push", remoteOwner),
		})
	}
	if len(accounts) > 0 {
		choices = append(choices, recoveryChoice{
			id:    "switch",
			label: "Switch this repository to an existing GitMultiverse account & retry push",
		})
	}
	if remoteOwner == "" || ownerAlreadySaved {
		choices = append(choices, recoveryChoice{
			id:    "signin-new",
			label: "Sign in to a new GitHub / GitLab account (Browser / PAT) & retry push",
		})
	}
	if len(accounts) > 0 {
		choices = append(choices, recoveryChoice{
			id:    "refresh-token",
			label: "Update / re-authenticate token for an existing account & retry push",
		})
	}
	if failKind != pushAuthRepoNotFound {
		choices = append(choices, recoveryChoice{
			id:    "cancel",
			label: "Cancel (keep error and exit without changing config)",
		})
	}

	labels := make([]string, len(choices))
	for i, c := range choices {
		labels[i] = c.label
	}

	targetDesc := remoteHost
	if remoteOwner != "" {
		targetDesc = remoteHost + "/" + remoteOwner
	}
	promptTitle := fmt.Sprintf("Fix authentication for %s and retry push now?", targetDesc)
	if failKind == pushAuthRepoNotFound {
		promptTitle = fmt.Sprintf("How would you like to proceed for %s?", targetDesc)
	}
	fmt.Println()
	sel, err := SelectOption(promptTitle, labels, 0)
	if err != nil {
		return false, err
	}

	var targetAcc *models.Account
	switch choices[sel].id {
	case "cancel":
		return false, nil

	case "signin-new":
		acc, cErr := connectAccountInteractiveCLI(ctx, db, user, remoteHost, remoteOwner)
		if cErr != nil {
			return false, cErr
		}
		targetAcc = acc

	case "switch":
		defaultIdx := 0
		for i, a := range accounts {
			if remoteOwner != "" && (strings.EqualFold(a.Username, remoteOwner) || strings.EqualFold(a.Name, remoteOwner)) {
				defaultIdx = i
				break
			}
		}
		acc, addNew, sErr := SelectAccountOrAdd(accounts, "Select account to bind to this repository:", defaultIdx)
		if sErr != nil {
			return false, sErr
		}
		if addNew {
			acc, sErr = connectAccountInteractiveCLI(ctx, db, user, remoteHost, remoteOwner)
			if sErr != nil {
				return false, sErr
			}
		}
		targetAcc = acc

	case "refresh-token":
		acc, sErr := SelectAccount(accounts, "Select account whose token you want to update:", 0)
		if sErr != nil {
			return false, sErr
		}
		if strings.EqualFold(acc.Provider, models.ProviderGitHub) && isGHCLIAvailable() {
			mIdx, mErr := SelectOption("How would you like to authenticate "+acc.Name+"?", []string{
				"Sign in with Browser via GitHub CLI ('gh')",
				"Paste a new Personal Access Token (PAT)",
			}, 0)
			if mErr != nil {
				return false, mErr
			}
			if mIdx == 0 {
				if updated, gErr := loginViaGHCLIAndImport(ctx, db, user, remoteHost, acc.Username); gErr == nil && updated != nil {
					targetAcc = updated
				} else if gErr != nil {
					return false, gErr
				}
			}
		}
		if targetAcc == nil {
			tok, tErr := InputPassword(fmt.Sprintf("Paste new Personal Access Token for %s:", acc.Name), true)
			if tErr != nil {
				return false, tErr
			}
			if err := services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "pat"); err != nil {
				return false, fmt.Errorf("%s", services.RedactSecretsFromText(err.Error(), tok))
			}
			uiSuccess(fmt.Sprintf("Updated encrypted token for %s.", uiBold(acc.Name)))
			targetAcc = acc
		}
	}

	if targetAcc == nil {
		return false, nil
	}

	// Ensure chosen account has push auth ready; if user hits Ctrl+C, abort BEFORE touching .git/config!
	_, _, cancelled := ensureAccountAuthInInit(ctx, db, user, targetAcc, "", false)
	if cancelled {
		fmt.Println("\n  Cancelled. Repository configuration left untouched.")
		return false, nil
	}

	// Permanently bind this repository to targetAcc so the error never recurs on future pushes.
	if _, swErr := services.SwitchProfile(db, ctx, user.ID, targetAcc.Name, services.ScopeLocal, "."); swErr != nil {
		return false, fmt.Errorf("failed to bind '%s' to this repository: %w", targetAcc.Name, swErr)
	}
	uiSuccess(fmt.Sprintf("Bound this repository permanently to %s <%s>.", uiBold(targetAcc.Name), targetAcc.Email))
	uiInfo("Retrying 'git " + redactPushArgsForDisplay(gitArgs) + "'...")

	retryCmd := exec.Command("git", gitArgs...)
	retryCmd.Stdin = os.Stdin
	retryCmd.Stdout = os.Stdout
	retryCmd.Stderr = os.Stderr
	if rErr := retryCmd.Run(); rErr != nil {
		return false, rErr
	}
	uiSuccess(fmt.Sprintf("Push succeeded! '%s' is saved for this repo — future pushes will work automatically.", targetAcc.Name))
	return true, nil
}

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Safely pull remote changes or route encrypted work to paired devices",
	Long: `Runs 'git pull --rebase --autostash' cleanly after verifying there is no stale
.git/index.lock, preserving dirty uncommitted edits automatically. Optionally syncs
with an 'upstream' remote when working on open-source forks, or pass --device to run
smart adaptive peer/shelf routing (Direct LAN first -> mapped Sync Folder).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		toDevice, _ := cmd.Flags().GetBool("device")
		if toDevice {
			peerAddr, _ := cmd.Flags().GetString("addr")
			includeEnv, _ := cmd.Flags().GetBool("include-env")
			passphrase, _ := cmd.Flags().GetString("passphrase")
			cfg := services.LoadSyncConfig()
			res, err := services.RouteSmartSync(cmd.Context(), services.ShelfExportOptions{
				RepoDir:    ".",
				Passphrase: passphrase,
				IncludeEnv: includeEnv,
			}, cfg, peerAddr)
			if err != nil {
				return err
			}
			fmt.Printf("  Synced via [%s]: %s\n", res.RouteUsed, res.Detail)
			return nil
		}
		upstream, _ := cmd.Flags().GetBool("upstream")
		return runSafeSync(".", upstream)
	},
}

func runSafeSync(repoDir string, fromUpstream bool) error {
	if locked, stale, lockPath, _ := services.CheckRepoIndexLock(repoDir); locked && stale {
		fmt.Printf("  Found stale lock %s — removing safely...\n", lockPath)
		if _, err := services.ClearStaleIndexLock(repoDir); err != nil {
			return err
		}
	}

	remote := "origin"
	if fromUpstream {
		remote = "upstream"
	} else if _, err := services.HiddenCmd("git", "-C", repoDir, "remote", "get-url", "origin").Output(); err != nil {
		return fmt.Errorf("no 'origin' remote configured in this repository")
	}

	args := []string{"-C", repoDir, "pull", "--rebase", "--autostash"}
	if fromUpstream {
		brOut, _ := services.HiddenCmd("git", "-C", repoDir, "symbolic-ref", "--short", "HEAD").Output()
		br := strings.TrimSpace(string(brOut))
		if br == "" {
			br = "main"
		}
		args = append(args, remote, br)
	}

	fmt.Printf("  Syncing safely (%s)...\n", strings.Join(args[2:], " "))
	c := exec.Command("git", args...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		fmt.Println("\n  ℹ️  Sync paused (likely a merge conflict). Options:")
		fmt.Println("     • Resolve conflict markers in files, then run:  git add . && git rebase --continue")
		fmt.Println("     • Cancel & go back cleanly right now:         git rebase --abort")
		return err
	}
	fmt.Println("✅ Branch synced cleanly!")
	return nil
}

var undoCmd = &cobra.Command{
	Use:   "undo",
	Short: "Ctrl+Z for Git: fix last commit, move unpushed commits to branch, or recover dropped commits",
	Long: `Friendly step-by-step Git recovery without cryptic reflog/reset commands:
- Amend last commit message or forgot-a-file cleanly
- Move unpushed commits off main onto a new feature branch
- Re-author unpushed wrong-email commits
- Recover recently dropped/reset commits cleanly from reflog`,
	RunE: func(cmd *cobra.Command, args []string) error {
		moveBranch, _ := cmd.Flags().GetString("move")
		if moveBranch != "" {
			return moveUnpushedToBranch(".", moveBranch)
		}
		if !IsInteractiveTTY() {
			return fmt.Errorf("non-interactive mode requires --move <branch> (e.g. gitm undo --move feat/my-work)")
		}

		idx, err := SelectOption("Ctrl+Z for Git — what do you want to undo or rescue?", []string{
			"Fix last commit message (safe amend)",
			"Undo last commit safely (keep all file edits staged!)",
			"Move unpushed commits onto a new feature branch",
			"Fix wrong email on unpushed commits",
			"Recover recently lost commits / branch (human reflog)",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}

		switch idx {
		case 0:
			msg, iErr := InputString("Enter corrected last commit message:", "", true)
			if iErr != nil {
				return iErr
			}
			services.EnsureUndoSafetyRef(".", "pre-amend")
			c := exec.Command("git", "commit", "--amend", "-m", msg)
			c.Stdin = os.Stdin
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		case 1:
			msg, uErr := services.UndoLastCommitSoft(".")
			if uErr != nil {
				return uErr
			}
			fmt.Println("✅ " + msg)
			return nil
		case 2:
			branchName, bErr := InputString("New feature branch name (e.g. feat/auth):", "", true)
			if bErr != nil {
				return bErr
			}
			return moveUnpushedToBranch(".", branchName)
		case 3:
			return fixCmd.RunE(fixCmd, nil)
		case 4:
			out, rErr := services.HiddenCmd("git", "reflog", "-n", "12", "--format=%h | %cr | %gs").Output()
			if rErr != nil {
				return fmt.Errorf("failed to inspect reflog: %w", rErr)
			}
			var entries []string
			var hashes []string
			for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				entries = append(entries, line)
				hashes = append(hashes, strings.TrimSpace(strings.SplitN(line, "|", 2)[0]))
			}
			if len(entries) == 0 {
				return fmt.Errorf("no reflog checkpoints found")
			}
			selIdx, sErr := SelectOption("Choose checkpoint to restore onto a safe recovery branch:", entries, 0)
			if sErr != nil {
				return sErr
			}
			recBranch := fmt.Sprintf("rescue-%s", hashes[selIdx])
			c := exec.Command("git", "switch", "-c", recBranch, hashes[selIdx])
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				return err
			}
			fmt.Printf("✅ Restored checkpoint %s onto new branch '%s' (nothing overwritten!).\n", hashes[selIdx], recBranch)
			return nil
		}
		return nil
	},
}

func moveUnpushedToBranch(repoDir, newBranch string) error {
	cleanBranch := strings.TrimSpace(newBranch)
	if cleanBranch == "" {
		return fmt.Errorf("branch name cannot be empty")
	}
	info, err := pkgGit.ResolveGitDir(repoDir)
	if err != nil {
		return fmt.Errorf("not a valid Git repository: %w", err)
	}
	root := info.TopLevel

	// R13: Require clean working tree before rewinding the source branch.
	wt, wErr := services.GetRepoWorkingTree(root)
	if wErr != nil {
		return wErr
	}
	if !wt.Clean {
		return fmt.Errorf("working tree has uncommitted changes (%d file(s)); commit, stash, or checkpoint before running 'gitm undo --move %s'", len(wt.Files), cleanBranch)
	}

	srcBranchOut, bErr := pkgGit.SafeReadOnly(root, "symbolic-ref", "--short", "HEAD").Output()
	if bErr != nil {
		return fmt.Errorf("cannot move unpushed commits from detached HEAD; check out a branch first")
	}
	srcBranch := strings.TrimSpace(string(srcBranchOut))
	if srcBranch == cleanBranch {
		return fmt.Errorf("target branch %q is the same as the current branch", cleanBranch)
	}

	headOut, hErr := pkgGit.SafeReadOnly(root, "rev-parse", "HEAD").Output()
	if hErr != nil {
		return fmt.Errorf("repository has no commits to move yet")
	}
	headSHA := strings.TrimSpace(string(headOut))

	// Resolve safe rewind target for source branch:
	// 1. Upstream tracking ref (@{u})
	// 2. Remote origin/<srcBranch> merge-base
	// 3. Oldest unpushed commit's parent (--not --remotes)
	// 4. Local-only fallback: HEAD~1
	rewindSHA := ""
	if upOut, uErr := pkgGit.SafeReadOnly(root, "rev-parse", "--verify", "@{u}").Output(); uErr == nil {
		rewindSHA = strings.TrimSpace(string(upOut))
	} else if mbOut, mErr := pkgGit.SafeReadOnly(root, "merge-base", "HEAD", "refs/remotes/origin/"+srcBranch).Output(); mErr == nil {
		rewindSHA = strings.TrimSpace(string(mbOut))
	} else if unpOut, rErr := pkgGit.SafeReadOnly(root, "rev-list", "--reverse", "HEAD", "--not", "--remotes").Output(); rErr == nil {
		lines := strings.Fields(strings.TrimSpace(string(unpOut)))
		if len(lines) > 0 {
			if pOut, pErr := pkgGit.SafeReadOnly(root, "rev-parse", "--verify", lines[0]+"^").Output(); pErr == nil {
				rewindSHA = strings.TrimSpace(string(pOut))
			}
		}
	}
	if rewindSHA == "" {
		if pOut, pErr := pkgGit.SafeReadOnly(root, "rev-parse", "--verify", "HEAD~1").Output(); pErr == nil {
			rewindSHA = strings.TrimSpace(string(pOut))
		}
	}
	if rewindSHA == "" {
		return fmt.Errorf("cannot rewind source branch %q: HEAD has no parent commit or upstream base to rewind to", srcBranch)
	}
	if rewindSHA == headSHA {
		return fmt.Errorf("no unpushed commits on %q to move (HEAD %s already matches upstream base)", srcBranch, shortHash(headSHA))
	}

	// Create automatic safety checkpoint BEFORE moving refs.
	cp, cpErr := services.CreateCheckpoint(root, "Before undo --move "+cleanBranch, false)
	if cpErr != nil {
		return fmt.Errorf("failed to create safety checkpoint before moving commits: %w", cpErr)
	}
	services.EnsureUndoSafetyRef(root, "pre-move-"+cleanBranch)

	// Create and switch to the new branch at headSHA
	if out, sErr := pkgGit.Safe(root, "switch", "-c", cleanBranch).CombinedOutput(); sErr != nil {
		return fmt.Errorf("create branch %s: %s (%w)", cleanBranch, strings.TrimSpace(string(out)), sErr)
	}

	// Atomically rewind source branch ref using CAS (`update-ref <ref> <new> <old>`)
	if out, uErr := pkgGit.Safe(root, "update-ref", "refs/heads/"+srcBranch, rewindSHA, headSHA).CombinedOutput(); uErr != nil {
		return fmt.Errorf("created %s at %s, but failed to rewind %s: %s (%w)", cleanBranch, shortHash(headSHA), srcBranch, strings.TrimSpace(string(out)), uErr)
	}

	// Verify final SHAs on both branches
	gotTarget, _ := pkgGit.SafeReadOnly(root, "rev-parse", "refs/heads/"+cleanBranch).Output()
	gotSrc, _ := pkgGit.SafeReadOnly(root, "rev-parse", "refs/heads/"+srcBranch).Output()
	targetFinal := strings.TrimSpace(string(gotTarget))
	srcFinal := strings.TrimSpace(string(gotSrc))
	if targetFinal != headSHA || srcFinal != rewindSHA {
		return fmt.Errorf("post-move verification mismatch: %s=%s (want %s), %s=%s (want %s)", cleanBranch, shortHash(targetFinal), shortHash(headSHA), srcBranch, shortHash(srcFinal), shortHash(rewindSHA))
	}

	fmt.Printf("✅ Moved unpushed commits onto branch '%s' (%s)\n", cleanBranch, shortHash(targetFinal))
	fmt.Printf("   Rewound '%s' back to %s\n", srcBranch, shortHash(srcFinal))
	fmt.Printf("   Safety checkpoint: %s\n", cp.ID)
	return nil
}

var guiCmd = &cobra.Command{
	Use:     "gui [path]",
	Aliases: []string{"open", "ui"},
	Short:   "Launch GitMultiverse Desktop Workbench directly on this repository",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		target := "."
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			target = args[0]
		}
		if err := services.LaunchDesktopWorkbench(target); err != nil {
			return err
		}
		fmt.Println("🚀 Launching GitMultiverse Desktop Workbench...")
		return nil
	},
}

func init() {
	pushCmd.Flags().BoolP("yes", "y", false, "Skip interactive pre-push confirmations")
	pushCmd.Flags().Bool("force-with-lease", false, "Safe force push (--force-with-lease)")
	pushCmd.Flags().Bool("tags", false, "Push all local tags")
	pushCmd.Flags().Bool("follow-tags", false, "Push annotated tags reachable from pushed commits")
	pushCmd.Flags().BoolP("set-upstream", "u", false, "Set upstream tracking branch")
	pushCmd.Flags().Bool("no-verify", false, "Pass --no-verify to git push (does not bypass secret protection)")
	pushCmd.Flags().Bool("allow-secrets", false, "Explicitly override unpushed secret/sensitive-file push protection")

	syncCmd.Flags().Bool("upstream", false, "Pull/rebase directly from 'upstream' fork remote")
	syncCmd.Flags().Bool("device", false, "Sync repository snapshot cleanly via smart LAN/Sync-Folder router")
	syncCmd.Flags().String("addr", "", "Optional target LAN peer address (ip:port) when using --device")
	syncCmd.Flags().Bool("include-env", false, "Carry encrypted .env pocket when syncing via --device")
	syncCmd.Flags().String("passphrase", "", "Optional encryption passphrase for portable --device sync")
	undoCmd.Flags().String("move", "", "Move current unpushed work immediately onto a new branch")

	RootCmd.AddCommand(pushCmd)
	RootCmd.AddCommand(syncCmd)
	RootCmd.AddCommand(undoCmd)
	RootCmd.AddCommand(guiCmd)
}

var _ = config.NewConfig
