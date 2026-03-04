# Homebrew & Scoop Auto-Publish Setup

GitMultiverse uses [GoReleaser](https://goreleaser.com) to build and publish to:

- **Homebrew**: [JahidGittu/homebrew-tap](https://github.com/JahidGittu/homebrew-tap)
- **Scoop**: [JahidGittu/scoop-bucket](https://github.com/JahidGittu/scoop-bucket)

On each tagged release, GitHub Actions runs GoReleaser, which builds binaries and pushes formulae/manifests to these repos.

---

## Prerequisites

1. Both repos exist and you have push access:
   - `https://github.com/JahidGittu/homebrew-tap`
   - `https://github.com/JahidGittu/scoop-bucket`

2. Repos can be empty. GoReleaser will create the formula and manifest on first release.

---

## Step 1: Create a GitHub Personal Access Token (PAT)

1. GitHub → **Settings** → **Developer settings** → **Personal access tokens** → **Tokens (classic)**.
2. **Generate new token (classic)**.
3. Name: `GitMultiverse Tap Publish`.
4. Expiration: 90 days or longer.
5. Scopes: enable **`repo`** (full control of private repositories).
6. Generate and **copy the token** (you won't see it again).

---

## Step 2: Add Secret to Main Repository

1. Go to **GitMultiverse** repo → **Settings** → **Secrets and variables** → **Actions**.
2. **New repository secret**.
3. Name: `TAP_GITHUB_TOKEN`.
4. Value: paste your PAT.
5. Save.

---

## Step 3: Ensure Release Workflow Exists

The main repo should have `.github/workflows/release.yml` (or similar) that:

- Triggers on `push: tags: ['v*']`
- Runs `goreleaser release --clean`

If you use the standard GoReleaser GitHub Action, it will read `.goreleaser.yml` and push to `homebrew-tap` and `scoop-bucket` automatically.

---

## Step 4: Release a Tag

From your local repo:

```bash
git tag v1.0.0
git push origin v1.0.0
```

GitHub Actions will:

1. Build `gitm`, `gitmultiverse-server`, `git-interceptor` for all platforms.
2. Create a GitHub Release with binaries and checksums.
3. Push to `JahidGittu/homebrew-tap` (formula) and `JahidGittu/scoop-bucket` (manifest).
4. Build Docker image and push to `ghcr.io/jahidgittu/gitm`.

---

## User Install Commands

After the first release:

### Homebrew (macOS / Linux)

```bash
brew tap JahidGittu/homebrew-tap
brew install gitm
```

Or, if the formula is named `gitm.rb` in the tap:

```bash
brew install JahidGittu/homebrew-tap/gitm
```

### Scoop (Windows)

```bash
scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
scoop install gitm
```

*Note: Bucket and manifest names depend on GoReleaser scoop config. Check generated `gitm.json` in scoop-bucket after first release.*

---

## Troubleshooting

| Problem | Fix |
|---------|-----|
| 403 / permission denied when pushing to tap | PAT needs `repo` scope; ensure it has access to homebrew-tap and scoop-bucket |
| GoReleaser skips brew/scoop | Check `.goreleaser.yml` brews/scoops sections; `TAP_GITHUB_TOKEN` must be set |
| Scoop install fails | Verify manifest in scoop-bucket; URL in manifest must point to a valid release asset |
| Formula not found | Ensure tap repo name matches (`homebrew-tap` → `brew tap owner/homebrew-tap`) |

---

## Manual Alternative (If Secrets Aren't Available)

You can run GoReleaser locally:

```bash
export TAP_GITHUB_TOKEN="your_pat_here"
goreleaser release --clean
```

This requires GoReleaser installed (`brew install goreleaser` or `go install`).
