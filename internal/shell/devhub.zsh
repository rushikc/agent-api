# sourced from ~/.zshrc via: [[ -f ~/.devhub/shell/devhub.zsh ]] && source ~/.devhub/shell/devhub.zsh
# No-op unless this pane was created by devhub.

if [[ -z "${DEVHUB_PROJECT:-}" ]]; then
  return 0
fi

devhub_prompt_badge() {
  local color="${DEVHUB_COLOR:-#89B4FA}"
  print -n "%K{${color}}%F{black}%B[${DEVHUB_PROJECT}]%b%f%k "
}

# Starship owns PROMPT; a custom module is printed by `devhub shell install`.
if [[ -n "${STARSHIP_SHELL:-}" ]]; then
  return 0
fi

prompt_devhub() {
  if typeset -f p10k >/dev/null 2>&1; then
    p10k segment -b "${DEVHUB_COLOR:-blue}" -f black -t "[${DEVHUB_PROJECT}]"
  fi
}

if typeset -p POWERLEVEL9K_LEFT_PROMPT_ELEMENTS >/dev/null 2>&1; then
  POWERLEVEL9K_LEFT_PROMPT_ELEMENTS=(devhub anaconda virtualenv prompt_char)
  POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS=()
  return 0
fi

_devhub_precmd() {
  [[ -n "${DEVHUB_PROJECT:-}" ]] || return
  local venv_mod=""
  if [[ -n "${VIRTUAL_ENV_PROMPT:-}" ]]; then
    venv_mod="${VIRTUAL_ENV_PROMPT}"
  elif [[ -n "${VIRTUAL_ENV:-}" ]]; then
    venv_mod="($(basename "${VIRTUAL_ENV}")) "
  fi
  PROMPT="$(devhub_prompt_badge)${CONDA_PROMPT_MODIFIER:-}${venv_mod}%# "
}

autoload -Uz add-zsh-hook
add-zsh-hook precmd _devhub_precmd
