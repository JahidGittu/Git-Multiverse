//go:build windows
// +build windows

package installer

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"embed"
	"syscall"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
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

const (
	wizardCancel = 0
	wizardNext   = 1
	wizardBack   = 2
)

// RunInstaller runs the 5-step installation wizard with full Back/Next/Cancel support.
func RunInstaller(db *gorm.DB, embeddedBinaries embed.FS, version string) {
	targetDir := DefaultInstallDir()
	step := 1
	licenseAccepted := false

	for {
		switch step {
		case 1:
			if showWelcomeDialog() != wizardNext {
				return
			}
			step = 2
		case 2:
			res, accepted := showLicenseDialog(licenseAccepted)
			licenseAccepted = accepted
			switch res {
			case wizardBack:
				step = 1
			case wizardNext:
				if !accepted {
					continue
				}
				step = 3
			default:
				return
			}
		case 3:
			switch showImportDialog(db) {
			case wizardBack:
				step = 2
			case wizardNext:
				step = 4
			default:
				return
			}
		case 4:
			showInstallingDialog(targetDir, embeddedBinaries, version)
			if showCompleteDialog() == wizardNext {
				targetPath := filepath.Join(targetDir, "GitMultiverse.exe")
				launchInstalledApp(targetPath, targetDir)
			}
			return
		}
	}
}

// InstallMarkerFile identifies an installed GitMultiverse application directory
// regardless of whether the user chose a custom folder name.
const InstallMarkerFile = ".gitmultiverse-installed"

// WriteInstallMarker stamps targetDir so launch and uninstall reliably detect custom paths.
func WriteInstallMarker(targetDir, version string) error {
	if targetDir == "" {
		return nil
	}
	if version == "" {
		version = "2.1.0"
	}
	content := fmt.Sprintf("version=%s\ninstalled_at=%s\n", version, time.Now().UTC().Format(time.RFC3339))
	return os.WriteFile(filepath.Join(targetDir, InstallMarkerFile), []byte(content), 0644)
}

func hasInstallArtifacts(dir string) bool {
	if dir == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "GitMultiverse.exe")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, InstallMarkerFile)); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "gitm.exe")); err == nil {
		return true
	}
	return strings.EqualFold(filepath.Base(dir), "GitMultiverse")
}

