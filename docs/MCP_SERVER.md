# AgentVault MCP Server — install and onboarding

`agentvault-mcp` (`go/tools/cmd/agentvault-mcp`) is the agent surface for AgentVault: a
stdio MCP server exposing four tools that let an AI coding agent (Claude Code or Codex
in the supported demo path; other MCP clients through low-level configuration) pay standard x402 endpoints under an Owner's private
Flare Confidential Compute (FCC) policy — while holding no signing key and never seeing
the policy itself. This document is the install + onboarding reference: one-liners for
each client, the full stand-up sequence, and what the four tools actually do.

## Honest framing, read this first

This MVP runs **SIMULATED**: confidentiality and hardware attestation are simulated here
— a compromised host could read secrets and forge authorizations up to the Vault's
deposited balance. What holds in both modes: the Agent holds no payment key and sends no
transaction, the Vault and the settlement token enforce the signed terms and
replay/window checks, and the Owner can pause or withdraw on-chain. (Verbatim from the
disclosure `agentvault-mcp` itself prints to stderr on every startup —
`go/tools/cmd/agentvault-mcp/main.go`'s `simulatedDisclosure`.)

Nothing below claims more than that. In particular: this doc does not claim the deposited
balance is safe from a compromised host, and does not claim attestation is real. The bound
on loss, in SIMULATED, is the Vault's deposited balance — fund it accordingly.

## What you need before you start, at a glance

1. A funded Owner wallet on Coston2 (gas + the settlement token).
2. The FCC Enclave + its proxy running and reachable.
3. A deployed, initialized AgentVault with a private policy and a minted Credential.
4. The Owner-run Gateway (`agentvault-gateway`) running and reachable.
5. `agentvault-mcp` built and registered with your MCP client.

The rest of this document walks all five. None of this is available *through* the MCP
surface itself — `agentvault-mcp` registers exactly four tools and, by design, no
vault-initialization, deposit, policy, or credential-rotation tool exists on it
(`go/tools/cmd/agentvault-mcp/tools.go`'s `registerTools` doc comment). Vault setup is
terminal scripts today; there is no Owner Dashboard yet. The agent you connect in Stage 3
never funds or configures anything — it only ever calls the four tools in §"The four
tools" below.

## Supported launcher

After the Owner has run `agentvault up`, funded the Vault, minted a Credential, set the
policy, and started `agentvault monitor`, open a clean Agent terminal and run one of:

```bash
agentvault agent start --client codex
agentvault agent start --client claude
```

The shared launcher prompts for the Credential, registers `agentvault-mcp`, and starts
the selected client with a scrubbed allowlisted environment. It refuses to launch when
an Owner, Gateway, Vendor, proxy, generic private-key, mnemonic, or ambient Credential
variable is set. The launcher and MCP receive no Owner or infrastructure private key.
This is process-level secret hygiene, not a sandbox against a malicious process running
as the same OS user. Cursor launcher is deferred.

The Owner terminal stays separate and runs `agentvault monitor`. A declined connected
request exposes only flat `DECLINED` plus the public `attempt_id` to the Agent. The Owner
monitor shows the same `attempt_id` and only decrypts `failedRuleIds` after native FCC
envelope, instruction-ID, and current-machine verification.

## Low-level registration reference

Each client needs the same eleven `AGENTVAULT_*` environment variables passed to the
server process (cross-checked below against `configFromEnv` in
`go/tools/cmd/agentvault-mcp/main.go`). The worked values below are the addresses
currently deployed on Coston2 (`config/coston2/x402-demo.env`,
`docs/X402_LIVE_DEMO.md`) — confirm they're still current there before using them for
real; `AGENTVAULT_CREDENTIAL` has no stable "real" value, it's whatever `agentvault credential mint` creates for
you.

Build the binary once, from `go/tools`:

```bash
cd go/tools
go build -o agentvault-mcp ./cmd/agentvault-mcp
```

Put the resulting `agentvault-mcp` on your `PATH`, or reference it by absolute path in the
commands below — the worked examples use `/path/to/agentvault-mcp`.

### Claude Code

```bash
claude mcp add agentvault -s local \
  -e AGENTVAULT_CREDENTIAL=<credential-from-mint-credential> \
  -e AGENTVAULT_VAULT=0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C \
  -e AGENTVAULT_PROXY_URL=http://localhost:6674 \
  -e AGENTVAULT_GATEWAY_URL=http://localhost:8790 \
  -e AGENTVAULT_RPC_URL=https://coston2-api.flare.network/ext/C/rpc \
  -e AGENTVAULT_SCHEME=exact \
  -e AGENTVAULT_NETWORK=flare-coston2 \
  -e AGENTVAULT_ASSET=0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8 \
  -e AGENTVAULT_CHAIN_ID=114 \
  -e AGENTVAULT_TOKEN_NAME="Mock USDT0" \
  -e AGENTVAULT_TOKEN_VERSION=1 \
  -- /path/to/agentvault-mcp
```

`-s local` is deliberate: it keeps the Credential out of any project-shared `.mcp.json`
(that scope is meant to be committed; `local` is private to you in this project).
**Live-verified in this task** — see the report for the exact transcript
(`claude mcp add` → `claude mcp list` showed `✔ Connected` → `claude mcp remove`, using
dummy env values; the server needs no live chain to connect, it dials RPC lazily).

**Timeout guidance.** Claude Code's per-tool-call wall-clock timeout is a *separate*
setting from the `-e` env vars above — those go to the `agentvault-mcp` subprocess; the
timeout is read by Claude Code's own process from its own environment. Confirmed by
inspecting the installed Claude Code binary (v2.1.220) directly: it reads
`MCP_TOOL_TIMEOUT` (milliseconds, minimum 1000, hard wall-clock per tool call) with a
built-in fallback around 60s, and a separate `MCP_TIMEOUT` (milliseconds, default 30000)
that governs the initial connection, not tool calls. A full Coston2 payment round trip
measures ~19s typical / up to ~60s worst-case on the enclave leg (measured during Task 0 validation), and
`request_payment` emits MCP progress notifications during the wait, which Task 0 proved
keep Claude Code's default timeout from firing even on a 90s call. Progress alone is
enough in practice, but set a safety net before running `claude`:

```bash
export MCP_TOOL_TIMEOUT=120000   # milliseconds; ≥120000 recommended
claude
```

### Codex

```bash
codex mcp add agentvault \
  --env AGENTVAULT_CREDENTIAL=<credential-from-mint-credential> \
  --env AGENTVAULT_VAULT=0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C \
  --env AGENTVAULT_PROXY_URL=http://localhost:6674 \
  --env AGENTVAULT_GATEWAY_URL=http://localhost:8790 \
  --env AGENTVAULT_RPC_URL=https://coston2-api.flare.network/ext/C/rpc \
  --env AGENTVAULT_SCHEME=exact \
  --env AGENTVAULT_NETWORK=flare-coston2 \
  --env AGENTVAULT_ASSET=0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8 \
  --env AGENTVAULT_CHAIN_ID=114 \
  --env AGENTVAULT_TOKEN_NAME="Mock USDT0" \
  --env AGENTVAULT_TOKEN_VERSION=1 \
  -- /path/to/agentvault-mcp
```

Or the equivalent hand-edit of `~/.codex/config.toml`:

```toml
[mcp_servers.agentvault]
command = "/path/to/agentvault-mcp"
args = []
tool_timeout_sec = 120

[mcp_servers.agentvault.env]
AGENTVAULT_CREDENTIAL = "<credential-from-mint-credential>"
AGENTVAULT_VAULT = "0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C"
AGENTVAULT_PROXY_URL = "http://localhost:6674"
AGENTVAULT_GATEWAY_URL = "http://localhost:8790"
AGENTVAULT_RPC_URL = "https://coston2-api.flare.network/ext/C/rpc"
AGENTVAULT_SCHEME = "exact"
AGENTVAULT_NETWORK = "flare-coston2"
AGENTVAULT_ASSET = "0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8"
AGENTVAULT_CHAIN_ID = "114"
AGENTVAULT_TOKEN_NAME = "Mock USDT0"
AGENTVAULT_TOKEN_VERSION = "1"
```

**Timeout guidance.** Codex's per-server MCP config carries its own `tool_timeout_sec`
field (seconds), separate from Claude Code's global env var — confirmed present in the
installed Codex binary's own config struct (`RawMcpServerConfig`: `command`, `args`,
`env`, `startup_timeout_sec`, `startup_timeout_ms`, `tool_timeout_sec`, …). Set it to
`120` as shown above as the safety net; Task 0 already found Codex tolerates the wait via
progress notifications even without it (a 90s spike tool completed cleanly).

**Verification status:** `codex mcp add --help`'s flag surface was checked live on this
machine and matches the command above; the config-struct field names above were read
directly out of the installed `codex` binary. Registering `agentvault` against a live
Codex config and confirming `✔ Connected` was **not** done in this task (out of scope —
only the Claude Code registration pair was sanctioned as an external-state touch here).
Task 0 already established Codex connects to an MCP server built on the same SDK and
tolerates a long tool call; that result is being carried forward, not re-derived.

### Cursor (launcher deferred; configuration reference only)

`~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "agentvault": {
      "command": "/path/to/agentvault-mcp",
      "args": [],
      "env": {
        "AGENTVAULT_CREDENTIAL": "<credential-from-mint-credential>",
        "AGENTVAULT_VAULT": "0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C",
        "AGENTVAULT_PROXY_URL": "http://localhost:6674",
        "AGENTVAULT_GATEWAY_URL": "http://localhost:8790",
        "AGENTVAULT_RPC_URL": "https://coston2-api.flare.network/ext/C/rpc",
        "AGENTVAULT_SCHEME": "exact",
        "AGENTVAULT_NETWORK": "flare-coston2",
        "AGENTVAULT_ASSET": "0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8",
        "AGENTVAULT_CHAIN_ID": "114",
        "AGENTVAULT_TOKEN_NAME": "Mock USDT0",
        "AGENTVAULT_TOKEN_VERSION": "1"
      }
    }
  }
}
```

**Not live-verified** — Cursor is not installed on the machine this doc was written on,
so this block is format-correct (the standard `command`/`args`/`env` shape shared by
Claude Desktop, VS Code, and Cursor's own documented MCP config) but not connectivity-
tested. Cursor does not have a confirmed per-server timeout override at time of writing;
if your `request_payment` calls are timing out despite progress notifications, check
Cursor's own MCP settings for a timeout option and set it to ≥120s, same guidance as the
other two clients.

## The onboarding sequence

The supported run-your-own lifecycle is deliberately split by terminal:

```text
Owner: agentvault up → agentvault fund → agentvault credential mint → agentvault policy set → agentvault monitor
Agent: agentvault agent start --client codex
   or: agentvault agent start --client claude
```

`agentvault up` is finite and leaves the enclave/proxy, Gateway, Vendor, and tunnel
running. It gives Gateway and Vendor separate gas-only service identities and ends with
`Next: agentvault monitor`. Owner commands load `DEPLOYMENT_PRIVATE_KEY` from the
gitignored mode-`0600` repository `.env`; users do not export it. The launcher does not
supply that key to MCP or the coding client and starts the client with its tested
allowlisted environment. This is process-level environment hygiene, not a sandbox or
filesystem-confidentiality claim against another process running as the same OS user.

The manual registration commands above document the client-specific wire shape for
operators and tests. They are not the safe cold-user launch path.

**Stage 4 — the agent discovers and pays.** A typical turn: call `discover_payment_terms`
against a resource URL, get back its terms (or `UNSUPPORTED_TERMS`), then call
`request_payment` with those terms. `request_payment` is synchronous and waits for the
full round trip; if your own client gives up first, call `payment_status` with the
`attempt_id` `request_payment` returned to reconcile it later.

**Stage 5 — state and reconciliation.** `vault_info` reports whether the Vault is paused,
its on-chain balance, and whether a policy is currently loaded — nothing more. A decline
surfaces to the agent only as the bare status `DECLINED` — no rule name, no budget, no
counter, no reason. That is by design (the agent-blind boundary, MCP-03): only the Owner,
off this MCP surface entirely, can decrypt why a request was refused.

## The four tools

Pulled verbatim from the tool registrations in `go/tools/cmd/agentvault-mcp/tools.go` so
this stays byte-accurate to what the server actually says to a connected agent.

- **`discover_payment_terms`** — "Check whether a resource requires payment and, if so,
  report its payment terms (scheme, network, asset, amount, resource, payTo). Read-only:
  never moves funds and never contacts the enclave. Provide `resource_url` to fetch and
  probe a resource directly, or `body_402` to parse a payment-required response body you
  already have."
- **`request_payment`** — "Pay for a resource using the payment terms returned by
  `discover_payment_terms`, and return the paid resource's content. Synchronous: this
  call waits for the payment to complete before returning." Takes `resource` (the URL to
  fetch) and `terms` (the object `discover_payment_terms` returned, passed through as-is).
- **`payment_status`** — "Check the outcome of a previous `request_payment` call by its
  `attempt_id`. Returns the same result shape as `request_payment` — use this if a
  `request_payment` call did not return before your own timeout."
- **`vault_info`** — "Report the Vault's current state: whether it is paused, its
  on-chain token balance, and whether a private policy is currently loaded (true/false
  only)." Takes no input.

`request_payment`/`payment_status` results carry exactly one status, plus the resource
body and settlement tx hash on `PAID` only. The closed set of statuses an agent can see
(`go/pkg/x402/client.go`, plus the tool-level `UNSUPPORTED_TERMS`):

| Status | Meaning |
|---|---|
| `PAID` | Settled; `resourceBody` and `txHash` are present. |
| `DECLINED` | The policy engine refused. No reason is ever surfaced here. |
| `VAULT_PAUSED` | The Owner has paused the Vault. |
| `ENCLAVE_UNAVAILABLE` | The enclave/proxy round trip failed. |
| `SETTLEMENT_FAILED` | The on-chain settlement leg failed after authorization. |
| `UNSUPPORTED_TERMS` | The `terms` object was malformed or missing a required field. |

No rule, budget, counter, reason code, or policy content ever appears on this surface —
that boundary is enforced by the result types themselves, not by convention
(`go/tools/cmd/agentvault-mcp/tools.go`'s file header, MCP-03/04/05/06).

## Environment variable reference

### `agentvault-mcp` (`go/tools/cmd/agentvault-mcp/main.go`, `configFromEnv`)

All required except the last.

| Variable | Example | Meaning |
|---|---|---|
| `AGENTVAULT_CREDENTIAL` | *(from `mint-credential`)* | Bearer secret proving the caller may request payments. |
| `AGENTVAULT_VAULT` | `0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C` | The Vault contract address. |
| `AGENTVAULT_PROXY_URL` | `http://localhost:6674` | Enclave proxy base URL (`GET /info`, `GET /state`). |
| `AGENTVAULT_GATEWAY_URL` | `http://localhost:8790` | Owner-run Gateway base URL (`POST /relay` is appended internally). |
| `AGENTVAULT_RPC_URL` | `https://coston2-api.flare.network/ext/C/rpc` | Coston2 RPC endpoint. |
| `AGENTVAULT_SCHEME` | `exact` | x402 scheme to match against a vendor's terms. |
| `AGENTVAULT_NETWORK` | `flare-coston2` | x402 network id to match — must equal the vendor's terms exactly (`x402.SelectTerms` does exact string equality). `flare-coston2` is what Flare's unmodified reference x402 server advertises (confirmed live against `/api/premium-data`); set it to match your target vendor's advertised `network`. |
| `AGENTVAULT_ASSET` | `0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8` | The settlement token (USDT0) address. |
| `AGENTVAULT_CHAIN_ID` | `114` | Integer; part of the EIP-712 domain used to verify the enclave's signature. |
| `AGENTVAULT_TOKEN_NAME` | `Mock USDT0` | EIP-712 domain name — must equal the deployed token's own name exactly, or every signature check fails closed. |
| `AGENTVAULT_TOKEN_VERSION` | `1` | EIP-712 domain version. |
| `AGENTVAULT_POLL_TIMEOUT` | `60s` *(optional, default)* | Go duration string; the server's own wait budget for one Gateway/Enclave round trip inside a single `request_payment` call. Distinct from your MCP client's own tool-call timeout — see "Timeout guidance" above. |

### `agentvault-gateway` (`go/tools/cmd/agentvault-gateway/main.go`)

| Variable | Example | Meaning |
|---|---|---|
| `AGENTVAULT_RELAY_KEY` | `0x...` | Gas-only EOA private key. Signs exactly one method, `requestPayment` — never a token transfer or an EIP-3009 authorization. |
| `AGENTVAULT_VAULT` | `0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C` | Same Vault address as above. |
| `AGENTVAULT_RPC_URL` | `https://coston2-api.flare.network/ext/C/rpc` | Coston2 RPC endpoint. |
| `AGENTVAULT_PROXY_URL` | `http://localhost:6674` | Enclave proxy base URL, used to poll the action result after submitting. |
| `AGENTVAULT_GATEWAY_PORT` | `8790` *(optional, default)* | The port the Gateway's `/relay` endpoint listens on. |

## Troubleshooting

- **Every `request_payment` call declines right after setup or a restart.** Enclave
  policy epoch drift — see Stage 2's warning. Re-run `./scripts/x402-policy-setup.sh`
  once, deliberately.
- **`DECLINED` with no further detail.** Not a bug — the agent-blind boundary is the
  point. Only the Owner, working directly against the enclave/policy tooling outside this
  MCP surface, can see why.
- **A payment silently fails signature verification / `TOKEN-DOMAIN MISMATCH`-style
  errors from the underlying drivers.** `AGENTVAULT_TOKEN_NAME`/`TOKEN_VERSION`/
  `CHAIN_ID`/`ASSET` must exactly match the deployed token's own on-chain EIP-712 domain —
  this repo's own `x402-demo` driver asserts this at startup and halts before spending on
  any mismatch; do the same sanity check if you're pointing at a different deployment.
- **`vault_info` reports `paused: true` unexpectedly.** The Owner has paused the Vault
  (their emergency stop). It must be unpaused on-chain before payments resume; nothing on
  the MCP surface can do that.
- **A `request_payment` call seems to hang past a minute or two.** Check whether your
  client's tool-call timeout fired despite progress notifications — see "Timeout
  guidance" under each client above — before assuming the Gateway or enclave is actually
  stuck.
