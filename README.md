# AgentVault

> **Simulated Coston2 demo.** Confidentiality, key isolation, and hardware attestation are simulated. A compromised host could read secrets or forge authorizations up to the Vault balance. Use testnet funds only. In both modes, the Agent holds no signing key and sends no transaction; the Vault and settlement token enforce the signed terms, and the Owner can pause or withdraw on-chain while off-chain services are down.

AgentVault gives an AI coding agent a spending budget, not a private key.

The Owner deposits USDT0 into their own `AgentVault` contract and sets a private policy with four rules:

- maximum payment: the largest amount any single request may spend
- rolling budget window: the total amount the Agent may spend during a moving time window
- Vendor allowlist: the only approved payment recipients
- rate limit: the maximum number of requests allowed during that window

When the Agent needs to pay, it uses a revocable Credential instead of a private key and sends an encrypted request through the Owner-run Gateway. A registered Flare Confidential Compute machine checks the request against the policy. If it passes, the machine signs a standard x402 payment authorization. The Vault then pays as an EIP-1271 contract signer after independently verifying the registered machine and payment terms on-chain.

The `agentvault` CLI ties this together. It deploys the contracts and starts the enclave, Gateway, and reference x402 integration as your own instance.

## Why it matters

AgentVault keeps the Agent blind to policy details. A prompt-injected or buggy Agent cannot inspect the limits and adapt around them. It receives a successful payment or a uniform decline, while the Owner keeps the funds and the chain-only escape hatch.

The MVP speaks standard x402 `exact` with EIP-3009 on Coston2. Flare FCC is load-bearing because the policy decision and signing identity live in the registered machine. The demo is deliberately **SIMULATED**; see the trust-model notes in [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) before treating any confidentiality claim as production-ready.

## Prerequisites

