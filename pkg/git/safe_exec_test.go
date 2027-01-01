package git

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildSafeArgs_StripsControlCharsAndLeadingDash(t *testing.T) {
	args := buildSafeArgs("-evil-repo\r\n\x00", true, []string{"status"})
	joined := strings.Join(args, " ")
	if strings.ContainsAny(joined, "\r\n\x00") {
		t.Fatalf("expected control chars stripped from safe git args, got %q", joined)
	}
	foundCleanC := false
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-C" {
			foundCleanC = true
			if strings.HasPrefix(args[i+1], "-") {
				t.Fatalf("expected -C target prefixed away from leading '-', got %q", args[i+1])
			}
			wantPrefix := "." + string(filepath.Separator)
			if !strings.HasPrefix(args[i+1], wantPrefix) {
				t.Fatalf("expected safe prefix %q on dash dir, got %q", wantPrefix, args[i+1])
			}
		}
	}
	if !foundCleanC {
		t.Fatalf("expected -C flag in built args: %+v", args)
	}
}
