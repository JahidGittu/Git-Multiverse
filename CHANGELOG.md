# Changelog

All notable security, reliability, UI, and CLI updates to **GitMultiverse** are recorded here.

## [3.0.19] - 2027-01-02

### Fixed
- **CI Lint Cleanup (`git_interceptor.go`):**
  - Removed the superseded `handleCloneCommand` wrapper after switching clone interception to `handleCloneCommandWithFullArgs`, keeping `golangci-lint` (`unused`) clean alongside all `-C` and modern `git clone` flag fixes from `v3.0.18`.

## [3.0.18] - 2027-01-02

### Added & Fixed
- **Privacy Policy & WinGet Policy 1.5.1 Compliance ([PRIVACY.md](PRIVACY.md)):**
  - Published a comprehensive, product-applicable privacy policy covering OS-backed local credential/key storage, `.env` vault/execution boundaries, strictly opt-in multi-device GitHub sync and exports, secret-scrubbed telemetry collection and collector recipients, retention/deletion controls, and security reporting; added `PrivacyUrl` across checked-in WinGet manifests (`3.0.0`–`3.0.3`) and updated `microsoft/winget-pkgs` PR `#512444`.
- **`git-interceptor` `-C` & Modern Clone Flags (`git_interceptor.go`):**
  - Preserved leading `-C <dir>` directory overrides when intercepting `git clone` (fixing target repo cloning, local identity configuration, and clone history paths) and added support for `--revision <rev>`, `--remote-submodules`, `--no-remote-submodules`, `--also-filter-submodules`, `--reject-shallow`, `--no-reject-shallow`, and `--no-sparse` inside `ParseCloneArgs` / `sanitizeCloneFlags`.
- **Legacy Shell `smart-clone` Wrapper Conflict Guard (`config_doctor.go`):**
  - Added `shell-git-wrapper-conflict` check and auto-fix in `gitm doctor` / Settings & Health to detect and safely clean obsolete `function git { ... smart-clone ... }` shell profile wrappers and `alias.smart-clone` entries that break `git clone --depth` / `--filter` flags.
- **CLI E2E Verification Harness (`verify-cli.ps1`):**
  - Isolated `GITM_CONFIG_DIR` cleanly per test run and updated encrypted backup/restore steps (`--include-keys --password`) so `verify-cli.ps1` exercises all 37 CLI assertions without touching user configuration.

## [3.0.17] - 2027-01-01

### Changed & Fixed
- **Strict Opt-In Multi-Device Cloud Sync (`github_vault_sync.go`, `device_trust.go`, `app.go`, `shelf.go`):**
  - While Sync is `Paused` or local-only (`folder` / `lan-only`), GitMultiverse performs zero GitHub Vault API calls, creates no vault repositories, and never surfaces remote `github-vault` peer computers—keeping auto-imported local Git push/commit accounts strictly isolated.
  - Cloud sync operations target only the single user-selected `GitHubAccount` (falling back to the single default token-backed GitHub account when unconfigured only after explicit opt-in), instead of spraying encryption keys or scanning across unrelated work/client accounts.
  - Added `App.DisconnectGitHubSyncAccount(removeSelfFromVault bool)` to pause cloud sync, clear the connected sync account, prune local remote `github-vault` device records, and optionally unregister the current machine from GitHub Vault.
- **Explicit Cloud Sync Account Picker & Calm Approval UX (`DevicesSyncView.tsx`):**
  - Added a Google-Drive-style single-account **Choose One GitHub Sync Account** modal gated behind `Enable Sync` and `Check sync` / `Sync Device Ring` when cloud sync is disconnected, plus a persistent `Private Sync Vault: @<username>` identity banner with `Switch Account` and `Disconnect` actions.
  - Replaced high-friction pending-fingerprint warnings with calm computer approval copy (`Allow Computer` / `Waiting for Approval`) while preserving cryptographic SHA-256 verification and key-change quarantine guards.

## [3.0.16] - 2027-01-01

### Fixed
- **Updater & Rate-Limit Error Clarity (`errorMessages.ts`):**
  - Scoped HTTP `403` "Push blocked (access denied)" translation in `humanizeError` strictly to Git push/remote/credential errors and handled GitHub REST API rate-limit / GitHub Releases / Vault HTTP errors cleanly so Check for Updates never displays a false "Push blocked" toast.
- **Cross-Platform Desktop Release Matching (`updater.go`, `security_regression_test.go`):**
  - Refined `matchesPlatformDesktopAsset` on macOS (`x86_64` / `arm64`) and Linux to require `desktop` bundle names (never selecting CLI `.tar.gz` archives) and extended the 403 rate-limit fallback unit test across Windows, macOS, and Linux.

## [3.0.15] - 2027-01-01

### Fixed & Improved
- **Automatic Stale & Legacy Device Pruning (`github_vault_sync.go`, `device_trust.go`):**
  - `SyncDevicePublicKeyRing` and `ReconcileGitHubVaultDevices` now automatically prune pre-`v3.0.11` unslotted (`HostSlotHash == ""`) non-trusted duplicates matching the current PC hostname, peer hostnames that have already upgraded to `HostSlotHash`, and older non-trusted duplicates of the same hostname, removing dead ghost keys from GitHub Vault (`devices/*.json`) and local `device_trust_registry.json` cleanly without requiring manual cleanup.
  - Added bounded 4-worker concurrency when fetching `devices/*.json` and `manifests/*.json` in GitHub Private Vault to avoid sequential latency stalls.
- **1-Click Auto-Restart Updater & Rate-Limit Fallback (`App.tsx`, `SystemView.tsx`, `updater.go`):**
  - Clicking **Update** in the top header or Settings now downloads, verifies SHA-256 + PE headers, and **automatically** closes, swaps, and relaunches the updated app once 100% ready—no second click required (`Restart to Update` remains as fallback for pre-staged updates on startup).
  - Added zero-quota `github.com/.../releases/latest` redirect + `checksums.txt` fallback in `CheckForUpdatesForTarget` whenever the unauthenticated GitHub REST API hits HTTP `403`/`429` rate limits on shared IPs.
- **Devices Table Filter Wrap (`DevicesSyncView.tsx`):**
  - Adjusted responsive breakpoint on the Registered Devices header bar (`lg:flex-row`) so filter pills and search stay uncrowded at `1280px` desktop window widths.

## [3.0.14] - 2027-01-01

### Security & Release
- **Preview External URL Origin Allowlist (`frontend/src/api/index.ts`):**
  - Added strict HTTPS + static origin allowlist sanitization (`sanitizePreviewExternalURL`) in `OpenExternalURL` browser-preview dispatch and semver format validation on preview URL query hints, resolving CodeQL JS alert `#33` (`js/client-side-unvalidated-url-redirection`).

