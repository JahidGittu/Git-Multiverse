package services

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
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
// 3. Per-repo local `.git/config` files under the user's home directory (pure-Go read, max depth 5)
// 4. SSH public key comments in `~/.ssh/*.pub` containing a valid email address
func ImportGitAccounts(userID uuid.UUID) ([]models.Account, error) {
	home, _ := os.UserHomeDir()
	var accounts []models.Account
	seenEmails := make(map[string]bool)
	usedNames := make(map[string]bool)

	addIdentity := func(rawName, rawEmail, preferredAlias, source string, isDefault bool) {
		email := strings.TrimSpace(rawEmail)
		name := strings.TrimSpace(rawName)
		if !isDiscoverableGitEmail(email) {
			return
		}
		if isPlaceholderName(name) {
			name = ""
		}
		alias := strings.TrimSpace(preferredAlias)
		identityKey := strings.ToLower(email) + "|" + strings.ToLower(alias)
		if alias == "" {
			identityKey = strings.ToLower(email)
		}
		if seenEmails[identityKey] || (alias == "" && seenEmails[strings.ToLower(email)]) {
			return
		}
		seenEmails[identityKey] = true
		seenEmails[strings.ToLower(email)] = seenEmails[strings.ToLower(email)] || alias == ""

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

		username := strings.TrimSpace(preferredAlias)
		if username == "" || strings.ContainsAny(username, " \t") {
			if !strings.ContainsAny(name, " \t") && name != "" {
				username = name
			} else if at := strings.IndexByte(email, '@'); at > 0 {
				username = email[:at]
			} else {
				username = uniqueAlias
			}
		}

		settings := models.MapJSON{}
		if source != "" {
			settings["source"] = source
		}

		accounts = append(accounts, models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        uniqueAlias,
			DisplayName: display,
			Username:    username,
			Email:       email,
			Provider:    models.ProviderGitHub,
			AccountType: models.AccountTypePersonal,
			IsDefault:   isDefault,
			Settings:    settings,
		})
	}

	hasUsernameAlready := func(u string) bool {
		low := strings.ToLower(strings.TrimSpace(u))
		if low == "" {
			return false
		}
		for _, a := range accounts {
			if strings.EqualFold(a.Name, low) || strings.EqualFold(a.Username, low) {
				return true
			}
			// Match provider noreply addresses such as `12345+username@users.noreply.github.com`
			if at := strings.IndexByte(a.Email, '@'); at > 0 {
				local := strings.ToLower(a.Email[:at])
				domain := strings.ToLower(a.Email[at+1:])
				if strings.HasPrefix(domain, "users.noreply.") {
					if local == low || strings.HasSuffix(local, "+"+low) {
						return true
					}
				}
			}
		}
		return false
	}

	addAuthUsername := func(rawUser, host, source string) {
		user := strings.TrimSpace(rawUser)
		if user == "" || isPlaceholderName(user) || strings.EqualFold(user, "git") {
			return
		}
		if hasUsernameAlready(user) {
			return
		}
		provider := models.ProviderGitHub
		noreplyEmail := user + "@users.noreply.github.com"
		switch {
		case strings.Contains(strings.ToLower(host), "gitlab"):
			provider = models.ProviderGitLab
			noreplyEmail = user + "@users.noreply.gitlab.com"
		case strings.Contains(strings.ToLower(host), "bitbucket"):
			provider = models.ProviderBitbucket
			noreplyEmail = user + "@users.noreply.bitbucket.org"
		}
		emailKey := strings.ToLower(noreplyEmail)
		if seenEmails[emailKey] {
			return
		}
		seenEmails[emailKey] = true

		uniqueAlias := user
		for idx := 2; usedNames[strings.ToLower(uniqueAlias)]; idx++ {
			uniqueAlias = fmt.Sprintf("%s-%d", user, idx)
		}
		usedNames[strings.ToLower(uniqueAlias)] = true

		settings := models.MapJSON{}
		if source != "" {
			settings["source"] = source
		}
		accounts = append(accounts, models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        uniqueAlias,
			DisplayName: user,
			Username:    user,
			Email:       noreplyEmail,
			Provider:    provider,
			AccountType: models.AccountTypePersonal,
			IsDefault:   len(accounts) == 0,
			Settings:    settings,
		})
	}

	// 1. Active/global identity from git CLI (fallback to ~/.gitconfig)
	globalName, globalEmail := readPrimaryGitConfigIdentity(home)
	addIdentity(globalName, globalEmail, "", "global-git", true)

	// 2. ~/.gitconfig* and includeIf referenced files
	if home != "" {
		cfgPaths := collectGitConfigPaths(home)
		for _, p := range cfgPaths {
			n, e := parseUserSectionFromFile(p)
			addIdentity(n, e, "", "git-include", len(accounts) == 0)
		}

		// 3. Per-repository .git/config files (shallow pure-Go scan, zero subprocess spawns)
		repoCfgPaths := findLocalRepoGitConfigs(home, 5)
		for _, p := range repoCfgPaths {
			n, e := parseUserSectionFromFile(p)
			owner := parseOriginOwnerFromConfigFile(p)
			addIdentity(n, e, owner, "local-repo", len(accounts) == 0)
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
					addIdentity("", commentEmail, keyAlias, "ssh-key", len(accounts) == 0)
				}
			}
		}

		// 5. ~/.git-credentials plain store
		for _, cred := range parseGitCredentialsFile(filepath.Join(home, ".git-credentials")) {
			addAuthUsername(cred.user, cred.host, "git-credentials")
		}
	}

	// 6. GitHub CLI hosts.yml (`%APPDATA%\GitHub CLI\hosts.yml`, `~/.config/gh/hosts.yml`)
	for _, ghUser := range discoverGitHubCLIUsers(home) {
		addAuthUsername(ghUser.user, ghUser.host, "github-cli")
	}

	// 7. OS / Git Credential Manager targets (skipped cleanly in isolated unit tests)
	if os.Getenv("GITM_SKIP_OS_CRED_SCAN") != "1" {
		for _, cred := range discoverOSGitCredentials() {
			addAuthUsername(cred.user, cred.host, "os-credential")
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

func stripGitConfigComment(line string) string {
	line = strings.TrimPrefix(line, "\xef\xbb\xbf") // UTF-8 BOM
	inQuotes := false
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
			continue
		}
		if c == '"' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes && (c == '#' || c == ';') {
			return strings.TrimSpace(line[:i])
		}
	}
	return strings.TrimSpace(line)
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
			t := stripGitConfigComment(line)
			if t == "" {
				continue
			}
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
						} else if !filepath.IsAbs(v) {
							v = filepath.Join(home, v)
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
		line = stripGitConfigComment(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inUserSection = strings.EqualFold(line, "[user]") || strings.HasPrefix(strings.ToLower(line), "[user ")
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

func parseOriginOwnerFromConfigFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	inOrigin := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inOrigin = strings.EqualFold(line, `[remote "origin"]`)
			continue
		}
		if inOrigin {
			if idx := strings.Index(line, "="); idx >= 0 {
				key := strings.ToLower(strings.TrimSpace(line[:idx]))
				if key == "url" {
					rawURL := strings.Trim(strings.TrimSpace(line[idx+1:]), `"'`)
					if owner := extractOwnerFromGitURL(rawURL); owner != "" {
						return owner
					}
				}
			}
		}
	}
	return ""
}

func extractOwnerFromGitURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	if strings.Contains(rawURL, "://") {
		if u, err := url.Parse(rawURL); err == nil {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) >= 2 && parts[0] != "" {
				return parts[0]
			}
		}
		return ""
	}
	// SCP-style git@host:owner/repo.git
	if colon := strings.IndexByte(rawURL, ':'); colon > 0 {
		pathPart := strings.Trim(rawURL[colon+1:], "/")
		parts := strings.Split(pathPart, "/")
		if len(parts) >= 2 && parts[0] != "" {
			return parts[0]
		}
	}
	return ""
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

type discoveredAuthUser struct {
	host string
	user string
}

func discoverGitHubCLIUsers(home string) []discoveredAuthUser {
	var paths []string
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		paths = append(paths, filepath.Join(appData, "GitHub CLI", "hosts.yml"))
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		paths = append(paths, filepath.Join(xdg, "gh", "hosts.yml"))
	}
	if home != "" {
		paths = append(paths, filepath.Join(home, ".config", "gh", "hosts.yml"))
	}

	var out []discoveredAuthUser
	seen := make(map[string]bool)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var currentHost string
		inUsers := false
		for _, rawLine := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			if strings.TrimSpace(rawLine) == "" || strings.HasPrefix(strings.TrimSpace(rawLine), "#") {
				continue
			}
			indent := len(rawLine) - len(strings.TrimLeft(rawLine, " "))
			trimmed := strings.TrimSpace(rawLine)
			if indent == 0 && strings.HasSuffix(trimmed, ":") {
				currentHost = strings.TrimSuffix(trimmed, ":")
				inUsers = false
				continue
			}
			if indent == 4 && trimmed == "users:" {
				inUsers = true
				continue
			}
			if indent == 4 && strings.HasPrefix(trimmed, "user:") {
				inUsers = false
				u := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "user:")), `"'`)
				k := strings.ToLower(currentHost + "|" + u)
				if u != "" && !seen[k] {
					seen[k] = true
					out = append(out, discoveredAuthUser{host: currentHost, user: u})
				}
				continue
			}
			if inUsers && indent == 8 && strings.HasSuffix(trimmed, ":") {
				u := strings.TrimSuffix(trimmed, ":")
				k := strings.ToLower(currentHost + "|" + u)
				if u != "" && !seen[k] {
					seen[k] = true
					out = append(out, discoveredAuthUser{host: currentHost, user: u})
				}
			} else if indent <= 4 {
				inUsers = false
			}
		}
	}
	return out
}

