#!/usr/bin/env bash
# One-command AgentVault "fourth-declines" demo (API-07) on Coston2 — STANDARD x402.
#
#   deposit 1.00 USDT0 → Vault.setPolicy(fixture: maxPerPayment 0.15, budget 0.40,
#   allowlist=[vendor], rate 4) → four Vault.requestPayment rounds. For each the
#   pinned TEE machine decrypts the request, evaluates the private four-rule policy,
#   and — on pass — machine-signs a STANDARD EIP-3009 TransferWithAuthorization and
#   encrypts it to the round's Reply Key. The AGENT (go/pkg/x402) decrypts it,
#   verifies it against the selected Payment Terms, builds the standard base64
#   X-PAYMENT header, and settles it through the vendor's X402Facilitator:
#   facilitator.settlePayment → token.transferWithAuthorization → the Vault's
#   EIP-1271 isValidSignature. No custom Vault.settle. The first three 0.12 payments
#   settle on-chain (money moves, exactly 0.12, no fee); the fourth reaches 0.48
#   attempted spend and is declined by ONLY the private budget-window rule — the
#   agent sees a flat decline while the driver (Owner-monitor) decrypts the reason.
#
# Prereqs: the live x402 stack is up (SettlementUSDT0 + EIP-1271 AgentVault +
# X402Facilitator deployed; the Vault-owned extension registered; the enclave
# PRODUCTION and pinned as the Vault's activeMachine; node up past the 300s
# quarantine) and .env carries DEPLOYMENT_PRIVATE_KEY. The deploy writes the three
# addresses to config/coston2/x402-demo.env; override any via env
# (VAULT, USDT0, FACILITATOR, VENDOR, VALUE, DEPOSIT, RESOURCE, CREDENTIAL, PROXY).
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$PROJECT_DIR/go/tools"

[[ -f "$PROJECT_DIR/.env" ]] && set -a && . "$PROJECT_DIR/.env" && set +a
# Deploy-written addresses (VAULT / USDT0 / FACILITATOR); env still wins.
[[ -f "$PROJECT_DIR/config/coston2/x402-demo.env" ]] && set -a && . "$PROJECT_DIR/config/coston2/x402-demo.env" && set +a

VAULT="${VAULT:?set VAULT (deployed EIP-1271 AgentVault) — see config/coston2/x402-demo.env}"
USDT0="${USDT0:?set USDT0 (deployed SettlementUSDT0)}"
FACILITATOR="${FACILITATOR:?set FACILITATOR (deployed X402Facilitator)}"
VENDOR="${VENDOR:-0x2222222222222222222222222222222222222222}"
RESOURCE="${RESOURCE:-https://api.example.com/v1/report}"
CREDENTIAL="${CREDENTIAL:-demo-credential}"
VALUE="${VALUE:-120000}"      # 0.12 USDT0 (6 decimals)
DEPOSIT="${DEPOSIT:-1000000}" # 1.00 USDT0
RPC="${CHAIN_URL:-https://coston2-api.flare.network/ext/C/rpc}"
# The proxy defaults to localhost (reliable). Set PROXY to override; EXT_PROXY_URL
# (often an ngrok tunnel) is intentionally NOT used here.
PROXY="${PROXY:-http://localhost:6674}"

exec go run ./cmd/x402-demo \
  -a "$PROJECT_DIR/config/coston2/deployed-addresses.json" \
  -c "$RPC" -proxy "$PROXY" \
  -vault "$VAULT" -usdt0 "$USDT0" -facilitator "$FACILITATOR" -to "$VENDOR" \
  -resource "$RESOURCE" -credential "$CREDENTIAL" \
  -value "$VALUE" -deposit "$DEPOSIT"
