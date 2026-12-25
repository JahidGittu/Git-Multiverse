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

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Sign in to GitHub/GitLab accounts and inspect push auth status",
	Long: `Modern interactive authentication workflow (similar to 'gh auth login' and 'gh auth status').
Sign in via browser (GitHub CLI bridge), guided Personal Access Token, or OAuth Device Flow,
automatically importing profiles, verified emails, organizations, and encrypted HTTPS credentials.

Examples:
  gitm auth login
  gitm auth status
  gitm auth github --token ghp_xxx
  gitm auth github --device-flow --client-id YOUR_OAUTH_CLIENT_ID`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runAuthLoginWizard()
	},
}

var authLoginCmd = &cobra.Command{
	Use:   "login",
	Short: "Interactive browser / PAT sign-in wizard to connect a Git account",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runAuthLoginWizard()
	},
}

var authStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show connected accounts and HTTPS/SSH authentication readiness (read-only)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if err != nil || db == nil {
			uiBanner("GitMultiverse Auth Status", "No accounts configured yet.")
			uiInfo("Run 'gitm auth login' to connect your first GitHub or GitLab account.")
			return nil
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindGuest(ctx)
		if err != nil {
			uiBanner("GitMultiverse Auth Status", "No accounts configured yet.")
			uiInfo("Run 'gitm auth login' to connect your first GitHub or GitLab account.")
			return nil
		}
		accounts, err := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)
		if err != nil || len(accounts) == 0 {
			uiBanner("GitMultiverse Auth Status", "No accounts configured yet.")
			uiInfo("Run 'gitm auth login' to connect your first GitHub or GitLab account.")
			return nil
		}

		uiBanner("GitMultiverse Auth Status", fmt.Sprintf("%d connected account(s)", len(accounts)))
		for _, acc := range accounts {
			badge := uiDim("[" + acc.Provider + "]")
			if acc.IsDefault {
				badge = uiCyan("[" + acc.Provider + " · default]")
			}
			hasPAT := services.HasPAT(db, ctx, acc.ID)
			hasSSH := acc.SSHKeyID != nil
			var authParts []string
			if hasPAT {
				authParts = append(authParts, uiGreen("HTTPS token saved"))
			}
			if hasSSH {
				authParts = append(authParts, uiGreen("SSH key linked"))
			}
			if len(authParts) == 0 {
				authParts = append(authParts, uiYellow("no saved token/SSH yet"))
			}
			fmt.Printf("  %s %s %s\n", uiGreen("●"), uiBold(acc.Name), badge)
			uiKV("Email", acc.Email)
			if acc.Username != "" {
				uiKV("Username", acc.Username)
			}
			uiKV("Auth", strings.Join(authParts, " · "))
			fmt.Println()
		}
		return nil
	},
}

func runAuthLoginWizard() error {
	if !IsInteractiveTTY() {
		return errNonInteractivePrompt("gitm auth login")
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
	uiBanner("GitMultiverse Sign-In", "Connect a GitHub or GitLab account for isolated push identity & credential protection")
	acc, err := connectAccountInteractiveCLI(ctx, db, user, "", "")
	if err != nil {
		if IsInterrupt(err) {
			fmt.Println("\n  Cancelled.")
			return nil
		}
		return err
	}
	fmt.Println()
	uiKV("Account", acc.Name)
	uiKV("Email", acc.Email)
	if pol := services.LoadSyncConfig().Policy; pol == services.RoutingPolicyAuto || pol == services.RoutingPolicyGitHub {
		if keys, sErr := services.SyncGitHubDeviceRing(ctx, db, user.ID, acc.Name); sErr == nil {
			uiKV("Devices", fmt.Sprintf("Registered this laptop in private vault ring (%d key(s))", len(keys)))
		}
	}
	uiKV("Next", fmt.Sprintf("Run '%s' in any project or '%s' in a new folder", uiCyan("gitm use "+acc.Name), uiCyan("gitm init")))
	return nil
}

var authGitHubCmd = &cobra.Command{
	Use:   "github",
	Short: "Login with GitHub and import accounts + HTTPS credential",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runAuth(cmd, "github")
	},
}

var authGitLabCmd = &cobra.Command{
	Use:   "gitlab",
	Short: "Login with GitLab and import accounts + HTTPS credential",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runAuth(cmd, "gitlab")
	},
}

