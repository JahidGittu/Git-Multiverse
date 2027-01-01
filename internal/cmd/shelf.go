package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var shelfCmd = &cobra.Command{
	Use:   "shelf",
	Short: "Zero-command multi-device sync (GitHub Private Vault + LAN P2P) & portable .gmshelf handoff",
	Long: `Share repositories cleanly across laptops without raw folder leaks or split-brain overwrites:
  gitm shelf sync [dir]           Sync current/all local repos via LAN or private GitHub vault
  gitm shelf pull [repo] [dir]    List, preview, or resume encrypted work from other devices
  gitm shelf watch [dir]          Approve a repository for selective multi-device sync (--list / --remove)
  gitm shelf export               Export compact encrypted .gmshelf snapshot (valid .git only)
  gitm shelf import <file> [dir]  Dry-run preview (default) or --apply unpack of .gmshelf
  gitm shelf inbox                List snapshots waiting inside mapped sync folder
  gitm shelf policy [mode]        Set routing policy: paused | auto | github-vault | lan-only | folder
  gitm shelf devices              List locally paired & GitHub-vault peer devices
  gitm shelf receive              [experimental: GITM_EXPERIMENTAL_LAN=1] Listen on LAN with TLS 1.3
  gitm shelf pair <addr> --pin N  [experimental: GITM_EXPERIMENTAL_LAN=1] Pair with a LAN peer`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return listPairedDevicesCLI()
	},
}

var (
	shelfOutPath          string
	shelfPassphrase       string
	shelfAskPassphrase    bool
	shelfIncludeEnv       bool
	shelfApplyWT          bool
	shelfForceApply       bool
	shelfPin              string
	shelfDestRoot         string
	shelfLoopback         bool
	shelfFolderPath       string
	shelfGitHubAccount    string
	shelfSyncAutoOnCommit bool
	shelfSyncHookMode     bool
	shelfSyncAll          bool
	shelfSyncQuiet        bool
	shelfWatchList        bool
	shelfWatchRemove      bool
	shelfDevicesPrune     bool
	shelfDevicesPurgeID   string
	shelfPolicyLan        bool
	shelfConflictStrategy string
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
	if !IsInteractiveTTY() || services.IsNonInteractiveEnv() {
		return "", fmt.Errorf("interactive passphrase prompt (-p) requires a terminal; pass --passphrase <secret> or set GITM_SHELF_PASSPHRASE")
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
			ApplyWorktree:    shelfApplyWT,
			Force:            shelfForceApply,
			ConflictStrategy: shelfConflictStrategy,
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
				ApplyWorktree:    shelfApplyWT,
				Force:            shelfForceApply,
				ConflictStrategy: shelfConflictStrategy,
			})
		}
		if err != nil {
			return err
		}
		if res.DryRun {
			fmt.Printf("\n  [Dry-Run Preview] %s -> %s (no files modified)\n", res.Manifest.RepoName, res.TargetRepoDir)
			fmt.Printf("  Files to add (%d):     %s\n", len(res.PreviewAdded), strings.Join(res.PreviewAdded, ", "))
			fmt.Printf("  Files to overwrite (%d): %s\n", len(res.PreviewChanged), strings.Join(res.PreviewChanged, ", "))
			if len(res.ConflictFiles) > 0 {
				fmt.Printf("  Conflicting files (%d):  %s\n", len(res.ConflictFiles), strings.Join(res.ConflictFiles, ", "))
			}
			if len(res.PreviewEnvFiles) > 0 {
				fmt.Printf("  Encrypted .env files (%d): %s\n", len(res.PreviewEnvFiles), strings.Join(res.PreviewEnvFiles, ", "))
			}
			if res.ConflictDetail != "" {
				fmt.Printf("  Warning: %s\n", res.ConflictDetail)
			}
			fmt.Printf("  Pass --apply to extract into %s (add --force --conflict=keep-both to preserve colliding edits).\n", res.TargetRepoDir)
			return nil
		}
		fmt.Printf("\n  Imported %s -> %s\n", res.Manifest.RepoName, res.TargetRepoDir)
		if res.SafetyCheckpointID != "" {
			fmt.Printf("  Safety checkpoint created before overwrite: %s\n", res.SafetyCheckpointID)
		}
		if res.ImportedRef != "" {
			fmt.Printf("  Git ref: %s\n", res.ImportedRef)
		}
		if res.SavedConflictDir != "" {
			fmt.Printf("  Saved incoming colliding files cleanly -> %s\n", res.SavedConflictDir)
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
		if sess.PairCode != "" {
			fmt.Printf("  Quick Code:  %s\n", sess.PairCode)
		}
		fmt.Printf("  Dest Root:   %s\n", destRoot)
		fmt.Printf("  Run on peer: gitm shelf pair %s --pin %s\n", sess.Address, sess.PairingPIN)
		fmt.Println("  Press Ctrl+C to stop...")

		<-sess.WaitClosed
		return nil
	},
}

