# Decision Doc R5 — Fate of `git-interceptor.exe` on Windows (`v2.5.2`)

## 1. Current State & Problem
- On Windows, `HKLM\...\Path` (`C:\Program Files\Git\cmd`) is **always evaluated before `HKCU\Environment\Path`**, meaning a per-user `git.exe` shim cannot intercept bare `git` invocations without elevated Admin PATH modification.
- Furthermore, `internal/installer/installer.go` (`CleanupStaleGitShim`) explicitly removes `git.exe` shims during installation/repair, leaving the 15 MB `git-interceptor.exe` binary effectively **dead code on Windows** while inflating the download size by ~15 MB and expanding security attack surface.

## 2. Options Evaluated
- **Option A — Re-engineer Windows PATH/Admin Shim:** Requires Admin/UAC elevation, triggers Windows Defender/SmartScreen heuristics by shadowing `git.exe`, and breaks corporate MDM workstations (standard non-admin users).
- **Option B — Label `[experimental]` in `v2.5.2` and Retire in `v2.6` in favor of Native Git Plumbing:**
  - Native `includeIf` directory rules (`gitm rule`)
  - Managed `pre-commit` + `pre-push` Git hooks (`gitm hook`, chained cleanly with Husky/Lefthook)
  - Native `!gitm credential` helper (`gitm credential`)
  - Explicit `gitm commit` / `gitm push` / `gitm init` / `gitm clone` commands

## 3. Decision
**Adopt Option B:**
1. In `v2.5.2`: Mark `git-interceptor` / `gitm install` explicitly **`[experimental]`**, harden its subprocess execution (`pkg/git.SafeWithBinary`, strict clone allowlist, `GITM_AGENT_STRICT=1`, `CI=true` fail-closed), and stop advertising automatic transparent Windows `git.exe` interception.
2. In `v2.6`: Remove standalone `git-interceptor.exe` from the Windows installer (cutting ~15 MB from disk footprint and eliminating duplicate Go runtime bloat) once managed `pre-commit` + `pre-push` hooks + `includeIf` cover 100% of safety guarantees natively.
