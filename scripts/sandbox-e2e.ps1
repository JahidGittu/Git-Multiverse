# GitMultiverse - Full-Feature Isolated Sandbox E2E Verification Suite
# Exercises all core CLI, Git, Vault, Checkpoint, Hook, Scan, Rescue, and .gmshelf workflows
# inside a disposable TEMP sandbox without touching real user repos, ~/.gitconfig, or credentials.
#
# Usage:
#   .\scripts\sandbox-e2e.ps1
#   .\scripts\sandbox-e2e.ps1 -SkipBuild
#   .\scripts\sandbox-e2e.ps1 -SkipBuild -KeepSandbox
#   .\scripts\sandbox-e2e.ps1 -KeepSandbox -LaunchGUI

param(
    [switch]$SkipBuild,
    [switch]$KeepSandbox,
    [switch]$LaunchGUI
)

$ErrorActionPreference = "Continue"
$pass = 0
$fail = 0
$total = 0

function Test-SandboxStep {
    param([string]$Name, [scriptblock]$Block)
    $script:total++
    Write-Host ("[{0,2}] {1} ... " -f $script:total, $Name) -ForegroundColor Yellow -NoNewline
    $prevEAP = $ErrorActionPreference
    try {
        $ErrorActionPreference = "Stop"
        $global:LASTEXITCODE = 0
        & $Block
        if ($LASTEXITCODE -and $LASTEXITCODE -ne 0) {
            throw "command exited with code $LASTEXITCODE"
        }
        Write-Host "PASS" -ForegroundColor Green
        $script:pass++
    } catch {
        Write-Host "FAIL: $_" -ForegroundColor Red
        $script:fail++
    } finally {
        $ErrorActionPreference = $prevEAP
    }
}

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot

$sandboxId = [Guid]::NewGuid().ToString("N").Substring(0, 8)
$sandboxRoot = Join-Path ([System.IO.Path]::GetTempPath()) "gitm-sandbox-$sandboxId"
$sandboxHome = Join-Path $sandboxRoot "home"
$sandboxWork = Join-Path $sandboxHome "Workspace"
$sandboxRemotes = Join-Path $sandboxRoot "remotes"
$sandboxExport = Join-Path $sandboxRoot "exports"

$savedEnv = @{
    HOME                = $env:HOME
    USERPROFILE         = $env:USERPROFILE
    APPDATA             = $env:APPDATA
    LOCALAPPDATA        = $env:LOCALAPPDATA
    XDG_CONFIG_HOME     = $env:XDG_CONFIG_HOME
    GITM_CONFIG_DIR     = $env:GITM_CONFIG_DIR
    GITM_UI_STATE_FILE  = $env:GITM_UI_STATE_FILE
    GIT_CONFIG_GLOBAL   = $env:GIT_CONFIG_GLOBAL
    GIT_CONFIG_NOSYSTEM = $env:GIT_CONFIG_NOSYSTEM
    GITM_NONINTERACTIVE = $env:GITM_NONINTERACTIVE
    GITM_SSH_PASSPHRASE = $env:GITM_SSH_PASSPHRASE
}

