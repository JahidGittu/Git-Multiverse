package git

import "testing"

func TestParseURL_SecurityBlocksExternalHelpersAndInjection(t *testing.T) {
	blocked := []string{
		"ext::sh -c id% /repo.git",
		"fd::17/repo.git",
		"https://github.com/org/repo.git\nevil",
		"--upload-pack=touch /tmp/pwn",
		"https://github.com/org/repo$(whoami).git",
		"ftp://example.com/org/repo.git",
		"file://evil.attacker.invalid/share/repo",
		`\\evil.attacker.invalid\share\repo`,
		"//evil.attacker.invalid/share/repo",
		"C:relative-repo",
		"https://user:secretpass@github.com/org/repo.git",
		"https://@github.com/org/repo.git",
		"https://github.com/org/../evil",
	}
	for _, raw := range blocked {
		res := ParseURL(raw)
		if res.IsValid {
			t.Errorf("expected dangerous/unsupported URL %q to be rejected, but got valid: %+v", raw, res)
		}
	}

	// Lookalike host spoofing must never match github/gitlab/bitbucket/azure
	spoofed := []string{
		"https://github.com.evil.invalid/org/repo.git",
		"https://gitlab.com.evil.invalid/org/repo.git",
		"https://bitbucket.org.evil.invalid/org/repo.git",
		"https://dev.azure.com.evil.invalid/org/repo.git",
	}
	for _, raw := range spoofed {
		res := ParseURL(raw)
		if !res.IsValid {
			t.Errorf("expected spoofed host URL %q to parse as custom host, got err: %v", raw, res.Error)
		} else if res.Provider != "custom" {
			t.Errorf("spoofed host %q misclassified as provider %q, want custom", raw, res.Provider)
		}
	}

	valid := ParseURL(`C:\Projects\DemoRepo`)
	if !valid.IsValid || valid.Protocol != "file" || valid.Repo != "DemoRepo" {
		t.Errorf("expected valid local Windows path, got: %+v", valid)
	}
	validFile := ParseURL("file:///tmp/my-repo.git")
	if !validFile.IsValid || validFile.Protocol != "file" || validFile.Repo != "my-repo" {
		t.Errorf("expected valid local file:// URL, got: %+v", validFile)
	}
}
