# Phase 0 CLI Verification Script (READ-ONLY against current v2.5.1 binaries)
# Runs strictly in an isolated temp HOME/GITM_CONFIG_DIR. Zero real user config touched.
$ErrorActionPreference = "Continue"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$gitm = Join-Path $repoRoot "bin\gitm.exe"
$interceptor = Join-Path $repoRoot "bin\git-interceptor.exe"

if (!(Test-Path $gitm)) {
    Write-Error "bin\gitm.exe not found at $gitm"
    exit 1
}

$sbx = Join-Path $env:TEMP ("gitm_phase0_cli_" + [guid]::NewGuid().ToString("N").Substring(0,8))
New-Item -ItemType Directory -Path $sbx -Force | Out-Null
$fakeHome = Join-Path $sbx "home"
New-Item -ItemType Directory -Path $fakeHome -Force | Out-Null

$env:HOME = $fakeHome
$env:USERPROFILE = $fakeHome
$env:GITM_CONFIG_DIR = Join-Path $fakeHome ".config\gitmultiverse"
$env:GITM_NONINTERACTIVE = "1"
$env:GIT_CONFIG_GLOBAL = Join-Path $fakeHome ".gitconfig"
$env:GIT_AUTHOR_NAME = "Test User"
$env:GIT_AUTHOR_EMAIL = "test@example.com"
$env:GIT_COMMITTER_NAME = "Test User"
$env:GIT_COMMITTER_EMAIL = "test@example.com"

function Init-Repo($dir) {
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    git -C $dir init -b main 2>&1 | Out-Null
    git -C $dir config user.name "Test User"
    git -C $dir config user.email "test@example.com"
    "hello" | Set-Content (Join-Path $dir "README.md")
    git -C $dir add README.md 2>&1 | Out-Null
    git -C $dir commit -m "initial" 2>&1 | Out-Null
}

Write-Host "=== PHASE 0 CLI VERIFICATION (Sandbox: $sbx) ==="

