//go:build darwin || linux
// +build darwin linux

package installertui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AlecAivazis/survey/v2"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"gorm.io/gorm"
)

// Must match internal/installer license text exactly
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

const boxWidth = 58

// RunInstaller runs the 5-step wizard as Windows .exe (interactive or --yes non-interactive mode).
func RunInstaller(db *gorm.DB, binDir string, version string) error {
	return RunInstallerWithOptions(db, binDir, version, false)
}

// RunInstallerWithOptions runs the installer wizard with optional non-interactive autoAccept (--yes).
func RunInstallerWithOptions(db *gorm.DB, binDir, version string, autoAccept bool) error {
	installDir := getInstallDir()

	if !autoAccept && !hasInteractiveStdin() {
		return fmt.Errorf("interactive terminal required (or re-run with --yes for non-interactive setup)")
	}
	if !autoAccept {
		if !stepWelcome() {
			return nil
		}
		if !stepLicense() {
			return nil
		}
	}
	if !stepImport(db, autoAccept) {
		return nil
	}
	if err := stepInstall(installDir, binDir, version); err != nil {
		return err
	}
	if !autoAccept {
		stepFinish()
	}
	return nil
}

func hasInteractiveStdin() bool {
	st, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (st.Mode() & os.ModeCharDevice) != 0
}

func stepWelcome() bool {
	clearAndTitle("GitMultiverse Setup - Step 1/5: Welcome")

	fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %-54s  │\n", "Welcome to GitMultiverse")
	fmt.Printf("│  %-54s  │\n", "The Ultimate Multi-Git Account Manager")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Println("│  This wizard will guide you through the installation.   │")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Println("│  • Step 1: Welcome                                       │")
	fmt.Println("│  • Step 2: License Agreement                           │")
	fmt.Println("│  • Step 3: Import existing Git accounts                │")
	fmt.Println("│  • Step 4: Installation progress                       │")
	fmt.Println("│  • Step 5: Finish and launch                            │")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %54s  │\n", "")
	fmt.Printf("│  %30s [ Cancel ]  [ Next > ]  │\n", "")
	fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
	fmt.Println()

	var proceed bool
	survey.AskOne(&survey.Confirm{
		Message: "Press Enter for Next >, or N for Cancel:",
		Default: true,
	}, &proceed)
	return proceed
}

func stepLicense() bool {
	clearAndTitle("GitMultiverse Setup - Step 2/5: License Agreement")

	fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
	fmt.Printf("│  %-54s  │\n", "License Agreement")
	fmt.Println("├" + strings.Repeat("─", boxWidth) + "┤")
	for _, line := range strings.Split(licenseText, "\n") {
		for len(line) > 54 {
			fmt.Printf("│  %-54s  │\n", line[:54])
			line = line[54:]
		}
		fmt.Printf("│  %-54s  │\n", line)
	}
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  [ ] I accept the terms of the license agreement        │\n")
	fmt.Printf("│  %54s  │\n", "")
	fmt.Printf("│  %30s [ Cancel ]  [ Next > ]  │\n", "")
	fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
	fmt.Println()

	var accepted bool
	survey.AskOne(&survey.Confirm{
		Message: "I accept the terms (required to continue):",
		Default: false,
	}, &accepted)
	if !accepted {
		fmt.Println("\nYou must accept the license agreement to continue.")
		return false
	}
	return true
}

func stepImport(db *gorm.DB, autoAccept bool) bool {
	clearAndTitle("GitMultiverse Setup - Step 3/5: Discovery")

	fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
	fmt.Printf("│  %-54s  │\n", "Import Existing Git Accounts")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %-54s  │\n", "Scanning your system for Git identities to import...")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")

	userRepo := repository.NewUserRepository(db)
	user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	accounts, _ := services.ImportGitAccounts(user.ID)
	accRepo := repository.NewAccountRepository(db)
	existingAccounts, _ := accRepo.FindByUserID(context.Background(), user.ID)
	seenEmail := make(map[string]bool, len(existingAccounts))
	for _, ex := range existingAccounts {
		if em := strings.ToLower(strings.TrimSpace(ex.Email)); em != "" {
			seenEmail[em] = true
		}
	}

	var status string
	if len(accounts) == 0 {
		status = "No active Git identities detected. You can manually secure them in the Dashboard."
	} else {
		added := 0
		status = fmt.Sprintf("Success! Detected %d active identities:\n\n", len(accounts))
		for i := range accounts {
			acc := accounts[i]
			status += fmt.Sprintf("✓ %s (%s)\n", acc.Username, acc.Email)
			em := strings.ToLower(strings.TrimSpace(acc.Email))
			if em != "" && seenEmail[em] {
				continue
			}
			var existingDup models.Account
			if db.WithContext(context.Background()).Where("user_id = ? AND LOWER(name) = LOWER(?)", user.ID, acc.Name).First(&existingDup).Error == nil {
				continue
			}
			if accRepo.Create(context.Background(), &acc) == nil {
				if em != "" {
					seenEmail[em] = true
				}
				added++
			}
		}
		if added == 0 {
			status += "\n(All detected accounts are already saved.)\n"
		}
	}

	for _, line := range strings.Split(status, "\n") {
		if line != "" {
			fmt.Printf("│  %-54s  │\n", truncate(line, 54))
		}
	}
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %54s  │\n", "")
	fmt.Printf("│  %28s [ Back ]  [ Next > ]  │\n", "")
	fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
	fmt.Println()

	if autoAccept {
		return true
	}
	var proceed bool
	survey.AskOne(&survey.Confirm{
		Message: "Continue to installation?",
		Default: true,
	}, &proceed)
	return proceed
}

