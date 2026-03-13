# GitMultiverse: Professional Improvement Analysis

A deep analysis of improvements needed across the entire software stack for production-ready quality.

---

## Executive Summary

| Category | Critical | High | Medium | Low |
|----------|----------|------|--------|-----|
| Security | 4 | 2 | 1 | 1 |
| Reliability | 1 | 2 | 2 | 0 |
| UX | 0 | 1 | 3 | 2 |
| Performance | 0 | 1 | 1 | 0 |
| Maintainability | 0 | 0 | 2 | 3 |

---

## 1. Critical Security Issues

### 1.1 Login Handler Ignores Password
**File:** `internal/handlers/handlers.go` (lines 115–143)

**Problem:** The `Login` handler finds a user by email and returns a session token without ever checking `input.Password` against `user.PasswordHash`. Any valid email logs in.

**Fix:**
```go
// Add after finding user:
if user.PasswordHash == "" || !checkPassword(input.Password, user.PasswordHash) {
    Error(w, http.StatusUnauthorized, "Invalid credentials")
    return
}
```
Implement `checkPassword(plain, hash string) bool` using bcrypt or argon2.

---

### 1.2 Master Key Derivation for PAT/SSH Encryption
**Files:** `internal/services/credential_store.go`, `internal/services/encryption.go`, `cmd/GitMultiverse/app.go`

**Problem:** Master key is derived from `SHA256(user.ID.String())`. User ID is stored in the DB; anyone with DB access can derive the key and decrypt PATs and SSH keys.

**Fix:** Use PBKDF2/Argon2 with a random salt stored per credential, or integrate with OS keychain (Windows Credential Manager, macOS Keychain) for device-bound keys.

---

### 1.3 ed25519 Private Key Serialization Bug
**File:** `internal/services/encryption.go` (lines 156–159)

**Problem:** `case *ed25519.PrivateKey` will never match. In Go, `ed25519.PrivateKey` is `type PrivateKey []byte` — a slice, not a pointer. RSA keys use `*rsa.PrivateKey`, but ed25519 keys are passed as values.

**Fix:**
```go
case ed25519.PrivateKey:
    pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(k)
```
Use `ed25519.PrivateKey` (value) and pass `k` directly to `MarshalPKCS8PrivateKey`.

---

### 1.4 REST API Authentication
**File:** `cmd/backend/main.go`

**Problem:** `AuthMiddleware` exists but is not applied to API routes. All `/api/v1/*` endpoints are unauthenticated.

**Fix:** Apply `AuthMiddleware` to protected routes, or clearly document that the backend is localhost-only and never exposed to the network.

---

## 2. High Priority

### 2.1 Fire-and-Forget Goroutine in RemoveAccountCompletely
**File:** `internal/services/user_removal.go` (lines 55–58)

**Problem:** `cleanGlobalGitConfigForEmail` and `clearGitCredentialsForAccount` run in a goroutine; errors are ignored. User removal appears to succeed while cleanup may fail silently.

**Fix:** Run synchronously (like `RemoveUserCompletely` does) so the operation completes fully before returning.

---

### 2.2 Version Inconsistency
**Files:** `frontend/src/components/Sidebar.tsx`, `TopBar.tsx`, `InstallerWizard.tsx`

**Problem:** UI shows `v1.1.0` while `wails.json`, `main.go`, and `root.go` use `1.5.0`.

**Fix:** Single source of truth — inject version via Wails runtime or build-time env, e.g.:
```ts
// In main.tsx or App.tsx, get version from Wails
const version = window.runtime?.Info?.Version ?? '1.5.0';
```

---

### 2.3 Guest User Fallback Without Error Check
**File:** `internal/handlers/handlers.go` (lines 194–199, 226–230, 289–294)

**Problem:** When `userID` is missing from context, handlers use `h.db.Where("is_guest = ?", true).First(&user)` without validating that a user was found. Can lead to nil pointer panics.

**Fix:** Check `err != nil || user == nil` and return 401 Unauthorized.

---

### 2.4 Database Directory Permissions
**File:** `internal/config/config.go` (line 167)

**Problem:** `os.MkdirAll(dbDir, 0755)` — world-readable. Config directory contains credentials.

**Fix:** Use `0700` so only the owner can access.

---

## 3. Medium Priority

### 3.1 EncryptionService Reuse
**File:** `internal/services/credential_store.go`

**Problem:** `NewEncryptionService(masterKey)` is created on each `StorePAT` and `GetPAT` call. Unnecessary allocation.

**Fix:** Reuse a single `EncryptionService` instance per user/process.

---

### 3.2 Pagination for Large Lists
**Files:** `cmd/GitMultiverse/app.go`, `internal/handlers/handlers.go`

