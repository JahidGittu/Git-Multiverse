package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SwitchScope string

const (
	ScopeLocal  SwitchScope = "local"
	ScopeGlobal SwitchScope = "global"
	ScopeDir    SwitchScope = "dir"
)

type SwitchResult struct {
	Account   string
	Email     string
	Scope     string
	SSHKey    string
	GPGKey    string
	Directory string
}

// SwitchProfile activates a Git identity by account name.
// Sets git config user.name/email, loads SSH key into agent, configures GPG signing.
func SwitchProfile(db *gorm.DB, ctx context.Context, userID uuid.UUID, accountName string, scope SwitchScope, directory string) (*SwitchResult, error) {
	var account models.Account
	err := db.Preload("SSHKey").
		Where("user_id = ? AND (name = ? OR email = ?)", userID, accountName, accountName).
		First(&account).Error
	if err != nil {
		return nil, fmt.Errorf("account '%s' not found. Run 'gitm account list' to see available accounts", accountName)
	}

	result := &SwitchResult{
		Account: account.Name,
		Email:   account.Email,
		Scope:   string(scope),
	}

	switch scope {
	case ScopeGlobal:
		_ = exec.Command("git", "config", "--global", "user.name", account.Name).Run()
		_ = exec.Command("git", "config", "--global", "user.email", account.Email).Run()
	case ScopeDir:
		if directory == "" {
			directory = "."
		}
		absDir, _ := filepath.Abs(directory)
		result.Directory = absDir
		applyDirConfig(absDir, account)
	default:
		_ = exec.Command("git", "config", "user.name", account.Name).Run()
		_ = exec.Command("git", "config", "user.email", account.Email).Run()
	}

	if account.SSHKey != nil {
		result.SSHKey = account.SSHKey.Name
		addSSHKeyToAgent(account.SSHKey.Name)
	}

	gpgKey := account.GPGKeyID
	if gpgKey == "" {
		gpgKey = getAccountGPGKey(account)
	}
	if gpgKey != "" {
		result.GPGKey = gpgKey
		configureGPGSigning(gpgKey, scope)
	}

	now := ctx.Value("now")
	if now == nil {
		db.Model(&account).Update("last_used", gorm.Expr("CURRENT_TIMESTAMP"))
	}

	return result, nil
}

func applyDirConfig(dir string, account models.Account) {
	gitDir := filepath.Join(dir, ".git")
	if _, err := os.Stat(gitDir); err == nil {
		_ = exec.Command("git", "-C", dir, "config", "user.name", account.Name).Run()
		_ = exec.Command("git", "-C", dir, "config", "user.email", account.Email).Run()
	} else {
		_ = exec.Command("git", "config", "--global", "user.name", account.Name).Run()
		_ = exec.Command("git", "config", "--global", "user.email", account.Email).Run()
	}
}

func addSSHKeyToAgent(keyName string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	keyPath := filepath.Join(home, ".ssh", keyName)
	if _, err := os.Stat(keyPath); err != nil {
		return
	}
	_ = exec.Command("ssh-add", keyPath).Run()
}

func getAccountGPGKey(account models.Account) string {
	if account.Settings == nil {
		return ""
	}
	if gpg, ok := account.Settings["gpgKeyID"].(string); ok {
		return gpg
	}
	return ""
}

func configureGPGSigning(keyID string, scope SwitchScope) {
	flag := "--local"
	if scope == ScopeGlobal {
		flag = "--global"
	}
	_ = exec.Command("git", "config", flag, "user.signingkey", keyID).Run()
	_ = exec.Command("git", "config", flag, "commit.gpgsign", "true").Run()
}

// GetCurrentIdentity returns the current git identity from config.
func GetCurrentIdentity() (name, email, account string) {
	nameOut, _ := exec.Command("git", "config", "user.name").Output()
	emailOut, _ := exec.Command("git", "config", "user.email").Output()
	name = strings.TrimSpace(string(nameOut))
	email = strings.TrimSpace(string(emailOut))
	return name, email, ""
}
