package services

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
)

type DirectoryRule struct {
	Directory   string `json:"directory"`
	AccountName string `json:"accountName"`
	Email       string `json:"email"`
	ProfilePath string `json:"profilePath"`
}

func getProfilesDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "gitmultiverse", "profiles")
}

// expandHomePath resolves a leading ~ or ~/ against os.UserHomeDir().
func expandHomePath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("directory path cannot be empty")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}
	return filepath.Abs(p)
}

func formatGitDirPattern(absDir string) string {
	gitdir := filepath.ToSlash(absDir)
	if !strings.HasSuffix(gitdir, "/") {
		gitdir += "/"
	}
	return gitdir
}

func includeIfPrefix() string {
	if runtime.GOOS == "windows" {
		return "gitdir/i:"
	}
	return "gitdir:"
}

// AddDirectoryRule creates a profile-specific .gitconfig and adds an includeIf
// block to the global .gitconfig so git automatically uses the right identity.
func AddDirectoryRule(dir, accountName, email, authorName string) error {
	return writeDirectoryRule(dir, accountName, email, authorName, "", "")
}

// AddDirectoryRuleForAccount writes a full profile .gitconfig including credential
// namespace/username isolation and SSH command isolation, bound via includeIf.
func AddDirectoryRuleForAccount(dir string, account *models.Account) error {
	if account == nil {
		return fmt.Errorf("account cannot be nil")
	}
	sshKeyName := ""
	if account.SSHKey != nil && account.SSHKey.Name != "" {
		sshKeyName = account.SSHKey.Name
	}
	return writeDirectoryRule(dir, account.Name, account.Email, account.AuthorName(), account.Username, sshKeyName)
}

func sanitizeGitConfigLineVal(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimSpace(s)
}

