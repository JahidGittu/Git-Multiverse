package cmd

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var checkpointCmd = &cobra.Command{
	Use:   "checkpoint",
	Short: "Save or restore invisible pre-AI safety snapshots without touching branches",
	Long: `Create non-destructive restore points before AI coding edits or refactors.
Checkpoints are stored safely in refs/gitm-checkpoints/ (outside git log / GitHub pushes)
and auto-pruned after 24 hours or 20 snapshots per repository.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return listCheckpointsCLI(".")
	},
}

var checkpointSaveCmd = &cobra.Command{
	Use:   "save [label]",
	Short: "Save an invisible pre-AI safety checkpoint",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		label := ""
		if len(args) > 0 {
			label = args[0]
		}
		cp, err := services.CreateCheckpoint(".", label, false)
		if err != nil {
			return err
		}
		fmt.Printf("\n  Saved invisible checkpoint %s\n", cp.ID)
		fmt.Printf("  Branch: %s  |  Label: %s\n", cp.Branch, cp.Message)
		fmt.Printf("  Restore anytime: gitm checkpoint restore %s\n", cp.ID)
		return nil
	},
}

var checkpointListCmd = &cobra.Command{
	Use:   "list",
	Short: "List saved checkpoints for the current repository",
	RunE: func(cmd *cobra.Command, args []string) error {
		return listCheckpointsCLI(".")
	},
}

var checkpointDiffCmd = &cobra.Command{
	Use:   "diff <id>",
	Short: "Show changes between a saved checkpoint and the current working tree",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		diffText, err := services.DiffCheckpoint(".", strings.TrimSpace(args[0]))
		if err != nil {
			return err
		}
		fmt.Println(diffText)
		return nil
	},
}

var checkpointRestoreCmd = &cobra.Command{
	Use:   "restore [id] [-- path...]",
	Short: "Restore working tree (or specific paths) back to a saved checkpoint",
	Args:  cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		forceFlag, _ := cmd.Flags().GetBool("force")
		yesFlag, _ := cmd.Flags().GetBool("yes")
		target := ""
		var paths []string
		if len(args) > 0 {
			target = strings.TrimSpace(args[0])
		}
		if len(args) > 1 {
			paths = args[1:]
		}
		if target == "" {
			list, err := services.ListCheckpoints(".")
			if err != nil {
				return err
			}
			if len(list) == 0 {
				return fmt.Errorf("no checkpoints saved yet for this repository")
			}
			if !IsInteractiveTTY() {
				if !yesFlag {
					return fmt.Errorf("non-interactive mode requires a checkpoint ID (gitm checkpoint restore <id>) or --yes to restore latest (%s)", list[0].ID)
				}
				target = list[0].ID
			} else {
				opts := make([]string, len(list))
				for i, cp := range list {
					opts[i] = fmt.Sprintf("%s · %s (%s)", cp.ID, cp.Message, cp.CreatedAt.Local().Format("Jan 02 15:04"))
				}
				idx, sErr := SelectOption("Choose checkpoint to restore:", opts, 0)
				if sErr != nil {
					if IsInterrupt(sErr) {
						return nil
					}
					return sErr
				}
				target = list[idx].ID
			}
		}

		res, err := services.RestoreCheckpointWithOptions(".", target, services.CheckpointRestoreOptions{
			Force: forceFlag,
			Paths: paths,
		})
		if err != nil {
			return err
		}
		fmt.Printf("\n  Restored checkpoint %s (%s)\n", res.RestoredRef, res.RestoredMessage)
		if len(res.RestoredPaths) > 0 {
			fmt.Printf("  Restored %d selected path(s): %s\n", len(res.RestoredPaths), strings.Join(res.RestoredPaths, ", "))
		}
		if res.RemovedUntracked > 0 {
			fmt.Printf("  Cleaned up %d post-checkpoint untracked file(s) (ignored .env kept intact).\n", res.RemovedUntracked)
		}
		if res.SafetyUndoRef != "" {
			fmt.Printf("  Before-restore safety checkpoint: %s\n", res.SafetyUndoRef)
			fmt.Printf("  Undo this restore anytime: gitm checkpoint restore %s\n", res.SafetyUndoRef)
		}
		return nil
	},
}

var checkpointPruneCmd = &cobra.Command{
	Use:   "prune",
	Short: "Prune checkpoints older than 24h or exceeding 20 entries",
	RunE: func(cmd *cobra.Command, args []string) error {
		n, err := services.PruneCheckpoints(".", 20, 24*time.Hour)
		if err != nil {
			return err
		}
		fmt.Printf("Pruned %d old checkpoint(s).\n", n)
		return nil
	},
}

func listCheckpointsCLI(repoDir string) error {
	list, err := services.ListCheckpoints(repoDir)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		wd, _ := os.Getwd()
		fmt.Printf("\n  No checkpoints saved in %s yet.\n  Run: gitm checkpoint save \"before refactor\"\n", wd)
		return nil
	}
	fmt.Printf("\n  Checkpoints (%d):\n\n", len(list))
	for _, cp := range list {
		tag := ""
		if cp.BeforeRestore {
			tag = " [undo-backup]"
		}
		if cp.LegacyFlat {
			tag += " [legacy]"
		}
		fmt.Printf("  %-20s [%s]  %s%s (%s)\n",
			cp.ID, cp.Branch, cp.Message, tag, cp.CreatedAt.Local().Format("2006-01-02 15:04:05"))
	}
	fmt.Println()
	return nil
}

func init() {
	checkpointRestoreCmd.Flags().Bool("force", false, "Allow restoring a checkpoint created in another linked worktree")
	checkpointRestoreCmd.Flags().BoolP("yes", "y", false, "Restore latest checkpoint in non-interactive mode when no ID is given")
	checkpointCmd.AddCommand(checkpointSaveCmd, checkpointListCmd, checkpointDiffCmd, checkpointRestoreCmd, checkpointPruneCmd)
	RootCmd.AddCommand(checkpointCmd)
}
