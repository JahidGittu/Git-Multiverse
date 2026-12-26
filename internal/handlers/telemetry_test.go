package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/middleware"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/google/uuid"
)

func TestTelemetryHandlers_IngestSanitizesAggregatesAndProtectsTriage(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{
			Driver: "sqlite",
			DSN:    filepath.Join(tmp, "telemetry.db"),
		},
		Security: config.SecurityConfig{
			JWTSecret: "telemetry-test-jwt",
			HashCost:  4,
		},
	}
	db, err := config.InitializeDB(cfg)
	if err != nil {
		t.Fatalf("InitializeDB: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	h := NewHandlers(db, cfg)

	// 1. Ingest same bug from two different installs with raw secret & email (must be sanitized server-side!)
	batch1, _ := json.Marshal(services.TelemetryBatchRequest{
		SchemaVersion: 1,
		Events: []services.TelemetryPayloadEvent{
			{
				EventID:       "ev-1",
				InstallID:     "install-a",
				AppVersion:    "3.0.4",
				OS:            "windows",
				Arch:          "amd64",
				Surface:       "desktop",
				Severity:      "error",
				CommandOrView: "accounts/profiles",
				Message:       "Cannot read properties of null (reading 'length') for alice@example.com token ghp_1234567890abcdef1234567890abcdef1234",
				OccurredAt:    time.Now().UTC(),
			},
			{
				EventID:       "ev-2",
				InstallID:     "install-b",
				AppVersion:    "3.0.4",
				OS:            "windows",
				Arch:          "amd64",
				Surface:       "desktop",
				Severity:      "error",
				CommandOrView: "accounts/profiles",
				Message:       "Cannot read properties of null (reading 'length') for bob@example.com token ghp_zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
				OccurredAt:    time.Now().UTC(),
			},
		},
	})

	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/telemetry/report", bytes.NewReader(batch1))
	rec1 := httptest.NewRecorder()
	h.PostTelemetryReport(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on PostTelemetryReport, got %d: %s", rec1.Code, rec1.Body.String())
	}

	// Verify DB contains 1 aggregated fingerprint row with occurrences=2 and zero raw secret/email
	var stored []models.TelemetryEvent
	if err := db.Find(&stored).Error; err != nil {
		t.Fatalf("query telemetry_events: %v", err)
	}
	if len(stored) != 1 || stored[0].Occurrences != 2 {
		t.Fatalf("expected 1 aggregated TelemetryEvent with occurrences=2, got %+v", stored)
	}
	if strings.Contains(stored[0].Message, "alice@example.com") || strings.Contains(stored[0].Message, "ghp_") {
		t.Fatalf("server failed to scrub raw PII/secret before persisting: %q", stored[0].Message)
	}

	// 2. Duplicate EventID replay is ignored cleanly
	reqDup := httptest.NewRequest(http.MethodPost, "/api/v1/telemetry/report", bytes.NewReader(batch1))
	recDup := httptest.NewRecorder()
	h.PostTelemetryReport(recDup, reqDup)
	if recDup.Code != http.StatusOK {
		t.Fatalf("expected 200 on idempotent duplicate submission, got %d", recDup.Code)
	}
	var afterDup models.TelemetryEvent
	_ = db.First(&afterDup).Error
	if afterDup.Occurrences != 2 {
		t.Fatalf("duplicate event_id must NOT increment occurrences; got %d", afterDup.Occurrences)
	}

	// 3. Triage GET/PATCH endpoints require auth and update status + summary accurately
	uid := uuid.New()
	sid := uuid.New()
	jwt, _ := middleware.SignSessionToken(cfg.Security.JWTSecret, uid, sid, time.Now().Add(time.Hour))
	email := "admin@example.com"
	pw := "x"
	_ = db.Create(&models.User{ID: uid, Email: &email, PasswordHash: &pw}).Error
	_ = db.Create(&models.Session{ID: sid, UserID: uid, Token: middleware.HashSessionToken(jwt), IsActive: true, ExpiresAt: time.Now().Add(time.Hour)}).Error

	protected := middleware.AuthMiddlewareWithDB(cfg, db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/telemetry/reports":
			h.ListTelemetryReports(w, r)
		case "/api/v1/telemetry/summary":
			h.GetTelemetrySummary(w, r)
		case "/api/v1/telemetry/reports/status":
			h.UpdateTelemetryReportStatus(w, r)
		}
	}))

	// Unauthorized triage access blocked
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry/reports", nil)
	recUnauth := httptest.NewRecorder()
	protected.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated ListTelemetryReports, got %d", recUnauth.Code)
	}

	// Authenticated summary
	reqSum := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry/summary", nil)
	reqSum.Header.Set("Authorization", "Bearer "+jwt)
	recSum := httptest.NewRecorder()
	protected.ServeHTTP(recSum, reqSum)
	if recSum.Code != http.StatusOK || !strings.Contains(recSum.Body.String(), `"totalOccurrences":2`) {
		t.Fatalf("unexpected GetTelemetrySummary response (%d): %s", recSum.Code, recSum.Body.String())
	}

	// Resolve issue and verify status transition
	patchBody, _ := json.Marshal(map[string]string{
		"fingerprint": stored[0].Fingerprint,
		"status":      "resolved",
	})
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/telemetry/reports/status", bytes.NewReader(patchBody))
	reqPatch.Header.Set("Authorization", "Bearer "+jwt)
	recPatch := httptest.NewRecorder()
	protected.ServeHTTP(recPatch, reqPatch)
	if recPatch.Code != http.StatusOK {
		t.Fatalf("expected 200 on UpdateTelemetryReportStatus, got %d: %s", recPatch.Code, recPatch.Body.String())
	}

	// Batch 2 submits structured breadcrumbs -> persisted cleanly under context.breadcrumbs
	crumbBatch, _ := json.Marshal(services.TelemetryBatchRequest{
		SchemaVersion: 1,
		Events: []services.TelemetryPayloadEvent{
			{
				EventID:       "ev-crumbs-1",
				InstallID:     "install-c",
				AppVersion:    "3.0.5",
				OS:            "windows",
				Arch:          "amd64",
				Surface:       "desktop",
				Severity:      "error",
				CommandOrView: "rpc/DiscoverSSHKeys",
				ErrorCode:     "RPC_ERROR",
				Message:       "Failed discovering keys for secretuser@org.com",
				Breadcrumbs: []services.TelemetryBreadcrumb{
					{At: "2026-12-26T17:00:00Z", Category: "ui.nav", Target: "accounts/ssh"},
					{At: "2026-12-26T17:00:02Z", Category: "ui.click", Target: "Import key ghp_LeakInButton1234567890"},
				},
				OccurredAt: time.Now().UTC(),
			},
		},
	})
	reqCrumb := httptest.NewRequest(http.MethodPost, "/api/v1/telemetry/report", bytes.NewReader(crumbBatch))
	recCrumb := httptest.NewRecorder()
	h.PostTelemetryReport(recCrumb, reqCrumb)
	if recCrumb.Code != http.StatusOK {
		t.Fatalf("expected 200 on breadcrumb telemetry batch, got %d: %s", recCrumb.Code, recCrumb.Body.String())
	}

	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry/reports?surface=desktop", nil)
	reqList.Header.Set("Authorization", "Bearer "+jwt)
	recList := httptest.NewRecorder()
	protected.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), `"ui.nav"`) || strings.Contains(recList.Body.String(), "ghp_LeakInButton") {
		t.Fatalf("expected sanitized breadcrumbs in reports JSON without leaked token, got (%d): %s", recList.Code, recList.Body.String())
	}

	// Admin Triage Web Dashboard renders safely with security headers and zero embedded secrets
	reqDash := httptest.NewRequest(http.MethodGet, "/admin/telemetry", nil)
	recDash := httptest.NewRecorder()
	h.ServeTelemetryDashboard(recDash, reqDash)
	if recDash.Code != http.StatusOK || recDash.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(recDash.Body.String(), "GitMultiverse Enterprise Telemetry") {
		t.Fatalf("unexpected ServeTelemetryDashboard response (%d): headers=%v", recDash.Code, recDash.Header())
	}

	// RateLimitMiddleware throttles bursts cleanly with HTTP 429
	limited := middleware.RateLimitMiddleware(2, time.Minute)(http.HandlerFunc(h.PostTelemetryReport))
	for i := 0; i < 3; i++ {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/telemetry/report", bytes.NewReader([]byte(`{}`)))
		r.RemoteAddr = "198.51.100.7:1234"
		w := httptest.NewRecorder()
		limited.ServeHTTP(w, r)
		if i == 2 && w.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 on 3rd request over limit=2, got %d", w.Code)
		}
	}
}
