# GitMultiverse CLI installer for Windows
# Usage: irm https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.ps1 | iex

$ErrorActionPreference = "Stop"

$Repo = "JahidGittu/Git-Multiverse"
$InstallDir = "$env:LOCALAPPDATA\GitMultiverse\bin"

Write-Host "GitMultiverse CLI Installer" -ForegroundColor Cyan
Write-Host "===========================" -ForegroundColor Cyan

$Arch = if ([Environment]::Is64BitOperatingSystem) { "amd64" } else { "386" }

$Latest = (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest").tag_name
$Version = $Latest.TrimStart("v")

if (-not $Version) {
    Write-Error "Could not determine latest version"
    exit 1
}

Write-Host "Installing GitMultiverse CLI v$Version..."

$Archive = "gitmultiverse_${Version}_windows_${Arch}.zip"
$Url = "https://github.com/$Repo/releases/download/$Latest/$Archive"
$TmpDir = Join-Path $env:TEMP "gitmultiverse-install"

if (Test-Path $TmpDir) { Remove-Item $TmpDir -Recurse -Force }
New-Item -ItemType Directory -Path $TmpDir | Out-Null

Write-Host "Downloading $Url..."
Invoke-WebRequest -Uri $Url -OutFile "$TmpDir\$Archive"

Write-Host "Extracting..."
Expand-Archive -Path "$TmpDir\$Archive" -DestinationPath $TmpDir -Force

if (-not (Test-Path $InstallDir)) {
    New-Item -ItemType Directory -Path $InstallDir | Out-Null
}

Copy-Item "$TmpDir\gitm.exe" "$InstallDir\gitm.exe" -Force

$CurrentPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($CurrentPath -notlike "*$InstallDir*") {
    [Environment]::SetEnvironmentVariable("Path", "$CurrentPath;$InstallDir", "User")
    Write-Host "Added $InstallDir to PATH" -ForegroundColor Green
}

Remove-Item $TmpDir -Recurse -Force

Write-Host ""
Write-Host "GitMultiverse CLI installed successfully!" -ForegroundColor Green
Write-Host "Restart your terminal, then run: gitm --help"
Write-Host "Run 'gitm doctor' to verify your setup."
