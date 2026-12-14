# GitMultiverse Production Build Script (Wails v2 Workbench + CLI + Interceptor)
$ErrorActionPreference = "Stop"
$Version = if ($env:VERSION) { $env:VERSION.TrimStart('v') } else { "2.5.8" }
$GitCommit = (git rev-parse --short HEAD 2>$null)
if (-not $GitCommit) { $GitCommit = "dev" }
$BuildDate = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
$LdflagsCLI = "-s -w -X github.com/JahidGittu/Git-Multiverse/internal/cmd.Version=$Version -X github.com/JahidGittu/Git-Multiverse/internal/cmd.Commit=$GitCommit -X github.com/JahidGittu/Git-Multiverse/internal/cmd.BuildDate=$BuildDate"
$LdflagsDesktop = "-s -w -H=windowsgui -X main.appVersion=$Version -X github.com/JahidGittu/Git-Multiverse/internal/cmd.Version=$Version -X github.com/JahidGittu/Git-Multiverse/internal/cmd.Commit=$GitCommit -X github.com/JahidGittu/Git-Multiverse/internal/cmd.BuildDate=$BuildDate"

Write-Host "Starting GitMultiverse v$Version Production Build..." -ForegroundColor Cyan

# 1. Clean and recreate directories
if (Test-Path "bin") { Remove-Item -Recurse -Force "bin" }
New-Item -ItemType Directory "bin" -Force | Out-Null

if (Test-Path "cmd/GitMultiverse/bin") { Remove-Item -Recurse -Force "cmd/GitMultiverse/bin" }
New-Item -ItemType Directory "cmd/GitMultiverse/bin" -Force | Out-Null

# 2. Build Workbench frontend into cmd/GitMultiverse/dist
Write-Host "Building Workbench UI (frontend -> cmd/GitMultiverse/dist)..." -ForegroundColor Yellow
Push-Location "frontend"
if (!(Test-Path "node_modules")) { npm install }
npm run build
if ($LASTEXITCODE -ne 0) { Pop-Location; Write-Error "Frontend build failed"; exit $LASTEXITCODE }
Pop-Location

# 3. Build CLI & Interceptor (skip standalone HTTP server bloat in desktop installer)
Write-Host "Building bin/gitm.exe ..." -ForegroundColor Yellow
go build -ldflags $LdflagsCLI -o "bin/gitm.exe" "./cmd/gitm"
if ($LASTEXITCODE -ne 0) { Write-Error "Build failed for gitm.exe"; exit $LASTEXITCODE }

Write-Host "Building bin/git-interceptor.exe ..." -ForegroundColor Yellow
go build -ldflags "-s -w" -o "bin/git-interceptor.exe" "./cmd/git-interceptor"
if ($LASTEXITCODE -ne 0) { Write-Error "Build failed for git-interceptor.exe"; exit $LASTEXITCODE }

# 4. Stage embedded binaries
Copy-Item "bin/gitm.exe" "cmd/GitMultiverse/bin/gitm.exe" -Force
Copy-Item "bin/git-interceptor.exe" "cmd/GitMultiverse/bin/git-interceptor.exe" -Force

# 5. Generate Resources (Icon and asInvoker Manifest)
Write-Host "Generating Windows resources (icon & manifest)..." -ForegroundColor Yellow
& "$PSScriptRoot/ensure-icon.ps1"
if (-not (Get-Command rsrc -ErrorAction SilentlyContinue)) {
    $env:Path = "$env:USERPROFILE\go\bin;$env:Path"
}
if ((Test-Path "cmd/GitMultiverse/icon.ico") -and (Test-Path "cmd/GitMultiverse/manifest.xml") -and (Get-Command rsrc -ErrorAction SilentlyContinue)) {
    Push-Location "cmd/GitMultiverse"
    if (Test-Path "rsrc.syso") { Remove-Item -Force "rsrc.syso" }
    rsrc -arch amd64 -manifest manifest.xml -ico icon.ico -o rsrc_windows_amd64.syso
    if ($LASTEXITCODE -ne 0) { Pop-Location; Write-Error "rsrc failed"; exit $LASTEXITCODE }
    Pop-Location
    Write-Host "Resources embedded (icon + asInvoker manifest)" -ForegroundColor Green
}

# 6. Build Wails v2 Workbench executable
Write-Host "Building GitMultiverse Desktop App (bin/GitMultiverse.exe)..." -ForegroundColor Green
go build -tags desktop,production -ldflags $LdflagsDesktop -o "bin/GitMultiverse.exe" "./cmd/GitMultiverse"
if ($LASTEXITCODE -ne 0) { Write-Error "Desktop build failed!"; exit $LASTEXITCODE }

# 7. Provide clickable install/uninstall launchers in bin/
Set-Content -Path "bin/Install-GitMultiverse.bat" -Value "@echo off`r`nstart `"`" `"%~dp0GitMultiverse.exe`" --setup" -Encoding Ascii
Set-Content -Path "bin/Uninstall-GitMultiverse.bat" -Value "@echo off`r`nstart `"`" `"%~dp0GitMultiverse.exe`" --uninstall" -Encoding Ascii

Write-Host "Build Complete! Executable: bin/GitMultiverse.exe (Installer: bin/Install-GitMultiverse.bat)" -ForegroundColor Green
