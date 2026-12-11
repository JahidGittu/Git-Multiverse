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
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/pbkdf2"
	"gorm.io/gorm"
)

type BackupData struct {
	Version   string           `json:"version"`
	CreatedAt time.Time        `json:"createdAt"`
	Accounts  []BackupAccount  `json:"accounts"`
	Patterns  []BackupPattern  `json:"patterns"`
	SSHKeys   []BackupSSHKey   `json:"sshKeys,omitempty"`
	Rules     []DirectoryRule  `json:"rules,omitempty"`
	Settings  models.MapJSON   `json:"settings,omitempty"`
}

type BackupAccount struct {
	Name        string         `json:"name"`
	Email       string         `json:"email"`
	Username    string         `json:"username"`
	Provider    string         `json:"provider"`
	AccountType string         `json:"accountType"`
	IsDefault   bool           `json:"isDefault"`
	Settings    models.MapJSON `json:"settings,omitempty"`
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
	EncryptedPrivateKey string `json:"encryptedPrivateKey"`
	Fingerprint         string `json:"fingerprint"`
	KeyType             string `json:"keyType"`
}

// CreateBackup exports all accounts, patterns, settings, and optionally SSH keys.
func CreateBackup(db *gorm.DB, ctx context.Context, userID uuid.UUID, includeKeys bool) (*BackupData, error) {
	backup := &BackupData{
		Version:   "1.0",
		CreatedAt: time.Now(),
	}

	var accounts []models.Account
	if err := db.WithContext(ctx).Preload("Patterns").Where("user_id = ?", userID).Find(&accounts).Error; err != nil {
		return nil, fmt.Errorf("failed to load accounts: %w", err)
	}

	for _, acc := range accounts {
		backup.Accounts = append(backup.Accounts, BackupAccount{
			Name:        acc.Name,
			Email:       acc.Email,
			Username:    acc.Username,
			Provider:    acc.Provider,
			AccountType: acc.AccountType,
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
	}

	if includeKeys {
		var keys []models.SSHKey
		if err := db.WithContext(ctx).Where("user_id = ?", userID).Find(&keys).Error; err != nil {
			return nil, fmt.Errorf("failed to load SSH keys: %w", err)
		}
		for _, k := range keys {
			backup.SSHKeys = append(backup.SSHKeys, BackupSSHKey{
				Name:                k.Name,
				PublicKey:           k.PublicKey,
				EncryptedPrivateKey: k.EncryptedPrivateKey,
				Fingerprint:         k.Fingerprint,
				KeyType:             k.KeyType,
			})
		}
	}

	rules, _ := ListDirectoryRules()
	backup.Rules = rules

	var user models.User
	if err := db.WithContext(ctx).First(&user, "id = ?", userID).Error; err == nil {
		backup.Settings = user.Settings
	}

	return backup, nil
}

// SaveBackup writes backup data to a file, optionally encrypted.
func SaveBackup(backup *BackupData, outputPath, password string) error {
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

// LoadBackup reads and parses a backup file, optionally decrypting.
func LoadBackup(inputPath, password string) (*BackupData, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read backup file: %w", err)
	}

	if password != "" {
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

// RestoreBackup imports accounts, patterns, and optionally SSH keys from a backup.
func RestoreBackup(db *gorm.DB, ctx context.Context, userID uuid.UUID, backup *BackupData) error {
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		accountMap := make(map[string]uuid.UUID)

		for _, ba := range backup.Accounts {
			var existing models.Account
			err := tx.Where("user_id = ? AND name = ?", userID, ba.Name).First(&existing).Error
			if err == nil {
				accountMap[ba.Name] = existing.ID
				continue
			}

			account := models.Account{
				ID:          uuid.New(),
				UserID:      userID,
				Name:        ba.Name,
				Email:       ba.Email,
				Username:    ba.Username,
				Provider:    ba.Provider,
				AccountType: ba.AccountType,
				IsDefault:   ba.IsDefault,
				IsActive:    true,
				Settings:    ba.Settings,
			}
			if err := tx.Create(&account).Error; err != nil {
				return fmt.Errorf("failed to restore account '%s': %w", ba.Name, err)
			}
			accountMap[ba.Name] = account.ID
		}

		for _, bp := range backup.Patterns {
			accID, ok := accountMap[bp.AccountName]
			if !ok {
				continue
			}

			var count int64
			tx.Model(&models.Pattern{}).Where("account_id = ? AND pattern = ?", accID, bp.Pattern).Count(&count)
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

		for _, bk := range backup.SSHKeys {
			var count int64
			tx.Model(&models.SSHKey{}).Where("user_id = ? AND fingerprint = ?", userID, bk.Fingerprint).Count(&count)
			if count > 0 {
				continue
			}

			key := models.SSHKey{
				ID:                  uuid.New(),
				UserID:              userID,
				Name:                bk.Name,
				PublicKey:           bk.PublicKey,
				EncryptedPrivateKey: bk.EncryptedPrivateKey,
				Fingerprint:         bk.Fingerprint,
				KeyType:             bk.KeyType,
			}
			if err := tx.Create(&key).Error; err != nil {
				return fmt.Errorf("failed to restore SSH key: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	// Apply directory rules only after DB commit succeeds
	for _, rule := range backup.Rules {
		_ = AddDirectoryRule(rule.Directory, rule.AccountName, rule.Email, rule.AccountName)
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
