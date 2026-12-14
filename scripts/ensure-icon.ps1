# Ensure multi-size brand icon.ico and icon.png exist for rsrc & Wails builds.
$iconPath = Join-Path $PSScriptRoot "..\cmd\GitMultiverse\icon.ico"
$pngPath = Join-Path $PSScriptRoot "..\cmd\GitMultiverse\icon.png"
if ((Test-Path $iconPath) -and (Test-Path $pngPath)) { return }

Write-Host "Regenerating GitMultiverse brand icons via scripts/gen_icon.go..." -ForegroundColor Cyan
go run (Join-Path $PSScriptRoot "gen_icon.go")
if ($LASTEXITCODE -ne 0) {
    Write-Error "Failed to generate brand icons via scripts/gen_icon.go"
    exit $LASTEXITCODE
}
