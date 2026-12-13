package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/services"
	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
	"github.com/spf13/cobra"
)

var Version = "2.5.0"

var RootCmd = &cobra.Command{
	Use:   "gitm",
	Short: "GitMultiverse - Zero-403 Multi-Account Git Cockpit",
	Long: `GitMultiverse isolates per-folder Git identities, HTTPS credentials, and SSH keys
so personal, freelance, and client work never collide.

Quick Daily Workflow:
  gitm init                 Initialize a repo with an explicit account
  gitm use <account>        Bind folder identity, token & SSH key
  gitm commit -am "msg"     Pre-checked commit (blocks wrong email & .env secrets)
  gitm push                 Pre-checked push with live 403 rescue
  gitm sync                 Safe pull --rebase --autostash
  gitm undo                 Friendly Ctrl+Z for unpushed mistakes
  gitm env                  Encrypt .env vault, run in RAM, or share safely
  gitm checkpoint           Save/restore pre-AI snapshots outside branches
  gitm shelf                Export/import .gmshelf & pair LAN devices
  gitm rescue               Diagnose & auto-fix 403 push errors
  gitm gui                  Open the Desktop Workbench

Power & plumbing subcommands (account, rule, clone, scan, ssh-key, hook,
backup, restore, pattern, detect, doctor) remain available by name.`,
	Version: Version,
	RunE: func(cmd *cobra.Command, args []string) error {
		printCurrentRepoBanner()

		fmt.Println("  GitMultiverse (arrow keys + Enter):")
		idx, err := SelectOption("Choose action:", []string{
			"Commit safely (check email & secrets)",
			"Push safely (pre-check & 403 rescue)",
			"Switch Git account for this folder",
			"Sync branch (pull --rebase --autostash)",
			"Initialize repo with chosen account",
			"Fix 403 / undo last commit / accounts",
			"Open Desktop Workbench (GUI)",
			"Show command help",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}

		switch idx {
		case 0:
			return commitCmd.RunE(commitCmd, nil)
		case 1:
			return pushCmd.RunE(pushCmd, nil)
		case 2:
			return useCmd.RunE(useCmd, nil)
		case 3:
			return syncCmd.RunE(syncCmd, nil)
		case 4:
			return initCmd.RunE(initCmd, nil)
		case 5:
			subIdx, subErr := SelectOption("Rescue, Undo, or Accounts:", []string{
				"Rescue 403 / identity mismatch",
				"Undo last commit / reflog recovery (Ctrl+Z)",
				"Manage saved accounts & logins",
				"Run system doctor",
			}, 0)
			if subErr != nil {
				if IsInterrupt(subErr) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return subErr
			}
			switch subIdx {
			case 0:
				return rescueCmd.RunE(rescueCmd, nil)
			case 1:
				return undoCmd.RunE(undoCmd, nil)
			case 2:
				return accountCmd.RunE(accountCmd, nil)
			default:
				return doctorCmd.RunE(doctorCmd, nil)
			}
		case 6:
			return guiCmd.RunE(guiCmd, nil)
		default:
			return cmd.Help()
		}
	},
}

func printCurrentRepoBanner() {
	wd, err := os.Getwd()
	if err != nil {
		wd = "."
	}
	fmt.Println("\n────────────────────────────────────────────────────────────")
	resolvedRoot, ok := pkgGit.ResolveGitWorktreeRoot(wd)
	if !ok {
		fmt.Printf("  Folder: %s  (not a Git repo — choose 'Initialize' below)\n", wd)
		fmt.Println("────────────────────────────────────────────────────────────")
		return
	}
	wd = resolvedRoot
	branch := "HEAD"
	changesSummary := "clean"
	if wt, wErr := services.GetRepoWorkingTree(wd); wErr == nil && wt != nil {
		if wt.CurrentBranch != "" {
			branch = wt.CurrentBranch
		}
		changesSummary = fmt.Sprintf("%d changed · %d ahead", len(wt.Files), wt.AheadCount)
	}
	nameOut, _ := services.HiddenCmd("git", "-C", wd, "config", "user.name").Output()
	emailOut, _ := services.HiddenCmd("git", "-C", wd, "config", "user.email").Output()
	helperOut, _ := services.HiddenCmd("git", "-C", wd, "config", "--get-all", "credential.helper").Output()
	authorName := strings.TrimSpace(string(nameOut))
	authorEmail := strings.TrimSpace(string(emailOut))
	if authorEmail == "" {
		authorEmail = "unset"
	}
	authLabel := "OS Default"
	if strings.Contains(string(helperOut), "gitm credential") {
		authLabel = "Isolated (gitm)"
	}
	fmt.Printf("  Repo:   %s  [%s | %s]\n", filepath.Base(wd), branch, changesSummary)
	fmt.Printf("  Author: %s <%s>  |  Auth: %s\n", authorName, authorEmail, authLabel)
	fmt.Println("────────────────────────────────────────────────────────────")
}

func Execute() error {
	return RootCmd.Execute()
}

func init() {
	RootCmd.PersistentFlags().BoolP("verbose", "v", false, "Enable verbose output")
	RootCmd.PersistentFlags().BoolP("quiet", "q", false, "Suppress non-essential output")
	RootCmd.PersistentFlags().StringP("config", "c", "", "Config file path")

	// Keep --help laser-focused on the core daily workflow while leaving all
	// plumbing & power-user commands 100% runnable by name.
	for _, hidden := range []*cobra.Command{
		credentialCmd, promptCmd, hookCmd, installCmd, uninstallCmd,
		patternCmd, detectCmd, repoCmd, reportCmd, ruleCmd,
		backupCmd, restoreCmd, sshKeyCmd, authCmd, fixCmd,
		whoamiCmd, importCmd, scanCmd, updateCmd, agentCmd,
	} {
		if hidden != nil {
			hidden.Hidden = true
		}
	}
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
