# Design Note R2 — `.env.gitm` Vault Cryptography Hardening (`v2.5.2`)

> [!NOTE]
> **Status: DECIDED & IMPLEMENTED in `v2.5.2` (Option a — `GITM-VAULT-VER=2`).**

## 1. Vulnerabilities Fixed (Verified in Phase 0 `V04`)
1. **Silent PQ HNDL Downgrade:** `LockEnvFile` (`env_vault.go:984-988`) automatically appends classical `~/.ssh/*.pub` keys alongside the post-quantum `age1pq1...` key, wrapping the exact same DEK so a future quantum adversary harvesting git history breaks the classical slot.
2. **No Whole-File Authentication / Plaintext Injection:** `decryptVaultValue` returns any non-`ENC[...]` line unchanged with exit `0`, letting an attacker with repo write access inject `NODE_OPTIONS=--require=...` or `LD_PRELOAD=...`, reorder/delete lines, or downgrade encrypted keys to plaintext.
3. **Key Commitment & Slot DoS:** Multi-slot raw AES-256-GCM lacks key commitment across recipients, and `unwrapDEKWithAge` loops over unbounded `|`-delimited slots (allowing scrypt CPU DoS).

## 2. Option Analysis

| Criterion | Option (a): Hardened Diff-Readable Per-Value Format (`GITM-VAULT-VER=2`) | Option (b): Single Whole-File `age` Ciphertext (`age.Encrypt` + plaintext metadata header) |
| :--- | :--- | :--- |
| **Git diff readability** | **Preserved** — PR reviewers see exact key names added/removed/changed without decrypting | **Lost** — every 1-key change produces an opaque whole-file binary/armored diff |
| **Custom crypto surface** | Moderate — adds canonical HMAC-SHA256 whole-file MAC (`# GITM-MAC=`) derived via HKDF from DEK + key-commitment tag | **Minimal** — delegates 100% of AEAD, chunking, and framing to `filippo.io/age` |
| **Merge conflicts in Git** | Clean per-line merges for separate keys | Every concurrent edit conflicts across the entire file |
| **Security properties** | Identical when MAC covers `(version, recipients, wrappedDEK, canonical sorted/ordered key=ENC[...])` + strict parser rejecting plaintext values | Strong by construction (single authenticated `age` stream) |

## 3. Recommendation
- **Recommended: Option (a) (`GITM-VAULT-VER=2`)** for `.env.gitm`, **and Option (b) (standard `age` armor)** for non-dotenv files (`.tfvars`, `.json`, `.yaml`, binaries — already aligned with `gitm env seal` and `R9`!).
- **Mandatory invariants for EITHER option:**
  1. Post-quantum `age1pq1...` ONLY by default; classical SSH recipients require explicit `--allow-classical` + warning.
  2. Whole-file authentication (HMAC-SHA256 using HKDF-derived `macKey` over header + recipients + every key/ciphertext line, plus key-commitment `KDF(DEK, "commit")` bound into AAD).
  3. `decryptVaultValue` **strictly rejects** any unencrypted variable line (non-`ENC[...]`).
  4. Cap DEK slots (`maxSlots = 16`, max `1` scrypt slot, max scrypt work factor `20`).
  5. `gitm env run` refuses dangerous execution-hijacking variables (`LD_PRELOAD`, `LD_LIBRARY_PATH`, `DYLD_*`, `NODE_OPTIONS`, `PYTHONPATH`, `PATH`) unless `--allow-dangerous` is passed.

**Awaiting approval:** Confirm **Option (a)** (diff-readable `GITM-VAULT-VER=2` + whole-file MAC) or **Option (b)** (opaque whole-file `age`) to implement `R2`.
