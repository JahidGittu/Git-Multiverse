# GitMultiverse: Professional Improvement Roadmap

A prioritized analysis of improvements across the entire software stack.

---

## Tier 1: Critical (Security & Correctness)

### 1.1 Mask PAT/Token Input
**Problem:** Personal Access Tokens are collected with plain-text `InputString` — visible on screen and in terminal history.

**Solution:** Add `InputPassword(message string) (string, error)` using `survey.Password`; use it for PAT prompts in:
- `internal/cmd/account.go` (credential set, add-account PAT)
- `internal/cmd/auth.go` (token prompt)
- `internal/cmd/detect.go` (clone PAT)
- `internal/cmd/backup.go` (encryption password)

**Impact:** High — prevents shoulder-surfing and history exposure.

---

### 1.2 REST API Auth (if backend is exposed)
**Problem:** `AuthMiddleware` exists but is not applied; all API routes are unauthenticated.

**Solution:** Apply auth middleware to protected routes; document that the backend is for local/desktop use only. If backend is never exposed externally, document this clearly.

**Impact:** Critical if API is network-accessible; low if localhost-only.

---

### 1.3 Fire-and-Forget Goroutines in User Removal
**Problem:** `removeSSHKeyFiles()` and `cleanGlobalGitConfigForEmail()` run in goroutines without error handling. Failures are invisible.

**Solution:** Either:
- Run synchronously (simplest, acceptable for removal)
- Or collect errors in a channel and report after transaction commits

**Impact:** Medium — removal may appear to succeed while cleanup fails.

---

## Tier 2: High Priority (UX & Reliability)

### 2.1 Error Message Quality
**Problem:** Generic errors like "Failed to create account" or "Backup failed" don't help users fix issues.

**Solution:**
- Wrap errors: `fmt.Errorf("create account: %w", err)`
- Return user-friendly messages for known cases (e.g. "Account 'work' already exists")
- In frontend: extract `error.message` or `String(e)` for toast display

---

### 2.2 Frontend Error Display
**Problem:** `toast(\`Switch failed: ${e}\`, 'error')` — `e` may be an object; displays "[object Object]".

**Solution:** Create `getErrorMessage(e: unknown): string` that handles Error, string, and objects.

---

### 2.3 CredentialStore Upsert Atomicity
**Problem:** `StorePAT` uses find-then-create/save; concurrent updates could race.

**Solution:** Use DB transaction or `ON CONFLICT DO UPDATE` (SQLite upsert).

---

### 2.4 Backup Encryption Key Derivation
**Problem:** Uses `SHA256(password)` directly; vulnerable to rainbow tables.

**Solution:** Use PBKDF2 or Argon2 with salt for password-based encryption.

---

### 2.5 Master Key for Credential Storage
**Problem:** `SHA256(userID)` with no salt for encrypting PATs.

**Solution:** Consider PBKDF2/Argon2 with a stored salt, or document that user ID is already unique per device.

---

## Tier 3: Pro Polish

### 3.1 Structured Logging
**Problem:** Uses `log` only; no levels, no structured fields.

**Solution:** Introduce `zerolog` or `zap`; use levels (debug, info, warn, error); add request/operation IDs for tracing.

---

### 3.2 Version from Build
**Problem:** Version hardcoded in multiple places.

**Solution:** Use `-ldflags "-X main.Version=1.5.0"` in build; single source of truth.

---

### 3.3 Progress Indicators
**Problem:** Long operations (clone, backup, restore) have no progress feedback.

**Solution:**
- CLI: Spinner or progress bar for clone/backup
- Desktop: Progress bar in UI for backup/restore

---

### 3.4 Empty States
**Problem:** Some pages (Rules, SSH Keys) have minimal empty states.

**Solution:** Consistent empty-state pattern: icon, short message, CTA (e.g. "Add your first rule").

---

### 3.5 Loading Skeletons
**Problem:** Inconsistent loading UX across pages.

**Solution:** Reusable `PageSkeleton` component; consistent animation.

---

## Tier 4: Testing & Documentation

### 4.1 Unit Tests
**Priority services to test:**
- `CredentialStore` (StorePAT, GetPAT)
- `GitInterceptor` (DetectAccount, CloneWithAccount)
- `backup_restore` (CreateBackup, RestoreBackup, encryption)
- `commit_manager` (ListCommits, RewordCommit, BulkReauthor)

---

### 4.2 Integration Tests
- Clone flow with mock Git
- Backup → Restore round-trip
- Account add → use → status

---

### 4.3 API Documentation
**Problem:** REST API has no OpenAPI/Swagger.

**Solution:** Add OpenAPI spec; generate docs; document localhost-only usage.

---

## Tier 5: Cross-Platform & Scale

### 5.1 macOS/Linux Desktop
**Problem:** Desktop app is Windows-only (`//go:build windows`).

**Solution:** Wails supports macOS/Linux; ensure `app.go` has no Windows-specific code in shared paths; add build targets.

---

### 5.2 Pagination
**Problem:** Clone history, audit logs, commit list can grow unbounded.

**Solution:** Add `--limit` and `offset`; paginate in UI for large lists.

---

## Quick Wins (Low Effort, High Value)

| Improvement | Effort | Impact |
|-------------|--------|--------|
| Mask PAT input | 1–2 hrs | High |
| InputPassword helper | 30 min | Enables above |
| getErrorMessage() in frontend | 15 min | Better UX |
| Error wrapping in critical paths | 1 hr | Debuggability |
| Document CLI/Desktop sync | Done | User clarity |

---

## Summary

**Immediate:** Mask PAT input, fix frontend error display.

**Short-term:** Error message quality, credential store atomicity, backup encryption strength.

**Medium-term:** Structured logging, progress indicators, unit tests for core services.

**Long-term:** Cross-platform desktop, E2E tests, OpenAPI docs.