func runAuth(cmd *cobra.Command, provider string) error {
	token, _ := cmd.Flags().GetString("token")
	clientID, _ := cmd.Flags().GetString("client-id")
	clientSecret, _ := cmd.Flags().GetString("client-secret")
	deviceFlow, _ := cmd.Flags().GetBool("device-flow")

	if token == "" && !deviceFlow && clientID == "" && clientSecret == "" && IsInteractiveTTY() {
		// Interactive `gitm auth github` / `gitm auth gitlab` with no flags: use the modern guided wizard.
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		hostHint := "github.com"
		if provider == "gitlab" {
			hostHint = "gitlab.com"
		}
		uiBanner("GitMultiverse Sign-In", fmt.Sprintf("Connect your %s account for isolated push identity & credential protection", provider))
		acc, err := connectAccountInteractiveCLI(ctx, db, user, hostHint, "")
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		fmt.Println()
		uiKV("Account", acc.Name)
		uiKV("Email", acc.Email)
		return nil
	}

	if token == "" && deviceFlow {
		if provider != "github" {
			return fmt.Errorf("device flow is currently supported for GitHub only")
		}
		clientID = services.ResolveGitHubDeviceClientID(clientID)
		df, err := services.StartGitHubDeviceFlowCodeOnly(clientID, nil)
		if err != nil {
			return err
		}
		copied := services.CopyTextToClipboard(df.UserCode)
		codeLine := uiBold(df.UserCode)
		if copied {
			codeLine += "  " + uiDim("(copied to clipboard)")
		}
		fmt.Println()
		uiKV("One-time code", codeLine)
		uiKV("Open URL", uiCyan(df.VerificationURI))
		_ = services.OpenBrowserURL(df.VerificationURI)
		uiInfo("Waiting for browser authorization...")
		oauthToken, err := services.PollGitHubDeviceToken(context.Background(), clientID, df)
		if err != nil {
			return err
		}
		token = oauthToken.AccessToken
		uiSuccess("Authorization successful!")
	}

	if token == "" {
		if clientID == "" || clientSecret == "" {
			var err error
			token, err = InputPassword(fmt.Sprintf("%s Personal Access Token:", provider), false)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}
		if token == "" && (clientID == "" || clientSecret == "") {
			return fmt.Errorf("provide --token, --device-flow --client-id <ID>, or --client-id + --client-secret")
		}
	}

	if token == "" {
		fmt.Printf("Starting %s OAuth flow...\n", provider)
		oauthToken, err := services.StartOAuthFlow(provider, clientID, clientSecret)
		if err != nil {
			return err
		}
		token = oauthToken.AccessToken
		fmt.Println("Authorization successful!")
	}

	cfg := config.NewConfig()
	db, err := config.InitializeDB(cfg)
	if err != nil {
		return fmt.Errorf("%s", services.RedactSecretsFromText(err.Error(), token, clientSecret))
	}

	userRepo := repository.NewUserRepository(db)
	user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	if err != nil {
		return fmt.Errorf("%s", services.RedactSecretsFromText(err.Error(), token, clientSecret))
	}

	fmt.Printf("Importing from %s...\n", provider)

	var result *services.ImportResult
	switch provider {
	case "github":
		result, err = services.ImportFromGitHub(db, context.Background(), user.ID, token)
	case "gitlab":
		result, err = services.ImportFromGitLab(db, context.Background(), user.ID, token)
	default:
		return fmt.Errorf("unsupported provider: %s", provider)
	}

	if err != nil {
		return fmt.Errorf("%s", services.RedactSecretsFromText(err.Error(), token, clientSecret))
	}

	fmt.Println()
	fmt.Printf("Import complete (encrypted credential saved for gitm credential):\n")
	fmt.Printf("  Accounts created:  %d\n", result.AccountsCreated)
	fmt.Printf("  Patterns created:  %d\n", result.PatternsCreated)
	if len(result.OrgsImported) > 0 {
		fmt.Printf("  Organizations:     %v\n", result.OrgsImported)
	}
	if len(result.Emails) > 0 {
		fmt.Printf("  Verified emails:   %v\n", result.Emails)
	}
	if result.SSHKeysFound > 0 {
		fmt.Printf("  SSH keys on %s: %d\n", provider, result.SSHKeysFound)
	}
	if provider == "github" {
		if pol := services.LoadSyncConfig().Policy; pol == services.RoutingPolicyAuto || pol == services.RoutingPolicyGitHub {
			if keys, sErr := services.SyncGitHubDeviceRing(context.Background(), db, user.ID, ""); sErr == nil {
				fmt.Printf("  Device Sync Ring:  %d public PQ device key(s) synced\n", len(keys))
			}
		}
	}

	return nil
}

func init() {
	for _, cmd := range []*cobra.Command{authGitHubCmd, authGitLabCmd} {
		cmd.Flags().String("token", "", "Personal access token (skip OAuth flow)")
		cmd.Flags().String("client-id", "", "OAuth application client ID")
		cmd.Flags().String("client-secret", "", "OAuth application client secret")
		cmd.Flags().Bool("device-flow", false, "Use GitHub Device Flow OAuth (no client secret needed)")
	}

	authCmd.AddCommand(authLoginCmd, authStatusCmd, authGitHubCmd, authGitLabCmd, authRefreshCmd)
	RootCmd.AddCommand(authCmd)
}