## [3.0.13] - 2027-01-01

### Added
- **VS Code-Style Top-Header Background Auto-Updater (`updater.go`, `cmd/GitMultiverse/*`, `App.tsx`, `SystemView.tsx`):**
  - Added silent release check on startup and a compact VS Code-style action pill next to `+` in the top header (`Update vX.Y.Z` -> live `Updating N%` -> `Restart to Update`).
  - Downloads run asynchronously in the background while work continues; staged binaries are verified against `checksums.txt` SHA-256 and Windows PE signature headers both on download completion and immediately before restart.
  - Clicking **Restart to Update** launches an isolated `--finish-update` helper process (strictly constrained to the current binary directory, no shell execution), waits cleanly for the previous PID to exit, atomically swaps `GitMultiverse.exe` plus embedded `bin/gitm.exe` & `bin/git-interceptor.exe`, updates install markers & ARP metadata, and automatically relaunches with a post-update confirmation toast.
  - Fixed `matchesPlatformDesktopAsset` so `gitmultiverse-windows-amd64-*.exe` is no longer misclassified as a `gitm` CLI asset.

### Changed
- **Documentation & Licensing Alignment (`LICENSE`, `README.md`, `docs/*`, `installer.go`, `installertui/wizard.go`, `SetupWizardView.tsx`, `wails.json`):**
  - Unified copyright notices across `LICENSE`, native GUI/TUI installers, setup wizard, and build metadata to `2024-2027 Jahid Hossen (GitMultiverse)`.
  - Updated `README.md`, `docs/GUIDE.md`, `docs/DISTRIBUTION.md`, `docs/ARCHITECTURE_SPEC_V1.md`, `docs/OPEN_CORE_SPLIT.md`, `docs/design/env-vault-crypto.md`, and `packaging/README.md` to accurately reflect `v3.0.13` features, WinGet schema `1.28.0`, and real `internal/` package directories.

## [3.0.12] - 2027-01-01

### Improved
- **Quick Pair Code Input Polish (`api/index.ts`, `DevicesSyncView.tsx`, `DeviceShelfDrawer.tsx`):**
  - Replaced eager prefix-stripping on `gitm-lan://` inputs with shared `splitQuickLanPairCode` helper so both clipboard paste AND character-by-character typing work cleanly without losing scheme context before the 6-digit PIN is entered.

## [3.0.11] - 2027-01-01

### Improved
- **Smart Multi-Device Vault Hygiene & Auto-Replacement (`sync_router.go`, `github_vault_sync.go`, `device_trust.go`, `machine_slot_*.go`):**
  - Added privacy-preserving `HostSlotHash` (one-way digest of OS MachineGuid/HostID + profile path) so reinstalling on the same workstation automatically supersedes & deletes old `devices/<id>.json` files in `gitmultiverse-sync-vault`.
  - Added `PurgeTrustedDevice` & `PruneStaleVaultDevices` (`gitm shelf devices --prune` / `--purge <id>`) plus GitHub Vault `DELETE` support so old duplicate keys can be removed permanently instead of returning on newly installed PCs.
- **Zero-Config Same-Wi-Fi LAN Discovery & Quick Pair Codes (`lan_discovery.go`, `DevicesSyncView.tsx`, `cmd/shelf.go`):**
  - Added 1-click **Enable Wi-Fi LAN** opt-in (`SyncConfig.LanEnabled`) inside Desktop Devices & CLI (`gitm shelf policy --lan`) alongside the default-off security gate.
  - Added non-secret UDP same-subnet/multicast receiver discovery (`gitm shelf discover` / **Scan Same Wi-Fi**) and copyable `gitm-lan://<ip>:<port>#<pin>` Quick Pair Codes.
  - Fixed `DevicesSyncView.tsx` registered-device count/table mismatch and added duplicate-host indicators + 1-click **Clean Stale Duplicates** confirmation modal.

## [3.0.10] - 2027-01-01

### Security & Hardening
- **`.gmshelf` Manifest Input Hardening (`internal/services/shelf_bundle.go`, `shelf_sync_test.go`):**
  - Enforced compile-time constant-alphabet token reconstruction (`sanitizeShelfSlugToken`, `sanitizeShelfBranchName`, `sanitizeGitHexSHA`) for untrusted `env.Manifest` fields (`DeviceName`, `SnapshotID`, `Branch`, `BaseHeadSHA`) before any Git ref, branch checkout, checkpoint label, or `merge-base --is-ancestor` call, closing the remaining CodeQL `go/command-injection` traces (`#25`, `#26`).

## [3.0.9] - 2027-01-01

### Security & Hardening
- **Argon2id Recovery Signer Sealing & V1 Hash Removal (`encryption.go`, `workspace_manifest.go`, `backup_restore.go`):**
  - Upgraded `SealRecoverySignerWithPassphrase` from unsalted SHA-256 to salted Argon2id (`t=3`, `m=64 MiB`, `p=4`) + AES-256-GCM (`GMA2:` envelope with AAD binding) and added `UnsealRecoverySignerWithPassphrase`.
  - Removed the deprecated unsalted SHA-256 v1 passphrase fallback from backup decryption so unrecognized headerless blobs fail closed immediately.
- **CLI Telemetry Output Isolation & Strict LAN Repo Sanitization (`telemetry.go`, `cmd/telemetry.go`, `sync_router.go`, `shelf_bundle.go`, `pkg/git/safe_exec.go`):**
  - Split CLI status reporting (`GetTelemetryPublicStatus` -> `TelemetryPublicStatus`) away from internal API-key metadata (`HasAPIKey`) so CLI logs/JSON output never reference key fields.
  - Added compile-time constant-alphabet allowlist resolution (`sanitizeLANRepoSlug` / `resolveSafeLANTargetDir`), `git init --` option-separator enforcement, NUL/CR/LF stripping in `pkg/git.Safe*`, and TLS 1.3 + certificate validity window enforcement alongside constant-time SPKI pinning in `sendShelfOverLAN` and `FetchEphemeralEnvShare`.
- **Windows Installer Lint Hygiene (`installer.go`, `os_windows.go`):**
  - Resolved all 17 Windows `golangci-lint` findings (`errcheck`, `ineffassign`, and unused dead helpers).

## [3.0.8] - 2026-12-27

