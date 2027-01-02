# GitMultiverse Package Manifests

This directory contains native package-manager manifests for **GitMultiverse (`gitm`)** synchronized to verified GitHub Release SHA-256 checksums.

## Intro Video (Bangla)

https://github.com/user-attachments/assets/7f428b77-8ad2-44b0-8a5a-caebbba92751

[Download 1080p Full HD (`GitMultiverse-Intro-BN-1080p.mp4`)](https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.0/GitMultiverse-Intro-BN-1080p.mp4)

## Package Channels

| Manager | Location / Repository | Notes |
| --- | --- | --- |
| **Microsoft WinGet** | [`winget/manifests/j/JahidGittu/GitMultiverse/`](./winget/manifests/j/JahidGittu/GitMultiverse/) | `x64` & `arm64` portable `gitm` manifests (schema `1.28.0` + `PrivacyUrl`: PR `#512444` updated for policy `1.5.1`; `3.0.0`–`3.0.3` historical manifests checked in) |
| **Chocolatey** | [`chocolatey/`](./chocolatey/README.md) | Windows `nuspec` + verified SHA-256 install script |
| **Arch Linux AUR** | [`aur/`](./aur/README.md) | `gitmultiverse-bin` `PKGBUILD` + `.SRCINFO` (`x86_64` & `aarch64`) |
| **Scoop (Windows)** | [`JahidGittu/scoop-bucket`](https://github.com/JahidGittu/scoop-bucket) | Auto-published bucket on `v*` releases |
| **Homebrew (macOS/Linux)** | [`JahidGittu/homebrew-tap`](https://github.com/JahidGittu/homebrew-tap) | Auto-published tap on `v*` releases |

For full installation commands and release automation details, see [`docs/DISTRIBUTION.md`](../docs/DISTRIBUTION.md) and the main [`README.md`](../README.md).
