# GitMultiverse: Software & CLI Parity

## Overview

GitMultiverse has **two user interfaces** that share the same backend:

| Platform | Technology | Entry |
|----------|------------|-------|
| **CLI** | Go + Cobra | `gitm` command |
| **Desktop** | Wails + React (Windows) | GitMultiverse.exe |

Both use the **same SQLite database** (`~/.config/gitmultiverse/gitmultiverse.db`) and config directory. Changes in one are immediately visible in the other.

---

## Data Flow & Sync

```
┌─────────────────┐     ┌──────────────────────────┐     ┌─────────────────┐
│   gitm (CLI)    │────▶│  ~/.config/gitmultiverse │◀────│  Desktop App    │
│                 │     │  • gitmultiverse.db       │     │  (Wails/React)  │
└─────────────────┘     │  • profiles/*.gitconfig   │     └─────────────────┘
                        └──────────────────────────┘
```

- **CLI adds account** → Desktop shows it on next load
- **Desktop adds rule** → `gitm rule list` shows it
- **CLI runs backup** → Backup file contains all data (including rules from Desktop)
- **Desktop restores** → CLI `gitm account list` shows restored accounts

---

## Feature Parity Matrix

| Feature | CLI | Desktop |
|---------|-----|---------|
| **Accounts** (add, list, update, delete, set-default) | ✅ | ✅ |
| **Switch Identity** (use) | ✅ | ✅ (Dashboard) |
| **Status** | ✅ | ✅ (Dashboard, GetStatus) |
| **Detect** | ✅ | ✅ |
| **Clone** | ✅ | ✅ |
| **Directory Rules** | ✅ | ✅ |
| **Commit Management** (list, rename, reauth, bulk) | ✅ | ✅ |
| **Fix Wrong Identity** | ✅ | ✅ (Commits page) |
| **SSH Keys** | ✅ | ✅ |
| **Backup** | ✅ | ✅ (Settings) |
| **Restore** | ✅ | ✅ (Settings) |
| **OAuth Import** (GitHub/GitLab) | ✅ | ✅ (Accounts) |
| **Doctor** | ✅ | ✅ |
| **Scan / Report** | ✅ | ✅ (Repositories) |
| **Hooks** (install, remove, status) | ✅ | ❌ (CLI only) |
| **Init** (repo + identity) | ✅ | ❌ (CLI only) |
| **Credential Helper** | ✅ | N/A (Git invokes) |
| **Install/Uninstall** | ✅ | ✅ (Installer wizard) |

---

## Recent Improvements (Desktop)

### 1. Wails Bindings Added to `app.go`

The following methods were implemented so the React frontend can call them:

- `SwitchProfile(accountName, scope, dir)` — Switch Git identity
- `GetStatus()` — Current identity, scope, SSH, rules count
- `GetDirectoryRules()` — List directory rules
- `AddDirectoryRule(dir, accountName)` — Add rule
- `RemoveDirectoryRule(dir)` — Remove rule
- `FindMismatchedCommits(repoPath, limit)` — Scan for wrong-identity commits
- `FixMismatchedCommits(repoPath, name, email, limit)` — Rewrite unpushed commits
- `CreateBackup(outputPath, includeKeys, password)` — Export backup
- `RestoreBackup(inputPath, password)` — Import backup
- `AuthGitHub(token)` / `AuthGitLab(token)` — OAuth import
- `ListCommits`, `RewordCommit`, `ReauthorCommit`, `BulkReauthor` — Commit management

### 2. Settings: Backup & Restore UI

- **Export**: Path input, "Include SSH keys" checkbox, password for encryption
- **Import**: Path input, password for decryption, confirmation dialog

### 3. Dashboard: Switch Identity

- Buttons to switch to each account (local or global scope)
- Shows current identity from `GetStatus`

### 4. CLI & Desktop Sync Notice

- Settings page includes a note that CLI and Desktop share the same database

---

## Verification

To verify sync:

```bash
# 1. Add account via CLI
gitm account add --name work --email you@company.com --username you --provider github

# 2. Open Desktop app → Accounts page → account appears

# 3. Add rule via Desktop → Rules page

# 4. Run CLI
gitm rule list
# Rule appears

# 5. Backup via Desktop → Settings → Export Backup

# 6. Restore via CLI
gitm restore --input path/to/backup.json
```

---

## Future: Hooks UI

To add Hooks (install/remove/status) to the Desktop:

1. Add `InstallHook(scope, path)`, `RemoveHook(scope, path)`, `HookStatus()` to `app.go`
2. Wire to `internal/cmd/hook.go` logic or `internal/services/`
3. Add a "Hooks" page or section in Settings
