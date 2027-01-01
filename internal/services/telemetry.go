package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/google/uuid"
)

const (
	telemetryConfigFile   = "telemetry_config.json"
	telemetryQueueFile    = "telemetry_queue.json"
	maxTelemetryQueueSize = 100
	maxTelemetryBatchSize = 20
	maxTelemetryCrumbs    = 25
	telemetryHTTPTimeout  = 4 * time.Second
	telemetryCLITimeout   = 1500 * time.Millisecond
)

var (
	telemetryMu           sync.Mutex
	telemetryEmailRegex   = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	telemetryWinUserRe    = regexp.MustCompile(`(?i)[A-Za-z]:\\Users\\[^\\\s"'/]+`)
	telemetryWinSlashRe   = regexp.MustCompile(`(?i)[A-Za-z]:/Users/[^/\s"'\\]+`)
	telemetryUnixUserRe   = regexp.MustCompile(`/(?:home|Users)/[^/\s"':]+`)
	telemetryAuthHeaderRe = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*(?:bearer|basic|token)\s+)[^\s"']+`)
	telemetryHTTPClient   = &http.Client{Timeout: telemetryHTTPTimeout}

	recentTelemetryRing   []TelemetryPayloadEvent
	recentTelemetryRingMu sync.Mutex
)

// TelemetryConfig controls opt-in, privacy-redacted bug and crash reporting to a configured backend collector.
type TelemetryConfig struct {
	Enabled            bool       `json:"enabled"`
	Endpoint           string     `json:"endpoint"`
	APIKey             string     `json:"apiKey,omitempty"`
	ClearAPIKey        bool       `json:"clearApiKey,omitempty"`
	InstallID          string     `json:"installId"`
	Environment        string     `json:"environment"`
	CaptureCLI         bool       `json:"captureCli"`
	CaptureDesktop     bool       `json:"captureDesktop"`
	CapturePanics      bool       `json:"capturePanics"`
	CaptureBreadcrumbs bool       `json:"captureBreadcrumbs"`
	LastUploadAt       *time.Time `json:"lastUploadAt,omitempty"`
	LastUploadError    string     `json:"lastUploadError,omitempty"`
	UpdatedAt          time.Time  `json:"updatedAt,omitempty"`
}

// TelemetryPublicStatus summarizes non-sensitive CLI-safe telemetry state without touching stored secrets.
type TelemetryPublicStatus struct {
	Enabled            bool       `json:"enabled"`
	Endpoint           string     `json:"endpoint"`
	InstallID          string     `json:"installId"`
	Environment        string     `json:"environment"`
	CaptureCLI         bool       `json:"captureCli"`
	CaptureDesktop     bool       `json:"captureDesktop"`
	CapturePanics      bool       `json:"capturePanics"`
	CaptureBreadcrumbs bool       `json:"captureBreadcrumbs"`
	QueuedCount        int        `json:"queuedCount"`
	RecentCount        int        `json:"recentCount"`
	LastUploadAt       *time.Time `json:"lastUploadAt,omitempty"`
	LastUploadError    string     `json:"lastUploadError,omitempty"`
	PrivacyNotice      string     `json:"privacyNotice"`
}

// TelemetrySettingsView is returned to UI callers with secrets masked and live queue stats attached.
type TelemetrySettingsView struct {
	Enabled            bool       `json:"enabled"`
	Endpoint           string     `json:"endpoint"`
	HasAPIKey          bool       `json:"hasApiKey"`
	APIKeyMasked       string     `json:"apiKeyMasked,omitempty"`
	InstallID          string     `json:"installId"`
	Environment        string     `json:"environment"`
	CaptureCLI         bool       `json:"captureCli"`
	CaptureDesktop     bool       `json:"captureDesktop"`
	CapturePanics      bool       `json:"capturePanics"`
	CaptureBreadcrumbs bool       `json:"captureBreadcrumbs"`
	QueuedCount        int        `json:"queuedCount"`
	RecentCount        int        `json:"recentCount"`
	LastUploadAt       *time.Time `json:"lastUploadAt,omitempty"`
	LastUploadError    string     `json:"lastUploadError,omitempty"`
	PrivacyNotice      string     `json:"privacyNotice"`
}

