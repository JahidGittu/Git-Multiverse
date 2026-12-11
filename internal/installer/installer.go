//go:build windows
// +build windows

package installer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"embed"
	"syscall"

	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"gorm.io/gorm"
)

// License text
const licenseText = `GitMultiverse License Agreement

Copyright (c) 2024 GitMultiverse Team

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED.

By clicking "I Agree", you accept the terms of this license agreement.`

// runNoWindow runs a command without showing a console/PowerShell window.
func runNoWindow(name string, args ...string) error {
	return services.HiddenCmd(name, args...).Run()
}

// Wizard size: all install/uninstall steps use the same dimensions.
const wizardWidth, wizardHeight = 600, 500

// centerFormOnScreen centers a form (dialog or main window) on the primary screen.
func centerFormOnScreen(form walk.Form) {
	bounds := form.BoundsPixels()
	sw := int(win.GetSystemMetrics(win.SM_CXSCREEN))
	sh := int(win.GetSystemMetrics(win.SM_CYSCREEN))
	x := (sw - bounds.Width) / 2
	y := (sh - bounds.Height) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	form.SetBoundsPixels(walk.Rectangle{X: x, Y: y, Width: bounds.Width, Height: bounds.Height})
}

// DefaultInstallDir chooses Program Files when running with write access,
// otherwise user-space %LOCALAPPDATA%\GitMultiverse (no UAC elevation needed).
func DefaultInstallDir() string {
	pfDir := `C:\Program Files\GitMultiverse`
	if testDirWritable(pfDir) {
		return pfDir
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		return filepath.Join(localApp, "GitMultiverse")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "AppData", "Local", "GitMultiverse")
}

func testDirWritable(dir string) bool {
	probeDir := dir
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		probeDir = filepath.Dir(dir)
	}
	tmp, err := os.CreateTemp(probeDir, ".gmv-perm-*")
	if err != nil {
		return false
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	return true
}

// RunInstaller runs the installation wizard (standalone or first-run).
func RunInstaller(db *gorm.DB, embeddedBinaries embed.FS, version string) {
	targetDir := DefaultInstallDir()

	// Step 1: Welcome
	if showWelcomeDialog() != 1 {
		return
	}

	// Step 2: License
	if result, accepted := showLicenseDialog(); result != 1 || !accepted {
		return
	}

	// Step 3: Import & Settings
	if showImportDialog(db) != 1 {
		return
	}

	// Step 4: Installation Progress
	showInstallingDialog(targetDir, embeddedBinaries, version)

	// Step 5: Finish
	if showCompleteDialog() == 1 {
		// Launch the professional GUI (detached, so it survives installer exit)
		targetPath := filepath.Join(targetDir, "GitMultiverse.exe")
		launchInstalledApp(targetPath, targetDir)
	}
}

// getInstallDirFromExe returns the install dir when running from installed location.
func getInstallDirFromExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	// When installed: exe is .../GitMultiverse/GitMultiverse.exe, parent dir is install root
	if filepath.Base(dir) == "GitMultiverse" {
		return dir
	}
	return ""
}

// RegisterAddRemovePrograms adds GitMultiverse to Control Panel (Settings > Apps) for easy uninstall.
// Writes HKCU for user-space installs and HKLM when elevated.
func RegisterAddRemovePrograms(installDir, exePath, version string) {
	if version == "" {
		version = "2.0.0"
	}
	keyPath := `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\GitMultiverse`
	rootKey := registry.CURRENT_USER
	if strings.HasPrefix(strings.ToLower(installDir), `c:\program files`) {
		rootKey = registry.LOCAL_MACHINE
	}
	k, _, err := registry.CreateKey(rootKey, keyPath, registry.WRITE)
	if err != nil && rootKey == registry.LOCAL_MACHINE {
		k, _, err = registry.CreateKey(registry.CURRENT_USER, keyPath, registry.WRITE)
	}
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.SetStringValue("DisplayName", "GitMultiverse")
	_ = k.SetStringValue("UninstallString", fmt.Sprintf(`"%s" --uninstall`, exePath))
	_ = k.SetStringValue("InstallLocation", installDir)
	_ = k.SetStringValue("DisplayVersion", version)
	_ = k.SetStringValue("Publisher", "GitMultiverse Team")
	_ = k.SetStringValue("DisplayIcon", exePath)
	_ = k.SetDWordValue("NoModify", 1)
	_ = k.SetDWordValue("NoRepair", 1)
	_ = k.SetDWordValue("EstimatedSize", 45000)
	_ = k.SetStringValue("InstallDate", time.Now().Format("20060102"))
}

