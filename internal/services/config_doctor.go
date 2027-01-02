package services

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"gorm.io/gorm"
)

// Diagnostic holds a single diagnostic check result
type Diagnostic struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Message    string `json:"message"`
	Severity   string `json:"severity"`
	CanAutoFix bool   `json:"canAutoFix"`
}

// RunDiagnostics performs comprehensive checks on the Git and GitMultiverse setup
func RunDiagnostics(db *gorm.DB, ctx context.Context) []Diagnostic {
	var results []Diagnostic

	results = append(results, checkGitInstalled())
	results = append(results, checkGitVersion())
	results = append(results, checkGlobalGitConfig())
	results = append(results, checkSSHDirectory())
	results = append(results, checkSSHAgent())
	results = append(results, checkSSHConnectivity("github.com"))
	results = append(results, checkSSHConnectivity("gitlab.com"))
	results = append(results, checkCLIInPath())
	results = append(results, checkDatabaseHealth(db))
	results = append(results, checkAccountsConfigured(db, ctx))
	results = append(results, checkSSHKeyPermissions())
	results = append(results, checkGitCredentialHelper())
	results = append(results, checkGlobalHookStatus())
	results = append(results, checkWindowsLongPaths())
	results = append(results, checkShellGitWrapperConflict())
	results = append(results, checkProxyAndCA())
	results = append(results, checkLegacyCheckpoints())

	return results
}

// FixDiagnostic attempts to auto-fix a specific diagnostic issue
func FixDiagnostic(db *gorm.DB, ctx context.Context, name string) error {
	switch name {
	case "cli-in-path":
		return fixCLIInPath()
	case "ssh-directory":
		return fixSSHDirectory()
	case "global-git-config":
		return fixGlobalGitConfig(db, ctx)
	case "ssh-key-permissions":
		return fixSSHKeyPermissions()
	case "git-credential-helper":
		return fixGitCredentialHelper()
	case "global-pre-commit-hook":
		return InstallGlobalPreCommitHook()
	case "windows-longpaths":
		_, err := HiddenCmd("git", "config", "--global", "core.longpaths", "true").CombinedOutput()
		return err
	case "shell-git-wrapper-conflict":
		return fixShellGitWrapperConflict()
	default:
		return fmt.Errorf("no auto-fix available for: %s", name)
	}
}

func checkGitInstalled() Diagnostic {
	d := Diagnostic{Name: "git-installed", Severity: "critical"}
	for _, p := range gitExePaths() {
		if _, err := exec.LookPath(p); err == nil {
			d.Status = "pass"
			d.Message = "Git is installed and available"
			return d
		}
	}
	d.Status = "fail"
	d.Message = "Git is not installed or not in PATH"
	return d
}

func checkGitVersion() Diagnostic {
	d := Diagnostic{Name: "git-version", Severity: "warning"}
	for _, p := range gitExePaths() {
		if out, err := HiddenCmd(p, "--version").Output(); err == nil {
			d.Status = "pass"
			d.Message = strings.TrimSpace(string(out))
			return d
		}
	}
	d.Status = "fail"
	d.Message = "Could not determine Git version"
	return d
}

func checkGlobalGitConfig() Diagnostic {
	d := Diagnostic{Name: "global-git-config", Severity: "warning", CanAutoFix: true}
	email, _ := HiddenCmd("git", "config", "--global", "user.email").Output()
	name, _ := HiddenCmd("git", "config", "--global", "user.name").Output()
	if strings.TrimSpace(string(email)) == "" || strings.TrimSpace(string(name)) == "" {
		d.Status = "warn"
		d.Message = "Global git config is missing user.name or user.email"
		return d
	}
	d.Status = "pass"
	d.Message = fmt.Sprintf("Global config: %s <%s>", strings.TrimSpace(string(name)), strings.TrimSpace(string(email)))
	return d
}