### Improved
- **Modern Layered Slate-Indigo Dark Theme (`index.css`, `Modal.tsx`, `CommandPalette.tsx`, `SystemView.tsx`, `main.go`):**
  - Replaced near-black `#0B1020`/`#111827`/`#0F1624` dark surfaces with a balanced layered Slate-Indigo palette (`#161E2E` sidebar, `#192234` header/status chrome, `#1E283B` main canvas with subtle top radial glow, `#28344C` elevated cards with top highlight shadows, and `#32415F` tactile secondary controls & hovers).
  - Defined missing `.pill-info` styling (`index.css`) and fixed `index.html` + `App.tsx` `BootShell` so compact windows like `AuthPickerView` (`520x460`) respect the user's saved Dark/Light theme instead of forcing Light mode.
- **WinGet Schema `1.28.0` Compliance (`packaging/winget/`, `submit-winget-pr.ps1`):**
  - Upgraded all WinGet manifests (`2.5.7` through `3.0.3` and PR `#512444` for `3.0.0`) from deprecated schema `1.6.0` to Microsoft's current `1.28.0` schema and validated locally with `winget validate`.

## [3.0.7] - 2026-12-27

### Fixed & Improved
- **Friction-Free Setup Agreement Flow (`SetupWizardView.tsx`):**
  - Removed the forced scroll-to-bottom lock on Setup Step 1 so the MIT License, Local-First Privacy Policy, and optional crash/bug telemetry consent checkboxes are immediately interactive as soon as the wizard opens.
- **Zero False-Positive Secret Blocks on Encrypted `.env.gitm` Ciphertext (`push_safety.go`):**
  - Fixed an edge case where random base64 characters inside encrypted `.env.gitm` headers/ciphertexts (`# GITM-DEK-AGE=`, `enc:v3:`) could accidentally match secret patterns (e.g., `AIza...`) during pre-commit or pre-push diff scanning while still blocking plaintext leaks inside tampered vaults.

## [3.0.6] - 2026-12-27

### Fixed & Improved
- **Display-Aware Window Sizing, Centering & Win11 Rounded Frames (`window_bounds.go`, `window_bounds_windows.go`, `window_bounds_unix.go`, `main.go`, `app.go`):**
  - Fixed desktop and installer windows opening oversized or growing upward above the top screen edge on `1366x768`, `1280x720`, or high-DPI Windows laptops (`150%` scaling). Added DPI-aware active monitor work-area computation (`MonitorFromWindow` + `GetMonitorInfoW` `rcWork` + `GetDpiForMonitor`) clamping desired/min/max dimensions and centering strictly inside the taskbar-free work area at startup, `OnDomReady`, and installer-to-workbench handoff (`LaunchInstalledAppAndQuit`).
  - Enabled native Windows 11 subtle rounded window corners (`DWMWA_WINDOW_CORNER_PREFERENCE = DWMWCP_ROUND` via `dwmapi.dll`) across Setup, Uninstaller, Auth Picker, and normal Workbench windows, with non-Windows fallback via `ScreenGetAll`.
- **Modern Setup & Uninstall Wizards with Scroll-to-Unlock Agreement (`SetupWizardView.tsx`, `UninstallWizardView.tsx`, `AuthPickerView.tsx`):**
  - Redesigned the Setup and Uninstall wizards using GitMultiverse's clean indigo/slate design system, subtle `rounded-[8px]` framing, responsive left step progress rail, and accurate singular/plural copy.
  - Replaced the collapsed MIT checkbox in Step 1 with a Play-Store-style scrollable **MIT License, Local-First Privacy & Bug Telemetry Policy** viewer (`scrollPercent` live progress bar + review pill) that keeps license acceptance, the optional secret-free crash/bug reporting permission toggle (synced directly with Step 2 & saved via `SaveTelemetrySettings`), and **Agree & Continue** disabled until the full agreement is scrolled to the bottom (or automatically unlocked when content fits without overflow).

## [3.0.5] - 2026-12-26

### Added & Improved
- **Full-Stack Privacy-Safe Breadcrumbs, RPC & Toast Error Capture (`telemetryBreadcrumbs.ts`, `api/index.ts`, `Toast.tsx`, `ErrorBoundary.tsx`):**
  - Added an in-memory circular breadcrumb tracker (`ui.nav`, `ui.click`, `ui.toast`, `rpc.ok`, `rpc.slow`, `rpc.err`) capped at 25 steps per report (`telemetry.go`). Input fields, passwords, tokens, emails, and user home directories are strictly excluded and scrubbed both client-side and server-side.
  - Wrapped `callGo()` to automatically capture Wails Go RPC failures (`RPC_ERROR`) and slow-operation stalls (`>= 3000ms`, `UX_SLOW_RPC`) when opted-in.
  - Upgraded `Toast` error notifications with opt-in error reporting (`TOAST_ERROR`) plus a one-click **"Queue redacted bug report"** button (`USER_REPORTED_ERROR`) that attaches the last 25 sanitized UI steps.
  - Hooked `SetupWizardView` (explicit unchecked-by-default Step 2 Opt-In consent + installer error capture in `app.go`) and added `gitm telemetry test` plus a **"Capture Breadcrumbs"** toggle in **Settings & Health -> Security & Guards**.
- **Enterprise Bug Triage & Breadcrumb Web Console (`internal/handlers/telemetry_dashboard.go`, `cmd/backend/main.go`):**
  - Added `GET /admin/telemetry` served from `cmd/backend` (zero-external-dependency CSP-hardened dashboard, strictly JWT/API-key gated) displaying KPIs (`totalOccurrences`, `uniqueIssues`, `openIssues`, `resolvedIssues`), surface/status/search filters, stacked redacted error traces, click-by-click reproduction breadcrumbs, and `Acknowledge` / `Resolve` / `Reopen` transitions.

## [3.0.4] - 2026-12-26

### Fixed & Improved
- **Accounts & Rules Fresh-Device Crash Fix (`github_scopes.go`, `github_import.go`, `credential_store.go`, `AccountsView.tsx`, `WorkspacesPanel.tsx`):**
  - Fixed a view crash (`Cannot read properties of null (reading 'length')`) triggered in **Accounts & Rules** on fresh/second devices when a GitHub PAT or credential record returned empty/null `effectiveScopes` or `cachedScopes` JSON slices. Initialized empty Go slices non-nil across `ParseGitHubScopes`, `SensitiveScopesIn`, `AccountPermissionStatus`, and `TokenPermissionRefreshResult`, and added defensive UI fallbacks across `AccountsView.tsx` and `WorkspacesPanel.tsx`.
  - Added noreply email fallback for private GitHub/GitLab emails during token import, a clear `gh`-missing message when importing tokens without GitHub CLI installed, required field validation in `CreateAccount`, and aligned `Profile Name / Alias *` validation/labels in the Guided 4-Step Setup modal.
