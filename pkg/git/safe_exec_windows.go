//go:build windows

package git

import (
	"os/exec"
	"syscall"
)

const createNoWindowFlag = 0x08000000

func hideExecWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindowFlag}
}
