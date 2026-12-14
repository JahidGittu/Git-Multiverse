# Run All Checks Locally (Development)

Run the same checks as CI before pushing. Use these on **Windows (PowerShell)**.

---

## Quick: All-in-One Script

```powershell
cd c:\Users\USAMA\Desktop\GitMultiverse
.\scripts\run-all-checks.ps1
```

Runs: `go vet` → `go test` → Build CLI/Server/Interceptor → Build desktop app → Lint (if installed) → CLI smoke test.

---

## Individual Commands

### 1. Go vet
```powershell
go vet ./...
```

### 2. Go test
```powershell
go test ./internal/... ./pkg/... -v -count=1
```

### 3. Build CLI, Server, Interceptor
```powershell
go build -o bin/gitm.exe ./cmd/gitm
go build -o bin/gitmultiverse-server.exe ./cmd/backend
go build -o bin/git-interceptor.exe ./cmd/git-interceptor
```

### 4. Build Windows Desktop App (requires Wails)
```powershell
# Copy binaries for embed
New-Item -ItemType Directory -Path cmd/GitMultiverse/bin -Force
Copy-Item bin/gitm.exe, bin/gitmultiverse-server.exe, bin/git-interceptor.exe cmd/GitMultiverse/bin/

# Build desktop app
go build ./cmd/GitMultiverse
```

### 5. Lint (optional – install golangci-lint first)
```powershell
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
golangci-lint run --build-tags "" ./cmd/gitm/... ./cmd/backend/... ./cmd/git-interceptor/... ./internal/... ./pkg/...
```

### 6. Run CLI
```powershell
.\bin\gitm.exe --help
.\bin\gitm.exe status
```

### 7. Run Backend API Server
```powershell
.\bin\gitmultiverse-server.exe
# Then open http://localhost:8080 (or port in config)
```

### 8. Run Desktop App (dev mode)
```powershell
# Requires Wails
wails dev
```

### 9. Build Frontend (for desktop app)
```powershell
cd frontend
npm install
npm run build
cd ..
```

---

## Makefile (Git Bash / WSL)

If you have Make and Bash:

```bash
make test        # Run tests
make build       # Build CLI, server, interceptor
make wails-build # Build desktop app (needs npm + wails)
make e2e         # E2E CLI tests (bash)
```

---

## E2E Tests (Bash/WSL)

The E2E script requires Bash:

```bash
bash scripts/test-e2e.sh
```

Or in Git Bash on Windows: `bash scripts/test-e2e.sh`
