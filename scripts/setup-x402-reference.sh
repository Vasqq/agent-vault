#!/usr/bin/env bash
# Install and verify Flare's exact reference x402 server outside AgentVault.
set -euo pipefail

REFERENCE_REPO="https://github.com/flare-foundation/flare-hardhat-starter.git"
REFERENCE_COMMIT="a094d7c806641ec1429dec0c81748e9f117ac718"
REFERENCE_SERVER_SHA256="bcd79bd1846ade303d9fbe51baa49e524d6a75efce100902e042970f8d028d03"
DEFAULT_CACHE_ROOT="${XDG_CACHE_HOME:-${HOME}/.cache}/agentvault"
SERVER_REPO_PATH="$DEFAULT_CACHE_ROOT/flare-hardhat-starter"
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
CHECK_ONLY=0

die() { echo "setup-x402-reference: $*" >&2; exit 1; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --repo) [[ $# -ge 2 ]] || die "--repo requires a path"; SERVER_REPO_PATH="$2"; shift 2 ;;
    --repo=*) SERVER_REPO_PATH="${1#--repo=}"; shift ;;
    --check) CHECK_ONLY=1; shift ;;
    -h|--help)
      echo "usage: $0 [--check] [--repo <external-checkout-path>]"
      exit 0
      ;;
    *) die "unknown argument: $1" ;;
  esac
done

canonicalize_target() {
  local candidate="$1" existing="$1" suffix="" parent base
  while [[ ! -d "$existing" ]]; do
    suffix="/$(basename "$existing")$suffix"
    parent="$(dirname "$existing")"
    [[ "$parent" != "$existing" ]] || break
    existing="$parent"
  done
  base="$(cd "$existing" 2>/dev/null && pwd -P)" || die "cannot resolve checkout path: $candidate"
  printf '%s%s\n' "$base" "$suffix"
}

SERVER_REPO_PATH="$(canonicalize_target "$SERVER_REPO_PATH")"

case "$SERVER_REPO_PATH" in
  "$PROJECT_DIR"|"$PROJECT_DIR"/*) die "checkout must live outside the AgentVault source tree: $SERVER_REPO_PATH" ;;
esac

command -v node >/dev/null 2>&1 \
  || die "Node.js 22+ is required by the pinned x402 dependency graph; install Node.js 22+ (including npm/npx) and retry"
node_version="$(node --version 2>/dev/null)" \
  || die "could not read the Node.js version; install Node.js 22+ (including npm/npx) and retry"
[[ "$node_version" =~ ^v?([0-9]+)(\.[0-9]+)*$ ]] \
  || die "could not parse Node.js version '$node_version'; install Node.js 22+ (including npm/npx) and retry"
node_major="${BASH_REMATCH[1]}"
(( 10#$node_major >= 22 )) \
  || die "Node.js 22+ is required by the pinned x402 dependency graph; found $node_version"
command -v npx >/dev/null 2>&1 \
  || die "npx is required to install the pinned x402 dependencies; install Node.js 22+ with npm/npx and retry"

if [[ ! -d "$SERVER_REPO_PATH/.git" ]]; then
  [[ "$CHECK_ONLY" == "0" ]] || die "reference checkout missing at $SERVER_REPO_PATH; run '$0'"
  mkdir -p "$(dirname "$SERVER_REPO_PATH")"
  git clone --no-checkout "$REFERENCE_REPO" "$SERVER_REPO_PATH" >&2
fi

origin="$(git -C "$SERVER_REPO_PATH" remote get-url origin 2>/dev/null || true)"
case "$origin" in
  https://github.com/flare-foundation/flare-hardhat-starter|https://github.com/flare-foundation/flare-hardhat-starter.git)
    ;;
  *) die "unexpected origin '$origin'; expected $REFERENCE_REPO" ;;
esac

if ! git -C "$SERVER_REPO_PATH" cat-file -e "$REFERENCE_COMMIT^{commit}" 2>/dev/null; then
  [[ "$CHECK_ONLY" == "0" ]] || die "required commit $REFERENCE_COMMIT is absent; run '$0'"
  git -C "$SERVER_REPO_PATH" fetch --depth 1 origin "$REFERENCE_COMMIT" >&2
fi
if [[ "$(git -C "$SERVER_REPO_PATH" rev-parse HEAD 2>/dev/null || true)" != "$REFERENCE_COMMIT" ]]; then
  [[ "$CHECK_ONLY" == "0" ]] || die "reference checkout is not at required commit $REFERENCE_COMMIT; run '$0'"
  git -C "$SERVER_REPO_PATH" checkout --detach "$REFERENCE_COMMIT" >&2
fi

[[ "$(git -C "$SERVER_REPO_PATH" rev-parse HEAD)" == "$REFERENCE_COMMIT" ]] \
  || die "reference checkout is not at required commit $REFERENCE_COMMIT"
[[ -f "$SERVER_REPO_PATH/yarn.lock" ]] || die "pinned checkout has no committed yarn.lock"
grep -Fq '"packageManager": "yarn@1.22.22"' "$SERVER_REPO_PATH/package.json" \
  || die "pinned checkout does not declare Yarn 1.22.22"
for critical_path in scripts/x402/server.ts package.json yarn.lock; do
  git -C "$SERVER_REPO_PATH" diff --quiet -- "$critical_path" \
    || die "$critical_path has local modifications"
  git -C "$SERVER_REPO_PATH" diff --cached --quiet -- "$critical_path" \
    || die "$critical_path has staged modifications"
done
actual_sha="$(LC_ALL=C LANG=C shasum -a 256 "$SERVER_REPO_PATH/scripts/x402/server.ts" | awk '{print $1}')"
[[ "$actual_sha" == "$REFERENCE_SERVER_SHA256" ]] \
  || die "scripts/x402/server.ts does not match the pinned official source"

if [[ ! -x "$SERVER_REPO_PATH/node_modules/.bin/ts-node" ]]; then
  [[ "$CHECK_ONLY" == "0" ]] || die "reference-server dependencies are missing; run '$0'"
  (cd "$SERVER_REPO_PATH" && npx --yes yarn@1.22.22 install --frozen-lockfile >&2)
fi

printf '%s\n' "$SERVER_REPO_PATH"
