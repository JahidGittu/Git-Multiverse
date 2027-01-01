# GitMultiverse

**One tool for your entire Git workflow** — accounts, clones, commits, rules, hooks, backups.

> Stop switching identities manually. Start shipping with confidence.
>
> **Intro Video (Bangla):** [Watch in Main README](../README.md#walkthrough-video-bangla) · [Download 1080p Full HD](https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.0/GitMultiverse-Intro-BN-1080p.mp4)

---

## Software Overview

**GitMultiverse (`v3.0.x` Local-First)** is a multi-account Git identity, encrypted secret vault, local workspace isolation, and cross-device handoff tool that manages commit authorship (`user.name`/`user.email`), transport credentials (`gitm credential` + isolated SSH `IdentitiesOnly` + directory `includeIf` rules), age-based `.env` encryption, pre-AI safety checkpoints, and encrypted `.gmshelf` laptop handoff while helping reduce wrong-account and identity collisions. It provides:

- **CLI** (`gitm`) — Full-featured command-line tool including `gitm auth` (`login`/`refresh`/`status`/`switch`), `gitm env` (`lock`/`unlock`/`rotate`/`run`/`seal`/`open`/`share`), `gitm checkpoint`, `gitm shelf` (`export`/`import`/`sync`/`pull`/`discover`/`devices`), `gitm workspace`, `gitm agent` (`init`/`signal`), `gitm commit --suggest`, `gitm rescue`, `gitm telemetry`, `gitm credential`, `gitm switch`, `gitm whoami`, `gitm rule prune`, `gitm pattern`, `gitm update`, and `gitm repo move-up`
- **Workbench Desktop App** (`GitMultiverse`) — Cross-platform Wails v2 + React workbench (Windows, macOS, Linux) featuring Hybrid Light & Midnight Slate-Indigo Dark themes, VS Code-style background self-updater with SHA-256 verification and clean auto-relaunch, GitHub Token Permissions & Scope Manager, Strict `.git`-Only Repository Guard, Workspaces & Collaboration governance views, Changes & Ship cockpit, `.env & Secrets` encrypted inspector, Pre-AI Checkpoints restore UI, Device Shelf & 1-click Wi-Fi LAN Discovery (`gitm-lan://`), Multi-Drive Scan Roots, Live Push Login Test, Config Precedence Waterfall, and `Ctrl+K` Command Palette
- **Shared encrypted vault** — CLI and Desktop share the same SQLite vault (`~/.config/gitmultiverse/`, Win32 DPAPI-wrapped master key on Windows) and age hybrid recipient slots for the local device by default, with optional legacy SSH compatibility; any classical recipient slot means the vault is not PQ-only

Both interfaces support the implemented local-first feature set: account & PAT vault management, `403` push rescue, GitHub Device Flow OAuth & permission refresh, encrypted `.env.gitm` commits & child-env execution without writing plaintext `.env` to disk by default (the launched process can still read injected variables), ephemeral loopback secret links (`#fragment`), pre-AI git checkpoints, encrypted `.gmshelf` / private GitHub vault handoff (plus 1-click opt-in Wi-Fi LAN discovery & TLS 1.3 + SPKI pinning via `Devices & Sync` or `gitm shelf policy --lan`, disabled by default), smart clone, guarded init, directory rules, commit fixing, SSH keys, hooks, PBKDF2/Argon2id-encrypted backup/restore, opt-in redacted error diagnostics, and health checks. **Stage 6 (`Hosted Control Plane` / SSO / server-side team revocation)** remains `PLANNED` and is not implemented in `v3.0.x`.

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
14. [Software Components](#software-components)
15. [Project Structure](#project-structure)
16. [How It Works](#how-it-works)
17. [Troubleshooting](#troubleshooting)
18. [License](#license)

---

## What is GitMultiverse?

GitMultiverse manages your **complete Git workflow**, not just accounts. It handles:

| Area | What It Does |
|------|--------------|
| **Accounts** | Add, switch, and manage multiple Git identities (work, personal, open source) |
| **Cloning** | Clone repos with the correct identity already configured |
| **Identity** | One command sets name, email, SSH key, and GPG signing |
| **Init** | Initialize new repos with a chosen identity |
| **Rules** | Auto-apply the right identity when you enter a folder |
| **Commits** | Fix wrong authors, rename messages, re-author in bulk; scan and fix mismatched commits |
| **Hooks** | Block commits that use the wrong identity (pre-commit validation) |
| **Backup** | Export and restore your setup when you change machines (PBKDF2 encryption) |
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
| Protect & share `.env` secrets | Copy plaintext `.env` over chat or commit by mistake | `gitm env lock`, `gitm env run -- npm run dev`, `gitm env seal --to github:user`, `gitm env share` |
| Sync unpushed repos across laptops | Zip folders with `node_modules` / plaintext `.env` into cloud drives | `gitm shelf export` / `gitm shelf receive` (`.git` only, TLS 1.3 LAN PIN or NDA `lan-only`) |
| Recover from bad AI edits | `git reset --hard` destroys work or pollutes `git log` | `gitm checkpoint save` & `gitm checkpoint restore` (hidden `refs/gitm-checkpoints/`) |
| Fix 403 push denied | Clear Windows Credential Manager, rewrite remotes & hunt local overrides | `gitm rescue` (or 1 click in Workbench) |
| Isolate HTTPS push logins | Global cached login breaks org & multi-account repos | `gitm switch work` + `!gitm credential` (`useHttpPath=true`) |
| Fix wrong-folder `git init` | Delete `.git` manually and re-init | `gitm repo move-up` |
| Switch identity | Run several git config + ssh-add commands | `gitm use work` / `gitm switch work` |
| Clone a repo | Clone, then configure manually | `gitm clone url` — auto-configured |
| Fix wrong commit | Manual rebase, easy to break | `gitm fix --apply` |
| Check active identity & auth | Dig through `git config --show-origin` | `gitm whoami` / `gitm status` |
| Per-folder identity | Complex `includeIf` in `.gitconfig` | `gitm rule add --dir ~/work --account work` |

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

Every command includes **input/output demos** — both **flag-based** (non-interactive) and **interactive** (prompts, menus) — so you know exactly what to run and what to expect.

### Global Flags

| Flag | Short | Description |
|------|-------|-------------|
| `--verbose` | `-v` | Enable verbose output |
| `--quiet` | `-q` | Suppress non-essential output |
| `--config` | `-c` | Config file path |

**Demo: Version & Help**

```
$ gitm --version

gitm version 2.5.1
```

```
$ gitm --help

GitMultiverse is a tool that handles Git accounts so well,
developers forget they ever had multiple accounts.

Usage:
  gitm [flags]
  gitm [command]

Available Commands:
  account     Manage Git accounts
  auth        Login with OAuth to import accounts automatically
  backup      Export all accounts, patterns, and settings
  clone       Clone a repository with automatic account configuration
  commit      Browse and manage commit identities and messages
  detect      Detect which account would be used for a URL
  doctor      Diagnose and fix Git configuration issues
  fix         Detect and fix wrong-identity commits
  hook        Manage Git pre-commit identity validation hooks
  init        Initialize a new Git repository with a selected identity
  prompt      Output current Git identity for shell prompts
  use         Switch your active Git identity
  ...

Flags:
  -c, --config string   Config file path
  -h, --help            help for gitm
  -q, --quiet           Suppress non-essential output
  -v, --verbose         Enable verbose output
      --version         version for gitm

Use "gitm [command] --help" for more information about a command.
```

---

### Interactive Main Menu (`gitm`)

| Aspect | Details |
|--------|---------|
| **Problem** | You forget which commands exist or prefer a guided flow instead of typing. |
| **Solution** | Run `gitm` with no args for an arrow-key menu: accounts, switch identity, detect, clone, fix repo, rules, commits, fix wrong commits, SSH keys, backup/restore, hooks, auth, status, doctor, help. |
| **How it works** | Uses `SelectOption` to present options; runs the selected command. Press Ctrl+C to cancel. |

**Demo: Interactive only** (no flags — always launches menu)

```
$ gitm

  🚀 GitMultiverse (↑↓ select, Enter to run)

  ? What would you like to do?
  ❯ Manage accounts
    Switch identity (use)
    Detect account for URL
    Clone repository
    Fix repo identity (current folder)
    Manage directory rules
    Manage commits
    Fix wrong-identity commits
    SSH keys
    Backup / Restore
    Hooks
    Auth (OAuth import)
    Status
    Doctor (diagnose)
    Show help

  [Press Enter to run selected]
```

---

### Account Management (`gitm account` / `gitm acc`)

| Aspect | Details |
|--------|---------|
| **Problem** | Multiple Git identities (work, personal, OSS) require manual `git config` edits. One wrong commit can leak credentials or break contribution graphs. |
| **Solution** | Centralize all identities. Each account stores name, email, username, provider (GitHub/GitLab/Bitbucket), optional SSH key, GPG key. Auto-creates domain patterns for detection. |
| **How it works** | Accounts stored in SQLite. Patterns (domain, org, path) map URLs → accounts. Optional PAT stored encrypted. |

**Subcommands & Flags**

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm account` | — | Interactive menu (add, list, update, delete, set-default, credential) |
| `gitm account add` | `-n, --name`, `-e, --email`, `-u, --username`, `-p, --provider`, `-k, --ssh-key`, `-d, --default`, `-g, --gpg-key` | Add account. Omit flags for prompts. Prompts for PAT after add. |
| `gitm account list` | — | List all accounts (ID, name, email, username, default) |
| `gitm account update [id]` | `-n, --name`, `-e, --email`, `-u, --username`, `-p, --provider` | Update account. Omit ID for selection. |
| `gitm account delete [id]` | `-f, --force` | Delete account. Omit ID for selection. |
| `gitm account set-default [id]` | — | Set default for repos without rules. Omit ID for selection. |
| `gitm account credential set [account]` | — | Set Personal Access Token (encrypted). Omit account for selection. |

**Demo 1: With flags** (non-interactive add)

```
$ gitm account add --name work --email you@company.com --username you --provider github

✅ Account 'work' added successfully!
   Email: you@company.com
   Username: you
   Provider: github
```

**Demo 2: Interactive** (omit flags → prompts)

```
$ gitm account add

  Add Git Account (use arrow keys ↑↓ to select, Enter to confirm)

  ? Profile name: work
  ? Email: you@company.com
  ? Username: you
  ? Provider: github
  ? Set as default account? No

✅ Account 'work' added successfully!
   Email: you@company.com
   Username: you
   Provider: github

  ? Set Personal Access Token for passwordless clone? No
```

**Demo 3: List accounts** (with flags or none)

```
$ gitm account list

📋 Configured Git Accounts:
────────────────────────────────────────────────────────────────────────────────
ID    Name            Email                     Username        Default
────────────────────────────────────────────────────────────────────────────────
8a4e29 work            you@company.com           you             ★
a1b2c3d personal        you@gmail.com             myuser
────────────────────────────────────────────────────────────────────────────────

Total: 2 account(s)

Use 'gitm account update <id>' to modify an account
Use 'gitm account set-default <id>' to set the default account
```

**Demo 4: Update** (interactive: omit ID → select from menu)

```
$ gitm account update

  ? Select account to update:
  ❯ work            you@company.com           you
    personal        you@gmail.com              myuser

  [After selection, prompts for new name/email/username if not passed via --name --email --username]
```

**Demo 5: Credential set** (interactive)

```
$ gitm account credential set

  ? Select account to set PAT:
  ❯ work            you@company.com
    personal        you@gmail.com

  ? Personal Access Token: ********

  PAT stored (encrypted)
```

**Demo 6: Full flag reference** (`gitm account add --help`)

```
$ gitm account add --help

Add a new Git account to GitMultiverse.

Usage:
  gitm account add [flags]

Flags:
  -d, --default       Set as default account
  -e, --email string  Git email address
  -g, --gpg-key       GPG key ID for commit signing
  -h, --help          help for add
  -n, --name string   Account name (e.g., personal, work)
  -p, --provider      github, gitlab, bitbucket (default "github")
  -k, --ssh-key       SSH key name
  -u, --username      Git username
```

---

### Switch Identity (`gitm use`)

| Aspect | Details |
|--------|---------|
| **Problem** | Forgetting to switch identity before committing or pushing; manual `git config` + `ssh-add` is error-prone. |
| **Solution** | One command sets `user.name`, `user.email`, loads SSH key into agent, configures GPG. |
| **How it works** | Writes to local/global/dir scope; runs `ssh-add` for the account's key; sets `commit.gpgsign` if GPG configured. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm use [account-name]` | `--global`, `--dir <path>` | Switch identity. Omit name for selection. |

**Demo 1: With flags** (account name + scope)

```
$ gitm use work

Switched to: work <you@company.com>
Scope: local
```

```
$ gitm use personal --global

Switched to: personal <you@gmail.com>
Scope: global
```

**Demo 2: Interactive** (omit name → arrow-key selection)

```
$ gitm use

  ? Select account to use:
  ❯ work            you@company.com
    personal        you@gmail.com

  [Press Enter]

Switched to: work <you@company.com>
Scope: local
```

**Demo 3: Error** (account name not found)

```
$ gitm use work

Error: account 'work' not found. Run 'gitm account list' to see available accounts
```

---

### Status (`gitm status`)

| Aspect | Details |
|--------|---------|
| **Problem** | Uncertainty about which identity is active before committing. |
| **Solution** | Shows identity, scope, SSH agent keys, GPG, rules count, accounts count, Git version. |
| **How it works** | Reads `git config user.name/email`, `ssh-add -l`, `git config user.signingkey`, `includeIf` rules, DB accounts. |

**Demo: With flags or none** (no required args)

```
$ gitm status

GitMultiverse Status
====================

  Identity:   Jahid Hossen <jahid.hossen.me@gmail.com>
  Scope:      local (C:/Users/Fazlu/Desktop/software/Git-Multiverse)
  SSH Agent:  0 key(s) loaded
  GPG Key:    (not configured)
  Rules:      0 active
  Accounts:   2 configured

  Git:        git version 2.53.0.windows.1
  CLI:        OK
```

---

### Detect Account (`gitm detect`)

| Aspect | Details |
|--------|---------|
| **Problem** | You don't know which account will be used for a URL before cloning; wrong account = wrong identity. |
| **Solution** | Matches URL against patterns (domain, org, path). Returns account and confidence. Machine-friendly formats for hooks. |
| **How it works** | Parses URL, queries patterns (domain → email, org → account), fallback to default. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm detect [url]` | `-v, --verbose`, `--format <email\|name\|json>` | Detect account. Omit URL → current repo remote or prompt. |

**Demo 1: With URL** (flags: none or `--verbose`)

```
$ gitm detect https://github.com/gitmultiverse/gitmultiverse.git

🔍 Detection Results:
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
URL:       https://github.com/gitmultiverse/gitmultiverse.git
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Account:   Jahid Hossen
Email:     jahid.hossen.me@gmail.com
Username:  Jahid Hossen
Provider:  github
Type:      personal
Default:   true
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Confidence: 🔴 50.0% (Low - using fallback)

✅ This account will be automatically configured when you clone this repository.
```

**Demo 2: Machine-friendly** (for hooks, scripts)

```
$ gitm detect https://github.com/org/repo --format email

jahid.hossen.me@gmail.com
```

```
$ gitm detect https://github.com/org/repo --format json

{"account":"Jahid Hossen","email":"jahid.hossen.me@gmail.com","name":"Jahid Hossen"}
```

**Demo 3: Interactive** (omit URL → uses current repo remote, or prompts)

```
$ gitm detect
# In repo: uses remote.origin.url automatically
# Outside repo:
  ? Repository URL (e.g. https://github.com/org/repo.git): https://github.com/myorg/repo.git

🔍 Detection Results: ...
```

---

### Smart Clone (`gitm clone`)

| Aspect | Details |
|--------|---------|
| **Problem** | Clone a repo and it's configured with the wrong identity; credential pop-ups; no account for new org. |
| **Solution** | Pattern detection → Identity Decision Menu (Add New \| Use Existing \| Cancel). Pre-clone access check, credential.username injection, optional PAT storage. Learning: suggests org rule after 2+ same selections. |
| **How it works** | Detects org from URL; if no match, shows menu. Builds authenticated URL for private repos. Sets credential.username, user.name, user.email post-clone. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm clone <url> [path]` | `-v, --verbose`, `-y, --skip-select`, `--auto-rule` | Clone with identity. `--skip-select` = auto-pick when 1 account or high confidence. `--auto-rule` = add dir rule after clone. |

**Demo 1: With flags** (single account → auto-use)

```
$ gitm clone -y https://github.com/company/repo

✅ Using your only account: work (you@company.com)

Cloning into 'repo'...
remote: Enumerating objects: 42, done.
...
```

**Demo 2: Interactive** (multiple accounts → Identity Decision Menu)

```
$ gitm clone https://github.com/myorg/myrepo

  ? Which account to use for this repository?
  ❯ Add New Account (create identity + clone)
    work            you@company.com
    personal        you@gmail.com
    Cancel

  [Select "work" + Enter]

✅ Using account: work

Cloning into 'myrepo'...
...
✅ Identity set: work <you@company.com>
   credential.username: you
   user.name: work
   user.email: you@company.com
```

**Demo 3: With `--auto-rule`**

```
$ gitm clone --auto-rule https://github.com/org/repo ./my-project

... clone output ...
✅ Directory rule added: ~/projects/my-project → work
```

---

### Directory Rules (`gitm rule`)

| Aspect | Details |
|--------|---------|
| **Problem** | Forgetting to switch identity when moving between `~/work` and `~/personal`. |
| **Solution** | Uses Git's `includeIf` in `.gitconfig`. When you `cd` into a dir, Git loads that identity. |
| **How it works** | Adds `[includeIf "gitdir:~/work/"]` → `path = ~/.config/gitmultiverse/work.gitconfig`. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm rule add` | `--dir <path>`, `--account <name>` | Add rule. Omit for prompts. |
| `gitm rule list` | — | List all rules |
| `gitm rule remove` | `--dir <path>` | Remove rule. Omit for selection. |

**Demo 1: With flags**

```
$ gitm rule add --dir ~/work --account work

✅ Rule added: ~/work → work
```

```
$ gitm rule list

Directory Rules:
  ~/work     → work
  ~/personal → personal
```

**Demo 2: Interactive** (omit `--dir` or `--account` → prompts)

```
$ gitm rule add

  ? Directory path (e.g. ~/work): ~/work
  ? Select account:
  ❯ work            you@company.com
    personal        you@gmail.com

✅ Rule added: ~/work → work
```

```
$ gitm rule list

No directory rules configured.
Add one with: gitm rule add --dir ~/work --account work-github
```

---

### Commit Management (`gitm commit`)

| Aspect | Details |
|--------|---------|
| **Problem** | Committed with wrong email/name; need to fix before pushing or after accidental push. Message typo or author mistake. |
| **Solution** | List commits, rename message, re-author single commit or bulk rewrite. Handles history rewrites safely. |
| **How it works** | Uses `git rebase -i` / `filter-branch` / `filter-repo`-style rewrites. Pushed commits shown; `--force` allows rewriting pushed (use with care). |

**Subcommands**

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm commit` | — | Interactive menu (list, rename, reauth, reauth-all) |
| `gitm commit list` | `--last <n>`, `--repo <path>` | List commits with author. P = pushed. |
| `gitm commit rename [hash]` | `--message <msg>`, `--repo <path>` | Change message. Omit hash for selection; omit message for prompt. |
| `gitm commit reauth [hash]` | `--name`, `--email`, `--repo <path>` | Re-author one commit. Omit hash/name/email for selection/prompts. |
| `gitm commit reauth-all` | `--old-email`, `--name`, `--email`, `--repo`, `--force` | Bulk re-author. Omit `--old-email` = all commits. Omit name/email for prompts. |

**Demo 1: List** (with flags)

```
$ gitm commit list --last 5

HASH       AUTHOR                    EMAIL                          MESSAGE
----------------------------------------------------------------------------------------------------
7ce145d P Jahid Hossen              jahid.hossen.me@gmail.com      chore: bump version to 1.5.0
c16bab7 P Jahid Hossen              jahid.hossen.me@gmail.com      feat(ui): Clone and Detect as in-app pan..
cc931ac P Jahid Hossen              jahid.hossen.me@gmail.com      docs: add README updates and interactive..
6bb1ffb P Jahid Hossen              jahid.hossen.me@gmail.com      feat(cli): interactive menus, error hand..
8fdab07 P Jahid Hossen              jahid.hossen.me@gmail.com      fix(ci): use homebrew not brew in gorele..

5 commit(s) shown. P = pushed to remote.
```

**Demo 2: Rename** (with flags)

```
$ gitm commit rename abc123 --message "fix: correct typo"

✅ Commit abc123 message updated.
```

**Demo 3: Rename interactive** (omit hash → select commit; omit message → prompt)

```
$ gitm commit rename

  ? Select commit to rename:
  ❯ 7ce145d chore: bump version to 1.5.0
    c16bab7 feat(ui): Clone and Detect as in-app pan..
  ? Enter new message (e.g. fix: correct typo): fix: correct version bump

✅ Commit 7ce145d message updated.
```

**Demo 4: Reauth** (with flags)

```
$ gitm commit reauth abc123 --name "Correct Name" --email correct@email.com

✅ Re-authored commit abc123 to Correct Name <correct@email.com>
```

**Demo 5: Reauth-all** (with flags)

```
$ gitm commit reauth-all --old-email wrong@email.com --name "Correct" --email correct@email.com

✅ Rewrote 5 commit(s) to Correct <correct@email.com>

   Some were pushed. Run: git push --force
```

---

### Fix Wrong Identity (`gitm fix`)

| Aspect | Details |
|--------|---------|
| **Problem** | You committed several times with the wrong identity before noticing. Manual rebase is error-prone. |
| **Solution** | Scan for mismatches (expected vs actual author). Optionally rewrite unpushed commits with correct identity. |
| **How it works** | Compares commits to expected identity (from remote URL detection or repo config). `--apply` runs rewrite with confirmation. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm fix` | `--apply`, `--last <n>`, `--repo <path>` | Scan. `--apply` rewrites unpushed. `--last` = commits to check. |

**Demo 1: Scan only** (no `--apply`)

```
$ gitm fix

All recent commits match the configured identity.
```

```
$ gitm fix --last 10

Found 3 mismatched commit(s):

  7ce145d chore: bump version
    Author:   Wrong Name <wrong@email.com>
    Expected: Jahid Hossen <jahid.hossen.me@gmail.com>
    Status:   UNPUSHED (fixable)

  ...

Summary: 2 fixable (unpushed), 1 already pushed

Run 'gitm fix --apply' to rewrite unpushed commits.
```

**Demo 2: Fix** (with `--apply` → confirmation)

```
$ gitm fix --apply --last 10

Found 2 mismatched commit(s): ...
Summary: 2 fixable (unpushed), 0 already pushed

  ? Rewrite 2 unpushed commit(s) with correct identity? Yes

Rewrote 2 commit(s) to Jahid Hossen <jahid.hossen.me@gmail.com>
```

---

### Repo Fix Identity (`gitm repo fix-identity` / `gitm repo use`)

| Aspect | Details |
|--------|---------|
| **Problem** | Current folder is a Git repo but has wrong identity configured. |
| **Solution** | Pick account, set credential.username, user.name, user.email. Optionally rewrite remote URL with username. |
| **How it works** | Shows account picker; writes local git config; optionally `remote set-url` with username for HTTPS. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm repo fix-identity` | `--rewrite-remote` | Fix identity. `--rewrite-remote` = inject username into remote URL. |
| `gitm repo use` | Same | Alias for fix-identity. |

**Demo 1: Interactive** (omit flags → account picker)

```
$ gitm repo fix-identity

  ? Select account for this repository:
  ❯ work            you@company.com
    personal        you@gmail.com

✅ Identity set: work <you@company.com>
   credential.username: you
   user.name: work
   user.email: you@company.com
```

**Demo 2: With `--rewrite-remote`**

```
$ gitm repo fix-identity --rewrite-remote

  ? Select account for this repository: work

✅ Identity set: work <you@company.com>
   credential.username: you
   user.name: work
   user.email: you@company.com
   remote.origin.url: https://you@github.com/org/repo.git
```

---

### OAuth & Import (`gitm auth`)

| Aspect | Details |
|--------|---------|
| **Problem** | Adding many accounts manually is tedious. |
| **Solution** | Import from GitHub/GitLab via OAuth or PAT. Creates accounts, org patterns, detection rules. |
| **How it works** | OAuth flow or PAT; calls provider API for user/orgs; creates accounts and patterns. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm auth` | — | Interactive menu (GitHub, GitLab) |
| `gitm auth github` | `--token`, `--client-id`, `--client-secret` | Import from GitHub |
| `gitm auth gitlab` | `--token`, `--client-id`, `--client-secret` | Import from GitLab |

**Demo 1: With flags** (PAT)

```
$ gitm auth github --token ghp_xxxxxxxxxxxx

Importing from github...

Import complete:
  Accounts created:  1
  Patterns created:  5
  Organizations:     [my-org, company]
  Verified emails:   [you@company.com]
```

**Demo 2: Interactive** (omit token → prompt)

```
$ gitm auth

  ? Import from which provider?
  ❯ GitHub
    GitLab

  [Select GitHub]

$ gitm auth github

  ? GitHub Personal Access Token (or leave empty for OAuth): ghp_***

Importing from github...
Import complete: ...
```

**Demo 3: OAuth** (with client credentials)

```
$ gitm auth github --client-id YOUR_ID --client-secret YOUR_SECRET

Starting github OAuth flow...
Authorization successful!
Import complete: ...
```

---

### SSH Keys (`gitm ssh-key` / `gitm key`)

| Aspect | Details |
|--------|---------|
| **Problem** | Managing multiple SSH keys for work vs personal; keys stored insecurely. |
| **Solution** | Generate, list, delete keys. Stored encrypted per account. Link keys to accounts. |
| **How it works** | Keys in DB with AES-256-GCM. Generate creates key pair, stores private key encrypted. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm ssh-key` | — | Interactive menu |
| `gitm ssh-key generate` | `-n, --name`, `-t, --type`, `-b, --bits` | Generate key. Omit for prompts. |
| `gitm ssh-key list` | — | List keys |
| `gitm ssh-key delete [id]` | `-f, --force` | Delete key. Omit ID for selection. |
| `gitm ssh-key show [id]` | — | Show public key. Omit ID for selection. |

**Demo 1: With flags**

```
$ gitm ssh-key generate --name work-key --type ed25519

✅ SSH key 'work-key' generated.
   Path: ~/.ssh/work-key
   Public key: ssh-ed25519 AAAAC3NzaC1lZDI1NTE5... user@host
```

```
$ gitm ssh-key list

No SSH keys configured yet.
Use 'gitm ssh-key generate' to create a new key.
```

**Demo 2: Interactive** (omit flags → prompts)

```
$ gitm ssh-key generate

  ? Key name: work-key
  ? Key type: ed25519
  ? Key size (bits): 256

✅ SSH key 'work-key' generated.
```

```
$ gitm ssh-key show

  ? Select key to show:
  ❯ work-key
    personal-key

ssh-ed25519 AAAAC3NzaC1lZDI1NTE5... work-key
```

---

### Backup & Restore

| Aspect | Details |
|--------|---------|
| **Problem** | Losing accounts when switching machines or reinstalling. |
| **Solution** | Export accounts, patterns, rules. Optional encrypted SSH keys. Restore merges or overwrites. Post-restore checklist for PAT setup. |
| **How it works** | Backup = JSON export (AES-256-GCM for keys if `--include-keys --password`). Restore reads, merges accounts, shows PAT checklist. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm backup` | `--output <file>`, `--password`, `--include-keys` | Export. Default: `~/.config/gitmultiverse/gitmultiverse-backup.json` |
| `gitm restore` | `--input <file>`, `--password`, `-f, --force` | Restore. Omit `--input` for prompt. `-f` skips confirmation. |

**Demo 1: Backup** (with default output)

```
$ gitm backup

Backup saved to: C:\Users\Fazlu\.config\gitmultiverse\gitmultiverse-backup.json
  Accounts: 2
  Patterns: 0
  Rules:    0
```

```
$ gitm backup --output ~/gitmultiverse-backup.json

Backup saved to: /home/user/gitmultiverse-backup.json
  Accounts: 2
  Patterns: 0
  Rules:    0
```

**Demo 2: Encrypted backup** (interactive password prompt if `--password` omitted)

```
$ gitm backup --include-keys --password secret --output ~/backup.enc

  ? Encryption password (required for SSH keys): ****

Backup saved to: /home/user/backup.enc
  Accounts: 2
  Patterns: 0
  Rules:    0
  SSH Keys: 1
  Encrypted: yes
```

**Demo 3: Restore** (with flags)

```
$ gitm restore --input ~/gitmultiverse-backup.json

Restore complete from: /home/user/gitmultiverse-backup.json
  Accounts: 2
  Patterns: 0
  Rules:    0

📋 Post-restore checklist:
  ✓ Accounts restored
  ⚠ For private repos, set PAT per account: gitm account credential set
    (1 account(s) without stored credential)
```

**Demo 4: Restore interactive** (omit `--input` → prompt)

```
$ gitm restore

  ? Backup file path (e.g. ~/gitmultiverse-backup.json): ~/backup.json

  ? Restore will merge or overwrite existing accounts. Continue? Yes

Restore complete from: /home/user/backup.json
  ...
```

---

### Hooks (`gitm hook`)

| Aspect | Details |
|--------|---------|
| **Problem** | Committing with wrong identity despite `gitm use` — human error. |
| **Solution** | Pre-commit hook validates identity. Compares configured email to `gitm detect --format email`. Blocks commit on mismatch. |
| **How it works** | Installs pre-commit script. On commit, reads `user.email`, `remote.origin.url`, runs detect. Exit 1 on mismatch. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm hook` | — | Interactive menu (install, remove, status) |
| `gitm hook install` | `--global`, `--repo <path>` | Install. Omit for scope selection. |
| `gitm hook remove` | `--global`, `--repo <path>` | Remove. Omit for scope selection. |
| `gitm hook status` | — | Check if installed, list accounts |

**Demo 1: With flags**

```
$ gitm hook install --repo .

✅ Pre-commit hook installed (current repository)
```

```
$ gitm hook status

Accounts configured: 2
  • Jahid Hossen <jahid.hossen.me@gmail.com> [github] (default)
  • AD Jahangir <jahangirad14@gmail.com> [github]

Global pre-commit hook: not installed
```

**Demo 2: Interactive** (omit flags → scope selection)

```
$ gitm hook install

  ? Install hook:
  ❯ Current repository
    Globally (all repos)

  [Select Current repository]

✅ Pre-commit hook installed (current repository)
```

---

### Credential Helper (`gitm credential`)

| Aspect | Details |
|--------|---------|
| **Problem** | Git credential pop-ups; entering PAT every time. |
| **Solution** | Git credential helper. Git calls `gitm credential get`; returns username + PAT from stored account. |
| **How it works** | Implements Git credential protocol. Reads protocol/host/path from stdin; detects account; outputs username + PAT. Only responds to `get`. |

**Setup:**
```bash
git config --global credential.helper '!gitm credential'
```

**Demo: Git credential protocol** (Git invokes this; no direct run)

```
# When Git needs credentials for https://github.com/org/repo:
# Git sends to stdin:
protocol=https
host=github.com
path=org/repo.git

# gitm credential get outputs:
username=you
password=ghp_xxxxxxxxxxxx

# Git uses these for authentication — no pop-up.
```

---

### Doctor (`gitm doctor`)

| Aspect | Details |
|--------|---------|
| **Problem** | Unknown setup issues: Git not found, SSH broken, PATH wrong, missing config. |
| **Solution** | Run diagnostics: Git, SSH, PATH, credentials, DB, token health. Auto-fix where possible. |
| **How it works** | Checks each component; `--fix` runs fixes for auto-fixable items. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm doctor` | `--fix` | Diagnose. `--fix` = auto-fix. |

**Demo 1: Diagnose only**

```
$ gitm doctor

GitMultiverse Configuration Doctor
==================================

  ✓  git-installed                  Git is installed and available
  ✓  git-version                    git version 2.53.0.windows.1
  ✓  global-git-config              Global config: Jahid Hossen <jahid.hossen.me@gmail.com>
  ✓  ssh-directory                  ~/.ssh directory exists
  !  ssh-agent                      SSH agent service is not running
  ✓  ssh-connectivity-github.com    SSH connectivity to github.com is working
  ✓  ssh-connectivity-gitlab.com    SSH connectivity to gitlab.com is working
  !  cli-in-path                    gitm CLI is not in PATH
  ✓  database-health                Database is healthy
  ✓  accounts-configured            2 account(s) configured
  ✓  ssh-key-permissions            SSH key permissions check skipped on Windows
  i  git-credential-helper          No Git credential helper configured

10 passed, 2 issues

Run 'gitm doctor --fix' to auto-fix where possible.
```

**Demo 2: With `--fix`**

```
$ gitm doctor --fix

... same output plus ...
     → Auto-fixed!   (for items that can be auto-fixed)
```

---

### Scan (`gitm scan`)

| Aspect | Details |
|--------|---------|
| **Problem** | Bulk audit: which repos have wrong identity? |
| **Solution** | Walk directory tree, find Git repos, check identity vs GitMultiverse accounts. |
| **How it works** | Recursively finds `.git` dirs; compares `user.email` to known accounts; reports mismatches. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm scan [path]` | — | Scan. Default path: current dir. |

**Demo: With path or default**

```
$ gitm scan .

Found 1 repositories (0 with issues)

  [OK] .
         Identity: Jahid Hossen <jahid.hossen.me@gmail.com>
         Account:  Jahid Hossen
         Remote:   https://github.com/JahidGittu/Git-Multiverse.git
```

```
$ gitm scan ~/projects

Found 5 repositories (2 with issues)

  [OK] ~/projects/repo1
         Identity: work <you@company.com>
  [unknown-identity] ~/projects/repo2
         Identity: wrong@email.com
         ...
```

---

### Report (`gitm report`)

| Aspect | Details |
|--------|---------|
| **Problem** | Team onboarding, audits; need summary table and suggested fixes. |
| **Solution** | Health report: total repos, issues count, table per repo, suggested fixes. JSON output for automation. |
| **How it works** | Same scan as `gitm scan`; formats as report; suggests `gitm use` or `gitm account add` per issue. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm report [path]` | `--format <text\|json>` | Report. Default: text. |

**Demo 1: Text format** (default)

```
$ gitm report .

GitMultiverse Repository Health Report
======================================

  Total repos:   1
  With issues:   0
  Healthy:       1

Repositories:
──────────────────────────────────────────────────────────────────────────────────────────
PATH                                               STATUS       IDENTITY
──────────────────────────────────────────────────────────────────────────────────────────
.                                                  ✓ ok         Jahid Hossen <jahid.hossen..
──────────────────────────────────────────────────────────────────────────────────────────
```

**Demo 2: JSON format**

```
$ gitm report ~/projects --format json

{"total":5,"issues":2,"repos":[{"path":"/home/user/projects/repo1","remote":"...","userName":"work","userEmail":"you@company.com","account":"work","status":"ok","hasIssue":false},...]}
```

---

### Init (`gitm init`)

| Aspect | Details |
|--------|---------|
| **Problem** | New repo needs identity; easy to forget to set it. |
| **Solution** | Run `git init` and interactively select account. Sets user.name, user.email locally. |
| **How it works** | Shows account picker; runs `git init`; sets local config. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm init [path]` | — | Init repo with identity. Default path: `.` |

**Demo: Interactive** (always shows account picker)

```
$ gitm init

  ? Select account for this repository:
  ❯ work            you@company.com
    personal        you@gmail.com

  Initializing '.' with work...
  Configuring local identity...

✅ Repository initialized successfully!
   Path:     .
   Identity: work <you@company.com>
```

```
$ gitm init ./my-new-repo

  ? Select account for this repository: work

  Initializing './my-new-repo' with work...
  Configuring local identity...

✅ Repository initialized successfully!
   Path:     ./my-new-repo
   Identity: work <you@company.com>
```

---

### Prompt (`gitm prompt`)

| Aspect | Details |
|--------|---------|
| **Problem** | No visibility of current identity in shell. |
| **Solution** | Output identity for shell prompts. Install scripts for Bash, Zsh, PowerShell, Starship. |
| **How it works** | Reads `git config user.name/email`; outputs formatted string. `--install` prints integration script. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm prompt` | `--install <bash\|zsh\|powershell\|starship>`, `--format <default\|short\|json>` | Output identity or install script. |

**Demo 1: Show identity** (no flags)

```
$ gitm prompt

Jahid Hossen (jahid.hossen.me@gmail.com)
```

**Demo 2: With format**

```
$ gitm prompt --format short

jahid.hossen.me@gmail.com
```

```
$ gitm prompt --format json

{"name":"Jahid Hossen","email":"jahid.hossen.me@gmail.com"}
```

**Demo 3: Install script** (for shell integration)

```
$ gitm prompt --install bash

# GitMultiverse prompt integration for Bash
# Add this to your ~/.bashrc
__gitm_prompt() {
  local identity
  identity=$(gitm prompt 2>/dev/null)
  if [ -n "$identity" ]; then
    echo " [$identity]"
  fi
}
PS1='${PS1}\[\e[36m\]$(__gitm_prompt)\[\e[0m\] '
```

---

### Install / Uninstall (`gitm install`, `gitm uninstall`)

| Aspect | Details |
|--------|---------|
| **Problem** | Want `git clone` to auto-use GitMultiverse without typing `gitm clone`. |
| **Solution** | Install git-interceptor as `git` in PATH. Intercepts only `clone` and `init`; passes other commands to real git. |
| **How it works** | Copies interceptor to `~/.config/gitmultiverse/bin/git`; user adds to PATH. |

| Command | Flags | Description |
|---------|-------|-------------|
| `gitm install` | `-f, --force` | Install interceptor |
| `gitm uninstall` | — | Remove interceptor |

**Demo 1: Install**

```
$ gitm install

🔧 Installing GitMultiverse Git Interceptor...

✅ Git interceptor installed!
   Location: C:\Users\Fazlu\.config\gitmultiverse\bin\git.exe

📋 To complete installation, add the following to your shell configuration:

Windows (PowerShell):
   $env:PATH = "C:\Users\Fazlu\.config\gitmultiverse\bin;$env:PATH"
   Add to your PowerShell profile to make permanent

✨ Then use 'git clone' normally - GitMultiverse will handle the rest!
```

**Demo 2: With `--force`**

```
$ gitm install -f

🔧 Installing GitMultiverse Git Interceptor...
✅ Git interceptor installed!
   Location: ...
```

**Demo 3: Uninstall**

```
$ gitm uninstall

🔧 Uninstalling GitMultiverse Git Interceptor...
✅ Git interceptor removed!

⚠️  Remember to remove the following from your shell configuration:
   export PATH="/home/user/.config/gitmultiverse/bin:$PATH"
```

---

### Remove User (`gitm remove-user`)

| Aspect | Details |
|--------|---------|
| **Problem** | Clean uninstall; remove ALL GitMultiverse data from device. |
| **Solution** | Removes accounts, SSH keys, patterns, rules, credentials, config. **Never touches repos or project files.** |
| **How it works** | Prompts to type `DELETE`. Removes DB records, ~/.ssh keys, ~/.config/gitmultiverse. |

**Demo: Interactive only** (must type `DELETE` to confirm)

```
$ gitm remove-user

🗑️  GitMultiverse Complete Account Removal
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

  WILL REMOVE from this device:
    • Account identity profiles (database)
    • SSH keys (database + ~/.ssh/)
    • Global .gitconfig (user.name, user.email)
    • Stored credentials (Credential Manager)
    • Patterns, clone history, audit logs
    • Sessions, team memberships
    • App config (~/.config/gitmultiverse/)

  WILL NOT TOUCH:
    ✓ Your Git repositories and project files
    ✓ Your code, commits, branches

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  ? Type 'DELETE' to confirm (or Enter to cancel): DELETE

  Removing all account data...

✅ Done. All Git accounts removed from this device.
   Your repositories and project files are untouched.
```

```
  ? Type 'DELETE' to confirm (or Enter to cancel): [Enter]

  Cancelled. No data was removed.
```

---

### Shortcuts & Aliases

| Full | Short / Alias |
|------|---------------|
| `account` | `acc` |
| `ssh-key` | `key` |
| `delete` | `del` |
| `remove-user` | `rm-user` |
| `repo fix-identity` | `repo use` |
| `commit rename` | `commit reword` |
| `commit reauth` | `commit reauthor` |
| `commit reauth-all` | `commit reauthor-all` |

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

| Feature | CLI | Desktop | Description |
|---------|-----|---------|-------------|
| **Profile Switcher** | `gitm use` | Dashboard | One action sets name, email, SSH key, GPG |
| **Directory Rules** | `gitm rule` | Rules | Auto-apply identity based on folder |
| **Smart Clone** | `gitm clone` | Clone | Clone URL → auto-detect and configure account |
| **Init Repo** | `gitm init` | Init Repo | New repo with chosen identity |
| **Fix Repo Identity** | `gitm repo fix-identity` | Repositories | Set identity in existing repo |
| **Fix Wrong Commits** | `gitm fix` | Commits | Scan and rewrite mismatched commits |
| **Commit Manager** | `gitm commit` | Commits | List, rename, re-author, bulk re-auth |
| **OAuth Import** | `gitm auth` | Accounts | Import from GitHub/GitLab |
| **Backup/Restore** | `gitm backup/restore` | Settings | Export/import with optional encrypted keys |
| **Config Doctor** | `gitm doctor` | Doctor | Diagnose Git, SSH, PATH |
| **Hooks** | `gitm hook` | Hooks | Install/remove pre-commit identity validation |
| **Repo Scanner** | `gitm scan` | Repositories | Find repos and check identity |
| **Health Report** | `gitm report` | — | Summary table or JSON |
| **Git Interceptor** | `gitm install` | Installer | Wraps `git clone`/`git init` |
| **GitHub Action** | — | — | CI identity enforcement |

---

## Desktop App

**GitMultiverse.exe** is the Windows desktop application (native GUI via lxn/walk). It offers the same features as the CLI through an intuitive interface. CLI and Desktop share the same database — changes in one appear in the other immediately.

### Layout

- **Top bar** — Backup and Restore (with tooltips)
- **Sidebar** — Quick access to all features
- **Main area** — Accounts panel (with Quick Start guide), CLI Reference, Clone, and Detect panels

### Features (Sidebar)

| Section | Features |
|---------|----------|
| **Accounts** | Add, edit, remove accounts; set default; Quick Start guide; auto-import from Git config |
| **CLI Reference** | Browse all `gitm` commands by category |
| **Clone** | Clone repository with account selection; path browse; progress indicator |
| **Detect account** | Paste URL → detect suggested account; path browse; progress indicator |
| **Switch identity** | Set active account (local or global) |
| **Rules** | Directory rules (git includeIf); add/remove; path browse |
| **Init repo** | Initialize a new Git repository with selected account; path browse |
| **SSH Keys** | Generate, list, delete keys; copy public key; AES-256-GCM encrypted storage |
| **Hooks** | Install/remove pre-commit identity validation hook (global or per repo) |
| **Auth (OAuth)** | OAuth import for GitHub/GitLab; progress indicator |
| **Doctor** | Diagnose and fix Git, SSH, PATH, database issues; progress indicator |
| **Fix commits** | Scan repo and fix wrong identity; path browse; progress indicator |
| **Report** | Scan path for repos and report identity status; path browse; progress indicator |

### UX Highlights

- **Progress bars** — Long-running tasks (Backup, Restore, Auth, Doctor, Fix, Report) show progress
- **Path browse** — Browse buttons for folder/file selection in Backup, Restore, Rules, Init, Fix, Report, Clone, Detect
- **Tooltips** — Backup and Restore buttons in the top bar
- **Copy public key** — One-click copy in SSH Keys dialog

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

### Step 1: Build CLI, Server, Interceptor

```powershell
go build -o bin/gitm.exe ./cmd/cli
go build -o bin/gitmultiverse-server.exe ./cmd/backend
go build -o bin/git-interceptor.exe ./cmd/git-interceptor
```

### Step 2: Build Desktop App (Optional)

```powershell
New-Item -ItemType Directory -Path cmd/GitMultiverse/bin -Force
Copy-Item bin/gitm.exe, bin/gitmultiverse-server.exe, bin/git-interceptor.exe cmd/GitMultiverse/bin/
go build -ldflags "-H=windowsgui" -o bin/GitMultiverse.exe ./cmd/GitMultiverse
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
| Desktop GUI | Windows native (lxn/walk) |
| Database | SQLite (local) |
| Encryption | AES-256-GCM (SSH keys), PBKDF2 (backup) |
| Installer | Go (embedded binaries: gitm, server, interceptor) |

---

## Software Components

| Component | Purpose |
|-----------|---------|
| **gitm.exe** | CLI — all commands, interactive menus, credential helper |
| **GitMultiverse.exe** | Desktop app — GUI with same features, Windows installer |
| **gitmultiverse-server.exe** | REST API (backend for optional web/remote use) |
| **git-interceptor.exe** | Wraps `git clone`/`git init` when installed via `gitm install` |
| **SQLite DB** | `~/.config/gitmultiverse/gitmultiverse.db` — shared by CLI and Desktop |

**Parity:** CLI and Desktop share the same database. Add an account in CLI → it appears in Desktop. Add a rule in Desktop → `gitm rule list` shows it. See [docs/SOFTWARE_CLI_PARITY.md](docs/SOFTWARE_CLI_PARITY.md).

---

## Project Structure

```
cmd/
  cli/              # gitm CLI
  backend/          # REST API server
  git-interceptor/  # Git wrapper
  GitMultiverse/    # Desktop app (native Windows GUI)

internal/
  cmd/              # CLI commands (Cobra)
  config/           # Configuration
  handlers/         # HTTP handlers
  middleware/       # Auth, logging
  models/           # Data models
  repository/       # Database layer
  services/         # Business logic
  ui/               # Desktop GUI (dialogs, panels, walk widgets)

frontend/           # React app (optional Wails build)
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