// TelemetryBreadcrumb represents one structural navigation/click/RPC action leading up to an error
// without ever holding text inputs, secrets, emails, or user paths.
type TelemetryBreadcrumb struct {
	At       string `json:"at"`
	Category string `json:"category"` // ui.click | ui.nav | ui.modal | ui.toast | rpc.ok | rpc.err | rpc.slow | setup
	Target   string `json:"target"`
	Detail   string `json:"detail,omitempty"`
}

// TelemetryPayloadEvent is the wire-safe, redacted bug/crash report payload emitted by clients
// and ingested by the enterprise backend collector.
type TelemetryPayloadEvent struct {
	EventID       string                `json:"event_id"`
	InstallID     string                `json:"install_id"`
	AppVersion    string                `json:"app_version"`
	OS            string                `json:"os"`
	Arch          string                `json:"arch"`
	Surface       string                `json:"surface"` // cli | desktop | installer | backend
	Severity      string                `json:"severity"`
	CommandOrView string                `json:"command_or_view"`
	ErrorCode     string                `json:"error_code"`
	Fingerprint   string                `json:"fingerprint"`
	Message       string                `json:"message"`
	StackTrace    string                `json:"stack_trace,omitempty"`
	Breadcrumbs   []TelemetryBreadcrumb `json:"breadcrumbs,omitempty"`
	Context       map[string]string     `json:"context,omitempty"`
	OccurredAt    time.Time             `json:"occurred_at"`
}

// TelemetryBatchRequest is posted to /api/v1/telemetry/report.
type TelemetryBatchRequest struct {
	SchemaVersion int                     `json:"schema_version"`
	Events        []TelemetryPayloadEvent `json:"events"`
}

// TelemetryFlushResult summarizes a client queue upload attempt.
type TelemetryFlushResult struct {
	SentCount      int    `json:"sentCount"`
	RemainingCount int    `json:"remainingCount"`
	Endpoint       string `json:"endpoint"`
	Message        string `json:"message"`
}

func defaultTelemetryConfig() TelemetryConfig {
	return TelemetryConfig{
		Enabled:            false,
		Endpoint:           "",
		Environment:        "production",
		CaptureCLI:         true,
		CaptureDesktop:     true,
		CapturePanics:      true,
		CaptureBreadcrumbs: true,
	}
}

func applyTelemetryEnvOverrides(cfg *TelemetryConfig) {
	if cfg == nil {
		return
	}
	if ep := strings.TrimSpace(os.Getenv("GITM_TELEMETRY_ENDPOINT")); ep != "" {
		cfg.Endpoint = strings.TrimRight(ep, "/")
	}
	if key := strings.TrimSpace(os.Getenv("GITM_TELEMETRY_API_KEY")); key != "" {
		cfg.APIKey = key
	}
	if env := strings.TrimSpace(os.Getenv("GITM_TELEMETRY_ENV")); env != "" {
		cfg.Environment = env
	}
	if rawEnabled, ok := os.LookupEnv("GITM_TELEMETRY_ENABLED"); ok {
		switch strings.ToLower(strings.TrimSpace(rawEnabled)) {
		case "1", "true", "yes", "on":
			cfg.Enabled = true
		case "0", "false", "no", "off":
			cfg.Enabled = false
		}
	}
}

// LoadTelemetryConfig reads telemetry preferences without creating directories or files on disk (P1-3 safe).
func LoadTelemetryConfig() TelemetryConfig {
	cfg := defaultTelemetryConfig()
	path := filepath.Join(config.Dir(), telemetryConfigFile)
	if data, err := os.ReadFile(path); err == nil {
		var saved TelemetryConfig
		if json.Unmarshal(data, &saved) == nil {
			// Default CaptureBreadcrumbs true for existing configs created prior to field introduction
			hasBreadcrumbsField := bytes.Contains(data, []byte(`"captureBreadcrumbs"`))
			cfg = saved
			if !hasBreadcrumbsField {
				cfg.CaptureBreadcrumbs = true
			}
		}
	}
	if strings.TrimSpace(cfg.Environment) == "" {
		cfg.Environment = "production"
	}
	applyTelemetryEnvOverrides(&cfg)
	return cfg
}

