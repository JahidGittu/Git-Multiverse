# Homebrew-Tap & Scoop-Bucket Setup for Auto-Release

GoReleaser automatically pushes formulae/manifests to these repos when you push a version tag. Follow these steps **before** your first release.

---

## 1. Create the Two Repos on GitHub

### homebrew-tap

1. GitHub → **New repository**
2. **Repository name:** `homebrew-tap`
3. **Visibility:** Public
4. **Do NOT** add README, .gitignore, or license (empty repo)
5. Click **Create repository**

### scoop-bucket

1. GitHub → **New repository**
2. **Repository name:** `scoop-bucket`
3. **Visibility:** Public
4. **Do NOT** add README, .gitignore, or license (empty repo)
5. Click **Create repository**

---

## 2. (Optional) Add README Files

You can add a simple README to each repo so visitors know what it is. GoReleaser will create the actual formula/manifest on first release.

**homebrew-tap/README.md:**
```markdown
# Homebrew Tap for GitMultiverse

brew tap JahidGittu/homebrew-tap
brew install gitm
```

**scoop-bucket/README.md:**
```markdown
# Scoop Bucket for GitMultiverse

scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket
scoop install gitm
```

---

## 3. Create TAP_GITHUB_TOKEN

1. GitHub → **Settings** → **Developer settings** → **Personal access tokens** → **Tokens (classic)**
2. **Generate new token (classic)**
3. **Note:** `GitMultiverse Release`
4. **Expiration:** 90 days or longer
5. **Scopes:** ✅ `repo` (full control)
6. **Generate token** → Copy and save it

---

## 4. Add Secret to Git-Multiverse Repo

1. Open **JahidGittu/Git-Multiverse**
2. **Settings** → **Secrets and variables** → **Actions**
3. **New repository secret**
4. **Name:** `TAP_GITHUB_TOKEN`
5. **Value:** Your PAT from step 3
6. **Add secret**

---

## 5. Verify .goreleaser.yml

Your `.goreleaser.yml` should reference:

- **homebrew-tap:** `owner: JahidGittu`, `name: homebrew-tap`
- **scoop-bucket:** `owner: JahidGittu`, `name: scoop-bucket`
- **commit_author:** `name: GitMultiverse`, `email: releases@gitmultiverse.dev`

No changes needed if already configured.

---

## 6. Push Workflow

1. **Add remote** (if you deleted the repo and recreated):
   ```powershell
   git remote add origin https://github.com/JahidGittu/Git-Multiverse.git
   ```

2. **Push main:**
   ```powershell
   git push -u origin main
   ```

3. **Create release tag:**
   ```powershell
   git tag v1.0.0
   git push origin v1.0.0
   ```

4. **What happens:**
   - GitHub Actions runs the release workflow
   - GoReleaser builds binaries (Windows, macOS, Linux)
   - Creates GitHub Release with download assets
   - Pushes formula to **homebrew-tap**
   - Pushes manifest to **scoop-bucket**
   - Builds and pushes Docker image to `ghcr.io/jahidgittu/gitm`

---

## 7. Install Commands (After First Release)

| Platform | Command |
|----------|---------|
| **Homebrew (macOS/Linux)** | `brew tap JahidGittu/homebrew-tap` then `brew install gitm` |
| **Scoop (Windows)** | `scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket` then `scoop install gitm` |

---

## Checklist

- [ ] Created `JahidGittu/homebrew-tap` (empty repo)
- [ ] Created `JahidGittu/scoop-bucket` (empty repo)
- [ ] Created PAT with `repo` scope
- [ ] Added `TAP_GITHUB_TOKEN` to Git-Multiverse repo secrets
- [ ] Pushed code to Git-Multiverse
- [ ] Pushed tag `v1.0.0` (or similar)
- [ ] Verified release workflow succeeded
- [ ] Verified homebrew-tap has `gitmultiverse.rb`
- [ ] Verified scoop-bucket has `gitmultiverse.json`

---

## Troubleshooting

| Error | Fix |
|-------|-----|
| 403 when pushing to tap | PAT needs `repo` scope; ensure it has access to homebrew-tap and scoop-bucket |
| TAP_GITHUB_TOKEN not set | Add secret in Git-Multiverse → Settings → Secrets |
| Docker push fails | Release workflow should have `docker/login-action` before goreleaser |
| Formula not found | After release, run `brew tap JahidGittu/homebrew-tap` then `brew install gitm` |
