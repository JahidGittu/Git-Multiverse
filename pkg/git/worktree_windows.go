//go:build windows

package git

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	ioReparseTagMountPoint  = 0xA0000003
	ioReparseTagSymlink     = 0xA000000C
	ioReparseTagLXSymlink   = 0xA000001D // WSL2 symlink
	ioReparseTagCloudMask   = 0x0000F000
	ioReparseTagCloudPrefix = 0x90000000 // OneDrive / Cloud Files placeholders (0x9000*01A)
)

// IsSymlinkOrJunction detects symlinks, WSL symlinks, and NTFS directory junctions while
// allowing only OneDrive/Cloud Files placeholder tags (failing closed on unknown reparse points).
func IsSymlinkOrJunction(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	clean := strings.TrimRight(filepath.Clean(path), `\/`)
	p16, uErr := syscall.UTF16PtrFromString(clean)
	if uErr != nil {
		return true // fail closed on reparse point we cannot inspect
	}
	var fd syscall.Win32finddata
	h, fErr := syscall.FindFirstFile(p16, &fd)
	if fErr != nil {
		return true // fail closed when FindFirstFile cannot inspect a reparse point
	}
	_ = syscall.FindClose(h)
	tag := fd.Reserved0
	if tag == ioReparseTagMountPoint || tag == ioReparseTagSymlink || tag == ioReparseTagLXSymlink {
		return true
	}
	// Allowlist OneDrive / Windows Cloud Files reparse tags (0x9000001A, 0x9000101A, ..., 0x9000F01A)
	if (tag &^ ioReparseTagCloudMask) == (ioReparseTagCloudPrefix | 0x0000001A) {
		return false
	}
	// Fail closed on unrecognized reparse points
	return true
}
