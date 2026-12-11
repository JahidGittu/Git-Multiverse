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

	"github.com/gitmultiverse/gitmultiverse/internal/repository"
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
	default:
		return fmt.Errorf("no auto-fix available for: %s", name)
	}
}

func checkGitInstalled() Diagnostic {
	d := Diagnostic{Name: "git-installed", Severity: "critical"}
	if _, err := exec.LookPath("git"); err != nil {
		d.Status = "fail"
		d.Message = "Git is not installed or not in PATH"
		return d
	}
	d.Status = "pass"
	d.Message = "Git is installed and available"
	return d
}

func checkGitVersion() Diagnostic {
	d := Diagnostic{Name: "git-version", Severity: "warning"}
	out, err := HiddenCmd("git", "--version").Output()
	if err != nil {
		d.Status = "fail"
		d.Message = "Could not determine Git version"
		return d
	}
	version := strings.TrimSpace(string(out))
	d.Status = "pass"
	d.Message = version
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
		out, err := HiddenCmd("powershell", "-NoProfile", "-Command", "(Get-Service ssh-agent -ErrorAction SilentlyContinue).Status").Output()
		if err != nil || strings.TrimSpace(string(out)) != "Running" {
			d.Status = "warn"
			d.Message = "OpenSSH Authentication Agent service is not running (optional if using HTTPS PAT or explicit IdentityFile)"
			return d
		}
	} else {
		if os.Getenv("SSH_AUTH_SOCK") == "" {
			d.Status = "warn"
			d.Message = "SSH_AUTH_SOCK is not set"
			return d
		}
	}
	d.Status = "pass"
	d.Message = "SSH agent is running"
	return d
}

func checkSSHConnectivity(host string) Diagnostic {
	d := Diagnostic{Name: fmt.Sprintf("ssh-connectivity-%s", host), Severity: "info"}
	conn, err := net.DialTimeout("tcp", host+":22", 5*time.Second)
	if err != nil {
		d.Status = "warn"
		d.Message = fmt.Sprintf("Cannot reach %s:22 - %s", host, err.Error())
		return d
	}
	_ = conn.Close()
	d.Status = "pass"
	d.Message = fmt.Sprintf("SSH connectivity to %s is working", host)
	return d
}

func checkCLIInPath() Diagnostic {
	d := Diagnostic{Name: "cli-in-path", Severity: "warning", CanAutoFix: true}
	if p, err := exec.LookPath("gitm"); err == nil {
		d.Status = "pass"
		d.Message = "gitm CLI found at " + p
		return d
	}
	d.Status = "warn"
	d.Message = "gitm CLI is not in PATH"
	return d
}

