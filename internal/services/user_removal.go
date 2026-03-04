package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RemoveAccountCompletely removes a single Git account from the device.
// Cleans: DB records, SSH key files from ~/.ssh/, git credential for this account.
// NEVER touches: repositories, project files.
func RemoveAccountCompletely(db *gorm.DB, ctx context.Context, accountID uuid.UUID) error {
	var account models.Account
	if err := db.Preload("Patterns").Preload("SSHKey").First(&account, "id = ?", accountID).Error; err != nil {
		return fmt.Errorf("account not found: %w", err)
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("account_id = ?", accountID).Delete(&models.Pattern{}).Error; err != nil {
			return fmt.Errorf("failed to delete patterns: %w", err)
		}

		if err := tx.Model(&models.CloneHistory{}).Where("account_id = ?", accountID).Update("account_id", nil).Error; err != nil {
			return fmt.Errorf("failed to update clone history: %w", err)
		}

		// Remove SSH key from DB and filesystem if exclusively owned
		if account.SSHKeyID != nil {
			var sshKey models.SSHKey
			if tx.First(&sshKey, "id = ?", account.SSHKeyID).Error == nil {
				var otherAccounts int64
				tx.Model(&models.Account{}).Where("ssh_key_id = ? AND id != ?", account.SSHKeyID, accountID).Count(&otherAccounts)
				if otherAccounts == 0 {
					go removeSSHKeyFiles(sshKey.Name)
					if err := tx.Delete(&models.SSHKey{}, "id = ?", account.SSHKeyID).Error; err != nil {
						return fmt.Errorf("failed to delete SSH key: %w", err)
					}
				}
			}
		}

		if err := tx.Delete(&models.Account{}, "id = ?", accountID).Error; err != nil {
			return fmt.Errorf("failed to delete account: %w", err)
		}

		// Clean git credentials and global config for this account
		go func() {
			cleanGlobalGitConfigForEmail(account.Email, account.Name)
			clearGitCredentialsForAccount(account.Email, account.Username, account.Provider)
		}()

		tx.Create(&models.AuditLog{
			UserID:       &account.UserID,
			Action:       models.ActionAccountDeleted,
			ResourceType: "account",
			ResourceID:   &accountID,
			Status:       "success",
		})

		return nil
	})
}

