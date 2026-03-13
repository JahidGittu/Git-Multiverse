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

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"
	"gorm.io/gorm"
)

// stringListModel implements walk.ListModel for a slice of strings.
type stringListModel struct {
	walk.ListModelBase
	items []string
}

func (m *stringListModel) ItemCount() int { return len(m.items) }
func (m *stringListModel) Value(index int) interface{} {
	if index < 0 || index >= len(m.items) {
		return ""
	}
	return m.items[index]
}
func (m *stringListModel) SetItems(items []string) {
	m.items = items
	m.PublishItemsReset()
}

func getConfigDirForUI() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, ".config", "gitmultiverse")
}

// pathWithBrowseFolder returns an HBox: LineEdit + Browse button for folder selection.
func pathWithBrowseFolder(assignTo **walk.LineEdit, initialPath string, owner walk.Form) declarative.Composite {
	return declarative.Composite{
		Layout: declarative.HBox{MarginsZero: true},
		Children: []declarative.Widget{
			declarative.LineEdit{
				AssignTo: assignTo,
				Text:     initialPath,
			},
			declarative.PushButton{
				Text:    "Browse...",
				MinSize: declarative.Size{Width: 70, Height: 22},
				OnClicked: func() {
					initDir := initialPath
					if initDir == "" {
						initDir, _ = os.Getwd()
					}
					if assignTo != nil && *assignTo != nil && (*assignTo).Text() != "" {
						txt := (*assignTo).Text()
						if fi, err := os.Stat(txt); err == nil && !fi.IsDir() {
							initDir = filepath.Dir(txt)
						} else {
							initDir = txt
						}
					}
					dlg := walk.FileDialog{
						Title:          "Select folder",
						InitialDirPath: initDir,
					}
					if ok, _ := dlg.ShowBrowseFolder(owner); ok && dlg.FilePath != "" && assignTo != nil && *assignTo != nil {
						(*assignTo).SetText(dlg.FilePath)
					}
				},
			},
		},
	}
}

// pathWithBrowseFileOpen returns an HBox: LineEdit + Browse button for file open.
func pathWithBrowseFileOpen(assignTo **walk.LineEdit, owner walk.Form, title string) declarative.Composite {
	return declarative.Composite{
		Layout: declarative.HBox{MarginsZero: true},
		Children: []declarative.Widget{
			declarative.LineEdit{AssignTo: assignTo},
			declarative.PushButton{
				Text:    "Browse...",
				MinSize: declarative.Size{Width: 70, Height: 22},
				OnClicked: func() {
					initDir := getConfigDirForUI()
					if assignTo != nil && *assignTo != nil && (*assignTo).Text() != "" {
						p := (*assignTo).Text()
						if filepath.IsAbs(p) {
							initDir = filepath.Dir(p)
						}
					}
					dlg := walk.FileDialog{
						Title:          title,
						InitialDirPath: initDir,
						Filter:         "JSON files (*.json)|*.json|All files (*.*)|*.*",
						FilterIndex:    1,
					}
					if ok, _ := dlg.ShowOpen(owner); ok && dlg.FilePath != "" && assignTo != nil && *assignTo != nil {
						(*assignTo).SetText(dlg.FilePath)
					}
				},
			},
		},
	}
}

// pathWithBrowseFileSave returns an HBox: LineEdit + Browse button for file save.
func pathWithBrowseFileSave(assignTo **walk.LineEdit, initialPath string, owner walk.Form, title string) declarative.Composite {
	return declarative.Composite{
		Layout: declarative.HBox{MarginsZero: true},
		Children: []declarative.Widget{
			declarative.LineEdit{
				AssignTo: assignTo,
				Text:     initialPath,
			},
			declarative.PushButton{
				Text:    "Browse...",
				MinSize: declarative.Size{Width: 70, Height: 22},
				OnClicked: func() {
					initDir := filepath.Dir(initialPath)
					if assignTo != nil && *assignTo != nil && (*assignTo).Text() != "" {
						p := (*assignTo).Text()
						if filepath.IsAbs(p) {
							initDir = filepath.Dir(p)
						}
					}
					dlg := walk.FileDialog{
						Title:          title,
						InitialDirPath: initDir,
						FilePath:       filepath.Base(initialPath),
						Filter:         "JSON files (*.json)|*.json|All files (*.*)|*.*",
						FilterIndex:    1,
					}
					if ok, _ := dlg.ShowSave(owner); ok && dlg.FilePath != "" && assignTo != nil && *assignTo != nil {
						(*assignTo).SetText(dlg.FilePath)
					}
				},
			},
		},
	}
}

