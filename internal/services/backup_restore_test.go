package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	plaintext := []byte(`{"accounts":[{"name":"work","email":"dev@company.com"}]}`)
	password := "strong-password-123"

	encrypted, err := encrypt(plaintext, password)
	if err != nil {
		t.Fatalf("encrypt() error = %v", err)
	}

	if string(encrypted) == string(plaintext) {
		t.Fatal("encrypted data should differ from plaintext")
	}

	decrypted, err := decrypt(encrypted, password)
	if err != nil {
		t.Fatalf("decrypt() error = %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("decrypt() = %q, want %q", string(decrypted), string(plaintext))
	}
}

func TestDecryptWrongPassword(t *testing.T) {
	plaintext := []byte("secret data")
	encrypted, _ := encrypt(plaintext, "correct-password")

	_, err := decrypt(encrypted, "wrong-password")
	if err == nil {
		t.Error("decrypt() with wrong password should fail")
	}

	// Unrecognized / unheadered ciphertext blobs must fail closed without falling back to unsalted SHA-256
	if _, err := decrypt([]byte("0123456789abcdef0123456789abcdef"), "any-password"); err == nil {
		t.Error("expected decrypt() on unrecognized headerless blob to fail closed")
	}
}

func TestSaveAndLoadBackup_Plaintext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backup.json")

	backup := &BackupData{
		Version: "1.0",
		Accounts: []BackupAccount{
			{Name: "work", Email: "dev@company.com", Provider: "github"},
			{Name: "personal", Email: "me@gmail.com", Provider: "github"},
		},
		Patterns: []BackupPattern{
			{AccountName: "work", PatternType: "domain", Pattern: "github.com/company", Priority: 10, IsEnabled: true},
		},
	}

	if err := SaveBackup(backup, path, ""); err != nil {
		t.Fatalf("SaveBackup() error = %v", err)
	}

	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatal("backup file was not created")
	}

	loaded, err := LoadBackup(path, "")
	if err != nil {
		t.Fatalf("LoadBackup() error = %v", err)
	}

	if loaded.Version != "1.0" {
		t.Errorf("Version = %q, want 1.0", loaded.Version)
	}
	if len(loaded.Accounts) != 2 {
		t.Errorf("Accounts count = %d, want 2", len(loaded.Accounts))
	}
	if loaded.Accounts[0].Name != "work" {
		t.Errorf("Account[0].Name = %q, want work", loaded.Accounts[0].Name)
	}
	if len(loaded.Patterns) != 1 {
		t.Errorf("Patterns count = %d, want 1", len(loaded.Patterns))
	}
}

func TestSaveAndLoadBackup_Encrypted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backup.enc")
	password := "my-secret-key"

	backup := &BackupData{
		Version: "1.0",
		Accounts: []BackupAccount{
			{Name: "secure", Email: "secure@corp.com", Provider: "gitlab"},
		},
		SSHKeys: []BackupSSHKey{
			{Name: "work-key", PublicKey: "ssh-ed25519 AAAA...", Fingerprint: "SHA256:abc"},
		},
	}

	if err := SaveBackup(backup, path, password); err != nil {
		t.Fatalf("SaveBackup() error = %v", err)
	}

	loaded, err := LoadBackup(path, password)
	if err != nil {
		t.Fatalf("LoadBackup() error = %v", err)
	}

	if len(loaded.Accounts) != 1 {
		t.Fatalf("Accounts count = %d, want 1", len(loaded.Accounts))
	}
	if loaded.Accounts[0].Email != "secure@corp.com" {
		t.Errorf("Email = %q, want secure@corp.com", loaded.Accounts[0].Email)
	}
	if len(loaded.SSHKeys) != 1 {
		t.Fatalf("SSHKeys count = %d, want 1", len(loaded.SSHKeys))
	}
}

func TestLoadBackup_WrongPassword(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backup.enc")

	backup := &BackupData{Version: "1.0"}
	_ = SaveBackup(backup, path, "correct")

	_, err := LoadBackup(path, "wrong")
	if err == nil {
		t.Error("LoadBackup() with wrong password should fail")
	}
}

func TestLoadBackup_FileNotFound(t *testing.T) {
	_, err := LoadBackup("/nonexistent/file.json", "")
	if err == nil {
		t.Error("LoadBackup() should fail for missing file")
	}
}

