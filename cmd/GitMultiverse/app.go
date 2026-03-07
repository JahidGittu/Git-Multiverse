//go:build windows
// +build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/google/uuid"
	"golang.org/x/sys/windows/registry"
	"gorm.io/gorm"
)

type App struct {
	ctx           context.Context
	db            *gorm.DB
	cfg           *config.Config
	ShowInstaller bool
	installChan   chan InstallProgress
}

func NewApp(db *gorm.DB, cfg *config.Config, showInstaller bool) *App {
	return &App{
		db:            db,
		cfg:           cfg,
		ShowInstaller: showInstaller,
		installChan:   make(chan InstallProgress, 100),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// --- Types ---

type DashboardStats struct {
	TotalAccounts   int            `json:"totalAccounts"`
	TotalSSHKeys    int            `json:"totalSSHKeys"`
	TotalClones     int            `json:"totalClones"`
	TotalPatterns   int            `json:"totalPatterns"`
	GitVersion      string         `json:"gitVersion"`
	CLIAvailable    bool           `json:"cliAvailable"`
	IsInstalled     bool           `json:"isInstalled"`
	ActiveAccount   string         `json:"activeAccount"`
	RecentClones    []CloneEntry   `json:"recentClones"`
	AccountsByType  map[string]int `json:"accountsByType"`
}

type CloneEntry struct {
	ID             string  `json:"id"`
	URL            string  `json:"url"`
	RepositoryName string  `json:"repositoryName"`
	Provider       string  `json:"provider"`
	AccountName    string  `json:"accountName"`
	Confidence     float64 `json:"confidence"`
	CreatedAt      string  `json:"createdAt"`
}

type DetectResult struct {
	Account    models.AccountResponse `json:"account"`
	PatternStr string                 `json:"pattern"`
	Confidence float64                `json:"confidence"`
}

type RepoScanResult struct {
	Path        string `json:"path"`
	RemoteURL   string `json:"remoteUrl"`
	UserName    string `json:"userName"`
	UserEmail   string `json:"userEmail"`
	AccountName string `json:"accountName"`
	Status      string `json:"status"`
	HasIssue    bool   `json:"hasIssue"`
}

type DiagnosticResult struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Message     string `json:"message"`
	Severity    string `json:"severity"`
	CanAutoFix  bool   `json:"canAutoFix"`
}

type InstallProgress struct {
	Step       int    `json:"step"`
	TotalSteps int    `json:"totalSteps"`
	Message    string `json:"message"`
	Percent    int    `json:"percent"`
	Done       bool   `json:"done"`
	Error      string `json:"error"`
}

type AppSettings struct {
	AutoStart      bool   `json:"autoStart"`
	MinimizeToTray bool   `json:"minimizeToTray"`
	Theme          string `json:"theme"`
	CLIPath        string `json:"cliPath"`
	DatabasePath   string `json:"databasePath"`
	AutoDetect     bool   `json:"autoDetect"`
}

type SystemInfo struct {
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	GoVersion    string `json:"goVersion"`
	GitVersion   string `json:"gitVersion"`
	AppVersion   string `json:"appVersion"`
	InstallPath  string `json:"installPath"`
	ConfigPath   string `json:"configPath"`
	DatabasePath string `json:"databasePath"`
}

// --- Helper ---

func (a *App) getGuestUser() (*models.User, error) {
	userRepo := repository.NewUserRepository(a.db)
	return userRepo.FindOrCreateGuest(a.ctx, "GitMultiverse User")
}

// --- Dashboard ---

func (a *App) GetDashboardStats() (*DashboardStats, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}

	accountRepo := repository.NewAccountRepository(a.db)
	accounts, _ := accountRepo.FindByUserID(a.ctx, user.ID)

	sshKeyRepo := repository.NewSSHKeyRepository(a.db)
	sshKeys, _ := sshKeyRepo.FindByUserID(a.ctx, user.ID)

	patternRepo := repository.NewPatternRepository(a.db)
	patterns, _ := patternRepo.FindAllEnabled(a.ctx)

	var cloneCount int64
	a.db.Model(&models.CloneHistory{}).Where("user_id = ?", user.ID).Count(&cloneCount)

	gitVer := "Not installed"
	if out, err := exec.Command("git", "--version").Output(); err == nil {
		gitVer = strings.TrimSpace(string(out))
	}

	activeAccount := "None"
	for _, acc := range accounts {
		if acc.IsDefault {
			activeAccount = fmt.Sprintf("%s (%s)", acc.Name, acc.Email)
			break
		}
	}

	accountsByType := map[string]int{}
	for _, acc := range accounts {
		accountsByType[acc.Provider]++
	}

	var recentClones []CloneEntry
	var cloneHistories []models.CloneHistory
	a.db.Where("user_id = ?", user.ID).Order("created_at desc").Limit(5).Preload("Account").Find(&cloneHistories)
	for _, ch := range cloneHistories {
		entry := CloneEntry{
			ID:        ch.ID.String(),
			URL:       ch.URL,
			CreatedAt: ch.CreatedAt.Format(time.RFC3339),
		}
		if ch.RepositoryName != nil {
			entry.RepositoryName = *ch.RepositoryName
		}
		if ch.Provider != nil {
			entry.Provider = *ch.Provider
		}
		if ch.Account != nil {
			entry.AccountName = ch.Account.Name
		}
		if ch.ConfidenceScore != nil {
			entry.Confidence = *ch.ConfidenceScore
		}
		recentClones = append(recentClones, entry)
	}

	return &DashboardStats{
		TotalAccounts:  len(accounts),
		TotalSSHKeys:   len(sshKeys),
		TotalClones:    int(cloneCount),
		TotalPatterns:  len(patterns),
		GitVersion:     gitVer,
		CLIAvailable:   appCliAvailable(),
		IsInstalled:    isAlreadyInstalled(),
		ActiveAccount:  activeAccount,
		RecentClones:   recentClones,
		AccountsByType: accountsByType,
	}, nil
}

