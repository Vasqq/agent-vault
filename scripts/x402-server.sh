#!/usr/bin/env bash
# Bring up Flare's UNMODIFIED reference x402 HTTP server (../flare-hardhat-starter
# scripts/x402/server.ts) pointed at OUR on-chain token / facilitator / payee, so the
# branded demo's agent can pay a REAL x402 endpoint end-to-end (GET → 402 → X-PAYMENT
# → 200 + data). The server code is used byte-for-byte — only env config is supplied.
# It hardcodes premium-data at $0.10 (BigInt(100000)); the demo adapts its private
# budget to $0.35 rather than touch the server, so "unmodified" stays literally true.
#
# Run standalone in its own terminal, or let scripts/x402-demo-branded.sh launch it.
#   ./scripts/x402-server.sh
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SERVER_REPO="${SERVER_REPO:-$PROJECT_DIR/../flare-hardhat-starter}"

[[ -f "$PROJECT_DIR/.env" ]] && set -a && . "$PROJECT_DIR/.env" && set +a
[[ -f "$PROJECT_DIR/config/coston2/x402-demo.env" ]] && set -a && . "$PROJECT_DIR/config/coston2/x402-demo.env" && set +a

USDT0="${USDT0:?set USDT0 (deployed SettlementUSDT0) — see config/coston2/x402-demo.env}"
FACILITATOR="${FACILITATOR:?set FACILITATOR (deployed X402Facilitator)}"
VENDOR="${VENDOR:-0x2222222222222222222222222222222222222222}"
RPC="${CHAIN_URL:-https://coston2-api.flare.network/ext/C/rpc}"
PORT="${X402_PORT:-3402}"
KEY="${DEPLOYMENT_PRIVATE_KEY:?set DEPLOYMENT_PRIVATE_KEY in .env (the server settle-relay wallet)}"
case "$KEY" in 0x*) : ;; *) KEY="0x$KEY" ;; esac

[[ -d "$SERVER_REPO" ]] || { echo "reference x402 server repo not found: $SERVER_REPO (set SERVER_REPO)" >&2; exit 1; }
cd "$SERVER_REPO"
if [[ ! -x node_modules/.bin/ts-node ]]; then
  echo "reference-server deps missing — installing (yarn) …"
  npx --yes yarn@1.22.22 install --frozen-lockfile
fi

echo "── Flare reference x402 server (UNMODIFIED) ──"
if git -C "$SERVER_REPO" diff --quiet -- scripts/x402/server.ts 2>/dev/null; then
  echo "  scripts/x402/server.ts: pristine / unmodified ✓"
else
  echo "  WARNING: scripts/x402/server.ts has LOCAL MODIFICATIONS — the unmodified-server claim would be false!" >&2
fi
echo "  token=$USDT0  facilitator=$FACILITATOR  payee=$VENDOR  port=$PORT  (premium-data = \$0.10)"

exec env \
  X402_TOKEN_ADDRESS="$USDT0" \
  X402_FACILITATOR_ADDRESS="$FACILITATOR" \
  X402_PAYEE_ADDRESS="$VENDOR" \
  PRIVATE_KEY="$KEY" \
  COSTON2_RPC_URL="$RPC" \
  X402_PORT="$PORT" \
  node_modules/.bin/ts-node scripts/x402/server.ts
