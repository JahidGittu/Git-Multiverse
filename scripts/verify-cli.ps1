# GitMultiverse - End-to-End CLI Integration Test
# Builds the CLI from source and exercises every command.
# Run from project root:  .\scripts\verify-cli.ps1

param(
    [switch]$SkipBuild
)

$ErrorActionPreference = "Continue"
$pass = 0
$fail = 0
$total = 0

function Test-Step {
    param([string]$Name, [scriptblock]$Block)
    $script:total++
    Write-Host "[$script:total] $Name ..." -ForegroundColor Yellow -NoNewline
    try {
        & $Block
        if ($LASTEXITCODE -and $LASTEXITCODE -ne 0) { throw "exit code $LASTEXITCODE" }
        Write-Host " PASS" -ForegroundColor Green
        $script:pass++
    } catch {
        Write-Host " FAIL: $_" -ForegroundColor Red
        $script:fail++
    }
}

Write-Host "`n=== GitMultiverse End-to-End CLI Tests ===" -ForegroundColor Cyan
Write-Host ""

# --- Build ---
if (-not $SkipBuild) {
    Test-Step "Build gitm.exe" {
        go build -o bin/gitm.exe ./cmd/gitm 2>&1 | Out-Null
        if (!(Test-Path "bin/gitm.exe")) { throw "binary not created" }
    }
}

$gitm = ".\bin\gitm.exe"
if (!(Test-Path $gitm)) {
    Write-Host "ERROR: $gitm not found. Build first or use -SkipBuild if already built." -ForegroundColor Red
    exit 1
}

