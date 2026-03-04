# GitMultiverse – Feature Ideas & Roadmap

High-value ideas to extend GitMultiverse, inspired by the commit management feature.

---

## ✅ Already Built

- **Commit Management** – Browse, rename, reauth single or bulk commits
- **Directory Rules** – Auto-switch identity by folder
- **OAuth Import** – Import from GitHub/GitLab
- **Backup/Restore** – Encrypted export with SSH keys
- **Shell Prompt** – Show active identity in terminal
- **Config Doctor** – Health checks and auto-fix
- **GitHub Action** – CI identity enforcement

---

## 🚀 High-Value Ideas

### 1. **Branch Identity Check (`gitm branch check`)**
Before switching or creating a branch, warn if the branch name suggests a different account (e.g. `company/feature-x` vs personal repo). Optional: auto-suggest correct account based on remote or branch pattern.

### 2. **Pre-commit Identity Validator**
Enhance the hook to validate that `user.email` matches the account for the current directory/remote before allowing a commit. Block or warn with a clear message.

### 3. **Identity Diff / Compare**
`gitm diff-identity` – Show a diff of what would change (name, email, SSH key, GPG) when switching between two accounts. Useful before bulk operations.

### 4. **Smart Clone with Auto-Rule**
`gitm clone <url>` – After cloning, optionally auto-add a directory rule for the new repo path based on detected account. One command to clone + lock identity.

### 5. **Repo Health Report**
`gitm report [path]` – Generate a markdown/JSON report: all repos under a path, their remotes, current identity, mismatches, and suggested fixes. Good for team onboarding audits.

### 6. **Identity Templates**
Save named templates (e.g. "Company Standard": name format, email domain, signing required). Apply template when adding new account or bulk-updating.

### 7. **Stash Identity**
When you `git stash`, the active identity at stash time could be stored. `gitm stash pop` or a wrapper could restore both stash and identity. Prevents "wrong identity after stash pop" mistakes.

### 8. **PR/MR Identity Check**
CLI or Action to verify that PR commits use allowed identities before merge. Extend the GitHub Action to support branch protection rules or status checks.

### 9. **Cloud Sync (Optional)**
Backup/restore to a GitMultiverse cloud endpoint. Encrypted, optional. Enables "same identity setup on new machine in one command."

### 10. **Short Command Aliases (Done)**
- `reword` → `rename`
- `reauthor` → `reauth`
- `reauthor-all` → `reauth-all`
- `account` → `acc`
- `ssh-key` → `key`
- `delete` → `del`
- `remove-user` → `rm-user`

---

## 📋 Implementation Priority

| Priority | Feature                  | Effort | Value |
|----------|--------------------------|--------|-------|
| 1        | Pre-commit validator     | Low    | High  |
| 2        | Smart clone + auto-rule  | Medium | High  |
| 3        | Repo health report       | Medium | High  |
| 4        | Branch identity check    | Low    | Medium|
| 5        | Identity diff/compare    | Low    | Medium|
| 6        | Identity templates       | Medium | Medium|
| 7        | Stash identity           | Medium | Medium|
| 8        | PR/MR identity check     | Medium | High  |
| 9        | Cloud sync               | High   | High  |

---

## CLI Shortening Conventions

- Prefer **short verbs**: `rename` over `reword`, `reauth` over `reauthor`
- **Single-word subcommands** when possible: `list`, `add`, `del`
- **Aliases** for power users: `acc`, `key`, `rm-user`
- **Interactive prompts** when flags omitted: clear headers, example values, confirmation summaries
