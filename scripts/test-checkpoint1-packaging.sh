#!/usr/bin/env bash
# Inert fixture tests for the cloneable AgentVault package candidate.
set -uo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FAILURES=0

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  FAILURES=$((FAILURES + 1))
}

require_file() {
  [[ -f "$PROJECT_DIR/$1" ]] || fail "missing required file: $1"
}

require_text() {
  local path="$1" pattern="$2" description="$3"
  grep -Eq -- "$pattern" "$PROJECT_DIR/$path" 2>/dev/null || fail "$description ($path)"
}

forbidden_text() {
  local path="$1" pattern="$2" description="$3"
  if grep -Eiq "$pattern" "$PROJECT_DIR/$path" 2>/dev/null; then
    fail "$description ($path)"
  fi
}

# 1. A clone has a safe, tracked bootstrap template. Test the real script in
# a throwaway checkout so the repository's private .env files are never read.
SAFE_ENV_REL=".env.coston2.example"
require_file "$SAFE_ENV_REL"
if [[ -f "$PROJECT_DIR/$SAFE_ENV_REL" ]]; then
  require_text "$SAFE_ENV_REL" '^CHAIN=coston2$' "safe template does not select Coston2"
  require_text "$SAFE_ENV_REL" '^CHAIN_URL=https://coston2-api\.flare\.network/ext/C/rpc$' "safe template has the wrong Coston2 RPC"
  require_text "$SAFE_ENV_REL" '^LANGUAGE=go$' "safe template does not select Go"
  require_text "$SAFE_ENV_REL" '^MODE=1$' "safe template does not select SIMULATED runtime mode"
  require_text "$SAFE_ENV_REL" '^SIMULATED_TEE=true$' "safe template does not select simulated attestation"
  require_text "$SAFE_ENV_REL" '^DEPLOYMENT_PRIVATE_KEY=$' "safe template does not provide exactly one empty Owner-key field"
  forbidden_text "$SAFE_ENV_REL" '^DEPLOYMENT_PRIVATE_KEY=.+$' "safe template contains a non-empty Owner key"
  forbidden_text "$SAFE_ENV_REL" '^(INITIAL_OWNER|OWNER_ADDRESS|GOVERNANCE_SIGNERS|AGENTVAULT_CREDENTIAL|AGENTVAULT_REPLY_KEY|REPLY_KEY|AUTHORIZATION)=.+' "safe template contains an agent secret or shared Owner identity"

  FIXTURE="$(mktemp -d)"
  trap 'rm -rf "$FIXTURE"' EXIT
  mkdir -p "$FIXTURE/scripts" "$FIXTURE/config/proxy"
  cp "$PROJECT_DIR/scripts/use-chain.sh" "$FIXTURE/scripts/use-chain.sh"
  cp "$PROJECT_DIR/$SAFE_ENV_REL" "$FIXTURE/$SAFE_ENV_REL"
  cp "$PROJECT_DIR/config/proxy/extension_proxy.coston2.docker.toml.example" "$FIXTURE/config/proxy/extension_proxy.coston2.docker.toml.example"
  chmod +x "$FIXTURE/scripts/use-chain.sh"
  if ! (cd "$FIXTURE" && ./scripts/use-chain.sh coston2 go >/dev/null); then
    fail "use-chain.sh cannot materialize .env from the safe tracked template"
  elif ! cmp -s "$FIXTURE/$SAFE_ENV_REL" "$FIXTURE/.env"; then
    fail "use-chain.sh did not materialize the expected safe Coston2 template"
  fi