$prevConfigDir = $env:GITM_CONFIG_DIR
$isolatedConfigDir = Join-Path $env:TEMP ("gitmultiverse-cli-e2e-" + [guid]::NewGuid().ToString("N").Substring(0, 8))
New-Item -ItemType Directory -Path $isolatedConfigDir -Force | Out-Null
$env:GITM_CONFIG_DIR = $isolatedConfigDir
try {

# --- Help & version ---
Test-Step "gitm --help" { & $gitm --help 2>&1 | Out-Null }
Test-Step "gitm --version" {
    $v = & $gitm --version 2>&1
    if ($v -notmatch "gitm") { throw "unexpected output: $v" }
}

# --- Account lifecycle ---
Test-Step "gitm account add (test-e2e)" {
    & $gitm account add --name test-e2e --email "e2e@test.local" --username e2euser --provider github 2>&1 | Out-Null
}
Test-Step "gitm account list (contains test-e2e)" {
    $out = (& $gitm account list 2>&1) | Out-String
    if ($out -notmatch "test-e2e") { throw "test-e2e account not found in list" }
}

# --- Status ---
Test-Step "gitm status" { & $gitm status 2>&1 | Out-Null }

# --- Detect ---
Test-Step "gitm detect (sample URL)" {
    & $gitm detect "https://github.com/user/repo.git" 2>&1 | Out-Null
}

# --- Doctor ---
Test-Step "gitm doctor" { & $gitm doctor 2>&1 | Out-Null }

# --- Rule lifecycle ---
Test-Step "gitm rule add" {
    $testDir = Join-Path $env:TEMP "gitmultiverse-e2e-rule"
    New-Item -ItemType Directory -Path $testDir -Force | Out-Null
    & $gitm rule add --dir $testDir --account test-e2e 2>&1 | Out-Null
}
Test-Step "gitm rule list" {
    $out = (& $gitm rule list 2>&1) | Out-String
    if ($out -notmatch "gitmultiverse-e2e-rule|test-e2e") { throw "rule not found in list" }
}
Test-Step "gitm rule prune --dry-run" { & $gitm rule prune --dry-run 2>&1 | Out-Null }
Test-Step "gitm rule remove" {
    $testDir = Join-Path $env:TEMP "gitmultiverse-e2e-rule"
    & $gitm rule remove --dir $testDir 2>&1 | Out-Null
}
Test-Step "gitm pattern --help" { & $gitm pattern --help 2>&1 | Out-Null }
Test-Step "gitm update --help" { & $gitm update --help 2>&1 | Out-Null }

# --- Backup & Restore ---
$backupFile = Join-Path $env:TEMP "gitmultiverse-e2e-backup.enc"
Test-Step "gitm backup" {
    & $gitm backup --include-keys --password "E2eVerifyPassword!2027" --output $backupFile 2>&1 | Out-Null
    if (!(Test-Path $backupFile)) { throw "backup file not created" }
}
Test-Step "gitm restore" {
    & $gitm restore --input $backupFile --password "E2eVerifyPassword!2027" --force 2>&1 | Out-Null
}

# --- Rescue & Whoami & Credential ---
Test-Step "gitm rescue --help" { & $gitm rescue --help 2>&1 | Out-Null }
Test-Step "gitm whoami" { & $gitm whoami 2>&1 | Out-Null }
Test-Step "gitm repo --help" { & $gitm repo --help 2>&1 | Out-Null }
Test-Step "gitm credential --help" { & $gitm credential --help 2>&1 | Out-Null }

# --- Prompt ---
Test-Step "gitm prompt" { & $gitm prompt 2>&1 | Out-Null }
Test-Step "gitm prompt --install bash" { & $gitm prompt --install bash 2>&1 | Out-Null }

# --- SSH Key ---
Test-Step "gitm ssh-key --help" { & $gitm ssh-key --help 2>&1 | Out-Null }

# --- Scan ---
Test-Step "gitm scan --help" { & $gitm scan --help 2>&1 | Out-Null }

# --- Fix ---
Test-Step "gitm fix --help" { & $gitm fix --help 2>&1 | Out-Null }

# --- Auth ---
Test-Step "gitm auth --help" { & $gitm auth --help 2>&1 | Out-Null }

# --- Everyday Verbs ---
Test-Step "gitm init --help" { & $gitm init --help 2>&1 | Out-Null }
Test-Step "gitm commit --help" { & $gitm commit --help 2>&1 | Out-Null }
Test-Step "gitm push --help" { & $gitm push --help 2>&1 | Out-Null }
Test-Step "gitm sync --help" { & $gitm sync --help 2>&1 | Out-Null }
Test-Step "gitm undo --help" { & $gitm undo --help 2>&1 | Out-Null }
Test-Step "gitm gui --help" { & $gitm gui --help 2>&1 | Out-Null }

# --- Use ---
Test-Step "gitm use --help" { & $gitm use --help 2>&1 | Out-Null }

# --- Hook ---
Test-Step "gitm hook --help" { & $gitm hook --help 2>&1 | Out-Null }

# --- Install ---
Test-Step "gitm install --help" { & $gitm install --help 2>&1 | Out-Null }

# --- Remove-user ---
Test-Step "gitm remove-user --help" { & $gitm remove-user --help 2>&1 | Out-Null }

# --- Cleanup e2e data ---
Test-Step "gitm account delete (test-e2e)" {
    & $gitm account delete test-e2e --force 2>&1 | Out-Null
}
Remove-Item -Force -ErrorAction SilentlyContinue $backupFile
$testDir = Join-Path $env:TEMP "gitmultiverse-e2e-rule"
Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $testDir
} finally {
    if ($null -eq $prevConfigDir -or $prevConfigDir -eq "") {
        Remove-Item Env:GITM_CONFIG_DIR -ErrorAction SilentlyContinue
    } else {
        $env:GITM_CONFIG_DIR = $prevConfigDir
    }
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $isolatedConfigDir
}

# --- Summary ---
Write-Host ""
Write-Host "=== Results: $pass/$total passed" -NoNewline
if ($fail -gt 0) {
    Write-Host ", $fail failed ===" -ForegroundColor Red
} else {
    Write-Host " ===" -ForegroundColor Green
}
Write-Host ""

exit $fail