func parseGitCredentialsFile(path string) []discoveredAuthUser {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []discoveredAuthUser
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parsed, err := url.Parse(line)
		if err != nil || parsed.User == nil {
			continue
		}
		u := parsed.User.Username()
		if u != "" && parsed.Host != "" {
			out = append(out, discoveredAuthUser{host: parsed.Host, user: u})
		}
	}
	return out
}

func discoverOSGitCredentials() []discoveredAuthUser {
	if os.Getenv("GITM_SKIP_OS_CRED_SCAN") == "1" {
		return nil
	}
	var out []discoveredAuthUser
	switch runtime.GOOS {
	case "windows":
		if raw, err := HiddenCmd("cmdkey", "/list").Output(); err == nil {
			var curTarget, curUser string
			flush := func() {
				low := strings.ToLower(curTarget)
				if strings.Contains(low, "gh:github.com:") {
					idx := strings.LastIndex(curTarget, ":")
					if idx >= 0 && idx+1 < len(curTarget) {
						u := strings.TrimSpace(curTarget[idx+1:])
						if u != "" {
							out = append(out, discoveredAuthUser{host: "github.com", user: u})
						}
					}
				} else if curUser != "" && (strings.Contains(low, "git:https://") || strings.Contains(low, "github.com") || strings.Contains(low, "gitlab.com")) {
					host := "github.com"
					if strings.Contains(low, "gitlab.com") {
						host = "gitlab.com"
					} else if strings.Contains(low, "bitbucket.org") {
						host = "bitbucket.org"
					}
					out = append(out, discoveredAuthUser{host: host, user: curUser})
				}
				curTarget, curUser = "", ""
			}
			for _, line := range strings.Split(string(raw), "\n") {
				t := strings.TrimSpace(line)
				low := strings.ToLower(t)
				if strings.HasPrefix(low, "target:") {
					flush()
					curTarget = strings.TrimSpace(t[7:])
				} else if strings.HasPrefix(low, "user:") {
					curUser = strings.TrimSpace(t[5:])
				}
			}
			flush()
		}
	case "darwin":
		for _, host := range []string{"github.com", "gitlab.com", "bitbucket.org"} {
			if raw, err := HiddenCmd("security", "find-internet-password", "-s", host).Output(); err == nil {
				for _, line := range strings.Split(string(raw), "\n") {
					t := strings.TrimSpace(line)
					if strings.HasPrefix(t, `"acct"<blob>=`) {
						u := strings.Trim(strings.TrimPrefix(t, `"acct"<blob>=`), `"`)
						if u != "" {
							out = append(out, discoveredAuthUser{host: host, user: u})
						}
					}
				}
			}
		}
	default:
		home, err := os.UserHomeDir()
		if err == nil {
			for _, credFile := range []string{filepath.Join(home, ".git-credentials"), filepath.Join(home, ".config", "git", "credentials")} {
				if raw, rErr := os.ReadFile(credFile); rErr == nil {
					for _, ln := range strings.Split(string(raw), "\n") {
						if u, pErr := url.Parse(strings.TrimSpace(ln)); pErr == nil && u.User != nil && u.Host != "" && u.User.Username() != "" {
							out = append(out, discoveredAuthUser{host: u.Hostname(), user: u.User.Username()})
						}
					}
				}
			}
		}
	}
	return out
}

