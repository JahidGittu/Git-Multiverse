package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Safe constructs a hardened git *exec.Cmd that disables local repository execution
// hooks (core.fsmonitor, core.hooksPath) and external transport helpers (protocol.ext.allow).
// It intentionally preserves core.sshCommand so legitimate push/fetch/clone operations work.
func Safe(dir string, args ...string) *exec.Cmd {
	full := buildSafeArgs(dir, false, args)
	cmd := exec.Command("git", full...)
	hideExecWindow(cmd)
	return cmd
}

// SafeContext is the context-aware counterpart to Safe.
func SafeContext(ctx context.Context, dir string, args ...string) *exec.Cmd {
	full := buildSafeArgs(dir, false, args)
	cmd := exec.CommandContext(ctx, "git", full...)
	hideExecWindow(cmd)
	return cmd
}

// SafeWithBinary runs a specific git binary with safe -c config overrides.
func SafeWithBinary(gitBin, dir string, args ...string) *exec.Cmd {
	if gitBin == "" {
		return Safe(dir, args...)
	}
	full := buildSafeArgs(dir, false, args)
	cmd := exec.Command(gitBin, full...)
	hideExecWindow(cmd)
	return cmd
}

// SafeContextWithBinary runs a specific git binary with context and safe -c overrides.
func SafeContextWithBinary(ctx context.Context, dir string, gitBin string, args ...string) *exec.Cmd {
	if gitBin == "" {
		return SafeContext(ctx, dir, args...)
	}
	full := buildSafeArgs(dir, false, args)
	cmd := exec.CommandContext(ctx, gitBin, full...)
	hideExecWindow(cmd)
	return cmd
}

// SafeReadOnly constructs a strictly non-executing, read-only git *exec.Cmd for inspecting
// potentially untrusted repositories. In addition to Safe's guards, it disables
// core.sshCommand, core.symlinks, and submodule recursion, and sets GIT_OPTIONAL_LOCKS=0
// and GIT_TERMINAL_PROMPT=0.
func SafeReadOnly(dir string, args ...string) *exec.Cmd {
	full := buildSafeArgs(dir, true, args)
	cmd := exec.Command("git", full...)
	hideExecWindow(cmd)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// SafeReadOnlyWithBinary constructs a strictly read-only command using gitBin.
func SafeReadOnlyWithBinary(gitBin, dir string, args ...string) *exec.Cmd {
	if gitBin == "" {
		return SafeReadOnly(dir, args...)
	}
	full := buildSafeArgs(dir, true, args)
	cmd := exec.Command(gitBin, full...)
	hideExecWindow(cmd)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// SafeReadOnlyContext is the context-aware counterpart to SafeReadOnly.
func SafeReadOnlyContext(ctx context.Context, dir string, args ...string) *exec.Cmd {
	full := buildSafeArgs(dir, true, args)
	cmd := exec.CommandContext(ctx, "git", full...)
	hideExecWindow(cmd)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	return cmd
}

func buildSafeArgs(dir string, readOnly bool, args []string) []string {
	full := make([]string, 0, len(args)+14)
	full = append(full,
		"-c", "core.fsmonitor=false",
		"-c", "core.hooksPath="+os.DevNull,
		"-c", "protocol.ext.allow=never",
		"-c", "gc.auto=0",
	)
	if readOnly {
		full = append(full,
			"-c", "core.sshCommand=false",
			"-c", "core.symlinks=false",
			"-c", "submodule.recurse=false",
		)
	}
	if dir != "" {
		cleanDir := strings.Map(func(r rune) rune {
			if r == 0 || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, filepath.Clean(dir))
		if strings.HasPrefix(cleanDir, "-") {
			cleanDir = "." + string(filepath.Separator) + cleanDir
		}
		if cleanDir != "" {
			full = append(full, "-C", cleanDir)
		}
	}
	full = append(full, args...)
	return full
}