// RunBackupDialog runs the backup export dialog.
func RunBackupDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	var dlg *walk.Dialog
	var outputPath *walk.LineEdit
	var includeKeys *walk.CheckBox
	var password *walk.LineEdit
	var progress *walk.ProgressBar
	var exportBtn *walk.PushButton

	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Backup",
		MinSize:  declarative.Size{Width: 480, Height: 320},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Export all accounts, patterns, and settings to a backup file.",
				TextColor: walk.RGB(60, 60, 60),
			},
			declarative.VSpacer{Size: 12},
			declarative.Label{Text: "Output file:"},
			pathWithBrowseFileSave(&outputPath, filepath.Join(getConfigDirForUI(), "gitmultiverse-backup.json"), owner, "Save backup as"),
			declarative.VSpacer{Size: 8},
			declarative.CheckBox{
				AssignTo: &includeKeys,
				Text:     "Include SSH keys (requires password)",
			},
			declarative.Label{Text: "Password (optional, for encryption):"},
			declarative.LineEdit{AssignTo: &password, PasswordMode: true},
			declarative.VSpacer{Size: 12},
			declarative.ProgressBar{
				AssignTo: &progress,
				Visible:  false,
				MaxValue: 100,
			},
			declarative.VSpacer{Size: 8},
			declarative.PushButton{
				AssignTo: &exportBtn,
				Text:     "Export Backup",
				OnClicked: func() {
					output := outputPath.Text()
					if output == "" {
						walk.MsgBox(owner, "Backup", "Please specify output file path.", walk.MsgBoxIconWarning)
						return
					}
					pwd := password.Text()
					if includeKeys.Checked() && pwd == "" {
						walk.MsgBox(owner, "Backup", "Password required when including SSH keys.", walk.MsgBoxIconWarning)
						return
					}
					if exportBtn != nil {
						exportBtn.SetEnabled(false)
					}
					if progress != nil {
						progress.SetVisible(true)
						progress.SetMarqueeMode(true)
					}
					go func() {
						userRepo := repository.NewUserRepository(db)
						user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
						var backup *services.BackupData
						if err == nil {
							backup, err = services.CreateBackup(db, context.Background(), user.ID, includeKeys.Checked())
						}
						if err == nil && backup != nil {
							err = services.SaveBackup(backup, output, pwd)
						}
						accCount, patCount, ruleCount := 0, 0, 0
						if backup != nil {
							accCount, patCount, ruleCount = len(backup.Accounts), len(backup.Patterns), len(backup.Rules)
						}
						owner.Synchronize(func() {
							if progress != nil {
								progress.SetMarqueeMode(false)
								progress.SetVisible(false)
							}
							if exportBtn != nil {
								exportBtn.SetEnabled(true)
							}
							if err != nil {
								walk.MsgBox(owner, "Backup", "Failed: "+err.Error(), walk.MsgBoxIconError)
								return
							}
							if statusBar != nil {
								statusBar.SetText("Backup saved to " + output)
							}
							walk.MsgBox(owner, "Backup", fmt.Sprintf("Backup saved!\nAccounts: %d\nPatterns: %d\nRules: %d", accCount, patCount, ruleCount), walk.MsgBoxIconInformation)
							dlg.Accept()
						})
					}()
				},
			},
		},
	}.Run(owner)
}

