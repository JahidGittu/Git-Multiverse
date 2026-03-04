package services

import (
	"os"
	"path/filepath"
	"testing"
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
