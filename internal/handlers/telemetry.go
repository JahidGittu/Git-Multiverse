package handlers

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxTelemetryBodyBytes = 64 * 1024
	maxIngestEventsPerReq = 20
)

// PostTelemetryReport ingests redacted client bug/error batches into telemetry_events,
// enforcing server-side PII/secret sanitization, payload limits, idempotency, and bug-fingerprint aggregation.
func (h *Handlers) PostTelemetryReport(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if h.db == nil {
		Error(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	// Optional enterprise intake key enforcement when TELEMETRY_REQUIRE_INGEST_KEY=true
	if strings.EqualFold(os.Getenv("TELEMETRY_REQUIRE_INGEST_KEY"), "true") && h.cfg != nil && h.cfg.APIKey != "" {
		token := strings.TrimSpace(r.Header.Get("X-GitMultiverse-Telemetry-Key"))
		if token == "" {
			if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
				token = strings.TrimSpace(auth[7:])
			}
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(h.cfg.APIKey)) != 1 {
			Error(w, http.StatusUnauthorized, "Invalid or missing telemetry ingest key")
			return
		}
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, maxTelemetryBodyBytes+1))
	if err != nil {
		Error(w, http.StatusBadRequest, "Failed to read telemetry payload")
		return
	}
	if len(raw) > maxTelemetryBodyBytes {
		Error(w, http.StatusRequestEntityTooLarge, "Telemetry batch exceeds 64KB limit")
		return
	}

	var batch services.TelemetryBatchRequest
	if err := json.Unmarshal(raw, &batch); err != nil {
		Error(w, http.StatusBadRequest, "Invalid JSON telemetry payload")
		return
	}
	if len(batch.Events) == 0 {
		// Support single-event submissions cleanly alongside batch payloads
		var single services.TelemetryPayloadEvent
		if sErr := json.Unmarshal(raw, &single); sErr == nil && (strings.TrimSpace(single.Message) != "" || strings.TrimSpace(single.CommandOrView) != "") {
			batch.Events = []services.TelemetryPayloadEvent{single}
		}
	}
	if len(batch.Events) == 0 {
		Error(w, http.StatusBadRequest, "At least one telemetry event is required")
		return
	}
	if len(batch.Events) > maxIngestEventsPerReq {
		Error(w, http.StatusBadRequest, "Telemetry batch cannot exceed 20 events per request")
		return
	}

	accepted := 0
	deduplicated := 0
	now := time.Now().UTC()

	for _, rawEv := range batch.Events {
		ev := rawEv
		services.SanitizeTelemetryEvent(&ev)

		isDup := false
		txErr := h.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			rc := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.TelemetryReceipt{
				EventID: ev.EventID,
			})
			if rc.Error != nil {
				return rc.Error
			}
			if rc.RowsAffected == 0 {
				isDup = true
				return nil
			}

			// Group recurring identical bugs by (fingerprint, app_version, os, surface)
			var grouped models.TelemetryEvent
			gErr := tx.Where("fingerprint = ? AND app_version = ? AND os = ? AND surface = ?",
				ev.Fingerprint, ev.AppVersion, ev.OS, ev.Surface).
				Order("last_seen_at DESC").
				First(&grouped).Error
			if gErr == nil {
				lastAt := ev.OccurredAt
				if lastAt.Before(grouped.LastSeenAt) {
					lastAt = now
				}
				updates := map[string]any{
					"occurrences":  gorm.Expr("occurrences + 1"),
					"last_seen_at": lastAt,
					"install_id":   ev.InstallID,
				}
				if len(ev.Breadcrumbs) > 0 {
					mergedCtx := models.MapJSON{}
					for k, v := range grouped.ContextJSON {
						mergedCtx[k] = v
					}
					for k, v := range ev.Context {
						mergedCtx[k] = v
					}
					mergedCtx["breadcrumbs"] = ev.Breadcrumbs
					updates["context_json"] = mergedCtx
				}
				if grouped.Status == "resolved" {
					updates["status"] = "open"
				}
				return tx.Model(&models.TelemetryEvent{}).Where("id = ?", grouped.ID).Updates(updates).Error
			}
			if !errors.Is(gErr, gorm.ErrRecordNotFound) {
				return gErr
			}

			ctxJSON := models.MapJSON{}
			for k, v := range ev.Context {
				ctxJSON[k] = v
			}
			if len(ev.Breadcrumbs) > 0 {
				ctxJSON["breadcrumbs"] = ev.Breadcrumbs
			}
			record := models.TelemetryEvent{
				ID:            uuid.New(),
				EventID:       ev.EventID,
				InstallID:     ev.InstallID,
				AppVersion:    ev.AppVersion,
				OS:            ev.OS,
				Arch:          ev.Arch,
				Surface:       ev.Surface,
				Severity:      ev.Severity,
				CommandOrView: ev.CommandOrView,
				ErrorCode:     ev.ErrorCode,
				Fingerprint:   ev.Fingerprint,
				Message:       ev.Message,
				StackTrace:    ev.StackTrace,
				ContextJSON:   ctxJSON,
				Occurrences:   1,
				Status:        "open",
				FirstSeenAt:   ev.OccurredAt,
				LastSeenAt:    ev.OccurredAt,
			}
			return tx.Create(&record).Error
		})
		if txErr != nil {
			Error(w, http.StatusInternalServerError, "Failed to persist telemetry event")
			return
		}
		if isDup {
			deduplicated++
		} else {
			accepted++
		}
	}

	Success(w, map[string]any{
		"accepted":     accepted,
		"deduplicated": deduplicated,
		"serverTime":   now.Format(time.RFC3339),
	})
}

