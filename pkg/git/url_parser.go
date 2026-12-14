package git

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// GitURL represents a parsed Git URL
type GitURL struct {
	// Original input
	Original string
	
	// Parsed components
	Protocol string    // https, ssh, git, http, file
	Host     string   // github.com, gitlab.com, etc.
	Port     string   // custom port if specified
	User     string   // git, or user for SSH
	Path     string   // /owner/repo
	Owner    string   // organization or user
	Repo     string   // repository name (without .git)
	Provider string   // github, gitlab, bitbucket, gitea, custom
	
	// Metadata
	IsValid bool
	Error   error
}

// ParseURL parses a Git URL and extracts all components safely.
func ParseURL(input string) *GitURL {
	input = strings.TrimSpace(input)

	result := &GitURL{
		Original: input,
		IsValid:  false,
	}

	if input == "" {
		result.Error = fmt.Errorf("empty URL")
		return result
	}
	if strings.ContainsAny(input, "\r\n\x00\t\"'`$") || strings.HasPrefix(input, "-") {
		result.Error = fmt.Errorf("unsafe repository URL")
		return result
	}
	// Block ALL git remote transport helpers (<helper>::<address>) before the first slash.
	firstSlash := strings.IndexByte(input, '/')
	checkPart := input
	if firstSlash >= 0 {
		checkPart = input[:firstSlash]
	}
	if strings.Contains(checkPart, "::") && !strings.Contains(checkPart, "://") {
		result.Error = fmt.Errorf("external git transport helpers (::) are blocked for security")
		return result
	}
	// Block UNC paths (//host/share or \\host\share) which can trigger outbound SMB/NTLM auth on Windows.
	if strings.HasPrefix(input, "//") || strings.HasPrefix(input, `\\`) {
		result.Error = fmt.Errorf("UNC network paths are blocked for security")
		return result
	}
	// Reject ambiguous drive-relative paths like "C:relative-repo" (must have slash after colon).
	if len(input) >= 2 && ((input[0] >= 'a' && input[0] <= 'z') || (input[0] >= 'A' && input[0] <= 'Z')) && input[1] == ':' && !isWindowsDrivePath(input) {
		result.Error = fmt.Errorf("ambiguous drive-relative path is not supported: %q", input)
		return result
	}
	if strings.HasPrefix(input, "./") || strings.HasPrefix(input, "../") || strings.HasPrefix(input, "/") || isWindowsDrivePath(input) {
		return parseLocalPathURL(input, result)
	}

	// Try parsing SCP-style SSH URLs (user@host:path) when no scheme is present.
	if !strings.Contains(input, "://") && isSCPStyleURL(input) {
		return parseSCPStyle(input, result)
	}

	// Try parsing as standard URL
	return parseStandardURL(input, result)
}

func isWindowsDrivePath(s string) bool {
	return len(s) >= 3 && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

func parseLocalPathURL(input string, result *GitURL) *GitURL {
	slashPath := strings.TrimSuffix(strings.ReplaceAll(input, "\\", "/"), ".git")
	slashPath = strings.TrimRight(slashPath, "/")
	parts := strings.Split(slashPath, "/")
	for _, seg := range parts {
		if seg == ".." {
			result.Error = fmt.Errorf("path traversal segment %q in local repository path", seg)
			return result
		}
	}
	repo := ""
	if len(parts) > 0 {
		repo = parts[len(parts)-1]
	}
	if !isSafeRepoSegment(repo) {
		result.Error = fmt.Errorf("unsafe local repository name: %q", repo)
		return result
	}
	result.Protocol = "file"
	result.Path = slashPath
	result.Repo = repo
	result.Provider = "local"
	result.IsValid = true
	return result
}

func isSafeRepoSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, "-") {
		return false
	}
	return !strings.ContainsAny(seg, `/\:`+"\x00\r\n<>\"|?*")
}

func isSafeHostOrUser(val string, allowAt bool) bool {
	if val == "" || strings.HasPrefix(val, "-") || strings.ContainsAny(val, " \t\r\n\x00/\\`'\"$;|&<>") {
		return false
	}
	if !allowAt && strings.ContainsRune(val, '@') {
		return false
	}
	return true
}