// ValidateTelemetryEndpoint ensures only valid HTTP/HTTPS collector URLs are stored or dialed.
func ValidateTelemetryEndpoint(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid telemetry endpoint URL: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("telemetry endpoint must use https:// or http:// (got %q)", u.Scheme)
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", errors.New("telemetry endpoint host is required")
	}
	if u.User != nil {
		return "", errors.New("telemetry endpoint URL must not embed credentials")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// SaveTelemetryConfig persists opt-in telemetry preferences atomically inside the user config directory.
func SaveTelemetryConfig(input TelemetryConfig) (TelemetryConfig, error) {
	telemetryMu.Lock()
	defer telemetryMu.Unlock()

	existing := LoadTelemetryConfig()
	cleanEndpoint, err := ValidateTelemetryEndpoint(input.Endpoint)
	if err != nil {
		return existing, err
	}
	if strings.TrimSpace(input.InstallID) == "" {
		if existing.InstallID != "" {
			input.InstallID = existing.InstallID
		} else {
			input.InstallID = uuid.NewString()
		}
	}
	if strings.TrimSpace(input.Environment) == "" {
		input.Environment = "production"
	}
	if input.ClearAPIKey {
		input.APIKey = ""
		input.ClearAPIKey = false
	} else if input.APIKey == "" && existing.APIKey != "" {
		input.APIKey = existing.APIKey
	}
	input.Endpoint = cleanEndpoint
	input.UpdatedAt = time.Now().UTC()

	dir := config.Dir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return existing, fmt.Errorf("create config directory: %w", err)
	}
	data, err := json.MarshalIndent(input, "", "  ")
	if err != nil {
		return existing, err
	}
	if err := writePrivateFileAtomic(filepath.Join(dir, telemetryConfigFile), data); err != nil {
		return existing, err
	}
	return input, nil
}

// GetTelemetryPublicStatus returns non-secret telemetry status safe for CLI stdout/JSON output.
func GetTelemetryPublicStatus() TelemetryPublicStatus {
	cfg := LoadTelemetryConfig()
	queue := ListTelemetryQueue()
	recentTelemetryRingMu.Lock()
	recLen := len(recentTelemetryRing)
	recentTelemetryRingMu.Unlock()
	return TelemetryPublicStatus{
		Enabled:            cfg.Enabled,
		Endpoint:           cfg.Endpoint,
		InstallID:          cfg.InstallID,
		Environment:        cfg.Environment,
		CaptureCLI:         cfg.CaptureCLI,
		CaptureDesktop:     cfg.CaptureDesktop,
		CapturePanics:      cfg.CapturePanics,
		CaptureBreadcrumbs: cfg.CaptureBreadcrumbs,
		QueuedCount:        len(queue),
		RecentCount:        recLen,
		LastUploadAt:       cfg.LastUploadAt,
		LastUploadError:    cfg.LastUploadError,
		PrivacyNotice:      "Strictly opt-in. Tokens, .env secrets, emails, usernames, input values, and home folder paths are scrubbed before spooling or sending.",
	}
}

// GetTelemetrySettingsView returns safe UI-ready settings without exposing the raw API key.
func GetTelemetrySettingsView() TelemetrySettingsView {
	cfg := LoadTelemetryConfig()
	queue := ListTelemetryQueue()
	recentTelemetryRingMu.Lock()
	recLen := len(recentTelemetryRing)
	recentTelemetryRingMu.Unlock()
	masked := ""
	if cfg.APIKey != "" {
		masked = MaskPAT(cfg.APIKey)
	}
	return TelemetrySettingsView{
		Enabled:            cfg.Enabled,
		Endpoint:           cfg.Endpoint,
		HasAPIKey:          cfg.APIKey != "",
		APIKeyMasked:       masked,
		InstallID:          cfg.InstallID,
		Environment:        cfg.Environment,
		CaptureCLI:         cfg.CaptureCLI,
		CaptureDesktop:     cfg.CaptureDesktop,
		CapturePanics:      cfg.CapturePanics,
		CaptureBreadcrumbs: cfg.CaptureBreadcrumbs,
		QueuedCount:        len(queue),
		RecentCount:        recLen,
		LastUploadAt:       cfg.LastUploadAt,
		LastUploadError:    cfg.LastUploadError,
		PrivacyNotice:      "Strictly opt-in. Tokens, .env secrets, emails, usernames, input values, and home folder paths are scrubbed before spooling or sending.",
	}
}

