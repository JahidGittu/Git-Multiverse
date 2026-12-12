# GitMultiverse - Run All Local Checks (Windows)
# Run from project root:  .\scripts\run-all-checks.ps1
# Or:  cd c:\Users\USAMA\Desktop\GitMultiverse; .\scripts\run-all-checks.ps1

$ErrorActionPreference = "Stop"
$ProjectRoot = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
Set-Location $ProjectRoot

Write-Host ""
Write-Host "=== GitMultiverse Local Checks ===" -ForegroundColor Cyan
Write-Host ""

$Failed = 0

# 1. Go vet
Write-Host "[1/6] go vet ./..." -ForegroundColor Yellow
try {
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet exited $LASTEXITCODE" }
    Write-Host "  PASS" -ForegroundColor Green
} catch {
    Write-Host "  FAIL ($_)" -ForegroundColor Red
    $Failed++
}

# 2. Go test (core packages - installer/ui need Windows build first)
Write-Host "[2/6] go test ./..." -ForegroundColor Yellow
try {
    go test ./internal/... ./pkg/... -v -count=1 2>&1 | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "Tests failed" }
    Write-Host "  PASS" -ForegroundColor Green
} catch {
    Write-Host "  FAIL" -ForegroundColor Red
    $Failed++
}

# 3. Build CLI (required before full test on Windows)
Write-Host "[3/6] Build CLI, Server, Interceptor..." -ForegroundColor Yellow
try {
    New-Item -ItemType Directory -Path bin -Force | Out-Null
    go build -o bin/gitm.exe ./cmd/cli
    if ($LASTEXITCODE -ne 0) { throw "gitm build failed ($LASTEXITCODE)" }
    go build -o bin/gitmultiverse-server.exe ./cmd/backend
    if ($LASTEXITCODE -ne 0) { throw "server build failed ($LASTEXITCODE)" }
    go build -o bin/git-interceptor.exe ./cmd/git-interceptor
    if ($LASTEXITCODE -ne 0) { throw "interceptor build failed ($LASTEXITCODE)" }
    Write-Host "  PASS" -ForegroundColor Green
} catch {
    Write-Host "  FAIL ($_)" -ForegroundColor Red
    $Failed++
}

# 4. Build Windows GUI (Wails v2 WebView2 Desktop App)
Write-Host "[4/6] Build Windows desktop app..." -ForegroundColor Yellow
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
try {
    Push-Location frontend
    try {
        if (!(Test-Path "node_modules")) { cmd /c "npm install >nul 2>&1" }
        cmd /c "npm run build >nul 2>&1"
        if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
    } finally {
        Pop-Location
    }

    New-Item -ItemType Directory -Path cmd/GitMultiverse/bin -Force | Out-Null
    Copy-Item bin/gitm.exe cmd/GitMultiverse/bin/ -Force
    Copy-Item bin/gitmultiverse-server.exe cmd/GitMultiverse/bin/ -Force
    Copy-Item bin/git-interceptor.exe cmd/GitMultiverse/bin/ -Force
    go build -tags desktop,production -ldflags "-s -w -H=windowsgui" -o bin/GitMultiverse.exe ./cmd/GitMultiverse 2>&1 | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "Build failed" }
    Write-Host "  PASS" -ForegroundColor Green
} catch {
    Write-Host "  FAIL ($_)" -ForegroundColor Red
    $Failed++
} finally {
    $ErrorActionPreference = $prevEAP
}

# 5. Lint (optional - needs golangci-lint)
Write-Host "[5/6] golangci-lint..." -ForegroundColor Yellow
try {
    $lintCmd = Get-Command golangci-lint -ErrorAction SilentlyContinue
    if ($lintCmd) {
        golangci-lint run --build-tags "" ./cmd/cli/... ./cmd/backend/... ./cmd/git-interceptor/... ./internal/... ./pkg/...
        Write-Host "  PASS" -ForegroundColor Green
    } else {
        Write-Host "  SKIP (install: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest)" -ForegroundColor Gray
    }
} catch {
    Write-Host "  FAIL" -ForegroundColor Red
    $Failed++
}

# 6. Run CLI smoke test
Write-Host "[6/6] CLI smoke test (gitm --help)..." -ForegroundColor Yellow
try {
    $out = & ./bin/gitm.exe --help 2>&1
    if ($LASTEXITCODE -eq 0) { Write-Host "  PASS" -ForegroundColor Green } else { throw "CLI failed" }
} catch {
    Write-Host "  FAIL" -ForegroundColor Red
    $Failed++
}

Write-Host ""
if ($Failed -eq 0) {
    Write-Host "=== All checks passed ===" -ForegroundColor Green
} else {
    Write-Host "=== $Failed check(s) failed ===" -ForegroundColor Red
}
Write-Host ""

exit $Failed