func isSCPStyleURL(input string) bool {
	at := strings.IndexByte(input, '@')
	colon := strings.IndexByte(input, ':')
	if at <= 0 || colon <= at+1 || colon+1 >= len(input) {
		return false
	}
	// Distinguish scp (git@host:owner/repo) from ssh://user@host:22/path (handled above) or host:22/path
	afterColon := input[colon+1:]
	if len(afterColon) > 0 && afterColon[0] >= '0' && afterColon[0] <= '9' {
		// Numeric port check before first slash
		slash := strings.IndexByte(afterColon, '/')
		if slash > 0 {
			allDigits := true
			for i := 0; i < slash; i++ {
				if afterColon[i] < '0' || afterColon[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return false
			}
		}
	}
	return true
}

// parseStandardURL parses standard URL formats (https, ssh, git, http)
func parseStandardURL(input string, result *GitURL) *GitURL {
	// Add protocol if missing for URL parsing
	parseURL := input
	if !strings.Contains(input, "://") {
		// Try to detect protocol
		if strings.HasPrefix(input, "git@") {
			// Already handled by SCP parser
		} else if strings.Contains(input, ":") {
			// Likely SSH without protocol, convert
			parts := strings.SplitN(input, ":", 2)
			if len(parts) == 2 {
				parseURL = "ssh://" + strings.ReplaceAll(parts[0], "@", "@") + "/" + parts[1]
			}
		} else {
			// Assume HTTPS
			parseURL = "https://" + input
		}
	}
	
	parsed, err := url.Parse(parseURL)
	if err != nil {
		result.Error = fmt.Errorf("failed to parse URL: %w", err)
		return result
	}
	
	result.Protocol = strings.ToLower(parsed.Scheme)
	switch result.Protocol {
	case "https", "http", "ssh", "git", "file":
	default:
		result.Error = fmt.Errorf("unsupported repository protocol: %s", result.Protocol)
		return result
	}
	if result.Protocol == "file" {
		if parsed.Host != "" {
			// Permit local Windows drive-letter URLs (`file://C:/path/to/repo`) while strictly
			// blocking all remote SMB/UNC hosts (`file://server/share`, `file://10.0.0.1/share`).
			if len(parsed.Host) == 2 &&
				((parsed.Host[0] >= 'a' && parsed.Host[0] <= 'z') || (parsed.Host[0] >= 'A' && parsed.Host[0] <= 'Z')) &&
				parsed.Host[1] == ':' &&
				strings.HasPrefix(parsed.Path, "/") {
				return parseLocalPathURL(parsed.Host+parsed.Path, result)
			}
			result.Error = fmt.Errorf("remote file:// host %q is blocked for security (UNC/NTLM protection)", parsed.Host)
			return result
		}
		if strings.HasPrefix(parsed.Path, "//") {
			result.Error = fmt.Errorf("UNC path in file:// URL is blocked for security")
			return result
		}
		return parseLocalPathURL(parsed.Path, result)
	}

	result.Host = parsed.Hostname()
	result.Port = parsed.Port()
	if !isSafeHostOrUser(result.Host, false) {
		result.Error = fmt.Errorf("invalid repository host: %q", result.Host)
		return result
	}

	// Parse user — reject userinfo tricks (e.g. empty username, embedded password/colon on ssh, or @ spoofing)
	if parsed.User != nil {
		result.User = parsed.User.Username()
		if result.User == "" || !isSafeHostOrUser(result.User, false) {
			result.Error = fmt.Errorf("invalid repository user: %q", result.User)
			return result
		}
		if _, hasPass := parsed.User.Password(); hasPass {
			result.Error = fmt.Errorf("embedded passwords in repository URLs are not allowed")
			return result
		}
	} else if result.Protocol == "ssh" || result.Protocol == "git" {
		result.User = "git"
	}

	// Parse path (normalize duplicate slashes cleanly and reject traversal segments)
	cleanPath := strings.TrimSuffix(parsed.Path, ".git")
	for strings.Contains(cleanPath, "//") {
		cleanPath = strings.ReplaceAll(cleanPath, "//", "/")
	}
	result.Path = cleanPath

	// Extract owner and repo cleanly (supports GitLab nested subgroups like group/sub/repo)
	if result.Path != "" && result.Path != "/" {
		trimmed := strings.Trim(result.Path, "/")
		parts := strings.Split(trimmed, "/")
		for _, seg := range parts {
			if seg == "." || seg == ".." {
				result.Error = fmt.Errorf("path traversal segment %q in repository URL", seg)
				return result
			}
		}
		if len(parts) >= 2 {
			result.Owner = parts[0]
			result.Repo = parts[len(parts)-1]
		} else if len(parts) == 1 {
			result.Owner = parts[0]
			result.Repo = ""
		}
	}
	if result.Repo != "" && !isSafeRepoSegment(result.Repo) {
		result.Error = fmt.Errorf("unsafe repository name: %q", result.Repo)
		return result
	}

	// Detect provider
	result.Provider = detectProvider(result.Host)

	result.IsValid = true
	return result
}

// parseSCPStyle parses SCP-style SSH URLs (user@host:path)
func parseSCPStyle(input string, result *GitURL) *GitURL {
	re := regexp.MustCompile(`^([^@/:]+)@([^:]+):(.+)$`)
	matches := re.FindStringSubmatch(input)

	if matches == nil {
		result.Error = fmt.Errorf("invalid SCP-style URL")
		return result
	}

	result.Protocol = "ssh"
	result.User = matches[1]
	result.Host = matches[2]
	if !isSafeHostOrUser(result.User, false) || !isSafeHostOrUser(result.Host, false) {
		result.Error = fmt.Errorf("unsafe SSH host or user")
		return result
	}
	result.Path = strings.TrimSuffix(strings.TrimPrefix(matches[3], "/"), ".git")

	// Extract owner and repo (supports nested subgroups cleanly; reject traversal segments)
	parts := strings.Split(strings.ReplaceAll(result.Path, "\\", "/"), "/")
	for _, seg := range parts {
		if seg == "." || seg == ".." {
			result.Error = fmt.Errorf("path traversal segment %q in SSH repository URL", seg)
			return result
		}
	}
	if len(parts) >= 2 {
		result.Owner = parts[0]
		result.Repo = parts[len(parts)-1]
	} else if len(parts) == 1 {
		result.Owner = parts[0]
		result.Repo = ""
	}
	if result.Repo != "" && !isSafeRepoSegment(result.Repo) {
		result.Error = fmt.Errorf("unsafe repository name: %q", result.Repo)
		return result
	}

	// Detect provider
	result.Provider = detectProvider(result.Host)

	result.IsValid = true
	return result
}

// detectProvider detects the Git provider from the exact hostname or trusted subdomains
// so lookalike attacker hosts such as "github.com.evil.invalid" never match trusted providers.
func detectProvider(host string) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	labels := strings.Split(host, ".")

	switch {
	case host == "github.com" || strings.HasSuffix(host, ".github.com"):
		return "github"
	case host == "gitlab.com" || strings.HasSuffix(host, ".gitlab.com") ||
		(len(labels) >= 2 && labels[0] == "gitlab" && labels[1] != "com" && labels[1] != "org" && labels[1] != "net"):
		return "gitlab"
	case host == "bitbucket.org" || strings.HasSuffix(host, ".bitbucket.org"):
		return "bitbucket"
	case host == "gitea.com" || strings.HasSuffix(host, ".gitea.com") ||
		(len(labels) >= 2 && (labels[0] == "gitea" || labels[0] == "gogs") && labels[1] != "com"):
		return "gitea"
	case host == "dev.azure.com" || host == "ssh.dev.azure.com" || strings.HasSuffix(host, ".visualstudio.com"):
		return "azure"
	case host == "sourceforge.net" || strings.HasSuffix(host, ".sourceforge.net"):
		return "sourceforge"
	default:
		return "custom"
	}
}

