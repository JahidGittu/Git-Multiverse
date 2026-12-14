package services

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// UninstallCleanupResult summarizes what GitMultiverse-managed state was cleaned
// and whether any app config path could not be removed.
type UninstallCleanupResult struct {
	RemovedItems   []string
	RemainingPaths []string
}

// CleanupGitMultiverseArtifacts removes all GitMultiverse-managed integrations and local data.
// Personal user.name, user.email, repositories, and SSH key files are never deleted.
func CleanupGitMultiverseArtifacts() UninstallCleanupResult {
	return CleanupGitMultiverseArtifactsWithOptions(false)
}

// CleanupGitIntegrationsOnly reverts Git hooks, credential helpers, includeIf rules,
// managed SSH aliases, and shell prompt snippets while preserving the app vault/database.
func CleanupGitIntegrationsOnly() UninstallCleanupResult {
	return CleanupGitMultiverseArtifactsWithOptions(true)
}

// CleanupGitMultiverseArtifactsWithOptions removes managed Git/SSH/shell integrations
// and optionally preserves ~/.config/gitmultiverse when keepConfigVault is true.
func CleanupGitMultiverseArtifactsWithOptions(keepConfigVault bool) UninstallCleanupResult {
	res := UninstallCleanupResult{}

	if err := RemoveGlobalPreCommitHook(); err == nil {
		res.RemovedItems = append(res.RemovedItems, "Global pre-commit hook")
		if hooksDir, hErr := GlobalHooksDir(); hErr == nil {
			// Safe: os.Remove only removes the directory if it is completely empty.
			_ = os.Remove(hooksDir)
		}
	}

	if cleanGlobalGitMultiverseConfig() {
		res.RemovedItems = append(res.RemovedItems, "GitMultiverse global git helpers & directory rules")
	}

	if cleanSSHConfigGitMultiverseBlocks() {
		res.RemovedItems = append(res.RemovedItems, "GitMultiverse SSH host aliases (~/.ssh/config)")
	}

	if CleanShellProfileIntegrations() {
		res.RemovedItems = append(res.RemovedItems, "Shell prompt integrations")
	}

	if !keepConfigVault {
		for _, dir := range AppConfigCandidateDirs() {
			if _, err := os.Stat(dir); err != nil {
				continue
			}
			if err := os.RemoveAll(dir); err == nil {
				res.RemovedItems = append(res.RemovedItems, dir)
			} else {
				res.RemainingPaths = append(res.RemainingPaths, fmt.Sprintf("%s (%v)", dir, err))
			}
		}
		for _, pat := range []string{"gitm-ephemeral-*", "gitm-uninstaller-*", "gitm-shelf-*", "gitm-update-*"} {
			if matches, gErr := filepath.Glob(filepath.Join(os.TempDir(), pat)); gErr == nil {
				for _, m := range matches {
					_ = os.RemoveAll(m)
				}
			}
		}
	}

	return res
}

// AppConfigCandidateDirs returns all user config directories created by GitMultiverse.
func AppConfigCandidateDirs() []string {
	seen := make(map[string]bool)
	var dirs []string
	add := func(d string) {
		if d == "" {
			return
		}
		clean := filepath.Clean(d)
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(clean)
		}
		if !seen[key] {
			seen[key] = true
			dirs = append(dirs, clean)
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".config", "gitmultiverse"))
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		add(filepath.Join(xdg, "gitmultiverse"))
	}
	return dirs
}

