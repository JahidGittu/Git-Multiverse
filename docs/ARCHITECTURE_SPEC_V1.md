# GitMultiverse Architecture Specification v1.0

**Status:** `v3.0.x` Local-First Baseline (Stages 0–5 & 7 Verified locally since `v3.0.0`; **Stage 6 Hosted Control Plane remains PLANNED**)

**Product principle:** Powerful under the hood. Simple on the surface.

**Scope:** Local-first developer identity, independent workspaces, collaboration, repository routing, secret protection, and secure work handoff.

> **Implementation boundary:** Local-first foundations defined in Stages 0–5 & Stage 7 (`ContextResolver`, local/organization workspaces, role bindings, metadata-bound Vault v3 & temporary leases, allowlisted multi-device sync governance, and productivity additions) were introduced in `v3.0.0` and continue across `v3.0.x` alongside [`ADR_AND_RELEASE_GATE.md`](./ADR_AND_RELEASE_GATE.md). **Stage 6 (`Hosted Control Plane`)**—hosted dashboard, server-side authorization, realtime approvals/revocation relay, SSO/SAML, billing, and enterprise controls—remains **PLANNED** and is **not** implemented in `v3.0.x`.

---

## 1. Executive decision

GitMultiverse should evolve from a local-first multi-account Git workbench into a **developer identity and secure-workspace platform**. It should not attempt to become a replacement for Slack, Jira, Figma, or GitHub.

The product's core promise is:

- A person can use multiple Git provider accounts without identity collisions.
- The same person can be a member in one workspace, a team lead in another, and an owner in a personal workspace at the same time.
- Policies and data belonging to one workspace must not silently affect another workspace.
- Projects can be shared across workspaces without granting access to an entire organization.
- Secrets and unfinished work can move only through explicitly permitted, protected routes.
- CLI, Desktop, and any future hosted interface use the same domain rules.

The user's mental model should remain small: **Personal**, **Workspaces**, **Projects**, **Accounts**, and **Devices**. Advanced policy and cryptographic controls are progressively disclosed to users who need them.

## 2. Product vocabulary

| Product/UI term | Canonical domain term | Meaning |
|---|---|---|
| Circle | Workspace | A personal or organization collaboration boundary |
| Personal Space | Personal Workspace | A user's independent space, not governed by an employer/client |
| Company / Agency / Client | Organization Workspace | A workspace with independent membership and governance |
| Team | Team | A group inside one organization workspace |
| Project | Project | A development unit that may involve multiple teams or external guests |
| Git Account | External Account | A GitHub, GitLab, Bitbucket, or other provider identity |
| Device | Device | A trusted installation with its own cryptographic keys |
| Environment Vault | Vault | A protected collection of secret versions and recipient envelopes |

Use **Workspace** as the backend/domain name. “Circle” may remain a friendly UI label, but do not create two domain entities with overlapping responsibilities.

## 3. Architecture invariants

These rules are normative. Implementation details may evolve, but a change that violates an invariant requires an explicit Architecture Decision Record (ADR).

