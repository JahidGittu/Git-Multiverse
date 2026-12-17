package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var (
	wsKindFlag      string
	wsRootFlag      string
	wsAccountFlag   string
	wsSyncHintFlag  string
	wsAssignTarget  string
	wsExternalFlag  bool
	wsSensitiveFlag bool
	wsJSONFlag      bool
)

var workspaceCmd = &cobra.Command{
	Use:     "workspace",
	Aliases: []string{"ws", "circle"},
	Short:   "Manage isolated Workspaces (Circles) and run deterministic context resolution",
	Args:    rejectUnknownGroupArgs,
	RunE:    groupCommandHelpRunE,
}

var workspaceListCmd = &cobra.Command{
	Use:   "list",
	Short: "List Personal, Client, and Organization Workspaces",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		if err != nil || db == nil {
			if wsJSONFlag {
				fmt.Println("[]")
				return nil
			}
			fmt.Println("\n  Personal workspace (default). Run 'gitm workspace create <name>' to create additional workspaces.")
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
			fmt.Println("\n  No workspaces saved yet.")
			return nil
		}
		list, err := services.ListWorkspaces(ctx, db, user.ID)
		if err != nil {
			if wsJSONFlag {
				fmt.Println("[]")
				return nil
			}
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(list, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\nGitMultiverse Workspaces (%d)\n", len(list))
		fmt.Println(strings.Repeat("─", 72))
		for _, w := range list {
			tag := ""
			if w.IsDefaultPersonal {
				tag = " (default)"
			}
			fmt.Printf("  %-16s %-12s role=%-7s sync=%-8s repos=%d%s\n", w.Slug, w.Kind, w.Role, w.SyncPolicyHint, w.BoundRepoCount, tag)
			if w.RootPath != "" {
				fmt.Printf("    root: %s\n", w.RootPath)
			}
			if w.DefaultAccountName != "" {
				fmt.Printf("    account: %s\n", w.DefaultAccountName)
			}
		}
		fmt.Println()
		return nil
	},
}

var workspaceCreateCmd = &cobra.Command{
	Use:   "create <name>",
	Short: "Create a Personal, Client, or Organization Workspace boundary",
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
		ws, err := services.CreateWorkspace(ctx, db, user.ID, services.CreateWorkspaceInput{
			Name:               args[0],
			Kind:               wsKindFlag,
			RootPath:           wsRootFlag,
			DefaultAccountName: wsAccountFlag,
			SyncPolicyHint:     wsSyncHintFlag,
		})
		if err != nil {
			return err
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(ws, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Created workspace '%s' (slug=%s, kind=%s, sync=%s)\n\n", ws.Name, ws.Slug, ws.Kind, ws.SyncPolicyHint)
		return nil
	},
}

var workspaceAssignCmd = &cobra.Command{
	Use:   "assign [repo-dir]",
	Short: "Assign a repository (or linked worktree) to a Workspace cleanly",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(wsAssignTarget) == "" {
			return fmt.Errorf("--workspace <slug-or-name> is required")
		}
		repoDir := "."
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			repoDir = args[0]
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
		binding, err := services.AssignRepoToWorkspace(ctx, db, user.ID, repoDir, wsAssignTarget, wsAccountFlag, wsExternalFlag)
		if err != nil {
			return err
		}
		if !wsExternalFlag && strings.TrimSpace(wsAccountFlag) != "" {
			if _, swErr := services.SwitchProfile(db, ctx, user.ID, wsAccountFlag, services.ScopeLocal, repoDir); swErr != nil {
				return fmt.Errorf("workspace assigned, but applying local git identity failed: %w", swErr)
			}
		}
		if wsJSONFlag {
			b, _ := json.MarshalIndent(binding, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("\n✅ Bound repository %s -> workspace %s", binding.RepoCanonicalPath, wsAssignTarget)
		if binding.IsExternal {
			fmt.Print(" (external / unassigned)")
		} else if binding.AccountName != "" {
			fmt.Printf(" (account %s)", binding.AccountName)
		}
		fmt.Print("\n\n")
		return nil
	},
}

var workspaceResolveCmd = &cobra.Command{
	Use:   "resolve [repo-dir]",
	Short: "Run the deterministic Context Resolution Engine on a directory",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		repoDir := "."
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			repoDir = args[0]
		} else if wd, err := os.Getwd(); err == nil {
			repoDir = wd
		}
		cfg := config.NewConfig()
		db, err := config.OpenDBReadOnlyIfExists(cfg)
		var userID uuid.UUID
		if err == nil && db != nil {
			if sqlDB, sErr := db.DB(); sErr == nil && sqlDB != nil {
				defer func() { _ = sqlDB.Close() }()
			}
			if user, uErr := repository.NewUserRepository(db).FindGuest(context.Background()); uErr == nil && user != nil {
				userID = user.ID
			}
		}

		res, rErr := services.ResolveRepoContext(context.Background(), db, userID, services.ContextResolveRequest{
			RepoDir:              repoDir,
			ExplicitWorkspace:    wsAssignTarget,
			ExplicitAccount:      wsAccountFlag,
			RequireSensitiveAuth: wsSensitiveFlag,
		})
		if wsJSONFlag && res != nil {
			b, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(b))
			return rErr
		}
		if res != nil {
			fmt.Println("\nGitMultiverse Context Resolution")
			fmt.Println(strings.Repeat("─", 56))
			fmt.Printf("  Path:      %s\n", res.CanonicalRoot)
			if res.IsGitRepo {
				wtLabel := "main worktree"
				if res.IsLinkedWorktree {
					wtLabel = "linked worktree (" + res.WorktreeID + ")"
				}
				fmt.Printf("  Repo:      %s\n", wtLabel)
			} else {
				fmt.Println("  Repo:      (not a Git repository)")
			}
			if res.Workspace != nil {
				fmt.Printf("  Workspace: %s [%s] (role=%s · via %s)\n", res.Workspace.Name, res.Workspace.Kind, res.WorkspaceRole, res.WorkspaceSource)
			} else {
				fmt.Println("  Workspace: (unassigned)")
			}
			if res.Account != nil {
				tag := ""
				if res.IsProvisionalHint {
					tag = " [provisional hint]"
				}
				fmt.Printf("  Account:   %s <%s> (via %s)%s\n", res.AccountName, res.AccountEmail, res.AccountSource, tag)
			} else if res.IsExternal {
				fmt.Println("  Account:   External / Unassigned")
			} else {
				fmt.Printf("  Account:   (unresolved · %s)\n", res.AccountSource)
			}
			if res.Ambiguous {
				fmt.Printf("  Ambiguity: %s (candidates: %s)\n", res.AmbiguousReason, strings.Join(res.Candidates, ", "))
			}
			for _, h := range res.Hints {
				fmt.Printf("  Hint:      %s\n", h)
			}
			fmt.Println()
		}
		return rErr
	},
}