func safeProfileFilenameSlug(accountName string) string {
	s := sanitizeGitConfigLineVal(accountName)
	s = strings.NewReplacer(" ", "_", "/", "_", `\`, "_", "..", "_", ":", "_").Replace(s)
	s = strings.Trim(s, "._")
	if s == "" {
		return "default"
	}
	return s
}

func writeDirectoryRule(dir, accountName, email, authorName, credUsername, sshKeyName string) error {
	absDir, err := expandHomePath(dir)
	if err != nil {
		return fmt.Errorf("invalid directory: %w", err)
	}

	profilesDir := getProfilesDir()
	if err := os.MkdirAll(profilesDir, 0755); err != nil {
		return fmt.Errorf("failed to create profiles directory: %w", err)
	}

	safeName := safeProfileFilenameSlug(accountName)
	profilePath := filepath.Join(profilesDir, safeName+".gitconfig")
	slashProfilePath := filepath.ToSlash(profilePath)

	cleanEmail := sanitizeGitConfigLineVal(email)
	cleanAuthor := sanitizeGitConfigLineVal(authorName)
	cleanCredUser := sanitizeGitConfigLineVal(credUsername)
	if cleanAuthor == "" {
		cleanAuthor = safeName
	}

	var b strings.Builder
	fmt.Fprintf(&b, "[user]\n\tname = %s\n\temail = %s\n", cleanAuthor, cleanEmail)
	if cleanCredUser != "" {
		fmt.Fprintf(&b, "[credential]\n\tnamespace = gitmultiverse:%s\n\tusername = %s\n", safeName, cleanCredUser)
	}
	if sshKeyName != "" && ValidateSSHKeyName(sshKeyName) == nil {
		if home, hErr := os.UserHomeDir(); hErr == nil {
			keyPath := filepath.ToSlash(filepath.Join(home, ".ssh", sshKeyName))
			if _, statErr := os.Stat(filepath.FromSlash(keyPath)); statErr == nil {
				fmt.Fprintf(&b, "[core]\n\tsshCommand = ssh -i \"%s\" -o IdentitiesOnly=yes\n", keyPath)
			}
		}
	}

	if err := os.WriteFile(profilePath, []byte(b.String()), 0644); err != nil {
		return fmt.Errorf("failed to write profile: %w", err)
	}

	gitdir := formatGitDirPattern(absDir)
	includeKey := fmt.Sprintf("includeIf.%s%s.path", includeIfPrefix(), gitdir)
	if out, err := HiddenCmd("git", "config", "--global", includeKey, slashProfilePath).CombinedOutput(); err != nil {
		return fmt.Errorf("failed to register global includeIf: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	return nil
}

// RemoveDirectoryRule removes an includeIf block (both gitdir: and gitdir/i:, case-insensitively on Windows drive letters)
// from global .gitconfig and deletes any exclusive managed profile file.
func RemoveDirectoryRule(dir string) error {
	absDir, err := expandHomePath(dir)
	if err != nil {
		return fmt.Errorf("invalid directory: %w", err)
	}

	gitdir := formatGitDirPattern(absDir)
	keys := []string{
		fmt.Sprintf("includeIf.gitdir/i:%s.path", gitdir),
		fmt.Sprintf("includeIf.gitdir:%s.path", gitdir),
	}

	// Also locate case-variant keys in global gitconfig (e.g. c:/... vs C:/...)
	if listOut, lErr := HiddenCmd("git", "config", "--global", "--list", "-z").Output(); lErr == nil {
		for _, rec := range strings.Split(string(listOut), "\x00") {
			parts := strings.SplitN(rec, "\n", 2)
			if len(parts) < 2 {
				continue
			}
			k := strings.TrimSpace(parts[0])
			lk := strings.ToLower(k)
			if (strings.HasPrefix(lk, "includeif.gitdir/i:") || strings.HasPrefix(lk, "includeif.gitdir:")) && strings.HasSuffix(lk, ".path") {
				cleanRuleDir := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(lk, "includeif.gitdir/i:"), "includeif.gitdir:"), ".path")
				if strings.EqualFold(strings.TrimSuffix(cleanRuleDir, "/"), strings.TrimSuffix(gitdir, "/")) {
					keys = append(keys, k)
				}
			}
		}
	}

	var removedAny bool
	var profilePaths []string
	seenKeys := make(map[string]bool)
	for _, includeKey := range keys {
		if seenKeys[includeKey] {
			continue
		}
		seenKeys[includeKey] = true
		pathOut, err := HiddenCmd("git", "config", "--global", "--get", includeKey).Output()
		if err == nil {
			p := strings.TrimSpace(string(pathOut))
			if p != "" {
				profilePaths = append(profilePaths, p)
			}
			if unsetOut, unsetErr := HiddenCmd("git", "config", "--global", "--unset-all", includeKey).CombinedOutput(); unsetErr == nil {
				removedAny = true
			} else {
				return fmt.Errorf("failed to unset %s: %s (%w)", includeKey, strings.TrimSpace(string(unsetOut)), unsetErr)
			}
		}
	}

	// Only delete profile .gitconfig files if no other includeIf still references them.
	if len(profilePaths) > 0 {
		remaining, _ := ListDirectoryRules()
		inUse := make(map[string]bool)
		for _, r := range remaining {
			inUse[filepath.ToSlash(filepath.Clean(r.ProfilePath))] = true
		}
		for _, p := range profilePaths {
			norm := filepath.ToSlash(filepath.Clean(p))
			if !inUse[norm] {
				_ = os.Remove(filepath.FromSlash(p))
			}
		}
	}

	_ = removedAny
	return nil
}

// ListDirectoryRules reads the global .gitconfig and extracts all includeIf rules
// managed by GitMultiverse.
func ListDirectoryRules() ([]DirectoryRule, error) {
	out, err := HiddenCmd("git", "config", "--global", "--list").Output()
	if err != nil {
		return []DirectoryRule{}, nil
	}

	profilesDirSlash := filepath.ToSlash(getProfilesDir())
	rules := []DirectoryRule{}

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		var prefix string
		switch {
		case strings.HasPrefix(lower, "includeif.gitdir/i:"):
			prefix = "includeif.gitdir/i:"
		case strings.HasPrefix(lower, "includeif.gitdir:"):
			prefix = "includeif.gitdir:"
		default:
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		profilePath := strings.TrimSpace(parts[1])
		profileSlash := filepath.ToSlash(profilePath)
		if !strings.Contains(strings.ToLower(profileSlash), strings.ToLower(profilesDirSlash)) &&
			!strings.Contains(strings.ToLower(profileSlash), "gitmultiverse") {
			continue
		}

		key := parts[0]
		key = key[len(prefix):]
		key = strings.TrimSuffix(key, ".path")

		accountName := filepath.Base(profileSlash)
		accountName = strings.TrimSuffix(accountName, ".gitconfig")

		email := readProfileEmail(filepath.FromSlash(profilePath))

		rules = append(rules, DirectoryRule{
			Directory:   key,
			AccountName: accountName,
			Email:       email,
			ProfilePath: profilePath,
		})
	}

	return rules, nil
}

func readProfileEmail(path string) string {
	out, err := HiddenCmd("git", "config", "--file", path, "user.email").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
