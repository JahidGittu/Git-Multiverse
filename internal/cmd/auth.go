package cmd

import (
	"context"
	"fmt"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Login with OAuth or PAT to import accounts and credentials automatically",
	Long: `Authenticate with GitHub or GitLab via OAuth (Browser or Device Flow) or Personal
Access Token and automatically import profiles, organizations, emails, and tokens.

Run without subcommand for interactive menu (↑↓ arrow keys).
Examples:
  gitm auth github --device-flow --client-id YOUR_OAUTH_CLIENT_ID
  gitm auth github --client-id YOUR_ID --client-secret YOUR_SECRET
  gitm auth github --token ghp_xxx`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("\n  🔐 OAuth / Token Import (↑↓ select, Enter to run)")
		idx, err := SelectOption("Import from which provider?", []string{"GitHub", "GitLab"}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{authGitHubCmd, authGitLabCmd}
		return children[idx].RunE(children[idx], nil)
	},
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

	if token == "" && deviceFlow {
		if provider != "github" {
			return fmt.Errorf("device flow is currently supported for GitHub only")
		}
		if clientID == "" {
			var err error
			clientID, err = InputString("GitHub OAuth App Client ID:", "", true)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}
		df, err := services.StartGitHubDeviceFlow(clientID, nil)
		if err != nil {
			return err
		}
		fmt.Printf("\n  Open: %s\n", df.VerificationURI)
		fmt.Printf("  Enter code: %s\n", df.UserCode)
		fmt.Println("  Waiting for browser authorization...")
		oauthToken, err := services.PollGitHubDeviceToken(context.Background(), clientID, df)
		if err != nil {
			return err
		}
		token = oauthToken.AccessToken
		fmt.Println("  ✅ Authorization successful!")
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
		return err
	}

	userRepo := repository.NewUserRepository(db)
	user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	if err != nil {
		return err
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
		return err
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

	return nil
}

func init() {
	for _, cmd := range []*cobra.Command{authGitHubCmd, authGitLabCmd} {
		cmd.Flags().String("token", "", "Personal access token (skip OAuth flow)")
		cmd.Flags().String("client-id", "", "OAuth application client ID")
		cmd.Flags().String("client-secret", "", "OAuth application client secret")
		cmd.Flags().Bool("device-flow", false, "Use GitHub Device Flow OAuth (no client secret needed)")
	}

	authCmd.AddCommand(authGitHubCmd, authGitLabCmd)
	RootCmd.AddCommand(authCmd)
}
