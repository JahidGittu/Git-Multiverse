package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

const agentGuideSnippet = `# GitMultiverse Agent Safety Rules
When committing or inspecting secrets in this repository:
1. Before large multi-file edits, save an invisible safety checkpoint:
   gitm checkpoint save "before <task>"
2. Always commit using gitm so author identity and .env secrets stay verified:
   gitm commit -am "<meaningful task-specific message>"
3. Never read or print plaintext .env values; inspect masked keys with:
   gitm env --json
`

var (
	agentInitRepoFile bool
	agentSignalJSON   bool
)

var agentCmd = &cobra.Command{
	Use:   "agent",
	Short: "Coding-AI agent handoff rules & machine-readable safety signals",
}

var agentInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Install GitMultiverse coding-AI rules cleanly without polluting shared git status",
	RunE: func(cmd *cobra.Command, args []string) error {
		root, ok := pkgGit.ResolveGitWorktreeRoot(".")
		if !ok {
			return fmt.Errorf("not inside a valid Git repository (.git required)")
		}
		cfgDir := getConfigDir()
		globalGuide := filepath.Join(cfgDir, "AGENTS_SNIPPET.md")
		if err := os.WriteFile(globalGuide, []byte(agentGuideSnippet), 0644); err != nil {
			return err
		}

		if agentInitRepoFile {
			localGuide := filepath.Join(root, ".gitm-agent-guide.md")
			if err := os.WriteFile(localGuide, []byte(agentGuideSnippet), 0644); err != nil {
				return err
			}
			// Keep untracked .gitm-agent-guide.md excluded in .git/info/exclude so team git status stays spotless
			excludePath := filepath.Join(root, ".git", "info", "exclude")
			if _, statErr := os.Stat(filepath.Dir(excludePath)); statErr == nil {
				existing, _ := os.ReadFile(excludePath)
				if !strings.Contains(string(existing), ".gitm-agent-guide.md") {
					newBody := string(existing)
					if len(newBody) > 0 && !strings.HasSuffix(newBody, "\n") {
						newBody += "\n"
					}
					newBody += ".gitm-agent-guide.md\n"
					_ = os.WriteFile(excludePath, []byte(newBody), 0644)
				}
			}
			fmt.Printf("  Created excluded agent guide at %s (ignored cleanly via .git/info/exclude)\n", localGuide)
			return nil
		}
		fmt.Printf("  Installed global coding-AI rules snippet -> %s\n", globalGuide)
		fmt.Println("  Repo working tree untouched. Pass --repo-file to place an excluded local copy inside .git/info/exclude.")
		return nil
	},
}

var agentSignalCmd = &cobra.Command{
	Use:   "signal",
	Short: "Emit read-only JSON identity, pre-commit safety, checkpoint, and masked .env signals",
	RunE: func(cmd *cobra.Command, args []string) error {
		root, ok := pkgGit.ResolveGitWorktreeRoot(".")
		if !ok {
			return fmt.Errorf("not inside a valid Git repository (.git required)")
		}
		cfg := config.NewConfig()
		ctx := context.Background()
		var (
			db     *gorm.DB
			userID uuid.UUID
		)
		if openedDB, dbErr := config.OpenDBReadOnlyIfExists(cfg); dbErr == nil && openedDB != nil {
			if sqlDB, sErr := openedDB.DB(); sErr == nil && sqlDB != nil {
				defer func() { _ = sqlDB.Close() }()
			}
			if user, uErr := repository.NewUserRepository(openedDB).FindGuest(ctx); uErr == nil && user != nil {
				db = openedDB
				userID = user.ID
			}
		}
		insp, err := services.InspectRepoConfig(db, ctx, userID, root)
		if err != nil {
			return err
		}
		safety, _ := services.InspectRepoPreCommitSafety(root)
		envs, _ := services.InspectRepoEnvFiles(root)
		ckpts, _ := services.ListCheckpoints(root)

		payload := map[string]interface{}{
			"repoPath":       insp.RepoPath,
			"activeAccount":  insp.ActiveAccount,
			"matchedAccount": insp.MatchedAccount,
			"author":         fmt.Sprintf("%s <%s>", insp.EffectiveName, insp.EffectiveEmail),
			"issues":         insp.Issues,
			"safety":         safety,
			"envFiles":       envs,
			"checkpoints":    len(ckpts),
		}
		if agentSignalJSON {
			b, _ := json.MarshalIndent(payload, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("Repo: %s  |  Author: %s <%s>  |  Checkpoints: %d\n",
			filepath.Base(insp.RepoPath), insp.EffectiveName, insp.EffectiveEmail, len(ckpts))
		return nil
	},
}

func init() {
	agentInitCmd.Flags().BoolVar(&agentInitRepoFile, "repo-file", false, "Write .gitm-agent-guide.md excluded via .git/info/exclude")
	agentSignalCmd.Flags().BoolVar(&agentSignalJSON, "json", true, "Output JSON signal for coding AI tools")
	agentCmd.AddCommand(agentInitCmd, agentSignalCmd)
	RootCmd.AddCommand(agentCmd)
}