// RunRestoreDialog runs the restore import dialog.
func RunRestoreDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem, onRestore func()) {
	var dlg *walk.Dialog
	var inputPath *walk.LineEdit
	var password *walk.LineEdit
	var progress *walk.ProgressBar
	var importBtn *walk.PushButton

	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Restore",
		MinSize:  declarative.Size{Width: 480, Height: 260},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "Import accounts and settings from a backup file.",
				TextColor: walk.RGB(60, 60, 60),
			},
			declarative.VSpacer{Size: 12},
			declarative.Label{Text: "Backup file:"},
			pathWithBrowseFileOpen(&inputPath, owner, "Select backup file"),
			declarative.Label{Text: "Password (if encrypted):"},
			declarative.LineEdit{AssignTo: &password, PasswordMode: true},
			declarative.VSpacer{Size: 12},
			declarative.ProgressBar{
				AssignTo: &progress,
				Visible:  false,
				MaxValue: 100,
			},
			declarative.VSpacer{Size: 8},
			declarative.PushButton{
				AssignTo: &importBtn,
				Text:     "Import Restore",
				OnClicked: func() {
					input := inputPath.Text()
					if input == "" {
						walk.MsgBox(owner, "Restore", "Please specify backup file path.", walk.MsgBoxIconWarning)
						return
					}
					if walk.MsgBox(owner, "Restore", "Restore will merge or overwrite existing accounts. Continue?", walk.MsgBoxIconQuestion|walk.MsgBoxYesNo) != walk.DlgCmdYes {
						return
					}
					if importBtn != nil {
						importBtn.SetEnabled(false)
					}
					if progress != nil {
						progress.SetVisible(true)
						progress.SetMarqueeMode(true)
					}
					go func() {
						backup, err := services.LoadBackup(input, password.Text())
						var accCount, patCount, ruleCount int
						if backup != nil {
							accCount, patCount, ruleCount = len(backup.Accounts), len(backup.Patterns), len(backup.Rules)
						}
						if err == nil {
							userRepo := repository.NewUserRepository(db)
							user, uErr := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
							if uErr != nil {
								err = uErr
							} else {
								err = services.RestoreBackup(db, context.Background(), user.ID, backup)
							}
						}
						owner.Synchronize(func() {
							if progress != nil {
								progress.SetMarqueeMode(false)
								progress.SetVisible(false)
							}
							if importBtn != nil {
								importBtn.SetEnabled(true)
							}
							if err != nil {
								walk.MsgBox(owner, "Restore", "Failed: "+err.Error(), walk.MsgBoxIconError)
								return
							}
							if statusBar != nil {
								statusBar.SetText("Restore complete")
							}
							if onRestore != nil {
								onRestore()
							}
							walk.MsgBox(owner, "Restore", fmt.Sprintf("Restore complete!\nAccounts: %d\nPatterns: %d\nRules: %d", accCount, patCount, ruleCount), walk.MsgBoxIconInformation)
							dlg.Accept()
						})
					}()
				},
			},
		},
	}.Run(owner)
}

// RunUseDialog runs the switch identity dialog.
func RunUseDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	userRepo := repository.NewUserRepository(db)
	user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	if err != nil {
		walk.MsgBox(owner, "Switch Identity", "Failed: "+err.Error(), walk.MsgBoxIconError)
		return
	}
	accountRepo := repository.NewAccountRepository(db)
	accounts, err := accountRepo.FindByUserID(context.Background(), user.ID)
	if err != nil || len(accounts) == 0 {
		walk.MsgBox(owner, "Switch Identity", "No accounts configured. Add one first.", walk.MsgBoxIconInformation)
		return
	}
	options := make([]string, len(accounts))
	for i, acc := range accounts {
		options[i] = fmt.Sprintf("%s <%s>", acc.Name, acc.Email)
	}
	var dlg *walk.Dialog
	var list *walk.ComboBox
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Switch Identity",
		MinSize:  declarative.Size{Width: 420, Height: 200},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Select account to use:", TextColor: walk.RGB(60, 60, 60)},
			declarative.ComboBox{
				AssignTo: &list,
				Model:    options,
			},
			declarative.VSpacer{Size: 12},
			declarative.PushButton{
				Text: "Switch",
				OnClicked: func() {
					idx := list.CurrentIndex()
					if idx < 0 || idx >= len(accounts) {
						return
					}
					acc := accounts[idx]
					result, err := services.SwitchProfile(db, context.Background(), user.ID, acc.Name, services.ScopeGlobal, "")
					if err != nil {
						walk.MsgBox(owner, "Switch Identity", "Failed: "+err.Error(), walk.MsgBoxIconError)
						return
					}
					if statusBar != nil {
						statusBar.SetText("Switched to " + result.Account)
					}
					walk.MsgBox(owner, "Switch Identity", fmt.Sprintf("Switched to: %s <%s>", result.Account, result.Email), walk.MsgBoxIconInformation)
					dlg.Accept()
				},
			},
		},
	}.Run(owner)
}