try {
    New-Item -ItemType Directory -Path $sandboxHome, $sandboxWork, $sandboxRemotes, $sandboxExport, `
        (Join-Path $sandboxHome "AppData\Roaming"), `
        (Join-Path $sandboxHome "AppData\Local"), `
        (Join-Path $sandboxHome ".config\gitmultiverse"), `
        (Join-Path $sandboxHome ".ssh") -Force | Out-Null

    Set-Content -Path (Join-Path $sandboxHome ".gitconfig") -Value "[user]`n`tname = Sandbox Fallback`n`temail = fallback@sandbox.invalid`n" -Encoding UTF8

    $env:HOME = $sandboxHome
    $env:USERPROFILE = $sandboxHome
    $env:APPDATA = Join-Path $sandboxHome "AppData\Roaming"
    $env:LOCALAPPDATA = Join-Path $sandboxHome "AppData\Local"
    $env:XDG_CONFIG_HOME = Join-Path $sandboxHome ".config"
    $env:GITM_CONFIG_DIR = Join-Path $sandboxHome ".config\gitmultiverse"
    $env:GITM_UI_STATE_FILE = Join-Path $sandboxHome ".config\gitmultiverse\workbench_state.json"
    $env:GIT_CONFIG_GLOBAL = Join-Path $sandboxHome ".gitconfig"
    $env:GIT_CONFIG_NOSYSTEM = "1"
    $env:GITM_NONINTERACTIVE = "1"
    $env:GITM_SSH_PASSPHRASE = ""

    Write-Host "`n=== GitMultiverse Full Sandbox E2E Suite ===" -ForegroundColor Cyan
    Write-Host "Sandbox root: $sandboxRoot`n" -ForegroundColor DarkGray

    if (-not $SkipBuild) {
        Test-SandboxStep "Build gitm.exe & git-interceptor.exe" {
            & go build -o (Join-Path $repoRoot "bin\gitm.exe") ./cmd/gitm 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "gitm build failed" }
            & go build -o (Join-Path $repoRoot "bin\git-interceptor.exe") ./cmd/git-interceptor 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "git-interceptor build failed" }
        }
    }

    $gitm = Join-Path $repoRoot "bin\gitm.exe"
    if (!(Test-Path $gitm)) {
        throw "gitm.exe not found at $gitm (run without -SkipBuild)"
    }

    # 1. Accounts & Rules
    Test-SandboxStep "Create 2 isolated accounts (sbx-work, sbx-personal)" {
        & $gitm account add --name sbx-work --display-name "Sandbox Worker" --email "worker@sbx-company.test" --username "sbx-worker" --provider github --token "demo_sbx_work_token_12345" 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "add sbx-work failed" }
        & $gitm account add --name sbx-personal --display-name "Sandbox Dev" --email "dev@sbx-personal.test" --username "sbx-dev" --provider github --default --token "demo_sbx_pers_token_12345" 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "add sbx-personal failed" }
        $acctOut = (& $gitm account list 2>&1) | Out-String
        if ($acctOut -notmatch "sbx-work" -or $acctOut -notmatch "sbx-personal") {
            throw "missing accounts in list output"
        }
    }

    $workDir = Join-Path $sandboxWork "client-projects"
    $personalDir = Join-Path $sandboxWork "personal-apps"
    $plainNoiseDir = Join-Path $sandboxWork "RandomNotesFolder"
    $brokenStubDir = Join-Path $sandboxWork "BrokenStubRepo"
    New-Item -ItemType Directory -Path $workDir, $personalDir, $plainNoiseDir, (Join-Path $brokenStubDir ".git") -Force | Out-Null
    Set-Content -Path (Join-Path $plainNoiseDir "todo.txt") -Value "not a git repo" -Encoding UTF8
    Set-Content -Path (Join-Path $brokenStubDir ".git\README.txt") -Value "incomplete .git stub" -Encoding UTF8

    Test-SandboxStep "Add directory includeIf rule & verify rule list" {
        & $gitm rule add --dir $workDir --account sbx-work 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "rule add failed" }
        $rOut = (& $gitm rule list 2>&1) | Out-String
        if ($rOut -notmatch "sbx-work") { throw "rule missing from rule list" }
    }

    # 2. Initialize real repo with bound identity + bare remote
    $clientRepo = Join-Path $workDir "api-service"
    $bareRemote = Join-Path $sandboxRemotes "api-service.git"
    New-Item -ItemType Directory -Path $clientRepo, $bareRemote -Force | Out-Null
    & git init --bare $bareRemote 2>&1 | Out-Null

    Test-SandboxStep "gitm init binds account + branch cleanly" {
        & $gitm init $clientRepo --account sbx-work --remote $bareRemote --branch main --yes 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "gitm init failed" }
        $cfgEmail = (& git -C $clientRepo config --local user.email 2>&1) | Out-String
        if ($cfgEmail.Trim() -ne "worker@sbx-company.test") {
            throw "expected local user.email worker@sbx-company.test, got '$cfgEmail'"
        }
    }

    # 3. Strict .git-Only Scan Containment
    Test-SandboxStep "Strict .git-only scan rejects plain/broken folders" {
        $scanOut = (& $gitm scan $sandboxWork 2>&1) | Out-String
        if ($scanOut -notmatch "api-service") { throw "valid .git repo api-service missing from scan" }
        if ($scanOut -match "RandomNotesFolder") { throw "non-.git folder RandomNotesFolder leaked into scan!" }
        if ($scanOut -match "BrokenStubRepo") { throw "broken .git stub leaked into scan!" }
    }

    # 4. Wrong-Email Commit Detection & Fix + Heuristic Suggest
    Test-SandboxStep "Wrong-author detection & gitm fix --apply rewrite" {
        Push-Location $clientRepo
        try {
            Set-Content -Path "server.go" -Value "package main`nfunc main() {}`n" -Encoding UTF8
            & git add .gitignore server.go 2>&1 | Out-Null
            & git -c user.name="Wrong Person" -c user.email="wrong@personal.invalid" commit -m "init server" 2>&1 | Out-Null
            $scanPre = (& $gitm fix --repo $clientRepo 2>&1) | Out-String
            if ($LASTEXITCODE -ne 0) { throw "gitm fix dry inspection failed: $scanPre" }
            & $gitm fix --apply --yes --repo $clientRepo 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "gitm fix --apply failed" }
            $fixedAuthor = (& git -C $clientRepo log -1 --format="%ae" 2>&1) | Out-String
            if ($fixedAuthor.Trim() -ne "worker@sbx-company.test") {
                throw "expected rewritten author worker@sbx-company.test, got '$fixedAuthor'"
            }
        } finally { Pop-Location }
    }

    # 5. Pre-commit hook enforcement + Heuristic commit suggest
    Test-SandboxStep "gitm hook install + gitm commit --suggest" {
        Push-Location $clientRepo
        try {
            & $gitm hook install --repo $clientRepo 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "hook install failed" }
            Set-Content -Path "handler.go" -Value "package main`nfunc Handle() {}`n" -Encoding UTF8
            & git add handler.go 2>&1 | Out-Null
            & $gitm commit --suggest --yes 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "gitm commit --suggest failed" }
            $lastSubject = (& git log -1 --format="%s" 2>&1) | Out-String
            if ([string]::IsNullOrWhiteSpace($lastSubject)) { throw "empty commit subject after --suggest" }
        } finally { Pop-Location }
    }

    # 6. .env Encrypted Vault + RAM-Only Execution + Rotate + Seal/Open
    Test-SandboxStep "gitm env lock, json mask, run (RAM-only), rotate & unlock" {
        Push-Location $clientRepo
        try {
            Set-Content -Path ".env" -Value "DB_SECRET=sbx_super_secret_987`nAPI_MODE=sandbox`n" -Encoding UTF8
            & $gitm env lock .env 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "env lock failed" }
            $vaultBody = Get-Content ".env.gitm" -Raw
            if ($vaultBody -match "sbx_super_secret_987") { throw "plaintext leaked into .env.gitm!" }

            $maskJson = (& $gitm env --json 2>&1) | Out-String
            if ($maskJson -match "sbx_super_secret_987") { throw "env --json exposed plaintext secret!" }

            # Delete plaintext .env -> verify RAM-only injection via gitm env run
            Remove-Item ".env" -Force
            $ramVal = (& $gitm env run -- cmd /c "echo %DB_SECRET%" 2>&1 | Out-String).Trim()
            if ($LASTEXITCODE -ne 0) { throw "env run failed: $ramVal" }
            if ($ramVal -ne "sbx_super_secret_987") { throw "RAM injection mismatch: '$ramVal'" }
            if (Test-Path ".env") { throw "plain .env materialized unexpectedly!" }

            & $gitm env rotate .env.gitm 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "env rotate failed" }
            & $gitm env unlock .env.gitm --force 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "env unlock failed" }
            $restoredEnv = Get-Content ".env" -Raw
            if ($restoredEnv -notmatch "sbx_super_secret_987") { throw "restored .env missing secret" }
        } finally { Pop-Location }
    }

    if (Get-Command ssh-keygen -ErrorAction SilentlyContinue) {
        Test-SandboxStep "gitm env seal & open using sandboxed ssh-ed25519 key" {
            $sshKey = Join-Path $sandboxHome ".ssh\id_ed25519"
            $env:GITM_SSH_PASSPHRASE = "Sbx!KeyPass99"
            & cmd /c "ssh-keygen -q -t ed25519 -N Sbx!KeyPass99 -f `"$sshKey`"" 2>&1 | Out-Null
            if (!(Test-Path "$sshKey.pub")) { throw "ssh-keygen failed to generate $sshKey.pub" }
            $pubKey = (Get-Content "$sshKey.pub" -Raw).Trim()
            Push-Location $clientRepo
            try {
                $sealedPath = Join-Path $sandboxExport "team.env.sealed"
                & $gitm env seal .env --to $pubKey --yes -o $sealedPath 2>&1 | Out-Null
                if ($LASTEXITCODE -ne 0) { throw "env seal failed" }
                $opened = (& $gitm env open $sealedPath 2>&1) | Out-String
                if ($LASTEXITCODE -ne 0 -or $opened -notmatch "sbx_super_secret_987") {
                    throw "env open decryption failed: $opened"
                }
            } finally {
                Pop-Location
                $env:GITM_SSH_PASSPHRASE = ""
            }
        }
    }

    # 7. Pre-AI Safety Checkpoints
    Test-SandboxStep "gitm checkpoint save, list & non-destructive restore" {
        Push-Location $clientRepo
        try {
            Set-Content -Path "handler.go" -Value "package main`nfunc Handle() { /* v1 safe */ }`n" -Encoding UTF8
            & $gitm checkpoint save "before refactor" 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "checkpoint save failed" }
            Set-Content -Path "handler.go" -Value "package main`n// BROKEN BY AI EDIT\n" -Encoding UTF8
            $listOut = (& $gitm checkpoint list 2>&1) | Out-String
            if ($listOut -notmatch "before refactor") { throw "checkpoint missing from list" }
            & $gitm checkpoint restore --yes 2>&1 | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "checkpoint restore failed" }
            $reverted = Get-Content "handler.go" -Raw
            if ($reverted -notmatch "v1 safe") { throw "handler.go not restored to checkpoint!" }
        } finally { Pop-Location }
    }

    # 8. .gmshelf Cross-Laptop Encrypted Bundle & Strict Target Guard
    $shelfFile = Join-Path $sandboxExport "api-service.gmshelf"
    $laptopBRepo = Join-Path $sandboxRoot "laptopB\api-service"
    Test-SandboxStep "gitm shelf export/import (commits + .env pocket) & non-.git guard" {
        Set-Content -Path (Join-Path $clientRepo "uncommitted_note.txt") -Value "laptop-a wip" -Encoding UTF8
        & $gitm shelf export $clientRepo --passphrase "Sbx!Pass123" --include-env --out $shelfFile 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0 -or !(Test-Path $shelfFile)) { throw "shelf export failed" }

        # Refuse importing over non-empty plain folder without .git
        & $gitm shelf import $shelfFile $plainNoiseDir --passphrase "Sbx!Pass123" --apply 2>&1 | Out-Null
        if ($LASTEXITCODE -eq 0) { throw "security error: shelf import should refuse populated non-.git folder!" }
        $global:LASTEXITCODE = 0

        # Dry-run default previews without modifying target folder
        & $gitm shelf import $shelfFile $laptopBRepo --passphrase "Sbx!Pass123" 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "shelf import dry-run preview failed" }
        if (Test-Path (Join-Path $laptopBRepo ".git\HEAD")) { throw "dry-run unexpectedly extracted .git!" }

        & $gitm shelf import $shelfFile $laptopBRepo --passphrase "Sbx!Pass123" --apply 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "shelf import to clean target failed" }
        if (!(Test-Path (Join-Path $laptopBRepo ".git\HEAD"))) { throw "target .git missing after import" }
        if (!(Test-Path (Join-Path $laptopBRepo "uncommitted_note.txt"))) { throw "working tree delta missing after import" }
        $impEnv = Get-Content (Join-Path $laptopBRepo ".env") -Raw
        if ($impEnv -notmatch "sbx_super_secret_987") { throw "encrypted .env pocket missing after import" }
    }

    # 9. Encrypted Backup / Restore & Diagnostics
    $bkFile = Join-Path $sandboxExport "vault.backup.json"
    Test-SandboxStep "gitm backup/restore & gitm doctor + status + rescue" {
        & $gitm backup --output $bkFile --password "Backup!Pass1" --include-keys 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0 -or !(Test-Path $bkFile)) { throw "backup failed" }
        & $gitm restore --input $bkFile --password "Backup!Pass1" --force 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "restore failed" }
        & $gitm doctor 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "doctor failed" }
        $rJson = (& $gitm rescue --path $clientRepo --error "returned error: 403" --json 2>&1) | Out-String
        if ($LASTEXITCODE -ne 0 -or $rJson -notmatch "repoPath") { throw "rescue json inspection failed" }
    }

    # Optional: Launch Desktop App pointed directly at the populated sandbox!
    if ($LaunchGUI) {
        $deskExe = Join-Path $repoRoot "bin\GitMultiverse.exe"
        if (Test-Path $deskExe) {
            Write-Host "`nLaunching GitMultiverse.exe inside isolated sandbox ($sandboxHome)..." -ForegroundColor Cyan
            $guiStateJson = @{
                windowWidth  = 1240
                windowHeight = 800
                maximized    = $false
                zoomLevel    = 1.0
                theme        = "dark"
                explorerOpen = $true
                outputOpen   = $false
                activeTab    = "overview"
                scanRoots    = @($sandboxWork)
            } | ConvertTo-Json
            Set-Content -Path $env:GITM_UI_STATE_FILE -Value $guiStateJson -Encoding UTF8
            Start-Process -FilePath $deskExe -ArgumentList "--gui" | Out-Null
        } else {
            Write-Host "WARN: $deskExe not built; run .\scripts\build.ps1 first to launch sandbox GUI." -ForegroundColor Yellow
        }
    }

    Write-Host "`n=== Sandbox Results: $pass/$total passed" -NoNewline
    if ($fail -gt 0) {
        Write-Host ", $fail failed ===" -ForegroundColor Red
    } else {
        Write-Host " ===" -ForegroundColor Green
    }
} finally {
    foreach ($k in $savedEnv.Keys) {
        if ($null -eq $savedEnv[$k] -or $savedEnv[$k] -eq "") {
            Remove-Item "Env:$k" -ErrorAction SilentlyContinue
        } else {
            Set-Item "Env:$k" $savedEnv[$k]
        }
    }
    if (-not $KeepSandbox -and -not $LaunchGUI) {
        Remove-Item -Path $sandboxRoot -Recurse -Force -ErrorAction SilentlyContinue
    } else {
        Write-Host "Sandbox preserved at: $sandboxRoot" -ForegroundColor DarkGray
    }
    Pop-Location
}

exit $fail
