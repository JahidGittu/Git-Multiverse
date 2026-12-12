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

var version = "2.1.0"

func main() {
	autoAccept := false
	for _, rawArg := range os.Args[1:] {
		arg := strings.ToLower(rawArg)
		if arg == "--uninstall" || arg == "-uninstall" || arg == "/uninstall" {
			if err := installertui.RunUninstaller(); err != nil {
				fmt.Fprintf(os.Stderr, "Uninstall error: %v\n", err)
				os.Exit(1)
			}
			return
		}
		if arg == "--yes" || arg == "-y" {
			autoAccept = true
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

	if err := installertui.RunInstallerWithOptions(db, binDir, version, autoAccept); err != nil {
		fmt.Fprintf(os.Stderr, "Installation failed: %v\n", err)
		os.Exit(1)
	}
}
