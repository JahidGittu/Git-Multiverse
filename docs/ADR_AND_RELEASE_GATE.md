# GitMultiverse ADR Registry & Release Readiness Gate

This document tracks architectural decisions (`PROPOSED -> ACCEPTED -> IMPLEMENTED -> VERIFIED`) and release-readiness verification evidence alongside [`ARCHITECTURE_SPEC_V1.md`](./ARCHITECTURE_SPEC_V1.md).

Rule from Section 15: A decision is **not** marked `IMPLEMENTED` merely because a model or interface exists, and is **not** marked `VERIFIED` until concrete build, test, or inspection evidence is recorded.

---

## 1. Architecture Decision Records (ADRs)

| ID | Title | Target Scope | Status | Evidence / Verification Notes |
| --- | --- | --- | --- | --- |
| `ADR-001` | Canonical `Workspace` (Backend) / `Circle` (UI) & Scoped `(User, Workspace, Team, Project)` Role Bindings | v3.0 Stage 2 | `IMPLEMENTED` (`25018aa`; partial CI) | Added `WorkspaceTeam`, `WorkspaceTeamMember`, `WorkspaceProject`, `ProjectGrant`, `RoleBinding` (`allow`/`deny`) + SQLite v4 migration ([`internal/models/governance.go`](../internal/models/governance.go), [`internal/config/config.go`](../internal/config/config.go)), centralized `EvaluateAuthorization` ([`internal/services/authz_engine.go`](../internal/services/authz_engine.go)) separating admin/owner from `vault.secret.decrypt`, `gitm workspace team/project/role/authz` CLI ([`internal/cmd/workspace_stage2.go`](../internal/cmd/workspace_stage2.go)), Wails RPCs, and Simple/Advanced UI ([`WorkspacesPanel.tsx`](../frontend/src/views/WorkspacesPanel.tsx)). Tested by `TestAuthz_OwnerNeverImpliesVaultSecretDecrypt`, `TestAuthz_MandatoryDenyOverridesBroadAllow`, `TestAuthz_CrossWorkspaceIsolationAndDeviceAndProjectGrants`, and `TestWorkspaceCLI_Stage2GovernanceAndManifestEndToEnd`; full 6-package local `go test -p 1` passed; CI `50038397314` passed `lint`, `test-windows`, `test-cross-platform`, `ubuntu-latest`, & CodeQL `50038396704` (`macos-15` hit runner queue allocation timeout/`cancelled` after 15m). |
| `ADR-002` | Default-Deny `SyncScope` (`selected` + Allowlist) & Independent `Paused` Guard | v2.6.3 | `VERIFIED` (`6fabfdf`) | Enforced in [`internal/services/sync_router.go`](../internal/services/sync_router.go) (`IsRepoWatchedForSync`, `AuthorizeSync`, `RouteSmartSync`), [`internal/cmd/shelf.go`](../internal/cmd/shelf.go), [`cmd/GitMultiverse/app.go`](../cmd/GitMultiverse/app.go), [`frontend/src/views/DevicesSyncView.tsx`](../frontend/src/views/DevicesSyncView.tsx). Tested by `TestP0_DefaultDenySyncScopeAndAuthorizeSync`. |
| `ADR-003` | Device Trust Registry (`pending` -> Explicit Approve -> `trusted` / `revoked` + Remote Key-Swap Quarantine) | v2.6.3 | `VERIFIED` (`6fabfdf`) | Implemented in [`internal/services/device_trust.go`](../internal/services/device_trust.go) and wired into [`github_vault_sync.go`](../internal/services/github_vault_sync.go). Tested by `TestP1_DeviceTrustRegistryLifecycleAndTamperQuarantine` and `TestGitHubVault_TwoLaptopZeroCommandSyncAndSecurity`. |
| `ADR-004` | Slotted `age` Recipient Encryption (Hybrid PQ vs Classical/SSH) & Whole-File MAC Header Authentication | v2.6.x | `VERIFIED` (`6fabfdf`) | [`internal/services/env_vault.go`](../internal/services/env_vault.go) partitions Hybrid PQ (`pqRecs`), SSH (`stdRecs`), and passphrase (`scryptRecs`) via `partitionAgeRecipients()` into separate DEK slots (`wrapDEKWithAge`) rather than mixing incompatible recipients in one `age.Encrypt()` call. V2 headers bound by HMAC; mode visibility (`pq-only`, `mixed-pq-non-pq`, `non-pq-only`) tested by `TestR2_VaultCryptoModeClassification` & `TestEnvVault_LockUnlockRotateRunAndPushSafety`. |
| `ADR-005` | Multi-Account Clone Fail-Closed & First-Class `External / Unassigned` (`--external` / `__external__`) Mode | v2.6.3 | `VERIFIED` (`6fabfdf`) | Implemented in [`internal/services/git_interceptor.go`](../internal/services/git_interceptor.go) (`CloneUnassigned`), [`internal/cmd/detect.go`](../internal/cmd/detect.go), [`internal/services/repo_scanner.go`](../internal/services/repo_scanner.go), [`frontend/src/views/RepositoriesView.tsx`](../frontend/src/views/RepositoriesView.tsx). Tested by `TestP0_CloneStrictIdentityRejectsSilentDefaultFallback` & `TestStage0_ExternalUnassignedCloneAndPromoteLifecycle`. |
| `ADR-006` | Unified Path-Boundary Deterministic `ContextResolver` & `LocalWorkspace` Foundation | v3.0 Stage 1 | `VERIFIED` (`41cd8bf`) | Implemented [`internal/models/workspace.go`](../internal/models/workspace.go), SQLite v3 migration ([`internal/config/config.go`](../internal/config/config.go)), [`internal/services/context_resolver.go`](../internal/services/context_resolver.go), [`internal/services/workspace_service.go`](../internal/services/workspace_service.go), `Restrictive-Wins` isolation in [`internal/services/sync_router.go`](../internal/services/sync_router.go), `gitm workspace` CLI ([`internal/cmd/workspace.go`](../internal/cmd/workspace.go)), Wails RPCs ([`cmd/GitMultiverse/app.go`](../cmd/GitMultiverse/app.go)), and header boundary pill/switcher ([`frontend/src/views/WorkspaceView.tsx`](../frontend/src/views/WorkspaceView.tsx)). Tested by `TestContextResolver_*`, `TestConfigSQLiteV3MigrationIdempotent`, and `TestWorkspaceCLI_*`; verified on GitHub Actions CI run `50023557901` (5/5 jobs `success`) & CodeQL `50023557012`. |
| `ADR-007` | Multi-Signer Threshold Circle Manifest (`TUF`-inspired version chain, expiry & recovery keys) | v3.0 Stage 2 | `IMPLEMENTED` (`25018aa`; partial CI) | Added sealed Ed25519 signer keys + offline passphrase recovery sealing + monotonic hash-chained threshold manifests ([`internal/services/workspace_manifest.go`](../internal/services/workspace_manifest.go)), CLI (`gitm workspace manifest init-signer|sign|verify|revoke-signer|seal-recovery`), and Desktop UI controls. Tested by `TestSignedManifest_ChainThresholdTamperRollbackAndFreeze` & `TestWorkspaceCLI_Stage2GovernanceAndManifestEndToEnd`; covered under CI `50038397314` (`macos-15` queued-cancelled). |
| `ADR-008` | Metadata-Bound Vault Object Tiers, Scoped Team Enrollment & Temporary Break-Glass `Access Lease` | v3.0 Stage 4 | `IMPLEMENTED` (Stage 4 local suite) | Added `EnrolledVaultDevice`, `WorkspaceVaultRecord`, `VaultAccessRequest`, `VaultAccessLease` & SQLite v5 migration ([`internal/models/vault_governance.go`](../internal/models/vault_governance.go), [`internal/config/config.go`](../internal/config/config.go)); `# GITM-VAULT-VER=3` + `# GITM-META=` + `enc:v3:` AAD metadata binding, `CipherDigest`, & strict downgrade refusal in [`internal/services/env_vault.go`](../internal/services/env_vault.go); PQ device key separation, offboarding DEK/epoch rotation, & break-glass `Access Lease` engine in [`internal/services/vault_governance.go`](../internal/services/vault_governance.go) & [`internal/services/authz_engine.go`](../internal/services/authz_engine.go); CLI (`gitm workspace device/vault/lease/offboard` in [`internal/cmd/workspace_vault.go`](../internal/cmd/workspace_vault.go)), Wails RPCs ([`cmd/GitMultiverse/app.go`](../cmd/GitMultiverse/app.go)), and UI ([`EnvPanel.tsx`](../frontend/src/views/EnvPanel.tsx), [`WorkspacesPanel.tsx`](../frontend/src/views/WorkspacesPanel.tsx)). Focused tests passed: `TestConfigSQLiteV5MigrationIdempotent`, `TestVaultV3_MetadataBindingTamperRenameAndDowngradeRejected`, `TestVaultDeviceEnrollment_SeparatesSSHAndDropsRevokedOnRotate`, `TestAccessLease_RequestApproveUseExpiryRevokeAndDenyOverride`, `TestWorkspaceCLI_Stage4VaultV3LeaseAndOffboardEndToEnd`. |

