package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var shelfCmd = &cobra.Command{
	Use:   "shelf",
	Short: "Portable .gmshelf handoff & smart sync-folder multi-device sync (LAN is [experimental])",
	Long: `Share repositories cleanly across laptops without raw folder leaks or split-brain overwrites:
  gitm shelf export               Export compact encrypted .gmshelf snapshot (valid .git only)
  gitm shelf import <file> [dir]  Dry-run preview (default) or --apply unpack of .gmshelf
  gitm shelf inbox                List snapshots waiting inside mapped sync folder
  gitm shelf policy [mode]        Set routing policy: paused | auto | lan-only | folder
  gitm shelf devices              List locally paired peer devices
  gitm shelf receive              [experimental: GITM_EXPERIMENTAL_LAN=1] Listen on LAN with TLS 1.3
  gitm shelf pair <addr> --pin N  [experimental: GITM_EXPERIMENTAL_LAN=1] Pair with a LAN peer`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return listPairedDevicesCLI()
	},
}

var (
	shelfOutPath       string
	shelfPassphrase    string
	shelfAskPassphrase bool
	shelfIncludeEnv    bool
	shelfApplyWT       bool
	shelfForceApply    bool
	shelfPin           string
	shelfDestRoot      string
	shelfLoopback      bool
	shelfFolderPath    string
)

func resolveShelfPassphrase(confirmTwice bool) (string, error) {
	if strings.TrimSpace(shelfPassphrase) != "" {
		return shelfPassphrase, nil
	}
	if envPass := strings.TrimSpace(os.Getenv("GITM_SHELF_PASSPHRASE")); envPass != "" {
		return envPass, nil
	}
	if !shelfAskPassphrase {
		return "", nil
	}
	pass, err := InputPassword("Enter shelf passphrase:", true)
	if err != nil {
		return "", err
	}
	if confirmTwice {
		again, err := InputPassword("Confirm shelf passphrase:", true)
		if err != nil {
			return "", err
		}
		if pass != again {
			return "", fmt.Errorf("passphrases do not match")
		}
	}
	return pass, nil
}

var shelfExportCmd = &cobra.Command{
	Use:   "export [repo-dir]",
	Short: "Export current .git repository as a compact encrypted .gmshelf snapshot",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		repoDir := "."
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			repoDir = args[0]
		}
		pass, pErr := resolveShelfPassphrase(true)
		if pErr != nil {
			if IsInterrupt(pErr) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return pErr
		}
		res, err := services.ExportRepoShelfBundle(cmd.Context(), services.ShelfExportOptions{
			RepoDir:    repoDir,
			OutPath:    shelfOutPath,
			Passphrase: pass,
			IncludeEnv: shelfIncludeEnv,
		})
		if err != nil {
			return err
		}
		fmt.Printf("\n  Exported encrypted shelf snapshot -> %s (%.1f KB)\n", res.OutPath, float64(res.SizeBytes)/1024)
		fmt.Printf("  Snapshot ID: %s  |  Files: %d\n", res.Manifest.SnapshotID, res.Manifest.UntrackedFiles)
		if len(res.Manifest.SkippedFiles) > 0 {
			fmt.Printf("  ⚠️  Skipped %d oversized file(s):\n", len(res.Manifest.SkippedFiles))
			for _, sf := range res.Manifest.SkippedFiles {
				fmt.Printf("     - %s\n", sf)
			}
			return fmt.Errorf("partial export: %d file(s) exceeded the 32 MiB shelf limit", len(res.Manifest.SkippedFiles))
		}
		return nil
	},
}