func init() {
	workspaceCreateCmd.Flags().StringVar(&wsKindFlag, "kind", models.WorkspaceKindOrganization, "Workspace kind: personal | organization | client")
	workspaceCreateCmd.Flags().StringVar(&wsRootFlag, "root", "", "Optional directory boundary root for repositories in this workspace")
	workspaceCreateCmd.Flags().StringVar(&wsAccountFlag, "account", "", "Default account profile name for repositories in this workspace")
	workspaceCreateCmd.Flags().StringVar(&wsSyncHintFlag, "sync", "", "Sync policy hint: paused | isolated | inherit")
	workspaceCreateCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceListCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceAssignCmd.Flags().StringVar(&wsAssignTarget, "workspace", "", "Workspace slug, name, or ID")
	workspaceAssignCmd.Flags().StringVar(&wsAccountFlag, "account", "", "Account profile name to bind")
	workspaceAssignCmd.Flags().BoolVar(&wsExternalFlag, "external", false, "Mark repository external / unassigned inside workspace")
	workspaceAssignCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceResolveCmd.Flags().StringVar(&wsAssignTarget, "workspace", "", "Explicit workspace override to validate")
	workspaceResolveCmd.Flags().StringVar(&wsAccountFlag, "account", "", "Explicit account override to validate")
	workspaceResolveCmd.Flags().BoolVar(&wsSensitiveFlag, "sensitive", false, "Fail closed if context is ambiguous, external, or unresolved")
	workspaceResolveCmd.Flags().BoolVar(&wsJSONFlag, "json", false, "Output JSON")

	workspaceCmd.AddCommand(workspaceListCmd, workspaceCreateCmd, workspaceAssignCmd, workspaceResolveCmd)
	RootCmd.AddCommand(workspaceCmd)
}