func (a *App) ShouldShowInstaller() bool {
	return a.ShowInstaller
}

// --- Account CRUD ---

func (a *App) GetAccounts() ([]models.AccountResponse, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	accountRepo := repository.NewAccountRepository(a.db)
	accounts, err := accountRepo.FindByUserID(a.ctx, user.ID)
	if err != nil {
		return nil, err
	}
	responses := make([]models.AccountResponse, len(accounts))
	for i, acc := range accounts {
		responses[i] = acc.ToResponse()
	}
	return responses, nil
}

func (a *App) CreateAccount(input models.CreateAccountInput) (*models.AccountResponse, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	account := &models.Account{
		UserID:      user.ID,
		Name:        input.Name,
		Email:       input.Email,
		Username:    input.Username,
		Provider:    input.Provider,
		AccountType: input.AccountType,
		IsDefault:   input.IsDefault,
		Settings:    input.Settings,
	}
	if input.SSHKeyID != nil {
		id, err := uuid.Parse(*input.SSHKeyID)
		if err == nil {
			account.SSHKeyID = &id
		}
	}
	accountRepo := repository.NewAccountRepository(a.db)
	if err := accountRepo.Create(a.ctx, account); err != nil {
		return nil, err
	}
	if input.Provider != "" {
		domain := providerToDomain(input.Provider)
		if domain != "" {
			pattern := &models.Pattern{
				AccountID:   account.ID,
				PatternType: models.PatternTypeDomain,
				Pattern:     domain,
				Priority:    5,
				IsEnabled:   true,
			}
			patternRepo := repository.NewPatternRepository(a.db)
			patternRepo.Create(a.ctx, pattern)
		}
	}
	resp := account.ToResponse()
	return &resp, nil
}

