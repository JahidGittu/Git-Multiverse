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
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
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
	if err != nil || !hmac.Equal(gotSig, expectedSig) {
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
				sameOrigin := isSameOriginRequest(origin, r)
				if sameOrigin || isOriginAllowed(origin, allowedOrigins) {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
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

func isSameOriginRequest(origin string, r *http.Request) bool {
	if origin == "" || r == nil {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	reqHost := strings.TrimSpace(r.Host)
	if xfHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); xfHost != "" {
		if comma := strings.IndexByte(xfHost, ','); comma > 0 {
			xfHost = strings.TrimSpace(xfHost[:comma])
		}
		if xfHost != "" {
			reqHost = xfHost
		}
	}
	if reqHost == "" || !strings.EqualFold(parsed.Host, reqHost) {
		return false
	}
	reqScheme := "http"
	if r.TLS != nil {
		reqScheme = "https"
	}
	if xfp := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); xfp != "" {
		if comma := strings.IndexByte(xfp, ','); comma > 0 {
			xfp = strings.TrimSpace(xfp[:comma])
		}
		if xfp != "" {
			reqScheme = strings.ToLower(xfp)
		}
	}
	return strings.EqualFold(parsed.Scheme, reqScheme)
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

type rateWindow struct {
	count   int
	resetAt time.Time
}

// RateLimitMiddleware limits requests per client IP per fixed window with bounded memory eviction.
func RateLimitMiddleware(maxRequests int, window time.Duration) Middleware {
	if maxRequests <= 0 {
		maxRequests = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	var mu sync.Mutex
	buckets := make(map[string]rateWindow)

	clientKey := func(r *http.Request) string {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			if comma := strings.IndexByte(xff, ','); comma > 0 {
				xff = xff[:comma]
			}
			if ip := strings.TrimSpace(xff); ip != "" {
				return ip
			}
		}
		host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
		if err == nil && host != "" {
			return host
		}
		if r.RemoteAddr != "" {
			return r.RemoteAddr
		}
		return "unknown"
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := clientKey(r)
			now := time.Now().UTC()

			mu.Lock()
			if len(buckets) > 2048 {
				for k, b := range buckets {
					if now.After(b.resetAt) {
						delete(buckets, k)
					}
				}
				if len(buckets) > 4096 {
					buckets = make(map[string]rateWindow)
				}
			}
			wEntry := buckets[key]
			if now.After(wEntry.resetAt) {
				wEntry = rateWindow{count: 0, resetAt: now.Add(window)}
			}
			wEntry.count++
			buckets[key] = wEntry
			remaining := maxRequests - wEntry.count
			exceeded := wEntry.count > maxRequests
			mu.Unlock()

			if remaining < 0 {
				remaining = 0
			}
			w.Header().Set("X-RateLimit-Limit", intToASCII(maxRequests))
			w.Header().Set("X-RateLimit-Remaining", intToASCII(remaining))
			if exceeded {
				http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func intToASCII(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