// DiscoverSSHKeys looks for existing valid SSH keys in ~/.ssh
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
		if !file.IsDir() && strings.HasSuffix(file.Name(), ".pub") {
			name := strings.TrimSuffix(file.Name(), ".pub")
			if ValidateSSHKeyName(name) != nil {
				continue
			}
			pubKeyBytes, err := os.ReadFile(filepath.Join(sshDir, file.Name()))
			if err != nil {
				continue
			}
			pubKey := strings.TrimSpace(string(pubKeyBytes))
			keyType, fingerprint := parseSSHPublicKeyMetadata(pubKey)

			keys = append(keys, models.SSHKey{
				ID:          uuid.New(),
				Name:        name,
				PublicKey:   pubKey,
				Fingerprint: fingerprint,
				KeyType:     keyType,
			})
		}
	}

	return keys, nil
}

func parseSSHPublicKeyMetadata(pubKey string) (keyType string, fingerprint string) {
	fields := strings.Fields(strings.TrimSpace(pubKey))
	if len(fields) == 0 {
		return "", ""
	}
	rawType := fields[0]
	switch {
	case strings.Contains(rawType, "ed25519"):
		keyType = "ed25519"
	case strings.Contains(rawType, "rsa"):
		keyType = "rsa"
	case strings.Contains(rawType, "ecdsa"):
		keyType = "ecdsa"
	default:
		keyType = rawType
	}
	if len(fields) >= 2 {
		if decoded, err := base64.StdEncoding.DecodeString(fields[1]); err == nil && len(decoded) > 0 {
			sum := sha256.Sum256(decoded)
			fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
		}
	}
	return keyType, fingerprint
}

// SSHPublicKeyCanonical normalizes an OpenSSH public key line to "<algo> <base64>"
// so local keys match keys returned by provider APIs regardless of comment text.
func SSHPublicKeyCanonical(pubKey string) string {
	fields := strings.Fields(strings.TrimSpace(pubKey))
	if len(fields) < 2 {
		return ""
	}
	return fields[0] + " " + fields[1]
}

// SSHHostMapping represents an explicit host stanza discovered in ~/.ssh/config.
type SSHHostMapping struct {
	HostAlias      string
	HostName       string
	User           string
	IdentityFile   string
	IdentitiesOnly bool
}

// ParseSSHConfigHosts reads ~/.ssh/config host blocks cleanly without spawning ssh.
func ParseSSHConfigHosts(home string) []SSHHostMapping {
	if strings.TrimSpace(home) == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return nil
	}
	var out []SSHHostMapping
	var current *SSHHostMapping
	flush := func() {
		if current != nil && strings.TrimSpace(current.HostAlias) != "" {
			out = append(out, *current)
		}
		current = nil
	}
	expandPath := func(p string) string {
		p = strings.Trim(strings.TrimSpace(p), `"`)
		if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
			return filepath.Join(home, p[2:])
		}
		return p
	}

	for _, rawLine := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		val := strings.Join(fields[1:], " ")
		if key == "host" {
			flush()
			current = &SSHHostMapping{HostAlias: val}
			continue
		}
		if key == "match" {
			flush()
			continue
		}
		if current == nil {
			continue
		}
		switch key {
		case "hostname":
			current.HostName = strings.TrimSpace(val)
		case "user":
			current.User = strings.TrimSpace(val)
		case "identityfile":
			if current.IdentityFile == "" {
				current.IdentityFile = expandPath(val)
			}
		case "identitiesonly":
			current.IdentitiesOnly = strings.EqualFold(strings.TrimSpace(val), "yes")
		}
	}
	flush()
	return out
}

// AccountAuthReadiness accurately summarizes real usable auth paths (PAT, SSH, gh CLI)
// so UI cards never display false "No Credentials" warnings on working SSH/gh accounts.
type AccountAuthReadiness struct {
	SSHReady    bool
	SSHKeyID    *uuid.UUID
	SSHKeyName  string
	GHCLILinked bool
	HasToken    bool
	AuthSummary string
}

