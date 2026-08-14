#!/usr/bin/env bash
# Build the two user-facing AgentVault binaries outside the repository.
(
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd -P)"
TOOLS_DIR="$PROJECT_DIR/go/tools"
BIN_DIR="${AGENTVAULT_BIN_DIR:-${XDG_BIN_HOME:-$HOME/.local/bin}}"

# Resolve the closest existing ancestor before creating anything. This catches
# the source root, existing descendants, and not-yet-created paths reached
# through a symlink into the source tree.
BIN_PROBE="$BIN_DIR"
case "$BIN_PROBE" in
  /*) ;;
  *) BIN_PROBE="$PWD/$BIN_PROBE" ;;
esac
while [[ ! -e "$BIN_PROBE" ]]; do
  BIN_PARENT="$(dirname "$BIN_PROBE")"
  [[ "$BIN_PARENT" != "$BIN_PROBE" ]] || break
  BIN_PROBE="$BIN_PARENT"
done
if [[ ! -d "$BIN_PROBE" ]]; then
  echo "install destination must be a directory: $BIN_DIR" >&2
  exit 2
fi
BIN_ANCESTOR="$(cd "$BIN_PROBE" && pwd -P)"
case "$BIN_ANCESTOR" in
  "$PROJECT_DIR"|"$PROJECT_DIR"/*)
    echo "install destination must be outside the AgentVault source tree: $BIN_DIR" >&2
    exit 2
    ;;
esac

mkdir -p "$BIN_DIR"
(
  cd "$TOOLS_DIR"
  go build -o "$BIN_DIR/agentvault" ./cmd/agentvault
  go build -o "$BIN_DIR/agentvault-mcp" ./cmd/agentvault-mcp
)

echo "Installed agentvault and agentvault-mcp in $BIN_DIR"
case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) printf 'export PATH="%s:$PATH"\n' "$BIN_DIR" ;;
esac
)
