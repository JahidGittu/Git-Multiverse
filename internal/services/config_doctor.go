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
	out, err := exec.Command("git", "--version").Output()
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
	email, _ := exec.Command("git", "config", "--global", "user.email").Output()
	name, _ := exec.Command("git", "config", "--global", "user.name").Output()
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
		out, err := exec.Command("powershell", "-Command", "Get-Service ssh-agent | Select-Object -ExpandProperty Status").Output()
		if err != nil || strings.TrimSpace(string(out)) != "Running" {
			d.Status = "warn"
			d.Message = "SSH agent service is not running"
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
	conn.Close()
	d.Status = "pass"
	d.Message = fmt.Sprintf("SSH connectivity to %s is working", host)
	return d
}

func checkCLIInPath() Diagnostic {
	d := Diagnostic{Name: "cli-in-path", Severity: "warning", CanAutoFix: true}
	if _, err := exec.LookPath("gitm"); err != nil {
		d.Status = "warn"
		d.Message = "gitm CLI is not in PATH"
		return d
	}
	d.Status = "pass"
	d.Message = "gitm CLI is available in PATH"
	return d
}

func checkDatabaseHealth(db *gorm.DB) Diagnostic {
	d := Diagnostic{Name: "database-health", Severity: "critical"}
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
		d.Message = fmt.Sprintf("~/.ssh has permissions %o, should be 700", info.Mode().Perm())
		return d
	}
	d.Status = "pass"
	d.Message = "SSH key permissions are correct"
	return d
}

func checkGitCredentialHelper() Diagnostic {
	d := Diagnostic{Name: "git-credential-helper", Severity: "info"}
	out, err := exec.Command("git", "config", "--global", "credential.helper").Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		d.Status = "info"
		d.Message = "No Git credential helper configured"
		return d
	}
	d.Status = "pass"
	d.Message = fmt.Sprintf("Credential helper: %s", strings.TrimSpace(string(out)))
	return d
}

// --- Auto-fix functions ---

func fixCLIInPath() error {
	binDir := `C:\Program Files\GitMultiverse\bin`
	if _, err := os.Stat(filepath.Join(binDir, "gitm.exe")); os.IsNotExist(err) {
		return fmt.Errorf("gitm.exe not found in %s", binDir)
	}
	cmd := exec.Command("powershell", "-Command", fmt.Sprintf(`
		$path = [Environment]::GetEnvironmentVariable("Path", "User")
		if ($path -notlike "*%s*") {
			[Environment]::SetEnvironmentVariable("Path", "%s;$path", "User")
		}
	`, binDir, binDir))
	return cmd.Run()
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
	_ = exec.Command("git", "config", "--global", "user.email", acc.Email).Run()
	_ = exec.Command("git", "config", "--global", "user.name", acc.Name).Run()
	return nil
}

func fixSSHKeyPermissions() error {
	home, _ := os.UserHomeDir()
	return os.Chmod(filepath.Join(home, ".ssh"), 0700)
}