// RunRulesDialog runs the directory rules management dialog.
func RunRulesDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	rules, err := services.ListDirectoryRules()
	if err != nil {
		walk.MsgBox(owner, "Rules", "Failed: "+err.Error(), walk.MsgBoxIconError)
		return
	}
	var dlg *walk.Dialog
	var list *walk.ListBox
	items := make([]string, len(rules))
	for i, r := range rules {
		items[i] = fmt.Sprintf("%s → %s", r.Directory, r.AccountName)
	}
	listModel := &stringListModel{items: items}
	userRepo := repository.NewUserRepository(db)
	user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	accountRepo := repository.NewAccountRepository(db)
	accounts, _ := accountRepo.FindByUserID(context.Background(), user.ID)
	accOpts := make([]string, len(accounts))
	for i, a := range accounts {
		accOpts[i] = fmt.Sprintf("%s <%s>", a.Name, a.Email)
	}
	wd, _ := os.Getwd()
	var dirInput *walk.LineEdit
	var accCombo *walk.ComboBox
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Directory Rules",
		MinSize:  declarative.Size{Width: 520, Height: 380},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Rules map directories to accounts. Add a rule to auto-apply identity when entering a folder.", TextColor: walk.RGB(60, 60, 60)},
			declarative.Label{Text: "Rules:"},
			declarative.ListBox{
				AssignTo: &list,
				Model:    listModel,
				MinSize:  declarative.Size{Height: 140},
			},
			declarative.Label{Text: "Add rule:"},
			declarative.Composite{
				Layout: declarative.HBox{},
				Children: []declarative.Widget{
					pathWithBrowseFolder(&dirInput, wd, owner),
					declarative.ComboBox{AssignTo: &accCombo, Model: accOpts},
					declarative.PushButton{
						Text: "Add",
						OnClicked: func() {
							d := dirInput.Text()
							idx := accCombo.CurrentIndex()
							if d == "" || idx < 0 {
								walk.MsgBox(owner, "Rules", "Enter directory and select account.", walk.MsgBoxIconWarning)
								return
							}
							acc := accounts[idx]
							if err := services.AddDirectoryRule(d, acc.Name, acc.Email, acc.Name); err != nil {
								walk.MsgBox(owner, "Rules", "Failed: "+err.Error(), walk.MsgBoxIconError)
								return
							}
							rules, _ = services.ListDirectoryRules()
							items := make([]string, len(rules))
							for i, r := range rules {
								items[i] = fmt.Sprintf("%s → %s", r.Directory, r.AccountName)
							}
							listModel.SetItems(items)
						},
					},
					declarative.PushButton{
						Text: "Remove",
						OnClicked: func() {
							idx := list.CurrentIndex()
							if idx >= 0 && idx < len(rules) {
								services.RemoveDirectoryRule(rules[idx].Directory)
								rules, _ = services.ListDirectoryRules()
								items := make([]string, len(rules))
								for i, r := range rules {
									items[i] = fmt.Sprintf("%s → %s", r.Directory, r.AccountName)
								}
								listModel.SetItems(items)
							}
						},
					},
				},
			},
		},
	}.Run(owner)
}

// RunInitDialog runs the init repository dialog.
func RunInitDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	userRepo := repository.NewUserRepository(db)
	user, err := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	if err != nil {
		walk.MsgBox(owner, "Init", "Failed: "+err.Error(), walk.MsgBoxIconError)
		return
	}
	accountRepo := repository.NewAccountRepository(db)
	accounts, err := accountRepo.FindByUserID(context.Background(), user.ID)
	if err != nil || len(accounts) == 0 {
		walk.MsgBox(owner, "Init", "No accounts configured. Add one first.", walk.MsgBoxIconInformation)
		return
	}
	options := make([]string, len(accounts))
	for i, acc := range accounts {
		options[i] = fmt.Sprintf("%s <%s>", acc.Name, acc.Email)
	}
	wd, _ := os.Getwd()
	var dlg *walk.Dialog
	var pathEdit *walk.LineEdit
	var accCombo *walk.ComboBox
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Init Repository",
		MinSize:  declarative.Size{Width: 440, Height: 220},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Path:", TextColor: walk.RGB(60, 60, 60)},
			pathWithBrowseFolder(&pathEdit, wd, owner),
			declarative.Label{Text: "Account:"},
			declarative.ComboBox{AssignTo: &accCombo, Model: options},
			declarative.VSpacer{Size: 12},
			declarative.PushButton{
				Text: "Initialize",
				OnClicked: func() {
					p := pathEdit.Text()
					if p == "" {
						p = "."
					}
					idx := accCombo.CurrentIndex()
					if idx < 0 || idx >= len(accounts) {
						walk.MsgBox(owner, "Init", "Select an account.", walk.MsgBoxIconWarning)
						return
					}
					acc := accounts[idx]
					// Run git init
					cmd := exec.Command("git", "init", p)
					if err := cmd.Run(); err != nil {
						walk.MsgBox(owner, "Init", "git init failed: "+err.Error(), walk.MsgBoxIconError)
						return
					}
					// Configure local identity in that repo
					services.SwitchProfile(db, context.Background(), user.ID, acc.Name, services.ScopeDir, p)
					if statusBar != nil {
						statusBar.SetText("Initialized " + p)
					}
					walk.MsgBox(owner, "Init", fmt.Sprintf("Initialized '%s' with %s <%s>", p, acc.Name, acc.Email), walk.MsgBoxIconInformation)
					dlg.Accept()
				},
			},
		},
	}.Run(owner)
}

