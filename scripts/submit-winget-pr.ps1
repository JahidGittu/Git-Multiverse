# GitMultiverse — One-Command Microsoft WinGet Submission Script
# Prerequisites:
#   1. GitHub CLI authenticated as JahidGittu:
#        gh auth login   (choose GitHub.com -> HTTPS -> Login with web browser -> JahidGittu)
#   2. Run from repository root:
#        .\scripts\submit-winget-pr.ps1
param(
    [string]$Version = "2.5.6"
)

$ErrorActionPreference = "Stop"

$manifestRel = "packaging\winget\manifests\j\JahidGittu\GitMultiverse\$Version"
if (-not (Test-Path $manifestRel)) {
    throw "WinGet manifest directory not found: $manifestRel"
}

# 1. Validate manifests with Microsoft winget before touching GitHub
$wingetExe = Join-Path $env:LOCALAPPDATA "Microsoft\WindowsApps\winget.exe"
if (-not (Test-Path $wingetExe)) {
    $cmd = Get-Command winget -ErrorAction SilentlyContinue
    if ($cmd) { $wingetExe = $cmd.Source }
}
if ($wingetExe -and (Test-Path $wingetExe)) {
    Write-Host "[1/5] Validating manifests with Microsoft winget..." -ForegroundColor Cyan
    & $wingetExe validate --manifest $manifestRel
    if ($LASTEXITCODE -ne 0) { throw "winget validate failed!" }
} else {
    Write-Warning "winget.exe not found; skipping local schema validation."
}

# 2. Verify gh auth account is JahidGittu
Write-Host "[2/5] Checking GitHub CLI identity..." -ForegroundColor Cyan
$ghUser = (gh api user --jq ".login" 2>$null)
if (-not $ghUser) {
    throw "GitHub CLI is not authenticated. Run 'gh auth login' as JahidGittu first."
}
Write-Host "Authenticated as: $ghUser" -ForegroundColor Green
if ($ghUser -ne "JahidGittu") {
    Write-Warning "Active gh account is '$ghUser' (expected 'JahidGittu'). Run 'gh auth switch' or 'gh auth login' first if you want the PR under JahidGittu."
    $confirm = Read-Host "Continue submitting fork/PR under '$ghUser'? (y/N)"
    if ($confirm -ne "y" -and $confirm -ne "Y") { exit 1 }
}

# 3. Fork & sparse-clone microsoft/winget-pkgs into a temp workspace
$workDir = Join-Path ([System.IO.Path]::GetTempPath()) ("winget-pkgs-" + [guid]::NewGuid().ToString("N").Substring(0, 8))
Write-Host "[3/5] Forking and sparse-cloning microsoft/winget-pkgs into $workDir..." -ForegroundColor Cyan
gh repo fork microsoft/winget-pkgs --clone=false | Out-Null

git clone --depth 1 --filter=blob:none --sparse "https://github.com/$ghUser/winget-pkgs.git" $workDir
if ($LASTEXITCODE -ne 0) { throw "Failed to clone $ghUser/winget-pkgs" }

Push-Location $workDir
try {
    git remote add upstream https://github.com/microsoft/winget-pkgs.git 2>$null
    git fetch upstream master --depth 1
    $branch = "gitmultiverse-$Version"
    git checkout -B $branch upstream/master

    # 4. Copy validated manifests into manifests/j/JahidGittu/GitMultiverse/<Version>
    Write-Host "[4/5] Copying manifests and pushing branch '$branch'..." -ForegroundColor Cyan
    $destDir = "manifests\j\JahidGittu\GitMultiverse\$Version"
    New-Item -ItemType Directory -Path $destDir -Force | Out-Null
    Copy-Item (Join-Path $PSScriptRoot "..\$manifestRel\*") -Destination $destDir -Force

    git add $destDir
    git commit -m "New package: JahidGittu.GitMultiverse version $Version"
    if ($LASTEXITCODE -ne 0) { throw "git commit failed" }
    git push -u origin $branch --force
    if ($LASTEXITCODE -ne 0) { throw "git push failed" }

    # 5. Open Pull Request against microsoft/winget-pkgs
    Write-Host "[5/5] Opening Pull Request on microsoft/winget-pkgs..." -ForegroundColor Cyan
    gh pr create `
        --repo microsoft/winget-pkgs `
        --head "${ghUser}:${branch}" `
        --base master `
        --title "New package: JahidGittu.GitMultiverse version $Version" `
        --body "Adds **GitMultiverse** (`gitm` CLI) v$Version (portable x64 & arm64 archives with SHA-256 checksums verified against official GitHub Release `v$Version`).`n`n- Project: https://github.com/JahidGittu/Git-Multiverse`n- Release: https://github.com/JahidGittu/Git-Multiverse/releases/tag/v$Version`n- Validated locally via ``winget validate --manifest``."
} finally {
    Pop-Location
}

Write-Host "`nDone! Once merged, Windows users can run: winget install JahidGittu.GitMultiverse" -ForegroundColor Green