// GetCloneURL returns the appropriate clone URL for the protocol
func (g *GitURL) GetCloneURL() string {
	if !g.IsValid {
		return ""
	}
	
	cleanRel := strings.TrimPrefix(g.Path, "/")
	switch g.Protocol {
	case "https", "http":
		hostPort := g.Host
		if g.Port != "" {
			hostPort = g.Host + ":" + g.Port
		}
		return fmt.Sprintf("%s://%s/%s.git", g.Protocol, hostPort, cleanRel)
	case "ssh":
		user := g.User
		if user == "" {
			user = "git"
		}
		if g.Port != "" {
			return fmt.Sprintf("ssh://%s@%s:%s/%s.git", user, g.Host, g.Port, cleanRel)
		}
		return fmt.Sprintf("%s@%s:%s.git", user, g.Host, cleanRel)
	case "git":
		return fmt.Sprintf("git://%s/%s.git", g.Host, cleanRel)
	default:
		return g.Original
	}
}

// GetSSHHost returns the SSH host alias used in SSH config
func (g *GitURL) GetSSHHost() string {
	if !g.IsValid {
		return ""
	}
	return strings.ReplaceAll(g.Host, ".", "-")
}

// GetDomain returns the domain name
func (g *GitURL) GetDomain() string {
	return g.Host
}

// GetFullName returns the full repository name (owner/repo)
func (g *GitURL) GetFullName() string {
	if g.Owner == "" || g.Repo == "" {
		return ""
	}
	return g.Owner + "/" + g.Repo
}

// IsGitHub returns true if the URL is a GitHub repository
func (g *GitURL) IsGitHub() bool {
	return g.Provider == "github"
}

// IsGitLab returns true if the URL is a GitLab repository
func (g *GitURL) IsGitLab() bool {
	return g.Provider == "gitlab"
}

// IsSSH returns true if the URL uses SSH protocol
func (g *GitURL) IsSSH() bool {
	return g.Protocol == "ssh"
}

// IsHTTPS returns true if the URL uses HTTPS protocol
func (g *GitURL) IsHTTPS() bool {
	return g.Protocol == "https" || g.Protocol == "http"
}
