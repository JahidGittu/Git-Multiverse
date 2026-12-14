# GitMultiverse Open-Core Architecture & Boundary

GitMultiverse follows a clean **Open-Core (MIT Core + Private Enterprise Sync)** boundary so individual developers and teams can audit every local line handling Git keys and credentials while enabling commercial cloud/compliance offerings in private repositories.

## Open Source (This Public Repository — MIT License)

1. **CLI (`cmd/gitm`, `internal/cmd`):** Full offline and multi-account workflow (`gitm use`, `switch`, `rescue`, `credential`, `clone`, `init`, `rule` + `prune`, `pattern`, `fix`, `hook`, `doctor`, `backup`, `update`, `prompt`).
2. **Cross-Platform Desktop App (`cmd/GitMultiverse`, `frontend/`):** Wails v2 IDE workbench for Windows, macOS, and Linux, including multi-drive project scanning, live `ls-remote` push login testing, PAT health checks, GitHub SSH upload, redacted support bundles, and setup/uninstall wizards.
3. **Git Interceptor (`cmd/git-interceptor`) & Detection Engine (`pkg/detection`, `pkg/git`, `internal/services`):** Safe URL parsing, local SQLite vault with DPAPI/AES-256-GCM encryption, `includeIf` profile switching, and pre-commit identity guard.
4. **Hardened Local HTTP Server Reference (`cmd/backend`, `internal/handlers`, `internal/middleware`):** Included and security-hardened (constant-time session tokens, fail-closed auth, strict CORS origin rejection, IDOR ownership checks) for local self-hosted development.

## Closed-Source Commercial Extensions (Separate Private Repository)

Planned paid/enterprise capabilities live outside this public repository in a private repo (`GitMultiverse-Cloud` / Enterprise plugin):

- **End-to-End Encrypted Cloud Vault Sync** across developer workstations and CI runners
- **SSO / SAML / OIDC Team Provisioning** & centralized Git policy enforcement
- **Org-Wide Compliance Dashboards & SLA Support**