1. **One platform user, many memberships.** A User has no global organization role. Roles belong to scoped relationships such as Workspace Membership, Team Membership, Project Grant, or Resource Grant.
2. **Workspace isolation.** A workspace administrator must not discover another workspace's repositories, project names, membership, folder paths, device inventory, or personal activity merely because a member participates in both.
3. **Personal sovereignty.** An organization cannot silently govern or enumerate a user's Personal Workspace.
4. **Provider identity is not platform identity.** GitHub/GitLab identities, GitMultiverse login identity, workspace membership, and device cryptographic identity are separate concepts.
5. **Least privilege and deny by default.** Missing, malformed, expired, or ambiguous authorization data must not grant access.
6. **No sensitive silent fallback.** An unresolved or ambiguous workspace/repository context must not silently select Personal for vault, sync, or other sensitive operations.
7. **Explicit authority.** A remote URL, folder name, Git includeIf rule, or UI selection is a discovery/configuration signal, not proof of membership or authorization.
8. **Restrictive policy wins.** A broader allow must not override a narrower mandatory deny or an organization-wide security restriction.
9. **Git policy is not a security boundary.** Git config, client hooks, local UI controls, and local files can be bypassed by a machine owner. Enforce critical repository rules at the provider/server where supported.
10. **Secret revocation has limits.** Revocation stops future authorized access; it cannot guarantee deletion of plaintext already decrypted or copied to an unmanaged device.
11. **Keys have lifecycle and recovery.** Device keys, workspace keys, recipient envelopes, recovery material, rotation, and revocation are explicit lifecycle objects.
12. **Cryptographic claims are recipient-set claims.** A vault is PQ-only only when every usable recipient path is post-quantum/hybrid. A single classical recipient path means the DEK remains recoverable through that classical path.
13. **Local-first remains useful alone.** Core personal Git identity and local project workflows must not require a GitMultiverse cloud account.
14. **Explainable automation.** Every automatic identity, context, or sync decision must be inspectable and explainable to the user.
15. **Simple by default.** Internal engine count and database complexity must not become user-facing workflow complexity.

## 4. Domain model

The following is a conceptual model, not a requirement to create every table in the first release.

### 4.1 Principal and identity entities

- **User:** GitMultiverse platform identity and profile.
- **Authenticator:** Login authenticator (passkey, OAuth login, recovery method, or other supported factor).
- **ExternalAccount:** Provider account, provider host, provider account ID, username, token/credential reference, and status.
- **Device:** Device ID, user ID, device public keys, trust state, enrollment time, last-seen time, and revocation state.

Do not use a Git provider SSH key as the GitMultiverse device encryption key by default. Git authentication and secret encryption have different purposes and lifecycle requirements.

### 4.2 Workspace and collaboration entities

- **Workspace:** Type is Personal or Organization; has an owner/ownership policy and lifecycle status.
- **WorkspaceMembership:** User-to-workspace relationship with status, invitation source, joined time, expiry, and revocation metadata.
- **Team:** A named group scoped to one organization workspace.
- **TeamMembership:** User-to-team relationship. A user may have different roles in different teams.
- **Project:** A project owned by one workspace. A project may accept grants from users or teams belonging to other workspaces.
- **ProjectGrant:** Explicit cross-workspace or direct-user access to one project, with a limited permission set and lifecycle.
- **Repository:** Provider repository identity (provider, host, immutable provider repository ID where available).
- **RepositoryBinding:** Relationship between a repository and a project/workspace, including remote aliases and local paths as device-local data.

A project must not be forced to belong to only one team. Multiple teams and external guests may collaborate on the same project.

### 4.3 Authorization and security entities

- **RoleDefinition:** Workspace-scoped or platform-defined named permission bundle.
- **RoleBinding:** Subject, role, scope type, scope ID, grantor, and lifecycle.
- **Policy:** Mandatory or default policy attached to workspace, project, repository, vault, or sync destination.
- **Vault:** Secret collection and classification boundary.
- **VaultVersion:** Immutable encrypted version metadata and ciphertext reference.
- **RecipientEnvelope:** Wrapped data-encryption key for an authorized device/user recipient.
- **AccessRequest:** A request for a specific resource, permission, and duration.
- **AccessLease:** Approved, time-bounded grant with issuer, expiry, and revocation state.
- **Invitation:** Workspace/team/project invitation with scope and expiry.
- **ManifestVersion:** Signed workspace governance snapshot, version, previous hash, expiry, and signer set.
- **AuditEvent:** Minimal security-relevant event record.
- **SyncJob:** Resource, source device, destination, policy decision, state, and conflict metadata.

### 4.4 Membership lifecycle

Recommended states:

`INVITED → ACTIVE → SUSPENDED / EXPIRED / REVOKED`

