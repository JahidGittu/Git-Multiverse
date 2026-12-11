//go:build darwin || linux
// +build darwin linux

package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/installertui"
	"gorm.io/gorm"
)

func platformRunUninstaller() {
	if err := installertui.RunUninstaller(); err != nil {
		fmt.Fprintf(os.Stderr, "Uninstall error: %v\n", err)
		os.Exit(1)
	}
}

func platformRunInstaller(db *gorm.DB, embeddedBinaries embed.FS, version string) {
	tmpDir, err := os.MkdirTemp("", "gitm-setup-*")
	if err != nil {
		platformShowFatalError(fmt.Sprintf("Failed to prepare setup directory: %v", err))
		return
	}
	defer os.RemoveAll(tmpDir)

	for _, name := range platformCLIBinaryNames() {
		if data, err := embeddedBinaries.ReadFile("bin/" + name); err == nil {
			_ = os.WriteFile(filepath.Join(tmpDir, name), data, 0755)
		}
	}

	if err := installertui.RunInstaller(db, tmpDir, version); err != nil {
		platformShowFatalError(fmt.Sprintf("Setup failed: %v", err))
	}
}

func platformDefaultInstallDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "gitmultiverse")
}

func platformIsAlreadyInstalled() bool {
	base := platformDefaultInstallDir()
	if _, err := os.Stat(filepath.Join(base, "bin", "gitm")); err == nil {
		return true
	}
	if _, err := os.Stat("/usr/local/bin/gitm"); err == nil {
		return true
	}
	return false
}

func platformShouldAutoRunInstallerOnLaunch() bool {
	return false
}

func platformDesktopBinaryName() string {
	return "GitMultiverse"
}

func platformCLIBinaryNames() []string {
	return []string{"gitm", "gitmultiverse-server", "git-interceptor"}
}

func platformAddToPATH(dir string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	line := fmt.Sprintf("\nexport PATH=\"%s:$PATH\" # GitMultiverse\n", dir)
	for _, rc := range []string{".bashrc", ".zshrc", ".profile"} {
		rcPath := filepath.Join(home, rc)
		if _, err := os.Stat(rcPath); err != nil {
			continue
		}
		data, err := os.ReadFile(rcPath)
		if err != nil || strings.Contains(string(data), "# GitMultiverse") {
			continue
		}
		if f, err := os.OpenFile(rcPath, os.O_APPEND|os.O_WRONLY, 0644); err == nil {
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
	}
}

func platformCreateShortcuts(targetPath string) {
	if runtime.GOOS != "linux" {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	appsDir := filepath.Join(home, ".local", "share", "applications")
	_ = os.MkdirAll(appsDir, 0755)
	desktopEntry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=GitMultiverse
Comment=Multi-Account Git Identity & Transport Manager
Exec=%s
Terminal=false
Categories=Development;RevisionControl;
`, targetPath)
	_ = os.WriteFile(filepath.Join(appsDir, "gitmultiverse.desktop"), []byte(desktopEntry), 0644)
}

func platformInstallShellPrompt(_ string) {
	// Prompt hook snippet can be added cleanly via `gitm prompt --install bash|zsh`
}

func platformBroadcastEnvChange() {}

func platformFinalizeInstall(_, _, _, _ string) {}

func platformShowFatalError(msg string) {
	log.Print(msg)
	fmt.Fprintln(os.Stderr, msg)
}
