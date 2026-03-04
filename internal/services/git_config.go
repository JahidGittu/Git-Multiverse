package services

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
)

// ImportGitAccounts discovers existing Git accounts from the system
func ImportGitAccounts(userID uuid.UUID) ([]models.Account, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	gitConfigPath := filepath.Join(home, ".gitconfig")
	if _, err := os.Stat(gitConfigPath); os.IsNotExist(err) {
		return []models.Account{}, nil
	}

	file, err := os.Open(gitConfigPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var accounts []models.Account
	var currentName, currentEmail string

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "name =") {
			currentName = strings.TrimSpace(strings.TrimPrefix(line, "name ="))
			currentName = strings.Trim(currentName, "\"")
		} else if strings.HasPrefix(line, "email =") {
			currentEmail = strings.TrimSpace(strings.TrimPrefix(line, "email ="))
			currentEmail = strings.Trim(currentEmail, "\"")
		}
	}

	if currentName != "" || currentEmail != "" {
		accounts = append(accounts, models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        "Default Account",
			Username:    currentName,
			Email:       currentEmail,
			Provider:    models.ProviderGitHub,
			AccountType: models.AccountTypePersonal,
			IsDefault:   true,
		})
	}

	return accounts, nil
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