// removeAddRemoveProgramsEntry removes the Control Panel entry (HKCU, HKLM, WOW6432Node).
func removeAddRemoveProgramsEntry() {
	_ = registry.DeleteKey(registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\GitMultiverse`)
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\GitMultiverse`)
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\GitMultiverse`)
}

// launchInstalledApp starts the installed app with correct working directory.
// Direct exec (no cmd/start) avoids path parsing issues with "Program Files".
func launchInstalledApp(exePath, workDir string) {
	cmd := exec.Command(exePath)
	cmd.Dir = workDir
	_ = cmd.Start()
}

// showWelcomeDialog shows the welcome screen (light theme)
func showWelcomeDialog() int {
	var dlg *walk.Dialog

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 1/5: Welcome",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 40, Right: 40, Top: 40, Bottom: 30}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Welcome to GitMultiverse",
				Font:      declarative.Font{PointSize: 22, Bold: true},
				TextColor: walk.RGB(0, 51, 153),
			},
			declarative.VSpacer{Size: 20},
			declarative.Label{
				Text:      "The Ultimate Multi-Git Account Manager",
				Font:      declarative.Font{PointSize: 13},
				TextColor: walk.RGB(64, 64, 64),
			},
			declarative.VSpacer{Size: 40},
			declarative.Label{
				Text: "This wizard will guide you through the installation.\n\n" +
					"• Step 1: Welcome\n" +
					"• Step 2: License Agreement\n" +
					"• Step 3: Import existing Git accounts\n" +
					"• Step 4: Installation progress\n" +
					"• Step 5: Finish and launch",
				TextColor: walk.RGB(80, 80, 80),
			},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{
						Text: "Cancel",
						OnClicked: func() {
							dlg.Close(0)
						},
					},
					declarative.PushButton{
						Text:    "Next >",
						MinSize: declarative.Size{Width: 120, Height: 40},
						OnClicked: func() {
							dlg.Close(1)
						},
					},
				},
			},
		},
	}.Create(nil)); err != nil {
		return 0
	}
	centerFormOnScreen(dlg)
	return dlg.Run()
}

// showLicenseDialog shows the license agreement (light theme)
func showLicenseDialog() (int, bool) {
	var dlg *walk.Dialog
	var accepted bool

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 2/5: License Agreement",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 30, Right: 30, Top: 30, Bottom: 25}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "License Agreement",
				Font:      declarative.Font{PointSize: 18, Bold: true},
				TextColor: walk.RGB(0, 0, 0),
			},
			declarative.VSpacer{Size: 20},
			declarative.TextEdit{
				MinSize:  declarative.Size{Height: 280},
				ReadOnly: true,
				Text:    licenseText,
			},
			declarative.VSpacer{Size: 15},
			declarative.CheckBox{
				Text: "I accept the terms of the license agreement",
				OnCheckedChanged: func() {
					accepted = !accepted
				},
			},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{
						Text: "Cancel",
						OnClicked: func() {
							dlg.Close(0)
						},
					},
					declarative.PushButton{
						Text:    "Next >",
						MinSize: declarative.Size{Width: 120, Height: 40},
						OnClicked: func() {
							if !accepted {
								walk.MsgBox(dlg, "License", "You must accept the license agreement to continue.", walk.MsgBoxIconWarning)
								return
							}
							dlg.Close(1)
						},
					},
				},
			},
		},
	}.Create(nil)); err != nil {
		return 0, false
	}
	centerFormOnScreen(dlg)
	return dlg.Run(), accepted
}

func showImportDialog(db *gorm.DB) int {
	var dlg *walk.Dialog
	result := 0
	var accountsLabel *walk.Label

	// Get Guest User ID
	userRepo := repository.NewUserRepository(db)
	user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	userID := user.ID

	err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 3/5: Discovery",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 35, Right: 35, Top: 35, Bottom: 25}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Import Existing Git Accounts",
				Font:      declarative.Font{PointSize: 18, Bold: true},
				TextColor: walk.RGB(0, 0, 0),
			},
			declarative.VSpacer{Size: 20},
			declarative.Label{
				Text:      "Scanning your system for Git identities to import...",
				TextColor: walk.RGB(80, 80, 80),
			},
			declarative.VSpacer{Size: 15},
			declarative.Label{
				AssignTo:  &accountsLabel,
				Text:      "Initializing...",
				Font:      declarative.Font{PointSize: 10, Italic: true},
				TextColor: walk.RGB(80, 80, 80),
			},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{
						Text: "Back",
						OnClicked: func() {
							dlg.Close(0)
						},
					},
					declarative.PushButton{
						Text:    "Next >",
						MinSize: declarative.Size{Width: 120, Height: 40},
						OnClicked: func() {
							// Persist discovered accounts (deduplicated by email)
							accRepo := repository.NewAccountRepository(db)
							existingList, _ := accRepo.FindByUserID(context.Background(), userID)
							existingEmails := make(map[string]bool)
							for _, ex := range existingList {
								existingEmails[strings.ToLower(ex.Email)] = true
							}
							accounts, _ := services.ImportGitAccounts(userID)
							for _, acc := range accounts {
								if acc.Email != "" && existingEmails[strings.ToLower(acc.Email)] {
									continue
								}
								_ = accRepo.Create(context.Background(), &acc)
							}
							result = 1
							dlg.Close(1)
						},
					},
				},
			},
		},
	}.Create(nil))

	if err == nil {
		centerFormOnScreen(dlg)
		go func() {
			time.Sleep(100 * time.Millisecond) // Wait for UI to settle
			accounts, _ := services.ImportGitAccounts(userID)
			dlg.Synchronize(func() {
				if len(accounts) == 0 {
					accountsLabel.SetText("No active Git identities detected. You can manually secure them in the Dashboard.")
				} else {
					text := fmt.Sprintf("Success! Detected %d active identities:\n\n", len(accounts))
					for _, acc := range accounts {
						text += fmt.Sprintf("✓ %s (%s)\n", acc.Username, acc.Email)
					}
					accountsLabel.SetText(text)
					accountsLabel.SetTextColor(walk.RGB(0, 0, 0))
				}
			})
		}()
		dlg.Run()
	}

	return result
}

// CleanupStaleGitShim removes legacy GitMultiverse git.exe wrapper shims from binDir
// and legacy install directories (when writable) so system git.exe is never shadowed.
func CleanupStaleGitShim(binDir string) {
	if binDir != "" {
		_ = os.Remove(filepath.Join(binDir, "git.exe"))
	}
	legacyExe := `C:\Program Files\GitMultiverse\bin\git.exe`
	if info, err := os.Stat(legacyExe); err == nil && !info.IsDir() {
		_ = os.Remove(legacyExe)
	}
}

func showInstallingDialog(targetDir string, embeddedBinaries embed.FS, version string) {
	var dlg *walk.Dialog
	var progress *walk.ProgressBar
	var status *walk.Label

	declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 4/5: Installing",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 40, Right: 40, Top: 40}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Installing GitMultiverse",
				Font:      declarative.Font{PointSize: 16, Bold: true},
				TextColor: walk.RGB(0, 0, 0),
			},
			declarative.VSpacer{Size: 30},
			declarative.ProgressBar{
				AssignTo: &progress,
				MaxValue: 100,
			},
			declarative.VSpacer{Size: 15},
			declarative.Label{
				AssignTo:  &status,
				Text:      "Initializing...",
				TextColor: walk.RGB(80, 80, 80),
			},
		},
	}.Create(nil)

	centerFormOnScreen(dlg)
	dlg.Show()

	go func() {
		update := func(msg string, pct int) {
			dlg.Synchronize(func() {
				status.SetText(msg)
				progress.SetValue(pct)
			})
		}
		update("Creating directories...", 10)
		os.MkdirAll(targetDir, 0755)
		binDir := filepath.Join(targetDir, "bin")
		os.MkdirAll(binDir, 0755)
		time.Sleep(800 * time.Millisecond)

		update("Installing CLI and tools...", 30)

		appPath := filepath.Join(targetDir, "GitMultiverse.exe")
		cliPath := filepath.Join(binDir, "gitm.exe")
		serverPath := filepath.Join(binDir, "gitmultiverse-server.exe")
		interceptorPath := filepath.Join(binDir, "git-interceptor.exe")

		// Extract all binaries from embedded FS (do NOT hijack git.exe by default)
		CleanupStaleGitShim(binDir)
		_ = restoreBinary(embeddedBinaries, "bin/gitm.exe", cliPath)
		_ = restoreBinary(embeddedBinaries, "bin/gitmultiverse-server.exe", serverPath)
		_ = restoreBinary(embeddedBinaries, "bin/git-interceptor.exe", interceptorPath)

		// Copy current executable
		if self, err := os.Executable(); err == nil && !strings.EqualFold(filepath.Clean(self), filepath.Clean(appPath)) {
			if selfData, err := os.ReadFile(self); err == nil {
				_ = os.WriteFile(appPath, selfData, 0755)
			}
		}

		time.Sleep(800 * time.Millisecond)

		update("Installing background service...", 60)
		time.Sleep(800 * time.Millisecond)

		update("Adding to PATH and creating shortcuts...", 80)
		addToSystemPATH(binDir)
		createShortcuts(appPath)
		RegisterAddRemovePrograms(targetDir, appPath, version)
		time.Sleep(800 * time.Millisecond)

		update("Installation complete!", 100)
		time.Sleep(1000 * time.Millisecond)
		dlg.Synchronize(func() {
			dlg.Close(1)
		})
	}()

	dlg.Run()
}

func showCompleteDialog() int {
	var dlg *walk.Dialog

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 5/5: Finish",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 40, Right: 40, Top: 40, Bottom: 30}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Installation Complete",
				Font:      declarative.Font{PointSize: 22, Bold: true},
				TextColor: walk.RGB(0, 51, 153),
			},
			declarative.VSpacer{Size: 20},
			declarative.Label{
				Text:      "GitMultiverse has been installed successfully.",
				TextColor: walk.RGB(64, 64, 64),
			},
			declarative.VSpacer{Size: 30},
			declarative.Label{
				Text: "Installed components:\n" +
					"• GitMultiverse GUI and CLI\n" +
					"• gitm command (in PATH)\n" +
					"• Git interceptor (optional: run 'gitm install')\n" +
					"• Desktop shortcut\n" +
					"• Uninstall via Settings > Apps",
				TextColor: walk.RGB(80, 80, 80),
			},
			declarative.VSpacer{},
			declarative.PushButton{
				Text:    "Launch GitMultiverse",
				Font:    declarative.Font{PointSize: 11, Bold: true},
				MinSize: declarative.Size{Width: 200, Height: 45},
				OnClicked: func() {
					dlg.Close(1)
				},
			},
		},
	}.Create(nil)); err != nil {
		return 0
	}
	centerFormOnScreen(dlg)
	return dlg.Run()
}

func addToSystemPATH(dir string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	path, _, err := k.GetStringValue("Path")
	if err != nil {
		path = ""
	}

	if !strings.Contains(strings.ToLower(path), strings.ToLower(dir)) {
		newPath := dir + ";" + path
		k.SetStringValue("Path", newPath)
		broadcastEnvironmentUpdate()
	}
}

func removeFromSystemPATH(dir string) {
	removeDirsFromRegistryPATH([]string{dir})
}

func removeDirsFromRegistryPATH(dirs []string) {
	targets := make(map[string]bool)
	for _, d := range dirs {
		c := strings.ToLower(strings.TrimSpace(filepath.Clean(d)))
		if c != "" && c != "." {
			targets[c] = true
		}
	}
	if len(targets) == 0 {
		return
	}

	changed := false
	cleanKey := func(root registry.Key, subKey string) {
		k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			return
		}
		defer k.Close()

		pathVal, valType, err := k.GetStringValue("Path")
		if err != nil {
			return
		}
		parts := strings.Split(pathVal, ";")
		var kept []string
		removedAny := false
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			pNorm := strings.ToLower(filepath.Clean(trimmed))
			match := targets[pNorm] || strings.Contains(pNorm, `\gitmultiverse`) || strings.HasSuffix(pNorm, `\gitmultiverse`)
			if !match {
				for t := range targets {
					if strings.HasPrefix(pNorm, t+`\`) {
						match = true
						break
					}
				}
			}
			if match {
				removedAny = true
				continue
			}
			kept = append(kept, p)
		}
		if !removedAny {
			return
		}
		newVal := strings.Join(kept, ";")
		if valType == registry.EXPAND_SZ {
			if err := k.SetExpandStringValue("Path", newVal); err == nil {
				changed = true
			}
		} else {
			if err := k.SetStringValue("Path", newVal); err == nil {
				changed = true
			}
		}
	}

	cleanKey(registry.CURRENT_USER, `Environment`)
	cleanKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`)

	if changed {
		broadcastEnvironmentUpdate()
	}
}