// ListTelemetryReports returns filtered aggregated bug & error telemetry records (authenticated triage endpoint).
func (h *Handlers) ListTelemetryReports(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	if h.db == nil {
		Error(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	q := h.db.WithContext(r.Context()).Model(&models.TelemetryEvent{})
	params := r.URL.Query()
	if s := strings.TrimSpace(params.Get("surface")); s != "" {
		q = q.Where("surface = ?", strings.ToLower(s))
	}
	if sev := strings.TrimSpace(params.Get("severity")); sev != "" {
		q = q.Where("severity = ?", strings.ToLower(sev))
	}
	if st := strings.TrimSpace(params.Get("status")); st != "" {
		q = q.Where("status = ?", strings.ToLower(st))
	}
	if ver := strings.TrimSpace(params.Get("app_version")); ver != "" {
		q = q.Where("app_version = ?", ver)
	}
	if osName := strings.TrimSpace(params.Get("os")); osName != "" {
		q = q.Where("os = ?", strings.ToLower(osName))
	}
	if search := strings.TrimSpace(params.Get("q")); search != "" {
		like := "%" + search + "%"
		q = q.Where("(message LIKE ? OR command_or_view LIKE ? OR error_code LIKE ? OR fingerprint LIKE ?)", like, like, like, like)
	}
	limit := 50
	if rawLim := strings.TrimSpace(params.Get("limit")); rawLim != "" {
		if parsed, pErr := strconv.Atoi(rawLim); pErr == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 200 {
		limit = 200
	}

	rows := []models.TelemetryEvent{}
	if err := q.Order("last_seen_at DESC, occurrences DESC").Limit(limit).Find(&rows).Error; err != nil {
		Error(w, http.StatusInternalServerError, "Failed to query telemetry reports")
		return
	}
	Success(w, rows)
}

// GetTelemetrySummary returns aggregate crash & error triage statistics across versions, OSes, and surfaces.
func (h *Handlers) GetTelemetrySummary(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	if h.db == nil {
		Error(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var rows []models.TelemetryEvent
	if err := h.db.WithContext(r.Context()).Order("occurrences DESC, last_seen_at DESC").Find(&rows).Error; err != nil {
		Error(w, http.StatusInternalServerError, "Failed to load telemetry summary")
		return
	}

	var totalOccurrences int64
	var openIssues, acknowledgedIssues, resolvedIssues int
	bySurface := map[string]int64{}
	byOS := map[string]int64{}
	byVersion := map[string]int64{}
	for _, ev := range rows {
		occ := ev.Occurrences
		if occ <= 0 {
			occ = 1
		}
		totalOccurrences += occ
		switch ev.Status {
		case "acknowledged":
			acknowledgedIssues++
		case "resolved":
			resolvedIssues++
		default:
			openIssues++
		}
		bySurface[ev.Surface] += occ
		byOS[ev.OS] += occ
		if ev.AppVersion != "" {
			byVersion[ev.AppVersion] += occ
		}
	}

	topN := len(rows)
	if topN > 10 {
		topN = 10
	}
	topIssues := rows[:topN]
	if topIssues == nil {
		topIssues = []models.TelemetryEvent{}
	}

	Success(w, map[string]any{
		"totalOccurrences":   totalOccurrences,
		"uniqueIssues":       len(rows),
		"openIssues":         openIssues,
		"acknowledgedIssues": acknowledgedIssues,
		"resolvedIssues":     resolvedIssues,
		"bySurface":          bySurface,
		"byOS":               byOS,
		"byVersion":          byVersion,
		"topIssues":          topIssues,
	})
}

// UpdateTelemetryReportStatus transitions a triaged telemetry issue status (open | acknowledged | resolved).
func (h *Handlers) UpdateTelemetryReportStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch && r.Method != http.MethodPost {
		Error(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if h.db == nil {
		Error(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	var input struct {
		ID          string `json:"id"`
		Fingerprint string `json:"fingerprint"`
		Status      string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	switch status {
	case "open", "acknowledged", "resolved":
	default:
		Error(w, http.StatusBadRequest, "Status must be open, acknowledged, or resolved")
		return
	}

	tx := h.db.WithContext(r.Context()).Model(&models.TelemetryEvent{})
	if idStr := strings.TrimSpace(input.ID); idStr != "" {
		uid, err := uuid.Parse(idStr)
		if err != nil {
			Error(w, http.StatusBadRequest, "Invalid telemetry event ID")
			return
		}
		tx = tx.Where("id = ?", uid)
	} else if fp := strings.TrimSpace(input.Fingerprint); fp != "" {
		tx = tx.Where("fingerprint = ?", fp)
	} else {
		Error(w, http.StatusBadRequest, "Either id or fingerprint is required")
		return
	}

	res := tx.Update("status", status)
	if res.Error != nil {
		Error(w, http.StatusInternalServerError, "Failed to update telemetry status")
		return
	}
	if res.RowsAffected == 0 {
		Error(w, http.StatusNotFound, "Telemetry event not found")
		return
	}
	Success(w, map[string]any{
		"updated": res.RowsAffected,
		"status":  status,
	})
}
