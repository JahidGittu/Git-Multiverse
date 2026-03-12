# GitMultiverse Interactive Mode — Complete Demo Guide

All interactive prompts use **arrow keys (↑↓)** to navigate and **Enter** to confirm. Press **Ctrl+C** to cancel.

---

## 1. Root Menu — `gitm` (no args)

```bash
$ gitm
```

**What you see:**
```
  🚀 GitMultiverse (↑↓ select, Enter to run)

? What would you like to do?
  ▸ Manage accounts
    Switch identity (use)
    Detect account for URL
    Clone repository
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
```

**Demo:** Use ↑↓ to pick any option, Enter runs it. Picking "Manage accounts" opens the account submenu.

---

## 2. Account — `gitm account`

```bash
$ gitm account
```

**What you see:**
```
  📋 Account Management (↑↓ select, Enter to run)

? What would you like to do?
  ▸ Add a new account
    List all accounts
    Update an account
    Delete an account
    Set default account
```

---

## 3. Account Add — `gitm account add` (no flags)

```bash
$ gitm account add
```

**What you see:**
1. `Profile name:` — type name (e.g. work, personal)
2. `Email:` — type email
3. `Username:` — type Git username
4. `Provider:` — ↑↓ select: github, gitlab, bitbucket, other
5. `Set as default account?` — Y/n

---

## 4. Account Update — `gitm account update` (no ID)

```bash
$ gitm account update
```

**What you see:**
1. `Select account to update:` — ↑↓ list of accounts (name, email, provider)
2. `Profile name (Enter to keep current)` — edit or Enter
3. `Email (Enter to keep current)` — edit or Enter
4. `Username (Enter to keep current)` — edit or Enter
5. `Provider:` — ↑↓ select new provider

---

## 5. Account Delete — `gitm account delete` (no ID)

```bash
$ gitm account delete
```

**What you see:**
1. `Select account to delete:` — ↑↓ list of accounts
2. `Delete account 'X' (email)?` — Y/n (unless `--force`)

---

## 6. Account Set-Default — `gitm account set-default` (no ID)

```bash
$ gitm account set-default
```

**What you see:**
- `Select account to set as default:` — ↑↓ list of accounts

---

## 7. Use — `gitm use` (no account name)

```bash
$ gitm use
```

**What you see:**
- `Select account to use:` — ↑↓ list of accounts (name, email, provider)

---

## 8. SSH Key — `gitm ssh-key`

```bash
$ gitm ssh-key
```

**What you see:**
```
  🔐 SSH Key Management (↑↓ select, Enter to run)

? What would you like to do?
  ▸ Generate a new key
    List all keys
    Delete a key
    Show key details
```

---

## 9. SSH Key Generate — `gitm ssh-key generate` (no flags)

```bash
$ gitm ssh-key generate
```

**What you see:**
1. `Key name (e.g. work-key, personal-rsa):` — type or Enter for default
2. `Key type:` — ↑↓ select: ed25519, rsa
3. If rsa: `RSA key size:` — ↑↓ select: 2048, 4096

---

## 10. SSH Key Delete — `gitm ssh-key delete` (no ID)

```bash
$ gitm ssh-key delete
```

**What you see:**
1. `Select key to delete:` — ↑↓ list of keys (name, fingerprint)
2. `Delete SSH key 'X' (fingerprint)?` — Y/n (unless `--force`)

---

## 11. SSH Key Show — `gitm ssh-key show` (no ID)

```bash
$ gitm ssh-key show
```

**What you see:**
- `Select key to show:` — ↑↓ list of keys

---

## 12. Rule — `gitm rule`

```bash
$ gitm rule
```

**What you see:**
```
  📁 Directory Rules (↑↓ select, Enter to run)

? What would you like to do?
  ▸ Add a rule
    List all rules
    Remove a rule
```

---

## 13. Rule Add — `gitm rule add` (no flags)

```bash
$ gitm rule add
```

**What you see:**
1. `Directory path (e.g. ~/work, ~/projects):` — type path (default: current dir)
2. `Select account for this directory:` — ↑↓ list of accounts

---

## 14. Rule Remove — `gitm rule remove` (no --dir)

```bash
$ gitm rule remove
```

**What you see:**
- `Select rule to remove:` — ↑↓ list of rules (dir → account)

---

## 15. Commit — `gitm commit`

```bash
$ gitm commit
```

**What you see:**
```
  📝 Commit Management (↑↓ select, Enter to run)

? What would you like to do?
  ▸ List recent commits
    Rename commit message
    Re-author single commit
    Bulk re-author commits
```

---

## 16. Commit Rename — `gitm commit rename` (no hash)

```bash
$ gitm commit rename
```

**What you see:**
1. `Select commit to rename:` — ↑↓ list of commits (hash, P/pushed, email, subject)
2. If no `--message`: `Enter new message (e.g. fix: correct typo):` — type message

---

## 17. Commit Reauth — `gitm commit reauth` (no hash or name/email)

```bash
$ gitm commit reauth
```

**What you see:**
1. If no hash: `Select commit to re-author:` — ↑↓ list of commits
2. If no name/email: `Select account for re-author:` — ↑↓ list of accounts  
   OR manual prompts: `Author name:`, `Author email:`

