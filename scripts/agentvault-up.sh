#!/usr/bin/env bash
# agentvault-up.sh — ONB-01 orchestration for `agentvault up`: stand up a
# developer's OWN AgentVault instance end to end. Invoked by
# go/tools/cmd/agentvault/up.go (never run against a live chain by that
# program's own unit tests — see up_test.go's countingUpRunner); this file
# is the one place that actually touches Docker, forge/cast, and Coston2.
#
# WHAT THIS COMPOSES, AND FROM WHERE (per this task's brief: "it must not
# re-implement the enclave or the settlement" — every phase below either
# calls an EXISTING proven script/tool unmodified, or replays a sequence
# that is already DOCUMENTED as having been run live on Coston2, never a
# newly-invented one):
#
#   Phase A (deploy + register) replays docs/X402_LIVE_DEMO.md's own
#   "Live-ops runbook (the pivot deploy sequence — NOT stock pre-build.sh)"
#   verbatim: stock scripts/pre-build.sh deploys a generic
#   contracts/InstructionSender.sol, but the Vault itself must be the
#   extension's registered InstructionsSender (AgentVault.setExtensionId
#   staticcall-verifies this) — so this phase is the hand-run forge-create
#   + register-extension + cast-send sequence that runbook documents,
#   scripted here for the first time. THIS PHASE IS THE PART TASK 8 MOST
#   NEEDS TO LIVE-VERIFY: it has never run as an unattended script before,
#   only as a documented sequence of commands run by hand.
#
#   Phase B (bring up services) is almost entirely REUSE: it shells out to
#   scripts/x402-server.sh (byte-unchanged — the exact bring-up+health-wait
#   pattern scripts/x402-demo-branded.sh already uses), scripts/start-services.sh
#   (byte-unchanged — docker compose up + its own :6674/info wait), and
#   scripts/post-build.sh (byte-unchanged — allow-tee-version + set-governance +
#   register-tee, with its own :.../info waits and its own idempotent
#   re-run-on-FTDC-404 tolerance). The one new piece is deriving the freshly
#   minted TEE machine's address and pinning it — done via the EXISTING
#   go/tools/cmd/check-tee-state tool (which already computes and PRINTS
#   this exact value — "TEE ID (from proxy): 0x..." — for a different,
#   human-diagnostic purpose; reused here for its return value, not
#   re-derived).
#
# GOTCHA THIS SCRIPT HANDLES (verified live during this task, not merely
# read): Foundry's forge/cast auto-load ANY .env in the current directory,
# and this repo's own .env sets CHAIN=coston2 — not a valid Foundry chain
# alias — which makes every forge create / cast call fail on `--chain`
# regardless of whether this script ever passes that flag itself
# (docs/X402_LIVE_DEMO.md gotcha #1). The documented fix (move .env aside
# for the duration, trap-restore) is implemented below as stash/unstash_all
# and applied around every forge/cast invocation.
#
# TUNNEL: the golden path defaults to auto, preferring cloudflared and then
# ngrok. AGENTVAULT_TUNNEL=none remains an explicit advanced escape hatch
# for the repo's localhost live precedent.
#
# Usage:
#   ./scripts/agentvault-up.sh --result-file <path> [--reuse]
#   ./scripts/agentvault-up.sh                          # standalone debug run; writes ./.agentvault-up/result.json
#
# On success, writes a single JSON object to --result-file with exactly the
# fields go/tools/cmd/agentvault/up.go's upResult expects (rpcUrl, proxyUrl,
# gatewayUrl, serverUrl, vault, usdt0, facilitator, activeMachine, network,
# scheme, tokenName, tokenVersion, chainId, serverHealthy, gatewayHealthy,
# proxyHealthy, machineProduction). Leaves the reference server, the
# gateway, and the enclave running in the background — 'up' stands the
# stack UP, it does not tear it down on exit (unlike the demo scripts).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

# Self-heal a leftover stash from a prior run that was killed uncleanly
# (SIGKILL bypasses every trap — a fundamental shell limitation, not fixable
# here). Without this, a missing .env from an interrupted stash would look
# like "no .env yet" below and silently regenerate a fresh one from the
# Coston2 template, discarding any manual edits the .env that got stashed
# away actually had.
for f in "$PROJECT_DIR/.env" "$PROJECT_DIR/config/coston2/x402-demo.env"; do
  if [[ -f "$f.agentvault-up.bak" && ! -f "$f" ]]; then
    echo "[agentvault-up] recovering $f from a prior interrupted run's stash ($f.agentvault-up.bak)" >&2
    mv "$f.agentvault-up.bak" "$f"
  fi
done

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[0;33m'; CYAN='\033[0;36m'; NC='\033[0m'
log()  { echo -e "${GREEN}[agentvault-up]${NC} $*"; }
warn() { echo -e "${YELLOW}[agentvault-up]${NC} $*"; }
die()  { echo -e "${RED}[agentvault-up] ERROR:${NC} $*" >&2; exit 1; }
step() { echo -e "\n${CYAN}=== $1 ===${NC}"; }

# --- arg parsing -------------------------------------------------------
RESULT_FILE=""
REUSE=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --result-file) [[ $# -ge 2 ]] || die "--result-file requires a path"; RESULT_FILE="$2"; shift 2 ;;
    --result-file=*) RESULT_FILE="${1#--result-file=}"; shift ;;
    --reuse) REUSE=1; shift ;;
    -h|--help)
      sed -n '2,45p' "$0" | sed 's/^# \?//'
      exit 0
      ;;
    *) die "Unknown argument: $1 (try --help)" ;;
  esac
