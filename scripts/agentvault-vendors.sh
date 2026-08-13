#!/usr/bin/env bash
# Bring up a SECOND, byte-unmodified instance of Flare's reference x402 HTTP
# server (../flare-hardhat-starter/scripts/x402/server.ts) — a different port,
# a different payee — so 'agentvault prompts' (ONB-08) has a genuine second
# vendor to point its vendor-allowlist task at (REQUIREMENTS.md ONB-08: "a
# second vendor outside the default allowlist"). It calls scripts/
# x402-server.sh with the current instance addresses plus different
# X402_PORT/VENDOR env — this file owns nothing about the server itself.
#
# The primary instance — scripts/x402-server.sh's own default, and what
# 'agentvault up' already starts for you (scripts/agentvault-up.sh) — listens
# on :3402 with payee 0x2222...2222. This second instance defaults to :3403
# with a DIFFERENT payee, 0x3333...3333 — an address nobody's
# 'agentvault policy set --vendor' names, by construction.
#
# Run standalone in the foreground (Ctrl-C to stop — same usage as
# scripts/x402-server.sh itself):
#   ./scripts/agentvault-vendors.sh
# Or start it in the background and wait for its health endpoint before
# continuing the two-terminal onboarding flow:
#   ./scripts/agentvault-vendors.sh --wait-ready
# Stop that managed background process safely:
#   ./scripts/agentvault-vendors.sh --stop
#
# Override the port or payee if 3403 / 0x3333...3333 collide with something
# else already running on your machine:
#   X402_PORT2=3404 VENDOR2=0x4444444444444444444444444444444444444444 \
#     ./scripts/agentvault-vendors.sh
set -euo pipefail

MODE="foreground"
case "${1:-}" in
  "") ;;
  --wait-ready) MODE="wait-ready" ;;
  --stop) MODE="stop" ;;
  -h|--help)
    echo "Usage: ./scripts/agentvault-vendors.sh [--wait-ready|--stop]"
    exit 0
    ;;
  *)
    echo "unknown option: $1 (expected --wait-ready or --stop)" >&2
    exit 2
    ;;
