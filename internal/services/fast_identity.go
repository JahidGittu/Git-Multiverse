package services

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
)

// FastIdentityInfo holds the effective repository identity resolved directly from .git/config,
// global .gitconfig (respecting GIT_CONFIG_GLOBAL), and matching includeIf profile files without spawning git subprocesses (P1-5).
type FastIdentityInfo struct {
	RepoRoot     string
	IsGitRepo    bool
	UserName     string
	UserEmail    string
	Account      string
	Namespace    string
	OriginURL    string
	Scope        string // "local", "includeIf", "global", "none"
	OriginFile   string
	CredHelpers  []string
	UseHTTPPath  string
	SigningKey   string
	CommitSign   string
}

func fastIdentityHomeDir() string {
	if h := strings.TrimSpace(os.Getenv("HOME")); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

// FastReadRepoIdentity resolves effective Git identity, credential helper, signing config, and origin URL
// purely in-process by reading Git config files in Git's precedence order (global -> includeIf -> local).
func FastReadRepoIdentity(dir string) *FastIdentityInfo {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	out := &FastIdentityInfo{Scope: "none"}

	// 1. Read global config (GIT_CONFIG_GLOBAL -> ~/.gitconfig)
	globalPath := strings.TrimSpace(os.Getenv("GIT_CONFIG_GLOBAL"))
	if globalPath == "" {
		if home := fastIdentityHomeDir(); home != "" {
			globalPath = filepath.Join(home, ".gitconfig")
		}
	}
	var includeIfMatches []string
	if globalPath != "" {
		if cfg, ok := parseSimpleGitConfigFile(globalPath); ok {
			applyFastConfig(out, cfg, "global", globalPath)
			// Evaluate includeIf gitdir / gitdir/i matches against repoDir (or absDir)
			normTarget := filepath.ToSlash(absDir)
			if !strings.HasSuffix(normTarget, "/") {
				normTarget += "/"
			}
			for _, inc := range cfg.includeIfs {
				if matchGitDirCondition(inc.cond, normTarget) {
					incPath := expandGitIncludePath(inc.path, filepath.Dir(globalPath))
					includeIfMatches = append(includeIfMatches, incPath)
				}
			}
		}
	}

	// 2. Locate .git directory or linked worktree/submodule .git file by walking up
	gitDir, repoRoot := findGitDirFast(absDir)
	if gitDir != "" {
		out.IsGitRepo = true
		out.RepoRoot = repoRoot
		// Re-evaluate includeIf against actual repoRoot if different from absDir
		if globalPath != "" && !strings.EqualFold(repoRoot, absDir) {
			includeIfMatches = nil
			if cfg, ok := parseSimpleGitConfigFile(globalPath); ok {
				normRoot := filepath.ToSlash(repoRoot)
				if !strings.HasSuffix(normRoot, "/") {
					normRoot += "/"
				}
				for _, inc := range cfg.includeIfs {
					if matchGitDirCondition(inc.cond, normRoot) {
						includeIfMatches = append(includeIfMatches, expandGitIncludePath(inc.path, filepath.Dir(globalPath)))
					}
				}
			}
		}
	}

	// Apply matching includeIf profile configs
	for _, incFile := range includeIfMatches {
		if cfg, ok := parseSimpleGitConfigFile(incFile); ok {
			applyFastConfig(out, cfg, "includeIf", incFile)
		}
	}

	// 3. Apply repo-local config (<common-git-dir>/config, then <git-dir>/config.worktree)
	if gitDir != "" {
		commonDir := gitDir
		if cdBytes, cErr := os.ReadFile(filepath.Join(gitDir, "commondir")); cErr == nil {
			rel := strings.TrimSpace(string(cdBytes))
			if rel != "" {
				if filepath.IsAbs(rel) {
					commonDir = rel
				} else {
					commonDir = filepath.Clean(filepath.Join(gitDir, rel))
				}
			}
		}
		localCfgPath := filepath.Join(commonDir, "config")
		if cfg, ok := parseSimpleGitConfigFile(localCfgPath); ok {
			applyFastConfig(out, cfg, "local", localCfgPath)
		}
		wtCfgPath := filepath.Join(gitDir, "config.worktree")
		if cfg, ok := parseSimpleGitConfigFile(wtCfgPath); ok {
			applyFastConfig(out, cfg, "worktree", wtCfgPath)
		}
	}

	// Env overrides take ultimate precedence in Git
	if v := strings.TrimSpace(os.Getenv("GIT_AUTHOR_NAME")); v != "" {
		out.UserName = v
	}
	if v := strings.TrimSpace(os.Getenv("GIT_AUTHOR_EMAIL")); v != "" {
		out.UserEmail = v
	}
	if out.Account == "" && strings.HasPrefix(out.Namespace, "gitmultiverse:") {
		out.Account = strings.TrimPrefix(out.Namespace, "gitmultiverse:")
	}
	return out
}

// FastOriginSummary returns a concise transport summary ("HTTPS -> github.com (owner/repo)") for whoami.
func (f *FastIdentityInfo) FastOriginSummary() string {
	if f == nil || strings.TrimSpace(f.OriginURL) == "" {
		return ""
	}
	parsed := pkgGit.ParseURL(f.OriginURL)
	if !parsed.IsValid {
		return f.OriginURL
	}
	mech := "HTTPS"
	if parsed.Protocol == "ssh" {
		mech = "SSH"
	} else if parsed.Protocol != "" && parsed.Protocol != "https" {
		mech = strings.ToUpper(parsed.Protocol)
	}
	target := parsed.Host
	if parsed.Owner != "" && parsed.Repo != "" {
		return mech + " -> " + target + " (" + parsed.Owner + "/" + parsed.Repo + ")"
	}
	return mech + " -> " + target
}

type simpleIncludeIf struct {
	cond string
	path string
}

type simpleGitConfig struct {
	values      map[string]string
	credHelpers []string
	includeIfs  []simpleIncludeIf
}

func parseSimpleGitConfigFile(path string) (*simpleGitConfig, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	res := &simpleGitConfig{values: make(map[string]string)}
	section := ""
	subSection := ""
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.Contains(line, "]") {
			end := strings.IndexByte(line, ']')
			header := strings.TrimSpace(line[1:end])
			if sp := strings.IndexAny(header, " \t"); sp > 0 {
				section = strings.ToLower(strings.TrimSpace(header[:sp]))
				subSection = strings.Trim(strings.TrimSpace(header[sp+1:]), `"`)
			} else {
				section = strings.ToLower(header)
				subSection = ""
			}
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(line[:eq]))
		v := strings.TrimSpace(stripGitConfigInlineComment(line[eq+1:]))
		v = strings.Trim(v, `"`)

		if section == "includeif" && k == "path" && subSection != "" {
			res.includeIfs = append(res.includeIfs, simpleIncludeIf{cond: subSection, path: v})
			continue
		}
		fullKey := section + "." + k
		if subSection != "" {
			fullKey = section + "." + strings.ToLower(subSection) + "." + k
		}
		if fullKey == "credential.helper" {
			if v == "" {
				res.credHelpers = nil // Git resets helper list on empty credential.helper =
			} else {
				res.credHelpers = append(res.credHelpers, v)
			}
			continue
		}
		res.values[fullKey] = v
	}
	return res, true
}

