package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

// credentialCmd implements the Git credential helper protocol:
//
//	git config --global credential.helper "!gitm credential"
//	git config --global credential.useHttpPath true
var credentialCmd = &cobra.Command{
	Use:   "credential <get|store|erase>",
	Short: "Git credential helper for multi-account HTTPS push/fetch isolation",
	Long: `Implements Git's native credential helper protocol on stdin/stdout so each
repository authenticates with its bound GitMultiverse account token instead of a
single cached global OS login.

Configure Git to use it:
  git config --global --replace-all credential.helper "!gitm credential"
  git config --global credential.useHttpPath true`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		op := strings.ToLower(strings.TrimSpace(args[0]))
		attrs, err := services.ParseGitCredentialStream(os.Stdin)
		if err != nil {
			return err
		}

		proto := strings.ToLower(attrs["protocol"])
		if proto != "" && proto != "https" && proto != "http" {
			return nil
		}

		switch op {
		case "get":
			cfg := config.NewConfig()
			db, err := config.InitializeDB(cfg)
			if err != nil {
				return nil // fail open so Git can prompt/fall back gracefully
			}
			cwd, _ := os.Getwd()
			username, secret, acc, err := services.ResolveCredentialForURL(
				db, context.Background(), uuid.Nil, attrs["host"], attrs["path"], cwd,
			)
			// Seamless isolated fallback: if bound/matched GitHub account is signed into `gh` CLI
			// as that exact username, resolve its token via `gh auth token --user <username>` and cache it.
			if (err != nil || secret == "") && acc != nil && strings.EqualFold(acc.Provider, "github") && acc.Username != "" {
				if ghTok, ghErr := services.ImportGHTokenForAccount(acc.Username); ghErr == nil && ghTok != "" {
					_ = services.StorePAT(db, context.Background(), acc.UserID, acc.ID, acc.Provider, acc.Username, ghTok, "gh-cli")
					username = acc.Username
					secret = ghTok
					err = nil
				}
			}
			if err != nil || secret == "" {
				return nil
			}
			reply := map[string]string{
				"protocol": attrs["protocol"],
				"host":     attrs["host"],
				"username": username,
				"password": secret,
			}
			if reply["protocol"] == "" {
				reply["protocol"] = "https"
			}
			fmt.Print(services.FormatGitCredentialStream(reply))
			return nil

		case "store":
			// Tokens are managed inside GitMultiverse vault (gitm account credential / OAuth);
			// no plaintext credential write-back needed here.
			return nil

		case "erase":
			// Do not silently destroy stored tokens across other repos on a single 401/403;
			// diagnose instead via 'gitm rescue'.
			return nil

		default:
			return fmt.Errorf("unknown credential operation: %s (expected get, store, or erase)", op)
		}
	},
}

func init() {
	RootCmd.AddCommand(credentialCmd)
}