func (a *App) UpdateAccount(id string, input models.UpdateAccountInput) (*models.AccountResponse, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid account ID")
	}
	accountRepo := repository.NewAccountRepository(a.db)
	account, err := accountRepo.FindByID(a.ctx, uid)
	if err != nil {
		return nil, err
	}
	if input.Name != nil {
		account.Name = *input.Name
	}
	if input.Email != nil {
		account.Email = *input.Email
	}
	if input.Username != nil {
		account.Username = *input.Username
	}
	if input.Provider != nil {
		account.Provider = *input.Provider
	}
	if input.AccountType != nil {
		account.AccountType = *input.AccountType
	}
	if input.IsDefault != nil {
		account.IsDefault = *input.IsDefault
	}
	if err := accountRepo.Update(a.ctx, account); err != nil {
		return nil, err
	}
	resp := account.ToResponse()
	return &resp, nil
}

func (a *App) DeleteAccount(id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	patternRepo := repository.NewPatternRepository(a.db)
	patterns, _ := patternRepo.FindByAccountID(a.ctx, uid)
	for _, p := range patterns {
		patternRepo.Delete(a.ctx, p.ID)
	}
	accountRepo := repository.NewAccountRepository(a.db)
	return accountRepo.Delete(a.ctx, uid)
}

func (a *App) SetDefaultAccount(id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	accountRepo := repository.NewAccountRepository(a.db)
	return accountRepo.SetDefault(a.ctx, uid, user.ID)
}

// --- Complete User/Account Removal ---

func (a *App) RemoveAccountCompletely(id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	return services.RemoveAccountCompletely(a.db, a.ctx, uid)
}

func (a *App) RemoveUserCompletely() error {
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return services.RemoveUserCompletely(a.db, a.ctx, user.ID)
}

// --- SSH Keys ---

func (a *App) GetSSHKeys() ([]models.SSHKeyResponse, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	sshKeyRepo := repository.NewSSHKeyRepository(a.db)
	keys, err := sshKeyRepo.FindByUserID(a.ctx, user.ID)
	if err != nil {
		return nil, err
	}
	responses := make([]models.SSHKeyResponse, len(keys))
	for i, key := range keys {
		responses[i] = key.ToResponse()
	}
	return responses, nil
}

func (a *App) GenerateSSHKey(name, keyType string) (*models.SSHKeyResponse, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	if keyType == "" {
		keyType = "ed25519"
	}
	encService, err := services.NewEncryptionService(user.ID.String())
	if err != nil {
		return nil, err
	}
	privateKey, publicKey, fingerprint, err := encService.GenerateSSHKeyPair(keyType, 0)
	if err != nil {
		return nil, err
	}
	encryptedPrivateKey, err := encService.Encrypt(privateKey)
	if err != nil {
		return nil, err
	}
	sshKey := &models.SSHKey{
		UserID:              user.ID,
		Name:                name,
		PublicKey:            strings.TrimSpace(publicKey),
		EncryptedPrivateKey: encryptedPrivateKey,
		Fingerprint:         fingerprint,
		KeyType:             keyType,
	}
	sshKeyRepo := repository.NewSSHKeyRepository(a.db)
	if err := sshKeyRepo.Create(a.ctx, sshKey); err != nil {
		return nil, err
	}
	resp := sshKey.ToResponse()
	return &resp, nil
}

func (a *App) DeleteSSHKey(id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid SSH key ID")
	}
	sshKeyRepo := repository.NewSSHKeyRepository(a.db)
	return sshKeyRepo.Delete(a.ctx, uid)
}

// --- Patterns ---

func (a *App) GetPatterns() ([]models.PatternResponse, error) {
	patternRepo := repository.NewPatternRepository(a.db)
	patterns, err := patternRepo.FindAllEnabled(a.ctx)
	if err != nil {
		return nil, err
	}
	responses := make([]models.PatternResponse, len(patterns))
	for i, p := range patterns {
		responses[i] = p.ToResponse()
	}
	return responses, nil
}