- **Enterprise Opt-In Crash & Bug Telemetry (`internal/services/telemetry.go`, `internal/cmd/telemetry.go`, `internal/handlers/telemetry.go`, `cmd/backend/main.go`, `SystemView.tsx`):**
  - Added privacy-first, **opt-in (disabled by default)** error and panic telemetry for CLI (`gitm telemetry status|enable|disable|sample|queue|send|clear`) and Desktop (`ErrorBoundary` + `window.onerror`/`unhandledrejection` + **Settings & Health -> Security & Guards**).
  - Both client and server strip tokens, PATs, PEM blocks, Authorization headers, URL credentials, emails, and user home directories before spooling locally (`telemetry_queue.json`) or posting to a configured `cmd/backend` collector (`POST /api/v1/telemetry/report` rate-limited with `telemetry_receipts` idempotency + fingerprint aggregation; `GET /api/v1/telemetry/reports`, `GET /api/v1/telemetry/summary`, and `PATCH /api/v1/telemetry/reports/status` JWT-authenticated).
  - Added SQLite schema v7 (`PRAGMA user_version = 7`) creating `telemetry_events` and `telemetry_receipts` idempotently.

## [3.0.3] - 2026-12-26

### Fixed & Improved
- **GitLab, GitHub Org SAML SSO & Protected Branch Rescue (`working_tree.go`, `rescue.go`, `rescue_advanced.go`, `diagnostics_extra.go`):**
  - Fixed `SafePushRepo` and `AnalyzeAndDiagnoseError` precedence so `[remote rejected]` protected-branch, SAML SSO, GH013 secret scanning, and GH001 oversized-blob blocks are no longer misclassified as `non-fast-forward` (`git pull --rebase`).
  - Added accurate diagnoses and `TestRepoAuth` messages for GitLab `HTTP Basic: Access denied` (`read_repository` + `write_repository` PAT guidance), GitLab missing project errors, promptless `could not read Username` failures, protected branch rejections (`error-protected-branch`), and insufficient Fine-Grained PAT scopes / member roles (`error-pat-scope-or-role`), verified against live Git Smart-HTTP servers (`TestSafePushRepoAndTestRepoAuth_GitLabAndGitHubOrgSSOLiveHTTP`).
- **Desktop Tamper Quarantine & Row Menu Hardening:**
  - Surfaced peer device `TamperAlert` key-change quarantine warnings directly in **Devices & Sync -> Overview**, **Pending Approval** cards (`Key Changed — Quarantined` + `Re-Approve Key`), and the device inspector ([`DevicesSyncView.tsx`](frontend/src/views/DevicesSyncView.tsx)), verified end-to-end across dual isolated device sandboxes in the native `GitMultiverse.exe` WebView2 window.
  - Fixed capture-phase `scroll` event races closing portaled `Accounts` `•••` menus immediately on focus/scroll ([`AccountsView.tsx`](frontend/src/views/AccountsView.tsx)).
- **Release Supply-Chain Provenance & ARM64 Installer Fix:**
  - Added GitHub SLSA Build Provenance attestations (`actions/attest-build-provenance@v2`), keyless Sigstore Cosign OIDC signatures (`checksums.txt.sigstore.json`), ad-hoc macOS Mach-O signing fallback, and conditional Windows Authenticode (`WINDOWS_CERT_BASE64`) / Apple Notarization (`MACOS_CERT_BASE64`) hooks in [`.github/workflows/release.yml`](.github/workflows/release.yml).
  - Fixed Windows ARM64 architecture detection in [`install.ps1`](install.ps1).

## [3.0.2] - 2026-12-26

### Fixed & Improved
- **Read-Only Workspace Lookup Fix (`afa066e`):** Running `gitm workspace list`, `sync-policy get personal`, `insights personal`, `health personal`, or `clean personal` on a freshly configured database no longer fails with `attempt to write a readonly database (8)` (`PRAGMA query_only` virtual `Personal` workspace fallback while remaining strictly zero-write).
- **Project Discovery & Account Categories (Desktop + CLI):**
  - `App.ScanRepositories("")` now merges explicitly opened (`--workbench`), pinned, and workspace-bound repositories alongside watched folders so initialized/opened projects appear immediately in **Overview** and **Projects** (`tracked locally`).
  - Added `--type` (`personal`, `work`, `shared`) + `--json` output to `gitm account list` and smart category inference to `gitm account add`, along with explicit `--type` updates on `gitm account update`.
  - Normalized provider branding (`GitHub`, `GitLab`, `Bitbucket`) in Accounts, surfaced the resolved `gitm` binary path in **Settings & Health**, fixed `CommandPalette` background `inert` locking (`ESC` / outside isolation), and corrected `"approved repositories"` pluralization in **Devices & Sync**.
- **Clearer CLI Status & Prompts:** `gitm init` no longer prints `Push Auth: Ready` before an account has a token or SSH key (`Credential helper isolated`), and `gitm shelf export -p` clearly suggests `--passphrase <secret>` or `GITM_SHELF_PASSPHRASE` when invoked non-interactively.
- **Install & Platform Notes:** Added honest Windows SmartScreen, macOS Gatekeeper, and Linux WebKitGTK notes to [README.md](README.md).

## [3.0.1] - 2026-12-26

### Fixed & Improved
- **Strict Read-Only CLI Inspection (`PR #5` / `3966578`):** `gitm agent signal` and read-only config lookups now use `OpenDBReadOnlyIfExists` cleanly across empty SQLite paths, `:memory:`, and non-SQLite configs without creating or touching database files.
- **Desktop Workbench Redesign (`v3.0.1` UI Standard):**
  - Aligned the shell to dual-theme Hybrid Light (`#171D2A` navy sidebar / `#F5F7FA` canvas) and Midnight Dark tokens across Overview, Projects, Workspace, Accounts, Rules, Workspaces, Devices & Sync, and System Health views.
  - Made `Projects` filter counts and open `Workspace` sub-navigation expand inline directly under `Projects`, removed duplicate headings, and removed the solid square background around the sidebar logo.
  - Fixed `Accounts` table `•••` row action menus clipping inside scrollable tables via `createPortal` + auto flip-up, Escape/outside-click dismissal.
  - Redesigned the **GitHub Permissions & Scopes** dialog with an account header card, 2-column permission grid, explicit opt-in acknowledgment for sensitive scopes, and a 3-tab auth switcher (`Browser OAuth`, `Classic PAT`, `CLI & Custom`).
  - Replaced the vertical scroll wall in `Workspaces & Circles` Advanced mode with 5 clean sub-tabs (`Teams & Grants`, `Roles & Evaluator`, `Manifests & Vaults`, `Sync Routes`, `Health & Cleaner`) backed by `ConfirmModal` safeguards.
  - Fixed the Step 3 → Step 4 button auto-submit bug in the 4-step **Add a Git account** wizard, added outside-click/Escape auto-dismissal and grammar polish to Notifications, expanded `Ctrl+K` Command Palette search keywords, and fixed external clone preview detection.