fi
require_text "scripts/agentvault-up.sh" 'export INITIAL_OWNER="\$OWNER"' "up does not pass the key-derived Owner into the service flow"
require_text "go/tools/cmd/agentvault-gateway/main.go" 'HandleFunc\("/health"' "Gateway lacks a non-mutating health endpoint"
forbidden_text "scripts/agentvault-up.sh" 'curl[^\n]*/relay' "up still probes the mutating Gateway relay endpoint"
require_text "scripts/agentvault-up.sh" 'AGENTVAULT_RELAY_KEY="\$GATEWAY_KEY"' "up does not give Gateway its dedicated service key"
require_text "scripts/agentvault-up.sh" 'AGENTVAULT_VENDOR_KEY="\$VENDOR_KEY"' "up does not give Vendor its separate service key"
require_text "go/tools/cmd/agentvault/up.go" 'Next: agentvault monitor' "finite up does not direct the Owner to monitor"
require_text "scripts/agentvault-up.sh" 'export GOVERNANCE_SIGNERS="\$OWNER"' "up does not pass the key-derived Owner into governance registration"
forbidden_text ".env.example" '^PROXY_PRIVATE_KEY="?(0x)?[0-9a-f]{64}"?$' "tracked example contains a concrete proxy private key"
require_text ".env.example" '^PROXY_PRIVATE_KEY=$' "tracked example does not leave the proxy private key empty"
require_text ".env.local.coston" '^PROXY_PRIVATE_KEY=$' "safe local Coston template does not leave the proxy private key empty"
forbidden_text "scripts/start-services.sh" 'PROXY_PRIVATE_KEY="\$\{PROXY_PRIVATE_KEY:-[^}]+' "start-services retains a concrete proxy-key fallback"
require_text "scripts/start-services.sh" 'PROXY_PRIVATE_KEY.*generate' "manual start-services does not fail actionably when no proxy key is supplied"
require_text "scripts/start-services.sh" 'PROXY_PRIVATE_KEY="\$PROXY_PRIVATE_KEY"[[:space:]]+"\$E2E" start ext-proxy "\$PID_DIR/ext-proxy\.pid" "\$LOG_DIR/ext-proxy\.log"[[:space:]]+"\$BIN_DIR/start-proxy"' "local extension proxy bypasses the established E2E lifecycle"
forbidden_text "docker-compose.yaml" 'PROXY_PRIVATE_KEY=\$\{PROXY_PRIVATE_KEY:-[^}]+' "Docker Compose retains a concrete proxy-key fallback"
require_text "docker-compose.yaml" 'PROXY_PRIVATE_KEY=\$\{PROXY_PRIVATE_KEY:\?' "Docker Compose does not require an explicit proxy key"
require_text "scripts/agentvault-up.sh" 'cast wallet new --json' "up does not generate an ephemeral proxy key"
require_text "scripts/agentvault-up.sh" 'jq -e?r' "up does not capture the generated proxy key without logging it"
require_text "scripts/agentvault-up.sh" 'PROXY_PRIVATE_KEY="\$PROXY_PRIVATE_KEY".*start-services\.sh' "up does not pass the ephemeral proxy key only to the service flow"

# 2. The committed proxy template is the canonical shared testnet config,
# copied directly without an account-request or credential flow.
PROXY_TEMPLATE="config/proxy/extension_proxy.coston2.docker.toml.example"
require_text "$PROXY_TEMPLATE" 'static shared Coston2 testnet' "proxy template is not clearly labelled static shared testnet configuration"
forbidden_text "$PROXY_TEMPLATE" '<indexer-db-(host|name|user|password)>' "proxy template still contains indexer placeholders"
require_text "$PROXY_TEMPLATE" '^initial_signing_policy_offset = 0$' "proxy template does not carry the proven working offset"
require_text "scripts/use-chain.sh" 'extension_proxy\.coston2\.docker\.toml\.example' "use-chain does not materialize the canonical proxy template"
require_text "README.md" 'agentvault up --mcp-client claude' "README drops the selected MCP client between preflight and up"
require_text "README.md" 'agentvault up --reuse --mcp-client codex' "README does not preserve an alternate MCP client on reuse"
require_text "README.md" 'static shared Coston2 testnet configuration' "README does not use the approved shared-indexer wording"
forbidden_text "README.md" "hackathon's read-only shared testnet settings" "README infers unsupported read-only DB permissions"
forbidden_text "README.md" 'request(ing)? (an )?(account|credential)|Flare support grants' "README still sends judges through an indexer account/credential flow"