// SanitizeTelemetryText strips tokens, PATs, PEM blocks, Authorization headers, emails,
// embedded URL credentials, and local OS usernames/home directories from diagnostic text.
func SanitizeTelemetryText(input string, maxLen int) string {
	if strings.TrimSpace(input) == "" {
		return ""
	}
	out := sanitizeBundleText(input)
	out = telemetryAuthHeaderRe.ReplaceAllString(out, "${1}[REDACTED]")
	out = telemetryEmailRegex.ReplaceAllString(out, "[REDACTED_EMAIL]")
	out = telemetryWinUserRe.ReplaceAllString(out, `C:\Users\[REDACTED]`)
	out = telemetryWinSlashRe.ReplaceAllString(out, "C:/Users/[REDACTED]")
	out = telemetryUnixUserRe.ReplaceAllString(out, "/home/[REDACTED]")
	out = strings.TrimSpace(out)
	if maxLen > 0 && len(out) > maxLen {
		out = out[:maxLen] + "...[truncated]"
	}
	return out
}

// NormalizeErrorCode maps raw runtime messages into clean grouped enterprise triage buckets.
func NormalizeErrorCode(explicitCode, message string) string {
	c := strings.ToUpper(strings.TrimSpace(explicitCode))
	if c != "" {
		if len(c) > 64 {
			c = c[:64]
		}
		return c
	}
	low := strings.ToLower(message)
	switch {
	case strings.Contains(low, "cannot read properties of null"), strings.Contains(low, "cannot read property"), strings.Contains(low, "is not a function"):
		return "UI_NULL_REF"
	case strings.Contains(low, "panic"):
		return "RUNTIME_PANIC"
	case strings.Contains(low, "403") || strings.Contains(low, "permission denied") || strings.Contains(low, "access denied"):
		return "AUTH_403_FORBIDDEN"
	case strings.Contains(low, "401") || strings.Contains(low, "bad credentials") || strings.Contains(low, "authentication failed"):
		return "AUTH_401_UNAUTHORIZED"
	case strings.Contains(low, "dpapi") || strings.Contains(low, ".master_key"):
		return "VAULT_MASTER_KEY"
	case strings.Contains(low, "database is locked") || strings.Contains(low, "sqlite"):
		return "SQLITE_STORAGE"
	case strings.Contains(low, "publickey") || strings.Contains(low, "ssh"):
		return "SSH_TRANSPORT"
	case strings.Contains(low, "could not resolve host") || strings.Contains(low, "connection refused") || strings.Contains(low, "timed out"):
		return "NETWORK_ERROR"
	case strings.Contains(low, "exit status") || strings.Contains(low, "git"):
		return "GIT_SUBPROCESS"
	case strings.Contains(low, "slow") || strings.Contains(low, "hung"):
		return "UX_SLOW_RPC"
	case strings.Contains(low, "rpc"):
		return "RPC_ERROR"
	default:
		return "APP_ERROR"
	}
}

