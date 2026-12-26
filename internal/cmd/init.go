package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init [path]",
	Short: "Initialize a new Git repository with your chosen account in any folder",
	Long: `Initialize a Git repository in any folder, pick your preferred GitMultiverse
account (creating or importing one inline if none exist yet), guard against
initializing inside asset subfolders or nested repos, seed a clean .gitignore,
configure ergonomic defaults (-b main, core.longpaths, push.autoSetupRemote),
and optionally verify push auth or attach an origin remote.

Examples:
  gitm init
  gitm init .
  gitm init ./my-app --account work --remote https://github.com/org/my-app.git`,
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		ctx := context.Background()
		userRepo := repository.NewUserRepository(db)
		user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return fmt.Errorf("failed to initialize user profile: %w", err)
		}

		accountArg, _ := cmd.Flags().GetString("account")
		remoteFlag, _ := cmd.Flags().GetString("remote")
		authFlag, _ := cmd.Flags().GetString("auth")
		branchFlag, _ := cmd.Flags().GetString("branch")
		yesFlag, _ := cmd.Flags().GetBool("yes")
		if strings.TrimSpace(branchFlag) == "" {
			branchFlag = "main"
		}

		accounts, err := ensureAccountsAvailableInteractive(ctx, db, user, yesFlag || accountArg != "")
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}

		targetPath := "."
		if len(args) >= 1 && strings.TrimSpace(args[0]) != "" {
			targetPath = args[0]
		}
		absTarget, _ := filepath.Abs(targetPath)
		cleanTarget := filepath.Clean(absTarget)
		if vol := filepath.VolumeName(cleanTarget); cleanTarget == vol+string(filepath.Separator) || cleanTarget == string(filepath.Separator) {
			return fmt.Errorf("refusing to run git init on drive/filesystem root %q", cleanTarget)
		}
		if home, hErr := os.UserHomeDir(); hErr == nil && strings.EqualFold(cleanTarget, filepath.Clean(home)) {
			return fmt.Errorf("refusing to run git init directly in your home folder %q; choose a project folder instead", cleanTarget)
		}

		base := strings.ToLower(filepath.Base(absTarget))
		switch base {
		case "images", "img", "assets", "css", "js", "styles", "fonts", "media", "public", "static", "icons", "node_modules":
			parent := filepath.Dir(absTarget)
			if _, statErr := os.Stat(filepath.Join(parent, ".git")); os.IsNotExist(statErr) && !yesFlag && !services.IsNonInteractiveEnv() {
				fmt.Printf("\n  ⚠️  Notice: '%s' looks like an asset/resource subfolder of '%s'.\n", absTarget, parent)
				ok, cErr := Confirm(fmt.Sprintf("Initialize Git in parent folder '%s' instead?", parent), true)
				if cErr == nil && ok {
					absTarget = parent
				}
			}
		}

		// Warn if target directory sits inside an existing tracked Git repository.
		if !yesFlag && !services.IsNonInteractiveEnv() {
			parent := filepath.Dir(absTarget)
			if out, rErr := services.HiddenCmd("git", "-C", parent, "rev-parse", "--show-toplevel").Output(); rErr == nil {
				outerRoot := strings.TrimSpace(string(out))
				if outerRoot != "" && !strings.EqualFold(filepath.Clean(outerRoot), filepath.Clean(absTarget)) {
					fmt.Printf("\n  ⚠️  Notice: This folder is already inside an existing Git repository (%s).\n", outerRoot)
					ok, cErr := Confirm("Create an embedded Git repository here anyway?", false)
					if cErr != nil || !ok {
						fmt.Println("\n  Cancelled.")
						return nil
					}
				}
			}
		}

		var selectedAcc *models.Account
		if accountArg != "" {
			var rErr error
			selectedAcc, rErr = resolveAccountByArg(ctx, db, accountArg)
			if rErr != nil {
				return rErr
			}
		} else if !IsInteractiveTTY() {
			// R15: In non-interactive mode, check if a directory rule matches absTarget (safe default);
			// otherwise require --account <name> or --yes.
			if rules, rErr := services.ListDirectoryRules(); rErr == nil {
				cleanAbs := filepath.ToSlash(filepath.Clean(absTarget))
				for _, rule := range rules {
					ruleDir := strings.TrimRight(filepath.ToSlash(filepath.Clean(rule.Directory)), "/")
					if ruleDir != "" && (strings.EqualFold(cleanAbs, ruleDir) || strings.HasPrefix(strings.ToLower(cleanAbs), strings.ToLower(ruleDir)+"/")) {
						for i := range accounts {
							if strings.EqualFold(accounts[i].Name, rule.AccountName) || (rule.Email != "" && strings.EqualFold(accounts[i].Email, rule.Email)) {
								selectedAcc = &accounts[i]
								fmt.Printf("  Auto-selected account '%s' from directory rule (%s).\n", selectedAcc.Name, rule.Directory)
								break
							}
						}
						if selectedAcc != nil {
							break
						}
					}
				}
			}
			if selectedAcc == nil {
				if !yesFlag {
					return fmt.Errorf("non-interactive mode requires --account <name> (or --yes to use default account)")
				}
				for i := range accounts {
					if accounts[i].IsDefault {
						selectedAcc = &accounts[i]
						break
					}
				}
				if selectedAcc == nil {
					selectedAcc = &accounts[0]
				}
				fmt.Printf("  Auto-selected default account '%s' (--yes).\n", selectedAcc.Name)
			}
		} else if yesFlag {
			for i := range accounts {
				if accounts[i].IsDefault {
					selectedAcc = &accounts[i]
					break
				}
			}
			if selectedAcc == nil {
				selectedAcc = &accounts[0]
			}
		} else {
			uiBanner("GitMultiverse · Initialize Repository", fmt.Sprintf("Target folder: %s", absTarget))
			defaultIdx := 0
			for i, acc := range accounts {
				if acc.IsDefault {
					defaultIdx = i
					break
				}
			}
			var addNew bool
			selectedAcc, addNew, err = SelectAccountOrAdd(accounts, "Select account for this repository:", defaultIdx)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			if addNew {
				hintHost := ""
				hintUser := ""
				if remoteFlag != "" {
					p := pkgGit.ParseURL(remoteFlag)
					hintHost = p.Host
					hintUser = p.Owner
				}
				selectedAcc, err = connectAccountInteractiveCLI(ctx, db, user, hintHost, hintUser)
				if err != nil {
					if IsInterrupt(err) {
						fmt.Println("\n  Cancelled.")
						return nil
					}
					return err
				}
			}
		}

		if err := os.MkdirAll(absTarget, 0755); err != nil {
			return fmt.Errorf("create target folder: %w", err)
		}

		fmt.Printf("\n  Initializing '%s' (branch: %s) with %s (%s)...\n", absTarget, branchFlag, selectedAcc.Name, selectedAcc.AuthorName())
		gitInit := exec.Command("git", "init", "-b", branchFlag, "--", absTarget)
		gitInit.Stdout = os.Stdout
		gitInit.Stderr = os.Stderr
		if err := gitInit.Run(); err != nil {
			// Fallback for older Git binaries without `-b <branch>`
			fallbackInit := exec.Command("git", "init", "--", absTarget)
			fallbackInit.Stdout = os.Stdout
			fallbackInit.Stderr = os.Stderr
			if fbErr := fallbackInit.Run(); fbErr != nil {
				return fmt.Errorf("git init failed: %w", fbErr)
			}
		}

		applyRepoErgonomicDefaults(absTarget)
		createdGitignore := seedMinimalGitignore(absTarget)
		_ = services.SetAutoShadowEnabled(absTarget, true)
		autoShadowHookInstalled := false
		if !services.IsGlobalHookInstalled() && !services.IsRepoHookInstalled(absTarget) {
			if services.InstallRepoPreCommitHook(absTarget) == nil {
				autoShadowHookInstalled = true
			}
		}
		initialShadowRes, _ := services.AutoShadowRepoEnvFiles(absTarget, services.AutoShadowOptions{})

		hasPAT, hasSSH, authCancelled := ensureAccountAuthInInit(ctx, db, user, selectedAcc, authFlag, yesFlag)
		if authCancelled {
			fmt.Println("\n  Cancelled.")
			return nil
		}

		res, err := services.SwitchProfile(db, ctx, user.ID, selectedAcc.Name, services.ScopeLocal, absTarget)
		if err != nil {
			return fmt.Errorf("failed to bind local identity: %w", err)
		}

		remoteURL := strings.TrimSpace(remoteFlag)
		if remoteURL == "" && !yesFlag && IsInteractiveTTY() {
			if inputRemote, rErr := InputString("Remote origin URL (optional, press Enter to skip):", "", false); rErr == nil {
				remoteURL = strings.TrimSpace(inputRemote)
			}
		}
		isSSHRemote := false
		if remoteURL != "" {
			parsedRemote := pkgGit.ParseURL(remoteURL)
			isSSHRemote = parsedRemote.Protocol == "ssh" || strings.HasPrefix(strings.ToLower(remoteURL), "git@") || strings.HasPrefix(strings.ToLower(remoteURL), "ssh://")
			// R14: Preserve user's existing ~/.ssh/config Host aliases verbatim — never silently clobber custom aliases.
			if isSSHRemote && !services.IsSSHConfigHostAlias(parsedRemote.Host) && res.SSHHostAlias != "" {
				if rewritten, rwErr := services.RewriteRemoteToSSH(remoteURL, res.SSHHostAlias); rwErr == nil {
					remoteURL = rewritten
				}
			}
			if _, rErr := pkgGit.SafeReadOnly(absTarget, "remote", "get-url", "origin").Output(); rErr == nil {
				_ = pkgGit.Safe(absTarget, "remote", "set-url", "origin", remoteURL).Run()
			} else {
				_ = pkgGit.Safe(absTarget, "remote", "add", "origin", remoteURL).Run()
			}
			if !isSSHRemote && !res.CredentialHelper {
				if services.EnsureGitCredentialHelper() == nil {
					res.CredentialHelper = true
				}
			}
		}
		if syncCfg := services.LoadSyncConfig(); syncCfg.AutoWatchNewRepos {
			_ = services.AddWatchedRepoToSyncConfig(absTarget)
		}

		fmt.Println()
		uiSuccess(uiBold("Repository initialized & account bound!"))
		uiKV("Path", absTarget)
		uiKV("Branch", branchFlag)
		uiKV("Identity", fmt.Sprintf("%s <%s> (%s)", res.DisplayName, res.Email, selectedAcc.Name))
		if createdGitignore {
			uiKV("Safeguard", "Seeded clean .gitignore (.env* protected)")
		}
		if initialShadowRes != nil && (len(initialShadowRes.Created) > 0 || len(initialShadowRes.Updated) > 0) {
			changed := append([]string{}, initialShadowRes.Created...)
			changed = append(changed, initialShadowRes.Updated...)
			uiKV("Env Vault", fmt.Sprintf("Auto-encrypted %s (auto-updates on git commit)", strings.Join(changed, ", ")))
		} else if autoShadowHookInstalled {
			uiKV("Env Vault", "Zero-command .env auto-shadow enabled on git commit")
		} else {
			uiKV("Env Vault", "Zero-command .env auto-shadow enabled (gitmultiverse.autoShadowEnv=true)")
		}
		if remoteURL != "" {
			uiKV("Remote", "origin -> "+remoteURL)
		}
		switch {
		case isSSHRemote:
			if res.SSHKey != "" {
				uiKV("Push Auth", fmt.Sprintf("Ready (SSH key %s bound)", res.SSHKey))
			} else {
				uiKV("Push Auth", "Ready (SSH remote configured)")
			}
		case remoteURL != "" && (strings.HasPrefix(strings.ToLower(remoteURL), "https://") || strings.HasPrefix(strings.ToLower(remoteURL), "http://")):
			if hasPAT {
				uiKV("Push Auth", "Ready (HTTPS token verified & !gitm credential isolated)")
			} else if res.CredentialHelper {
				uiKV("Push Auth", "HTTPS isolated (will prompt to sign in on first git push)")
			} else {
				uiKV("Push Auth", "HTTPS remote (will prompt automatically on your first git push)")
			}
		case hasPAT && hasSSH:
			uiKV("Push Auth", "Ready (HTTPS PAT + SSH key configured)")
		case hasPAT:
			uiKV("Push Auth", "Ready (HTTPS via !gitm credential helper)")
		case hasSSH:
			uiKV("Push Auth", fmt.Sprintf("Ready (SSH key %s bound)", res.SSHKey))
		case res.CredentialHelper:
			uiKV("Push Auth", "Credential helper isolated (run 'gitm auth login' or push when ready)")
		default:
			uiKV("Push Auth", "Will prompt automatically on your first git push")
		}
		fmt.Println()
		return nil
	},
}

func init() {
	initCmd.Flags().StringP("account", "a", "", "Account profile name or email to bind")
	initCmd.Flags().String("remote", "", "Optional origin remote URL to attach immediately")
	initCmd.Flags().String("auth", "", "Auth setup preference during init (auto, pat, ssh, oauth)")
	initCmd.Flags().StringP("branch", "b", "main", "Initial branch name")
	initCmd.Flags().BoolP("yes", "y", false, "Skip interactive prompts and use default account / given folder")
	RootCmd.AddCommand(initCmd)
}
