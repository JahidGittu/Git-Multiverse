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
    'account:Manage Git accounts'
    'use:Switch active Git identity'
    'rule:Manage directory-based identity rules'
    'fix:Detect and fix wrong-identity commits'
    'backup:Export all accounts and settings'
    'restore:Import accounts from a backup'
    'prompt:Output current identity for shell prompt'
    'auth:Login with OAuth and import accounts'
    'doctor:Check and repair Git configuration'
    'detect:Detect Git accounts on this machine'
    'scan:Scan repositories for identity issues'
    'hook:Manage Git hooks'
    'status:Show current identity status'
  )
  _describe 'command' commands
}
compdef _gitm gitm
