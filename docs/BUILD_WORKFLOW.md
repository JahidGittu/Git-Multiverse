# GitMultiverse — Complete Build Workflow

Step-by-step commands to build everything locally, from source to final MSI.

---

## Prerequisites Checklist

| Tool | Install | Verify |
|------|---------|--------|
| **Go 1.22+** | https://go.dev/dl/ | `go version` |
| **Node.js 18+** | https://nodejs.org/ | `node -v` |
| **WiX v3.11+** | `choco install wixtoolset` or https://wixtoolset.org/releases/ | `candle` in PATH |
| **Wails v2** (for desktop) | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` | `wails version` |

---

## Full Build Workflow (Windows PowerShell)

### Step 1: Clone & Enter Project

```powershell
cd c:\Users\USAMA\Desktop
git clone https://github.com/JahidGittu/Git-Multiverse.git
cd GitMultiverse
```

### Step 2: Restore Dependencies

```powershell
go mod download
go mod tidy
```

### Step 3: Build CLI, Server, Interceptor

```powershell
New-Item -ItemType Directory -Path bin -Force
go build -ldflags="-s -w" -o bin/gitm.exe ./cmd/cli
go build -ldflags="-s -w" -o bin/gitmultiverse-server.exe ./cmd/backend
go build -ldflags="-s -w" -o bin/git-interceptor.exe ./cmd/git-interceptor
```

**Output:** `bin/gitm.exe`, `bin/gitmultiverse-server.exe`, `bin/git-interceptor.exe`

### Step 4: Build Desktop App (Optional)

```powershell
# Build frontend
cd frontend
npm install
npm run build
cd ..

# Copy binaries for embed
New-Item -ItemType Directory -Path cmd/GitMultiverse/bin -Force
Copy-Item bin/gitm.exe, bin/gitmultiverse-server.exe, bin/git-interceptor.exe cmd/GitMultiverse/bin/

# Build desktop app
go build -ldflags="-s -w -H=windowsgui" -o bin/GitMultiverse.exe ./cmd/GitMultiverse
```

**Output:** `bin/GitMultiverse.exe`

### Step 5: Build MSI Installer

```powershell
.\installer\build-msi.ps1 1.0.0
```

**Output:** `installer/GitMultiverse-1.0.0.msi`

---

## Quick Build (All Binaries, No MSI)

```powershell
# One-liner for CLI + Server + Interceptor
go build -o bin/gitm.exe ./cmd/cli; go build -o bin/gitmultiverse-server.exe ./cmd/backend; go build -o bin/git-interceptor.exe ./cmd/git-interceptor
```

---

## Run All Checks (Tests + Build + Lint)

```powershell
.\scripts\run-all-checks.ps1
```

Runs: `go vet`, `go test`, build CLI/server/interceptor, build desktop (if Wails installed), lint (if golangci-lint installed), CLI smoke test.

---

## Makefile (Git Bash / WSL)

```bash
make build         # CLI + server + interceptor
make cli           # Only gitm
make server        # Only gitmultiverse-server
make interceptor   # Only git-interceptor
make test          # Run tests
make wails-build   # Desktop app (needs npm + wails)
make docker        # Build Docker image
```

---

## Release Build (GoReleaser)

For creating a full release (all platforms, Homebrew, Scoop, packages):

```bash
# Local (requires goreleaser + TAP_GITHUB_TOKEN)
goreleaser release --clean

# Or push a tag to trigger GitHub Actions
git tag v1.0.1
git push origin v1.0.1
```

---

## Summary: Build Order

```
1. go mod tidy
2. Build CLI, server, interceptor → bin/
3. (Optional) Build frontend → frontend/dist/
4. (Optional) Copy exe to cmd/GitMultiverse/bin/
5. (Optional) Build desktop → bin/GitMultiverse.exe
6. (Optional) Run installer/build-msi.ps1 → installer/GitMultiverse-X.Y.Z.msi
```

---

## What Gets Built Where

| Artifact | Location | Command |
|----------|----------|---------|
| gitm.exe | bin/ | `go build -o bin/gitm.exe ./cmd/cli` |
| gitmultiverse-server.exe | bin/ | `go build -o bin/gitmultiverse-server.exe ./cmd/backend` |
| git-interceptor.exe | bin/ | `go build -o bin/git-interceptor.exe ./cmd/git-interceptor` |
| GitMultiverse.exe | bin/ | `go build -o bin/GitMultiverse.exe ./cmd/GitMultiverse` |
| GitMultiverse-1.0.0.msi | installer/ | `.\installer\build-msi.ps1 1.0.0` |
