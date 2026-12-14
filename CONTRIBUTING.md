# Contributing to GitMultiverse

Thank you for considering contributing to **GitMultiverse**!

## Prerequisites

- **Go** `1.24+` (see `go.mod`)
- **Git** `2.25+` (`2.38+` recommended)
- **Node.js** `22+` (only required when editing the Wails Desktop UI in `frontend/`)
- Optional: [`golangci-lint`](https://golangci-lint.run/) for local linting

## Local Setup & Verification

```bash
git clone https://github.com/JahidGittu/Git-Multiverse.git
cd Git-Multiverse

# Build CLI
go build -o gitm ./cmd/gitm

# Run tests (with race detector on macOS/Linux)
go test ./... -count=1

# Run static analysis
go vet ./...
```

On Windows, you can run the full production build (frontend + CLI + Desktop App):

```powershell
.\scripts\build.ps1
go test ./... -count=1
```

See [docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md) for platform-specific details.

## Pull Request Guidelines

1. **Keep PRs focused:** One feature, bug fix, or documentation improvement per pull request.
2. **Write tests for behavioral and security changes:** Never ship crypto, Git plumbing, or credential-helper changes without unit/regression tests.
3. **Zero real secrets or personal paths:** Use synthetic fixtures (`example.com`, `ghp_ExampleFake...`) — never commit real tokens, keys, `.env` files, or personal home paths.
4. **Preserve CLI exit-code and redaction contracts:** See [docs/exit-codes.md](docs/exit-codes.md) and [SECURITY.md](SECURITY.md).
5. **Ensure CI passes cleanly** across Windows, Ubuntu, macOS, and `golangci-lint`.

## Reporting Bugs & Security Issues

- For normal bugs and feature requests, open an issue using the repository templates.
- For security vulnerabilities, **do not** open a public issue — use [GitHub Security Advisories](https://github.com/JahidGittu/Git-Multiverse/security/advisories/new) as described in [SECURITY.md](SECURITY.md).
