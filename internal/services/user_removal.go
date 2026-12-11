package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RemoveAccountCompletely removes a single Git account from the device.
// Cleans: DB records (including stored credentials), SSH key files from ~/.ssh/, git credential for this account.
// NEVER touches: repositories, project files.
func RemoveAccountCompletely(db *gorm.DB, ctx context.Context, accountID uuid.UUID) error {
	var account models.Account
	if err := db.WithContext(ctx).Preload("Patterns").Preload("SSHKey").First(&account, "id = ?", accountID).Error; err != nil {
		return fmt.Errorf("account not found: %w", err)
	}

	var exclusiveSSHKeyName string

	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("account_id = ?", accountID).Delete(&models.Pattern{}).Error; err != nil {
			return fmt.Errorf("failed to delete patterns: %w", err)
		}

		if err := tx.Where("account_id = ?", accountID).Delete(&models.AccountCredential{}).Error; err != nil {
			return fmt.Errorf("failed to delete credentials: %w", err)
		}

		if err := tx.Model(&models.CloneHistory{}).Where("account_id = ?", accountID).Update("account_id", nil).Error; err != nil {
			return fmt.Errorf("failed to update clone history: %w", err)
		}

		// Remove SSH key from DB if exclusively owned
		if account.SSHKeyID != nil {
			var sshKey models.SSHKey
			if tx.First(&sshKey, "id = ?", account.SSHKeyID).Error == nil {
				var otherAccounts int64
				tx.Model(&models.Account{}).Where("ssh_key_id = ? AND id != ?", account.SSHKeyID, accountID).Count(&otherAccounts)
				if otherAccounts == 0 {
					exclusiveSSHKeyName = sshKey.Name
					if err := tx.Delete(&models.SSHKey{}, "id = ?", account.SSHKeyID).Error; err != nil {
						return fmt.Errorf("failed to delete SSH key: %w", err)
					}
				}
			}
		}

		if err := tx.Delete(&models.Account{}, "id = ?", accountID).Error; err != nil {
			return fmt.Errorf("failed to delete account: %w", err)
		}

		tx.Create(&models.AuditLog{
			UserID:       &account.UserID,
			Action:       models.ActionAccountDeleted,
			ResourceType: "account",
			ResourceID:   &accountID,
			Status:       "success",
		})

		return nil
	})
	if err != nil {
		return err
	}

	// Synchronous filesystem & credential cleanup AFTER transaction commits
	if exclusiveSSHKeyName != "" {
		removeSSHKeyFiles(exclusiveSSHKeyName)
	}
	cleanGlobalGitConfigForEmail(account.Email, account.AuthorName(), account.Name)
	clearGitCredentialsForAccount(account.Email, account.Username, account.Provider)
	return nil
}

// RemoveUserCompletely removes the entire GitMultiverse user from the device cleanly and synchronously.
func RemoveUserCompletely(db *gorm.DB, ctx context.Context, userID uuid.UUID) error {
	var user models.User
	if err := db.WithContext(ctx).Preload("Accounts.Patterns").Preload("SSHKeys").First(&user, "id = ?", userID).Error; err != nil {
		return fmt.Errorf("user not found: %w", err)
	}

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
		accountNames = append(accountNames, acc.AuthorName(), acc.Name)
		accountUsernames = append(accountUsernames, acc.Username)
		accountProviders = append(accountProviders, acc.Provider)
	}

	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, acc := range user.Accounts {
			if err := tx.Where("account_id = ?", acc.ID).Delete(&models.Pattern{}).Error; err != nil {
				return fmt.Errorf("failed to delete patterns for account %s: %w", acc.Name, err)
			}
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.AccountCredential{}).Error; err != nil {
			return fmt.Errorf("failed to delete credentials: %w", err)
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

	performFilesystemCleanup(sshKeyNames, accountEmails, accountNames, accountUsernames, accountProviders)
	return nil
}

