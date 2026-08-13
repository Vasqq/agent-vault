#!/usr/bin/env bash
# Bring up Flare's UNMODIFIED reference x402 HTTP server (the externally cached,
# exact-commit scripts/x402/server.ts) pointed at OUR on-chain token / facilitator / payee, so the
# branded demo's agent can pay a REAL x402 endpoint end-to-end (GET → 402 → X-PAYMENT
# → 200 + data). The server code is used byte-for-byte — only env config is supplied.
# It hardcodes premium-data at $0.10 (BigInt(100000)); the demo adapts its private
# budget to $0.35 rather than touch the server, so "unmodified" stays literally true.
#
# Run standalone in its own terminal, or let scripts/x402-demo-branded.sh launch it.
#   ./scripts/x402-server.sh
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [[ -n "${SERVER_REPO:-}" ]]; then
  SERVER_REPO="$("$PROJECT_DIR/scripts/setup-x402-reference.sh" --repo "$SERVER_REPO")"
else
  SERVER_REPO="$("$PROJECT_DIR/scripts/setup-x402-reference.sh")"
fi

CALLER_USDT0_SET="${USDT0+x}"
CALLER_USDT0="${USDT0-}"
CALLER_FACILITATOR_SET="${FACILITATOR+x}"
CALLER_FACILITATOR="${FACILITATOR-}"
CALLER_VENDOR_KEY="${AGENTVAULT_VENDOR_KEY-}"

[[ -f "$PROJECT_DIR/.env" ]] && set -a && . "$PROJECT_DIR/.env" && set +a
[[ -f "$PROJECT_DIR/config/coston2/x402-demo.env" ]] && set -a && . "$PROJECT_DIR/config/coston2/x402-demo.env" && set +a
unset DEPLOYMENT_PRIVATE_KEY PRIVATE_KEY AGENTVAULT_RELAY_KEY PROXY_PRIVATE_KEY

if [[ "$CALLER_USDT0_SET" == x ]]; then
  USDT0="$CALLER_USDT0"
fi
if [[ "$CALLER_FACILITATOR_SET" == x ]]; then
  FACILITATOR="$CALLER_FACILITATOR"
fi

USDT0="${USDT0:?set USDT0 (deployed SettlementUSDT0) — see config/coston2/x402-demo.env}"
FACILITATOR="${FACILITATOR:?set FACILITATOR (deployed X402Facilitator)}"
VENDOR="${VENDOR:-0x2222222222222222222222222222222222222222}"
RPC="${CHAIN_URL:-https://coston2-api.flare.network/ext/C/rpc}"
PORT="${X402_PORT:-3402}"
KEY="${CALLER_VENDOR_KEY:?set AGENTVAULT_VENDOR_KEY to the Vendor gas-only settlement key}"
case "$KEY" in 0x*) : ;; *) KEY="0x$KEY" ;; esac

cd "$SERVER_REPO"

echo "── Flare reference x402 server (UNMODIFIED) ──"
echo "  commit a094d7c806641ec1429dec0c81748e9f117ac718; scripts/x402/server.ts verified pristine ✓"
echo "  token=$USDT0  facilitator=$FACILITATOR  payee=$VENDOR  port=$PORT  (premium-data = \$0.10)"

exec env \
  X402_TOKEN_ADDRESS="$USDT0" \
  X402_FACILITATOR_ADDRESS="$FACILITATOR" \
  X402_PAYEE_ADDRESS="$VENDOR" \
  PRIVATE_KEY="$KEY" \
  COSTON2_RPC_URL="$RPC" \
  X402_PORT="$PORT" \
  node_modules/.bin/ts-node scripts/x402/server.ts
