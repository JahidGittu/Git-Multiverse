package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTelemetry_DisabledByDefaultZeroDiskWriteAndOptInRedaction(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, ".config", "gitmultiverse")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GITM_CONFIG_DIR", cfgDir)

	// 1. Default telemetry must be strictly disabled and zero-write (P1-3)
	def := LoadTelemetryConfig()
	if def.Enabled {
		t.Fatal("telemetry must be disabled (opt-in) by default")
	}
	RecordTelemetryEvent(
		"cli",
		"error",
		"gitm push",
		"",
		"failed as ghp_SecretTokenValue1234567890abcd for alice@company.com",
		"",
		"3.0.4",
		nil,
		false,
	)
	if _, err := os.Stat(filepath.Join(cfgDir, telemetryQueueFile)); !os.IsNotExist(err) {
		t.Fatalf("expected zero disk queue writes when telemetry is disabled, got err=%v", err)
	}

	// 2. Capture redacts tokens, URL creds, emails, Windows/Unix user paths, and PEM keys
	rawMsg := `Push failed https://jahid:SuperSecretPass99@github.com/org/repo for user@company.org token ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ123456 path C:\Users\Usama\Projects\secret\main.go`
	rawStack := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAAS\n-----END PRIVATE KEY-----\nAuthorization: Bearer glpat-secret1234567890abcd\n/home/bob/work/app.go:42"
	cleanEv := RecordTelemetryEvent("desktop", "error", "accounts/profiles", "", rawMsg, rawStack, "3.0.4", map[string]string{
		"apiToken": "should-be-masked",
		"view":     "accounts",
	}, true)

	for _, forbidden := range []string{
		"SuperSecretPass99",
		"ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ123456",
		"user@company.org",
		`C:\Users\Usama`,
		"glpat-secret1234567890abcd",
		"MIIEvQIBADANBgkqhkiG9w0BAQEFAAS",
		"/home/bob",
		"should-be-masked",
	} {
		if strings.Contains(cleanEv.Message, forbidden) || strings.Contains(cleanEv.StackTrace, forbidden) {
			t.Fatalf("telemetry sanitization leaked sensitive string %q:\nmsg=%q\nstack=%q", forbidden, cleanEv.Message, cleanEv.StackTrace)
		}
		if b, _ := json.Marshal(cleanEv); strings.Contains(string(b), forbidden) {
			t.Fatalf("serialized telemetry event leaked %q: %s", forbidden, string(b))
		}
	}
	if cleanEv.Context["apiToken"] != "[REDACTED]" {
		t.Fatalf("expected sensitive context key apiToken to be [REDACTED], got %q", cleanEv.Context["apiToken"])
	}
	if len(ListTelemetryQueue()) != 1 {
		t.Fatalf("expected 1 queued event from forceQueue=true")
	}

	// 3. Opt-in flush transmits batch to configured HTTP collector and empties queue
	var receivedCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/telemetry/report" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("X-GitMultiverse-Telemetry-Key") != "collect-key-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var batch TelemetryBatchRequest
		if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		receivedCount.Add(int32(len(batch.Events)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer srv.Close()

	savedCfg, err := SaveTelemetryConfig(TelemetryConfig{
		Enabled:        true,
		Endpoint:       srv.URL,
		APIKey:         "collect-key-123",
		Environment:    "staging",
		CaptureCLI:     true,
		CaptureDesktop: true,
		CapturePanics:  true,
	})
	if err != nil {
		t.Fatalf("SaveTelemetryConfig: %v", err)
	}
	if savedCfg.InstallID == "" {
		t.Fatal("expected generated anonymous InstallID on SaveTelemetryConfig")
	}

	res, err := FlushTelemetryQueue(context.Background())
	if err != nil {
		t.Fatalf("FlushTelemetryQueue: %v", err)
	}
	if res.SentCount != 1 || res.RemainingCount != 0 || receivedCount.Load() != 1 {
		t.Fatalf("unexpected flush outcome: res=%+v received=%d", res, receivedCount.Load())
	}
	if len(ListTelemetryQueue()) != 0 {
		t.Fatalf("expected telemetry queue empty after successful upload")
	}

	// Verify CLI capture helper respects CaptureCLI and queues cleanly
	CaptureCLIErrorNonBlocking("gitm push", 1, "HTTP 403 denied", "3.0.5")
	if receivedCount.Load() != 2 {
		t.Fatalf("expected CaptureCLIErrorNonBlocking to upload event cleanly, total=%d", receivedCount.Load())
	}

	// Verify breadcrumb sanitization strips embedded tokens, emails, and bounds length to maxTelemetryCrumbs
	dirtyCrumbs := make([]TelemetryBreadcrumb, 30)
	for i := range dirtyCrumbs {
		dirtyCrumbs[i] = TelemetryBreadcrumb{
			At:       "2026-12-26T17:00:00Z",
			Category: "ui.click",
			Target:   `Import ghp_SecretBreadToken1234567890abcd for ceo@company.org`,
			Detail:   `C:\Users\Usama\secret\repo`,
		}
	}
	bcEv := RecordTelemetryEventWithBreadcrumbs("desktop", "error", "accounts/profiles", "RPC_ERROR", "failed", "", "3.0.5", dirtyCrumbs, nil, true)
	if len(bcEv.Breadcrumbs) != maxTelemetryCrumbs {
		t.Fatalf("expected breadcrumbs bounded to %d, got %d", maxTelemetryCrumbs, len(bcEv.Breadcrumbs))
	}
	for _, b := range bcEv.Breadcrumbs {
		if strings.Contains(b.Target, "ghp_Secret") || strings.Contains(b.Target, "ceo@company.org") || strings.Contains(b.Detail, `C:\Users\Usama`) {
			t.Fatalf("breadcrumb leaked sensitive string: %+v", b)
		}
	}

	// Verify public CLI status output never leaks stored API keys
	pubJSON, _ := json.Marshal(GetTelemetryPublicStatus())
	if strings.Contains(string(pubJSON), "collect-key-123") || strings.Contains(strings.ToLower(string(pubJSON)), "apikey") {
		t.Fatalf("GetTelemetryPublicStatus must never expose API keys or key fields: %s", string(pubJSON))
	}
}
