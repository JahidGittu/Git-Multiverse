package services

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
)

type BackupData struct {
	Version          string             `json:"version"`
	CreatedAt        time.Time          `json:"createdAt"`
	Accounts         []BackupAccount    `json:"accounts"`
	Patterns         []BackupPattern    `json:"patterns"`
	Credentials      []BackupCredential `json:"credentials,omitempty"`
	SSHKeys          []BackupSSHKey     `json:"sshKeys,omitempty"`
	EnvVaultIdentity string             `json:"envVaultIdentity,omitempty"`
	Rules            []DirectoryRule    `json:"rules,omitempty"`
	Settings         models.MapJSON     `json:"settings,omitempty"`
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
	homeCandidates := []string{home}
	if resolvedHome, rErr := filepath.EvalSymlinks(home); rErr == nil && resolvedHome != "" && resolvedHome != home {
		homeCandidates = append(homeCandidates, resolvedHome)
	}
	dirVariants := []string{filepath.ToSlash(filepath.Clean(dir))}
	if rDir, rErr := filepath.EvalSymlinks(filepath.FromSlash(dir)); rErr == nil && rDir != "" {
		rSlash := filepath.ToSlash(filepath.Clean(rDir))
		if rSlash != dirVariants[0] {
			dirVariants = append(dirVariants, rSlash)
		}
	}
	for _, h := range homeCandidates {
		slashHome := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(h)), "/")
		if slashHome == "" {
			continue
		}
		for _, slashDir := range dirVariants {
			if strings.EqualFold(slashDir, slashHome) {
				return "~"
			}
			if len(slashDir) > len(slashHome) && strings.EqualFold(slashDir[:len(slashHome)], slashHome) && slashDir[len(slashHome)] == '/' {
				return "~" + slashDir[len(slashHome):]
			}
		}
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
		if envIDRaw, eErr := ExportLocalEnvIdentityRaw(); eErr == nil && envIDRaw != "" {
			backup.EnvVaultIdentity = envIDRaw
		}
		var keys []models.SSHKey
		if err := db.WithContext(ctx).Where("user_id = ?", userID).Find(&keys).Error; err != nil {
			return nil, fmt.Errorf("failed to load SSH keys: %w", err)
		}
		for _, k := range keys {
			privPEM, decErr := DecryptSSHPrivateKey(k.EncryptedPrivateKey, userID.String())
			if decErr != nil && k.EncryptedPrivateKey != "" && k.EncryptedPrivateKey != "imported-public-only" {
				return nil, fmt.Errorf("failed to decrypt SSH private key '%s' during backup: %w", k.Name, decErr)
			}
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
	if resolved, rErr := expandHomePath(outputPath); rErr == nil {
		outputPath = resolved
	}
	if backup != nil && password == "" {
		hasPrivKey := false
		for _, k := range backup.SSHKeys {
			if k.PrivateKeyPEM != "" {
				hasPrivKey = true
				break
			}
		}
		if len(backup.Credentials) > 0 || hasPrivKey || strings.TrimSpace(backup.EnvVaultIdentity) != "" {
			return fmt.Errorf("a backup password is required to protect access tokens, env vault keys, and SSH private keys")
		}
	}

	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to serialize backup: %w", err)
	}
	defer zeroByteSlice(data)

	outBytes := data
	if password != "" {
		outBytes, err = encrypt(data, password)
		if err != nil {
			return fmt.Errorf("failed to encrypt backup: %w", err)
		}
	}

	if err := os.WriteFile(outputPath, outBytes, 0600); err != nil {
		return fmt.Errorf("failed to write backup file: %w", err)
	}
	return nil
}

// ListAccountsWithStoredPATs returns the names of accounts whose stored HTTPS PATs would be omitted
// if a backup is exported without includeSecrets=true.
func ListAccountsWithStoredPATs(db *gorm.DB, ctx context.Context, userID uuid.UUID) []string {
	var accounts []models.Account
	if err := db.WithContext(ctx).Where("user_id = ?", userID).Find(&accounts).Error; err != nil {
		return nil
	}
	var names []string
	for _, acc := range accounts {
		if tok, err := GetPAT(db, ctx, acc.ID); err == nil && tok != "" {
			names = append(names, acc.Name)
		}
	}
	return names
}