func checkSSHDirectory() Diagnostic {
	d := Diagnostic{Name: "ssh-directory", Severity: "warning", CanAutoFix: true}
	home, _ := os.UserHomeDir()
	sshDir := filepath.Join(home, ".ssh")
	if _, err := os.Stat(sshDir); os.IsNotExist(err) {
		d.Status = "warn"
		d.Message = "~/.ssh directory does not exist"
		return d
	}
	d.Status = "pass"
	d.Message = "~/.ssh directory exists"
	return d
}

func checkSSHAgent() Diagnostic {
	d := Diagnostic{Name: "ssh-agent", Severity: "info"}
	if runtime.GOOS == "windows" {
		if os.Getenv("SSH_AUTH_SOCK") != "" {
			d.Status = "pass"
			d.Message = "SSH agent socket is active"
			return d
		}
		psExe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if os.Getenv("SystemRoot") == "" {
			psExe = "powershell"
		}
		out, err := HiddenCmd(psExe, "-NoProfile", "-Command", "(Get-Service ssh-agent -ErrorAction SilentlyContinue).Status").Output()
		if err != nil || strings.TrimSpace(string(out)) != "Running" {
			d.Status = "warn"
			d.Message = "Windows SSH Agent service is turned off (optional — HTTPS tokens and saved SSH keys still work)"
			return d
		}
	} else {
		sock := os.Getenv("SSH_AUTH_SOCK")
		if sock == "" {
			d.Status = "warn"
			d.Message = "SSH_AUTH_SOCK is not set"
			return d
		}
		if _, err := os.Stat(sock); err != nil {
			d.Status = "warn"
			d.Message = "SSH_AUTH_SOCK socket is unreachable: " + sock
			return d
		}
	}
	d.Status = "pass"
	d.Message = "SSH agent is running"
	return d
}

func checkSSHConnectivity(host string) Diagnostic {
	d := Diagnostic{Name: fmt.Sprintf("ssh-connectivity-%s", host), Severity: "info"}
	home, _ := os.UserHomeDir()
	sshDir := filepath.Join(home, ".ssh")
	if _, statErr := os.Stat(sshDir); os.IsNotExist(statErr) {
		d.Status = "warn"
		d.Message = fmt.Sprintf("~/.ssh does not exist (cannot authenticate SSH to %s until keys are created)", host)
		return d
	}
	conn, err := net.DialTimeout("tcp", host+":22", 5*time.Second)
	if err != nil {
		d.Status = "warn"
		d.Message = fmt.Sprintf("Cannot reach %s:22 - %s", host, err.Error())
		return d
	}
	_ = conn.Close()
	d.Status = "pass"
	d.Message = fmt.Sprintf("TCP %s:22 reachable and ~/.ssh directory present", host)
	return d
}

func checkProxyAndCA() Diagnostic {
	d := Diagnostic{Name: "network-proxy-ca", Severity: "info"}
	summary, warn := DetectProxyAndCAStatus()
	if warn != "" {
		d.Status = "warn"
		d.Severity = "warning"
		d.Message = warn
		return d
	}
	d.Status = "info"
	d.Message = summary
	return d
}

func checkLegacyCheckpoints() Diagnostic {
	d := Diagnostic{Name: "legacy-checkpoints", Severity: "warning"}
	count, err := CountLegacyFlatCheckpoints(".")
	if err != nil {
		d.Status = "info"
		d.Message = "Not inside a Git repository (skipped legacy checkpoint check)"
		return d
	}
	if count > 0 {
		d.Status = "warn"
		d.Message = fmt.Sprintf("Found %d legacy v2.5.1 flat ref(s) in refs/gitm-checkpoints/; older checkpoints may contain .env blobs in .git/objects — prune legacy refs and rotate exposed secrets", count)
		return d
	}
	d.Status = "pass"
	d.Message = "No legacy flat v2.5.1 checkpoint refs detected"
	return d
}

func checkCLIInPath() Diagnostic {
	d := Diagnostic{Name: "cli-in-path", Severity: "warning", CanAutoFix: true}
	if p, err := exec.LookPath("gitm"); err == nil {
		d.Status = "pass"
		d.Message = "gitm terminal command found at " + p
		return d
	}
	d.Status = "warn"
	d.Message = "gitm terminal command is not added to PATH yet"
	return d
}

