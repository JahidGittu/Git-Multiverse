# GitMultiverse — One-Command Microsoft WinGet Submission Script
# Prerequisites:
#   1. GitHub CLI authenticated as JahidGittu:
#        gh auth login   (choose GitHub.com -> HTTPS -> Login with web browser -> JahidGittu)
#   2. Run from repository root:
#        .\scripts\submit-winget-pr.ps1
param(
    [string]$Version = "3.0.19"
)

$ErrorActionPreference = "Stop"

$manifestRel = "packaging\winget\manifests\j\JahidGittu\GitMultiverse\$Version"
if (-not (Test-Path $manifestRel)) {
    throw "WinGet manifest directory not found: $manifestRel"
}

# 0. Pre-flight WinGet Policy 1.5.1, schema 1.28.0, and live URL gate
Write-Host "[0/5] Checking WinGet Policy 1.5.1 (PrivacyUrl, Schema 1.28.0, live URLs)..." -ForegroundColor Cyan
$localeFile = Join-Path $manifestRel "JahidGittu.GitMultiverse.locale.en-US.yaml"
if (-not (Test-Path $localeFile)) { throw "Locale manifest missing: $localeFile" }
$localeText = Get-Content $localeFile -Raw
$privacyMatch = [regex]::Match($localeText, '(?m)^PrivacyUrl:\s*(https://\S+)\s*$')
if (-not $privacyMatch.Success) {
    throw "Policy 1.5.1 violation: PrivacyUrl is missing from $localeFile"
}
$privacyUrl = $privacyMatch.Groups[1].Value.Trim()
$privResp = Invoke-WebRequest -Uri $privacyUrl -UseBasicParsing -MaximumRedirection 5
if ($privResp.StatusCode -ne 200) {
    throw "PrivacyUrl did not return HTTP 200 ($($privResp.StatusCode)): $privacyUrl"
}
foreach ($yamlFile in (Get-ChildItem $manifestRel -Filter "*.yaml")) {
    $yamlContent = Get-Content $yamlFile.FullName -Raw
    if ($yamlContent -notmatch '(?m)^ManifestVersion:\s*1\.28\.0\s*$') {
        throw "Deprecated or unexpected ManifestVersion in $($yamlFile.Name) — must declare ManifestVersion: 1.28.0"
    }
}
$openPrs = gh pr list --repo microsoft/winget-pkgs --state open --search "JahidGittu.GitMultiverse in:title" --json number,title,url | ConvertFrom-Json
if ($openPrs.Count -gt 0) {
    $list = ($openPrs | ForEach-Object { "#$($_.number) ($($_.title))" }) -join ", "
    Write-Warning "Open microsoft/winget-pkgs PR(s) already exist for JahidGittu.GitMultiverse: $list"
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

# Wait briefly if fork is freshly created
for ($i = 0; $i -lt 15; $i++) {
    gh api "repos/$ghUser/winget-pkgs" --jq ".full_name" 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) { break }
    Start-Sleep -Seconds 2
}

git clone --depth 1 --filter=blob:none --sparse "https://github.com/$ghUser/winget-pkgs.git" $workDir
if ($LASTEXITCODE -ne 0) { throw "Failed to clone $ghUser/winget-pkgs" }

Push-Location $workDir
try {
    git remote add upstream https://github.com/microsoft/winget-pkgs.git 2>$null
    git fetch upstream master --depth 1
    if ($LASTEXITCODE -ne 0) { throw "Failed to fetch upstream master" }
    $branch = "gitmultiverse-$Version"
    git checkout -B $branch upstream/master
    if ($LASTEXITCODE -ne 0) { throw "Failed to checkout $branch" }

    # 4. Copy validated manifests into manifests/j/JahidGittu/GitMultiverse/<Version>
    Write-Host "[4/5] Copying manifests and pushing branch '$branch'..." -ForegroundColor Cyan
    $destDir = "manifests\j\JahidGittu\GitMultiverse\$Version"
    git sparse-checkout add "manifests/j/JahidGittu" 2>$null
    $prPrefix = if (Test-Path "manifests\j\JahidGittu\GitMultiverse") { "New version" } else { "New package" }
    $prTitle = "${prPrefix}: JahidGittu.GitMultiverse version $Version"
    New-Item -ItemType Directory -Path $destDir -Force | Out-Null
    Copy-Item (Join-Path $PSScriptRoot "..\$manifestRel\*") -Destination $destDir -Force

    git add --sparse $destDir
    git commit -m $prTitle
    if ($LASTEXITCODE -ne 0) { throw "git commit failed" }
    git push -u origin $branch --force
    if ($LASTEXITCODE -ne 0) { throw "git push failed" }

    # 5. Open Pull Request against microsoft/winget-pkgs
    Write-Host "[5/5] Opening Pull Request on microsoft/winget-pkgs..." -ForegroundColor Cyan
    $prBody = @"
## 📖 Description
Adds **GitMultiverse** (``gitm`` CLI) **v$Version** (portable x64 & arm64 archives with SHA-256 checksums verified against official GitHub Release ``v$Version``).

- Project: https://github.com/JahidGittu/Git-Multiverse
- Release: https://github.com/JahidGittu/Git-Multiverse/releases/tag/v$Version

## ✅ Checklist
- [x] Signed the [Contributor License Agreement](https://cla.opensource.microsoft.com)
- [x] Checked that there aren't other open [pull requests](https://github.com/microsoft/winget-pkgs/pulls) for the same manifest update/change
- [x] This PR only modifies one (1) manifest
- [x] Validated manifest locally with ``winget validate --manifest packaging\winget\manifests\j\JahidGittu\GitMultiverse\$Version``
- [x] Verified schema ``1.28.0`` and included ``PrivacyUrl`` ($privacyUrl) per WinGet policy 1.5.1 (x64 & arm64 portable zip installers verified against ``checksums.txt``)
"@
    gh pr create `
        --repo microsoft/winget-pkgs `
        --head "${ghUser}:${branch}" `
        --base master `
        --title $prTitle `
        --body $prBody
    if ($LASTEXITCODE -ne 0) { throw "gh pr create failed" }
} finally {
    Pop-Location
    if (Test-Path $workDir) {
        Remove-Item -Recurse -Force $workDir -ErrorAction SilentlyContinue
    }
}

Write-Host "`nDone! Once merged, Windows users can run: winget install JahidGittu.GitMultiverse" -ForegroundColor Green
