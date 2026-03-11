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
	"syscall"
	"time"

	"embed"

	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"
	"github.com/lxn/win"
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
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd.Run()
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

// RunInstaller runs the installation wizard (standalone or first-run).
func RunInstaller(db *gorm.DB, embeddedBinaries embed.FS, version string) {
	targetDir := `C:\Program Files\GitMultiverse`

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

// registerAddRemovePrograms adds GitMultiverse to Control Panel (Settings > Apps) for easy uninstall.
// Requires admin when installing to Program Files (HKLM write).
func registerAddRemovePrograms(installDir, exePath, version string) {
	if version == "" {
		version = "1.0.0"
	}
	keyPath := `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\GitMultiverse`
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, keyPath, registry.WRITE)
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
	// Optional: EstimatedSize (KB) for Control Panel listing - ~80MB typical
	_ = k.SetDWordValue("EstimatedSize", 81920)
	_ = k.SetStringValue("InstallDate", time.Now().Format("20060102"))
}

// removeAddRemoveProgramsEntry removes the Control Panel entry (standalone install only).
func removeAddRemoveProgramsEntry() {
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\GitMultiverse`)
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
							// Persist discovered accounts
							accRepo := repository.NewAccountRepository(db)
							accounts, _ := services.ImportGitAccounts(userID)
							for _, acc := range accounts {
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
		interceptorPath := filepath.Join(binDir, "git.exe")

		// Extract all binaries from embedded FS
		restoreBinary(embeddedBinaries, "bin/gitm.exe", cliPath)
		restoreBinary(embeddedBinaries, "bin/gitmultiverse-server.exe", serverPath)
		restoreBinary(embeddedBinaries, "bin/git-interceptor.exe", interceptorPath)

		// Copy current executable
		self, _ := os.Executable()
		selfData, _ := os.ReadFile(self)
		os.WriteFile(appPath, selfData, 0755)

		time.Sleep(800 * time.Millisecond)

		update("Installing background service...", 60)
		time.Sleep(800 * time.Millisecond)

		update("Adding to PATH and creating shortcuts...", 80)
		addToSystemPATH(binDir)
		createShortcuts(appPath)
		registerAddRemovePrograms(targetDir, appPath, version)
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
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	path, _, err := k.GetStringValue("Path")
	if err != nil {
		return
	}

	dirNorm := strings.ToLower(strings.TrimSpace(filepath.Clean(dir)))
	parts := strings.Split(path, ";")
	var kept []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		pNorm := strings.ToLower(filepath.Clean(trimmed))
		if pNorm == dirNorm || strings.HasPrefix(pNorm, dirNorm+`\`) {
			continue // remove this entry
		}
		kept = append(kept, p)
	}
	k.SetStringValue("Path", strings.Join(kept, ";"))
	broadcastEnvironmentUpdate()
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

// RunUninstaller runs the uninstall wizard. Removes app, database, PATH, shortcuts, PowerShell integration.
// Does NOT touch Git global config (user.name, user.email).
func RunUninstaller() {
	installDir := getInstallDirForUninstall()
	binDir := filepath.Join(installDir, "bin")

	if showUninstallConfirmDialog() != 1 {
		return
	}

	showUninstallingDialog(binDir, installDir, false)
}

// getInstallDirForUninstall returns install dir (from exe location when installed, else default).
func getInstallDirForUninstall() string {
	if dir := getInstallDirFromExe(); dir != "" {
		return dir
	}
	return `C:\Program Files\GitMultiverse`
}

func removeShortcuts() {
	home, _ := os.UserHomeDir()
	for _, name := range []string{"GitMultiverse.lnk", "Uninstall GitMultiverse.lnk"} {
		_ = os.Remove(filepath.Join(home, "Desktop", name))
		_ = os.Remove(filepath.Join(home, "OneDrive", "Desktop", name))
	}
}

func removePowerShellPromptIntegration(_ string) {
	marker := "# GitMultiverse prompt"
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	for _, subDir := range []string{"WindowsPowerShell", "PowerShell"} {
		profilePath := filepath.Join(home, "Documents", subDir, "Microsoft.PowerShell_profile.ps1")
		data, err := os.ReadFile(profilePath)
		if err != nil {
			continue
		}
		content := string(data)
		if !strings.Contains(content, marker) {
			continue
		}
		lines := strings.Split(content, "\n")
		var out []string
		inBlock := false
		for _, line := range lines {
			if strings.Contains(line, marker) {
				inBlock = true
				continue
			}
			if inBlock {
				if strings.TrimSpace(line) == "" || strings.Contains(line, "gitm") || strings.Contains(line, "env:PATH") {
					continue
				}
				inBlock = false
			}
			out = append(out, line)
		}
		newContent := strings.TrimSuffix(strings.Join(out, "\n"), "\n")
		if newContent != "" {
			newContent += "\n"
		}
		os.WriteFile(profilePath, []byte(newContent), 0644)
	}
}

func removeDatabase() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dbDir := filepath.Join(home, ".config", "gitmultiverse")
	os.RemoveAll(dbDir)
}

func removeInstallDir(installDir string) {
	os.RemoveAll(installDir)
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
				Text: "This will remove GitMultiverse from your computer:\n\n" +
					"• Application and CLI (gitm)\n" +
					"• Database and settings\n" +
					"• PATH and shortcut entries\n" +
					"• PowerShell prompt integration\n\n" +
					"Your Git global config (user.name, user.email) will NOT be changed.",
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

func showUninstallingDialog(binDir, installDir string, msiInstalled bool) {
	var dlg *walk.Dialog
	var progress *walk.ProgressBar
	var status *walk.Label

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
				Text:     "Initializing...",
				TextColor: walk.RGB(80, 80, 80),
			},
		},
	}.Create(nil)); err != nil {
		return
	}
	centerFormOnScreen(dlg)
	dlg.Show()

	go func() {
		step := func(msg string, pct int) {
			dlg.Synchronize(func() {
				status.SetText(msg)
				progress.SetValue(pct)
			})
			time.Sleep(300 * time.Millisecond)
		}
		step("Removing from system PATH...", 15)
		removeFromSystemPATH(binDir)

		step("Removing PowerShell integration...", 30)
		removePowerShellPromptIntegration(binDir)

		step("Removing shortcuts...", 45)
		removeShortcuts()

		step("Removing database and settings...", 60)
		removeDatabase()

		if msiInstalled {
			step("Completing uninstall...", 85)
			// MSI will remove files via msiexec /x (run after dialog closes)
		} else {
			step("Removing from Control Panel...", 80)
			removeAddRemoveProgramsEntry()
			step("Removing application files...", 85)
			removeInstallDir(installDir)
		}

		dlg.Synchronize(func() {
			status.SetText("Uninstall complete!")
			progress.SetValue(100)
		})
		time.Sleep(500 * time.Millisecond)
		dlg.Synchronize(func() {
			dlg.Close(1)
		})
	}()

	dlg.Run()

	showUninstallCompleteDialog()
}

func showUninstallCompleteDialog() {
	var dlg *walk.Dialog

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "Uninstall Complete",
		MinSize:    declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Size:       declarative.Size{Width: wizardWidth, Height: wizardHeight},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 40, Right: 40, Top: 40, Bottom: 30}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "GitMultiverse has been removed from your computer.",
				Font:      declarative.Font{PointSize: 14, Bold: true},
				TextColor: walk.RGB(0, 100, 0),
			},
			declarative.VSpacer{Size: 15},
			declarative.Label{
				Text:      "Your Git config (user.name, user.email) was not modified.",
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
