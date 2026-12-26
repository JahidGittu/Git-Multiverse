# GitMultiverse — Build Workflow

Step-by-step commands to build GitMultiverse.

---

## Prerequisites

| Tool | Install | Verify |
|------|---------|--------|
| **Go 1.26+** | https://go.dev/dl/ | `go version` |
| **Node.js 22+** (only for Desktop UI) | https://nodejs.org/ | `node -v` |
| **Wails v2** (optional for `wails dev`) | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` | `wails version` |

---

## Quick Build (Windows)

```powershell
.\scripts\build.ps1
```

**Output:** `bin/GitMultiverse.exe`, `bin/gitm.exe`, `bin/git-interceptor.exe`, and `bin/Install-GitMultiverse.bat`

---

## Manual Build Steps

### Step 1: Build Frontend UI, CLI & Interceptor

```powershell
Push-Location frontend
npm ci
npm run build
Pop-Location

New-Item -ItemType Directory -Path bin -Force
go build -ldflags="-s -w" -o bin/gitm.exe ./cmd/gitm
go build -ldflags="-s -w" -o bin/git-interceptor.exe ./cmd/git-interceptor
```

### Step 2: Build Desktop App (`GitMultiverse.exe`)

```powershell
New-Item -ItemType Directory -Path cmd/GitMultiverse/bin -Force
Copy-Item bin/gitm.exe, bin/git-interceptor.exe cmd/GitMultiverse/bin/ -Force
go build -tags desktop,production -ldflags="-s -w -H=windowsgui" -o bin/GitMultiverse.exe ./cmd/GitMultiverse
```

---

## Run All Checks

```powershell
go vet ./...
go test -p 1 -count=1 ./...
```

---

## Output Binaries

| Output | Location |
|--------|----------|
| gitm.exe | `bin/` |
| git-interceptor.exe | `bin/` |
| **GitMultiverse.exe** | `bin/` |
