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
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/installertui"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"gorm.io/gorm"
)

func platformRunUninstaller() {
	if err := installertui.RunUninstaller(); err != nil {
		fmt.Fprintf(os.Stderr, "Uninstall error: %v\n", err)
		os.Exit(1)
	}
}

func platformNeedsElevationForUninstall() bool {
	return false
}

func platformPerformUninstall(onProgress func(step, total, pct int, msg string)) ([]string, []string) {
	return platformPerformUninstallWithOptions(false, onProgress)
}

func platformPerformUninstallWithOptions(keepVault bool, onProgress func(step, total, pct int, msg string)) ([]string, []string) {
	const total = 4
	report := func(step, pct int, msg string) {
		if onProgress != nil {
			onProgress(step, total, pct, msg)
		}
	}
	report(1, 20, "Cleaning Git hooks, credential helpers & SSH aliases...")
	res := services.CleanupGitMultiverseArtifactsWithOptions(keepVault)
	remaining := append([]string{}, res.RemainingPaths...)

	report(2, 55, "Removing PATH entries from shell rc files...")
	installDir := platformDefaultInstallDir()
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if _, mErr := os.Stat(filepath.Join(exeDir, ".gitmultiverse-installed")); mErr == nil {
			installDir = exeDir
		} else if _, bErr := os.Stat(filepath.Join(exeDir, "bin", "gitm")); bErr == nil {
			installDir = exeDir
		}
	}
	binDir := filepath.Join(installDir, "bin")
	if home, err := os.UserHomeDir(); err == nil {
		for _, rc := range []string{".bashrc", ".zshrc", ".profile", ".bash_profile"} {
			rcPath := filepath.Join(home, rc)
			data, rErr := os.ReadFile(rcPath)
			if rErr != nil || !strings.Contains(string(data), binDir) {
				continue
			}
			var kept []string
			for _, ln := range strings.Split(string(data), "\n") {
				if strings.Contains(ln, "# GitMultiverse") || strings.Contains(ln, binDir) {
					continue
				}
				kept = append(kept, ln)
			}
			_ = os.WriteFile(rcPath, []byte(strings.Join(kept, "\n")), 0644)
		}
		_ = os.Remove(filepath.Join(home, ".local", "share", "applications", "gitmultiverse.desktop"))
		_ = os.Remove(filepath.Join(home, ".local", "share", "icons", "hicolor", "256x256", "apps", "gitmultiverse.png"))
	}

	report(3, 85, "Removing application install directory...")
	if _, err := os.Stat(installDir); err == nil {
		if rmErr := os.RemoveAll(installDir); rmErr != nil {
			remaining = append(remaining, installDir)
		}
	}
	report(4, 100, "Uninstall complete.")
	return remaining, nil
}

func platformFinalizeSelfUninstall(_ []string) {}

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
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if _, mErr := os.Stat(filepath.Join(dir, ".gitmultiverse-installed")); mErr == nil {
			return true
		}
		if _, bErr := os.Stat(filepath.Join(dir, "bin", "gitm")); bErr == nil {
			return true
		}
	}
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
	return []string{"gitm", "git-interceptor"}
}

func platformAddToPATH(dir string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	line := fmt.Sprintf("\nexport PATH=\"%s:$PATH\" # GitMultiverse\n", dir)
	for i, rc := range []string{".bashrc", ".zshrc", ".profile"} {
		rcPath := filepath.Join(home, rc)
		_, statErr := os.Stat(rcPath)
		if statErr != nil {
			// Ensure macOS default shell (~/.zshrc) picks up gitm even on a fresh user profile.
			if !(runtime.GOOS == "darwin" && i == 1) {
				continue
			}
		} else {
			data, err := os.ReadFile(rcPath)
			if err != nil || strings.Contains(string(data), "# GitMultiverse") || strings.Contains(string(data), dir) {
				continue
			}
		}
		if f, err := os.OpenFile(rcPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); err == nil {
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
	}
	fishConf := filepath.Join(home, ".config", "fish", "config.fish")
	if data, err := os.ReadFile(fishConf); err == nil && !strings.Contains(string(data), dir) {
		fishLine := fmt.Sprintf("\nfish_add_path -p \"%s\" # GitMultiverse\n", dir)
		if f, err := os.OpenFile(fishConf, os.O_APPEND|os.O_WRONLY, 0644); err == nil {
			_, _ = f.WriteString(fishLine)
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
	iconName := "gitmultiverse"
	if len(appIconPNG) > 0 {
		iconDir := filepath.Join(home, ".local", "share", "icons", "hicolor", "256x256", "apps")
		if mkErr := os.MkdirAll(iconDir, 0755); mkErr == nil {
			iconFile := filepath.Join(iconDir, "gitmultiverse.png")
			if wErr := os.WriteFile(iconFile, appIconPNG, 0644); wErr == nil {
				iconName = iconFile
			}
		}
	}
	quotedExec := strings.ReplaceAll(strings.ReplaceAll(targetPath, `\`, `\\`), `"`, `\"`)
	desktopEntry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=GitMultiverse
Comment=Multi-Account Git Identity & Transport Manager
Exec="%s"
Icon=%s
Terminal=false
Categories=Development;RevisionControl;
`, quotedExec, iconName)
	_ = os.WriteFile(filepath.Join(appsDir, "gitmultiverse.desktop"), []byte(desktopEntry), 0644)
}

func platformBroadcastEnvChange() {}

func platformApplyWindowIcon(_ string) {}

func platformFinalizeInstall(targetDir, _, _, version string) {
	if targetDir != "" {
		if version == "" {
			version = "3.0.13"
		}
		_ = os.WriteFile(filepath.Join(targetDir, ".gitmultiverse-installed"), []byte("version="+version+"\n"), 0644)
	}
}

func platformBringWindowToFront(_ string) {}

func platformWaitForProcessExit(_ int, _ time.Duration) {}

func platformShowFatalError(msg string) {
	log.Print(msg)
	fmt.Fprintln(os.Stderr, msg)
	switch runtime.GOOS {
	case "darwin":
		esc := strings.ReplaceAll(strings.ReplaceAll(msg, `\`, `\\`), `"`, `\"`)
		_ = services.HiddenCmd("osascript", "-e", fmt.Sprintf(`display alert "GitMultiverse Error" message "%s" as critical`, esc)).Run()
	case "linux":
		if _, err := os.Stat("/usr/bin/zenity"); err == nil {
			_ = services.HiddenCmd("zenity", "--error", "--title=GitMultiverse Error", "--text="+msg).Run()
		}
	}
}
