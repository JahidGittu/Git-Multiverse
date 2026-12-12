package services

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/pbkdf2"
	"gorm.io/gorm"
)

type BackupData struct {
	Version     string             `json:"version"`
	CreatedAt   time.Time          `json:"createdAt"`
	Accounts    []BackupAccount    `json:"accounts"`
	Patterns    []BackupPattern    `json:"patterns"`
	Credentials []BackupCredential `json:"credentials,omitempty"`
	SSHKeys     []BackupSSHKey     `json:"sshKeys,omitempty"`
	Rules       []DirectoryRule    `json:"rules,omitempty"`
	Settings    models.MapJSON     `json:"settings,omitempty"`
}

type BackupAccount struct {
	Name        string         `json:"name"`
	DisplayName string         `json:"displayName,omitempty"`
	Email       string         `json:"email"`
	Username    string         `json:"username"`
	Provider    string         `json:"provider"`
	AccountType string         `json:"accountType"`
	SSHKeyName  string         `json:"sshKeyName,omitempty"`
	GPGKeyID    string         `json:"gpgKeyId,omitempty"`
	IsDefault   bool           `json:"isDefault"`
	Settings    models.MapJSON `json:"settings,omitempty"`
}

type BackupCredential struct {
	AccountName string `json:"accountName"`
	Provider    string `json:"provider"`
	Username    string `json:"username"`
	Token       string `json:"token"`
	TokenType   string `json:"tokenType"`
	Scopes      string `json:"scopes,omitempty"`
}

type BackupPattern struct {
	AccountName string `json:"accountName"`
	PatternType string `json:"patternType"`
	Pattern     string `json:"pattern"`
	Priority    int    `json:"priority"`
	IsEnabled   bool   `json:"isEnabled"`
}

type BackupSSHKey struct {
	Name                string `json:"name"`
	PublicKey           string `json:"publicKey"`
	PrivateKeyPEM       string `json:"privateKeyPem,omitempty"`
	EncryptedPrivateKey string `json:"encryptedPrivateKey,omitempty"`
	Fingerprint         string `json:"fingerprint"`
	KeyType             string `json:"keyType"`
}

func normalizeDirForPortableBackup(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return dir
	}
	slashHome := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(home)), "/")
	slashDir := filepath.ToSlash(filepath.Clean(dir))
	if strings.EqualFold(slashDir, slashHome) {
		return "~"
	}
	if len(slashDir) > len(slashHome) && strings.EqualFold(slashDir[:len(slashHome)], slashHome) && slashDir[len(slashHome)] == '/' {
		return "~" + slashDir[len(slashHome):]
	}
	return dir
}

// CreateBackup exports all accounts, patterns, rules, settings, and (when includeSecrets is true) decrypted SSH private keys + access tokens for re-encryption under the backup passphrase.
func CreateBackup(db *gorm.DB, ctx context.Context, userID uuid.UUID, includeSecrets bool) (*BackupData, error) {
	backup := &BackupData{
		Version:   "2.0",
		CreatedAt: time.Now(),
	}

	var accounts []models.Account
	if err := db.WithContext(ctx).Preload("Patterns").Preload("SSHKey").Where("user_id = ?", userID).Find(&accounts).Error; err != nil {
		return nil, fmt.Errorf("failed to load accounts: %w", err)
	}

	for _, acc := range accounts {
		sshKeyName := ""
		if acc.SSHKey != nil {
			sshKeyName = acc.SSHKey.Name
		}
		backup.Accounts = append(backup.Accounts, BackupAccount{
			Name:        acc.Name,
			DisplayName: acc.DisplayName,
			Email:       acc.Email,
			Username:    acc.Username,
			Provider:    acc.Provider,
			AccountType: acc.AccountType,
			SSHKeyName:  sshKeyName,
			GPGKeyID:    acc.GPGKeyID,
			IsDefault:   acc.IsDefault,
			Settings:    acc.Settings,
		})

		for _, p := range acc.Patterns {
			backup.Patterns = append(backup.Patterns, BackupPattern{
				AccountName: acc.Name,
				PatternType: p.PatternType,
				Pattern:     p.Pattern,
				Priority:    p.Priority,
				IsEnabled:   p.IsEnabled,
			})
		}

		if includeSecrets {
			if tok, err := GetPAT(db, ctx, acc.ID); err == nil && tok != "" {
				var cred models.AccountCredential
				_ = db.WithContext(ctx).Where("account_id = ?", acc.ID).First(&cred).Error
				backup.Credentials = append(backup.Credentials, BackupCredential{
					AccountName: acc.Name,
					Provider:    acc.Provider,
					Username:    acc.Username,
					Token:       tok,
					TokenType:   cred.TokenType,
					Scopes:      cred.Scopes,
				})
			}
		}
	}

	if includeSecrets {
		var keys []models.SSHKey
		if err := db.WithContext(ctx).Where("user_id = ?", userID).Find(&keys).Error; err != nil {
			return nil, fmt.Errorf("failed to load SSH keys: %w", err)
		}
		for _, k := range keys {
			privPEM, _ := DecryptSSHPrivateKey(k.EncryptedPrivateKey, userID.String())
			bKey := BackupSSHKey{
				Name:          k.Name,
				PublicKey:     k.PublicKey,
				PrivateKeyPEM: privPEM,
				Fingerprint:   k.Fingerprint,
				KeyType:       k.KeyType,
			}
			if privPEM == "" {
				bKey.EncryptedPrivateKey = k.EncryptedPrivateKey
			}
			backup.SSHKeys = append(backup.SSHKeys, bKey)
		}
	}

	rules, _ := ListDirectoryRules()
	for i := range rules {
		rules[i].Directory = normalizeDirForPortableBackup(rules[i].Directory)
	}
	backup.Rules = rules

	var user models.User
	if err := db.WithContext(ctx).First(&user, "id = ?", userID).Error; err == nil {
		backup.Settings = user.Settings
	}

	return backup, nil
}

