# AgentVault Candidate Source Manifest

This is the eventual-commit contract for the judge-clone package. It does not
stage or commit anything; the commit-dependent commands below remain a final
Owner-controlled gate.

## Must include

- Product and authority: `AGENTVAULT_NORTH_STAR.md`, `README.md`,
  `README_AGENTVAULT.md`, `docs/ORCHESTRATOR.md`, `docs/JOURNEY_PLAN.md`,
  `docs/REQUIREMENTS.md`, `docs/EXECUTION_PLAN.md`, `docs/HACKATHON.md`.
- Canonical architecture, MCP, prompts, and live runbooks:
  `docs/ARCHITECTURE.md`, `docs/MCP_SERVER.md`, `docs/PROMPTS.md`,
  `docs/X402_LIVE_DEMO.md`, `docs/SLICE2_LIVE_DEMO.md`.
- Owner and agent surfaces: `go/tools/cmd/agentvault/`,
  `go/tools/cmd/agentvault-gateway/`, `go/tools/cmd/agentvault-mcp/`, and
  `go/tools/cmd/x402-demo/`. The accepted credential and orchestration surface
  also requires `go/tools/cmd/mint-credential/`, `go/tools/cmd/register-extension/`,
  `go/tools/cmd/allow-tee-version/`, `go/tools/cmd/set-governance/`,
  `go/tools/cmd/register-tee/`, `go/tools/cmd/check-tee-state/`, and
  `go/tools/pkg/{agentpay,configs,fccutils,support,contracts,utils,validate}/`.
- Setup and vendor paths: `scripts/agentvault-up.sh`,
  `scripts/agentvault-vendors.sh`, `scripts/setup.sh`,
  `scripts/install-agentvault.sh`, `scripts/setup-x402-reference.sh`,
  `scripts/setup-contract-toolchain.sh`,
  `scripts/x402-server.sh`, `scripts/use-chain.sh`,
  `scripts/start-services.sh`, `scripts/stop-services.sh`,
  `scripts/post-build.sh`,
  `scripts/build-image.sh`, `scripts/generate-bindings.sh`, and
  `scripts/test-checkpoint1-packaging.sh`.
- Safe/canonical configuration: `.env.example`, `.env.coston2.example`, and
  `.env.local.coston` (the safe local Coston template; both private-key fields
  are empty),
  `config/proxy/extension_proxy.coston2.docker.toml.example`,
  `config/coston2/deployed-addresses.json`, `docker-compose.yaml`, and
  `docker-compose.coston2.yaml`.
- Dependency/build declarations: `.gitignore`, `.gitmodules`, `go.mod`,
  `go.sum`, `go/tools/go.mod`, `go/tools/go.sum`, `foundry.toml`,
  `foundry.lock`, `soldeer.lock`, `remappings.txt`, the `lib/forge-std`
  gitlink, `Dockerfile`, and `proxy/Dockerfile`. Soldeer pins official
  OpenZeppelin 5.2.0 to commit
  `acd4ff74de833399287ed6b31b4debf6b2b35527`.
- Required tracked engine/setup baseline: `go/pkg/x402/`, `contracts/`,
  `go/internal/extension/`, `go/cmd/`, `go/pkg/`, `test/`, `scripts/e2e.sh`,
  `scripts/pre-build.sh`, `scripts/full-setup.sh`, `scripts/extension-setup.sh`,
  `scripts/extension-post-setup.sh`, and `scripts/validate-demo.sh`.
- Candidate tests: all `*_test.go` under the included Go source directories,
  the committed Solidity tests under `test/`, and
  `scripts/test-checkpoint1-packaging.sh`.

## Must exclude

- Secrets and concrete runtime config: `.env`, every `.env.*` except exactly
  `.env.example`, `.env.coston2.example`, and `.env.local.coston`,
  `config/extension.env`,
  `config/register-tee.state`, and
  `config/proxy/extension_proxy.coston2.docker.toml`.
- Runtime/generated state: `.agentvault-up/`, `demo-out/`, `node_modules/`,
  `dependencies/`, legacy ignored `lib/openzeppelin-contracts/`, `out/`,
  `cache/`, `dist/`, generated bindings (`autogen.go`, `*.abi`, `*.bin` under
  `go/tools/pkg/contracts/`), build output, and binaries including
  `go/tools/agentvault` and `go/tools/agentvault-mcp`.
- Scratch/evidence/report material: `.superpowers/`, `TASK*_REPORT.md`,
  other local reports/logs, and rejected-attempt evidence that is not already
  part of an accepted tracked authority document.
- Submission-adjacent media: `presentation/`, `social/`, and
  `scripts/SOCIAL_POSTS.md`.
- Rejected custom validation relay: `go/tools/cmd/mcp-e2e/`.
- The generated external dependency checkout itself; the official Flare
  starter belongs outside this repository and is recreated by
  `scripts/setup-x402-reference.sh`.

## Commit-dependent proof

After the Owner creates the candidate commit, run these read-only gates from a
fresh clone of that commit:

```bash
git ls-files --error-unmatch \
  AGENTVAULT_NORTH_STAR.md README.md docs/ORCHESTRATOR.md \
  .gitmodules foundry.toml foundry.lock soldeer.lock remappings.txt \
  lib/forge-std \
  go/tools/cmd/agentvault/main.go go/tools/cmd/agentvault-mcp/main.go \
  go/tools/cmd/agentvault-gateway/main.go go/tools/cmd/x402-demo/main.go \
  go/tools/cmd/mint-credential/main.go go/tools/cmd/register-extension/main.go \
  go/tools/cmd/allow-tee-version/main.go go/tools/cmd/set-governance/main.go \
  go/tools/cmd/register-tee/main.go go/tools/cmd/check-tee-state/main.go \
  go/tools/pkg/agentpay/agentpay.go go/tools/pkg/configs/configs.go \
  go/tools/pkg/fccutils/registration.go go/tools/pkg/support/support.go \
  go/tools/pkg/contracts/sign/sign.go go/tools/pkg/utils/instructions.go \
  go/tools/pkg/validate/checks.go \
  scripts/agentvault-up.sh scripts/agentvault-vendors.sh \
  scripts/setup.sh scripts/install-agentvault.sh \
  scripts/setup-x402-reference.sh scripts/setup-contract-toolchain.sh \
  scripts/generate-bindings.sh scripts/start-services.sh \
  scripts/stop-services.sh .env.example .env.coston2.example \
  .env.local.coston \
  config/proxy/extension_proxy.coston2.docker.toml.example

test "$(git ls-files '.env*' | sort)" = "$(printf '%s\n' \
  .env.coston2.example .env.example .env.local.coston | sort)"

test -z "$(git ls-files -- .env .agentvault-up demo-out dependencies \
  lib/openzeppelin-contracts \
  go/tools/agentvault go/tools/agentvault-mcp go/tools/cmd/mcp-e2e \
  'go/tools/pkg/contracts/*/autogen.go' \
  'go/tools/pkg/contracts/*/*.abi' 'go/tools/pkg/contracts/*/*.bin' \
  presentation social 'TASK*_REPORT.md')"

git submodule status --cached lib/forge-std | grep -Eq \
  '^[ +]?bf647bd6046f2f7da30d0c2bf435e5c76a780c1b lib/forge-std( |$)'

git status --short
git diff --stat -- go/pkg/x402 contracts go/internal/extension
bash scripts/test-checkpoint1-packaging.sh
./scripts/setup-contract-toolchain.sh --check
```

The proof is closed only when the required paths resolve from the candidate
commit, every forbidden query is empty, the fresh clone remains clean after
preflight/tests, and the frozen-tree diff is empty.
