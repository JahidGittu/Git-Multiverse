# Getting Started with GitMultiverse

## Installation

### Option 1: Go Install (Recommended for developers)

```bash
go install github.com/JahidGittu/Git-Multiverse/cmd/gitm@latest
```

### Option 2: Homebrew (macOS / Linux)

```bash
brew install JahidGittu/tap/gitmultiverse
```

### Option 3: Scoop (Windows)

```powershell
scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
scoop install gitmultiverse
```

### Option 4: Download Binary

Download the latest release for your platform from [GitHub Releases](https://github.com/JahidGittu/Git-Multiverse/releases).

### Option 5: Docker

```bash
docker pull ghcr.io/jahidgittu/gitm:latest
docker run --rm -it -v ~/.ssh:/root/.ssh:ro -v ~/.gitconfig:/root/.gitconfig:ro ghcr.io/jahidgittu/gitm:latest
```

## First Steps

### 1. Add Your Git Accounts

```bash
# Add your work account
gitm account add \
  --name work \
  --email john@company.com \
  --username john-work \
  --provider github

# Add your personal account
gitm account add \
  --name personal \
  --email john@gmail.com \
  --username johndoe \
  --provider github

# Verify
gitm account list
```

### 2. Or Import from GitHub Automatically

```bash
# Import using a Personal Access Token
gitm auth github --token ghp_your_token_here
```

This automatically imports your profile, organizations, and creates detection patterns.

### 3. Set Up Directory Rules

```bash
# All repos in ~/work use your work identity
gitm rule add --dir ~/work --account work

# All repos in ~/personal use your personal identity
gitm rule add --dir ~/personal --account personal

# Verify
gitm rule list
```

### 4. Switch Identity Manually

```bash
# Switch in current repo
gitm use work

# Switch globally
gitm use personal --global

# Check current identity
gitm status
```

### 5. Check for Wrong-Identity Commits

```bash
# Scan recent commits
gitm fix

# Fix unpushed commits with wrong identity
gitm fix --apply
```

### 6. Set Up Shell Prompt

See your active identity in your terminal:

```bash
# Bash
eval "$(gitm prompt --install bash)"

# Zsh
eval "$(gitm prompt --install zsh)"

# PowerShell
gitm prompt --install powershell | Invoke-Expression
```

### 7. Run Health Check

```bash
gitm doctor
```

## Backup & Restore

### Export settings for a new machine

```bash
gitm backup --output ~/gitmultiverse-backup.json

# Include SSH keys (encrypted)
gitm backup --include-keys --password "mysecret" --output ~/backup.enc
```

### Restore on new machine

```bash
gitm restore --input ~/gitmultiverse-backup.json
```

## What's Next

- Set up [GPG commit signing](cli-reference.md#gpg-signing) per account
- Configure [CI identity enforcement](../action/README.md) with the GitHub Action
- Explore all commands with `gitm --help`
