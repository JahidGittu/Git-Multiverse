package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var (
	wsSyncDestsFlag        string
	wsSyncAcctsFlag        string
	wsSyncFoldersFlag      string
	wsSyncAllowProRelay    bool
	wsSyncAllowEnv         bool
	wsSyncFreshManifest    bool
	wsSyncRepoDirFlag      string
	wsSyncWorkspaceFlag    string
	wsSyncTransferLimit    int
)

var workspaceSyncPolicyCmd = &cobra.Command{
	Use:   "sync-policy",
	Short: "Manage per-workspace sync destination allowlists, trust refresh, and transfer sessions",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceSyncPolicyGetCmd = &cobra.Command{
	Use:   "get <workspace>",
	Short: "Inspect resolved sync routes, allowlists, and manifest freshness rules for a workspace",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if errors.Is(err, os.ErrNotExist) || (err == nil && db == nil) {
			if wsJSONFlag {
				fmt.Println("{}")
				return nil
			}
			fmt.Println("No workspace database initialized yet.")
			return nil
		}
		if err != nil {
			return err
		}
		if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
			defer func() { _ = sqlDB.Close() }()
		}

		u, uErr := repository.NewUserRepository(db).FindGuest(cmd.Context())
		if uErr != nil || u == nil {
			if wsJSONFlag {
				fmt.Println("{}")
				return nil
			}
			fmt.Println("No workspace database initialized yet.")
			return nil
		}
		pol, err := services.GetWorkspaceSyncPolicy(cmd.Context(), db, u.ID, args[0])
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(pol, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n  Sync Policy [%s] (v%d, hint=%s):\n", pol.WorkspaceSlug, pol.PolicyVersion, pol.SyncPolicyHint)
		fmt.Printf("  Allowed destinations:  %s\n", strings.Join(pol.AllowedDestinations, ", "))
		fmt.Printf("  GitHub allowlist:      %s\n", strings.Join(pol.AllowedGitHubAccounts, ", "))
		fmt.Printf("  Sync folder allowlist: %s\n", strings.Join(pol.AllowedSyncFolders, ", "))
		fmt.Printf("  Allow .env in shelf:   %t\n", pol.AllowEnvInHandoff)
		fmt.Printf("  Require fresh manifest:%t\n\n", pol.RequireFreshManifest)
		return nil
	},
}

var workspaceSyncPolicySetCmd = &cobra.Command{
	Use:   "set <workspace>",
	Short: "Configure workspace destination allowlists, folder boundaries, and fresh-manifest gate",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User")
		if err != nil {
			return err
		}
		cur, _ := services.GetWorkspaceSyncPolicy(cmd.Context(), db, user.ID, args[0])
		input := services.UpsertWorkspaceSyncRouteInput{}
		if cur != nil {
			input.AllowedDestinations = cur.AllowedDestinations
			input.AllowedGitHubAccounts = cur.AllowedGitHubAccounts
			input.AllowedSyncFolders = cur.AllowedSyncFolders
			input.AllowProRelay = cur.AllowProRelay
			input.AllowEnvInHandoff = cur.AllowEnvInHandoff
			input.RequireFreshManifest = cur.RequireFreshManifest
		}
		if cmd.Flags().Changed("destinations") {
			input.AllowedDestinations = splitNonEmptyCSV(wsSyncDestsFlag)
		}
		if cmd.Flags().Changed("accounts") {
			input.AllowedGitHubAccounts = splitNonEmptyCSV(wsSyncAcctsFlag)
		}
		if cmd.Flags().Changed("folders") {
			input.AllowedSyncFolders = splitNonEmptyCSV(wsSyncFoldersFlag)
		}
		if cmd.Flags().Changed("allow-pro-relay") {
			input.AllowProRelay = wsSyncAllowProRelay
		}
		if cmd.Flags().Changed("allow-env-handoff") {
			input.AllowEnvInHandoff = wsSyncAllowEnv
		}
		if cmd.Flags().Changed("require-fresh-manifest") {
			input.RequireFreshManifest = wsSyncFreshManifest
		}

		updated, err := services.UpsertWorkspaceSyncPolicy(cmd.Context(), db, user.ID, args[0], input)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(updated, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n  Updated sync policy for %s (v%d) -> [%s]\n\n", updated.WorkspaceSlug, updated.PolicyVersion, strings.Join(updated.AllowedDestinations, ", "))
		return nil
	},
}