func checkDatabaseHealth(db *gorm.DB) Diagnostic {
	d := Diagnostic{Name: "database-health", Severity: "info"}
	if db == nil {
		d.Status = "info"
		d.Message = "Database not initialized yet (run 'gitm account import' or 'gitm account add')"
		return d
	}
	sqlDB, err := db.DB()
	if err != nil {
		d.Status = "fail"
		d.Severity = "critical"
		d.Message = "Database connection is broken"
		return d
	}
	if err := sqlDB.Ping(); err != nil {
		d.Status = "fail"
		d.Severity = "critical"
		d.Message = "Database ping failed"
		return d
	}
	d.Status = "pass"
	d.Message = "Database is healthy"
	return d
}

func checkAccountsConfigured(db *gorm.DB, ctx context.Context) Diagnostic {
	d := Diagnostic{Name: "accounts-configured", Severity: "info"}
	if db == nil {
		d.Status = "warn"
		d.Message = "No Git accounts configured yet (run 'gitm account import' or 'gitm account add')"
		return d
	}
	userRepo := repository.NewUserRepository(db)
	user, err := userRepo.FindGuest(ctx)
	if err != nil {
		d.Status = "warn"
		d.Message = "No Git accounts configured yet"
		return d
	}
	accRepo := repository.NewAccountRepository(db)
	accounts, _ := accRepo.FindByUserID(ctx, user.ID)
	if len(accounts) == 0 {
		d.Status = "warn"
		d.Message = "No Git accounts configured"
		return d
	}
	d.Status = "pass"
	d.Message = fmt.Sprintf("%d account(s) configured", len(accounts))
	return d
}

func isPrivateSSHKeyFile(sshDir, name string) bool {
	if name == "" || strings.HasSuffix(name, ".pub") {
		return false
	}
	ignored := map[string]bool{
		"known_hosts": true, "known_hosts.old": true, "config": true,
		"authorized_keys": true, "authorized_keys2": true,
		"allowed_signers": true, ".ds_store": true,
	}
	if ignored[strings.ToLower(name)] {
		return false
	}
	if _, err := os.Stat(filepath.Join(sshDir, name+".pub")); err == nil {
		return true
	}
	head, err := os.ReadFile(filepath.Join(sshDir, name))
	if err == nil && strings.Contains(string(head), "PRIVATE KEY") {
		return true
	}
	return false
}

func checkSSHKeyPermissions() Diagnostic {
	d := Diagnostic{Name: "ssh-key-permissions", Severity: "warning", CanAutoFix: true}
	if runtime.GOOS == "windows" {
		d.Status = "pass"
		d.Message = "SSH folder access settings look good on Windows"
		return d
	}
	home, _ := os.UserHomeDir()
	sshDir := filepath.Join(home, ".ssh")
	info, err := os.Stat(sshDir)
	if err != nil {
		d.Status = "warn"
		d.Message = "~/.ssh directory not found"
		return d
	}
	if info.Mode().Perm() != 0700 {
		d.Status = "warn"
		d.Message = fmt.Sprintf("~/.ssh has permissions %o, should be 0700", info.Mode().Perm())
		return d
	}

	entries, _ := os.ReadDir(sshDir)
	for _, entry := range entries {
		name := entry.Name()
		if !isPrivateSSHKeyFile(sshDir, name) {
			continue
		}
		if st, err := os.Stat(filepath.Join(sshDir, name)); err == nil && !st.IsDir() {
			perm := st.Mode().Perm()
			if perm&0177 != 0 {
				d.Status = "warn"
				d.Message = fmt.Sprintf("Private key %s has permissions %o, should be 0600 or 0400", name, perm)
				return d
			}
		}
	}

	d.Status = "pass"
	d.Message = "SSH key permissions are correct"
	return d
}