func cleanGlobalGitMultiverseConfig() bool {
	changed := false

	// 1. Remove only credential.helper lines belonging to `gitm credential`,
	// plus any empty reset (`""`) added specifically to shadow system helpers.
	credHelperChanged := false
	if out, err := HiddenCmd("git", "config", "--global", "--get-all", "credential.helper").Output(); err == nil {
		if strings.Contains(string(out), "gitm credential") {
			if HiddenCmd("git", "config", "--global", "--unset-all", "credential.helper", `gitm credential`).Run() == nil {
				changed = true
				credHelperChanged = true
			}
			if HiddenCmd("git", "config", "--global", "--unset-all", "credential.helper", `^$`).Run() == nil {
				changed = true
				credHelperChanged = true
			}
		}
	}
	// If removing GitMultiverse left the machine with zero credential helpers, restore OS default.
	if credHelperChanged {
		if activeOut, err := HiddenCmd("git", "config", "--get-all", "credential.helper").Output(); err != nil || strings.TrimSpace(string(activeOut)) == "" {
			switch runtime.GOOS {
			case "windows":
				if hasWindowsCredentialManager() {
					_ = HiddenCmd("git", "config", "--global", "credential.helper", "manager").Run()
				}
			case "darwin":
				_ = HiddenCmd("git", "config", "--global", "credential.helper", "osxkeychain").Run()
			}
		}
	}

	// 2. Remove credential.namespace entries belonging to GitMultiverse
	if out, err := HiddenCmd("git", "config", "--global", "--get-all", "credential.namespace").Output(); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
			ns := strings.TrimSpace(line)
			if strings.HasPrefix(strings.ToLower(ns), "gitmultiverse:") {
				if HiddenCmd("git", "config", "--global", "--unset-all", "credential.namespace", `^gitmultiverse:`).Run() == nil {
					changed = true
				}
				break
			}
		}
	}

	// 3. Remove gitmultiverse.account global marker
	if out, err := HiddenCmd("git", "config", "--global", "--get-all", "gitmultiverse.account").Output(); err == nil && strings.TrimSpace(string(out)) != "" {
		if HiddenCmd("git", "config", "--global", "--unset-all", "gitmultiverse.account").Run() == nil {
			changed = true
		}
	}

	// 4. Remove includeIf rules pointing to GitMultiverse managed profile files
	if out, err := HiddenCmd("git", "config", "--global", "--list", "-z").Output(); err == nil {
		for _, rec := range strings.Split(string(out), "\x00") {
			if rec == "" {
				continue
			}
			parts := strings.SplitN(rec, "\n", 2)
			if len(parts) != 2 {
				continue
			}
			key := strings.TrimSpace(parts[0])
			valSlash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(parts[1])))
			if strings.HasPrefix(strings.ToLower(key), "includeif.") &&
				strings.HasSuffix(strings.ToLower(key), ".path") &&
				strings.Contains(valSlash, "gitmultiverse/profiles/") {
				if HiddenCmd("git", "config", "--global", "--unset-all", key).Run() == nil {
					changed = true
				}
			}
		}
	}

	return changed
}

func cleanSSHConfigGitMultiverseBlocks() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	configPath := filepath.Join(home, ".ssh", "config")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}

	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.Contains(content, "# GitMultiverse:") {
		return false
	}

	lines := strings.Split(content, "\n")
	var kept []string
	skipManagedBlock := false
	seenHostInBlock := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)

		if strings.HasPrefix(trimmed, "# GitMultiverse:") {
			skipManagedBlock = true
			seenHostInBlock = false
			continue
		}

		if skipManagedBlock {
			if !seenHostInBlock {
				if strings.HasPrefix(lower, "host ") || strings.HasPrefix(lower, "match ") {
					seenHostInBlock = true
					continue
				}
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					continue
				}
				skipManagedBlock = false
			} else {
				if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || trimmed == "" {
					continue
				}
				skipManagedBlock = false
			}
		}

		kept = append(kept, line)
	}

	cleaned := strings.TrimSpace(strings.Join(kept, "\n"))
	if cleaned == "" {
		return os.Remove(configPath) == nil
	}
	return os.WriteFile(configPath, []byte(cleaned+"\n"), 0600) == nil
}

// CleanShellProfileIntegrations strips GitMultiverse PATH and prompt integration lines
// from PowerShell profiles as well as bash/zsh/profile rc files.
func CleanShellProfileIntegrations() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	changed := false

	for _, subDir := range []string{"WindowsPowerShell", "PowerShell"} {
		psPath := filepath.Join(home, "Documents", subDir, "Microsoft.PowerShell_profile.ps1")
		if cleanPowerShellProfile(psPath) {
			changed = true
		}
	}

	for _, rc := range []string{".bashrc", ".zshrc", ".zprofile", ".profile", ".bash_profile", filepath.Join(".config", "fish", "config.fish")} {
		if cleanUnixStyleShellProfile(filepath.Join(home, rc)) {
			changed = true
		}
	}
	if cleanUnixStyleShellProfile(filepath.Join(home, ".config", "starship.toml")) {
		changed = true
	}

	return changed
}