esac
if (( $# > 1 )); then
  echo "too many arguments (expected only --wait-ready)" >&2
  exit 2
fi

if [[ "$MODE" != "foreground" ]] && ! command -v pgrep >/dev/null 2>&1; then
  echo "pgrep is required to manage the background second vendor; install procps (Linux) or use the system pgrep (macOS)" >&2
  exit 1
fi

SECOND_VENDOR_PID_FILE="${AGENTVAULT_SECOND_VENDOR_PID_FILE:-$HOME/.agentvault/second-vendor.pid}"

TREE_PIDS=()
snapshot_tree() {
  local root="$1" child
  while IFS= read -r child; do
    [[ -n "$child" ]] && snapshot_tree "$child"
  done < <(pgrep -P "$root" 2>/dev/null || true)
  TREE_PIDS+=("$root")
}

wait_for_tree_gone() {
	local attempts="$1" attempt pid any_alive state
	for ((attempt = 0; attempt < attempts; attempt++)); do
		any_alive=false
		for pid in "${TREE_PIDS[@]}"; do
			state="$(ps -o stat= -p "$pid" 2>/dev/null | sed 's/^[[:space:]]*//')"
			if kill -0 "$pid" 2>/dev/null && [[ -n "$state" && "$state" != Z* ]]; then
				any_alive=true
				break
      fi
    done
    [[ "$any_alive" == "false" ]] && return 0
    sleep 0.05
  done
  return 1
}

terminate_tree() {
  local root="$1" pid
  TREE_PIDS=()
  snapshot_tree "$root"

  for pid in "${TREE_PIDS[@]}"; do
    kill -TERM "$pid" 2>/dev/null || true
  done
	wait_for_tree_gone 10 || true

  for pid in "${TREE_PIDS[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      kill -KILL "$pid" 2>/dev/null || true
    fi
  done
  # Reap the managed root when this shell launched it. For --stop it is not
  # our child, so wait returns immediately and the bounded verification below
  # still observes the real process table.
  wait "$root" 2>/dev/null || true
	wait_for_tree_gone 10
}

process_start_fingerprint() {
  ps -o lstart= -p "$1" 2>/dev/null \
    | sed 's/^[[:space:]]*//; s/[[:space:]]*$//'
}

process_is_running() {
  local pid="$1" state
  kill -0 "$pid" 2>/dev/null || return 1
  state="$(ps -o stat= -p "$pid" 2>/dev/null | sed 's/^[[:space:]]*//')"
  [[ -n "$state" && "$state" != Z* ]]
}

stale_pid_file_error() {
  local pid="${1:-unknown}"
  echo "Managed second-vendor PID identity is stale or was reused; refusing to signal process $pid." >&2
  echo "Inspect it, then remove the stale PID file with: rm -f \"$SECOND_VENDOR_PID_FILE\"" >&2
}

if [[ "$MODE" == "stop" ]]; then
  if [[ ! -f "$SECOND_VENDOR_PID_FILE" ]]; then
    echo "No managed second vendor PID file found at $SECOND_VENDOR_PID_FILE; nothing was signaled." >&2
    exit 1
  fi
  IFS= read -r VENDOR_PID <"$SECOND_VENDOR_PID_FILE" || true
  VENDOR_START_FINGERPRINT="$(sed -n '2p' "$SECOND_VENDOR_PID_FILE")"
  if [[ ! "$VENDOR_PID" =~ ^[1-9][0-9]*$ ]] || [[ -z "$VENDOR_START_FINGERPRINT" ]]; then
    stale_pid_file_error "$VENDOR_PID"
    exit 1
  fi
  CURRENT_START_FINGERPRINT="$(process_start_fingerprint "$VENDOR_PID" || true)"
  if ! kill -0 "$VENDOR_PID" 2>/dev/null \
    || [[ -z "$CURRENT_START_FINGERPRINT" ]] \
    || [[ "$CURRENT_START_FINGERPRINT" != "$VENDOR_START_FINGERPRINT" ]]; then
    stale_pid_file_error "$VENDOR_PID"
    exit 1
  fi

  if ! terminate_tree "$VENDOR_PID"; then
    echo "Could not stop the complete managed second vendor process tree rooted at $VENDOR_PID; PID file retained at $SECOND_VENDOR_PID_FILE" >&2
    exit 1
  fi
  rm -f "$SECOND_VENDOR_PID_FILE"
  echo "Second vendor stopped."
  exit 0
fi

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
EXTENSION_ENV="$PROJECT_DIR/config/extension.env"
SERVICE_SECRETS_PATH="${AGENTVAULT_SERVICE_SECRETS_PATH:-$HOME/.agentvault/service-secrets.json}"

[[ -f "$EXTENSION_ENV" ]] || { echo "generated instance config not found: $EXTENSION_ENV (run 'agentvault up' first)" >&2; exit 1; }
[[ -f "$SERVICE_SECRETS_PATH" ]] || { echo "service secrets not found: $SERVICE_SECRETS_PATH (run 'agentvault up' first)" >&2; exit 1; }
USDT0="$(sed -n 's/^USDT0_ADDRESS=//p' "$EXTENSION_ENV")"
FACILITATOR="$(sed -n 's/^FACILITATOR_ADDRESS=//p' "$EXTENSION_ENV")"
VENDOR_KEY="$(jq -er '.vendorPrivateKey' "$SERVICE_SECRETS_PATH")"
[[ -n "$USDT0" ]] || { echo "USDT0_ADDRESS missing from $EXTENSION_ENV" >&2; exit 1; }
[[ -n "$FACILITATOR" ]] || { echo "FACILITATOR_ADDRESS missing from $EXTENSION_ENV" >&2; exit 1; }

VENDOR2="${VENDOR2:-0x3333333333333333333333333333333333333333}"
X402_PORT2="${X402_PORT2:-3403}"

VENDOR_COMMAND=(env USDT0="$USDT0" FACILITATOR="$FACILITATOR" X402_PORT="$X402_PORT2" VENDOR="$VENDOR2" AGENTVAULT_VENDOR_KEY="$VENDOR_KEY" "$PROJECT_DIR/scripts/x402-server.sh")

if [[ "$MODE" != "wait-ready" ]]; then
  echo "── second reference x402 server (UNMODIFIED, second vendor for 'agentvault prompts') ──"
  echo "  payee=$VENDOR2  port=$X402_PORT2  (same token/facilitator as your primary instance)"
  exec "${VENDOR_COMMAND[@]}"
fi

READY_TIMEOUT="${AGENTVAULT_VENDOR_READY_TIMEOUT_SECONDS:-120}"
if [[ ! "$READY_TIMEOUT" =~ ^[1-9][0-9]*$ ]]; then
  echo "AGENTVAULT_VENDOR_READY_TIMEOUT_SECONDS must be a positive integer" >&2
  exit 2
fi
SECOND_VENDOR_LOG="${AGENTVAULT_SECOND_VENDOR_LOG:-$HOME/.agentvault/second-vendor.log}"
mkdir -p "$(dirname "$SECOND_VENDOR_LOG")"
mkdir -p "$(dirname "$SECOND_VENDOR_PID_FILE")"

READY_URL="http://localhost:$X402_PORT2"
if curl -sS --max-time 1 "$READY_URL/health" >/dev/null 2>&1; then
  echo "port $X402_PORT2 is already serving HTTP; refusing to launch the second vendor" >&2
  exit 1
fi

nohup "${VENDOR_COMMAND[@]}" >"$SECOND_VENDOR_LOG" 2>&1 < /dev/null &
VENDOR_PID=$!
VENDOR_START_FINGERPRINT="$(process_start_fingerprint "$VENDOR_PID" || true)"
if [[ -z "$VENDOR_START_FINGERPRINT" ]]; then
  terminate_tree "$VENDOR_PID" || true
  wait "$VENDOR_PID" 2>/dev/null || true
  echo "Could not record the second vendor process start identity; see $SECOND_VENDOR_LOG" >&2
  exit 1
fi
umask 077
printf '%s\n%s\n' "$VENDOR_PID" "$VENDOR_START_FINGERPRINT" >"$SECOND_VENDOR_PID_FILE"
cleanup_vendor() {
  if [[ -n "${VENDOR_PID:-}" ]] && kill -0 "$VENDOR_PID" 2>/dev/null; then
    if ! terminate_tree "$VENDOR_PID"; then
      echo "Could not stop the complete second vendor process tree rooted at $VENDOR_PID; PID file retained at $SECOND_VENDOR_PID_FILE" >&2
      return 1
    fi
  fi
  rm -f "$SECOND_VENDOR_PID_FILE"
}
on_signal() {
  cleanup_vendor
  exit 130
}
trap cleanup_vendor EXIT
trap on_signal INT TERM

DEADLINE=$((SECONDS + READY_TIMEOUT))
while (( SECONDS < DEADLINE )); do
  if ! process_is_running "$VENDOR_PID"; then
    set +e
    wait "$VENDOR_PID"
    VENDOR_STATUS=$?
    set -e
    VENDOR_PID=""
    echo "Second vendor exited before becoming ready (exit $VENDOR_STATUS); see $SECOND_VENDOR_LOG" >&2
    exit 1
  fi
  if HEALTH_JSON="$(curl -fsS --max-time 2 "$READY_URL/health" 2>/dev/null)"; then
    if ! printf '%s' "$HEALTH_JSON" | jq -e \
      --arg token "$USDT0" --arg facilitator "$FACILITATOR" --arg payee "$VENDOR2" \
      '.status == "ok" and
       ((.config.token // "") | ascii_downcase) == ($token | ascii_downcase) and
       ((.config.facilitator // "") | ascii_downcase) == ($facilitator | ascii_downcase) and
       ((.config.payee // "") | ascii_downcase) == ($payee | ascii_downcase)' \
      >/dev/null 2>&1; then
      echo "Second vendor health identity did not match the expected token, facilitator, and payee; see $SECOND_VENDOR_LOG" >&2
      exit 1
    fi
    if ! process_is_running "$VENDOR_PID"; then
      set +e
      wait "$VENDOR_PID"
      VENDOR_STATUS=$?
      set -e
      VENDOR_PID=""
      echo "Second vendor exited before becoming ready (exit $VENDOR_STATUS); see $SECOND_VENDOR_LOG" >&2
      exit 1
    fi
    echo "Second vendor ready: $READY_URL (token/facilitator/payee identity verified)"
    echo "Stop it with: ./scripts/agentvault-vendors.sh --stop"
    disown "$VENDOR_PID" 2>/dev/null || true
    VENDOR_PID=""
    trap - EXIT INT TERM
    exit 0
  fi
  sleep 0.2
done

# SECONDS has one-second resolution. Give a child that is already completing
# one final reap window so its real exit is not mislabeled as a timeout.
sleep 0.25
if ! process_is_running "$VENDOR_PID"; then
  set +e
  wait "$VENDOR_PID"
  VENDOR_STATUS=$?
  set -e
  VENDOR_PID=""
  rm -f "$SECOND_VENDOR_PID_FILE"
  echo "Second vendor exited before becoming ready (exit $VENDOR_STATUS); see $SECOND_VENDOR_LOG" >&2
  exit 1
fi
if HEALTH_JSON="$(curl -fsS --max-time 2 "$READY_URL/health" 2>/dev/null)"; then
  if ! printf '%s' "$HEALTH_JSON" | jq -e \
    --arg token "$USDT0" --arg facilitator "$FACILITATOR" --arg payee "$VENDOR2" \
    '.status == "ok" and
     ((.config.token // "") | ascii_downcase) == ($token | ascii_downcase) and
     ((.config.facilitator // "") | ascii_downcase) == ($facilitator | ascii_downcase) and
     ((.config.payee // "") | ascii_downcase) == ($payee | ascii_downcase)' \
    >/dev/null 2>&1; then
    echo "Second vendor health identity did not match the expected token, facilitator, and payee; see $SECOND_VENDOR_LOG" >&2
    exit 1
  fi
fi
echo "Timed out waiting for second vendor at $READY_URL after ${READY_TIMEOUT}s; see $SECOND_VENDOR_LOG" >&2
exit 1
