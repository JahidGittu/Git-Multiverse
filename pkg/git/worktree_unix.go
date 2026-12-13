//go:build !windows

package git

import (
	"os"
	"os/exec"
)

// IsSymlinkOrJunction reports whether path is a filesystem symlink.
func IsSymlinkOrJunction(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink != 0
}

func hideWindow(_ *exec.Cmd) {}
