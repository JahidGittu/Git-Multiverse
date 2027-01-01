package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"gorm.io/gorm"
)

var (
	gitVersionMu    sync.RWMutex
	cachedGitVerStr string
)

func resolveCachedGitVersion() string {
	gitVersionMu.RLock()
	cached := cachedGitVerStr
	gitVersionMu.RUnlock()
	if cached != "" {
		return cached
	}
	out, err := services.HiddenCmd("git", "--version").Output()
	if err != nil {
		return "Not installed"
	}
	ver := strings.TrimSpace(string(out))
	if ver == "" {
		return "Not installed"
	}
	gitVersionMu.Lock()
	cachedGitVerStr = ver
	gitVersionMu.Unlock()
	return ver
}

type App struct {
	ctx             context.Context
	db              *gorm.DB
	cfg             *config.Config
	BootMode        string
	ShowInstaller   bool
	InitialRepo     string
	AuthRepo        string
	AuthHost        string
	installChan     chan InstallProgress
	uninstallChan   chan UninstallProgress
	selfCleanupDirs []string
	mu              sync.RWMutex
	lanRecv         *services.LANReceiverSession
	isInstalling    atomic.Bool
	isUninstalling  atomic.Bool
}

type AuthPickerContext struct {
	RepoPath string `json:"repoPath"`
	Host     string `json:"host"`
}

func NewApp(db *gorm.DB, cfg *config.Config, bootMode string, showInstaller bool) *App {
	if bootMode == "" {
		bootMode = "workbench"
	}
	return &App{
		db:            db,
		cfg:           cfg,
		BootMode:      bootMode,
		ShowInstaller: showInstaller,
		installChan:   make(chan InstallProgress, 100),
		uninstallChan: make(chan UninstallProgress, 100),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.ctx == nil {
		a.ctx = ctx
	}
	if a.isInstalling.Load() || a.isUninstalling.Load() {
		return true
	}
	a.mu.RLock()
	cleanupDirs := append([]string{}, a.selfCleanupDirs...)
	a.mu.RUnlock()
	if a.BootMode == "uninstaller" && len(cleanupDirs) > 0 {
		platformFinalizeSelfUninstall(cleanupDirs)
	}
	_ = a.StopLANReceiveSession()
	a.captureAndSaveWindowBounds()
	return false
}

func (a *App) captureAndSaveWindowBounds() {
	if a.ctx == nil || a.BootMode == "installer" || a.BootMode == "uninstaller" {
		return
	}
	st := LoadWorkbenchUIState()
	maximized := wailsRuntime.WindowIsMaximised(a.ctx)
	st.Maximized = maximized
	if !maximized {
		if w, h := wailsRuntime.WindowGetSize(a.ctx); w >= 820 && h >= 560 {
			st.WindowWidth = w
			st.WindowHeight = h
		}
	}
	_ = SaveWorkbenchUIState(st)
}

func (a *App) GetWorkbenchState() WorkbenchUIState {
	st := LoadWorkbenchUIState()
	if st.ActiveRepo != "" && !pkgGit.IsValidGitWorktree(st.ActiveRepo) {
		st.ActiveRepo = ""
	}
	return st
}

func (a *App) SaveWorkbenchState(state WorkbenchUIState) error {
	existing := LoadWorkbenchUIState()
	if state.WindowWidth <= 0 {
		state.WindowWidth = existing.WindowWidth
	}
	if state.WindowHeight <= 0 {
		state.WindowHeight = existing.WindowHeight
	}
	if state.ScanRoots == nil {
		state.ScanRoots = existing.ScanRoots
	}
	if state.ActiveRepo != "" && !pkgGit.IsValidGitWorktree(state.ActiveRepo) {
		state.ActiveRepo = ""
	}
	if a.ctx != nil && a.BootMode != "installer" && a.BootMode != "uninstaller" {
		state.Maximized = wailsRuntime.WindowIsMaximised(a.ctx)
		if !state.Maximized {
			if w, h := wailsRuntime.WindowGetSize(a.ctx); w >= 820 && h >= 560 {
				state.WindowWidth = w
				state.WindowHeight = h
			}
		}
	}
	return SaveWorkbenchUIState(state)
}

func (a *App) GetScanRoots() []string {
	st := LoadWorkbenchUIState()
	if len(st.ScanRoots) > 0 {
		valid := make([]string, 0, len(st.ScanRoots))
		for _, r := range st.ScanRoots {
			safe, err := services.ValidateSafeDirectoryPath(r)
			if err != nil {
				continue
			}
			if info, sErr := os.Stat(safe); sErr == nil && info.IsDir() {
				valid = append(valid, safe)
			}
		}
		if len(valid) > 0 {
			return valid
		}
	}
	roots := services.ResolveDefaultWorkspaceRoots()
	if len(roots) > 0 {
		return roots
	}
	return []string{}
}

func (a *App) SetScanRoots(roots []string) error {
	st := LoadWorkbenchUIState()
	cleaned := make([]string, 0, len(roots))
	for _, r := range roots {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		safe, err := services.ValidateSafeDirectoryPath(trimmed)
		if err != nil {
			return err
		}
		if info, sErr := os.Stat(safe); sErr != nil || !info.IsDir() {
			return fmt.Errorf("scan folder does not exist or is not a directory: %s", safe)
		}
		cleaned = append(cleaned, safe)
	}
	st.ScanRoots = cleaned
	return SaveWorkbenchUIState(st)
}

// --- Window & Native Dialog Controls ---

func (a *App) WindowMinimize() {
	if a.ctx != nil {
		wailsRuntime.WindowMinimise(a.ctx)
	}
}

func (a *App) WindowToggleMaximize() {
	if a.ctx != nil {
		wailsRuntime.WindowToggleMaximise(a.ctx)
		a.captureAndSaveWindowBounds()
	}
}

func (a *App) WindowClose() {
	if a.ctx != nil {
		a.captureAndSaveWindowBounds()
		wailsRuntime.Quit(a.ctx)
	}
}

func (a *App) WindowIsMaximized() bool {
	if a.ctx == nil {
		return false
	}
	return wailsRuntime.WindowIsMaximised(a.ctx)
}

func (a *App) SelectDirectory(title string) (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("window context not ready")
	}
	if title == "" {
		title = "Select Folder"
	}
	return wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
	})
}

func (a *App) SelectFile(title, pattern string) (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("window context not ready")
	}
	opts := wailsRuntime.OpenDialogOptions{Title: title}
	if pattern != "" {
		opts.Filters = []wailsRuntime.FileFilter{{DisplayName: pattern, Pattern: pattern}}
	}
	return wailsRuntime.OpenFileDialog(a.ctx, opts)
}

func (a *App) SaveFileDialog(title, defaultFilename string) (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("window context not ready")
	}
	return wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: defaultFilename,
	})
}

func (a *App) OpenExternalURL(url string) {
	if a.ctx != nil && url != "" {
		wailsRuntime.BrowserOpenURL(a.ctx, url)
	}
}