A membership state change in one workspace must not disable the User's platform identity or memberships in other workspaces.

## 5. Identity model

Maintain four independent identity layers:

1. **Platform Identity:** Who is signed in to GitMultiverse.
2. **External Provider Identity:** Which GitHub/GitLab/Bitbucket account is used for a particular remote operation.
3. **Membership Identity:** Which workspace/team/project relationships and role bindings the user currently has.
4. **Cryptographic Identity:** Which trusted device/user public keys can verify signatures or unwrap a data key.

### 5.1 Git account routing

Account selection must consider the target remote, not just the repository's `origin` name. Repositories can have several remotes (for example, a personal fork as `origin` and an organization repository as `upstream`). Resolve by provider host, remote URL, repository binding, configured account mapping, and applicable policy.

GitMultiverse should diagnose wrong-account and identity-collision conditions and provide safe recovery. It must not promise to eliminate every HTTP 403: repository permissions, SSO, token scopes, branch protection, provider policy, and network state can independently cause authorization failures.

### 5.2 Organization provider integration

For organization-managed GitHub access, evaluate a GitHub App installation model with the minimum required repository and permission grants. Personal OAuth and organization installation access are separate integrations. Do not collect long-lived personal access tokens when a narrowly scoped provider installation token is sufficient.

## 6. Context Resolution Engine

The Context Resolver determines the workspace, project, repository, and provider account relevant to a command. It is shared by CLI, Desktop, and future hosted interfaces.

### 6.1 Inputs

- Explicit command-line workspace/project/account selection.
- Canonical Git worktree root and common Git directory.
- Registered repository binding.
- Trusted workspace manifest and its freshness state.
- Exact workspace root and directory rules.
- Remote URL and Git includeIf metadata as non-authoritative hints.
- Device-local workspace assignments.

### 6.2 Resolution order

1. Validate an explicit user selection; reject it if the user lacks the required access.
2. Resolve the canonical Git repository/worktree identity.
3. Use an exact registered repository binding.
4. Use a verified signed project/repository binding from a trusted workspace manifest.
5. Use an exact registered workspace root.
6. Use the most-specific path-aware directory rule (segment-aware, not raw string prefix).
7. Use Git includeIf and remote URL only as hints for diagnosis or account discovery.
8. If multiple candidates remain or the result is not trusted, return `AMBIGUOUS_CONTEXT`.
9. If no context exists, ask the user to assign the repository. Never silently choose Personal for sensitive actions.

An explicit binding outranks inferred folder or remote hints. Conflicting explicit bindings are an error, not a tie-breaker.

### 6.3 Path safety and repository edge cases

The resolver must account for Windows drive letters and case behavior, UNC paths, macOS/Linux paths, symlinks/junctions, canonical paths, nested repositories, submodules, linked worktrees, and repositories inside a registered workspace root. Prefix matching must respect path segment boundaries: `D:/Work/ABC` must not match `D:/Work/ABC-Other`.

Remote URL matching is not an authorization boundary. A remote may be renamed, changed, or point at a fork. Prefer immutable provider repository IDs when available, and verify provider permissions at operation time.

### 6.4 Fail-closed behavior

For `vault`, `sync`, `share`, `restore`, credential mutation, and other sensitive operations, unresolved context requires explicit selection or refusal. Safe read-only local inspection may provide a provisional context, clearly marked as unassigned.

## 7. Authorization and policy evaluation

Use a combined model:

- **RBAC:** role-to-permission bundles.
- **ReBAC:** explicit relationships among user, team, workspace, project, repository, and vault.
- **ABAC:** context conditions such as device trust, environment, time, membership status, and access lease.

### 7.1 Permission vocabulary

Examples include:

- `workspace.read`, `workspace.settings.manage`, `workspace.member.invite`
- `team.read`, `team.member.manage`
- `project.read`, `project.manage`, `project.share`
- `repository.read`, `repository.push`, `repository.admin`
- `vault.metadata.read`, `vault.secret.decrypt`, `vault.secret.rotate`, `vault.access.approve`
- `device.enroll`, `device.revoke`
- `policy.read`, `policy.manage`