var shelfImportCmd = &cobra.Command{
	Use:   "import <bundle.gmshelf> [target-dir]",
	Short: "Verify, decrypt, and import a .gmshelf snapshot cleanly",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		bundlePath := args[0]
		targetDir := ""
		if len(args) > 1 {
			targetDir = args[1]
		} else {
			base := strings.TrimSuffix(filepath.Base(bundlePath), ".gmshelf")
			if idx := strings.LastIndex(base, "-"); idx > 0 {
				base = base[:idx]
			}
			targetDir = filepath.Join(".", base)
		}
		db, dbErr := initDB()
		var userID uuid.UUID
		if dbErr == nil && db != nil {
			if u, uErr := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User"); uErr == nil && u != nil {
				userID = u.ID
			}
		} else {
			db = nil
		}
		pass, pErr := resolveShelfPassphrase(false)
		if pErr != nil {
			if IsInterrupt(pErr) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return pErr
		}
		res, err := services.ImportRepoShelfBundleWithOptions(cmd.Context(), db, userID, bundlePath, targetDir, pass, services.ShelfImportOptions{
			ApplyWorktree: shelfApplyWT,
			Force:         shelfForceApply,
		})
		if err != nil && pass == "" && IsInteractiveTTY() && strings.Contains(strings.ToLower(err.Error()), "decrypt") {
			// Bundle is likely passphrase-encrypted; prompt masked passphrase inline cleanly.
			entered, askErr := InputPassword("Enter shelf decryption passphrase:", true)
			if askErr != nil {
				if IsInterrupt(askErr) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return askErr
			}
			res, err = services.ImportRepoShelfBundleWithOptions(cmd.Context(), db, userID, bundlePath, targetDir, entered, services.ShelfImportOptions{
				ApplyWorktree: shelfApplyWT,
				Force:         shelfForceApply,
			})
		}
		if err != nil {
			return err
		}
		if res.DryRun {
			fmt.Printf("\n  [Dry-Run Preview] %s -> %s (no files modified)\n", res.Manifest.RepoName, res.TargetRepoDir)
			fmt.Printf("  Files to add (%d):     %s\n", len(res.PreviewAdded), strings.Join(res.PreviewAdded, ", "))
			fmt.Printf("  Files to overwrite (%d): %s\n", len(res.PreviewChanged), strings.Join(res.PreviewChanged, ", "))
			if len(res.PreviewEnvFiles) > 0 {
				fmt.Printf("  Encrypted .env files (%d): %s\n", len(res.PreviewEnvFiles), strings.Join(res.PreviewEnvFiles, ", "))
			}
			if res.ConflictDetail != "" {
				fmt.Printf("  Warning: %s\n", res.ConflictDetail)
			}
			fmt.Printf("  Pass --apply to extract into %s (add --force if repo has uncommitted edits).\n", res.TargetRepoDir)
			return nil
		}
		fmt.Printf("\n  Imported %s -> %s\n", res.Manifest.RepoName, res.TargetRepoDir)
		if res.SafetyCheckpointID != "" {
			fmt.Printf("  Safety checkpoint created before overwrite: %s\n", res.SafetyCheckpointID)
		}
		if res.ImportedRef != "" {
			fmt.Printf("  Git ref: %s\n", res.ImportedRef)
		}
		if res.HasConflict {
			fmt.Printf("  Warning: %s\n", res.ConflictDetail)
		}
		if res.AccountBound != "" {
			fmt.Printf("  Auto-locked identity account: %s\n", res.AccountBound)
		}
		fmt.Printf("  Restored %d file(s), %d .env pocket file(s).\n", res.FilesRestored, res.EnvRestored)
		return nil
	},
}

var shelfReceiveCmd = &cobra.Command{
	Use:   "receive",
	Short: "[experimental] Listen on office/home Wi-Fi with TLS 1.3 (requires GITM_EXPERIMENTAL_LAN=1)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !services.IsExperimentalLANEnabled() {
			return fmt.Errorf("LAN sync is currently [experimental] and disabled by default. Set GITM_EXPERIMENTAL_LAN=1 to opt in, or use Sync Folder / 'gitm shelf export'")
		}
		destRoot := strings.TrimSpace(shelfDestRoot)
		if destRoot == "" {
			roots := services.ResolveDefaultWorkspaceRoots()
			if len(roots) > 0 {
				destRoot = roots[0]
			} else {
				destRoot, _ = os.Getwd()
			}
		}
		db, dbErr := initDB()
		var userID uuid.UUID
		if dbErr == nil && db != nil {
			if u, uErr := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User"); uErr == nil && u != nil {
				userID = u.ID
			}
		} else {
			db = nil
		}

		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()

		sess, err := services.StartLANReceiver(ctx, db, userID, destRoot, shelfPassphrase, shelfLoopback)
		if err != nil {
			return err
		}
		defer func() { _ = sess.Close() }()

		fmt.Println("\n  GitMultiverse LAN Receiver Listening (TLS 1.3):")
		fmt.Printf("  Address:     %s\n", sess.Address)
		fmt.Printf("  Pairing PIN: %s  (single-use · locks after 3 bad attempts · expires %s)\n", sess.PairingPIN, sess.ExpiresAt.Format("15:04:05"))
		fmt.Printf("  Dest Root:   %s\n", destRoot)
		fmt.Printf("  Run on peer: gitm shelf pair %s --pin %s\n", sess.Address, sess.PairingPIN)
		fmt.Println("  Press Ctrl+C to stop...")

		<-sess.WaitClosed
		return nil
	},
}

var shelfPairCmd = &cobra.Command{
	Use:   "pair <ip:port>",
	Short: "[experimental] Pair with a listening LAN peer device (requires GITM_EXPERIMENTAL_LAN=1)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !services.IsExperimentalLANEnabled() {
			return fmt.Errorf("LAN pairing is currently [experimental] and disabled by default. Set GITM_EXPERIMENTAL_LAN=1 to opt in")
		}
		if strings.TrimSpace(shelfPin) == "" {
			return fmt.Errorf("--pin is required (read 6-digit PIN shown on peer)")
		}
		peer, err := services.PairWithLANPeer(cmd.Context(), args[0], strings.TrimSpace(shelfPin))
		if err != nil {
			return err
		}
		fmt.Printf("\n  Paired cleanly with %s (%s)\n", peer.DeviceName, peer.LastAddr)
		fmt.Printf("  SPKI Pin: %s...\n", peer.TLSSPKIHash[:16])
		return nil
	},
}

