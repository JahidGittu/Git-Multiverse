//go:build windows
// +build windows

package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	"gorm.io/gorm"
)

type AccountModel struct {
	walk.TableModelBase
	items []models.Account
	db    *gorm.DB
}

func (m *AccountModel) RowCount() int {
	return len(m.items)
}

func (m *AccountModel) Value(row, col int) interface{} {
	item := m.items[row]
	switch col {
	case 0:
		return item.Name
	case 1:
		return item.Email
	case 2:
		return item.Username
	case 3:
		return item.Provider
	}
	return ""
}

func (m *AccountModel) Refresh() error {
	// Always scope accounts to the solo-mode guest user so the GUI
	// shows exactly the same identities as the CLI.
	userRepo := repository.NewUserRepository(m.db)
	u, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	if err != nil {
		return err
	}

	accountRepo := repository.NewAccountRepository(m.db)
	accounts, err := accountRepo.FindByUserID(context.Background(), u.ID)
	if err != nil {
		return err
	}

	m.items = accounts
	m.PublishRowsReset()
	return nil
}

// cliAvailable returns true if gitm CLI is available (in PATH or next to this exe / in install bin).
func cliAvailable() bool {
	if _, err := exec.LookPath("gitm"); err == nil {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Dir(exe)
	// Same folder as GitMultiverse.exe (e.g. bin\ or Program Files\GitMultiverse)
	if _, err := os.Stat(filepath.Join(dir, "gitm.exe")); err == nil {
		return true
	}
	// Install layout: GitMultiverse.exe in parent, gitm.exe in bin
	binPath := filepath.Join(dir, "bin", "gitm.exe")
	if _, err := os.Stat(binPath); err == nil {
		return true
	}
	return false
}

func RunApp(db *gorm.DB, cfg *config.Config) error {
	var mainWindow *walk.MainWindow
	var statusBar *walk.StatusBarItem
	var cliStatusLabel *walk.Label
	var accountTable *walk.TableView
	var model *AccountModel

	model = &AccountModel{db: db}
	model.Refresh()

	// Run the main window with a light, native-style theme
	if err := (declarative.MainWindow{
		AssignTo:   &mainWindow,
		Title:      "GitMultiverse - Git Account Manager",
		MinSize:    declarative.Size{Width: 800, Height: 600},
		Size:       declarative.Size{Width: 880, Height: 640},
		Background: declarative.SolidColorBrush{Color: walk.RGB(240, 240, 240)}, // Light gray
		Layout:     declarative.HBox{MarginsZero: true, SpacingZero: true},
		Children: []declarative.Widget{
			// Sidebar — clean and minimal
			declarative.Composite{
				Background: declarative.SolidColorBrush{Color: walk.RGB(250, 250, 250)},
				Layout:     declarative.VBox{Margins: declarative.Margins{Left: 24, Right: 24, Top: 32}},
				MaxSize:    declarative.Size{Width: 220},
				Children: []declarative.Widget{
					declarative.Label{
						Text:      "GitMultiverse",
						Font:      declarative.Font{PointSize: 14, Bold: true},
						TextColor: walk.RGB(50, 50, 50),
					},
					declarative.Label{
						Text:      "Git Account Manager",
						Font:      declarative.Font{PointSize: 9},
						TextColor: walk.RGB(120, 120, 120),
					},
					declarative.VSpacer{Size: 32},
					declarative.PushButton{
						Text: "Accounts",
						Font: declarative.Font{PointSize: 10},
					},
					declarative.PushButton{
						Text:      "Clone repository",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunCloneDialog(mainWindow, statusBar, db, cfg) },
					},
					declarative.PushButton{
						Text:      "Detect account",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunDetectDialog(mainWindow, db, cfg) },
					},
					declarative.VSpacer{},
					declarative.Label{
						AssignTo:  &cliStatusLabel,
						Text:      "CLI: Checking…",
						Font:      declarative.Font{PointSize: 9},
						TextColor: walk.RGB(100, 100, 100),
					},
					declarative.VSpacer{Size: 16},
				},
			},
			// Main content
			declarative.Composite{
				Layout: declarative.VBox{Margins: declarative.Margins{Left: 32, Right: 32, Top: 32, Bottom: 32}},
				Children: []declarative.Widget{
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true},
						Children: []declarative.Widget{
							declarative.Label{
								Text:      "Accounts",
								Font:      declarative.Font{PointSize: 16, Bold: true},
								TextColor: walk.RGB(40, 40, 40),
							},
							declarative.HSpacer{},
							declarative.PushButton{
								Text:      "Add account",
								Font:      declarative.Font{PointSize: 10},
								MinSize:   declarative.Size{Width: 120, Height: 36},
								OnClicked: func() { RunAddAccountDialog(mainWindow, model, db) },
							},
						},
					},
					declarative.VSpacer{Size: 24},
					declarative.TableView{
						AssignTo:         &accountTable,
						Model:            model,
						AlternatingRowBG: true,
						Columns: []declarative.TableViewColumn{
							{Title: "Name", Width: 180},
							{Title: "Email", Width: 240},
							{Title: "Username", Width: 160},
							{Title: "Provider", Width: 100},
						},
					},
					declarative.VSpacer{Size: 20},
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true},
						Children: []declarative.Widget{
							declarative.PushButton{
								Text:    "Edit",
								MinSize: declarative.Size{Height: 36, Width: 90},
								OnClicked: func() {
									idx := accountTable.CurrentIndex()
									if idx >= 0 && idx < len(model.items) {
										RunEditAccountDialog(mainWindow, model, db, &model.items[idx])
									}
								},
							},
							declarative.PushButton{
								Text:    "Remove",
								MinSize: declarative.Size{Height: 36, Width: 90},
								OnClicked: func() {
									idx := accountTable.CurrentIndex()
									if idx >= 0 {
										item := model.items[idx]
										if walk.MsgBox(mainWindow, "Remove account",
											fmt.Sprintf("Remove '%s'?", item.Name),
											walk.MsgBoxIconQuestion|walk.MsgBoxYesNo) == walk.DlgCmdYes {
											db.Delete(&item)
											model.Refresh()
										}
									}
								},
							},
							declarative.HSpacer{},
						},
					},
				},
			},
		},
		StatusBarItems: []declarative.StatusBarItem{
			{
				AssignTo: &statusBar,
				Text:     "Ready",
				Width:    200,
			},
		},
	}.Create()); err != nil {
		return err
	}

	// Center main window on screen
	screenW := int(win.GetSystemMetrics(win.SM_CXSCREEN))
	screenH := int(win.GetSystemMetrics(win.SM_CYSCREEN))
	w, h := 880, 640
	if screenW > w && screenH > h {
		mainWindow.SetBoundsPixels(walk.Rectangle{
			X:      (screenW - w) / 2,
			Y:      (screenH - h) / 2,
			Width:  w,
			Height: h,
		})
	}

	// CLI status: PATH + same-folder / install bin
	go func() {
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		for range tick.C {
			ok := cliAvailable()
			mainWindow.Synchronize(func() {
				if ok {
					cliStatusLabel.SetText("CLI: Connected")
					cliStatusLabel.SetTextColor(walk.RGB(0, 128, 0))
				} else {
					cliStatusLabel.SetText("CLI: Not in PATH")
					cliStatusLabel.SetTextColor(walk.RGB(120, 120, 120))
				}
				statusBar.SetText("Ready")
			})
		}
	}()

	mainWindow.Run()
	return nil
}