// SaveBackup writes backup data to a file, enforcing password encryption whenever secrets (tokens or private keys) are included.
func SaveBackup(backup *BackupData, outputPath, password string) error {
	if backup != nil && password == "" {
		hasPrivKey := false
		for _, k := range backup.SSHKeys {
			if k.PrivateKeyPEM != "" {
				hasPrivKey = true
				break
			}
		}
		if len(backup.Credentials) > 0 || hasPrivKey {
			return fmt.Errorf("a backup password is required to protect access tokens and SSH private keys")
		}
	}

	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to serialize backup: %w", err)
	}

	if password != "" {
		data, err = encrypt(data, password)
		if err != nil {
			return fmt.Errorf("failed to encrypt backup: %w", err)
		}
	}

	if err := os.WriteFile(outputPath, data, 0600); err != nil {
		return fmt.Errorf("failed to write backup file: %w", err)
	}
	return nil
}

// LoadBackup reads and parses a backup file, auto-detecting GMV2 encrypted envelopes.
func LoadBackup(inputPath, password string) (*BackupData, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read backup file: %w", err)
	}

	if bytes.HasPrefix(data, backupMagicV2) {
		if password == "" {
			return nil, fmt.Errorf("this backup file is encrypted — enter the backup password to restore it")
		}
		data, err = decrypt(data, password)
		if err != nil {
			return nil, fmt.Errorf("failed to decrypt backup (wrong password?): %w", err)
		}
	} else if password != "" && !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		data, err = decrypt(data, password)
		if err != nil {
			return nil, fmt.Errorf("failed to decrypt backup (wrong password?): %w", err)
		}
	}

	var backup BackupData
	if err := json.Unmarshal(data, &backup); err != nil {
		return nil, fmt.Errorf("invalid backup file format: %w", err)
	}
	return &backup, nil
}

