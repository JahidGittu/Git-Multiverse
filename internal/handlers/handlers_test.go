package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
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