// RunSSHKeysDialog runs the SSH keys management dialog.
func RunSSHKeysDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	userRepo := repository.NewUserRepository(db)
	user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
	sshKeyRepo := repository.NewSSHKeyRepository(db)
	keys, _ := sshKeyRepo.FindByUserID(context.Background(), user.ID)
	items := make([]string, len(keys))
	for i, k := range keys {
		items[i] = fmt.Sprintf("%s (%s) - %s", k.Name, k.KeyType, k.Fingerprint)
	}
	listModel := &stringListModel{items: items}
	var dlg *walk.Dialog
	var list *walk.ListBox
	var nameEdit *walk.LineEdit
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "SSH Keys",
		MinSize:  declarative.Size{Width: 480, Height: 320},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Generate and manage SSH keys.", TextColor: walk.RGB(60, 60, 60)},
			declarative.Label{Text: "Keys:"},
			declarative.ListBox{
				AssignTo: &list,
				Model:    listModel,
				MinSize:  declarative.Size{Height: 120},
			},
			declarative.Label{Text: "Generate new key (name):"},
			declarative.LineEdit{AssignTo: &nameEdit, Text: "id_ed25519_gitm"},
			declarative.PushButton{
				Text: "Copy public key",
				OnClicked: func() {
					idx := list.CurrentIndex()
					if idx < 0 || idx >= len(keys) {
						walk.MsgBox(owner, "SSH Keys", "Select a key first.", walk.MsgBoxIconInformation)
						return
					}
					pub := keys[idx].PublicKey
					if pub == "" {
						walk.MsgBox(owner, "SSH Keys", "No public key available.", walk.MsgBoxIconInformation)
						return
					}
					if err := walk.Clipboard().SetText(pub); err != nil {
						walk.MsgBox(owner, "SSH Keys", "Failed to copy: "+err.Error(), walk.MsgBoxIconError)
						return
					}
					walk.MsgBox(owner, "SSH Keys", "Public key copied to clipboard. Paste into GitHub/GitLab SSH settings.", walk.MsgBoxIconInformation)
				},
			},
			declarative.PushButton{
				Text: "Generate",
				OnClicked: func() {
					name := strings.TrimSpace(nameEdit.Text())
					if name == "" {
						name = "id_ed25519_gitm"
					}
					enc, err := services.NewEncryptionService(user.ID.String())
					if err != nil {
						walk.MsgBox(owner, "SSH Keys", "Failed: "+err.Error(), walk.MsgBoxIconError)
						return
					}
					priv, pub, fp, err := enc.GenerateSSHKeyPair("ed25519", 0)
					if err != nil {
						walk.MsgBox(owner, "SSH Keys", "Failed: "+err.Error(), walk.MsgBoxIconError)
						return
					}
					encPriv, _ := enc.Encrypt(priv)
					k := &models.SSHKey{
						UserID:              user.ID,
						Name:                name,
						PublicKey:           strings.TrimSpace(pub),
						EncryptedPrivateKey: encPriv,
						Fingerprint:         fp,
						KeyType:             "ed25519",
					}
					sshKeyRepo.Create(context.Background(), k)
					keys, _ = sshKeyRepo.FindByUserID(context.Background(), user.ID)
					items := make([]string, len(keys))
					for i, k := range keys {
						items[i] = fmt.Sprintf("%s (%s) - %s", k.Name, k.KeyType, k.Fingerprint)
					}
					listModel.SetItems(items)
					walk.MsgBox(owner, "SSH Keys", "Key generated. Add public key to GitHub/GitLab.", walk.MsgBoxIconInformation)
				},
			},
			declarative.PushButton{
				Text: "Delete",
				OnClicked: func() {
					idx := list.CurrentIndex()
					if idx >= 0 && idx < len(keys) {
						if walk.MsgBox(owner, "Delete", "Delete this key?", walk.MsgBoxIconQuestion|walk.MsgBoxYesNo) == walk.DlgCmdYes {
							sshKeyRepo.Delete(context.Background(), keys[idx].ID)
							keys = append(keys[:idx], keys[idx+1:]...)
							items := make([]string, len(keys))
							for i, k := range keys {
								items[i] = fmt.Sprintf("%s (%s) - %s", k.Name, k.KeyType, k.Fingerprint)
							}
							listModel.SetItems(items)
						}
					}
				},
			},
		},
	}.Run(owner)
}