- **Scanner Performance & Shelf Watch:** Raised per-repo scan deadlines cleanly, cached repeated `git config --show-scope` lookups, added explicit `gitm shelf watch`/`unwatch` commands, and aligned repo build/documentation versions consistently to `v3.0.1`.

## [3.0.0] - 2026-12-17

### Added & Improved
- **Scoped RBAC, Centralized `AuthorizationEngine` & Signed Workspace Manifests (`ADR-001`, `ADR-007` / Stage 2):**
  - Added Workspace Teams (`workspace_teams`, `workspace_team_members`), Projects (`workspace_projects`, `project_grants`), scoped `allow`/`deny` Role Bindings (`role_bindings`, SQLite `PRAGMA user_version = 4`), Ed25519 signer keys (`workspace_signer_keys`), and monotonic hash-chained threshold manifests (`signed_manifest_versions`) with offline passphrase recovery sealing.
  - Enforced strict Separation of Duties in [`internal/services/authz_engine.go`](internal/services/authz_engine.go): Workspace `owner`/`head`/`admin` privileges never implicitly grant `vault.secret.decrypt`, and mandatory `DENY` overrides broad `ALLOW`.
  - Added Simple vs Advanced governance cockpit in [`WorkspacesPanel.tsx`](frontend/src/views/WorkspacesPanel.tsx) plus `gitm workspace team | project | grant | role | authz | manifest` commands.
- **Metadata-Bound Vault v3, Device PQ Key Enrollment, Offboarding Rotation & Break-Glass `Access Lease` (`ADR-008` / Stage 4):**
  - Added Vault v3 dotenv envelope (`# GITM-VAULT-VER=3`, `# GITM-META=`, per-variable `enc:v3:` AES-256-GCM AAD commitment over `VaultObjectMetadata`, `CipherDigest`, and `GITM-MAC`) in [`internal/services/env_vault.go`](internal/services/env_vault.go) with strict downgrade refusal while keeping V1/V2 decryption compatibility.
  - Added Workspace-enrolled PQ `age` device keys (`enrolled_vault_devices`, separate from Git SSH transport keys), tracked vaults (`workspace_vaults`), offboarding subject revocation + DEK/epoch rotation tracking, and time-limited `vault_access_requests` / `vault_access_leases` (`PRAGMA user_version = 5`).
  - Added `gitm workspace device | vault | lease | offboard` commands and [`EnvPanel.tsx`](frontend/src/views/EnvPanel.tsx) classification badges (with explicit unverified-until-unlock metadata caveat).
- **Per-Workspace Sync Destination Allowlists, Offline Trust Refresh & Conflict-Safe Handoff (`ADR-009` / Stage 5):**
  - Added `workspace_sync_routes` and `sync_transfer_sessions` (`PRAGMA user_version = 6`) enforcing workspace-level destination allowlists (`lan-direct`, `github-vault`, `sync-folder`, `pro-relay`), allowed GitHub accounts/folders, `.env` handoff restrictions, scoped Workspace device key encryption, and `RefreshWorkspaceTrustBeforeSync`.
  - Added base SHA and local uncommitted edit collision detection in [`internal/services/shelf_bundle.go`](internal/services/shelf_bundle.go) with explicit `--conflict=abort-safe` and `--conflict=keep-both` (preserving local edits & `.env` while saving incoming collisions under `.gitmultiverse/conflicts/`) plus 3 new Go fuzz targets (`FuzzInspectVaultMetadataHeader`, `FuzzVerifySignedWorkspaceManifestJSON`, `FuzzSanitizeAllowedSyncDestinations`).
- **Redacted Activity Insights, Project Health & Dry-Run Safe Artifact Cleaner (`ADR-010` / Stage 7):**
  - Added [`internal/services/workspace_productivity.go`](internal/services/workspace_productivity.go) and `gitm workspace insights | health | clean` (dry-run by default, symlink/source/env-protected cleanup limited strictly to `.gitmultiverse/conflicts/*` and leftover `.gmshelf` files) plus Stage 7 UI panel inside [`WorkspacesPanel.tsx`](frontend/src/views/WorkspacesPanel.tsx).

### Security
- **Zero Dependabot Alerts & Frontend Preview Hardening:** Removed `localStorage.setItem` from browser preview fallbacks in [`frontend/src/api/index.ts`](frontend/src/api/index.ts), closing the 2 JS CodeQL `js/clear-text-storage-of-sensitive-data` alerts (`#30`, `#31`) verified clean across CodeQL (`Analyze (go)`, `Analyze (javascript-typescript)`, `Analyze (actions)`).

## [2.6.4] - 2026-12-17

### Added & Improved
- **Unified Deterministic `ContextResolver` Engine & `LocalWorkspace` Foundation (`ADR-006` / Stage 1):**
  - Added `workspaces`, `workspace_memberships`, and `workspace_repo_bindings` schema (`PRAGMA user_version = 3`) in [`internal/models/workspace.go`](internal/models/workspace.go) and [`internal/config/config.go`](internal/config/config.go) with idempotent upgrade from SQLite v2 databases.
  - Added segment-boundary deterministic path resolver ([`internal/services/context_resolver.go`](internal/services/context_resolver.go)) handling Windows case folding, symlinks/junctions, linked worktrees (`git worktree`), conflicting bindings, multi-remote hints, inactive/expired memberships, and fail-closed `RequireSensitiveAuth`.
  - Added `Restrictive-Wins` outbound sync isolation in [`internal/services/sync_router.go`](internal/services/sync_router.go): blocks transfers on paused workspaces, prevents isolated Client/Organization workspaces from falling back to unverified or Personal GitHub Vault accounts, and exposes `gitm workspace` (`list`, `create`, `assign`, `resolve`) + `gitm status` readout + Desktop header workspace pill & switcher ([`WorkspaceView.tsx`](frontend/src/views/WorkspaceView.tsx)).
- **Release Gate & ADR Registry ([`docs/ADR_AND_RELEASE_GATE.md`](docs/ADR_AND_RELEASE_GATE.md)):** Tracks verified capabilities and exact release checks cleanly.

## [2.6.3] - 2026-12-17