# 3. The reference server is installed outside this source tree and every
# launcher validates the exact official commit and source before execution.
require_text "README.md" 'Node\.js 22\+' "README does not require the Node version needed by the pinned x402 dependency graph"
forbidden_text "README.md" 'Node\.js 18\+' "README still promises unsupported Node.js 18+"
SETUP_REL="scripts/setup-x402-reference.sh"
require_file "$SETUP_REL"
if [[ -f "$PROJECT_DIR/$SETUP_REL" ]]; then
  require_text "$SETUP_REL" 'a094d7c806641ec1429dec0c81748e9f117ac718' "setup does not pin the official reference commit"
  require_text "$SETUP_REL" 'https://github\.com/flare-foundation/flare-hardhat-starter(\.git)?' "setup does not pin the official repository"
  require_text "$SETUP_REL" 'npx --yes yarn@1\.22\.22 install --frozen-lockfile' "setup does not use pinned frozen Yarn install"
  require_text "$SETUP_REL" 'Node\.js 22\+' "setup does not fail fast on the pinned dependency graph's Node minimum"
  require_text "$SETUP_REL" 'scripts/x402/server\.ts' "setup does not verify the reference server source"
  require_text "$SETUP_REL" '--check' "setup has no read-only dependency verification mode"
  source_link_parent="$(mktemp -d)"
  ln -s "$PROJECT_DIR" "$source_link_parent/agent-vault"
  inside_output="$(cd "$source_link_parent/agent-vault" && bash "$SETUP_REL" --check --repo ./generated-reference 2>&1 || true)"
  grep -Fq 'checkout must live outside the AgentVault source tree' <<<"$inside_output" \
    || fail "setup does not reject a relative in-repository dependency checkout from a symlinked source root"
  outside_output="$(cd "$source_link_parent/agent-vault" && bash "$SETUP_REL" --check --repo "$source_link_parent/external-reference" 2>&1 || true)"
  grep -Fq 'reference checkout missing' <<<"$outside_output" \
    || fail "setup does not permit an external dependency checkout from a symlinked source root"
  rm -rf "$source_link_parent"
fi
require_text "scripts/x402-server.sh" 'setup-x402-reference\.sh' "x402 launcher does not use the reproducible setup/verification mechanism"
forbidden_text "scripts/x402-server.sh" 'SERVER_REPO:-\$PROJECT_DIR/\.\./flare-hardhat-starter' "x402 launcher still defaults to an undocumented sibling checkout"
require_text "scripts/agentvault-vendors.sh" 'x402-server\.sh' "vendor launcher does not reuse the verified reference launcher"

# 4. Foundry dependencies and generated Go bindings have a pinned, repeatable
# bootstrap. Installed dependencies and generated outputs remain ignored.
for rel in .gitmodules foundry.lock foundry.toml soldeer.lock remappings.txt scripts/setup-contract-toolchain.sh scripts/generate-bindings.sh; do
  require_file "$rel"
done
require_text "foundry.toml" 'libs = \["lib", "dependencies"\]' "Foundry does not search the generated Soldeer dependency directory"
require_text "foundry.toml" '"@openzeppelin-contracts" = \{ version = "5\.2\.0", git = "https://github\.com/OpenZeppelin/openzeppelin-contracts\.git", rev = "acd4ff74de833399287ed6b31b4debf6b2b35527" \}' "Foundry config does not pin official OpenZeppelin 5.2.0 at the exact commit"
require_text "soldeer.lock" '^name = "@openzeppelin-contracts"$' "Soldeer lock omits OpenZeppelin"
require_text "soldeer.lock" '^rev = "acd4ff74de833399287ed6b31b4debf6b2b35527"$' "Soldeer lock does not pin the exact OpenZeppelin commit"
require_text "remappings.txt" '^@openzeppelin/contracts/=dependencies/@openzeppelin-contracts-5\.2\.0/contracts/$' "OpenZeppelin remapping does not target the pinned Soldeer dependency"
require_text ".gitmodules" '^[[:space:]]*path = lib/forge-std$' "forge-std submodule path is not declared"
require_text ".gitmodules" '^[[:space:]]*url = https://github\.com/foundry-rs/forge-std$' "forge-std submodule origin is not official"
require_text "foundry.lock" '"rev": "bf647bd6046f2f7da30d0c2bf435e5c76a780c1b"' "forge-std lock does not retain the existing exact commit"
require_text ".gitignore" '^dependencies/$' "installed Soldeer dependencies are not ignored"
require_text "scripts/setup-contract-toolchain.sh" '--check' "contract setup has no read-only verification mode"
require_text "scripts/setup-contract-toolchain.sh" 'generate-bindings\.sh' "contract setup does not reuse the binding generator"
require_text "README.md" 'jq' "README omits jq from prerequisites"
require_text "README.md" 'setup-contract-toolchain\.sh' "README does not bootstrap Foundry dependencies and bindings"

