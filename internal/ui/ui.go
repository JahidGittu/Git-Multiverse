//go:build windows
// +build windows

package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	if row < 0 || row >= len(m.items) {
		return ""
	}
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

	// Auto-import from Git config when dashboard is empty
	if len(accounts) == 0 {
		discovered, _ := services.ImportGitAccounts(u.ID)
		for _, acc := range discovered {
			_ = accountRepo.Create(context.Background(), &acc)
		}
		accounts, _ = accountRepo.FindByUserID(context.Background(), u.ID)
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

func refreshAccountsTable(table *walk.TableView, countLabel *walk.Label, model *AccountModel) {
	if model == nil {
		return
	}
	_ = model.Refresh()
	if countLabel != nil {
		countLabel.SetText(fmt.Sprintf("%d account(s)", len(model.items)))
	}
	if table != nil {
		table.Invalidate()
	}
}

func RunApp(db *gorm.DB, cfg *config.Config) error {
	var mainWindow *walk.MainWindow
	var statusBar *walk.StatusBarItem
	var cliStatusLabel *walk.Label
	var accountTable *walk.TableView
	var accountCountLabel *walk.Label
	var accountsPanel *walk.Composite
	var cliPanel *walk.Composite
	var clonePanel *walk.Composite
	var detectPanel *walk.Composite
	var model *AccountModel

	model = &AccountModel{db: db}
	model.Refresh()

	// Build CLI panel children (categories and cards)
	cliCategories := CLIReference()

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
					declarative.VSpacer{Size: 24},
					declarative.PushButton{
						Text:      "Accounts",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() {
							if accountsPanel != nil {
								accountsPanel.SetVisible(true)
							}
							if cliPanel != nil {
								cliPanel.SetVisible(false)
							}
							if clonePanel != nil {
								clonePanel.SetVisible(false)
							}
							if detectPanel != nil {
								detectPanel.SetVisible(false)
							}
							if statusBar != nil {
								statusBar.SetText("Ready")
							}
						},
					},
					declarative.PushButton{
						Text:      "CLI Reference",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() {
							if accountsPanel != nil {
								accountsPanel.SetVisible(false)
							}
							if cliPanel != nil {
								cliPanel.SetVisible(true)
							}
							if clonePanel != nil {
								clonePanel.SetVisible(false)
							}
							if detectPanel != nil {
								detectPanel.SetVisible(false)
							}
							if statusBar != nil {
								statusBar.SetText("CLI Reference")
							}
						},
					},
					declarative.PushButton{
						Text:      "Clone repository",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() {
							if accountsPanel != nil {
								accountsPanel.SetVisible(false)
							}
							if cliPanel != nil {
								cliPanel.SetVisible(false)
							}
							if clonePanel != nil {
								clonePanel.SetVisible(true)
							}
							if detectPanel != nil {
								detectPanel.SetVisible(false)
							}
							if statusBar != nil {
								statusBar.SetText("Clone repository")
							}
						},
					},
					declarative.PushButton{
						Text:      "Detect account",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() {
							if accountsPanel != nil {
								accountsPanel.SetVisible(false)
							}
							if cliPanel != nil {
								cliPanel.SetVisible(false)
							}
							if clonePanel != nil {
								clonePanel.SetVisible(false)
							}
							if detectPanel != nil {
								detectPanel.SetVisible(true)
							}
							if statusBar != nil {
								statusBar.SetText("Detect account")
							}
						},
					},
					declarative.PushButton{
						Text:      "Switch identity",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunUseDialog(mainWindow, db, statusBar) },
					},
					declarative.PushButton{
						Text:      "Rules",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunRulesDialog(mainWindow, db, statusBar) },
					},
					declarative.PushButton{
						Text:      "Init repo",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunInitDialog(mainWindow, db, statusBar) },
					},
					declarative.PushButton{
						Text:      "SSH Keys",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunSSHKeysDialog(mainWindow, db, statusBar) },
					},
					declarative.PushButton{
						Text:      "Hooks",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunHooksDialog(mainWindow, statusBar) },
					},
					declarative.PushButton{
						Text:      "Auth (OAuth)",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunAuthDialog(mainWindow, db, statusBar) },
					},
					declarative.PushButton{
						Text:      "Doctor",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunDoctorDialog(mainWindow, db, cfg, statusBar) },
					},
					declarative.PushButton{
						Text:      "Fix commits",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunFixDialog(mainWindow, db, statusBar) },
					},
					declarative.PushButton{
						Text:      "Report",
						Font:      declarative.Font{PointSize: 10},
						OnClicked: func() { RunReportDialog(mainWindow, db, statusBar) },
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
			// Main content — top bar + switchable panels
			declarative.Composite{
				Layout: declarative.VBox{Margins: declarative.Margins{Left: 32, Right: 32, Top: 16, Bottom: 32}},
				Children: []declarative.Widget{
					// Top bar — Backup & Restore
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true},
						Children: []declarative.Widget{
							declarative.HSpacer{},
							declarative.PushButton{
								Text:       "Backup",
								ToolTipText: "Export accounts, rules, and settings to a backup file",
								MinSize:    declarative.Size{Width: 90, Height: 32},
								OnClicked: func() {
									RunBackupDialog(mainWindow, db, statusBar)
								},
							},
							declarative.PushButton{
								Text:       "Restore",
								ToolTipText: "Import accounts and settings from a backup file",
								MinSize:    declarative.Size{Width: 90, Height: 32},
								OnClicked: func() {
									RunRestoreDialog(mainWindow, db, statusBar, func() {
										refreshAccountsTable(accountTable, accountCountLabel, model)
									})
								},
							},
						},
					},
					declarative.VSpacer{Size: 16},
					// Accounts panel (default)
					declarative.Composite{
						AssignTo: &accountsPanel,
						Layout:   declarative.VBox{MarginsZero: true},
						Children: []declarative.Widget{
					// Quick Start guide — visible when helpful
					declarative.Composite{
						Background: declarative.SolidColorBrush{Color: walk.RGB(248, 250, 252)},
						Layout:     declarative.VBox{Margins: declarative.Margins{Left: 16, Right: 16, Top: 12, Bottom: 12}},
						Children: []declarative.Widget{
							declarative.Label{
								Text:      "Quick Start",
								Font:      declarative.Font{PointSize: 11, Bold: true},
								TextColor: walk.RGB(50, 50, 50),
							},
							declarative.Label{
								Text:      "1. Add accounts (or Import from Git)  →  2. Use Clone or Detect for repos  →  3. Add Rules for auto-switch  →  4. Backup & Restore in top bar",
								Font:      declarative.Font{PointSize: 9},
								TextColor: walk.RGB(90, 90, 90),
							},
						},
					},
					declarative.VSpacer{Size: 16},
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
								Text:      "Import from Git",
								Font:      declarative.Font{PointSize: 10},
								MinSize:   declarative.Size{Width: 120, Height: 36},
								OnClicked: func() {
									u, _ := repository.NewUserRepository(db).FindOrCreateGuest(context.Background(), "GitMultiverse User")
									accRepo := repository.NewAccountRepository(db)
									discovered, _ := services.ImportGitAccounts(u.ID)
									existing, _ := accRepo.FindByUserID(context.Background(), u.ID)
									existingEmails := make(map[string]bool)
									for _, e := range existing {
										existingEmails[strings.ToLower(strings.TrimSpace(e.Email))] = true
									}
									n := 0
									var lastErr error
									for _, acc := range discovered {
										if existingEmails[strings.ToLower(strings.TrimSpace(acc.Email))] {
											continue
										}
										if err := accRepo.Create(context.Background(), &acc); err != nil {
											lastErr = err
										} else {
											n++
										}
									}
									// When accounts exist (newly imported or already present), ensure model and display are in sync
									if n > 0 {
										existing, _ = accRepo.FindByUserID(context.Background(), u.ID)
									}
									model.items = existing
									model.PublishRowsReset()
									refreshAccountsTable(accountTable, accountCountLabel, model)
									if n > 0 {
										walk.MsgBox(mainWindow, "Import", fmt.Sprintf("Imported %d account(s) from Git config.", n), walk.MsgBoxIconInformation)
									} else if len(discovered) == 0 {
										walk.MsgBox(mainWindow, "Import", "No Git identity found. Set user.name and user.email (git config --global user.email you@example.com)", walk.MsgBoxIconInformation)
									} else if len(existing) > 0 {
										walk.MsgBox(mainWindow, "Import", fmt.Sprintf("Your %d account(s) are already imported and shown below.", len(existing)), walk.MsgBoxIconInformation)
									} else {
										msg := "Could not import accounts. Try adding them manually with \"Add account\"."
										if lastErr != nil {
											msg = fmt.Sprintf("Import failed: %v", lastErr)
										}
										walk.MsgBox(mainWindow, "Import", msg, walk.MsgBoxIconWarning)
									}
								},
							},
							declarative.PushButton{
								Text:      "Add account",
								Font:      declarative.Font{PointSize: 10},
								MinSize:   declarative.Size{Width: 120, Height: 36},
								OnClicked: func() { RunAddAccountDialog(mainWindow, model, db, accountTable, accountCountLabel) },
							},
						},
					},
					declarative.Label{
						AssignTo:  &accountCountLabel,
						Text:      "0 account(s)",
						Font:      declarative.Font{PointSize: 10},
						TextColor: walk.RGB(80, 80, 80),
					},
					declarative.VSpacer{Size: 8},
					declarative.TableView{
						AssignTo:         &accountTable,
						Model:            model,
						AlternatingRowBG: true,
						ColumnsSizable:   true,
						MinSize:          declarative.Size{Width: 580, Height: 200},
						MaxSize:          declarative.Size{Width: 580, Height: 400},
						Columns: []declarative.TableViewColumn{
							{Title: "Name", Width: 160},
							{Title: "Email", Width: 220},
							{Title: "Username", Width: 120},
							{Title: "Provider", Width: 70},
						},
					},
					declarative.VSpacer{Size: 12},
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true},
						Children: []declarative.Widget{
							declarative.PushButton{
								Text:    "Edit",
								MinSize: declarative.Size{Height: 36, Width: 90},
								OnClicked: func() {
									idx := -1
									if accountTable != nil {
										idx = accountTable.CurrentIndex()
									}
									if idx >= 0 && idx < len(model.items) {
										RunEditAccountDialog(mainWindow, model, db, &model.items[idx], accountTable, accountCountLabel)
									}
								},
							},
							declarative.PushButton{
								Text:    "Remove",
								MinSize: declarative.Size{Height: 36, Width: 90},
								OnClicked: func() {
									idx := -1
									if accountTable != nil {
										idx = accountTable.CurrentIndex()
									}
									if idx >= 0 && idx < len(model.items) {
										item := model.items[idx]
										if walk.MsgBox(mainWindow, "Remove account",
											fmt.Sprintf("Remove '%s' and all associated data?", item.Name),
											walk.MsgBoxIconQuestion|walk.MsgBoxYesNo) == walk.DlgCmdYes {
											if err := services.RemoveAccountCompletely(db, context.Background(), item.ID); err != nil {
												walk.MsgBox(mainWindow, "Error", fmt.Sprintf("Failed to remove account: %v", err), walk.MsgBoxIconError)
											} else {
												refreshAccountsTable(accountTable, accountCountLabel, model)
											}
										}
									}
								},
							},
							declarative.HSpacer{},
						},
					},
						},
					},
					// CLI Reference panel (hidden by default)
					declarative.Composite{
						AssignTo: &cliPanel,
						Layout:   declarative.VBox{MarginsZero: true},
						Visible:  false,
						Children: []declarative.Widget{
							declarative.ScrollView{
								Layout:   declarative.VBox{Margins: declarative.Margins{Right: 8}},
								Children: buildCLIPanelChildren(func() walk.Form { return mainWindow }, cliCategories),
							},
						},
					},
					// Clone repository panel (hidden by default)
					buildClonePanel(&clonePanel, mainWindow, statusBar, db, cfg),
					// Detect account panel (hidden by default)
					buildDetectPanel(&detectPanel, mainWindow, statusBar, db, cfg),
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

	// Refresh model and display after UI is built (accounts may have been added by installer or auto-import)
	refreshAccountsTable(accountTable, accountCountLabel, model)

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

