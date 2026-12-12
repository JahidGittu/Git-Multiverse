package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type contextKey string

const (
	// ContextUserIDKey stores the authenticated uuid.UUID on HTTP request contexts.
	ContextUserIDKey contextKey = "userID"
	// ContextSessionIDKey stores the active session uuid.UUID on HTTP request contexts.
	ContextSessionIDKey contextKey = "sessionID"
)

type jwtClaims struct {
	Sub string `json:"sub"`
	Jti string `json:"jti"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

// HashSessionToken returns a deterministic SHA-256 hex digest for storing tokens safely in the sessions table.
func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SignSessionToken mints a compact HMAC-SHA256 JWT bound to userID and sessionID.
func SignSessionToken(secret string, userID, sessionID uuid.UUID, expiresAt time.Time) (string, error) {
	if strings.TrimSpace(secret) == "" {
		return "", errors.New("JWT secret is required")
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claimsBytes, err := json.Marshal(jwtClaims{
		Sub: userID.String(),
		Jti: sessionID.String(),
		Iat: time.Now().Unix(),
		Exp: expiresAt.Unix(),
	})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(claimsBytes)
	signingInput := header + "." + payload
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig, nil
}

// VerifySessionToken validates a compact HMAC-SHA256 JWT and returns (userID, sessionID).
func VerifySessionToken(secret, token string) (uuid.UUID, uuid.UUID, error) {
	if strings.TrimSpace(secret) == "" {
		return uuid.Nil, uuid.Nil, errors.New("JWT secret missing")
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return uuid.Nil, uuid.Nil, errors.New("malformed token")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return uuid.Nil, uuid.Nil, errors.New("invalid token header")
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return uuid.Nil, uuid.Nil, errors.New("unsupported JWT algorithm")
	}

	signingInput := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || hmac.Equal(gotSig, expectedSig) == false {
		return uuid.Nil, uuid.Nil, errors.New("invalid token signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return uuid.Nil, uuid.Nil, errors.New("invalid token claims")
	}
	var claims jwtClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return uuid.Nil, uuid.Nil, errors.New("invalid token claims json")
	}
	if time.Now().Unix() >= claims.Exp {
		return uuid.Nil, uuid.Nil, errors.New("token expired")
	}
	uid, err := uuid.Parse(claims.Sub)
	if err != nil || uid == uuid.Nil {
		return uuid.Nil, uuid.Nil, errors.New("invalid subject uuid")
	}
	sid, err := uuid.Parse(claims.Jti)
	if err != nil || sid == uuid.Nil {
		return uuid.Nil, uuid.Nil, errors.New("invalid session id")
	}
	return uid, sid, nil
}

type Middleware func(http.Handler) http.Handler

func Chain(h http.Handler, middlewares ...Middleware) http.Handler {
	for i := len(middlewares) - 1; i >= 0; i-- {
		h = middlewares[i](h)
	}
	return h
}

func CORSMiddleware() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			allowedOrigins := getAllowedOrigins()
			origin := r.Header.Get("Origin")
			w.Header().Add("Vary", "Origin")

			if origin != "" {
				if isOriginAllowed(origin, allowedOrigins) {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Max-Age", "86400")
				} else {
					http.Error(w, "Origin not allowed", http.StatusForbidden)
					return
				}
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func getAllowedOrigins() []string {
	if origins := os.Getenv("CORS_ALLOWED_ORIGINS"); origins != "" {
		return strings.Split(origins, ",")
	}
	return []string{
		"http://localhost:3000",
		"http://localhost:5173",
		"http://localhost:8080",
	}
}

func isOriginAllowed(origin string, allowed []string) bool {
	if origin == "" {
		return true
	}
	for _, a := range allowed {
		if strings.TrimSpace(a) == origin {
			return true
		}
	}
	return false
}

func LoggingMiddleware() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
			next.ServeHTTP(wrapped, r)
			log.Printf("[%s] %s %s - %d - %v",
				r.Method, r.URL.Path, r.RemoteAddr, wrapped.statusCode, time.Since(start))
		})
	}
}

func RecoveryMiddleware() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if err := recover(); err != nil {
					log.Printf("Panic recovered: %v", err)
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// AuthMiddleware validates Bearer tokens (signed session JWTs or configured API key).
func AuthMiddleware(cfg *config.Config) Middleware {
	return AuthMiddlewareWithDB(cfg, nil)
}

// AuthMiddlewareWithDB validates signed session JWTs against active DB sessions (or static APIKey)
// and binds ContextUserIDKey + ContextSessionIDKey on the request context. Fail-closed by default.
func AuthMiddlewareWithDB(cfg *config.Config, db *gorm.DB) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				// Allow unauthenticated access ONLY when explicitly running in local-dev with no APIKey/JWTSecret
				if cfg != nil && cfg.Server.Mode == "local-dev" && cfg.APIKey == "" && cfg.Security.JWTSecret == "" {
					next.ServeHTTP(w, r)
					return
				}
				http.Error(w, `{"error":"missing authorization header"}`, http.StatusUnauthorized)
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
				http.Error(w, `{"error":"invalid authorization header format"}`, http.StatusUnauthorized)
				return
			}
			rawToken := strings.TrimSpace(parts[1])
			if rawToken == "" {
				http.Error(w, `{"error":"empty bearer token"}`, http.StatusUnauthorized)
				return
			}

			if cfg != nil && cfg.APIKey != "" && subtle.ConstantTimeCompare([]byte(rawToken), []byte(cfg.APIKey)) == 1 {
				next.ServeHTTP(w, r)
				return
			}

			if cfg != nil && cfg.Security.JWTSecret != "" {
				uid, sid, err := VerifySessionToken(cfg.Security.JWTSecret, rawToken)
				if err == nil {
					if db != nil {
						var sess models.Session
						err = db.WithContext(r.Context()).
							Where("id = ? AND user_id = ? AND is_active = ? AND expires_at > ?", sid, uid, true, time.Now()).
							First(&sess).Error
						if err != nil {
							http.Error(w, `{"error":"session revoked or expired"}`, http.StatusUnauthorized)
							return
						}
					}
					ctx := context.WithValue(r.Context(), ContextUserIDKey, uid)
					ctx = context.WithValue(ctx, ContextSessionIDKey, sid)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			http.Error(w, `{"error":"invalid or expired token"}`, http.StatusUnauthorized)
		})
	}
}

type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}
