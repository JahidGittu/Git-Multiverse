//go:build windows
// +build windows

package main

import (
	"embed"
	"fmt"
	"log"
	"os"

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
	appVersion = "1.1.0"
)

var (
	db  *gorm.DB
	cfg *config.Config
)

func main() {
	var err error
	cfg = config.NewConfig()
	db, err = config.InitializeDB(cfg)
	if err != nil {
		log.Printf("Database initialization warning: %v", err)
	}

	// --setup or -setup: run installer wizard even if already installed (reinstall/repair)
	if len(os.Args) >= 2 {
		arg := os.Args[1]
		if arg == "--setup" || arg == "-setup" || arg == "/setup" {
			installer.RunInstaller(db, embeddedBinaries)
			return
		}
	}

	// CLI mode: any other arguments run the gitm CLI
	if len(os.Args) > 1 {
		runCLI()
		return
	}

	// First run: show installer wizard
	if !isAlreadyInstalled() {
		installer.RunInstaller(db, embeddedBinaries)
		return
	}

	// Normal launch: run GUI
	runGUI()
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
		log.Fatal(err)
	}
}
