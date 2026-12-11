package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var rescueCmd = &cobra.Command{
	Use:   "rescue",
	Short: "Diagnose and fix Git 403 Push Denied, credential collisions, and identity overrides",
	Long: `Inspects the current (or target) repository's Git configuration precedence waterfall
(local > includeIf > global > system), transport authentication routing (credential.helper,
credential.namespace, insteadOf rewrites, SSH Host aliases, cached OS logins), and
directory layout — and fixes 403 / identity conflicts in one step.

Examples:
  gitm rescue
  gitm rescue --error "Permission to PTTABD/repo.git denied to codegittu."
  gitm rescue --fix bind-account-https --account JahidGittu`,
	RunE: func(cmd *cobra.Command, args []string) error {
		repoPath, _ := cmd.Flags().GetString("path")
		errText, _ := cmd.Flags().GetString("error")
		fixID, _ := cmd.Flags().GetString("fix")
		accountFlag, _ := cmd.Flags().GetString("account")
		jsonOut, _ := cmd.Flags().GetBool("json")
		yes, _ := cmd.Flags().GetBool("yes")

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return fmt.Errorf("database init failed: %w", err)
		}
		ctx := context.Background()
		userRepo := repository.NewUserRepository(db)
		user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return err
		}

		if fixID != "" {
			params := map[string]string{"clearCached": "true"}
			if accountFlag != "" {
				params["account"] = accountFlag
			}
			res, err := services.ApplyRescueFix(db, ctx, user.ID, repoPath, fixID, params)
			if err != nil {
				return err
			}
			if jsonOut {
				b, _ := json.MarshalIndent(res, "", "  ")
				fmt.Println(string(b))
				return nil
			}
			fmt.Printf("\n✅ %s\n", res.Summary)
			for _, act := range res.ActionsTaken {
				fmt.Printf("   • %s\n", act)
			}
			return nil
		}

		insp, err := services.AnalyzeAndDiagnoseError(db, ctx, user.ID, repoPath, errText)
		if err != nil {
			return err
		}

		if jsonOut {
			b, _ := json.MarshalIndent(insp, "", "  ")
			fmt.Println(string(b))
			return nil
		}

		fmt.Println("\n🛡️  GitMultiverse 403 & Identity Rescue")
		fmt.Println(strings.Repeat("─", 72))
		fmt.Printf("  Path:              %s\n", insp.RepoPath)
		fmt.Printf("  Git Repository:    %v\n", insp.IsGitRepo)
		if insp.EffectiveEmail != "" || insp.EffectiveName != "" {
			fmt.Printf("  Commit Identity:   %s <%s>\n", insp.EffectiveName, insp.EffectiveEmail)
		} else {
			fmt.Println("  Commit Identity:   (unset)")
		}
		if insp.ActiveAccount != "" {
			fmt.Printf("  Active Profile:    %s\n", insp.ActiveAccount)
		}
		if insp.EffectiveNamespace != "" {
			fmt.Printf("  Cred Namespace:    %s\n", insp.EffectiveNamespace)
		}
		if len(insp.CredentialHelpers) > 0 {
			fmt.Printf("  Credential Helper: %s (useHttpPath=%v)\n", strings.Join(insp.CredentialHelpers, ", "), insp.UseHttpPath)
		} else {
			fmt.Println("  Credential Helper: (none)")
		}
		if len(insp.OSCachedCredentials) > 0 {
			fmt.Printf("  OS Cached Targets: %s\n", strings.Join(insp.OSCachedCredentials, ", "))
		}

		if len(insp.Remotes) > 0 {
			fmt.Println("\n  Remotes & Transport Auth:")
			for _, r := range insp.Remotes {
				fmt.Printf("    • %-8s %s  [%s | auth=%s", r.Name, r.URL, r.Protocol, r.AuthMechanism)
				if r.ExpectedAccount != "" {
					fmt.Printf(" | expected=%s", r.ExpectedAccount)
				}
				fmt.Println("]")
				if r.ConflictingRule != "" {
					fmt.Printf("      ⚠ %s\n", r.ConflictingRule)
				}
			}
		}

		if len(insp.Issues) == 0 {
			fmt.Println("\n✅ No transport auth or config precedence issues detected!")
			return nil
		}

		fmt.Printf("\n  Detected Issues (%d):\n", len(insp.Issues))
		for i, iss := range insp.Issues {
			fmt.Printf("\n  [%d] [%s] %s\n", i+1, strings.ToUpper(iss.Severity), iss.Title)
			fmt.Printf("      Cause: %s\n", iss.RootCause)
			fmt.Printf("      Fix:   %s (%s)\n", iss.FixLabel, iss.FixCommand)
		}

		if yes {
			top := insp.Issues[0]
			res, err := services.ApplyRescueFix(db, ctx, user.ID, insp.RepoPath, top.FixID, top.Params)
			if err != nil {
				return err
			}
			fmt.Printf("\n✅ Applied [%s]: %s\n", top.FixID, res.Summary)
			for _, a := range res.ActionsTaken {
				fmt.Printf("   • %s\n", a)
			}
			return nil
		}

		fmt.Println("\n  Run with --yes to auto-apply the top fix, or --fix <fix-id> (e.g. gitm rescue --fix enable-gitm-credential)")
		return nil
	},
}