func broadcastEnvironmentUpdate() {
	script := `$HWND_BROADCAST=[IntPtr]0xffff;$WM_SETTINGCHANGE=0x001A;$SMTO_ABORTIFHUNG=0x0002;$r=0;$sig='[DllImport("user32.dll",CharSet=CharSet.Auto)]public static extern IntPtr SendMessageTimeout(IntPtr hWnd,uint Msg,IntPtr wParam,string lParam,uint fuFlags,uint uTimeout,out IntPtr lpdwResult);';$t=Add-Type -MemberDefinition $sig -Name Win32 -Namespace EnvWatcher -PassThru;$t::SendMessageTimeout($HWND_BROADCAST,$WM_SETTINGCHANGE,[IntPtr]::Zero,"Environment",$SMTO_ABORTIFHUNG,1000,[ref]$r)`
	_ = runNoWindow("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
}

func createShortcuts(targetPath string) {
	home, _ := os.UserHomeDir()
	desktop := filepath.Join(home, "Desktop")
	oneDriveDesktop := filepath.Join(home, "OneDrive", "Desktop")

	createShortcut(filepath.Join(desktop, "GitMultiverse.lnk"), targetPath)
	createShortcut(filepath.Join(oneDriveDesktop, "GitMultiverse.lnk"), targetPath)
	// Uninstall via Control Panel (Settings > Apps) - no desktop shortcut
}

func createShortcut(shortcutPath, targetPath string, args ...string) {
	argStr := ""
	if len(args) > 0 {
		argStr = " " + strings.Join(args, " ")
	}
	psScript := fmt.Sprintf(`$W=New-Object -ComObject WScript.Shell;$S=$W.CreateShortcut("%s");$S.TargetPath="%s";$S.Arguments="%s";$S.WorkingDirectory="%s";$S.Description="GitMultiverse";$S.Save()`, shortcutPath, targetPath, argStr, filepath.Dir(targetPath))
	_ = runNoWindow("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
}

func restoreBinary(fs embed.FS, src, dest string) error {
	data, err := fs.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0755)
}

// RunUninstaller runs the full cleanup uninstaller. Removes app binaries, legacy git shims,
// database/vault, PATH, shortcuts, shell integration, GitMultiverse git hooks/credential helpers, and SSH host aliases.
// Preserves personal Git user.name, user.email, and local repositories.
func RunUninstaller() {
	elevatedPass := false
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(arg, "--elevated") {
			elevatedPass = true
			break
		}
	}

	candidateDirs := collectCandidateInstallDirs(getInstallDirForUninstall())

	if !elevatedPass {
		if showUninstallConfirmDialog() != 1 {
			return
		}
		if needsAdminElevation(candidateDirs) && relaunchElevatedUninstall() {
			return
		}
	}

	remainingPaths, selfCleanupDirs := showUninstallingDialog(candidateDirs)
	showUninstallCompleteDialog(remainingPaths)
	schedulePostExitDirRemoval(selfCleanupDirs)
}

