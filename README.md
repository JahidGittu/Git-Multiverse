# GitMultiverse

**Isolate multi-account Git identities, encrypt `.env` secrets with post-quantum `age`, and snapshot pre-AI edits without touching branch history.**

[![CI](https://github.com/JahidGittu/Git-Multiverse/actions/workflows/ci.yml/badge.svg)](https://github.com/JahidGittu/Git-Multiverse/actions/workflows/ci.yml)
[![Release](https://github.com/JahidGittu/Git-Multiverse/releases/latest)](https://github.com/JahidGittu/Git-Multiverse/releases)

---

## 10-Second Quick Start

```bash
# 1. Import existing Git/SSH/gh accounts (or add manually)
gitm account import
gitm doctor

# 2. Initialize or bind any folder to a specific account (name, email, SSH, token, signing)
gitm init ./client-app --account work
gitm use personal

# 3. Encrypt .env for Git & run commands with secrets in RAM only (no disk .env)
gitm env lock .env
gitm env run -- npm run dev

# 4. Save an invisible checkpoint before AI edits and restore cleanly if needed
gitm checkpoint save "before refactor"
gitm checkpoint restore
```

---

## Why GitMultiverse?

| Capability | GitMultiverse (`gitm`) | Manual `includeIf` | `dotenvx` | `gh` CLI | `git stash` |
| :-- | :-- | :-- | :-- | :-- | :-- |
| **Zero-403 multi-account HTTPS + SSH** | Per-folder `user.name/email`, `!gitm credential` namespace, `IdentitiesOnly` SSH, atomic signing unset | Manual `.gitconfig` + `~/.ssh/config` edits | No | GitHub-only auth | No |
| **Encrypted `.env` in Git + RAM exec** | Post-quantum `mlkem768x25519` + SSH recipients, byte-identical round-trip, `gitm env run` | No | Yes (secp256k1) | No | No |
| **Pre-AI non-destructive checkpoints** | Per-worktree hidden `refs/gitm-checkpoints/<wt>/`, selective path restore, auto undo backup | No | No | No | Pollutes stash stack / drops untracked |
| **Commit & push secret/conflict guards** | Blocks `.env`, keys, tokens, large blobs across push range, and merge conflict markers | Manual hooks | Pre-commit only | Server-side GH013 | No |
| **Offline `.gmshelf` laptop handoff** | Encrypted `.git` bundle + untracked tar + optional `.env` pocket, dry-run default | No | No | Requires push | Local only |

---

## Installation

All channels below are built and published directly by GitHub Actions releases with SHA-256 `checksums.txt`.

### Windows
- **Scoop (CLI — fastest):**
  ```powershell
  scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
  scoop install gitmultiverse
  ```
- **Desktop Installer + CLI (`gitm`):** Download `GitMultiverse-Windows-amd64-<version>.exe` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest).
- **PowerShell One-Liner:**
  ```powershell
  irm https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.ps1 | iex
  ```
- **CLI-only archive:** Download `GitMultiverse-Windows-amd64-<version>.zip` (or `arm64`) from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest) and extract `gitm.exe`.

### macOS & Linux
- **Homebrew (CLI — fastest):**
  ```bash
  brew install JahidGittu/tap/gitmultiverse
  ```
- **CLI Archive (`amd64` / `arm64`):** Download `GitMultiverse-macOS-<arch>-<version>.tar.gz` or `GitMultiverse-Linux-<arch>-<version>.tar.gz` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest), verify against `checksums.txt`, and place `gitm` on your `PATH`.
- **Desktop App:** Download `GitMultiverse-Desktop-<OS>-<arch>-<version>.tar.gz` from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases/latest).

### Go (`go install` — Any OS, Go 1.24+)
```bash
go install github.com/JahidGittu/Git-Multiverse/cmd/gitm@latest
gitm version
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
# Accounts & folder isolation
gitm account import                                  # Discover existing git/SSH/gh accounts
gitm account add --name work --email dev@corp.com    # Add an account explicitly
gitm use work                                        # Atomically bind repo (clears stale signing/SSH keys)
gitm rule add --dir ~/work --account work            # Auto-switch every repo under ~/work via includeIf
gitm whoami                                          # Fast read-only effective identity check (zero disk writes)
gitm rescue                                          # Diagnose & fix HTTP 403 / identity conflicts

# Safe commits, pushes & recovery
gitm commit -m "feat: add billing"                   # Blocks .env, secrets, and conflict markers (exit 3)
gitm commit --suggest                                # Redacted commit draft (local Ollama / BYOK / heuristic)
gitm push                                            # Pre-scans unpushed history for secrets & >95MB blobs
gitm undo --move feat/wip                            # Move unpushed commits to new branch & rewind source safely
gitm fix --apply                                     # Fix wrong-email unpushed commits (protects signed commits)

# Encrypted .env vault & sharing
gitm env lock .env --to github:teammate              # Diff-readable .env.gitm (preserves existing teammates)
gitm env unlock .env.gitm                            # Byte-identical local .env restore
gitm env run -- npm run dev                          # Inject secrets into child process RAM only
gitm env seal secrets.tfvars --to github:teammate    # Opaque whole-file encryption for non-dotenv files
gitm env share .env --loopback                       # Bot-proof 1-time secret link (#fragment key)
gitm env fetch "<url>" --pin "<sha256/...>"          # Decrypt a share link directly in the CLI

# Pre-AI checkpoints
gitm checkpoint save "before agent edit"             # Isolated per-worktree snapshot (never indexes .env)
gitm checkpoint diff <id>                            # Inspect changes since checkpoint
gitm checkpoint restore <id> -- src/app.ts           # Selective or full restore with automatic undo snapshot

# Cross-device encrypted snapshots
gitm shelf export --passphrase "..."                 # Bundle unpushed commits + untracked files (.gmshelf)
gitm shelf import repo.gmshelf                       # Dry-run preview by default (pass --apply to extract)
```

---

## Experimental Features

Features marked `[experimental]` are disabled by default until threat modeling and field testing finish:

- **Direct LAN Sync & LAN `env share`**: opt in via `GITM_EXPERIMENTAL_LAN=1` (loopback `gitm env share --loopback`, `.gmshelf` export/import, and Sync Folder routing are always enabled).
- **PATH `git-interceptor`** (`gitm install`): opt-in experimental wrapper; standard `git` already honors `includeIf`, `!gitm credential`, and `gitm hook install` without replacing `git` in `PATH`. See [docs/design/git-interceptor-decision.md](docs/design/git-interceptor-decision.md).

---

## Documentation

- **Full CLI & Desktop Reference:** [docs/GUIDE.md](docs/GUIDE.md)
- **Exit Code Contract (`0` / `1` / `2` / `3`):** [docs/exit-codes.md](docs/exit-codes.md)
- **Release Notes & Migration Guide:** [CHANGELOG.md](CHANGELOG.md)
- **Performance Benchmarks (`whoami` / `status`):** [docs/perf.md](docs/perf.md)
- **Architecture & Security Design Notes:**
  - [docs/design/keystore.md](docs/design/keystore.md) — OS keystore, DPAPI V2, and Argon2id backups
  - [docs/design/env-vault-crypto.md](docs/design/env-vault-crypto.md) — `.env.gitm` v2 whole-file integrity proposal
  - [docs/design/git-interceptor-decision.md](docs/design/git-interceptor-decision.md) — PATH interceptor strategy

---

## Requirements & License

- **Requirements:** Git 2.25+ (2.38+ recommended). No Go or Node runtime required for end users.
- **License:** MIT — see [LICENSE](LICENSE).