---

## 2. Release Readiness Gate (`v2.6.3`)

Every release must separate **verified automated checks** from **manual multi-device / live-provider verification** without rounding uncertainty into certainty.

### Automated Verification Baseline (Current `main` @ `6fabfdf`, before final `v2.6.3` version bump)
- [x] `go vet ./...` (`exit code 0`)
- [x] `npx tsc --noEmit` & production Vite bundle (`exit code 0`)
- [x] `golangci-lint v2.16.0` clean (`lint` job green on GitHub Actions CI run `49961412371`)
- [x] Full Windows sequential test suite: `go test -p 1 -count=1 -timeout 900s ./...` (`exit code 0`)
- [x] Cross-platform `-race` & fuzz smoke suite (`ubuntu-latest` & `macos-15` green on CI run `49961412371`)
- [x] Windows CLI + Desktop build verified via `.\scripts\build.ps1` (`bin/gitm.exe`, `bin/git-interceptor.exe`, `bin/GitMultiverse.exe`)
- [x] Clean `go install ./cmd/gitm` verified on CI (`test-cross-platform`)

### Release Candidate `v2.6.3` Final Checks (Run after version bump)
- [x] Release tag `v2.6.3` verified and published (`59031a5`, CI run `49963392381`, Release workflow `49964304259`, 18 release assets live)

