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

const (
	dpapiMasterKeyPrefix   = "GMK-DPAPI:"
	dpapiMasterKeyPrefixV2 = "GMK-DPAPI-V2:"
)

var dpapiAppEntropyV2 = []byte("GitMultiverse-DPAPI-Entropy-v2")

func makeEntropyBlob() *windows.DataBlob {
	return &windows.DataBlob{
		Size: uint32(len(dpapiAppEntropyV2)),
		Data: &dpapiAppEntropyV2[0],
	}
}

func sealMasterKeyForStorage(rawHex string) (string, error) {
	trimmed := strings.TrimSpace(rawHex)
	raw := []byte(trimmed)
	defer zeroByteSlice(raw)
	if len(raw) == 0 {
		return "", fmt.Errorf("cannot seal empty master key")
	}
	inBlob := windows.DataBlob{
		Size: uint32(len(raw)),
		Data: &raw[0],
	}
	desc, _ := windows.UTF16PtrFromString("GitMultiverse Vault Master Key")
	var outBlob windows.DataBlob
	if err := windows.CryptProtectData(&inBlob, desc, makeEntropyBlob(), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return "", fmt.Errorf("DPAPI seal master key: %w", err)
	}
	defer func() {
		if outBlob.Data != nil {
			outSlice := unsafe.Slice(outBlob.Data, outBlob.Size)
			zeroByteSlice(outSlice)
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
		}
	}()
	sealed := unsafe.Slice(outBlob.Data, outBlob.Size)
	return dpapiMasterKeyPrefixV2 + base64.StdEncoding.EncodeToString(sealed), nil
}

func unsealMasterKeyFromStorage(stored string) (string, bool, error) {
	trimmed := strings.TrimSpace(stored)
	if strings.HasPrefix(trimmed, dpapiMasterKeyPrefixV2) {
		plain, err := dpapiUnprotect(strings.TrimPrefix(trimmed, dpapiMasterKeyPrefixV2), makeEntropyBlob())
		if err != nil {
			return "", false, err
		}
		return plain, false, nil
	}
	if strings.HasPrefix(trimmed, dpapiMasterKeyPrefix) {
		plain, err := dpapiUnprotect(strings.TrimPrefix(trimmed, dpapiMasterKeyPrefix), nil)
		if err != nil {
			return "", false, err
		}
		// Migrate legacy nil-entropy V1 envelope to entropy-bound V2 automatically
		return plain, true, nil
	}
	if len(trimmed) < 32 {
		return "", false, fmt.Errorf("stored device master key is invalid or corrupted")
	}
	return trimmed, true, nil
}

func dpapiUnprotect(b64 string, entropy *windows.DataBlob) (string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(ciphertext) == 0 {
		return "", fmt.Errorf("corrupted DPAPI master key envelope")
	}
	inBlob := windows.DataBlob{
		Size: uint32(len(ciphertext)),
		Data: &ciphertext[0],
	}
	var outBlob windows.DataBlob
	if err := windows.CryptUnprotectData(&inBlob, nil, entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return "", fmt.Errorf("DPAPI unseal master key: %w", err)
	}
	defer func() {
		if outBlob.Data != nil {
			outSlice := unsafe.Slice(outBlob.Data, outBlob.Size)
			zeroByteSlice(outSlice)
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
		}
	}()
	plainBytes := make([]byte, outBlob.Size)
	copy(plainBytes, unsafe.Slice(outBlob.Data, outBlob.Size))
	plain := strings.TrimSpace(string(plainBytes))
	zeroByteSlice(plainBytes)
	if len(plain) < 32 {
		return "", fmt.Errorf("unsealed master key too short")
	}
	return plain, nil
}

// restrictWindowsOwnerOnlyDACL locks a sensitive file to the current user SID (owner-only NTFS DACL).
func restrictWindowsOwnerOnlyDACL(path string) {
	tok := windows.GetCurrentProcessToken()
	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return
	}
	ea := []windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.SET_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(tu.User.Sid),
		},
	}}
	acl, err := windows.ACLFromEntries(ea, nil)
	if err != nil || acl == nil {
		return
	}
	_ = windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil,
	)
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
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	restrictWindowsOwnerOnlyDACL(path)
	return nil
}
