#!/bin/zsh
# GitMultiverse shell prompt integration for Zsh / Oh-My-Zsh
# Source this file in your ~/.zshrc:
#   source /path/to/gitm.zsh
# Or:
#   eval "$(gitm prompt --install zsh)"

__gitm_prompt() {
  local identity
  identity=$(gitm prompt 2>/dev/null)
  if [[ -n "$identity" ]]; then
    echo " %F{cyan}[$identity]%f"
  fi
}

setopt PROMPT_SUBST
RPROMPT='$(__gitm_prompt)'

# Completion support
_gitm() {
  local -a commands
  commands=(
    'account:Manage Git accounts and credential vault'
    'use:Switch active Git identity'
    'switch:Alias for use'
    'rescue:Diagnose and fix Git 403 and identity conflicts'
    'whoami:Show effective commit author and transport auth'
    'repo:Repository recovery helpers (fix-identity, move-up)'
    'credential:Scoped Git credential helper'
    'ssh-key:Manage SSH keys'
    'rule:Manage directory-based includeIf identity rules'
    'fix:Detect and fix wrong-identity commits'
    'backup:Export all accounts and settings'
    'restore:Import accounts from a backup'
    'prompt:Output current identity for shell prompt'
    'auth:Login with OAuth / Device Flow / PAT'
    'doctor:Check and repair Git configuration'
    'detect:Detect Git account for a remote URL'
    'scan:Scan repositories for identity issues'
    'hook:Manage Git hooks'
    'status:Show current identity status'
    'init:Initialize repo with bound identity'
    'clone:Smart clone with auto-detected account'
  )
  _describe 'command' commands
}
compdef _gitm gitm