func (a *App) CreatePattern(input models.CreatePatternInput) (*models.PatternResponse, error) {
	accountID, err := uuid.Parse(input.AccountID)
	if err != nil {
		return nil, fmt.Errorf("invalid account ID")
	}
	pattern := &models.Pattern{
		AccountID:   accountID,
		PatternType: input.PatternType,
		Pattern:     input.Pattern,
		Priority:    input.Priority,
		IsEnabled:   true,
	}
	patternRepo := repository.NewPatternRepository(a.db)
	if err := patternRepo.Create(a.ctx, pattern); err != nil {
		return nil, err
	}
	resp := pattern.ToResponse()
	return &resp, nil
}

func (a *App) DeletePattern(id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid pattern ID")
	}
	patternRepo := repository.NewPatternRepository(a.db)
	return patternRepo.Delete(a.ctx, uid)
}

// --- Detection & Clone ---

func (a *App) DetectAccount(url string) (*DetectResult, error) {
	interceptor := services.NewGitInterceptor(a.db, a.cfg)
	account, pattern, confidence, err := interceptor.DetectAccount(url)
	if err != nil {
		return nil, err
	}
	result := &DetectResult{
		Account:    account.ToResponse(),
		Confidence: confidence,
	}
	if pattern != nil {
		result.PatternStr = fmt.Sprintf("%s: %s", pattern.PatternType, pattern.Pattern)
	}
	return result, nil
}

func (a *App) CloneRepository(url, targetPath string) (string, error) {
	interceptor := services.NewGitInterceptor(a.db, a.cfg)
	if err := interceptor.InterceptCommand([]string{"clone", url, targetPath}); err != nil {
		return "", err
	}
	return fmt.Sprintf("Successfully cloned %s", url), nil
}

// --- Repository Scanner ---

func (a *App) ScanRepositories(rootPath string) ([]RepoScanResult, error) {
	svcResults, err := services.ScanRepositories(a.db, a.ctx, rootPath)
	if err != nil {
		return nil, err
	}
	results := make([]RepoScanResult, len(svcResults))
	for i, r := range svcResults {
		results[i] = RepoScanResult{
			Path:        r.Path,
			RemoteURL:   r.RemoteURL,
			UserName:    r.UserName,
			UserEmail:   r.UserEmail,
			AccountName: r.AccountName,
			Status:      r.Status,
			HasIssue:    r.HasIssue,
		}
	}
	return results, nil
}

// --- Config Doctor ---

func (a *App) RunDiagnostics() ([]DiagnosticResult, error) {
	results := services.RunDiagnostics(a.db, a.ctx)
	converted := make([]DiagnosticResult, len(results))
	for i, r := range results {
		converted[i] = DiagnosticResult{
			Name:       r.Name,
			Status:     r.Status,
			Message:    r.Message,
			Severity:   r.Severity,
			CanAutoFix: r.CanAutoFix,
		}
	}
	return converted, nil
}

func (a *App) FixDiagnostic(name string) error {
	return services.FixDiagnostic(a.db, a.ctx, name)
}

// --- Audit Logs ---

func (a *App) GetAuditLogs() ([]models.AuditLogResponse, error) {
	var logs []models.AuditLog
	result := a.db.Order("created_at desc").Limit(100).Find(&logs)
	if result.Error != nil {
		return nil, result.Error
	}
	responses := make([]models.AuditLogResponse, len(logs))
	for i, l := range logs {
		responses[i] = l.ToResponse()
	}
	return responses, nil
}

// --- Clone History ---