// RunHooksDialog runs the hooks installation dialog.
func RunHooksDialog(owner walk.Form, statusBar *walk.StatusBarItem) {
	home, _ := os.UserHomeDir()
	globalPath := filepath.Join(home, ".config", "git", "hooks", "pre-commit")
	globalInstalled := false
	if data, err := os.ReadFile(globalPath); err == nil {
		globalInstalled = strings.Contains(string(data), "GitMultiverse")
	}
	status := "Not installed"
	if globalInstalled {
		status = "Installed"
	}
	var dlg *walk.Dialog
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Pre-commit Hooks",
		MinSize:  declarative.Size{Width: 420, Height: 220},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Install Git hooks to validate identity before commit.", TextColor: walk.RGB(60, 60, 60)},
			declarative.Label{Text: fmt.Sprintf("Global hook: %s", status)},
			declarative.PushButton{
				Text: "Install in current repo",
				OnClicked: func() {
					err := services.InstallRepoPreCommitHook(".")
					if err != nil {
						walk.MsgBox(owner, "Hooks", "Failed: "+err.Error(), walk.MsgBoxIconError)
					} else {
						walk.MsgBox(owner, "Hooks", "Installed in current repo.", walk.MsgBoxIconInformation)
					}
				},
			},
			declarative.PushButton{
				Text: "Install globally",
				OnClicked: func() {
					err := services.InstallGlobalPreCommitHook()
					if err != nil {
						walk.MsgBox(owner, "Hooks", "Failed: "+err.Error(), walk.MsgBoxIconError)
					} else {
						walk.MsgBox(owner, "Hooks", "Global hook installed. Set: git config --global core.hooksPath ~/.config/git/hooks", walk.MsgBoxIconInformation)
					}
				},
			},
		},
	}.Run(owner)
}