### Added & Improved
- **First-Class `External / Unassigned` Clone Mode (`ADR-005`):** Added `CloneUnassigned`, `gitm clone --external`, and `__external__` account mode in the Clone Modal so third-party repositories can be cloned cleanly without inventing synthetic Git author identities or polluting owned account lists.
- **Safety & Reliability Hardening (`ADR-002`–`ADR-004`):** Preserved default-deny allowlist sync (`selected` scope + explicit `WatchedRepos`), device trust approval/tamper quarantine, slotted hybrid PQ/classical DEK wrapping, and zero disk writes on read-only CLI commands.

## [2.6.2] - 2026-12-16

### Added & Improved
- **Origin Ownership Classifier (`repo_scanner.go` & Overview):** Third-party repositories cloned with plain `git clone` (inheriting global config without local binding or account/org rules) now classify cleanly as `External / Cloned` with their remote owner badge (`External · @owner`) and optional 1-click **Bind Account** selector instead of polluting your personal account lists.
- **Google-Drive-Style `.git` Sync Scope & Whole-PC Discovery (`SyncScopePickerModal`, `DiscoverGitRepos`):** Sync stays safely paused until you explicitly approve `.git` repositories. Includes bounded **"Scan Whole PC (All Drives)"** and **"Scan Specific Folder..."** discovery, one-click **"Select My Repos Only"** exclusion of external clones, and `"Auto-watch new gitm init/clone repos"` opt-in.
- **Smart Team `.env.gitm` Sharing (`DiscoverRepoTeammates`, `gitm env lock/rotate --team`, `EnvPanel`):** Automatically discovers GitHub repository collaborators (with safe git-history fallback) and resolves their `ssh-ed25519` key readiness so you can encrypt `.env.gitm` for **all ready teammates** OR toggle **individual collaborators**, with explicit rotation warnings when revoking access.
- **Live `.env` Drift Detection & Edge-Case Guards:** Detects unsynced plaintext `.env` edits against `.env.gitm` in scans and UI (`Unsynced Changes vs .env.gitm`), auto-shadows `.env` before `gitm commit`, aborts cleanly instead of creating an empty commit if `git add -f .env` leaves zero staged diff, and wires `--auto-shadow` + hooks on `gitm clone`.
- **1-Click Root-Hash Resume (`LocalMatchPath`):** Matches incoming GitHub Private Vault snapshots by `RepoFingerprint` to existing local checkouts for 1-click dry-run preview & resume in CLI (`gitm shelf pull <repo>`) and Desktop UI.
- **Debounced CLI & Hook Auto-Commit Sync:** Wires debounced `AutoOnCommit` sync into `gitm commit` and `post-commit` hooks (instant no-op when paused, disabled, rebasing, or outside `watchedRepos`).
- **Vault Crypto-Mode Classifier & Badges (`env_vault.go`, `gitm env`, `EnvPanel`):** Classifies `.env.gitm` recipient sets as `pq-only`, `mixed-pq-non-pq`, `non-pq-only`, or `unknown` from canonical `GITM-RECIPIENT-SPECS` headers (never spoofable display headers), emits CLI warnings on non-PQ/mixed recipients, clarifies `--allow-classical` help text, and displays truthful UI badges explicitly noting scan-time metadata is unverified until V2 MAC verification on unlock.
- **V2 Integrity Tests & Architecture Specifications (`core_p0_regression_test.go`, `docs/ARCHITECTURE_SPEC_V1.md`, `docs/design/env-vault-crypto.md`):** Adds header-tampering MAC regression coverage (`GITM-RECIPIENT-SPECS` / `GITM-ENC-FORMAT`) and crypto-mode classification tests, refines security claim boundaries across `README.md`, `docs/GUIDE.md`, and `SECURITY.md` (`HMAC-SHA256` subkey + `PBKDF2-HMAC-SHA256` token store, accurate `env run` and HTTP `403` wording), and publishes the `v1.0` architecture & vault crypto specs.

### Fixed
- **Org/Client Repo Pre-Commit Wrong-Email Blocker (`hook.go` & `gitm detect --account`):** Repositories bound via `gitm init --account work` or `gitm use` now block wrong commit emails even when the org remote has no saved URL pattern.
- **Tokenless `gitm init` / `gitm clone` Credential Helper (`profile_switcher.go`, `git_interceptor.go`):** Ensures global `!gitm credential` isolation applies cleanly for HTTPS/non-SSH bindings even before a PAT is stored so pushes never leak silently into stale OS credential managers.
- **Honest Sync Copy & UI Version Consistency:** Surfaces `GITM_EXPERIMENTAL_LAN=1` gate clearly in Device Shelf LAN controls and syncs `2.6.2` metadata across CLI, Desktop, Wails, and build scripts.

## [2.5.8] - 2026-12-14

### Security
- **Zero Dependabot Vulnerabilities:** Patched Go security advisories (`github.com/jackc/pgx/v5 v5.9.2`, `github.com/labstack/echo/v4 v4.16.3`), upgraded Desktop UI toolchain to Vite `8.4.2`, and removed unused `react-router-dom` (`npm audit`: `0` vulnerabilities).
- **URL Path-Traversal Hardening (`pkg/git/url_parser.go`):** Strictly blocked `..` traversal segments across local and SCP-style SSH repository URLs (discovered & verified by `FuzzParseURL` across ~880k executions).
- **CodeQL Security Hardening:** Added explicit minimal `permissions: contents: read` in CI, migrated frontend preview/log IDs to Web Crypto (`crypto.getRandomValues`), replaced email domain substring matching with exact domain verification, enforced minimum `2048`-bit RSA SSH keys, removed dead `HashPassword` helper, sanitized untrusted `.gmshelf` branch/snapshot refs before Git invocation, and enforced fail-closed TLS SPKI pinning inside `VerifyPeerCertificate` for LAN peer pushes.
- **Fast Multi-Arch GHCR Docker Releases:** Fixed GHCR image naming (`ghcr.io/jahidgittu/git-multiverse`) and upgraded `Dockerfile.build` to native `$BUILDPLATFORM` Go cross-compilation (`linux/amd64` + `linux/arm64` in ~41s).

## [2.5.7] - 2026-12-14

