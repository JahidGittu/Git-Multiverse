# Design Note R1 — Local Key Material, OS Keystore & Backup KDF (`v2.5.2`)

## 1. Threat Model & Assets
- **Assets protected:** Device `.master_key` (AES-256 vault root key), `.jwt_secret`, `env_vault_identity.key` (post-quantum `age1pq1...` secret), encrypted SQLite PATs/SSH keys, and passphrase-encrypted `.enc` disaster-recovery backups.
- **Threats addressed:**
  1. Offline disk/backup theft on macOS/Linux (previously `.master_key` was stored as plaintext hex `0600`).
  2. Memory forensics / pagefile exposure on Windows after `CryptUnprotectData` (previously `LocalFree` freed plaintext without zeroing).
  3. Weak DPAPI entropy & overly permissive inherited Windows NTFS DACLs (Go `0600` does not set NTFS owner-only ACLs).
  4. Weak backup KDF (`PBKDF2-100k` + unsalted single-round `SHA-256` legacy fallback).

## 2. Design Decisions (Zero New External Dependencies)
1. **Windows (`master_key_windows.go`):**
   - Pass application-specific non-nil entropy (`GitMultiverse-DPAPI-Entropy-v2`) to `CryptProtectData`/`CryptUnprotectData` (`GMK-DPAPI-V2:` prefix).
   - Transparently unseal legacy `GMK-DPAPI:` (`nil` entropy) and trigger automatic migration (`needsMigration = true`) to V2 on next read.
   - Explicitly overwrite `raw` input slice and `outBlob.Data` (`unsafe.Slice`) with zeros before calling `windows.LocalFree`.
   - Enforce owner-only Windows NTFS DACLs (`icacls <path> /inheritance:r /grant:r *S-1-3-4:(F)` / current user SID via `windows.SetNamedSecurityInfo`) on `.master_key` and config directories.
2. **macOS & Linux (`master_key_unix.go`):**
   - Zero-CGo OS keystore integration via native system tools:
     - **macOS:** `security add-generic-password` / `find-generic-password` (service `dev.gitmultiverse.master-key`, account `default`).
     - **Linux:** `secret-tool store` / `secret-tool lookup` (`service gitmultiverse key master-key`) when D-Bus Secret Service is available.
   - Sentinel marker `GMK-KEYSTORE:v1` stored on disk when sealed in OS keystore; automatic one-time migration moves existing plaintext hex keys into the keystore.
   - Headless/SSH-only fallback: falls back to `0600` file ONLY when OS keystore is unavailable, surfacing a visible warning + `gitm doctor` finding (`IsMasterKeyInOSKeystore()`).
3. **Backup KDF (`GMV4` — `backup_restore.go`):**
   - New backups ALWAYS write `GMV4` (`magic "GMV4" || 16-byte random salt || 12-byte GCM nonce || AES-256-GCM(plaintext, AAD="GMV4"||salt)`), deriving the 32-byte key via **Argon2id** (`time=3, memory=64 MiB, threads=4, keyLen=32`) using `golang.org/x/crypto/argon2` (already in `go.mod`).
   - Derived key bytes are zeroed immediately after cipher creation.
   - Legacy `GMV3`/`GMV2`/`v1` remain **read-only** for restoring old backups (logging a deprecation warning); new backups NEVER write legacy formats.
4. **`.jwt_secret`:** Avoid creating `.jwt_secret` during read-only CLI invocations; only backend/server processes generate it lazily, sealed using the same master-key protection.