func (a *App) GetCloneHistory() ([]CloneEntry, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	var histories []models.CloneHistory
	a.db.Where("user_id = ?", user.ID).Order("created_at desc").Limit(50).Preload("Account").Find(&histories)
	entries := make([]CloneEntry, len(histories))
	for i, ch := range histories {
		entries[i] = CloneEntry{
			ID:        ch.ID.String(),
			URL:       ch.URL,
			CreatedAt: ch.CreatedAt.Format(time.RFC3339),
		}
		if ch.RepositoryName != nil {
			entries[i].RepositoryName = *ch.RepositoryName
		}
		if ch.Provider != nil {
			entries[i].Provider = *ch.Provider
		}
		if ch.Account != nil {
			entries[i].AccountName = ch.Account.Name
		}
		if ch.ConfidenceScore != nil {
			entries[i].Confidence = *ch.ConfidenceScore
		}
	}
	return entries, nil
}

// --- System Info ---

func (a *App) GetSystemInfo() (*SystemInfo, error) {
	gitVer := "Not installed"
	if out, err := exec.Command("git", "--version").Output(); err == nil {
		gitVer = strings.TrimSpace(string(out))
	}
	home, _ := os.UserHomeDir()
	return &SystemInfo{
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		GoVersion:    runtime.Version(),
		GitVersion:   gitVer,
		AppVersion:   appVersion,
		InstallPath:  `C:\Program Files\GitMultiverse`,
		ConfigPath:   filepath.Join(home, ".config", "gitmultiverse"),
		DatabasePath: a.cfg.Database.DSN,
	}, nil
}

// --- Settings ---

func (a *App) GetSettings() (*AppSettings, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	settings := &AppSettings{
		Theme:        "dark",
		AutoDetect:   true,
		DatabasePath: a.cfg.Database.DSN,
	}
	if user.Settings != nil {
		if v, ok := user.Settings["autoStart"].(bool); ok {
			settings.AutoStart = v
		}
		if v, ok := user.Settings["minimizeToTray"].(bool); ok {
			settings.MinimizeToTray = v
		}
		if v, ok := user.Settings["theme"].(string); ok {
			settings.Theme = v
		}
	}
	return settings, nil
}

func (a *App) UpdateSettings(settings AppSettings) error {
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	if user.Settings == nil {
		user.Settings = models.MapJSON{}
	}
	user.Settings["autoStart"] = settings.AutoStart
	user.Settings["minimizeToTray"] = settings.MinimizeToTray
	user.Settings["theme"] = settings.Theme
	user.Settings["autoDetect"] = settings.AutoDetect
	userRepo := repository.NewUserRepository(a.db)
	return userRepo.Update(a.ctx, user)
}

// --- Installation ---

func (a *App) RunInstallation(targetDir string) error {
	if targetDir == "" {
		targetDir = `C:\Program Files\GitMultiverse`
	}
	go a.performInstallation(targetDir)
	return nil
}

func (a *App) GetInstallProgress() *InstallProgress {
	select {
	case p := <-a.installChan:
		return &p
	default:
		return nil
	}
}

