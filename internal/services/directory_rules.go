package services

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
)

type DirectoryRule struct {
	Directory   string `json:"directory"`
	AccountName string `json:"accountName"`
	Email       string `json:"email"`
	ProfilePath string `json:"profilePath"`
	Exists      bool   `json:"exists"`
}

func getProfilesDir() string {
	return filepath.Join(config.Dir(), "profiles")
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
	// Resolve symlinks/junctions/8.3 short names (even via parent ancestor) so Git's gitdir matches real paths.
	absDir = resolveRealPathWithAncestor(absDir)
	gitdir := filepath.ToSlash(absDir)
	// Escape Git wildmatch metacharacters (* ? [ ]) inside folder names
	gitdir = strings.NewReplacer("[", `\[`, "]", `\]`, "*", `\*`, "?", `\?`).Replace(gitdir)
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
// namespace/username isolation, SSH command isolation, and signing config bound via includeIf (P1-6).
func AddDirectoryRuleForAccount(dir string, account *models.Account) error {
	if account == nil {
		return fmt.Errorf("account cannot be nil")
	}
	sshKeyName := ""
	sshPubKey := ""
	if account.SSHKey != nil && account.SSHKey.Name != "" {
		sshKeyName = account.SSHKey.Name
		sshPubKey = strings.TrimSpace(account.SSHKey.PublicKey)
	}
	gpgKey := strings.TrimSpace(account.GPGKeyID)
	if gpgKey == "" {
		gpgKey = getAccountGPGKey(*account)
	}
	return writeDirectoryRuleFull(dir, account.Name, account.Email, account.AuthorName(), account.Username, sshKeyName, sshPubKey, gpgKey)
}

func sanitizeGitConfigLineVal(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimSpace(s)
}

func safeProfileFilenameSlug(accountName string) string {
	s := sanitizeGitConfigLineVal(accountName)
	s = strings.NewReplacer(
		" ", "_", "/", "_", `\`, "_", "..", "_", ":", "_",
		"<", "_", ">", "_", `"`, "_", "|", "_", "?", "_", "*", "_",
	).Replace(s)
	s = strings.Trim(s, "._-")
	if s == "" {
		return "default"
	}
	return s
}

func writeDirectoryRule(dir, accountName, email, authorName, credUsername, sshKeyName string) error {
	return writeDirectoryRuleFull(dir, accountName, email, authorName, credUsername, sshKeyName, "", "")
}

func writeDirectoryRuleFull(dir, accountName, email, authorName, credUsername, sshKeyName, sshPubKey, gpgKey string) error {
	absDir, err := ValidateSafeDirectoryPath(dir)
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

	cleanAcct := sanitizeGitConfigLineVal(accountName)
	cleanEmail := sanitizeGitConfigLineVal(email)
	cleanAuthor := sanitizeGitConfigLineVal(authorName)
	cleanCredUser := sanitizeGitConfigLineVal(credUsername)
	if cleanAuthor == "" {
		cleanAuthor = safeName
	}

	var b strings.Builder
	fmt.Fprintf(&b, "[user]\n\tname = %s\n\temail = %s\n", EscapeGitConfigValue(cleanAuthor), EscapeGitConfigValue(cleanEmail))
	if gpgKey != "" {
		fmt.Fprintf(&b, "\tsigningkey = %s\n", EscapeGitConfigValue(sanitizeGitConfigLineVal(gpgKey)))
		fmt.Fprintf(&b, "[commit]\n\tgpgsign = true\n")
	} else if sshPubKey != "" {
		fmt.Fprintf(&b, "\tsigningkey = %s\n", EscapeGitConfigValue(sanitizeGitConfigLineVal(sshPubKey)))
		fmt.Fprintf(&b, "[gpg]\n\tformat = ssh\n")
	}
	if cleanAcct != "" {
		fmt.Fprintf(&b, "[gitmultiverse]\n\taccount = %s\n", EscapeGitConfigValue(cleanAcct))
	}
	fmt.Fprintf(&b, "[credential]\n\tnamespace = %s\n", EscapeGitConfigValue("gitmultiverse:"+safeName))
	if cleanCredUser != "" {
		fmt.Fprintf(&b, "\tusername = %s\n", EscapeGitConfigValue(cleanCredUser))
	}
	if sshKeyName != "" && ValidateSSHKeyName(sshKeyName) == nil {
		if home, hErr := os.UserHomeDir(); hErr == nil {
			keyPath := filepath.ToSlash(filepath.Join(home, ".ssh", strings.TrimSpace(sshKeyName)))
			if _, statErr := os.Stat(filepath.FromSlash(keyPath)); statErr == nil {
				sshCmd := fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes", POSIXSingleQuote(keyPath))
				fmt.Fprintf(&b, "[core]\n\tsshCommand = %s\n", EscapeGitConfigValue(sshCmd))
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

func isPathInsideProfilesDir(candidate string) bool {
	if candidate == "" {
		return false
	}
	if strings.HasPrefix(candidate, "~/") || strings.HasPrefix(candidate, `~\`) {
		if exp, err := expandHomePath(candidate); err == nil {
			candidate = exp
		}
	}
	absCand, err := filepath.Abs(filepath.FromSlash(candidate))
	if err != nil {
		return false
	}
	if rc, rErr := filepath.EvalSymlinks(absCand); rErr == nil {
		absCand = rc
	}
	profDir := getProfilesDir()
	absProf, err := filepath.Abs(profDir)
	if err != nil {
		return false
	}
	if rp, rErr := filepath.EvalSymlinks(absProf); rErr == nil {
		absProf = rp
	}
	rel, err := filepath.Rel(absProf, absCand)
	if err != nil {
		return false
	}
	return rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// RemoveDirectoryRule removes an includeIf block (both gitdir: and gitdir/i:, case-insensitively on Windows drive letters)
// from global .gitconfig and deletes any exclusive managed profile file strictly inside profilesDir.
func RemoveDirectoryRule(dir string) error {
	trimmedRaw := strings.TrimSpace(dir)
	absDir, err := expandHomePath(dir)
	if err != nil {
		return fmt.Errorf("invalid directory: %w", err)
	}

	gitdir := formatGitDirPattern(absDir)
	rawGitdir := filepath.ToSlash(trimmedRaw)
	if rawGitdir != "" && !strings.HasSuffix(rawGitdir, "/") {
		rawGitdir += "/"
	}
	keys := []string{
		fmt.Sprintf("includeIf.gitdir/i:%s.path", gitdir),
		fmt.Sprintf("includeIf.gitdir:%s.path", gitdir),
	}
	if rawGitdir != "" {
		keys = append(keys,
			fmt.Sprintf("includeIf.gitdir/i:%s.path", rawGitdir),
			fmt.Sprintf("includeIf.gitdir:%s.path", rawGitdir),
		)
	}

	// Also locate case-variant keys in global gitconfig (e.g. c:/... vs C:/...) via -z NUL output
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
				match := strings.EqualFold(strings.TrimSuffix(cleanRuleDir, "/"), strings.TrimSuffix(gitdir, "/")) ||
					(rawGitdir != "" && strings.EqualFold(strings.TrimSuffix(cleanRuleDir, "/"), strings.TrimSuffix(rawGitdir, "/")))
				if match {
					keys = append(keys, k)
				}
			}
		}
	}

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
			if p != "" && isPathInsideProfilesDir(p) {
				profilePaths = append(profilePaths, p)
			}
			if unsetOut, unsetErr := HiddenCmd("git", "config", "--global", "--unset-all", includeKey).CombinedOutput(); unsetErr != nil {
				return fmt.Errorf("failed to unset %s: %s (%w)", includeKey, strings.TrimSpace(string(unsetOut)), unsetErr)
			}
		}
	}

	// Only delete managed profile files inside profilesDir if no other include.*/includeIf.* references them.
	if len(profilePaths) > 0 {
		inUse := make(map[string]bool)
		if remOut, rErr := HiddenCmd("git", "config", "--global", "--list", "-z").Output(); rErr == nil {
			for _, rec := range strings.Split(string(remOut), "\x00") {
				parts := strings.SplitN(rec, "\n", 2)
				if len(parts) != 2 {
					continue
				}
				lk := strings.ToLower(strings.TrimSpace(parts[0]))
				if strings.HasPrefix(lk, "include.") || (strings.HasPrefix(lk, "includeif.") && strings.HasSuffix(lk, ".path")) {
					v := strings.TrimSpace(parts[1])
					if exp, eErr := expandHomePath(v); eErr == nil {
						inUse[strings.ToLower(filepath.ToSlash(filepath.Clean(exp)))] = true
					}
					inUse[strings.ToLower(filepath.ToSlash(filepath.Clean(v)))] = true
				}
			}
		}
		for _, p := range profilePaths {
			if !isPathInsideProfilesDir(p) {
				continue
			}
			norm := strings.ToLower(filepath.ToSlash(filepath.Clean(p)))
			expNorm := norm
			if exp, eErr := expandHomePath(p); eErr == nil {
				expNorm = strings.ToLower(filepath.ToSlash(filepath.Clean(exp)))
			}
			if !inUse[norm] && !inUse[expNorm] {
				_ = os.Remove(filepath.FromSlash(p))
			}
		}
	}

	return nil
}

// ListDirectoryRules reads the global .gitconfig using NUL-delimited (-z) output
// and extracts all includeIf rules managed by GitMultiverse.
func ListDirectoryRules() ([]DirectoryRule, error) {
	out, err := HiddenCmd("git", "config", "--global", "--list", "-z").Output()
	if err != nil {
		return []DirectoryRule{}, nil
	}

	rules := []DirectoryRule{}
	for _, rec := range strings.Split(string(out), "\x00") {
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\n", 2)
		if len(parts) != 2 {
			continue
		}
		rawKey := strings.TrimSpace(parts[0])
		lower := strings.ToLower(rawKey)
		var prefix string
		switch {
		case strings.HasPrefix(lower, "includeif.gitdir/i:"):
			prefix = "includeif.gitdir/i:"
		case strings.HasPrefix(lower, "includeif.gitdir:"):
			prefix = "includeif.gitdir:"
		default:
			continue
		}
		if !strings.HasSuffix(lower, ".path") {
			continue
		}

		profilePath := strings.TrimSpace(parts[1])
		profileSlash := filepath.ToSlash(profilePath)
		if !isPathInsideProfilesDir(profilePath) && !strings.Contains(strings.ToLower(profileSlash), "gitmultiverse") {
			continue
		}

		dirKey := rawKey[len(prefix):]
		if strings.HasSuffix(strings.ToLower(dirKey), ".path") {
			dirKey = dirKey[:len(dirKey)-len(".path")]
		}

		diskProfile := filepath.FromSlash(profilePath)
		if strings.HasPrefix(profileSlash, "~/") {
			if exp, eErr := expandHomePath(profilePath); eErr == nil {
				diskProfile = exp
			}
		}

		accountName := readProfileValue(diskProfile, "gitmultiverse.account")
		if accountName == "" {
			accountName = strings.TrimSuffix(filepath.Base(profileSlash), ".gitconfig")
		}
		email := readProfileValue(diskProfile, "user.email")

		rules = append(rules, DirectoryRule{
			Directory:   dirKey,
			AccountName: accountName,
			Email:       email,
			ProfilePath: profilePath,
			Exists:      directoryRuleTargetExists(dirKey),
		})
	}

	return rules, nil
}

func resolveDirectoryRuleDiskPath(dirKey string) string {
	cleaned := strings.ReplaceAll(dirKey, `\[`, "[")
	cleaned = strings.ReplaceAll(cleaned, `\]`, "]")
	cleaned = strings.ReplaceAll(cleaned, `\*`, "*")
	cleaned = strings.ReplaceAll(cleaned, `\?`, "?")
	cleaned = strings.TrimRight(cleaned, "/\\")
	if cleaned == "" {
		return ""
	}
	if exp, err := expandHomePath(cleaned); err == nil && exp != "" {
		return exp
	}
	return filepath.FromSlash(cleaned)
}

func directoryRuleTargetExists(dirKey string) bool {
	disk := resolveDirectoryRuleDiskPath(dirKey)
	if disk == "" {
		return false
	}
	info, err := os.Stat(disk)
	return err == nil && info.IsDir()
}

// PruneStaleDirectoryRules removes global includeIf folder rules whose target directory no longer exists.
func PruneStaleDirectoryRules() (int, error) {
	rules, err := ListDirectoryRules()
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, r := range rules {
		if !r.Exists {
			if rmErr := RemoveDirectoryRule(r.Directory); rmErr == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// resolveRealPathWithAncestor resolves symlinks/junctions/Windows-8.3 segments
// even when the deepest trailing child folder does not exist on disk yet.
func resolveRealPathWithAncestor(p string) string {
	clean := filepath.Clean(p)
	var suffix []string
	cur := clean
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil && resolved != "" {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur || parent == "" {
			return clean
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

// FindMatchingDirectoryRule returns the most specific managed folder rule matching targetDir, if any.
func FindMatchingDirectoryRule(targetDir string) (*DirectoryRule, error) {
	absTarget, err := expandHomePath(targetDir)
	if err != nil {
		return nil, err
	}
	absTarget = resolveRealPathWithAncestor(absTarget)
	slashTarget := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(absTarget)), "/") + "/"

	rules, err := ListDirectoryRules()
	if err != nil {
		return nil, err
	}
	var best *DirectoryRule
	bestLen := -1
	for i := range rules {
		ruleDisk := resolveDirectoryRuleDiskPath(rules[i].Directory)
		if ruleDisk == "" {
			continue
		}
		ruleDisk = resolveRealPathWithAncestor(ruleDisk)
		slashRule := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(ruleDisk)), "/") + "/"
		matched := strings.HasPrefix(slashTarget, slashRule)
		if runtime.GOOS == "windows" {
			matched = strings.HasPrefix(strings.ToLower(slashTarget), strings.ToLower(slashRule))
		}
		if matched && len(slashRule) > bestLen {
			cp := rules[i]
			best = &cp
			bestLen = len(slashRule)
		}
	}
	return best, nil
}

func readProfileValue(path, key string) string {
	out, err := HiddenCmd("git", "config", "--file", path, key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
