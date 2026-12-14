# GitMultiverse — Build Workflow

Step-by-step commands to build GitMultiverse.

---

## Prerequisites

| Tool | Install | Verify |
|------|---------|--------|
| **Go 1.22+** | https://go.dev/dl/ | `go version` |
| **Node.js 18+** | https://nodejs.org/ | `node -v` |
| **Wails v2** (for desktop) | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` | `wails version` |

---

## Quick Build (Windows)

```powershell
.\scripts\build.ps1
```

**Output:** `bin/GitMultiverse.exe` (professional installer with wizard, Control Panel uninstall)

---

## Manual Build Steps

### Step 1: Build CLI, Server, Interceptor

```powershell
New-Item -ItemType Directory -Path bin -Force
go build -ldflags="-s -w" -o bin/gitm.exe ./cmd/gitm
go build -ldflags="-s -w" -o bin/gitmultiverse-server.exe ./cmd/backend
go build -ldflags="-s -w" -o bin/git-interceptor.exe ./cmd/git-interceptor
```

### Step 2: Build Desktop App (GitMultiverse.exe)

```powershell
New-Item -ItemType Directory -Path cmd/GitMultiverse/bin -Force
Copy-Item bin/gitm.exe, bin/gitmultiverse-server.exe, bin/git-interceptor.exe cmd/GitMultiverse/bin/
go build -ldflags="-s -w -H=windowsgui" -o bin/GitMultiverse.exe ./cmd/GitMultiverse
```

---

## Run All Checks

```powershell
.\scripts\run-all-checks.ps1
```

---

## Project Structure

| Output | Location |
|--------|----------|
| gitm.exe | bin/ |
| gitmultiverse-server.exe | bin/ |
| git-interceptor.exe | bin/ |
| **GitMultiverse.exe** | bin/ (main installer) |
