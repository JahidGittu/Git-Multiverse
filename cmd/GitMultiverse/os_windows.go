//go:build windows
// +build windows

package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/gitmultiverse/gitmultiverse/internal/installer"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"golang.org/x/sys/windows/registry"
	"gorm.io/gorm"
)

func platformRunUninstaller() {
	installer.RunUninstaller()
}

func platformNeedsElevationForUninstall() bool {
	return installer.EnsureAdminElevationForUninstall()
}

func platformPerformUninstall(onProgress func(step, total, pct int, msg string)) ([]string, []string) {
	return installer.ExecuteFullUninstallStepwise(onProgress)
}

func platformFinalizeSelfUninstall(selfCleanupDirs []string) {
	installer.SchedulePostExitDirRemoval(selfCleanupDirs)
}

func platformRunInstaller(db *gorm.DB, embeddedBinaries embed.FS, version string) {
	installer.RunInstaller(db, embeddedBinaries, version)
}

func platformDefaultInstallDir() string {
	return installer.DefaultInstallDir()
}

func platformIsAlreadyInstalled() bool {
	if _, err := os.Stat(`C:\Program Files\GitMultiverse\GitMultiverse.exe`); err == nil {
		return true
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		if _, err := os.Stat(filepath.Join(localApp, "GitMultiverse", "GitMultiverse.exe")); err == nil {
			return true
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if _, err := os.Stat(filepath.Join(home, "AppData", "Local", "GitMultiverse", "GitMultiverse.exe")); err == nil {
			return true
		}
	}
	return false
}

// platformShouldAutoRunInstallerOnLaunch mirrors the single-file Windows installer UX:
// double-clicking GitMultiverse-Windows-*.exe in Downloads or bin\ starts the 5-step setup wizard,
// while running the installed GitMultiverse\GitMultiverse.exe opens the Desktop app directly.
func platformShouldAutoRunInstallerOnLaunch() bool {
	if !platformIsAlreadyInstalled() {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Dir(exe)
	dirBase := strings.ToLower(filepath.Base(dir))
	exeBase := strings.ToLower(filepath.Base(exe))
	if strings.HasPrefix(exeBase, "gitmultiverse-") || strings.Contains(exeBase, "setup") {
		return true
	}
	return dirBase == "bin" || dirBase != "gitmultiverse"
}

func platformDesktopBinaryName() string {
	return "GitMultiverse.exe"
}

func platformCLIBinaryNames() []string {
	return []string{"gitm.exe", "gitmultiverse-server.exe", "git-interceptor.exe"}
}

func platformAddToPATH(dir string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer func() { _ = k.Close() }()
	path, _, err := k.GetStringValue("Path")
	if err != nil {
		path = ""
	}
	if !strings.Contains(strings.ToLower(path), strings.ToLower(dir)) {
		newPath := dir + ";" + path
		_ = k.SetStringValue("Path", newPath)
	}
}

func platformCreateShortcuts(targetPath string) {
	home, _ := os.UserHomeDir()
	desktopDirs := []string{filepath.Join(home, "Desktop")}
	oneDriveDesktop := filepath.Join(home, "OneDrive", "Desktop")
	if info, err := os.Stat(oneDriveDesktop); err == nil && info.IsDir() {
		desktopDirs = append(desktopDirs, oneDriveDesktop)
	}
	for _, dir := range desktopDirs {
		shortcutPath := filepath.Join(dir, "GitMultiverse.lnk")
		psScript := fmt.Sprintf(`$W=New-Object -ComObject WScript.Shell;$S=$W.CreateShortcut("%s");$S.TargetPath="%s";$S.WorkingDirectory="%s";$S.Description="GitMultiverse";$S.Save()`, shortcutPath, targetPath, filepath.Dir(targetPath))
		_ = appRunNoWindow("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	}
}

func platformFinalizeInstall(targetDir, binDir, appPath, version string) {
	installer.CleanupStaleGitShim(binDir)
	installer.RegisterAddRemovePrograms(targetDir, appPath, version)
}

func appRunNoWindow(name string, args ...string) error {
	return services.HiddenCmd(name, args...).Run()
}

func platformInstallShellPrompt(binDir string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	marker := "# GitMultiverse prompt"
	oldPipe := "gitm prompt --install powershell | Invoke-Expression"
	safePipe := "(& gitm prompt --install powershell | Out-String) | Invoke-Expression"
	line := fmt.Sprintf("\n\n%s\n$env:PATH = \"%s;$env:PATH\"; %s\n", marker, binDir, safePipe)
	for _, subDir := range []string{"WindowsPowerShell", "PowerShell"} {
		profileDir := filepath.Join(home, "Documents", subDir)
		profilePath := filepath.Join(profileDir, "Microsoft.PowerShell_profile.ps1")
		if data, err := os.ReadFile(profilePath); err == nil {
			content := string(data)
			if strings.Contains(content, marker) {
				if strings.Contains(content, oldPipe) && !strings.Contains(content, safePipe) {
					updated := strings.ReplaceAll(content, oldPipe, safePipe)
					_ = os.WriteFile(profilePath, []byte(updated), 0644)
				}
				continue
			}
		}
		_ = os.MkdirAll(profileDir, 0755)
		if f, err := os.OpenFile(profilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
	}
}

func platformBroadcastEnvChange() {
	const (
		HWND_BROADCAST   = 0xFFFF
		WM_SETTINGCHANGE = 0x001A
		SMTO_ABORTIFHUNG = 0x0002
	)
	user32 := syscall.NewLazyDLL("user32.dll")
	sendMsg := user32.NewProc("SendMessageTimeoutW")
	env, _ := syscall.UTF16PtrFromString("Environment")
	_, _, _ = sendMsg.Call(HWND_BROADCAST, WM_SETTINGCHANGE, 0, uintptr(unsafe.Pointer(env)), SMTO_ABORTIFHUNG, 1000, 0)
}

func platformShowFatalError(msg string) {
	log.Print(msg)
	user32 := syscall.NewLazyDLL("user32.dll")
	msgBox := user32.NewProc("MessageBoxW")
	msgPtr, _ := syscall.UTF16PtrFromString(msg)
	titlePtr, _ := syscall.UTF16PtrFromString("GitMultiverse Error")
	_, _, _ = msgBox.Call(0, uintptr(unsafe.Pointer(msgPtr)), uintptr(unsafe.Pointer(titlePtr)), 0x10)
}