# 5. README builds externally and the candidate manifest is concrete.
forbidden_text "README.md" 'go build -o (\./)?agentvault(-mcp)? ' "README still builds a binary in go/tools"
require_text "README.md" 'AGENTVAULT_BIN_DIR' "README does not build/install into an external user bin directory"

MANIFEST="docs/CANDIDATE_SOURCE_MANIFEST.md"
require_file "$MANIFEST"
if [[ -f "$PROJECT_DIR/$MANIFEST" ]]; then
  for heading in 'Must include' 'Must exclude' 'Commit-dependent proof'; do
    require_text "$MANIFEST" "^## ${heading}$" "candidate manifest is missing the ${heading} group"
  done
  for path in \
    AGENTVAULT_NORTH_STAR.md docs/ORCHESTRATOR.md docs/JOURNEY_PLAN.md \
    docs/REQUIREMENTS.md docs/EXECUTION_PLAN.md docs/HACKATHON.md \
    docs/ARCHITECTURE.md docs/MCP_SERVER.md docs/PROMPTS.md \
    go/tools/cmd/agentvault/ go/tools/cmd/agentvault-gateway/ \
    go/tools/cmd/agentvault-mcp/ go/tools/pkg/agentpay/ \
    scripts/agentvault-up.sh scripts/agentvault-vendors.sh \
    scripts/setup.sh scripts/install-agentvault.sh scripts/setup-x402-reference.sh scripts/setup-contract-toolchain.sh scripts/use-chain.sh \
    scripts/start-services.sh scripts/stop-services.sh scripts/post-build.sh docker-compose.yaml \
    go/tools/go.mod go/tools/go.sum .gitignore .env.coston2.example \
    .env.local.coston .gitmodules foundry.lock foundry.toml soldeer.lock remappings.txt \
    lib/forge-std go/tools/cmd/x402-demo go/tools/cmd/mint-credential \
    go/tools/cmd/register-extension go/tools/cmd/allow-tee-version \
    go/tools/cmd/set-governance go/tools/cmd/register-tee go/tools/cmd/check-tee-state \
    go/tools/pkg/agentpay go/tools/pkg/configs go/tools/pkg/fccutils go/tools/pkg/support \
    go/tools/pkg/contracts go/tools/pkg/utils go/tools/pkg/validate \
    config/proxy/extension_proxy.coston2.docker.toml.example; do
    grep -Fq "$path" "$PROJECT_DIR/$MANIFEST" || fail "candidate manifest omits required path: $path"
  done
  for excluded in '.env' '.agentvault-up/' 'demo-out/' 'TASK*_REPORT.md' 'go/tools/cmd/mcp-e2e/' 'presentation/' 'social/' 'dependencies/' 'lib/openzeppelin-contracts/' 'autogen.go'; do
    grep -Fq "$excluded" "$PROJECT_DIR/$MANIFEST" || fail "candidate manifest omits forbidden class: $excluded"
  done
  require_text "$MANIFEST" "git ls-files '\.env\*'" "candidate manifest does not prove the exact tracked env-file allowlist"
  require_text "$MANIFEST" 'git submodule status.*lib/forge-std' "candidate manifest does not prove the forge-std gitlink"
fi

if (( FAILURES > 0 )); then
  printf '%d checkpoint-1 packaging assertion(s) failed\n' "$FAILURES" >&2
  exit 1
fi
printf 'PASS: checkpoint-1 cloneable-package fixtures\n'