### Stage 1 Checks (`ADR-006`: Unified `ContextResolver` & `LocalWorkspace`)
- [x] `npx tsc --noEmit` & production Vite bundle (`✓ built in 6.22s` on `41cd8bf`)
- [x] `go vet ./...` (`exit code 0` on `41cd8bf`)
- [x] Windows CLI + Desktop build via `.\scripts\build.ps1` (`bin/gitm.exe`, `bin/git-interceptor.exe`, `bin/GitMultiverse.exe`)
- [x] Full sequential test suite on `41cd8bf`: `go test -p 1 -count=1 -timeout 900s ./...` (`cmd/GitMultiverse` 173.8s, `internal/cmd` 96.3s, `internal/handlers` 0.5s, `internal/services` 377.6s, `pkg/detection` 2.4s, `pkg/git` 3.8s — all `ok`)
- [x] GitHub Actions CI run `50023557901` (`lint` 22s, `test-windows` 3m22s, `test-cross-platform` 5m38s, `ubuntu-latest` 1m16s, `macos-15` 5m53s) & CodeQL `50023557012` — all `success`

### Release Candidate `v2.6.4` Checks (Version Bump Verification)
- [x] Local `v2.6.4` build & test gate verified (`tsc && vite build` 3.93s, `go vet`, `.\scripts\build.ps1`, full `go test -p 1 -count=1 ./...` across all 6 test packages)
- [x] CI run `50030875913` (`bc8dd1e`), CodeQL `50030875724`, & Release workflow `50032106525` (`v2.6.4`, 18 live assets) all verified `success`

