# GitMultiverse

**The Ultimate Multi-Git Account Manager** — Enterprise-Grade, Solo-Friendly, Future-Ready

> Clone once, commit everywhere — GitMultiverse handles the rest.

---

## Table of Contents

- [Overview](#overview)
- [The Idea](#the-idea)
- [The Problem](#the-problem)
- [Manual Solutions (Before GitMultiverse)](#manual-solutions-before-gitmultiverse)
- [Our Smart Solution](#our-smart-solution)
- [Required Environment Setup](#required-environment-setup)
- [Tech Stack](#tech-stack)
- [Installation](#installation)
- [All CLI Commands](#all-cli-commands)
- [All Features & Tools](#all-features--tools)
- [Desktop Application](#desktop-application)
- [GitHub Action (CI)](#github-action-ci)
- [Build from Source](#build-from-source)
- [Project Structure](#project-structure)
- [Architecture](#architecture)
- [Distribution](#distribution)
- [License](#license)

---

## Overview

GitMultiverse is a **multi-account Git identity manager** that lets you switch between work, personal, and open-source Git identities with a single command. It configures `user.name`, `user.email`, SSH key, GPG signing, and directory rules automatically — so you never push with the wrong identity again.

**Target users:** Developers with multiple GitHub/GitLab accounts (work, freelance, personal, open source).

---

## The Idea

Developers often need multiple Git identities:
- **Work** — company email, work SSH key
- **Personal** — personal email, personal SSH key
- **Open Source** — public profile, GPG signing

Switching manually is error-prone. GitMultiverse automates this with:
- One-command identity switching
- Directory-based auto-rules (work folder → work identity)
- Smart clone detection (URL → auto-select account)
- Wrong-identity commit fixer
- Backup/restore for migration

---

## The Problem

| Pain Point | Impact |
|------------|--------|
| **Wrong identity commits** | Pushed with wrong email → broken contribution graphs, credential leaks |
| **Manual SSH key juggling** | Constant `ssh-add`, `ssh-add -D`, forgetting which key is active |
| **Manual git config** | `git config user.email`, `user.name` per repo — tedious, error-prone |
| **No automation** | Bash aliases break; scripts don't scale across shells/OS |
| **Zero visibility** | No way to know which identity is active before committing |
| **Directory chaos** | `~/work/` and `~/personal/` need different identities; manual switching fails |

---

## Manual Solutions (Before GitMultiverse)

| Approach | Pros | Cons |
|----------|------|-----|
| **Manual `git config` per repo** | Works | Tedious, easy to forget |
| **Global config + override per repo** | Partial fix | Doesn't handle SSH keys, GPG |
| **Bash aliases / scripts** | Free | Break across shells, hard to maintain |
| **`includeIf` in `.gitconfig`** | Built-in | Manual setup, no SSH/GPG, no URL detection |
| **Multiple terminals / VSCode profiles** | Isolated | Complex setup, still manual |

**Result:** Most developers accept wrong commits or spend hours fixing them.

---

## Our Smart Solution

| Feature | What GitMultiverse Does |
|---------|-------------------------|
| **One-command switch** | `gitm use work` → sets name, email, SSH key, GPG in one go |
| **Directory rules** | `gitm rule add --dir ~/work --account work` → auto-apply when you `cd` into folder |
| **Smart clone** | `gitm clone https://github.com/company/repo` → detects account from URL, configures repo |
| **Wrong-identity fixer** | `gitm fix --apply` → rewrites unpushed commits with correct identity |
| **Commit management** | `gitm commit list`, `reauth`, `reauth-all` → view, rename, re-author commits |
| **OAuth import** | `gitm auth github --token ghp_xxx` → imports accounts, orgs, patterns |
| **Backup/restore** | `gitm backup`, `gitm restore` → migrate to new machine |
| **Config doctor** | `gitm doctor` → diagnose and fix Git/SSH/PATH issues |
| **Pre-commit hook** | `gitm hook install` → block commits with wrong identity |

---

## Required Environment Setup

### For End Users (Running GitMultiverse)

| Requirement | Notes |
|-------------|-------|
| **Git** | 2.x+ installed and in PATH |
| **Windows** | PowerShell 5.1+ or Windows Terminal |
| **macOS/Linux** | Bash, Zsh, or Fish |
| **Optional** | GPG for signed commits; SSH for remote auth |

**No Go, Node, or other dev tools required.** Users install pre-built binaries.

### For Developers (Building from Source)

| Tool | Version | Purpose |
|------|---------|---------|
| **Go** | 1.22+ | Backend, CLI, interceptor |
| **Node.js** | 18+ | Frontend (React) for desktop app |
| **Wails** | v2 | Desktop app (optional, Windows) |
| **WiX Toolset** | v3.11+ | MSI installer (optional) |

---

## Tech Stack

| Layer | Technology |
|-------|------------|
| **CLI** | Go, Cobra |
| **Backend API** | Go, net/http, GORM |
| **Desktop GUI** | Wails v2, React, TypeScript, Tailwind CSS, Vite |
| **Database** | SQLite (local), optional PostgreSQL |
| **Encryption** | AES-256-GCM for SSH key backup |
| **Git Integration** | `includeIf` rules, Git config API |
| **Installer** | WiX Toolset (MSI) |

---

## Installation

### Quick Install (End Users)

```bash
# Go Install
go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest

# Homebrew (macOS/Linux)
brew tap JahidGittu/homebrew-tap
brew install gitmultiverse

# Scoop (Windows)
scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
scoop install gitm

# Windows MSI (Download & Run)
# https://github.com/JahidGittu/Git-Multiverse/releases

# Shell Script (macOS/Linux)
curl -fsSL https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.sh | bash

# PowerShell (Windows)
irm https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.ps1 | iex
```

---

## All CLI Commands

### Identity & Accounts

| Command | Description |
|---------|-------------|
| `gitm account add` | Add a new Git account |
| `gitm account list` | List all accounts |
| `gitm account update [id]` | Update an account |
| `gitm account delete [id]` | Delete an account |
| `gitm account set-default [id]` | Set default account |
| `gitm use <name>` | Switch identity (repo scope) |
| `gitm use <name> --global` | Switch identity globally |
| `gitm use <name> --dir <path>` | Switch identity for directory |
| `gitm status` | Show current identity and system status |

### Directory Rules

| Command | Description |
|---------|-------------|
| `gitm rule add --dir <path> --account <name>` | Add auto-rule for directory |
| `gitm rule list` | List all rules |
| `gitm rule remove --dir <path>` | Remove a rule |

### Clone & Detect

| Command | Description |
|---------|-------------|
| `gitm clone <url> [path]` | Clone with auto-configured account |
| `gitm clone <url> --auto-rule` | Clone + add directory rule |
| `gitm detect <url>` | Detect which account would be used |

### Commits & Fix Identity

| Command | Description |
|---------|-------------|
| `gitm fix` | Scan for wrong-identity commits |
| `gitm fix --apply` | Rewrite unpushed commits |
| `gitm fix --last N` | Check last N commits |
| `gitm commit list` | List commits with author details |
| `gitm commit rename <hash> --message "..."` | Rename commit message |
| `gitm commit reauth <hash> --name X --email Y` | Re-author one commit |
| `gitm commit reauth-all --old-email X --name Y --email Z` | Bulk re-author |

### OAuth & Import

| Command | Description |
|---------|-------------|
| `gitm auth github --token ghp_xxx` | Import from GitHub |
| `gitm auth gitlab --token glpat_xxx` | Import from GitLab |

### SSH Keys

| Command | Description |
|---------|-------------|
| `gitm ssh-key generate` | Generate new SSH key |
| `gitm ssh-key add` | Add existing key |
| `gitm ssh-key list` | List keys |
| `gitm ssh-key delete [id]` | Delete key |
| `gitm ssh-key show [id]` | Show key details |

### Backup & Restore

| Command | Description |
|---------|-------------|
| `gitm backup --output <file>` | Export all data |
| `gitm backup --include-keys --password X --output <file>` | Export with encrypted SSH keys |
| `gitm restore --input <file>` | Restore from backup |

### System & Tools

| Command | Description |
|---------|-------------|
| `gitm doctor` | Diagnose and fix Git/SSH/PATH |
| `gitm scan [path]` | Scan repos for identity issues |
| `gitm report [path]` | Identity health report (text/JSON) |
| `gitm init` | Init repo + select identity |
| `gitm prompt` | Output current identity for shell |
| `gitm prompt --install bash\|zsh\|powershell` | Install shell integration |
| `gitm hook install` | Install pre-commit identity hook |
| `gitm hook remove` | Remove hook |
| `gitm install` | Install git-interceptor |
| `gitm uninstall` | Uninstall git-interceptor |

### Shortcuts

| Full | Short |
|-----|-------|
| `account` | `acc` |
| `ssh-key` | `key` |
| `delete` | `del` |
| `remove-user` | `rm-user` |
| `reword` | `rename` |
| `reauthor` | `reauth` |
| `reauthor-all` | `reauth-all` |

---

## All Features & Tools

| Feature | Description |
|---------|-------------|
| **Profile Switcher** | Switch name, email, SSH, GPG in one command |
| **Directory Rules** | Auto-apply identity based on folder (`includeIf`) |
| **Smart URL Detection** | Clone/detect → match account from repo URL |
| **Commit Fixer** | Find and rewrite wrong-identity commits |
| **Commit Manager** | List, rename, re-author commits |
| **OAuth Import** | GitHub/GitLab → import accounts, orgs, patterns |
| **Backup/Restore** | Export/import with optional encrypted SSH keys |
| **Config Doctor** | Diagnose Git, SSH, PATH, credentials |
| **Git Interceptor** | Wraps `git clone`/`git init` with identity setup |
| **Shell Prompt** | Show current identity in Bash/Zsh/PowerShell/Starship |
| **Pre-commit Hook** | Block commits with wrong identity |
| **Repo Scanner** | Find repos, check identity config |
| **Health Report** | `gitm report` — summary table or JSON |
| **GitHub Action** | CI identity enforcement |

---

## Desktop Application

Windows desktop app (Wails + React):

- Dashboard, accounts, SSH keys, rules
- Repository scan and detection
- Clone with account selection
- Config doctor, audit logs
- Settings, installer wizard

Build: see [Build from Source](#build-from-source).

---

## GitHub Action (CI)

Enforce commit email policies in CI:

```yaml
- uses: JahidGittu/Git-Multiverse/action@main
  with:
    allowed-domains: 'company.com,corp.net'
    require-signing: 'true'
    block-noreply: 'true'
```

See [action/README.md](action/README.md).

---

## Build from Source

### Prerequisites

- Go 1.22+
- (Optional) Node.js 18+ for frontend
- (Optional) Wails v2 for desktop app
- (Optional) WiX Toolset for MSI

### Build Commands

```powershell
# 1. Clone
git clone https://github.com/JahidGittu/Git-Multiverse.git
cd Git-Multiverse

# 2. Build CLI, Server, Interceptor
go build -o bin/gitm.exe ./cmd/cli
go build -o bin/gitmultiverse-server.exe ./cmd/backend
go build -o bin/git-interceptor.exe ./cmd/git-interceptor

# 3. Build Desktop App (requires Wails)
cd frontend && npm install && npm run build && cd ..
mkdir cmd\GitMultiverse\bin -Force
copy bin\gitm.exe, bin\gitmultiverse-server.exe, bin\git-interceptor.exe cmd\GitMultiverse\bin\
go build -o bin/GitMultiverse.exe ./cmd/GitMultiverse

# 4. Build MSI (requires WiX: choco install wixtoolset)
.\installer\build-msi.ps1 1.0.0
# Output: installer\GitMultiverse-1.0.0.msi
```

### Run All Local Checks

```powershell
.\scripts\run-all-checks.ps1
```

### Tests

```powershell
go vet ./...
go test ./internal/... ./pkg/... -v -count=1
```

See [docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md) for full workflow.

---

## Project Structure

```
cmd/
  cli/              # gitm CLI
  backend/          # REST API server
  git-interceptor/  # Git wrapper
  GitMultiverse/    # Desktop app (Wails)

internal/
  cmd/              # CLI commands (Cobra)
  config/           # Config & DB
  handlers/         # HTTP handlers
  middleware/       # Auth, logging
  models/           # GORM models
  repository/       # DB layer
  services/         # Business logic

frontend/           # React + TypeScript + Tailwind
shell/              # Shell prompt scripts
action/             # GitHub Action
installer/          # WiX MSI
scripts/            # Build & test scripts
docs/               # Documentation
```

---

## Architecture

```
┌───────────────────────────────────────────────────────────────┐
│                       USER INTERFACE                          │
├────────────────────┬──────────────────┬───────────────────────┤
│   Desktop GUI      │   REST API       │   CLI (gitm)          │
│  (Wails + React)   │  (Go HTTP)       │  (Cobra)              │
├────────────────────┴──────────────────┴───────────────────────┤
│                     APPLICATION LAYER                         │
├───────────────────────────────────────────────────────────────┤
│  Profile Switcher  │  Directory Rules  │  Commit Fixer        │
│  OAuth Import      │  Smart Detector   │  Config Doctor       │
│  Backup/Restore    │  Git Interceptor  │  Shell Prompt        │
├───────────────────────────────────────────────────────────────┤
│                       DATA LAYER                              │
├───────────────────────────────────────────────────────────────┤
│  SQLite (Local)    │  AES-256-GCM     │  Git Config / SSH     │
│                    │  Encrypted Store  │  Agent / GPG          │
└───────────────────────────────────────────────────────────────┘
```

---

## Distribution

| Channel | How |
|---------|-----|
| **Go Install** | `go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest` |
| **Homebrew** | `brew tap JahidGittu/homebrew-tap && brew install gitmultiverse` |
| **Scoop** | `scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket && scoop install gitmultiverse` |
| **Windows MSI** | [Releases](https://github.com/JahidGittu/Git-Multiverse/releases) |
| **Linux** | `.deb`, `.rpm`, `.apk` via Releases |
| **Docker** | `docker pull ghcr.io/jahidgittu/gitm` |

---

## License

MIT License — see [LICENSE](LICENSE).