// FindInstalledLocation locates an active GitMultiverse installation across:
// 1. The running executable's directory (supports custom install folders),
// 2. Windows Uninstall registry InstallLocation (HKCU / HKLM),
// 3. Standard Program Files and %LOCALAPPDATA%\GitMultiverse paths.
func FindInstalledLocation() string {
	if dir := getInstallDirFromExe(); dir != "" {
		return dir
	}
	const keyPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\GitMultiverse`
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if k, err := registry.OpenKey(root, keyPath, registry.QUERY_VALUE); err == nil {
			loc, _, lErr := k.GetStringValue("InstallLocation")
			_ = k.Close()
			if lErr == nil && hasInstallArtifacts(loc) {
				return filepath.Clean(loc)
			}
		}
	}
	for _, candidate := range []string{
		`C:\Program Files\GitMultiverse`,
	} {
		if hasInstallArtifacts(candidate) {
			return candidate
		}
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		p := filepath.Join(localApp, "GitMultiverse")
		if hasInstallArtifacts(p) {
			return p
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, "AppData", "Local", "GitMultiverse")
		if hasInstallArtifacts(p) {
			return p
		}
	}
	return ""
}

// getInstallDirFromExe returns the install dir when running from an installed location.
func getInstallDirFromExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exeBase := strings.ToLower(filepath.Base(exe))
	if strings.HasPrefix(exeBase, "gitmultiverse-") || strings.Contains(exeBase, "setup") {
		return ""
	}
	dir := filepath.Dir(exe)
	dirBase := strings.ToLower(filepath.Base(dir))
	if dirBase == "bin" || dirBase == "dist" || dirBase == "build" {
		return ""
	}
	if _, err := os.Stat(filepath.Join(dir, InstallMarkerFile)); err == nil {
		return dir
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "gitm.exe")); err == nil {
		return dir
	}
	if strings.EqualFold(filepath.Base(dir), "GitMultiverse") {
		return dir
	}
	return ""
}

// RegisterAddRemovePrograms adds GitMultiverse to Control Panel (Settings > Apps) for easy uninstall.
// Writes HKCU for user-space installs and HKLM when elevated.
func RegisterAddRemovePrograms(installDir, exePath, version string) {
	if version == "" {
		version = "2.1.0"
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
	_ = k.SetStringValue("QuietUninstallString", fmt.Sprintf(`"%s" --uninstall`, exePath))
	_ = k.SetStringValue("InstallLocation", installDir)
	_ = k.SetStringValue("DisplayVersion", version)
	_ = k.SetStringValue("Publisher", "GitMultiverse Team")
	_ = k.SetStringValue("DisplayIcon", fmt.Sprintf(`"%s",0`, exePath))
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
func showLicenseDialog(initialAccepted bool) (int, bool) {
	var dlg *walk.Dialog
	var acceptCheck *walk.CheckBox
	accepted := initialAccepted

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
				AssignTo: &acceptCheck,
				Text:     "I accept the terms of the license agreement",
				Checked:  initialAccepted,
				OnCheckedChanged: func() {
					if acceptCheck != nil {
						accepted = acceptCheck.Checked()
					}
				},
			},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{
						Text: "< Back",
						OnClicked: func() {
							if acceptCheck != nil {
								accepted = acceptCheck.Checked()
							}
							dlg.Close(wizardBack)
						},
					},
					declarative.PushButton{
						Text: "Cancel",
						OnClicked: func() {
							dlg.Close(wizardCancel)
						},
					},
					declarative.PushButton{
						Text:    "Next >",
						MinSize: declarative.Size{Width: 120, Height: 40},
						OnClicked: func() {
							if acceptCheck != nil {
								accepted = acceptCheck.Checked()
							}
							if !accepted {
								walk.MsgBox(dlg, "License", "You must accept the license agreement to continue.", walk.MsgBoxIconWarning)
								return
							}
							dlg.Close(wizardNext)
						},
					},
				},
			},
		},
	}.Create(nil)); err != nil {
		return wizardCancel, accepted
	}
	centerFormOnScreen(dlg)
	return dlg.Run(), accepted
}

func showImportDialog(db *gorm.DB) int {
	var dlg *walk.Dialog
	result := wizardCancel
	var statusLabel *walk.Label
	var accountsBox *walk.TextEdit
	var mu sync.Mutex
	var discovered []models.Account
	scanDone := false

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
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 35, Right: 35, Top: 30, Bottom: 25}},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Import Existing Git Accounts",
				Font:      declarative.Font{PointSize: 18, Bold: true},
				TextColor: walk.RGB(0, 0, 0),
			},
			declarative.VSpacer{Size: 12},
			declarative.Label{
				AssignTo:  &statusLabel,
				Text:      "Scanning your system for Git identities (~/.gitconfig, repositories, ~/.ssh)...",
				TextColor: walk.RGB(80, 80, 80),
			},
			declarative.VSpacer{Size: 10},
			declarative.TextEdit{
				AssignTo: &accountsBox,
				ReadOnly: true,
				VScroll:  true,
				MinSize:  declarative.Size{Height: 230},
				Font:     declarative.Font{Family: "Consolas", PointSize: 10},
				Text:     "Scanning...\r\n",
			},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{
						Text: "< Back",
						OnClicked: func() {
							result = wizardBack
							dlg.Close(wizardBack)
						},
					},
					declarative.PushButton{
						Text: "Cancel",
						OnClicked: func() {
							result = wizardCancel
							dlg.Close(wizardCancel)
						},
					},
					declarative.PushButton{
						Text:    "Next >",
						MinSize: declarative.Size{Width: 120, Height: 40},
						OnClicked: func() {
							mu.Lock()
							accounts := discovered
							done := scanDone
							mu.Unlock()
							if !done {
								accounts, _ = services.ImportGitAccounts(userID)
							}

							// Persist discovered accounts (deduplicated by email)
							accRepo := repository.NewAccountRepository(db)
							existingList, _ := accRepo.FindByUserID(context.Background(), userID)
							existingEmails := make(map[string]bool)
							for _, ex := range existingList {
								existingEmails[strings.ToLower(ex.Email)] = true
							}
							for _, acc := range accounts {
								if acc.Email != "" && existingEmails[strings.ToLower(acc.Email)] {
									continue
								}
								existingEmails[strings.ToLower(acc.Email)] = true
								_ = accRepo.Create(context.Background(), &acc)
							}
							result = wizardNext
							dlg.Close(wizardNext)
						},
					},
				},
			},
		},
	}.Create(nil))

	if err == nil {
		centerFormOnScreen(dlg)
		closed := false
		go func() {
			time.Sleep(80 * time.Millisecond)
			accounts, _ := services.ImportGitAccounts(userID)
			mu.Lock()
			discovered = accounts
			scanDone = true
			isClosed := closed
			mu.Unlock()
			if isClosed {
				return
			}

			dlg.Synchronize(func() {
				mu.Lock()
				stillClosed := closed
				mu.Unlock()
				if stillClosed {
					return
				}
				if len(accounts) == 0 {
					statusLabel.SetText("No active Git identities detected.")
					_ = accountsBox.SetText("No existing Git accounts found.\r\nYou can add accounts manually inside GitMultiverse after installation.")
				} else {
					statusLabel.SetText(fmt.Sprintf("Success! Detected %d active identity account(s):", len(accounts)))
					var lines []string
					for i, acc := range accounts {
						defTag := ""
						if acc.IsDefault {
							defTag = "  [default]"
						}
						lines = append(lines, fmt.Sprintf("%d. %s <%s>%s", i+1, acc.DisplayName, acc.Email, defTag))
					}
					_ = accountsBox.SetText(strings.Join(lines, "\r\n"))
				}
			})
		}()
		dlg.Run()
		mu.Lock()
		closed = true
		mu.Unlock()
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

	if err := (declarative.Dialog{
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
	}.Create(nil)); err != nil {
		return
	}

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
		for _, item := range []struct{ src, dst string }{
			{"bin/gitm.exe", cliPath},
			{"bin/gitmultiverse-server.exe", serverPath},
			{"bin/git-interceptor.exe", interceptorPath},
		} {
			if err := restoreBinary(embeddedBinaries, item.src, item.dst); err != nil {
				update(fmt.Sprintf("Install error extracting %s: %v", filepath.Base(item.dst), err), 30)
				time.Sleep(1500 * time.Millisecond)
				dlg.Synchronize(func() { dlg.Close(0) })
				return
			}
		}

		// Copy current executable (atomically renaming aside if currently running there)
		if self, err := os.Executable(); err == nil && !strings.EqualFold(filepath.Clean(self), filepath.Clean(appPath)) {
			if selfData, err := os.ReadFile(self); err == nil {
				oldApp := appPath + ".old"
				_ = os.Remove(oldApp)
				_ = os.Rename(appPath, oldApp)
				if wErr := os.WriteFile(appPath, selfData, 0755); wErr != nil {
					_ = os.Rename(oldApp, appPath)
					update(fmt.Sprintf("Failed to install app binary: %v", wErr), 40)
					time.Sleep(1500 * time.Millisecond)
					dlg.Synchronize(func() { dlg.Close(0) })
					return
				}
				_ = os.Remove(oldApp)
			}
		}

		time.Sleep(800 * time.Millisecond)

		update("Installing background service...", 60)
		time.Sleep(800 * time.Millisecond)

		update("Adding to PATH and creating shortcuts...", 80)
		_ = WriteInstallMarker(targetDir, version)
		AddDirToRegistryPATH(binDir)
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

// readRawRegistryString reads a Windows registry string/EXPAND_SZ without expanding %VAR% placeholders.
func readRawRegistryString(k registry.Key, name string) (string, uint32, error) {
	n, valType, err := k.GetValue(name, nil)
	if err != nil {
		return "", registry.EXPAND_SZ, err
	}
	buf := make([]byte, n)
	_, valType, err = k.GetValue(name, buf)
	if err != nil {
		return "", valType, err
	}
	if len(buf) < 2 {
		return "", valType, nil
	}
	u16 := make([]uint16, len(buf)/2)
	for i := range u16 {
		u16[i] = uint16(buf[i*2]) | uint16(buf[i*2+1])<<8
	}
	return syscall.UTF16ToString(u16), valType, nil
}

// AddDirToRegistryPATH prepends dir to the user's PATH environment variable if missing,
// matching semicolon-separated segments and preserving unexpanded REG_EXPAND_SZ tokens.
func AddDirToRegistryPATH(dir string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()

	pathVal, valType, err := readRawRegistryString(k, "Path")
	if err != nil {
		pathVal = ""
		valType = registry.EXPAND_SZ
	}

	targetNorm := strings.ToLower(filepath.Clean(dir))
	for _, seg := range strings.Split(pathVal, ";") {
		s := strings.TrimSpace(seg)
		if s == "" {
			continue
		}
		if strings.ToLower(filepath.Clean(s)) == targetNorm {
			return false
		}
	}

	newPath := dir
	if strings.TrimSpace(pathVal) != "" {
		newPath = dir + ";" + pathVal
	}
	var setErr error
	if valType == registry.EXPAND_SZ || strings.Contains(newPath, "%") {
		setErr = k.SetExpandStringValue("Path", newPath)
	} else {
		setErr = k.SetStringValue("Path", newPath)
	}
	if setErr != nil {
		return false
	}
	_ = os.Setenv("PATH", dir+";"+os.Getenv("PATH"))
	return true
}

func addToSystemPATH(dir string) {
	if AddDirToRegistryPATH(dir) {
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

		pathVal, valType, err := readRawRegistryString(k, "Path")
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

func desktopCandidateDirs() []string {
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
		add(filepath.Join(home, "OneDrive", "Desktop"))
	}
	return dirs
}

func broadcastEnvironmentUpdate() {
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

func createShortcuts(targetPath string) {
	for _, dir := range desktopCandidateDirs() {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		createShortcut(filepath.Join(dir, "GitMultiverse.lnk"), targetPath)
	}
}

func createShortcut(shortcutPath, targetPath string, args ...string) {
	argStr := ""
	if len(args) > 0 {
		argStr = " " + strings.Join(args, " ")
	}
	esc := func(s string) string { return strings.ReplaceAll(s, "'", "''") }
	psScript := fmt.Sprintf(`$W=New-Object -ComObject WScript.Shell;$S=$W.CreateShortcut('%s');$S.TargetPath='%s';$S.Arguments='%s';$S.WorkingDirectory='%s';$S.Description='GitMultiverse';$S.Save()`,
		esc(shortcutPath), esc(targetPath), esc(argStr), esc(filepath.Dir(targetPath)))
	_ = runNoWindow(systemPowerShellExe(), "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encodePowerShellUTF16(psScript))
}

func restoreBinary(fs embed.FS, src, dest string) error {
	data, err := fs.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0755)
}

// EnsureAdminElevationForUninstall checks if any candidate install dir requires admin rights
// and relaunches --uninstall --elevated if needed. Returns true when relaunched.
func EnsureAdminElevationForUninstall() bool {
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(arg, "--elevated") {
			return false
		}
	}
	candidateDirs := collectCandidateInstallDirs(getInstallDirForUninstall())
	return needsAdminElevation(candidateDirs) && relaunchElevatedUninstall()
}

// SchedulePostExitDirRemoval spawns a hidden delayed cleanup for self-locked install directories.
func SchedulePostExitDirRemoval(dirs []string) {
	schedulePostExitDirRemoval(dirs)
}

// ExecuteFullUninstallStepwise runs complete GitMultiverse cleanup while reporting stepwise progress.
func ExecuteFullUninstallStepwise(onProgress func(step, total, pct int, msg string)) ([]string, []string) {
	return ExecuteFullUninstallStepwiseWithOptions(false, onProgress)
}

// ExecuteFullUninstallStepwiseWithOptions uninstalls binaries, shortcuts, PATH, and integrations,
// optionally preserving the user's vault database and config files when keepVault is true.
func ExecuteFullUninstallStepwiseWithOptions(keepVault bool, onProgress func(step, total, pct int, msg string)) ([]string, []string) {
	const total = 6
	report := func(step, pct int, msg string) {
		if onProgress != nil {
			onProgress(step, total, pct, msg)
		}
		time.Sleep(200 * time.Millisecond)
	}

	_ = os.Chdir(os.TempDir())
	candidateDirs := collectCandidateInstallDirs(getInstallDirForUninstall())
	var remainingPaths []string
	var selfCleanupDirs []string

	report(1, 12, "Stopping background GitMultiverse processes...")
	stopOtherGitMultiverseProcesses()

	report(2, 28, "Removing PATH entries and shortcuts...")
	var pathDirs []string
	for _, d := range candidateDirs {
		pathDirs = append(pathDirs, d, filepath.Join(d, "bin"))
	}
	for _, cfgDir := range services.AppConfigCandidateDirs() {
		pathDirs = append(pathDirs, filepath.Join(cfgDir, "bin"))
	}
	removeDirsFromRegistryPATH(pathDirs)
	removeShortcuts()

	report(3, 52, "Removing hooks, credential helpers & managed SSH aliases...")
	cleanupRes := services.CleanupGitMultiverseArtifactsWithOptions(keepVault)
	remainingPaths = append(remainingPaths, cleanupRes.RemainingPaths...)

	report(4, 74, "Unregistering Windows Add/Remove Programs entry...")
	removeAddRemoveProgramsEntry()

	report(5, 90, "Cleaning application & CLI binaries...")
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

	report(6, 100, "Uninstall cleanup complete.")
	return remainingPaths, selfCleanupDirs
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
	if tok := windows.GetCurrentProcessToken(); tok.IsElevated() {
		return false
	}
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
	_ = runNoWindow(systemPowerShellExe(), "-NoProfile", "-NonInteractive", "-EncodedCommand", encodePowerShellUTF16(script))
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
		cleanDir := filepath.Clean(d)
		if !isSafeInstallDirToRemove(cleanDir) {
			continue
		}
		clean := strings.ReplaceAll(cleanDir, "'", "''")
		ops = append(ops, fmt.Sprintf(`if (Test-Path -LiteralPath '%s') { Remove-Item -LiteralPath '%s' -Recurse -Force -ErrorAction SilentlyContinue }`, clean, clean))
	}
	if len(ops) == 0 {
		return
	}
	psScript := "Start-Sleep -Seconds 2; " + strings.Join(ops, "; ")
	cmd := exec.Command(systemPowerShellExe(), "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encodePowerShellUTF16(psScript))
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	_ = cmd.Start()
}

func isSafeInstallDirToRemove(dir string) bool {
	clean := filepath.Clean(dir)
	if clean == "" || clean == "." || len(clean) <= 3 {
		return false
	}
	if strings.EqualFold(filepath.Base(clean), "GitMultiverse") {
		return true
	}
	return hasInstallArtifacts(clean)
}

// getInstallDirForUninstall returns install dir (from exe or registry when installed, else default).
func getInstallDirForUninstall() string {
	if dir := FindInstalledLocation(); dir != "" {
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
	for _, dir := range desktopCandidateDirs() {
		for _, name := range []string{"GitMultiverse.lnk", "Uninstall GitMultiverse.lnk"} {
			_ = os.Remove(filepath.Join(dir, name))
		}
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
	if !isSafeInstallDirToRemove(installDir) {
		return fmt.Errorf("refusing to remove non-GitMultiverse directory %q", installDir)
	}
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
