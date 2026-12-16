//go:build windows

package services

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// ListAvailableScanDrives returns fixed and removable drive roots (e.g. C:\, D:\) on Windows,
// skipping optical/disconnected/network drives that can stall or pop OS media prompts.
func ListAvailableScanDrives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil || mask == 0 {
		return ResolveDefaultWorkspaceRoots()
	}
	var drives []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := fmt.Sprintf("%c:\\", 'A'+i)
		ptr, pErr := windows.UTF16PtrFromString(root)
		if pErr != nil {
			continue
		}
		dt := windows.GetDriveType(ptr)
		if dt != windows.DRIVE_FIXED && dt != windows.DRIVE_REMOVABLE {
			continue
		}
		if _, statErr := os.Stat(root); statErr != nil {
			continue
		}
		drives = append(drives, root)
	}
	if len(drives) == 0 {
		return ResolveDefaultWorkspaceRoots()
	}
	return drives
}
