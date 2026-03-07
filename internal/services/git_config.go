package services

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
)

// gitExePaths returns paths to try for the git executable (GUI apps often don't have git in PATH).
func gitExePaths() []string {
	paths := []string{"git"}
	if runtime.GOOS == "windows" {
		paths = append(paths,
			`C:\Program Files\Git\cmd\git.exe`,
			`C:\Program Files (x86)\Git\cmd\git.exe`,
		)
		// Git from scoop, choco, or user install
		if home, err := os.UserHomeDir(); err == nil {
			paths = append(paths,
				filepath.Join(home, "scoop", "apps", "git", "current", "cmd", "git.exe"),
				filepath.Join(home, "AppData", "Local", "Programs", "Git", "cmd", "git.exe"),
			)
		}
	}
	return paths
}

// ImportGitAccounts discovers existing Git accounts using `git config --list` (same approach as PowerShell).
// Falls back to parsing ~/.gitconfig when git is unavailable.
func ImportGitAccounts(userID uuid.UUID) ([]models.Account, error) {
	var currentName, currentEmail string

	for _, gitExe := range gitExePaths() {
		out, err := exec.Command(gitExe, "config", "--list").Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			// Handle --show-origin format: "file:path\tkey=value"
			if idx := strings.Index(line, "\t"); idx >= 0 {
				line = strings.TrimSpace(line[idx+1:])
			}
			if strings.HasPrefix(line, "user.name=") {
				currentName = strings.TrimSpace(strings.Trim(line[len("user.name="):], "\""))
			} else if strings.HasPrefix(line, "user.email=") {
				currentEmail = strings.TrimSpace(strings.Trim(line[len("user.email="):], "\""))
			}
		}
		if currentName != "" || currentEmail != "" {
			break
		}
	}

	if currentName == "" && currentEmail == "" {
		return importFromGitconfigFile(userID)
	}
	if currentEmail == "" {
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
	inUserSection := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inUserSection = line == "[user]" || strings.HasPrefix(line, "[user]")
		}
		if inUserSection {
			if idx := strings.Index(line, "="); idx >= 0 {
				key := strings.ToLower(strings.TrimSpace(line[:idx]))
				val := strings.Trim(strings.TrimSpace(line[idx+1:]), "\"")
				if key == "name" {
					currentName = val
				} else if key == "email" {
					currentEmail = val
				}
			}
		}
	}

	if currentName == "" && currentEmail == "" {
		return []models.Account{}, nil
	}
	// Email is required for account creation
	if currentEmail == "" {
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
