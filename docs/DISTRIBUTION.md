# Distribution & Package Manager Guide

GitMultiverse is distributed across Windows, macOS, and Linux so developers can install and update `gitm` (CLI) and `GitMultiverse` (Desktop Workbench) from their preferred ecosystem with SHA-256 verification.

> **Intro Video (Bangla):** [Inline Player in README](../README.md#walkthrough-video-bangla) · [1080p Full HD (`GitMultiverse-Intro-BN-1080p.mp4`)](https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.0/GitMultiverse-Intro-BN-1080p.mp4)

---

## Live Channels (Auto-Published on Every `v*` Release)

| Platform | Channel | Command / Download | Maintenance |
| :-- | :-- | :-- | :-- |
| **Windows (CLI)** | **Scoop** (`JahidGittu/scoop-bucket`) | `scoop bucket add gitmultiverse https://github.com/JahidGittu/scoop-bucket && scoop install gitmultiverse` | Automatic via GoReleaser |
| **macOS & Linux (CLI)** | **Homebrew** (`JahidGittu/homebrew-tap`) | `brew install JahidGittu/tap/gitmultiverse` | Automatic via GoReleaser |
| **Windows (Desktop + CLI)** | **GitHub Releases `.exe`** | `GitMultiverse-Windows-amd64-<ver>.exe` | Automatic via GitHub Actions |
| **macOS (Desktop + CLI)** | **GitHub Releases `.tar.gz`** | `GitMultiverse-Desktop-macOS-<arm64\|x86_64>-<ver>.tar.gz` | Automatic via GitHub Actions |
| **Linux (Desktop + CLI)** | **GitHub Releases `.tar.gz`** | `GitMultiverse-Desktop-Linux-amd64-<ver>.tar.gz` | Automatic via GitHub Actions |
| **Debian / Ubuntu** | **`.deb` package** | `sudo dpkg -i gitmultiverse_<ver>_linux_<arch>.deb` | Automatic via GoReleaser (`nfpms`) |
| **Fedora / RHEL / SUSE** | **`.rpm` package** | `sudo rpm -i gitmultiverse_<ver>_linux_<arch>.rpm` | Automatic via GoReleaser (`nfpms`) |
| **Alpine Linux** | **`.apk` package** | `apk add --allow-untrusted gitmultiverse_<ver>_linux_<arch>.apk` | Automatic via GoReleaser (`nfpms`) |
| **Any OS (Go 1.26+)** | **Go Toolchain** | `go install github.com/JahidGittu/Git-Multiverse/cmd/gitm@main` | Automatic via Go module proxy (`pkg.go.dev`) |
| **Containers (CI / Dev)** | **GitHub Container Registry** | `docker run --rm ghcr.io/jahidgittu/git-multiverse:latest version` | Automatic via `.github/workflows/publish-docker.yml` |
| **Windows / Unix Scripts** | **Direct Verified Script** | `irm .../install.ps1 \| iex` or `curl -fsSL .../install.sh \| bash` | Verifies release `checksums.txt` |

---

## Microsoft WinGet (`microsoft/winget-pkgs`)

Microsoft WinGet is built into Windows 10/11 (`winget install JahidGittu.GitMultiverse`) and is the highest-reach Windows developer channel.

Pre-validated manifests (schema `1.28.0`, both `x64` and `arm64` portable CLI archives with exact release SHA-256 digests) live under:

```text
packaging/winget/manifests/j/JahidGittu/GitMultiverse/<version>/
├── JahidGittu.GitMultiverse.yaml
├── JahidGittu.GitMultiverse.installer.yaml
└── JahidGittu.GitMultiverse.locale.en-US.yaml
```

### Validate Locally on Windows

```powershell
winget validate --manifest packaging\winget\manifests\j\JahidGittu\GitMultiverse\3.0.0
```

### Submit to Microsoft WinGet (`microsoft/winget-pkgs`)

Run the one-command submission helper after signing into GitHub CLI as `JahidGittu` (`gh auth login`):

```powershell
.\scripts\submit-winget-pr.ps1 -Version <version>
```

Or manually:
1. Fork [`microsoft/winget-pkgs`](https://github.com/microsoft/winget-pkgs) on GitHub.
2. Generate or copy `packaging/winget/manifests/j/JahidGittu/GitMultiverse/<version>/` into `manifests/j/JahidGittu/GitMultiverse/<version>/` in your fork.
3. Open a Pull Request titled `New version: JahidGittu.GitMultiverse version <version>` (or `New package: ...` if the initial submission is not merged yet).
4. Microsoft's automated validation pipeline verifies the SHA-256 hashes, VirusTotal/SmartScreen scan, and portable command shim (`gitm`), then merges it into the global Windows Package Manager catalog.
5. After the first PR (`#512444`) is merged, add a `WINGET_GITHUB_TOKEN` PAT (with `public_repo` scope) in repository Actions Secrets — `.github/workflows/release.yml` will automatically open Microsoft WinGet update PRs on every future `v*` release.

---

## Verifying Release Provenance & Configuring OS Code Signing

Every `v*` release attaches consolidated SHA-256 digests (`checksums.txt`), a keyless Sigstore Cosign OIDC bundle (`checksums.txt.sigstore.json`), and GitHub Artifact Build Provenance attestations:

```bash
# Verify any downloaded archive or installer against GitHub SLSA provenance:
gh attestation verify GitMultiverse-Windows-amd64-<ver>.zip -R JahidGittu/Git-Multiverse

# Verify checksums.txt signature via Cosign:
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp "https://github.com/JahidGittu/Git-Multiverse/.*" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
```

To eliminate OS SmartScreen / Gatekeeper prompts on `.exe` and macOS bundles automatically during `.github/workflows/release.yml`:
- **Windows Authenticode:** Configure repository Actions Secrets `WINDOWS_CERT_BASE64` and `WINDOWS_CERT_PASSWORD` (an EV/OV certificate or free OSS [SignPath Foundation](https://signpath.org/) enrollment).
- **macOS Developer ID + Notarization:** Configure `MACOS_CERT_BASE64`, `MACOS_CERT_PASSWORD`, `APPLE_SIGNING_IDENTITY`, `APPLE_NOTARY_KEY`, `APPLE_NOTARY_KEY_ID`, and `APPLE_NOTARY_ISSUER` (requires an Apple Developer Program membership; unsigned builds fall back to ad-hoc Mach-O signing only).

---

## Additional Distribution Ecosystems

| Channel | Best For | Requirements / Notes |
| :-- | :-- | :-- |
| **Microsoft Store (MSIX)** | Non-CLI Windows Desktop Workbench users | Requires a Microsoft Partner Center developer account (one-time fee) + MSIX packaging (`makeappx`) of `GitMultiverse.exe`. Optional until desktop traction grows; **WinGet** already covers Windows native distribution for free. |
| **Chocolatey** | Windows IT & enterprise teams | Ready-to-pack manifest in [`packaging/chocolatey/`](../packaging/chocolatey/) (`choco pack && choco push`). |
| **Arch Linux AUR (`gitmultiverse-bin`)** | Arch / Manjaro / EndeavourOS developers | Ready-to-push `PKGBUILD` + `.SRCINFO` in [`packaging/aur/`](../packaging/aur/) (`x86_64` + `aarch64`). |
| **GitHub Container Registry (`ghcr.io`)** | CI pipelines & ephemeral devcontainers | Automated multi-arch (`linux/amd64`, `linux/arm64`) non-root build via `.github/workflows/publish-docker.yml` (`ghcr.io/jahidgittu/git-multiverse:latest`). |
| **GitHub Marketplace Action** | Team PR commit-identity enforcement | `action/action.yml` is already in this repository (`JahidGittu/Git-Multiverse/action@main`) and can be listed on GitHub Marketplace. |
| **Nix / `nixpkgs`** | NixOS & reproducible dev shells | Submit a standard `buildGoModule` derivation pointing to `cmd/gitm`. |

---

## Maintainer Setup (Homebrew & Scoop Auto-Publish)

GoReleaser updates `JahidGittu/homebrew-tap` (`gitmultiverse.rb`) and `JahidGittu/scoop-bucket` (`gitmultiverse.json`) automatically whenever a `v*` tag is pushed, provided the repository secret `TAP_GITHUB_TOKEN` (PAT with write access to both tap repositories) is configured under **Settings → Secrets and variables → Actions**.
