package services

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
)

// ImportGitAccounts discovers existing Git accounts from the system.
// Uses `git config --global` first so Git resolves config correctly on all platforms
// (Windows, macOS, Linux). Falls back to parsing ~/.gitconfig if git is not in PATH.
func ImportGitAccounts(userID uuid.UUID) ([]models.Account, error) {
	// Primary: use git config - handles all paths, includes, and formats
	nameOut, _ := exec.Command("git", "config", "--global", "user.name").Output()
	emailOut, _ := exec.Command("git", "config", "--global", "user.email").Output()
	currentName := strings.TrimSpace(string(nameOut))
	currentEmail := strings.TrimSpace(string(emailOut))

	// Fallback: parse ~/.gitconfig when git CLI returns nothing
	if currentName == "" && currentEmail == "" {
		return importFromGitconfigFile(userID)
	}

	displayName := currentName
	if displayName == "" {
		displayName = "Imported Account"
	}

	return []models.Account{{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        displayName,
		Username:    currentName,
		Email:       currentEmail,
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
	}}, nil
}

// importFromGitconfigFile parses ~/.gitconfig when git CLI is unavailable
func importFromGitconfigFile(userID uuid.UUID) ([]models.Account, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	gitConfigPath := filepath.Join(home, ".gitconfig")
	if _, err := os.Stat(gitConfigPath); os.IsNotExist(err) {
		return []models.Account{}, nil
	}
	data, err := os.ReadFile(gitConfigPath)
	if err != nil {
		return nil, err
	}

	var currentName, currentEmail string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		// Support "name = value", "name=value", and "  name = value"
		if strings.HasPrefix(strings.ToLower(line), "name") {
			if idx := strings.Index(line, "="); idx >= 0 {
				currentName = strings.Trim(strings.TrimSpace(line[idx+1:]), "\"")
			}
		} else if strings.HasPrefix(strings.ToLower(line), "email") {
			if idx := strings.Index(line, "="); idx >= 0 {
				currentEmail = strings.Trim(strings.TrimSpace(line[idx+1:]), "\"")
			}
		}
	}

	if currentName == "" && currentEmail == "" {
		return []models.Account{}, nil
	}
	displayName := currentName
	if displayName == "" {
		displayName = "Imported Account"
	}
	return []models.Account{{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        displayName,
		Username:    currentName,
		Email:       currentEmail,
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypePersonal,
		IsDefault:   true,
	}}, nil
}

// DiscoverSSHKeys looks for existing SSH keys in ~/.ssh
func DiscoverSSHKeys() ([]models.SSHKey, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	sshDir := filepath.Join(home, ".ssh")
	files, err := os.ReadDir(sshDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []models.SSHKey{}, nil
		}
		return nil, err
	}

	var keys []models.SSHKey
	for _, file := range files {
		if strings.HasSuffix(file.Name(), ".pub") {
			name := strings.TrimSuffix(file.Name(), ".pub")
			pubKey, err := os.ReadFile(filepath.Join(sshDir, file.Name()))
			if err != nil {
				continue
			}

			keys = append(keys, models.SSHKey{
				ID:        uuid.New(),
				Name:      name,
				PublicKey: string(pubKey),
			})
		}
	}

	return keys, nil
}
