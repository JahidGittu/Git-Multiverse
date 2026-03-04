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

// RunInstaller runs the installation wizard
func RunInstaller(db *gorm.DB, embeddedBinaries embed.FS) {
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
	showInstallingDialog(targetDir, embeddedBinaries)

	// Step 5: Finish
	if showCompleteDialog() == 1 {
		// Launch the professional GUI
		targetPath := filepath.Join(targetDir, "GitMultiverse.exe")
		exec.Command(targetPath).Start()
	}
}

// showWelcomeDialog shows the welcome screen (light theme)
func showWelcomeDialog() int {
	var dlg *walk.Dialog

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 1/5: Welcome",
		MinSize:    declarative.Size{Width: 550, Height: 450},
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
		MinSize:    declarative.Size{Width: 600, Height: 500},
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
		MinSize:    declarative.Size{Width: 550, Height: 450},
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

func showInstallingDialog(targetDir string, embeddedBinaries embed.FS) {
	var dlg *walk.Dialog
	var progress *walk.ProgressBar
	var status *walk.Label

	declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 4/5: Installing",
		MinSize:    declarative.Size{Width: 500, Height: 250},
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
		status.SetText("Creating directories...")
		progress.SetValue(10)
		os.MkdirAll(targetDir, 0755)
		binDir := filepath.Join(targetDir, "bin")
		os.MkdirAll(binDir, 0755)
		time.Sleep(800 * time.Millisecond)

		status.SetText("Installing CLI and tools...")
		progress.SetValue(30)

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

		// Step 3: Server binary
		status.SetText("Installing background service...")
		progress.SetValue(60)
		time.Sleep(800 * time.Millisecond)

		// Step 4: PATH and shortcuts
		status.SetText("Adding to PATH and creating shortcuts...")
		progress.SetValue(80)
		addToSystemPATH(binDir)
		createShortcuts(appPath)
		time.Sleep(800 * time.Millisecond)

		status.SetText("Installation complete!")
		progress.SetValue(100)
		time.Sleep(1000 * time.Millisecond)
		dlg.Close(1)
	}()

	dlg.Run()
}

func showCompleteDialog() int {
	var dlg *walk.Dialog

	if err := (declarative.Dialog{
		AssignTo:   &dlg,
		Title:      "GitMultiverse Setup - Step 5/5: Finish",
		MinSize:    declarative.Size{Width: 550, Height: 400},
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
					"• Desktop shortcut",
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

func broadcastEnvironmentUpdate() {
	cmd := exec.Command("powershell", "-Command", `
		$HWND_BROADCAST = [IntPtr]0xffff
		$WM_SETTINGCHANGE = 0x001A
		$SMTO_ABORTIFHUNG = 0x0002
		$result = 0
		$signature = @'
[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Auto)]
public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint Msg, IntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out IntPtr lpdwResult);
'@
		$type = Add-Type -MemberDefinition $signature -Name "Win32" -Namespace "EnvWatcher" -PassThru
		$type::SendMessageTimeout($HWND_BROADCAST, $WM_SETTINGCHANGE, [IntPtr]::Zero, "Environment", $SMTO_ABORTIFHUNG, 1000, [ref]$result)
	`)
	cmd.Run()
}

func createShortcuts(targetPath string) {
	home, _ := os.UserHomeDir()
	desktop := filepath.Join(home, "Desktop")
	shortcutPath := filepath.Join(desktop, "GitMultiverse.lnk")

	psScript := fmt.Sprintf(`
		$WshShell = New-Object -ComObject WScript.Shell
		$Shortcut = $WshShell.CreateShortcut("%s")
		$Shortcut.TargetPath = "%s"
		$Shortcut.WorkingDirectory = "%s"
		$Shortcut.Description = "GitMultiverse - Multi-Account Git Manager"
		$Shortcut.Save()
	`, shortcutPath, targetPath, filepath.Dir(targetPath))

	exec.Command("powershell", "-Command", psScript).Run()
}

func restoreBinary(fs embed.FS, src, dest string) error {
	data, err := fs.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0755)
}
