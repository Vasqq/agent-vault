#!/usr/bin/env bash
# Follow one branded demo view for side-by-side capture. Start this in its own
# terminal BEFORE ./scripts/x402-demo-branded.sh so tail -F follows the run from the
# top as the driver writes it, paced.
#
#   ./scripts/demo-view.sh agent    # the Agent terminal (protagonist; never sees the policy)
#   ./scripts/demo-view.sh owner    # the Owner terminal (control + the decrypted reveal)
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${OUT_DIR:-$PROJECT_DIR/demo-out}"
which="${1:?usage: demo-view.sh agent|owner}"
case "$which" in
  agent) f="$OUT_DIR/agent.view" ;;
  owner) f="$OUT_DIR/owner.view" ;;
  *) echo "usage: demo-view.sh agent|owner" >&2; exit 2 ;;
esac
mkdir -p "$OUT_DIR"; : > "$f" 2>/dev/null || true
# Clear the screen AND the scrollback (ESC[3J) then home the cursor, so the captured
# panel starts clean at the figlet — no leaked shell prompt / git branch above it.
printf '\033[3J\033[H\033[2J'
exec tail -n +1 -F "$f"
