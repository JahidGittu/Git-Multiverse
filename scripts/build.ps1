# GitMultiverse Professional Build Script (simplified, no functions)
$ErrorActionPreference = "Stop"

Write-Host "🚀 Starting GitMultiverse Production Build..." -ForegroundColor Cyan

# 1. Clean and recreate directories
if (Test-Path "bin") { Remove-Item -Recurse -Force "bin" }
New-Item -ItemType Directory "bin" -Force | Out-Null

if (Test-Path "cmd/GitMultiverse/bin") { Remove-Item -Recurse -Force "cmd/GitMultiverse/bin" }
New-Item -ItemType Directory "cmd/GitMultiverse/bin" -Force | Out-Null

# 2. Build CLI
Write-Host "📦 Building bin/gitm.exe ..." -ForegroundColor Yellow
go build -o "bin/gitm.exe" "./cmd/cli"
if ($LASTEXITCODE -ne 0) { Write-Error "❌ Build failed for gitm.exe"; exit $LASTEXITCODE }

# 3. Build Backend
Write-Host "📦 Building bin/gitmultiverse-server.exe ..." -ForegroundColor Yellow
go build -o "bin/gitmultiverse-server.exe" "./cmd/backend"
if ($LASTEXITCODE -ne 0) { Write-Error "❌ Build failed for gitmultiverse-server.exe"; exit $LASTEXITCODE }

# 4. Build Interceptor
Write-Host "📦 Building bin/git-interceptor.exe ..." -ForegroundColor Yellow
go build -o "bin/git-interceptor.exe" "./cmd/git-interceptor"
if ($LASTEXITCODE -ne 0) { Write-Error "❌ Build failed for git-interceptor.exe"; exit $LASTEXITCODE }

# 5. Prepare Embedding
Write-Host "📂 Preparing professional embedding..." -ForegroundColor Yellow
Copy-Item "bin/gitm.exe" "cmd/GitMultiverse/bin/gitm.exe" -Force
Copy-Item "bin/gitmultiverse-server.exe" "cmd/GitMultiverse/bin/gitmultiverse-server.exe" -Force
Copy-Item "bin/git-interceptor.exe" "cmd/GitMultiverse/bin/git-interceptor.exe" -Force

# 6. Generate Resources (Icon and Manifest)
Write-Host "🎨 Generating Windows resources (icon & manifest)..." -ForegroundColor Yellow
& "$PSScriptRoot/ensure-icon.ps1"
go install github.com/akavel/rsrc@latest
$env:Path = "$env:USERPROFILE\go\bin;$env:Path"
if ((Test-Path "cmd/GitMultiverse/icon.ico") -and (Test-Path "cmd/GitMultiverse/manifest.xml")) {
    Push-Location "cmd/GitMultiverse"
    rsrc -manifest manifest.xml -ico icon.ico -o rsrc.syso
    Pop-Location
    Write-Host "✅ Resources embedded (icon + manifest)" -ForegroundColor Green
} else {
    Write-Host "⚠️  icon.ico or manifest.xml missing. Skipping resource generation." -ForegroundColor DarkYellow
}

# 7. Build Professional Unified Installer (GUI subsystem, no console window)
Write-Host "💎 Building Professional Unified Installer (bin/GitMultiverse.exe)..." -ForegroundColor Green
go build -ldflags "-H=windowsgui" -o "bin/GitMultiverse.exe" "./cmd/GitMultiverse"
if ($LASTEXITCODE -ne 0) { Write-Error "❌ Final build failed!"; exit $LASTEXITCODE }

Write-Host "✅ Build Complete! Your professional executable is at: bin/GitMultiverse.exe" -ForegroundColor Green
