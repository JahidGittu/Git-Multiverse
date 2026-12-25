package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var authRefreshCmd = &cobra.Command{
	Use:   "refresh [account]",
	Short: "Inspect and upgrade GitHub token permission scopes safely",
	Long: `Inspect live GitHub permissions on an account's stored token and upgrade scopes
(such as 'workflow' for .github/workflows pushes, 'admin:public_key' for SSH uploads,
or opt-in 'delete_repo') without leaving GitMultiverse.

By default, GitMultiverse keeps least-privilege core scopes and prompts before adding
sensitive permissions like delete_repo. You can refresh via built-in browser OAuth Device Flow,
a pre-filled Classic PAT link, or --token.`,
	Example: `  gitm auth refresh PTTABD -s workflow
  gitm auth refresh JahidGittu -s workflow,admin:public_key
  gitm auth refresh PTTABD -s delete_repo --yes
  gitm auth refresh PTTABD --remove delete_repo
  gitm auth refresh PTTABD --show-url -s delete_repo
  gitm auth refresh PTTABD --token ghp_xxx --scope workflow`,
	Args: cobra.MaximumNArgs(1),
	RunE: runAuthRefresh,
}

func init() {
	f := authRefreshCmd.Flags()
	f.StringP("account", "a", "", "Account label, username, email, or ID to refresh")
	f.StringSliceP("scope", "s", nil, "Scopes to add (repeatable or comma-separated: workflow,admin:public_key,gist,delete_repo)")
	f.StringSlice("remove", nil, "Scopes to remove when downgrading permissions (e.g., --remove delete_repo)")
	f.Bool("exact", false, "Use the exact --scope list instead of adding onto current scopes")
	f.String("token", "", "Provide refreshed GitHub token directly (skips browser prompt)")
	f.String("client-id", "", "OAuth App Client ID override for GitHub Device Flow")
	f.Bool("pat", false, "Open pre-filled GitHub Classic PAT creation page instead of OAuth Device Flow")
	f.Bool("gh", false, "Also run interactive 'gh auth refresh' when GitHub CLI is installed")
	f.Bool("show-url", false, "Show resolved scopes, pre-filled PAT URL, and gh command without modifying credentials")
	f.Bool("offline", false, "Skip live GitHub scope probe before planning scopes")
	f.BoolP("yes", "y", false, "Confirm sensitive scope additions without interactive confirmation")
	f.Bool("json", false, "Output structured JSON result")
}

type authRefreshPreviewJSON struct {
	AccountName   string   `json:"accountName"`
	Username      string   `json:"username"`
	BeforeScopes  []string `json:"beforeScopes"`
	TargetScopes  []string `json:"targetScopes"`
	AddedScopes   []string `json:"addedScopes"`
	Sensitive     []string `json:"sensitiveScopes,omitempty"`
	PATCreateURL  string   `json:"patCreateUrl"`
	GHCommand     string   `json:"ghCommand"`
	GHCLIDetected bool     `json:"ghCliDetected"`
}

func runAuthRefresh(cmd *cobra.Command, args []string) error {
	apiBase := strings.TrimSpace(os.Getenv("GITM_GITHUB_API_BASE"))
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	return executeAuthRefresh(cmd, args, apiBase)
}