func RunAddAccountDialog(owner walk.Form, model *AccountModel, db *gorm.DB, table *walk.TableView, countLabel *walk.Label) {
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
					userRepo := repository.NewUserRepository(db)
					u, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
					if err != nil {
						walk.MsgBox(owner, "Error", fmt.Sprintf("Failed to get user: %v", err), walk.MsgBoxIconError)
						return
					}
					accRepo := repository.NewAccountRepository(db)
					newAcc := &models.Account{
						UserID:   u.ID,
						Name:     strings.TrimSpace(name.Text()),
						Email:    strings.TrimSpace(email.Text()),
						Username: strings.TrimSpace(user.Text()),
						Provider: strings.TrimSpace(provider.Text()),
					}
					if newAcc.Name == "" || newAcc.Email == "" {
						walk.MsgBox(owner, "Error", "Name and email are required.", walk.MsgBoxIconWarning)
						return
					}
					if newAcc.Provider == "" {
						newAcc.Provider = "github"
					}
					if err := accRepo.Create(context.Background(), newAcc); err != nil {
						walk.MsgBox(owner, "Error", fmt.Sprintf("Failed to add account: %v", err), walk.MsgBoxIconError)
						return
					}
					refreshAccountsTable(table, countLabel, model)
					dlg.Accept()
				},
			},
		},
	}.Run(owner)
}