done

WORK_DIR="$PROJECT_DIR/.agentvault-up"
mkdir -p "$WORK_DIR"
RESULT_FILE="${RESULT_FILE:-$WORK_DIR/result.json}"
DEPLOY_LOG="$WORK_DIR/deploy.log"
SERVER_LOG="$WORK_DIR/server.log"
GATEWAY_LOG="$WORK_DIR/gateway.log"
TUNNEL_LOG="$WORK_DIR/tunnel.log"
: > "$DEPLOY_LOG"

log "Result file: $RESULT_FILE"
log "Logs:        $WORK_DIR/{deploy,server,gateway,tunnel}.log"

# --- stash/unstash: the documented Foundry .env gotcha fix ----------------
# Also reused around scripts/x402-server.sh's OWN invocation below: that
# script (unmodified, per this task's constraints) unconditionally sources
# config/coston2/x402-demo.env if present, which would silently override
# THIS run's freshly-deployed USDT0/FACILITATOR with whatever addresses an
# earlier demo left there. Stashing both files for the duration of any
# call that would otherwise auto-source them guarantees this run's own
# freshly-exported env vars are what actually gets used, on a fresh clone
# (neither file exists — no-op) or a dirty dev machine (both exist) alike.
STASHED_FILES=()
SERVER_PID=""
GATEWAY_PID=""
SERVICES_STARTED=false
stash() {
  local f="$1"
  if [[ -f "$f" ]]; then
    mv "$f" "$f.agentvault-up.bak"
    STASHED_FILES+=("$f")
  fi
}
unstash_all() {
  local f
  for f in "${STASHED_FILES[@]:-}"; do
    [[ -n "$f" && -f "$f.agentvault-up.bak" ]] && mv "$f.agentvault-up.bak" "$f"
  done
  STASHED_FILES=()
}
on_exit() {
  local status=$?
  unstash_all
  if (( status != 0 )) && [[ "${SERVICES_STARTED:-false}" == "true" ]]; then
    local pids=()
    [[ -n "${SERVER_PID:-}" ]] && pids+=("$SERVER_PID")
    [[ -n "${GATEWAY_PID:-}" ]] && pids+=("$GATEWAY_PID")

    printf '\n[agentvault-up] Recovery after failed startup:\n' >&2
    ((${#pids[@]} == 0)) || printf '  kill %s\n' "${pids[*]}" >&2
    printf '  ./scripts/stop-services.sh --chain coston2\n' >&2
    printf '  agentvault up\n' >&2
    printf '  # Or retry just TEE registration: ./scripts/post-build.sh\n' >&2
  fi
  return "$status"
}
trap on_exit EXIT
trap 'exit 130' INT TERM

lc() { tr '[:upper:]' '[:lower:]' <<<"$1"; }

# The Owner key crosses this process boundary only through protected stdin.
# Keep it as a non-exported shell variable and supply it only to synchronous
# foreground commands that must sign Owner operations.
IFS= read -r KEY || die "Owner key was not supplied on protected stdin"
[[ "$KEY" =~ ^(0x)?[0-9a-fA-F]{64}$ ]] || die "Owner key is malformed"
case "$KEY" in 0x*) : ;; *) KEY="0x$KEY" ;; esac
export -n KEY 2>/dev/null || true

SERVICE_SECRETS_PATH="${AGENTVAULT_SERVICE_SECRETS_PATH:?AGENTVAULT_SERVICE_SECRETS_PATH is required}"
[[ -f "$SERVICE_SECRETS_PATH" && ! -L "$SERVICE_SECRETS_PATH" ]] || die "service-secret file is missing or unsafe"
SERVICE_MODE="$(stat -f '%Lp' "$SERVICE_SECRETS_PATH" 2>/dev/null || stat -c '%a' "$SERVICE_SECRETS_PATH" 2>/dev/null || true)"
[[ "$SERVICE_MODE" == "600" ]] || die "service-secret file must have mode 0600"
GATEWAY_KEY="$(jq -er '.gatewayPrivateKey' "$SERVICE_SECRETS_PATH")" || die "Gateway service key is missing"
VENDOR_KEY="$(jq -er '.vendorPrivateKey' "$SERVICE_SECRETS_PATH")" || die "Vendor service key is missing"
[[ "$GATEWAY_KEY" =~ ^0x[0-9a-fA-F]{64}$ && "$VENDOR_KEY" =~ ^0x[0-9a-fA-F]{64}$ ]] || die "service keys are malformed"
[[ "$(lc "$GATEWAY_KEY")" != "$(lc "$VENDOR_KEY")" ]] || die "Gateway and Vendor service keys must differ"

# --- env bootstrap -------------------------------------------------------
# Mirrors every script's own `[[ -f .env ]] && set -a && . .env && set +a`
# idiom (x402-server.sh, post-build.sh, start-services.sh, full-setup.sh —
# all of them). If .env doesn't exist yet (a genuinely fresh clone) but the
# committed Coston2 template does, materialize it via the EXISTING
# use-chain.sh — the documented first step (DEPLOYMENT_STEPS.md) — rather
# than hand-rolling Coston2 defaults a second time in this script.
if [[ ! -f "$PROJECT_DIR/.env" ]]; then
  if [[ -f "$PROJECT_DIR/.env.coston2" || -f "$PROJECT_DIR/.env.coston2.example" ]]; then
    log "No .env yet — activating the Coston2 template via scripts/use-chain.sh"
    "$PROJECT_DIR/scripts/use-chain.sh" coston2 go || die "use-chain.sh coston2 failed"
  else
    die ".env is missing and no .env.coston2 template was found — see DEPLOYMENT_STEPS.md"
  fi
fi
set -a && . "$PROJECT_DIR/.env" && set +a
unset DEPLOYMENT_PRIVATE_KEY AGENTVAULT_RELAY_KEY AGENTVAULT_VENDOR_KEY PRIVATE_KEY PROXY_PRIVATE_KEY

# --- resolve config --------------------------------------------------------
RPC="${CHAIN_URL:-https://coston2-api.flare.network/ext/C/rpc}"
DIAMOND="${TEE_DIAMOND:-0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE}" # Coston2 FlareTeeManager (ext+machine registry) — see the plan's "Global Constraints"
ADDRESSES_FILE="${ADDRESSES_FILE_OVERRIDE:-$PROJECT_DIR/config/coston2/deployed-addresses.json}"
VENDOR="${VENDOR:-0x2222222222222222222222222222222222222222}" # the reference server's default demo payee (scripts/x402-server.sh's own default)
SERVER_PORT="${X402_PORT:-3402}"
GATEWAY_PORT="${AGENTVAULT_GATEWAY_PORT:-8790}"
PROXY_LOCAL_URL="http://localhost:6674"
SERVER_URL="http://localhost:$SERVER_PORT"
GATEWAY_URL="http://localhost:$GATEWAY_PORT"

AGENTVAULT_TUNNEL="${AGENTVAULT_TUNNEL:-auto}"
case "$AGENTVAULT_TUNNEL" in
  auto)
    if command -v cloudflared >/dev/null 2>&1; then
      AGENTVAULT_TUNNEL=cloudflared
    elif command -v ngrok >/dev/null 2>&1; then
      AGENTVAULT_TUNNEL=ngrok
    else
      die "AGENTVAULT_TUNNEL=auto requires cloudflared or ngrok (or explicitly set AGENTVAULT_TUNNEL=none)"
    fi
    ;;
  cloudflared) command -v cloudflared >/dev/null 2>&1 || die "AGENTVAULT_TUNNEL=cloudflared but cloudflared is not installed" ;;
  ngrok) command -v ngrok >/dev/null 2>&1 || die "AGENTVAULT_TUNNEL=ngrok but ngrok is not installed" ;;
  none) ;;
  *) die "unknown AGENTVAULT_TUNNEL=$AGENTVAULT_TUNNEL (valid: auto, cloudflared, ngrok, none)" ;;