### Stage 2 Checks (`ADR-001` & `ADR-007`: Scoped RBAC, `AuthorizationEngine` & Signed Manifest MVP)
- [x] Full post-edit Stage 2 local build (`.\scripts\build.ps1`) and sequential suite (`go test -p 1 -count=1 -timeout 900s ./...` across all 6 tested packages) passed on `25018aa`
- [ ] GitHub Actions CI green across all 5 jobs on `25018aa` (`CI 50038397314` passed `lint`, `test-windows`, `test-cross-platform`, `ubuntu-latest` + CodeQL `50038396704`; `build-desktop-unix (macos-15)` hit runner queue timeout/`cancelled` after 15m)

### Stage 4 Checks (`ADR-008`: Metadata-Bound Vault v3, Device PQ Enrollment, Offboarding Rotation & Break-Glass `Access Lease`)
- [x] `npx tsc --noEmit` & `go vet ./...` (`exit code 0`)
- [x] Focused Stage 4 & backward-compatibility tests (`TestConfigSQLiteV5MigrationIdempotent`, `TestContextResolver_*`, `TestR2_Vault*`, `TestEnvVault*`, `TestVaultV3_*`, `TestVaultDeviceEnrollment_*`, `TestAccessLease_*`, `TestP1_2_*`, `TestWorkspaceCLI_*` — all `PASS`)
- [ ] Run complete post-edit Stage 4 build (`.\scripts\build.ps1`) and full sequential suite (`go test -p 1 -count=1 -timeout 900s ./...`)
- [ ] Verify GitHub Actions CI (`lint`, `macos-15`, `ubuntu-latest`, `test-windows`, `test-cross-platform`) & CodeQL green on Stage 4 commit

### Manual / Live Provider & Multi-Device Checks (Outstanding Human QA)
- [ ] Multi-account live GitHub/GitLab push verification over both HTTPS (`!gitm credential`) and SSH (`core.sshCommand`) remotes
- [ ] GitHub Organization repository SSO / token-scope / branch-protection HTTP 403 messaging check
- [ ] Real two-laptop physical test: `ApproveTrustedDevice` approval banner, `TamperAlert` alert rendering on key swap, and multi-device snapshot resume conflict handling
- [ ] Live installed desktop session test with signed-in `Saved Accounts` covering `Overview > External / Cloned` account filter & `Bind Account` workflow (`local test profile checked so far had 0 saved accounts`)

---

## 3. Known Security & Product Boundaries (Honest Claims)
1. **HTTP 403 Boundaries:** Correct local identity selection prevents wrong-account identity leaks, but cannot bypass server-side repository permissions, GitHub Organization SSO enforcement, expired PAT scopes, or branch protection rules.
2. **Protection Mode Boundaries:** Only vaults whose usable recipients are all Hybrid PQ keys are labeled `pq-only`; mixing SSH (`agessh`) or classical recipients classifies the vault as `mixed-pq-non-pq` or `non-pq-only` (kept in separate DEK slots so Hybrid recipients remain isolated from classical slots).
3. **Offboarding Reality Check:** Revoking a peer device or removing a teammate recipient blocks *future* snapshots and new `.env.gitm` versions from wrapping to that key; previously decrypted plaintext `.env` copies already downloaded to that machine cannot be remotely erased — upstream API keys/passwords must still be rotated when an employee or contractor leaves.