var shelfPolicyCmd = &cobra.Command{
	Use:   "policy [paused|auto|lan-only|folder]",
	Short: "Inspect or update smart sync routing policy",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := services.LoadSyncConfig()
		if len(args) == 0 {
			fmt.Printf("\n  Routing policy: %s\n", cfg.Policy)
			if cfg.SyncFolder != "" {
				fmt.Printf("  Sync folder:    %s\n", cfg.SyncFolder)
			}
			return nil
		}
		cfg.Policy = strings.ToLower(strings.TrimSpace(args[0]))
		if strings.TrimSpace(shelfFolderPath) != "" {
			cfg.SyncFolder = shelfFolderPath
		}
		if err := services.SaveSyncConfig(cfg); err != nil {
			return err
		}
		fmt.Printf("Updated sync routing policy -> %s\n", cfg.Policy)
		return nil
	},
}

var shelfInboxCmd = &cobra.Command{
	Use:   "inbox",
	Short: "List encrypted .gmshelf snapshots ready inside mapped sync folder",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := services.LoadSyncConfig()
		folder := strings.TrimSpace(shelfFolderPath)
		if folder == "" {
			folder = cfg.SyncFolder
		}
		if folder == "" {
			return fmt.Errorf("no sync folder configured (pass --folder or set via: gitm shelf policy auto --folder <dir>)")
		}
		list, err := services.ListSyncFolderSnapshots(folder)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Printf("\n  No .gmshelf snapshots waiting in %s\n", folder)
			return nil
		}
		fmt.Printf("\n  Sync Folder Inbox (%s):\n\n", folder)
		for _, s := range list {
			fmt.Printf("  %-24s id=%-12s %6.1f KB  %s\n", s.RepoName, s.SnapshotID, float64(s.SizeBytes)/1024, s.Path)
		}
		fmt.Println()
		return nil
	},
}

var shelfDevicesCmd = &cobra.Command{
	Use:   "devices",
	Short: "List paired peer devices",
	RunE: func(cmd *cobra.Command, args []string) error {
		return listPairedDevicesCLI()
	},
}

func listPairedDevicesCLI() error {
	devs, err := services.ListPairedDevices()
	if err != nil {
		return err
	}
	if len(devs) == 0 {
		fmt.Println("\n  No paired peer devices yet. Run 'gitm shelf receive' on target and 'gitm shelf pair <addr> --pin <PIN>' here.")
		return nil
	}
	fmt.Printf("\n  Paired Devices (%d):\n\n", len(devs))
	for _, d := range devs {
		fmt.Printf("  %-20s %-22s paired %s\n", d.DeviceName, d.LastAddr, d.PairedAt.Local().Format("2006-01-02 15:04"))
	}
	fmt.Println()
	return nil
}

func init() {
	shelfExportCmd.Flags().StringVarP(&shelfOutPath, "out", "o", "", "Output .gmshelf bundle file path")
	shelfExportCmd.Flags().StringVar(&shelfPassphrase, "passphrase", "", "Optional passphrase for portable decryption across unpaired devices (or set GITM_SHELF_PASSPHRASE)")
	shelfExportCmd.Flags().BoolVarP(&shelfAskPassphrase, "ask-passphrase", "p", false, "Prompt for a masked passphrase interactively (recommended — stays out of shell history)")
	shelfExportCmd.Flags().BoolVar(&shelfIncludeEnv, "include-env", false, "Pack .env files separately in encrypted zero-knowledge pocket")

	shelfImportCmd.Flags().StringVar(&shelfPassphrase, "passphrase", "", "Decryption passphrase if exported with passphrase (or set GITM_SHELF_PASSPHRASE)")
	shelfImportCmd.Flags().BoolVarP(&shelfAskPassphrase, "ask-passphrase", "p", false, "Prompt for a masked decryption passphrase interactively")
	shelfImportCmd.Flags().BoolVar(&shelfApplyWT, "apply", false, "Apply snapshot changes to disk (default false = safe dry-run preview)")
	shelfImportCmd.Flags().BoolVar(&shelfForceApply, "force", false, "Allow applying over uncommitted local edits (creates automatic checkpoint first)")

	shelfReceiveCmd.Flags().StringVar(&shelfDestRoot, "dest", "", "Destination workspace folder for incoming repositories")
	shelfReceiveCmd.Flags().StringVar(&shelfPassphrase, "passphrase", "", "Passphrase for incoming encrypted pockets")
	shelfReceiveCmd.Flags().BoolVar(&shelfLoopback, "loopback", false, "Bind 127.0.0.1 only for local testing")

	shelfPairCmd.Flags().StringVar(&shelfPin, "pin", "", "6-digit single-use PIN shown on receiving peer")

	shelfPolicyCmd.Flags().StringVar(&shelfFolderPath, "folder", "", "Optional local cloud sync folder (OneDrive/Drive/Syncthing)")
	shelfInboxCmd.Flags().StringVar(&shelfFolderPath, "folder", "", "Sync folder path override")

	shelfCmd.AddCommand(shelfExportCmd, shelfImportCmd, shelfReceiveCmd, shelfPairCmd, shelfPolicyCmd, shelfInboxCmd, shelfDevicesCmd)
	RootCmd.AddCommand(shelfCmd)
}
