package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var (
	wsDevIDFlag          string
	wsDevNameFlag        string
	wsDevRecipFlag       string
	wsDevUserFlag        string
	wsDevTrustFlag       bool
	wsVaultProjFlag      string
	wsVaultSrcFlag       string
	wsVaultTierFlag      string
	wsVaultOutFlag       string
	wsVaultFileFlag      string
	wsVaultUseEnrolled   bool
	wsLeaseProjFlag      string
	wsLeaseVaultFlag     string
	wsLeaseTierFlag      string
	wsLeasePermFlag      string
	wsLeaseDurFlag       int
	wsLeaseReasonFlag    string
	wsLeaseReqIDFlag     string
	wsLeaseIDFlag        string
	wsLeaseNoteFlag      string
	wsOffboardUserFlag   string
	wsOffboardReasonFlag string
)

// --- 1. Enrolled Vault Device Keys (Separate from Git SSH Transport Keys) ---

var workspaceDeviceCmd = &cobra.Command{
	Use:   "device",
	Short: "Manage Workspace-enrolled PQ encryption device keys (separate from Git SSH keys)",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceDeviceEnrollCmd = &cobra.Command{
	Use:   "enroll <workspace>",
	Short: "Enroll this machine's (or a teammate device's) PQ age encryption key into a Workspace",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		var dev *models.EnrolledVaultDevice
		if strings.TrimSpace(wsDevRecipFlag) == "" {
			dev, err = services.EnrollLocalDeviceToWorkspace(ctx, db, actor.ID, args[0])
		} else {
			targetUID := actor.ID
			if strings.TrimSpace(wsDevUserFlag) != "" {
				uid, uErr := uuid.Parse(strings.TrimSpace(wsDevUserFlag))
				if uErr != nil {
					return fmt.Errorf("invalid --user UUID: %w", uErr)
				}
				targetUID = uid
			}
			dev, err = services.EnrollWorkspaceDevice(ctx, db, actor.ID, args[0], targetUID, wsDevIDFlag, wsDevNameFlag, "", wsDevRecipFlag, wsDevTrustFlag)
		}
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(dev, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Enrolled device %s (status=%s, epoch=%d)\n\n", dev.DeviceID, dev.Status, dev.KeyEpoch)
		return nil
	},
}

var workspaceDeviceApproveCmd = &cobra.Command{
	Use:   "approve <workspace>",
	Short: "Approve a pending Workspace vault encryption device key",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsDevIDFlag) == "" {
			return fmt.Errorf("--device <device-id> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		if err := services.ApproveEnrolledVaultDevice(ctx, db, actor.ID, args[0], wsDevIDFlag); err != nil {
			return err
		}
		fmt.Printf("\n✅ Approved enrolled device %s in workspace %s\n\n", wsDevIDFlag, args[0])
		return nil
	},
}

var workspaceDeviceRevokeCmd = &cobra.Command{
	Use:   "revoke <workspace>",
	Short: "Revoke a Workspace vault encryption device key and flag vaults for DEK rotation",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsDevIDFlag) == "" {
			return fmt.Errorf("--device <device-id> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		if err := services.RevokeEnrolledVaultDevice(ctx, db, actor.ID, args[0], wsDevIDFlag); err != nil {
			return err
		}
		fmt.Printf("\n✅ Revoked device %s and flagged workspace vaults for DEK rotation\n\n", wsDevIDFlag)
		return nil
	},
}

var workspaceDeviceListCmd = &cobra.Command{
	Use:   "list <workspace>",
	Short: "List Workspace-enrolled encryption device keys",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if err != nil || db == nil {
			if wsJSONFlag {
				fmt.Println("[]")
				return nil
			}
			fmt.Println("\n  No enrolled devices found.")
			return nil
		}
		if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
			defer func() { _ = sqlDB.Close() }()
		}
		ctx := context.Background()
		user, uErr := repository.NewUserRepository(db).FindGuest(ctx)
		if uErr != nil || user == nil {
			if wsJSONFlag {
				fmt.Println("[]")
				return nil
			}
			fmt.Println("\n  No enrolled devices found.")
			return nil
		}
		snap, gErr := services.GetVaultGovernanceSnapshot(ctx, db, user.ID, args[0])
		if gErr != nil {
			return gErr
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(snap.EnrolledDevices, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\nEnrolled Vault Devices (%d)\n", len(snap.EnrolledDevices))
		for _, d := range snap.EnrolledDevices {
			fmt.Printf("  %-18s %-10s epoch=%d %s\n", d.DeviceID, d.Status, d.KeyEpoch, d.DeviceName)
		}
		fmt.Println()
		return nil
	},
}

