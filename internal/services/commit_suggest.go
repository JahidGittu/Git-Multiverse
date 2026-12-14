package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
)

const (
	maxSuggestDiffBytes   = 12 * 1024
	defaultSuggestTimeout = 60 * time.Second
)

// resolveSuggestTimeout reads GITM_LLM_TIMEOUT (duration like "30s" or integer seconds like "45"),
// defaulting to 60s so local Ollama cold-loads are not killed prematurely (P1-8).
func resolveSuggestTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv("GITM_LLM_TIMEOUT"))
	if raw == "" {
		return defaultSuggestTimeout
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return defaultSuggestTimeout
}

var (
	highEntropyAssignRe = regexp.MustCompile(`(?i)((?:secret|token|password|passwd|api[_-]?key|private[_-]?key|auth)\s*[:=]\s*["']?)([A-Za-z0-9+/_=-]{12,})(["']?)`)
	pemBeginLineRe      = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	pemEndLineRe        = regexp.MustCompile(`-----END (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	escapedJSONPEMRe    = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----(?:\\n|\\r\\n|[^"])*?-----END (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
)

func isLoopbackEndpointURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// CommitSuggestResult carries a drafted commit message and transparency metadata.
type CommitSuggestResult struct {
	Message             string   `json:"message"`
	Provider            string   `json:"provider"` // "ollama", "byok", "heuristic"
	RedactedDiffPreview string   `json:"redactedDiffPreview"`
	ChangedFiles        []string `json:"changedFiles"`
	FromUnstaged        bool     `json:"fromUnstaged,omitempty"`
	TimedOut            bool     `json:"timedOut,omitempty"`
}

// SuggestCommitMessage builds a strictly secret-scrubbed, token-capped staged diff summary
// (falling back to unstaged working-tree diff when nothing is staged) and drafts a commit message
// via local Ollama, optional BYOK API, or instant local heuristic with configurable GITM_LLM_TIMEOUT (default 60s).
func SuggestCommitMessage(ctx context.Context, repoDir string) (*CommitSuggestResult, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}

	namesOut, err := pkgGit.SafeReadOnly(root, "diff", "--cached", "--name-only").Output()
	if err != nil {
		return nil, fmt.Errorf("read staged files: %w", err)
	}
	var files []string
	for _, f := range strings.Split(strings.ReplaceAll(string(namesOut), "\r\n", "\n"), "\n") {
		f = strings.TrimSpace(f)
		if f != "" {
			files = append(files, filepath.ToSlash(f))
		}
	}
	fromUnstaged := false
	if len(files) == 0 {
		// P1-8: Fall back to unstaged working-tree diff when nothing is staged yet.
		wtNamesOut, wtErr := pkgGit.SafeReadOnly(root, "diff", "--name-only").Output()
		if wtErr == nil {
			for _, f := range strings.Split(strings.ReplaceAll(string(wtNamesOut), "\r\n", "\n"), "\n") {
				f = strings.TrimSpace(f)
				if f != "" {
					files = append(files, filepath.ToSlash(f))
				}
			}
		}
		if len(files) == 0 {
			return nil, fmt.Errorf("no staged or modified working-tree changes found to draft a commit message")
		}
		fromUnstaged = true
	}

	// Safety check MUST run before any diff is sent to a non-local BYOK LLM provider.
	hasSafetyFindings := false
	if safety, sErr := InspectRepoPreCommitSafety(root); sErr == nil && safety != nil {
		if len(safety.EnvFiles) > 0 || len(safety.SecretFindings) > 0 {
			hasSafetyFindings = true
		}
	}

	var rawDiff []byte
	if fromUnstaged {
		rawDiff, _ = pkgGit.SafeReadOnly(root, "diff", "--unified=2", "--no-color").Output()
	} else {
		rawDiff, _ = pkgGit.SafeReadOnly(root, "diff", "--cached", "--unified=2", "--no-color").Output()
	}
	redacted := RedactDiffForLLM(string(rawDiff), files)

	heuristicMsg := buildHeuristicCommitMessage(files, redacted)

	// Try Local Ollama OR user-configured BYOK
	ollamaURL := strings.TrimSpace(os.Getenv("GITM_OLLAMA_URL"))
	byokURL := strings.TrimSpace(os.Getenv("GITM_LLM_API_URL"))
	byokKey := strings.TrimSpace(os.Getenv("GITM_LLM_API_KEY"))

	if ollamaURL == "" && byokURL == "" {
		// Check if default local Ollama responds within fast local probe ONLY when opted in
		if strings.EqualFold(strings.TrimSpace(os.Getenv("GITM_ENABLE_LOCAL_OLLAMA")), "1") {
			ollamaURL = "http://127.0.0.1:11434/api/generate"
		}
	}

	if byokURL != "" && byokKey != "" {
		// If pre-commit safety flagged secrets/sensitive files, NEVER send anything to an external provider.
		if hasSafetyFindings && !isLoopbackEndpointURL(byokURL) {
			return &CommitSuggestResult{
				Message:             heuristicMsg,
				Provider:            "heuristic",
				RedactedDiffPreview: redacted,
				ChangedFiles:        files,
				FromUnstaged:        fromUnstaged,
			}, nil
		}
		finalPayload := redactSecretsInline(redacted)
		msg, timedOut, callErr := callOpenAICompatCommitLLM(ctx, byokURL, byokKey, strings.TrimSpace(os.Getenv("GITM_LLM_MODEL")), finalPayload)
		if callErr == nil && msg != "" {
			return &CommitSuggestResult{
				Message:             msg,
				Provider:            "byok",
				RedactedDiffPreview: redacted,
				ChangedFiles:        files,
				FromUnstaged:        fromUnstaged,
			}, nil
		}
		if timedOut {
			return &CommitSuggestResult{
				Message:             heuristicMsg,
				Provider:            "heuristic",
				RedactedDiffPreview: redacted,
				ChangedFiles:        files,
				FromUnstaged:        fromUnstaged,
				TimedOut:            true,
			}, nil
		}
	}

	if ollamaURL != "" {
		model := strings.TrimSpace(os.Getenv("GITM_OLLAMA_MODEL"))
		if model == "" {
			model = "qwen2.5-coder:3b"
		}
		msg, timedOut, callErr := callOllamaCommitLLM(ctx, ollamaURL, model, redactSecretsInline(redacted))
		if callErr == nil && msg != "" {
			return &CommitSuggestResult{
				Message:             msg,
				Provider:            "ollama",
				RedactedDiffPreview: redacted,
				ChangedFiles:        files,
				FromUnstaged:        fromUnstaged,
			}, nil
		}
		return &CommitSuggestResult{
			Message:             heuristicMsg,
			Provider:            "heuristic",
			RedactedDiffPreview: redacted,
			ChangedFiles:        files,
			FromUnstaged:        fromUnstaged,
			TimedOut:            timedOut,
		}, nil
	}

	return &CommitSuggestResult{
		Message:             heuristicMsg,
		Provider:            "heuristic",
		RedactedDiffPreview: redacted,
		ChangedFiles:        files,
		FromUnstaged:        fromUnstaged,
	}, nil
}

func redactSecretsInline(input string) string {
	clean := escapedJSONPEMRe.ReplaceAllString(input, "[REDACTED PRIVATE KEY]")
	for _, rule := range secretScanRules {
		clean = rule.re.ReplaceAllString(clean, "[REDACTED:"+rule.name+"]")
	}
	clean = highEntropyAssignRe.ReplaceAllString(clean, "${1}[REDACTED]${3}")
	return clean
}

// RedactDiffForLLM removes sensitive file hunks, statefully redacts multi-line and JSON-escaped
// PEM private key blocks, masks secret patterns/key assignments, and truncates cleanly.
func RedactDiffForLLM(rawDiff string, changedFiles []string) string {
	lines := strings.Split(strings.ReplaceAll(rawDiff, "\r\n", "\n"), "\n")
	var out strings.Builder
	skipFileHunks := false
	inPEMBlock := false
	for _, ln := range lines {
		if strings.HasPrefix(ln, "diff --git ") {
			skipFileHunks = false
			inPEMBlock = false
			// Parse target filename from "diff --git a/<path> b/<path>"
			fields := strings.Fields(ln)
			sensitiveHeader := false
			for _, f := range fields[2:] {
				cleanF := strings.TrimPrefix(strings.TrimPrefix(strings.Trim(f, `"`), "a/"), "b/")
				lowF := strings.ToLower(filepath.Base(cleanF))
				if isSensitiveEnvOrKeyPath(cleanF) && !strings.HasSuffix(lowF, ".gitm") && !strings.HasSuffix(lowF, ".sealed") {
					sensitiveHeader = true
					break
				}
			}
			if sensitiveHeader {
				skipFileHunks = true
				out.WriteString(ln + "\n[redacted sensitive file diff]\n")
				continue
			}
		}
		if skipFileHunks {
			continue
		}
		// Stateful multi-line PEM block redaction (handles diff prefixes like '+', '-', ' ')
		if !inPEMBlock && pemBeginLineRe.MatchString(ln) {
			if pemEndLineRe.MatchString(ln) {
				// Single-line (e.g. JSON-escaped) PEM block
				clean := redactSecretsInline(ln)
				out.WriteString(clean)
				out.WriteByte('\n')
				continue
			}
			inPEMBlock = true
			out.WriteString("[REDACTED PRIVATE KEY]\n")
			continue
		}
		if inPEMBlock {
			if pemEndLineRe.MatchString(ln) {
				inPEMBlock = false
			}
			continue
		}

		clean := redactSecretsInline(ln)
		if out.Len()+len(clean)+1 > maxSuggestDiffBytes {
			out.WriteString("\n[truncated diff at 12KB budget]\n")
			break
		}
		out.WriteString(clean)
		out.WriteByte('\n')
	}
	res := strings.TrimSpace(out.String())
	if res == "" && len(changedFiles) > 0 {
		return "Files: " + strings.Join(changedFiles, ", ")
	}
	return res
}