var workspaceSyncPolicyRefreshCmd = &cobra.Command{
	Use:   "refresh <workspace>",
	Short: "Refresh workspace trust, verify latest signed manifest, and reconcile device keys",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User")
		if err != nil {
			return err
		}
		res, err := services.RefreshWorkspaceTrustBeforeSync(cmd.Context(), db, user.ID, args[0], wsSyncRepoDirFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n  Refreshed trust for %s: manifestValid=%t (#%d) · trustedDevices=%d · revokedDevices=%d\n\n",
			res.WorkspaceSlug, res.ManifestValid, res.ManifestSequence, res.TrustedDeviceCount, res.RevokedDeviceCount)
		return nil
	},
}

var workspaceSyncTransfersCmd = &cobra.Command{
	Use:   "transfers",
	Short: "List recent multi-device transfer sessions and conflict/resume status",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if errors.Is(err, os.ErrNotExist) || (err == nil && db == nil) {
			if wsJSONFlag {
				fmt.Println("[]")
				return nil
			}
			fmt.Println("No sync transfers recorded yet.")
			return nil
		}
		if err != nil {
			return err
		}
		if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
			defer func() { _ = sqlDB.Close() }()
		}

		u, uErr := repository.NewUserRepository(db).FindGuest(cmd.Context())
		if uErr != nil || u == nil {
			if wsJSONFlag {
				fmt.Println("[]")
				return nil
			}
			fmt.Println("No sync transfers recorded yet.")
			return nil
		}
		rows, err := services.ListSyncTransferSessions(cmd.Context(), db, u.ID, wsSyncWorkspaceFlag, wsSyncRepoDirFlag, wsSyncTransferLimit)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(rows, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		if len(rows) == 0 {
			fmt.Println("\n  No sync transfer sessions recorded yet.")
			return nil
		}
		fmt.Printf("\n  Sync Transfer Sessions (%d):\n\n", len(rows))
		for _, tx := range rows {
			fmt.Printf("  %-15s %-8s %-12s %-10s snap=%s (%d/%d B)\n",
				tx.TransferID, tx.Direction, tx.DestinationRoute, tx.Status, tx.SnapshotID, tx.ConfirmedBytes, tx.TotalBytes)
		}
		fmt.Println()
		return nil
	},
}

func splitNonEmptyCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func init() {
	workspaceSyncPolicyGetCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceSyncPolicySetCmd.Flags().StringVar(&wsSyncDestsFlag, "destinations", "", "Comma-separated routes: lan-direct,github-vault,sync-folder,pro-relay")
	workspaceSyncPolicySetCmd.Flags().StringVar(&wsSyncAcctsFlag, "accounts", "", "Comma-separated allowed GitHub account names/usernames")
	workspaceSyncPolicySetCmd.Flags().StringVar(&wsSyncFoldersFlag, "folders", "", "Comma-separated allowed local sync folder paths")
	workspaceSyncPolicySetCmd.Flags().BoolVar(&wsSyncAllowProRelay, "allow-pro-relay", false, "Allow optional encrypted Pro Relay destination")
	workspaceSyncPolicySetCmd.Flags().BoolVar(&wsSyncAllowEnv, "allow-env-handoff", false, "Allow plaintext .env inside encrypted handoff pockets")
	workspaceSyncPolicySetCmd.Flags().BoolVar(&wsSyncFreshManifest, "require-fresh-manifest", false, "Fail closed unless a valid, unexpired signed manifest is present")
	workspaceSyncPolicySetCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceSyncPolicyRefreshCmd.Flags().StringVar(&wsSyncRepoDirFlag, "repo", "", "Optional repository directory to verify and import .gitmultiverse/workspace-manifest.json")
	workspaceSyncPolicyRefreshCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceSyncTransfersCmd.Flags().StringVar(&wsSyncWorkspaceFlag, "workspace", "", "Filter by workspace slug or ID")
	workspaceSyncTransfersCmd.Flags().StringVar(&wsSyncRepoDirFlag, "repo", "", "Filter by repository path")
	workspaceSyncTransfersCmd.Flags().IntVar(&wsSyncTransferLimit, "limit", 25, "Max rows")
	workspaceSyncTransfersCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	// Reference models constants cleanly for help/validation
	_ = models.SyncRouteGitHubVault

	workspaceSyncPolicyCmd.AddCommand(
		workspaceSyncPolicyGetCmd,
		workspaceSyncPolicySetCmd,
		workspaceSyncPolicyRefreshCmd,
		workspaceSyncTransfersCmd,
	)
	workspaceCmd.AddCommand(workspaceSyncPolicyCmd)
}
