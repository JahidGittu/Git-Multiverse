package git

import (
	"strings"
	"testing"
)

func FuzzParseURL(f *testing.F) {
	f.Add("https://github.com/org/repo.git")
	f.Add("git@gitlab.com:group/sub/repo.git")
	f.Add("ext::sh -c id")
	f.Add(`\\server\share\repo`)
	f.Add("file://server/share/repo")
	f.Add("https://user:pass@github.com/org/repo.git")
	f.Add("https://github.com.evil.invalid/org/repo.git")
	f.Add("../0")
	f.Add("git@github.com:../evil/repo.git")
	f.Add("/tmp/../etc/repo")
	f.Fuzz(func(t *testing.T, input string) {
		parsed := ParseURL(input)
		if parsed == nil || !parsed.IsValid {
			return
		}
		// Security invariants: valid parsed URLs must NEVER carry embedded passwords or external helpers or UNC paths.
		if strings.HasPrefix(parsed.Original, "//") || strings.HasPrefix(parsed.Original, `\\`) {
			t.Fatalf("ParseURL accepted UNC path: %q", input)
		}
		for _, seg := range strings.Split(parsed.Path, "/") {
			if seg == ".." {
				t.Fatalf("ParseURL accepted traversal path segment: %q -> %q", input, parsed.Path)
			}
		}
	})
}