func RunAddAccountDialog(owner walk.Form, model *AccountModel, db *gorm.DB) {
	var dlg *walk.Dialog
	var name, email, user, provider *walk.LineEdit

	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Add account",
		MinSize:  declarative.Size{Width: 400, Height: 350},
		Layout:   declarative.Grid{Columns: 2},
		Children: []declarative.Widget{
			declarative.Label{Text: "Profile Name:"},
			declarative.LineEdit{AssignTo: &name},
			declarative.Label{Text: "Email Address:"},
			declarative.LineEdit{AssignTo: &email},
			declarative.Label{Text: "Username:"},
			declarative.LineEdit{AssignTo: &user},
			declarative.Label{Text: "Provider (github, etc):"},
			declarative.LineEdit{AssignTo: &provider, Text: "github"},
			declarative.VSpacer{},
			declarative.PushButton{
				Text: "Save Identity",
				OnClicked: func() {
					accRepo := repository.NewAccountRepository(db)
					userRepo := repository.NewUserRepository(db)
					u, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
					newAcc := &models.Account{
						UserID:   u.ID,
						Name:     name.Text(),
						Email:    email.Text(),
						Username: user.Text(),
						Provider: provider.Text(),
					}
					accRepo.Create(context.Background(), newAcc)
					model.Refresh()
					dlg.Accept()
				},
			},
		},
	}.Run(owner)
}

