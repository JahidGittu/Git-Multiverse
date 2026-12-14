//go:build !windows

package git

import "os/exec"

func hideExecWindow(_ *exec.Cmd) {}