// RemoveUserCompletely removes the entire GitMultiverse user from the device.
//
// REMOVES (everything related to this Git identity):
//   - All account identity profiles from DB
//   - All detection patterns, clone history, audit logs
//   - All SSH keys from DB AND from ~/.ssh/ filesystem
//   - All sessions, team memberships
//   - Global .gitconfig user.name / user.email entries
//   - Windows Credential Manager entries for GitHub/GitLab/Bitbucket
//   - ~/.config/gitmultiverse/ directory (our app config + SQLite DB)
//
// NEVER REMOVES:
//   - Git repositories or project files anywhere on disk
//   - Repository-level .git/config files
//   - Any code, commits, branches, or working trees
func RemoveUserCompletely(db *gorm.DB, ctx context.Context, userID uuid.UUID) error {
	var user models.User
	if err := db.Preload("Accounts.Patterns").Preload("SSHKeys").First(&user, "id = ?", userID).Error; err != nil {
		return fmt.Errorf("user not found: %w", err)
	}

	// Collect data needed for filesystem cleanup before deleting DB records
	var sshKeyNames []string
	for _, key := range user.SSHKeys {
		sshKeyNames = append(sshKeyNames, key.Name)
	}

	var accountEmails []string
	var accountNames []string
	var accountUsernames []string
	var accountProviders []string
	for _, acc := range user.Accounts {
		accountEmails = append(accountEmails, acc.Email)
		accountNames = append(accountNames, acc.Name)
		accountUsernames = append(accountUsernames, acc.Username)
		accountProviders = append(accountProviders, acc.Provider)
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		for _, acc := range user.Accounts {
			if err := tx.Where("account_id = ?", acc.ID).Delete(&models.Pattern{}).Error; err != nil {
				return fmt.Errorf("failed to delete patterns for account %s: %w", acc.Name, err)
			}
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.CloneHistory{}).Error; err != nil {
			return fmt.Errorf("failed to delete clone history: %w", err)
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.AuditLog{}).Error; err != nil {
			return fmt.Errorf("failed to delete audit logs: %w", err)
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.Session{}).Error; err != nil {
			return fmt.Errorf("failed to delete sessions: %w", err)
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.SSHKey{}).Error; err != nil {
			return fmt.Errorf("failed to delete SSH keys: %w", err)
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.Account{}).Error; err != nil {
			return fmt.Errorf("failed to delete accounts: %w", err)
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.TeamMember{}).Error; err != nil {
			return fmt.Errorf("failed to delete team memberships: %w", err)
		}

		if err := tx.Delete(&models.User{}, "id = ?", userID).Error; err != nil {
			return fmt.Errorf("failed to delete user: %w", err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	// Filesystem cleanup runs after DB transaction succeeds
	go performFilesystemCleanup(sshKeyNames, accountEmails, accountNames, accountUsernames, accountProviders)

	return nil
}

func performFilesystemCleanup(sshKeyNames, emails, names, usernames, providers []string) {
	// 1. Remove SSH key files from ~/.ssh/
	for _, name := range sshKeyNames {
		removeSSHKeyFiles(name)
	}

	// 2. Clean global .gitconfig
	cleanGlobalGitConfig(emails, names)

	// 3. Clear Windows Credential Manager / macOS Keychain / Linux credential store
	for i := range emails {
		provider := ""
		username := ""
		if i < len(providers) {
			provider = providers[i]
		}
		if i < len(usernames) {
			username = usernames[i]
		}
		clearGitCredentialsForAccount(emails[i], username, provider)
	}

	// 4. Remove GitMultiverse app config directory
	removeAppConfigDirectory()
}

// removeSSHKeyFiles removes private and public key files from ~/.ssh/
func removeSSHKeyFiles(keyName string) {
	if keyName == "" {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	sshDir := filepath.Join(home, ".ssh")

	privPath := filepath.Join(sshDir, keyName)
	pubPath := privPath + ".pub"

	os.Remove(privPath)
	os.Remove(pubPath)

	// Also remove from SSH config if there's a Host entry for this key
	removeSSHConfigEntry(sshDir, keyName)
}

// removeSSHConfigEntry removes Host blocks from ~/.ssh/config that reference a key
func removeSSHConfigEntry(sshDir, keyName string) {
	configPath := filepath.Join(sshDir, "config")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return
	}

	lines := strings.Split(string(data), "\n")
	var result []string
	skip := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "Host ") {
			skip = false
		}

		if skip {
			continue
		}

		if strings.Contains(trimmed, keyName) {
			// This line references our key -- mark the whole Host block for removal
			// Walk back to remove the Host line we already added
			for len(result) > 0 {
				prev := strings.TrimSpace(result[len(result)-1])
				if strings.HasPrefix(prev, "Host ") {
					result = result[:len(result)-1]
					break
				}
				if prev == "" {
					result = result[:len(result)-1]
					continue
				}
				break
			}
			skip = true
			continue
		}

		result = append(result, line)
	}

	cleaned := strings.TrimRight(strings.Join(result, "\n"), "\n") + "\n"
	_ = os.WriteFile(configPath, []byte(cleaned), 0600)
}

// cleanGlobalGitConfigForEmail removes a specific email/name from global .gitconfig
func cleanGlobalGitConfigForEmail(email, name string) {
	currentEmail, _ := exec.Command("git", "config", "--global", "user.email").Output()
	if strings.TrimSpace(string(currentEmail)) == email {
		_ = exec.Command("git", "config", "--global", "--unset", "user.email").Run()
	}
	currentName, _ := exec.Command("git", "config", "--global", "user.name").Output()
	if strings.TrimSpace(string(currentName)) == name {
		_ = exec.Command("git", "config", "--global", "--unset", "user.name").Run()
	}
}

// cleanGlobalGitConfig removes matching email/name from global .gitconfig
func cleanGlobalGitConfig(emails, names []string) {
	currentEmail, _ := exec.Command("git", "config", "--global", "user.email").Output()
	trimmedEmail := strings.TrimSpace(string(currentEmail))
	for _, email := range emails {
		if trimmedEmail == email {
			_ = exec.Command("git", "config", "--global", "--unset", "user.email").Run()
			break
		}
	}

	currentName, _ := exec.Command("git", "config", "--global", "user.name").Output()
	trimmedName := strings.TrimSpace(string(currentName))
	for _, name := range names {
		if trimmedName == name {
			_ = exec.Command("git", "config", "--global", "--unset", "user.name").Run()
			break
		}
	}
}

// clearGitCredentialsForAccount removes stored credentials from the OS credential store
func clearGitCredentialsForAccount(email, username, provider string) {
	if runtime.GOOS == "windows" {
		clearWindowsCredentials(email, username, provider)
	} else if runtime.GOOS == "darwin" {
		clearMacOSCredentials(provider)
	} else {
		clearLinuxCredentials(provider)
	}
}

// clearWindowsCredentials removes Git credentials from Windows Credential Manager
func clearWindowsCredentials(email, username, provider string) {
	targets := []string{
		"git:https://github.com",
		"git:https://gitlab.com",
		"git:https://bitbucket.org",
		"git:https://dev.azure.com",
	}

	// Provider-specific targeting
	switch provider {
	case "github":
		targets = []string{"git:https://github.com"}
	case "gitlab":
		targets = []string{"git:https://gitlab.com"}
	case "bitbucket":
		targets = []string{"git:https://bitbucket.org"}
	case "azure":
		targets = []string{"git:https://dev.azure.com"}
	}

	for _, target := range targets {
		_ = exec.Command("cmdkey", "/delete:"+target).Run()
	}

	if provider == "github" || provider == "" {
		_ = exec.Command("cmdkey", "/delete:github.com").Run()
		_ = exec.Command("cmdkey", "/delete:git:https://github.com").Run()
	}
}

// clearMacOSCredentials removes Git credentials from macOS Keychain
func clearMacOSCredentials(provider string) {
	hosts := providerToHosts(provider)
	for _, host := range hosts {
		_ = exec.Command("security", "delete-internet-password", "-s", host).Run()
	}
}

// clearLinuxCredentials clears stored credentials from common Linux credential stores
func clearLinuxCredentials(provider string) {
	// Clear from git-credential-store (~/.git-credentials)
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}

	credFile := filepath.Join(home, ".git-credentials")
	data, err := os.ReadFile(credFile)
	if err != nil {
		return
	}

	hosts := providerToHosts(provider)
	lines := strings.Split(string(data), "\n")
	var kept []string
	for _, line := range lines {
		remove := false
		for _, host := range hosts {
			if strings.Contains(line, host) {
				remove = true
				break
			}
		}
		if !remove {
			kept = append(kept, line)
		}
	}

	_ = os.WriteFile(credFile, []byte(strings.Join(kept, "\n")), 0600)
}

func providerToHosts(provider string) []string {
	switch provider {
	case "github":
		return []string{"github.com"}
	case "gitlab":
		return []string{"gitlab.com"}
	case "bitbucket":
		return []string{"bitbucket.org"}
	case "azure":
		return []string{"dev.azure.com"}
	default:
		return []string{"github.com", "gitlab.com", "bitbucket.org", "dev.azure.com"}
	}
}

func removeAppConfigDirectory() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	configDir := filepath.Join(home, ".config", "gitmultiverse")
	os.RemoveAll(configDir)
}
