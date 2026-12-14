# Phase 0 Verification Report — GitMultiverse v2.5.1 (`da23fbb`)

**Mode:** Read-Only Verification (zero production code modified prior to reproduction)  
**Test Harnesses:**
- Go unit/integration harness: `internal/services/phase0_repro_test.go` (`go test -tags=phase0repro -v -run TestPhase0_ ./internal/services`)
- CLI E2E harness: `scripts/repro/phase0_cli_repro.ps1` (isolated temp `HOME`/`USERPROFILE`/`GITM_CONFIG_DIR`, generated test-time secrets)
- Note on local `-race`: local Windows `C:\MinGW\bin\gcc.exe` is 32-bit MinGW (`0xc0000139` under amd64 `-race`); `-race` is verified in GitHub Actions 64-bit CI runners.

## Summary Table (`V01`–`V22`)

| ID | Repro Source | Status | Exact Evidence |
| :--- | :--- | :---: | :--- |
| **V01** | `TestPhase0_V01_FsmonitorRCE`, `phase0_cli_repro.ps1` | **REPRODUCED** | `InspectRepoPreCommitSafety`, `gitm env status` (`exit=0`), and `git-interceptor.exe push` all created the attacker marker file via malicious local `core.fsmonitor`. |
| **V02** | `TestPhase0_V02_MasterKeyAndBackupKDF` + `backup_restore.go:519,587` | **REPRODUCED** | `master_key_unix.go` returns `strings.TrimSpace(rawHex), nil` (plaintext); `master_key_windows.go` calls `windows.LocalFree` without zeroing; `backup_restore.go` uses `pbkdf2Iterations` (100k) + unsalted `sha256.Sum256` fallback. |
| **V03** | `TestPhase0_V03_PEMRegexAndRedactDiff`, `phase0_cli_repro.ps1` | **REPRODUCED** | `pemRegexMatchedRSA=false`; `RedactDiffForLLM` leaked full multi-line RSA PEM body, `sk-proj-...`, `postgres://...`, and JWT; `gitm commit --suggest -y` hit BYOK HTTP server BEFORE safety check (`llmHitBeforeSafety=True, commitExit=0`). |
| **V04** | `TestPhase0_V04_EnvVaultCrypto` | **REPRODUCED** | `LockEnvFile` silently added classical `ssh-ed25519` alongside PQ recipient; injecting plaintext `NODE_OPTIONS=--require=/tmp/evil.js` into `.env.gitm` unlocked with `err=<nil>` and preserved the injected line. |
| **V05** | `TestPhase0_V05_LANSyncAuth` | **REPRODUCED** | Offline brute-force recovered 6-digit PIN `042197` from `computePINChannelProof` in `47ms`; `sync_router.go` uses `InsecureSkipVerify: true`, fail-open `matchedSPKI != ""`, and `/v1/push` lacks mTLS/shared secret. |
| **V06** | `TestPhase0_V10_And_V06_ShelfDataLossAndPassphraseFallback` | **REPRODUCED** | `ImportRepoShelfBundle(..., "WRONG_PASSPHRASE", true)` succeeded (`err=<nil>`) by falling back to local device/env age keys. |
| **V07** | `TestPhase0_V07_ArchivePathURLAndSanitizer` | **REPRODUCED** | `ParseURL("file://evil.attacker.invalid/share/repo").IsValid=true`; `github.com.evil.invalid` classified as `github`; `ValidateUntrustedArchivePath` accepted `.git /config`, `.git../config`, `GIT~2/config`; `sanitizeBundleText` leaked `https://ghp_...@github.com` & JWT; `sanitizeCloneFlags` allowed `-ccore.fsmonitor=evil` and `-c core.pager=evil`. |
| **V08** | `TestPhase0_V08_CheckpointEnvBlobAndPrePush`, `phase0_cli_repro.ps1` | **REPRODUCED** | `gitm commit -m "leak test" -y` exited `0` committing staged `.env`+PAT; `CreateCheckpoint` wrote `.env` secret blob into `.git/objects/`; `InspectRepoPrePushSafety` returned `0` secret findings on a committed-then-deleted PAT in unpushed history. |
| **V09** | `TestPhase0_V09_UpdaterOverwritesCLIWithGUI` | **REPRODUCED** | `PerformSelfUpdate` targeting `gitm.exe` downloaded and overwrote `gitm.exe` with `GitMultiverse-Windows-amd64-2.5.9.exe` (`overwroteGitmExeWithGUI=true`). |
| **V10** | `TestPhase0_V10_And_V06_ShelfDataLossAndPassphraseFallback` | **REPRODUCED** | 35 MiB file counted (`UntrackedFiles=2`) then silently dropped; Day-2 import stranded `HEAD` on `v1`; dirty `wip.txt` overwritten (`apply=true`); `.env` clobbered even when `HasConflict=true`; 3 MiB `.gmshelf` rejected (`exceeds safe 2 MiB env limit`); `run.sh` mode flattened to `0644`. |
| **V11** | `TestPhase0_V11_BackupOmitsEnvKeyAndPATs` | **REPRODUCED** | `backup_restore.go` never exports `env_vault_identity.key` and drops HTTPS PATs when `includeSecrets=false`. |
| **V12** | `TestPhase0_V12_WorktreeCheckpointClobber` | **REPRODUCED** | Linked Worktree A listed Worktree B's checkpoint as latest and `RestoreCheckpoint` wrote `agent_b.txt` into Worktree A. |
| **V13** | `phase0_cli_repro.ps1` (`V13_CONFLICT_COMMIT`) | **REPRODUCED** | `gitm commit -a -m "accidental conflict commit" -y` during active merge conflict exited `0` and committed raw `<<<<<<<` conflict markers into `HEAD:file.txt`. |
| **V14** | `TestPhase0_V14_EnvLockEvictsTeammatesAndMutates` | **REPRODUCED** | Re-locking without `--to` evicted teammate recipient (`teammateEvicted=true`); unlock stripped UTF-8 BOM and mutated `EMPTY=` / `SINGLE='val$1'` to `EMPTY=""` / `SINGLE="val$1"`. |
| **V15** | `phase0_cli_repro.ps1` (`V15_FIX_STRIPS_SIG`) | **REPRODUCED** | `gitm fix --apply --yes` exited `0` and stripped `gpgsig` header (`hasGpgSigBefore=True` → `hasGpgSigAfter=False`). |
| **V16** | `TestPhase0_V16_OffboardingAndUninstallProfileCorruption` | **REPRODUCED** | `providerToHosts("other")` returned all 4 major hosts (`[github.com gitlab.com bitbucket.org dev.azure.com]`); `cleanPowerShellProfile` left dangling `}` (`"}\nWrite-Host 'keep'\n"`). |
| **V17** | `TestPhase0_V17_EnvShareSlackbotAndRace` | **REPRODUCED** | Landing HTML triggers `POST /reveal` before checking `window.crypto.subtle`; Slackbot `POST /reveal` returned `200 OK` burning the 1-time view. |
| **V18** | `phase0_cli_repro.ps1` (`V18_UNDO_AMEND`) | **REPRODUCED** | `gitm undo --move feat/moved` exited `0` leaving unpushed commit on `main`; `gitm commit --amend` kept `authorAfterAmend=wrong@old.com` (note: CLI did not pass `--reset-author`). |
| **V19** | `TestPhase0_V19_RemoteHostCorruption` | **REPRODUCED** | `RewriteRemoteToHTTPS("https://gitlab.com/team/sub/repo.git", "github.com")` corrupted remote to `https://github.com/team/sub/repo.git`. |
| **V20** | `phase0_cli_repro.ps1` (`V20_FIX_SILENT_EXIT0`) | **REPRODUCED** | Under `GITM_NONINTERACTIVE=1`, `gitm fix --apply` (without `--yes`) exited `0` leaving wrong author untouched. |
| **V21** | `phase0_cli_repro.ps1` (`V21_INSTALL_CHANNELS`) | **REPRODUCED** | `go.mod` is `github.com/gitmultiverse/gitmultiverse`, `cmd/gitm` does not exist, `release.yml` passes `--skip=docker,homebrew,scoop`, and `README.md` contains literal `.../install.sh`. |
| **V22** | `TestPhase0_V22_WorkingTreeReadFileBeforeBinaryCheck` | **REPRODUCED** | `working_tree.go:287` calls unbounded `os.ReadFile(diskPath)` before checking binary NUL bytes or size cap. |
