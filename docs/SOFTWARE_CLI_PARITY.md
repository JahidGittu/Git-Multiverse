# GitMultiverse: Desktop Workbench & CLI Parity (`v3.0.5`)

Both interfaces talk to the same SQLite database (`~/.config/gitmultiverse/gitmultiverse.db`), OS keystore master key, and profile files under your home directory. An account you connect in `gitm` appears immediately in the Desktop Workbench, and vice versa.

| Surface | Stack | Platforms |
| --- | --- | --- |
| **CLI (`gitm`)** | Go `1.26` + Cobra | Windows, macOS, Linux |
| **Desktop (`GitMultiverse`)** | Wails v2 + React + TypeScript | Windows, macOS, Linux |

---

## Feature Parity Matrix

| Capability | CLI (`gitm`) | Desktop Workbench | Notes |
| :--- | :--- | :--- | :--- |
| **Accounts (add, edit, delete, default)** | `gitm account ...` | **Accounts & Rules -> Accounts** | Shared encrypted PAT/OAuth vault |
| **Browser Sign-In & Token Scope Manager** | `gitm auth login`, `auth refresh` | **Add Account Wizard**, **Permissions & Scopes** | Supports Browser OAuth (Device Flow) and PAT |
| **Switch Identity / Bind Repository** | `gitm use`, `gitm init` | **Projects -> Workspace**, **New / Clone Modal** | Desktop `Init` supports asset-folder safety warning |
| **External / Unassigned Clone Mode** | `gitm clone --external` | **Clone Modal -> External / Unassigned** | Prevents third-party clones from picking up wrong personal locks |
| **Folder Rules & URL Pattern Simulation** | `gitm rule ...`, `gitm pattern ...` | **Accounts & Rules -> Rules & Policies** | Live dry-run match tester in both interfaces |
| **Commit, Diff, Pull Strategy, Branches & Remotes** | `gitm commit`, `push`, `sync`, `undo` | **Workspace -> Changes & Ship**, **History & Remotes** | Commit blocking (`exit 3` in CLI / alert in UI) |
| **Pre-Commit & Identity Hooks** | `gitm hook install/remove/status` | **Workspace -> Identity & Guard**, **System Health** | Both inspect and toggle repo/global hook isolation |
| **Wrong-Email Audit & Safe Re-Author** | `gitm fix [--apply]` | **Workspace -> History & Config** | Previews impact and warns before force-push on pushed commits |
| **`.env.gitm` Encryption, Diff Compare & Team Share** | `gitm env lock/unlock/rotate/run/seal` | **Workspace -> Env & Secrets** | Hash-based profile comparison & collaborator picker |
| **Pre-AI Safety Checkpoints** | `gitm checkpoint save/diff/restore` | **Workspace -> History & Config** | Selective file restore outside branch history |
| **`.gmshelf` Handoff, Device Trust & Sync Allowlists** | `gitm shelf export/import/sync/pull/watch` | **Devices & Sync**, **Sync Scope Picker** | Default-deny sync allowlists & dry-run import preview |
| **Local Workspaces, Roles, Signed Manifests & Vault v3** | `gitm workspace ...` | **Accounts & Rules -> Workspaces** | Simple & Advanced 5-tab governance cockpit |
| **403 Diagnostics, Health Check & `GMV4` Backup/Restore** | `gitm rescue`, `doctor`, `backup`, `restore` | **Diagnose Modal**, **Settings & Health** | Argon2id encrypted backup with optional SSH keys |
| **Git Credential Helper & AI Agent Hooks** | `gitm credential`, `gitm agent init/signal` | Invokes `?authpicker=1` prompt when needed | `agent signal` stays read-only across empty DBs |
| **Opt-In Redacted Crash & Bug Reporting** | `gitm telemetry status/enable/sample/test/send` | **Settings -> Security & Guards**, **Setup Opt-In**, **Toast Report** | Disabled by default; captures last 25 safe UI/RPC breadcrumbs on error; Admin UI at `/admin/telemetry` |

---

## Verifying Shared Sync Locally

```bash
# Add or update an account from the terminal
gitm auth login

# Open GitMultiverse Desktop — the profile, scopes, and rules load automatically
# Or test changes made in the Desktop app directly from the CLI:
gitm auth status
gitm rule list
gitm doctor
```