// RunEditAccountDialog allows editing an existing Git identity from the GUI.
func RunEditAccountDialog(owner walk.Form, model *AccountModel, db *gorm.DB, acc *models.Account, table *walk.TableView, countLabel *walk.Label) {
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
					acc.Name = strings.TrimSpace(name.Text())
					acc.Email = strings.TrimSpace(email.Text())
					acc.Username = strings.TrimSpace(user.Text())
					acc.Provider = strings.TrimSpace(provider.Text())
					if acc.Name == "" || acc.Email == "" {
						walk.MsgBox(owner, "Error", "Name and email are required.", walk.MsgBoxIconWarning)
						return
					}
					if acc.Provider == "" {
						acc.Provider = "github"
					}
					accRepo := repository.NewAccountRepository(db)
					if err := accRepo.Update(context.Background(), acc); err != nil {
						walk.MsgBox(owner, "Error", fmt.Sprintf("Failed to update account: %v", err), walk.MsgBoxIconError)
						return
					}
					refreshAccountsTable(table, countLabel, model)
					dlg.Accept()
				},
			},
		},
	}.Run(owner)
}

// buildClonePanel builds the in-app Clone repository panel (no popup).
func buildClonePanel(assignTo **walk.Composite, mainWindow *walk.MainWindow, statusBar *walk.StatusBarItem, db *gorm.DB, cfg *config.Config) declarative.Composite {
	var cloneURL, cloneTarget *walk.LineEdit
	wd, _ := os.Getwd()
	var cloneProgress *walk.ProgressBar
	var cloneResult *walk.Label
	var cloneBtn *walk.PushButton

	return declarative.Composite{
		AssignTo: assignTo,
		Layout:   declarative.VBox{MarginsZero: true},
		Visible:  false,
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Clone repository",
				Font:      declarative.Font{PointSize: 16, Bold: true},
				TextColor: walk.RGB(40, 40, 40),
			},
			declarative.VSpacer{Size: 16},
			declarative.Label{Text: "Remote URL:"},
			declarative.LineEdit{AssignTo: &cloneURL},
			declarative.VSpacer{Size: 8},
			declarative.Label{Text: "Target path (optional):"},
			pathWithBrowseFolder(&cloneTarget, wd, mainWindow),
			declarative.VSpacer{Size: 16},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true},
				Children: []declarative.Widget{
					declarative.PushButton{
						AssignTo: &cloneBtn,
						Text:     "Clone",
						MinSize:  declarative.Size{Width: 120, Height: 36},
						OnClicked: func() {
							url := strings.TrimSpace(cloneURL.Text())
							if url == "" {
								if cloneResult != nil {
									cloneResult.SetText("Please enter a repository URL.")
									cloneResult.SetTextColor(walk.RGB(180, 0, 0))
								}
								return
							}
							args := []string{"clone", url}
							if p := strings.TrimSpace(cloneTarget.Text()); p != "" {
								args = append(args, p)
							}
							if cloneBtn != nil {
								cloneBtn.SetEnabled(false)
							}
							if cloneProgress != nil {
								cloneProgress.SetVisible(true)
								cloneProgress.SetValue(0)
							}
							if cloneResult != nil {
								cloneResult.SetText("Detecting account and cloning...")
								cloneResult.SetTextColor(walk.RGB(80, 80, 80))
							}
							if statusBar != nil {
								statusBar.SetText("Cloning...")
							}
							go func() {
								done := make(chan struct{})
								go func() {
									for i := 10; i <= 90; i += 20 {
										select {
										case <-done:
											return
										default:
											mainWindow.Synchronize(func() {
												if cloneProgress != nil {
													cloneProgress.SetValue(i)
												}
											})
											time.Sleep(400 * time.Millisecond)
										}
									}
								}()
								interceptor := services.NewGitInterceptor(db, cfg)
								err := interceptor.InterceptCommand(args)
								close(done)
								mainWindow.Synchronize(func() {
									if cloneProgress != nil {
										cloneProgress.SetValue(100)
										cloneProgress.SetVisible(false)
									}
									if cloneBtn != nil {
										cloneBtn.SetEnabled(true)
									}
									if cloneResult != nil {
										if err != nil {
											cloneResult.SetText("Error: " + err.Error())
											cloneResult.SetTextColor(walk.RGB(180, 0, 0))
										} else {
											cloneResult.SetText("Successfully cloned.")
											cloneResult.SetTextColor(walk.RGB(0, 128, 0))
										}
									}
									if statusBar != nil {
										if err != nil {
											statusBar.SetText("Clone failed")
										} else {
											statusBar.SetText("Clone complete")
										}
									}
								})
							}()
						},
					},
					declarative.HSpacer{},
				},
			},
			declarative.VSpacer{Size: 8},
			declarative.ProgressBar{
				AssignTo: &cloneProgress,
				Visible:  false,
				MaxValue: 100,
			},
			declarative.VSpacer{Size: 8},
			declarative.Label{
				AssignTo:  &cloneResult,
				Text:      "",
				Font:      declarative.Font{PointSize: 10},
				TextColor: walk.RGB(80, 80, 80),
			},
		},
	}
}