// RestoreBackup imports accounts, patterns, SSH keys, credentials, settings, and folder rules cleanly onto the target machine.
func RestoreBackup(db *gorm.DB, ctx context.Context, userID uuid.UUID, backup *BackupData) error {
	var restoredAccounts []models.Account

	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		accountMap := make(map[string]uuid.UUID)
		sshKeyByName := make(map[string]uuid.UUID)

		// 1. Restore SSH keys first so accounts can re-link by key name.
		masterKey, mkErr := GetOrCreateDeviceMasterKey()
		for _, bk := range backup.SSHKeys {
			var existingKey models.SSHKey
			if tx.Where("user_id = ? AND (fingerprint = ? OR name = ?)", userID, bk.Fingerprint, bk.Name).First(&existingKey).Error == nil {
				sshKeyByName[bk.Name] = existingKey.ID
				continue
			}

			encPriv := bk.EncryptedPrivateKey
			if bk.PrivateKeyPEM != "" {
				if mkErr == nil {
					if enc, eErr := NewEncryptionService(masterKey); eErr == nil {
						if sealed, sErr := enc.Encrypt(bk.PrivateKeyPEM); sErr == nil {
							encPriv = sealed
						}
					}
				}
				if ValidateSSHKeyName(bk.Name) == nil {
					sshDir := ""
					if home, hErr := os.UserHomeDir(); hErr == nil {
						sshDir = filepath.Join(home, ".ssh", bk.Name)
					}
					if sshDir != "" {
						if _, statErr := os.Stat(sshDir); os.IsNotExist(statErr) {
							_, _ = WriteSSHKeyToDisk(bk.Name, bk.PrivateKeyPEM, bk.PublicKey)
						}
					}
				}
			} else if encPriv == "" {
				encPriv = "imported-public-only"
			}

			key := models.SSHKey{
				ID:                  uuid.New(),
				UserID:              userID,
				Name:                bk.Name,
				PublicKey:           bk.PublicKey,
				EncryptedPrivateKey: encPriv,
				Fingerprint:         bk.Fingerprint,
				KeyType:             bk.KeyType,
			}
			if err := tx.Create(&key).Error; err != nil {
				return fmt.Errorf("failed to restore SSH key: %w", err)
			}
			sshKeyByName[bk.Name] = key.ID
		}

		// 2. Restore accounts with full metadata and SSH key linkage.
		for _, ba := range backup.Accounts {
			var existing models.Account
			if tx.Where("user_id = ? AND name = ?", userID, ba.Name).First(&existing).Error == nil {
				accountMap[ba.Name] = existing.ID
				restoredAccounts = append(restoredAccounts, existing)
				continue
			}

			var linkedSSHID *uuid.UUID
			if ba.SSHKeyName != "" {
				if kid, ok := sshKeyByName[ba.SSHKeyName]; ok {
					linkedSSHID = &kid
				}
			}

			account := models.Account{
				ID:          uuid.New(),
				UserID:      userID,
				Name:        ba.Name,
				DisplayName: ba.DisplayName,
				Email:       ba.Email,
				Username:    ba.Username,
				Provider:    ba.Provider,
				AccountType: ba.AccountType,
				SSHKeyID:    linkedSSHID,
				GPGKeyID:    ba.GPGKeyID,
				IsDefault:   ba.IsDefault,
				IsActive:    true,
				Settings:    ba.Settings,
			}
			if err := tx.Create(&account).Error; err != nil {
				return fmt.Errorf("failed to restore account '%s': %w", ba.Name, err)
			}
			accountMap[ba.Name] = account.ID
			restoredAccounts = append(restoredAccounts, account)
		}

		// 3. Restore patterns deduplicating by (account_id, pattern_type, pattern).
		for _, bp := range backup.Patterns {
			accID, ok := accountMap[bp.AccountName]
			if !ok {
				continue
			}

			var count int64
			tx.Model(&models.Pattern{}).Where("account_id = ? AND pattern_type = ? AND pattern = ?", accID, bp.PatternType, bp.Pattern).Count(&count)
			if count > 0 {
				continue
			}

			pattern := models.Pattern{
				ID:          uuid.New(),
				AccountID:   accID,
				PatternType: bp.PatternType,
				Pattern:     bp.Pattern,
				Priority:    bp.Priority,
				IsEnabled:   bp.IsEnabled,
			}
			if err := tx.Create(&pattern).Error; err != nil {
				return fmt.Errorf("failed to restore pattern: %w", err)
			}
		}

		if len(backup.Settings) > 0 {
			_ = tx.Model(&models.User{}).Where("id = ?", userID).Update("settings", backup.Settings).Error
		}

		return nil
	})
	if err != nil {
		return err
	}

	// 4. Restore encrypted HTTPS tokens & full directory rules AFTER DB commit.
	acctByName := make(map[string]*models.Account, len(restoredAccounts))
	for i := range restoredAccounts {
		acctByName[strings.ToLower(restoredAccounts[i].Name)] = &restoredAccounts[i]
	}

	for _, bc := range backup.Credentials {
		if bc.Token == "" {
			continue
		}
		acc := acctByName[strings.ToLower(bc.AccountName)]
		if acc == nil {
			continue
		}
		_ = StorePAT(db, ctx, userID, acc.ID, bc.Provider, bc.Username, bc.Token, bc.TokenType)
	}

	for _, rule := range backup.Rules {
		acc := acctByName[strings.ToLower(rule.AccountName)]
		if acc != nil {
			_ = AddDirectoryRuleForAccount(rule.Directory, acc)
		} else {
			_ = AddDirectoryRule(rule.Directory, rule.AccountName, rule.Email, rule.AccountName)
		}
	}
	return nil
}

var backupMagicV2 = []byte("GMV2")

const backupSaltSize = 16

func encrypt(plaintext []byte, password string) ([]byte, error) {
	salt := make([]byte, backupSaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key := pbkdf2.Key([]byte(password), salt, pbkdf2Iterations, 32, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, len(backupMagicV2)+backupSaltSize+len(nonce)+len(sealed))
	out = append(out, backupMagicV2...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

func decrypt(ciphertext []byte, password string) ([]byte, error) {
	// v2 salted PBKDF2 format: "GMV2" + 16-byte salt + nonce + ciphertext
	if len(ciphertext) > len(backupMagicV2)+backupSaltSize && bytes.Equal(ciphertext[:len(backupMagicV2)], backupMagicV2) {
		rest := ciphertext[len(backupMagicV2):]
		salt := rest[:backupSaltSize]
		payload := rest[backupSaltSize:]
		key := pbkdf2.Key([]byte(password), salt, pbkdf2Iterations, 32, sha256.New)
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		nonceSize := gcm.NonceSize()
		if len(payload) < nonceSize {
			return nil, fmt.Errorf("ciphertext too short")
		}
		nonce, enc := payload[:nonceSize], payload[nonceSize:]
		return gcm.Open(nil, nonce, enc, nil)
	}

	// Legacy v1 unsalted SHA-256 format fallback
	key := sha256.Sum256([]byte(password))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	return gcm.Open(nil, nonce, ciphertext, nil)
}
