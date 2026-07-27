#!/usr/bin/env bash
# One-command AgentVault "fourth-declines" demo (API-07) on Coston2.
#
#   deposit 1.00 USDT0 → Vault.setPolicy(fixture: maxPerPayment 0.15, budget 0.40,
#   allowlist=[vendor], rate 4) → four Vault.requestPayment rounds. For each the
#   pinned TEE machine decrypts the request, evaluates the private four-rule policy,
#   and — on pass — machine-signs a §3 PaymentAuthorization and encrypts it to the
#   round's Reply Key; the driver decrypts it and calls Vault.settle (USDT0 moves).
#   The first three 0.12 payments settle on-chain; the fourth reaches 0.48 attempted
#   spend and is declined by ONLY the private budget-window rule — the agent sees a
#   flat decline while the driver (Owner-monitor) decrypts the owner-only reason.
#
# Prereqs: the live stack is up (./scripts/start-services.sh --chain coston2), the
# machine is PRODUCTION and pinned as the Vault's activeMachine, the node has been
# up longer than the 300s startup quarantine, and .env carries DEPLOYMENT_PRIVATE_KEY.
# Addresses below are the slice-2 deployment; override via env (VAULT, USDT0, VENDOR,
# VALUE, DEPOSIT, RESOURCE, CREDENTIAL, PROXY).
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$PROJECT_DIR/go/tools"

[[ -f "$PROJECT_DIR/.env" ]] && set -a && . "$PROJECT_DIR/.env" && set +a

VAULT="${VAULT:-0x9b6D1f3ff6D6f00Bb074E94738d5855defEcf0a1}"
USDT0="${USDT0:-0x420f9B89B7C65f1DeAe0Adb5f390904261165B71}"
VENDOR="${VENDOR:-0x2222222222222222222222222222222222222222}"
RESOURCE="${RESOURCE:-https://api.example.com/v1/report}"
CREDENTIAL="${CREDENTIAL:-demo-credential}"
VALUE="${VALUE:-120000}"      # 0.12 USDT0 (6 decimals)
DEPOSIT="${DEPOSIT:-1000000}" # 1.00 USDT0
RPC="${CHAIN_URL:-https://coston2-api.flare.network/ext/C/rpc}"
# The proxy defaults to localhost (reliable). Set PROXY to override; EXT_PROXY_URL
# (often an ngrok tunnel) is intentionally NOT used here.
PROXY="${PROXY:-http://localhost:6674}"

exec go run ./cmd/vault-demo \
  -a "$PROJECT_DIR/config/coston2/deployed-addresses.json" \
  -c "$RPC" -proxy "$PROXY" \
  -vault "$VAULT" -usdt0 "$USDT0" -to "$VENDOR" \
  -resource "$RESOURCE" -credential "$CREDENTIAL" \
  -value "$VALUE" -deposit "$DEPOSIT"
