# GitMultiverse

**The Ultimate Multi-Git Account Manager -- Enterprise-Grade, Solo-Friendly, Future-Ready**

> Clone once, commit everywhere -- GitMultiverse handles the rest.

## The Problem

Every developer with multiple Git accounts (work, personal, open source) faces the same pain:

- **Wrong identity commits** -- pushed with the wrong email, breaking contribution graphs
- **Manual SSH key juggling** -- constant `ssh-add`, `git config` switching
- **No automation** -- bash aliases break, scripts don't scale
- **Zero visibility** -- no way to know which identity is active

## What GitMultiverse Does

GitMultiverse manages your Git identities automatically. One command switches everything -- name, email, SSH key, GPG signing -- across repos, directories, or globally.

## Quick Start

```bash
# Install CLI
go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest

# Or via Homebrew (macOS/Linux)
brew tap JahidGittu/tap
brew install gitm

# Or via Scoop (Windows)
scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
scoop install gitm

# Or via Docker
docker run --rm -it ghcr.io/jahidgittu/gitm:latest

# Or download from releases
# https://github.com/JahidGittu/Git-Multiverse/releases
```

## CLI Commands

### Identity Management

```bash
# Add accounts
gitm account add --name work --email dev@company.com --username devuser --provider github
gitm account add --name personal --email me@gmail.com --username myuser --provider github --gpg-key ABC123

# Switch identity (sets git config + SSH key + GPG signing)
gitm use work                    # switch in current repo
gitm use personal --global       # switch globally
gitm use work --dir ~/projects   # switch for a directory

# Check current identity
gitm status

# List accounts
gitm account list
```

### Directory Rules (Auto-Switch)

```bash
# Auto-apply identity based on folder
gitm rule add --dir ~/work --account work
gitm rule add --dir ~/personal --account personal
gitm rule list
gitm rule remove --dir ~/work
```

### Wrong Identity Fixer

```bash
# Scan recent commits for wrong identity
gitm fix

# Rewrite unpushed commits with correct identity
gitm fix --apply

# Check last N commits
gitm fix --last 10
```

### Commit Management

```bash
# Browse commits with author details
gitm commit list

# Rename commit message (prompts if --message omitted)
gitm commit rename <hash> --message "fix: correct typo"

# Re-auth single commit
gitm commit reauth <hash> --name "Name" --email "email@example.com"

# Bulk re-auth all commits matching an email
gitm commit reauth-all --old-email wrong@email.com --name "Correct" --email correct@example.com
```

### OAuth Import

```bash
# Login with GitHub and auto-import orgs + patterns
gitm auth github --token ghp_xxxxx

# Or use OAuth flow
gitm auth github --client-id YOUR_ID --client-secret YOUR_SECRET

# GitLab
gitm auth gitlab --token glpat_xxxxx
```

### Backup & Restore

```bash
# Export all settings
gitm backup --output ~/gitmultiverse-backup.json

# Export with encrypted SSH keys
gitm backup --include-keys --password "mypassword" --output ~/backup.enc

# Restore on new machine
gitm restore --input ~/gitmultiverse-backup.json
```

### System Tools

```bash
# Health check
gitm doctor

# Scan repos for identity issues
gitm scan

# Detect account for a URL
gitm detect https://github.com/company/repo

# Shell prompt integration
eval "$(gitm prompt --install bash)"    # Bash
eval "$(gitm prompt --install zsh)"     # Zsh
gitm prompt --install powershell | Invoke-Expression  # PowerShell
```

## Desktop Application

GitMultiverse includes a native Windows desktop app built with [Wails](https://wails.io) (Go + React/TypeScript):

- Dashboard with system status
- Account management with SSH key linking
- Repository scanning and detection
- Directory rule configuration
- Config doctor and audit logs
- Settings with danger zone (complete data removal)

## GitHub Action (CI Identity Enforcement)

Enforce commit email policies in your CI pipeline:

```yaml
- uses: JahidGittu/Git-Multiverse/action@main
  with:
    allowed-domains: 'company.com,corp.net'
    require-signing: 'true'
    block-noreply: 'true'
```

See [action/README.md](action/README.md) for full documentation.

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
│  SQLite (Local)    │  AES-256-GCM     │  Git Config / SSH    │
│                    │  Encrypted Store  │  Agent / GPG         │
└───────────────────────────────────────────────────────────────┘
```

## CLI Shortcuts

| Full        | Short   |
|-------------|---------|
| `account`   | `acc`   |
| `ssh-key`   | `key`   |
| `delete`    | `del`   |
| `remove-user` | `rm-user` |
| `reword`    | `rename` |
| `reauthor`  | `reauth` |
| `reauthor-all` | `reauth-all` |

## Build from Source

```bash
# Build CLI
go build -o bin/gitm ./cmd/cli

# Build all binaries
make build

# Build for all platforms
make build-all

# Build Windows desktop app (requires Wails)
make wails-build

# Run tests
make test

# Docker
make docker
```

## Project Structure

```
cmd/
  cli/              # gitm CLI entry point
  backend/          # REST API server
  git-interceptor/  # Git operation interceptor
  GitMultiverse/    # Windows desktop app (Wails)

internal/
  cmd/              # CLI command definitions (Cobra)
  config/           # Configuration and DB initialization
  handlers/         # HTTP API handlers
  middleware/       # HTTP middleware (auth, logging)
  models/           # GORM data models
  repository/       # Database repository layer
  services/         # Business logic services

frontend/           # React + TypeScript + Tailwind CSS
shell/              # Shell prompt integration scripts
action/             # GitHub Action for CI identity validation
installer/          # Windows MSI installer (WiX)
```

## Distribution

| Channel | Command |
|---------|---------|
| Go Install | `go install github.com/gitmultiverse/gitmultiverse/cmd/cli@latest` |
| Homebrew | `brew tap JahidGittu/tap && brew install gitm` |
| Scoop | `scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket && scoop install gitm` |
| Docker | `docker pull ghcr.io/jahidgittu/gitm` |
| Linux packages | `.deb`, `.rpm`, `.apk` via GitHub Releases |
| Windows Installer | `.msi` via GitHub Releases |
| Shell script | `curl -fsSL https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.sh \| bash` |

## License

MIT License -- see [LICENSE](LICENSE) for details.
