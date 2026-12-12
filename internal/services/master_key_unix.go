//go:build !windows
// +build !windows

package services

import (
	"fmt"
	"os"
	"strings"
)

func sealMasterKeyForStorage(rawHex string) (string, error) {
	return strings.TrimSpace(rawHex), nil
}

func unsealMasterKeyFromStorage(stored string) (string, bool, error) {
	key := strings.TrimSpace(stored)
	if len(key) < 32 {
		return "", false, fmt.Errorf("stored device master key is invalid or corrupted")
	}
	return key, false, nil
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