var shelfPairCmd = &cobra.Command{
	Use:   "pair <ip:port | gitm-lan://...>",
	Short: "Pair with a listening LAN peer device (accepts ip:port --pin N or gitm-lan:// code)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !services.IsExperimentalLANEnabled() {
			return fmt.Errorf("direct Wi-Fi LAN pairing is disabled by default. Enable it in Devices or via 'gitm shelf policy --lan' / GITM_EXPERIMENTAL_LAN=1")
		}
		addr, pin := services.ParseLANPairInput(args[0], shelfPin)
		if strings.TrimSpace(pin) == "" {
			return fmt.Errorf("--pin is required (or pass a full gitm-lan://...#PIN quick code)")
		}
		peer, err := services.PairWithLANPeer(cmd.Context(), addr, pin)
		if err != nil {
			return err
		}
		fmt.Printf("\n  Paired cleanly with %s (%s)\n", peer.DeviceName, peer.LastAddr)
		fmt.Printf("  SPKI Pin: %s...\n", peer.TLSSPKIHash[:16])
		return nil
	},
}

var shelfDiscoverCmd = &cobra.Command{
	Use:   "discover",
	Short: "Scan same Wi-Fi/LAN briefly for active GitMultiverse receivers",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !services.IsExperimentalLANEnabled() {
			return fmt.Errorf("direct Wi-Fi LAN discovery is disabled. Enable via 'gitm shelf policy --lan' or GITM_EXPERIMENTAL_LAN=1")
		}
		fmt.Println("Scanning local network for active GitMultiverse receivers (~2s)...")
		peers, err := services.DiscoverLANPeers(cmd.Context(), 0)
		if err != nil {
			return err
		}
		if len(peers) == 0 {
			fmt.Println("  No active LAN receivers detected right now. Start 'gitm shelf receive' on the other laptop.")
			return nil
		}
		fmt.Printf("\n  Discovered %d listening peer(s):\n\n", len(peers))
		for _, p := range peers {
			fmt.Printf("  • %-22s  %-22s  SPKI:%s\n", p.DeviceName, p.Address, p.SPKIShort)
		}
		fmt.Println()
		return nil
	},
}

var shelfPolicyCmd = &cobra.Command{
	Use:   "policy [paused|auto|github-vault|lan-only|folder]",
	Short: "Inspect or update smart multi-device sync routing policy",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := services.LoadSyncConfig()
		if len(args) == 0 && !cmd.Flags().Changed("folder") && !cmd.Flags().Changed("github-account") && !cmd.Flags().Changed("include-env") && !cmd.Flags().Changed("auto-commit") && !cmd.Flags().Changed("lan") {
			fmt.Printf("\n  Routing policy:    %s\n", cfg.Policy)
			if cfg.SyncScope != "" {
				fmt.Printf("  Sync scope:        %s (%d repo(s))\n", cfg.SyncScope, len(cfg.WatchedRepos))
			}
			if cfg.GitHubAccount != "" {
				fmt.Printf("  GitHub account:    %s\n", cfg.GitHubAccount)
			}
			if cfg.SyncFolder != "" {
				fmt.Printf("  Sync folder:       %s\n", cfg.SyncFolder)
			}
			fmt.Printf("  Encrypted .env:    %t\n", cfg.AutoIncludeEnv)
			fmt.Printf("  Auto on commit:    %t\n", cfg.AutoOnCommit)
			fmt.Printf("  Auto-watch init:   %t\n", cfg.AutoWatchNewRepos)
			fmt.Printf("  Direct Wi-Fi LAN:  %t\n\n", cfg.ExperimentalLANEnabled)
			return nil
		}
		if len(args) > 0 {
			cfg.Policy = strings.ToLower(strings.TrimSpace(args[0]))
		}
		if cmd.Flags().Changed("folder") {
			cfg.SyncFolder = shelfFolderPath
		}
		if cmd.Flags().Changed("github-account") {
			cfg.GitHubAccount = strings.TrimSpace(shelfGitHubAccount)
		}
		if cmd.Flags().Changed("include-env") {
			cfg.AutoIncludeEnv = shelfIncludeEnv
		}
		if cmd.Flags().Changed("auto-commit") {
			cfg.AutoOnCommit = shelfSyncAutoOnCommit
		}
		if cmd.Flags().Changed("lan") {
			cfg.LanEnabled = shelfPolicyLan
		}
		if err := services.SaveSyncConfig(cfg); err != nil {
			return err
		}
		fmt.Printf("Updated sync routing policy -> %s\n", cfg.Policy)
		return nil
	},
}

