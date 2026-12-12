# Security Policy

## Local Vault Cryptography & Isolation Architecture

GitMultiverse is designed local-first: credentials, SSH keys, and configuration profiles never leave your device unless you explicitly opt in to future Team/Cloud features or create an encrypted backup.

- **Device Master Key Wrapping:** On Windows, `.master_key` in `~/.config/gitmultiverse/` is wrapped with Win32 DPAPI (`CryptProtectData` / `CRYPTPROTECT_UI_FORBIDDEN`, `GMK-DPAPI:` prefix) and created atomically with `0600` ACL/permissions. On Unix systems, keys are written with exclusive `0600` permissions and symlink checks.
- **Encrypted Tokens & Keys:** Personal Access Tokens and OAuth tokens stored in the local vault are encrypted at rest with AES-256-GCM using HKDF-derived keys bound per-record.
- **Credential Helper Isolation (`!gitm credential`):** Git credential protocol requests require explicit `https` transport, reject external host/repo mismatches against the working tree, never emit cached credentials when bound vault lookup fails (`quit=1`), and reset preceding OS helpers cleanly.
- **Config & Path Injection Hardening:** External remote URLs containing `ext::` or `::` helpers are blocked; `git-interceptor` sanitizes dangerous clone flags (`-u`, `--upload-pack`, `--template`, `--config-env`, malicious `-c`); directory `includeIf` profiles escape config values and verify profile paths stay strictly inside `profiles/`.
- **Encrypted Backups (`GMV3`):** Password-protected backups use PBKDF2-SHA256 (`100,000` iterations) + AES-256-GCM with header and salt authenticated via AEAD AAD (`GMV3`, backward-compatible read support for legacy `GMV2`), failing closed when a password is supplied against unencrypted payloads.
- **Signed Checksums for Releases & Updates:** `install.ps1`, `install.sh`, and `gitm update` verify SHA-256 digests against release `checksums.txt` before extracting or replacing binaries.

## Reporting a Vulnerability

Please open a **private GitHub Security Advisory** (`Security -> Advisories -> Report a vulnerability`) in the repository and attach steps to reproduce cleanly (never commit real PATs, SSH private keys, or secrets to public issues or PRs).