Do not infer `vault.secret.decrypt` from `workspace.owner` or `team.lead`. Administrative operations and secret-reading privileges are separate.

### 7.2 Decision inputs and outcomes

Every sensitive authorization decision takes:

`subject + action + resource + workspace + device + environment + time + applicable grants/policies`

Return `ALLOW` or `DENY`, plus a stable reason code and a redacted explanation suitable for UI/CLI. Do not expose another workspace's existence through error details.

### 7.3 Evaluation rules

1. Reject unauthenticated or revoked subjects/devices.
2. Reject inactive, suspended, expired, or revoked membership/grants.
3. Enforce platform security restrictions.
4. Enforce mandatory workspace policy.
5. Enforce resource-specific policy and explicit grants.
6. Enforce contextual conditions and lease expiry.
7. Apply deny-overrides: a mandatory deny cannot be bypassed by a lower-scope allow.
8. If a required policy or manifest is unavailable/stale, fail closed for sensitive operations.
9. Where provider permissions are relevant, check the provider or report that provider-side authorization remains authoritative.

The UI should show a concise explanation such as “This client workspace does not allow personal cloud sync” rather than internal policy jargon.

## 8. Workspace governance and signed manifests

The Git-native MVP may store a signed manifest in a private repository controlled by the organization. This is a low-infrastructure collaboration transport, not proof that a full hosted control plane or real-time authorization service exists.

### 8.1 Manifest contents

A future manifest may include:

- Workspace ID and schema version.
- Monotonic manifest sequence and previous manifest hash.
- Issued-at and expiry timestamps.
- Trusted root/signer key IDs and threshold policy.
- Membership and role-binding changes.
- Team, project, repository, and resource grants.
- Device recipient public keys and key epochs.
- Revocation records and policy version references.

Do not include secret plaintext, provider access tokens, or unnecessary personal device data.

### 8.2 Trust and recovery

A single Team Head key is a single point of failure. Define an explicit root trust and recovery process. Depending on workspace risk, use a single owner key plus offline recovery, or threshold signatures (for example, 2-of-3 trusted signers). The threshold is a configurable governance choice, not a universal default.

A TUF-inspired design should consider role separation, versioning, expiry, rollback resistance, freeze resistance, root rotation, and trusted bootstrap. A sequence number alone is not sufficient: a first-time or offline client also needs a way to establish freshness. This specification does not claim conformance to the full TUF standard.

### 8.3 Git-native MVP limitations

- Changes are not realtime; freshness depends on the client refreshing the manifest.
- A Git provider controls repository availability and its own access model.
- Removing a user from the manifest does not necessarily revoke their Git provider access or erase data already fetched.
- Provider collaborators, GitMultiverse memberships, and secret recipient grants must be reconciled explicitly.

## 9. Vault and cryptographic architecture

### 9.1 Current v2.x implementation observed in the repository

The inspected repository's `go.mod` pins `filippo.io/age v1.4.0`. The current vault code has the following design:

- A local device identity is generated as an age hybrid identity and stored protected by the local device master-key mechanism.
- The default local recipient is hybrid. Local SSH public keys are not automatically added unless the explicit classical-enrollment option is used.
- Explicit recipient specs can include SSH recipients. `partitionAgeRecipients` separates hybrid, standard/classical, and scrypt recipient groups. `wrapDEKWithAge` encrypts the same random 32-byte DEK into separate age slots for each compatible group; it does not pass a mixed recipient set to a single `age.Encrypt` call.
- For the `GITM-VAULT-VER=2` dotenv format, each value is AES-256-GCM encrypted with an AAD that includes the variable name and a DEK-derived commitment. A separate HMAC-SHA256 whole-file MAC covers the version, wrapped DEK, canonical recipient-spec header, encrypted format header, and ordered variable entries.
- The MAC subkey in the inspected implementation is derived with HMAC-SHA256 over a domain-separation label and the wrapped DEK. Do not describe this exact implementation as HKDF unless the implementation is changed to use HKDF.
- The human-readable recipient-label header is useful for display, but it is not included in the current whole-file MAC. The current repository scan also does not unwrap the DEK and verify that MAC. Therefore all scan-time labels and protection-mode badges must be described as unverified header metadata until a successful unlock validates the V2 integrity MAC. They must never be treated as an authorization source.
- The opaque `GMSV1` envelope encrypts its payload once with AES-256-GCM and authenticates the envelope magic plus wrapped-key slots as AAD.

These implementation notes are a code-reading baseline, not a third-party cryptographic audit.

### 9.2 Honest protection-mode classification

Expose a clear status for a vault's recipient set:

| Mode | Meaning | User-facing label |
|---|---|---|
| `pq-only` | Every parsed recipient path is a supported hybrid/PQ age recipient | PQ recipient metadata |
| `mixed-pq-non-pq` | At least one hybrid/PQ recipient and at least one non-PQ recipient | Mixed: PQ + non-PQ |
| `non-pq-only` | Parsed recipient paths are all non-PQ | Non-PQ recipient metadata |
| `unknown` | Legacy, missing, malformed, unsupported, or unrecognized recipient metadata | Protection mode unknown |

If one classical slot can unwrap the same DEK, the vault is **not PQ-only**, even if another slot is PQ-hybrid. Do not imply that a hybrid slot upgrades the classical slot.

The UI should explain mixed/non-PQ status without overwhelming ordinary users. The proposed scan-time badge is derived from the public recipient-spec header only; it does not unlock the vault to verify the V2 integrity MAC. Therefore it must be labeled as recipient metadata, not as a cryptographic attestation. The MAC is checked when the vault is decrypted. Filenames and human-readable display labels are not authoritative.

### 9.3 Future v3 vault object

Future workspace vault objects should bind at least:

- `vault_id`, `workspace_id`, `project_id`, `environment_id`
- classification and policy version
- vault schema/format version
- secret version and recipient/key epoch
- ciphertext digest and recipient-envelope set

These fields must be cryptographically bound to the encrypted object or a signed manifest. The current v2 HMAC does not yet bind future workspace IDs or policy metadata because those fields do not exist in that format.

Use a reviewed envelope design: random DEK per version/bundle, authenticated encryption for payload, and a separately wrapped DEK for each authorized device/user public key. Keep encryption algorithms versioned and replaceable (cryptographic agility). Do not invent custom cryptographic primitives.

### 9.4 Git SSH and encryption identities

Git SSH keys authenticate Git transport. GitMultiverse hybrid recipient keys protect secrets. Keep those identities separate. A future Team Vault should enroll a GitMultiverse encryption key per trusted device/user and should not rely on the GitHub `.keys` endpoint as the root of secret-encryption trust.

### 9.5 Revocation and offboarding

Revocation prevents future grants and future key-envelope distribution. It cannot revoke plaintext already copied. On membership removal or access expiry:

1. Revoke the membership/grant and invalidate future manifest authorization.
2. Stop distributing new recipient envelopes to the removed subject/device.
3. Rotate the DEK for future secret versions where appropriate.
4. Rotate upstream credentials that the subject may have learned, based on exposure history and risk.
5. Reconcile provider-side repository access and tokens separately.
6. Record an audit event without recording secret values.

`gitm env run` can avoid materializing a plaintext file by default, but the launched process receives the variables and can read them. Avoid claiming zero exposure.

## 10. Sync and data-routing architecture

Treat sync as a governed data-transfer operation, not a global convenience toggle.

### 10.1 Policy layers