func TestBackupAndRestore_FullVaultCrossDevice(t *testing.T) {
	db, userID, tmpHome := setupTestEnvAndDB(t)
	ctx := context.Background()

	masterKey, err := GetOrCreateDeviceMasterKey()
	if err != nil {
		t.Fatalf("GetOrCreateDeviceMasterKey: %v", err)
	}
	enc, err := NewEncryptionService(masterKey)
	if err != nil {
		t.Fatalf("NewEncryptionService: %v", err)
	}
	priv, pub, fp, err := enc.GenerateSSHKeyPair("ed25519", 0)
	if err != nil {
		t.Fatalf("GenerateSSHKeyPair: %v", err)
	}
	encPriv, err := enc.Encrypt(priv)
	if err != nil {
		t.Fatalf("Encrypt SSH key: %v", err)
	}
	keyID := uuid.New()
	if err := db.Create(&models.SSHKey{
		ID:                  keyID,
		UserID:              userID,
		Name:                "id_ed25519_portable",
		PublicKey:           strings.TrimSpace(pub),
		EncryptedPrivateKey: encPriv,
		Fingerprint:         fp,
		KeyType:             "ed25519",
	}).Error; err != nil {
		t.Fatalf("create ssh key: %v", err)
	}

	accID := uuid.New()
	acc := models.Account{
		ID:          accID,
		UserID:      userID,
		Name:        "WorkProfile",
		DisplayName: "Work Display",
		Email:       "work@corp.dev",
		Username:    "workdev",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		SSHKeyID:    &keyID,
		IsActive:    true,
		IsDefault:   true,
	}
	if err := db.Create(&acc).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	if err := db.Create(&models.Pattern{
		ID:          uuid.New(),
		AccountID:   accID,
		PatternType: models.PatternTypeOrg,
		Pattern:     "corp-org",
		Priority:    9,
		IsEnabled:   true,
	}).Error; err != nil {
		t.Fatalf("create pattern: %v", err)
	}
	if err := StorePAT(db, ctx, userID, accID, models.ProviderGitHub, "workdev", "ghp_superSecretCrossDeviceToken1234", "pat"); err != nil {
		t.Fatalf("StorePAT: %v", err)
	}

	workDir := filepath.Join(tmpHome, "WorkRepos")
	_ = os.MkdirAll(workDir, 0755)
	if err := AddDirectoryRule(workDir, acc.Name, acc.Email, acc.DisplayName); err != nil {
		t.Fatalf("AddDirectoryRule: %v", err)
	}

	backup, err := CreateBackup(db, ctx, userID, true)
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	if len(backup.Credentials) != 1 || len(backup.SSHKeys) != 1 || len(backup.Rules) != 1 {
		t.Fatalf("expected 1 cred, 1 ssh key, 1 rule; got creds=%d keys=%d rules=%d",
			len(backup.Credentials), len(backup.SSHKeys), len(backup.Rules))
	}
	if !strings.HasPrefix(backup.Rules[0].Directory, "~/") {
		t.Errorf("expected portable ~/ rule directory, got %q", backup.Rules[0].Directory)
	}

	backupFile := filepath.Join(tmpHome, "migration.gmv2")
	if err := SaveBackup(backup, backupFile, ""); err == nil {
		t.Fatal("expected SaveBackup with empty password to fail when secrets are present")
	}
	if err := SaveBackup(backup, backupFile, "MigrationPass!2026"); err != nil {
		t.Fatalf("SaveBackup encrypted: %v", err)
	}

	// Simulate restoring onto a brand-new PC (fresh DB + fresh HOME + fresh .master_key)
	targetDB, targetUserID, targetHome := setupTestEnvAndDB(t)
	loaded, err := LoadBackup(backupFile, "MigrationPass!2026")
	if err != nil {
		t.Fatalf("LoadBackup: %v", err)
	}
	if err := RestoreBackup(targetDB, ctx, targetUserID, loaded); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}

	var restoredAccounts []models.Account
	if err := targetDB.Preload("SSHKey").Where("user_id = ?", targetUserID).Find(&restoredAccounts).Error; err != nil || len(restoredAccounts) != 1 {
		t.Fatalf("expected 1 restored account, got %+v err=%v", restoredAccounts, err)
	}
	ra := restoredAccounts[0]
	if ra.DisplayName != "Work Display" || ra.SSHKeyID == nil {
		t.Fatalf("expected restored DisplayName & SSHKeyID link, got %+v", ra)
	}

	gotPAT, err := GetPAT(targetDB, ctx, ra.ID)
	if err != nil || gotPAT != "ghp_superSecretCrossDeviceToken1234" {
		t.Fatalf("restored PAT mismatch: got=%q err=%v", gotPAT, err)
	}

	var restoredKeys []models.SSHKey
	_ = targetDB.Where("user_id = ?", targetUserID).Find(&restoredKeys).Error
	if len(restoredKeys) != 1 {
		t.Fatalf("expected 1 restored SSH key, got %d", len(restoredKeys))
	}
	decPriv, err := DecryptSSHPrivateKey(restoredKeys[0].EncryptedPrivateKey, targetUserID.String())
	if err != nil || !strings.Contains(decPriv, "BEGIN PRIVATE KEY") {
		t.Fatalf("DecryptSSHPrivateKey failed after cross-PC restore: err=%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(targetHome, ".ssh", "id_ed25519_portable")); statErr != nil {
		t.Errorf("expected restored SSH private key on disk: %v", statErr)
	}

	rules, err := ListDirectoryRules()
	if err != nil || len(rules) != 1 {
		t.Fatalf("expected 1 restored directory rule on target PC, got %+v err=%v", rules, err)
	}
	expectedBase := targetHome
	if resolved, rErr := filepath.EvalSymlinks(targetHome); rErr == nil && resolved != "" {
		expectedBase = resolved
	}
	expectedTarget := filepath.Join(expectedBase, "WorkRepos")
	if !strings.EqualFold(filepath.Clean(filepath.FromSlash(rules[0].Directory)), filepath.Clean(expectedTarget)) {
		t.Errorf("expected expanded target dir under new HOME (%q), got %q", expectedTarget, rules[0].Directory)
	}
}