esac

log "Chain RPC:     $RPC"
log "Diamond:       $DIAMOND"
log "Addresses:     $ADDRESSES_FILE"

stash "$PROJECT_DIR/.env"
OWNER="$(cast wallet address --private-key "$KEY")" || die "derive Owner address from prompted key failed"
unstash_all
log "Owner (you):   $OWNER"

# The safe tracked template intentionally carries no shared Owner identity.
# Bind both the TEE service and set-governance/register flow to the Owner
# derived from this run's funded key, overriding any ambient/template value.
export INITIAL_OWNER="$OWNER"
export GOVERNANCE_SIGNERS="$OWNER"
export GOVERNANCE_THRESHOLD=1

EXTENSION_ENV="$PROJECT_DIR/config/extension.env"

# --- Phase A: deploy token + Vault + facilitator, register the extension --
# Replays docs/X402_LIVE_DEMO.md's "Live-ops runbook" steps 1-4 verbatim.
REUSE_OK=false
reuse_validation_fail() {
  warn "--reuse validation failed: $*"
  return 1
}

load_reuse_field() {
  local key="$1" count value
  count="$(grep -c "^${key}=" "$EXTENSION_ENV" || true)"
  if [[ "$count" == "0" ]]; then
    reuse_validation_fail "missing required $key in config/extension.env"
    return 1
  fi
  if [[ "$count" != "1" ]]; then
    reuse_validation_fail "expected exactly one $key assignment in config/extension.env, found $count"
    return 1
  fi
  value="$(sed -n "s/^${key}=//p" "$EXTENSION_ENV")"
  if [[ -z "$value" ]]; then
    reuse_validation_fail "$key is empty in config/extension.env"
    return 1
  fi
  printf -v "$key" '%s' "$value"
}

clean_cast() {
  # Stashing the file prevents Foundry from auto-loading it again; unsetting
  # these inherited values also removes CHAIN=coston2 that was exported when
  # this script bootstrapped .env above.
  (unset CHAIN FOUNDRY_CHAIN; cast "$@")
}

clean_forge() {
  (unset CHAIN FOUNDRY_CHAIN; forge "$@")
}