---

## 18. Commit Reauth-All — `gitm commit reauth-all` (no name/email)

```bash
$ gitm commit reauth-all --old-email wrong@example.com
```

**What you see:**
- `Select account for bulk re-author:` — ↑↓ list of accounts  
  OR manual prompts: `New author name:`, `New author email:`

---

## 19. Auth — `gitm auth`

```bash
$ gitm auth
```

**What you see:**
```
  🔐 OAuth Import (↑↓ select, Enter to run)

? Import from which provider?
  ▸ GitHub
    GitLab
```

---

## 20. Auth GitHub/GitLab — `gitm auth github` (no --token)

```bash
$ gitm auth github
```

**What you see:**
- `GitHub Personal Access Token (or leave empty for OAuth):` — type token or Enter for OAuth flow

---

## 21. Hook — `gitm hook`

```bash
$ gitm hook
```

**What you see:**
```
  🪝 Pre-commit Hooks (↑↓ select, Enter to run)

? What would you like to do?
  ▸ Install hook
    Remove hook
    Check hook status
```

---

## 22. Hook Install — `gitm hook install` (no --global/--repo)

```bash
$ gitm hook install
```

**What you see:**
- `Install hook:` — ↑↓ select: "Current repository" or "Globally (all repos)"

---

## 23. Hook Remove — `gitm hook remove` (no --global/--repo)

```bash
$ gitm hook remove
```

**What you see:**
- `Remove hook from:` — ↑↓ select: "Current repository" or "Global"

---

## 24. Detect — `gitm detect` (no URL)

```bash
$ gitm detect
```

**What you see:**
- If not in a git repo: `Repository URL (e.g. https://github.com/org/repo.git):` — type URL
- If in a git repo: uses `remote.origin.url` automatically (no prompt)

---

## 25. Clone — `gitm clone` (no URL)

```bash
$ gitm clone
```

**What you see:**
- `Repository URL (e.g. https://github.com/org/repo.git):` — type URL
- Then: account selection (if multiple accounts) or auto-detect

---

## 26. Backup — `gitm backup --include-keys` (no --password)

```bash
$ gitm backup --include-keys
```

**What you see:**
- `Encryption password (required for SSH keys):` — type password

---

## 27. Restore — `gitm restore` (no --input)

```bash
$ gitm restore
```

**What you see:**
1. `Backup file path (e.g. ~/gitmultiverse-backup.json):` — type path
2. `Restore will merge or overwrite existing accounts. Continue?` — Y/n (unless `--force`)

---

## 28. Fix — `gitm fix --apply` (when mismatches found)

```bash
$ gitm fix --apply
```

**What you see:**
- `Rewrite N unpushed commit(s) with correct identity?` — Y/n

---

## 29. Init — `gitm init` (always interactive)

```bash
$ gitm init
```

**What you see:**
- `Select account for this repository:` — ↑↓ list of accounts

---

## 30. Root → Backup/Restore submenu

When you pick "Backup / Restore" from the root menu:

**What you see:**
- `Backup or Restore?` — ↑↓ select: "Backup" or "Restore"

---

## Quick Reference: Interactive Triggers

| Command | Trigger | Interactive element |
|---------|---------|---------------------|
| `gitm` | No args | Main menu |
| `gitm account` | No subcommand | Add/List/Update/Delete/Set-default menu |
| `gitm account add` | No --name/--email/--username | Prompts for all fields |
| `gitm account update` | No account ID | Select account + edit fields |
| `gitm account delete` | No account ID | Select account + confirm |
| `gitm account set-default` | No account ID | Select account |
| `gitm use` | No account name | Select account |
| `gitm ssh-key` | No subcommand | Generate/List/Delete/Show menu |
| `gitm ssh-key generate` | No --name | Prompts for name, type, bits |
| `gitm ssh-key delete` | No key ID | Select key + confirm |
| `gitm ssh-key show` | No key ID | Select key |
| `gitm rule` | No subcommand | Add/List/Remove menu |
| `gitm rule add` | No --dir/--account | Prompts for dir + select account |
| `gitm rule remove` | No --dir | Select rule |
| `gitm commit` | No subcommand | List/Rename/Reauth/Reauth-all menu |
| `gitm commit rename` | No hash | Select commit (+ message prompt) |
| `gitm commit reauth` | No hash or name/email | Select commit + select account |
| `gitm commit reauth-all` | No name/email | Select account |
| `gitm auth` | No subcommand | GitHub/GitLab menu |
| `gitm auth github` | No --token | Prompt for token |
| `gitm hook` | No subcommand | Install/Remove/Status menu |
| `gitm hook install` | No --global/--repo | Select scope |
| `gitm hook remove` | No --global/--repo | Select scope |
| `gitm detect` | No URL | Prompt for URL (if not in git repo) |
| `gitm clone` | No URL | Prompt for URL |
| `gitm backup --include-keys` | No --password | Prompt for password |
| `gitm restore` | No --input | Prompt for path + confirm |
| `gitm fix --apply` | Mismatches found | Confirm rewrite |
| `gitm init` | Always | Select account |