func checkGitCredentialHelper() Diagnostic {
	d := Diagnostic{Name: "git-credential-helper", Severity: "warning", CanAutoFix: true}
	out, err := HiddenCmd("git", "config", "--global", "--get-all", "credential.helper").Output()
	rawLines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}

	sysOut, _ := HiddenCmd("git", "config", "--system", "--get-all", "credential.helper").Output()
	hasSystemHelper := strings.TrimSpace(string(sysOut)) != ""

	hasGitm := false
	hasResetBeforeGitm := false
	for _, h := range rawLines {
		trimmed := strings.TrimSpace(h)
		if trimmed == "" && !hasGitm {
			hasResetBeforeGitm = true
		}
		if strings.Contains(trimmed, "gitm credential") {
			hasGitm = true
			break
		}
	}

	if hasGitm {
		if hasSystemHelper && !hasResetBeforeGitm {
			d.Status = "warn"
			d.Message = "System Git Credential Manager runs before gitm unless empty helper reset is set (click Auto-Fix)"
			return d
		}
		httpPathOut, _ := HiddenCmd("git", "config", "--global", "credential.useHttpPath").Output()
		if strings.TrimSpace(string(httpPathOut)) != "true" {
			d.Status = "warn"
			d.Message = "Separate push logins are on, but per-repo matching (useHttpPath) is turned off"
			return d
		}
		d.Status = "pass"
		d.Message = "Separate push logins are active for each project"
		return d
	}

	helperVal := strings.TrimSpace(string(out))
	if err != nil || helperVal == "" {
		d.Status = "warn"
		d.Message = "Separate push logins are not turned on yet (HTTPS pushes across multiple accounts may be blocked)"
		return d
	}

	d.Status = "warn"
	d.Message = fmt.Sprintf("Using Git's shared login helper (%s) — multiple HTTPS accounts may mix up logins and get blocked", strings.ReplaceAll(helperVal, "\n", ", "))
	return d
}

func checkGlobalHookStatus() Diagnostic {
	d := Diagnostic{Name: "global-pre-commit-hook", Severity: "info", CanAutoFix: true}
	if IsGlobalHookInstalled() {
		d.Status = "pass"
		d.Message = "Wrong-email commit blocker is turned on"
		return d
	}
	d.Status = "warn"
	d.Message = "Wrong-email commit blocker is turned off"
	return d
}

func checkWindowsLongPaths() Diagnostic {
	d := Diagnostic{Name: "windows-longpaths", Severity: "info", CanAutoFix: true}
	if runtime.GOOS != "windows" {
		d.Status = "pass"
		d.Message = "Long paths supported natively on this OS"
		d.CanAutoFix = false
		return d
	}
	if out, err := HiddenCmd("git", "config", "--global", "--get", "core.longpaths").Output(); err == nil && strings.TrimSpace(string(out)) == "true" {
		d.Status = "pass"
		d.Message = "Windows Git long paths (core.longpaths=true) enabled"
		return d
	}
	d.Status = "warn"
	d.Message = "Windows core.longpaths is unset (long node_modules/build paths may fail)"
	return d
}

// --- Auto-fix functions ---

func resolveGitmBinDir() (string, error) {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe), filepath.Join(filepath.Dir(exe), "bin"))
	}
	if runtime.GOOS == "windows" {
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			candidates = append(candidates, filepath.Join(localApp, "GitMultiverse", "bin"))
		}
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			candidates = append(candidates, filepath.Join(pf, "GitMultiverse", "bin"))
		} else {
			candidates = append(candidates, `C:\Program Files\GitMultiverse\bin`)
		}
	} else {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates,
				filepath.Join(home, ".local", "share", "gitmultiverse", "bin"),
				filepath.Join(home, ".local", "bin"),
			)
		}
		candidates = append(candidates, "/opt/homebrew/bin", "/usr/local/bin")
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "bin"))
	}

	exeName := "gitm"
	if runtime.GOOS == "windows" {
		exeName = "gitm.exe"
	}
	for _, dir := range candidates {
		if st, err := os.Stat(filepath.Join(dir, exeName)); err == nil && !st.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("%s not found in standard install directories", exeName)
}