// OpenInFileExplorer opens the specified directory in the OS native file manager
// (Windows Explorer, macOS Finder, or Linux xdg-open).
func (a *App) OpenInFileExplorer(folderPath string) error {
	trimmed := strings.TrimSpace(folderPath)
	if trimmed == "" {
		return fmt.Errorf("folder path is empty")
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil {
		return fmt.Errorf("folder does not exist: %w", err)
	}
	if !info.IsDir() {
		clean = filepath.Dir(clean)
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", clean)
	case "darwin":
		cmd = exec.Command("open", clean)
	default:
		cmd = exec.Command("xdg-open", clean)
	}
	return cmd.Start()
}

// OpenInTerminal launches an interactive terminal window in the specified folder path.
func (a *App) OpenInTerminal(folderPath string) error {
	trimmed := strings.TrimSpace(folderPath)
	if trimmed == "" {
		return fmt.Errorf("folder path is empty")
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil {
		return fmt.Errorf("folder does not exist: %w", err)
	}
	if !info.IsDir() {
		clean = filepath.Dir(clean)
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		if wtPath, lErr := exec.LookPath("wt.exe"); lErr == nil {
			cmd = exec.Command(wtPath, "-d", clean)
		} else {
			cmd = exec.Command("cmd.exe", "/c", "start", "", "powershell.exe", "-NoExit")
			cmd.Dir = clean
		}
	case "darwin":
		cmd = exec.Command("open", "-a", "Terminal", clean)
	default:
		started := false
		for _, cand := range []struct {
			bin  string
			args []string
		}{
			{"x-terminal-emulator", nil},
			{"gnome-terminal", []string{"--working-directory=" + clean}},
			{"konsole", []string{"--workdir", clean}},
			{"xfce4-terminal", []string{"--working-directory=" + clean}},
			{"xterm", nil},
		} {
			if p, lErr := exec.LookPath(cand.bin); lErr == nil {
				cmd = exec.Command(p, cand.args...)
				cmd.Dir = clean
				started = true
				break
			}
		}
		if !started {
			return fmt.Errorf("no supported terminal emulator found on PATH")
		}
	}
	return cmd.Start()
}

// OpenInEditor opens the specified project folder in VS Code, Cursor, Antigravity, or Zed.
func (a *App) OpenInEditor(folderPath string) error {
	trimmed := strings.TrimSpace(folderPath)
	if trimmed == "" {
		return fmt.Errorf("folder path is empty")
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil {
		return fmt.Errorf("folder does not exist: %w", err)
	}
	if !info.IsDir() {
		clean = filepath.Dir(clean)
	}

	candidates := []string{"antigravity", "code", "cursor", "zed"}
	if runtime.GOOS == "windows" {
		candidates = []string{"antigravity.cmd", "antigravity", "code.cmd", "code", "cursor.cmd", "cursor"}
	}
	for _, bin := range candidates {
		if resolved, lErr := exec.LookPath(bin); lErr == nil {
			cmd := services.HiddenCmd(resolved, clean)
			return cmd.Start()
		}
	}
	if runtime.GOOS == "darwin" {
		for _, appName := range []string{"Visual Studio Code", "Cursor", "Antigravity"} {
			cmd := exec.Command("open", "-a", appName, clean)
			if cmd.Start() == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("no supported IDE CLI (code, cursor, antigravity) found on PATH — add VS Code to PATH first")
}

// GetClipboardErrorText reads clipboard text safely when it looks like a Git or SSH error message.
func (a *App) GetClipboardErrorText() string {
	if a.ctx == nil {
		return ""
	}
	txt, err := wailsRuntime.ClipboardGetText(a.ctx)
	if err != nil {
		return ""
	}
	trimmed := strings.TrimSpace(txt)
	if trimmed == "" || len(trimmed) > 8192 {
		return ""
	}
	low := strings.ToLower(trimmed)
	for _, kw := range []string{"403", "401", "permission to ", "denied to", "fatal:", "remote:", "publickey", "authentication", "could not read from remote", "author identity unknown", "please tell me who you are"} {
		if strings.Contains(low, kw) {
			return trimmed
		}
	}
	return ""
}

// PreviewConfigAction inspects live files and returns exact Before -> After configuration entries.
func (a *App) PreviewConfigAction(repoPath, actionKind, accountName, scope string) (*services.ConfigPreviewResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.PreviewConfigMutation(a.db, ctx, user.ID, repoPath, actionKind, accountName, scope)
}

// --- Shared Response Types ---

type DashboardStats struct {
	TotalAccounts          int            `json:"totalAccounts"`
	TotalSSHKeys           int            `json:"totalSSHKeys"`
	TotalClones            int            `json:"totalClones"`
	TotalPatterns          int            `json:"totalPatterns"`
	GitVersion             string         `json:"gitVersion"`
	CLIAvailable           bool           `json:"cliAvailable"`
	IsInstalled            bool           `json:"isInstalled"`
	CredentialHelperActive bool           `json:"credentialHelperActive"`
	GlobalHookInstalled    bool           `json:"globalHookInstalled"`
	ActiveAccount          string         `json:"activeAccount"`
	ActiveEmail            string         `json:"activeEmail"`
	RecentClones           []CloneEntry   `json:"recentClones"`
	AccountsByType         map[string]int `json:"accountsByType"`
}

type CloneEntry struct {
	ID             string  `json:"id"`
	URL            string  `json:"url"`
	RepositoryName string  `json:"repositoryName"`
	Provider       string  `json:"provider"`
	AccountName    string  `json:"accountName"`
	LocalPath      string  `json:"localPath,omitempty"`
	Confidence     float64 `json:"confidence"`
	CreatedAt      string  `json:"createdAt"`
}

type DetectResult struct {
	Account        models.AccountResponse `json:"account"`
	PatternStr     string                 `json:"pattern"`
	Confidence     float64                `json:"confidence"`
	RemoteOwner    string                 `json:"remoteOwner,omitempty"`
	IsFallbackOnly bool                   `json:"isFallbackOnly,omitempty"`
}

type RepoStatusOverview struct {
	Name                   string                         `json:"name"`
	Email                  string                         `json:"email"`
	Account                string                         `json:"account"`
	Namespace              string                         `json:"namespace"`
	CredentialHelperActive bool                           `json:"credentialHelperActive"`
	UseHttpPath            bool                           `json:"useHttpPath"`
	GlobalHookInstalled    bool                           `json:"globalHookInstalled"`
	RulesCount             int                            `json:"rulesCount"`
	AccountsCount          int                            `json:"accountsCount"`
	Inspection             *services.RepoConfigInspection `json:"inspection,omitempty"`
}

type CredentialStatusInfo struct {
	AccountID string `json:"accountId"`
	HasToken  bool   `json:"hasToken"`
	Masked    string `json:"masked"`
}

type HookStatusResult struct {
	RepoInstalled   bool   `json:"repoInstalled"`
	GlobalInstalled bool   `json:"globalInstalled"`
	RepoPath        string `json:"repoPath"`
}

type BackupActionResult struct {
	Path          string `json:"path"`
	AccountsCount int    `json:"accountsCount"`
	PatternsCount int    `json:"patternsCount"`
	RulesCount    int    `json:"rulesCount"`
	SSHKeysCount  int    `json:"sshKeysCount"`
	Encrypted     bool   `json:"encrypted"`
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
	CLIPath      string `json:"cliPath"`
	InstallPath  string `json:"installPath"`
	ConfigPath   string `json:"configPath"`
	DatabasePath string `json:"databasePath"`
}

// --- Helper ---

func (a *App) getGuestUser() (*models.User, error) {
	if a.db == nil {
		return nil, fmt.Errorf("vault database is closed")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	userRepo := repository.NewUserRepository(a.db)
	return userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
}

func (a *App) safeCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// --- Dashboard & Status ---

func (a *App) GetDashboardStats() (*DashboardStats, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}

	accounts, _ := repository.NewAccountRepository(a.db).FindByUserID(ctx, user.ID)
	sshKeys, _ := repository.NewSSHKeyRepository(a.db).FindByUserID(ctx, user.ID)
	patterns, _ := repository.NewPatternRepository(a.db).FindAllEnabled(ctx)

	var cloneCount int64
	a.db.Model(&models.CloneHistory{}).Where("user_id = ?", user.ID).Count(&cloneCount)

	gitVer := resolveCachedGitVersion()

	var effName, effEmail, effAcc string
	var credActive bool
	if outBytes, cfgErr := pkgGit.SafeReadOnly("", "config", "--show-scope", "--list", "-z").Output(); cfgErr == nil {
		var ns string
		var credHelpers []string
		sysHasHelper := false
		tokens := strings.Split(string(outBytes), "\x00")
		for i := 0; i < len(tokens); {
			if tokens[i] == "" {
				i++
				continue
			}
			var scope, keyVal string
			if strings.Contains(tokens[i], "\t") && strings.IndexByte(tokens[i], '\t') < 24 {
				parts := strings.SplitN(tokens[i], "\t", 2)
				i++
				if len(parts) < 2 {
					continue
				}
				scope = strings.TrimSpace(parts[0])
				keyVal = parts[1]
			} else if i+1 < len(tokens) {
				scope = strings.TrimSpace(tokens[i])
				keyVal = tokens[i+1]
				i += 2
			} else {
				break
			}
			var key, val string
			if nl := strings.IndexByte(keyVal, '\n'); nl >= 0 {
				key, val = keyVal[:nl], keyVal[nl+1:]
			} else if eq := strings.IndexByte(keyVal, '='); eq >= 0 {
				key, val = keyVal[:eq], keyVal[eq+1:]
			} else {
				key, val = keyVal, "true"
			}
			lk := strings.ToLower(strings.TrimSpace(key))
			if strings.EqualFold(scope, "system") && lk == "credential.helper" && strings.TrimSpace(val) != "" {
				sysHasHelper = true
			}
			switch lk {
			case "user.name":
				effName = strings.TrimSpace(val)
			case "user.email":
				effEmail = strings.TrimSpace(val)
			case "gitmultiverse.account":
				effAcc = strings.TrimSpace(val)
			case "credential.namespace":
				ns = strings.TrimSpace(val)
			case "credential.helper":
				credHelpers = append(credHelpers, strings.TrimSpace(val))
			}
		}
		if effAcc == "" && ns != "" {
			effAcc = strings.TrimPrefix(ns, "gitmultiverse:")
		}
		credActive = services.IsCredentialHelperChainIsolatedWithSystem(credHelpers, sysHasHelper)
	} else {
		effName, effEmail, effAcc = services.GetCurrentIdentity()
		helperOut, _ := services.HiddenCmd("git", "config", "--get-all", "credential.helper").Output()
		var credHelpers []string
		for _, h := range strings.Split(strings.ReplaceAll(string(helperOut), "\r\n", "\n"), "\n") {
			credHelpers = append(credHelpers, strings.TrimSpace(h))
		}
		credActive = services.IsCredentialHelperChainIsolated(credHelpers)
	}

	activeAccount := "None"
	activeEmail := effEmail
	if effAcc != "" || effEmail != "" {
		if effAcc != "" {
			activeAccount = effAcc
		} else {
			activeAccount = effName
		}
	} else {
		for _, acc := range accounts {
			if acc.IsDefault {
				activeAccount = acc.Name
				activeEmail = acc.Email
				break
			}
		}
	}

	accountsByType := map[string]int{}
	for _, acc := range accounts {
		accountsByType[acc.Provider]++
	}

	var recentClones []CloneEntry
	var cloneHistories []models.CloneHistory
	a.db.Where("user_id = ?", user.ID).Order("created_at desc").Limit(10).Preload("Account").Find(&cloneHistories)
	for _, ch := range cloneHistories {
		if ch.LocalPath != nil && strings.TrimSpace(*ch.LocalPath) != "" && !pkgGit.IsValidGitWorktree(*ch.LocalPath) {
			continue
		}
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
		if ch.LocalPath != nil {
			entry.LocalPath = *ch.LocalPath
		}
		if ch.ConfidenceScore != nil {
			entry.Confidence = *ch.ConfidenceScore
		}
		recentClones = append(recentClones, entry)
	}

	return &DashboardStats{
		TotalAccounts:          len(accounts),
		TotalSSHKeys:           len(sshKeys),
		TotalClones:            int(cloneCount),
		TotalPatterns:          len(patterns),
		GitVersion:             gitVer,
		CLIAvailable:           appCliAvailable(),
		IsInstalled:            platformIsAlreadyInstalled(),
		CredentialHelperActive: credActive,
		GlobalHookInstalled:    services.IsGlobalHookInstalled(),
		ActiveAccount:          activeAccount,
		ActiveEmail:            activeEmail,
		RecentClones:           recentClones,
		AccountsByType:         accountsByType,
	}, nil
}

func (a *App) GetStatus(repoPath string) (*RepoStatusOverview, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	insp, err := services.InspectRepoConfig(a.db, ctx, user.ID, repoPath)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(repoPath) != "" && !insp.IsGitRepo {
		return nil, fmt.Errorf("not a valid Git repository (.git missing): %s", repoPath)
	}
	rules, _ := services.ListDirectoryRules()
	accounts, _ := repository.NewAccountRepository(a.db).FindByUserID(ctx, user.ID)

	credActive := services.IsCredentialHelperChainIsolated(insp.CredentialHelpers)

	return &RepoStatusOverview{
		Name:                   insp.EffectiveName,
		Email:                  insp.EffectiveEmail,
		Account:                insp.ActiveAccount,
		Namespace:              insp.EffectiveNamespace,
		CredentialHelperActive: credActive,
		UseHttpPath:            insp.UseHttpPath,
		GlobalHookInstalled:    insp.GlobalHookInstalled,
		RulesCount:             len(rules),
		AccountsCount:          len(accounts),
		Inspection:             insp,
	}, nil
}

func (a *App) ShouldShowInstaller() bool {
	return a.ShowInstaller
}

func (a *App) GetBootMode() string {
	if a.BootMode == "" {
		return "workbench"
	}
	return a.BootMode
}

func (a *App) GetInitialRepo() string {
	return strings.TrimSpace(a.InitialRepo)
}

func (a *App) GetAuthPickerContext() AuthPickerContext {
	return AuthPickerContext{
		RepoPath: a.AuthRepo,
		Host:     a.AuthHost,
	}
}

// SubmitAuthPickerSelection binds repo identity and stores any newly provided PAT from the compact --auth-picker dialog.
func (a *App) SubmitAuthPickerSelection(repoPath, host, accountName, patToken string) error {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	trimmedToken := strings.TrimSpace(patToken)
	chosenName := strings.TrimSpace(accountName)

	if chosenName == "" {
		if trimmedToken == "" {
			return fmt.Errorf("select an account or paste a Personal Access Token")
		}
		if strings.Contains(strings.ToLower(host), "gitlab") {
			res, gErr := services.ImportFromGitLab(a.db, ctx, user.ID, trimmedToken)
			if gErr != nil {
				return gErr
			}
			_ = res
		} else {
			if _, gErr := services.ImportFromGitHub(a.db, ctx, user.ID, trimmedToken); gErr != nil {
				return gErr
			}
		}
		accs, _ := repository.NewAccountRepository(a.db).FindByUserID(ctx, user.ID)
		if len(accs) == 0 {
			return fmt.Errorf("imported token did not produce an account")
		}
		chosenName = accs[len(accs)-1].Name
	}

	var acc models.Account
	if err := a.db.WithContext(ctx).Where("user_id = ? AND LOWER(name) = LOWER(?)", user.ID, chosenName).First(&acc).Error; err != nil {
		return fmt.Errorf("account '%s' not found", chosenName)
	}

	if trimmedToken != "" {
		if err := services.StorePAT(a.db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, trimmedToken, "pat"); err != nil {
			return err
		}
	} else if !services.HasPAT(a.db, ctx, acc.ID) {
		if strings.EqualFold(acc.Provider, models.ProviderGitHub) && acc.Username != "" {
			if tok, gErr := services.ImportGHTokenForHostAndUser(host, acc.Username); gErr == nil && tok != "" {
				_ = services.StorePAT(a.db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "gh-cli")
			}
		}
	}

	if !services.HasPAT(a.db, ctx, acc.ID) {
		return fmt.Errorf("account '%s' still has no saved PAT token for HTTPS push", acc.Name)
	}

	if strings.TrimSpace(repoPath) != "" {
		if rootDir, ok := pkgGit.ResolveGitWorktreeRoot(repoPath); ok {
			if _, err := services.SwitchProfile(a.db, ctx, user.ID, acc.Name, services.ScopeLocal, rootDir); err != nil {
				return err
			}
		}
	}

	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
	return nil
}

// CancelAuthPicker closes the --auth-picker dialog cleanly when aborted by the user.
func (a *App) CancelAuthPicker() {
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

func (a *App) GetDefaultInstallDir() string {
	return platformDefaultInstallDir()
}

// --- 403 Rescue & Config Precedence Waterfall ---

func (a *App) InspectRepoConfig(repoPath string) (*services.RepoConfigInspection, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.InspectRepoConfig(a.db, ctx, user.ID, repoPath)
}

func (a *App) AnalyzeError(repoPath, errText string) (*services.RepoConfigInspection, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.AnalyzeAndDiagnoseError(a.db, ctx, user.ID, repoPath, errText)
}

func (a *App) ApplyRescueFix(repoPath, fixID string, params map[string]string) (*services.RescueFixResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ApplyRescueFix(a.db, ctx, user.ID, repoPath, fixID, params)
}

func (a *App) UnsetRepoConfig(repoPath, scope, key string) (*services.RepoConfigInspection, error) {
	if err := services.UnsetRepoConfig(repoPath, scope, key); err != nil {
		return nil, err
	}
	return a.InspectRepoConfig(repoPath)
}

func (a *App) MoveRepoRootUp(repoPath string) (string, error) {
	return services.MoveRepoRootUp(repoPath)
}

func (a *App) SwitchProfile(accountName, scope, directory string) (*services.SwitchResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	swScope := services.ScopeLocal
	switch strings.ToLower(scope) {
	case "global":
		swScope = services.ScopeGlobal
	case "dir":
		swScope = services.ScopeDir
	}
	return services.SwitchProfile(a.db, ctx, user.ID, accountName, swScope, directory)
}

func (a *App) InitRepository(repoPath, accountName string) (*RepoStatusOverview, error) {
	if repoPath == "" {
		return nil, fmt.Errorf("target folder is required")
	}
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		return nil, err
	}
	cleanAbs := filepath.Clean(absPath)
	if vol := filepath.VolumeName(cleanAbs); cleanAbs == vol+string(filepath.Separator) || cleanAbs == string(filepath.Separator) {
		return nil, fmt.Errorf("refusing to run git init on drive/filesystem root %q", cleanAbs)
	}
	if home, hErr := os.UserHomeDir(); hErr == nil && strings.EqualFold(cleanAbs, filepath.Clean(home)) {
		return nil, fmt.Errorf("refusing to run git init directly in your user home directory %q; choose a project folder instead", cleanAbs)
	}
	if out, err := services.HiddenCmd("git", "init", absPath).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git init failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	if accountName != "" {
		if _, err := a.SwitchProfile(accountName, "local", absPath); err != nil {
			return nil, err
		}
	}
	return a.GetStatus(absPath)
}

// --- Account CRUD & Credential Vault ---

func (a *App) mergeAvailableSSHKeys(ctx context.Context, userID uuid.UUID) []models.SSHKey {
	dbKeys, _ := repository.NewSSHKeyRepository(a.db).FindByUserID(ctx, userID)
	diskKeys, _ := services.DiscoverSSHKeys()
	merged := make([]models.SSHKey, 0, len(dbKeys)+len(diskKeys))
	seenFP := make(map[string]bool)
	seenName := make(map[string]bool)
	for _, k := range dbKeys {
		merged = append(merged, k)
		if k.Fingerprint != "" {
			seenFP[k.Fingerprint] = true
		}
		seenName[strings.ToLower(k.Name)] = true
	}
	for _, k := range diskKeys {
		if (k.Fingerprint != "" && seenFP[k.Fingerprint]) || seenName[strings.ToLower(k.Name)] {
			continue
		}
		merged = append(merged, k)
	}
	return merged
}

func (a *App) enrichAccountResponses(ctx context.Context, userID uuid.UUID, accounts []models.Account) []models.AccountResponse {
	ids := make([]uuid.UUID, 0, len(accounts))
	for _, acc := range accounts {
		if acc.ID != uuid.Nil {
			ids = append(ids, acc.ID)
		}
	}
	hasPAT := services.HasPATMap(a.db, ctx, ids)
	sshKeys := a.mergeAvailableSSHKeys(ctx, userID)
	readiness := services.ResolveAccountAuthReadiness(accounts, sshKeys, hasPAT)

	responses := make([]models.AccountResponse, len(accounts))
	for i, acc := range accounts {
		resp := acc.ToResponse()
		if r, ok := readiness[acc.ID]; ok {
			resp.HasToken = r.HasToken
			resp.SSHReady = r.SSHReady
			resp.SSHKeyName = r.SSHKeyName
			resp.AuthSummary = r.AuthSummary
			if resp.SSHKeyID == nil && r.SSHKeyID != nil {
				idCopy := *r.SSHKeyID
				resp.SSHKeyID = &idCopy
			}
		} else {
			resp.HasToken = hasPAT[acc.ID]
		}
		responses[i] = resp
	}
	return responses
}

func (a *App) GetAccounts() ([]models.AccountResponse, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	accounts, err := repository.NewAccountRepository(a.db).FindByUserID(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	return a.enrichAccountResponses(ctx, user.ID, accounts), nil
}

func (a *App) CreateAccount(input models.CreateAccountInput) (*models.AccountResponse, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	input.Name = strings.TrimSpace(input.Name)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	input.Email = strings.TrimSpace(input.Email)
	input.Username = strings.TrimSpace(input.Username)
	if input.Name == "" {
		return nil, fmt.Errorf("account name is required")
	}
	if input.Email == "" || !strings.Contains(input.Email, "@") || strings.ContainsAny(input.Email, " \t\r\n") {
		return nil, fmt.Errorf("a valid commit email address is required")
	}
	if input.Username == "" {
		if at := strings.IndexByte(input.Email, '@'); at > 0 {
			input.Username = input.Email[:at]
		} else {
			input.Username = input.Name
		}
	}
	displayName := input.DisplayName
	if displayName == "" {
		displayName = input.Name
	}
	settings := input.Settings
	if settings == nil {
		settings = models.MapJSON{}
	}
	settings["displayName"] = displayName

	account := &models.Account{
		UserID:      user.ID,
		Name:        input.Name,
		DisplayName: displayName,
		Email:       input.Email,
		Username:    input.Username,
		Provider:    input.Provider,
		AccountType: input.AccountType,
		GPGKeyID:    input.GPGKeyID,
		IsDefault:   input.IsDefault,
		IsActive:    true,
		Settings:    settings,
	}
	if input.SSHKeyID != nil {
		if id, err := uuid.Parse(*input.SSHKeyID); err == nil {
			account.SSHKeyID = &id
		}
	}
	accountRepo := repository.NewAccountRepository(a.db)
	var dup models.Account
	if a.db.WithContext(ctx).Where("user_id = ? AND LOWER(name) = LOWER(?)", user.ID, strings.TrimSpace(input.Name)).First(&dup).Error == nil {
		return nil, fmt.Errorf("an account named %q already exists — choose a unique name", input.Name)
	}
	if err := accountRepo.Create(ctx, account); err != nil {
		return nil, err
	}
	if input.IsDefault {
		_ = accountRepo.SetDefault(ctx, account.ID, user.ID)
	}
	if input.Username != "" {
		_ = repository.NewPatternRepository(a.db).Create(ctx, &models.Pattern{
			AccountID:   account.ID,
			PatternType: models.PatternTypeOrg,
			Pattern:     strings.ToLower(input.Username),
			Priority:    8,
			IsEnabled:   true,
		})
	}
	resp := account.ToResponse()
	return &resp, nil
}

func (a *App) UpdateAccount(id string, input models.UpdateAccountInput) (*models.AccountResponse, error) {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid account ID")
	}
	accountRepo := repository.NewAccountRepository(a.db)
	account, err := accountRepo.FindByID(ctx, uid)
	if err != nil {
		return nil, err
	}
	if input.Name != nil {
		account.Name = *input.Name
	}
	if input.DisplayName != nil {
		account.DisplayName = *input.DisplayName
		if account.Settings == nil {
			account.Settings = models.MapJSON{}
		}
		account.Settings["displayName"] = *input.DisplayName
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
	if input.GPGKeyID != nil {
		account.GPGKeyID = *input.GPGKeyID
	}
	if input.SSHKeyID != nil {
		if *input.SSHKeyID == "" {
			account.SSHKeyID = nil
		} else if kid, kErr := uuid.Parse(*input.SSHKeyID); kErr == nil {
			account.SSHKeyID = &kid
		}
	}
	if input.IsDefault != nil {
		account.IsDefault = *input.IsDefault
	}
	if err := accountRepo.Update(ctx, account); err != nil {
		return nil, err
	}
	if input.IsDefault != nil && *input.IsDefault {
		_ = accountRepo.SetDefault(ctx, account.ID, account.UserID)
	}
	resp := account.ToResponse()
	resp.HasToken = services.HasPAT(a.db, ctx, account.ID)
	return &resp, nil
}

func (a *App) DeleteAccount(id string) error {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	return services.RemoveAccountCompletely(a.db, ctx, uid)
}

func (a *App) SetDefaultAccount(id string) error {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return repository.NewAccountRepository(a.db).SetDefault(ctx, uid, user.ID)
}

func (a *App) StoreAccountCredential(accountID, token, tokenType string) (string, error) {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(accountID)
	if err != nil {
		return "", fmt.Errorf("invalid account ID")
	}
	acc, err := repository.NewAccountRepository(a.db).FindByID(ctx, uid)
	if err != nil {
		return "", fmt.Errorf("account not found")
	}
	if err := services.StorePAT(a.db, ctx, acc.UserID, acc.ID, acc.Provider, acc.Username, token, tokenType); err != nil {
		return "", err
	}
	return services.MaskPAT(token), nil
}

// ImportGHTokenForAccount imports the active token from GitHub CLI (`gh auth token`)
// for this account and stores it encrypted in the vault.
func (a *App) ImportGHTokenForAccount(accountID string) (*CredentialStatusInfo, error) {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(accountID)
	if err != nil {
		return nil, fmt.Errorf("invalid account ID")
	}
	acc, err := repository.NewAccountRepository(a.db).FindByID(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("account not found")
	}
	tok, err := services.ImportGHTokenForAccount(acc.Username)
	if err != nil {
		return nil, err
	}
	if err := services.StorePAT(a.db, ctx, acc.UserID, acc.ID, acc.Provider, acc.Username, tok, "gh-cli"); err != nil {
		return nil, err
	}
	return a.GetAccountCredentialStatus(accountID)
}

func (a *App) DeleteAccountCredential(accountID string) error {
	uid, err := uuid.Parse(accountID)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	return services.DeletePAT(a.db, a.safeCtx(), uid)
}

func (a *App) GetAccountCredentialStatus(accountID string) (*CredentialStatusInfo, error) {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(accountID)
	if err != nil {
		return nil, fmt.Errorf("invalid account ID")
	}
	info := &CredentialStatusInfo{
		AccountID: accountID,
		HasToken:  services.HasPAT(a.db, ctx, uid),
	}
	if info.HasToken {
		if tok, err := services.GetPAT(a.db, ctx, uid); err == nil {
			info.Masked = services.MaskPAT(tok)
		}
	}
	return info, nil
}

func (a *App) RemoveAccountCompletely(id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	return services.RemoveAccountCompletely(a.db, a.safeCtx(), uid)
}

func (a *App) RemoveUserCompletely() error {
	return a.RemoveUserCompletelyWithOptions(true)
}

func (a *App) RemoveUserCompletelyWithOptions(revertGitConfig bool) error {
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return services.RemoveUserDataInProcessWithOptions(a.db, a.safeCtx(), user.ID, revertGitConfig)
}

// --- OAuth / Device Flow / Provider Import ---

func (a *App) StartGitHubDeviceFlow(clientID string) (*services.DeviceCodeResponse, error) {
	return services.StartGitHubDeviceFlow(clientID, nil)
}

func (a *App) CompleteGitHubDeviceFlow(clientID string, deviceResp services.DeviceCodeResponse) (*services.ImportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	tok, err := services.PollGitHubDeviceToken(ctx, clientID, &deviceResp)
	if err != nil {
		return nil, err
	}
	res, iErr := services.ImportFromGitHub(a.db, ctx, user.ID, tok.AccessToken)
	if iErr == nil {
		a.maybeRegisterDeviceRingAsync(user.ID)
	}
	return res, iErr
}

// GetGitHubScopeCatalog returns the curated permission catalog with safety annotations.
func (a *App) GetGitHubScopeCatalog() []services.GitHubScopeInfo {
	return services.DefaultGitHubScopeCatalog()
}

// StartGitHubDeviceFlowWithScopes launches browser Device Flow with explicit validated OAuth scopes.
func (a *App) StartGitHubDeviceFlowWithScopes(clientID string, scopes []string) (*services.DeviceCodeResponse, error) {
	resp, _, err := services.StartGitHubDeviceFlowWithScopes(clientID, scopes)
	return resp, err
}

// BuildGitHubPATPermissionURL constructs a pre-filled Classic PAT creation URL for an account and scope set.
func (a *App) BuildGitHubPATPermissionURL(accountID string, scopes []string) (string, error) {
	desc := "GitMultiverse"
	if uid, err := uuid.Parse(strings.TrimSpace(accountID)); err == nil {
		if ctx := a.safeCtx(); ctx != nil {
			if user, uErr := a.getGuestUser(); uErr == nil {
				if acc, aErr := repository.NewAccountRepository(a.db).FindByID(ctx, uid); aErr == nil && acc.UserID == user.ID && strings.TrimSpace(acc.Username) != "" {
					desc = "GitMultiverse (" + acc.Username + ")"
				}
			}
		}
	}
	return services.BuildGitHubNewPATURL(scopes, desc)
}

// BuildGHRefreshCLIHint builds a copy-ready standalone `gh auth refresh` command for the selected scopes.
func (a *App) BuildGHRefreshCLIHint(scopes []string) (string, error) {
	_, cmdStr, err := services.BuildGHRefreshCommand(scopes)
	return cmdStr, err
}

// GetAccountPermissionStatus inspects cached (live=false) or live GitHub (live=true) permissions for an account.
func (a *App) GetAccountPermissionStatus(accountID string, live bool) (*services.AccountPermissionStatus, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	uid, err := uuid.Parse(strings.TrimSpace(accountID))
	if err != nil {
		return nil, fmt.Errorf("invalid account ID: %w", err)
	}
	return services.InspectAccountPermissionStatus(a.db, ctx, user.ID, uid, live)
}

// RefreshAccountPermissionsWithDeviceFlow completes browser OAuth Device Flow for a specific target account,
// enforcing identity match before updating the encrypted vault credential and cached scopes.
func (a *App) RefreshAccountPermissionsWithDeviceFlow(
	accountID, clientID string,
	scopes []string,
	deviceResp services.DeviceCodeResponse,
) (*services.TokenPermissionRefreshResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	uid, err := uuid.Parse(strings.TrimSpace(accountID))
	if err != nil {
		return nil, fmt.Errorf("invalid account ID: %w", err)
	}
	tok, err := services.PollGitHubDeviceToken(ctx, clientID, &deviceResp)
	if err != nil {
		return nil, err
	}
	res, err := services.ApplyRefreshedGitHubToken(a.db, ctx, user.ID, uid, scopes, tok.AccessToken, "oauth")
	if err == nil {
		a.maybeRegisterDeviceRingAsync(user.ID)
	}
	return res, err
}

// RefreshAccountPermissionsWithPAT validates and saves a regenerated GitHub PAT onto the target account,
// enforcing identity match and persisting live granted scopes.
func (a *App) RefreshAccountPermissionsWithPAT(accountID string, scopes []string, pat string) (*services.TokenPermissionRefreshResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	uid, err := uuid.Parse(strings.TrimSpace(accountID))
	if err != nil {
		return nil, fmt.Errorf("invalid account ID: %w", err)
	}
	res, err := services.ApplyRefreshedGitHubToken(a.db, ctx, user.ID, uid, scopes, pat, "pat")
	if err == nil {
		a.maybeRegisterDeviceRingAsync(user.ID)
	}
	return res, err
}

func (a *App) AuthGitHub(clientID, clientSecret, token string) (*services.ImportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	if token == "" {
		oauthToken, err := services.StartOAuthFlow("github", clientID, clientSecret)
		if err != nil {
			return nil, err
		}
		token = oauthToken.AccessToken
	}
	res, iErr := services.ImportFromGitHub(a.db, ctx, user.ID, token)
	if iErr == nil {
		a.maybeRegisterDeviceRingAsync(user.ID)
	}
	return res, iErr
}

func (a *App) maybeRegisterDeviceRingAsync(userID uuid.UUID) {
	if a.ctx == nil {
		return
	}
	cfg := services.LoadSyncConfig()
	if (cfg.Policy != services.RoutingPolicyAuto && cfg.Policy != services.RoutingPolicyGitHub) || strings.TrimSpace(cfg.GitHubAccount) == "" {
		return
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		_, _ = services.SyncGitHubDeviceRing(bgCtx, a.db, userID, cfg.GitHubAccount)
	}()
}

func (a *App) AuthGitLab(clientID, clientSecret, token string) (*services.ImportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	if token == "" {
		oauthToken, err := services.StartOAuthFlow("gitlab", clientID, clientSecret)
		if err != nil {
			return nil, err
		}
		token = oauthToken.AccessToken
	}
	return services.ImportFromGitLab(a.db, ctx, user.ID, token)
}

// --- SSH Keys ---

func (a *App) GetSSHKeys() ([]models.SSHKeyResponse, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	keys, err := repository.NewSSHKeyRepository(a.db).FindByUserID(ctx, user.ID)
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
	ctx := a.safeCtx()
	if err := services.ValidateSSHKeyName(name); err != nil {
		return nil, err
	}
	if home, hErr := os.UserHomeDir(); hErr == nil {
		privPath := filepath.Join(home, ".ssh", name)
		if _, statErr := os.Stat(privPath); statErr == nil {
			return nil, fmt.Errorf("SSH key %q already exists on disk (%s); choose a different key name", name, privPath)
		}
	}
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	if keyType == "" {
		keyType = "ed25519"
	}
	masterKey, err := services.GetOrCreateDeviceMasterKey()
	if err != nil {
		return nil, err
	}
	encService, err := services.NewEncryptionService(masterKey)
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
		PublicKey:           strings.TrimSpace(publicKey),
		EncryptedPrivateKey: encryptedPrivateKey,
		Fingerprint:         fingerprint,
		KeyType:             keyType,
	}
	sshKeyRepo := repository.NewSSHKeyRepository(a.db)
	if err := sshKeyRepo.Create(ctx, sshKey); err != nil {
		return nil, err
	}
	if _, err := services.WriteSSHKeyToDisk(name, privateKey, sshKey.PublicKey); err != nil {
		_ = sshKeyRepo.Delete(ctx, sshKey.ID)
		return nil, fmt.Errorf("failed to write SSH key to ~/.ssh: %w", err)
	}
	resp := sshKey.ToResponse()
	return &resp, nil
}

func (a *App) DeleteSSHKey(id string) error {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("invalid SSH key ID")
	}
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return services.RemoveSSHKeyCompletely(a.db, ctx, user.ID, uid)
}

// --- Patterns & Directory Rules (includeIf) & Hooks ---

func (a *App) GetPatterns() ([]models.PatternResponse, error) {
	patterns, err := repository.NewPatternRepository(a.db).FindAllEnabled(a.safeCtx())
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
	if err := repository.NewPatternRepository(a.db).Create(a.safeCtx(), pattern); err != nil {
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
	return repository.NewPatternRepository(a.db).Delete(a.safeCtx(), uid)
}

func (a *App) GetDirectoryRules() ([]services.DirectoryRule, error) {
	rules, err := services.ListDirectoryRules()
	if err != nil {
		return nil, err
	}
	if rules == nil {
		return []services.DirectoryRule{}, nil
	}
	return rules, nil
}

func (a *App) AddDirectoryRule(dir, accountName string) error {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	var account models.Account
	err = a.db.WithContext(ctx).
		Where("user_id = ? AND (LOWER(name) = LOWER(?) OR LOWER(email) = LOWER(?))", user.ID, accountName, accountName).
		First(&account).Error
	if err != nil {
		return fmt.Errorf("account '%s' not found", accountName)
	}
	return services.AddDirectoryRuleForAccount(dir, &account)
}

func (a *App) RemoveDirectoryRule(dir string) error {
	return services.RemoveDirectoryRule(dir)
}

func (a *App) PruneStaleDirectoryRules() (int, error) {
	return services.PruneStaleDirectoryRules()
}

func (a *App) MatchDirectoryRuleForPath(folderPath string) (*services.DirectoryRule, error) {
	return services.FindMatchingDirectoryRule(folderPath)
}

func (a *App) GetHookStatus(repoPath string) (*HookStatusResult, error) {
	repoInstalled := false
	if repoPath != "" {
		repoInstalled = services.IsRepoHookInstalled(repoPath)
	}
	return &HookStatusResult{
		RepoInstalled:   repoInstalled,
		GlobalInstalled: services.IsGlobalHookInstalled(),
		RepoPath:        repoPath,
	}, nil
}

func (a *App) InstallHook(scope, repoPath string) error {
	if strings.ToLower(scope) == "global" {
		return services.InstallGlobalPreCommitHook()
	}
	if repoPath == "" {
		return fmt.Errorf("repository path is required for repo hook installation")
	}
	return services.InstallRepoPreCommitHook(repoPath)
}

func (a *App) RemoveHook(scope, repoPath string) error {
	if strings.ToLower(scope) == "global" {
		return services.RemoveGlobalPreCommitHook()
	}
	if repoPath == "" {
		return fmt.Errorf("repository path is required")
	}
	return services.RemoveRepoPreCommitHook(repoPath)
}

// --- Detection, Clone & Repository Scanner ---

func (a *App) DetectAccount(url string) (*DetectResult, error) {
	interceptor := services.NewGitInterceptor(a.db, a.cfg)
	account, pattern, confidence, err := interceptor.DetectAccount(url)
	if err != nil {
		return nil, err
	}
	parsed := pkgGit.ParseURL(url)
	ownerMatchesAccount := parsed.Owner != "" &&
		(strings.EqualFold(parsed.Owner, account.Username) || strings.EqualFold(parsed.Owner, account.Name))
	isFallbackOnly := pattern == nil && !ownerMatchesAccount && parsed.Owner != ""
	result := &DetectResult{
		Account:        account.ToResponse(),
		Confidence:     confidence,
		RemoteOwner:    parsed.Owner,
		IsFallbackOnly: isFallbackOnly,
	}
	if pattern != nil {
		result.PatternStr = fmt.Sprintf("%s: %s", pattern.PatternType, pattern.Pattern)
	}
	return result, nil
}

func (a *App) CloneRepository(url, targetPath, accountName string) (string, error) {
	parsed := pkgGit.ParseURL(url)
	if !parsed.IsValid {
		if parsed.Error != nil {
			return "", parsed.Error
		}
		return "", fmt.Errorf("invalid repository URL")
	}
	targetPath = strings.TrimSpace(targetPath)
	if strings.HasPrefix(targetPath, "~/") || strings.HasPrefix(targetPath, `~\`) || targetPath == "~" {
		if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
			if targetPath == "~" {
				targetPath = home
			} else {
				targetPath = filepath.Join(home, targetPath[2:])
			}
		}
	}
	repoName := parsed.Repo
	if repoName == "" {
		repoName = "repository"
	}
	if targetPath == "" {
		if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
			projectsDir := filepath.Join(home, "Projects")
			if info, sErr := os.Stat(projectsDir); sErr == nil && info.IsDir() {
				targetPath = filepath.Join(projectsDir, repoName)
			} else {
				targetPath = filepath.Join(home, repoName)
			}
		}
	} else if info, sErr := os.Stat(targetPath); sErr == nil && info.IsDir() {
		// If the user selected a parent directory (e.g. C:\Projects) that is already non-empty,
		// clone into <targetPath>\<repoName> instead of letting git abort on non-empty destination.
		if entries, rErr := os.ReadDir(targetPath); rErr == nil && len(entries) > 0 && !strings.EqualFold(filepath.Base(targetPath), repoName) {
			targetPath = filepath.Join(targetPath, repoName)
		}
	}

	interceptor := services.NewGitInterceptor(a.db, a.cfg)
	if strings.EqualFold(strings.TrimSpace(accountName), "__external__") {
		if err := interceptor.CloneUnassigned(url, targetPath, nil); err != nil {
			return "", err
		}
		if targetPath != "" {
			return fmt.Sprintf("Cloned into %s (external / unassigned)", targetPath), nil
		}
		return fmt.Sprintf("Successfully cloned %s (external / unassigned)", url), nil
	}
	if accountName != "" {
		user, err := a.getGuestUser()
		if err != nil {
			return "", err
		}
		var account models.Account
		if err := a.db.WithContext(a.safeCtx()).Preload("SSHKey").
			Where("user_id = ? AND LOWER(name) = LOWER(?)", user.ID, accountName).
			First(&account).Error; err != nil {
			return "", fmt.Errorf("account '%s' not found", accountName)
		}
		if err := interceptor.CloneWithAccount(url, targetPath, nil, &account); err != nil {
			return "", err
		}
		return fmt.Sprintf("Cloned into %s (account %s)", targetPath, account.Name), nil
	}
	args := []string{"clone", url}
	if targetPath != "" {
		args = append(args, targetPath)
	}
	if err := interceptor.InterceptCommand(args); err != nil {
		return "", err
	}
	if targetPath != "" {
		return fmt.Sprintf("Cloned into %s (auto-detected)", targetPath), nil
	}
	return fmt.Sprintf("Successfully cloned %s", url), nil
}

func (a *App) collectTrackedSingleRepoRoots() []string {
	var tracked []string
	addTracked := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		safe, err := services.ValidateSafeDirectoryPath(p)
		if err != nil {
			return
		}
		if pkgGit.IsValidGitWorktree(safe) {
			tracked = append(tracked, safe)
		}
	}
	addTracked(a.InitialRepo)
	st := LoadWorkbenchUIState()
	for _, p := range st.PinnedRepos {
		addTracked(p)
	}
	if a.db != nil {
		var bindings []models.WorkspaceRepoBinding
		if err := a.db.Where("repo_canonical_path <> ''").Find(&bindings).Error; err == nil {
			for _, b := range bindings {
				addTracked(b.RepoCanonicalPath)
			}
		}
	}
	return tracked
}

func (a *App) ScanRepositories(rootPath string) ([]services.RepoScanResult, error) {
	var list []services.RepoScanResult
	var err error
	if strings.TrimSpace(rootPath) == "" {
		roots := a.GetScanRoots()
		roots = append(roots, a.collectTrackedSingleRepoRoots()...)
		if len(roots) == 0 {
			return []services.RepoScanResult{}, nil
		}
		list, err = services.ScanRepositoriesMulti(a.db, a.safeCtx(), roots)
	} else {
		list, err = services.ScanRepositories(a.db, a.safeCtx(), rootPath)
	}
	if err != nil {
		return nil, err
	}
	if list == nil {
		return []services.RepoScanResult{}, nil
	}
	return list, nil
}

// --- Commits & History ---

func (a *App) GetCommitFullMessage(repoPath, hash string) (string, error) {
	return services.GetCommitFullMessage(repoPath, hash)
}

func (a *App) ListCommits(repoPath string, limit int) ([]services.CommitInfo, error) {
	return services.ListCommits(repoPath, limit)
}

func (a *App) RewordCommit(repoPath, hash, newMessage string) error {
	return services.RewordCommit(repoPath, hash, newMessage)
}

func (a *App) ReauthorCommit(repoPath, hash, newName, newEmail string) error {
	return services.ReauthorCommit(repoPath, hash, newName, newEmail)
}

func (a *App) BulkReauthor(repoPath, oldEmail, newName, newEmail string, forcePushed bool) (*services.ReauthorResult, error) {
	return services.BulkReauthor(repoPath, oldEmail, newName, newEmail, forcePushed)
}

func (a *App) FindMismatchedCommits(repoPath string, limit int) ([]services.MismatchedCommit, error) {
	return services.FindMismatchedCommits(repoPath, limit)
}

func (a *App) FixMismatchedCommits(repoPath, correctName, correctEmail string, limit int) (int, error) {
	return services.FixMismatchedCommits(repoPath, correctName, correctEmail, limit)
}

// BatchFixUnpushedEmails fixes unpushed author-email mismatches across the given repository paths.
func (a *App) BatchFixUnpushedEmails(repoPaths []string) (int, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return 0, err
	}
	totalFixed := 0
	var firstErr error
	for _, rp := range repoPaths {
		trimmed := strings.TrimSpace(rp)
		if trimmed == "" {
			continue
		}
		insp, iErr := services.InspectRepoConfig(a.db, ctx, user.ID, trimmed)
		if iErr != nil {
			if firstErr == nil {
				firstErr = iErr
			}
			continue
		}
		targetName := strings.TrimSpace(insp.EffectiveName)
		targetEmail := strings.TrimSpace(insp.EffectiveEmail)
		acctName := insp.ActiveAccount
		if acctName == "" {
			acctName = insp.MatchedAccount
		}
		if acctName != "" {
			var acc models.Account
			if a.db.WithContext(ctx).Where("user_id = ? AND LOWER(name) = LOWER(?)", user.ID, acctName).First(&acc).Error == nil {
				if acc.AuthorName() != "" {
					targetName = acc.AuthorName()
				}
				if acc.Email != "" {
					targetEmail = acc.Email
				}
			}
		}
		if targetEmail == "" {
			continue
		}
		if targetName == "" {
			targetName = acctName
		}
		n, fErr := services.FixMismatchedCommits(trimmed, targetName, targetEmail, 50)
		if fErr != nil {
			if firstErr == nil {
				firstErr = fErr
			}
			continue
		}
		totalFixed += n
	}
	if totalFixed == 0 && firstErr != nil {
		return 0, firstErr
	}
	return totalFixed, nil
}

// --- Backup & Restore ---

func (a *App) CreateBackup(outputPath, password string, includeKeys bool) (*BackupActionResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	if outputPath == "" {
		home, _ := os.UserHomeDir()
		outputPath = filepath.Join(home, ".config", "gitmultiverse", "gitmultiverse-backup.json")
	}
	backup, err := services.CreateBackup(a.db, ctx, user.ID, includeKeys)
	if err != nil {
		return nil, err
	}
	if err := services.SaveBackup(backup, outputPath, password); err != nil {
		return nil, err
	}
	return &BackupActionResult{
		Path:          outputPath,
		AccountsCount: len(backup.Accounts),
		PatternsCount: len(backup.Patterns),
		RulesCount:    len(backup.Rules),
		SSHKeysCount:  len(backup.SSHKeys),
		Encrypted:     password != "",
	}, nil
}

func (a *App) RestoreBackup(inputPath, password string) (*BackupActionResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	backup, err := services.LoadBackup(inputPath, password)
	if err != nil {
		return nil, err
	}
	if err := services.RestoreBackup(a.db, ctx, user.ID, backup); err != nil {
		return nil, err
	}
	return &BackupActionResult{
		Path:          inputPath,
		AccountsCount: len(backup.Accounts),
		PatternsCount: len(backup.Patterns),
		RulesCount:    len(backup.Rules),
		SSHKeysCount:  len(backup.SSHKeys),
		Encrypted:     password != "",
	}, nil
}

// --- Config Doctor ---

func (a *App) RunDiagnostics() ([]services.Diagnostic, error) {
	diags := services.RunDiagnostics(a.db, a.safeCtx())
	if diags == nil {
		return []services.Diagnostic{}, nil
	}
	return diags, nil
}

func (a *App) FixDiagnostic(name string) error {
	return services.FixDiagnostic(a.db, a.safeCtx(), name)
}

// --- Transport Auth Test, Token Health, SSH Key Upload, Support Bundle & Updates ---

func (a *App) TestRepoAuth(repoPath string) (*services.RepoAuthTestResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.TestRepoAuth(a.db, ctx, user.ID, repoPath)
}

func (a *App) CheckAccountTokenHealth(accountID string) (*services.TokenHealthResult, error) {
	ctx := a.safeCtx()
	uid, err := uuid.Parse(accountID)
	if err != nil {
		return nil, fmt.Errorf("invalid account ID")
	}
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	acc, err := repository.NewAccountRepository(a.db).FindByID(ctx, uid)
	if err != nil || acc.UserID != user.ID {
		return nil, fmt.Errorf("account not found")
	}
	pat, err := services.GetPAT(a.db, ctx, uid)
	if err != nil || pat == "" {
		res := services.CheckTokenHealth(acc.Provider, "")
		return &res, nil
	}
	res := services.CheckTokenHealth(acc.Provider, pat)
	return &res, nil
}

func (a *App) UploadSSHKeyToAccountGitHub(accountID, keyID string) error {
	ctx := a.safeCtx()
	accUID, err := uuid.Parse(accountID)
	if err != nil {
		return fmt.Errorf("invalid account ID")
	}
	keyUID, err := uuid.Parse(keyID)
	if err != nil {
		return fmt.Errorf("invalid SSH key ID")
	}
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	acc, err := repository.NewAccountRepository(a.db).FindByID(ctx, accUID)
	if err != nil || acc.UserID != user.ID {
		return fmt.Errorf("account not found")
	}
	if !strings.EqualFold(acc.Provider, models.ProviderGitHub) {
		return fmt.Errorf("SSH key auto-upload supports GitHub accounts cleanly")
	}
	key, err := repository.NewSSHKeyRepository(a.db).FindByID(ctx, keyUID)
	if err != nil || key.UserID != user.ID {
		return fmt.Errorf("SSH key not found")
	}
	pat, err := services.GetPAT(a.db, ctx, accUID)
	if err != nil || strings.TrimSpace(pat) == "" {
		return fmt.Errorf("save a GitHub Access Token on '%s' first so GitMultiverse can upload the public key", acc.Name)
	}
	return services.UploadSSHPublicKeyToGitHub(pat, key.Name+" (GitMultiverse)", key.PublicKey)
}

func (a *App) ExportSupportBundle(repoPath string) (*services.SupportBundleResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.BuildSupportBundle(a.db, ctx, user.ID, repoPath, appVersion)
}

func (a *App) CheckForUpdates() (*services.UpdateCheckResult, error) {
	exe, _ := os.Executable()
	info, _, err := services.CheckDesktopUpdateState(a.safeCtx(), appVersion, exe)
	return info, err
}

func (a *App) GetDesktopUpdateState() services.DesktopUpdateState {
	exe, _ := os.Executable()
	return services.GetDesktopUpdateState(appVersion, exe)
}

func (a *App) StartBackgroundUpdate() (services.DesktopUpdateState, error) {
	exe, err := os.Executable()
	if err != nil {
		return services.DesktopUpdateState{}, err
	}
	return services.StartDesktopUpdateDownload(appVersion, exe), nil
}

func (a *App) InstallStagedUpdateAndRestart() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd, _, err := services.PrepareStagedRestartCommand(appVersion, exe)
	if err != nil {
		return err
	}
	if sErr := cmd.Start(); sErr != nil {
		return fmt.Errorf("failed to launch staged updater: %w", sErr)
	}
	go func(ctx context.Context) {
		time.Sleep(150 * time.Millisecond)
		a.captureAndSaveWindowBounds()
		_ = a.StopLANReceiveSession()
		if ctx != nil {
			wailsRuntime.Quit(ctx)
		}
	}(a.ctx)
	return nil
}

func (a *App) ConsumePostUpdateNotice() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := postUpdateVersionNotice
	postUpdateVersionNotice = ""
	return v
}

func (a *App) ApplySelfUpdate() (*services.UpdateApplyResult, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return services.PerformSelfUpdate(a.safeCtx(), appVersion, exe)
}

// --- Audit Logs ---

func (a *App) GetAuditLogs() ([]models.AuditLogResponse, error) {
	var logs []models.AuditLog
	if err := a.db.Order("created_at desc").Limit(100).Find(&logs).Error; err != nil {
		return nil, err
	}
	responses := make([]models.AuditLogResponse, len(logs))
	for i, l := range logs {
		responses[i] = l.ToResponse()
	}
	return responses, nil
}

// --- Clone History ---

func (a *App) GetCloneHistory() ([]CloneEntry, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	var histories []models.CloneHistory
	a.db.WithContext(ctx).Where("user_id = ?", user.ID).Order("created_at desc").Limit(50).Preload("Account").Find(&histories)
	entries := make([]CloneEntry, 0, len(histories))
	for _, ch := range histories {
		if ch.LocalPath != nil && strings.TrimSpace(*ch.LocalPath) != "" && !pkgGit.IsValidGitWorktree(*ch.LocalPath) {
			continue
		}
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
		if ch.LocalPath != nil {
			entry.LocalPath = *ch.LocalPath
		}
		if ch.ConfidenceScore != nil {
			entry.Confidence = *ch.ConfidenceScore
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// --- System Info ---

func resolveInstalledCLIPath() string {
	binName := "gitm"
	if runtime.GOOS == "windows" {
		binName = "gitm.exe"
	}
	if found, err := exec.LookPath(binName); err == nil && strings.TrimSpace(found) != "" {
		return filepath.Clean(found)
	}
	return filepath.Join(platformDefaultInstallDir(), "bin", binName)
}

func (a *App) GetSystemInfo() (*SystemInfo, error) {
	gitVer := resolveCachedGitVersion()
	home, _ := os.UserHomeDir()
	return &SystemInfo{
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		GoVersion:    runtime.Version(),
		GitVersion:   gitVer,
		AppVersion:   appVersion,
		CLIPath:      resolveInstalledCLIPath(),
		InstallPath:  platformDefaultInstallDir(),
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
	ctx := a.safeCtx()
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
	return repository.NewUserRepository(a.db).Update(ctx, user)
}

// --- Installation ---

type SetupAccountSelection struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Username    string `json:"username"`
	Email       string `json:"email"`
	Provider    string `json:"provider"`
	AccountType string `json:"accountType"`
	Source      string `json:"source"`
	Token       string `json:"token,omitempty"`
	IsDefault   bool   `json:"isDefault"`
	Selected    bool   `json:"selected"`
}

func (a *App) DiscoverSetupAccounts() ([]models.AccountResponse, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}

	existing, _ := repository.NewAccountRepository(a.db).FindByUserID(ctx, user.ID)
	discovered, _ := services.ImportGitAccounts(user.ID)
	existingEnriched := a.enrichAccountResponses(ctx, user.ID, existing)
	discoveredEnriched := a.enrichAccountResponses(ctx, user.ID, discovered)

	seenEmail := make(map[string]bool)
	seenUser := make(map[string]bool)
	result := make([]models.AccountResponse, 0, len(existing)+len(discovered))

	addAccount := func(resp models.AccountResponse, alreadySaved bool) {
		em := strings.ToLower(strings.TrimSpace(resp.Email))
		un := strings.ToLower(strings.TrimSpace(resp.Username))
		if em != "" && seenEmail[em] {
			return
		}
		if em == "" && un != "" && seenUser[un] {
			return
		}
		if strings.Contains(em, "@users.noreply.") && un != "" && seenUser[un] {
			return
		}
		if em != "" {
			seenEmail[em] = true
		}
		if un != "" {
			seenUser[un] = true
		}
		if resp.Settings == nil {
			resp.Settings = models.MapJSON{}
		}
		if alreadySaved {
			if _, ok := resp.Settings["source"]; !ok {
				resp.Settings["source"] = "saved-vault"
			}
			resp.Settings["alreadySaved"] = true
		}
		result = append(result, resp)
	}

	for _, resp := range existingEnriched {
		addAccount(resp, true)
	}
	for _, resp := range discoveredEnriched {
		addAccount(resp, false)
	}
	return result, nil
}

func (a *App) RunInstallation(targetDir string) error {
	if targetDir == "" {
		targetDir = platformDefaultInstallDir()
	}
	if !a.isInstalling.CompareAndSwap(false, true) {
		return fmt.Errorf("installation is already in progress")
	}
	go a.performInstallationWithAccounts(targetDir, nil, false, true, true, false)
	return nil
}

func (a *App) RunInstallationWithAccounts(targetDir string, selections []SetupAccountSelection) error {
	return a.RunInstallationConfigured(targetDir, selections, true, true, false)
}

func (a *App) RunInstallationConfigured(targetDir string, selections []SetupAccountSelection, enableCredIsolation, enableCommitGuard, enablePrompt bool) error {
	if targetDir == "" {
		targetDir = platformDefaultInstallDir()
	}
	if !a.isInstalling.CompareAndSwap(false, true) {
		return fmt.Errorf("installation is already in progress")
	}
	go a.performInstallationWithAccounts(targetDir, selections, true, enableCredIsolation, enableCommitGuard, enablePrompt)
	return nil
}

func (a *App) LaunchInstalledAppAndQuit(targetDir string) (bool, error) {
	if targetDir == "" {
		targetDir = platformDefaultInstallDir()
	}
	expandToWorkbench := func() {
		a.BootMode = "workbench"
		a.ShowInstaller = false
		if a.ctx != nil {
			saved := LoadWorkbenchUIState()
			wailsRuntime.WindowSetTitle(a.ctx, "GitMultiverse")
			platformApplyWindowBoundsAndCenter(
				a.ctx,
				"GitMultiverse",
				saved.WindowWidth,
				saved.WindowHeight,
				960,
				640,
				0,
				0,
				24,
				saved.Maximized,
			)
		}
	}
	exePath := filepath.Join(targetDir, platformDesktopBinaryName())
	self, selfErr := os.Executable()
	if selfErr == nil && strings.EqualFold(filepath.Clean(self), filepath.Clean(exePath)) {
		expandToWorkbench()
		return true, nil
	}
	if _, err := os.Stat(exePath); err != nil {
		expandToWorkbench()
		return true, nil
	}
	command := exec.Command(exePath, "--gui")
	command.Dir = targetDir
	if err := command.Start(); err != nil {
		return false, err
	}
	if a.ctx != nil {
		go func() {
			time.Sleep(150 * time.Millisecond)
			wailsRuntime.Quit(a.ctx)
		}()
	}
	return false, nil
}

func (a *App) GetInstallProgress() *InstallProgress {
	select {
	case p := <-a.installChan:
		return &p
	default:
		return nil
	}
}

func (a *App) saveImportedAccountIfNew(ctx context.Context, userID uuid.UUID, acc models.Account) bool {
	acc.Email = strings.TrimSpace(acc.Email)
	if acc.Email == "" {
		return false
	}
	var existing models.Account
	if a.db.WithContext(ctx).Where("user_id = ? AND LOWER(email) = LOWER(?)", userID, acc.Email).First(&existing).Error == nil {
		return false
	}
	acc.UserID = userID
	acc.IsActive = true
	if acc.Provider == "" {
		acc.Provider = models.ProviderGitHub
	}
	if acc.AccountType == "" {
		acc.AccountType = models.AccountTypePersonal
	}
	if acc.DisplayName == "" {
		acc.DisplayName = acc.Name
	}
	if acc.Name == "" {
		acc.Name = acc.DisplayName
	}
	if acc.Username == "" {
		acc.Username = acc.Name
	}
	if acc.Settings == nil {
		acc.Settings = models.MapJSON{}
	}
	if _, ok := acc.Settings["displayName"]; !ok {
		acc.Settings["displayName"] = acc.DisplayName
	}
	if err := repository.NewAccountRepository(a.db).Create(ctx, &acc); err != nil {
		return false
	}
	if acc.IsDefault {
		_ = repository.NewAccountRepository(a.db).SetDefault(ctx, acc.ID, userID)
	}
	if acc.Username != "" {
		var patExisting models.Pattern
		patVal := strings.ToLower(acc.Username)
		if a.db.WithContext(ctx).Where("account_id = ? AND pattern_type = ? AND LOWER(pattern) = ?", acc.ID, models.PatternTypeOrg, patVal).First(&patExisting).Error != nil {
			_ = repository.NewPatternRepository(a.db).Create(ctx, &models.Pattern{
				AccountID:   acc.ID,
				PatternType: models.PatternTypeOrg,
				Pattern:     patVal,
				Priority:    8,
				IsEnabled:   true,
			})
		}
	}
	return true
}

func (a *App) performInstallationWithAccounts(targetDir string, selections []SetupAccountSelection, useSelection, enableCredIsolation, enableCommitGuard, enablePrompt bool) {
	defer a.isInstalling.Store(false)
	ctx := a.safeCtx()
	for len(a.installChan) > 0 {
		<-a.installChan
	}
	total := 10
	pushProgress := func(p InstallProgress) {
		select {
		case a.installChan <- p:
		default:
			select {
			case <-a.installChan:
			default:
			}
			select {
			case a.installChan <- p:
			default:
			}
		}
	}
	send := func(step, pct int, msg string) {
		pushProgress(InstallProgress{Step: step, TotalSteps: total, Message: msg, Percent: pct})
	}

	send(1, 5, "Detecting Git installation...")
	if _, err := services.HiddenCmd("git", "--version").Output(); err != nil {
		msg := "Git is not installed. Please install Git first."
		services.CaptureDesktopErrorAsync("installer", "setup/step-1-git", "INSTALLER_GIT_MISSING", msg, "", appVersion)
		pushProgress(InstallProgress{Step: 1, TotalSteps: total, Message: "Git not found!", Percent: 5, Error: msg})
		return
	}

	send(2, 15, "Creating installation directories...")
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		msg := fmt.Sprintf("Cannot create install folder %s: %v", targetDir, err)
		services.CaptureDesktopErrorAsync("installer", "setup/step-2-mkdir", "INSTALLER_DIR_CREATE", msg, "", appVersion)
		pushProgress(InstallProgress{Step: 2, TotalSteps: total, Message: "Directory creation failed", Percent: 15, Error: msg})
		return
	}
	binDir := filepath.Join(targetDir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		msg := fmt.Sprintf("Cannot create bin folder %s: %v", binDir, err)
		services.CaptureDesktopErrorAsync("installer", "setup/step-2-bindir", "INSTALLER_DIR_CREATE", msg, "", appVersion)
		pushProgress(InstallProgress{Step: 2, TotalSteps: total, Message: "Directory creation failed", Percent: 15, Error: msg})
		return
	}

	send(3, 30, "Installing CLI & helper binaries...")
	for _, binName := range platformCLIBinaryNames() {
		if err := appRestoreBinary("bin/"+binName, filepath.Join(binDir, binName)); err != nil {
			msg := fmt.Sprintf("Failed to install %s: %v", binName, err)
			services.CaptureDesktopErrorAsync("installer", "setup/step-3-extract", "INSTALLER_BINARY_EXTRACT", msg, "", appVersion)
			pushProgress(InstallProgress{Step: 3, TotalSteps: total, Message: "Binary extraction failed", Percent: 30, Error: msg})
			return
		}
	}
	send(4, 42, "CLI and helpers installed.")

	send(5, 55, "Importing selected Git identities (deduplicated)...")
	user, _ := a.getGuestUser()
	if user != nil {
		if useSelection {
			savedCount := 0
			for _, sel := range selections {
				if a.saveSetupAccountSelection(ctx, user.ID, sel) {
					savedCount++
				}
			}
			send(5, 60, fmt.Sprintf("Configured %d new Git identity profile(s).", savedCount))
		} else {
			accounts, _ := services.ImportGitAccounts(user.ID)
			for _, acc := range accounts {
				a.saveImportedAccountIfNew(ctx, user.ID, acc)
			}
		}
	}

	send(6, 68, "Discovering SSH keys in ~/.ssh...")
	if user != nil {
		sshKeys, _ := services.DiscoverSSHKeys()
		sshKeyRepo := repository.NewSSHKeyRepository(a.db)
		for _, key := range sshKeys {
			var existing models.SSHKey
			if a.db.WithContext(ctx).Where("user_id = ? AND fingerprint = ?", user.ID, key.Fingerprint).First(&existing).Error != nil {
				key.UserID = user.ID
				key.EncryptedPrivateKey = "imported-public-only"
				_ = sshKeyRepo.Create(ctx, &key)
			}
		}
	}

	send(7, 80, "Installing Desktop app and updating PATH...")
	appPath := filepath.Join(targetDir, platformDesktopBinaryName())
	if self, err := os.Executable(); err == nil && !strings.EqualFold(filepath.Clean(self), filepath.Clean(appPath)) {
		selfData, rErr := os.ReadFile(self)
		if rErr != nil {
			pushProgress(InstallProgress{Step: 7, TotalSteps: total, Message: "Copy failed", Percent: 80, Error: fmt.Sprintf("Cannot read installer binary: %v", rErr)})
			return
		}
		backupApp := appPath + ".old"
		_ = os.Remove(backupApp)
		_ = os.Rename(appPath, backupApp)
		if wErr := os.WriteFile(appPath, selfData, 0755); wErr != nil {
			_ = os.Rename(backupApp, appPath)
			pushProgress(InstallProgress{Step: 7, TotalSteps: total, Message: "Copy failed", Percent: 80, Error: fmt.Sprintf("Cannot write %s: %v", appPath, wErr)})
			return
		}
		_ = os.Remove(backupApp)
	}
	platformCreateShortcuts(appPath)
	platformFinalizeInstall(targetDir, binDir, appPath, appVersion)
	platformAddToPATH(binDir)

	send(8, 90, "Configuring push-login isolation & commit guard...")
	if user != nil {
		if enableCredIsolation {
			_, _ = services.ApplyRescueFix(a.db, ctx, user.ID, "", "enable-gitm-credential", nil)
		}
		if enableCommitGuard {
			_ = services.InstallGlobalPreCommitHook()
		}
		if enablePrompt {
			platformAddToPATH(binDir)
		}
	}

	send(9, 96, "Refreshing environment...")
	platformBroadcastEnvChange()

	a.ShowInstaller = false
	pushProgress(InstallProgress{Step: total, TotalSteps: total, Message: "Setup complete!", Percent: 100, Done: true})
}

// --- Uninstallation ---

type UninstallProgress struct {
	Step           int      `json:"step"`
	TotalSteps     int      `json:"totalSteps"`
	Message        string   `json:"message"`
	Percent        int      `json:"percent"`
	Done           bool     `json:"done"`
	RemainingPaths []string `json:"remainingPaths"`
	Error          string   `json:"error"`
}

type UninstallSummary struct {
	InstallDir string `json:"installDir"`
	ConfigDir  string `json:"configDir"`
}

func (a *App) GetUninstallSummary() UninstallSummary {
	installDir := platformDefaultInstallDir()
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if _, mErr := os.Stat(filepath.Join(dir, ".gitmultiverse-installed")); mErr == nil {
			installDir = dir
		} else if _, bErr := os.Stat(filepath.Join(dir, "bin")); bErr == nil && !strings.EqualFold(filepath.Base(dir), "bin") {
			installDir = dir
		} else if strings.EqualFold(filepath.Base(dir), "GitMultiverse") {
			installDir = dir
		}
	}
	home, _ := os.UserHomeDir()
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")
	if cands := services.AppConfigCandidateDirs(); len(cands) > 0 {
		cfgDir = cands[0]
	}
	return UninstallSummary{
		InstallDir: installDir,
		ConfigDir:  cfgDir,
	}
}

func (a *App) RunUninstallation() error {
	return a.RunUninstallationConfigured(false)
}

func (a *App) RunUninstallationConfigured(keepVault bool) error {
	if !a.isUninstalling.CompareAndSwap(false, true) {
		return fmt.Errorf("uninstallation is already in progress")
	}
	for len(a.uninstallChan) > 0 {
		<-a.uninstallChan
	}
	pushUninst := func(p UninstallProgress) {
		select {
		case a.uninstallChan <- p:
		default:
			select {
			case <-a.uninstallChan:
			default:
			}
			select {
			case a.uninstallChan <- p:
			default:
			}
		}
	}
	go func() {
		defer a.isUninstalling.Store(false)
		a.mu.Lock()
		if a.db != nil {
			if sqlDB, err := a.db.DB(); err == nil {
				_ = sqlDB.Close()
			}
			a.db = nil
		}
		a.mu.Unlock()
		remaining, selfDirs := platformPerformUninstallWithOptions(keepVault, func(step, total, pct int, msg string) {
			pushUninst(UninstallProgress{
				Step:       step,
				TotalSteps: total,
				Message:    msg,
				Percent:    pct,
			})
		})
		a.mu.Lock()
		a.selfCleanupDirs = selfDirs
		a.mu.Unlock()
		if remaining == nil {
			remaining = []string{}
		}
		pushUninst(UninstallProgress{
			Step:           6,
			TotalSteps:     6,
			Message:        "Uninstall cleanup complete.",
			Percent:        100,
			Done:           true,
			RemainingPaths: remaining,
		})
	}()
	return nil
}

func (a *App) GetUninstallProgress() *UninstallProgress {
	select {
	case p := <-a.uninstallChan:
		return &p
	default:
		return nil
	}
}

func (a *App) FinishUninstallAndQuit() error {
	a.mu.RLock()
	dirs := append([]string{}, a.selfCleanupDirs...)
	a.mu.RUnlock()
	platformFinalizeSelfUninstall(dirs)
	if a.ctx != nil {
		go func() {
			time.Sleep(120 * time.Millisecond)
			wailsRuntime.Quit(a.ctx)
		}()
	}
	return nil
}

func (a *App) LaunchUninstallerAndQuit() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	command := exec.Command(exe, "--uninstall")
	command.Dir = os.TempDir()
	if err := command.Start(); err != nil {
		return err
	}
	if a.ctx != nil {
		go func() {
			time.Sleep(120 * time.Millisecond)
			wailsRuntime.Quit(a.ctx)
		}()
	}
	return nil
}

// --- Import ---

func (a *App) ImportGitAccounts() (int, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return 0, err
	}
	accounts, err := services.ImportGitAccounts(user.ID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, acc := range accounts {
		if a.saveImportedAccountIfNew(ctx, user.ID, acc) {
			count++
		}
	}
	return count, nil
}

// saveSetupAccountSelection persists a checked wizard/import account and any supplied PAT token.
func (a *App) saveSetupAccountSelection(ctx context.Context, userID uuid.UUID, sel SetupAccountSelection) bool {
	if !sel.Selected || strings.TrimSpace(sel.Email) == "" {
		return false
	}
	settings := models.MapJSON{"displayName": sel.DisplayName}
	if sel.Source != "" {
		settings["source"] = sel.Source
	}
	acc := models.Account{
		Name:        sel.Name,
		DisplayName: sel.DisplayName,
		Username:    sel.Username,
		Email:       sel.Email,
		Provider:    sel.Provider,
		AccountType: sel.AccountType,
		IsDefault:   sel.IsDefault,
		Settings:    settings,
	}
	added := a.saveImportedAccountIfNew(ctx, userID, acc)
	tok := strings.TrimSpace(sel.Token)
	if tok == "" && os.Getenv("GITM_SKIP_OS_CRED_SCAN") != "1" && strings.EqualFold(acc.Provider, models.ProviderGitHub) && acc.Username != "" {
		if ghTok, gErr := services.ImportGHTokenForHostAndUser("github.com", acc.Username); gErr == nil && strings.TrimSpace(ghTok) != "" {
			tok = strings.TrimSpace(ghTok)
		}
	}
	if tok != "" {
		var saved models.Account
		if a.db.WithContext(ctx).Where("user_id = ? AND (LOWER(email) = LOWER(?) OR LOWER(name) = LOWER(?))", userID, sel.Email, sel.Name).First(&saved).Error == nil {
			source := "pat"
			if strings.TrimSpace(sel.Token) == "" {
				source = "gh-cli"
			}
			_ = services.StorePAT(a.db, ctx, userID, saved.ID, saved.Provider, saved.Username, tok, source)
		}
	}
	return added
}

// ImportSelectedAccounts saves user-selected accounts from the pre-import preview modal and runs SSH discovery.
func (a *App) ImportSelectedAccounts(selections []SetupAccountSelection) (int, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, sel := range selections {
		if a.saveSetupAccountSelection(ctx, user.ID, sel) {
			count++
		}
	}
	_, _ = a.DiscoverSSHKeys()
	return count, nil
}

func (a *App) DiscoverSSHKeys() ([]models.SSHKeyResponse, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	discovered, err := services.DiscoverSSHKeys()
	if err != nil {
		return nil, err
	}
	sshKeyRepo := repository.NewSSHKeyRepository(a.db)
	for _, key := range discovered {
		if err := services.ValidateSSHKeyName(key.Name); err != nil {
			continue
		}
		var existing models.SSHKey
		if key.Fingerprint != "" && a.db.WithContext(ctx).Where("user_id = ? AND fingerprint = ?", user.ID, key.Fingerprint).First(&existing).Error == nil {
			continue
		}
		if a.db.WithContext(ctx).Where("user_id = ? AND LOWER(name) = LOWER(?)", user.ID, key.Name).First(&existing).Error == nil {
			continue
		}
		key.UserID = user.ID
		key.EncryptedPrivateKey = "imported-public-only"
		_ = sshKeyRepo.Create(ctx, &key)
	}
	return a.GetSSHKeys()
}

// InspectRepoSafety runs pre-push safety & health inspection (.env, >95MB blobs, index.lock, detached HEAD) for a repository.
func (a *App) InspectRepoSafety(repoPath string) (*services.RepoSafetyReport, error) {
	rep, err := services.InspectRepoPrePushSafety(repoPath)
	if err != nil {
		return nil, err
	}
	if pre, pErr := services.InspectRepoPreCommitSafety(repoPath); pErr == nil && pre != nil {
		seenEnv := make(map[string]bool, len(rep.EnvFiles))
		for _, f := range rep.EnvFiles {
			seenEnv[f] = true
		}
		for _, f := range pre.EnvFiles {
			if !seenEnv[f] {
				rep.EnvFiles = append(rep.EnvFiles, f)
			}
		}
		seenLarge := make(map[string]bool, len(rep.LargeFiles))
		for _, l := range rep.LargeFiles {
			seenLarge[l.File] = true
		}
		for _, l := range pre.LargeFiles {
			if !seenLarge[l.File] {
				rep.LargeFiles = append(rep.LargeFiles, l)
			}
		}
		rep.SecretFindings = append(rep.SecretFindings, pre.SecretFindings...)
	}
	return rep, nil
}

// ClearRepoIndexLock clears a stale .git/index.lock only when no active git process is running.
func (a *App) ClearRepoIndexLock(repoPath string) (string, error) {
	return services.ClearStaleIndexLock(repoPath)
}

// ScrubRepoUnpushedFile removes an accidentally committed secret/env/large file from unpushed commits while keeping the file on disk.
func (a *App) ScrubRepoUnpushedFile(repoPath, relPath string) (*services.RescueFixResult, error) {
	return a.ApplyRescueFix(repoPath, "scrub-unpushed-secret", map[string]string{"file": relPath})
}

// ToggleRepoSSHSigning enables or disables SSH commit signing cleanly for the specified repo (or globally if empty).
func (a *App) ToggleRepoSSHSigning(repoPath string, enable bool, accountName string) (*services.RescueFixResult, error) {
	fixID := "enable-ssh-signing"
	if !enable {
		fixID = "disable-ssh-signing"
	}
	params := map[string]string{}
	if accountName != "" {
		params["account"] = accountName
	}
	return a.ApplyRescueFix(repoPath, fixID, params)
}

// --- Working Tree & Daily Git Cockpit ---

func (a *App) GetWorkingTree(repoPath string) (*services.WorkingTreeStatus, error) {
	return services.GetRepoWorkingTree(repoPath)
}

func (a *App) GetFileDiff(repoPath, relPath string, staged bool) (string, error) {
	return services.GetRepoFileDiff(repoPath, relPath, staged)
}

func (a *App) StageRepoFiles(repoPath string, relPaths []string) error {
	return services.StageRepoFiles(repoPath, relPaths)
}

func (a *App) UnstageRepoFiles(repoPath string, relPaths []string) error {
	return services.UnstageRepoFiles(repoPath, relPaths)
}

func (a *App) DiscardRepoFiles(repoPath string, relPaths []string) (int, error) {
	return services.DiscardRepoFiles(repoPath, relPaths)
}

func (a *App) AddFileToGitignore(repoPath, relPath string) error {
	return services.AddFileToRepoGitignore(repoPath, relPath)
}

func (a *App) SafeCommitRepo(repoPath, message string, stageAll, allowMismatch bool) (*services.SafeCommitResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	res, cErr := services.SafeCommitRepo(a.db, ctx, user.ID, repoPath, message, stageAll, allowMismatch)
	if cErr == nil && res != nil && res.Success && a.ctx != nil {
		cfg := services.LoadSyncConfig()
		if cfg.AutoOnCommit && cfg.Policy != services.RoutingPolicyPaused {
			go func(p string, uid uuid.UUID) {
				bgCtx, cancel := context.WithTimeout(a.ctx, 25*time.Second)
				defer cancel()
				_, _ = services.TriggerAutoOnCommitSync(bgCtx, a.db, uid, p)
			}(repoPath, user.ID)
		}
	}
	return res, cErr
}

func (a *App) SafePushRepo(repoPath string, allowOverride bool) (*services.SafePushResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.SafePushRepo(a.db, ctx, user.ID, repoPath, allowOverride)
}

func (a *App) SafeSyncRepo(repoPath string) (*services.SafeSyncResult, error) {
	return services.SafeSyncRepo(repoPath)
}

func (a *App) ListRepoBranches(repoPath string) ([]services.RepoBranchInfo, error) {
	return services.ListRepoBranches(repoPath)
}

func (a *App) SwitchOrCreateBranch(repoPath, branchName string, createNew bool) error {
	return services.SwitchOrCreateBranch(repoPath, branchName, createNew)
}

func (a *App) UndoLastCommitSoft(repoPath string) (string, error) {
	return services.UndoLastCommitSoft(repoPath)
}

// --- Encrypted .env Vault, Teammate Sharing, Checkpoints & Commit Suggest ---

func sanitizeEnvFileInRepo(repoPath, fileName string) (string, string, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoPath)
	if !ok {
		return "", "", fmt.Errorf("not a valid Git repository (.git required): %s", repoPath)
	}
	trimmed := strings.TrimSpace(fileName)
	base := filepath.Base(trimmed)
	if trimmed == "" || base != trimmed || strings.Contains(base, "..") {
		return "", "", fmt.Errorf("invalid env filename %q", fileName)
	}
	low := strings.ToLower(base)
	if low != ".env" && !strings.HasPrefix(low, ".env.") {
		return "", "", fmt.Errorf("file %q must be a .env* file", base)
	}
	full := filepath.Join(root, base)
	return root, full, nil
}

func resolveGitHubSSHKeysForApp(ctx context.Context, handles []string, allowRSA bool) ([]string, error) {
	var specs []string
	for _, raw := range handles {
		h := strings.TrimSpace(raw)
		if h == "" {
			continue
		}
		if strings.HasPrefix(h, "ssh-") || strings.HasPrefix(h, "age1") {
			specs = append(specs, h)
			continue
		}
		cands, err := services.FetchGitHubSSHRecipients(ctx, h, allowRSA)
		if err != nil {
			return nil, err
		}
		if len(cands) == 0 {
			return nil, fmt.Errorf("no usable SSH Ed25519 keys found for %s", h)
		}
		for _, c := range cands {
			specs = append(specs, c.PublicKey)
		}
	}
	return specs, nil
}

func (a *App) InspectRepoEnvFiles(repoPath string) ([]services.EnvFileSummary, error) {
	return services.InspectRepoEnvFiles(repoPath)
}

func (a *App) LockRepoEnvFile(repoPath, fileName string, recipients []string) (*services.EnvLockResult, error) {
	root, full, err := sanitizeEnvFileInRepo(repoPath, fileName)
	if err != nil {
		return nil, err
	}
	specs, err := resolveGitHubSSHKeysForApp(a.safeCtx(), recipients, false)
	if err != nil {
		return nil, err
	}
	return services.LockEnvFile(root, full, "", specs, true)
}

func (a *App) UnlockRepoEnvFile(repoPath, fileName string, overwrite bool) (string, error) {
	_, full, err := sanitizeEnvFileInRepo(repoPath, fileName)
	if err != nil {
		return "", err
	}
	outPath, n, err := services.UnlockEnvFile(full, "", overwrite, nil)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Decrypted %d variable(s) -> %s", n, filepath.Base(outPath)), nil
}

func (a *App) RotateRepoEnvFile(repoPath, fileName string, recipients []string) (*services.EnvLockResult, error) {
	root, full, err := sanitizeEnvFileInRepo(repoPath, fileName)
	if err != nil {
		return nil, err
	}
	specs, err := resolveGitHubSSHKeysForApp(a.safeCtx(), recipients, false)
	if err != nil {
		return nil, err
	}
	return services.RotateEnvFile(root, full, specs, true, nil)
}

func (a *App) DiscoverRepoTeammates(repoPath string, allowRSA bool) (*services.RepoTeammatesDiscovery, error) {
	ctx := a.safeCtx()
	var userID uuid.UUID
	if u, err := a.getGuestUser(); err == nil && u != nil {
		userID = u.ID
	}
	return services.DiscoverRepoTeammates(ctx, a.db, userID, repoPath, allowRSA)
}

func (a *App) UpdateRepoEnvTeamSharing(repoPath, fileName string, recipients []string, replaceExisting bool) (*services.EnvLockResult, error) {
	root, full, err := sanitizeEnvFileInRepo(repoPath, fileName)
	if err != nil {
		return nil, err
	}
	specs, err := resolveGitHubSSHKeysForApp(a.safeCtx(), recipients, false)
	if err != nil {
		return nil, err
	}
	opts := services.EnvLockOptions{
		ExtraRecipients:   specs,
		ReplaceRecipients: replaceExisting,
		IncludeLocal:      true,
		EnsureIgnore:      true,
	}
	if services.HasEncryptedVaultStructureFile(full) {
		return services.RotateEnvFileWithOptions(root, full, opts)
	}
	return services.LockEnvFileWithOptions(root, full, "", opts)
}

func (a *App) SealRepoEnvForGitHub(repoPath, fileName, githubUser string, allowRSA bool) (string, error) {
	_, full, err := sanitizeEnvFileInRepo(repoPath, fileName)
	if err != nil {
		return "", err
	}
	if _, err := services.EnsureRegularSafeFile(full, true); err != nil {
		return "", err
	}
	var plain []byte
	if services.HasEncryptedVaultStructureFile(full) {
		entries, eol, dek, dErr := services.DecryptVaultEntries(full, nil)
		if dErr != nil {
			return "", dErr
		}
		for i := range dek {
			dek[i] = 0
		}
		plain = []byte(services.SerializeDotEnv(entries, eol))
	} else {
		plain, err = os.ReadFile(full)
		if err != nil {
			return "", err
		}
	}
	specs, err := resolveGitHubSSHKeysForApp(a.safeCtx(), []string{githubUser}, allowRSA)
	if err != nil {
		return "", err
	}
	armored, _, err := services.SealEnvToRecipients(plain, specs)
	if err != nil {
		return "", err
	}
	return armored, nil
}

func (a *App) RevealRepoEnvFile(repoPath, fileName string) ([]services.EnvEntry, error) {
	_, full, err := sanitizeEnvFileInRepo(repoPath, fileName)
	if err != nil {
		return nil, err
	}
	if _, err := services.EnsureRegularSafeFile(full, true); err != nil {
		return nil, err
	}
	if services.HasEncryptedVaultStructureFile(full) {
		entries, _, dek, dErr := services.DecryptVaultEntries(full, nil)
		if dErr != nil {
			return nil, dErr
		}
		for i := range dek {
			dek[i] = 0
		}
		return entries, nil
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	entries, _, err := services.ParseDotEnv(raw)
	if err != nil {
		return nil, err
	}
	return entries, nil
}

func (a *App) ListCheckpoints(repoPath string) ([]services.CheckpointInfo, error) {
	return services.ListCheckpoints(repoPath)
}

func (a *App) CreateCheckpoint(repoPath, label string) (*services.CheckpointInfo, error) {
	return services.CreateCheckpoint(repoPath, label, false)
}

func (a *App) RestoreCheckpoint(repoPath, idOrRef string) (*services.CheckpointRestoreResult, error) {
	return services.RestoreCheckpoint(repoPath, idOrRef)
}

func (a *App) SuggestCommitMessage(repoPath string) (*services.CommitSuggestResult, error) {
	return services.SuggestCommitMessage(a.safeCtx(), repoPath)
}

// --- Smart Device Shelf, Export/Import & Mutual-TLS LAN Sync ---

type LANReceiveStatus struct {
	Active     bool                     `json:"active"`
	Address    string                   `json:"address,omitempty"`
	PairingPIN string                   `json:"pairingPin,omitempty"`
	PairCode   string                   `json:"pairCode,omitempty"`
	ExpiresAt  string                   `json:"expiresAt,omitempty"`
	Received   []services.ShelfManifest `json:"received,omitempty"`
}

func (a *App) GetSyncConfig() services.SyncConfig {
	return services.LoadSyncConfig()
}

func (a *App) SaveSyncConfig(cfg services.SyncConfig) error {
	if strings.EqualFold(strings.TrimSpace(cfg.SyncScope), "workspace") {
		return fmt.Errorf("workspace sync scope is disabled until full workspace authorization is available; select approved projects instead")
	}
	if cfg.Policy != services.RoutingPolicyPaused {
		if !strings.EqualFold(strings.TrimSpace(cfg.SyncScope), "selected") || len(cfg.WatchedRepos) == 0 {
			return fmt.Errorf("select at least one approved project before enabling sync")
		}
	}
	return services.SaveSyncConfig(cfg)
}

func (a *App) ListPairedDevices() ([]services.PairedDevice, error) {
	return services.ListPairedDevices()
}

func (a *App) ExportRepoShelfBundle(repoPath, outPath, passphrase string, includeEnv bool) (*services.ShelfExportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	var userID uuid.UUID
	if err == nil && user != nil {
		userID = user.ID
	}
	return services.ExportRepoShelfBundle(ctx, services.ShelfExportOptions{
		RepoDir:    repoPath,
		OutPath:    outPath,
		Passphrase: passphrase,
		IncludeEnv: includeEnv,
		DB:         a.db,
		UserID:     userID,
	})
}

func (a *App) ImportRepoShelfBundle(bundlePath, targetDir, passphrase string, applyWorktree bool) (*services.ShelfImportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ImportRepoShelfBundle(ctx, a.db, user.ID, bundlePath, targetDir, passphrase, applyWorktree)
}

func (a *App) ListSyncFolderSnapshots() ([]services.FolderSnapshotSummary, error) {
	cfg := services.LoadSyncConfig()
	if strings.TrimSpace(cfg.SyncFolder) == "" {
		return []services.FolderSnapshotSummary{}, nil
	}
	return services.ListSyncFolderSnapshots(cfg.SyncFolder)
}

func (a *App) SendSmartSync(repoPath, passphrase, targetPeerAddr string, includeEnv bool) (*services.SmartSyncResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	var userID uuid.UUID
	if err == nil && user != nil {
		userID = user.ID
	}
	cfg := services.LoadSyncConfig()
	return services.RouteSmartSync(ctx, services.ShelfExportOptions{
		RepoDir:              repoPath,
		Passphrase:           passphrase,
		IncludeEnv:           includeEnv,
		AllowOneOffUnwatched: false,
		DB:                   a.db,
		UserID:               userID,
	}, cfg, targetPeerAddr)
}

func (a *App) SendOneOffTransfer(repoPath, passphrase, targetPeerAddr string, includeEnv bool) (*services.SmartSyncResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	var userID uuid.UUID
	if err == nil && user != nil {
		userID = user.ID
	}
	cfg := services.LoadSyncConfig()
	return services.RouteSmartSync(ctx, services.ShelfExportOptions{
		RepoDir:              repoPath,
		Passphrase:           passphrase,
		IncludeEnv:           includeEnv,
		AllowOneOffUnwatched: true,
		DB:                   a.db,
		UserID:               userID,
	}, cfg, targetPeerAddr)
}

func (a *App) StartLANReceiveSession(destRootDir, passphrase string) (*LANReceiveStatus, error) {
	a.mu.Lock()
	if a.lanRecv != nil {
		old := a.lanRecv
		a.lanRecv = nil
		a.mu.Unlock()
		_ = old.Close()
		a.mu.Lock()
	}
	a.mu.Unlock()

	if strings.TrimSpace(destRootDir) == "" {
		roots := a.GetScanRoots()
		if len(roots) > 0 {
			destRootDir = roots[0]
		} else {
			destRootDir, _ = os.Getwd()
		}
	}
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	sess, err := services.StartLANReceiver(ctx, a.db, user.ID, destRootDir, passphrase, false)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.lanRecv = sess
	a.mu.Unlock()
	return &LANReceiveStatus{
		Active:     true,
		Address:    sess.Address,
		PairingPIN: sess.PairingPIN,
		PairCode:   sess.PairCode,
		ExpiresAt:  sess.ExpiresAt.Format(time.RFC3339),
		Received:   sess.Received(),
	}, nil
}

func (a *App) SetLANEnabled(enabled bool) (services.SyncConfig, error) {
	return services.SetLANEnabled(enabled)
}

func (a *App) DiscoverLANPeers() ([]services.LANPeerBeacon, error) {
	ctx, cancel := context.WithTimeout(a.safeCtx(), 2500*time.Millisecond)
	defer cancel()
	return services.DiscoverLANPeers(ctx, 2200*time.Millisecond)
}

func (a *App) StopLANReceiveSession() error {
	a.mu.Lock()
	sess := a.lanRecv
	a.lanRecv = nil
	a.mu.Unlock()
	if sess != nil {
		return sess.Close()
	}
	return nil
}

func (a *App) PairLANDevice(peerAddr, pin string) (*services.PairedDevice, error) {
	return services.PairWithLANPeer(a.safeCtx(), peerAddr, pin)
}

func (a *App) IsAutoShadowEnvEnabled(repoPath string) bool {
	return services.IsAutoShadowEnabled(repoPath)
}

func (a *App) SetAutoShadowEnvEnabled(repoPath string, enabled bool) (*services.AutoShadowResult, error) {
	if err := services.SetAutoShadowEnabled(repoPath, enabled); err != nil {
		return nil, err
	}
	if enabled {
		if !services.IsGlobalHookInstalled() && !services.IsRepoHookInstalled(repoPath) {
			_ = services.InstallRepoPreCommitHook(repoPath)
		}
		return services.AutoShadowRepoEnvFiles(repoPath, services.AutoShadowOptions{})
	}
	return &services.AutoShadowResult{Enabled: false}, nil
}

func (a *App) SyncGitHubDeviceRing() (int, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return 0, err
	}
	cfg := services.LoadSyncConfig()
	if (cfg.Policy != services.RoutingPolicyAuto && cfg.Policy != services.RoutingPolicyGitHub) && strings.TrimSpace(cfg.GitHubAccount) == "" {
		return 0, fmt.Errorf("connect a GitHub sync account first in Devices & Sync")
	}
	keys, err := services.SyncGitHubDeviceRing(ctx, a.db, user.ID, cfg.GitHubAccount)
	if err != nil {
		return 0, err
	}
	return len(keys), nil
}

func (a *App) ListDeviceTrustRecords() ([]services.DeviceTrustRecord, error) {
	recs, err := services.ListDeviceTrustRecords()
	if err != nil {
		return nil, err
	}
	cfg := services.LoadSyncConfig()
	cloudSyncConnected := cfg.Policy == services.RoutingPolicyAuto || cfg.Policy == services.RoutingPolicyGitHub || strings.TrimSpace(cfg.GitHubAccount) != ""
	if cloudSyncConnected {
		return recs, nil
	}
	filtered := make([]services.DeviceTrustRecord, 0, len(recs))
	for _, r := range recs {
		if r.IsSelf || !strings.EqualFold(strings.TrimSpace(r.Source), "github-vault") {
			filtered = append(filtered, r)
		}
	}
	return filtered, nil
}

func (a *App) DisconnectGitHubSyncAccount(removeSelfFromVault bool) error {
	ctx := a.safeCtx()
	cfg := services.LoadSyncConfig()
	if removeSelfFromVault {
		user, err := a.getGuestUser()
		if err == nil && user != nil {
			_ = services.RemoveSelfDeviceFromConfiguredVault(ctx, a.db, user.ID, cfg.GitHubAccount)
		}
	}
	cfg.Policy = services.RoutingPolicyPaused
	cfg.GitHubAccount = ""
	if err := services.SaveSyncConfig(cfg); err != nil {
		return err
	}
	return services.DisconnectGitHubSyncState()
}

func (a *App) ApproveTrustedDevice(deviceID string) error {
	return services.ApproveTrustedDevice(deviceID)
}

func (a *App) RevokeTrustedDevice(deviceID string) error {
	return services.RevokeTrustedDevice(deviceID)
}

func (a *App) PurgeTrustedDevice(deviceID string, deleteFromVault bool) error {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	var userID uuid.UUID
	if err == nil && user != nil {
		userID = user.ID
	}
	return services.PurgeTrustedDevice(ctx, a.db, userID, deviceID, deleteFromVault)
}

func (a *App) PruneStaleVaultDevices() (*services.DevicePruneResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	var userID uuid.UUID
	if err == nil && user != nil {
		userID = user.ID
	}
	return services.PruneStaleVaultDevices(ctx, a.db, userID)
}

func (a *App) ListScanDrives() []string {
	return services.ListAvailableScanDrives()
}

func (a *App) DiscoverGitRepos(roots []string, scanAllDrives bool) ([]services.RepoScanResult, error) {
	return services.DiscoverGitRepos(a.db, a.safeCtx(), services.DiscoverGitReposOptions{
		Roots:         roots,
		ScanAllDrives: scanAllDrives,
	})
}

func (a *App) ListGitHubVaultSnapshots() ([]services.GitHubVaultSnapshotSummary, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ListGitHubVaultSnapshotsWithLocalMatch(ctx, a.db, user.ID, services.LoadSyncConfig(), a.GetScanRoots())
}

func (a *App) PullGitHubVaultSnapshot(accountName, snapshotPath, targetDir, passphrase string, applyWorktree, force bool) (*services.ShelfImportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.PullGitHubVaultSnapshot(ctx, a.db, user.ID, accountName, snapshotPath, targetDir, passphrase, services.ShelfImportOptions{
		ApplyWorktree: applyWorktree,
		Force:         force,
	})
}

func (a *App) AutoSyncAllDevices(force bool) (*services.AutoSyncRunSummary, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	cfg := services.LoadSyncConfig()
	if cfg.Policy == services.RoutingPolicyPaused {
		return &services.AutoSyncRunSummary{
			Errors: []string{"sync is paused — approve projects and enable sync first"},
		}, nil
	}
	if !strings.EqualFold(strings.TrimSpace(cfg.SyncScope), "selected") || len(cfg.WatchedRepos) == 0 {
		return &services.AutoSyncRunSummary{
			Errors: []string{"no approved projects selected for sync (choose repositories under Devices & Sync)"},
		}, nil
	}
	seen := make(map[string]bool)
	var repoPaths []string
	addPath := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		clean := filepath.Clean(trimmed)
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(clean)
		}
		if !seen[key] {
			seen[key] = true
			repoPaths = append(repoPaths, clean)
		}
	}
	for _, w := range cfg.WatchedRepos {
		addPath(w)
	}
	return services.AutoSyncWatchedRepos(ctx, a.db, user.ID, repoPaths, force)
}

// --- Stage 1: Workspaces (Circles) & Unified Context Resolution Engine ---

func (a *App) ListWorkspaces() ([]models.WorkspaceSummary, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ListWorkspaces(ctx, a.db, user.ID)
}

func (a *App) CreateWorkspace(input services.CreateWorkspaceInput) (*models.WorkspaceSummary, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.CreateWorkspace(ctx, a.db, user.ID, input)
}

func (a *App) AssignRepoWorkspace(repoPath, workspaceSlug, accountName string, markExternal bool) (*models.WorkspaceRepoBinding, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	binding, err := services.AssignRepoToWorkspace(ctx, a.db, user.ID, repoPath, workspaceSlug, accountName, markExternal)
	if err != nil {
		return nil, err
	}
	if !markExternal && strings.TrimSpace(accountName) != "" {
		_, _ = services.SwitchProfile(a.db, ctx, user.ID, accountName, services.ScopeLocal, repoPath)
	}
	return binding, nil
}

func (a *App) ResolveRepoContext(repoPath string, requireSensitive bool) (*services.RepoContextResult, error) {
	ctx := a.safeCtx()
	user, _ := a.getGuestUser()
	var userID uuid.UUID
	if user != nil {
		userID = user.ID
	}
	return services.ResolveRepoContext(ctx, a.db, userID, services.ContextResolveRequest{
		RepoDir:              repoPath,
		RequireSensitiveAuth: requireSensitive,
	})
}

// --- Stage 2: Scoped RBAC, Authorization Engine & Signed Workspace Manifests ---

func (a *App) GetWorkspaceGovernance(workspaceSlug string) (*services.WorkspaceGovernanceSnapshot, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.GetWorkspaceGovernance(ctx, a.db, user.ID, workspaceSlug)
}

func (a *App) CreateWorkspaceTeam(workspaceSlug, name, description string) (*models.WorkspaceTeam, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.CreateWorkspaceTeam(ctx, a.db, user.ID, workspaceSlug, name, description)
}

func (a *App) CreateWorkspaceProject(workspaceSlug, name, envTier, description string) (*models.WorkspaceProject, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.CreateWorkspaceProject(ctx, a.db, user.ID, workspaceSlug, name, envTier, description)
}

func (a *App) GrantWorkspaceProjectAccess(workspaceSlug, projectIdent, subjectType, subjectIdent, permissions string) (*models.ProjectGrant, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.GrantProjectAccess(ctx, a.db, user.ID, workspaceSlug, projectIdent, subjectType, subjectIdent, permissions, nil)
}

func (a *App) BindWorkspaceRole(workspaceSlug, subjectType, subjectIdent, role, effect, scopeType, scopeID string) (*models.RoleBinding, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.BindRole(ctx, a.db, user.ID, workspaceSlug, subjectType, subjectIdent, role, effect, scopeType, scopeID, nil)
}

func (a *App) EvaluateWorkspaceAuthz(workspaceIDStr, action, resourceType, resourceID string, requireFreshManifest, requireAccessLease bool, environment string) (*services.AuthzDecision, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	wsID, pErr := uuid.Parse(strings.TrimSpace(workspaceIDStr))
	if pErr != nil {
		if list, lErr := services.ListWorkspaces(ctx, a.db, user.ID); lErr == nil {
			for _, w := range list {
				if strings.EqualFold(w.Slug, workspaceIDStr) || strings.EqualFold(w.Name, workspaceIDStr) {
					wsID, _ = uuid.Parse(w.ID)
					break
				}
			}
		}
	}
	return services.EvaluateAuthorization(ctx, a.db, services.AuthzRequest{
		SubjectUserID:        user.ID,
		Action:               action,
		WorkspaceID:          wsID,
		ResourceType:         resourceType,
		ResourceID:           resourceID,
		RequireFreshManifest: requireFreshManifest,
		RequireAccessLease:   requireAccessLease,
		Environment:          environment,
	})
}

func (a *App) CreateWorkspaceSignerKey(workspaceSlug, label, role string) (*models.WorkspaceSignerKey, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.CreateWorkspaceSignerKey(ctx, a.db, user.ID, workspaceSlug, label, role)
}

func (a *App) RevokeWorkspaceSignerKey(workspaceSlug, keyID string) error {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return services.RevokeWorkspaceSignerKey(ctx, a.db, user.ID, workspaceSlug, keyID)
}

func (a *App) IssueSignedWorkspaceManifest(workspaceSlug string, threshold, ttlHours int, exportRepoDir string) (*services.SignedWorkspaceManifest, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.IssueSignedWorkspaceManifest(ctx, a.db, user.ID, workspaceSlug, services.IssueManifestOptions{
		Threshold:       threshold,
		TTLHours:        ttlHours,
		ExportToRepoDir: exportRepoDir,
	})
}

func (a *App) VerifyWorkspaceManifest(repoOrFilePath string) (*services.SignedWorkspaceManifest, error) {
	return services.VerifyRepoManifestFile(a.safeCtx(), a.db, repoOrFilePath)
}

// --- Stage 4: Metadata-Bound Vault v3, Device Key Enrollment & Break-Glass Access Leases ---

func (a *App) GetVaultGovernance(workspaceSlug string) (*services.VaultGovernanceSnapshot, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.GetVaultGovernanceSnapshot(ctx, a.db, user.ID, workspaceSlug)
}

func (a *App) EnrollLocalDeviceToWorkspace(workspaceSlug string) (*models.EnrolledVaultDevice, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.EnrollLocalDeviceToWorkspace(ctx, a.db, user.ID, workspaceSlug)
}

func (a *App) ApproveWorkspaceVaultDevice(workspaceSlug, deviceID string) error {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return services.ApproveEnrolledVaultDevice(ctx, a.db, user.ID, workspaceSlug, deviceID)
}

func (a *App) RevokeWorkspaceVaultDevice(workspaceSlug, deviceID string) error {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return services.RevokeEnrolledVaultDevice(ctx, a.db, user.ID, workspaceSlug, deviceID)
}

func (a *App) LockProjectEnvVaultV3(workspaceSlug, projectIdent, repoDir, srcEnvPath, classification string, useEnrolledDevices bool) (*services.EnvLockResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	res, _, err := services.LockProjectEnvV3(ctx, a.db, user.ID, workspaceSlug, projectIdent, repoDir, srcEnvPath, "", classification, nil, useEnrolledDevices)
	return res, err
}

func (a *App) RotateWorkspaceVaultAfterOffboard(workspaceSlug, repoDir, vaultFileName string) (*services.EnvLockResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.RotateWorkspaceVaultAfterOffboarding(ctx, a.db, user.ID, workspaceSlug, repoDir, vaultFileName, nil)
}

func (a *App) RequestVaultAccessLease(workspaceSlug, projectIdent, vaultID, envTier, permission, reason string, durationMinutes int) (*models.VaultAccessRequest, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.RequestVaultAccessLease(ctx, a.db, user.ID, workspaceSlug, projectIdent, vaultID, envTier, permission, reason, durationMinutes)
}

func (a *App) ApproveVaultAccessLease(workspaceSlug, requestID, note string) (*models.VaultAccessLease, error) {
	reqID, err := uuid.Parse(strings.TrimSpace(requestID))
	if err != nil || reqID == uuid.Nil {
		return nil, fmt.Errorf("invalid request ID %q", requestID)
	}
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ApproveVaultAccessLease(ctx, a.db, user.ID, workspaceSlug, reqID, note, time.Now().UTC())
}

func (a *App) RevokeVaultAccessLease(workspaceSlug, leaseID string) error {
	lID, err := uuid.Parse(strings.TrimSpace(leaseID))
	if err != nil || lID == uuid.Nil {
		return fmt.Errorf("invalid lease ID %q", leaseID)
	}
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	return services.RevokeVaultAccessLease(ctx, a.db, user.ID, workspaceSlug, lID)
}

func (a *App) GetWorkspaceSyncPolicy(workspaceSlug string) (*services.WorkspaceSyncPolicySummary, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.GetWorkspaceSyncPolicy(ctx, a.db, user.ID, workspaceSlug)
}

func (a *App) UpsertWorkspaceSyncPolicy(workspaceSlug string, input services.UpsertWorkspaceSyncRouteInput) (*services.WorkspaceSyncPolicySummary, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.UpsertWorkspaceSyncPolicy(ctx, a.db, user.ID, workspaceSlug, input)
}

func (a *App) RefreshWorkspaceTrust(workspaceSlug, repoDir string) (*services.WorkspaceTrustRefreshResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.RefreshWorkspaceTrustBeforeSync(ctx, a.db, user.ID, workspaceSlug, repoDir)
}

func (a *App) ListSyncTransferSessions(workspaceSlug, repoDir string) ([]models.SyncTransferSession, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ListSyncTransferSessions(ctx, a.db, user.ID, workspaceSlug, repoDir, 25)
}

func (a *App) PullGitHubVaultSnapshotWithStrategy(accountName, snapshotPath, targetDir, passphrase string, applyWorktree, force bool, conflictStrategy string) (*services.ShelfImportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.PullGitHubVaultSnapshot(ctx, a.db, user.ID, accountName, snapshotPath, targetDir, passphrase, services.ShelfImportOptions{
		ApplyWorktree:    applyWorktree,
		Force:            force,
		ConflictStrategy: conflictStrategy,
	})
}

func (a *App) ImportRepoShelfBundleWithStrategy(bundlePath, targetDir, passphrase string, applyWorktree, force bool, conflictStrategy string) (*services.ShelfImportResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ImportRepoShelfBundleWithOptions(ctx, a.db, user.ID, bundlePath, targetDir, passphrase, services.ShelfImportOptions{
		ApplyWorktree:    applyWorktree,
		Force:            force,
		ConflictStrategy: conflictStrategy,
	})
}

func (a *App) GetWorkspaceActivityInsights(workspaceSlug string) (*services.WorkspaceActivitySummary, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.GetWorkspaceActivityInsights(ctx, a.db, user.ID, workspaceSlug, 25)
}

func (a *App) InspectWorkspaceProjectHealth(workspaceSlug string, extraRepos []string) (*services.WorkspaceProjectHealthReport, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.InspectWorkspaceProjectHealth(ctx, a.db, user.ID, workspaceSlug, extraRepos)
}

func (a *App) PreviewWorkspaceCleanup(workspaceSlug string, extraRepos []string, minAgeHours int) (*services.WorkspaceCleanPreview, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.PreviewWorkspaceCleanup(ctx, a.db, user.ID, workspaceSlug, extraRepos, minAgeHours)
}

func (a *App) ExecuteWorkspaceCleanup(workspaceSlug string, extraRepos, targetPaths []string) (*services.WorkspaceCleanResult, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.ExecuteWorkspaceCleanup(ctx, a.db, user.ID, workspaceSlug, extraRepos, targetPaths)
}

// --- Design-Matched Studio Capabilities (Diff/Conflict/Env Compare/Rule Sim/History/Session Lock) ---

func (a *App) CompareRepoEnvironments(repoPath string) (*services.EnvCompareReport, error) {
	return services.CompareRepoEnvironments(repoPath)
}

func (a *App) SaveRepoEnvVariable(repoPath, fileName, key, value string) error {
	return services.SaveRepoEnvProfileVar(repoPath, fileName, key, value)
}

func (a *App) CreateRepoEnvProfile(repoPath, fileName string, initialVars map[string]string) error {
	return services.CreateRepoEnvProfile(repoPath, fileName, initialVars)
}

func (a *App) GetConflictFileDetail(repoPath, relPath string) (*services.ConflictFileDetail, error) {
	return services.GetConflictFileDetail(repoPath, relPath)
}

func (a *App) ResolveConflictFile(repoPath, relPath, strategy, manualContent string) error {
	return services.ResolveConflictFile(repoPath, relPath, strategy, manualContent)
}

func (a *App) SimulateRepoRules(repoPath string) (*services.RuleSimulationReport, error) {
	ctx := a.safeCtx()
	user, err := a.getGuestUser()
	if err != nil {
		return nil, err
	}
	return services.SimulateRepoRules(a.db, ctx, user.ID, repoPath)
}

func (a *App) GetRepoRemotes(repoPath string) ([]services.RepoRemoteInfo, error) {
	return services.GetRepoRemotes(repoPath)
}

func (a *App) ListCommitGraph(repoPath string, limit int) ([]services.CommitGraphNode, error) {
	return services.ListCommitGraph(repoPath, limit)
}

func (a *App) RevertRepoCommit(repoPath, hash string) error {
	return services.RevertRepoCommit(repoPath, hash)
}

func (a *App) SafeSyncRepoWithStrategy(repoPath, strategy string) (*services.SafeSyncResult, error) {
	return services.SafeSyncRepoWithStrategy(repoPath, strategy)
}

func (a *App) DeleteLocalRepositoryDir(repoPath, confirmName string) error {
	return services.DeleteLocalRepositoryDir(repoPath, confirmName)
}

func (a *App) GetSessionLockEnabled() bool {
	user, err := a.getGuestUser()
	if err != nil || user.Settings == nil {
		return false
	}
	hash, _ := user.Settings["appLockHash"].(string)
	return strings.TrimSpace(hash) != ""
}

func (a *App) SetSessionLockPasscode(passcode string) error {
	hashed, err := services.HashSessionPasscode(passcode)
	if err != nil {
		return err
	}
	user, err := a.getGuestUser()
	if err != nil {
		return err
	}
	if user.Settings == nil {
		user.Settings = models.MapJSON{}
	}
	user.Settings["appLockHash"] = hashed
	return repository.NewUserRepository(a.db).Update(a.safeCtx(), user)
}

func (a *App) VerifySessionLockPasscode(passcode string) bool {
	user, err := a.getGuestUser()
	if err != nil || user.Settings == nil {
		return true
	}
	hash, _ := user.Settings["appLockHash"].(string)
	if strings.TrimSpace(hash) == "" {
		return true
	}
	return services.VerifySessionPasscode(hash, passcode)
}

func (a *App) ClearSessionLockPasscode(currentPasscode string) error {
	user, err := a.getGuestUser()
	if err != nil || user.Settings == nil {
		return err
	}
	hash, _ := user.Settings["appLockHash"].(string)
	if strings.TrimSpace(hash) != "" && !services.VerifySessionPasscode(hash, currentPasscode) {
		return fmt.Errorf("incorrect passcode")
	}
	delete(user.Settings, "appLockHash")
	return repository.NewUserRepository(a.db).Update(a.safeCtx(), user)
}

// --- Enterprise Opt-In Redacted Crash & Error Telemetry ---

func (a *App) GetTelemetrySettings() services.TelemetrySettingsView {
	return services.GetTelemetrySettingsView()
}

func (a *App) SaveTelemetrySettings(input services.TelemetryConfig) (services.TelemetrySettingsView, error) {
	if _, err := services.SaveTelemetryConfig(input); err != nil {
		return services.GetTelemetrySettingsView(), err
	}
	return services.GetTelemetrySettingsView(), nil
}

func (a *App) ListQueuedTelemetryEvents() []services.TelemetryPayloadEvent {
	return services.ListTelemetryQueue()
}

func (a *App) ListRecentTelemetryErrors() []services.TelemetryPayloadEvent {
	return services.ListRecentInMemoryErrors()
}

func (a *App) GetSampleTelemetryPayload() services.TelemetryPayloadEvent {
	return services.BuildSampleTelemetryEvent(appVersion)
}

func (a *App) ClearTelemetryQueue() error {
	return services.ClearTelemetryQueue()
}

func (a *App) SendTelemetryQueueNow() (*services.TelemetryFlushResult, error) {
	ctx, cancel := context.WithTimeout(a.safeCtx(), 6*time.Second)
	defer cancel()
	return services.FlushTelemetryQueue(ctx)
}

func (a *App) ReportDesktopError(surface, component, code, message, stack string, forceQueue bool) *services.TelemetryPayloadEvent {
	return a.ReportDesktopErrorDetailed(surface, component, code, message, stack, nil, forceQueue)
}

func (a *App) ReportDesktopErrorDetailed(
	surface, component, code, message, stack string,
	breadcrumbs []services.TelemetryBreadcrumb,
	forceQueue bool,
) *services.TelemetryPayloadEvent {
	return services.CaptureDesktopErrorWithBreadcrumbsAsync(surface, component, code, message, stack, appVersion, breadcrumbs, forceQueue)
}

// --- Helpers ---

func appCliAvailable() bool {
	if _, err := exec.LookPath("gitm"); err == nil {
		return true
	}
	return platformIsAlreadyInstalled()
}

func appRestoreBinary(src, dest string) error {
	data, err := embeddedBinaries.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dest, data, 0755); err == nil {
		_ = os.Remove(dest + ".old")
		return nil
	} else {
		// On Windows, a currently running executable cannot be overwritten in-place,
		// but can be renamed aside before writing the new copy.
		backup := dest + ".old"
		_ = os.Remove(backup)
		if rErr := os.Rename(dest, backup); rErr == nil {
			if wErr := os.WriteFile(dest, data, 0755); wErr == nil {
				return nil
			}
			_ = os.Rename(backup, dest)
		}
		return err
	}
}