// --- 2. Metadata-Bound Vault v3 Locking & Offboarding DEK Rotation ---

var workspaceVaultCmd = &cobra.Command{
	Use:   "vault",
	Short: "Manage metadata-bound Vault v3 tiers, status, and offboarding DEK rotation",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceVaultLockCmd = &cobra.Command{
	Use:   "lock <workspace> [repo-dir]",
	Short: "Encrypt .env into metadata-bound Vault v3 (.env.gitm) bound to workspace, project & tier",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		repoDir := "."
		if len(args) > 1 && strings.TrimSpace(args[1]) != "" {
			repoDir = args[1]
		} else if wd, err := os.Getwd(); err == nil {
			repoDir = wd
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		res, rec, err := services.LockProjectEnvV3(ctx, db, actor.ID, args[0], wsVaultProjFlag, repoDir, wsVaultSrcFlag, wsVaultOutFlag, wsVaultTierFlag, nil, wsVaultUseEnrolled)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(map[string]any{"result": res, "record": rec}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Locked Vault v3 (%s) tier=%s sec#=%d epoch=%d (%d var(s), %d recipient(s))\n\n",
			rec.VaultID, rec.Classification, rec.SecretVersion, rec.KeyEpoch, res.VarCount, res.RecipientCount)
		return nil
	},
}

var workspaceVaultRotateCmd = &cobra.Command{
	Use:   "rotate <workspace> [repo-dir]",
	Short: "Rotate Vault DEK, drop revoked device keys, increment epoch & surface upstream rotation advisory",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		repoDir := "."
		if len(args) > 1 && strings.TrimSpace(args[1]) != "" {
			repoDir = args[1]
		} else if wd, err := os.Getwd(); err == nil {
			repoDir = wd
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		res, err := services.RotateWorkspaceVaultAfterOffboarding(ctx, db, actor.ID, args[0], repoDir, wsVaultFileFlag, nil)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Rotated DEK for %s (%d recipient(s))\n", res.VaultFile, res.RecipientCount)
		if res.OffboardingNote != "" {
			fmt.Printf("  Advisory: %s\n", res.OffboardingNote)
		}
		fmt.Println()
		return nil
	},
}

var workspaceVaultStatusCmd = &cobra.Command{
	Use:   "status <workspace>",
	Short: "Inspect tracked Vault v3 records, epochs, and pending offboarding rotation flags",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if err != nil || db == nil {
			if wsJSONFlag {
				fmt.Println("{}")
				return nil
			}
			fmt.Println("\n  No workspace vaults tracked yet.")
			return nil
		}
		if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
			defer func() { _ = sqlDB.Close() }()
		}
		ctx := context.Background()
		user, uErr := repository.NewUserRepository(db).FindGuest(ctx)
		if uErr != nil || user == nil {
			if wsJSONFlag {
				fmt.Println("{}")
				return nil
			}
			fmt.Println("\n  No workspace vaults tracked yet.")
			return nil
		}
		snap, err := services.GetVaultGovernanceSnapshot(ctx, db, user.ID, args[0])
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(snap, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\nWorkspace Vaults (%d)\n", len(snap.TrackedVaults))
		for _, v := range snap.TrackedVaults {
			flag := ""
			if v.OffboardingRotateNeeded {
				flag = " [ROTATE NEEDED]"
			}
			fmt.Printf("  %-14s %-12s sec#%-3d epoch=%-2d %s%s\n", v.VaultID, v.Classification, v.SecretVersion, v.KeyEpoch, v.VaultFileName, flag)
		}
		fmt.Println()
		return nil
	},
}

// --- 3. Break-Glass Access Requests & Leases ---

