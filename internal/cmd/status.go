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
	Short: "Show current Git identity and system status",
	Long: `Display a quick overview of the active Git identity, configured rules,
account count, and system health -- everything at a glance.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, email, _ := services.GetCurrentIdentity()

		fmt.Println("GitMultiverse Status")
		fmt.Println("====================")
		fmt.Println()

		if name != "" || email != "" {
			fmt.Printf("  Identity:   %s <%s>\n", name, email)
		} else {
			fmt.Println("  Identity:   (not configured)")
		}

		scope := detectScope()
		fmt.Printf("  Scope:      %s\n", scope)

		sshOut, _ := exec.Command("ssh-add", "-l").Output()
		sshLines := strings.Split(strings.TrimSpace(string(sshOut)), "\n")
		sshCount := 0
		for _, l := range sshLines {
			if strings.TrimSpace(l) != "" && !strings.Contains(l, "no identities") {
				sshCount++
			}
		}
		fmt.Printf("  SSH Agent:  %d key(s) loaded\n", sshCount)

		signingKey, _ := exec.Command("git", "config", "user.signingkey").Output()
		gpgSign, _ := exec.Command("git", "config", "commit.gpgsign").Output()
		if strings.TrimSpace(string(signingKey)) != "" {
			sign := "disabled"
			if strings.TrimSpace(string(gpgSign)) == "true" {
				sign = "enabled"
			}
			fmt.Printf("  GPG Key:    %s (signing %s)\n", strings.TrimSpace(string(signingKey)), sign)
		} else {
			fmt.Println("  GPG Key:    (not configured)")
		}

		rules, _ := services.ListDirectoryRules()
		fmt.Printf("  Rules:      %d active\n", len(rules))

		cfg := config.NewConfig()
		db, err := config.InitializeDB(cfg)
		if err == nil {
			userRepo := repository.NewUserRepository(db)
			user, uErr := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
			if uErr == nil {
				accountRepo := repository.NewAccountRepository(db)
				accounts, aErr := accountRepo.FindByUserID(context.Background(), user.ID)
				if aErr == nil {
					fmt.Printf("  Accounts:   %d configured\n", len(accounts))
				} else {
					fmt.Printf("  Accounts:   (error: %v)\n", aErr)
				}
			}
		} else {
			fmt.Printf("  Accounts:   (database unavailable: %v)\n", err)
		}

		fmt.Println()

		gitVer, _ := exec.Command("git", "--version").Output()
		if strings.TrimSpace(string(gitVer)) != "" {
			fmt.Printf("  Git:        %s\n", strings.TrimSpace(string(gitVer)))
		} else {
			fmt.Println("  Git:        NOT FOUND")
		}

		cliOk := "OK"
		fmt.Printf("  CLI:        %s\n", cliOk)

		return nil
	},
}

func detectScope() string {
	localName, _ := exec.Command("git", "config", "--local", "user.name").Output()
	if strings.TrimSpace(string(localName)) != "" {
		cwd, _ := exec.Command("git", "rev-parse", "--show-toplevel").Output()
		dir := strings.TrimSpace(string(cwd))
		if dir != "" {
			return fmt.Sprintf("local (%s)", dir)
		}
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