var whoamiCmd = &cobra.Command{
	Use:   "whoami",
	Short: "Show effective Git commit identity and push authentication target",
	RunE: func(cmd *cobra.Command, args []string) error {
		repoPath, _ := cmd.Flags().GetString("path")
		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err != nil {
			return err
		}
		ctx := context.Background()
		user, _ := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		insp, err := services.InspectRepoConfig(db, ctx, user.ID, repoPath)
		if err != nil {
			return err
		}

		fmt.Println("\nGitMultiverse Effective Identity (whoami)")
		fmt.Println(strings.Repeat("─", 56))
		if insp.EffectiveEmail != "" {
			fmt.Printf("  Commit Author: %s <%s>\n", insp.EffectiveName, insp.EffectiveEmail)
		} else {
			fmt.Println("  Commit Author: (not configured)")
		}
		if insp.ActiveAccount != "" {
			fmt.Printf("  Profile:       %s\n", insp.ActiveAccount)
		}
		if insp.EffectiveNamespace != "" {
			fmt.Printf("  Namespace:     %s\n", insp.EffectiveNamespace)
		}
		if len(insp.Remotes) > 0 {
			r := insp.Remotes[0]
			fmt.Printf("  Origin Auth:   %s -> %s (%s)\n", r.AuthMechanism, r.Host, r.Owner+"/"+r.Repo)
		}
		if len(insp.Issues) > 0 {
			fmt.Printf("\n  ⚠ %d issue(s) found — run 'gitm rescue' for details\n", len(insp.Issues))
		}
		return nil
	},
}

var repoCmd = &cobra.Command{
	Use:   "repo",
	Short: "Repository recovery helpers (fix-identity, move-up)",
}

var repoFixIdentityCmd = &cobra.Command{
	Use:   "fix-identity",
	Short: "Unset local user.name/user.email overrides so global/includeIf profile takes effect",
	RunE: func(cmd *cobra.Command, args []string) error {
		repoPath, _ := cmd.Flags().GetString("path")
		if repoPath == "" {
			repoPath = "."
		}
		_ = services.UnsetRepoConfig(repoPath, "local", "user.name")
		_ = services.UnsetRepoConfig(repoPath, "local", "user.email")
		name, email, acct := services.GetCurrentIdentityInDir(repoPath)
		fmt.Printf("✅ Unset local overrides in %s\n", repoPath)
		fmt.Printf("   Effective identity is now: %s <%s> (%s)\n", name, email, acct)
		return nil
	},
}

var repoMoveUpCmd = &cobra.Command{
	Use:   "move-up",
	Short: "Move .git directory up to parent project folder (fixes wrong-folder git init)",
	RunE: func(cmd *cobra.Command, args []string) error {
		repoPath, _ := cmd.Flags().GetString("path")
		yes, _ := cmd.Flags().GetBool("yes")
		if repoPath == "" {
			wd, _ := os.Getwd()
			repoPath = wd
		}
		absPath, _ := filepath.Abs(repoPath)
		parent := filepath.Dir(absPath)

		if !yes {
			ok, err := Confirm(fmt.Sprintf("Move '%s/.git' up to '%s/.git'?", absPath, parent), false)
			if err != nil || !ok {
				fmt.Println("Cancelled.")
				return nil
			}
		}
		newRoot, err := services.MoveRepoRootUp(absPath)
		if err != nil {
			return err
		}
		fmt.Printf("✅ Moved repository root to: %s\n", newRoot)
		fmt.Println("   Tip: Run 'git status' inside the parent folder and stage all project files cleanly.")
		return nil
	},
}

func init() {
	rescueCmd.Flags().String("path", "", "Target repository directory (defaults to cwd)")
	rescueCmd.Flags().String("error", "", "Paste raw Git push/fetch error output (e.g. HTTP 403)")
	rescueCmd.Flags().String("fix", "", "Apply specific rescue fix ID")
	rescueCmd.Flags().String("account", "", "Account name for account-binding fixes")
	rescueCmd.Flags().Bool("json", false, "Output inspection as JSON")
	rescueCmd.Flags().BoolP("yes", "y", false, "Auto-apply top recommended fix")

	whoamiCmd.Flags().String("path", "", "Target repository directory")

	repoFixIdentityCmd.Flags().String("path", "", "Target repository directory")
	repoMoveUpCmd.Flags().String("path", "", "Subfolder containing misplaced .git")
	repoMoveUpCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")

	repoCmd.AddCommand(repoFixIdentityCmd, repoMoveUpCmd)
	RootCmd.AddCommand(rescueCmd, whoamiCmd, repoCmd)
}