// RunAuthDialog runs the OAuth import dialog.
func RunAuthDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	var dlg *walk.Dialog
	var tokenEdit *walk.LineEdit
	var providerCombo *walk.ComboBox
	var progress *walk.ProgressBar
	var importBtn *walk.PushButton
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Import from GitHub/GitLab",
		MinSize:  declarative.Size{Width: 440, Height: 300},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Import accounts via Personal Access Token.", TextColor: walk.RGB(60, 60, 60)},
			declarative.Label{Text: "Token:"},
			declarative.LineEdit{AssignTo: &tokenEdit, PasswordMode: true},
			declarative.Label{Text: "Provider:"},
			declarative.ComboBox{AssignTo: &providerCombo, Model: []string{"github", "gitlab"}},
			declarative.VSpacer{Size: 12},
			declarative.ProgressBar{
				AssignTo: &progress,
				Visible:  false,
				MaxValue: 100,
			},
			declarative.VSpacer{Size: 8},
			declarative.PushButton{
				AssignTo: &importBtn,
				Text:     "Import",
				OnClicked: func() {
					t := strings.TrimSpace(tokenEdit.Text())
					if t == "" {
						walk.MsgBox(owner, "Auth", "Enter a token.", walk.MsgBoxIconWarning)
						return
					}
					if importBtn != nil {
						importBtn.SetEnabled(false)
					}
					if progress != nil {
						progress.SetVisible(true)
						progress.SetMarqueeMode(true)
					}
					provider := "github"
					if providerCombo.CurrentIndex() == 1 {
						provider = "gitlab"
					}
					go func() {
						userRepo := repository.NewUserRepository(db)
						user, _ := userRepo.FindOrCreateGuest(context.Background(), "GitMultiverse User")
						var result *services.ImportResult
						var err error
						if provider == "github" {
							result, err = services.ImportFromGitHub(db, context.Background(), user.ID, t)
						} else {
							result, err = services.ImportFromGitLab(db, context.Background(), user.ID, t)
						}
						accCount, patCount := 0, 0
						if result != nil {
							accCount, patCount = result.AccountsCreated, result.PatternsCreated
						}
						owner.Synchronize(func() {
							if progress != nil {
								progress.SetMarqueeMode(false)
								progress.SetVisible(false)
							}
							if importBtn != nil {
								importBtn.SetEnabled(true)
							}
							if err != nil {
								walk.MsgBox(owner, "Auth", "Failed: "+err.Error(), walk.MsgBoxIconError)
								return
							}
							if statusBar != nil {
								statusBar.SetText(fmt.Sprintf("Imported %d accounts", accCount))
							}
							walk.MsgBox(owner, "Auth", fmt.Sprintf("Imported: %d accounts, %d patterns", accCount, patCount), walk.MsgBoxIconInformation)
							dlg.Accept()
						})
					}()
				},
			},
		},
	}.Run(owner)
}

// RunDoctorDialog runs the doctor/diagnostics dialog.
func RunDoctorDialog(owner walk.Form, db *gorm.DB, cfg *config.Config, statusBar *walk.StatusBarItem) {
	results := services.RunDiagnostics(db, context.Background())
	items := make([]string, len(results))
	for i, r := range results {
		icon := "OK"
		if r.Status == "fail" {
			icon = "FAIL"
		} else if r.Status == "warn" {
			icon = "WARN"
		}
		items[i] = fmt.Sprintf("%s  %s: %s", icon, r.Name, r.Message)
	}
	listModel := &stringListModel{items: items}
	var dlg *walk.Dialog
	var list *walk.ListBox
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Doctor",
		MinSize:  declarative.Size{Width: 520, Height: 400},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Diagnose and fix Git configuration.", TextColor: walk.RGB(60, 60, 60)},
			declarative.ListBox{
				AssignTo: &list,
				Model:    listModel,
				MinSize:  declarative.Size{Height: 240},
			},
			declarative.PushButton{
				Text: "Run Again",
				OnClicked: func() {
					results = services.RunDiagnostics(db, context.Background())
					items := make([]string, len(results))
					for i, r := range results {
						icon := "OK"
						if r.Status == "fail" {
							icon = "FAIL"
						} else if r.Status == "warn" {
							icon = "WARN"
						}
						items[i] = fmt.Sprintf("%s  %s: %s", icon, r.Name, r.Message)
					}
					listModel.SetItems(items)
				},
			},
			declarative.PushButton{
				Text: "Auto-Fix",
				OnClicked: func() {
					for _, r := range results {
						if r.CanAutoFix && r.Status != "pass" {
							services.FixDiagnostic(db, context.Background(), r.Name)
						}
					}
					results = services.RunDiagnostics(db, context.Background())
					items := make([]string, len(results))
					for i, r := range results {
						icon := "OK"
						if r.Status == "fail" {
							icon = "FAIL"
						} else if r.Status == "warn" {
							icon = "WARN"
						}
						items[i] = fmt.Sprintf("%s  %s: %s", icon, r.Name, r.Message)
					}
					listModel.SetItems(items)
				},
			},
		},
	}.Run(owner)
}

