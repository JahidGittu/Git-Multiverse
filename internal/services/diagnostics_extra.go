package services

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RepoAuthTestResult reports whether non-interactive Git transport authentication works against origin.
type RepoAuthTestResult struct {
	Success       bool   `json:"success"`
	Protocol      string `json:"protocol"`
	RemoteURL     string `json:"remoteUrl"`
	AccountUsed   string `json:"accountUsed,omitempty"`
	IdentityEmail string `json:"identityEmail,omitempty"`
	DurationMs    int64  `json:"durationMs"`
	Message       string `json:"message"`
	RawDetail     string `json:"rawDetail,omitempty"`
}

// SupportBundleResult holds a PII-sanitized markdown/text diagnostic bundle safe to share in bug reports.
type SupportBundleResult struct {
	SummaryText  string `json:"summaryText"`
	CreatedAt    string `json:"createdAt"`
	AppVersion   string `json:"appVersion"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	GitVersion   string `json:"gitVersion"`
	ChecksPassed int    `json:"checksPassed"`
	ChecksWarn   int    `json:"checksWarn"`
	ChecksFail   int    `json:"checksFail"`
}

var (
	embeddedCredRegex = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^@\s/]+@`)
)

// TestRepoAuth executes a strictly non-interactive `git ls-remote --heads` probe against the repository's remote
// so users can verify push/fetch authentication in real time without pushing a commit.
func TestRepoAuth(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoPath string) (*RepoAuthTestResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cleanPath := strings.TrimSpace(repoPath)
	if cleanPath == "" {
		return nil, fmt.Errorf("select a repository first")
	}

	insp, err := InspectRepoConfig(db, ctx, userID, cleanPath)
	if err != nil {
		return nil, err
	}
	if !insp.IsGitRepo {
		return nil, fmt.Errorf("folder '%s' is not a Git repository", cleanPath)
	}
	if len(insp.Remotes) == 0 {
		return &RepoAuthTestResult{
			Success:       false,
			Protocol:      "none",
			AccountUsed:   insp.ActiveAccount,
			IdentityEmail: insp.EffectiveEmail,
			Message:       "No Git remote (origin) configured yet.",
		}, nil
	}

	target := insp.Remotes[0]
	for _, r := range insp.Remotes {
		if r.Name == "origin" {
			target = r
			break
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := HiddenCmdCtx(
		probeCtx,
		"git",
		"-C", cleanPath,
		"-c", "credential.interactive=never",
		"ls-remote", "--heads", target.Name,
	)
	env := append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
	)
	if target.Protocol == "ssh" && strings.TrimSpace(readGitConfigValue(cleanPath, "core.sshCommand")) == "" && os.Getenv("GIT_SSH_COMMAND") == "" {
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=8")
	}
	cmd.Env = env

	start := time.Now()
	outBytes, probeErr := cmd.CombinedOutput()
	elapsedMs := time.Since(start).Milliseconds()
	raw := sanitizeBundleText(strings.TrimSpace(string(outBytes)))

	res := &RepoAuthTestResult{
		Protocol:      target.Protocol,
		RemoteURL:     target.URL,
		AccountUsed:   insp.ActiveAccount,
		IdentityEmail: insp.EffectiveEmail,
		DurationMs:    elapsedMs,
		RawDetail:     raw,
	}

	if probeErr == nil {
		res.Success = true
		res.Message = fmt.Sprintf("Authentication succeeded (%s via %s in %d ms).", target.Name, strings.ToUpper(target.Protocol), elapsedMs)
		return res, nil
	}

	if probeCtx.Err() == context.DeadlineExceeded {
		res.Message = "Timed out after 10s reaching remote server."
		return res, nil
	}

	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "saml") || strings.Contains(lower, "sso"):
		res.Message = "Organization SAML SSO required: authorize this PAT or SSH key for the GitHub organization."
	case strings.Contains(lower, "resource not accessible by personal access token") || strings.Contains(lower, "not allowed to") || strings.Contains(lower, "403") || (strings.Contains(lower, "permission") && strings.Contains(lower, "denied")):
		res.Message = "403 Access Denied: active login token lacks repository scope or member permission on this remote."
	case strings.Contains(lower, "http basic: access denied") || strings.Contains(lower, "401") || strings.Contains(lower, "authentication failed") || strings.Contains(lower, "invalid username") || strings.Contains(lower, "logon failed"):
		res.Message = "Authentication failed: stored PAT/password is missing, invalid, or expired."
	case strings.Contains(lower, "publickey") || strings.Contains(lower, "host key verification"):
		res.Message = "SSH authentication rejected: OpenSSH could not validate your SSH key or host entry."
	case strings.Contains(lower, "could not resolve host"):
		res.Message = "Network error: unable to resolve remote hostname."
	default:
		res.Message = "Remote probe failed — check details below."
	}
	return res, nil
}

