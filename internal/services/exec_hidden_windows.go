//go:build windows

package services

import (
	"context"
	"os/exec"
	"syscall"
)

const createNoWindowFlag = 0x08000000

// HiddenCmd creates an *exec.Cmd that runs without opening a console window on Windows.
func HiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindowFlag}
	return cmd
}

// HiddenCmdCtx creates a context-aware *exec.Cmd that runs without opening a console window on Windows.
func HiddenCmdCtx(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindowFlag}
	return cmd
}
