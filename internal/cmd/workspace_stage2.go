package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var (
	wsTeamDescFlag      string
	wsTeamUserFlag      string
	wsTeamRoleFlag      string
	wsProjTierFlag      string
	wsProjDescFlag      string
	wsGrantSubjTypeFlag string
	wsGrantSubjFlag     string
	wsGrantPermsFlag    string
	wsRoleSubjTypeFlag  string
	wsRoleSubjFlag      string
	wsRoleNameFlag      string
	wsRoleEffectFlag    string
	wsRoleScopeTypeFlag string
	wsRoleScopeIDFlag   string
	wsAuthzWSFlag       string
	wsAuthzActionFlag   string
	wsAuthzResTypeFlag  string
	wsAuthzResIDFlag    string
	wsAuthzFreshFlag    bool
	wsAuthzLeaseFlag    bool
	wsAuthzEnvFlag      string
	wsAuthzStrictFlag   bool
	wsSignerLabelFlag   string
	wsSignerRoleFlag    string
	wsSignerKeyFlag     string
	wsRecoveryPassFlag  string
	wsManifestThresh    int
	wsManifestTTL       int
	wsManifestExportDir string
)

var workspaceTeamCmd = &cobra.Command{
	Use:   "team",
	Short: "Manage Teams scoped inside an Organization or Client Workspace",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceTeamCreateCmd = &cobra.Command{
	Use:   "create <workspace> <name>",
	Short: "Create a Team inside a Workspace",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		team, err := services.CreateWorkspaceTeam(ctx, db, user.ID, args[0], args[1], wsTeamDescFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(team, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Created team '%s' (slug=%s) in workspace %s\n\n", team.Name, team.Slug, args[0])
		return nil
	},
}

var workspaceTeamAddMemberCmd = &cobra.Command{
	Use:   "add-member <workspace> <team>",
	Short: "Add a user to a Workspace Team",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		uid, err := uuid.Parse(strings.TrimSpace(wsTeamUserFlag))
		if err != nil || uid == uuid.Nil {
			return fmt.Errorf("--user <uuid> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		m, err := services.AddWorkspaceTeamMember(ctx, db, user.ID, args[0], args[1], uid, wsTeamRoleFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(m, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Added user %s to team %s (role=%s)\n\n", uid, args[1], m.Role)
		return nil
	},
}

var workspaceProjectCmd = &cobra.Command{
	Use:   "project",
	Short: "Manage Projects and explicit Project Grants inside a Workspace",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceProjectCreateCmd = &cobra.Command{
	Use:   "create <workspace> <name>",
	Short: "Create a Project inside a Workspace",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		proj, err := services.CreateWorkspaceProject(ctx, db, user.ID, args[0], args[1], wsProjTierFlag, wsProjDescFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(proj, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Created project '%s' (slug=%s, tier=%s)\n\n", proj.Name, proj.Slug, proj.EnvironmentTier)
		return nil
	},
}

var workspaceProjectGrantCmd = &cobra.Command{
	Use:   "grant <workspace> <project>",
	Short: "Grant scoped project access to a user, team, or external workspace",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsGrantSubjFlag) == "" {
			return fmt.Errorf("--subject <user-id|email|team|workspace> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		grant, err := services.GrantProjectAccess(ctx, db, user.ID, args[0], args[1], wsGrantSubjTypeFlag, wsGrantSubjFlag, wsGrantPermsFlag, nil)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(grant, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Granted %s %s permissions [%s] on project %s\n\n", grant.SubjectType, grant.SubjectLabel, grant.Permissions, args[1])
		return nil
	},
}

var workspaceRoleCmd = &cobra.Command{
	Use:   "role",
	Short: "Manage scoped allow/deny RoleBindings inside a Workspace",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceRoleBindCmd = &cobra.Command{
	Use:   "bind <workspace>",
	Short: "Bind a scoped allow or explicit deny role rule inside a Workspace",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsRoleNameFlag) == "" {
			return fmt.Errorf("--role <role-or-permission> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		rb, err := services.BindRole(ctx, db, user.ID, args[0], wsRoleSubjTypeFlag, wsRoleSubjFlag, wsRoleNameFlag, wsRoleEffectFlag, wsRoleScopeTypeFlag, wsRoleScopeIDFlag, nil)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(rb, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Bound [%s] role '%s' on %s (%s)\n\n", strings.ToUpper(rb.Effect), rb.Role, rb.ScopeType, rb.SubjectLabel)
		return nil
	},
}

var workspaceAuthzCmd = &cobra.Command{
	Use:   "authz",
	Short: "Evaluate scoped RBAC/ReBAC authorization decisions",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceAuthzCheckCmd = &cobra.Command{
	Use:   "check",
	Short: "Evaluate whether the current user is allowed to perform an action in a Workspace",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsAuthzWSFlag) == "" || strings.TrimSpace(wsAuthzActionFlag) == "" {
			return fmt.Errorf("--workspace and --action are required")
		}
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		var userID uuid.UUID
		var wsID uuid.UUID
		ctx := context.Background()
		if err == nil && db != nil {
			if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
				defer func() { _ = sqlDB.Close() }()
			}
			if user, uErr := repository.NewUserRepository(db).FindGuest(ctx); uErr == nil && user != nil {
				userID = user.ID
			}
			if wid, pErr := uuid.Parse(strings.TrimSpace(wsAuthzWSFlag)); pErr == nil {
				wsID = wid
			} else if userID != uuid.Nil {
				if wsList, lErr := services.ListWorkspaces(ctx, db, userID); lErr == nil {
					for _, w := range wsList {
						if strings.EqualFold(w.Slug, wsAuthzWSFlag) || strings.EqualFold(w.Name, wsAuthzWSFlag) {
							wsID, _ = uuid.Parse(w.ID)
							break
						}
					}
				}
			}
		}

		dec, evalErr := services.EvaluateAuthorization(ctx, db, services.AuthzRequest{
			SubjectUserID:        userID,
			Action:               wsAuthzActionFlag,
			WorkspaceID:          wsID,
			ResourceType:         wsAuthzResTypeFlag,
			ResourceID:           wsAuthzResIDFlag,
			RequireFreshManifest: wsAuthzFreshFlag,
			RequireAccessLease:   wsAuthzLeaseFlag,
			Environment:          wsAuthzEnvFlag,
		})
		if evalErr != nil {
			return evalErr
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(dec, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Printf("\nDecision: %s (%s)\n  Action: %s\n  Detail: %s\n\n", dec.Decision, dec.ReasonCode, dec.Action, dec.Explanation)
		}
		if wsAuthzStrictFlag && !dec.Allowed {
			return fmt.Errorf("%s: %s", dec.ReasonCode, dec.Explanation)
		}
		return nil
	},
}

var workspaceManifestCmd = &cobra.Command{
	Use:   "manifest",
	Short: "Manage Ed25519 signers and Signed Workspace Manifests (ADR-007)",
	Args:  rejectUnknownGroupArgs,
	RunE:  groupCommandHelpRunE,
}

var workspaceManifestInitSignerCmd = &cobra.Command{
	Use:   "init-signer <workspace>",
	Short: "Generate a sealed Ed25519 signer key (root | governance | recovery) for a Workspace",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		sk, err := services.CreateWorkspaceSignerKey(ctx, db, user.ID, args[0], wsSignerLabelFlag, wsSignerRoleFlag)
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(sk, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Created signer key %s (role=%s, label=%s)\n\n", sk.KeyID, sk.Role, sk.Label)
		return nil
	},
}

var workspaceManifestRevokeSignerCmd = &cobra.Command{
	Use:   "revoke-signer <workspace>",
	Short: "Revoke a compromised or retired Workspace manifest signer key",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsSignerKeyFlag) == "" {
			return fmt.Errorf("--key <key-id> is required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		if err := services.RevokeWorkspaceSignerKey(ctx, db, user.ID, args[0], wsSignerKeyFlag); err != nil {
			return err
		}
		fmt.Printf("\n✅ Revoked signer key %s in workspace %s\n\n", wsSignerKeyFlag, args[0])
		return nil
	},
}

var workspaceManifestSealRecoveryCmd = &cobra.Command{
	Use:   "seal-recovery <workspace>",
	Short: "Export a passphrase-encrypted offline backup of a recovery signer key",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsSignerKeyFlag) == "" || strings.TrimSpace(wsRecoveryPassFlag) == "" {
			return fmt.Errorf("--key <key-id> and --passphrase are required")
		}
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		snap, err := services.GetWorkspaceGovernance(ctx, db, user.ID, args[0])
		if err != nil {
			return err
		}
		wsID, err := uuid.Parse(snap.Workspace.ID)
		if err != nil {
			return err
		}
		sealed, err := services.SealRecoverySignerWithPassphrase(wsID, wsSignerKeyFlag, wsRecoveryPassFlag)
		if err != nil {
			return err
		}
		fmt.Println(sealed)
		return nil
	},
}

