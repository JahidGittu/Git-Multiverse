package services

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/term"
)

// IsNonInteractiveEnv reports whether prompts/popups must be skipped (CI, headless scripts, or Git non-interactive flags).
func IsNonInteractiveEnv() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("GITM_NONINTERACTIVE")), "1") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("GITM_NONINTERACTIVE")), "true") {
		return true
	}
	if strings.TrimSpace(os.Getenv("GIT_TERMINAL_PROMPT")) == "0" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("GCM_INTERACTIVE")), "never") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("CI")), "true") ||
		strings.TrimSpace(os.Getenv("GITHUB_ACTIONS")) != "" {
		return true
	}
	return false
}

// IsCIEnv reports whether execution is inside an automated CI pipeline rather than
// a local developer terminal or local autonomous AI-agent shell.
func IsCIEnv() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("GITM_CI")), "1") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("CI")), "true") ||
		strings.TrimSpace(os.Getenv("GITHUB_ACTIONS")) != ""
}

// HasDisplaySession reports whether a desktop window server / GUI session is likely available.
func HasDisplaySession() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("GITM_HEADLESS")), "1") {
		return false
	}
	switch runtime.GOOS {
	case "windows":
		// Skip GUI popups inside incoming OpenSSH remote sessions without desktop station access.
		if os.Getenv("SSH_CONNECTION") != "" && os.Getenv("SESSIONNAME") == "" {
			return false
		}
		return os.Getenv("USERPROFILE") != "" || os.Getenv("LOCALAPPDATA") != ""
	case "darwin":
		return os.Getenv("SSH_CONNECTION") == ""
	default:
		return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	}
}

// OpenInteractiveTTY opens the controlling console/TTY directly without touching stdin/stdout credential pipes.
func OpenInteractiveTTY() (inFile *os.File, outFile *os.File, closeFn func(), err error) {
	noop := func() {}
	if IsNonInteractiveEnv() {
		return nil, nil, noop, errors.New("non-interactive environment")
	}

	if runtime.GOOS == "windows" {
		inF, inErr := os.OpenFile("CONIN$", os.O_RDWR, 0)
		if inErr != nil {
			return nil, nil, noop, inErr
		}
		outF, outErr := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
		if outErr != nil {
			_ = inF.Close()
			return nil, nil, noop, outErr
		}
		return inF, outF, func() {
			_ = inF.Close()
			_ = outF.Close()
		}, nil
	}

	tty, ttyErr := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if ttyErr != nil {
		return nil, nil, noop, ttyErr
	}
	return tty, tty, func() { _ = tty.Close() }, nil
}

// ReadTTYLine prints a label on outFile and reads one trimmed line from inFile.
func ReadTTYLine(inFile, outFile *os.File, label string) (string, error) {
	if inFile == nil || outFile == nil {
		return "", errors.New("interactive terminal unavailable")
	}
	if _, err := fmt.Fprint(outFile, label); err != nil {
		return "", err
	}
	reader := bufio.NewReader(inFile)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(strings.TrimRight(line, "\r\n")), nil
}

// ReadTTYSecret prints a label on outFile and reads a sensitive token/secret with echo disabled when supported.
func ReadTTYSecret(inFile, outFile *os.File, label string) (string, error) {
	if inFile == nil || outFile == nil {
		return "", errors.New("interactive terminal unavailable")
	}
	if _, err := fmt.Fprint(outFile, label); err != nil {
		return "", err
	}
	fd := int(inFile.Fd())
	if term.IsTerminal(fd) {
		raw, err := term.ReadPassword(fd)
		_, _ = fmt.Fprintln(outFile)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(raw)), nil
	}
	return ReadTTYLine(inFile, outFile, "")
}

// FindDesktopExecutable locates the installed or sibling GitMultiverse desktop binary.
func FindDesktopExecutable() string {
	exeName := "GitMultiverse"
	if runtime.GOOS == "windows" {
		exeName = "GitMultiverse.exe"
	}

	var candidates []string
	if self, err := os.Executable(); err == nil {
		dir := filepath.Dir(self)
		candidates = append(candidates,
			filepath.Join(dir, exeName),
			filepath.Join(filepath.Dir(dir), exeName),
		)
	}
	switch runtime.GOOS {
	case "windows":
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			candidates = append(candidates, filepath.Join(localApp, "GitMultiverse", exeName))
		}
		candidates = append(candidates, filepath.Join(`C:\Program Files\GitMultiverse`, exeName))
	case "darwin":
		candidates = append(candidates, "/Applications/GitMultiverse.app/Contents/MacOS/GitMultiverse")
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, filepath.Join(home, "Applications", "GitMultiverse.app", "Contents", "MacOS", "GitMultiverse"))
		}
	default:
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates,
				filepath.Join(home, ".local", "share", "gitmultiverse", exeName),
				filepath.Join(home, ".local", "bin", exeName),
			)
		}
		candidates = append(candidates, "/usr/local/bin/GitMultiverse")
	}

	for _, c := range candidates {
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	if lookedUp, err := exec.LookPath(exeName); err == nil {
		return lookedUp
	}
	return ""
}

// LaunchDesktopAuthPicker opens the compact GitMultiverse --auth-picker dialog when Git runs outside a TTY
// (e.g., VS Code Source Control or JetBrains Sync), using a lock file and 120s timeout to avoid popup storms.
func LaunchDesktopAuthPicker(repoDir, host string) error {
	if IsNonInteractiveEnv() || !HasDisplaySession() {
		return errors.New("GUI auth picker unavailable in headless/non-interactive session")
	}
	exe := FindDesktopExecutable()
	if exe == "" {
		return errors.New("GitMultiverse desktop executable not found")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")
	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		return err
	}
	lockPath := filepath.Join(cfgDir, ".auth-picker.lock")
	if st, statErr := os.Stat(lockPath); statErr == nil && time.Since(st.ModTime()) > 130*time.Second {
		_ = os.Remove(lockPath)
	}
	lf, lockErr := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if lockErr != nil {
		return errors.New("an authentication prompt is already open")
	}
	_ = lf.Close()
	defer func() { _ = os.Remove(lockPath) }()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	args := []string{"--auth-picker"}
	if strings.TrimSpace(repoDir) != "" {
		args = append(args, "--repo", repoDir)
	}
	if strings.TrimSpace(host) != "" {
		args = append(args, "--host", host)
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}

// LaunchDesktopWorkbench opens the main GitMultiverse Desktop Workbench, optionally focused on repoPath.
func LaunchDesktopWorkbench(repoPath string) error {
	exe := FindDesktopExecutable()
	if exe == "" {
		return errors.New("GitMultiverse desktop executable not found; launch it from Start Menu / Applications or reinstall")
	}
	args := []string{"--gui"}
	if strings.TrimSpace(repoPath) != "" {
		if abs, err := filepath.Abs(repoPath); err == nil {
			args = append(args, abs)
		}
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}