func executeAuthRefresh(cmd *cobra.Command, args []string, apiBase string) error {
	accountArg, _ := cmd.Flags().GetString("account")
	if len(args) > 0 && strings.TrimSpace(accountArg) == "" {
		accountArg = args[0]
	}
	addScopes, _ := cmd.Flags().GetStringSlice("scope")
	removeScopes, _ := cmd.Flags().GetStringSlice("remove")
	exact, _ := cmd.Flags().GetBool("exact")
	tokenFlag, _ := cmd.Flags().GetString("token")
	clientIDOverride, _ := cmd.Flags().GetString("client-id")
	usePATMode, _ := cmd.Flags().GetBool("pat")
	syncGHCLI, _ := cmd.Flags().GetBool("gh")
	showURLOnly, _ := cmd.Flags().GetBool("show-url")
	offlineOnly, _ := cmd.Flags().GetBool("offline")
	assumeYes, _ := cmd.Flags().GetBool("yes")
	jsonOut, _ := cmd.Flags().GetBool("json")

	tokenFlag = strings.TrimSpace(tokenFlag)
	if !showURLOnly && tokenFlag == "" && !syncGHCLI && !IsInteractiveTTY() {
		return errNonInteractivePrompt("re-authorize GitHub permissions in browser (use --token <PAT>, --show-url, or run interactively)")
	}
	if syncGHCLI && !showURLOnly && tokenFlag == "" && !IsInteractiveTTY() {
		return errNonInteractivePrompt("run interactive 'gh auth refresh' (use --show-url to print the exact gh command)")
	}

	db, err := initDB()
	if err != nil {
		return err
	}
	ctx := context.Background()
	user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		return err
	}

	accRepo := repository.NewAccountRepository(db)
	allAccounts, err := accRepo.FindByUserID(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("load accounts: %w", err)
	}
	var ghAccounts []models.Account
	for _, a := range allAccounts {
		if strings.EqualFold(a.Provider, models.ProviderGitHub) {
			ghAccounts = append(ghAccounts, a)
		}
	}
	if len(ghAccounts) == 0 {
		return errors.New("no GitHub accounts found — sign in first with 'gitm auth github'")
	}

	var targetAcc *models.Account
	if strings.TrimSpace(accountArg) != "" {
		resolved, rErr := resolveAccountByArg(ctx, db, accountArg)
		if rErr != nil {
			return rErr
		}
		if !strings.EqualFold(resolved.Provider, models.ProviderGitHub) {
			return fmt.Errorf("account '%s' uses provider %q; GitHub scope refresh applies to GitHub accounts", resolved.Name, resolved.Provider)
		}
		targetAcc = resolved
	} else if len(ghAccounts) == 1 {
		targetAcc = &ghAccounts[0]
	} else {
		if !IsInteractiveTTY() {
			return errNonInteractivePrompt("select GitHub account (pass --account <name> or positional account argument)")
		}
		defIdx := 0
		for i, a := range ghAccounts {
			if a.IsDefault {
				defIdx = i
				break
			}
		}
		chosen, sErr := SelectAccount(ghAccounts, "Select GitHub account to inspect/refresh permissions", defIdx)
		if sErr != nil {
			return sErr
		}
		targetAcc = chosen
	}

	liveProbe := targetAcc != nil && !offlineOnly && !showURLOnly
	status, stErr := services.InspectAccountPermissionStatusAt(db, ctx, apiBase, user.ID, targetAcc.ID, liveProbe)
	if stErr != nil {
		return stErr
	}

	beforeScopes := status.EffectiveScopes
	hasExplicitScopeFlags := cmd.Flags().Changed("scope") || cmd.Flags().Changed("remove") || exact

	var targetScopes []string
	if hasExplicitScopeFlags {
		merged, mErr := services.MergeGitHubScopes(beforeScopes, addScopes, removeScopes, exact)
		if mErr != nil {
			return mErr
		}
		targetScopes = merged
	} else if showURLOnly {
		merged, mErr := services.MergeGitHubScopes(beforeScopes, nil, nil, false)
		if mErr != nil {
			return mErr
		}
		targetScopes = merged
	} else if tokenFlag != "" {
		// Direct --token passed without -s filters: keep currently known scopes (or safe defaults) as reference.
		merged, mErr := services.MergeGitHubScopes(beforeScopes, nil, nil, false)
		if mErr != nil {
			return mErr
		}
		targetScopes = merged
	} else {
		if !IsInteractiveTTY() {
			return errNonInteractivePrompt("choose GitHub permissions (pass -s/--scope such as -s workflow,admin:public_key)")
		}
		chosenScopes, selErr := promptInteractiveScopeSelection(targetAcc, status)
		if selErr != nil {
			return selErr
		}
		targetScopes = chosenScopes
	}

	addedPreview := computeAddedScopes(beforeScopes, targetScopes)
	newlySensitive := services.SensitiveScopesIn(addedPreview)
	if len(newlySensitive) == 0 && cmd.Flags().Changed("scope") {
		newlySensitive = services.SensitiveScopesIn(addScopes)
	}

	if !showURLOnly && len(newlySensitive) > 0 && !assumeYes {
		if !IsInteractiveTTY() {
			return fmt.Errorf("requested sensitive scope(s) [%s] require explicit confirmation; pass --yes to proceed non-interactively", strings.Join(newlySensitive, ", "))
		}
		ok, cErr := Confirm(
			fmt.Sprintf("Sensitivity warning: %s grants high-impact/destructive access for @%s. Continue?", strings.Join(newlySensitive, ", "), targetAcc.Username),
			false,
		)
		if cErr != nil {
			return cErr
		}
		if !ok {
			return errors.New("permission refresh cancelled")
		}
	}

	patURL, urlErr := services.BuildGitHubNewPATURL(targetScopes, "GitMultiverse ("+targetAcc.Username+")")
	if urlErr != nil {
		return urlErr
	}
	ghArgs, ghCmdStr, ghErr := services.BuildGHRefreshCommand(targetScopes)
	if ghErr != nil {
		return ghErr
	}

	if showURLOnly {
		if jsonOut {
			payload := authRefreshPreviewJSON{
				AccountName:   targetAcc.Name,
				Username:      targetAcc.Username,
				BeforeScopes:  beforeScopes,
				TargetScopes:  targetScopes,
				AddedScopes:   addedPreview,
				Sensitive:     services.SensitiveScopesIn(targetScopes),
				PATCreateURL:  patURL,
				GHCommand:     ghCmdStr,
				GHCLIDetected: services.GHCLIAvailable(),
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(payload)
		}
		uiBanner("GitHub Permission Plan", fmt.Sprintf("%s (@%s)", targetAcc.Name, targetAcc.Username))
		printPermissionComparison(beforeScopes, targetScopes, addedPreview)
		fmt.Println()
		uiKV("PAT Link", patURL)
		uiKV("gh CLI Cmd", ghCmdStr)
		fmt.Println()
		return nil
	}

	var refreshed *services.TokenPermissionRefreshResult
	if tokenFlag != "" {
		refreshed, err = services.ApplyRefreshedGitHubTokenAt(db, ctx, apiBase, user.ID, targetAcc.ID, targetScopes, tokenFlag, "pat")
		if err != nil {
			return err
		}
	} else {
		// Interactive browser flow
		uiBanner("GitHub Permission Refresh", fmt.Sprintf("%s (@%s)", targetAcc.Name, targetAcc.Username))
		printPermissionComparison(beforeScopes, targetScopes, addedPreview)
		fmt.Println()

		if usePATMode {
			uiInfo("Make sure you are signed into GitHub in your browser as @" + targetAcc.Username)
			uiKV("PAT URL", patURL)
			_ = services.OpenBrowserURL(patURL)
			pasted, pErr := InputPassword("Paste the regenerated GitHub Classic PAT", true)
			if pErr != nil {
				return pErr
			}
			refreshed, err = services.ApplyRefreshedGitHubTokenAt(db, ctx, apiBase, user.ID, targetAcc.ID, targetScopes, pasted, "pat")
			if err != nil {
				return err
			}
		} else {
			clientID := services.ResolveGitHubDeviceClientID(clientIDOverride)
			df, resolvedScopes, dfErr := services.StartGitHubDeviceFlowCodeOnlyWithScopes(clientID, targetScopes)
			if dfErr != nil {
				return dfErr
			}
			uiInfo("Enter this one-time code in GitHub when authorizing as @" + uiBold(targetAcc.Username) + ":")
			fmt.Printf("\n      %s   (%s)\n\n", uiBold(uiCyan(df.UserCode)), df.VerificationURI)
			if bErr := services.OpenBrowserURL(df.VerificationURI); bErr != nil {
				uiWarn("Could not auto-open browser — open the URL above manually.")
			}
			uiInfo("Waiting for browser authorization...")
			timeout := time.Duration(df.ExpiresIn) * time.Second
			if timeout <= 0 || timeout > 10*time.Minute {
				timeout = 5 * time.Minute
			}
			pollCtx, cancel := context.WithTimeout(ctx, timeout)
			oauthTok, pollErr := services.PollGitHubDeviceToken(pollCtx, clientID, df)
			cancel()
			if pollErr != nil {
				return fmt.Errorf("GitHub Device Flow did not finish: %w", pollErr)
			}
			refreshed, err = services.ApplyRefreshedGitHubTokenAt(db, ctx, apiBase, user.ID, targetAcc.ID, resolvedScopes, oauthTok.AccessToken, "oauth")
			if err != nil {
				return err
			}
		}
	}

	if syncGHCLI {
		if !services.GHCLIAvailable() {
			uiWarn("'gh' CLI not found on PATH — skipped 'gh auth refresh' sync (GitMultiverse vault token was updated cleanly).")
		} else {
			uiInfo("Syncing standalone GitHub CLI ('gh'): running " + ghCmdStr)
			ghCmd := exec.Command("gh", ghArgs...)
			ghCmd.Stdin = os.Stdin
			ghCmd.Stdout = os.Stdout
			ghCmd.Stderr = os.Stderr
			if ghRunErr := ghCmd.Run(); ghRunErr != nil {
				return fmt.Errorf("GitMultiverse vault updated, but 'gh auth refresh' exited with error: %w", ghRunErr)
			}
		}
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(refreshed)
	}

	uiSuccess(refreshed.Message)
	uiKV("Account", fmt.Sprintf("%s (@%s)", refreshed.AccountName, refreshed.AuthenticatedAs))
	uiKV("Token", fmt.Sprintf("%s (%s)", refreshed.Masked, refreshed.TokenKind))
	if refreshed.FineGrained {
		uiKV("Scopes", "Fine-grained PAT (managed per-repository in GitHub Settings)")
	} else {
		uiKV("Granted", formatScopeListOrNone(refreshed.GrantedScopes))
		if len(refreshed.AddedScopes) > 0 {
			uiKV("Added", strings.Join(refreshed.AddedScopes, ", "))
		}
		if len(refreshed.MissingScopes) > 0 {
			uiWarn("GitHub did not grant requested scope(s): " + strings.Join(refreshed.MissingScopes, ", "))
		}
	}
	return nil
}

