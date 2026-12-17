# GitMultiverse Open-Core Architecture & Boundary

GitMultiverse follows a clean **Open-Core (MIT Core + Private Enterprise Sync)** boundary so individual developers and teams can audit every local line handling Git keys and credentials while enabling commercial cloud/compliance offerings in private repositories.

## Open Source (This Public Repository — MIT License, `v3.0.0` Local-First)

1. **CLI (`cmd/gitm`, `internal/cmd`):** Full offline and multi-account workflow (`gitm use`, `switch`, `rescue`, `credential`, `clone`, `init`, `rule`, `env`, `checkpoint`, `shelf`, `workspace`, `agent`, `pattern`, `fix`, `hook`, `doctor`, `backup`, `update`, `prompt`).
2. **Cross-Platform Desktop App (`cmd/GitMultiverse`, `frontend/`):** Wails v2 workbench for Windows, macOS, and Linux, including multi-drive project scanning, local Workspace governance views, live `ls-remote` push verification, encrypted `.env` inspection, `.gmshelf` sync controls, redacted support bundles, and setup/uninstall wizards.
3. **Git Interceptor (`cmd/git-interceptor`) & Domain Services (`pkg/detection`, `pkg/git`, `internal/services`):** Safe URL parsing, OS keystore / DPAPI master key protection, local SQLite store, `includeIf` profile switching, `.env.gitm` V2/V3 vaults, pre-AI checkpoints, and pre-commit secret/identity guardrails.
4. **Hardened Local HTTP Server Reference (`cmd/backend`, `internal/handlers`, `internal/middleware`):** Included and security-hardened (constant-time session tokens, fail-closed auth, strict CORS origin rejection, IDOR ownership checks) for local self-hosted development.

## Closed-Source Commercial Extensions (`Status: PLANNED — Not Implemented in v3.0.0`)

Planned future Stage 6 / commercial capabilities live outside this public repository and are **not shipped or implemented** in `v3.0.0`:

- **Hosted Control Plane & End-to-End Encrypted Cloud Vault Relay** across workstations and CI runners
- **SSO / SAML / OIDC Team Provisioning** & server-side centralized policy/revocation enforcement
- **Org-Wide Compliance Dashboards & SLA Support**