func buildHeuristicCommitMessage(files []string, _ string) string {
	if len(files) == 1 {
		base := filepath.Base(files[0])
		dir := filepath.Base(filepath.Dir(files[0]))
		verb := "update"
		low := strings.ToLower(base)
		switch {
		case strings.Contains(low, "_test.") || strings.Contains(low, ".test.") || strings.Contains(low, ".spec."):
			return fmt.Sprintf("test(%s): update %s", cleanScopeName(dir), base)
		case low == "readme.md" || strings.HasSuffix(low, ".md"):
			return fmt.Sprintf("docs: update %s", base)
		case strings.HasPrefix(low, ".env"):
			return fmt.Sprintf("chore(env): update %s", base)
		}
		return fmt.Sprintf("chore(%s): %s %s", cleanScopeName(dir), verb, base)
	}
	scopes := map[string]int{}
	hasTestOnly := true
	hasDocsOnly := true
	for _, f := range files {
		d := filepath.Base(filepath.Dir(f))
		if d == "." || d == "/" {
			d = "core"
		}
		scopes[d]++
		low := strings.ToLower(f)
		if !strings.Contains(low, "test") && !strings.Contains(low, "spec") {
			hasTestOnly = false
		}
		if !strings.HasSuffix(low, ".md") {
			hasDocsOnly = false
		}
	}
	topScope := "workspace"
	bestCnt := 0
	var scopeNames []string
	for k := range scopes {
		scopeNames = append(scopeNames, k)
	}
	sort.Strings(scopeNames)
	for _, k := range scopeNames {
		if scopes[k] > bestCnt {
			bestCnt = scopes[k]
			topScope = cleanScopeName(k)
		}
	}
	if hasDocsOnly {
		return fmt.Sprintf("docs: update %d markdown files", len(files))
	}
	if hasTestOnly {
		return fmt.Sprintf("test(%s): update %d test files", topScope, len(files))
	}
	return fmt.Sprintf("feat(%s): update %d files", topScope, len(files))
}

