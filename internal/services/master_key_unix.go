//go:build !windows
// +build !windows

package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	unixKeystoreSentinel = "GMK-KEYSTORE:v1"
	unixKeystoreService  = "dev.gitmultiverse.master-key"
	unixKeystoreAccount  = "default"
	unixKeystoreTimeout  = 3 * time.Second
)

func unixKeystoreDisabled() bool {
	if os.Getenv("GITM_DISABLE_OS_KEYSTORE") == "1" {
		return true
	}
	// Headless CI runners and macOS SSH sessions cannot answer GUI Keychain unlock prompts.
	if strings.EqualFold(os.Getenv("CI"), "true") || strings.EqualFold(os.Getenv("GITHUB_ACTIONS"), "true") {
		return true
	}
	if runtime.GOOS == "darwin" && strings.TrimSpace(os.Getenv("SSH_CONNECTION")) != "" {
		return true
	}
	// Keep explicit custom/sandbox GITM_CONFIG_DIR isolated from the host's real OS keystore.
	if strings.TrimSpace(os.Getenv("GITM_CONFIG_DIR")) != "" {
		return true
	}
	return false
}

func storeUnixOSKeystore(rawHex string) error {
	if unixKeystoreDisabled() {
		return fmt.Errorf("OS keystore disabled for headless/custom config environment")
	}
	ctx, cancel := context.WithTimeout(context.Background(), unixKeystoreTimeout)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		if _, err := exec.LookPath("security"); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, "security", "add-generic-password", "-U", "-s", unixKeystoreService, "-a", unixKeystoreAccount, "-w", rawHex)
		cmd.WaitDelay = 500 * time.Millisecond
		return cmd.Run()
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, "secret-tool", "store", "--label=GitMultiverse Master Key", "service", unixKeystoreService, "account", unixKeystoreAccount)
		cmd.Stdin = strings.NewReader(rawHex)
		cmd.WaitDelay = 500 * time.Millisecond
		return cmd.Run()
	default:
		return fmt.Errorf("unsupported OS keystore on %s", runtime.GOOS)
	}
}

func loadUnixOSKeystore() (string, error) {
	if unixKeystoreDisabled() {
		return "", fmt.Errorf("OS keystore disabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), unixKeystoreTimeout)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "security", "find-generic-password", "-s", unixKeystoreService, "-a", unixKeystoreAccount, "-w")
		cmd.WaitDelay = 500 * time.Millisecond
		out, err := cmd.Output()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	case "linux":
		cmd := exec.CommandContext(ctx, "secret-tool", "lookup", "service", unixKeystoreService, "account", unixKeystoreAccount)
		cmd.WaitDelay = 500 * time.Millisecond
		out, err := cmd.Output()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	default:
		return "", fmt.Errorf("unsupported OS keystore on %s", runtime.GOOS)
	}
}

func sealMasterKeyForStorage(rawHex string) (string, error) {
	key := strings.TrimSpace(rawHex)
	if len(key) < 32 {
		return "", fmt.Errorf("cannot seal invalid master key")
	}
	if err := storeUnixOSKeystore(key); err == nil {
		return unixKeystoreSentinel, nil
	}
	// Headless fallback: 0600 file only when OS keystore is unavailable; surfaced via warning/doctor.
	_, _ = fmt.Fprintln(os.Stderr, "[GitMultiverse] Warning: OS keystore unavailable; falling back to 0600 master key file.")
	return key, nil
}

func unsealMasterKeyFromStorage(stored string) (string, bool, error) {
	trimmed := strings.TrimSpace(stored)
	if trimmed == unixKeystoreSentinel {
		key, err := loadUnixOSKeystore()
		if err != nil || len(key) < 32 {
			return "", false, fmt.Errorf("cannot read master key from OS keystore: %w", err)
		}
		return key, false, nil
	}
	if len(trimmed) < 32 {
		return "", false, fmt.Errorf("stored device master key is invalid or corrupted")
	}
	// Attempt one-time migration of legacy plaintext hex key into OS keystore when available.
	if err := storeUnixOSKeystore(trimmed); err == nil {
		return trimmed, true, nil
	}
	return trimmed, false, nil
}

func writeExclusivePrivateFile(path string, data []byte) error {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to follow symlink at %s", path)
		}
		return os.ErrExist
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Chmod(0600)
}