- User preferences (default destinations and convenience settings).
- Workspace mandatory policy.
- Project policy.
- Repository/resource policy.
- Device capabilities and trust state.

A lower layer may make a rule more restrictive. It must not override a mandatory higher-level deny. For an NDA workspace, a personal GitHub vault destination must be denied even if the user's global auto-sync preference is enabled.

### 10.2 Sync decision algorithm

1. Resolve the repository/workspace context.
2. Classify the artifact (Git objects, untracked files, environment vault, local config, generated files, etc.).
3. Collect applicable workspace/project/repository/device policies.
4. Evaluate the destination allowlist and mandatory denies.
5. If policy is missing, ambiguous, or stale, block sensitive upload and explain why.
6. Encrypt and prepare a manifest of files/objects.
7. Transfer only to an approved destination.
8. Verify checksums, version, and recipient access.
9. Record a minimal audit event and resume state.

### 10.3 Conflict behavior

Do not use silent Last-Write-Wins for source files or uncommitted work. Preserve a base revision/snapshot and detect divergent edits. Start with dry-run preview, conflict identification, and recoverable checkpoints. Add causal metadata (such as version vectors or equivalent base-revision tracking) only when it improves a concrete sync flow.

### 10.4 Offline semantics

Offline devices cannot receive immediate revocations or policy changes. On reconnection, refresh trusted metadata before any sensitive operation. The product must communicate that previously downloaded files and decrypted secrets may still exist offline.

## 11. Application architecture

Do not begin with eight microservices. Start as a **modular monolith / shared local core**:

- Domain models and policy interfaces.
- Context resolution service.
- Authorization decision service.
- Provider/account adapters.
- Vault and key-management module.
- Sync planner and transport adapters.
- Manifest verification module.
- Audit/event recorder.

CLI and Desktop call the same Go domain services. The UI must not independently reimplement security decisions. A future hosted control plane may reuse domain contracts and policy semantics, but server-side authorization remains mandatory for hosted resources.

### 11.1 Control plane and data plane

- **Control plane:** workspace membership, role bindings, policy, manifests, approvals, device trust, audit metadata.
- **Data plane:** encrypted vault payloads and encrypted sync artifacts.
- **Local plane:** CLI, Desktop, local Git repositories, device keys, local caches, and offline state.

A Git repository can serve as a Git-native control-plane transport for the MVP. Hosted relay and realtime collaboration are later capabilities.

## 12. User experience principles

1. Simple Mode is the default; Advanced Mode is available for Workspace Heads and power users.
2. Progressive disclosure: reveal cryptographic and policy details only when they affect the user's decision.
3. Smart defaults must remain explainable and reversible.
4. One user action should produce one clear outcome wherever safe.
5. Destructive, cross-workspace, secret, or irreversible actions require a preview/confirmation appropriate to their risk.
6. Errors use plain language and a safe next action, without leaking the existence of another tenant's resources.
7. A security badge must be truthful: “PQ-only” only when all recipient paths meet the defined mode.

## 13. Security and test strategy

Minimum test categories:

- Unit tests for context selection, policy precedence, state transitions, recipient classification, signature verification, and sync planning.
- Property-based tests for path normalization, remote parsing, policy combinations, and manifest parsing.
- Fuzz tests for untrusted archive paths, metadata parsers, remote URLs, and serialized manifests.
- Cross-workspace authorization tests for direct IDs, guessed IDs, stale grants, and nested resources.
- Cryptographic tamper tests for recipient-spec headers, encrypted-format headers, variable insertion/deletion/reordering, ciphertext swaps, and unknown format downgrade.
- Recovery tests for lost/revoked devices, root-key rotation, and stale manifests.
- Integration tests against disposable local Git remotes and provider test repositories.
- Manual live tests for multiple Git accounts, SSO/org permission differences, and separate physical devices.

### Release readiness rule

Passing unit tests or a local build is not equivalent to a production security audit. Every release records:

- exact release commit and tag candidate
- Go and frontend build results
- unit/integration/race/fuzz results as applicable
- dependency/vulnerability scan results
- cross-platform CI status
- manual live verification still outstanding
- known limitations and release notes

Do not mark manual/provider/device tests as complete unless evidence exists.

## 14. Delivery roadmap

### Stage 0 — v2.x release hardening `[VERIFIED in v2.6.x / v3.0.0]`

Verify current features against the exact release commit. Correct public claims, make vault protection mode visible, extend metadata-tamper regression coverage, and complete live tests that cannot be simulated locally.

### Stage 1 — local workspace foundation `[VERIFIED in v3.0.0 Local-First · ADR-006]`

Personal workspace, device-local repository bindings, multi-account identity routing, deterministic context resolution, fail-closed sensitive actions, and per-repository sync settings.

### Stage 2 — multi-workspace collaboration `[VERIFIED in v3.0.0 Local-First · ADR-001]`

Organization workspaces, workspace membership lifecycle, teams, role bindings, project grants, invitations, and guest collaboration using the Git-native signed manifest MVP.

### Stage 3 — authorization and governance `[VERIFIED in v3.0.0 Local-First · ADR-007]`

Central policy evaluation, multi-signer/recovery design, device enrollment/revocation, signed manifest freshness, audit events, and cross-tenant security testing.

### Stage 4 — team vault and controlled access `[VERIFIED in v3.0.0 Local-First · ADR-008]`

Vault metadata (`GITM-VAULT-VER=3`), device recipient enrollment, temporary access leases, approval, rotation workflows, and explicit offboarding limitations.

### Stage 5 — safe multi-device handoff `[VERIFIED in v3.0.0 Local-First · ADR-009]`

Per-workspace sync routes, destination allowlists, conflict-safe snapshots, resumable transfer, opt-in LAN/GitHub private relay, and offline trust refresh.

### Stage 6 — hosted control plane `[PLANNED — Not in v3.0.x]`

Only when validated demand justifies it: hosted workspace dashboard, realtime approvals, server-side authorization, encrypted relay, billing, and enterprise controls.

### Stage 7 — productivity additions `[VERIFIED in v3.0.0 Local-First · ADR-010]`

Redacted activity insights, workspace cleaner, project health, integrations, and automation. These remain supporting capabilities, not the product's security core.

## 15. ADR governance

Every architecture-changing decision should have a short ADR containing: context, decision, alternatives, security impact, migration/compatibility plan, and verification evidence.

Recommended lifecycle:

`PROPOSED → ACCEPTED → IMPLEMENTED → VERIFIED`

Alternative terminal states: `REJECTED` and `SUPERSEDED`.

A decision is not `IMPLEMENTED` merely because a model or interface exists. It is not `VERIFIED` until the required tests and evidence have been recorded.

Current tracked ADRs and release-readiness checklists live in [`ADR_AND_RELEASE_GATE.md`](./ADR_AND_RELEASE_GATE.md).

## 16. Open decisions before v3 implementation

1. Exact workspace root trust and recovery policy for small teams versus enterprise teams.
2. Whether the Git-native manifest uses a custom signed envelope or an adopted metadata framework.
3. Hybrid key enrollment, recovery, and per-device recipient model for team vaults.
4. Canonical repository identity across provider migrations, forks, worktrees, and multiple remotes.
5. How workspace membership and provider-side repository access are reconciled.
6. Which sensitive operations require fresh online policy versus a bounded offline lease.
7. What audit data is necessary, and what must remain private to the individual user.
8. Which v2.x behaviors must remain backward compatible and how legacy classical recipients are migrated.

These decisions should be resolved in ADRs before implementing the corresponding v3 features.

---

**Architecture outcome:** GitMultiverse should hide complexity from users while preserving strict boundaries between identities, workspaces, projects, repositories, secrets, devices, and sync destinations. The system may be sophisticated; the everyday workflow should remain straightforward.