func collectCandidateInstallDirs(primaryInstallDir string) []string {
	seen := make(map[string]bool)
	var dirs []string
	add := func(d string) {
		if d == "" {
			return
		}
		c := filepath.Clean(d)
		k := strings.ToLower(c)
		if !seen[k] {
			seen[k] = true
			dirs = append(dirs, c)
		}
	}
	add(primaryInstallDir)
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		add(filepath.Join(localApp, "GitMultiverse"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, "AppData", "Local", "GitMultiverse"))
	}
	add(`C:\Program Files\GitMultiverse`)
	add(`C:\Program Files (x86)\GitMultiverse`)
	return dirs
}

func needsAdminElevation(candidateDirs []string) bool {
	for _, d := range candidateDirs {
		if _, err := os.Stat(d); err == nil {
			if !testDirWritable(d) {
				return true
			}
			binSub := filepath.Join(d, "bin")
			if _, bErr := os.Stat(binSub); bErr == nil && !testDirWritable(binSub) {
				return true
			}
		}
	}
	return false
}

func relaunchElevatedUninstall() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString("--uninstall --elevated")
	dir, _ := windows.UTF16PtrFromString(os.TempDir())
	if err := windows.ShellExecute(0, verb, file, params, dir, windows.SW_SHOWNORMAL); err == nil {
		return true
	}
	return false
}