var workspaceLeaseCmd = &cobra.Command{
	Use:   "lease",
	Short: "Request, approve, list, and revoke temporary Break-Glass Vault Access Leases",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceLeaseRequestCmd = &cobra.Command{
	Use:   "request <workspace>",
	Short: "Submit a time-limited break-glass Access Request for Production/Staging secrets",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		req, err := services.RequestVaultAccessLease(ctx, db, actor.ID, args[0], wsLeaseProjFlag, wsLeaseVaultFlag, wsLeaseTierFlag, wsLeasePermFlag, wsLeaseReasonFlag, wsLeaseDurFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(req, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Created access request %s (tier=%s perm=%s duration=%dm)\n\n", req.ID, req.EnvironmentTier, req.Permission, req.DurationMinutes)
		return nil
	},
}

var workspaceLeaseApproveCmd = &cobra.Command{
	Use:   "approve <workspace>",
	Short: "Approve a pending break-glass Access Request and mint a temporary Access Lease",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		reqID, err := uuid.Parse(strings.TrimSpace(wsLeaseReqIDFlag))
		if err != nil || reqID == uuid.Nil {
			return fmt.Errorf("--request <request-uuid> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		lease, err := services.ApproveVaultAccessLease(ctx, db, actor.ID, args[0], reqID, wsLeaseNoteFlag, time.Now().UTC())
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(lease, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Approved Access Lease %s (expires %s)\n\n", lease.ID, lease.ExpiresAt.Format(time.RFC3339))
		return nil
	},
}

var workspaceLeaseRevokeCmd = &cobra.Command{
	Use:   "revoke <workspace>",
	Short: "Immediately revoke an active Access Lease",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		leaseID, err := uuid.Parse(strings.TrimSpace(wsLeaseIDFlag))
		if err != nil || leaseID == uuid.Nil {
			return fmt.Errorf("--lease <lease-uuid> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		if err := services.RevokeVaultAccessLease(ctx, db, actor.ID, args[0], leaseID); err != nil {
			return err
		}
		fmt.Printf("\n✅ Revoked Access Lease %s\n\n", leaseID)
		return nil
	},
}

var workspaceLeaseListCmd = &cobra.Command{
	Use:   "list <workspace>",
	Short: "List Break-Glass Access Requests and active/expired Leases",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if err != nil || db == nil {
			if wsJSONFlag {
				fmt.Println("{}")
				return nil
			}
			fmt.Println("\n  No leases or requests saved yet.")
			return nil
		}
		if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
			defer func() { _ = sqlDB.Close() }()
		}
		ctx := context.Background()
		user, uErr := repository.NewUserRepository(db).FindGuest(ctx)
		if uErr != nil || user == nil {
			if wsJSONFlag {
				fmt.Println("{}")
				return nil
			}
			return nil
		}
		snap, err := services.GetVaultGovernanceSnapshot(ctx, db, user.ID, args[0])
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(map[string]any{"requests": snap.AccessRequests, "leases": snap.AccessLeases}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\nRequests (%d) | Leases (%d)\n\n", len(snap.AccessRequests), len(snap.AccessLeases))
		return nil
	},
}

// --- 4. Immediate Member/Device Offboarding Command ---

var workspaceOffboardCmd = &cobra.Command{
	Use:   "offboard <workspace>",
	Short: "Revoke a member's access, leases & enrolled devices and flag workspace vaults for DEK rotation",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		targetUID, err := uuid.Parse(strings.TrimSpace(wsOffboardUserFlag))
		if err != nil || targetUID == uuid.Nil {
			return fmt.Errorf("--user <user-uuid> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		actor, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		res, err := services.OffboardWorkspaceSubject(ctx, db, actor.ID, args[0], targetUID, wsOffboardReasonFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Offboarded %s from %s (revoked %d device(s), %d lease(s); %d vault(s) flagged for DEK rotation)\n",
			res.TargetUserID, res.WorkspaceSlug, res.RevokedDevices, res.RevokedLeases, res.MarkedVaultCount)
		fmt.Printf("  Advisory: %s\n\n", res.OffboardingAdvisory)
		return nil
	},
}

func init() {
	workspaceDeviceEnrollCmd.Flags().StringVar(&wsDevIDFlag, "device", "", "Device ID (defaults to hash of key)")
	workspaceDeviceEnrollCmd.Flags().StringVar(&wsDevNameFlag, "name", "", "Device display name")
	workspaceDeviceEnrollCmd.Flags().StringVar(&wsDevRecipFlag, "key", "", "Age PQ recipient public key (omit to enroll this machine's PQ key)")
	workspaceDeviceEnrollCmd.Flags().StringVar(&wsDevUserFlag, "user", "", "Optional target user UUID")
	workspaceDeviceEnrollCmd.Flags().BoolVar(&wsDevTrustFlag, "trust", true, "Immediately mark trusted")
	workspaceDeviceEnrollCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceDeviceApproveCmd.Flags().StringVar(&wsDevIDFlag, "device", "", "Device ID to approve")
	workspaceDeviceRevokeCmd.Flags().StringVar(&wsDevIDFlag, "device", "", "Device ID to revoke")
	workspaceDeviceListCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceDeviceCmd.AddCommand(workspaceDeviceEnrollCmd, workspaceDeviceApproveCmd, workspaceDeviceRevokeCmd, workspaceDeviceListCmd)

	workspaceVaultLockCmd.Flags().StringVar(&wsVaultProjFlag, "project", "", "Optional project slug or ID")
	workspaceVaultLockCmd.Flags().StringVar(&wsVaultSrcFlag, "file", ".env", "Source plaintext .env filename")
	workspaceVaultLockCmd.Flags().StringVar(&wsVaultOutFlag, "out", "", "Output .env.gitm vault path")
	workspaceVaultLockCmd.Flags().StringVar(&wsVaultTierFlag, "tier", "", "Classification tier: development | staging | production")
	workspaceVaultLockCmd.Flags().BoolVar(&wsVaultUseEnrolled, "use-enrolled", true, "Include trusted workspace enrolled device PQ keys")
	workspaceVaultLockCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceVaultRotateCmd.Flags().StringVar(&wsVaultFileFlag, "vault-file", ".env.gitm", "Vault filename to rotate")
	workspaceVaultRotateCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceVaultStatusCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceVaultCmd.AddCommand(workspaceVaultLockCmd, workspaceVaultRotateCmd, workspaceVaultStatusCmd)

	workspaceLeaseRequestCmd.Flags().StringVar(&wsLeaseProjFlag, "project", "", "Optional target project slug or ID")
	workspaceLeaseRequestCmd.Flags().StringVar(&wsLeaseVaultFlag, "vault", "*", "Target Vault ID or *")
	workspaceLeaseRequestCmd.Flags().StringVar(&wsLeaseTierFlag, "tier", models.EnvTierProduction, "Environment tier")
	workspaceLeaseRequestCmd.Flags().StringVar(&wsLeasePermFlag, "permission", models.PermVaultSecretDecrypt, "Requested permission")
	workspaceLeaseRequestCmd.Flags().IntVar(&wsLeaseDurFlag, "duration", 60, "Lease duration in minutes")
	workspaceLeaseRequestCmd.Flags().StringVar(&wsLeaseReasonFlag, "reason", "", "Audit justification")
	workspaceLeaseRequestCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceLeaseApproveCmd.Flags().StringVar(&wsLeaseReqIDFlag, "request", "", "Access request UUID")
	workspaceLeaseApproveCmd.Flags().StringVar(&wsLeaseNoteFlag, "note", "", "Approval note")
	workspaceLeaseApproveCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceLeaseRevokeCmd.Flags().StringVar(&wsLeaseIDFlag, "lease", "", "Access lease UUID")
	workspaceLeaseListCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceLeaseCmd.AddCommand(workspaceLeaseRequestCmd, workspaceLeaseApproveCmd, workspaceLeaseRevokeCmd, workspaceLeaseListCmd)

	workspaceOffboardCmd.Flags().StringVar(&wsOffboardUserFlag, "user", "", "User UUID to offboard")
	workspaceOffboardCmd.Flags().StringVar(&wsOffboardReasonFlag, "reason", "", "Offboarding audit note")
	workspaceOffboardCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceCmd.AddCommand(workspaceDeviceCmd, workspaceVaultCmd, workspaceLeaseCmd, workspaceOffboardCmd)
}