validate_reuse_state() {
  local key label actual_chain code code_body actual expected_extension_decimal
  for key in VAULT_ADDRESS USDT0_ADDRESS FACILITATOR_ADDRESS EXTENSION_ID INSTRUCTION_SENDER OWNER_ADDRESS CHAIN_ID USDT0_DECIMALS; do
    load_reuse_field "$key" || return 1
  done

  for key in VAULT_ADDRESS USDT0_ADDRESS FACILITATOR_ADDRESS INSTRUCTION_SENDER OWNER_ADDRESS; do
    [[ "${!key}" =~ ^0x[0-9a-fA-F]{40}$ ]] || { reuse_validation_fail "$key must be an exact 20-byte 0x-prefixed address"; return 1; }
  done
  [[ "$EXTENSION_ID" =~ ^0x[0-9a-fA-F]{64}$ ]] || { reuse_validation_fail "EXTENSION_ID must be an exact 32-byte 0x-prefixed ID"; return 1; }
  [[ "$(lc "$INSTRUCTION_SENDER")" == "$(lc "$VAULT_ADDRESS")" ]] || { reuse_validation_fail "INSTRUCTION_SENDER must equal VAULT_ADDRESS"; return 1; }
  [[ "$(lc "$OWNER_ADDRESS")" == "$(lc "$OWNER")" ]] || { reuse_validation_fail "OWNER_ADDRESS does not match the Owner derived from the current DEPLOYMENT_PRIVATE_KEY (expected $OWNER, got $OWNER_ADDRESS)"; return 1; }
  [[ "$CHAIN_ID" == "114" ]] || { reuse_validation_fail "CHAIN_ID must equal 114 (got $CHAIN_ID)"; return 1; }
  [[ "$USDT0_DECIMALS" == "6" ]] || { reuse_validation_fail "USDT0_DECIMALS must equal 6 (got $USDT0_DECIMALS)"; return 1; }

  # Every cast below is read-only. Keep the repo .env stashed for the entire
  # sequence so Foundry cannot reinterpret CHAIN=coston2 as a chain alias.
  stash "$PROJECT_DIR/.env"

  actual_chain="$(clean_cast chain-id --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
    || { reuse_validation_fail "RPC chain ID read failed for $RPC"; return 1; }
  [[ "$actual_chain" == "114" ]] || { reuse_validation_fail "RPC chain ID must equal 114 (got ${actual_chain:-empty})"; return 1; }

  for key in VAULT_ADDRESS USDT0_ADDRESS FACILITATOR_ADDRESS; do
    case "$key" in
      VAULT_ADDRESS) label="Vault" ;;
      USDT0_ADDRESS) label="USDT0" ;;
      FACILITATOR_ADDRESS) label="facilitator" ;;
    esac
    code="$(clean_cast code "${!key}" --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
      || { reuse_validation_fail "$label code read failed at ${!key}"; return 1; }
    code_body="${code#0x}"
    [[ -n "$code_body" && "$code_body" =~ [1-9a-fA-F] ]] \
      || { reuse_validation_fail "$label code is empty at ${!key}"; return 1; }
  done

  actual="$(clean_cast call "$VAULT_ADDRESS" 'owner()(address)' --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
    || { reuse_validation_fail "Vault owner read failed at $VAULT_ADDRESS"; return 1; }
  [[ "$(lc "$actual")" == "$(lc "$OWNER")" ]] || { reuse_validation_fail "Vault owner mismatch: expected $OWNER, got ${actual:-empty}"; return 1; }

  actual="$(clean_cast call "$VAULT_ADDRESS" 'USDT0()(address)' --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
    || { reuse_validation_fail "Vault USDT0 read failed at $VAULT_ADDRESS"; return 1; }
  [[ "$(lc "$actual")" == "$(lc "$USDT0_ADDRESS")" ]] || { reuse_validation_fail "Vault USDT0 mismatch: expected $USDT0_ADDRESS, got ${actual:-empty}"; return 1; }

  expected_extension_decimal="$(clean_cast to-dec "$EXTENSION_ID" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
    || { reuse_validation_fail "EXTENSION_ID conversion failed for $EXTENSION_ID"; return 1; }
  actual="$(clean_cast call "$VAULT_ADDRESS" 'extensionId()(uint256)' --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | awk 'NR == 1 { print $1; exit }')" \
    || { reuse_validation_fail "Vault extensionId read failed at $VAULT_ADDRESS"; return 1; }
  [[ "$actual" =~ ^[0-9]+$ ]] || { reuse_validation_fail "Vault extensionId output is empty or malformed: got ${actual:-empty}"; return 1; }
  [[ "$actual" == "$expected_extension_decimal" ]] || { reuse_validation_fail "Vault extensionId mismatch: expected $expected_extension_decimal, got ${actual:-empty}"; return 1; }

  actual="$(clean_cast call "$DIAMOND" 'getTeeExtensionInstructionsSender(uint256)(address)' "$EXTENSION_ID" --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
    || { reuse_validation_fail "registry InstructionsSender read failed for $EXTENSION_ID"; return 1; }
  [[ "$(lc "$actual")" == "$(lc "$VAULT_ADDRESS")" ]] || { reuse_validation_fail "registry InstructionsSender mismatch: expected $VAULT_ADDRESS, got ${actual:-empty}"; return 1; }

  actual="$(clean_cast call "$FACILITATOR_ADDRESS" 'owner()(address)' --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
    || { reuse_validation_fail "facilitator owner read failed at $FACILITATOR_ADDRESS"; return 1; }
  [[ "$(lc "$actual")" == "$(lc "$OWNER")" ]] || { reuse_validation_fail "facilitator owner mismatch: expected $OWNER, got ${actual:-empty}"; return 1; }

  actual="$(clean_cast call "$FACILITATOR_ADDRESS" 'supportedTokens(address)(bool)' "$USDT0_ADDRESS" --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" \
    || { reuse_validation_fail "facilitator supportedTokens read failed for $USDT0_ADDRESS"; return 1; }
  [[ "$actual" == "true" ]] || { reuse_validation_fail "facilitator supportedTokens($USDT0_ADDRESS) must be true (got ${actual:-empty})"; return 1; }

  return 0
}