func cleanPowerShellProfile(profilePath string) bool {
	data, err := os.ReadFile(profilePath)
	if err != nil {
		return false
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.Contains(content, "GitMultiverse") && !strings.Contains(content, "gitm prompt") {
		return false
	}

	lines := strings.Split(content, "\n")
	var kept []string
	inMarkedBlock := false
	inBlock := false
	braceDepth := 0

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "# >>> GitMultiverse") {
			inMarkedBlock = true
			continue
		}
		if inMarkedBlock {
			if strings.Contains(trimmed, "# <<< GitMultiverse") {
				inMarkedBlock = false
			}
			continue
		}
		if strings.Contains(trimmed, "# GitMultiverse") {
			inBlock = true
			braceDepth = 0
			continue
		}
		if inBlock {
			prevDepth := braceDepth
			braceDepth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
			// R11: If this line closes the prompt block's opening brace(s) (prevDepth > 0 && braceDepth <= 0),
			// consume the closing '}' line too so zero dangling braces remain in the profile.
			if prevDepth > 0 && braceDepth <= 0 {
				braceDepth = 0
				inBlock = false
				continue
			}
			if braceDepth > 0 ||
				strings.Contains(trimmed, "gitm prompt") ||
				strings.Contains(strings.ToLower(trimmed), "gitmultiverse") ||
				strings.HasPrefix(strings.ToLower(trimmed), "function prompt") {
				continue
			}
			if trimmed == "" {
				inBlock = false
				continue
			}
			inBlock = false
		}
		if strings.Contains(trimmed, "gitm prompt") || strings.Contains(strings.ToLower(trimmed), `gitmultiverse\bin`) {
			continue
		}
		kept = append(kept, line)
	}

	cleaned := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if cleaned != "" {
		cleaned += "\n"
	}
	return os.WriteFile(profilePath, []byte(cleaned), 0644) == nil
}

func cleanUnixStyleShellProfile(profilePath string) bool {
	data, err := os.ReadFile(profilePath)
	if err != nil {
		return false
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.Contains(content, "# GitMultiverse") && !strings.Contains(content, "# >>> GitMultiverse") && !strings.Contains(strings.ToLower(content), "gitmultiverse") {
		return false
	}

	lines := strings.Split(content, "\n")
	var kept []string
	inMarkedBlock := false
	inBlock := false
	braceDepth := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(line)
		if strings.Contains(trimmed, "# >>> GitMultiverse") {
			inMarkedBlock = true
			continue
		}
		if inMarkedBlock {
			if strings.Contains(trimmed, "# <<< GitMultiverse") {
				inMarkedBlock = false
			}
			continue
		}
		if strings.Contains(line, "# GitMultiverse") {
			inBlock = true
			braceDepth = 0
			continue
		}
		if inBlock {
			prevDepth := braceDepth
			braceDepth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
			// R11: Consume closing '}' line of a GitMultiverse shell function block without leaving dangling braces.
			if prevDepth > 0 && braceDepth <= 0 {
				braceDepth = 0
				continue
			}
			if braceDepth > 0 ||
				strings.Contains(lower, "gitm prompt") ||
				strings.Contains(lower, "__gitm_prompt") ||
				strings.Contains(lower, "__gitm_set_ps1") ||
				strings.Contains(lower, "_gitm_base_ps1") ||
				strings.Contains(lower, "[custom.gitm]") ||
				strings.Contains(lower, "prompt_subst") ||
				strings.Contains(lower, "prompt_command") ||
				strings.Contains(lower, "rprompt=") ||
				strings.Contains(lower, "gitmultiverse") {
				continue
			}
			if trimmed == "" {
				inBlock = false
				continue
			}
			inBlock = false
		}
		if strings.Contains(lower, "gitm prompt") ||
			strings.Contains(lower, "gitmultiverse/bin") {
			continue
		}
		kept = append(kept, line)
	}

	cleaned := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if cleaned != "" {
		cleaned += "\n"
	}
	return os.WriteFile(profilePath, []byte(cleaned), 0644) == nil
}

func hasWindowsCredentialManager() bool {
	for _, candidate := range []string{"git-credential-manager", "git-credential-manager-core"} {
		if _, err := exec.LookPath(candidate); err == nil {
			return true
		}
	}
	for _, g := range gitExePaths() {
		dir := filepath.Dir(g)
		for _, rel := range []string{
			filepath.Join(dir, "git-credential-manager.exe"),
			filepath.Join(filepath.Dir(dir), "mingw64", "bin", "git-credential-manager.exe"),
		} {
			if _, err := os.Stat(rel); err == nil {
				return true
			}
		}
	}
	return false
}