func performFilesystemCleanup(sshKeyNames, emails, names, usernames, providers []string) {
	for _, name := range sshKeyNames {
		removeSSHKeyFiles(name)
	}

	cleanGlobalGitConfig(emails, names)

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

	removeAppConfigDirectory()
}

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

	_ = os.Remove(privPath)
	_ = os.Remove(pubPath)

	removeSSHConfigEntry(sshDir, keyName)
}

// removeSSHConfigEntry removes only Host blocks whose IdentityFile explicitly references keyName.
func removeSSHConfigEntry(sshDir, keyName string) {
	configPath := filepath.Join(sshDir, "config")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return
	}

	type hostBlock struct {
		lines []string
		match bool
	}
	var blocks []hostBlock
	current := hostBlock{}

	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "host ") {
			if len(current.lines) > 0 {
				blocks = append(blocks, current)
			}
			current = hostBlock{lines: []string{line}}
			continue
		}
		current.lines = append(current.lines, line)

		if strings.HasPrefix(lower, "identityfile ") {
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 {
				idFile := strings.Trim(fields[1], `"'`)
				if filepath.Base(filepath.FromSlash(idFile)) == keyName {
					current.match = true
				}
			}
		}
	}
	if len(current.lines) > 0 {
		blocks = append(blocks, current)
	}

	var kept []string
	for _, b := range blocks {
		if b.match {
			continue
		}
		kept = append(kept, b.lines...)
	}

	cleaned := strings.TrimRight(strings.Join(kept, "\n"), "\n") + "\n"
	_ = os.WriteFile(configPath, []byte(cleaned), 0600)
}

func cleanGlobalGitConfigForEmail(email string, names ...string) {
	currentEmail, _ := HiddenCmd("git", "config", "--global", "user.email").Output()
	if strings.EqualFold(strings.TrimSpace(string(currentEmail)), email) && email != "" {
		_ = HiddenCmd("git", "config", "--global", "--unset", "user.email").Run()
	}
	currentName, _ := HiddenCmd("git", "config", "--global", "user.name").Output()
	trimmedName := strings.TrimSpace(string(currentName))
	for _, n := range names {
		if n != "" && trimmedName == n {
			_ = HiddenCmd("git", "config", "--global", "--unset", "user.name").Run()
			break
		}
	}
}

func cleanGlobalGitConfig(emails, names []string) {
	currentEmail, _ := HiddenCmd("git", "config", "--global", "user.email").Output()
	trimmedEmail := strings.TrimSpace(string(currentEmail))
	for _, email := range emails {
		if email != "" && strings.EqualFold(trimmedEmail, email) {
			_ = HiddenCmd("git", "config", "--global", "--unset", "user.email").Run()
			break
		}
	}

	currentName, _ := HiddenCmd("git", "config", "--global", "user.name").Output()
	trimmedName := strings.TrimSpace(string(currentName))
	for _, name := range names {
		if name != "" && trimmedName == name {
			_ = HiddenCmd("git", "config", "--global", "--unset", "user.name").Run()
			break
		}
	}
}

func clearGitCredentialsForAccount(email, username, provider string) {
	if runtime.GOOS == "windows" {
		clearWindowsCredentials(email, username, provider)
	} else if runtime.GOOS == "darwin" {
		clearMacOSCredentials(provider)
	} else {
		clearLinuxCredentials(provider)
	}
}

func clearWindowsCredentials(email, username, provider string) {
	targets := []string{
		"git:https://github.com",
		"git:https://gitlab.com",
		"git:https://bitbucket.org",
		"git:https://dev.azure.com",
	}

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
		_ = HiddenCmd("cmdkey", "/delete:"+target).Run()
	}
	if provider == "github" || provider == "" {
		_ = HiddenCmd("cmdkey", "/delete:github.com").Run()
	}
}

func clearMacOSCredentials(provider string) {
	hosts := providerToHosts(provider)
	for _, host := range hosts {
		_ = HiddenCmd("security", "delete-internet-password", "-s", host).Run()
	}
}

func clearLinuxCredentials(provider string) {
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
	_ = os.RemoveAll(configDir)
}
