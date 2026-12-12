# GitMultiverse - Wails v2 Workbench Build Script
$ErrorActionPreference = "Stop"

Write-Host "=== GitMultiverse Wails v2 Workbench Build ===" -ForegroundColor Cyan

# Step 1: Ensure app icon exists
Write-Host "[1/6] Checking app icon..." -ForegroundColor Yellow
if (!(Test-Path "cmd/GitMultiverse/icon.ico")) {
    Push-Location scripts
    go run gen_icon.go
    Pop-Location
}

# Step 2: Build Workbench UI into cmd/GitMultiverse/dist
Write-Host "[2/6] Building Workbench React UI..." -ForegroundColor Yellow
Push-Location frontend
if (!(Test-Path "node_modules")) { npm install }
npm run build
if ($LASTEXITCODE -ne 0) { Pop-Location; throw "Frontend build failed" }
Pop-Location

# Step 3: Build CLI, Server, Interceptor
Write-Host "[3/6] Building CLI, server & interceptor..." -ForegroundColor Yellow
New-Item -ItemType Directory -Path bin -Force | Out-Null
go build -ldflags "-s -w" -o bin/gitm.exe ./cmd/cli
if ($LASTEXITCODE -ne 0) { throw "gitm build failed" }
go build -ldflags "-s -w" -o bin/gitmultiverse-server.exe ./cmd/backend
if ($LASTEXITCODE -ne 0) { throw "server build failed" }
go build -ldflags "-s -w" -o bin/git-interceptor.exe ./cmd/git-interceptor
if ($LASTEXITCODE -ne 0) { throw "interceptor build failed" }

# Step 4: Stage embedded binaries
Write-Host "[4/6] Staging embedded binaries..." -ForegroundColor Yellow
$embedDir = "cmd/GitMultiverse/bin"
New-Item -ItemType Directory -Path $embedDir -Force | Out-Null
Copy-Item "bin/gitm.exe" "$embedDir/gitm.exe" -Force
Copy-Item "bin/gitmultiverse-server.exe" "$embedDir/gitmultiverse-server.exe" -Force
Copy-Item "bin/git-interceptor.exe" "$embedDir/git-interceptor.exe" -Force

# Step 5: Embed Windows resources
Write-Host "[5/6] Embedding Windows manifest & icon..." -ForegroundColor Yellow
$env:Path = "$env:USERPROFILE\go\bin;$env:Path"
if (Get-Command rsrc -ErrorAction SilentlyContinue) {
    Push-Location cmd/GitMultiverse
    if (Test-Path "rsrc.syso") { Remove-Item -Force "rsrc.syso" }
    rsrc -arch amd64 -manifest manifest.xml -ico icon.ico -o rsrc_windows_amd64.syso
    if ($LASTEXITCODE -ne 0) { Pop-Location; throw "rsrc failed" }
    Pop-Location
}

# Step 6: Build Wails v2 application natively via Go
Write-Host "[6/6] Building Wails v2 desktop binary..." -ForegroundColor Yellow
go build -tags desktop,production -ldflags "-s -w -H=windowsgui -X main.appVersion=2.2.0 -X github.com/gitmultiverse/gitmultiverse/internal/cmd.Version=2.2.0" -o bin/GitMultiverse.exe ./cmd/GitMultiverse
if ($LASTEXITCODE -ne 0) { throw "Wails desktop build failed" }

Write-Host "Build Complete: bin/GitMultiverse.exe" -ForegroundColor Green
