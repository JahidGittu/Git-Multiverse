# Security Policy

## Supported Versions

Security fixes ship on the current `v3.0.x` line and are published with verified SHA-256 checksums on [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases).

## Local-First Security Design

GitMultiverse runs locally: your credentials, SSH keys, `.env` vault keys, and repository profiles never leave your machine unless you explicitly run an encrypted backup/shelf export or sync command.

- **OS-Backed Device Master Key:**
  - **Windows:** Wrapped via Win32 DPAPI (`CryptProtectData` / `CRYPTPROTECT_UI_FORBIDDEN`) with app-specific entropy (`GMK-DPAPI-V2:`) and owner-only NTFS ACLs.
  - **macOS / Linux:** Stored via macOS Keychain (`security`) or Linux Secret Service (`secret-tool`) with automatic migration from legacy file keys and exclusive `0600` file permissions + symlink/reparse-point refusal.
- **At-Rest Credential Encryption:** Personal Access Tokens and OAuth tokens in the local SQLite vault are encrypted with AES-256-GCM using PBKDF2-HMAC-SHA256-derived per-record salted keys.
- **Age-Hybrid `.env.gitm` Vault (`GITM-VAULT-VER=2`):**
  - By default, the local device recipient uses the age hybrid construction (`X25519 + ML-KEM-768`, `age1pq1...`). Explicit SSH or standard-age compatibility recipients can add classical slots; because each slot can unwrap the same DEK, any classical slot means the vault is not PQ-only.
  - V2 values use per-variable AES-256-GCM and a whole-file HMAC-SHA256. The current MAC subkey is derived with HMAC-SHA256 plus a domain-separation label and the wrapped DEK (not HKDF). The MAC covers the version, wrapped DEK, canonical recipient-spec header, encrypted format header, and ordered variable entries. The human-readable recipient-label header is not MAC-covered; scan-time metadata is unverified until decrypt/unlock validates the MAC.
  - `gitm env run` avoids materializing a plaintext `.env` file by default and blocks execution-hijacking variables (`LD_PRELOAD`, `DYLD_*`, `NODE_OPTIONS`, `PYTHONPATH`, `PATH`, etc.) unless explicitly allowed; the launched child process can still read the environment variables it receives.
- **GitHub Browser Sign-In (RFC 8628 Device Flow):** Uses a public OAuth App Client ID with **zero embedded client secrets**. Tokens are exchanged directly between your device and GitHub over HTTPS and redacted from all CLI logs and error output.
- **Credential Helper Isolation (`!gitm credential`):** Requires explicit `https` transport, checks repository/host ownership against the active folder, never leaks cached credentials from another account on vault lookup miss (`quit=1`), and clears preceding OS helpers cleanly.
- **Safe Git Subprocesses & Secret/Conflict Guards:**
  - Every Git subprocess disables `core.fsmonitor`, `core.hooksPath`, `protocol.ext.allow`, and background `gc.auto=0`.
  - URL validation rejects `ext::` helpers, UNC paths, remote `file://host` shares, embedded credentials, and lookalike hostnames.
  - `gitm commit` and `gitm push` fail closed (`exit 3`) when `.env` files, private keys, cloud/API tokens, large blobs (`>95 MB`), or unresolved merge conflict markers are detected.
- **Encrypted Backups (`GMV4`) & Device Shelf (`.gmshelf`):**
  - Disaster-recovery backups use Argon2id (`t=3, m=64 MiB, p=4`) + AES-256-GCM with AEAD-authenticated headers (`GMV4`).
  - `gitm shelf export` / `import` supports masked passphrase prompts (`-p` / `--ask-passphrase`), dry-run import by default, and strict archive path-traversal/symlink rejection.
- **Opt-In Secret-Scrubbed Telemetry (`gitm telemetry` & `cmd/backend`):** Error/crash telemetry is strictly **disabled by default** (zero disk writes until opted in). When enabled or previewed, client and backend sanitizers strip tokens, PATs, PEM blocks, Authorization headers, URL credentials, email addresses, and local user paths before local spooling or forwarding to your configured `POST /api/v1/telemetry/report` enterprise collector; triage endpoints (`GET /api/v1/telemetry/reports`, `summary`, `status`) fail closed behind JWT/API-key auth.
- **Verified Releases & Self-Updates:** All release archives ship with consolidated SHA-256 `checksums.txt`, keyless OIDC Sigstore signatures (`checksums.txt.sigstore.json`), and GitHub Artifact Build Provenance attestations (`gh attestation verify <asset> -R JahidGittu/Git-Multiverse`). `install.ps1`, `install.sh`, and `gitm update` verify SHA-256 digests before extracting or atomically replacing binaries. Windows `.exe` Authenticode (`WINDOWS_CERT_BASE64`) and macOS Apple Notarization (`MACOS_CERT_BASE64` / `APPLE_NOTARY_*`) activate automatically in release workflows once external signing certificates are configured.

## Reporting a Vulnerability

Please report security vulnerabilities privately via **GitHub Security Advisories** (`Security` → `Advisories` → `Report a vulnerability`):

https://github.com/JahidGittu/Git-Multiverse/security/advisories/new

Please include reproduction steps, affected OS/version (`gitm version`), and expected vs. actual behavior. **Never post real PATs, private keys, or credentials in public issues or pull requests.**
