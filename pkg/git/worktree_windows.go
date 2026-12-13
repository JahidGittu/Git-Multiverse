//go:build windows

package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	ioReparseTagMountPoint = 0xA0000003
	ioReparseTagSymlink    = 0xA000000C
)

// IsSymlinkOrJunction detects symlinks and NTFS directory junctions without blocking
// OneDrive cloud placeholder tags.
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
		return false
	}
	var fd syscall.Win32finddata
	h, fErr := syscall.FindFirstFile(p16, &fd)
	if fErr != nil {
		return false
	}
	_ = syscall.FindClose(h)
	return fd.Reserved0 == ioReparseTagMountPoint || fd.Reserved0 == ioReparseTagSymlink
}

func hideWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
}
