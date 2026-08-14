#!/usr/bin/env bash
# Source this file to install AgentVault's existing toolchains and keep the
# freshly built CLIs on PATH in the current shell.

if [[ -n "${BASH_VERSION:-}" ]]; then
  if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    echo "setup.sh must be sourced so it can update this shell's PATH." >&2
    echo "Run: source ./scripts/setup.sh" >&2
    exit 2
  fi
  AGENTVAULT_SETUP_SOURCE="${BASH_SOURCE[0]}"
elif [[ -n "${ZSH_VERSION:-}" ]]; then
  if [[ "${ZSH_EVAL_CONTEXT:-}" != *:file ]]; then
    echo "setup.sh must be sourced so it can update this shell's PATH." >&2
    echo "Run: source ./scripts/setup.sh" >&2
    exit 2
  fi
  AGENTVAULT_SETUP_SOURCE="${(%):-%N}"
else
  echo "setup.sh supports Bash and Zsh. Source it from one of those shells." >&2
  return 2
fi

AGENTVAULT_SETUP_DIR="$(cd "$(dirname "$AGENTVAULT_SETUP_SOURCE")" && pwd -P)"
AGENTVAULT_SETUP_BIN_DIR="${AGENTVAULT_BIN_DIR:-${XDG_BIN_HOME:-$HOME/.local/bin}}"

agentvault_run_setup_helper() {
  local helper="$1"
  local helper_status=0
  if [[ "$helper" == "install-agentvault.sh" ]]; then
    PATH="$AGENTVAULT_SETUP_BIN_DIR:$PATH" bash "$AGENTVAULT_SETUP_DIR/$helper" || helper_status=$?
  else
    bash "$AGENTVAULT_SETUP_DIR/$helper" || helper_status=$?
  fi
  if [[ "$helper_status" -ne 0 ]]; then
    echo "[setup] $helper failed; fix the error above, then source ./scripts/setup.sh again." >&2
    return "$helper_status"
  fi
}

agentvault_run_setup_helper setup-contract-toolchain.sh || return $?
agentvault_run_setup_helper setup-x402-reference.sh || return $?
agentvault_run_setup_helper install-agentvault.sh || return $?

case ":$PATH:" in
  *":$AGENTVAULT_SETUP_BIN_DIR:"*) ;;
  *) export PATH="$AGENTVAULT_SETUP_BIN_DIR:$PATH" ;;
esac

echo "[setup] AgentVault is installed. Next: ./scripts/use-chain.sh coston2 go"

unset -f agentvault_run_setup_helper
unset AGENTVAULT_SETUP_SOURCE AGENTVAULT_SETUP_DIR AGENTVAULT_SETUP_BIN_DIR