// buildDetectPanel builds the in-app Detect account panel (no popup).
func buildDetectPanel(assignTo **walk.Composite, mainWindow *walk.MainWindow, statusBar *walk.StatusBarItem, db *gorm.DB, cfg *config.Config) declarative.Composite {
	var detectURL *walk.LineEdit
	var detectProgress *walk.ProgressBar
	var detectResult *walk.Label
	var detectBtn *walk.PushButton

	return declarative.Composite{
		AssignTo: assignTo,
		Layout:   declarative.VBox{MarginsZero: true},
		Visible:  false,
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Detect account",
				Font:      declarative.Font{PointSize: 16, Bold: true},
				TextColor: walk.RGB(40, 40, 40),
			},
			declarative.VSpacer{Size: 16},
			declarative.Label{Text: "Repository URL:"},
			declarative.LineEdit{AssignTo: &detectURL},
			declarative.VSpacer{Size: 16},
			declarative.PushButton{
				AssignTo: &detectBtn,
				Text:     "Detect",
				MinSize:  declarative.Size{Width: 120, Height: 36},
				OnClicked: func() {
					url := strings.TrimSpace(detectURL.Text())
					if url == "" {
						if detectResult != nil {
							detectResult.SetText("Please enter a repository URL.")
							detectResult.SetTextColor(walk.RGB(180, 0, 0))
						}
						return
					}
					if detectBtn != nil {
						detectBtn.SetEnabled(false)
					}
					if detectProgress != nil {
						detectProgress.SetVisible(true)
						detectProgress.SetValue(0)
					}
					if detectResult != nil {
						detectResult.SetText("Detecting best account...")
						detectResult.SetTextColor(walk.RGB(80, 80, 80))
					}
					if statusBar != nil {
						statusBar.SetText("Detecting...")
					}
					go func() {
						done := make(chan struct{})
						go func() {
							for i := 10; i <= 90; i += 20 {
								select {
								case <-done:
									return
								default:
									mainWindow.Synchronize(func() {
										if detectProgress != nil {
											detectProgress.SetValue(i)
										}
									})
									time.Sleep(200 * time.Millisecond)
								}
							}
						}()
						interceptor := services.NewGitInterceptor(db, cfg)
						acc, _, conf, err := interceptor.DetectAccount(url)
						close(done)
						mainWindow.Synchronize(func() {
							if detectProgress != nil {
								detectProgress.SetValue(100)
								detectProgress.SetVisible(false)
							}
							if detectBtn != nil {
								detectBtn.SetEnabled(true)
							}
							if detectResult != nil {
								if err != nil {
									detectResult.SetText("Error: " + err.Error())
									detectResult.SetTextColor(walk.RGB(180, 0, 0))
								} else {
									detectResult.SetText(fmt.Sprintf("Detected: %s (%s)\nConfidence: %.1f%%", acc.Name, acc.Email, conf*100))
									detectResult.SetTextColor(walk.RGB(0, 128, 0))
								}
							}
							if statusBar != nil {
								if err != nil {
									statusBar.SetText("Detection failed")
								} else {
									statusBar.SetText("Detection complete")
								}
							}
						})
					}()
				},
			},
			declarative.VSpacer{Size: 8},
			declarative.ProgressBar{
				AssignTo: &detectProgress,
				Visible:  false,
				MaxValue: 100,
			},
			declarative.VSpacer{Size: 8},
			declarative.Label{
				AssignTo:  &detectResult,
				Text:      "",
				Font:      declarative.Font{PointSize: 10},
				TextColor: walk.RGB(80, 80, 80),
			},
		},
	}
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