func fixCLIInPath() error {
	binDir, err := resolveGitmBinDir()
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		home, hErr := os.UserHomeDir()
		if hErr != nil {
			return fmt.Errorf("add %s to your shell PATH", binDir)
		}
		shell := strings.ToLower(os.Getenv("SHELL"))
		targets := []string{".zshrc", ".bashrc", ".profile"}
		if strings.Contains(shell, "zsh") {
			targets = []string{".zshrc", ".zprofile"}
		} else if strings.Contains(shell, "bash") {
			targets = []string{".bashrc", ".bash_profile", ".profile"}
		}
		quotedLine := fmt.Sprintf("\nexport PATH=\"%s:$PATH\" # GitMultiverse\n", strings.ReplaceAll(binDir, `"`, `\"`))
		wrote := false
		for _, rc := range targets {
			rcPath := filepath.Join(home, rc)
			data, rErr := os.ReadFile(rcPath)
			if rErr == nil {
				if strings.Contains(string(data), binDir) || strings.Contains(string(data), "# GitMultiverse") {
					wrote = true
					continue
				}
				if f, oErr := os.OpenFile(rcPath, os.O_APPEND|os.O_WRONLY, 0644); oErr == nil {
					_, _ = f.WriteString(quotedLine)
					_ = f.Close()
					wrote = true
				}
			}
		}
		if !wrote && len(targets) > 0 {
			rcPath := filepath.Join(home, targets[0])
			if f, oErr := os.OpenFile(rcPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); oErr == nil {
				_, _ = f.WriteString(quotedLine)
				_ = f.Close()
				wrote = true
			}
		}
		if !wrote {
			return fmt.Errorf("add %s to your shell PATH (~/.zshrc or ~/.bashrc)", binDir)
		}
		_ = os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+binDir)
		return nil
	}
	// Preserve REG_EXPAND_SZ tokens using DoNotExpandEnvironmentNames and append user binDir safely via env var.
	script := `$target = ($env:GITM_ADD_PATH).TrimEnd('\'); ` +
		`$regKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true); ` +
		`if (-not $regKey) { $regKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment') }; ` +
		`$cur = $regKey.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames); ` +
		`$parts = @(); if ($cur) { $parts = ($cur -split ';') | ForEach-Object { $_.TrimEnd('\') } | Where-Object { $_ } }; ` +
		`if ([string]::IsNullOrEmpty($cur)) { $regKey.SetValue('Path', $target, [Microsoft.Win32.RegistryValueKind]::ExpandString) } ` +
		`elseif ($parts -notcontains $target) { $regKey.SetValue('Path', ($cur.TrimEnd(';') + ';' + $target), [Microsoft.Win32.RegistryValueKind]::ExpandString) }`
	psExe := "powershell"
	if sr := os.Getenv("SystemRoot"); sr != "" {
		psExe = filepath.Join(sr, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	}
	cmd := HiddenCmd(psExe, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "GITM_ADD_PATH="+binDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to update User PATH: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	_ = os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+binDir)
	return nil
}

func fixSSHDirectory() error {
	home, _ := os.UserHomeDir()
	return os.MkdirAll(filepath.Join(home, ".ssh"), 0700)
}

