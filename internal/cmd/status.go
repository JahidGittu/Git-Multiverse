package cmd

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show current Git identity, auth isolation, and system status",
	Long: `Display a comprehensive overview of the active Git identity, precedence scope
(local vs includeIf vs global), credential helper isolation, rules, and system health.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, email, acct := services.GetCurrentIdentity()

		fmt.Println("GitMultiverse Status")
		fmt.Println("====================")
		fmt.Println()

		if name != "" || email != "" {
			fmt.Printf("  Identity:    %s <%s>\n", name, email)
		} else {
			fmt.Println("  Identity:    (not configured)")
		}
		if acct != "" {
			fmt.Printf("  Profile:     %s\n", acct)
		}

		scope := detectScope()
		fmt.Printf("  Scope:       %s\n", scope)

		credHelper, _ := exec.Command("git", "config", "--get-all", "credential.helper").Output()
		useHttpPath, _ := exec.Command("git", "config", "--get", "credential.useHttpPath").Output()
		helperStr := strings.ReplaceAll(strings.TrimSpace(string(credHelper)), "\n", ", ")
		if helperStr == "" {
			helperStr = "(none)"
		}
		fmt.Printf("  Cred Helper: %s (useHttpPath=%s)\n", helperStr, defaultStr(strings.TrimSpace(string(useHttpPath)), "false"))

		sshOut, _ := exec.Command("ssh-add", "-l").Output()
		sshLines := strings.Split(strings.TrimSpace(string(sshOut)), "\n")
		sshCount := 0
		for _, l := range sshLines {
			if strings.TrimSpace(l) != "" && !strings.Contains(l, "no identities") {
				sshCount++
			}
		}
		fmt.Printf("  SSH Agent:   %d key(s) loaded\n", sshCount)

		signingKey, _ := exec.Command("git", "config", "user.signingkey").Output()
		gpgSign, _ := exec.Command("git", "config", "commit.gpgsign").Output()
		if strings.TrimSpace(string(signingKey)) != "" {
			sign := "disabled"
			if strings.TrimSpace(string(gpgSign)) == "true" {
				sign = "enabled"
			}
			fmt.Printf("  Signing:     %s (%s)\n", strings.TrimSpace(string(signingKey)), sign)
		} else {
			fmt.Println("  Signing:     (not configured)")
		}

		rules, _ := services.ListDirectoryRules()
		fmt.Printf("  Dir Rules:   %d active\n", len(rules))

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err == nil {
			userRepo := repository.NewUserRepository(db)
			user, uErr := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
			if uErr == nil {
				accountRepo := repository.NewAccountRepository(db)
				accounts, aErr := accountRepo.FindByUserID(context.Background(), user.ID)
				if aErr == nil {
					fmt.Printf("  Accounts:    %d configured\n", len(accounts))
				} else {
					fmt.Printf("  Accounts:    (error: %v)\n", aErr)
				}
			}
		} else {
			fmt.Printf("  Accounts:    (database unavailable: %v)\n", err)
		}

		fmt.Println()

		gitVer, _ := exec.Command("git", "--version").Output()
		if strings.TrimSpace(string(gitVer)) != "" {
			fmt.Printf("  Git:         %s\n", strings.TrimSpace(string(gitVer)))
		} else {
			fmt.Println("  Git:         NOT FOUND")
		}

		fmt.Printf("  CLI Version: %s\n", Version)
		return nil
	},
}

func defaultStr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func detectScope() string {
	out, err := exec.Command("git", "config", "--show-origin", "--show-scope", "--get", "user.email").Output()
	if err == nil {
		parts := strings.SplitN(strings.TrimSpace(string(out)), "\t", 3)
		if len(parts) >= 2 {
			scope := parts[0]
			origin := strings.TrimPrefix(parts[1], "file:")
			if scope == "global" && strings.Contains(strings.ToLower(origin), "gitmultiverse") {
				return fmt.Sprintf("includeIf (%s)", origin)
			}
			return fmt.Sprintf("%s (%s)", scope, origin)
		}
	}
	localName, _ := exec.Command("git", "config", "--local", "user.name").Output()
	if strings.TrimSpace(string(localName)) != "" {
		return "local"
	}
	globalName, _ := exec.Command("git", "config", "--global", "user.name").Output()
	if strings.TrimSpace(string(globalName)) != "" {
		return "global"
	}
	return "none"
}

func init() {
	RootCmd.AddCommand(statusCmd)
}
