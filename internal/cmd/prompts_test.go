package cmd

import (
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
)

func TestFormatAccountPickerOptions_IncludesUsernameAndEmail(t *testing.T) {
	accounts := []models.Account{
		{Name: "work", Username: "alex-work", Email: "alex@acme-corp.dev", Provider: "github"},
		{Name: "personal", Username: "@alex-dev", Email: "alex@personal.dev", Provider: "github", IsDefault: true},
		{Name: "emailonly", Username: "", Email: "solo@example.com", Provider: "gitlab"},
	}

	opts := formatAccountPickerOptions(accounts)
	if len(opts) != 3 {
		t.Fatalf("expected 3 options, got %d", len(opts))
	}
	if !strings.Contains(opts[0], "@alex-work / alex@acme-corp.dev") || !strings.Contains(opts[0], "[github]") {
		t.Fatalf("unexpected work option format: %q", opts[0])
	}
	if strings.Contains(opts[1], "@@") || !strings.Contains(opts[1], "@alex-dev / alex@personal.dev") || !strings.Contains(opts[1], "[github · default]") {
		t.Fatalf("unexpected personal option format: %q", opts[1])
	}
	if strings.Contains(opts[2], "/") || !strings.Contains(opts[2], "solo@example.com") || !strings.Contains(opts[2], "[gitlab]") {
		t.Fatalf("unexpected email-only option format: %q", opts[2])
	}
}