func (a *App) performInstallation(targetDir string) {
	total := 12
	send := func(step, pct int, msg string) {
		a.installChan <- InstallProgress{Step: step, TotalSteps: total, Message: msg, Percent: pct}
	}

	// 1. Detect Git
	send(1, 2, "Detecting Git installation...")
	time.Sleep(300 * time.Millisecond)
	if _, err := exec.Command("git", "--version").Output(); err != nil {
		a.installChan <- InstallProgress{Step: 1, TotalSteps: total, Message: "Git not found!", Percent: 2, Error: "Git is not installed. Please install Git first."}
		return
	}

	// 2. Create directories
	send(2, 10, "Creating installation directories...")
	os.MkdirAll(targetDir, 0755)
	binDir := filepath.Join(targetDir, "bin")
	os.MkdirAll(binDir, 0755)
	time.Sleep(200 * time.Millisecond)

	// 3. Install CLI (gitm.exe)
	send(3, 20, "Installing CLI tools (gitm.exe)...")
	appRestoreBinary("bin/gitm.exe", filepath.Join(binDir, "gitm.exe"))
	time.Sleep(300 * time.Millisecond)

	// 4. Install background server
	send(4, 30, "Installing background server...")
	appRestoreBinary("bin/gitmultiverse-server.exe", filepath.Join(binDir, "gitmultiverse-server.exe"))
	time.Sleep(300 * time.Millisecond)

	// 5. Install Git interceptor
	send(5, 40, "Installing Git interceptor...")
	appRestoreBinary("bin/git-interceptor.exe", filepath.Join(binDir, "git-interceptor.exe"))
	time.Sleep(200 * time.Millisecond)

	// 6. Import existing Git accounts (skip if already imported in wizard)
	send(6, 50, "Importing existing Git accounts...")
	user, _ := a.getGuestUser()
	if user != nil {
		accounts, _ := services.ImportGitAccounts(user.ID)
		accRepo := repository.NewAccountRepository(a.db)
		for _, acc := range accounts {
			var existing models.Account
			if a.db.WithContext(a.ctx).Where("user_id = ? AND email = ?", user.ID, acc.Email).First(&existing).Error != nil {
				_ = accRepo.Create(a.ctx, &acc)
			}
		}
	}
	time.Sleep(400 * time.Millisecond)

	// 7. Import SSH keys
	send(7, 58, "Importing SSH keys...")
	if user != nil {
		sshKeys, _ := services.DiscoverSSHKeys()
		if len(sshKeys) > 0 {
			sshKeyRepo := repository.NewSSHKeyRepository(a.db)
			for _, key := range sshKeys {
				key.UserID = user.ID
				key.EncryptedPrivateKey = "imported-public-only"
				sshKeyRepo.Create(a.ctx, &key)
			}
		}
	}
	time.Sleep(300 * time.Millisecond)

	// 8. Set default Git identity (if accounts imported)
	send(8, 65, "Setting default Git identity...")
	appSetDefaultAccount(a.db, a.ctx, user)
	time.Sleep(200 * time.Millisecond)

	// 9. Copy main app, add to PATH, create shortcuts
	send(9, 78, "Configuring environment (PATH, shortcuts)...")
	self, _ := os.Executable()
	selfData, _ := os.ReadFile(self)
	appPath := filepath.Join(targetDir, "GitMultiverse.exe")
	os.WriteFile(appPath, selfData, 0755)
	appAddToSystemPATH(binDir)
	appCreateShortcuts(appPath)
	time.Sleep(400 * time.Millisecond)

	// 10. Install PowerShell prompt integration
	send(10, 88, "Installing shell prompt integration...")
	appInstallPowerShellPrompt(binDir)
	time.Sleep(200 * time.Millisecond)

	// 11. Broadcast environment change (PATH visible in new terminals)
	send(11, 95, "Refreshing environment...")
	appBroadcastEnvChange()
	time.Sleep(200 * time.Millisecond)

	send(12, 100, "Installation complete!")
	a.installChan <- InstallProgress{Step: total, TotalSteps: total, Message: "Installation complete!", Percent: 100, Done: true}
}

// --- Import ---

func (a *App) ImportGitAccounts() (int, error) {
	user, err := a.getGuestUser()
	if err != nil {
		return 0, err
	}
	accounts, err := services.ImportGitAccounts(user.ID)
	if err != nil {
		return 0, err
	}
	accRepo := repository.NewAccountRepository(a.db)
	count := 0
	for _, acc := range accounts {
		if err := accRepo.Create(a.ctx, &acc); err == nil {
			count++
		}
	}
	return count, nil
}

func (a *App) DiscoverSSHKeys() ([]models.SSHKeyResponse, error) {
	keys, err := services.DiscoverSSHKeys()
	if err != nil {
		return nil, err
	}
	responses := make([]models.SSHKeyResponse, len(keys))
	for i, key := range keys {
		responses[i] = key.ToResponse()
	}
	return responses, nil
}

// --- Helpers ---