// LoadBackup reads and parses a backup file, enforcing decryption on encrypted envelopes and refusing plaintext downgrade when a password is specified.
func LoadBackup(inputPath, password string) (*BackupData, error) {
	if resolved, rErr := expandHomePath(inputPath); rErr == nil {
		inputPath = resolved
	}
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read backup file: %w", err)
	}

	if bytes.HasPrefix(data, backupMagicV4) || bytes.HasPrefix(data, backupMagicV3) || bytes.HasPrefix(data, backupMagicV2) {
		if password == "" {
			return nil, fmt.Errorf("this backup file is encrypted — enter the backup password to restore it")
		}
		data, err = decrypt(data, password)
		if err != nil {
			return nil, fmt.Errorf("failed to decrypt backup (wrong password?): %w", err)
		}
		defer zeroByteSlice(data)
	} else if password != "" {
		// Fail closed when password is provided: never allow plaintext JSON to bypass passphrase verification!
		if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
			return nil, fmt.Errorf("backup file is not encrypted (expected encrypted backup for this password; leave password blank only for unencrypted metadata JSON)")
		}
		data, err = decrypt(data, password)
		if err != nil {
			return nil, fmt.Errorf("failed to decrypt backup (wrong password?): %w", err)
		}
		defer zeroByteSlice(data)
	}

	var backup BackupData
	if err := json.Unmarshal(data, &backup); err != nil {
		return nil, fmt.Errorf("invalid backup file format: %w", err)
	}
	return &backup, nil
}