var workspaceManifestSignCmd = &cobra.Command{
	Use:   "sign <workspace>",
	Short: "Issue a threshold-signed Workspace Manifest snapshot (zero secret plaintext)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}
		env, err := services.IssueSignedWorkspaceManifest(ctx, db, user.ID, args[0], services.IssueManifestOptions{
			Threshold:       wsManifestThresh,
			TTLHours:        wsManifestTTL,
			ExportToRepoDir: wsManifestExportDir,
		})
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(env, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Signed manifest seq=%d (%d sig(s), threshold=%d) digest=%s...\n\n",
			env.Payload.Sequence, len(env.Signatures), env.Payload.Threshold, env.CanonicalDigest[:16])
		return nil
	},
}

var workspaceManifestVerifyCmd = &cobra.Command{
	Use:   "verify <repo-or-manifest-path>",
	Short: "Verify a signed Workspace Manifest against pinned history, rollback, expiry & quorum",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if err == nil && db != nil {
			if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
				defer func() { _ = sqlDB.Close() }()
			}
		}
		env, vErr := services.VerifyRepoManifestFile(context.Background(), db, args[0])
		if wsJSONFlag && env != nil {
			b, _ := json.MarshalIndent(env, "", "  ")
			fmt.Println(string(b))
			return vErr
		}
		if vErr != nil {
			return vErr
		}
		fmt.Printf("\n✅ Manifest verified: workspace=%s seq=%d signatures=%d threshold=%d expires=%s\n\n",
			env.Payload.WorkspaceSlug, env.Payload.Sequence, len(env.Signatures), env.Payload.Threshold, env.Payload.ExpiresAt.Format("2006-01-02 15:04Z"))
		return nil
	},
}

