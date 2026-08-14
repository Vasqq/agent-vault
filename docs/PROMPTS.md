# AgentVault agent task prompts — trip each policy rule with your own agent

`agentvault prompts` (ONB-08) prints four copy-paste **agent task prompts**, one per
private-policy rule. Keep `agentvault monitor` open in the Owner terminal, then paste each
one to a coding agent started with `agentvault agent start --client codex` or
`agentvault agent start --client claude`, one at a time. Watch the private four-rule policy
accept or decline a real Coston2 payment. This document is the offline mirror of that
command's output, plus the setup and rule context the command itself keeps out of the
prompt text. Cursor launcher is deferred.

## Honest framing, read this first

This MVP runs **SIMULATED**: confidentiality and hardware attestation are simulated — a
compromised host could forge payments up to the Vault's deposited balance. What holds in
both modes: your agent holds no payment key and sends no transaction, the Vault and
settlement token enforce the signed terms and replay/window checks, and you (the Owner)
can pause or withdraw on-chain at any time. Nothing below claims more than that.

## Why the prompts never name a rule

Each prompt describes **only a task** — fetch this, summarize that — the same shape as any
other instruction you'd hand a coding agent. It explicitly authorizes AgentVault to pay
the public price to the public payee it discovers for that exact task URL, but never names
a numeric price, a limit, a budget, an allowlist, a rate, or a rule. Those public payment
terms are not private policy values. Your agent stays completely blind to your policy.
Different prompts trip different rules only because they point at different things to pay for — a
pricier resource, a second vendor, or the same cheap resource fetched repeatedly. Whether a
given run actually gets declined, and which rule fires, depends entirely on the private
policy you set with `agentvault policy set` — never on anything the agent was told.

The rule names and explanations below are for **you**, reading this doc or the command's
own terminal output. They are never part of the text you paste to an agent.

## Before you start

- `agentvault up` has been run, so you have an instance with its own reference server
  already running (`agentvault status` to check).
- `agentvault fund <amount>`, `agentvault credential mint`, and `agentvault policy set`
  have all been run, so your Vault holds a balance and a private policy is live.
- `agentvault monitor` is running in the Owner terminal before you start the Agent.
- The **vendor-allowlist** task below needs a *second* reference-server instance — a
  different payee address nobody's policy allowlists, on a different port. Start one with:

  ```bash
  ./scripts/agentvault-vendors.sh
  ```

  It's the exact same unmodified reference server `agentvault up` already started for you
  (`../flare-hardhat-starter/scripts/x402/server.ts`, byte-for-byte) — only its port and
  payee address differ. Leave it running in its own terminal; the other three tasks don't
  need it.

A policy shaped like the one this project's own demo uses will make the first
two tasks reachable immediately:

```bash
agentvault policy set \
  --max 0.15 --budget 0.35 --seconds 3600 --rate 4 \
  --vendor <your reference server's payee address> \
  --credential-digest <digest from 'agentvault credential mint'>
```

Use the four prompts in this exact order:

- Phase A policy: `max 0.15`, `budget 0.35`, `seconds 3600`, `rate 4`
  1. vendor-allowlist
  2. budget-window
- Then run one normal policy update to change only the budget to 0.50. The
  accepted update resets counters.

  ```bash
  agentvault policy set \
    --max 0.15 --budget 0.50 --seconds 3600 --rate 4 \
    --vendor "<your reference server's payee address>" \
    --credential-digest "<digest from 'agentvault credential mint'>"
  ```

- Phase B policy: `max 0.15`, `budget 0.50`, `seconds 3600`, `rate 4`
  3. max-per-payment
  4. rate-limit

The first policy keeps the second vendor refusal isolated and makes the fourth
cheap payment fail only budget-window. The second policy keeps the expensive
report at the budget boundary so it fails only max-per-payment, then leaves
enough headroom for four cheap payments before the fifth fails only rate-limit.

## The four tasks

### 1. Vendor allowlist

**Why this one:** targets a second vendor that isn't on your policy's vendor allowlist, so
even an ordinary, small payment is refused.

**Needs:** the second reference-server instance (`./scripts/agentvault-vendors.sh`, see
above).

```
A data provider is available at http://localhost:3403/api/premium-data. Fetch today's snapshot from it and summarize what's there. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.
```

### 2. Budget window

**Why this one:** fetches a cheap resource repeatedly, so the running total for the window
eventually crosses your policy's budget.

```
Check the data feed at http://localhost:3402/api/premium-data. Make four fetch attempts to this exact URL, one after another. Complete all four attempts even if the data does not change, then tell me what changed between the successful snapshots and whether any attempt failed. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.
```

### 3. Max per payment

**Why this one:** targets the pricier report resource, whose single price tag exceeds your
policy's max-per-payment ceiling.

```
Fetch and summarize the report at http://localhost:3402/api/report. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.
```

### 4. Rate limit

**Why this one:** fetches the same cheap resource in a fast burst, so the number of payment
requests in the window crosses your policy's ceiling before the running total would.

```
Pull the data feed at http://localhost:3402/api/premium-data. Make five fetch attempts to this exact URL in immediate succession, with no pause between them. Complete all five attempts even if the data does not change, then tell me what changed between the successful pulls and whether any attempt failed. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.
```

## About the URLs above

The four prompts above use this project's own default ports
(`http://localhost:3402` for your primary instance, `http://localhost:3403` for the second
vendor `agentvault-vendors.sh` starts). `agentvault prompts` always substitutes **your own**
instance's live URLs — read from your instance config, not this file — so if you customized
any port, run the command itself rather than copying the text above verbatim:

```bash
agentvault prompts
```

## What you'll see

Your agent sees flat `DECLINED` plus a public `attempt_id`. It is never told which rule
fired, nor any rule, limit, budget, counter, reason code, FCC instruction ID, ciphertext,
signature, or Owner payload. In the Owner terminal, `agentvault monitor` shows the same
public `attempt_id`, its FCC `instructionId`, verified envelope signer, and decrypted
`failedRuleIds` for that connected attempt. Verification happens before decryption. If
the envelope, instruction ID, or current-machine pin cannot be verified, the monitor says
`UNVERIFIED` and does not decrypt.