**Problem:** `GetAuditLogs` (Limit 100), `GetCloneHistory` (Limit 50) — no pagination. Large datasets cause slow responses.

**Fix:** Add `limit`/`offset` or cursor-based pagination.

---

### 3.3 JWT Secret Generation Bias
**File:** `internal/config/config.go` (lines 137–147)

**Problem:** Fallback uses `chars[b[0]%byte(len(chars))]`, which biases character distribution.

**Fix:** Use `crypto/rand` for full bytes and map to character set, or use hex/base64 encoding.

---

### 3.4 Structured Logging
**Files:** `cmd/backend/main.go`, `internal/middleware/middleware.go`

**Problem:** Uses `log` only; no levels or structured fields. Hard to debug in production.

**Fix:** Introduce `zerolog` or `zap` with levels (debug, info, warn, error) and request/operation IDs.

---

### 3.5 API Error Wrapping
**File:** `internal/handlers/handlers.go`

**Problem:** Generic messages like "Failed to create account" without wrapping or context.

**Fix:** Use `fmt.Errorf("create account: %w", err)` and return clearer messages for known cases (e.g. "Account 'work' already exists").

---

## 4. UX & Polish

### 4.1 Accessibility (a11y)
**Files:** `frontend/src/**/*.tsx`

**Problem:** Minimal `aria-*`, `role`, or `tabIndex`. Screen readers and keyboard users may struggle.

**Fix:** Add `aria-label`, `aria-describedby`, `role="button"` on clickable divs, focus management for modals.

---

### 4.2 Responsive Design
**Files:** `frontend/src/pages/Dashboard.tsx`, `frontend/src/components/Sidebar.tsx`

**Problem:** Fixed layouts (`grid-cols-4`, `w-[220px]`); no breakpoints for smaller screens.

**Fix:** Use Tailwind breakpoints (`sm:`, `md:`, `lg:`) for responsive grids and collapsible sidebar.

---

### 4.3 Progress for Long Operations
**Files:** `internal/cmd/backup.go`, `internal/cmd/clone.go`

**Problem:** CLI backup/restore and clone have no progress output. UX is unclear during long operations.

**Fix:** Add progress indicators (e.g. spinner, or progress bar if size is known).

---

## 5. Maintainability & Testing

### 5.1 Test Coverage
**Files:** `internal/services/`, `internal/handlers/`

**Problem:** Limited tests for CredentialStore, GitInterceptor, encryption, commit manager.

**Fix:** Add unit tests for core services; see `docs/IMPROVEMENT_ROADMAP.md` Tier 4.

---

### 5.2 API Documentation
**File:** `cmd/backend/main.go`

**Problem:** No OpenAPI/Swagger or other API docs.

**Fix:** Add OpenAPI spec and document localhost-only usage.

---

### 5.3 Duplicate Desktop UIs
**Files:** `internal/ui/ui.go` (lxn/walk), `frontend/` (Wails/React)

**Problem:** Two desktop UIs with different flows. Confusing for maintenance.

**Fix:** Standardize on one (e.g. Wails) and deprecate the other, or document when each is used.

---

## 6. Platform & Build

### 6.1 Windows-Only Desktop
**Files:** `cmd/GitMultiverse/main.go`, `cmd/GitMultiverse/app.go` (`//go:build windows`)

**Problem:** Desktop app is Windows-only; `app.go` has Windows-specific helpers (registry, shortcuts).

**Fix:** Add build tags and platform-specific implementations for macOS and Linux if cross-platform is a goal.

---

### 6.2 Build Version Injection
**File:** `scripts/build.ps1`

**Problem:** Version is hardcoded; no `-ldflags` injection.

**Fix:** Add `-ldflags "-X main.appVersion=$VERSION"` and pass version from a single source (e.g. `wails.json` or `VERSION` file).

---

## 7. Already Implemented (Recent Phases)

| Item | Status |
|------|--------|
| PAT masking (CLI) | ✅ Phase 1 |
| Frontend `getErrorMessage` | ✅ Phase 2 |
| RemoveUserCompletely sync cleanup | ✅ Phase 3 |
| Backup encryption PBKDF2 | ✅ Phase 4 |
| CredentialStore atomic upsert | ✅ Phase 5 |
| EmptyState, loading spinners, error toasts | ✅ Phase 6 |

---

## 8. Recommended Implementation Order

1. **Phase 7 – Security:** Fix Login password check, ed25519 serialization, config dir permissions.
2. **Phase 8 – Reliability:** Remove goroutine in RemoveAccountCompletely, fix guest user fallback.
3. **Phase 9 – Version:** Single source of truth for version display.
4. **Phase 10 – Polish:** Accessibility, responsive design, structured logging.

---

*Generated from codebase analysis. Last updated: March 2025.*