if [[ "$REUSE" == "1" ]]; then
  if [[ ! -f "$EXTENSION_ENV" ]]; then
    warn "--reuse requested but config/extension.env is missing — performing a fresh Phase A deployment (spends testnet gas; reused=false)"
  elif validate_reuse_state; then
    unstash_all
    REUSE_OK=true
    VAULT="$VAULT_ADDRESS"; USDT0="$USDT0_ADDRESS"; FACILITATOR="$FACILITATOR_ADDRESS"
    log "--reuse: validated config/extension.env reuse state — skipping deploy+register"
    log "  VAULT=$VAULT  USDT0=$USDT0  FACILITATOR=$FACILITATOR  EXTENSION_ID=$EXTENSION_ID"
  else
    unstash_all
    warn "--reuse state is missing, invalid, stale, wrong-owner, wrong-chain, or unreadable — performing a fresh Phase A deployment (spends testnet gas; reused=false)"
  fi
fi

if [[ "$REUSE_OK" != "true" ]]; then
  step "Phase A: deploy token + Vault + facilitator, register the extension"

  cd "$PROJECT_DIR"
  log "forge build ..."
  clean_forge build >>"$DEPLOY_LOG" 2>&1 || die "forge build failed — see $DEPLOY_LOG"

  extract_deployed_address() {
    grep -m1 -oE 'Deployed to: 0x[0-9a-fA-F]{40}' | awk '{print $NF}'
  }

  stash "$PROJECT_DIR/.env"

  # NOTE each capture below uses the `VAR=$(...) || { handler }` idiom (NOT
  # a bare assignment followed by a separate check) deliberately — matching
  # scripts/pre-build.sh's own INSTRUCTION_SENDER=$(...) || { ... } exactly.
  # A bare `VAR=$(pipe)` on its own line IS subject to `set -e`: if the pipe
  # fails, bash exits right there and our own die()-with-a-fix message (and
  # the unstash_all cleanup) would never run. Wrapping the assignment itself
  # in `|| { }` is one of set -e's own exempted contexts (part of an ||
  # list), so failure is caught and handled instead of silently aborting.
  log "Deploying SettlementUSDT0 (the settlement token, test/mocks/SettlementUSDT0.sol)..."
  USDT0="$(clean_forge create test/mocks/SettlementUSDT0.sol:SettlementUSDT0 \
      --rpc-url "$RPC" --private-key "$KEY" --broadcast 2>>"$DEPLOY_LOG" | tee -a "$DEPLOY_LOG" | extract_deployed_address)" \
      || { unstash_all; die "deploy SettlementUSDT0 failed — see $DEPLOY_LOG"; }
  [[ "$USDT0" =~ ^0x[0-9a-fA-F]{40}$ ]] || { unstash_all; die "deploy SettlementUSDT0 returned an unexpected value (forge create's output format may have changed) — see $DEPLOY_LOG"; }
  log "  USDT0 = $USDT0"

  log "Deploying AgentVault(usdt0, diamond, diamond)..."
  VAULT="$(clean_forge create contracts/AgentVault.sol:AgentVault \
      --rpc-url "$RPC" --private-key "$KEY" --broadcast \
      --constructor-args "$USDT0" "$DIAMOND" "$DIAMOND" 2>>"$DEPLOY_LOG" | tee -a "$DEPLOY_LOG" | extract_deployed_address)" \
      || { unstash_all; die "deploy AgentVault failed — see $DEPLOY_LOG"; }
  [[ "$VAULT" =~ ^0x[0-9a-fA-F]{40}$ ]] || { unstash_all; die "deploy AgentVault returned an unexpected value (forge create's output format may have changed) — see $DEPLOY_LOG"; }
  log "  VAULT = $VAULT"

  log "Deploying X402Facilitator(owner, feeBps=0)..."
  FACILITATOR="$(clean_forge create test/mocks/X402Facilitator.sol:X402Facilitator \
      --rpc-url "$RPC" --private-key "$KEY" --broadcast \
      --constructor-args "$OWNER" 0 2>>"$DEPLOY_LOG" | tee -a "$DEPLOY_LOG" | extract_deployed_address)" \
      || { unstash_all; die "deploy X402Facilitator failed — see $DEPLOY_LOG"; }
  [[ "$FACILITATOR" =~ ^0x[0-9a-fA-F]{40}$ ]] || { unstash_all; die "deploy X402Facilitator returned an unexpected value (forge create's output format may have changed) — see $DEPLOY_LOG"; }
  log "  FACILITATOR = $FACILITATOR"

  log "facilitator.addSupportedToken(usdt0)..."
  clean_cast send "$FACILITATOR" 'addSupportedToken(address)' "$USDT0" \
      --rpc-url "$RPC" --private-key "$KEY" >>"$DEPLOY_LOG" 2>&1 \
      || { unstash_all; die "facilitator.addSupportedToken failed — see $DEPLOY_LOG"; }

  unstash_all

  step "Phase A: register the extension (Vault-owned InstructionsSender)"
  cd "$PROJECT_DIR/go/tools"
  EXTENSION_ID="$(DEPLOYMENT_PRIVATE_KEY="$KEY" go run ./cmd/register-extension -a "$ADDRESSES_FILE" -c "$RPC" --instructionSender "$VAULT" 2>>"$DEPLOY_LOG" | tail -1)" \
      || die "register-extension failed — see $DEPLOY_LOG"
  [[ "$EXTENSION_ID" =~ ^0x[0-9a-fA-F]{64}$ ]] || die "register-extension returned an unexpected value — see $DEPLOY_LOG"
  log "  EXTENSION_ID = $EXTENSION_ID"

  stash "$PROJECT_DIR/.env"
  log "vault.initialize(owner)..."
  clean_cast send "$VAULT" 'initialize(address)' "$OWNER" \
      --rpc-url "$RPC" --private-key "$KEY" >>"$DEPLOY_LOG" 2>&1 \
      || { unstash_all; die "vault.initialize failed — see $DEPLOY_LOG"; }
  log "vault.setExtensionId(extensionId)..."
  clean_cast send "$VAULT" 'setExtensionId(uint256)' "$EXTENSION_ID" \
      --rpc-url "$RPC" --private-key "$KEY" >>"$DEPLOY_LOG" 2>&1 \
      || { unstash_all; die "vault.setExtensionId failed — see $DEPLOY_LOG"; }
  unstash_all

  log "Writing $EXTENSION_ENV ..."
  cat > "$EXTENSION_ENV" <<EOF
