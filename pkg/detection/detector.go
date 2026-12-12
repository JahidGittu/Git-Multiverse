package detection

import (
	"regexp"
	"sort"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/pkg/git"
)

// DetectionResult represents the result of account detection
type DetectionResult struct {
	Account         *models.Account
	Pattern         *models.Pattern
	Confidence      float64
	Provider        string
	RepositoryName  string
	MatchedCriteria []string
}

// Detector handles automatic account detection based on patterns
type Detector struct {
	patterns []models.Pattern
	accounts []models.Account
}

// NewDetector creates a new detector with patterns and accounts
func NewDetector(patterns []models.Pattern, accounts []models.Account) *Detector {
	// Sort patterns by priority (highest first)
	sort.Slice(patterns, func(i, j int) bool {
		return patterns[i].Priority > patterns[j].Priority
	})
	
	return &Detector{
		patterns: patterns,
		accounts: accounts,
	}
}

// Detect determines which account to use for a given Git URL
func (d *Detector) Detect(gitURL string) *DetectionResult {
	parsed := git.ParseURL(gitURL)
	if !parsed.IsValid {
		return &DetectionResult{
			Confidence: 0,
		}
	}
	
	// Build a map of account IDs to accounts for quick lookup
	accountMap := make(map[string]*models.Account)
	for i := range d.accounts {
		acc := &d.accounts[i]
		accountMap[acc.ID.String()] = acc
	}
	
	// Score each pattern
	type scoredPattern struct {
		pattern  *models.Pattern
		account  *models.Account
		score    float64
		matched  []string
	}
	
	var scores []scoredPattern
	
	for i := range d.patterns {
		pattern := &d.patterns[i]
		if !pattern.IsEnabled {
			continue
		}
		
		account, ok := accountMap[pattern.AccountID.String()]
		if !ok {
			continue
		}
		
		score, matched := d.matchPattern(pattern, parsed)
		if score > 0 {
			scores = append(scores, scoredPattern{
				pattern: pattern,
				account: account,
				score:   score * float64(pattern.Priority) / 10.0,
				matched: matched,
			})
		}
	}
	
	// Sort by score (highest first)
	sort.Slice(scores, func(i, j int) bool {
		return scores[i].score > scores[j].score
	})
	
	// Return the best match
	if len(scores) > 0 {
		best := scores[0]
		return &DetectionResult{
			Account:         best.account,
			Pattern:         best.pattern,
			Confidence:      best.score,
			Provider:        parsed.Provider,
			RepositoryName: parsed.Repo,
			MatchedCriteria: best.matched,
		}
	}
	
	// No match found, try to find a default account
	for _, account := range d.accounts {
		if account.IsDefault {
			return &DetectionResult{
				Account:         &account,
				Confidence:      0.5, // Lower confidence for default
				Provider:        parsed.Provider,
				RepositoryName: parsed.Repo,
				MatchedCriteria: []string{"default_account"},
			}
		}
	}
	
	return &DetectionResult{
		Confidence:      0,
		Provider:       parsed.Provider,
		RepositoryName: parsed.Repo,
	}
}

// matchPattern checks if a pattern matches the Git URL using proper specificity ordering:
// Path/Repo (1.0) > Org/Subgroup (0.95) > Regex (0.90) > Domain (0.80) > Email (0.70).
func (d *Detector) matchPattern(pattern *models.Pattern, parsed *git.GitURL) (float64, []string) {
	var score float64
	var matched []string

	switch pattern.PatternType {
	case models.PatternTypePath:
		if d.matchPath(pattern.Pattern, parsed) {
			score = 1.0
			matched = append(matched, "path:"+pattern.Pattern)
		}

	case models.PatternTypeOrg:
		if d.matchOrg(pattern.Pattern, parsed) {
			score = 0.95
			matched = append(matched, "org:"+pattern.Pattern)
		}

	case models.PatternTypeRegex, "url_regex":
		if d.matchRegex(pattern.Pattern, parsed) {
			score = 0.90
			matched = append(matched, "regex:"+pattern.Pattern)
		}

	case models.PatternTypeDomain:
		if d.matchDomain(pattern.Pattern, parsed) {
			score = 0.80
			matched = append(matched, "domain:"+pattern.Pattern)
		}

	case models.PatternTypeEmail:
		if d.matchEmail(pattern.Pattern, parsed) {
			score = 0.70
			matched = append(matched, "email:"+pattern.Pattern)
		}
	}

	return score, matched
}

