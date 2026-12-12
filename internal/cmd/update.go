package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Check for newer GitMultiverse releases and optionally apply verified updates",
	RunE: func(cmd *cobra.Command, args []string) error {
		checkOnly, _ := cmd.Flags().GetBool("check")
		ctx := context.Background()

		info, err := services.CheckForUpdates(ctx, Version)
		if err != nil {
			return err
		}
		fmt.Printf("Current version: v%s\n", info.CurrentVersion)
		fmt.Printf("Latest release:  v%s (%s)\n", info.LatestVersion, info.ReleaseURL)
		if !info.UpdateAvailable {
			fmt.Println("✅ GitMultiverse is already up to date.")
			return nil
		}
		if checkOnly {
			fmt.Printf("🆕 Update available: v%s. Run 'gitm update' or download %s\n", info.LatestVersion, info.ReleaseURL)
			return nil
		}

		exe, err := os.Executable()
		if err != nil {
			return err
		}
		res, err := services.PerformSelfUpdate(ctx, Version, exe)
		if err != nil {
			return err
		}
		fmt.Printf("✅ %s\n", res.Message)
		return nil
	},
}

func init() {
	updateCmd.Flags().Bool("check", false, "Only check for updates without modifying installed binaries")
	RootCmd.AddCommand(updateCmd)
}