# Auto-generated by scripts/agentvault-up.sh — do not edit manually.
# The Vault is the registered InstructionsSender for this extension; the
# handler machine-signs a standard EIP-3009 TransferWithAuthorization over
# the settlement TOKEN's EIP-712 domain (VAULT_ADDRESS is the EIP-3009 from).
EXTENSION_ID=$EXTENSION_ID
INSTRUCTION_SENDER=$VAULT
VAULT_ADDRESS=$VAULT
USDT0_ADDRESS=$USDT0
FACILITATOR_ADDRESS=$FACILITATOR
OWNER_ADDRESS=$OWNER
CHAIN_ID=114
USDT0_DECIMALS=6
EOF
else
  log "Phase A skipped (--reuse)."
fi

# --- Optional tunnel (ngrok/cloudflared) -----------------------------------
# EXT_PROXY_HOST_URL is what gets registered
# on-chain as the machine's host URL (post-build.sh's -h); the CLI itself
# (and every call this script makes) always talks to PROXY_LOCAL_URL
# directly, tunnel or not.
EXT_PROXY_HOST_URL="$PROXY_LOCAL_URL"
case "$AGENTVAULT_TUNNEL" in
  none)
    log "Tunnel: none (registering the proxy at $PROXY_LOCAL_URL — this repo's own proven Coston2 precedent; set AGENTVAULT_TUNNEL=ngrok|cloudflared for a public URL instead)"
    ;;
  cloudflared)
    command -v cloudflared >/dev/null 2>&1 || die "AGENTVAULT_TUNNEL=cloudflared but cloudflared is not installed"
    : > "$TUNNEL_LOG"
    log "Starting a cloudflared quick tunnel -> $PROXY_LOCAL_URL ..."
    cloudflared tunnel --url "$PROXY_LOCAL_URL" >"$TUNNEL_LOG" 2>&1 &
    disown
    for _ in $(seq 1 45); do
      EXT_PROXY_HOST_URL="$(grep -oE 'https://[a-z0-9-]+\.trycloudflare\.com' "$TUNNEL_LOG" 2>/dev/null | head -1 || true)"
      [[ -n "$EXT_PROXY_HOST_URL" ]] && break
      sleep 1
    done
    [[ -n "$EXT_PROXY_HOST_URL" ]] || die "cloudflared did not publish a trycloudflare.com URL in time — see $TUNNEL_LOG"
    log "Tunnel URL: $EXT_PROXY_HOST_URL"
    ;;
  ngrok)
    command -v ngrok >/dev/null 2>&1 || die "AGENTVAULT_TUNNEL=ngrok but ngrok is not installed"
    : > "$TUNNEL_LOG"
    log "Starting an ngrok tunnel -> $PROXY_LOCAL_URL ..."
    ngrok http "$PROXY_LOCAL_URL" --log stdout >"$TUNNEL_LOG" 2>&1 &
    disown
    for _ in $(seq 1 45); do
      EXT_PROXY_HOST_URL="$(curl -s http://localhost:4040/api/tunnels 2>/dev/null | grep -oE '"public_url":"https://[^"]+"' | head -1 | sed -E 's/.*:\"(https:[^\"]+)\"/\1/' || true)"
      [[ -n "$EXT_PROXY_HOST_URL" ]] && break
      sleep 1
    done
    [[ -n "$EXT_PROXY_HOST_URL" ]] || die "ngrok did not report a public_url on its local API (http://localhost:4040) in time — see $TUNNEL_LOG"
    log "Tunnel URL: $EXT_PROXY_HOST_URL"
    ;;
  *) die "unknown AGENTVAULT_TUNNEL=$AGENTVAULT_TUNNEL (valid: none, ngrok, cloudflared)" ;;
esac

# --- Phase B: bring up the reference server (health-wait), the gateway,
#     the enclave (Docker), then register+pin the machine -----------------
step "Phase B: reference x402 server (scripts/x402-server.sh, unmodified)"
stash "$PROJECT_DIR/.env"
stash "$PROJECT_DIR/config/coston2/x402-demo.env" # see this file's stash() doc comment: avoid a stale demo config overriding this run's fresh addresses
USDT0="$USDT0" FACILITATOR="$FACILITATOR" VENDOR="$VENDOR" X402_PORT="$SERVER_PORT" \
  AGENTVAULT_VENDOR_KEY="$VENDOR_KEY" CHAIN_URL="$RPC" \
  "$PROJECT_DIR/scripts/x402-server.sh" >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!