// BuildSupportBundle builds a PII-redacted diagnostic report covering system info,
// Config Doctor checks, and active repository config hierarchy (zero secrets included).
func BuildSupportBundle(db *gorm.DB, ctx context.Context, userID uuid.UUID, activeRepoPath, appVersion string) (*SupportBundleResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	gitVer := "not-installed"
	if out, err := HiddenCmd("git", "--version").Output(); err == nil {
		gitVer = strings.TrimSpace(string(out))
	}

	diags := RunDiagnostics(db, ctx)
	var pass, warn, fail int
	var sb strings.Builder
	sb.WriteString("# GitMultiverse Support Diagnostic Bundle (Redacted)\n")
	fmt.Fprintf(&sb, "Generated: %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&sb, "Version:   %s (%s/%s)\n", appVersion, runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&sb, "Go:        %s\n", runtime.Version())
	fmt.Fprintf(&sb, "Git:       %s\n\n", gitVer)

	sb.WriteString("## Environment Health Checks\n")
	for _, d := range diags {
		switch d.Status {
		case "pass":
			pass++
		case "warn":
			warn++
		case "fail":
			fail++
		}
		fmt.Fprintf(&sb, "- [%s] %s: %s\n", strings.ToUpper(d.Status), d.Name, sanitizeBundleText(d.Message))
	}

	if strings.TrimSpace(activeRepoPath) != "" {
		if insp, err := InspectRepoConfig(db, ctx, userID, activeRepoPath); err == nil {
			sb.WriteString("\n## Active Repository Snapshot\n")
			fmt.Fprintf(&sb, "Path:               %s\n", sanitizeBundleText(insp.RepoPath))
			fmt.Fprintf(&sb, "ActiveAccount:      %s\n", redactIdentityNameForBundle(insp.ActiveAccount))
			fmt.Fprintf(&sb, "MatchedAccount:     %s\n", redactIdentityNameForBundle(insp.MatchedAccount))
			fmt.Fprintf(&sb, "CredentialNamespace:%s\n", insp.EffectiveNamespace)
			fmt.Fprintf(&sb, "UseHttpPath:        %v\n", insp.UseHttpPath)
			fmt.Fprintf(&sb, "GlobalHookInstalled:%v\n", insp.GlobalHookInstalled)
			fmt.Fprintf(&sb, "CredentialHelpers:  %s\n", strings.Join(insp.CredentialHelpers, ", "))
			for _, r := range insp.Remotes {
				parsed := pkgGit.ParseURL(r.URL)
				fmt.Fprintf(&sb, "Remote[%s]: host=%s protocol=%s auth=%s expected=%s\n", r.Name, parsed.Host, r.Protocol, r.AuthMechanism, r.ExpectedAccount)
			}
			for _, iss := range insp.Issues {
				fmt.Fprintf(&sb, "Issue[%s]: %s — %s\n", iss.Severity, iss.ID, sanitizeBundleText(iss.Title))
			}
		}
	}

	return &SupportBundleResult{
		SummaryText:  sb.String(),
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
		AppVersion:   appVersion,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		GitVersion:   gitVer,
		ChecksPassed: pass,
		ChecksWarn:   warn,
		ChecksFail:   fail,
	}, nil
}

func redactIdentityNameForBundle(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	if len(s) <= 2 {
		return "***"
	}
	return s[:1] + "***" + s[len(s)-1:]
}

func sanitizeBundleText(input string) string {
	out := embeddedCredRegex.ReplaceAllString(input, "${1}<redacted>@")
	// Redact multi-line PEM blocks first
	out = pemBlockMultiLineRe.ReplaceAllString(out, "[REDACTED PRIVATE KEY]")
	// Reuse T1 secret scanner rules (tokens, JWTs, DB URIs, PEM headers, etc.)
	out = redactSecretsInline(out)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = strings.ReplaceAll(out, home, "~")
		out = strings.ReplaceAll(out, strings.ToLower(home), "~")
		slashHome := strings.ReplaceAll(home, "\\", "/")
		out = strings.ReplaceAll(out, slashHome, "~")
		out = strings.ReplaceAll(out, strings.ToLower(slashHome), "~")
	}
	return out
}

var pemBlockMultiLineRe = regexp.MustCompile(`(?s)-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----.*?-----END (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
