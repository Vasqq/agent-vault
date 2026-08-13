# AgentVault

> **This is a SIMULATED demo on Coston2 testnet.** Confidentiality and hardware
> attestation are simulated, not real — a compromised host could read secrets
> and forge payment authorizations up to whatever balance your Vault holds.
> Nothing in this document claims otherwise. What DOES hold, in both modes:
> your agent never holds a signing key and never sends a transaction itself;
> the Vault and the settlement token independently enforce the signed terms
> plus replay/window checks; and you, the Owner, can pause or withdraw
> on-chain at any time, even with the enclave and gateway offline. Fund your
> Vault with testnet amounts only, sized to what you're comfortable losing to
> a compromised host.

[What this is](#what-this-is) · [The two edges](#the-two-edges-that-make-this-different) · [Prerequisites](#prerequisites) · [Quickstart](#quickstart) · [Troubleshooting](#troubleshooting) · [Further reading](#further-reading)

---



## What this is

AgentVault is a non-custodial spending vault for AI coding agents. You (the
Owner) deposit testnet funds into your own `AgentVault` contract on Coston2
and write a private four-rule spending policy — max per payment, a rolling
budget window, a rate limit, and a vendor allowlist. Your agent pays standard
x402 endpoints from that vault; it holds no signing key and sends no
transaction itself. A Flare Confidential Compute (FCC) machine decrypts and
evaluates your policy on every request and signs a payment authorization only
if every rule passes; the Vault and the settlement token then enforce the
signed terms and replay/window checks independently, on-chain.

This repo's `agentvault` CLI (`go/tools/cmd/agentvault`) is how you run all of
that as your OWN instance — your own contracts, your own enclave, your own
policy — end to end from a terminal. Run `agentvault --help` any time to see
the full command tree; every command below is a real, verified subcommand of
that same binary.

## The two edges that make this different

**Agent-blind.** Your agent can't see or reason about your limits — so it
can't be prompt-injected into working around them. It gets back `PAID` or a
flat `DECLINED` with a public `attempt_id`, never a rule name, a budget, or a counter. `agentvault prompts` (Quickstart step 10) proves this directly: the exact same plain task
prompt either succeeds or fails depending on your private policy, and the
prompt text itself never changes.

**Decentralized FCC.** The policy check is enforced inside a Flare
confidential-compute machine, not on our servers — there's no backend of
ours that can read your policy or forge a signature on its own. The Vault
verifies the machine's signature on-chain, against Flare's own TEE registry,
before it ever acts on it.

## Prerequisites

- **Docker Desktop** (Linux containers) — runs the enclave locally.
- **Go 1.25.1+**, **Foundry 1.3.2+** (`forge`, `cast`), and `jq` — install
the pinned Solidity dependency, generate Go bindings, build the CLI, and
deploy contracts.
- **Node.js 22+** with `npm`/`npx` — installs the pinned Flare reference x402
server outside this repository.
- An **Owner key whose address is funded with C2FLR**. The CLI reads the key
through a hidden prompt; it must not be stored in the repository `.env`, exported,
or passed to background services. Get testnet funds at the
[Coston2 faucet](https://faucet.flare.network/coston2).
Fund it generously: one `agentvault up` run deploys three contracts and
registers a TEE machine.
- `cloudflared`**, or** `ngrok` on your `PATH`. The default
`AGENTVAULT_TUNNEL=auto` prefers cloudflared, then falls back to ngrok.
If using ngrok, run `ngrok config add-authtoken <your-token>` once.
`agentvault up --check` performs a short-lived network authentication/readiness probe,
then closes and reaps it; the check leaves no service running and spends no gas.
Set explicit `cloudflared` or `ngrok` to require that exact tool; the
advanced live-precedent escape hatch `AGENTVAULT_TUNNEL=none` needs neither.
- The committed **static shared Coston2 indexer configuration**, materialized
at `config/proxy/extension_proxy.coston2.docker.toml`. It contains the
static shared Coston2 testnet configuration, never your Owner key,
AgentVault Credential, reply key, or Authorization.
- One supported coding client on `PATH`: `codex` or `claude`. Both launch through
the same scrubbed allowlisted environment. Cursor launcher is deferred.



## Quickstart

Use two terminals. The **Owner terminal** runs setup and `agentvault monitor`;
the **Agent terminal** is started only with `agentvault agent start`. Never source
repository secrets into either shell. Owner commands request the Owner key through a
hidden prompt, and the launcher requests the Credential through a separate hidden
prompt. Run commands from inside your `agent-vault` checkout (any subdirectory works).
Every command also accepts a global `--json` flag for machine-readable output; the
examples below show the human-readable form.

```text
Owner terminal: agentvault up → agentvault fund → agentvault credential mint → agentvault policy set → agentvault monitor
Agent terminal: agentvault agent start --client codex
            or: agentvault agent start --client claude
```



### 1. Clone and build the CLI

```bash
git clone --recurse-submodules https://github.com/vasqq/agent-vault.git
cd agent-vault

./scripts/setup-contract-toolchain.sh
./scripts/setup-x402-reference.sh
./scripts/install-agentvault.sh
export PATH="${AGENTVAULT_BIN_DIR:-${XDG_BIN_HOME:-$HOME/.local/bin}}:$PATH"
```

The contract setup installs official OpenZeppelin 5.2.0 at the exact pinned
commit under ignored `dependencies/`, runs `forge build`, and regenerates the
ignored ABI/bytecode/Go binding through `scripts/generate-bindings.sh`. Run
`./scripts/setup-contract-toolchain.sh --check` for read-only integrity and
binding-readiness verification. The installer builds `agentvault` and
`agentvault-mcp` into the external bin directory shown above; it does not modify your
shell, so keep the single `export PATH=...` line.

### 2. Prepare the safe Coston2 configuration and fund the Owner address

```bash
./scripts/use-chain.sh coston2 go
```

The tracked template contains no key or shared Owner identity. Generate an Owner key in
the wallet you control and fund its public address with C2FLR at the Coston2 faucet.
Keep the raw key in your password manager or wallet until the CLI hidden prompt asks for
it. Do not add it to `.env` or any file in this checkout.

Then set up the indexer proxy config (see [Prerequisites](#prerequisites)):

```bash
cp config/proxy/extension_proxy.coston2.docker.toml.example \
   config/proxy/extension_proxy.coston2.docker.toml
```



### 3. Preflight check

```bash
agentvault up --check --mcp-client codex
```

This starts nothing — it only reports which prerequisites are still missing
(tool versions including jq, Docker Compose, your funded key, tunnel, canonical
indexer DB usability, pinned reference server, pinned Foundry dependency and
generated bindings, source layout, external binaries, selected MCP client, and
required ports), each with the exact fix.
Don't move on until it's all green.
Use `--mcp-client codex` if that is the client you will connect in step 9, and
carry the same chosen flag through every later `up` and `up --reuse` command.

### 4. Stand up your instance

```bash
agentvault up --mcp-client codex
```

If you selected Claude, run `agentvault up --mcp-client claude` here and use the same
client in preflight.
For a later Codex reuse, run `agentvault up --reuse --mcp-client codex`.

This deploys your OWN `SettlementUSDT0` token, `AgentVault` contract, and
`X402Facilitator`; registers the FCC extension; brings up the reference x402
server, the gas-only gateway, and the enclave in Docker; registers your
machine and pins it as the Vault's `activeMachine`; and writes
`~/.agentvault/instance.json`. It takes several minutes (Docker build +
on-chain deploys + attestation), and it leaves the reference server, gateway,
and enclave **running in the background** when it's done.

`up` is finite. Its last instruction is `Next: agentvault monitor`. The Gateway and
Vendor use distinct, dedicated low-balance Gateway and Vendor service keys stored outside
the repository under `~/.agentvault/`; neither receives the Owner key.

**Wait about 5 minutes after it finishes** before your first `fund` or
payment — the enclave enforces a startup quarantine right after registration.

There's no `agentvault down` yet. `up`'s own final output prints the exact
`kill <pid> <pid>` command for the server/gateway processes it started, plus
`./scripts/stop-services.sh --chain coston2` to stop the Docker enclave, for
whenever you're done. `agentvault up --reuse` requests Phase-A reuse from
validated `config/extension.env` deployment state; it always runs Phase B to
restart services and register/pin the machine. If that state is missing,
invalid, stale, owned by another key, on the wrong chain, or unreadable, it
warns and performs a fresh deployment instead, spending testnet gas and
reporting `reused=false`.

### 5. Fund your Vault

```bash
agentvault fund 1.00
```

`fund` accepts human USDT0 with at most six decimal places and confirms both
forms, for example `1.00 USDT0 (1000000 atomic)`. Existing scripts that used
the old atomic positional amount must opt in explicitly: `agentvault fund
--atomic 1000000`. A bare `agentvault fund 1000000` is rejected rather than
silently changing meaning.



### 6. Mint a Credential

```bash
agentvault credential mint
```

The two output lines have different destinations:

```text
Credential (shown exactly once — store it in your password manager): <64 lowercase hex characters>
Policy digest (pass to 'agentvault policy set --credential-digest'): 0x<64 lowercase hex characters>
```

Save the Credential in your password manager, then paste it only into the Agent
launcher's hidden prompt. Paste only the `Policy digest` value into the next Owner
command. Do not put either value in a shell environment variable or repository file.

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

The flags implement the four private rules:

- `--max` → max-per-payment
- `--budget` and `--seconds` → budget-window
- `--rate` and `--seconds` → rate-limit
- `--vendor` → vendor-allowlist

`--vendor` is repeatable — pass it once per allowlisted vendor.
`0x2222…2222` is the reference x402 server's payee address, the one
`agentvault up` already started for you. These are the exact values this
project's own proven policy setup (`scripts/x402-policy-setup.sh`) uses —
with the reference server's `/api/premium-data` priced at 0.10 USDT0, three
payments land at a running total of 0.30 (under the 0.35 budget) and a
fourth lands at 0.40, over it — which is exactly the single-cause
budget-window decline `agentvault demo` (step 11 below) asserts. The engine's
rule boundaries are inclusive (a request is allowed through at exactly the
ceiling, only declined once it's over), so don't round this up to 0.40 or a
fourth $0.10 payment will be allowed instead of declined. The policy lives in
the enclave's memory, not on disk. For the rule lab in step 10, you will make
one deliberate accepted update of this same four-rule policy: keep every value
the same and change only `--budget` from `0.35` to `0.50` after the first two
prompts.

### 8. Start the Owner monitor

Still in the Owner terminal, start the second reference Vendor in the background and
wait for its health endpoint, then print the four tasks before attaching the monitor.
The first task needs this second Vendor; the other three use the primary Vendor started
by `up`.

```bash
./scripts/agentvault-vendors.sh --wait-ready
agentvault prompts
agentvault monitor
```

The Vendor command returns only after `/health` matches the current token, facilitator,
and configured payee, then prints
`Second vendor ready: http://localhost:3403 (token/facilitator/payee identity verified)`.
Startup output remains in `$HOME/.agentvault/second-vendor.log`; a timeout, identity
mismatch, or early process exit names that log. A port collision is reported before launch.
When the lab is over, stop the identity-checked background Vendor with
`./scripts/agentvault-vendors.sh --stop`.

Keep the printed tasks in the terminal scrollback, then leave this Owner terminal on the
monitor. The monitor tails a mode-`0600` local ciphertext
journal containing at most the latest 256 attempts. For a decline it performs
verification before decryption: native FCC envelope, instruction-ID match, current
`activeMachine` pin, then Owner-detail decryption. If any check fails it renders
`UNVERIFIED`, `UNAVAILABLE`, or `DECRYPTION FAILED` and does not guess or decrypt.

The MVP verifies only against the current `activeMachine`; a retained result from before
a machine rotation is `UNVERIFIED` and is not decrypted. The journal contains signed
envelopes and ciphertext, never plaintext policy decision detail, the Owner key,
Credential, or bearer Authorization. File mode `0600` is not a sandbox from another
process running as the same OS user.

### 9. Start a supported coding agent from a clean Agent terminal

```bash
agentvault agent start --client codex
```

Codex is the canonical connected judge path and is live-proven across all four rules.
Claude uses the same launcher (`agentvault agent start --client claude`), but Claude's
connected decline proof is deferred because the test account reached its weekly limit.

The shared launcher prompts for the Credential, registers the local MCP server, and starts
the client with a scrubbed allowlisted environment. It refuses to launch if Owner or
infrastructure secret variables are present. The precise claim is process-level only:
the launcher does not supply Owner or infrastructure keys to the coding agent or MCP. It
is not a malicious same-user sandbox. Cursor launcher is deferred. See
[docs/MCP_SERVER.md](docs/MCP_SERVER.md) for the low-level registration reference.

### 10. Trip each rule yourself while watching the Owner terminal

This is the canonical connected-agent path. It exercises the Owner-configured policy
from step 7 with your own connected agent while `agentvault monitor` runs beside it.
For the same declined request, the Agent shows flat `DECLINED` plus its public
`attempt_id`; the Owner shows the same public `attempt_id`, the FCC `instructionId`, the
verified envelope signer, and decrypted policy decision detail including
`failedRuleIds`. The `attempt_id` ↔ `instructionId` mapping is operational metadata, not
a cryptographic claim and never participates in a spending decision.

Prints four copy-paste task prompts, one per policy rule — each names only a
task and a URL, never a number, price, limit, or rule, so your agent stays
completely blind to the policy while running it (see
[the two edges](#the-two-edges-that-make-this-different) above). Paste them
to your connected agent one at a time.

Use this exact order:

- Phase A policy: `max 0.15`, `budget 0.35`, `seconds 3600`, `rate 4`
  1. vendor-allowlist
  2. budget-window
- Then change only the budget to 0.50. Press Ctrl-C in the Owner terminal to stop the
  monitor, run this command there, and enter the Owner key at its hidden prompt. The
  accepted update resets counters.

```bash
agentvault policy set \
  --max 0.15 \
  --budget 0.50 \
  --seconds 3600 \
  --rate 4 \
  --vendor 0x2222222222222222222222222222222222222222 \
  --credential-digest '<paste the Policy digest value here>'
```

Restart `agentvault monitor`; its mode-`0600` journal persists across the restart. Then
paste the remaining two tasks into the Agent terminal.

- Phase B policy: `max 0.15`, `budget 0.50`, `seconds 3600`, `rate 4`
  1. max-per-payment
  2. rate-limit

### 11. Optional deterministic shortcut: the branded demo

```bash
agentvault demo
```

`agentvault demo` remains an optional deterministic shortcut. It runs the same
three-settle-then-a-budget-decline arc live against your OWN
instance — no connected agent needed for this step. **It resets and re-funds
your Vault to exactly 1.00 USDT0 and sets its own fresh demo policy every
time it runs**, so it is self-contained and does not exercise the Owner policy
from step 7 that you just tested with `prompts`. It needs only the running
instance and prompts for the Owner key. It cannot replace the connected Agent/Owner
contrast above.

If the optional demo fails after submitting its fresh policy, do not rerun the optional demo blindly.
Use `agentvault status` and `agentvault doctor` to reconcile the retained instance first.

### 12. Owner controls

```bash
agentvault status     # basic externally observable state + any retained transition warning
agentvault doctor      # checks config, /info reachability, funding, and transition warnings
agentvault pause       # chain-only kill switch — requestPayment reverts instantly
agentvault unpause
agentvault withdraw    # full balance; pass an atomic-unit amount to withdraw less
```

`pause`, `unpause`, and `withdraw` only ever touch the chain — they work even
if the enclave, gateway, and reference server are all offline. A successful
withdraw prints the human and atomic amount, source Vault, concrete Owner
recipient, transaction hash and Coston2 explorer link, and post-withdraw Vault
balance; `--json` emits the same evidence as named fields.

`status` and `doctor` cannot prove enclave policy acceptance. They report the
externally visible chain/proxy state and fail closed when the CLI retained an
incomplete-transition marker after a failed or timed-out policy update.

For successful requests, FCC status 1 means `AUTHORIZED`; it is not settlement proof.
`AUTHORIZED` is not `PAID`. The existing Agent MCP `PAID` response shape remains, but
independent Owner-side settlement verification is not required for this decline-first
demo slice and the monitor never upgrades an authorization by guesswork.

## Troubleshooting


| Issue                                                                                                                                                                                                                | Fix                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Every `prompts` request declines after an enclave restart or failed/timed-out policy update while config, `/info`, and funding checks remain green — policy acceptance cannot be detected externally                 | Read the transition warning from `agentvault status` / `agentvault doctor`, reconcile the retained instance, then re-run `agentvault policy set`                                                                                                                                                                                                                                                                                             |
| `agentvault doctor` reports Vault funding FAIL / balance 0                                                                                                                                                           | `agentvault fund 1.00` (human USDT0; existing atomic-input scripts must use `agentvault fund --atomic 1000000`)                                                                                                                                                                                                                                                                                                                              |
| `agentvault up --check` fails the tunnel mode or ngrok authentication/readiness probe                                                                                                                                | The default `AGENTVAULT_TUNNEL=auto` needs cloudflared or authenticated ngrok and prefers cloudflared. For ngrok, run `ngrok config add-authtoken <your-token>`, ensure the network permits a short-lived ngrok tunnel, and rerun preflight; otherwise install cloudflared, require an exact tool with `AGENTVAULT_TUNNEL=cloudflared` or `ngrok`, or deliberately choose the advanced `AGENTVAULT_TUNNEL=none` live-precedent escape hatch |
| Your tunnel URL changed (cloudflared/ngrok restarted since your last `agentvault up`) — the URL is re-issued on every restart                                                                                        | `agentvault up --reuse` requests Phase-A reuse from validated `config/extension.env` and always runs Phase B. Missing/invalid reuse state warns and performs a fresh deployment, spends testnet gas, and reports `reused=false`                                                                                                                                                                                                             |
| Hand-run `cast`/`forge` commands fail with `invalid value 'coston2' for '--chain'` — Foundry auto-loads any `.env` in the working directory, and this repo's `.env` sets `CHAIN=coston2` (not a Foundry chain alias) | Move `.env` aside for that one command, or just use `agentvault` subcommands — they already handle this internally                                                                                                                                                                                                                                                                                                                          |
| `agentvault up` (or `--check`) rejects Owner-key configuration                                                                                                                                                       | Remove private-key assignments from repository `.env` files and from the ambient shell, then rerun the command and enter the funded Owner key only at its hidden prompt                                                                                                                                                                                                                                                                     |
| `agentvault up` fails on the indexer config/database                                                                                                                                                                 | Copy `config/proxy/extension_proxy.coston2.docker.toml.example` to the non-`.example` path, then re-run `agentvault up --check`                                                                                                                                                                                                                                                                                                             |




## Further reading


| Doc                                            | What it covers                                                                                                                 |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `[docs/MCP_SERVER.md](docs/MCP_SERVER.md)`     | Full MCP install/onboarding reference — all three clients, the four tools' exact descriptions, every env var, timeout guidance |
| `[docs/PROMPTS.md](docs/PROMPTS.md)`           | Offline mirror of `agentvault prompts`, with the reasoning behind each rule's resource targeting                               |
| `[DEPLOYMENT_STEPS.md](DEPLOYMENT_STEPS.md)`   | The full manual deploy recipe `agentvault up` automates, plus its own troubleshooting catalogue                                |
| `[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)` | System architecture                                                                                                            |
| `[docs/REQUIREMENTS.md](docs/REQUIREMENTS.md)` | The numbered requirements (`ONB-*`, `VLT-*`, `ENC-*`, `MCP-*`, ...) this CLI and the rest of the system trace to               |
