package detection

import (
	"testing"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
)

func makeAccount(name, email, provider string, isDefault bool) models.Account {
	return models.Account{
		ID:        uuid.New(),
		Name:      name,
		Email:     email,
		Provider:  provider,
		IsDefault: isDefault,
	}
}

func makePattern(accountID uuid.UUID, pType, pattern string, priority int) models.Pattern {
	return models.Pattern{
		ID:          uuid.New(),
		AccountID:   accountID,
		PatternType: pType,
		Pattern:     pattern,
		Priority:    priority,
		IsEnabled:   true,
	}
}

func TestDetect_DomainMatch(t *testing.T) {
	work := makeAccount("work", "dev@company.com", "gitlab", false)
	personal := makeAccount("personal", "me@gmail.com", "github", false)

	patterns := []models.Pattern{
		makePattern(work.ID, "domain", "gitlab.company.com", 10),
		makePattern(personal.ID, "domain", "github.com", 5),
	}
	accounts := []models.Account{work, personal}

	d := NewDetector(patterns, accounts)
	result := d.Detect("https://gitlab.company.com/team/repo.git")

	if result.Account == nil {
		t.Fatal("expected a matched account")
	}
	if result.Account.Email != "dev@company.com" {
		t.Errorf("expected work account, got %s", result.Account.Email)
	}
	if result.Confidence <= 0 {
		t.Error("confidence should be > 0")
	}
}

func TestDetect_OrgMatch(t *testing.T) {
	work := makeAccount("work", "dev@company.com", "github", false)
	patterns := []models.Pattern{
		makePattern(work.ID, "org", "myorg", 8),
	}
	accounts := []models.Account{work}

	d := NewDetector(patterns, accounts)
	result := d.Detect("git@github.com:myorg/project.git")

	if result.Account == nil {
		t.Fatal("expected a matched account")
	}
	if result.Account.Name != "work" {
		t.Errorf("expected work account, got %s", result.Account.Name)
	}
}

func TestDetect_RegexMatch(t *testing.T) {
	corp := makeAccount("corp", "dev@corp.com", "gitlab", false)
	patterns := []models.Pattern{
		makePattern(corp.ID, "regex", "gitlab\\.corp\\.com", 10),
	}
	accounts := []models.Account{corp}

	d := NewDetector(patterns, accounts)
	result := d.Detect("https://gitlab.corp.com/team/service.git")

	if result.Account == nil {
		t.Fatal("expected a matched account")
	}
	if result.Account.Name != "corp" {
		t.Errorf("expected corp account, got %s", result.Account.Name)
	}
}

func TestDetect_DefaultFallback(t *testing.T) {
	personal := makeAccount("personal", "me@gmail.com", "github", true)
	accounts := []models.Account{personal}

	d := NewDetector(nil, accounts)
	result := d.Detect("https://github.com/random/repo.git")

	if result.Account == nil {
		t.Fatal("expected default account fallback")
	}
	if result.Account.Name != "personal" {
		t.Errorf("expected personal as default, got %s", result.Account.Name)
	}
	if result.Confidence != 0.5 {
		t.Errorf("default fallback confidence should be 0.5, got %f", result.Confidence)
	}
}

func TestDetect_NoMatch(t *testing.T) {
	work := makeAccount("work", "dev@company.com", "github", false)
	patterns := []models.Pattern{
		makePattern(work.ID, "domain", "specific-corp.com", 10),
	}
	accounts := []models.Account{work}

	d := NewDetector(patterns, accounts)
	result := d.Detect("https://github.com/other/repo.git")

	if result.Account != nil {
		t.Errorf("expected no match, got %s", result.Account.Name)
	}
	if result.Confidence != 0 {
		t.Errorf("confidence should be 0, got %f", result.Confidence)
	}
}

func TestDetect_InvalidURL(t *testing.T) {
	d := NewDetector(nil, nil)
	result := d.Detect("")
	if result.Account != nil {
		t.Error("empty URL should return nil account")
	}
	if result.Confidence != 0 {
		t.Error("empty URL should have 0 confidence")
	}
}

func TestDetect_DisabledPattern(t *testing.T) {
	work := makeAccount("work", "dev@company.com", "github", false)
	pattern := makePattern(work.ID, "domain", "github.com", 10)
	pattern.IsEnabled = false

	d := NewDetector([]models.Pattern{pattern}, []models.Account{work})
	result := d.Detect("https://github.com/user/repo.git")

	if result.Account != nil {
		t.Error("disabled pattern should not match")
	}
}

func TestDetect_PriorityOrdering(t *testing.T) {
	work := makeAccount("work", "work@corp.com", "github", false)
	personal := makeAccount("personal", "me@gmail.com", "github", false)

	patterns := []models.Pattern{
		makePattern(personal.ID, "domain", "github.com", 3),
		makePattern(work.ID, "domain", "github.com", 9),
	}
	accounts := []models.Account{work, personal}

	d := NewDetector(patterns, accounts)
	result := d.Detect("https://github.com/any/repo.git")

	if result.Account == nil {
		t.Fatal("expected a matched account")
	}
	if result.Account.Email != "work@corp.com" {
		t.Errorf("higher priority pattern should win, got %s", result.Account.Email)
	}
}

func TestDetectProvider(t *testing.T) {
	if DetectProvider("https://github.com/user/repo") != "github" {
		t.Error("expected github")
	}
	if DetectProvider("https://gitlab.com/user/repo") != "gitlab" {
		t.Error("expected gitlab")
	}
	if DetectProvider("") != "" {
		t.Error("empty URL should return empty string")
	}
}

func TestDetect_SSHHostAliasAndURLRegex(t *testing.T) {
	work := makeAccount("work", "work@company.com", "github", false)
	patterns := []models.Pattern{
		makePattern(work.ID, "domain", "github.com", 5),
		makePattern(work.ID, "url_regex", `internal\.corp\.net/team`, 9),
	}
	d := NewDetector(patterns, []models.Account{work})

	aliasRes := d.Detect("git@github.com-work:someone/repo.git")
	if aliasRes.Account == nil || aliasRes.Account.Name != "work" {
		t.Fatalf("expected SSH alias github.com-work to match domain pattern github.com, got %+v", aliasRes)
	}

	urlRegexRes := d.Detect("https://internal.corp.net/team/project.git")
	if urlRegexRes.Account == nil || urlRegexRes.Account.Name != "work" {
		t.Fatalf("expected url_regex pattern type to match, got %+v", urlRegexRes)
	}
}

func TestDetect_GitLabNestedSubgroup(t *testing.T) {
	gl := makeAccount("gl-team", "dev@corp.io", "gitlab", false)
	patterns := []models.Pattern{
		makePattern(gl.ID, "org", "platform", 8),
	}
	d := NewDetector(patterns, []models.Account{gl})

	res := d.Detect("https://gitlab.com/acme/platform/backend/service.git")
	if res.Account == nil || res.Account.Name != "gl-team" {
		t.Fatalf("expected subgroup org segment 'platform' to match gl-team, got %+v", res)
	}
}
