# CLI Reference

All commands are accessed via `gitm <command>`.

## Global Flags

| Flag | Description |
|------|-------------|
| `--help` | Show help for any command |
| `--version` | Show version |

---

## `gitm status`

Show current Git identity, scope, SSH agent, GPG signing, rules, and account count.

```bash
gitm status
```

---

## `gitm account`

Manage Git accounts. Alias: `acc`.

### `gitm account add`

```bash
gitm account add \
  --name <name> \
  --email <email> \
  --username <username> \
  --provider <github|gitlab|bitbucket> \
  [--ssh-key <key-name>] \
  [--gpg-key <key-id>] \
  [--default]
```

| Flag | Required | Description |
|------|----------|-------------|
| `--name, -n` | Yes | Account name (e.g., work, personal) |
| `--email, -e` | Yes | Git email address |
| `--username, -u` | Yes | Git username |
| `--provider, -p` | No | Git provider (default: github) |
| `--ssh-key, -k` | No | SSH key name to link |
| `--gpg-key, -g` | No | GPG key ID for commit signing |
| `--default, -d` | No | Set as default account |

### `gitm account list`

List all configured accounts.

### `gitm account update <id>`

Update an account by ID.

### `gitm account delete <id>`

Delete an account by ID. Alias: `del`. Use `--force` to skip confirmation.

### `gitm account set-default <id>`

Set an account as the default.

---

## `gitm use`

Switch your active Git identity.

```bash
gitm use <account-name> [--global] [--dir <path>]
```

| Flag | Description |
|------|-------------|
| `--global` | Apply identity globally |
| `--dir` | Apply identity to a specific directory |

**What it does:**
- Sets `user.name` and `user.email` in git config
- Loads the linked SSH key into ssh-agent
- Configures GPG signing if a GPG key is set

---

## `gitm rule`

Manage directory-based identity rules using git's `includeIf`.

### `gitm rule add`

```bash
gitm rule add --dir <path> --account <name>
```

### `gitm rule list`

List all active directory rules.

### `gitm rule remove`

```bash
gitm rule remove --dir <path>
```

---

## `gitm fix`

Detect and fix wrong-identity commits.

```bash
gitm fix [--apply] [--last <n>] [--repo <path>]
```

| Flag | Description |
|------|-------------|
| `--apply` | Rewrite unpushed commits with correct identity |
| `--last` | Number of recent commits to check (default: 20) |
| `--repo` | Repository path (default: current directory) |

**Safety:** Only rewrites commits that have NOT been pushed to remote.

---

## `gitm commit`

Browse and manage commit identities and messages. Short commands: `rename`, `reauth`, `reauth-all`.

### `gitm commit list`

List recent commits with author details.

```bash
gitm commit list [--last <n>] [--repo <path>]
```

### `gitm commit rename <hash>`

Change the message of a commit. Prompts for message if `--message` not given.

```bash
gitm commit rename <hash> --message "fix: correct typo"
```

### `gitm commit reauth <hash>`

Change the author identity of a single commit. Prompts if `--name`/`--email` not given.

```bash
gitm commit reauth <hash> --name "Jahid Hossen" --email "jahid@example.com"
```

### `gitm commit reauth-all`

Bulk-rewrite author identity on matching commits.

```bash
gitm commit reauth-all --old-email wrong@email.com --name "Correct" --email correct@example.com
gitm commit reauth-all --name "Name" --email me@example.com   # rewrite ALL commits
gitm commit reauth-all --old-email wrong@email.com --name "New" --email new@example.com --force
```

| Flag | Description |
|------|-------------|
| `--old-email` | Match commits by this email (omit = match all) |
| `--name` | New author name |
| `--email` | New author email |
| `--force` | Allow rewriting pushed commits (requires git push --force) |

**Aliases:** `rename` = reword, `reauth` = reauthor, `reauth-all` = reauthor-all

---

## `gitm auth`

Import accounts via OAuth or Personal Access Token.

### `gitm auth github`

```bash
gitm auth github --token <pat>
gitm auth github --client-id <id> --client-secret <secret>
```

### `gitm auth gitlab`

```bash
gitm auth gitlab --token <pat>
gitm auth gitlab --client-id <id> --client-secret <secret>
```

**What it imports:**
- User profile and verified emails
- Organizations / groups
- Auto-creates detection patterns for each org

---

## `gitm backup`

Export all accounts, patterns, rules, and settings.

```bash
gitm backup [--output <path>] [--include-keys] [--password <password>]
```

| Flag | Description |
|------|-------------|
| `--output` | Output file path (default: gitmultiverse-backup.json) |
| `--include-keys` | Include SSH keys in backup |
| `--password` | Encrypt backup with AES-256 |

---

## `gitm restore`

Import accounts and settings from a backup file.

```bash
gitm restore --input <path> [--password <password>]
```

---

## `gitm prompt`

Output current Git identity for shell prompt integration.

```bash
gitm prompt [--install <shell>] [--format <format>]
```

| Flag | Description |
|------|-------------|
| `--install` | Print install script (bash, zsh, powershell, starship) |
| `--format` | Output format: default, short, json |

---

## `gitm doctor`

Run health checks on your Git configuration.

```bash
gitm doctor
```

---

## `gitm scan`

Scan local repositories for identity issues.

```bash
gitm scan [--path <directory>]
```

---

## `gitm detect`

Detect which account would be used for a given Git URL.

```bash
gitm detect <url>
```

---

## `gitm ssh-key`

Manage SSH keys. Alias: `key`.

### `gitm ssh-key generate`

Generate a new SSH key pair.

### `gitm ssh-key list`

List all stored SSH keys.

### `gitm ssh-key delete <id>`

Delete an SSH key. Alias: `del`.

---

## `gitm remove-user`

Completely remove all Git account data from this device. Alias: `rm-user`.

```bash
gitm remove-user
```

**Removes:** Account profiles, SSH keys (DB + ~/.ssh/), global .gitconfig entries, credential manager entries, patterns, history, audit logs, app config directory.

**Does NOT remove:** Git repositories, project files, code, commits, branches, repository-level .git/config.

---

## GPG Signing

Add a GPG key to an account:

```bash
gitm account add --name work --email dev@company.com --username dev --gpg-key ABCDEF12
```

When you switch to this account with `gitm use work`, it automatically:
- Sets `user.signingkey` to your GPG key ID
- Enables `commit.gpgsign = true`