// RunFixDialog runs the fix commits dialog.
func RunFixDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	wd, _ := os.Getwd()
	var dlg *walk.Dialog
	var pathEdit *walk.LineEdit
	var applyCheck *walk.CheckBox
	var progress *walk.ProgressBar
	var fixBtn *walk.PushButton
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Fix Commits",
		MinSize:  declarative.Size{Width: 460, Height: 260},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Scan and fix wrong-identity commits.", TextColor: walk.RGB(60, 60, 60)},
			declarative.Label{Text: "Repository path:"},
			pathWithBrowseFolder(&pathEdit, wd, owner),
			declarative.CheckBox{AssignTo: &applyCheck, Text: "Apply fixes (rewrite unpushed)"},
			declarative.ProgressBar{
				AssignTo: &progress,
				Visible:  false,
				MaxValue: 100,
			},
			declarative.PushButton{
				AssignTo: &fixBtn,
				Text:     "Scan & Fix",
				OnClicked: func() {
					p := pathEdit.Text()
					if p == "" {
						p = "."
					}
					if fixBtn != nil {
						fixBtn.SetEnabled(false)
					}
					if progress != nil {
						progress.SetVisible(true)
						progress.SetMarqueeMode(true)
					}
					applyFix := applyCheck.Checked()
					go func() {
						mismatched, err := services.FindMismatchedCommits(p, 20)
						var msg string
						if err != nil {
							msg = "Failed: " + err.Error()
						} else if len(mismatched) == 0 {
							msg = "All commits match."
						} else if applyFix {
							acc := mismatched[0]
							fixed, fixErr := services.FixMismatchedCommits(p, acc.ExpectedName, acc.ExpectedEmail, 20)
							if fixErr != nil {
								msg = "Failed: " + fixErr.Error()
							} else {
								msg = fmt.Sprintf("Fixed %d commit(s).", fixed)
							}
						} else {
							msg = fmt.Sprintf("Found %d mismatched. Check Apply to fix.", len(mismatched))
						}
						owner.Synchronize(func() {
							if progress != nil {
								progress.SetMarqueeMode(false)
								progress.SetVisible(false)
							}
							if fixBtn != nil {
								fixBtn.SetEnabled(true)
							}
							if err != nil {
								walk.MsgBox(owner, "Fix", msg, walk.MsgBoxIconError)
							} else {
								walk.MsgBox(owner, "Fix", msg, walk.MsgBoxIconInformation)
							}
						})
					}()
				},
			},
		},
	}.Run(owner)
}

// RunReportDialog runs the repository report dialog.
func RunReportDialog(owner walk.Form, db *gorm.DB, statusBar *walk.StatusBarItem) {
	wd, _ := os.Getwd()
	reportModel := &stringListModel{items: []string{"Click Scan to load."}}
	var dlg *walk.Dialog
	var pathEdit *walk.LineEdit
	var list *walk.ListBox
	var progress *walk.ProgressBar
	var scanBtn *walk.PushButton
	declarative.Dialog{
		AssignTo: &dlg,
		Title:    "Repository Report",
		MinSize:  declarative.Size{Width: 560, Height: 420},
		Layout:   declarative.VBox{},
		Children: []declarative.Widget{
			declarative.Label{Text: "Scan path for identity status.", TextColor: walk.RGB(60, 60, 60)},
			declarative.Label{Text: "Scan path:"},
			pathWithBrowseFolder(&pathEdit, wd, owner),
			declarative.ProgressBar{
				AssignTo: &progress,
				Visible:  false,
				MaxValue: 100,
			},
			declarative.PushButton{
				AssignTo: &scanBtn,
				Text:     "Scan",
				OnClicked: func() {
					p := pathEdit.Text()
					if p == "" {
						p = "."
					}
					if scanBtn != nil {
						scanBtn.SetEnabled(false)
					}
					if progress != nil {
						progress.SetVisible(true)
						progress.SetMarqueeMode(true)
					}
					go func() {
						results, err := services.ScanRepositories(db, context.Background(), p)
						owner.Synchronize(func() {
							if progress != nil {
								progress.SetMarqueeMode(false)
								progress.SetVisible(false)
							}
							if scanBtn != nil {
								scanBtn.SetEnabled(true)
							}
							if err != nil {
								reportModel.SetItems([]string{"Error: " + err.Error()})
								return
							}
							items := make([]string, len(results))
							for i, r := range results {
								status := "OK"
								if r.HasIssue {
									status = r.Status
								}
								items[i] = fmt.Sprintf("%s | %s | %s <%s>", status, r.Path, r.UserName, r.UserEmail)
							}
							reportModel.SetItems(items)
							if list != nil {
								list.Invalidate()
							}
						})
					}()
				},
			},
			declarative.ListBox{
				AssignTo: &list,
				Model:    reportModel,
				MinSize:  declarative.Size{Height: 180},
			},
		},
	}.Run(owner)
}