func init() {
	workspaceTeamCreateCmd.Flags().StringVar(&wsTeamDescFlag, "desc", "", "Team description")
	workspaceTeamCreateCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceTeamAddMemberCmd.Flags().StringVar(&wsTeamUserFlag, "user", "", "User UUID to add")
	workspaceTeamAddMemberCmd.Flags().StringVar(&wsTeamRoleFlag, "role", models.WorkspaceRoleMember, "Role inside team")
	workspaceTeamAddMemberCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceTeamCmd.AddCommand(workspaceTeamCreateCmd, workspaceTeamAddMemberCmd)

	workspaceProjectCreateCmd.Flags().StringVar(&wsProjTierFlag, "tier", models.EnvTierDevelopment, "Environment tier: development | staging | production")
	workspaceProjectCreateCmd.Flags().StringVar(&wsProjDescFlag, "desc", "", "Project description")
	workspaceProjectCreateCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceProjectGrantCmd.Flags().StringVar(&wsGrantSubjTypeFlag, "subject-type", models.SubjectTypeUser, "Subject type: user | team | workspace")
	workspaceProjectGrantCmd.Flags().StringVar(&wsGrantSubjFlag, "subject", "", "Target user email/ID, team slug/ID, or workspace slug/ID")
	workspaceProjectGrantCmd.Flags().StringVar(&wsGrantPermsFlag, "perms", "project.read,repository.read", "Comma-separated permission list")
	workspaceProjectGrantCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceProjectCmd.AddCommand(workspaceProjectCreateCmd, workspaceProjectGrantCmd)

	workspaceRoleBindCmd.Flags().StringVar(&wsRoleSubjTypeFlag, "subject-type", models.SubjectTypeUser, "Subject type: user | team")
	workspaceRoleBindCmd.Flags().StringVar(&wsRoleSubjFlag, "subject", "self", "Subject (self, email, UUID, or team slug/ID)")
	workspaceRoleBindCmd.Flags().StringVar(&wsRoleNameFlag, "role", "", "Canonical role or explicit permission")
	workspaceRoleBindCmd.Flags().StringVar(&wsRoleEffectFlag, "effect", models.AuthzEffectAllow, "Effect: allow | deny")
	workspaceRoleBindCmd.Flags().StringVar(&wsRoleScopeTypeFlag, "scope", models.ScopeTypeWorkspace, "Scope type: workspace | team | project | repository | vault")
	workspaceRoleBindCmd.Flags().StringVar(&wsRoleScopeIDFlag, "scope-id", "", "Optional target scope ID or path")
	workspaceRoleBindCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceRoleCmd.AddCommand(workspaceRoleBindCmd)

	workspaceAuthzCheckCmd.Flags().StringVar(&wsAuthzWSFlag, "workspace", "", "Workspace slug, name, or UUID")
	workspaceAuthzCheckCmd.Flags().StringVar(&wsAuthzActionFlag, "action", "", "Permission action (e.g. vault.secret.decrypt)")
	workspaceAuthzCheckCmd.Flags().StringVar(&wsAuthzResTypeFlag, "resource-type", models.ScopeTypeWorkspace, "Resource type")
	workspaceAuthzCheckCmd.Flags().StringVar(&wsAuthzResIDFlag, "resource-id", "", "Resource identifier")
	workspaceAuthzCheckCmd.Flags().BoolVar(&wsAuthzFreshFlag, "fresh-manifest", false, "Require a verified non-expired workspace manifest")
	workspaceAuthzCheckCmd.Flags().BoolVar(&wsAuthzLeaseFlag, "require-lease", false, "Require an approved unexpired break-glass Access Lease")
	workspaceAuthzCheckCmd.Flags().StringVar(&wsAuthzEnvFlag, "env", "", "Environment tier filter (development | staging | production)")
	workspaceAuthzCheckCmd.Flags().BoolVar(&wsAuthzStrictFlag, "strict", false, "Exit non-zero when decision is DENY")
	workspaceAuthzCheckCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceAuthzCmd.AddCommand(workspaceAuthzCheckCmd)

	workspaceManifestInitSignerCmd.Flags().StringVar(&wsSignerLabelFlag, "label", "", "Signer label")
	workspaceManifestInitSignerCmd.Flags().StringVar(&wsSignerRoleFlag, "role", models.SignerRoleGovernance, "Signer role: root | governance | recovery")
	workspaceManifestInitSignerCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceManifestRevokeSignerCmd.Flags().StringVar(&wsSignerKeyFlag, "key", "", "Signer key ID to revoke")
	workspaceManifestSealRecoveryCmd.Flags().StringVar(&wsSignerKeyFlag, "key", "", "Recovery key ID")
	workspaceManifestSealRecoveryCmd.Flags().StringVar(&wsRecoveryPassFlag, "passphrase", "", "Passphrase protecting the exported recovery backup")

	workspaceManifestSignCmd.Flags().IntVar(&wsManifestThresh, "threshold", 1, "Minimum valid signatures required")
	workspaceManifestSignCmd.Flags().IntVar(&wsManifestTTL, "ttl-hours", 168, "Manifest validity window in hours")
	workspaceManifestSignCmd.Flags().StringVar(&wsManifestExportDir, "export-repo", "", "Optional repository folder to write .gitmultiverse/workspace-manifest.json")
	workspaceManifestSignCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceManifestVerifyCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")
	workspaceManifestCmd.AddCommand(
		workspaceManifestInitSignerCmd,
		workspaceManifestRevokeSignerCmd,
		workspaceManifestSealRecoveryCmd,
		workspaceManifestSignCmd,
		workspaceManifestVerifyCmd,
	)

	workspaceCmd.AddCommand(
		workspaceTeamCmd,
		workspaceProjectCmd,
		workspaceRoleCmd,
		workspaceAuthzCmd,
		workspaceManifestCmd,
	)
}