### Added & Improved
- **Multi-Arch Docker Publishing (`ghcr.io/jahidgittu/gitm`):** Automated non-root `linux/amd64` + `linux/arm64` container builds with embedded version metadata on every tagged release.
- **Distribution Packaging & Automation:** Added validated Microsoft WinGet (`1.6.0`), Chocolatey, and Arch Linux AUR (`x86_64` + `aarch64`) manifests, a one-command WinGet PR helper (`scripts/submit-winget-pr.ps1`), optional WinGet release automation, and verified `go install ...@main` instructions.
- **Open-Source Hygiene & Security Policy:** Updated `README.md`, `SECURITY.md` (`v2.5.x` cryptography), added `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, GitHub Issue/PR templates, and sanitized preview paths across docs and browser preview mocks.

## [2.5.6] - 2026-12-14

### Fixed
- **Safe Git plumbing (`pkg/git/safe_exec.go`):** Disabled background `gc.auto=0` across all safe Git subprocesses so detached `git gc --auto` never races with concurrent operations or temporary repo cleanup on macOS/Windows.
- **Windows NTFS checkpoint reliability (`internal/services/checkpoint.go`):** Placed temporary checkpoint index files inside `gitInfo.GitDir` using forward-slash `GIT_INDEX_FILE` paths and added retry backoff around `git read-tree HEAD` to prevent transient Windows NTFS/antivirus `index.lock` errors.

## [2.5.5] - 2026-12-14

### Added
- **100% Native Zero-`gh` GitHub Browser Sign-In:** Embedded GitMultiverse's public GitHub OAuth App Client ID (`RFC 8628` Device Flow — zero client secret, zero external `gh` CLI required) with automatic one-time code clipboard copy across `gitm auth login`, `gitm auth github --device-flow`, `gitm init`, `gitm use`, `gitm push` 403 recovery, and the Desktop App (`GITM_GITHUB_CLIENT_ID` / `--client-id` override still supported).
- **Masked Shelf Passphrase Prompts (`--ask-passphrase` / `-p` & `GITM_SHELF_PASSPHRASE`):** `gitm shelf export` and `gitm shelf import` support interactive masked passphrase prompts (and auto-prompt on passphrase-locked `.gmshelf` imports) so passphrases never need to appear in shell history or terminal recordings.

## [2.5.4] - 2026-12-14

### Added
- **Modern Interactive CLI (`gh` / `create-next-app` workflow):**
  - `gitm auth login`: Unified interactive sign-in wizard supporting 1-click Browser login (via GitHub CLI `gh` when installed), guided Personal Access Token setup with pre-filled browser link (works cleanly without `gh`), GitHub Device Flow, local identity import, and manual profile creation.
  - `gitm auth status`: Read-only authentication overview (zero disk writes on empty HOME) showing every account's HTTPS token and SSH key readiness.
  - Inline `+ Sign in / Add a new GitHub or GitLab account` option directly inside `gitm init` and `gitm use` account pickers.
  - Self-healing `gitm push` recovery: clearly separates definitive `401`/`403`/SSH auth failures from ambiguous `Repository not found` (possible URL typo vs private repo under another account), lets you sign in / switch / refresh inline, binds the repo permanently only after auth succeeds, and retries push automatically.
- **Package Manager Distribution:** Enabled automatic Homebrew (`JahidGittu/homebrew-tap`) and Scoop (`JahidGittu/scoop-bucket`) manifest publishing and updated manifests to `v2.5.4`.

### Hardened (Release Readiness Audit)
- **Cancel Safety:** Cancelling (`Ctrl+C` or `Cancel`) during `gitm init`, `gitm use`, `gitm auth login`, `gitm credential`, or `gitm push` recovery leaves prior `.git/config` and account state untouched.
- **Zero Token Leaks:** Added `RedactSecretsFromText` & `RedactURLCredentials` across GitHub/GitLab API error handlers, CLI auth flows, and `gitm push` retry output so raw PATs or embedded URL credentials never appear in terminal logs.
- **Cross-OS Clean Output:** Zero raw ANSI escape sequences when `NO_COLOR=1` or running in non-TTY / CI environments.

## [2.5.3] - 2026-12-14

### Fixed
- **macOS Keychain hang prevention (`master_key_unix.go`):** Bounded `security` / `secret-tool` keystore calls with a 3s timeout (`CommandContext` + `WaitDelay`) and skipped OS keystore prompts in headless CI, SSH sessions, and isolated `GITM_CONFIG_DIR` sandboxes.
- **macOS SIP system symlinks (`env_vault.go`):** Allowed immutable macOS root symlinks (`/var` → `private/var`, `/tmp` → `private/tmp`, `/etc` → `private/etc`) in `EnsureRegularSafeFileWithLimit` while continuing to block all user-controlled symlink/junction ancestors.
- **Windows NTFS checkpoint reliability (`checkpoint.go`):** Canonicalized checkpoint temp index paths and added retry backoff for transient NTFS/AV `index.lock` contention during `git write-tree`.
- **Release & CI:** Added native Apple Silicon (`macos-15` / `arm64`) desktop builds to release & CI workflows and eliminated parallel `git.exe` test TOCTOU races.

## [2.5.2] - 2026-12-14

### Breaking Changes
- **`gitm shelf import` is now dry-run by default:** Running `gitm shelf import <file>` previews conflicts, skipped files, and repo state without touching your working tree. Pass `--apply` to unpack changes, and `--force` if overwriting a dirty working tree (an automatic pre-apply checkpoint is created first).
- **Commit & push secret guards fail closed (exit code `3`):** `-y`, `CI=true`, `GITM_NONINTERACTIVE=1`, and `--no-verify` no longer bypass staged or unpushed `.env`/secret detection. Use the explicit `--allow-secrets` flag if intentionally committing test fixtures.
- **Conflict markers block commits (exit code `3`):** Commits with unresolved merge/rebase/cherry-pick/revert conflicts or leftover `<<<<<<<` / `>>>>>>>` conflict markers are blocked unless `--allow-conflict-markers` is passed. Lone Markdown `=======` underlines are never flagged.
- **LAN sync & LAN `env share` are `[experimental]`:** Direct LAN pairing/receive/send and non-loopback `gitm env share` require `GITM_EXPERIMENTAL_LAN=1`. Non-loopback `gitm env share` defaults to ephemeral self-signed HTTPS with an SPKI pin (plain HTTP requires `--insecure-lan`). Loopback `gitm env share --loopback`, `.gmshelf` export/import, and Sync Folder routing remain enabled by default.
- **`.env.gitm` upgraded to `GITM-VAULT-VER=2` (PQ-only default + whole-file MAC):** New locks/rotations encrypt values as `enc:v2:` with key-committed AAD, append an HKDF-derived whole-file HMAC-SHA256 (`# GITM-MAC=`), enroll ONLY the machine's post-quantum `age1pq1...` key by default (classical local `~/.ssh/*.pub` opt-in via `--allow-classical`), cap DEK slots (`max 16`, max `1` scrypt), and strictly reject plaintext injection or tampering on decrypt/`env run`. Legacy `GITM-VAULT-VER=1` vaults remain readable and upgrade automatically on next lock/rotate.
- **`gitm env run` blocks dangerous execution-hijacking variables (exit code `3`):** `LD_PRELOAD`, `LD_LIBRARY_PATH`, `DYLD_*`, `NODE_OPTIONS`, `PYTHONPATH`, `PATH`, etc. are blocked unless `--allow-dangerous` is explicitly passed.
- **Go module path aligned & CLI entrypoint moved to `cmd/gitm`:** `go.mod` now uses `github.com/JahidGittu/Git-Multiverse` with entrypoint `cmd/gitm`, enabling `go install github.com/JahidGittu/Git-Multiverse/cmd/gitm@latest`.
- **`gitm env lock` and `gitm env rotate` preserve existing teammates by default:** Re-locking or rotating an existing `.env.gitm` no longer evicts previously authorized recipients. Removing a recipient now requires `--remove <id>` or `--replace-recipients`.
- **Per-worktree checkpoint ref namespace:** New checkpoints are stored under `refs/gitm-checkpoints/<worktree-id>/<id>` so linked worktrees never overwrite or restore across each other's checkpoints without `--force`. Legacy flat `refs/gitm-checkpoints/<id>` refs remain readable.
- **Non-interactive CLI commands fail cleanly instead of hanging or silently exiting `0`:** Commands requiring confirmation or account selection without a TTY exit non-zero and name the exact flag (`--yes`, `--account`, `--force`, `--move`). Unknown subcommands on group commands exit with code `2`.

