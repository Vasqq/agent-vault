#!/usr/bin/env bash
# Regression tests for the standalone Docker Compose teardown path.
set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FIXTURE="$(mktemp -d)"

cleanup() {
    PROXY_PRIVATE_KEY=fixture-cleanup docker compose \
        -f "$FIXTURE/docker-compose.yaml" down --remove-orphans >/dev/null 2>&1 || true
    rm -rf "$FIXTURE"
}
trap cleanup EXIT

mkdir -p "$FIXTURE/scripts"
cp "$PROJECT_DIR/scripts/stop-services.sh" "$FIXTURE/scripts/stop-services.sh"
chmod +x "$FIXTURE/scripts/stop-services.sh"

cat > "$FIXTURE/docker-compose.yaml" <<'EOF'
services:
  teardown-fixture:
    image: redis:7-alpine
    environment:
      - PROXY_PRIVATE_KEY=${PROXY_PRIVATE_KEY:?fixture requires explicit interpolation}
EOF

PROXY_PRIVATE_KEY=fixture-start docker compose \
    -f "$FIXTURE/docker-compose.yaml" up -d --wait >/dev/null

if ! PROXY_PRIVATE_KEY=fixture-check docker compose \
    -f "$FIXTURE/docker-compose.yaml" ps --status running --quiet | grep -q .; then
    echo "FAIL: teardown fixture stack did not start" >&2
    exit 1
fi

set +e
STOP_OUTPUT="$(env -u PROXY_PRIVATE_KEY "$FIXTURE/scripts/stop-services.sh" --chain local 2>&1)"
STOP_STATUS=$?
set -e

if (( STOP_STATUS != 0 )); then
    printf 'FAIL: stop-services without PROXY_PRIVATE_KEY exited %d\n%s\n' "$STOP_STATUS" "$STOP_OUTPUT" >&2
    exit 1
fi
if PROXY_PRIVATE_KEY=fixture-check docker compose \
    -f "$FIXTURE/docker-compose.yaml" ps --status running --quiet | grep -q .; then
    echo "FAIL: stop-services left the fixture stack running" >&2
    exit 1
fi

echo "PASS: stop-services tears down a Compose stack without a preset PROXY_PRIVATE_KEY"

# Exercise agentvault-up.sh's real EXIT hook without running its deployment.
# The prefix contains setup and trap definitions only; the appended state
# represents a failure after the tracked reference server and gateway start.
UP_FAILURE_FIXTURE="$FIXTURE/scripts/agentvault-up-failure-fixture.sh"
awk '/^lc\(\)/ { exit } { print }' \
    "$PROJECT_DIR/scripts/agentvault-up.sh" > "$UP_FAILURE_FIXTURE"
cat >> "$UP_FAILURE_FIXTURE" <<'EOF'
SERVER_PID=11111
GATEWAY_PID=22222
SERVICES_STARTED=true
false
EOF
chmod +x "$UP_FAILURE_FIXTURE"

set +e
RECOVERY_OUTPUT="$("$UP_FAILURE_FIXTURE" 2>&1)"
RECOVERY_STATUS=$?
set -e

if (( RECOVERY_STATUS == 0 )); then
    echo "FAIL: controlled post-services up failure exited zero" >&2
    exit 1
fi
for expected in \
    "kill 11111 22222" \
    "./scripts/stop-services.sh --chain coston2" \
    "agentvault up" \
    "./scripts/post-build.sh"; do
    if ! grep -Fq -- "$expected" <<<"$RECOVERY_OUTPUT"; then
        printf 'FAIL: post-services up failure omitted recovery guidance %q\n%s\n' \
            "$expected" "$RECOVERY_OUTPUT" >&2
        exit 1
    fi
done

echo "PASS: post-services up failure prints tracked recovery commands"
