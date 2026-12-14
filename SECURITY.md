# Security Policy

## Supported Versions

Security fixes are released on the latest `v2.5.x` minor line and published with verified SHA-256 checksums on [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases).

## Local-First Cryptography & Isolation Architecture

GitMultiverse is designed **local-first**: your Git credentials, SSH keys, `.env` vault keys, and repository profiles never leave your machine unless you explicitly export an encrypted backup/shelf or opt into a share command.

- **OS-Backed Device Master Key:**
  - **Windows:** Wrapped via Win32 DPAPI (`CryptProtectData` / `CRYPTPROTECT_UI_FORBIDDEN`) with app-specific entropy (`GMK-DPAPI-V2:`) and owner-only NTFS ACLs.
  - **macOS / Linux:** Stored via macOS Keychain (`security`) or Linux Secret Service (`secret-tool`) with automatic migration from legacy file keys and exclusive `0600` file permissions + symlink/reparse-point refusal.
- **At-Rest Credential Encryption:** Personal Access Tokens and OAuth tokens in the local SQLite vault are encrypted with AES-256-GCM using HKDF-derived per-record keys.
- **Post-Quantum `.env.gitm` Vault (`GITM-VAULT-VER=2`):**
  - Values are encrypted with `age` post-quantum hybrid recipients (`mlkem768x25519` / `age1pq1...`) by default (`enc:v2:` with key-committed AAD), protected by an HKDF-derived whole-file HMAC-SHA256 (`# GITM-MAC=`) that rejects tampering or plaintext injection on `unlock` / `env run`.
  - `gitm env run` injects decrypted values directly into child process memory without writing a plaintext `.env` file to disk, and blocks execution-hijacking variables (`LD_PRELOAD`, `DYLD_*`, `NODE_OPTIONS`, `PYTHONPATH`, `PATH`, etc.) by default (`exit 3`).
- **GitHub Browser Sign-In (RFC 8628 Device Flow):** Uses a public OAuth App Client ID with **zero embedded client secrets**. Tokens are exchanged directly between your device and GitHub over HTTPS and redacted from all CLI logs and error output.
- **Credential Helper Isolation (`!gitm credential`):** Requires explicit `https` transport, checks repository/host ownership against the active folder, never leaks cached credentials from another account on vault lookup miss (`quit=1`), and clears preceding OS helpers cleanly.
- **Safe Git Subprocesses & Secret/Conflict Guards:**
  - Every Git subprocess disables `core.fsmonitor`, `core.hooksPath`, `protocol.ext.allow`, and background `gc.auto=0`.
  - URL validation rejects `ext::` helpers, UNC paths, remote `file://host` shares, embedded credentials, and lookalike hostnames.
  - `gitm commit` and `gitm push` fail closed (`exit 3`) when `.env` files, private keys, cloud/API tokens, large blobs (`>95 MB`), or unresolved merge conflict markers are detected.
- **Encrypted Backups (`GMV4`) & Device Shelf (`.gmshelf`):**
  - Disaster-recovery backups use Argon2id (`t=3, m=64 MiB, p=4`) + AES-256-GCM with AEAD-authenticated headers (`GMV4`).
  - `gitm shelf export` / `import` supports masked passphrase prompts (`-p` / `--ask-passphrase`), dry-run import by default, and strict archive path-traversal/symlink rejection.
- **Verified Releases & Self-Updates:** All release archives ship with consolidated SHA-256 `checksums.txt`. `install.ps1`, `install.sh`, and `gitm update` verify digests before extracting or atomically replacing binaries.

## Reporting a Vulnerability

Please report security vulnerabilities privately via **GitHub Security Advisories** (`Security` → `Advisories` → `Report a vulnerability`):

https://github.com/JahidGittu/Git-Multiverse/security/advisories/new

Please include reproduction steps, affected OS/version (`gitm version`), and expected vs. actual behavior. **Never post real PATs, private keys, or credentials in public issues or pull requests.**
