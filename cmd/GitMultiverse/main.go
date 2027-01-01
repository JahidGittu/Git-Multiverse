package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/cmd"
	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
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

//go:embed icon.png
var appIconPNG []byte

const appName = "GitMultiverse"

var appVersion = "3.0.11"

var (
	db  *gorm.DB
	cfg *config.Config
)

func main() {
	defer func() {
		if r := recover(); r != nil {
			services.CaptureDesktopErrorAsync("desktop", "main/panic", "RUNTIME_PANIC", fmt.Sprintf("%v", r), string(debug.Stack()), appVersion)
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
		if arg == "--auth-picker" || arg == "-auth-picker" {
			repoArg, hostArg := parseAuthPickerArgs(os.Args[2:])
			cfg = config.NewConfig()
			db, err = config.InitializeDB(cfg)
			if err != nil {
				platformShowFatalError(fmt.Sprintf("Database initialization failed: %v", err))
				os.Exit(1)
			}
			runGUIWithOptions("auth-picker", false, "", repoArg, hostArg)
			return
		}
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
		initialRepo := ""
		if len(os.Args) >= 3 && !strings.HasPrefix(os.Args[2], "-") {
			initialRepo = os.Args[2]
		}
		runGUIWithOptions("workbench", !platformIsAlreadyInstalled(), initialRepo, "", "")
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

func parseAuthPickerArgs(args []string) (repo, host string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--repo" && i+1 < len(args) {
			repo = args[i+1]
			i++
		} else if strings.HasPrefix(a, "--repo=") {
			repo = strings.TrimPrefix(a, "--repo=")
		} else if a == "--host" && i+1 < len(args) {
			host = args[i+1]
			i++
		} else if strings.HasPrefix(a, "--host=") {
			host = strings.TrimPrefix(a, "--host=")
		}
	}
	return repo, host
}

func runGUI(bootMode string, showSetupBanner bool) {
	runGUIWithOptions(bootMode, showSetupBanner, "", "", "")
}

func runGUIWithOptions(bootMode string, showSetupBanner bool, initialRepo, authRepo, authHost string) {
	app := NewApp(db, cfg, bootMode, showSetupBanner)
	app.InitialRepo = initialRepo
	app.AuthRepo = authRepo
	app.AuthHost = authHost
	title := "GitMultiverse"
	var width, height int
	minWidth, minHeight := 960, 640
	maxWidth, maxHeight := 0, 0
	boundsMargin := 24
	windowState := options.Normal
	bgColor := &options.RGBA{R: 25, G: 34, B: 52, A: 1}
	winTheme := windows.Dark
	switch bootMode {
	case "installer":
		title = "Setup - GitMultiverse"
		width, height = 740, 600
		minWidth, minHeight = 560, 450
		maxWidth, maxHeight = 840, 700
		bgColor = &options.RGBA{R: 245, G: 247, B: 250, A: 1}
		winTheme = windows.Light
	case "uninstaller":
		title = "Uninstall - GitMultiverse"
		width, height = 650, 460
		minWidth, minHeight = 520, 380
		maxWidth, maxHeight = 740, 560
		bgColor = &options.RGBA{R: 245, G: 247, B: 250, A: 1}
		winTheme = windows.Light
	case "auth-picker":
		title = "GitMultiverse - Sign In / Choose Account"
		width, height = 520, 460
		minWidth, minHeight = 440, 360
		maxWidth, maxHeight = 640, 580
		savedUI := LoadWorkbenchUIState()
		switch savedUI.Theme {
		case "light":
			bgColor = &options.RGBA{R: 245, G: 247, B: 250, A: 1}
			winTheme = windows.Light
		case "system":
			winTheme = windows.SystemDefault
		}
	default:
		savedUI := LoadWorkbenchUIState()
		width = savedUI.WindowWidth
		height = savedUI.WindowHeight
		if savedUI.Maximized {
			windowState = options.Maximised
		}
		switch savedUI.Theme {
		case "light":
			bgColor = &options.RGBA{R: 245, G: 247, B: 250, A: 1}
			winTheme = windows.Light
		case "system":
			winTheme = windows.SystemDefault
		}
	}
	startupPlan := platformComputeStartupBounds(width, height, minWidth, minHeight, maxWidth, maxHeight, boundsMargin)
	width, height = startupPlan.Width, startupPlan.Height
	minWidth, minHeight = startupPlan.MinWidth, startupPlan.MinHeight
	maxWidth, maxHeight = startupPlan.MaxWidth, startupPlan.MaxHeight
	var singleLock *options.SingleInstanceLock
	if bootMode == "workbench" {
		singleLock = &options.SingleInstanceLock{
			UniqueId: "com.gitmultiverse.workbench",
			OnSecondInstanceLaunch: func(data options.SecondInstanceData) {
				if app.ctx != nil {
					if len(data.Args) >= 2 {
						last := data.Args[len(data.Args)-1]
						if last != "" && !strings.HasPrefix(last, "-") {
							wailsRuntime.EventsEmit(app.ctx, "open-repo", last)
						}
					}
					wailsRuntime.WindowUnminimise(app.ctx)
					wailsRuntime.WindowShow(app.ctx)
					platformBringWindowToFront(appName)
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
		OnStartup: app.startup,
		OnDomReady: func(ctx context.Context) {
			platformApplyWindowIcon(title)
			platformApplyWindowBoundsAndCenter(
				ctx,
				title,
				width,
				height,
				minWidth,
				minHeight,
				maxWidth,
				maxHeight,
				boundsMargin,
				windowState == options.Maximised,
			)
			if runtime.GOOS == "windows" && wailsRuntime.WindowIsMaximised(ctx) {
				wailsRuntime.WindowExecJS(ctx, `if(window.wails&&window.wails.flags){window.wails.flags.enableResize=false;window.wails.flags.resizeEdge=undefined;}if(document.documentElement.style.cursor.includes('resize')){document.documentElement.style.cursor='';}`)
			}
		},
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
				Icon:    appIconPNG,
			},
		},
		Linux: &linux.Options{
			Icon:             appIconPNG,
			ProgramName:      "GitMultiverse",
			WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
		},
	})
	if err != nil {
		platformShowFatalError(fmt.Sprintf("Failed to start GitMultiverse: %v", err))
		os.Exit(1)
	}
}