func stripGitConfigInlineComment(s string) string {
	inQuotes := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			if i == 0 || s[i-1] != '\\' {
				inQuotes = !inQuotes
			}
		case '#', ';':
			if !inQuotes {
				return s[:i]
			}
		}
	}
	return s
}

func applyFastConfig(out *FastIdentityInfo, cfg *simpleGitConfig, scope, originFile string) {
	if v, ok := cfg.values["user.name"]; ok && v != "" {
		out.UserName = v
	}
	if v, ok := cfg.values["user.email"]; ok && v != "" {
		out.UserEmail = v
		out.Scope = scope
		out.OriginFile = originFile
	}
	if v, ok := cfg.values["gitmultiverse.account"]; ok && v != "" {
		out.Account = v
	}
	if v, ok := cfg.values["credential.namespace"]; ok && v != "" {
		out.Namespace = v
	}
	if v, ok := cfg.values["credential.usehttppath"]; ok && v != "" {
		out.UseHTTPPath = v
	}
	if v, ok := cfg.values["user.signingkey"]; ok && v != "" {
		out.SigningKey = v
	}
	if v, ok := cfg.values["commit.gpgsign"]; ok && v != "" {
		out.CommitSign = v
	}
	if v, ok := cfg.values["remote.origin.url"]; ok && v != "" {
		out.OriginURL = v
	}
	if len(cfg.credHelpers) > 0 {
		out.CredHelpers = append(out.CredHelpers, cfg.credHelpers...)
	}
}

func findGitDirFast(startDir string) (gitDir, repoRoot string) {
	cur := filepath.Clean(startDir)
	for {
		dotGit := filepath.Join(cur, ".git")
		if info, err := os.Stat(dotGit); err == nil {
			if info.IsDir() {
				return dotGit, cur
			}
			if raw, rErr := os.ReadFile(dotGit); rErr == nil {
				line := strings.TrimSpace(string(raw))
				if strings.HasPrefix(strings.ToLower(line), "gitdir:") {
					target := strings.TrimSpace(line[len("gitdir:"):])
					if !filepath.IsAbs(target) {
						target = filepath.Clean(filepath.Join(cur, target))
					}
					return target, cur
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", ""
		}
		cur = parent
	}
}

func expandGitIncludePath(p, baseDir string) string {
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home := fastIdentityHomeDir(); home != "" {
			return filepath.Join(home, p[2:])
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(baseDir, p))
}

func matchGitDirCondition(cond, normTargetSlash string) bool {
	caseInsensitive := runtime.GOOS == "windows"
	pattern := ""
	switch {
	case strings.HasPrefix(cond, "gitdir/i:"):
		caseInsensitive = true
		pattern = strings.TrimPrefix(cond, "gitdir/i:")
	case strings.HasPrefix(cond, "gitdir:"):
		pattern = strings.TrimPrefix(cond, "gitdir:")
	default:
		return false
	}
	if strings.HasPrefix(pattern, "~/") {
		if home := fastIdentityHomeDir(); home != "" {
			pattern = filepath.ToSlash(home) + pattern[1:]
		}
	}
	// Unescape \[ \] \* \?
	pattern = strings.NewReplacer(`\[`, "[", `\]`, "]", `\*`, "*", `\?`, "?").Replace(pattern)
	if !strings.HasSuffix(pattern, "/") {
		pattern += "/"
	}
	if caseInsensitive {
		return strings.HasPrefix(strings.ToLower(normTargetSlash), strings.ToLower(pattern))
	}
	return strings.HasPrefix(normTargetSlash, pattern)
}
