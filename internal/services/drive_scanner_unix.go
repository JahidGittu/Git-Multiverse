//go:build !windows

package services

import (
	"os"
	"path/filepath"
	"strings"
)

// ListAvailableScanDrives returns accessible home and mounted external volume roots on macOS/Linux.
func ListAvailableScanDrives() []string {
	var roots []string
	seen := make(map[string]bool)
	add := func(dir string) {
		clean := filepath.Clean(dir)
		if seen[clean] {
			return
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[clean] = true
			roots = append(roots, clean)
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(home)
	}
	for _, base := range []string{"/Volumes", "/mnt", "/media"} {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			full := filepath.Join(base, ent.Name())
			if fi, lErr := os.Lstat(full); lErr == nil && fi.Mode()&os.ModeSymlink != 0 {
				continue
			}
			add(full)
		}
	}
	if len(roots) == 0 {
		return ResolveDefaultWorkspaceRoots()
	}
	return roots
}
