package git

import (
	"testing"
)

func TestParseURL_HTTPS(t *testing.T) {
	tests := []struct {
		input    string
		host     string
		owner    string
		repo     string
		provider string
		protocol string
	}{
		{"https://github.com/user/repo.git", "github.com", "user", "repo", "github", "https"},
		{"https://github.com/user/repo", "github.com", "user", "repo", "github", "https"},
		{"https://gitlab.com/org/project.git", "gitlab.com", "org", "project", "gitlab", "https"},
		{"https://bitbucket.org/team/repo.git", "bitbucket.org", "team", "repo", "bitbucket", "https"},
		{"http://github.com/user/repo.git", "github.com", "user", "repo", "github", "http"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := ParseURL(tt.input)
			if !result.IsValid {
				t.Fatalf("ParseURL(%q) is not valid: %v", tt.input, result.Error)
			}
			if result.Host != tt.host {
				t.Errorf("Host = %q, want %q", result.Host, tt.host)
			}
			if result.Owner != tt.owner {
				t.Errorf("Owner = %q, want %q", result.Owner, tt.owner)
			}
			if result.Repo != tt.repo {
				t.Errorf("Repo = %q, want %q", result.Repo, tt.repo)
			}
			if result.Provider != tt.provider {
				t.Errorf("Provider = %q, want %q", result.Provider, tt.provider)
			}
			if result.Protocol != tt.protocol {
				t.Errorf("Protocol = %q, want %q", result.Protocol, tt.protocol)
			}
		})
	}
}

func TestParseURL_SSH(t *testing.T) {
	tests := []struct {
		input    string
		host     string
		owner    string
		repo     string
		provider string
	}{
		{"git@github.com:user/repo.git", "github.com", "user", "repo", "github"},
		{"git@github.com:org/project.git", "github.com", "org", "project", "github"},
		{"git@gitlab.com:company/service.git", "gitlab.com", "company", "service", "gitlab"},
		{"git@bitbucket.org:team/repo.git", "bitbucket.org", "team", "repo", "bitbucket"},
		{"git@github.com:user/repo", "github.com", "user", "repo", "github"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := ParseURL(tt.input)
			if !result.IsValid {
				t.Fatalf("ParseURL(%q) is not valid: %v", tt.input, result.Error)
			}
			if result.Protocol != "ssh" {
				t.Errorf("Protocol = %q, want ssh", result.Protocol)
			}
			if result.Host != tt.host {
				t.Errorf("Host = %q, want %q", result.Host, tt.host)
			}
			if result.Owner != tt.owner {
				t.Errorf("Owner = %q, want %q", result.Owner, tt.owner)
			}
			if result.Repo != tt.repo {
				t.Errorf("Repo = %q, want %q", result.Repo, tt.repo)
			}
			if result.Provider != tt.provider {
				t.Errorf("Provider = %q, want %q", result.Provider, tt.provider)
			}
		})
	}
}

func TestParseURL_Empty(t *testing.T) {
	result := ParseURL("")
	if result.IsValid {
		t.Error("ParseURL('') should not be valid")
	}
}

func TestParseURL_BareHost(t *testing.T) {
	result := ParseURL("github.com/user/repo")
	if !result.IsValid {
		t.Fatalf("ParseURL() is not valid: %v", result.Error)
	}
	if result.Owner != "user" {
		t.Errorf("Owner = %q, want user", result.Owner)
	}
	if result.Repo != "repo" {
		t.Errorf("Repo = %q, want repo", result.Repo)
	}
}

func TestGitURL_GetFullName(t *testing.T) {
	result := ParseURL("https://github.com/myorg/myrepo.git")
	if result.GetFullName() != "myorg/myrepo" {
		t.Errorf("GetFullName() = %q, want myorg/myrepo", result.GetFullName())
	}
}

func TestGitURL_IsGitHub(t *testing.T) {
	gh := ParseURL("https://github.com/user/repo")
	if !gh.IsGitHub() {
		t.Error("IsGitHub() should be true for github.com")
	}

	gl := ParseURL("https://gitlab.com/user/repo")
	if gl.IsGitHub() {
		t.Error("IsGitHub() should be false for gitlab.com")
	}
}

func TestGitURL_IsSSH(t *testing.T) {
	ssh := ParseURL("git@github.com:user/repo.git")
	if !ssh.IsSSH() {
		t.Error("IsSSH() should be true for SSH URLs")
	}

	https := ParseURL("https://github.com/user/repo.git")
	if https.IsSSH() {
		t.Error("IsSSH() should be false for HTTPS URLs")
	}
}

func TestGitURL_IsHTTPS(t *testing.T) {
	https := ParseURL("https://github.com/user/repo.git")
	if !https.IsHTTPS() {
		t.Error("IsHTTPS() should be true for HTTPS URLs")
	}
}

func TestGitURL_GetDomain(t *testing.T) {
	result := ParseURL("git@github.com:user/repo.git")
	if result.GetDomain() != "github.com" {
		t.Errorf("GetDomain() = %q, want github.com", result.GetDomain())
	}
}

func TestDetectProvider(t *testing.T) {
	tests := []struct {
		host     string
		provider string
	}{
		{"github.com", "github"},
		{"gitlab.com", "gitlab"},
		{"bitbucket.org", "bitbucket"},
		{"gitea.example.com", "gitea"},
		{"dev.azure.com", "azure"},
		{"custom.server.org", "custom"},
	}

	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			result := detectProvider(tt.host)
			if result != tt.provider {
				t.Errorf("detectProvider(%q) = %q, want %q", tt.host, result, tt.provider)
			}
		})
	}
}

func TestParseURL_GitLabSubgroupsAndNonGitSCP(t *testing.T) {
	gl := ParseURL("https://gitlab.com/acme/platform/core/api-gateway.git")
	if !gl.IsValid || gl.Owner != "acme" || gl.Repo != "api-gateway" || gl.Provider != "gitlab" {
		t.Fatalf("unexpected GitLab subgroup parse: %+v", gl)
	}

	glSSH := ParseURL("git@gitlab.com:acme/platform/core/api-gateway.git")
	if !glSSH.IsValid || glSSH.Owner != "acme" || glSSH.Repo != "api-gateway" || glSSH.Provider != "gitlab" {
		t.Fatalf("unexpected GitLab SSH subgroup parse: %+v", glSSH)
	}

	scpCustomUser := ParseURL("deploy@git.company.com:team/service.git")
	if !scpCustomUser.IsValid || scpCustomUser.Protocol != "ssh" || scpCustomUser.User != "deploy" ||
		scpCustomUser.Host != "git.company.com" || scpCustomUser.Owner != "team" || scpCustomUser.Repo != "service" {
		t.Fatalf("unexpected non-git SCP parse: %+v", scpCustomUser)
	}
}

func TestParseURL_SecurityRejections(t *testing.T) {
	badInputs := []string{
		"ext::sh -c touch /tmp/pwned",
		"fd::1/2",
		"-u/tmp/evil",
		"https://github.com/user/repo\nX-Injected: true",
		"../0",
		"../secret-repo",
		"/tmp/../etc/repo",
		"git@github.com:../evil/repo.git",
		"git@github.com:org/../repo.git",
	}
	for _, raw := range badInputs {
		res := ParseURL(raw)
		if res.IsValid {
			t.Errorf("ParseURL(%q) unexpectedly succeeded: %+v", raw, res)
		}
	}
}
