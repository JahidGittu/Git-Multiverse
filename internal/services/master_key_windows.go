//go:build windows
// +build windows

package services

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const dpapiMasterKeyPrefix = "GMK-DPAPI:"

func sealMasterKeyForStorage(rawHex string) (string, error) {
	trimmed := strings.TrimSpace(rawHex)
	raw := []byte(trimmed)
	if len(raw) == 0 {
		return "", fmt.Errorf("cannot seal empty master key")
	}
	inBlob := windows.DataBlob{
		Size: uint32(len(raw)),
		Data: &raw[0],
	}
	desc, _ := windows.UTF16PtrFromString("GitMultiverse Vault Master Key")
	var outBlob windows.DataBlob
	if err := windows.CryptProtectData(&inBlob, desc, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return "", fmt.Errorf("DPAPI seal master key: %w", err)
	}
	defer func() {
		if outBlob.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
		}
	}()
	sealed := unsafe.Slice(outBlob.Data, outBlob.Size)
	return dpapiMasterKeyPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func unsealMasterKeyFromStorage(stored string) (string, bool, error) {
	trimmed := strings.TrimSpace(stored)
	if strings.HasPrefix(trimmed, dpapiMasterKeyPrefix) {
		b64 := strings.TrimPrefix(trimmed, dpapiMasterKeyPrefix)
		ciphertext, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(ciphertext) == 0 {
			return "", false, fmt.Errorf("corrupted DPAPI master key envelope")
		}
		inBlob := windows.DataBlob{
			Size: uint32(len(ciphertext)),
			Data: &ciphertext[0],
		}
		var outBlob windows.DataBlob
		if err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
			return "", false, fmt.Errorf("DPAPI unseal master key: %w", err)
		}
		defer func() {
			if outBlob.Data != nil {
				_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
			}
		}()
		plain := strings.TrimSpace(string(unsafe.Slice(outBlob.Data, outBlob.Size)))
		if len(plain) < 32 {
			return "", false, fmt.Errorf("unsealed master key too short")
		}
		return plain, false, nil
	}
	if len(trimmed) < 32 {
		return "", false, fmt.Errorf("stored device master key is invalid or corrupted")
	}
	return trimmed, true, nil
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
	return nil
}
