package main

import (
	"embed"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/cmd"
	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"gorm.io/gorm"
)

//go:embed all:dist
var frontendAssets embed.FS

//go:embed bin/*
var embeddedBinaries embed.FS

const appName = "GitMultiverse"

var appVersion = "2.2.0"

var (
	db  *gorm.DB
	cfg *config.Config
)

func main() {
	defer func() {
		if r := recover(); r != nil {
			platformShowFatalError(fmt.Sprintf("GitMultiverse crashed: %v", r))
			os.Exit(1)
		}
	}()

	if len(os.Args) >= 2 {
		arg := strings.ToLower(os.Args[1])
		if arg == "--classic-uninstall" || arg == "-classic-uninstall" || arg == "/classic-uninstall" {
			platformRunUninstaller()
			return
		}
		if arg == "--uninstall" || arg == "-uninstall" || arg == "/uninstall" {
			if platformNeedsElevationForUninstall() {
				return
			}
			cfg = config.NewConfig()
			runGUI("uninstaller", false)
			return
		}
	}

	var err error
	cfg = config.NewConfig()
	db, err = config.InitializeDB(cfg)
	if err != nil {
		platformShowFatalError(fmt.Sprintf("Database initialization failed: %v", err))
		os.Exit(1)
	}

	if len(os.Args) >= 2 {
		arg := strings.ToLower(os.Args[1])
		if arg == "--classic-setup" || arg == "-classic-setup" || arg == "/classic-setup" {
			platformRunInstaller(db, embeddedBinaries, appVersion)
			return
		}
		if arg == "--setup" || arg == "-setup" || arg == "/setup" {
			runGUI("installer", true)
			return
		}
	}

	// CLI mode: delegate commands unless explicitly launching desktop window
	if len(os.Args) > 1 {
		first := strings.ToLower(os.Args[1])
		if first != "--gui" && first != "--workbench" {
			runCLI()
			return
		}
		runGUI("workbench", !platformIsAlreadyInstalled())
		return
	}

	// No arguments: if launched from Downloads/bin/uninstalled setup exe on Windows, boot into the dark Setup Wizard.
	// When launched from installed Desktop shortcut (or Unix desktop), open the Workbench directly.
	if platformShouldAutoRunInstallerOnLaunch() {
		runGUI("installer", true)
		return
	}

	runGUI("workbench", !platformIsAlreadyInstalled())
}

func runCLI() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runGUI(bootMode string, showSetupBanner bool) {
	app := NewApp(db, cfg, bootMode, showSetupBanner)
	title := "GitMultiverse"
	var width, height int
	minWidth, minHeight := 960, 640
	maxWidth, maxHeight := 0, 0
	windowState := options.Normal
	bgColor := &options.RGBA{R: 22, G: 25, B: 32, A: 1}
	winTheme := windows.Dark
	switch bootMode {
	case "installer":
		title = "Setup - GitMultiverse"
		width, height = 580, 440
		minWidth, minHeight = 560, 420
		maxWidth, maxHeight = 640, 490
		bgColor = &options.RGBA{R: 240, G: 240, B: 240, A: 1}
		winTheme = windows.Light
	case "uninstaller":
		title = "Uninstall - GitMultiverse"
		width, height = 540, 360
		minWidth, minHeight = 520, 340
		maxWidth, maxHeight = 600, 420
		bgColor = &options.RGBA{R: 240, G: 240, B: 240, A: 1}
		winTheme = windows.Light
	default:
		savedUI := LoadWorkbenchUIState()
		width = savedUI.WindowWidth
		height = savedUI.WindowHeight
		if savedUI.Maximized {
			windowState = options.Maximised
		}
		if savedUI.Theme == "light" {
			bgColor = &options.RGBA{R: 248, G: 250, B: 252, A: 1}
			winTheme = windows.Light
		}
	}
	var singleLock *options.SingleInstanceLock
	if bootMode == "workbench" {
		singleLock = &options.SingleInstanceLock{
			UniqueId: "com.gitmultiverse.workbench",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				if app.ctx != nil {
					wailsRuntime.WindowUnminimise(app.ctx)
					wailsRuntime.WindowShow(app.ctx)
				}
			},
		}
	}
	err := wails.Run(&options.App{
		Title:              title,
		Width:              width,
		Height:             height,
		MinWidth:           minWidth,
		MinHeight:          minHeight,
		MaxWidth:           maxWidth,
		MaxHeight:          maxHeight,
		WindowStartState:   windowState,
		Frameless:          runtime.GOOS == "windows",
		BackgroundColour:   bgColor,
		SingleInstanceLock: singleLock,
		AssetServer: &assetserver.Options{
			Assets: frontendAssets,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                winTheme,
		},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
			About: &mac.AboutInfo{
				Title:   "GitMultiverse",
				Message: "Cross-Platform Multi-Account Git Identity & Transport Manager",
			},
		},
		Linux: &linux.Options{
			ProgramName:      "GitMultiverse",
			WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
		},
	})
	if err != nil {
		platformShowFatalError(fmt.Sprintf("Failed to start GitMultiverse: %v", err))
		os.Exit(1)
	}
}
