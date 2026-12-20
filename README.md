<p>
  <img src="assets/brand/logo-512.png" alt="GitMultiverse Logo" width="60" height="60" />
</p>

# GitMultiverse

**One Developer. Multiple Accounts. Complete Control.**

Isolate multi-account Git identities to reduce wrong-account and identity collisions, protect `.env` secrets with an age-based encrypted vault, snapshot pre-AI edits outside branch history, and move unfinished work across laptops with encrypted `.gmshelf` bundles — all from one local-first CLI (`gitm`) and cross-platform Desktop Workbench.

[![CI](https://github.com/JahidGittu/Git-Multiverse/actions/workflows/ci.yml/badge.svg)](https://github.com/JahidGittu/Git-Multiverse/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/JahidGittu/Git-Multiverse?display_name=tag&sort=semver)](https://github.com/JahidGittu/Git-Multiverse/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-22c55e.svg)](LICENSE)
[![Platforms](https://img.shields.io/badge/Platforms-Windows%20%7C%20macOS%20%7C%20Linux-475569)](https://github.com/JahidGittu/Git-Multiverse/releases/latest)

---

## Video Walkthrough (Bangla)

https://github.com/user-attachments/assets/d8a22ead-249c-47b3-afdb-d86ba8c29442

> **Full HD (1080p):** [Download / Watch `GitMultiverse-Demo-BN-1080p.mp4`](https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.0/GitMultiverse-Demo-BN-1080p.mp4) · High-level product walkthrough in Bangla — see [Feature Status (`v3.0.0`)](#feature-status-v300) and [Security Claim Boundaries](#security-claim-boundaries) below for exact current capabilities and limits.

---

## 10-Second Quick Start

Only **Git** (`2.25+`) is required — no external `gh` CLI, Go, or Node runtime needed.

```bash
# 1. Sign in directly from your browser (native GitHub Device Flow — zero gh CLI required)
gitm auth login

# 2. Initialize or bind any folder (zero-command .env auto-shadow enabled automatically!)
gitm init ./client-app --account work
gitm use personal

# 3. Normal git commit auto-encrypts changed .env -> .env.gitm while keeping disk .env gitignored
git add . && git commit -m "feat: stripe setup"
gitm env run -- npm run dev

# 4. Save an invisible pre-AI checkpoint & restore cleanly if an agent breaks files
gitm checkpoint save "before agent refactor"
gitm checkpoint restore

# 5. Explicitly allowed multi-device sync (Sync Folder / private GitHub vault; LAN P2P opt-in via GITM_EXPERIMENTAL_LAN=1)
gitm shelf policy auto --include-env --auto-commit
gitm shelf sync
gitm shelf pull fintech-api --apply
```

---

## Why GitMultiverse?

| Capability | GitMultiverse (`gitm`) | Manual `includeIf` | `dotenvx` | `gh` CLI | `git stash` |
| :-- | :-- | :-- | :-- | :-- | :-- |
| **Wrong-account / identity-collision prevention** | Native browser sign-in, per-folder `user.name/email`, `!gitm credential` isolation, `IdentitiesOnly` SSH, diagnostics and recovery for authentication failures | Manual `.gitconfig` + `~/.ssh/config` edits | No | GitHub-only auth | No |
| **`.env` vault + child-env execution** | Age hybrid recipient slots when every recipient is hybrid; whole-file MAC (`GITM-VAULT-VER=2`, plus local workspace-bound `V3`); explicit legacy SSH compatibility (mixed vaults are non-PQ-only); `env run` avoids writing plaintext `.env` to disk | No | Yes (`secp256k1`) | No | No |
| **Pre-AI non-destructive checkpoints** | Per-worktree hidden `refs/gitm-checkpoints/<wt>/`, selective path restore, auto undo backup, never indexes `.env` | No | No | No | Pollutes stash stack / drops untracked |
| **Fail-closed commit & push guards** | Blocks `.env`, PEM keys, API tokens, `>95 MB` blobs across push range, and merge conflict markers (`exit 3`) | Manual hooks | Pre-commit only | Server-side GH013 | No |
| **Encrypted offline laptop handoff** | `.gmshelf` bundle (unpushed commits + untracked files + optional `.env` pocket), masked `-p` prompt, dry-run default | No | No | Requires push | Local only |

### Feature Status (`v3.0.0`)

| Status | Capabilities | Notes / Source |
| :--- | :--- | :--- |
| **IMPLEMENTED (`v3.0.0` Local-First)** | Multi-account identity routing (`use`, `init`, `auth login`, `rescue`), `.env.gitm` (`V2` & workspace-bound `V3`), `env run` (child-env injection without disk `.env`), `gitm checkpoint`, `gitm agent init/signal`, local isolated Workspaces, team/project role bindings, Git-native signed manifests, allowlisted `.gmshelf` / private GitHub vault sync (`Stages 1–5`), redacted insights & cleaner (`Stage 7`) | Verified via [docs/ADR_AND_RELEASE_GATE.md](docs/ADR_AND_RELEASE_GATE.md) |
| **EXPERIMENTAL (Opt-In)** | Direct LAN P2P sync (`GITM_EXPERIMENTAL_LAN=1`), `PATH` wrapper (`git-interceptor` via `gitm install`) | Disabled by default until broader field testing finishes |
| **PLANNED (`Not in v3.0.0`)** | **Stage 6 (`Hosted Control Plane`)** & Commercial Extensions: centralized server-side policy enforcement, realtime approvals/revocation relay, org compliance dashboards, SSO/SAML/OIDC, plus future optional MCP bridge | See [docs/OPEN_CORE_SPLIT.md](docs/OPEN_CORE_SPLIT.md) & [docs/ARCHITECTURE_SPEC_V1.md](docs/ARCHITECTURE_SPEC_V1.md) |

### Security Claim Boundaries

- **Identity & HTTP `403` routing:** Helps prevent wrong-account and identity collisions locally, but cannot guarantee every HTTP `403` is eliminated; provider permissions, SSO, token scopes, branch protection, and provider policy remain authoritative.
- **Local guardrails vs. OS owner boundary:** Local Git config, client hooks, and Desktop UI controls are strong safety belts, not an unbypassable security boundary against an unsandboxed process running as the same local machine owner.
- **`.env` execution & recipients:** `gitm env run` avoids writing a plaintext `.env` file to disk by default, while the launched child process receives and can read injected variables. A vault is PQ-only only when every usable recipient path is hybrid/PQ; any classical SSH or standard age path makes it non-PQ-only.
- **Cryptographic revocation limit:** Removing or revoking a recipient blocks future envelope wrapping and new versions; it cannot remotely erase plaintext secrets previously decrypted or copied onto an unmanaged device. Rotate upstream credentials after offboarding.

---

## Installation

All release binaries are built in GitHub Actions and published with consolidated SHA-256 `checksums.txt`.

### Windows

- **Scoop (CLI — fastest):**
  ```powershell
  scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
  scoop install gitmultiverse
  ```
- **Desktop Workbench + CLI Installer (`.exe`):** Download `GitMultiverse-Windows-amd64-<version>.exe` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest).
- **PowerShell One-Liner (SHA-256 verified):**
  ```powershell
  irm https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.ps1 | iex
  ```
- **Portable CLI Zip (`amd64` / `arm64`):** Download `GitMultiverse-Windows-<arch>-<version>.zip` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest).
- **WinGet:** Manifest ready in [`packaging/winget/`](packaging/winget/) (submission to `microsoft/winget-pkgs` in progress).

### macOS & Linux

- **Homebrew (CLI — fastest):**
  ```bash
  brew install JahidGittu/tap/gitmultiverse
  ```
- **Shell One-Liner (SHA-256 verified):**
  ```bash
  curl -fsSL https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.sh | bash
  ```
- **Linux Native Packages (`.deb`, `.rpm`, `.apk`):** Download `gitmultiverse_<version>_linux_<arch>.{deb,rpm,apk}` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest).
- **Desktop Workbench App:** Download `GitMultiverse-Desktop-macOS-<arm64|x86_64>-<version>.tar.gz` or `GitMultiverse-Desktop-Linux-amd64-<version>.tar.gz` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest).

### Go (`go install` — Any OS, Go 1.26+)

```bash
go install github.com/JahidGittu/Git-Multiverse/cmd/gitm@main
gitm version
```

### Docker (`ghcr.io` — Multi-Arch `amd64` / `arm64`)

```bash
docker run --rm ghcr.io/jahidgittu/git-multiverse:latest version
```

### Build from Source

```bash
git clone https://github.com/JahidGittu/Git-Multiverse.git
cd Git-Multiverse
go build -o gitm ./cmd/gitm
./gitm version
```

---

## Core Daily Commands

```bash
# Accounts, native browser sign-in & folder isolation
gitm auth login                                      # Native GitHub browser sign-in (Device Flow), PAT, or SSH
gitm auth status                                     # Read-only auth readiness check across all accounts
gitm account import                                  # Discover existing Git/SSH accounts
gitm use work                                        # Atomically bind folder identity, token, SSH & signing keys
gitm rule add --dir ~/work --account work            # Auto-switch every repo under ~/work via includeIf
gitm whoami                                          # Fast read-only effective identity check (zero disk writes)
gitm rescue                                          # Diagnose & auto-fix HTTP 403 / identity conflicts

# Safe commits, pushes & undo
gitm commit -m "feat: add billing"                   # Blocks .env, secrets, and conflict markers (exit 3)
gitm commit --suggest                                # Redacted commit draft (local Ollama / BYOK / heuristic)
gitm push                                            # Pre-scans unpushed history + interactive 403/401 rescue
gitm sync                                            # Safe pull --rebase --autostash
gitm undo --move feat/wip                            # Move unpushed commits to new branch & rewind source safely
gitm fix --apply                                     # Fix wrong-email unpushed commits (protects signed commits)

# Encrypted .env vault & sharing (age-hybrid by default)
gitm env lock .env --to github:teammate              # Diff-readable .env.gitm (preserves existing teammates)
gitm env unlock .env.gitm                            # Byte-identical local .env restore
gitm env run -- npm run dev                          # Inject secrets into child env (avoids plaintext .env on disk)
gitm env seal secrets.tfvars --to github:teammate    # Opaque whole-file encryption for non-dotenv files
gitm env share .env --loopback                       # Bot-proof 1-time secret link (#fragment key)
gitm env fetch "<url>" --pin "<sha256/...>"          # Decrypt a share link directly in the CLI

# Pre-AI checkpoints
gitm checkpoint save "before agent edit"             # Isolated per-worktree snapshot (never indexes .env)
gitm checkpoint diff <id>                            # Inspect changes since checkpoint
gitm checkpoint restore <id> -- src/app.ts           # Selective or full restore with automatic undo snapshot

# Encrypted offline laptop handoff (.gmshelf)
gitm shelf export -p --include-env                   # Bundle unpushed commits + untracked files (masked passphrase)
gitm shelf import repo.gmshelf                       # Dry-run preview by default
gitm shelf import repo.gmshelf ./repo --apply -p     # Extract cleanly into target repo (auto-locks identity)
```

---

## Project Structure

```text
Git-Multiverse/
├── cmd/
│   ├── gitm/                 # Primary CLI entrypoint (`go install .../cmd/gitm`)
│   ├── GitMultiverse/        # Wails v2 cross-platform Desktop Workbench + setup/uninstall wizard
│   ├── backend/              # Hardened local HTTP API server
│   ├── git-interceptor/      # Opt-in experimental PATH wrapper
│   └── installer/            # Unix TUI installer
├── internal/
│   ├── cmd/                  # Cobra commands, interactive pickers, exit-code contract
│   ├── services/             # Vault crypto, OS keystore, .env encrypted vault, checkpoints, shelf, push safety
│   ├── config/               # XDG / GITM_CONFIG_DIR resolution & app configuration
│   ├── database/             # Local SQLite store & migrations
│   ├── handlers/             # Local API handlers & middleware
│   └── models/               # Core domain models
├── pkg/
│   ├── git/                  # Safe Git subprocess wrapper & strict URL parser
│   └── detection/            # Multi-account org/pattern detection engine
├── frontend/                 # React + TypeScript + Tailwind Desktop UI
├── packaging/                # Microsoft WinGet, Chocolatey & Arch AUR package manifests
├── action/                   # GitHub Action for CI commit-identity enforcement
├── shell/                    # Bash, Zsh, PowerShell & Starship prompt snippets
└── docs/                     # User guide, CLI reference, exit codes, security design notes
```

---

## Experimental Features

Features marked `[experimental]` are disabled by default until threat modeling and field testing finish:

- **Direct LAN Sync & LAN `env share`**: opt in via `GITM_EXPERIMENTAL_LAN=1` (loopback `gitm env share --loopback`, `.gmshelf` export/import, and Sync Folder routing are always enabled).
- **PATH `git-interceptor`** (`gitm install`): opt-in experimental wrapper; standard `git` already honors `includeIf`, `!gitm credential`, and `gitm hook install` without replacing `git` in `PATH`. See [docs/design/git-interceptor-decision.md](docs/design/git-interceptor-decision.md).

---

## Documentation & Community

- **Getting Started & Full Guide:** [docs/getting-started.md](docs/getting-started.md) · [docs/GUIDE.md](docs/GUIDE.md)
- **CLI Reference & Exit Codes (`0`/`1`/`2`/`3`):** [docs/cli-reference.md](docs/cli-reference.md) · [docs/exit-codes.md](docs/exit-codes.md)
- **Distribution & Package Managers (Scoop, Homebrew, WinGet, Linux):** [docs/DISTRIBUTION.md](docs/DISTRIBUTION.md)
- **Desktop UI & Modal SVG Snapshots (18 Screens):** [docs/ui-snapshots/](docs/ui-snapshots/README.md)
- **Security Policy & Architecture Notes:** [SECURITY.md](SECURITY.md) · [docs/ARCHITECTURE_SPEC_V1.md](docs/ARCHITECTURE_SPEC_V1.md) · [docs/design/keystore.md](docs/design/keystore.md) · [docs/design/env-vault-crypto.md](docs/design/env-vault-crypto.md)
- **Open-Core Boundary & Changelog:** [docs/OPEN_CORE_SPLIT.md](docs/OPEN_CORE_SPLIT.md) · [CHANGELOG.md](CHANGELOG.md)
- **Contributing & Code of Conduct:** [CONTRIBUTING.md](CONTRIBUTING.md) · [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)

---

## Requirements & License

- **Requirements:** Git `2.25+` (`2.38+` recommended). No Go, Node, or `gh` CLI runtime required for end users.
- **License:** MIT — see [LICENSE](LICENSE).
