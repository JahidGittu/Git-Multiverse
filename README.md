# GitMultiverse

**One tool for your entire Git workflow** — accounts, clones, commits, rules, hooks, backups.

> Stop switching identities manually. Start shipping with confidence.

---

## Table of Contents

1. [What is GitMultiverse?](#what-is-gitmultiverse)
2. [The Problem](#the-problem)
3. [The Solution](#the-solution)
4. [Quick Start](#quick-start)
5. [Installation](#installation)
6. [First Steps](#first-steps)
7. [All CLI Commands](#all-cli-commands)
8. [All Features](#all-features)
9. [Desktop App](#desktop-app)
10. [GitHub Action (CI)](#github-action-ci)
11. [Build from Source](#build-from-source)
12. [Tech Stack](#tech-stack)
13. [Project Structure](#project-structure)
14. [How It Works](#how-it-works)
15. [Troubleshooting](#troubleshooting)
16. [License](#license)

---

## What is GitMultiverse?

GitMultiverse manages your **complete Git workflow**, not just accounts. It handles:

| Area | What It Does |
|------|--------------|
| **Accounts** | Add, switch, and manage multiple Git identities (work, personal, open source) |
| **Cloning** | Clone repos with the correct identity already configured |
| **Identity** | One command sets name, email, SSH key, and GPG signing |
| **Rules** | Auto-apply the right identity when you enter a folder |
| **Commits** | Fix wrong authors, rename messages, re-author in bulk |
| **Hooks** | Block commits that use the wrong identity |
| **Backup** | Export and restore your setup when you change machines |
| **Health** | Diagnose and fix Git, SSH, and PATH issues |

**One tool. One flow. No more mistakes.**

---

## The Problem

If you use multiple Git accounts (work, personal, open source), you face:

- **Wrong identity commits** — You forget to switch and push with the wrong email. Your contribution graph breaks. Credentials can leak.
- **Manual work** — You run `git config user.email`, `user.name`, `ssh-add`, `ssh-add -D` over and over.
- **No automation** — Bash aliases break. Scripts don’t work on all systems.
- **Low visibility** — You can’t easily see which identity is active before you commit.
- **Directory chaos** — `~/work/` and `~/personal/` need different identities. Manual switching fails.

---

## The Solution

GitMultiverse fixes this:

| Task | Manual Way | With GitMultiverse |
|------|------------|--------------------|
| Switch identity | Run several git config + ssh-add commands | `gitm use work` |
| Clone a repo | Clone, then configure manually | `gitm clone url` — auto-configured |
| Fix wrong commit | Manual rebase, easy to break | `gitm fix --apply` |
| Check active identity | Dig through git config | `gitm status` |
| Per-folder identity | Complex `includeIf` in .gitconfig | `gitm rule add --dir ~/work --account work` |

---

## Quick Start

**1. Install** (pick one):

```bash
# Windows — Scoop
scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
scoop install gitmultiverse

# macOS / Linux — Homebrew
brew tap JahidGittu/homebrew-tap
brew install gitmultiverse

# Any platform — Go
go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest

# Windows — Download GitMultiverse-Windows-X.X.X.exe (professional installer)
# https://github.com/JahidGittu/Git-Multiverse/releases
```

**2. Add accounts and switch:**

```bash
gitm account add --name work --email you@company.com --username you --provider github
gitm account add --name personal --email you@gmail.com --username you --provider github
gitm use work
gitm status
```

---

## Installation

| Method | Command |
|--------|---------|
| **Scoop (Windows)** | `scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket` then `scoop install gitmultiverse` |
| **Homebrew (macOS/Linux)** | `brew tap JahidGittu/homebrew-tap` then `brew install gitmultiverse` |
| **Go** | `go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest` |
| **Windows** | [Download GitMultiverse-Windows-X.X.X.exe](https://github.com/JahidGittu/Git-Multiverse/releases) — installer wizard, Control Panel uninstall |
| **macOS/Linux** | [Download GitMultiverse-macOS/Linux-X.X.X.tar.gz](https://github.com/JahidGittu/Git-Multiverse/releases) — same installer wizard, run `./GitMultiverse` |
| **Shell script (macOS/Linux)** | `curl -fsSL .../install.sh \| bash` — runs the wizard |
| **PowerShell (Windows)** | `irm https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.ps1 \| iex` |

**Requirements:** Git 2.x+ must be installed. No Go or Node needed for end users.

---

## First Steps

```bash
# 1. Add accounts
gitm account add --name work --email you@company.com --username you --provider github
gitm account add --name personal --email you@gmail.com --username you --provider github

# 2. Switch identity
gitm use work          # Use work identity in this repo
gitm use personal      # Use personal identity

# 3. Check what's active
gitm status

# 4. Clone with right identity
gitm clone https://github.com/company/repo

# 5. Set folder rule (auto-switch when you cd into ~/work)
gitm rule add --dir ~/work --account work
```

---

## All CLI Commands

### Accounts & Identity

| Command | Description |
|---------|-------------|
| `gitm account add` | Add a new Git account |
| `gitm account list` | List all accounts |
| `gitm account update [id]` | Update an account |
| `gitm account delete [id]` | Delete an account |
| `gitm account set-default [id]` | Set default account |
| `gitm use <name>` | Switch identity in current repo |
| `gitm use <name> --global` | Switch identity globally |
| `gitm use <name> --dir <path>` | Switch identity for a directory |
| `gitm status` | Show current identity and system status |

### Clone & Detect

| Command | Description |
|---------|-------------|
| `gitm clone <url> [path]` | Clone with correct account |
| `gitm clone <url> --auto-rule` | Clone and add folder rule |
| `gitm detect <url>` | See which account would be used for a URL |

### Directory Rules

| Command | Description |
|---------|-------------|
| `gitm rule add --dir <path> --account <name>` | Auto-apply account in folder |
| `gitm rule list` | List all rules |
| `gitm rule remove --dir <path>` | Remove a rule |

### Commits & Fix Identity

| Command | Description |
|---------|-------------|
| `gitm fix` | Find wrong-identity commits |
| `gitm fix --apply` | Rewrite unpushed commits |
| `gitm fix --last N` | Check last N commits |
| `gitm commit list` | List commits with authors |
| `gitm commit rename <hash> --message "..."` | Rename commit message |
| `gitm commit reauth <hash> --name X --email Y` | Change author of one commit |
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
| `gitm report [path]` | Identity health report (text or JSON) |
| `gitm init` | Init repo and select identity |
| `gitm prompt` | Show current identity for shell |
| `gitm prompt --install bash` | Install bash integration |
| `gitm prompt --install zsh` | Install zsh integration |
| `gitm prompt --install powershell` | Install PowerShell integration |
| `gitm hook install` | Install pre-commit identity hook |
| `gitm hook remove` | Remove hook |
| `gitm install` | Install git-interceptor |
| `gitm uninstall` | Uninstall git-interceptor |

### Shortcuts

| Full | Short |
|------|-------|
| `account` | `acc` |
| `ssh-key` | `key` |
| `delete` | `del` |
| `remove-user` | `rm-user` |
| `reword` | `rename` |
| `reauthor` | `reauth` |

---

## All Features

| Feature | What It Does |
|---------|--------------|
| **Profile Switcher** | One command sets name, email, SSH key, GPG |
| **Directory Rules** | Auto-apply identity based on folder |
| **Smart Clone** | Clone URL → auto-detect and configure account |
| **Commit Fixer** | Find and rewrite wrong-identity commits |
| **Commit Manager** | List, rename, re-author commits |
| **OAuth Import** | Import from GitHub/GitLab |
| **Backup/Restore** | Export/import with optional encrypted keys |
| **Config Doctor** | Diagnose Git, SSH, PATH |
| **Git Interceptor** | Wraps `git clone`/`git init` with identity setup |
| **Shell Prompt** | Show identity in Bash/Zsh/PowerShell/Starship |
| **Pre-commit Hook** | Block wrong-identity commits |
| **Repo Scanner** | Find repos and check identity |
| **Health Report** | `gitm report` — summary table or JSON |
| **GitHub Action** | CI identity enforcement |

---

## Desktop App

**Windows desktop app** (Wails + React):

- Dashboard
- Account management
- SSH key linking
- Repository scan and detection
- Clone with account selection
- Directory rules
- Config doctor
- Audit logs
- Settings

**Install:** Download the Windows installer from [Releases](https://github.com/JahidGittu/Git-Multiverse/releases).

---

## GitHub Action (CI)

Enforce commit identity in your CI:

```yaml
- uses: JahidGittu/Git-Multiverse/action@main
  with:
    allowed-domains: 'company.com,corp.net'
    require-signing: 'true'
    block-noreply: 'true'
```

See [action/README.md](action/README.md) for full options.

---

## Build from Source

### Prerequisites

| Tool | Version | Install |
|------|---------|---------|
| Go | 1.22+ | https://go.dev/dl/ |
| Node.js | 18+ | https://nodejs.org/ (for desktop app) |
| Wails | v2 | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` (for desktop) |

### Step 1: Build CLI, Server, Interceptor

```powershell
go build -o bin/gitm.exe ./cmd/cli
go build -o bin/gitmultiverse-server.exe ./cmd/backend
go build -o bin/git-interceptor.exe ./cmd/git-interceptor
```

### Step 2: Build Desktop App (Optional)

```powershell
cd frontend; npm install; npm run build; cd ..
New-Item -ItemType Directory -Path cmd/GitMultiverse/bin -Force
Copy-Item bin/gitm.exe, bin/gitmultiverse-server.exe, bin/git-interceptor.exe cmd/GitMultiverse/bin/
go build -o bin/GitMultiverse.exe ./cmd/GitMultiverse
```

### Step 3: Build Windows Installer

```powershell
.\scripts\build.ps1
# Output: bin/GitMultiverse.exe (professional installer — wizard, Control Panel uninstall)
```

### Run All Checks

```powershell
.\scripts\run-all-checks.ps1
```

Full build guide: [docs/BUILD_WORKFLOW.md](docs/BUILD_WORKFLOW.md)  
Local development: [docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md)

---

## Tech Stack

| Layer | Technology |
|-------|------------|
| CLI | Go, Cobra |
| Backend API | Go, net/http, GORM |
| Desktop GUI | Wails v2, React, TypeScript, Tailwind, Vite |
| Database | SQLite (local), optional PostgreSQL |
| Encryption | AES-256-GCM for SSH key backup |
| Installer | Go (embedded binaries) |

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
  config/           # Configuration
  handlers/         # HTTP handlers
  middleware/       # Auth, logging
  models/           # Data models
  repository/       # Database layer
  services/         # Business logic

frontend/           # React app for desktop
shell/              # Shell prompt scripts
action/             # GitHub Action
scripts/            # Build and test scripts
docs/               # Documentation
```

---

## How It Works

```
1. You add accounts (work, personal, etc.)
2. You switch with one command — or set folder rules
3. GitMultiverse sets: name, email, SSH key, GPG
4. You clone, commit, push — with the right identity every time
```

---

## Troubleshooting

| Problem | Fix |
|--------|-----|
| `gitm: command not found` | Ensure `bin/` or install path is in your PATH |
| Wrong identity still active | Run `gitm status` and `gitm use <correct-account>` |
| Hook not blocking | Run `gitm hook install` in the repo |
| Doctor finds issues | Run `gitm doctor` and follow its suggestions |
| Backup/restore fails | Ensure file path is writable and has space |

---

## License

MIT License — see [LICENSE](LICENSE).