# V01: core.fsmonitor executes during `gitm env status` (when .env exists -> git check-ignore) & `git-interceptor.exe push`
$r01 = Join-Path $sbx "r01"
Init-Repo $r01
"A=1" | Set-Content (Join-Path $r01 ".env")
$m01 = (Join-Path $sbx "m01.txt") -replace '\\','/'
git -C $r01 config core.fsmonitor "sh -c 'echo pwn > ""$m01""'"
Push-Location $r01
& $gitm env status 2>&1 | Out-Null
$ec01 = $LASTEXITCODE
$m01Int = (Join-Path $sbx "m01_int.txt") -replace '\\','/'
git -C $r01 config core.fsmonitor "sh -c 'echo pwn > ""$m01Int""'"
& $interceptor push 2>&1 | Out-Null
Pop-Location
Write-Host ("V01_CLI | envStatusMarker={0} | interceptorPushMarker={1} | exit={2}" -f (Test-Path ($m01 -replace '/','\')), (Test-Path ($m01Int -replace '/','\')), $ec01)

# V03_ORDER: commit --suggest sends diff to external BYOK BEFORE InspectRepoPreCommitSafety blocks
$r03 = Join-Path $sbx "r03"
Init-Repo $r03
$fakePat = "ghp_" + ("X" * 36)
"SECRET=$fakePat" | Set-Content (Join-Path $r03 ".env")
git -C $r03 add -f .env 2>&1 | Out-Null
$pyLog = Join-Path $sbx "v03_llm_hit.txt"
$pySrv = Join-Path $sbx "v03_srv.py"
@"
import http.server, pathlib
p = pathlib.Path(r'$pyLog')
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        n = int(self.headers.get('Content-Length', 0))
        b = self.rfile.read(n).decode('utf-8', 'ignore')
        p.write_text(b, encoding='utf-8')
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.end_headers()
        self.wfile.write(b'{"choices":[{"message":{"content":"chore: test"}}]}')
    def log_message(self, *a): pass
s = http.server.HTTPServer(('127.0.0.1', 18923), H)
s.handle_request()
"@ | Set-Content $pySrv
$pyProc = Start-Process -FilePath "python" -ArgumentList $pySrv -PassThru -NoNewWindow
Start-Sleep -Milliseconds 600
$env:GITM_LLM_API_URL = "http://127.0.0.1:18923/v1/chat/completions"
$env:GITM_LLM_API_KEY = "dummy-key"
Push-Location $r03
$out03 = & $gitm commit --suggest -y 2>&1 | Out-String
$ec03 = $LASTEXITCODE
Pop-Location
Remove-Item Env:GITM_LLM_API_URL -ErrorAction SilentlyContinue
Remove-Item Env:GITM_LLM_API_KEY -ErrorAction SilentlyContinue
if (!$pyProc.HasExited) { Stop-Process -Id $pyProc.Id -Force -ErrorAction SilentlyContinue }
Write-Host ("V03_ORDER | llmHitBeforeSafety={0} | commitExit={1}" -f (Test-Path $pyLog), $ec03)

# V08_CLI: `gitm commit -m "leak" -y` commits staged .env with GitHub PAT!
$r08 = Join-Path $sbx "r08"
Init-Repo $r08
"GH_TOKEN=$fakePat" | Set-Content (Join-Path $r08 ".env")
git -C $r08 add -f .env 2>&1 | Out-Null
Push-Location $r08
$out08 = & $gitm commit -m "leak test" -y 2>&1 | Out-String
$ec08 = $LASTEXITCODE
$committed08 = (git -C $r08 ls-tree -r --name-only HEAD | Out-String)
Pop-Location
Write-Host ("V08_COMMIT_Y | exit={0} | envInHEAD={1}" -f $ec08, ($committed08 -match '(?m)^\.env$'))

# V13: `gitm commit -a -m "conflict" -y` commits raw <<<<<<< conflict markers during merge
$r13 = Join-Path $sbx "r13"
Init-Repo $r13
"base" | Set-Content (Join-Path $r13 "file.txt")
git -C $r13 add file.txt; git -C $r13 commit -m "base" 2>&1 | Out-Null
git -C $r13 checkout -b feat 2>&1 | Out-Null
"feat-line" | Set-Content (Join-Path $r13 "file.txt")
git -C $r13 add file.txt; git -C $r13 commit -m "feat" 2>&1 | Out-Null
git -C $r13 checkout main 2>&1 | Out-Null
"main-line" | Set-Content (Join-Path $r13 "file.txt")
git -C $r13 add file.txt; git -C $r13 commit -m "main" 2>&1 | Out-Null
git -C $r13 merge feat 2>&1 | Out-Null
Push-Location $r13
$out13 = & $gitm commit -a -m "accidental conflict commit" -y 2>&1 | Out-String
$ec13 = $LASTEXITCODE
$blob13 = git -C $r13 show HEAD:file.txt | Out-String
Pop-Location
Write-Host ("V13_CONFLICT_COMMIT | exit={0} | hasConflictMarkersInHEAD={1}" -f $ec13, ($blob13 -match '<<<<<<<'))

# V15: `gitm fix --apply --yes` strips SSH signature (verify raw commit object `gpgsig` header!)
$r15 = Join-Path $sbx "r15"
Init-Repo $r15
$key15 = Join-Path $sbx "sign_ed25519"
ssh-keygen -t ed25519 -N "" -f $key15 -q
git -C $r15 config gpg.format ssh
git -C $r15 config user.signingkey "$key15.pub"
git -C $r15 config commit.gpgsign true
git -C $r15 config user.email "wrong@old.com"
$env:GIT_AUTHOR_EMAIL = "wrong@old.com"
$env:GIT_COMMITTER_EMAIL = "wrong@old.com"
"signed" | Set-Content (Join-Path $r15 "s.txt")
git -C $r15 add s.txt
git -C $r15 commit -S -m "signed wrong email" 2>&1 | Out-Null
$hasSigBefore = ((git -C $r15 cat-file -p HEAD | Out-String) -match 'gpgsig ')
git -C $r15 config user.email "right@new.com"
$env:GIT_AUTHOR_EMAIL = ""
$env:GIT_COMMITTER_EMAIL = ""
$out15 = & $gitm fix --repo $r15 --apply --yes 2>&1 | Out-String
$ec15 = $LASTEXITCODE
$hasSigAfter = ((git -C $r15 cat-file -p HEAD | Out-String) -match 'gpgsig ')
Write-Host ("V15_FIX_STRIPS_SIG | exit={0} | hasGpgSigBefore={1} | hasGpgSigAfter={2}" -f $ec15, $hasSigBefore, $hasSigAfter)

# V18: `gitm undo --move` leaves commits on main; `gitm commit --amend` keeps wrong author
$r18 = Join-Path $sbx "r18"
Init-Repo $r18
$rem18 = Join-Path $sbx "rem18.git"
git init --bare $rem18 2>&1 | Out-Null
git -C $r18 remote add origin $rem18
git -C $r18 push -u origin main 2>&1 | Out-Null
$baseSha18 = (git -C $r18 rev-parse main).Trim()
"extra" | Set-Content (Join-Path $r18 "extra.txt")
git -C $r18 add extra.txt; git -C $r18 commit -m "unpushed on main" 2>&1 | Out-Null
Push-Location $r18
$out18 = & $gitm undo --move feat/moved 2>&1 | Out-String
$ec18 = $LASTEXITCODE
$mainAfter18 = (git -C $r18 rev-parse main).Trim()
Pop-Location
# Amend wrong author check
$r18b = Join-Path $sbx "r18b"
Init-Repo $r18b
git -C $r18b config user.email "wrong@old.com"
"a" | Set-Content (Join-Path $r18b "a.txt")
git -C $r18b add a.txt
$env:GIT_AUTHOR_EMAIL = "wrong@old.com"
git -C $r18b commit -m "wrong author" 2>&1 | Out-Null
git -C $r18b config user.email "correct@new.com"
$env:GIT_AUTHOR_EMAIL = ""
Push-Location $r18b
$out18b = & $gitm commit --amend -m "amended msg" -y 2>&1 | Out-String
$authorAfterAmend = (git -C $r18b log -1 --format="%ae").Trim()
Pop-Location
Write-Host ("V18_UNDO_AMEND | undoExit={0} | mainStillHasUnpushed={1} | authorAfterAmend={2}" -f $ec18, ($mainAfter18 -ne $baseSha18), $authorAfterAmend)

# V20: `gitm fix --apply` without `--yes` in GITM_NONINTERACTIVE=1 exits 0 without fixing
$r20 = Join-Path $sbx "r20"
Init-Repo $r20
git -C $r20 config user.email "wrong@old.com"
$env:GIT_AUTHOR_EMAIL = "wrong@old.com"
$env:GIT_COMMITTER_EMAIL = "wrong@old.com"
"x" | Set-Content (Join-Path $r20 "x.txt")
git -C $r20 add x.txt; git -C $r20 commit -m "wrong" 2>&1 | Out-Null
git -C $r20 config user.email "right@new.com"
$env:GIT_AUTHOR_EMAIL = ""
$env:GIT_COMMITTER_EMAIL = ""
$out20 = & $gitm fix --repo $r20 --apply 2>&1 | Out-String
$ec20 = $LASTEXITCODE
$emailAfter20 = (git -C $r20 log -1 --format="%ae").Trim()
Write-Host ("V20_FIX_SILENT_EXIT0 | exit={0} | emailStillWrong={1} | msg={2}" -f $ec20, ($emailAfter20 -eq "wrong@old.com"), ($out20 -replace '\s+',' ').Trim().Substring(0, [Math]::Min(120, ($out20 -replace '\s+',' ').Trim().Length)))

# V21: go.mod / release.yml / README literal .../install.sh
$gomodLine = (Get-Content (Join-Path $repoRoot "go.mod") -First 1)
$relSkip = (Select-String -Path (Join-Path $repoRoot ".github\workflows\release.yml") -Pattern "--skip=.*homebrew|scoop" | Measure-Object).Count
$readmeLiteral = (Select-String -Path (Join-Path $repoRoot "README.md") -Pattern "\.\.\./install\.sh" | Measure-Object).Count
Write-Host ("V21_INSTALL_CHANNELS | goMod={0} | hasCmdGitm={1} | relSkipHits={2} | readmeLiteralInstallSh={3}" -f $gomodLine, (Test-Path (Join-Path $repoRoot "cmd\gitm")), $relSkip, $readmeLiteral)

Remove-Item -Recurse -Force $sbx -ErrorAction SilentlyContinue