func stopOtherGitMultiverseProcesses() {
	selfPID := os.Getpid()
	script := fmt.Sprintf(
		`Get-Process GitMultiverse,gitmultiverse-server,gitm,git-interceptor -ErrorAction SilentlyContinue | Where-Object { $_.Id -ne %d } | Stop-Process -Force -ErrorAction SilentlyContinue`,
		selfPID,
	)
	_ = runNoWindow("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
}

func isPathInsideDir(targetPath, dir string) bool {
	p := strings.ToLower(filepath.Clean(targetPath))
	d := strings.ToLower(filepath.Clean(dir))
	return p == d || strings.HasPrefix(p, d+`\`)
}

func schedulePostExitDirRemoval(dirs []string) {
	if len(dirs) == 0 {
		return
	}
	var ops []string
	for _, d := range dirs {
		clean := filepath.Clean(d)
		ops = append(ops, fmt.Sprintf(`if exist "%s" rmdir /S /Q "%s"`, clean, clean))
	}
	cmdLine := fmt.Sprintf(`ping 127.0.0.1 -n 3 >nul & %s`, strings.Join(ops, " & "))
	cmd := exec.Command("cmd.exe", "/C", cmdLine)
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	_ = cmd.Start()
}

// getInstallDirForUninstall returns install dir (from exe location when installed, else default).
func getInstallDirForUninstall() string {
	if dir := getInstallDirFromExe(); dir != "" {
		return dir
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		p := filepath.Join(localApp, "GitMultiverse")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return `C:\Program Files\GitMultiverse`
}

func removeShortcuts() {
	home, _ := os.UserHomeDir()
	for _, name := range []string{"GitMultiverse.lnk", "Uninstall GitMultiverse.lnk"} {
		_ = os.Remove(filepath.Join(home, "Desktop", name))
		_ = os.Remove(filepath.Join(home, "OneDrive", "Desktop", name))
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		sm := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs")
		_ = os.Remove(filepath.Join(sm, "GitMultiverse.lnk"))
		_ = os.RemoveAll(filepath.Join(sm, "GitMultiverse"))
	}
	if progData := os.Getenv("ProgramData"); progData != "" {
		commonSm := filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs")
		_ = os.Remove(filepath.Join(commonSm, "GitMultiverse.lnk"))
		_ = os.RemoveAll(filepath.Join(commonSm, "GitMultiverse"))
	}
}

func removePowerShellPromptIntegration(_ string) {
	_ = services.CleanShellProfileIntegrations()
}

func removeDatabase() {
	for _, dir := range services.AppConfigCandidateDirs() {
		_ = os.RemoveAll(dir)
	}
}

func removeInstallDir(installDir string) error {
	return os.RemoveAll(installDir)
}

func showUninstallConfirmDialog() int {
	var dlg *walk.Dialog

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Uninstall",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 40, Right: 40, Top: 40, Bottom: 30}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Uninstall GitMultiverse",
				Font:      declarative.Font{PointSize: 20, Bold: true},
				TextColor: walk.RGB(180, 0, 0),
			},
			declarative.VSpacer{Size: 20},
			declarative.Label{
				Text: "This will completely remove GitMultiverse from your computer:\n\n" +
					"• Application, CLI (gitm), server & legacy git shims\n" +
					"• Vault database, profiles & encrypted credentials (~/.config/gitmultiverse)\n" +
					"• PATH entries, shortcuts & Start Menu entries\n" +
					"• PowerShell/Bash prompts, GitMultiverse hooks & credential helper\n\n" +
					"Your personal Git repositories and user identity will NOT be deleted.",
				TextColor: walk.RGB(64, 64, 64),
			},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{
						Text: "Cancel",
						OnClicked: func() {
							dlg.Close(0)
						},
					},
					declarative.PushButton{
						Text:    "Uninstall",
						MinSize: declarative.Size{Width: 120, Height: 40},
						OnClicked: func() {
							dlg.Close(1)
						},
					},
				},
			},
		},
	}.Create(nil)); err != nil {
		return 0
	}
	centerFormOnScreen(dlg)
	return dlg.Run()
}

func showUninstallingDialog(candidateDirs []string) ([]string, []string) {
	var dlg *walk.Dialog
	var progress *walk.ProgressBar
	var status *walk.Label
	var remainingPaths []string
	var selfCleanupDirs []string

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Uninstall",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 40, Right: 40, Top: 40}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Removing GitMultiverse",
				Font:      declarative.Font{PointSize: 16, Bold: true},
				TextColor: walk.RGB(0, 0, 0),
			},
			declarative.VSpacer{Size: 25},
			declarative.ProgressBar{
				AssignTo: &progress,
				MaxValue: 100,
			},
			declarative.VSpacer{Size: 15},
			declarative.Label{
				AssignTo:  &status,
				Text:      "Initializing...",
				TextColor: walk.RGB(80, 80, 80),
			},
		},
	}.Create(nil)); err != nil {
		return nil, nil
	}
	centerFormOnScreen(dlg)
	dlg.Show()

	go func() {
		step := func(msg string, pct int) {
			dlg.Synchronize(func() {
				status.SetText(msg)
				progress.SetValue(pct)
			})
			time.Sleep(250 * time.Millisecond)
		}

		// Ensure the uninstaller process does not hold a CWD handle inside an install folder.
		_ = os.Chdir(os.TempDir())

		step("Stopping running GitMultiverse processes...", 12)
		stopOtherGitMultiverseProcesses()

		step("Removing PATH entries and shortcuts...", 28)
		var pathDirs []string
		for _, d := range candidateDirs {
			pathDirs = append(pathDirs, d, filepath.Join(d, "bin"))
		}
		for _, cfgDir := range services.AppConfigCandidateDirs() {
			pathDirs = append(pathDirs, filepath.Join(cfgDir, "bin"))
		}
		removeDirsFromRegistryPATH(pathDirs)
		removeShortcuts()

		step("Cleaning hooks, Git helpers, SSH aliases & database...", 55)
		cleanupRes := services.CleanupGitMultiverseArtifacts()
		remainingPaths = append(remainingPaths, cleanupRes.RemainingPaths...)

		step("Removing Control Panel entry & program folders...", 82)
		removeAddRemoveProgramsEntry()
		selfExe, _ := os.Executable()
		for _, dir := range candidateDirs {
			if _, statErr := os.Stat(dir); statErr != nil {
				continue
			}
			CleanupStaleGitShim(filepath.Join(dir, "bin"))
			_ = removeInstallDir(dir)
			if _, stillErr := os.Stat(dir); stillErr == nil {
				if selfExe != "" && isPathInsideDir(selfExe, dir) {
					selfCleanupDirs = append(selfCleanupDirs, dir)
				} else {
					remainingPaths = append(remainingPaths, dir)
				}
			}
		}

		dlg.Synchronize(func() {
			status.SetText("Uninstall complete!")
			progress.SetValue(100)
		})
		time.Sleep(400 * time.Millisecond)
		dlg.Synchronize(func() {
			dlg.Close(1)
		})
	}()

	dlg.Run()
	return remainingPaths, selfCleanupDirs
}

func showUninstallCompleteDialog(remainingPaths []string) {
	var dlg *walk.Dialog

	headerText := "GitMultiverse has been completely removed from your computer."
	headerColor := walk.RGB(0, 100, 0)
	detailText := "Removed: binaries, vault/database, PATH entries, shortcuts, Start Menu, shell prompts, hooks, credential helpers & GitMultiverse SSH aliases.\nYour personal Git repositories and identity remain intact."
	if len(remainingPaths) > 0 {
		headerText = "GitMultiverse was mostly removed, with manual/admin items remaining:"
		headerColor = walk.RGB(180, 90, 0)
		detailText = "Remaining paths (close any open handles or remove as Administrator):\n• " + strings.Join(remainingPaths, "\n• ")
	}

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "Uninstall Complete",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 40, Right: 40, Top: 40, Bottom: 30}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      headerText,
				Font:      declarative.Font{PointSize: 13, Bold: true},
				TextColor: headerColor,
			},
			declarative.VSpacer{Size: 15},
			declarative.Label{
				Text:      detailText,
				TextColor: walk.RGB(80, 80, 80),
			},
			declarative.VSpacer{},
			declarative.PushButton{
				Text: "OK",
				OnClicked: func() {
					dlg.Close(1)
				},
			},
		},
	}.Create(nil)); err != nil {
		return
	}
	centerFormOnScreen(dlg)
	dlg.Run()
}
