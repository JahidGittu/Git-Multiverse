package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var (
	wsProdRepoFlags     []string
	wsProdLimitFlag     int
	wsCleanApplyFlag    bool
	wsCleanMinAgeHours  int
)

var workspaceInsightsCmd = &cobra.Command{
	Use:   "insights <workspace>",
	Short: "Show redacted non-secret activity insights, transfers, leases & vault rotation state",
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
		sum, err := services.GetWorkspaceActivityInsights(cmd.Context(), db, u.ID, args[0], wsProdLimitFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(sum, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n  Workspace Insights [%s]:\n", sum.WorkspaceSlug)
		fmt.Printf("  Audit events: %d  |  Transfers: %d (ok=%d, conflict=%d, blocked=%d)\n",
			sum.TotalAuditEvents, sum.TransferTotal, sum.TransferCompleted, sum.TransferConflicted, sum.TransferBlocked)
		fmt.Printf("  Vaults: %d (rotationPending=%d)  |  Active leases: %d  |  Pending requests: %d\n",
			sum.TrackedVaults, sum.VaultsNeedingRotation, sum.ActiveLeases, sum.PendingRequests)
		fmt.Printf("  Manifest: valid=%t (#%d)\n\n", sum.ManifestValid, sum.ManifestSequence)
		for _, ev := range sum.RecentEvents {
			fmt.Printf("  - [%s] %-26s %s (%s)\n", ev.Category, ev.Action, ev.Summary, ev.Status)
		}
		fmt.Println()
		return nil
	},
}

var workspaceHealthCmd = &cobra.Command{
	Use:   "health <workspace>",
	Short: "Audit project hygiene (.env protection, identity lock, rotation debt & conflicts)",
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
		rep, err := services.InspectWorkspaceProjectHealth(cmd.Context(), db, u.ID, args[0], wsProdRepoFlags)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(rep, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n  Project Health [%s] · avgScore=%d (%d healthy, %d warn, %d attention)\n\n",
			rep.WorkspaceSlug, rep.AverageScore, rep.HealthyCount, rep.WarningCount, rep.AttentionCount)
		for _, p := range rep.Projects {
			fmt.Printf("  %-24s score=%-3d [%-9s] %s\n", p.RepoName, p.HealthScore, strings.ToUpper(p.Status), p.RepoDir)
			for _, iss := range p.Issues {
				fmt.Printf("    ! %s\n", iss)
			}
		}
		fmt.Println()
		return nil
	},
}

var workspaceCleanCmd = &cobra.Command{
	Use:   "clean <workspace>",
	Short: "Preview (default) or clean stale conflict sidecars & leftover .gmshelf files",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !wsCleanApplyFlag {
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
			prev, err := services.PreviewWorkspaceCleanup(cmd.Context(), db, u.ID, args[0], wsProdRepoFlags, wsCleanMinAgeHours)
			if err != nil {
				return err
			}
			if wsJSONFlag {
				b, _ := json.MarshalIndent(prev, "", "  ")
				fmt.Println(string(b))
				return nil
			}
			fmt.Printf("\n  [Dry-Run Preview] Cleanable items in %s: %d (%.1f KB)\n",
				prev.WorkspaceSlug, prev.ArtifactCount, float64(prev.TotalBytes)/1024)
			for _, it := range prev.CleanableItems {
				fmt.Printf("  - %-16s %6.1f KB  %s\n", it.Kind, float64(it.SizeBytes)/1024, it.Path)
			}
			fmt.Println("\n  Pass --apply to remove listed temporary artifacts (source files & .env untouched).")
			return nil
		}

		db, err := initDB()
		if err != nil {
			return err
		}
		u, err := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User")
		if err != nil {
			return err
		}
		prev, err := services.PreviewWorkspaceCleanup(cmd.Context(), db, u.ID, args[0], wsProdRepoFlags, wsCleanMinAgeHours)
		if err != nil {
			return err
		}
		paths := make([]string, 0, len(prev.CleanableItems))
		for _, it := range prev.CleanableItems {
			paths = append(paths, it.Path)
		}
		res, err := services.ExecuteWorkspaceCleanup(cmd.Context(), db, u.ID, args[0], wsProdRepoFlags, paths)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n  Cleaned %d artifact(s) (%.1f KB reclaimed) in %s\n\n",
			res.RemovedCount, float64(res.BytesReclaimed)/1024, res.WorkspaceSlug)
		return nil
	},
}

func init() {
	workspaceInsightsCmd.Flags().IntVar(&wsProdLimitFlag, "limit", 20, "Maximum timeline entries")
	workspaceInsightsCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceHealthCmd.Flags().StringSliceVar(&wsProdRepoFlags, "repo", nil, "Additional repository directory to include in health scan")
	workspaceHealthCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceCleanCmd.Flags().StringSliceVar(&wsProdRepoFlags, "repo", nil, "Additional repository directory to include in cleaner scan")
	workspaceCleanCmd.Flags().BoolVar(&wsCleanApplyFlag, "apply", false, "Remove listed stale artifacts (default false = dry-run preview)")
	workspaceCleanCmd.Flags().IntVar(&wsCleanMinAgeHours, "min-age-hours", 0, "Minimum artifact age in hours")
	workspaceCleanCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceCmd.AddCommand(workspaceInsightsCmd, workspaceHealthCmd, workspaceCleanCmd)
}
