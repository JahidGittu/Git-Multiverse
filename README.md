# GitMultiverse

**Your complete Git workflow manager** — From clone to commit, one tool handles it all.

> Stop juggling accounts. Start shipping with confidence.

---

## In One Sentence

GitMultiverse manages your **whole Git workflow** — accounts, clones, commits, rules, hooks, and backups — so you never push with the wrong identity again.

---

## What is GitMultiverse?

GitMultiverse **manages your entire Git workflow**, not just accounts. It handles:

- **Cloning** — Pick the right identity before you clone
- **Identity** — Switch name, email, SSH key, GPG in one command
- **Commits** — Fix wrong authors, rename messages, re-author in bulk
- **Rules** — Auto-apply the right identity when you enter a folder
- **Hooks** — Block commits that use the wrong identity
- **Backup** — Export and restore everything when you change machines

One tool. One flow. No more mistakes.

---

## Quick Start

**Install (pick one):**

```bash
# Windows — Scoop
scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
scoop install gitmultiverse

# macOS / Linux — Homebrew
brew tap JahidGittu/homebrew-tap
brew install gitmultiverse

# Any platform — Go
go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest

# Windows — Download MSI
# https://github.com/JahidGittu/Git-Multiverse/releases
```

**First steps:**

```bash
# 1. Add your work account
gitm account add --name work --email you@company.com --username you --provider github

# 2. Add your personal account
gitm account add --name personal --email you@gmail.com --username you --provider github

# 3. Switch when you need to
gitm use work          # Use work identity in this repo
gitm use personal      # Use personal identity

# 4. Check what’s active
gitm status
```

---

## Why GitMultiverse?

### The Problem

You have work repos, personal repos, and open-source repos. Each needs a different:
- Name and email
- SSH key
- GPG key (if you sign commits)

**Without GitMultiverse:**
- You forget to switch → push with wrong email
- You juggle `ssh-add` and `git config` all day
- Scripts and aliases break or don’t work everywhere
- You can’t easily see which identity is active

### The Solution

**GitMultiverse does it for you:**

| Task | Before | With GitMultiverse |
|------|--------|---------------------|
| Switch identity | Several `git config` + `ssh-add` | `gitm use work` |
| Clone a repo | Clone, then configure | `gitm clone url` — auto-configured |
| Fix wrong commit | Manual rebase, easy to mess up | `gitm fix --apply` |
| Know active identity | Check git config | `gitm status` |
| Different identity per folder | Complex `includeIf` setup | `gitm rule add --dir ~/work --account work` |

---

## What Can You Do?

### 1. Manage Your Git Accounts

Add, list, update, and switch between accounts.

```bash
gitm account add --name work --email you@company.com --username you --provider github
gitm account list
gitm use work
```

### 2. Clone Repos With the Right Identity

Clone and configure in one step.

```bash
gitm clone https://github.com/company/repo
gitm clone https://github.com/you/personal-project --auto-rule   # Also add folder rule
```

### 3. Auto-Switch by Folder

Set a rule so when you `cd` into `~/work`, work identity applies automatically.

```bash
gitm rule add --dir ~/work --account work
gitm rule add --dir ~/personal --account personal
gitm rule list
```

### 4. Fix Wrong-Identity Commits

Find and fix commits that used the wrong email — before you push.

```bash
gitm fix              # See what’s wrong
gitm fix --apply      # Fix unpushed commits
```

### 5. Manage Commits

View, rename, and change authors on commits.

```bash
gitm commit list
gitm commit rename <hash> --message "Better message"
gitm commit reauth <hash> --name "You" --email "correct@email.com"
```

### 6. Backup and Restore

Move your setup to a new computer.

```bash
gitm backup --output backup.json
# On new machine:
gitm restore --input backup.json
```

### 7. Health Check

Diagnose Git, SSH, and PATH issues.

```bash
gitm doctor
```

### 8. Block Bad Commits

Install a hook so wrong-identity commits are blocked.

```bash
gitm hook install
```

---

## All Commands (Simple List)

| Command | What it does |
|---------|--------------|
| `gitm account add` | Add a Git account |
| `gitm account list` | Show all accounts |
| `gitm use <name>` | Switch to this account |
| `gitm status` | Show current identity |
| `gitm clone <url>` | Clone with right account |
| `gitm rule add` | Auto-use account in a folder |
| `gitm rule list` | Show all rules |
| `gitm fix` | Find wrong-identity commits |
| `gitm fix --apply` | Fix them |
| `gitm commit list` | List recent commits |
| `gitm commit reauth` | Change commit author |
| `gitm backup` | Export your setup |
| `gitm restore` | Import your setup |
| `gitm doctor` | Fix Git/SSH issues |
| `gitm scan` | Check repos for problems |
| `gitm report` | Identity health report |
| `gitm auth github` | Import from GitHub |
| `gitm ssh-key generate` | Create SSH key |
| `gitm hook install` | Install pre-commit hook |

---

## Desktop App (Windows)

GitMultiverse has a **Windows desktop app** with a nice interface:

- Dashboard
- Account management
- Repository scan
- Rules setup
- Config doctor
- Settings

Install the MSI from [Releases](https://github.com/JahidGittu/Git-Multiverse/releases), or build from source (see below).

---

## GitHub Action (CI)

Use GitMultiverse in your CI to enforce commit rules:

```yaml
- uses: JahidGittu/Git-Multiverse/action@main
  with:
    allowed-domains: 'company.com'
    require-signing: 'true'
```

See [action/README.md](action/README.md) for details.

---

## Build from Source

**What you need:** Go 1.22+ (and Node.js + Wails if you want the desktop app).

**Step 1 — Build CLI and tools:**

```powershell
go build -o bin/gitm.exe ./cmd/cli
go build -o bin/gitmultiverse-server.exe ./cmd/backend
go build -o bin/git-interceptor.exe ./cmd/git-interceptor
```

**Step 2 — Build desktop app (optional):**

```powershell
cd frontend; npm install; npm run build; cd ..
copy bin\*.exe cmd\GitMultiverse\bin\
go build -o bin/GitMultiverse.exe ./cmd/GitMultiverse
```

**Step 3 — Build MSI installer (optional):**

```powershell
# Install WiX first: choco install wixtoolset
.\installer\build-msi.ps1 1.0.0
```

**Run all checks:**

```powershell
.\scripts\run-all-checks.ps1
```

Full build guide: [docs/BUILD_WORKFLOW.md](docs/BUILD_WORKFLOW.md)

---

## How It Works (Simple)

```
You add accounts (work, personal, etc.)
        ↓
You switch with one command — or set folder rules
        ↓
GitMultiverse sets: name, email, SSH key, GPG
        ↓
You clone, commit, push — with the right identity every time
```

---

## Install Options

| Method | Command |
|--------|---------|
| **Scoop (Windows)** | `scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket` → `scoop install gitmultiverse` |
| **Homebrew (Mac/Linux)** | `brew tap JahidGittu/homebrew-tap` → `brew install gitmultiverse` |
| **Go** | `go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest` |
| **MSI (Windows)** | Download from [Releases](https://github.com/JahidGittu/Git-Multiverse/releases) |
| **Script (Mac/Linux)** | `curl -fsSL .../install.sh \| bash` |

---

## License

MIT — see [LICENSE](LICENSE).
