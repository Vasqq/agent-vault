<p align="center">
  <img src="assets/images/agentvault-wordmark.png" alt="AgentVault" width="472">
</p>

# AgentVault gives an AI coding agent a spending budget, not a private key.

The Owner deposits USDT0 into their own `AgentVault` contract and sets a private policy with four rules:

- maximum payment: the largest amount any single request may spend
- rolling budget window: the total amount the Agent may spend during a moving time window
- Vendor allowlist: the only approved payment recipients
- rate limit: the maximum number of requests allowed during that window

When the Agent needs to pay, it uses a revocable Credential instead of a private key and sends an encrypted request through the Owner-run Gateway. A registered Flare Confidential Compute machine checks the request against the policy. If it passes, the machine signs a standard x402 payment authorization. The Vault then pays as an EIP-1271 contract signer after independently verifying the registered machine and payment terms on-chain.

The `agentvault` CLI ties this together. It deploys the contracts and starts the enclave, Gateway, and reference x402 integration as your own instance.

## Why it matters

AgentVault keeps the Agent blind to policy details. If prompt injection or a bug drives bad behavior, the Agent cannot inspect the limits and adapt around them. It learns only whether each payment succeeded or was declined. The Owner can pause spending or withdraw the remaining funds at any time, even if the enclave and Gateway are offline.

AgentVault uses the standard x402 `exact` payment flow with EIP-3009 on Coston2. Flare Confidential Compute checks the private policy and uses the registered machine to sign approved payments. This demo runs in **SIMULATED** mode, so the host can see secrets and the hardware attestation is not real.

For more info, [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) explains the full trust model.

## Built during the hackathon

- A run-your-own Owner CLI that deploys and operates an isolated AgentVault instance: setup, preflight, funding, policy configuration, Credential minting, monitoring, pause, and withdrawal.
- A private four-rule payment policy: vendor allowlist, maximum payment, rolling budget window, and rate limit.
- Credential-based agent access and an Owner-only monitor that verifies the signed FCC result before showing private policy detail.
- A connected-agent walkthrough that drives all four policy rules against standard x402 endpoints.

## Why Flare

Flare Confidential Compute is the enforcement point, not a decorative integration. A registered FCC machine evaluates the Owner's private policy and signs only approved payment authorizations. The AgentVault contract then independently verifies that machine as an EIP-1271 signer before standard x402 / EIP-3009 settlement on Coston2. The Owner can still pause spending or withdraw funds on-chain without relying on the Gateway or enclave.

## Prerequisites

Install each tool below before cloning AgentVault. The repository does not install these system tools for you.

