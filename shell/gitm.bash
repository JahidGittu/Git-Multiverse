#!/bin/bash
# GitMultiverse shell prompt integration for Bash
# Source this file in your ~/.bashrc:
#   source /path/to/gitm.bash
# Or:
#   eval "$(gitm prompt --install bash)"

__gitm_prompt() {
  local identity
  identity=$(gitm prompt 2>/dev/null)
  if [ -n "$identity" ]; then
    echo " [$identity]"
  fi
}

# Append to existing PS1
if [[ "$PS1" != *'__gitm_prompt'* ]]; then
  PS1="${PS1}\[\e[36m\]\$(__gitm_prompt)\[\e[0m\] "
fi

# Completion support
_gitm_completions() {
  local cur="${COMP_WORDS[COMP_CWORD]}"
  local cmds="account use switch rescue whoami repo credential rule fix backup restore prompt auth doctor detect scan hook status ssh-key init clone"

  if [ "${COMP_CWORD}" -eq 1 ]; then
    COMPREPLY=($(compgen -W "$cmds" -- "$cur"))
  fi
}
complete -F _gitm_completions gitm
