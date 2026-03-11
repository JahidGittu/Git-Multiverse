//go:build darwin || linux
// +build darwin linux

// GitMultiverse Installer - same wizard as Windows .exe, for macOS and Linux
// Run this binary to install GitMultiverse with the full 5-step wizard.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/installertui"
)

var version = "1.3.0"

func main() {
	if len(os.Args) >= 2 {
		arg := strings.ToLower(os.Args[1])
		if arg == "--uninstall" || arg == "-uninstall" || arg == "/uninstall" {
			if err := installertui.RunUninstaller(); err != nil {
				fmt.Fprintf(os.Stderr, "Uninstall error: %v\n", err)
				os.Exit(1)
			}
			return
		}
	}

	cfg := config.NewConfig()
	db, err := config.InitializeDB(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Database initialization failed: %v\n", err)
		os.Exit(1)
	}

	// Find binary directory (same dir as this executable, or current dir)
	exe, _ := os.Executable()
	binDir := filepath.Dir(exe)
	// If running from current dir (e.g. ./GitMultiverse), use current dir
	if abs, err := filepath.Abs(binDir); err == nil {
		binDir = abs
	}

	if err := installertui.RunInstaller(db, binDir, version); err != nil {
		fmt.Fprintf(os.Stderr, "Installation failed: %v\n", err)
		os.Exit(1)
	}
}
