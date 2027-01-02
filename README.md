<p>
  <img src="assets/brand/logo-512.png" alt="GitMultiverse Logo" width="60" height="60" />
</p>

# GitMultiverse

**One developer. Multiple Git accounts. Zero crossed wires.**

If you keep a personal GitHub, a day-job organization account, and freelance client repos on the same machine, Git eventually mixes them up. You accidentally commit with your personal email on a company repo, hit HTTP `403` errors because the OS credential cache holds the wrong token, lose track of which `.env` file belongs where, or wipe uncommitted edits while experimenting with coding agents.

I built **GitMultiverse** (`gitm` CLI + cross-platform Desktop Workbench) to handle all of that locally on your own disk—with strict per-folder identity isolation, encrypted `.env` vaults, pre-AI checkpoints, and encrypted `.gmshelf` bundles for moving work between laptops.

[![CI](https://github.com/JahidGittu/Git-Multiverse/actions/workflows/ci.yml/badge.svg)](https://github.com/JahidGittu/Git-Multiverse/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/JahidGittu/Git-Multiverse?display_name=tag&sort=semver)](https://github.com/JahidGittu/Git-Multiverse/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-22c55e.svg)](LICENSE)
[![Platforms](https://img.shields.io/badge/Platforms-Windows%20%7C%20macOS%20%7C%20Linux-475569)](https://github.com/JahidGittu/Git-Multiverse/releases/latest)

---

## Desktop Workbench

The CLI and Desktop app share the same local SQLite database and encrypted key store—changes made in one show up immediately in the other.

| Hybrid Light Overview | Midnight Dark Overview |
| :---: | :---: |
| ![GitMultiverse Overview Light](assets/screenshots/overview-light.png) | ![GitMultiverse Overview Dark](assets/screenshots/overview-dark.png) |

| GitHub Permissions & Scopes Manager | Workspaces & Access Governance |
| :---: | :---: |
| ![GitHub Permissions Manager](assets/screenshots/permissions-modal.png) | ![Workspaces Governance](assets/screenshots/workspaces-governance.png) |

---

## Walkthrough Video (Bangla)

https://github.com/user-attachments/assets/7f428b77-8ad2-44b0-8a5a-caebbba92751

> **Full HD (1080p):** [Download `GitMultiverse-Intro-BN-1080p.mp4`](https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.0/GitMultiverse-Intro-BN-1080p.mp4) — Walkthrough in Bangla covering everyday multi-account workflows. See [What's Implemented vs. Planned](#whats-implemented-vs-whats-planned-v3019) and [Security Limits](#security-limits--honest-expectations) below for exact current behavior.

---

## 10-Second Quick Start

Only **Git `2.25+`** is required at runtime—no external `gh` CLI, Go, or Node toolchain needed.

```bash
# 1. Sign in directly from your browser (native GitHub Device Flow — no external gh CLI needed)
gitm auth login

# 2. Initialize or bind a project folder (auto-enables .env shadow protection)
gitm init ./client-app --account work
gitm use personal

# 3. Normal git commits automatically update .env.gitm while keeping plaintext .env gitignored
git add . && git commit -m "feat: stripe setup"
gitm env run -- npm run dev

# 4. Save a hidden checkpoint before running an AI coding agent, and restore if needed
gitm checkpoint save "before agent refactor"
gitm checkpoint restore

# 5. Explicitly allowlist repos and hand off unfinished work + .env safely across devices
gitm shelf policy auto --include-env --auto-commit
gitm shelf sync
gitm shelf pull fintech-api --apply
```

---

## Why Use It Instead of Hand-Rolled Configs?

| Workflow Pain | GitMultiverse (`gitm`) | Manual `includeIf` | `dotenvx` | `gh` CLI | `git stash` |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Account & credential collisions** | Browser sign-in, per-folder `user.name/email`, `!gitm credential` helper isolation, `IdentitiesOnly` SSH, live 403 rescue | Hand-editing `.gitconfig` + `~/.ssh/config` | No | GitHub only | No |
| **Encrypted `.env` & child-env launch** | Diff-readable `.env.gitm` (age hybrid recipients by default, per-key AES-GCM, `V2`/`V3` MAC); `env run` injects vars without disk `.env` | No | Yes (`secp256k1`) | No | No |
| **Safe restore before AI edits** | Per-worktree hidden `refs/gitm-checkpoints/<wt>/`, selective path restore, automatic undo backup | No | No | No | Pollutes stash / drops untracked |
| **Commit & push guardrails** | Fails closed (`exit 3`) on staged `.env`, PEM keys, tokens, `>95 MB` blobs across push range, and merge conflict markers | Custom hooks | Pre-commit only | Server-side push rules | No |
| **Moving unfinished work across laptops** | Encrypted `.gmshelf` bundle (unpushed commits + untracked files + optional `.env` pocket), masked `-p` passphrase, dry-run default | No | No | Requires pushing branch | Same machine only |

---

## What's Implemented vs. What's Planned (`v3.0.19`)

| Status | What Actually Ships Today | Reference |
| :--- | :--- | :--- |
| **Implemented (Local-First)** | Multi-account identity routing (`use`, `init`, `auth login`, `auth refresh`, `rescue`), live GitHub scope & token permission inspector, read-only `whoami`/`agent signal`, `.env.gitm` (`V2` + local workspace-bound `V3`), `env run`, `gitm checkpoint`, `gitm agent init/signal`, local isolated Workspaces, team/project role bindings, Git-native signed manifests, allowlisted `.gmshelf` / private GitHub sync vault (`Stages 1–5`) with automatic host-slot replacement & stale device pruning, 1-click opt-in Wi-Fi LAN discovery (`gitm shelf discover`, `gitm-lan://` quick pair codes), redacted insights & cleaner (`Stage 7`), opt-in redacted telemetry (`gitm telemetry`), Wails Desktop Workbench (Hybrid Light & Midnight Slate-Indigo Dark themes) with VS Code-style in-app background auto-updater | [ADR Registry & Release Gate](docs/ADR_AND_RELEASE_GATE.md) |
| **Experimental (Opt-In)** | `PATH` Git wrapper (`git-interceptor` via `gitm install`); direct Wi-Fi LAN P2P sync is off by default and toggled per user in **Devices & Sync** or `gitm shelf policy --lan` | Off by default ([interceptor decision notes](docs/design/git-interceptor-decision.md)) |
| **Planned (Not Built Yet)** | **Stage 6 (Hosted Control Plane)** & commercial sync relay: centralized server policy enforcement, real-time org revocation relay, SSO/SAML/OIDC, compliance dashboards, optional MCP bridge | [Architecture Spec](docs/ARCHITECTURE_SPEC_V1.md) · [Open-Core Boundary](docs/OPEN_CORE_SPLIT.md) |

---

## Security Limits & Honest Expectations

No local CLI tool can override server rules or defend against a malicious process already running under your own OS user account. A few clear boundaries to keep in mind:

- **HTTP `403` errors:** GitMultiverse prevents sending the wrong account or stale OS credentials from your machine, but server-side repository permissions, GitHub Organization SSO, token scopes, and branch protection rules are still enforced by the remote host.
- **Same-user OS boundary:** Local Git config, client hooks, and the Desktop UI act as strong guardrails against mistakes—they cannot isolate against unsandboxed code running as the same local user.
- **Hybrid PQ vs. classical SSH recipients:** A `.env.gitm` vault uses age hybrid recipients (`X25519 + ML-KEM-768`) by default, and stays PQ-only **only** when every recipient slot is hybrid/PQ. Adding a teammate via legacy SSH or standard `age` key makes that vault mixed/non-PQ.
- **`.env` execution & offboarding:** `gitm env run` avoids leaving a plaintext `.env` file on disk, though any child process you launch can read the environment variables passed to it. Revoking a teammate's key blocks *future* encrypted versions, so you should still rotate upstream API or database secrets after someone leaves.

---

## Installation

All release binaries are built cleanly via GitHub Actions with verified SHA-256 `checksums.txt`, keyless Sigstore Cosign bundles (`checksums.txt.sigstore.json`), and SLSA build provenance (`gh attestation verify <asset> -R JahidGittu/Git-Multiverse`).

### Windows

- **Scoop (CLI — quickest):**
  ```powershell
  scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
  scoop install gitmultiverse
  ```
- **Desktop Workbench Installer (`.exe`):** Grab `GitMultiverse-Windows-amd64-<version>.exe` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest). *(Because `.exe` installers are currently unsigned, Microsoft Defender SmartScreen may prompt once — click **More info -> Run anyway**, or install the CLI cleanly via Scoop / `install.ps1`.)*
- **PowerShell Script (SHA-256 verified):**
  ```powershell
  irm https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.ps1 | iex
  ```
- **Portable CLI Zip (`amd64` / `arm64`):** Download `GitMultiverse-Windows-<arch>-<version>.zip` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest).
- **WinGet:** Package manifests live under [`packaging/winget/`](packaging/winget/) (`microsoft/winget-pkgs` submission pending moderator review).

### macOS & Linux

- **Homebrew (CLI):**
  ```bash
  brew install JahidGittu/tap/gitmultiverse
  ```
- **Shell Script (SHA-256 verified):**
  ```bash
  curl -fsSL https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.sh | bash
  ```
- **Linux Packages (`.deb`, `.rpm`, `.apk`):** Available on [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest). *(Linux Desktop GUI requires WebKitGTK `4.1`, e.g. `libwebkit2gtk-4.1-0` on Ubuntu/Debian; `gitm` CLI needs only `git`.)*
- **Desktop Workbench App:** Download `GitMultiverse-Desktop-macOS-<arm64|x86_64>-<version>.tar.gz` or `GitMultiverse-Desktop-Linux-amd64-<version>.tar.gz` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest). *(Unsigned macOS builds require allowing the app under System Settings -> Privacy & Security or using Homebrew for CLI.)*

### Go Toolchain & Docker

```bash
# Go 1.26+
go install github.com/JahidGittu/Git-Multiverse/cmd/gitm@main

# Docker (linux/amd64, linux/arm64)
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
gitm auth status                                     # Read-only auth readiness check across all saved accounts
gitm account import                                  # Discover existing Git/SSH accounts on disk
gitm use work                                        # Bind folder author, token, SSH & commit signing atomically
gitm rule add --dir ~/work --account work            # Auto-switch every repo under ~/work via includeIf
gitm whoami                                          # Fast read-only effective identity check (zero disk writes)
gitm rescue                                          # Diagnose & auto-fix HTTP 403 / identity conflicts

# Safe commits, pushes & undo
gitm commit -m "feat: add billing"                   # Blocks .env, secrets, and conflict markers (exit 3)
gitm commit --suggest                                # Redacted commit draft (local Ollama / BYOK / heuristic)
gitm push                                            # Pre-scans unpushed history + interactive 403/401 rescue
gitm sync                                            # Safe pull --rebase --autostash
gitm undo --move feat/wip                            # Move unpushed commits to new branch & rewind safely
gitm fix --apply                                     # Fix wrong-email unpushed commits (protects signed commits)

# Encrypted .env vault & sharing (age-hybrid by default)
gitm env lock .env --to github:teammate              # Diff-readable .env.gitm (preserves existing teammates)
gitm env unlock .env.gitm                            # Byte-identical local .env restore
gitm env run -- npm run dev                          # Inject secrets into child env without disk .env
gitm env seal secrets.tfvars --to github:teammate    # Whole-file encryption for non-dotenv files
gitm env share .env --loopback                       # Bot-proof 1-time secret link (#fragment key)
gitm env fetch "<url>" --pin "<sha256/...>"          # Decrypt a share link directly in the CLI

# Pre-AI checkpoints & offline .gmshelf handoff
gitm checkpoint save "before agent edit"             # Isolated per-worktree snapshot (skips .env)
gitm checkpoint diff <id>                            # Review changes since checkpoint
gitm checkpoint restore <id> -- src/app.ts           # Selective or full restore with automatic undo snapshot
gitm shelf export -p --include-env                   # Prompt for passphrase interactively (use --passphrase in scripts)
gitm shelf import repo.gmshelf                       # Dry-run preview by default (--apply to extract cleanly)
```

---

## Project Layout

```text
Git-Multiverse/
├── cmd/
│   ├── gitm/                 # Primary CLI entrypoint (`go install .../cmd/gitm`)
│   ├── GitMultiverse/        # Wails v2 Desktop Workbench + setup/uninstall wizard
│   ├── backend/              # Hardened local HTTP API server
│   ├── git-interceptor/      # Opt-in experimental PATH wrapper
│   └── installer/            # Unix TUI installer
├── internal/
│   ├── cmd/                  # Cobra commands, interactive pickers, exit codes
│   ├── config/               # XDG / GITM_CONFIG_DIR resolution & SQLite initialization
│   ├── handlers/             # Local HTTP API handlers & telemetry endpoints
│   ├── installer/            # Windows GUI installer & ARP uninstaller
│   ├── installertui/         # Cross-platform interactive TUI setup wizard
│   ├── middleware/           # Constant-time session auth, strict CORS & rate limiting
│   ├── models/               # Domain models
│   ├── repository/           # SQLite repositories & data queries
│   └── services/             # Vault crypto, OS keystore, .env vault, checkpoints, shelf, updater, push guard
├── pkg/
│   ├── git/                  # Safe Git subprocess wrapper & strict URL parser
│   └── detection/            # Multi-account org/pattern detection
├── frontend/                 # React + TypeScript + Tailwind Desktop UI
├── packaging/                # WinGet, Chocolatey & Arch AUR package manifests
├── action/                   # GitHub Action for CI commit-identity checks
└── docs/                     # User guides, CLI reference, crypto design & UI notes
```

---

## Documentation & Community

- **Getting Started & User Guide:** [docs/getting-started.md](docs/getting-started.md) · [docs/GUIDE.md](docs/GUIDE.md)
- **CLI Reference & Exit Codes:** [docs/cli-reference.md](docs/cli-reference.md) · [docs/exit-codes.md](docs/exit-codes.md)
- **Desktop & CLI Parity:** [docs/SOFTWARE_CLI_PARITY.md](docs/SOFTWARE_CLI_PARITY.md)
- **Distribution & Packaging:** [docs/DISTRIBUTION.md](docs/DISTRIBUTION.md)
- **Security, Privacy & Architecture:** [PRIVACY.md](PRIVACY.md) · [SECURITY.md](SECURITY.md) · [docs/ARCHITECTURE_SPEC_V1.md](docs/ARCHITECTURE_SPEC_V1.md) · [docs/design/env-vault-crypto.md](docs/design/env-vault-crypto.md)
- **Changelog & Open-Core Notes:** [CHANGELOG.md](CHANGELOG.md) · [docs/OPEN_CORE_SPLIT.md](docs/OPEN_CORE_SPLIT.md)

Built and maintained by **Jahid Hossen** ([@JahidGittu](https://github.com/JahidGittu)).  
Bug reports, UX feedback, and focused pull requests are always welcome—see [CONTRIBUTING.md](CONTRIBUTING.md), [PRIVACY.md](PRIVACY.md), and [SECURITY.md](SECURITY.md). Licensed under [MIT](LICENSE).