func stepInstall(installDir, binDir, version string) error {
	clearAndTitle("GitMultiverse Setup - Step 4/5: Installing")
	if version == "" {
		version = "2.1.0"
	}

	steps := []struct {
		msg string
		pct int
		fn  func()
	}{
		{"Creating directories...", 10, func() {
			os.MkdirAll(installDir, 0755)
			os.MkdirAll(filepath.Join(installDir, "bin"), 0755)
		}},
		{"Installing CLI and tools...", 30, func() {
			binPath := filepath.Join(installDir, "bin")
			for _, name := range []string{"gitm", "gitmultiverse-server", "git-interceptor"} {
				src := filepath.Join(binDir, name)
				dst := filepath.Join(binPath, name)
				if data, err := os.ReadFile(src); err == nil {
					os.WriteFile(dst, data, 0755)
				}
			}
		}},
		{"Adding to PATH...", 80, func() {
			binPath := filepath.Join(installDir, "bin")
			addToPath(binPath)
			if exe, err := os.Executable(); err == nil {
				data, _ := os.ReadFile(exe)
				os.WriteFile(filepath.Join(binPath, "GitMultiverse"), data, 0755)
			}
			gitmBin := filepath.Join(installDir, "bin", "gitm")
			gitmMain := filepath.Join(installDir, "gitm")
			if d, _ := os.ReadFile(gitmBin); len(d) > 0 {
				os.WriteFile(gitmMain, d, 0755)
			}
			_ = os.WriteFile(filepath.Join(installDir, ".gitmultiverse-installed"), []byte("version="+version+"\n"), 0644)
		}},
		{"Installation complete!", 100, func() {}},
	}

	for i, s := range steps {
		fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
		fmt.Printf("│  %-54s  │\n", "Installing GitMultiverse")
		fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
		bar := drawProgressBar(s.pct)
		fmt.Printf("│  %-54s  │\n", bar)
		fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
		fmt.Printf("│  %-54s  │\n", s.msg)
		fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
		if i < len(steps)-1 {
			s.fn()
			time.Sleep(400 * time.Millisecond)
		}
	}
	time.Sleep(500 * time.Millisecond)
	fmt.Println()
	return nil
}

func drawProgressBar(pct int) string {
	w := 40
	filled := (pct * w) / 100
	return strings.Repeat("█", filled) + strings.Repeat("░", w-filled)
}

func stepFinish() {
	clearAndTitle("GitMultiverse Setup - Step 5/5: Finish")

	fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
	fmt.Printf("│  %-54s  │\n", "Installation Complete")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %-54s  │\n", "GitMultiverse has been installed successfully.")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Println("│  Installed components:                                  │")
	fmt.Println("│  • GitMultiverse CLI and tools                         │")
	fmt.Println("│  • gitm command (in PATH)                              │")
	fmt.Println("│  • Git interceptor (optional: run 'gitm install')     │")
	fmt.Println("│  • Uninstall: GitMultiverse --uninstall                │")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %54s  │\n", "")
	fmt.Printf("│  %26s [ Launch GitMultiverse ]  │\n", "")
	fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
	fmt.Println()

	survey.AskOne(&survey.Confirm{
		Message: "Press Enter to finish (run 'gitm --help' after restarting terminal)",
		Default: true,
	}, new(bool))
}

func clearAndTitle(title string) {
	fmt.Print("\033[H\033[2J")
	fmt.Println()
	fmt.Println("  " + title)
	fmt.Println()
}