// RestoreBackup imports accounts, patterns, SSH keys, credentials, settings, and folder rules cleanly onto the target machine.
func RestoreBackup(db *gorm.DB, ctx context.Context, userID uuid.UUID, backup *BackupData) error {
	if backup == nil {
		return errors.New("backup payload is empty")
	}
	var restoredAccounts []models.Account
	var createdSSHFiles []string
	defer func() {
		// Only executes if outer error leaves partial files; cleared on success below.
		for _, p := range createdSSHFiles {
			_ = os.Remove(p)
			_ = os.Remove(p + ".pub")
		}
	}()

	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		accountMap := make(map[string]uuid.UUID)
		sshKeyByName := make(map[string]uuid.UUID)

		// 1. Restore SSH keys first so accounts can re-link by key name.
		masterKey, mkErr := GetOrCreateDeviceMasterKey()
		for _, bk := range backup.SSHKeys {
			bk.Name = strings.TrimSpace(bk.Name)
			if bk.Name != "" {
				if vErr := ValidateSSHKeyName(bk.Name); vErr != nil {
					return fmt.Errorf("unsafe SSH key name in backup '%s': %w", bk.Name, vErr)
				}
			}
			if bk.PrivateKeyPEM != "" {
				if _, pErr := ssh.ParseRawPrivateKey([]byte(bk.PrivateKeyPEM)); pErr != nil {
					return fmt.Errorf("invalid private SSH key payload for '%s': %w", bk.Name, pErr)
				}
			}

			var existingKey models.SSHKey
			if tx.Where("user_id = ? AND (fingerprint = ? OR name = ?)", userID, bk.Fingerprint, bk.Name).First(&existingKey).Error == nil {
				// Upgrade existing public-only key if backup provides real private key material
				if bk.PrivateKeyPEM != "" && (existingKey.EncryptedPrivateKey == "" || existingKey.EncryptedPrivateKey == "imported-public-only") {
					if mkErr != nil {
						return fmt.Errorf("vault master key error during SSH restore: %w", mkErr)
					}
					enc, eErr := NewEncryptionService(masterKey)
					if eErr != nil {
						return eErr
					}
					sealed, sErr := enc.Encrypt(bk.PrivateKeyPEM)
					if sErr != nil {
						return sErr
					}
					if uErr := tx.Model(&models.SSHKey{}).Where("id = ?", existingKey.ID).Update("encrypted_private_key", sealed).Error; uErr != nil {
						return uErr
					}
					if writtenPath, wErr := WriteSSHKeyToDisk(bk.Name, bk.PrivateKeyPEM, bk.PublicKey); wErr == nil && writtenPath != "" {
						createdSSHFiles = append(createdSSHFiles, writtenPath)
					}
				}
				sshKeyByName[bk.Name] = existingKey.ID
				continue
			}

			encPriv := bk.EncryptedPrivateKey
			if bk.PrivateKeyPEM != "" {
				if mkErr != nil {
					return fmt.Errorf("vault master key unavailable during SSH restore: %w", mkErr)
				}
				enc, eErr := NewEncryptionService(masterKey)
				if eErr != nil {
					return fmt.Errorf("initialize encryption service: %w", eErr)
				}
				sealed, sErr := enc.Encrypt(bk.PrivateKeyPEM)
				if sErr != nil {
					return fmt.Errorf("encrypt restored SSH key '%s': %w", bk.Name, sErr)
				}
				encPriv = sealed
				if writtenPath, wErr := WriteSSHKeyToDisk(bk.Name, bk.PrivateKeyPEM, bk.PublicKey); wErr == nil && writtenPath != "" {
					createdSSHFiles = append(createdSSHFiles, writtenPath)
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
				if kid, ok := sshKeyByName[strings.TrimSpace(ba.SSHKeyName)]; ok {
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
			if linkedSSHID != nil {
				for _, bk := range backup.SSHKeys {
					if bk.Name == strings.TrimSpace(ba.SSHKeyName) {
						account.SSHKey = &models.SSHKey{ID: *linkedSSHID, Name: bk.Name, PublicKey: bk.PublicKey}
						break
					}
				}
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
			if err := tx.Model(&models.User{}).Where("id = ?", userID).Update("settings", backup.Settings).Error; err != nil {
				return fmt.Errorf("failed to restore user settings: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return err
	}
	// DB transaction succeeded — preserve newly written SSH files on disk.
	createdSSHFiles = nil

	// 4. Restore encrypted HTTPS tokens, SSH host blocks, & full directory rules AFTER DB commit.
	acctByName := make(map[string]*models.Account, len(restoredAccounts))
	acctBySlug := make(map[string]*models.Account, len(restoredAccounts))
	for i := range restoredAccounts {
		acctByName[strings.ToLower(restoredAccounts[i].Name)] = &restoredAccounts[i]
		acctBySlug[strings.ToLower(safeProfileFilenameSlug(restoredAccounts[i].Name))] = &restoredAccounts[i]
		if restoredAccounts[i].SSHKey != nil && restoredAccounts[i].SSHKey.Name != "" {
			host := providerDefaultHost(restoredAccounts[i].Provider)
			_, _ = EnsureSSHHostBlock(host, safeProfileFilenameSlug(restoredAccounts[i].Name), restoredAccounts[i].SSHKey.Name)
		}
	}

	var postErrs []string
	// R6: Restore post-quantum .env vault identity so .env.gitm files open seamlessly after OS format!
	if strings.TrimSpace(backup.EnvVaultIdentity) != "" {
		if err := RestoreLocalEnvIdentityRaw(backup.EnvVaultIdentity); err != nil {
			postErrs = append(postErrs, fmt.Sprintf("env vault identity: %v", err))
		}
	}
	for _, bc := range backup.Credentials {
		if bc.Token == "" {
			continue
		}
		acc := acctByName[strings.ToLower(bc.AccountName)]
		if acc == nil {
			acc = acctBySlug[strings.ToLower(bc.AccountName)]
		}
		if acc == nil {
			continue
		}
		if err := StorePAT(db, ctx, userID, acc.ID, bc.Provider, bc.Username, bc.Token, bc.TokenType); err != nil {
			postErrs = append(postErrs, fmt.Sprintf("credential '%s': %v", bc.AccountName, err))
		}
	}

	for _, rule := range backup.Rules {
		acc := acctByName[strings.ToLower(rule.AccountName)]
		if acc == nil {
			acc = acctBySlug[strings.ToLower(rule.AccountName)]
		}
		if acc != nil {
			if err := AddDirectoryRuleForAccount(rule.Directory, acc); err != nil {
				postErrs = append(postErrs, fmt.Sprintf("rule '%s': %v", rule.Directory, err))
			}
		} else {
			if err := AddDirectoryRule(rule.Directory, rule.AccountName, rule.Email, rule.AccountName); err != nil {
				postErrs = append(postErrs, fmt.Sprintf("rule '%s': %v", rule.Directory, err))
			}
		}
	}
	if len(postErrs) > 0 {
		return fmt.Errorf("backup restored with post-import errors: %s", strings.Join(postErrs, "; "))
	}
	return nil
}

var (
	backupMagicV2 = []byte("GMV2")
	backupMagicV3 = []byte("GMV3")
	backupMagicV4 = []byte("GMV4") // Argon2id (t=3, m=64 MiB, p=4) + AES-256-GCM + AAD(magic||salt)
)

const (
	backupSaltSize       = 16
	argon2Time           = 3
	argon2MemoryKiB      = 64 * 1024
	argon2Threads        = 4
	argon2KeyLen         = 32
)

func encrypt(plaintext []byte, password string) ([]byte, error) {
	salt := make([]byte, backupSaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key := argon2.IDKey([]byte(password), salt, argon2Time, argon2MemoryKiB, argon2Threads, argon2KeyLen)
	defer zeroByteSlice(key)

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

	aad := make([]byte, 0, len(backupMagicV4)+backupSaltSize)
	aad = append(aad, backupMagicV4...)
	aad = append(aad, salt...)

	sealed := gcm.Seal(nil, nonce, plaintext, aad)
	out := make([]byte, 0, len(backupMagicV4)+backupSaltSize+len(nonce)+len(sealed))
	out = append(out, backupMagicV4...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

func decrypt(ciphertext []byte, password string) ([]byte, error) {
	if bytes.HasPrefix(ciphertext, backupMagicV4) {
		if len(ciphertext) < len(backupMagicV4)+backupSaltSize {
			return nil, fmt.Errorf("encrypted backup envelope is truncated")
		}
		rest := ciphertext[len(backupMagicV4):]
		salt := rest[:backupSaltSize]
		payload := rest[backupSaltSize:]
		key := argon2.IDKey([]byte(password), salt, argon2Time, argon2MemoryKiB, argon2Threads, argon2KeyLen)
		defer zeroByteSlice(key)

		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		nonceSize := gcm.NonceSize()
		if len(payload) < nonceSize+gcm.Overhead() {
			return nil, fmt.Errorf("ciphertext too short")
		}
		aad := make([]byte, 0, len(backupMagicV4)+backupSaltSize)
		aad = append(aad, backupMagicV4...)
		aad = append(aad, salt...)
		return gcm.Open(nil, payload[:nonceSize], payload[nonceSize:], aad)
	}

	decryptPBKDF2 := func(magic, aad []byte) ([]byte, error) {
		if len(ciphertext) < len(magic)+backupSaltSize {
			return nil, fmt.Errorf("encrypted backup envelope is truncated")
		}
		rest := ciphertext[len(magic):]
		salt := rest[:backupSaltSize]
		payload := rest[backupSaltSize:]
		key := pbkdf2.Key([]byte(password), salt, pbkdf2Iterations, 32, sha256.New)
		defer zeroByteSlice(key)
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
		if aad != nil {
			aadWithSalt := make([]byte, 0, len(magic)+backupSaltSize)
			aadWithSalt = append(aadWithSalt, magic...)
			aadWithSalt = append(aadWithSalt, salt...)
			return gcm.Open(nil, nonce, enc, aadWithSalt)
		}
		return gcm.Open(nil, nonce, enc, nil)
	}

	if bytes.HasPrefix(ciphertext, backupMagicV3) {
		_, _ = fmt.Fprintln(os.Stderr, "[GitMultiverse] Note: restoring legacy PBKDF2 (GMV3) backup; re-export with 'gitm backup' to upgrade to Argon2id (GMV4).")
		return decryptPBKDF2(backupMagicV3, backupMagicV3)
	}
	if bytes.HasPrefix(ciphertext, backupMagicV2) {
		_, _ = fmt.Fprintln(os.Stderr, "[GitMultiverse] Note: restoring legacy PBKDF2 (GMV2) backup; re-export with 'gitm backup' to upgrade to Argon2id (GMV4).")
		return decryptPBKDF2(backupMagicV2, nil)
	}

	// Legacy v1 unsalted SHA-256 format fallback (read-only deprecation path)
	_, _ = fmt.Fprintln(os.Stderr, "[GitMultiverse] Warning: restoring deprecated v1 backup format; re-export with 'gitm backup' to upgrade to Argon2id (GMV4).")
	key := sha256.Sum256([]byte(password))
	defer zeroByteSlice(key[:])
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
