package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/middleware"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

func TestAuth_RegisterAndLoginPasswordVerification(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{
			Driver: "sqlite",
			DSN:    filepath.Join(tmp, "auth.db"),
		},
		Security: config.SecurityConfig{
			JWTSecret: "unit-test-jwt-secret",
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

	// 1. Register user
	regBody, _ := json.Marshal(map[string]string{
		"email":     "alice@example.com",
		"password":  "correct-horse-battery",
		"full_name": "Alice",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(regBody))
	rec := httptest.NewRecorder()
	h.Register(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on Register, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Reject invalid password
	badBody, _ := json.Marshal(map[string]string{
		"email":    "alice@example.com",
		"password": "wrong-password",
	})
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(badBody))
	recBad := httptest.NewRecorder()
	h.Login(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d: %s", recBad.Code, recBad.Body.String())
	}

	// 3. Accept valid password & issue JWT
	okBody, _ := json.Marshal(map[string]string{
		"email":    "alice@example.com",
		"password": "correct-horse-battery",
	})
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(okBody))
	recOK := httptest.NewRecorder()
	h.Login(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid login, got %d: %s", recOK.Code, recOK.Body.String())
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(recOK.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	data, _ := payload["data"].(map[string]interface{})
	if tok, _ := data["token"].(string); tok == "" {
		t.Fatalf("expected non-empty token in login response: %s", recOK.Body.String())
	}
}

func TestMiddleware_FailClosedAuthAndStrictCORS(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(tmp, "mw.db")},
		Security: config.SecurityConfig{JWTSecret: "mw-secret-123", HashCost: 4},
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

	protected := middleware.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
		middleware.CORSMiddleware(),
		middleware.AuthMiddlewareWithDB(cfg, db),
	)

	// Disallowed Origin rejected cleanly on non-OPTIONS request
	reqEvil := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	reqEvil.Header.Set("Origin", "https://evil.attacker.example")
	recEvil := httptest.NewRecorder()
	protected.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed CORS Origin, got %d", recEvil.Code)
	}

	// Missing Authorization rejected fail-closed
	reqNoAuth := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	recNoAuth := httptest.NewRecorder()
	protected.ServeHTTP(recNoAuth, reqNoAuth)
	if recNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when Authorization missing, got %d", recNoAuth.Code)
	}

	// Valid JWT MUST exist in active sessions table
	uid := uuid.New()
	sid := uuid.New()
	jwt, err := middleware.SignSessionToken(cfg.Security.JWTSecret, uid, sid, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("SignSessionToken: %v", err)
	}
	reqRevoked := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	reqRevoked.Header.Set("Authorization", "Bearer "+jwt)
	recRevoked := httptest.NewRecorder()
	protected.ServeHTTP(recRevoked, reqRevoked)
	if recRevoked.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for JWT without active DB session row, got %d", recRevoked.Code)
	}

	// Insert matching active session row -> succeeds
	emailStr := "mw@example.com"
	pwHash := "x"
	if err := db.Create(&models.User{ID: uid, Email: &emailStr, PasswordHash: &pwHash}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	if err := db.Create(&models.Session{
		ID:        sid,
		UserID:    uid,
		Token:     middleware.HashSessionToken(jwt),
		IsActive:  true,
		ExpiresAt: time.Now().Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("create session: %v", err)
	}
	reqValid := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	reqValid.Header.Set("Origin", "http://localhost:5173")
	reqValid.Header.Set("Authorization", "Bearer "+jwt)
	recValid := httptest.NewRecorder()
	protected.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid JWT + active session + allowed CORS origin, got %d: %s", recValid.Code, recValid.Body.String())
	}

	// Same-origin browser requests on arbitrary host:port must pass CORSMiddleware cleanly
	reqSameOrigin := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18112/api/v1/accounts", nil)
	reqSameOrigin.Host = "127.0.0.1:18112"
	reqSameOrigin.Header.Set("Origin", "http://127.0.0.1:18112")
	reqSameOrigin.Header.Set("Authorization", "Bearer "+jwt)
	recSameOrigin := httptest.NewRecorder()
	protected.ServeHTTP(recSameOrigin, reqSameOrigin)
	if recSameOrigin.Code != http.StatusOK {
		t.Fatalf("expected 200 for same-origin Origin matching Host, got %d: %s", recSameOrigin.Code, recSameOrigin.Body.String())
	}
}
