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
6. [Setup & Run](#setup--run)
7. [CLI Reference](#cli-reference)
8. [Interactive Mode](#interactive-mode)
9. [All Features](#all-features)
10. [Desktop App](#desktop-app)
11. [GitHub Action (CI)](#github-action-ci)
12. [Build from Source](#build-from-source)
13. [Tech Stack](#tech-stack)
14. [Project Structure](#project-structure)
15. [How It Works](#how-it-works)
16. [Troubleshooting](#troubleshooting)
17. [License](#license)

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
- **No automation** — Bash aliases break. Scripts don't work on all systems.
- **Low visibility** — You can't easily see which identity is active before you commit.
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

## Setup & Run

### Initial setup

```bash
# 1. Add your first account
gitm account add --name work --email you@company.com --username you --provider github

# 2. (Optional) Add more accounts
gitm account add --name personal --email you@gmail.com --username you --provider github

# 3. Check everything is set
gitm status
```

### Daily workflow

```bash
# Switch identity for current repo
gitm use work

# Clone with correct identity
gitm clone https://github.com/company/repo

# Set folder rule (auto-switch when you cd into ~/work)
gitm rule add --dir ~/work --account work
```

### Run commands

| Action | Command |
|--------|---------|
| See all commands | `gitm --help` |
| Show version | `gitm --version` |
| Interactive main menu | `gitm` (no args) |
| Check identity | `gitm status` |

---

## CLI Reference

### Global Flags

| Flag | Short | Description |
|------|-------|-------------|
| `--verbose` | `-v` | Enable verbose output |
| `--quiet` | `-q` | Suppress non-essential output |
| `--config` | `-c` | Config file path |

---

### Account Management (`gitm account` / `gitm acc`)

**Why use it:** Manage multiple Git identities (work, personal, open source) in one place. No more manual `git config` edits.

**Problem solved:** Switching between accounts requires remembering emails, usernames, and SSH keys. One wrong commit can leak credentials or break contribution graphs.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm account` | — | **Interactive menu** — Add, list, update, delete, set-default |
| `gitm account add` | `-n, --name`, `-e, --email`, `-u, --username`, `-p, --provider`, `-k, --ssh-key`, `-d, --default`, `-g, --gpg-key` | Add a new Git account. Omit flags for **interactive prompts** |
| `gitm account list` | — | List all configured accounts with ID, name, email, username, default |
| `gitm account update [id]` | `-n, --name`, `-e, --email`, `-u, --username`, `-p, --provider` | Update an account. Omit ID for **interactive selection** |
| `gitm account delete [id]` | `-f, --force` | Delete an account. Omit ID for **interactive selection** |
| `gitm account set-default [id]` | — | Set default account for repos without rules. Omit ID for **interactive selection** |

**How to use:**
```bash
# With flags (non-interactive)
gitm account add --name work --email you@company.com --username you --provider github

# Interactive (omit flags)
gitm account add
gitm account update
```

---

### Switch Identity (`gitm use`)

**Why use it:** One command sets `user.name`, `user.email`, loads the SSH key into ssh-agent, and configures GPG signing. No manual switching.

**Problem solved:** Forgetting to switch identity before committing or pushing.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm use [account-name]` | `--global`, `--dir <path>` | Switch identity. Omit name for **interactive selection** |

**How to use:**
```bash
gitm use work                    # Current repo
gitm use personal --global       # Global
gitm use work --dir ~/projects   # Specific directory
gitm use                        # Interactive: select account
```

---

### Status (`gitm status`)

**Why use it:** See at a glance which identity is active, SSH key count, GPG status, rules, and account count.

**Problem solved:** Uncertainty about which identity is configured before committing.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm status` | — | Show current identity, scope, SSH agent, GPG, rules, accounts |

---

### Detect & Clone (`gitm detect`, `gitm clone`)

**Why use it:** Know which account will be used for a URL before cloning. Clone with the correct identity automatically.

**Problem solved:** Cloning a repo and realizing it's configured with the wrong account.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm detect [url]` | `-v, --verbose`, `--format <email\|name\|json>` | Detect which account matches a URL. Omit URL to use current repo's `remote.origin.url` or **prompt** |
| `gitm clone <url> [path]` | `-v, --verbose`, `-y, --skip-select`, `--auto-rule` | Clone and configure correct account. Interactive selection if multiple accounts |

**How to use:**
```bash
gitm detect https://github.com/org/repo.git
gitm detect   # Uses current repo's remote, or prompts
gitm clone https://github.com/company/repo
gitm clone --auto-rule https://github.com/org/repo   # Add directory rule after clone
```

---

### Directory Rules (`gitm rule`)

**Why use it:** Auto-apply the right identity when you `cd` into a folder. Uses Git's native `includeIf` in `.gitconfig`.

**Problem solved:** Forgetting to switch identity when moving between work and personal projects.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm rule add` | `--dir <path>`, `--account <name>` | Add directory rule. Omit flags for **interactive prompts** |
| `gitm rule list` | — | List all directory identity rules |
| `gitm rule remove` | `--dir <path>` | Remove a rule. Omit `--dir` for **interactive selection** |

**How to use:**
```bash
gitm rule add --dir ~/work --account work
gitm rule add   # Interactive: enter directory, select account
```

---

### Commit Management (`gitm commit`)

**Why use it:** Fix wrong author on commits, rename messages, bulk re-author. Handles history rewrites safely.

**Problem solved:** Committed with wrong email/name; need to fix before pushing or after accidental push.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm commit list` | `--last <n>`, `--repo <path>` | List recent commits with author details. P = pushed |
| `gitm commit rename [hash]` | `--message <msg>`, `--repo <path>` | Change commit message. Omit hash for **interactive selection** |
| `gitm commit reauth [hash]` | `--name`, `--email`, `--repo <path>` | Change author of one commit. Omit hash for **interactive selection**; omit name/email → select account |
| `gitm commit reauth-all` | `--old-email`, `--name`, `--email`, `--repo`, `--force` | Bulk re-author. Omit `--old-email` to match ALL commits. Omit name/email for **interactive prompts** |

**How to use:**
```bash
gitm commit list --last 30
gitm commit rename abc123 --message "fix: correct typo"
gitm commit reauth abc123 --name "Correct Name" --email correct@email.com
gitm commit reauth-all --old-email wrong@email.com --name "Correct" --email correct@email.com
```

---

### Fix Wrong Identity (`gitm fix`)

**Why use it:** Find commits that use the wrong identity and optionally rewrite unpushed ones automatically.

**Problem solved:** You committed several times with wrong identity before noticing. Manual rebase is error-prone.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm fix` | `--apply`, `--last <n>`, `--repo <path>` | Scan for mismatches. `--apply` rewrites unpushed commits (with confirmation) |

**How to use:**
```bash
gitm fix              # Scan for mismatches
gitm fix --apply      # Rewrite unpushed commits (prompts to confirm)
gitm fix --last 10    # Check last 10 commits
```

---

### OAuth & Import (`gitm auth`)

**Why use it:** Import accounts, patterns, and organizations from GitHub/GitLab via OAuth or PAT. No manual entry.

**Problem solved:** Adding many accounts manually is tedious.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm auth` | — | **Interactive menu** — GitHub or GitLab |
| `gitm auth github` | `--token`, `--client-id`, `--client-secret` | Import from GitHub. Omit `--token` for **interactive prompt** |
| `gitm auth gitlab` | `--token`, `--client-id`, `--client-secret` | Import from GitLab |

**How to use:**
```bash
gitm auth github --token ghp_xxx
gitm auth github --client-id ID --client-secret SECRET   # OAuth flow
gitm auth   # Interactive: select provider
```

---

### SSH Keys (`gitm ssh-key` / `gitm key`)

**Why use it:** Generate and manage SSH keys for Git authentication. Keys are stored encrypted per account.

**Problem solved:** Managing multiple SSH keys for different Git providers (work vs personal).

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm ssh-key` | — | **Interactive menu** — Generate, list, delete, show |
| `gitm ssh-key generate` | `-n, --name`, `-t, --type`, `-b, --bits` | Generate new SSH key. Omit flags for **interactive prompts** |
| `gitm ssh-key list` | — | List all stored SSH keys |
| `gitm ssh-key delete [id]` | `-f, --force` | Delete a key. Omit ID for **interactive selection** |
| `gitm ssh-key show [id]` | — | Show key details (public key). Omit ID for **interactive selection** |

**How to use:**
```bash
gitm ssh-key generate --name work-key --type ed25519
gitm ssh-key generate   # Interactive: name, type, bits
```

---

### Backup & Restore

**Why use it:** Migrate or backup your GitMultiverse setup. Optional encrypted SSH keys included.

**Problem solved:** Losing accounts when switching machines or reinstalling.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm backup` | `--output <file>`, `--password`, `--include-keys` | Export accounts, patterns, rules. Default: `~/.config/gitmultiverse/gitmultiverse-backup.json` |
| `gitm restore` | `--input <file>`, `--password`, `-f, --force` | Restore from backup. Omit `--input` for **interactive prompt** |

**How to use:**
```bash
gitm backup --output ~/gitmultiverse-backup.json
gitm backup --include-keys --password secret --output ~/backup.enc
gitm restore --input ~/gitmultiverse-backup.json
gitm restore   # Interactive: prompt for backup path
```

---

### Hooks (`gitm hook`)

**Why use it:** Pre-commit hook validates identity before committing. Blocks wrong-identity commits.

**Problem solved:** Committing with wrong identity despite `gitm use` — human error.

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm hook` | — | **Interactive menu** — Install, remove, status |
| `gitm hook install` | `--global`, `--repo <path>` | Install pre-commit identity validation hook. Omit flags for **interactive scope selection** |
| `gitm hook remove` | `--global`, `--repo <path>` | Remove hook. Omit flags for **interactive scope selection** |
| `gitm hook status` | — | Check if hook is installed, list accounts |

**Note:** For global hook, set `git config --global core.hooksPath ~/.config/git/hooks`.

---

### System & Tools

| Command | Why Use | Problem Solved | Flags |
|---------|---------|----------------|-------|
| `gitm doctor` | Diagnose Git, SSH, PATH, config | Unknown setup issues, missing config | `--fix` |
| `gitm scan [path]` | Find repos and check identity | Bulk audit of repos | — |
| `gitm report [path]` | Health report (text or JSON) | Team onboarding, audits | `--format <text\|json>` |
| `gitm init [path]` | Init repo + select identity | New repo with correct identity | — |
| `gitm prompt` | Show identity in shell | Visibility in prompt | `--install <bash\|zsh\|powershell\|starship>`, `--format` |
| `gitm install` | Install git-interceptor | Auto-wrap `git clone`/`git init` | `-f, --force` |
| `gitm uninstall` | Remove git-interceptor | Revert to system git | — |
| `gitm remove-user` | Remove ALL GitMultiverse data | Clean uninstall | — |

**Prompt setup:**
```bash
eval "$(gitm prompt --install bash)"   # Bash
eval "$(gitm prompt --install zsh)"   # Zsh
gitm prompt --install powershell | Invoke-Expression   # PowerShell
```

---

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

## Interactive Mode

All commands support **interactive mode** when you omit required arguments or flags. Use **arrow keys (↑↓)** to navigate and **Enter** to confirm. Press **Ctrl+C** to cancel.

| Command | Interactive trigger |
|---------|---------------------|
| `gitm` | No subcommand → main menu |
| `gitm account` | No subcommand → menu |
| `gitm account add` | Omit `--name`, `--email`, `--username` → prompts |
| `gitm account update` | Omit account ID → select account |
| `gitm account delete` | Omit account ID → select account |
| `gitm account set-default` | Omit account ID → select account |
| `gitm use` | Omit account name → select account |
| `gitm ssh-key` | No subcommand → menu |
| `gitm ssh-key generate` | Omit `--name` → prompts |
| `gitm ssh-key delete` | Omit key ID → select key |
| `gitm ssh-key show` | Omit key ID → select key |
| `gitm rule` | No subcommand → menu |
| `gitm rule add` | Omit `--dir` or `--account` → prompts |
| `gitm rule remove` | Omit `--dir` → select rule |
| `gitm commit` | No subcommand → menu |
| `gitm commit rename` | Omit hash → select commit from list |
| `gitm commit reauth` | Omit hash → select commit; omit name/email → select account |
| `gitm commit reauth-all` | Omit name/email → select account |
| `gitm auth` | No subcommand → select provider |
| `gitm auth github/gitlab` | Omit `--token` → prompt for token |
| `gitm hook` | No subcommand → menu |
| `gitm hook install/remove` | Omit `--global`/`--repo` → select scope |
| `gitm detect` | Omit URL → use current repo remote or prompt |
| `gitm clone` | Omit URL → prompt for URL |
| `gitm restore` | Omit `--input` → prompt for backup path |
| `gitm backup --include-keys` | No `--password` → prompt for password |
| `gitm fix --apply` | When mismatches found → confirm before rewrite |
| `gitm init` | Always interactive selection |

**Full demos:** See [docs/INTERACTIVE_DEMO.md](docs/INTERACTIVE_DEMO.md) for step-by-step prompts for each interactive flow.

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