func cleanScopeName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "." || s == "/" {
		return "core"
	}
	return s
}

func callOllamaCommitLLM(ctx context.Context, endpoint, model, redactedDiff string) (string, bool, error) {
	timeout := resolveSuggestTimeout()
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	payload, _ := json.Marshal(map[string]interface{}{
		"model":  model,
		"stream": false,
		"prompt": "Write ONE concise Conventional Commit subject line (<=72 chars, no markdown quotes) summarizing this diff:\n\n" + redactedDiff,
	})
	req, err := http.NewRequestWithContext(tCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := NewSecureHTTPClient(timeout).Do(req)
	if err != nil {
		return "", tCtx.Err() != nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("ollama HTTP %d", resp.StatusCode)
	}
	var out struct {
		Response string `json:"response"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&out); err != nil {
		return "", false, err
	}
	return sanitizeSuggestedSubject(out.Response), false, nil
}

func callOpenAICompatCommitLLM(ctx context.Context, endpoint, apiKey, model, redactedDiff string) (string, bool, error) {
	if model == "" {
		model = "gpt-4o-mini"
	}
	timeout := resolveSuggestTimeout()
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	payload, _ := json.Marshal(map[string]interface{}{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "Return strictly ONE concise Git Conventional Commit subject line (max 72 chars), no quotes or explanation."},
			{"role": "user", "content": redactedDiff},
		},
		"max_tokens":  64,
		"temperature": 0.2,
	})
	req, err := http.NewRequestWithContext(tCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := NewSecureHTTPClient(timeout).Do(req)
	if err != nil {
		return "", tCtx.Err() != nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("llm HTTP %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", false, err
	}
	return sanitizeSuggestedSubject(out.Choices[0].Message.Content), false, nil
}

func sanitizeSuggestedSubject(raw string) string {
	ln := strings.Split(strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n"), "\n")[0]
	ln = strings.Trim(strings.TrimSpace(ln), "`\"'")
	if len(ln) > 72 {
		ln = strings.TrimSpace(ln[:72])
	}
	return ln
}