func (d *Detector) matchEmail(pattern string, parsed *git.GitURL) bool {
	if parsed.Owner == "" || pattern == "" {
		return false
	}
	pat := strings.ToLower(strings.TrimSpace(pattern))
	owner := strings.ToLower(strings.TrimSpace(parsed.Owner))
	if at := strings.IndexByte(pat, '@'); at > 0 {
		local := pat[:at]
		domain := pat[at+1:]
		return local == owner || domain == strings.ToLower(parsed.Host)
	}
	return pat == owner
}

// matchDomain checks if the domain matches (including GitMultiverse SSH host aliases like github.com-work)
func (d *Detector) matchDomain(pattern string, parsed *git.GitURL) bool {
	host := strings.ToLower(parsed.Host)
	pattern = strings.ToLower(pattern)
	if pattern == "" || host == "" {
		return false
	}

	// Exact match
	if host == pattern {
		return true
	}

	// Subdomain match
	if strings.HasSuffix(host, "."+pattern) {
		return true
	}

	// Isolated SSH host alias match (e.g. github.com-work -> github.com)
	if strings.HasPrefix(host, pattern+"-") {
		return true
	}

	return false
}

// matchRegex checks if the URL matches a regex pattern
func (d *Detector) matchRegex(pattern string, parsed *git.GitURL) bool {
	// Try to compile the regex
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false
	}
	
	// Test against full URL
	if re.MatchString(parsed.Original) {
		return true
	}
	
	// Test against host
	if re.MatchString(parsed.Host) {
		return true
	}
	
	// Test against path
	if re.MatchString(parsed.Path) {
		return true
	}
	
	// Test against owner
	if re.MatchString(parsed.Owner) {
		return true
	}
	
	return false
}

// matchOrg checks if the organization (or GitLab subgroup) matches
func (d *Detector) matchOrg(pattern string, parsed *git.GitURL) bool {
	owner := strings.ToLower(parsed.Owner)
	pattern = strings.ToLower(pattern)

	// Candidate namespace segments (supports GitLab group/subgroup/repo)
	candidates := []string{owner}
	segments := strings.Split(strings.Trim(strings.ToLower(parsed.Path), "/"), "/")
	if len(segments) >= 2 {
		candidates = append(candidates, segments[:len(segments)-1]...)
		candidates = append(candidates, strings.Join(segments[:len(segments)-1], "/"))
	}

	matchesCandidate := func(target string) bool {
		if target == "" {
			return false
		}
		for _, c := range candidates {
			if c != "" && c == target {
				return true
			}
		}
		return false
	}

	if matchesCandidate(pattern) {
		return true
	}

	patterns := strings.Split(pattern, ",")
	for _, p := range patterns {
		if matchesCandidate(strings.TrimSpace(p)) {
			return true
		}
	}

	return false
}

// matchPath checks if the path matches cleanly at segment boundaries (owner/repo or owner/ prefix).
func (d *Detector) matchPath(pattern string, parsed *git.GitURL) bool {
	path := strings.ToLower(strings.Trim(strings.TrimPrefix(parsed.Path, "/"), "/"))
	pat := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimPrefix(pattern, "/"), "/"), ".git"))
	if pat == "" || path == "" {
		return false
	}
	return path == pat || strings.HasPrefix(path, pat+"/")
}

// DetectProvider detects the provider from a URL
func DetectProvider(gitURL string) string {
	parsed := git.ParseURL(gitURL)
	if !parsed.IsValid {
		return ""
	}
	return parsed.Provider
}
