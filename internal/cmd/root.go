package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

var Version = "2.3.0"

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
	RunE: func(cmd *cobra.Command, args []string) error {
		// Interactive main menu when no subcommand provided
		fmt.Println("\n  🚀 GitMultiverse (↑↓ select, Enter to run)")
		idx, err := SelectOption("What would you like to do?", []string{
			"Initialize repo with chosen account (init)",
			"Safe commit (guard email & secrets)",
			"Safe push (pre-check & 403 rescue)",
			"Sync branch (stash + pull --rebase + pop)",
			"Undo / Ctrl+Z (reflog & rescue branch)",
			"Open Desktop Workbench GUI",
			"Rescue 403 / Auth Issues",
			"Manage accounts",
			"Switch identity (use)",
			"Detect account for URL",
			"Clone repository",
			"Manage directory rules",
			"Manage commits & fix wrong emails",
			"Fix wrong-identity commits",
			"SSH keys",
			"Backup / Restore",
			"Hooks",
			"Auth (OAuth import)",
			"Status",
			"Doctor (diagnose)",
			"Show help",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{
			initCmd, commitCmd, pushCmd, syncCmd, undoCmd, guiCmd,
			rescueCmd, accountCmd, useCmd, detectCmd, cloneCmd, ruleCmd, commitCmd, fixCmd,
			sshKeyCmd, backupCmd, hookCmd, authCmd, statusCmd, doctorCmd,
		}
		if idx == len(children) {
			return cmd.Help()
		}
		// For backup, we have backup+restore; show submenu
		if children[idx] == backupCmd {
			subIdx, subErr := SelectOption("Backup or Restore?", []string{"Backup", "Restore"}, 0)
			if subErr != nil {
				if IsInterrupt(subErr) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return subErr
			}
			if subIdx == 1 {
				return restoreCmd.RunE(restoreCmd, nil)
			}
			return backupCmd.RunE(backupCmd, nil)
		}
		// Commands with subcommands: show their menu
		if children[idx] == accountCmd {
			return accountCmd.RunE(accountCmd, nil)
		}
		if children[idx] == sshKeyCmd {
			return sshKeyCmd.RunE(sshKeyCmd, nil)
		}
		if children[idx] == ruleCmd {
			return ruleCmd.RunE(ruleCmd, nil)
		}
		if children[idx] == commitCmd {
			return commitCmd.RunE(commitCmd, nil)
		}
		if children[idx] == authCmd {
			return authCmd.RunE(authCmd, nil)
		}
		if children[idx] == hookCmd {
			return hookCmd.RunE(hookCmd, nil)
		}
		// Leaf commands: run directly
		return children[idx].RunE(children[idx], nil)
	},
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

	configDir := filepath.Join(home, ".config", "gitmultiverse")

	if err := os.MkdirAll(configDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating config directory: %v\n", err)
		os.Exit(1)
	}

	return configDir
}
