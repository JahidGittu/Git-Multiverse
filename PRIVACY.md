# GitMultiverse Privacy Policy

**Effective Date:** January 2, 2027  
**Applies To:** GitMultiverse (`gitm` CLI, `GitMultiverse` Desktop Workbench, local API server, installers, and package distributions)  
**Maintainer:** Jahid Hossen ([@JahidGittu](https://github.com/JahidGittu))  
**Repository & Support:** [https://github.com/JahidGittu/Git-Multiverse/issues](https://github.com/JahidGittu/Git-Multiverse/issues)

GitMultiverse is an open-source (MIT-licensed), local-first multi-account Git identity and environment workbench. We do **not** run a central cloud tracking service, do **not** sell or rent user data, and do **not** collect your source code, commits, credentials, or secrets on developer-controlled servers.

This policy explains what data GitMultiverse stores on your computer, when external connections occur at your explicit direction, how optional redacted error telemetry works, and how you can inspect, control, or delete all data at any time.

---

## 1. Local Credential, Identity & Secret Storage

All core features operate locally on your machine. Unless you explicitly enable synchronization, run a backup/export, or invoke a remote Git operation, your data remains inside your local configuration directory:

- **Default Storage Location:** `%USERPROFILE%\.config\gitmultiverse` on Windows or `$XDG_CONFIG_HOME/gitmultiverse` (`~/.config/gitmultiverse`) on macOS and Linux (overridable via `GITM_CONFIG_DIR`).
- **Database (`gitmultiverse.db`):** Stores your configured account aliases, Git author names and emails, Git provider metadata (`github`, `gitlab`, `bitbucket`, custom), folder routing rules (`includeIf`), organization/URL matching patterns, workspace definitions, redacted activity summaries, and token references.
- **Encrypted Tokens & OAuth Credentials:** GitHub/GitLab Personal Access Tokens (PATs) and OAuth tokens are encrypted at rest inside the local SQLite store using per-record PBKDF2-HMAC-SHA256 derived keys and AES-256-GCM.
- **OS-Backed Device Master Key:**
  - **Windows:** Wrapped with Win32 DPAPI (`CryptProtectData` using app-specific `GMK-DPAPI-V2:` entropy) and owner-only NTFS ACLs.
  - **macOS & Linux:** Sealed inside the macOS Keychain (`dev.gitmultiverse.master-key`) or Linux Secret Service (`secret-tool`), with strict `0600` fallback only on headless systems without a keyring daemon.
- **Cryptographic Identities & SSH Metadata:** Your local device encryption key (`env_vault_identity.key`, `age1pq1...`) and trusted device public-key registry (`device_trust_registry.json`) are stored locally with owner-only file permissions.
- **Log Redaction:** Runtime logs, `gitm` command output, diagnostic support bundles, and error views strip detected tokens, PATs, PEM private key blocks, `Authorization` headers, URL credentials, and local user paths before display.

Read-only inspection commands (such as `gitm whoami`, `gitm auth status`, and `gitm agent signal --json`) do not create databases, keys, or background writes when no configuration exists yet.

---

## 2. Environment Files (`.env`) & Secret Material Handling

- **Local Vault Encryption (`.env.gitm`):** `gitm env lock` and auto-shadow protection encrypt `.env` values into `.env.gitm` using `age` / `age-hybrid` (`X25519 + ML-KEM-768` by default for local keys; classical slots if SSH compatibility keys are added) and AES-256-GCM with whole-file HMAC-SHA256 integrity authentication. Plaintext `.env` files remain excluded from Git tracking via `.gitignore`.
- **Execution Without Writing Plaintext `.env`:** `gitm env run -- <command>` decrypts variables into memory and passes them to the child process environment without writing an extra plaintext `.env` file to disk. (As on any OS, the invoked child process itself can read environment variables passed to it.)
- **Pre-Commit & Pre-Push Secret Guards:** `gitm commit` and `gitm push` fail closed (`exit 3`) if staged files or unpushed history contain plaintext `.env` files, private keys, API tokens, or unresolved conflict markers. Commit message helper features and redaction guards never intentionally transmit raw secrets.
- **One-Time Encrypted Secret Links (`gitm env share`):** Binds to localhost (`--loopback`) by default or optional TLS 1.3 on local Wi-Fi (`GITM_EXPERIMENTAL_LAN=1`), placing decryption keys in the URL fragment (`#...`) so keys are never sent in HTTP request paths.

---

## 3. Explicit GitHub Synchronization, Sync Folders, LAN & Backups

GitMultiverse does **not** automatically sync or upload data in the background after installation or account discovery:

- **Paused by Default (Strict Opt-In):** Newly installed or discovered local Git accounts (`Jahid` / `Work` / `Client`) are used strictly for local Git identity routing and never touch GitHub Sync Vaults while sync is `paused`.
- **Private GitHub Sync Vault (`<username>/gitmultiverse-sync-vault`):** Cloud sync runs only when you explicitly choose **Enable Sync** or run `gitm shelf policy auto|github-vault --github-account <name>` and select **one** specific GitHub account. When enabled, GitMultiverse creates and writes only to a private repository (`gitmultiverse-sync-vault`) inside that chosen GitHub account containing:
  - Public device descriptors (`devices/*.json`) holding device hostname, random device UUID, and public `age` encryption key for your explicit approval before snapshots are encrypted for a second computer.
  - Per-project encrypted `.gmshelf` snapshot bundles and manifests for repositories you explicitly add to your approved sync allowlist (`watchedRepos`). Plaintext `.env` files are never uploaded raw; only `.env.gitm` encrypted pockets are included if `autoIncludeEnv` is enabled.
  - Data stored inside your GitHub account is subject to [GitHub's Privacy Statement](https://docs.github.com/site-policy/privacy-policies/github-privacy-statement). Unapproved computers cannot decrypt future vault keys.
- **Local Sync Folder (`folder`):** Writes encrypted `.gmshelf` bundles only to the local folder path you choose (for example a OneDrive, Google Drive, Dropbox, or Syncthing directory under your own provider account).
- **Direct Wi-Fi LAN Sync (`lan-only`):** Off unless explicitly enabled (`GITM_EXPERIMENTAL_LAN=1` or explicit **LAN Pairing** opt-in); transfers encrypted bundles directly over TLS 1.3 with manual fingerprint/PIN confirmation between computers on the same local network.
- **Encrypted Backups (`gitm backup` / `restore`):** Passphrase-protected (`GMV4`, Argon2id + AES-256-GCM) archive written only to the local file path you specify.

---

## 4. Other Explicit Network Connections

GitMultiverse initiates outbound network calls only when you trigger the corresponding action:

- **GitHub / Git Hosting Authentication & Git Operations:** Browser sign-in (RFC 8628 GitHub Device Flow using a public OAuth App Client ID with zero embedded client secrets), live token permission inspection, and standard `git push` / `pull` / `fetch` communicate directly with your Git hosting provider (`github.com`, `api.github.com`, GitLab, etc.).
- **Release Update Checks (`gitm update` & Desktop Header Updater):** Contacts `https://api.github.com` and `https://github.com/JahidGittu/Git-Multiverse/releases` only when checking for or downloading SHA-256 verified updates.
- **Optional Commit Message Suggestions (`gitm commit --suggest`):** Uses local heuristics by default, or calls a local Ollama instance (`GITM_ENABLE_LOCAL_OLLAMA=1`) or explicit BYOK LLM endpoint configured by you with secrets stripped from staged diffs before prompting.

---

## 5. Opt-In Bug & Crash Telemetry (Collection, Scrubbing & Recipients)

GitMultiverse includes optional crash/bug diagnostic telemetry designed to surface CLI/UI failures without exposing personal or credential material:

- **Disabled by Default (`enabled: false`):** Zero telemetry events are queued to disk or transmitted anywhere unless you explicitly opt in (via Setup Step 1's optional checkbox, `gitm telemetry enable`, or **Settings & Health -> Security & Guards**).
- **No Built-In Developer Telemetry Server:** GitMultiverse ships with **no hardcoded developer collector URL**. When enabled without an explicit `--endpoint` (or `GITM_TELEMETRY_ENDPOINT`), redacted events remain solely in your local queue (`telemetry_queue.json`, capped at 100 entries).
- **Recipients When You Configure a Collector:** Events are transmitted only over `http://` or `https://` to the exact collector URL you or your organization explicitly configure (`GITM_TELEMETRY_ENDPOINT` / Settings collector field) using your optional collector API key.
- **Fields Collected When Opted In:**
  - Random per-install UUID (`install_id`), `event_id`, timestamp (`occurred_at`), and environment label (e.g., `production`).
  - Software metadata (`app_version`, `os`, `arch`, `surface` such as `cli` or `desktop`).
  - Grouped error metadata (`severity`, `command_or_view`, normalized `error_code`, SHA-256 grouping `fingerprint`, redacted `message`, and redacted `stack_trace`).
  - Structural navigation `breadcrumbs` (`ui.nav`, `ui.click`, `ui.modal`, `rpc.err`) capturing component/action names only — **never typed form text, file contents, source diffs, or `.env` keys/values**.
- **Automatic Scrubbing Before Spooling or Upload:** Client and collector sanitizers replace detected OAuth/PAT tokens, bearer/basic `Authorization` headers, PEM key blocks, embedded URL credentials, email addresses (`[REDACTED_EMAIL]`), and Windows/Unix home directories (`C:\Users\[REDACTED]`, `/home/[REDACTED]`) before saving locally or sending.

---

## 6. Retention, User Choices & Deletion Controls

You retain complete control over every piece of local and synced data:

| Data Type | Retention | How to Inspect, Export, Revoke, or Delete |
| :--- | :--- | :--- |
| **Opt-in telemetry** | Held locally until flushed/cleared (max 100 queued events) or sent only to your configured collector | Preview payload: `gitm telemetry sample` · Inspect queue: `gitm telemetry queue` · Turn off: `gitm telemetry disable` · Delete queue: `gitm telemetry clear` (or toggle/Clear in **Settings -> Security & Guards**) |
| **GitHub / GitLab accounts, tokens & rules** | Retained locally until you remove them | List: `gitm account list` · Remove account & stored token: `gitm account remove <name>` or `gitm account delete <id>` · Remove folder rules: `gitm rule remove --dir <path>` · Delete SSH key ref: `gitm ssh-key delete <id>` |
| **Multi-device cloud sync & peer devices** | Paused/disconnected until enabled; private vault persists in your GitHub account until disconnected or deleted | Pause or disconnect: `gitm shelf policy paused` or click **Disconnect** in **Devices & Sync** (optionally removing your device from `gitmultiverse-sync-vault`) · Revoke/purge peer device: `gitm shelf devices --purge <id>` · Delete the private `gitmultiverse-sync-vault` repo in GitHub Settings to erase all remote snapshots |
| **Environment vaults (`.env.gitm`) & checkpoints** | Stored inside each project repository / hidden Git refs until deleted | Remove local plaintext `.env` or `.env.gitm`, clean caches via **Settings -> Project Cleaner**, or remove checkpoint refs (`gitm checkpoint list` / Git refs cleanup) |
| **Complete uninstall & local data wipe** | Kept locally while installed | Run `gitm uninstall` (if PATH wrapper enabled), run the GitMultiverse uninstaller (`Uninstall-GitMultiverse.bat` / Windows **Installed apps**), and delete `%USERPROFILE%\.config\gitmultiverse` (or `$XDG_CONFIG_HOME/gitmultiverse` / `GITM_CONFIG_DIR`) plus any macOS Keychain / Linux Secret Service entry for `dev.gitmultiverse.master-key` |

---

## 7. Security

We protect locally persisted credentials, vaults, and software releases with OS-backed key storage (Windows DPAPI V2, macOS Keychain, Linux Secret Service), `age` / AES-256-GCM encryption, Argon2id backup KDFs, SHA-256 verified downloads, keyless OIDC Sigstore release signatures, and fail-closed commit/push guards. Full cryptographic details and vulnerability reporting instructions are documented in [SECURITY.md](SECURITY.md).

**Never post real tokens, private keys, or `.env` secrets in public GitHub issues.** Report security issues privately via [GitHub Security Advisories](https://github.com/JahidGittu/Git-Multiverse/security/advisories/new).

---

## 8. Policy Updates & Contact

When GitMultiverse introduces new capabilities that affect local persistence, synchronization, or diagnostics, this policy is updated alongside the corresponding release and linked from our repository and WinGet package metadata.

For privacy questions or deletion assistance, please open an issue at:  
[https://github.com/JahidGittu/Git-Multiverse/issues](https://github.com/JahidGittu/Git-Multiverse/issues)
