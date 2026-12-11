package services

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
)

// gitExePaths returns paths to try for the git executable (GUI apps often don't have git in PATH).
func gitExePaths() []string {
	paths := []string{"git"}
	if runtime.GOOS == "windows" {
		paths = append(paths,
			`C:\Program Files\Git\cmd\git.exe`,
			`C:\Program Files (x86)\Git\cmd\git.exe`,
		)
		// Git from scoop, choco, or user install
		if home, err := os.UserHomeDir(); err == nil {
			paths = append(paths,
				filepath.Join(home, "scoop", "apps", "git", "current", "cmd", "git.exe"),
				filepath.Join(home, "AppData", "Local", "Programs", "Git", "cmd", "git.exe"),
			)
		}
	}
	return paths
}

// ImportGitAccounts discovers all non-placeholder Git accounts across:
// 1. Active/global git configuration (`git config --list` / `~/.gitconfig`)
// 2. Global `includeIf` profiles and `~/.gitconfig*` files
// 3. Per-repo local `.git/config` files under the user's home directory (pure-Go read, max depth 4)
// 4. SSH public key comments in `~/.ssh/*.pub` containing a valid email address
func ImportGitAccounts(userID uuid.UUID) ([]models.Account, error) {
	home, _ := os.UserHomeDir()
	var accounts []models.Account
	seenEmails := make(map[string]bool)
	usedNames := make(map[string]bool)

	addIdentity := func(rawName, rawEmail, preferredAlias string, isDefault bool) {
		email := strings.TrimSpace(rawEmail)
		name := strings.TrimSpace(rawName)
		if !isDiscoverableGitEmail(email) {
			return
		}
		if isPlaceholderName(name) {
			name = ""
		}
		emailKey := strings.ToLower(email)
		if seenEmails[emailKey] {
			return
		}
		seenEmails[emailKey] = true

		alias := strings.TrimSpace(preferredAlias)
		if alias == "" {
			alias = name
		}
		if alias == "" {
			if at := strings.IndexByte(email, '@'); at > 0 {
				alias = email[:at]
			} else {
				alias = "Imported Account"
			}
		}
		display := name
		if display == "" {
			display = alias
		}

		// Ensure unique account name per user
		uniqueAlias := alias
		for idx := 2; usedNames[strings.ToLower(uniqueAlias)]; idx++ {
			uniqueAlias = fmt.Sprintf("%s-%d", alias, idx)
		}
		usedNames[strings.ToLower(uniqueAlias)] = true

		accounts = append(accounts, models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        uniqueAlias,
			DisplayName: display,
			Username:    display,
			Email:       email,
			Provider:    models.ProviderGitHub,
			AccountType: models.AccountTypePersonal,
			IsDefault:   isDefault,
		})
	}

	// 1. Active/global identity from git CLI (fallback to ~/.gitconfig)
	globalName, globalEmail := readPrimaryGitConfigIdentity(home)
	addIdentity(globalName, globalEmail, "", true)

	// 2. ~/.gitconfig* and includeIf referenced files
	if home != "" {
		cfgPaths := collectGitConfigPaths(home)
		for _, p := range cfgPaths {
			n, e := parseUserSectionFromFile(p)
			addIdentity(n, e, "", len(accounts) == 0)
		}

		// 3. Per-repository .git/config files (shallow pure-Go scan, zero subprocess spawns)
		repoCfgPaths := findLocalRepoGitConfigs(home, 4)
		for _, p := range repoCfgPaths {
			n, e := parseUserSectionFromFile(p)
			addIdentity(n, e, "", len(accounts) == 0)
		}

		// 4. SSH public key comments (~/.ssh/*.pub)
		sshDir := filepath.Join(home, ".ssh")
		if files, err := os.ReadDir(sshDir); err == nil {
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(f.Name(), ".pub") {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(sshDir, f.Name()))
				if err != nil {
					continue
				}
				fields := strings.Fields(string(raw))
				if len(fields) >= 3 {
					commentEmail := fields[len(fields)-1]
					keyAlias := deriveAliasFromSSHKeyName(f.Name())
					addIdentity("", commentEmail, keyAlias, len(accounts) == 0)
				}
			}
		}
	}

	if len(accounts) > 0 {
		hasDefault := false
		for _, a := range accounts {
			if a.IsDefault {
				hasDefault = true
				break
			}
		}
		if !hasDefault {
			accounts[0].IsDefault = true
		}
	}

	return accounts, nil
}

func readPrimaryGitConfigIdentity(home string) (string, string) {
	var currentName, currentEmail string
	for _, gitExe := range gitExePaths() {
		cmd := HiddenCmd(gitExe, "config", "--global", "--list")
		if home != "" {
			cmd.Dir = home
		}
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if idx := strings.Index(line, "\t"); idx >= 0 {
				line = strings.TrimSpace(line[idx+1:])
			}
			if strings.HasPrefix(line, "user.name=") {
				currentName = strings.TrimSpace(strings.Trim(line[len("user.name="):], "\""))
			} else if strings.HasPrefix(line, "user.email=") {
				currentEmail = strings.TrimSpace(strings.Trim(line[len("user.email="):], "\""))
			}
		}
		if currentName != "" || currentEmail != "" {
			return currentName, currentEmail
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", ""
	}
	return parseUserSectionFromFile(filepath.Join(home, ".gitconfig"))
}