// RunCLICommandDetailDialog shows full command details as multiple category-wise paragraphs.
func RunCLICommandDetailDialog(owner walk.Form, cmd CLICommand) {
	var dlg *walk.Dialog

	// Build children: each category as a separate paragraph section
	var children []declarative.Widget
	children = append(children, declarative.Label{
		Text:      cmd.Short,
		Font:      declarative.Font{PointSize: 11, Bold: true},
		TextColor: walk.RGB(40, 40, 40),
	})
	children = append(children, declarative.VSpacer{Size: 16})

	addSection := func(title, content string) {
		if content == "" {
			return
		}
		children = append(children, declarative.Label{
			Text:      title,
			Font:      declarative.Font{PointSize: 10, Bold: true},
			TextColor: walk.RGB(60, 60, 60),
		})
		children = append(children, declarative.VSpacer{Size: 4})
		children = append(children, declarative.Label{
			Text:      content,
			Font:      declarative.Font{PointSize: 9},
			TextColor: walk.RGB(80, 80, 80),
		})
		children = append(children, declarative.VSpacer{Size: 12})
	}

	if cmd.Category != "" {
		addSection("Category", cmd.Category)
	}
	addSection("Command", cmd.Use)
	if cmd.SubCommands != "" {
		addSection("Sub Commands", cmd.SubCommands)
	}
	addSection("Overview", cmd.Long)
	if cmd.Problem != "" {
		addSection("Problem", cmd.Problem)
	}
	if cmd.Solutions != "" {
		addSection("Solutions", cmd.Solutions)
	}
	if cmd.Example != "" {
		addSection("Example", cmd.Example)
	}
	if cmd.Aliases != "" {
		addSection("Aliases", cmd.Aliases)
	}

	declarative.Dialog{
		AssignTo: &dlg,
		Title:    cmd.Category + " — " + cmd.Use,
		MinSize:  declarative.Size{Width: 560, Height: 520},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 24, Right: 24, Top: 24, Bottom: 24}},
		Children: []declarative.Widget{
			declarative.ScrollView{
				Layout:   declarative.VBox{MarginsZero: true},
				Children: children,
			},
			declarative.VSpacer{Size: 12},
			declarative.PushButton{
				Text: "Close",
				OnClicked: func() { dlg.Accept() },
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