func fixGlobalGitConfig(db *gorm.DB, ctx context.Context) error {
	userRepo := repository.NewUserRepository(db)
	user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		return err
	}
	accRepo := repository.NewAccountRepository(db)
	acc, err := accRepo.FindDefault(ctx, user.ID)
	if err != nil || acc == nil {
		accs, lErr := accRepo.FindByUserID(ctx, user.ID)
		if lErr != nil || len(accs) == 0 {
			return fmt.Errorf("no default account to configure global git config")
		}
		acc = &accs[0]
	}
	if out, err := HiddenCmd("git", "config", "--global", "user.email", acc.Email).CombinedOutput(); err != nil {
		return fmt.Errorf("set global user.email: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	if out, err := HiddenCmd("git", "config", "--global", "user.name", acc.AuthorName()).CombinedOutput(); err != nil {
		return fmt.Errorf("set global user.name: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func fixSSHKeyPermissions() error {
	home, _ := os.UserHomeDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.Chmod(sshDir, 0700); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	entries, _ := os.ReadDir(sshDir)
	for _, entry := range entries {
		name := entry.Name()
		if !isPrivateSSHKeyFile(sshDir, name) {
			continue
		}
		_ = os.Chmod(filepath.Join(sshDir, name), 0600)
	}
	return nil
}

func fixGitCredentialHelper() error {
	gitBin := resolveRealGitBinary()
	if rawGlobal, err := HiddenCmd(gitBin, "config", "--global", "--list", "-z").Output(); err == nil {
		var helpers []string
		useHTTPPath := ""
		for _, rec := range strings.Split(string(rawGlobal), "\x00") {
			if rec == "" {
				continue
			}
			k, v := splitGitConfigKeyValue(rec)
			switch strings.ToLower(k) {
			case "credential.helper":
				helpers = append(helpers, strings.TrimSpace(v))
			case "credential.usehttppath":
				useHTTPPath = strings.TrimSpace(v)
			}
		}
		if len(helpers) == 2 && helpers[0] == "" && helpers[1] == "!gitm credential" && strings.EqualFold(useHTTPPath, "true") {
			return nil
		}
	}
	_ = HiddenCmd(gitBin, "config", "--global", "--unset-all", "credential.helper").Run()
	if out, err := HiddenCmd(gitBin, "config", "--global", "--add", "credential.helper", "").CombinedOutput(); err != nil {
		return fmt.Errorf("reset credential.helper: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	if out, err := HiddenCmd(gitBin, "config", "--global", "--add", "credential.helper", "!gitm credential").CombinedOutput(); err != nil {
		return fmt.Errorf("set credential.helper: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	if out, err := HiddenCmd(gitBin, "config", "--global", "credential.useHttpPath", "true").CombinedOutput(); err != nil {
		return fmt.Errorf("set credential.useHttpPath: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func findConflictingShellGitWrappers() []string {
	var hits []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, subDir := range []string{"WindowsPowerShell", "PowerShell"} {
			psPath := filepath.Join(home, "Documents", subDir, "Microsoft.PowerShell_profile.ps1")
			if data, rErr := os.ReadFile(psPath); rErr == nil && hasPowerShellGitCloneWrapper(string(data)) {
				hits = append(hits, psPath)
			}
		}
		for _, rc := range []string{".bashrc", ".zshrc", ".bash_profile", ".profile"} {
			rcPath := filepath.Join(home, rc)
			if data, rErr := os.ReadFile(rcPath); rErr == nil && hasUnixSmartCloneWrapper(string(data)) {
				hits = append(hits, rcPath)
			}
		}
	}
	gitBin := resolveRealGitBinary()
	if out, err := HiddenCmd(gitBin, "config", "--global", "--get", "alias.smart-clone").Output(); err == nil && strings.TrimSpace(string(out)) != "" {
		hits = append(hits, "git config --global alias.smart-clone")
	}
	return hits
}

func hasPowerShellGitCloneWrapper(content string) bool {
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	inFn := false
	depth := 0
	var fnBuf strings.Builder
	for _, line := range lines {
		low := strings.ToLower(strings.TrimSpace(line))
		if !inFn && strings.HasPrefix(low, "function git") && (low == "function git" || strings.HasPrefix(low, "function git ") || strings.HasPrefix(low, "function git{") || strings.HasPrefix(low, "function git(")) {
			inFn = true
			depth = 0
			fnBuf.Reset()
		}
		if inFn {
			fnBuf.WriteString(low)
			fnBuf.WriteByte('\n')
			depth += strings.Count(line, "{") - strings.Count(line, "}")
			if depth <= 0 && strings.Contains(fnBuf.String(), "{") {
				block := fnBuf.String()
				if strings.Contains(block, "smart-clone") && !strings.Contains(block, "gitmultiverse") {
					return true
				}
				inFn = false
			}
		}
	}
	return false
}

func hasUnixSmartCloneWrapper(content string) bool {
	low := strings.ToLower(content)
	return (strings.Contains(low, "git()") || strings.Contains(low, "alias git=")) &&
		strings.Contains(low, "smart-clone") &&
		!strings.Contains(low, "gitmultiverse")
}

func removeConflictingPowerShellGitWrapper(profilePath string) (bool, error) {
	data, err := os.ReadFile(profilePath)
	if err != nil || !hasPowerShellGitCloneWrapper(string(data)) {
		return false, nil
	}
	norm := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var kept []string
	var pending []string
	inFn := false
	sawBrace := false
	depth := 0
	changed := false

	for _, line := range lines {
		low := strings.ToLower(strings.TrimSpace(line))
		if !inFn && strings.HasPrefix(low, "function git") && (low == "function git" || strings.HasPrefix(low, "function git ") || strings.HasPrefix(low, "function git{") || strings.HasPrefix(low, "function git(")) {
			inFn = true
			sawBrace = false
			depth = 0
			pending = []string{line}
			if strings.Contains(line, "{") {
				sawBrace = true
			}
			depth += strings.Count(line, "{") - strings.Count(line, "}")
			if sawBrace && depth <= 0 {
				if strings.Contains(strings.ToLower(strings.Join(pending, "\n")), "smart-clone") {
					changed = true
				} else {
					kept = append(kept, pending...)
				}
				inFn = false
				pending = nil
			}
			continue
		}
		if inFn {
			pending = append(pending, line)
			if strings.Contains(line, "{") {
				sawBrace = true
			}
			depth += strings.Count(line, "{") - strings.Count(line, "}")
			if sawBrace && depth <= 0 {
				block := strings.ToLower(strings.Join(pending, "\n"))
				if strings.Contains(block, "smart-clone") && !strings.Contains(block, "gitmultiverse") {
					changed = true
				} else {
					kept = append(kept, pending...)
				}
				inFn = false
				pending = nil
			}
			continue
		}
		kept = append(kept, line)
	}
	if inFn && len(pending) > 0 {
		kept = append(kept, pending...)
	}
	if !changed {
		return false, nil
	}
	cleaned := strings.TrimSpace(strings.Join(kept, "\n"))
	if cleaned == "" {
		if rmErr := os.Remove(profilePath); rmErr != nil && !os.IsNotExist(rmErr) {
			return false, rmErr
		}
		return true, nil
	}
	if wErr := os.WriteFile(profilePath, []byte(cleaned+"\n"), 0600); wErr != nil {
		return false, wErr
	}
	return true, nil
}

func checkShellGitWrapperConflict() Diagnostic {
	d := Diagnostic{Name: "shell-git-wrapper-conflict", Severity: "warning", CanAutoFix: true}
	hits := findConflictingShellGitWrappers()
	if len(hits) == 0 {
		d.Status = "pass"
		d.Message = "No conflicting shell git wrapper or smart-clone alias detected"
		return d
	}
	d.Status = "warn"
	d.Message = fmt.Sprintf("Legacy 'smart-clone' git wrapper detected (%s) — breaks 'git clone' flags like --depth/--filter and overrides per-repo identity", strings.Join(hits, "; "))
	return d
}

func fixShellGitWrapperConflict() error {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, subDir := range []string{"WindowsPowerShell", "PowerShell"} {
			psPath := filepath.Join(home, "Documents", subDir, "Microsoft.PowerShell_profile.ps1")
			if _, fixErr := removeConflictingPowerShellGitWrapper(psPath); fixErr != nil {
				return fmt.Errorf("clean PowerShell profile %s: %w", psPath, fixErr)
			}
		}
	}
	gitBin := resolveRealGitBinary()
	_ = HiddenCmd(gitBin, "config", "--global", "--unset-all", "alias.smart-clone").Run()
	return nil
}
