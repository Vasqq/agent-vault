#!/usr/bin/env bash
# ONE-TIME private-policy setup for the branded demo (pre-live policy, change-list E2).
# Establishes the Owner's private four-rule policy on the enclave ONCE — with the branded
# params (max $0.15 · budget $0.35 · allowlist=[VENDOR] · rate 4) and the deterministic
# owner-monitoring seed — so the recorded branded run can then skip SET_POLICY entirely
# (./scripts/x402-demo-branded.sh passes -set-policy=false).
#
# Run this AFTER the stack is up, the machine is PRODUCTION + pinned as activeMachine, and
# the node is past the 300s ENC-10 quarantine. **Re-run it if the enclave restarts** — the
# policy lives in enclave memory and is lost on restart. It sends ONE SET_POLICY instruction
# (bumping policyEpoch once) and exits; it does not fund, settle, or run the arc.
#
#   ./scripts/x402-policy-setup.sh
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

[[ -f "$PROJECT_DIR/.env" ]] && set -a && . "$PROJECT_DIR/.env" && set +a
[[ -f "$PROJECT_DIR/config/coston2/x402-demo.env" ]] && set -a && . "$PROJECT_DIR/config/coston2/x402-demo.env" && set +a

VAULT="${VAULT:?set VAULT (deployed EIP-1271 AgentVault) — see config/coston2/x402-demo.env}"
USDT0="${USDT0:?set USDT0 (deployed SettlementUSDT0)}"
FACILITATOR="${FACILITATOR:?set FACILITATOR (deployed X402Facilitator)}"
VENDOR="${VENDOR:-0x2222222222222222222222222222222222222222}"
CREDENTIAL="${CREDENTIAL:-demo-credential}"
MAXPER="${MAXPER:-0.15}"
BUDGET="${BUDGET:-0.35}"
RATE="${RATE:-4}"
MONITOR_SEED="${MONITOR_SEED:-agentvault-demo-owner-monitor-v1}"
RPC="${CHAIN_URL:-https://coston2-api.flare.network/ext/C/rpc}"
PROXY="${PROXY:-http://localhost:6674}"

echo "one-time policy setup → SET_POLICY (max \$$MAXPER · budget \$$BUDGET · allowlist[$VENDOR] · rate $RATE)"
echo "  (re-run this if the enclave restarts — the policy is in-memory)"

cd "$PROJECT_DIR/go/tools"
exec go run ./cmd/x402-demo \
  -a "$PROJECT_DIR/config/coston2/deployed-addresses.json" \
  -c "$RPC" -proxy "$PROXY" \
  -vault "$VAULT" -usdt0 "$USDT0" -facilitator "$FACILITATOR" -to "$VENDOR" \
  -credential "$CREDENTIAL" \
  -policy-setup -max "$MAXPER" -budget "$BUDGET" -rate "$RATE" \
  -owner-monitor-seed "$MONITOR_SEED"
