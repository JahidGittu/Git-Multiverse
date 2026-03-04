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

// ParseURL parses a Git URL and extracts all components
func ParseURL(input string) *GitURL {
	// Trim whitespace
	input = strings.TrimSpace(input)
	
	result := &GitURL{
		Original: input,
		IsValid: false,
	}
	
	if input == "" {
		result.Error = fmt.Errorf("empty URL")
		return result
	}
	
	// Try parsing as SCP-style SSH URL (git@host:path)
	if strings.HasPrefix(input, "git@") {
		return parseSCPStyle(input, result)
	}
	
	// Try parsing as standard URL
	return parseStandardURL(input, result)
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
	
	result.Protocol = parsed.Scheme
	result.Host = parsed.Hostname()
	result.Port = parsed.Port()
	
	// Parse user
	if parsed.User != nil {
		result.User = parsed.User.Username()
	} else if result.Protocol == "ssh" || result.Protocol == "git" {
		result.User = "git"
	}
	
	// Parse path
	result.Path = strings.TrimSuffix(parsed.Path, ".git")
	
	// Extract owner and repo
	if result.Path != "" && result.Path != "/" {
		parts := strings.Split(strings.TrimPrefix(result.Path, "/"), "/")
		if len(parts) >= 2 {
			result.Owner = parts[0]
			result.Repo = parts[1]
		} else if len(parts) == 1 {
			result.Owner = parts[0]
			result.Repo = ""
		}
	}
	
	// Detect provider
	result.Provider = detectProvider(result.Host)
	
	result.IsValid = true
	return result
}

// parseSCPStyle parses SCP-style SSH URLs (git@host:path)
func parseSCPStyle(input string, result *GitURL) *GitURL {
	// Pattern: git@host:path
	re := regexp.MustCompile(`^git@([^:]+):(.+)$`)
	matches := re.FindStringSubmatch(input)
	
	if matches == nil {
		result.Error = fmt.Errorf("invalid SCP-style URL")
		return result
	}
	
	result.Protocol = "ssh"
	result.Host = matches[1]
	result.User = "git"
	result.Path = strings.TrimSuffix(matches[2], ".git")
	
	// Extract owner and repo
	parts := strings.Split(result.Path, "/")
	if len(parts) >= 2 {
		result.Owner = parts[0]
		result.Repo = parts[1]
	} else if len(parts) == 1 {
		result.Owner = parts[0]
		result.Repo = ""
	}
	
	// Detect provider
	result.Provider = detectProvider(result.Host)
	
	result.IsValid = true
	return result
}

// detectProvider detects the Git provider from the hostname
func detectProvider(host string) string {
	host = strings.ToLower(host)
	
	switch {
	case strings.Contains(host, "github.com"):
		return "github"
	case strings.Contains(host, "gitlab"):
		return "gitlab"
	case strings.Contains(host, "bitbucket"):
		return "bitbucket"
	case strings.Contains(host, "gitea") || strings.Contains(host, "gogs"):
		return "gitea"
	case strings.Contains(host, "azure"):
		return "azure"
	case strings.Contains(host, "devops"):
		return "azure"
	case strings.Contains(host, "sourceforge"):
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
	
	switch g.Protocol {
	case "https", "http":
		return fmt.Sprintf("https://%s/%s.git", g.Host, g.Path)
	case "ssh":
		if g.User != "" {
			return fmt.Sprintf("git@%s:%s.git", g.Host, g.Path)
		}
		return fmt.Sprintf("ssh://git@%s/%s.git", g.Host, g.Path)
	case "git":
		return fmt.Sprintf("git://%s/%s.git", g.Host, g.Path)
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