### Security & Data-Safety Fixes
- **Vault & Backup Crypto (R1/R6):** Windows master key upgraded to DPAPI V2 with app-specific entropy (`GMK-DPAPI-V2:`) and owner-only NTFS DACL; Unix master key integrates macOS Keychain (`security`) / Linux Secret Service (`secret-tool`) with automatic legacy migration; encrypted backups upgraded to `GMV4` Argon2id (`t=3, m=64 MiB, p=4`); `--include-keys` backups now include the post-quantum `.env` vault identity and refuse to silently drop stored PATs without `--without-tokens`.
- **Safe Git Subprocesses & URL Validation (T4/R4):** All Git subprocesses disable `core.fsmonitor`, `core.hooksPath`, and `protocol.ext.allow`; URL parser blocks UNC paths, remote `file://host` shares, embedded passwords, and lookalike provider hostnames; `git clone` flags enforced via strict allowlist; Windows reparse-point detector recognizes WSL symlinks (`0xA000001D`) and OneDrive placeholders cleanly; support bundle sanitizer redacts single-token URLs, PEM blocks, JWTs, DB URIs, and user paths.
- **Secret & Checkpoint Leakage Fixed (T1/R7):** Pre-commit and pre-push scanners detect full OpenSSH/RSA/EC/PKCS8 PEMs, OpenAI/Anthropic/Firebase/Stripe/AWS/GitHub/GitLab/Slack tokens, `.tfvars`/`.tfstate`/`kubeconfig`/keystores, and committed-then-deleted secrets across the full push range. Checkpoints filter sensitive files *before* `git update-index` so `.env` blobs never enter `.git/objects/`.
- **Updater Self-Check Fixed (T3):** `gitm update` strictly selects CLI OS/arch archives (never overwriting `gitm.exe` with the Wails desktop `.exe`), verifies SHA-256 against `checksums.txt`, pre-flights `<staged> --version`, and swaps atomically with rollback.
- **Signed Commit & Account Switch Hygiene (R10/R14):** `gitm fix --apply` detects GPG/SSH signed commits across the rewrite range and refuses stripping signatures unless `--strip-signatures` or `--resign` is given. Switching accounts atomically sets or unsets every identity-bound local key (`user.name`, `user.email`, `user.signingkey`, `gpg.format`, `commit.gpgsign`, `core.sshCommand`, `credential.*`). Remote rewrites preserve GitLab, Bitbucket, Azure, self-hosted hosts, and custom `~/.ssh/config` aliases.
- **Hooks, Offboarding & Uninstall (R5/R11):** Removed `--no-verify` bypass hints from hooks, added `GITM_STRICT=1` and `GITM_AGENT_STRICT=1` guardrails, added global hook forwarders that preserve and restore previous `core.hooksPath`, restricted `providerToHosts("other")` to the account's own host, limited SSH config cleanup strictly to `# BEGIN GitMultiverse:` blocks, and fixed PowerShell/Unix profile cleanup so zero dangling braces remain.
- **Large Untracked File OOM Fixed (R17):** GUI diff previews stat files first and return metadata only for untracked files over 1 MiB.

### CLI & Ergonomics Polish
- Unified `config.Dir()` (`GITM_CONFIG_DIR` -> `XDG_CONFIG_HOME/gitmultiverse` -> `~/.config/gitmultiverse`) and guaranteed zero disk writes from read-only commands (`status`, `whoami`, `doctor`, `rule list`, `version`).
- Added `gitm version`, `gitm checkpoint diff <id>`, `gitm checkpoint restore <id> -- <path>`, `gitm env fetch <url> --pin <spki>`, `gitm commit --amend --reset-author`, and atomic `gitm undo --move <branch>`.
- Fixed `gitm doctor` honesty (never green `ssh-connectivity` without `~/.ssh`, non-zero exit on `FAIL` / `--exit-code=warn`, corporate proxy & custom CA detection, legacy v2.5.1 flat checkpoint warning).
- Fixed `gitm rule add` to write the exact same profile config (`DisplayName`, `[credential]`, `core.sshCommand`, signing) as `init`/`use`/`clone`, and display `[MISSING]` for deleted folders.
- Added configurable `GITM_LLM_TIMEOUT` (default `60s`), unstaged working-tree fallback for `gitm commit --suggest`, short-ID/unique-prefix lookup for `gitm ssh-key delete`/`show`, same-volume sync-folder staging, monotonic snapshot pruning, and Git LFS pointer warnings.

### Migration Notes
1. **Clean up legacy v2.5.1 checkpoints:** Repositories that ran `gitm checkpoint save` on `v2.5.1` or earlier may retain `.env` blobs inside `.git/objects/` referenced by flat `refs/gitm-checkpoints/<id>` refs. Run `gitm doctor` inside each repository to detect legacy flat checkpoint refs; if found, prune them (`git for-each-ref --format="%(refname)" refs/gitm-checkpoints/ | xargs -r -n1 git update-ref -d && git gc --prune=now`) and rotate any secrets that were present.
2. **Unix master key migration:** Existing plaintext `~/.config/gitmultiverse/.master_key` files are migrated automatically into macOS Keychain or Linux Secret Service on next access.
3. **Legacy backups:** `GMV3` / `GMV2` / v1 backups remain readable for restore with a deprecation notice; newly created encrypted backups use `GMV4` (Argon2id).
