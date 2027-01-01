//go:build windows
// +build windows

package main

import (
	"embed"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/JahidGittu/Git-Multiverse/internal/installer"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"gorm.io/gorm"
)

func platformWaitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		time.Sleep(600 * time.Millisecond)
		return
	}
	defer func() { _ = windows.CloseHandle(h) }()
	ms := uint32(timeout.Milliseconds())
	_, _ = windows.WaitForSingleObject(h, ms)
}

func platformRunUninstaller() {
	installer.RunUninstaller()
}

func platformNeedsElevationForUninstall() bool {
	return installer.EnsureAdminElevationForUninstall()
}

func platformPerformUninstallWithOptions(keepVault bool, onProgress func(step, total, pct int, msg string)) ([]string, []string) {
	return installer.ExecuteFullUninstallStepwiseWithOptions(keepVault, onProgress)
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
	// Marker and adjacent bin\ take precedence so an installed copy never re-opens setup.
	if _, mErr := os.Stat(filepath.Join(dir, installer.InstallMarkerFile)); mErr == nil {
		return false
	}
	if _, bErr := os.Stat(filepath.Join(dir, "bin", "gitm.exe")); bErr == nil {
		return false
	}
	if strings.HasPrefix(exeBase, "gitmultiverse-") || strings.Contains(exeBase, "setup") {
		return true
	}
	if dirBase == "bin" || dirBase == "dist" || dirBase == "build" {
		return true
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
	return []string{"gitm.exe", "git-interceptor.exe"}
}

func platformAddToPATH(dir string) {
	_ = installer.AddDirToRegistryPATH(dir)
}

func windowsDesktopCandidates() []string {
	seen := make(map[string]bool)
	var dirs []string
	add := func(d string) {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" {
			return
		}
		clean := filepath.Clean(trimmed)
		key := strings.ToLower(clean)
		if !seen[key] {
			seen[key] = true
			dirs = append(dirs, clean)
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		if val, _, rErr := k.GetStringValue("Desktop"); rErr == nil && val != "" {
			if exp, eErr := registry.ExpandString(val); eErr == nil && exp != "" {
				add(exp)
			} else {
				add(os.ExpandEnv(val))
			}
		}
		_ = k.Close()
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, "Desktop"))
		oneDriveDesktop := filepath.Join(home, "OneDrive", "Desktop")
		if info, err := os.Stat(oneDriveDesktop); err == nil && info.IsDir() {
			add(oneDriveDesktop)
		}
	}
	return dirs
}

func systemPowerShellExe() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		p := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "powershell.exe"
}

func encodePowerShellUTF16(script string) string {
	u16 := utf16.Encode([]rune(script))
	raw := make([]byte, len(u16)*2)
	for i, v := range u16 {
		raw[i*2] = byte(v)
		raw[i*2+1] = byte(v >> 8)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func platformCreateShortcuts(targetPath string) {
	psExe := systemPowerShellExe()
	for _, dir := range windowsDesktopCandidates() {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		shortcutPath := filepath.Join(dir, "GitMultiverse.lnk")
		esc := func(s string) string { return strings.ReplaceAll(s, "'", "''") }
		psScript := fmt.Sprintf(`$W=New-Object -ComObject WScript.Shell;$S=$W.CreateShortcut('%s');$S.TargetPath='%s';$S.IconLocation='%s,0';$S.WorkingDirectory='%s';$S.Description='GitMultiverse';$S.Save()`,
			esc(shortcutPath), esc(targetPath), esc(targetPath), esc(filepath.Dir(targetPath)))
		encoded := encodePowerShellUTF16(psScript)
		_ = appRunNoWindow(psExe, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encoded)
	}
}

func platformFinalizeInstall(targetDir, binDir, appPath, version string) {
	_ = installer.WriteInstallMarker(targetDir, version)
	installer.CleanupStaleGitShim(binDir)
	installer.RegisterAddRemovePrograms(targetDir, appPath, version)
	platformNotifyShellIcons()
}

func platformNotifyShellIcons() {
	const (
		shcneAssocChanged = 0x08000000
		shcnfIdList       = 0x0000
	)
	shell32 := syscall.NewLazyDLL("shell32.dll")
	shChangeNotify := shell32.NewProc("SHChangeNotify")
	_, _, _ = shChangeNotify.Call(shcneAssocChanged, shcnfIdList, 0, 0)
}

// platformApplyWindowIcon explicitly binds both ICON_SMALL (16px) and ICON_BIG (48px)
// from embedded RT_GROUP_ICON ID=3 (Wails AppIconID) onto the live HWND so Windows
// Taskbar, Alt-Tab, and window chrome always display the crisp embedded brand icon.
func platformApplyWindowIcon(title string) {
	const (
		appIconResourceID = 3
		imageIcon         = 1
		wmSetIcon         = 0x0080
		iconSmall         = 0
		iconBig           = 1
		lrShared          = 0x00008000
	)
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	user32 := syscall.NewLazyDLL("user32.dll")
	getModuleHandle := kernel32.NewProc("GetModuleHandleW")
	findWindow := user32.NewProc("FindWindowW")
	loadImage := user32.NewProc("LoadImageW")
	sendMessage := user32.NewProc("SendMessageW")

	tPtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(tPtr)))
	if hwnd == 0 {
		return
	}
	hInst, _, _ := getModuleHandle.Call(0)
	if hInst == 0 {
		return
	}
	if hSmall, _, _ := loadImage.Call(hInst, appIconResourceID, imageIcon, 16, 16, lrShared); hSmall != 0 {
		_, _, _ = sendMessage.Call(hwnd, wmSetIcon, iconSmall, hSmall)
	}
	if hBig, _, _ := loadImage.Call(hInst, appIconResourceID, imageIcon, 48, 48, lrShared); hBig != 0 {
		_, _, _ = sendMessage.Call(hwnd, wmSetIcon, iconBig, hBig)
	}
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

func platformBringWindowToFront(title string) {
	const swRestore = 9
	user32 := syscall.NewLazyDLL("user32.dll")
	findWindow := user32.NewProc("FindWindowW")
	isIconic := user32.NewProc("IsIconic")
	showWindow := user32.NewProc("ShowWindow")
	setForeground := user32.NewProc("SetForegroundWindow")
	tPtr, _ := syscall.UTF16PtrFromString(title)
	hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(tPtr)))
	if hwnd != 0 {
		if iconic, _, _ := isIconic.Call(hwnd); iconic != 0 {
			_, _, _ = showWindow.Call(hwnd, swRestore)
		}
		_, _, _ = setForeground.Call(hwnd)
	}
}