func appCliAvailable() bool {
	if _, err := exec.LookPath("gitm"); err == nil {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(dir, "gitm.exe")); err == nil {
		return true
	}
	binPath := filepath.Join(dir, "bin", "gitm.exe")
	if _, err := os.Stat(binPath); err == nil {
		return true
	}
	return false
}

func appRestoreBinary(src, dest string) error {
	data, err := embeddedBinaries.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0755)
}

func appAddToSystemPATH(dir string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	path, _, err := k.GetStringValue("Path")
	if err != nil {
		path = ""
	}
	if !strings.Contains(strings.ToLower(path), strings.ToLower(dir)) {
		newPath := dir + ";" + path
		k.SetStringValue("Path", newPath)
	}
}

func appCreateShortcuts(targetPath string) {
	home, _ := os.UserHomeDir()
	desktop := filepath.Join(home, "Desktop")
	shortcutPath := filepath.Join(desktop, "GitMultiverse.lnk")
	psScript := fmt.Sprintf(`$W=New-Object -ComObject WScript.Shell;$S=$W.CreateShortcut("%s");$S.TargetPath="%s";$S.WorkingDirectory="%s";$S.Description="GitMultiverse - Multi-Account Git Manager";$S.Save()`, shortcutPath, targetPath, filepath.Dir(targetPath))
	appRunNoWindow("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
}

// appRunNoWindow runs a command without showing a console window (Windows).
func appRunNoWindow(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd.Run()
}

// appSetDefaultAccount sets the first imported account as global Git identity
func appSetDefaultAccount(db *gorm.DB, ctx context.Context, user *models.User) {
	if user == nil {
		return
	}
	accRepo := repository.NewAccountRepository(db)
	accounts, _ := accRepo.FindByUserID(ctx, user.ID)
	if len(accounts) == 0 {
		return
	}
	acc := accounts[0]
	_ = exec.Command("git", "config", "--global", "user.name", acc.Username).Run()
	_ = exec.Command("git", "config", "--global", "user.email", acc.Email).Run()
}

// appInstallPowerShellPrompt appends GitMultiverse prompt integration to PowerShell $PROFILE
func appInstallPowerShellPrompt(binDir string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	marker := "# GitMultiverse prompt"
	line := fmt.Sprintf("\n\n%s\n$env:PATH = \"%s;$env:PATH\"; gitm prompt --install powershell | Invoke-Expression\n", marker, binDir)
	for _, subDir := range []string{"WindowsPowerShell", "PowerShell"} {
		profileDir := filepath.Join(home, "Documents", subDir)
		profilePath := filepath.Join(profileDir, "Microsoft.PowerShell_profile.ps1")
		if data, err := os.ReadFile(profilePath); err == nil && strings.Contains(string(data), marker) {
			continue
		}
		_ = os.MkdirAll(profileDir, 0755)
		if f, err := os.OpenFile(profilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
			f.WriteString(line)
			f.Close()
		}
	}
}

// appBroadcastEnvChange notifies Windows that PATH changed so new terminals see it
func appBroadcastEnvChange() {
	if runtime.GOOS != "windows" {
		return
	}
	const (
		HWND_BROADCAST    = 0xFFFF
		WM_SETTINGCHANGE  = 0x001A
		SMTO_ABORTIFHUNG  = 0x0002
	)
	user32 := syscall.NewLazyDLL("user32.dll")
	sendMsg := user32.NewProc("SendMessageTimeoutW")
	env, _ := syscall.UTF16PtrFromString("Environment")
	sendMsg.Call(HWND_BROADCAST, WM_SETTINGCHANGE, 0, uintptr(unsafe.Pointer(env)), SMTO_ABORTIFHUNG, 1000, 0)
}

func providerToDomain(provider string) string {
	switch provider {
	case models.ProviderGitHub:
		return "github.com"
	case models.ProviderGitLab:
		return "gitlab.com"
	case models.ProviderBitbucket:
		return "bitbucket.org"
	case models.ProviderGitea:
		return "gitea.com"
	default:
		return ""
	}
}
