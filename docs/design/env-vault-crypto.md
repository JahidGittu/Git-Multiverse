# Environment Vault Cryptography — V2 / Stage 4 V3 Behavior & Boundaries

**Status:** Reflects `v3.0.0` local vault formats (`GITM-VAULT-VER=2` default + Stage 4 opt-in `GITM-VAULT-VER=3` workspace-bound vault); **hosted Stage 6 server escrow/revocation relay remains PLANNED, not implemented**.

**Dependency observed in go.mod:** filippo.io/age v1.4.0.

## 1. Current recipient behavior

The current implementation supports age hybrid recipients, standard/classical age recipients, SSH recipients through age's SSH compatibility support, and a bounded scrypt slot path.

- The local vault identity is generated as an age hybrid identity.
- The default local recipient is hybrid. Local SSH public keys are not silently auto-enrolled unless the explicit classical-enrollment option is enabled.
- Explicit recipient inputs may include a classical SSH key. Therefore, a default PQ local recipient plus an explicitly added SSH teammate creates a mixed recipient set.
- `partitionAgeRecipients` separates hybrid, standard/classical, and scrypt recipient groups.
- `wrapDEKWithAge` wraps the same random 32-byte DEK in separate age ciphertext slots for each compatible group. It does not pass hybrid and classical recipients together to a single `age.Encrypt` call.
- `SealEnvToRecipients` uses the normal age stream for a single compatible recipient group and the `GMSV1` slot envelope for mixed groups.

### Security interpretation

Separate slots solve the age API compatibility problem; they do **not** make a mixed recipient set PQ-only. Every slot can recover the same DEK. If any slot is classical, the vault's effective protection is bounded by that classical recovery path. A hybrid slot does not upgrade a classical slot.

The proposed UI classifier uses these API values:

- `pq-only`: every parsed recipient is a supported hybrid/PQ recipient.
- `mixed-pq-non-pq`: both hybrid and non-PQ recipient paths exist.
- `non-pq-only`: parsed recipient paths are all non-PQ.
- `unknown`: metadata is missing, legacy, malformed, or unrecognized; do not claim PQ-only.

The current repository scan reads public recipient metadata; it does not unlock each vault to verify the V2 integrity MAC. Therefore the UI must describe these values as **unverified recipient metadata**, not as a cryptographic attestation. The V2 MAC is verified during decryption/unlock. A future design may expose an explicit `integrityVerified` result after successful verification. A recipient's display label is not an authorization source.

## 2. Current dotenv V2 integrity design

The diff-readable `GITM-VAULT-VER=2` format currently uses:

1. A random 32-byte DEK.
2. Per-variable AES-256-GCM encryption.
3. Per-value AAD containing the variable name and a DEK-derived commitment, preventing a ciphertext from being silently reassigned to a different key name.
4. A whole-file HMAC-SHA256 over the version header, wrapped DEK, canonical recipient-spec header, encrypted format header, and ordered variable entries.
5. A dedicated MAC subkey derived with HMAC-SHA256 using a domain-separation label and the wrapped DEK.
6. Strict rejection of plaintext variable values in a V2 encrypted vault.

Do not call the current MAC-key derivation HKDF unless the implementation is changed to use HKDF. The inspected code uses HMAC-SHA256 with a label and wrapped DEK.

The human-readable `GITM-RECIPIENTS` label header is not part of the current whole-file MAC. The canonical `GITM-RECIPIENT-SPECS` header is MAC-covered and is the correct source for recipient-mode classification. However, `InspectRepoEnvFiles` currently performs a scan without unwrapping the DEK and verifying the V2 MAC. Therefore any scan-time recipient labels or mode badges are **unverified header metadata** until a successful decrypt validates the MAC. Display labels must never control access.

## 3. Current opaque GMSV1 envelope

The `GMSV1` envelope:

- creates one random 32-byte content key;
- wraps that key into separate compatible age slots;
- encrypts the payload once with AES-256-GCM; and
- authenticates the envelope magic plus wrapped-key slot header as GCM AAD.

This is separate from the diff-readable per-value V2 dotenv representation.

## 4. Metadata integrity (`V2` vs. Stage 4 `V3`)

The standalone `GITM-VAULT-VER=2` dotenv MAC authenticates the core V2 metadata fields (`version`, wrapped DEK, canonical recipient specs, format header, and encrypted entries). Stage 4 (`LockProjectEnvV3` in `internal/services/vault_governance.go`) adds opt-in workspace-bound **`GITM-VAULT-VER=3`** vaults (`# GITM-META=...`) that cryptographically bind `VaultID`, `WorkspaceID`, `ProjectID`, `Classification`, `SecretVersion`, and `KeyEpoch` alongside enrolled device keys, rejecting version-header downgrades (`V3 -> V2`) fail-closed.

When introducing future hosted or outer-envelope fields:

- include them in a versioned authenticated envelope or signed manifest;
- bind the ciphertext digest and recipient set to the same object/version;
- reject unknown critical fields and unsupported downgrade paths;
- define canonical serialization before signing/MACing;
- provide migration and backward-compatibility rules.

The `age` API does not expose an arbitrary application-defined AAD parameter for its stream format. Use an explicitly designed authenticated outer envelope or a supported AEAD construction; do not describe an unauthenticated sidecar as cryptographically bound.

## 5. Key separation and migration direction

Git SSH keys should authenticate Git transport. GitMultiverse hybrid keys should protect secret data. Future team vault enrollment should create or enroll a GitMultiverse encryption identity per trusted device/user, with:

- device public-key registration and proof of possession;
- recipient envelopes per device/key epoch;
- recovery and root-key rotation;
- explicit classical-compatibility mode where retained;
- migration away from legacy SSH recipient slots where product policy requires PQ-only protection.

A vault is PQ-only only if all usable recipient paths satisfy the selected PQ/hybrid policy.

## 6. Revocation and process execution limits

Removing a recipient blocks future key-envelope distribution and future versions; it cannot erase a plaintext secret previously decrypted or copied. Rotate upstream credentials according to the exposure history and threat model.

`gitm env run` can avoid writing a plaintext `.env` file to disk by default. The child process still receives the variables and can read them. Do not claim zero exposure or that RAM-only execution prevents process-level access.

## 7. Required tests

- PQ-only recipient classification.
- Mixed hybrid + SSH recipient classification.
- Non-PQ-only and unknown/legacy classification.
- Successful unwrap through each intentionally supported recipient slot.
- Tampering with canonical recipient-spec and encrypted-format headers must fail whole-file MAC verification.
- Tampering by deleting, injecting, reordering, or swapping encrypted variable lines must fail.
- Unknown version and downgrade attempts fail closed.
- Slot count and scrypt work limits are enforced.
- UI copy never labels a mixed/classical/unknown vault as PQ-only.

## 8. Claims policy

Allowed wording:

- “Age hybrid recipient encryption is used when all recipients are configured with hybrid recipients.”
- “Legacy SSH recipient compatibility is supported.”
- “A vault with any classical recipient path is not PQ-only.”
- “V2 dotenv files include whole-file integrity authentication.”

Avoid:

- “Every vault is post-quantum” when recipient sets may include classical slots.
- “Revocation deletes all previous copies.”
- “RAM-only execution means no process can read secrets.”
- “Metadata is authenticated” without naming exactly which metadata fields are covered.