SERVICES_STARTED=true
disown

SERVER_HEALTHY=false
for _ in $(seq 1 90); do
  if curl -sf "$SERVER_URL/health" >/dev/null 2>&1; then SERVER_HEALTHY=true; break; fi
  kill -0 "$SERVER_PID" 2>/dev/null || { warn "reference server exited early — log tail:"; tail -30 "$SERVER_LOG" >&2 || true; break; }
  sleep 1
done
unstash_all # safe only now — the child has long since sourced (or not found) .env/x402-demo.env at this point
[[ "$SERVER_HEALTHY" == "true" ]] || die "reference server did not become healthy on $SERVER_URL/health — see $SERVER_LOG"
log "reference server healthy: $SERVER_URL (pid $SERVER_PID, log $SERVER_LOG)"

step "Phase B: agentvault-gateway (gas-only relay)"
( cd "$PROJECT_DIR/go/tools" && \
  AGENTVAULT_RELAY_KEY="$GATEWAY_KEY" \
  AGENTVAULT_VAULT="$VAULT" \
  AGENTVAULT_RPC_URL="$RPC" \
  AGENTVAULT_PROXY_URL="$PROXY_LOCAL_URL" \
  AGENTVAULT_JOURNAL_DIR="${AGENTVAULT_JOURNAL_DIR:-$HOME/.agentvault/events}" \
  AGENTVAULT_GATEWAY_PORT="$GATEWAY_PORT" \
  go run ./cmd/agentvault-gateway ) >"$GATEWAY_LOG" 2>&1 &
GATEWAY_PID=$!
disown

GATEWAY_HEALTHY=false
for _ in $(seq 1 60); do
  if curl -sf "$GATEWAY_URL/health" >/dev/null 2>&1; then GATEWAY_HEALTHY=true; break; fi
  kill -0 "$GATEWAY_PID" 2>/dev/null || { warn "gateway exited early — log tail:"; tail -30 "$GATEWAY_LOG" >&2 || true; break; }
  sleep 1
done
[[ "$GATEWAY_HEALTHY" == "true" ]] || die "gateway did not become reachable on $GATEWAY_URL — see $GATEWAY_LOG"
log "gateway healthy: $GATEWAY_URL (pid $GATEWAY_PID, log $GATEWAY_LOG)"

step "Phase B: enclave (Docker Compose) — scripts/start-services.sh"
stash "$PROJECT_DIR/.env"
PROXY_PRIVATE_KEY="$(cast wallet new --json 2>/dev/null | jq -er '.[0].private_key')" \
  || die "failed to generate a separate ephemeral proxy key with cast/jq"
[[ "$PROXY_PRIVATE_KEY" =~ ^0x[0-9a-fA-F]{64}$ ]] \
  || die "generated proxy key has an unexpected format"
[[ "$(lc "$PROXY_PRIVATE_KEY")" != "$(lc "$KEY")" ]] \
  || die "generated proxy key unexpectedly matches the Owner key"
PROXY_PRIVATE_KEY="$PROXY_PRIVATE_KEY" EXTENSION_ID="$EXTENSION_ID" EXT_PROXY_URL="$PROXY_LOCAL_URL" "$PROJECT_DIR/scripts/start-services.sh" --chain coston2 \
  || die "start-services.sh failed — see the docker compose output above"
unset PROXY_PRIVATE_KEY
PROXY_HEALTHY=true # start-services.sh only returns 0 after its own :6674/info wait succeeds

step "Phase B: register the TEE machine — scripts/post-build.sh, unmodified"
DEPLOYMENT_PRIVATE_KEY="$KEY" EXT_PROXY_URL="$PROXY_LOCAL_URL" EXT_PROXY_HOST_URL="$EXT_PROXY_HOST_URL" "$PROJECT_DIR/scripts/post-build.sh" \
  || die "post-build.sh failed — see the output above (a transient FTDC 404 during a Coston2 reward-epoch rollover is a known, retryable timing issue: re-run ./scripts/post-build.sh)"
unstash_all

step "Phase B: derive + pin the new machine as activeMachine"
cd "$PROJECT_DIR/go/tools"
CHECK_OUT="$(go run ./cmd/check-tee-state -a "$ADDRESSES_FILE" -c "$RPC" -p "$PROXY_LOCAL_URL" -instructionSender "$VAULT" 2>>"$DEPLOY_LOG")" \
    || die "check-tee-state failed — see $DEPLOY_LOG"
echo "$CHECK_OUT" >>"$DEPLOY_LOG"
NEW_MACHINE="$(echo "$CHECK_OUT" | grep -oE 'TEE ID \(from proxy\): 0x[0-9a-fA-F]{40}' | awk '{print $NF}')" || true
[[ "$NEW_MACHINE" =~ ^0x[0-9a-fA-F]{40}$ ]] || die "could not determine the new TEE machine id from check-tee-state's output (its output format may have changed) — see $DEPLOY_LOG"
log "New machine: $NEW_MACHINE"

MACHINE_PRODUCTION=false
if echo "$CHECK_OUT" | grep -q "status: 2 (PRODUCTION)"; then
  MACHINE_PRODUCTION=true
