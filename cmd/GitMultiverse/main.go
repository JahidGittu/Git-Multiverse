//go:build windows
// +build windows

package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/gitmultiverse/gitmultiverse/internal/cmd"
	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/installer"
	"github.com/gitmultiverse/gitmultiverse/internal/ui"
	"gorm.io/gorm"
)

//go:embed bin/*
var embeddedBinaries embed.FS

const (
	appName    = "GitMultiverse"
	appVersion = "1.3.0"
)

var (
	db  *gorm.DB
	cfg *config.Config
)

func main() {
	// Recover from panics and show error (app is built with -H=windowsgui, so no console)
	defer func() {
		if r := recover(); r != nil {
			showFatalError(fmt.Sprintf("GitMultiverse crashed: %v", r))
			os.Exit(1)
		}
	}()
	// --uninstall: run uninstall wizard first (no db needed)
	if len(os.Args) >= 2 {
		arg := strings.ToLower(os.Args[1])
		if arg == "--uninstall" || arg == "-uninstall" || arg == "/uninstall" {
			installer.RunUninstaller()
			return
		}
	}

	var err error
	cfg = config.NewConfig()
	db, err = config.InitializeDB(cfg)
	if err != nil {
		showFatalError(fmt.Sprintf("Database initialization failed: %v", err))
		os.Exit(1)
	}

	// --setup or -setup: run installer wizard even if already installed (reinstall/repair)
	if len(os.Args) >= 2 {
		arg := strings.ToLower(os.Args[1])
		if arg == "--setup" || arg == "-setup" || arg == "/setup" {
			installer.RunInstaller(db, embeddedBinaries, appVersion)
			return
		}
	}

	// CLI mode: any other arguments run the gitm CLI
	if len(os.Args) > 1 {
		runCLI()
		return
	}

	// Show wizard when running from setup location (bin\, downloads) - not from installed Program Files
	// This ensures bin\GitMultiverse.exe always shows the installer wizard
	if isRunningFromSetupLocation() || !isAlreadyInstalled() {
		installer.RunInstaller(db, embeddedBinaries, appVersion)
		return
	}

	// Normal launch: run GUI (from Program Files install or desktop shortcut)
	runGUI()
}

func isRunningFromSetupLocation() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Dir(exe)
	base := filepath.Base(dir)
	// Running from bin\, or from a non-install path (not Program Files\GitMultiverse)
	return base == "bin" || strings.ToLower(base) != "gitmultiverse"
}

func isAlreadyInstalled() bool {
	targetPath := `C:\Program Files\GitMultiverse\GitMultiverse.exe`
	_, err := os.Stat(targetPath)
	return err == nil
}

func runCLI() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runGUI() {
	if err := ui.RunApp(db, cfg); err != nil {
		showFatalError(fmt.Sprintf("Failed to start: %v", err))
		os.Exit(1)
	}
}

// showFatalError displays an error to the user (Windows GUI has no console).
func showFatalError(msg string) {
	log.Print(msg)
	if runtime.GOOS == "windows" {
		// Use MessageBox when built with windowsgui
		showMessageBox(msg)
	}
}

func showMessageBox(msg string) {
	// Use syscall to show MessageBox - avoids importing walk (which might fail)
	user32 := syscall.NewLazyDLL("user32.dll")
	msgBox := user32.NewProc("MessageBoxW")
	msgPtr, _ := syscall.UTF16PtrFromString(msg)
	titlePtr, _ := syscall.UTF16PtrFromString("GitMultiverse Error")
	msgBox.Call(0, uintptr(unsafe.Pointer(msgPtr)), uintptr(unsafe.Pointer(titlePtr)), 0x10) // MB_OK | MB_ICONERROR
}