// ResolveAccountAuthReadiness inspects DB tokens, linked SSH keys, ~/.ssh/config mappings,
// local ~/.ssh/*.pub key comments/names, and active GitHub CLI hosts.
func ResolveAccountAuthReadiness(accounts []models.Account, sshKeys []models.SSHKey, hasPAT map[uuid.UUID]bool) map[uuid.UUID]AccountAuthReadiness {
	home, _ := os.UserHomeDir()
	if len(sshKeys) == 0 {
		if discovered, err := DiscoverSSHKeys(); err == nil {
			sshKeys = discovered
		}
	}
	sshHosts := ParseSSHConfigHosts(home)
	var ghUsers []discoveredAuthUser
	if os.Getenv("GITM_SKIP_OS_CRED_SCAN") != "1" {
		ghUsers = discoverGitHubCLIUsers(home)
	}

	keyByID := make(map[uuid.UUID]models.SSHKey, len(sshKeys))
	keyByName := make(map[string]models.SSHKey, len(sshKeys))
	for _, k := range sshKeys {
		keyByID[k.ID] = k
		keyByName[strings.ToLower(k.Name)] = k
	}

	sshPrivateExists := func(keyName string) bool {
		if home == "" || keyName == "" {
			return len(sshKeys) > 0
		}
		priv := filepath.Join(home, ".ssh", keyName)
		if info, err := os.Stat(priv); err == nil && !info.IsDir() {
			return true
		}
		return false
	}

	hasGHUser := func(acc models.Account) bool {
		for _, gh := range ghUsers {
			if strings.EqualFold(gh.user, acc.Username) || strings.EqualFold(gh.user, acc.Name) {
				return true
			}
		}
		return false
	}

	res := make(map[uuid.UUID]AccountAuthReadiness, len(accounts))
	for _, acc := range accounts {
		var r AccountAuthReadiness
		r.HasToken = hasPAT[acc.ID]
		r.GHCLILinked = hasGHUser(acc)

		var matched *models.SSHKey
		// 1. Explicit linked key
		if acc.SSHKeyID != nil {
			if k, ok := keyByID[*acc.SSHKeyID]; ok {
				cp := k
				matched = &cp
			}
		}
		// 2. Custom SSH Host stanza in ~/.ssh/config mentioning account/username
		if matched == nil {
			for _, h := range sshHosts {
				aliasLow := strings.ToLower(h.HostAlias)
				idBase := strings.TrimSuffix(filepath.Base(h.IdentityFile), ".pub")
				if (acc.Name != "" && strings.Contains(aliasLow, strings.ToLower(acc.Name))) ||
					(acc.Username != "" && strings.Contains(aliasLow, strings.ToLower(acc.Username))) ||
					(acc.Username != "" && strings.EqualFold(h.User, acc.Username)) ||
					(acc.Name != "" && strings.Contains(strings.ToLower(idBase), strings.ToLower(acc.Name))) ||
					(acc.Username != "" && strings.Contains(strings.ToLower(idBase), strings.ToLower(acc.Username))) {
					if k, ok := keyByName[strings.ToLower(idBase)]; ok {
						cp := k
						matched = &cp
						break
					}
					if h.IdentityFile != "" {
						if _, err := os.Stat(h.IdentityFile); err == nil {
							r.SSHReady = true
							r.SSHKeyName = idBase
							break
						}
					}
				}
			}
		}
		// 3. Key filename or public-key comment email matches account
		if matched == nil && !r.SSHReady {
			for _, k := range sshKeys {
				nameLow := strings.ToLower(k.Name)
				fields := strings.Fields(k.PublicKey)
				commentEmail := ""
				if len(fields) >= 3 {
					commentEmail = fields[len(fields)-1]
				}
				if (acc.Email != "" && strings.EqualFold(commentEmail, acc.Email)) ||
					(acc.Name != "" && (strings.EqualFold(nameLow, acc.Name) || strings.Contains(nameLow, strings.ToLower(acc.Name)))) ||
					(acc.Username != "" && (strings.EqualFold(nameLow, acc.Username) || strings.Contains(nameLow, strings.ToLower(acc.Username)))) {
					cp := k
					matched = &cp
					break
				}
			}
		}
		// 4. Single account + single SSH key on machine -> default key belongs to it
		if matched == nil && !r.SSHReady && len(accounts) == 1 && len(sshKeys) == 1 && sshPrivateExists(sshKeys[0].Name) {
			cp := sshKeys[0]
			matched = &cp
		}

		if matched != nil {
			r.SSHReady = true
			idCopy := matched.ID
			r.SSHKeyID = &idCopy
			r.SSHKeyName = matched.Name
		}

		switch {
		case r.HasToken && r.SSHReady:
			r.AuthSummary = fmt.Sprintf("Token + SSH (%s)", r.SSHKeyName)
		case r.HasToken:
			r.AuthSummary = "Token Saved"
		case r.SSHReady:
			if r.SSHKeyName != "" {
				r.AuthSummary = fmt.Sprintf("SSH Ready (%s)", r.SSHKeyName)
			} else {
				r.AuthSummary = "SSH Ready"
			}
		case r.GHCLILinked:
			r.AuthSummary = "gh CLI Ready"
		default:
			r.AuthSummary = "Add PAT or SSH"
		}
		res[acc.ID] = r
	}
	return res
}
