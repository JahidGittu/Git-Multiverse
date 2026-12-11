//go:build !windows

package services

import (
	"context"
	"os/exec"
)

// HiddenCmd creates a standard *exec.Cmd on non-Windows platforms.
func HiddenCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

// HiddenCmdCtx creates a context-aware *exec.Cmd on non-Windows platforms.
func HiddenCmdCtx(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