// RunEditAccountDialog allows editing an existing Git identity from the GUI.
func RunEditAccountDialog(owner walk.Form, model *AccountModel, db *gorm.DB, acc *models.Account) {
	var dlg *walk.Dialog
	var name, email, user, provider *walk.LineEdit

	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Edit account",
		MinSize:  declarative.Size{Width: 400, Height: 350},
		Layout:   declarative.Grid{Columns: 2},
		Children: []declarative.Widget{
			declarative.Label{Text: "Profile Name:"},
			declarative.LineEdit{AssignTo: &name, Text: acc.Name},
			declarative.Label{Text: "Email Address:"},
			declarative.LineEdit{AssignTo: &email, Text: acc.Email},
			declarative.Label{Text: "Username:"},
			declarative.LineEdit{AssignTo: &user, Text: acc.Username},
			declarative.Label{Text: "Provider (github, etc):"},
			declarative.LineEdit{AssignTo: &provider, Text: acc.Provider},
			declarative.VSpacer{},
			declarative.PushButton{
				Text: "Save Changes",
				OnClicked: func() {
					accRepo := repository.NewAccountRepository(db)

					acc.Name = name.Text()
					acc.Email = email.Text()
					acc.Username = user.Text()
					acc.Provider = provider.Text()

					_ = accRepo.Update(context.Background(), acc)
					_ = model.Refresh()
					dlg.Accept()
				},
			},
		},
	}.Run(owner)
}

func RunCloneDialog(owner walk.Form, statusBar *walk.StatusBarItem, db *gorm.DB, cfg *config.Config) {
	var dlg *walk.Dialog
	var url *walk.LineEdit

	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Clone repository",
		MinSize:  declarative.Size{Width: 500, Height: 200},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Enter Remote URL:"},
			declarative.LineEdit{AssignTo: &url},
			declarative.VSpacer{Size: 20},
			declarative.PushButton{
				Text: "Auto-Clone & Configure",
				OnClicked: func() {
					statusBar.SetText("Detecting best identity for clone...")
					interceptor := services.NewGitInterceptor(db, cfg)
					if err := interceptor.InterceptCommand([]string{"clone", url.Text()}); err != nil {
						statusBar.SetText("Clone failed: " + err.Error())
					} else {
						statusBar.SetText("Successfully cloned.")
					}
					dlg.Accept()
				},
			},
		},
	}.Run(owner)
}

func RunDetectDialog(owner walk.Form, db *gorm.DB, cfg *config.Config) {
	var dlg *walk.Dialog
	var url *walk.LineEdit
	var result *walk.Label

	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Detect account",
		MinSize:  declarative.Size{Width: 450, Height: 300},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Enter Repository URL to Detect Optimal Account:"},
			declarative.LineEdit{AssignTo: &url},
			declarative.PushButton{
				Text: "Run AI Detection",
				OnClicked: func() {
					interceptor := services.NewGitInterceptor(db, cfg)
					acc, _, conf, err := interceptor.DetectAccount(url.Text())
					if err != nil {
						result.SetText("No matching identity found.")
					} else {
						result.SetText(fmt.Sprintf("Detected: %s (%s)\nConfidence: %.1f%%", acc.Name, acc.Email, conf*100))
					}
				},
			},
			declarative.VSpacer{Size: 20},
			declarative.Label{
				AssignTo: &result,
				Font:     declarative.Font{Bold: true},
			},
		},
	}.Run(owner)
}
