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
	}
	for _, raw := range blocked {
		res := ParseURL(raw)
		if res.IsValid {
			t.Errorf("expected dangerous/unsupported URL %q to be rejected, but got valid: %+v", raw, res)
		}
	}

	valid := ParseURL(`C:\Projects\DemoRepo`)
	if !valid.IsValid || valid.Protocol != "file" || valid.Repo != "DemoRepo" {
		t.Errorf("expected valid local Windows path, got: %+v", valid)
	}
}