// ComputeTelemetryFingerprint computes a stable SHA-256 bug grouping key across installs.
func ComputeTelemetryFingerprint(surface, commandOrView, errorCode, sanitizedMessage string) string {
	summary := sanitizedMessage
	if len(summary) > 160 {
		summary = summary[:160]
	}
	raw := strings.ToLower(strings.TrimSpace(surface)) + "|" +
		strings.ToLower(strings.TrimSpace(commandOrView)) + "|" +
		strings.ToUpper(strings.TrimSpace(errorCode)) + "|" +
		strings.TrimSpace(summary)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

// SanitizeTelemetryEvent normalizes and strips all PII/secrets from a telemetry event.
func SanitizeTelemetryEvent(ev *TelemetryPayloadEvent) {
	if ev == nil {
		return
	}
	if strings.TrimSpace(ev.EventID) == "" {
		ev.EventID = uuid.NewString()
	} else if len(ev.EventID) > 64 {
		ev.EventID = ev.EventID[:64]
	}
	if len(ev.InstallID) > 64 {
		ev.InstallID = ev.InstallID[:64]
	}
	ev.AppVersion = SanitizeTelemetryText(ev.AppVersion, 32)
	if ev.OS == "" {
		ev.OS = runtime.GOOS
	} else {
		ev.OS = SanitizeTelemetryText(ev.OS, 32)
	}
	if ev.Arch == "" {
		ev.Arch = runtime.GOARCH
	} else {
		ev.Arch = SanitizeTelemetryText(ev.Arch, 32)
	}
	switch strings.ToLower(strings.TrimSpace(ev.Surface)) {
	case "cli", "desktop", "installer", "backend":
		ev.Surface = strings.ToLower(strings.TrimSpace(ev.Surface))
	default:
		ev.Surface = "cli"
	}
	switch strings.ToLower(strings.TrimSpace(ev.Severity)) {
	case "panic", "warning", "error":
		ev.Severity = strings.ToLower(strings.TrimSpace(ev.Severity))
	default:
		ev.Severity = "error"
	}
	ev.CommandOrView = SanitizeTelemetryText(ev.CommandOrView, 128)
	if ev.CommandOrView == "" {
		ev.CommandOrView = "unknown"
	}
	ev.Message = SanitizeTelemetryText(ev.Message, 1024)
	if ev.Message == "" {
		ev.Message = "unspecified error"
	}
	ev.ErrorCode = NormalizeErrorCode(ev.ErrorCode, ev.Message)
	ev.StackTrace = SanitizeTelemetryText(ev.StackTrace, 4096)
	ev.Fingerprint = ComputeTelemetryFingerprint(ev.Surface, ev.CommandOrView, ev.ErrorCode, ev.Message)

	if len(ev.Breadcrumbs) > 0 {
		start := 0
		if len(ev.Breadcrumbs) > maxTelemetryCrumbs {
			start = len(ev.Breadcrumbs) - maxTelemetryCrumbs
		}
		trimmed := ev.Breadcrumbs[start:]
		cleanCrumbs := make([]TelemetryBreadcrumb, 0, len(trimmed))
		for _, bc := range trimmed {
			cat := SanitizeTelemetryText(bc.Category, 32)
			tgt := SanitizeTelemetryText(bc.Target, 96)
			if cat == "" && tgt == "" {
				continue
			}
			cleanCrumbs = append(cleanCrumbs, TelemetryBreadcrumb{
				At:       SanitizeTelemetryText(bc.At, 40),
				Category: cat,
				Target:   tgt,
				Detail:   SanitizeTelemetryText(bc.Detail, 128),
			})
		}
		ev.Breadcrumbs = cleanCrumbs
	}

	if len(ev.Context) > 0 {
		cleanCtx := make(map[string]string, len(ev.Context))
		for k, v := range ev.Context {
			ck := SanitizeTelemetryText(k, 48)
			lowK := strings.ToLower(ck)
			if strings.Contains(lowK, "token") || strings.Contains(lowK, "secret") || strings.Contains(lowK, "password") || strings.Contains(lowK, "key") && !strings.Contains(lowK, "hotkey") {
				cleanCtx[ck] = "[REDACTED]"
				continue
			}
			cleanCtx[ck] = SanitizeTelemetryText(v, 256)
		}
		ev.Context = cleanCtx
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = time.Now().UTC()
	}
}

func appendRecentInMemoryTelemetry(ev TelemetryPayloadEvent) {
	recentTelemetryRingMu.Lock()
	defer recentTelemetryRingMu.Unlock()
	recentTelemetryRing = append(recentTelemetryRing, ev)
	if len(recentTelemetryRing) > 25 {
		recentTelemetryRing = recentTelemetryRing[len(recentTelemetryRing)-25:]
	}
}

// ListRecentInMemoryErrors returns recent sanitized errors seen during this process lifetime.
func ListRecentInMemoryErrors() []TelemetryPayloadEvent {
	recentTelemetryRingMu.Lock()
	defer recentTelemetryRingMu.Unlock()
	out := make([]TelemetryPayloadEvent, len(recentTelemetryRing))
	copy(out, recentTelemetryRing)
	return out
}

func readTelemetryQueueLocked() []TelemetryPayloadEvent {
	path := filepath.Join(config.Dir(), telemetryQueueFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return []TelemetryPayloadEvent{}
	}
	var events []TelemetryPayloadEvent
	if json.Unmarshal(data, &events) != nil || events == nil {
		return []TelemetryPayloadEvent{}
	}
	return events
}

func writeTelemetryQueueLocked(events []TelemetryPayloadEvent) error {
	dir := config.Dir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if len(events) > maxTelemetryQueueSize {
		events = events[len(events)-maxTelemetryQueueSize:]
	}
	data, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFileAtomic(filepath.Join(dir, telemetryQueueFile), data)
}

// ListTelemetryQueue returns the locally spooled redacted telemetry events.
func ListTelemetryQueue() []TelemetryPayloadEvent {
	telemetryMu.Lock()
	defer telemetryMu.Unlock()
	return readTelemetryQueueLocked()
}

// ClearTelemetryQueue deletes any locally queued telemetry events.
func ClearTelemetryQueue() error {
	telemetryMu.Lock()
	defer telemetryMu.Unlock()
	path := filepath.Join(config.Dir(), telemetryQueueFile)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// BuildSampleTelemetryEvent returns an example redacted payload showing exact fields transmitted.
func BuildSampleTelemetryEvent(appVersion string) TelemetryPayloadEvent {
	cfg := LoadTelemetryConfig()
	id := cfg.InstallID
	if id == "" {
		id = "sample-install-id"
	}
	now := time.Now().UTC()
	ev := TelemetryPayloadEvent{
		EventID:       uuid.NewString(),
		InstallID:     id,
		AppVersion:    appVersion,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Surface:       "desktop",
		Severity:      "error",
		CommandOrView: "accounts/profiles",
		ErrorCode:     "RPC_ERROR",
		Message:       "Sample redacted bug payload (tokens like [REDACTED] and emails like [REDACTED_EMAIL] are always stripped)",
		Breadcrumbs: []TelemetryBreadcrumb{
			{At: now.Add(-12 * time.Second).Format(time.RFC3339), Category: "ui.nav", Target: "accounts/profiles"},
			{At: now.Add(-5 * time.Second).Format(time.RFC3339), Category: "ui.click", Target: "Import Local"},
			{At: now.Add(-1 * time.Second).Format(time.RFC3339), Category: "rpc.err", Target: "DiscoverSetupAccounts", Detail: "42ms"},
		},
		Context: map[string]string{
			"environment": cfg.Environment,
		},
		OccurredAt: now,
	}
	SanitizeTelemetryEvent(&ev)
	return ev
}

// RecordTelemetryEvent builds, sanitizes, and captures a bug/error event.
// When forceQueue is false, nothing is written to disk unless telemetry Enabled is true.
func RecordTelemetryEvent(
	surface, severity, commandOrView, errCode, message, stackTrace, appVersion string,
	meta map[string]string,
	forceQueue bool,
) *TelemetryPayloadEvent {
	return RecordTelemetryEventWithBreadcrumbs(surface, severity, commandOrView, errCode, message, stackTrace, appVersion, nil, meta, forceQueue)
}

// RecordTelemetryEventWithBreadcrumbs builds, sanitizes, and queues a telemetry event alongside safe structural breadcrumbs.
func RecordTelemetryEventWithBreadcrumbs(
	surface, severity, commandOrView, errCode, message, stackTrace, appVersion string,
	breadcrumbs []TelemetryBreadcrumb,
	meta map[string]string,
	forceQueue bool,
) *TelemetryPayloadEvent {
	cfg := LoadTelemetryConfig()
	if !cfg.CaptureBreadcrumbs && !forceQueue {
		breadcrumbs = nil
	}
	ev := TelemetryPayloadEvent{
		EventID:       uuid.NewString(),
		InstallID:     cfg.InstallID,
		AppVersion:    appVersion,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Surface:       surface,
		Severity:      severity,
		CommandOrView: commandOrView,
		ErrorCode:     errCode,
		Message:       message,
		StackTrace:    stackTrace,
		Breadcrumbs:   breadcrumbs,
		Context:       meta,
		OccurredAt:    time.Now().UTC(),
	}
	if ev.InstallID == "" {
		ev.InstallID = "ephemeral"
	}
	SanitizeTelemetryEvent(&ev)
	appendRecentInMemoryTelemetry(ev)

	if !forceQueue {
		if !cfg.Enabled {
			return &ev
		}
		if ev.Surface == "cli" && !cfg.CaptureCLI {
			return &ev
		}
		if (ev.Surface == "desktop" || ev.Surface == "installer") && !cfg.CaptureDesktop {
			return &ev
		}
		if ev.Severity == "panic" && !cfg.CapturePanics {
			return &ev
		}
	}

	telemetryMu.Lock()
	defer telemetryMu.Unlock()
	if strings.TrimSpace(cfg.InstallID) == "" {
		cfg.InstallID = uuid.NewString()
		ev.InstallID = cfg.InstallID
		if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
			_ = os.MkdirAll(config.Dir(), 0700)
			_ = writePrivateFileAtomic(filepath.Join(config.Dir(), telemetryConfigFile), data)
		}
	}
	queue := readTelemetryQueueLocked()
	queue = append(queue, ev)
	_ = writeTelemetryQueueLocked(queue)
	return &ev
}

// FlushTelemetryQueue transmits spooled redacted events to the configured enterprise backend endpoint.
func FlushTelemetryQueue(ctx context.Context) (*TelemetryFlushResult, error) {
	cfg := LoadTelemetryConfig()
	if !cfg.Enabled {
		q := ListTelemetryQueue()
		return &TelemetryFlushResult{
			SentCount:      0,
			RemainingCount: len(q),
			Endpoint:       cfg.Endpoint,
			Message:        "Telemetry upload is disabled (events remain strictly local)",
		}, nil
	}
	cleanEP, err := ValidateTelemetryEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	if cleanEP == "" {
		q := ListTelemetryQueue()
		return &TelemetryFlushResult{
			SentCount:      0,
			RemainingCount: len(q),
			Message:        "No enterprise telemetry server endpoint configured yet — events saved in local queue",
		}, nil
	}

	telemetryMu.Lock()
	queue := readTelemetryQueueLocked()
	telemetryMu.Unlock()
	if len(queue) == 0 {
		return &TelemetryFlushResult{
			SentCount:      0,
			RemainingCount: 0,
			Endpoint:       cleanEP,
			Message:        "Telemetry queue is empty",
		}, nil
	}

	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), telemetryHTTPTimeout)
		defer cancel()
	}

	sentTotal := 0
	for len(queue) > 0 {
		batchN := len(queue)
		if batchN > maxTelemetryBatchSize {
			batchN = maxTelemetryBatchSize
		}
		batch := queue[:batchN]
		body, mErr := json.Marshal(TelemetryBatchRequest{
			SchemaVersion: 1,
			Events:        batch,
		})
		if mErr != nil {
			return nil, mErr
		}
		targetURL := cleanEP + "/api/v1/telemetry/report"
		req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
		if rErr != nil {
			return nil, rErr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "GitMultiverse-Telemetry/1.0")
		if cfg.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
			req.Header.Set("X-GitMultiverse-Telemetry-Key", cfg.APIKey)
		}

		resp, doErr := telemetryHTTPClient.Do(req)
		if doErr != nil {
			recordFlushOutcome(cleanEP, doErr.Error(), false)
			return nil, fmt.Errorf("upload telemetry to %s: %w", cleanEP, doErr)
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := fmt.Sprintf("collector HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
			recordFlushOutcome(cleanEP, msg, false)
			return nil, errors.New(msg)
		}

		sentTotal += len(batch)
		queue = queue[batchN:]
	}

	telemetryMu.Lock()
	remaining := readTelemetryQueueLocked()
	if len(remaining) <= sentTotal {
		remaining = []TelemetryPayloadEvent{}
	} else {
		remaining = remaining[sentTotal:]
	}
	_ = writeTelemetryQueueLocked(remaining)
	telemetryMu.Unlock()

	recordFlushOutcome(cleanEP, "", true)
	return &TelemetryFlushResult{
		SentCount:      sentTotal,
		RemainingCount: len(remaining),
		Endpoint:       cleanEP,
		Message:        fmt.Sprintf("Delivered %d redacted bug report(s) to %s", sentTotal, cleanEP),
	}, nil
}

