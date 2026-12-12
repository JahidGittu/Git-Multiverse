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
	return installer.FindInstalledLocation() != ""
}

// platformShouldAutoRunInstallerOnLaunch mirrors the single-file Windows installer UX:
// double-clicking GitMultiverse-Windows-*.exe in Downloads or bin\ starts the 5-step setup wizard,
// while running any installed GitMultiverse executable opens the Desktop app directly.
func platformShouldAutoRunInstallerOnLaunch() bool {
	exe, err := os.Executable()
	if err != nil {
		return !platformIsAlreadyInstalled()
	}
	dir := filepath.Dir(exe)
	dirBase := strings.ToLower(filepath.Base(dir))
	exeBase := strings.ToLower(filepath.Base(exe))
	if strings.HasPrefix(exeBase, "gitmultiverse-") || strings.Contains(exeBase, "setup") {
		return true
	}
	if dirBase == "bin" || dirBase == "dist" || dirBase == "build" {
		return true
	}
	if _, mErr := os.Stat(filepath.Join(dir, installer.InstallMarkerFile)); mErr == nil {
		return false
	}
	if _, bErr := os.Stat(filepath.Join(dir, "bin", "gitm.exe")); bErr == nil {
		return false
	}
	if !platformIsAlreadyInstalled() {
		return true
	}
	return dirBase != "gitmultiverse"
}

func platformDesktopBinaryName() string {
	return "GitMultiverse.exe"
}

func platformCLIBinaryNames() []string {
	return []string{"gitm.exe", "gitmultiverse-server.exe", "git-interceptor.exe"}
}

func platformAddToPATH(dir string) {
	_ = installer.AddDirToRegistryPATH(dir)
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
		esc := func(s string) string { return strings.ReplaceAll(s, "'", "''") }
		psScript := fmt.Sprintf(`$W=New-Object -ComObject WScript.Shell;$S=$W.CreateShortcut('%s');$S.TargetPath='%s';$S.WorkingDirectory='%s';$S.Description='GitMultiverse';$S.Save()`,
			esc(shortcutPath), esc(targetPath), esc(filepath.Dir(targetPath)))
		_ = appRunNoWindow("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	}
}

func platformFinalizeInstall(targetDir, binDir, appPath, version string) {
	_ = installer.WriteInstallMarker(targetDir, version)
	installer.CleanupStaleGitShim(binDir)
	installer.RegisterAddRemovePrograms(targetDir, appPath, version)
}

func appRunNoWindow(name string, args ...string) error {
	return services.HiddenCmd(name, args...).Run()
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