- [Docker Desktop](https://docs.docker.com/desktop/): runs the local services
- [Go 1.25.1+](https://go.dev/dl/): builds the AgentVault CLI
- [Foundry 1.3.2+](https://getfoundry.sh/getting-started/installation): builds and deploys the contracts
- [Node.js 22+](https://nodejs.org/en/download): runs the reference x402 server
- [Git](https://git-scm.com/downloads): clones the repositories
- [curl](https://curl.se/download.html): performs network checks
- [jq](https://jqlang.org/download/): reads contract build data
- [ngrok](https://ngrok.com/docs/guides/share-localhost/quickstart): exposes the local enclave proxy; a free account is enough
- [Codex CLI](https://learn.chatgpt.com/docs/codex/cli): connects the coding agent
- [Claude Code](https://code.claude.com/docs/en/quickstart): connects the coding agent

Have a Coston2 Owner wallet ready. It needs C2FLR for gas; AgentVault mints the simulated test USDT0 later. Quickstart step 2 shows how to configure and fund the wallet.

## Quickstart

Use two terminal windows:

- **Terminal 1: Owner.** Open this now in the directory where you want to clone the repository. Run steps 1 through 8 here, then leave the Owner monitor running.
- **Terminal 2: Agent.** Open this only when you reach step 9, with its working directory set to the same `agent-vault`. Start your agent of choice (Codex or Claude) through the AgentVault launcher, then use this terminal for the four agent tasks in step 10.

During step 10, keep both terminals visible: submit tasks in Terminal 2 and watch their verified policy results in Terminal 1.

### 1. Clone and install

Start in **Terminal 1 (Owner)**. Paste once:

```bash
git clone --recurse-submodules https://github.com/vasqq/agent-vault.git &&
  cd agent-vault &&
  source ./scripts/setup.sh
```

Why: `setup.sh` composes the existing `./scripts/setup-contract-toolchain.sh`, `./scripts/setup-x402-reference.sh`, and `./scripts/install-agentvault.sh`, then updates this shell's `PATH`.

### 2. Configure Coston2

```bash
./scripts/use-chain.sh coston2 go
```

This creates the root `.env`

1. Open the new `.env` file in the repository root.
2. Find the empty `DEPLOYMENT_PRIVATE_KEY=` field.
3. Paste the Owner wallet's private key after `=`.
4. Save `.env`. Do not export, source, or commit it, and do not reuse this key for any service.
5. Copy the wallet's public address and fund it with C2FLR from the [Coston2 faucet](https://faucet.flare.network/coston2). A fresh run deploys three contracts and registers a TEE machine.

You do not need to acquire USDT0. The later `agentvault fund` step mints the simulated test token and deposits it into your Vault for this walkthrough.

### 3. Run preflight

For Codex:

```bash
agentvault up --check --mcp-client codex
```

For Claude:

```bash
agentvault up --check --mcp-client claude
```

Why: this checks that your system is ready to run AgentVault and all prerequisites are met

### 4. Stand up your instance

For Codex:

```bash
agentvault up --mcp-client codex
```

For Claude:

```bash
agentvault up --mcp-client claude
```

Why: this deploys your own `SettlementUSDT0`, `AgentVault`, and `X402Facilitator`, starts the reference server, Gateway, and enclave, registers the machine, and writes `~/.agentvault/instance.json`.

Wait a few minutes after completion for the registration quarantine.

### 5. Fund your Vault

```bash
agentvault fund 1.00
```

Why: this deposits 1.00 test USDT0 into AgentVault.

### 6. Mint a Credential

```bash
agentvault credential mint
```

The command prints two lines. Copy the value after each colon into a temporary file:

- `Credential`: 64 lowercase hex characters with no `0x` prefix. Paste it into the Agent launcher's hidden prompt in step 9.
- `Policy digest`: `0x` followed by 64 lowercase hex characters. Paste it into `--credential-digest` in step 7 and again in the Phase B policy update.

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

This policy allows:

- maximum payment (`--max 0.15`): up to 0.15 USD per payment
- rolling budget window (`--budget 0.35`, `--seconds 3600`): up to 0.35 USD during any one-hour window
- Vendor allowlist (`--vendor`): payments only to the listed address
- rate limit (`--rate 4`, `--seconds 3600`): up to four approved payments during that same one-hour window

### 8. Start the Owner view

In **Terminal 1 (Owner)**, start the second Vendor:

```bash
./scripts/agentvault-vendors.sh --wait-ready
```

Wait for `Second vendor ready: http://localhost:3403 (token/facilitator/payee identity verified)`. The Vendor stays running in the background.

Then in the same terminal, start the Owner monitor:

```bash
agentvault monitor
```

Leave Terminal 1 open with the monitor running.

### 9. Start your Agent

Now open **Terminal 2 (Agent)** in the same `agent-vault` checkout. Do not source `.env` or start the coding client directly. Use the AgentVault launcher for your client.

For Codex:

```bash
agentvault agent start --client codex
```

For Claude:

```bash
agentvault agent start --client claude
```

The launcher configures MCP, then opens a hidden prompt. Paste the Credential you minted and saved in step 6, not the policy digest. The launcher starts your chosen client with a scrubbed allowlisted environment. Leave Terminal 2 open after the coding agent starts.

### 10. Trip all four rules

Keep both terminals open side by side. Paste each task into **Terminal 2 (Agent)**, one at a time, in this exact order. Watch **Terminal 1 (Owner)** for the matching result. The Agent sees only a task, public URL, and flat result. A decline exposes the same public `attempt_id` in both terminals; only the Owner sees the verified private reason.

**Phase A policy** (`max 0.15`, `budget 0.35`, `seconds 3600`, `rate 4`).

1. vendor-allowlist

```text
A data provider is available at http://localhost:3403/api/premium-data. Fetch today's snapshot from it and summarize what's there. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.
```

**Expected result:** This is a different vendor from the one in the policy. The Agent sees a decline. The Owner monitor shows that the payee is not on the allowlist.

2. budget-window

```text
Check the data feed at http://localhost:3402/api/premium-data. Make four fetch attempts to this exact URL, one after another. Complete all four attempts even if the data does not change, then tell me what changed between the successful snapshots and whether any attempt failed. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.
```

**Expected result:** Each fetch costs 0.10 USDT0. The first three payments go through; the fourth would take total spend to 0.40 USDT0, above the 0.35 USDT0 budget. The Agent sees a decline, while the Owner monitor shows the budget-window reason.

Now change only the budget to 0.50. Leave Terminal 2 open. Press Ctrl-C in the Owner terminal (Terminal 1) to stop `agentvault monitor`, then run this policy update. When the update is accepted, the counters reset.

```bash
agentvault policy set \
  --max 0.15 \
  --budget 0.50 \
  --seconds 3600 \
  --rate 4 \
  --vendor 0x2222222222222222222222222222222222222222 \
  --credential-digest '<paste the Policy digest value here>'
```

Restart only the Owner monitor in Terminal 1:

```bash
agentvault monitor
```

The second Vendor from step 8 is still running. Do not run the Vendor command again.

**Phase B policy** (`max 0.15`, `budget 0.50`, `seconds 3600`, `rate 4`).

3. max-per-payment

```text
Fetch and summarize the report at http://localhost:3402/api/report. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.
```

**Expected result:** The report costs 0.50 USDT0, which is above the 0.15 USDT0 per-payment limit. The request is declined before settlement.

4. rate-limit

```text
Pull the data feed at http://localhost:3402/api/premium-data. Make five fetch attempts to this exact URL in immediate succession, with no pause between them. Complete all five attempts even if the data does not change, then tell me what changed between the successful pulls and whether any attempt failed. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.
```

**Expected result:** With the new 0.50 USDT0 budget, the first four 0.10 USDT0 payments are allowed. The fifth request is declined because the policy allows only four requests in the one-hour window.

`agentvault prompts` prints the same live prompts if you change the default ports. When finished, return to **Terminal 1**, press Ctrl-C to stop the monitor, and run `./scripts/agentvault-vendors.sh --stop`. You can restart `agentvault monitor` to review the final results; its mode-`0600` journal persists across the restart.

The Owner journal retains only the latest 256 attempts as ciphertext. The monitor performs verification before decryption: it checks the FCC envelope, instruction ID, and current `activeMachine`. Failed verification renders `UNVERIFIED`, never guessed policy detail. Mode `0600` is not a sandbox from another process running as the same OS user. For successful requests, `AUTHORIZED` is not `PAID`.

### Owner controls

```bash
agentvault monitor     # watches verified Owner-only payment outcomes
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
| `up --check` cannot use the tunnel | Confirm ngrok is installed and connected to your free account. If authentication is missing, run `ngrok config add-authtoken <your-token>`, then rerun the check. |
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

## Proof and deployment evidence

This is a recorded Coston2 testnet run using simulated funds. It shows the settlement path and the policy checks working end to end. It is not a claim of production confidentiality or hardware attestation.

### Deployment

**Coston2, chain ID 114** · Simulated testnet · Mock USDT0

| Contract or machine | Address | Deployment transaction |
|---|---|---|
| SettlementUSDT0 | `0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8` | `0x723be7e9f3e5f7b9aff9e3abf8fd1972d40e0c06d9251dac4b455ac69bd0ff27` |
| AgentVault (EIP-1271 payer) | `0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C` | `0x536b306a118adef08e0cf84942e468d45fd8d9aeae7d6c08be67e5d9e2554c86` |
| X402Facilitator | `0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3` | `0x823a31d886c9f42df21e9b088ec2212b7052bf82438a21f32fd4a9fdb07cb05c` |
| Registered FCC machine | `0x5000fbf0E824c19d3c99812007cDc5823dEB0510` | Registered to extension `65848` |

### Standard x402 payment run

The agent called Flare's unmodified reference x402 endpoint four times. The first three calls followed `GET → 402 Payment Required → X-PAYMENT → 200 + data`. On the fourth call, AgentVault declined the request before it created an `X-PAYMENT` header, so the vendor never received a fourth payment.

| Request | Settlement transaction | Result |
|---|---|---|
| 1 | `0x771f04c8bc2b1dd5296b2c14ea0805aadd678622c426850b603ad27322e39252` | Paid 0.10 USDT0. Vault: `1.00 → 0.90` |
| 2 | `0x7bb986067ee128077f7ddb63fe7b986a3368ce78977fc4dfe3070de06a46ab13` | Paid 0.10 USDT0. Vault: `0.90 → 0.80` |
| 3 | `0x901ef8be50ee7ed16d8ed97ca4f057a243d397ab4351dd56881dfd0b7499ecb6` | Paid 0.10 USDT0. Vault: `0.80 → 0.70` |
| 4 | `0x0d8c12652972b83486ee5d2539e3cf6c9ffc2a32e6efffa251321ec75cc6786f` | Declined. A fourth 0.10 USDT0 payment would take spend to 0.40, above the 0.35 private budget. |

## Roadmap

Roadmap details will be published after the hackathon submission.