func recordFlushOutcome(endpoint, errMsg string, ok bool) {
	cfg := LoadTelemetryConfig()
	if cfg.Endpoint == "" {
		cfg.Endpoint = endpoint
	}
	if ok {
		now := time.Now().UTC()
		cfg.LastUploadAt = &now
		cfg.LastUploadError = ""
	} else {
		cfg.LastUploadError = SanitizeTelemetryText(errMsg, 256)
	}
	if cfg.InstallID == "" {
		cfg.InstallID = uuid.NewString()
	}
	telemetryMu.Lock()
	defer telemetryMu.Unlock()
	if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.MkdirAll(config.Dir(), 0700)
		_ = writePrivateFileAtomic(filepath.Join(config.Dir(), telemetryConfigFile), data)
	}
}

// CaptureCLIErrorNonBlocking records a CLI failure and attempts a quick best-effort upload only
// if telemetry is explicitly opted-in and an endpoint is configured. Never fails or blocks P1-3 read-only runs.
func CaptureCLIErrorNonBlocking(commandName string, exitCode int, errMsg, appVersion string) {
	cfg := LoadTelemetryConfig()
	if !cfg.Enabled || !cfg.CaptureCLI {
		return
	}
	RecordTelemetryEvent(
		"cli",
		"error",
		commandName,
		"",
		errMsg,
		"",
		appVersion,
		map[string]string{
			"exit_code":   fmt.Sprintf("%d", exitCode),
			"environment": cfg.Environment,
		},
		false,
	)
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), telemetryCLITimeout)
	defer cancel()
	_, _ = FlushTelemetryQueue(ctx)
}