func checkDatabaseHealth(db *gorm.DB) Diagnostic {
	d := Diagnostic{Name: "database-health", Severity: "critical"}
	if db == nil {
		d.Status = "fail"
		d.Message = "Database is not initialized"
		return d
	}
	sqlDB, err := db.DB()
	if err != nil {
		d.Status = "fail"
		d.Message = "Database connection is broken"
		return d
	}
	if err := sqlDB.Ping(); err != nil {
		d.Status = "fail"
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
		d.Message = "Database unavailable"
		return d
	}
	userRepo := repository.NewUserRepository(db)
	user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
	if err != nil {
		d.Status = "warn"
		d.Message = "Could not check accounts"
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

func checkSSHKeyPermissions() Diagnostic {
	d := Diagnostic{Name: "ssh-key-permissions", Severity: "warning", CanAutoFix: true}
	if runtime.GOOS == "windows" {
		d.Status = "pass"
		d.Message = "SSH key permissions check skipped on Windows (ACL-based)"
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
		if entry.IsDir() || strings.HasSuffix(name, ".pub") || name == "known_hosts" || name == "config" || name == "authorized_keys" {
			continue
		}
		if st, err := entry.Info(); err == nil && st.Mode().Perm() != 0600 {
			d.Status = "warn"
			d.Message = fmt.Sprintf("Private key %s has permissions %o, should be 0600", name, st.Mode().Perm())
			return d
		}
	}

	d.Status = "pass"
	d.Message = "SSH key permissions are correct"
	return d
}

func checkGitCredentialHelper() Diagnostic {
	d := Diagnostic{Name: "git-credential-helper", Severity: "warning", CanAutoFix: true}
	out, err := HiddenCmd("git", "config", "--global", "--get-all", "credential.helper").Output()
	helperVal := strings.TrimSpace(string(out))

	if strings.Contains(helperVal, "gitm credential") {
		httpPathOut, _ := HiddenCmd("git", "config", "--global", "credential.useHttpPath").Output()
		if strings.TrimSpace(string(httpPathOut)) != "true" {
			d.Status = "warn"
			d.Message = "gitm credential helper is set, but credential.useHttpPath is not enabled"
			return d
		}
		d.Status = "pass"
		d.Message = "GitMultiverse credential helper active with per-repo namespace isolation"
		return d
	}

	if err != nil || helperVal == "" {
		d.Status = "warn"
		d.Message = "GitMultiverse credential helper is not configured (multi-account HTTPS pushes may hit 403)"
		return d
	}

	d.Status = "warn"
	d.Message = fmt.Sprintf("Using external helper (%s) without GitMultiverse isolation — multi-account HTTPS push may cache wrong user", strings.ReplaceAll(helperVal, "\n", ", "))
	return d
}

func checkGlobalHookStatus() Diagnostic {
	d := Diagnostic{Name: "global-pre-commit-hook", Severity: "info", CanAutoFix: true}
	if IsGlobalHookInstalled() {
		d.Status = "pass"
		d.Message = "Global GitMultiverse pre-commit identity guard is active"
		return d
	}
	d.Status = "warn"
	d.Message = "Global pre-commit identity guard is not active"
	return d
}

// --- Auto-fix functions ---

func resolveGitmBinDir() (string, error) {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe), filepath.Join(filepath.Dir(exe), "bin"))
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		candidates = append(candidates, filepath.Join(localApp, "GitMultiverse", "bin"))
	}
	candidates = append(candidates, `C:\Program Files\GitMultiverse\bin`)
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
		return fmt.Errorf("add %s to your shell PATH (e.g. ~/.bashrc or ~/.zshrc)", binDir)
	}
	script := `$target = $env:GITM_ADD_PATH; $cur = [Environment]::GetEnvironmentVariable('Path', 'User'); if ([string]::IsNullOrEmpty($cur)) { [Environment]::SetEnvironmentVariable('Path', $target, 'User') } elseif ($cur -split ';' -notcontains $target) { [Environment]::SetEnvironmentVariable('Path', "$target;$cur", 'User') }`
	cmd := HiddenCmd("powershell", "-NoProfile", "-Command", script)
	cmd.Env = append(os.Environ(), "GITM_ADD_PATH="+binDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to update User PATH: %s (%w)", strings.TrimSpace(string(out)), err)
	}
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
	if err != nil {
		return fmt.Errorf("no default account to configure global git config")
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
		if entry.IsDir() || strings.HasSuffix(name, ".pub") || name == "known_hosts" || name == "config" || name == "authorized_keys" {
			continue
		}
		_ = os.Chmod(filepath.Join(sshDir, name), 0600)
	}
	return nil
}

func fixGitCredentialHelper() error {
	// Reset global helper list cleanly to fallback-empty then gitm credential, keeping GCM only if explicitly desired?
	// Using `--replace-all` or adding `!gitm credential` at highest precedence so GitMultiverse resolves scoped accounts first.
	if out, err := HiddenCmd("git", "config", "--global", "--replace-all", "credential.helper", "!gitm credential").CombinedOutput(); err != nil {
		return fmt.Errorf("set credential.helper: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	if out, err := HiddenCmd("git", "config", "--global", "credential.useHttpPath", "true").CombinedOutput(); err != nil {
		return fmt.Errorf("set credential.useHttpPath: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}
