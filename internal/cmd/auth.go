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
	Short: "Login with OAuth to import accounts automatically",
	Long: `Authenticate with GitHub, GitLab, or Bitbucket via OAuth and automatically
import your organizations, repositories, and detection patterns.

Run without subcommand for interactive menu (↑↓ arrow keys).
Examples:
  gitm auth github --client-id YOUR_ID --client-secret YOUR_SECRET
  gitm auth gitlab --client-id YOUR_ID --client-secret YOUR_SECRET
  gitm auth github --token ghp_xxx   # use existing PAT`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("\n  🔐 OAuth Import (↑↓ select, Enter to run)")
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
	Short: "Login with GitHub and import accounts",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runAuth(cmd, "github")
	},
}

var authGitLabCmd = &cobra.Command{
	Use:   "gitlab",
	Short: "Login with GitLab and import accounts",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runAuth(cmd, "gitlab")
	},
}

func runAuth(cmd *cobra.Command, provider string) error {
	token, _ := cmd.Flags().GetString("token")
	clientID, _ := cmd.Flags().GetString("client-id")
	clientSecret, _ := cmd.Flags().GetString("client-secret")

	if token == "" {
		if clientID == "" || clientSecret == "" {
			// Interactive: prompt for token
			var err error
			token, err = InputString(fmt.Sprintf("%s Personal Access Token (or leave empty for OAuth):", provider), "", false)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}
		if token == "" && (clientID == "" || clientSecret == "") {
			return fmt.Errorf("provide --token for PAT auth, or --client-id and --client-secret for OAuth")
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
	fmt.Printf("Import complete:\n")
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
	}

	authCmd.AddCommand(authGitHubCmd, authGitLabCmd)
	RootCmd.AddCommand(authCmd)
}