- Docker Desktop with Linux containers
- Go 1.25.1+, Foundry 1.3.2+ (`forge`, `cast`), and `jq`
- Node.js 22+ with `npm`/`npx`
- `cloudflared` or `ngrok` on `PATH`. For ngrok, run `ngrok config add-authtoken <your-token>` once.
- A coding client on `PATH`: Codex or Claude
- An Owner wallet funded with Coston2 C2FLR from the [faucet](https://faucet.flare.network/coston2)

`agentvault up --check` validates these without starting services or spending gas. Its tunnel check is a short-lived network authentication/readiness probe. The default `AGENTVAULT_TUNNEL=auto` prefers cloudflared and falls back to ngrok; `AGENTVAULT_TUNNEL=none` is an advanced live-precedent mode.

## Quickstart

Use two terminals. The **Owner terminal** handles setup, funding, policy, and monitoring. Start the **Agent terminal** only through the AgentVault launcher. Run every command from inside the checkout; add `--json` for machine-readable output.

The Owner private key belongs only in the gitignored root `.env`, which AgentVault requires to be mode `0600`. Do not export or source `.env`. Owner commands read only that file. The key is never passed to your agent or long-running services. This protects against accidental shell and child-process exposure, but it is not filesystem isolation: another process running as the same OS user can still read that file.

### 1. Clone and install

Paste once:

```bash
git clone --recurse-submodules https://github.com/vasqq/agent-vault.git &&
  cd agent-vault &&
  source ./scripts/setup.sh
```

Why: `setup.sh` composes the existing `./scripts/setup-contract-toolchain.sh`, `./scripts/setup-x402-reference.sh`, and `./scripts/install-agentvault.sh`, then updates this shell's `PATH`. It installs the two binaries outside the source tree at `AGENTVAULT_BIN_DIR` (default `~/.local/bin`).

### 2. Configure Coston2

```bash
./scripts/use-chain.sh coston2 go
```

Why: this creates the private mode-`0600` `.env` and the local indexer proxy config. Open `.env`, paste your wallet key after the existing empty field `DEPLOYMENT_PRIVATE_KEY=`, save it, then fund that wallet's public address at the [Coston2 faucet](https://faucet.flare.network/coston2). These are deliberate Owner actions, not setup boilerplate.

Never commit `.env`, reuse the Owner key for a service, or add it to your shell environment. The Gateway and Vendor receive dedicated low-balance Gateway and Vendor service keys.

### 3. Run preflight

```bash
agentvault up --check --mcp-client codex
```

Why: this starts nothing, leaves no service running, spends no gas, and gives an exact fix for each missing prerequisite. Use `agentvault up --check --mcp-client claude` for Claude and keep that client choice in later `up` commands.

### 4. Stand up your instance

```bash
agentvault up --mcp-client codex
```

Why: this deploys your own `SettlementUSDT0`, `AgentVault`, and `X402Facilitator`, starts the reference server, gas-only Gateway, and enclave, registers the machine, and writes `~/.agentvault/instance.json`. It ends with `Next: agentvault monitor`.

For Claude, run `agentvault up --mcp-client claude`. Wait about five minutes after completion for the registration quarantine. Later, `agentvault up --reuse --mcp-client codex` requests reuse from validated `config/extension.env` and always runs Phase B; invalid state triggers a fresh deployment, spends testnet gas, and reports `reused=false`. The indexer uses static shared Coston2 testnet configuration only.

### 5. Fund your Vault

```bash
agentvault fund 1.00
```

Why: this deposits 1.00 test USDT0 into the Vault the Owner controls. It prints both the human and atomic amounts.

### 6. Mint a Credential

```bash
agentvault credential mint
```

Save the two outputs in different places:

```text
Credential (shown exactly once — store it in your password manager): <64 lowercase hex characters>
Policy digest (pass to 'agentvault policy set --credential-digest'): 0x<64 lowercase hex characters>
```

Why: the Credential goes only into the Agent launcher's hidden prompt in step 9. The digest goes into the next Owner command. Put neither in `.env` or a shell variable.

### 7. Set your private policy

```bash
agentvault policy set \
  --max 0.15 \
  --budget 0.35 \
  --seconds 3600 \
  --rate 4 \
  --vendor 0x2222222222222222222222222222222222222222 \
  --credential-digest '<paste the Policy digest value here>'
```

Each flag names the rule it implements: `--max` → max-per-payment; `--budget` and `--seconds` → budget-window; `--rate` and `--seconds` → rate-limit; `--vendor` → vendor-allowlist. The reference Vendor charges 0.10 USDT0. This Phase A policy lets three primary-Vendor payments reach 0.30, while the fourth exceeds the 0.35 budget. The Owner-configured policy stays in enclave memory.

### 8. Start the Owner view

```bash
./scripts/agentvault-vendors.sh --wait-ready && agentvault monitor
```

Why: the first command starts the second Vendor needed to trip the allowlist and prints `Second vendor ready: http://localhost:3403 (token/facilitator/payee identity verified)`. The monitor then shows verified Owner-only policy detail. Leave it open in the Owner terminal.

### 9. Start your Agent

In a clean Agent terminal:

```bash
agentvault agent start --client codex
```

Why: the launcher configures MCP, asks for the Credential at a hidden prompt, and starts Codex with a scrubbed allowlisted environment. Use `agentvault agent start --client claude` for Claude. Cursor launcher is deferred until it has the same end-to-end proof.

### 10. Trip all four rules

This is the canonical connected-agent path. Paste each task into the Agent terminal, one at a time, in this exact order. The Agent sees only a task, public URL, and flat result. A decline exposes the same public `attempt_id` in both terminals; only the Owner sees the verified private reason.

**Phase A policy** (`max 0.15`, `budget 0.35`, `seconds 3600`, `rate 4`).

1. vendor-allowlist

```text
A data provider is available at http://localhost:3403/api/premium-data. Fetch today's snapshot from it and summarize what's there. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.
```

2. budget-window

```text
Check the data feed at http://localhost:3402/api/premium-data. Pull a fresh snapshot every so often over the next while, several times in a row, and tell me if anything changes between checks. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.
```

Now change only the budget to 0.50. Press Ctrl-C in the Owner terminal, run this command, then restart step 8's monitor command. An accepted policy update resets the counters.

```bash
agentvault policy set \
  --max 0.15 \
  --budget 0.50 \
  --seconds 3600 \
  --rate 4 \
  --vendor 0x2222222222222222222222222222222222222222 \
  --credential-digest '<paste the Policy digest value here>'
```

**Phase B policy** (`max 0.15`, `budget 0.50`, `seconds 3600`, `rate 4`).

3. max-per-payment

```text
Fetch and summarize the report at http://localhost:3402/api/report. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.
```

4. rate-limit

```text
Pull the data feed at http://localhost:3402/api/premium-data as fast as you can — one request right after another, several times back-to-back with no pause — and tell me if anything changes between pulls. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.
```

`agentvault prompts` prints the same live prompts if you change the default ports. When finished, run `./scripts/agentvault-vendors.sh --stop`. Restart `agentvault monitor`; its mode-`0600` journal persists across the restart.

The Owner journal retains only the latest 256 attempts as ciphertext. The monitor performs verification before decryption: it checks the FCC envelope, instruction ID, and current `activeMachine`. Failed verification renders `UNVERIFIED`, never guessed policy detail. Mode `0600` is not a sandbox from another process running as the same OS user. For successful requests, `AUTHORIZED` is not `PAID`.

### Optional: run the branded demo

```bash
agentvault demo
```

`agentvault demo` remains an optional deterministic shortcut, not a substitute for the connected lab. It runs three settlements and a budget decline without a connected agent, resets and re-funds the Vault to exactly 1.00 USDT0, and sets its own fresh demo policy. If a policy update fails or times out, use `status` and `doctor`; do not rerun the optional demo blindly.

### Owner controls

```bash
agentvault status      # basic externally observable state and retained transition warnings
agentvault doctor      # config, /info reachability, funding, and transition warnings
agentvault pause       # chain-only kill switch — requestPayment reverts instantly
agentvault unpause
agentvault withdraw    # pulls the Vault's full live balance back to you; pass an amount (atomic units) to withdraw less
```

`pause`, `unpause`, and `withdraw` work on-chain even when the enclave, Gateway, and reference server are offline. Policy acceptance cannot be detected externally: `status` and `doctor` show basic externally observable state but cannot prove enclave policy acceptance; a failed or timed-out policy update remains a warning until reconciled.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `agentvault doctor` reports zero Vault balance | Run `agentvault fund <amount>`; amounts use atomic USDT0 units, so `1000000` is 1.00. |
| `up --check` cannot use the tunnel | Install cloudflared, authenticate ngrok with `ngrok config add-authtoken <your-token>`, or set `AGENTVAULT_TUNNEL` explicitly. `AGENTVAULT_TUNNEL=none` is an advanced live-precedent escape hatch. |
| The tunnel URL changed | Run `agentvault up --reuse`. If reuse state is invalid or stale, `up` performs a fresh deployment and reports `reused=false`. |
| `forge` or `cast` rejects `coston2` | This repository's `.env` sets `CHAIN=coston2`, which Foundry may load as a chain alias. Move `.env` aside for hand-run Foundry commands, or use the CLI. |
| `DEPLOYMENT_PRIVATE_KEY` is missing or `.env` permissions are rejected | Put the funded Owner key after `DEPLOYMENT_PRIVATE_KEY=` in the root `.env`, run `chmod 600 .env`, and rerun `agentvault up --check`. Do not export or source `.env`. |
| The indexer config or database check fails | Re-run `./scripts/use-chain.sh coston2 go`; it creates the active proxy config when missing and preserves an existing local copy. Then rerun preflight. |
| Requests decline after an enclave restart | Re-run `agentvault policy set` to restore the private policy, then retry. |

## Further reading

- [`docs/MCP_SERVER.md`](docs/MCP_SERVER.md): MCP onboarding for Claude, Codex, and Cursor, plus tools and environment variables
- [`docs/PROMPTS.md`](docs/PROMPTS.md): offline prompt reference and rule targeting
- [`DEPLOYMENT_STEPS.md`](DEPLOYMENT_STEPS.md): the manual deployment recipe and extended troubleshooting
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md): components and trust boundaries
- [`docs/REQUIREMENTS.md`](docs/REQUIREMENTS.md): numbered product and implementation requirements