func promptInteractiveScopeSelection(acc *models.Account, status *services.AccountPermissionStatus) ([]string, error) {
	catalog := services.DefaultGitHubScopeCatalog()
	currentSet := make(map[string]bool, len(status.EffectiveScopes))
	for _, s := range status.EffectiveScopes {
		currentSet[s] = true
	}

	options := make([]string, len(catalog))
	defaultIdxs := make([]int, 0, len(catalog))
	for i, item := range catalog {
		tag := ""
		if currentSet[item.Scope] {
			tag = " [currently granted]"
		} else if item.Sensitive {
			tag = " [sensitive · opt-in]"
		}
		options[i] = fmt.Sprintf("%-17s — %s%s", item.Scope, item.Label, tag)
		if currentSet[item.Scope] || (len(currentSet) == 0 && item.Recommended) {
			defaultIdxs = append(defaultIdxs, i)
		}
	}

	selected, err := MultiSelectIndices(
		fmt.Sprintf("Choose GitHub permissions for %s (@%s)", acc.Name, acc.Username),
		options,
		defaultIdxs,
	)
	if err != nil {
		return nil, err
	}
	picked := make([]string, 0, len(selected))
	for _, idx := range selected {
		if idx >= 0 && idx < len(catalog) {
			picked = append(picked, catalog[idx].Scope)
		}
	}
	if len(picked) == 0 {
		return nil, errors.New("select at least one GitHub scope")
	}
	return services.ValidateGitHubScopes(picked)
}

func computeAddedScopes(before, after []string) []string {
	beforeSet := make(map[string]bool, len(before))
	for _, s := range before {
		beforeSet[s] = true
	}
	var added []string
	for _, s := range after {
		if !beforeSet[s] {
			added = append(added, s)
		}
	}
	return added
}

func formatScopeListOrNone(scopes []string) string {
	if len(scopes) == 0 {
		return "(none)"
	}
	return strings.Join(scopes, ", ")
}

func printPermissionComparison(before, target, added []string) {
	uiKV("Current", formatScopeListOrNone(before))
	uiKV("Requested", formatScopeListOrNone(target))
	if len(added) > 0 {
		uiKV("Adding", uiGreen(strings.Join(added, ", ")))
	}
	if sens := services.SensitiveScopesIn(target); len(sens) > 0 {
		uiWarn("Sensitive scope(s) included: " + strings.Join(sens, ", "))
	}
}