func collectGitConfigPaths(home string) []string {
	seen := make(map[string]bool)
	var paths []string
	add := func(p string) {
		p = filepath.Clean(filepath.FromSlash(strings.TrimSpace(p)))
		if p == "" || p == "." {
			return
		}
		k := strings.ToLower(p)
		if !seen[k] {
			seen[k] = true
			paths = append(paths, p)
		}
	}

	if matches, err := filepath.Glob(filepath.Join(home, ".gitconfig*")); err == nil {
		for _, m := range matches {
			add(m)
		}
	}
	profilesDir := filepath.Join(home, ".config", "gitmultiverse", "profiles")
	if matches, err := filepath.Glob(filepath.Join(profilesDir, "*.gitconfig")); err == nil {
		for _, m := range matches {
			add(m)
		}
	}

	mainCfg := filepath.Join(home, ".gitconfig")
	if data, err := os.ReadFile(mainCfg); err == nil {
		inInclude := false
		for _, line := range strings.Split(string(data), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "[") {
				low := strings.ToLower(t)
				inInclude = strings.HasPrefix(low, "[includeif") || strings.HasPrefix(low, "[include]")
				continue
			}
			if inInclude {
				if idx := strings.IndexByte(t, '='); idx >= 0 {
					k := strings.ToLower(strings.TrimSpace(t[:idx]))
					if k == "path" {
						v := strings.Trim(strings.TrimSpace(t[idx+1:]), `"'`)
						if strings.HasPrefix(v, "~/") {
							v = filepath.Join(home, v[2:])
						}
						add(v)
					}
				}
			}
		}
	}
	return paths
}

func findLocalRepoGitConfigs(root string, maxDepth int) []string {
	var cfgs []string
	skipDirs := map[string]bool{
		"node_modules": true, ".cache": true, "AppData": true,
		"Library": true, ".local": true, "vendor": true,
		"__pycache__": true, "$Recycle.Bin": true, "System Volume Information": true,
		".cargo": true, ".gradle": true, ".npm": true, ".nuget": true, "go": true,
		".vscode": true, ".nvm": true, ".rustup": true, ".android": true, ".m2": true, "scoop": true,
	}

	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if skipDirs[name] {
				return filepath.SkipDir
			}
			if name == ".git" {
				cfgPath := filepath.Join(path, "config")
				if _, sErr := os.Stat(cfgPath); sErr == nil {
					cfgs = append(cfgs, cfgPath)
				}
				return filepath.SkipDir
			}
			if rel, rErr := filepath.Rel(root, path); rErr == nil && rel != "." {
				if len(strings.Split(rel, string(filepath.Separator))) > maxDepth {
					return filepath.SkipDir
				}
			}
		}
		return nil
	})
	return cfgs
}

func parseUserSectionFromFile(path string) (string, string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var currentName, currentEmail string
	inUserSection := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inUserSection = strings.EqualFold(line, "[user]") || strings.HasPrefix(strings.ToLower(line), "[user]")
			continue
		}
		if inUserSection {
			if idx := strings.Index(line, "="); idx >= 0 {
				key := strings.ToLower(strings.TrimSpace(line[:idx]))
				val := strings.Trim(strings.TrimSpace(line[idx+1:]), `"'`)
				switch key {
				case "name":
					currentName = val
				case "email":
					currentEmail = val
				}
			}
		}
	}
	return currentName, currentEmail
}

func deriveAliasFromSSHKeyName(fileName string) string {
	base := strings.TrimSuffix(fileName, ".pub")
	for _, prefix := range []string{"id_ed25519_", "id_rsa_", "id_ecdsa_", "id_"} {
		if strings.HasPrefix(strings.ToLower(base), prefix) {
			trimmed := base[len(prefix):]
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func isPlaceholderName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "" || low == "your name" || low == "your_name" || low == "user name"
}

func isDiscoverableGitEmail(email string) bool {
	email = strings.TrimSpace(email)
	at := strings.IndexByte(email, '@')
	if at <= 0 || at >= len(email)-1 {
		return false
	}
	local := strings.ToLower(email[:at])
	domain := strings.ToLower(email[at+1:])
	if !strings.Contains(domain, ".") || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	if domain == "example.com" || domain == "example.org" || domain == "email.com" || domain == "company.com" || domain == "test.local" {
		return false
	}
	if strings.HasPrefix(local, "your_") || strings.HasPrefix(local, "your.") || local == "you" {
		return false
	}
	return true
}

// DiscoverSSHKeys looks for existing SSH keys in ~/.ssh
func DiscoverSSHKeys() ([]models.SSHKey, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	sshDir := filepath.Join(home, ".ssh")
	files, err := os.ReadDir(sshDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []models.SSHKey{}, nil
		}
		return nil, err
	}

	var keys []models.SSHKey
	for _, file := range files {
		if strings.HasSuffix(file.Name(), ".pub") {
			name := strings.TrimSuffix(file.Name(), ".pub")
			pubKey, err := os.ReadFile(filepath.Join(sshDir, file.Name()))
			if err != nil {
				continue
			}

			keys = append(keys, models.SSHKey{
				ID:        uuid.New(),
				Name:      name,
				PublicKey: string(pubKey),
			})
		}
	}

	return keys, nil
}
