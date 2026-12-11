# GitMultiverse shell prompt integration for PowerShell
# Add this to your $PROFILE:
#   . /path/to/gitm.ps1
# Or:
#   gitm prompt --install powershell | Invoke-Expression

function prompt {
    $identity = $null
    try {
        $identity = & gitm prompt 2>$null
    } catch {}

    $location = $executionContext.SessionState.Path.CurrentLocation
    $base = "PS $location$('>' * ($nestedPromptLevel + 1)) "

    if ($identity) {
        Write-Host -NoNewline $base
        Write-Host -NoNewline -ForegroundColor Cyan "[$identity] "
        return " "
    }
    return $base
}

# Tab completion
Register-ArgumentCompleter -CommandName gitm -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)

    $commands = @(
        'account', 'use', 'switch', 'rescue', 'whoami', 'repo', 'credential',
        'rule', 'fix', 'backup', 'restore', 'prompt', 'auth', 'doctor',
        'detect', 'scan', 'hook', 'status', 'ssh-key', 'init', 'clone'
    )

    $commands | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