var shelfSyncCmd = &cobra.Command{
	Use:   "sync [repo-dir]",
	Short: "Encrypt & push current (or all) local repos to peer devices (LAN -> GitHub Private Vault -> Folder)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := services.LoadSyncConfig()
		if shelfSyncHookMode {
			// Ultra-fast no-op exit BEFORE opening DB if paused, AutoOnCommit off, or unwatched repo.
			if cfg.Policy == services.RoutingPolicyPaused || !cfg.AutoOnCommit {
				return nil
			}
			repoDir := "."
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				repoDir = args[0]
			}
			if root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir); ok {
				repoDir = root
			} else if abs, aErr := filepath.Abs(repoDir); aErr == nil {
				repoDir = abs
			}
			if !services.IsRepoWatchedForSync(cfg, repoDir) {
				return nil
			}
			db, dbErr := initDB()
			if dbErr != nil || db == nil {
				return nil
			}
			u, uErr := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User")
			if uErr != nil || u == nil {
				return nil
			}
			synced, _ := services.TriggerAutoOnCommitSync(cmd.Context(), db, u.ID, repoDir)
			if synced && !shelfSyncQuiet {
				fmt.Println("  ☁️  [GitMultiverse] Synced committed snapshot to peer devices")
			}
			return nil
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
		if cfg.Policy == services.RoutingPolicyPaused {
			return fmt.Errorf("sync policy is paused — choose approved projects and run 'gitm shelf policy auto' first, or use 'gitm shelf export'")
		}
		if cmd.Flags().Changed("include-env") {
			cfg.AutoIncludeEnv = shelfIncludeEnv
		}
		if shelfSyncAll {
			if !strings.EqualFold(cfg.SyncScope, "selected") || len(cfg.WatchedRepos) == 0 {
				return fmt.Errorf("no approved projects configured for sync — approve projects in Devices & Sync or run 'gitm shelf watch'")
			}
			repoPaths := append([]string{}, cfg.WatchedRepos...)
			sum, sErr := services.AutoSyncWatchedRepos(cmd.Context(), db, userID, repoPaths, false)
			if sErr != nil {
				return sErr
			}
			if !shelfSyncQuiet {
				fmt.Printf("\n  Synced %d repo(s), skipped %d unchanged, %d error(s)\n", len(sum.SyncedRepos), len(sum.SkippedRepos), len(sum.Errors))
				for _, r := range sum.SyncedRepos {
					fmt.Printf("  ✓ %-24s [%s] %s\n", r.Manifest.RepoName, r.RouteUsed, r.Detail)
				}
				for _, e := range sum.Errors {
					fmt.Printf("  ! %s\n", e)
				}
			}
			return nil
		}
		repoDir := "."
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			repoDir = args[0]
		}
		res, err := services.RouteSmartSync(cmd.Context(), services.ShelfExportOptions{
			RepoDir:    repoDir,
			Passphrase: shelfPassphrase,
			IncludeEnv: cfg.AutoIncludeEnv,
			DB:         db,
			UserID:     userID,
		}, cfg, "")
		if err != nil {
			return err
		}
		if !shelfSyncQuiet {
			fmt.Printf("\n  ✓ Synced %s (%s) via %s\n  %s\n\n", res.Manifest.RepoName, res.Manifest.SnapshotID, res.RouteUsed, res.Detail)
		}
		return nil
	},
}

