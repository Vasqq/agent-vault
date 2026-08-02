#!/usr/bin/env bash
# Branded two-view AgentVault demo (docs/DEMO_STORYBOARD.md, North Star §12) — the
# PRESENTATION wrapper over the tested x402-demo driver, now driving Flare's UNMODIFIED
# reference x402 HTTP server end-to-end. It is a genuine live Coston2 run (real enclave
# signing, real settlements, real tx hashes, real 402 → X-PAYMENT → 200 + data); it only
# RENDERS that run into an Agent view and an Owner view. Payment logic is unchanged.
#
# ONE command: it brings up the reference server (unmodified), runs the arc, and tears
# the server down on exit (self-cleaning). Two-view mechanism: the driver writes the
# Agent view and the Owner view to two files, paced in lockstep by the single process.
# Capture them side by side with two terminals, each tailing one file, STARTED BEFORE
# this run:
#
#   Terminal A (agent):  ./scripts/demo-view.sh agent
#   Terminal B (owner):  ./scripts/demo-view.sh owner
#   Terminal C (run):    ./scripts/x402-demo-branded.sh      # <- this script
#
# The run terminal (C) shows the operator/zap log + the server log tail; the two views
# (A, B) are clean. After the run, ./scripts/validate-demo.sh re-verifies on-chain.
#
# PRE-LIVE POLICY: this recorded run performs NO SET_POLICY (-set-policy=false). Establish
# the private policy ONCE first with ./scripts/x402-policy-setup.sh (re-run it if the
# enclave restarts). The run reads the live epoch and renders the policy block; it never
# sends a SET_POLICY instruction or bumps the epoch.
#
# The arc (server-fixed $0.10 price, private budget $0.35):
#   3× GET → 402 $0.10 → AgentVault machine-signs → X-PAYMENT → 200 + data  (1.00→0.70)
#   4th  GET → 402 → AgentVault DECLINES at the FCC machine (budget-window); NO X-PAYMENT
#   Owner verifies the native FCC result signature, decrypts the block, pause + withdraw.
#
# Env overrides: OUT_DIR, PACE (ms between beats), X402_PORT, X402_PATH, BUDGET, plus the
# address set (VAULT, USDT0, FACILITATOR, VENDOR, DEPOSIT, PROXY, CHAIN_URL).
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

[[ -f "$PROJECT_DIR/.env" ]] && set -a && . "$PROJECT_DIR/.env" && set +a
[[ -f "$PROJECT_DIR/config/coston2/x402-demo.env" ]] && set -a && . "$PROJECT_DIR/config/coston2/x402-demo.env" && set +a

VAULT="${VAULT:?set VAULT (deployed EIP-1271 AgentVault) — see config/coston2/x402-demo.env}"
USDT0="${USDT0:?set USDT0 (deployed SettlementUSDT0)}"
FACILITATOR="${FACILITATOR:?set FACILITATOR (deployed X402Facilitator)}"
VENDOR="${VENDOR:-0x2222222222222222222222222222222222222222}"
CREDENTIAL="${CREDENTIAL:-demo-credential}"
DEPOSIT="${DEPOSIT:-1000000}" # 1.00 USDT0
BUDGET="${BUDGET:-0.35}"      # private budget: 3×$0.10 pass, the 4th ($0.40) is over
RPC="${CHAIN_URL:-https://coston2-api.flare.network/ext/C/rpc}"
PROXY="${PROXY:-http://localhost:6674}"
PACE="${PACE:-1100}"          # deliberate ms between beats, for capture legibility
PORT="${X402_PORT:-3402}"
X402_PATH="${X402_PATH:-/api/premium-data}"
OUT_DIR="${OUT_DIR:-$PROJECT_DIR/demo-out}"
SERVER_URL="http://localhost:${PORT}"

mkdir -p "$OUT_DIR"
SERVER_LOG="$OUT_DIR/server.log"

echo "branded demo → views + receipts in: $OUT_DIR"
echo "  Agent view: $OUT_DIR/agent.view    Owner view: $OUT_DIR/owner.view"
echo "  (tail these with ./scripts/demo-view.sh {agent|owner} in two terminals for side-by-side capture)"

# --- bring up the UNMODIFIED reference server in the background, tear it down on exit --
port_pids(){ command -v lsof >/dev/null 2>&1 && lsof -ti tcp:"$PORT" 2>/dev/null || true; }
cleanup(){
  local pids; pids="$(port_pids)"
  [ -n "$pids" ] && kill $pids 2>/dev/null || true
  [ -n "${SERVER_PID:-}" ] && kill "$SERVER_PID" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

echo "starting the reference x402 server (unmodified) on :$PORT → $SERVER_LOG"
X402_PORT="$PORT" VENDOR="$VENDOR" "$PROJECT_DIR/scripts/x402-server.sh" >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 90); do
  if curl -sf "$SERVER_URL/health" >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
if [ "$ready" -ne 1 ]; then
  echo "ERROR: reference server did not become healthy on $SERVER_URL — last server log:" >&2
  tail -30 "$SERVER_LOG" >&2 || true
  exit 1
fi
echo "reference server healthy: $SERVER_URL$X402_PATH (premium-data = \$0.10)"

cd "$PROJECT_DIR/go/tools"
go run ./cmd/x402-demo \
  -a "$PROJECT_DIR/config/coston2/deployed-addresses.json" \
  -c "$RPC" -proxy "$PROXY" \
  -vault "$VAULT" -usdt0 "$USDT0" -facilitator "$FACILITATOR" \
  -server "$SERVER_URL" -path "$X402_PATH" \
  -credential "$CREDENTIAL" -deposit "$DEPOSIT" -budget "$BUDGET" \
  -set-policy=false \
  -view demo -reset -beat6 -color \
  -pace-ms "$PACE" \
  -agent-out "$OUT_DIR/agent.view" \
  -owner-out "$OUT_DIR/owner.view" \
  -receipts "$OUT_DIR/receipts.json"

echo "run complete — validate with: ./scripts/validate-demo.sh"