// RunUninstaller runs the same uninstall wizard as Windows (identical screens)
func RunUninstaller() error {
	clearAndTitle("GitMultiverse Uninstall")

	fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
	fmt.Printf("│  %-54s  │\n", "Uninstall GitMultiverse")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Println("│  This will remove GitMultiverse from your computer:    │")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Println("│  • Application and CLI (gitm)                           │")
	fmt.Println("│  • Database and settings                              │")
	fmt.Println("│  • PATH entries                                        │")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Println("│  Your Git global config (user.name, user.email)        │")
	fmt.Println("│  will NOT be changed.                                  │")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %54s  │\n", "")
	fmt.Printf("│  %28s [ Cancel ]  [ Uninstall ]  │\n", "")
	fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
	fmt.Println()

	var confirm bool
	survey.AskOne(&survey.Confirm{
		Message: "Are you sure you want to uninstall?",
		Default: false,
	}, &confirm)
	if !confirm {
		fmt.Println("Uninstall cancelled.")
		return nil
	}

	installDir := getInstallDir()
	binDir := filepath.Join(installDir, "bin")

	uninstallSteps := []struct {
		msg string
		pct int
	}{
		{"Removing PATH & shell integrations...", 20},
		{"Cleaning hooks, Git helpers & SSH aliases...", 45},
		{"Removing database, vault & shortcuts...", 70},
		{"Removing application files...", 90},
		{"Uninstall complete!", 100},
	}

	for _, s := range uninstallSteps {
		fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
		fmt.Printf("│  %-54s  │\n", "Removing GitMultiverse")
		fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
		fmt.Printf("│  %-54s  │\n", drawProgressBar(s.pct))
		fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
		fmt.Printf("│  %-54s  │\n", s.msg)
		fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
		time.Sleep(200 * time.Millisecond)
	}

	removeFromPath(binDir)
	_ = services.CleanupGitMultiverseArtifacts()
	removeUnixDesktopEntries()
	os.RemoveAll(installDir)
	removeGlobalSystemLinks()

	clearAndTitle("Uninstall Complete")
	fmt.Println("┌" + strings.Repeat("─", boxWidth) + "┐")
	fmt.Printf("│  %-54s  │\n", "GitMultiverse has been removed from your computer.")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %-54s  │\n", "Your Git config (user.name, user.email) was not modified.")
	fmt.Println("│" + strings.Repeat(" ", boxWidth) + "│")
	fmt.Printf("│  %42s [ OK ]  │\n", "")
	fmt.Println("└" + strings.Repeat("─", boxWidth) + "┘")
	fmt.Println()

	survey.AskOne(&survey.Input{
		Message: "Press Enter to close",
		Default: "",
	}, new(string))
	return nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}

func getInstallDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "gitmultiverse")
}

func addToPath(binPath string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	pathLine := fmt.Sprintf("\nexport PATH=\"%s:$PATH\" # GitMultiverse\n", binPath)
	for _, f := range []string{".bashrc", ".zshrc", ".profile"} {
		profile := filepath.Join(home, f)
		if _, err := os.Stat(profile); err != nil {
			continue
		}
		data, _ := os.ReadFile(profile)
		if strings.Contains(string(data), "# GitMultiverse") {
			continue
		}
		fh, _ := os.OpenFile(profile, os.O_APPEND|os.O_WRONLY, 0644)
		if fh != nil {
			fh.WriteString(pathLine)
			fh.Close()
		}
	}
}

func removeFromPath(binDir string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	for _, f := range []string{".bashrc", ".zshrc", ".profile"} {
		profile := filepath.Join(home, f)
		data, err := os.ReadFile(profile)
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		var out []string
		for _, line := range lines {
			if strings.Contains(line, "# GitMultiverse") || strings.Contains(line, binDir) {
				continue
			}
			out = append(out, line)
		}
		os.WriteFile(profile, []byte(strings.TrimSuffix(strings.Join(out, "\n"), "\n")+"\n"), 0644)
	}
	fishConf := filepath.Join(home, ".config", "fish", "config.fish")
	if data, err := os.ReadFile(fishConf); err == nil {
		var out []string
		for _, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "# GitMultiverse") || strings.Contains(line, binDir) {
				continue
			}
			out = append(out, line)
		}
		os.WriteFile(fishConf, []byte(strings.TrimSuffix(strings.Join(out, "\n"), "\n")+"\n"), 0644)
	}
}

func removeDatabase() {
	home, _ := os.UserHomeDir()
	os.RemoveAll(filepath.Join(home, ".config", "gitmultiverse"))
}

func removeUnixDesktopEntries() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	_ = os.Remove(filepath.Join(home, ".local", "share", "applications", "gitmultiverse.desktop"))
}

func removeGlobalSystemLinks() {
	for _, binName := range []string{"gitm", "gitmultiverse-server", "git-interceptor", "GitMultiverse"} {
		_ = os.Remove(filepath.Join("/usr/local/bin", binName))
	}
}
