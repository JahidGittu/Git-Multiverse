package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

var (
	fixFlag      bool
	exitCodeMode string
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Diagnose and fix Git configuration issues",
	Long:  "Run comprehensive diagnostics on your Git setup: installation, SSH keys, PATH, credentials, proxy/CA, legacy checkpoints, and GitMultiverse configuration.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.NewConfig()
		var db *gorm.DB
		var err error
		if fixFlag {
			db, err = config.InitializeDB(cfg)
			if err != nil {
				return fmt.Errorf("database init failed: %w", err)
			}
		} else {
			// P1-3: Read-only `gitm doctor` must NEVER create config dirs, SQLite DBs, or .jwt_secret.
			db, err = config.OpenDBReadOnlyIfExists(cfg)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				db = nil
			}
		}

		ctx := context.Background()
		results := services.RunDiagnostics(db, ctx)

		passes := 0
		warns := 0
		fails := 0

		fmt.Println("GitMultiverse Configuration Doctor")
		fmt.Println("==================================")
		fmt.Println()

		for _, r := range results {
			icon := "\033[32m✓\033[0m"
			switch r.Status {
			case "fail":
				icon = "\033[31m✗\033[0m"
				fails++
			case "warn":
				icon = "\033[33m!\033[0m"
				warns++
			case "info":
				icon = "\033[34mi\033[0m"
				passes++
			default:
				passes++
			}

			fmt.Printf("  %s  %-30s %s\n", icon, r.Name, r.Message)

			if fixFlag && r.CanAutoFix && r.Status != "pass" {
				if err := services.FixDiagnostic(db, ctx, r.Name); err != nil {
					fmt.Printf("     \033[31m→ Auto-fix failed: %s\033[0m\n", err)
				} else {
					fmt.Printf("     \033[32m→ Auto-fixed!\033[0m\n")
				}
			}
		}

		fmt.Printf("\n%d passed/info, %d warning(s), %d failure(s)\n", passes, warns, fails)

		if (fails > 0 || warns > 0) && !fixFlag {
			fmt.Println("\nRun 'gitm doctor --fix' to auto-fix where possible.")
		}

		// P1-5: Exit non-zero on FAIL (and on WARN when --exit-code=warn).
		mode := strings.ToLower(strings.TrimSpace(exitCodeMode))
		if fails > 0 {
			return fmt.Errorf("doctor detected %d critical failure(s)", fails)
		}
		if mode == "warn" && warns > 0 {
			return fmt.Errorf("doctor detected %d warning(s) (--exit-code=warn)", warns)
		}
		return nil
	},
}

func init() {
	doctorCmd.Flags().BoolVar(&fixFlag, "fix", false, "Auto-fix issues where possible")
	doctorCmd.Flags().StringVar(&exitCodeMode, "exit-code", "fail", "Exit non-zero threshold: 'fail' (default) or 'warn'")
	RootCmd.AddCommand(doctorCmd)
}