var shelfPullCmd = &cobra.Command{
	Use:   "pull [repo-name] [target-dir]",
	Short: "Discover and pull encrypted workspace snapshots from your other devices via GitHub Private Vault",
	Args:  cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User")
		if err != nil {
			return err
		}
		cfg := services.LoadSyncConfig()
		if cfg.Policy != services.RoutingPolicyAuto && cfg.Policy != services.RoutingPolicyGitHub && len(args) == 0 {
			fmt.Println("\n  Multi-device GitHub sync is paused/local-only. Enable sync first (e.g. gitm shelf policy auto --github-account <name>).")
			return nil
		}
		list, err := services.ListGitHubVaultSnapshots(cmd.Context(), db, user.ID, cfg)
		if err != nil {
			return err
		}
		if len(args) == 0 {
			if len(list) == 0 {
				fmt.Println("\n  No snapshots found in your private GitHub sync vault yet.")
				return nil
			}
			fmt.Printf("\n  GitHub Private Vault Snapshots (%d):\n\n", len(list))
			for _, item := range list {
				tag := "other device"
				if !item.FromOtherDevice {
					tag = "this device"
				}
				fmt.Printf("  %-22s from %-14s [%s · branch:%s · %s]\n",
					item.Manifest.RepoName,
					item.Manifest.DeviceName,
					tag,
					item.Manifest.Branch,
					item.AccountUsername,
				)
			}
			fmt.Print("\n  Resume any project: gitm shelf pull <repo-name> [target-dir] --apply\n\n")
			return nil
		}
		wanted := strings.TrimSpace(args[0])
		var chosen *services.GitHubVaultSnapshotSummary
		for i := range list {
			if strings.EqualFold(list[i].Manifest.RepoName, wanted) || strings.EqualFold(list[i].Manifest.SnapshotID, wanted) {
				chosen = &list[i]
				break
			}
		}
		if chosen == nil {
			return fmt.Errorf("no snapshot matching %q found in your private GitHub sync vault", wanted)
		}
		targetDir := ""
		if len(args) > 1 {
			targetDir = args[1]
		} else if strings.TrimSpace(chosen.LocalMatchPath) != "" {
			targetDir = chosen.LocalMatchPath
			fmt.Printf("  Matched local checkout by root fingerprint: %s\n", targetDir)
		} else {
			targetDir = filepath.Join(".", chosen.Manifest.RepoName)
		}
		res, err := services.PullGitHubVaultSnapshot(cmd.Context(), db, user.ID, chosen.AccountName, chosen.SnapshotPath, targetDir, shelfPassphrase, services.ShelfImportOptions{
			ApplyWorktree:    shelfApplyWT,
			Force:            shelfForceApply,
			ConflictStrategy: shelfConflictStrategy,
		})
		if err != nil {
			return err
		}
		if res.DryRun {
			fmt.Printf("\n  [Preview from %s] %s -> %s\n", chosen.Manifest.DeviceName, res.Manifest.RepoName, res.TargetRepoDir)
			fmt.Printf("  Files to add (%d) · overwrite (%d) · encrypted .env (%d)\n", len(res.PreviewAdded), len(res.PreviewChanged), len(res.PreviewEnvFiles))
			if len(res.ConflictFiles) > 0 {
				fmt.Printf("  Conflicting files (%d): %s\n", len(res.ConflictFiles), strings.Join(res.ConflictFiles, ", "))
			}
			if res.ConflictDetail != "" {
				fmt.Printf("  Warning: %s\n", res.ConflictDetail)
			}
			fmt.Printf("  Run with --apply to extract into %s\n\n", res.TargetRepoDir)
			return nil
		}
		if res.SavedConflictDir != "" {
			fmt.Printf("  Saved incoming colliding files cleanly -> %s\n", res.SavedConflictDir)
		}
		fmt.Printf("\n  ✓ Resumed %s (from %s) -> %s (%d files, %d env)\n\n", res.Manifest.RepoName, chosen.Manifest.DeviceName, res.TargetRepoDir, res.FilesRestored, res.EnvRestored)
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
	Short: "List registered devices or prune stale/duplicate keys from GitHub Vault",
	RunE: func(cmd *cobra.Command, args []string) error {
		if shelfDevicesPrune {
			db, dbErr := initDB()
			var userID uuid.UUID
			if dbErr == nil && db != nil {
				if u, uErr := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User"); uErr == nil && u != nil {
					userID = u.ID
				}
			}
			res, err := services.PruneStaleVaultDevices(cmd.Context(), db, userID)
			if err != nil {
				return err
			}
			fmt.Printf("\n  ✓ Removed %d stale/duplicate device record(s) (%d deleted from GitHub Vault); %d peer record(s) remaining.\n\n",
				res.RemovedCount, res.VaultDeletedCount, res.RemainingCount)
			return nil
		}
		if strings.TrimSpace(shelfDevicesPurgeID) != "" {
			db, dbErr := initDB()
			var userID uuid.UUID
			if dbErr == nil && db != nil {
				if u, uErr := repository.NewUserRepository(db).FindOrCreateGuest(cmd.Context(), "GitMultiverse User"); uErr == nil && u != nil {
					userID = u.ID
				}
			}
			if err := services.PurgeTrustedDevice(cmd.Context(), db, userID, strings.TrimSpace(shelfDevicesPurgeID), true); err != nil {
				return err
			}
			fmt.Printf("\n  ✓ Purged device %s cleanly from GitHub Vault and local registry.\n\n", strings.TrimSpace(shelfDevicesPurgeID))
			return nil
		}
		return listPairedDevicesCLI()
	},
}

