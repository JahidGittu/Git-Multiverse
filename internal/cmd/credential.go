package cmd

import (
	"context"
	"errors"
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
single cached global OS login. When an account lacks a token or a repo is unbound
during an interactive push, GitMultiverse prompts live via terminal or mini dialog.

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

		proto := strings.ToLower(strings.TrimSpace(attrs["protocol"]))
		if proto != "https" {
			return nil // never emit stored credentials over cleartext HTTP or unknown protocols
		}
		host := strings.TrimSpace(attrs["host"])
		if host == "" {
			return nil
		}

		switch op {
		case "get":
			cfg := config.NewConfig()
			db, err := config.InitializeDB(cfg)
			if err != nil {
				return nil
			}
			ctx := context.Background()
			cwd, _ := os.Getwd()
			username, secret, acc, err := services.ResolveCredentialForURLWithUsername(
				db, ctx, uuid.Nil, host, attrs["path"], attrs["username"], cwd,
			)
			// Seamless isolated fallback: if bound/matched GitHub account is signed into `gh` CLI
			// for this host+username, resolve its token via `gh auth token --hostname <host> --user <username>` and cache it.
			if (err != nil || secret == "") && acc != nil && strings.EqualFold(acc.Provider, "github") && acc.Username != "" {
				if ghTok, ghErr := services.ImportGHTokenForHostAndUser(host, acc.Username); ghErr == nil && ghTok != "" {
					_ = services.StorePAT(db, ctx, acc.UserID, acc.ID, acc.Provider, acc.Username, ghTok, "gh-cli")
					username = acc.Username
					secret = ghTok
					err = nil
				}
			}

			// Live interactive/GUI auth recovery when missing token or unbound repo during `git push` / `git fetch`
			if (err != nil || secret == "") && !services.IsNonInteractiveEnv() {
				if liveUser, liveSecret, ok := resolveLiveCredentialInteractive(
					ctx, db, host, attrs["path"], attrs["username"], cwd, acc,
				); ok {
					username = liveUser
					secret = liveSecret
					err = nil
				}
			}

			if err != nil {
				if errors.Is(err, services.ErrBoundCredentialUnavailable) {
					fmt.Fprintf(os.Stderr, "[GitMultiverse] %v\n", err)
					fmt.Print("quit=1\n")
				}
				return nil
			}
			if secret == "" {
				return nil
			}
			reply := map[string]string{
				"protocol": "https",
				"host":     host,
				"username": username,
				"password": secret,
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