fi
# register-tee (inside post-build.sh) can exit 0 without the machine having
# actually reached PRODUCTION (SLICE2_LIVE_DEMO.md's own documented FTDC
# gotcha: a transient 404 during a Coston2 reward-epoch rollover — the
# fix is simply re-running post-build.sh until status==2, NOT a config
# error). Treat it as a hard failure HERE, not a soft warning: an Instance
# with no pinned machine cannot settle a single payment, and writing one
# anyway (silently reporting "success") would be exactly the kind of
# fabricated-good-outcome ONB-02/DASH-17 rule out elsewhere in this CLI.
# --reuse (config/extension.env is already written by this point) makes
# retrying cheap — Phase A will not re-run.
[[ "$MACHINE_PRODUCTION" == "true" ]] || die "machine $NEW_MACHINE is not yet PRODUCTION (a transient Coston2 FTDC-availability timing issue during a reward-epoch rollover is a known, retryable cause — see docs/SLICE2_LIVE_DEMO.md). Re-run ./scripts/post-build.sh until it reports status 2, then re-run 'agentvault up --reuse'."

# Read the Vault's ACTUAL on-chain activeMachine() — used to decide
# first-pin vs. rotation (rotation requires pause first; AgentVault.sol's
# own setActiveMachine doc comment).
stash "$PROJECT_DIR/.env"
CURRENT_MACHINE="$(clean_cast call "$VAULT" 'activeMachine()(address)' --rpc-url "$RPC" 2>>"$DEPLOY_LOG" | tr -d '[:space:]')" || CURRENT_MACHINE=""
unstash_all
ACTIVE_MACHINE="${CURRENT_MACHINE:-0x0000000000000000000000000000000000000000}"

if [[ -n "$CURRENT_MACHINE" && "$(lc "$CURRENT_MACHINE")" != "0x0000000000000000000000000000000000000000" && "$(lc "$CURRENT_MACHINE")" != "$(lc "$NEW_MACHINE")" ]]; then
  log "Rotating activeMachine (pause required for rotation): $CURRENT_MACHINE -> $NEW_MACHINE"
  stash "$PROJECT_DIR/.env"
  clean_cast send "$VAULT" 'pause()' --rpc-url "$RPC" --private-key "$KEY" >>"$DEPLOY_LOG" 2>&1 \
      || { unstash_all; die "pause (for machine rotation) failed — see $DEPLOY_LOG"; }
  clean_cast send "$VAULT" 'setActiveMachine(address)' "$NEW_MACHINE" --rpc-url "$RPC" --private-key "$KEY" >>"$DEPLOY_LOG" 2>&1 \
      || { unstash_all; die "setActiveMachine (rotation) failed — see $DEPLOY_LOG"; }
  clean_cast send "$VAULT" 'unpause()' --rpc-url "$RPC" --private-key "$KEY" >>"$DEPLOY_LOG" 2>&1 \
      || { unstash_all; die "unpause (after machine rotation) failed — see $DEPLOY_LOG"; }
  unstash_all
  ACTIVE_MACHINE="$NEW_MACHINE"
else
  log "Pinning $NEW_MACHINE as activeMachine (first pin — no pause needed)..."
  stash "$PROJECT_DIR/.env"
  clean_cast send "$VAULT" 'setActiveMachine(address)' "$NEW_MACHINE" --rpc-url "$RPC" --private-key "$KEY" >>"$DEPLOY_LOG" 2>&1 \
      || { unstash_all; die "setActiveMachine failed — see $DEPLOY_LOG"; }
  unstash_all
  ACTIVE_MACHINE="$NEW_MACHINE"
fi

# --- write the result ------------------------------------------------------
cat > "$RESULT_FILE" <<EOF
{
  "rpcUrl": "$RPC",
  "proxyUrl": "$PROXY_LOCAL_URL",
  "gatewayUrl": "$GATEWAY_URL",
  "serverUrl": "$SERVER_URL",
  "vault": "$VAULT",
  "usdt0": "$USDT0",
  "facilitator": "$FACILITATOR",
  "activeMachine": "$ACTIVE_MACHINE",
  "network": "flare-coston2",
  "scheme": "exact",
  "tokenName": "Mock USDT0",
  "tokenVersion": "1",
  "chainId": 114,
  "serverHealthy": $SERVER_HEALTHY,
  "gatewayHealthy": $GATEWAY_HEALTHY,
  "proxyHealthy": $PROXY_HEALTHY,
  "machineProduction": $MACHINE_PRODUCTION,
  "reused": $REUSE_OK
}
EOF

step "agentvault-up.sh complete"
echo "  Vault:            $VAULT"
echo "  USDT0:            $USDT0"
echo "  Facilitator:      $FACILITATOR"
echo "  Active machine:   $ACTIVE_MACHINE (PRODUCTION=$MACHINE_PRODUCTION)"
echo "  Proxy (local):    $PROXY_LOCAL_URL"
echo "  Proxy (host/reg): $EXT_PROXY_HOST_URL"
echo "  Gateway:          $GATEWAY_URL (pid $GATEWAY_PID)"
echo "  Reference server: $SERVER_URL (pid $SERVER_PID)"
echo "  Result:           $RESULT_FILE"
echo ""
warn "the enclave enforces a ~300s startup quarantine after registration (ENC-10) — wait about 5 minutes before your first 'agentvault fund'/payment."
warn "the reference server, gateway, and enclave are left RUNNING in the background — there is no 'agentvault down' yet; stop them with: kill $SERVER_PID $GATEWAY_PID; ./scripts/stop-services.sh --chain coston2"
