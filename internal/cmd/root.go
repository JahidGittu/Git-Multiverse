package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

const Version = "1.0.0"

var RootCmd = &cobra.Command{
	Use:   "gitm",
	Short: "GitMultiverse - The Ultimate Multi-Git Account Manager",
	Long: `GitMultiverse is a tool that handles Git accounts so well,
developers forget they ever had multiple accounts.

Features:
- Auto-Detection: Automatically detects the correct account
- Solo Mode: Works completely offline, no registration required
- Encrypted Storage: AES-256-GCM for all sensitive data
- GUI + CLI: Beautiful desktop app + powerful command-line tool
- Cross-Platform: Windows, macOS, Linux support

For more information, visit: https://gitmultiverse.com`,
	Version: Version,
}

func Execute() error {
	return RootCmd.Execute()
}

func init() {
	RootCmd.PersistentFlags().BoolP("verbose", "v", false, "Enable verbose output")
	RootCmd.PersistentFlags().BoolP("quiet", "q", false, "Suppress non-essential output")
	RootCmd.PersistentFlags().StringP("config", "c", "", "Config file path")
}

func getConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting home directory: %v\n", err)
		os.Exit(1)
	}

	configDir := home + "/.config/gitmultiverse"

	if err := os.MkdirAll(configDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating config directory: %v\n", err)
		os.Exit(1)
	}

	return configDir
}
