# GitMultiverse CLI installer for Windows
# Usage: irm https://raw.githubusercontent.com/JahidGittu/Git-Multiverse/main/install.ps1 | iex

$ErrorActionPreference = "Stop"

$Repo = "JahidGittu/Git-Multiverse"
$InstallDir = "$env:LOCALAPPDATA\GitMultiverse\bin"

Write-Host "GitMultiverse CLI Installer" -ForegroundColor Cyan
Write-Host "===========================" -ForegroundColor Cyan

$Arch = if ([Environment]::Is64BitOperatingSystem) { "amd64" } else { "386" }
try {
    $osArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
    if ($osArch -eq [System.Runtime.InteropServices.Architecture]::Arm64) {
        $Arch = "arm64"
    }
} catch {
}

$Latest = (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest").tag_name
$Version = $Latest.TrimStart("v")

if (-not $Version) {
    Write-Error "Could not determine latest version"
    exit 1
}

Write-Host "Installing GitMultiverse CLI v$Version..."

$Archive = "GitMultiverse-Windows-${Arch}-${Version}.zip"
$Url = "https://github.com/$Repo/releases/download/$Latest/$Archive"
$ChecksumsUrl = "https://github.com/$Repo/releases/download/$Latest/checksums.txt"
$TmpDir = Join-Path $env:TEMP ("gitmultiverse-install-" + [guid]::NewGuid().ToString("N"))

New-Item -ItemType Directory -Path $TmpDir | Out-Null
try {
    Write-Host "Downloading $Url..."
    Invoke-WebRequest -Uri $Url -OutFile "$TmpDir\$Archive"
    Write-Host "Verifying SHA-256 checksum..."
    Invoke-WebRequest -Uri $ChecksumsUrl -OutFile "$TmpDir\checksums.txt"

    $Expected = ""
    foreach ($line in Get-Content "$TmpDir\checksums.txt") {
        $parts = ($line.Trim() -split '\s+')
        if ($parts.Length -ge 2 -and ([System.IO.Path]::GetFileName($parts[1]) -eq $Archive)) {
            $Expected = $parts[0].ToLowerInvariant()
            break
        }
    }
    if (-not $Expected) {
        throw "Checksum entry for $Archive missing in checksums.txt — aborting unsafe install."
    }
    $Actual = (Get-FileHash "$TmpDir\$Archive" -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($Actual -ne $Expected) {
        throw "SHA-256 verification failed! Expected $Expected, got $Actual"
    }

    Write-Host "Extracting..."
    Expand-Archive -Path "$TmpDir\$Archive" -DestinationPath $TmpDir -Force

    if (-not (Test-Path $InstallDir)) {
        New-Item -ItemType Directory -Path $InstallDir | Out-Null
    }

    Copy-Item "$TmpDir\gitm.exe" "$InstallDir\gitm.exe" -Force

    $CurrentPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $Segments = @()
    if ($CurrentPath) {
        $Segments = $CurrentPath -split ';' | Where-Object { $_ -and $_.Trim() -ne '' }
    }
    $NormalizedTarget = $InstallDir.TrimEnd('\').ToLowerInvariant()
    $HasEntry = $Segments | Where-Object { $_.Trim().TrimEnd('\').ToLowerInvariant() -eq $NormalizedTarget }
    if (-not $HasEntry) {
        $NewPath = (@($InstallDir) + $Segments) -join ';'
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
        Write-Host "Added $InstallDir to PATH" -ForegroundColor Green
    }

    Write-Host ""
    Write-Host "GitMultiverse CLI installed cleanly (SHA-256 verified)!" -ForegroundColor Green
    Write-Host "Restart your terminal, then run: gitm --help"
    Write-Host "Run 'gitm doctor' to verify your setup."
} finally {
    if (Test-Path $TmpDir) {
        Remove-Item $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