func resolveWatchTargetRepoRoot(args []string) (string, error) {
	target := "."
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		target = args[0]
	}
	root, ok := pkgGit.ResolveGitWorktreeRoot(target)
	if !ok {
		abs, aErr := filepath.Abs(target)
		if aErr != nil {
			abs = target
		}
		return "", fmt.Errorf("refusing non-Git folder %q (only valid .git repositories can be watched for sync)", abs)
	}
	return services.ValidateSafeDirectoryPath(root)
}

var shelfWatchCmd = &cobra.Command{
	Use:   "watch [repo-dir]",
	Short: "Approve or manage repositories included in selective multi-device sync",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if shelfWatchList && len(args) == 0 && !shelfWatchRemove {
			cfg := services.LoadSyncConfig()
			fmt.Printf("\n  Sync scope: %s (%d approved repo(s))\n", cfg.SyncScope, len(cfg.WatchedRepos))
			for _, w := range cfg.WatchedRepos {
				fmt.Printf("  • %s\n", w)
			}
			fmt.Println()
			return nil
		}
		root, err := resolveWatchTargetRepoRoot(args)
		if err != nil {
			return err
		}
		if shelfWatchRemove {
			removed, rErr := services.RemoveWatchedRepoFromSyncConfig(root)
			if rErr != nil {
				return rErr
			}
			if removed {
				fmt.Printf("  ✓ Removed %s from approved sync projects\n", root)
			} else {
				fmt.Printf("  %s was not in the approved sync list\n", root)
			}
			return nil
		}
		if err := services.AddWatchedRepoToSyncConfig(root); err != nil {
			return err
		}
		cfg := services.LoadSyncConfig()
		if !strings.EqualFold(cfg.SyncScope, "selected") {
			cfg.SyncScope = "selected"
			if err := services.SaveSyncConfig(cfg); err != nil {
				return err
			}
		}
		fmt.Printf("  ✓ Approved %s for selective device sync (total: %d)\n", root, len(cfg.WatchedRepos))
		if cfg.Policy == services.RoutingPolicyPaused {
			fmt.Println("  Note: Sync routing policy is still paused; run 'gitm shelf policy auto' when ready to enable transfers.")
		}
		return nil
	},
}

var shelfUnwatchCmd = &cobra.Command{
	Use:   "unwatch [repo-dir]",
	Short: "Remove a repository from the approved multi-device sync list",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		root, err := resolveWatchTargetRepoRoot(args)
		if err != nil {
			return err
		}
		removed, rErr := services.RemoveWatchedRepoFromSyncConfig(root)
		if rErr != nil {
			return rErr
		}
		if removed {
			fmt.Printf("  ✓ Removed %s from approved sync projects\n", root)
		} else {
			fmt.Printf("  %s was not in the approved sync list\n", root)
		}
		return nil
	},
}

