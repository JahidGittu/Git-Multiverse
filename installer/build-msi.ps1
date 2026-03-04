# GitMultiverse MSI Builder (PowerShell) - CI and local
# Usage: .\build-msi.ps1 [version]
#   version: optional, e.g. 1.0.0 (default from GitMultiverse.wxs or 1.0.0)
#   In CI: version is derived from GITHUB_REF_NAME (e.g. v1.0.0 -> 1.0.0)

param([string]$Version = "1.0.0")

$ErrorActionPreference = "Stop"
$InstallerDir = $PSScriptRoot
$ProjectRoot = Split-Path -Parent $InstallerDir
$BinDir = Join-Path $ProjectRoot "bin"

# In CI, get version from tag
if ($env:GITHUB_REF_NAME) {
    $Version = $env:GITHUB_REF_NAME -replace '^v', ''
}

Write-Host "Building GitMultiverse MSI v$Version" -ForegroundColor Cyan

# Check binaries
$required = @("gitm.exe", "gitmultiverse-server.exe", "git-interceptor.exe", "GitMultiverse.exe")
foreach ($f in $required) {
    $p = Join-Path $BinDir $f
    if (-not (Test-Path $p)) {
        Write-Error "Missing: $p - build the project first"
    }
}
Write-Host "All binaries found" -ForegroundColor Green

# Update version in WXS - only match Product Version (not XML declaration, not InstallerVersion)
$wxsPath = Join-Path $InstallerDir "GitMultiverse.wxs"
$content = Get-Content $wxsPath -Raw
$content = $content -creplace '(?<!\w)Version="[\d\.]+"', "Version=`"$Version`""
$utf8NoBom = New-Object System.Text.UTF8Encoding $False
[System.IO.File]::WriteAllText($wxsPath, $content, $utf8NoBom)

# Generate icon/banner (optional)
Set-Location $ProjectRoot
go run scripts/gen_icon.go 2>$null
Set-Location $InstallerDir

# Ensure License.rtf
if (-not (Test-Path "License.rtf")) {
    Set-Content "License.rtf" "{\rtf1\ansi\deff0 {\fonttbl {\f0 Arial;}}\f0\fs20 MIT License - GitMultiverse}"
}

# Find WiX (check PATH, then common install locations)
$candle = Get-Command candle -ErrorAction SilentlyContinue
if (-not $candle) {
    $paths = @(
        "${env:ProgramFiles(x86)}\WiX Toolset v3.14\bin",
        "${env:ProgramFiles(x86)}\WiX Toolset v3.11\bin",
        "${env:ProgramFiles}\WiX Toolset v3.14\bin",
        "${env:ProgramFiles}\WiX Toolset v3.11\bin"
    )
    foreach ($wixPath in $paths) {
        if (Test-Path $wixPath) {
            $env:PATH = "$wixPath;$env:PATH"
            break
        }
    }
}

# Compile
Remove-Item *.wixobj, *.wixpdb -ErrorAction SilentlyContinue
$msiOut = "GitMultiverse-$Version.msi"
Remove-Item $msiOut -ErrorAction SilentlyContinue

Write-Host "Compiling WiX..."
& candle.exe -nologo -arch x64 GitMultiverse.wxs -ext WixUIExtension -ext WixUtilExtension
if ($LASTEXITCODE -ne 0) { exit 1 }

Write-Host "Linking MSI..."
& light.exe -nologo GitMultiverse.wixobj -out $msiOut -ext WixUIExtension -ext WixUtilExtension
if ($LASTEXITCODE -ne 0) { exit 1 }

Write-Host "SUCCESS: $msiOut" -ForegroundColor Green
Write-Output $msiOut