// CaptureDesktopErrorAsync records a desktop crash/UI error and flushes asynchronously if opted-in.
func CaptureDesktopErrorAsync(surface, component, code, message, stackTrace, appVersion string) {
	CaptureDesktopErrorWithBreadcrumbsAsync(surface, component, code, message, stackTrace, appVersion, nil, false)
}

// CaptureDesktopErrorWithBreadcrumbsAsync records a desktop UI/RPC/Toast/Installer error alongside breadcrumbs and flushes async.
func CaptureDesktopErrorWithBreadcrumbsAsync(
	surface, component, code, message, stackTrace, appVersion string,
	breadcrumbs []TelemetryBreadcrumb,
	forceQueue bool,
) *TelemetryPayloadEvent {
	cfg := LoadTelemetryConfig()
	if !forceQueue && !cfg.Enabled {
		return nil
	}
	sev := "error"
	lowCode := strings.ToLower(code)
	if strings.Contains(lowCode, "panic") {
		sev = "panic"
	} else if strings.Contains(lowCode, "slow") || strings.Contains(lowCode, "warn") {
		sev = "warning"
	}
	ev := RecordTelemetryEventWithBreadcrumbs(
		surface,
		sev,
		component,
		code,
		message,
		stackTrace,
		appVersion,
		breadcrumbs,
		map[string]string{"environment": cfg.Environment},
		forceQueue,
	)
	if strings.TrimSpace(cfg.Endpoint) == "" || !cfg.Enabled {
		return ev
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), telemetryHTTPTimeout)
		defer cancel()
		_, _ = FlushTelemetryQueue(ctx)
	}()
	return ev
}