func listPairedDevicesCLI() error {
	recs, err := services.ListDeviceTrustRecords()
	if err != nil {
		return err
	}
	if len(recs) == 0 {
		fmt.Println("\n  No registered devices yet.")
		return nil
	}
	fmt.Printf("\n  Registered Devices (%d):\n\n", len(recs))
	for _, r := range recs {
		fmt.Printf("  %-20s %-14s %-10s %-24s %s\n", r.DeviceName, r.Source, r.TrustStatus, r.Fingerprint, r.DeviceID)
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
	shelfImportCmd.Flags().StringVar(&shelfConflictStrategy, "conflict", "", "Conflict handling: abort-safe | keep-both | overwrite-checkpoint")

	shelfReceiveCmd.Flags().StringVar(&shelfDestRoot, "dest", "", "Destination workspace folder for incoming repositories")
	shelfReceiveCmd.Flags().StringVar(&shelfPassphrase, "passphrase", "", "Passphrase for incoming encrypted pockets")
	shelfReceiveCmd.Flags().BoolVar(&shelfLoopback, "loopback", false, "Bind 127.0.0.1 only for local testing")

	shelfPairCmd.Flags().StringVar(&shelfPin, "pin", "", "6-digit single-use PIN shown on receiving peer")

	shelfPolicyCmd.Flags().StringVar(&shelfFolderPath, "folder", "", "Optional local cloud sync folder (OneDrive/Drive/Syncthing)")
	shelfPolicyCmd.Flags().StringVar(&shelfGitHubAccount, "github-account", "", "Preferred GitHub account name for private vault sync")
	shelfPolicyCmd.Flags().BoolVar(&shelfIncludeEnv, "include-env", false, "Include encrypted .env pocket during multi-device sync")
	shelfPolicyCmd.Flags().BoolVar(&shelfSyncAutoOnCommit, "auto-commit", false, "Enable automatic multi-device sync sweeps on commits")
	shelfPolicyCmd.Flags().BoolVar(&shelfPolicyLan, "lan", false, "Enable or disable Same-Network Direct Wi-Fi LAN discovery & pairing")
	shelfDevicesCmd.Flags().BoolVar(&shelfDevicesPrune, "prune", false, "Remove stale/duplicate pending & revoked device entries from GitHub Vault and local registry")
	shelfDevicesCmd.Flags().StringVar(&shelfDevicesPurgeID, "purge", "", "Permanently remove a specific device ID from GitHub Vault and local registry")
	shelfInboxCmd.Flags().StringVar(&shelfFolderPath, "folder", "", "Sync folder path override")

	shelfSyncCmd.Flags().BoolVar(&shelfIncludeEnv, "include-env", true, "Include encrypted .env pocket inside snapshot")
	shelfSyncCmd.Flags().BoolVar(&shelfSyncAll, "all", false, "Sync all watched local repositories with unpushed or uncommitted edits")
	shelfSyncCmd.Flags().BoolVar(&shelfSyncHookMode, "auto-on-commit", false, "Triggered automatically after commits (fast no-op when paused or unwatched)")
	shelfSyncCmd.Flags().StringVar(&shelfPassphrase, "passphrase", "", "Optional portable passphrase")
	shelfSyncCmd.Flags().BoolVar(&shelfSyncQuiet, "quiet", false, "Suppress informational output")

	shelfPullCmd.Flags().BoolVar(&shelfApplyWT, "apply", false, "Apply snapshot changes to disk (default false = dry-run preview)")
	shelfPullCmd.Flags().BoolVar(&shelfForceApply, "force", false, "Overwrite uncommitted edits safely (creates checkpoint first)")
	shelfPullCmd.Flags().StringVar(&shelfConflictStrategy, "conflict", "", "Conflict handling: abort-safe | keep-both | overwrite-checkpoint")
	shelfPullCmd.Flags().StringVar(&shelfPassphrase, "passphrase", "", "Decryption passphrase if set on sender")

	shelfWatchCmd.Flags().BoolVar(&shelfWatchList, "list", false, "List approved repositories in sync scope")
	shelfWatchCmd.Flags().BoolVar(&shelfWatchRemove, "remove", false, "Remove repository from approved sync list")

	shelfCmd.AddCommand(shelfSyncCmd, shelfPullCmd, shelfWatchCmd, shelfUnwatchCmd, shelfExportCmd, shelfImportCmd, shelfReceiveCmd, shelfPairCmd, shelfDiscoverCmd, shelfPolicyCmd, shelfInboxCmd, shelfDevicesCmd)
	RootCmd.AddCommand(shelfCmd)
}
