
# AgentVault

### Give your AI agent a spending budget, not a private key.

**A private, verifiable, non-custodial spending-control vault for AI agents — built on Flare Confidential Compute.**

[Overview](#overview) · [How it works](#how-it-works) · [Quickstart](#quickstart) · [Architecture](#architecture) · [Security model](#security-model) · [Roadmap](#roadmap)

</div>

---

## Overview

AI agents pay for things now. APIs, inference credits, data feeds, tools — dozens of small purchases a day, on their operator's behalf. But every dollar of spending authority handed to an LLM-driven process is exposed to prompt injection, tool misuse, bugs, and replay attacks. The two common answers are both bad:

- **Give the agent a private key.** One malicious prompt and the wallet is empty.
- **Route it through a custodial platform.** The company running the platform can see every vendor, read every rule, and holds custody of the funds.

AgentVault is a third option. The owner deposits funds into a non-custodial on-chain vault and writes a private spending policy. The agent asks the vault to pay for things. A Flare Confidential Compute enclave evaluates the policy privately — invisible to the agent, invisible to vendors, invisible to chain observers, invisible even to the AgentVault operator — and signs a narrowly-bound payment authorization only if the request passes every rule. The vault contract then independently enforces public hard rails before settling.

The agent never holds a key. The operator can never spend the owner's funds. The policy is unreadable by anyone but the owner, but its enforcement is cryptographically verifiable by anyone.

> **The one sentence that matters:** *"The agent cannot spend without passing the FCC policy check and the vault's authorization path, and can never exceed the vault's public hard limits."*

---

## Who this is for

**Agent operators** — developers and small teams running AI agents that pay for APIs, data, compute, or tools on your behalf. If you've ever thought *"I need my agent to spend money autonomously, but I can't put a funded wallet's key in its environment,"* AgentVault is the layer that closes that gap.

You're a fit if:
- Your agent needs to pay per-call for services (research APIs, translation, inference, data)
- You want per-vendor allowlists, per-payment caps, rolling budgets, or rate limits — enforced in a way you don't have to *trust* the enforcer for
- You'd rather not hand your policy configuration to a SaaS backend that can read it

---

## How it works

### The story in five beats

1. **You deposit** test funds into your `AgentVault` contract on Coston2.
2. **You write a spending policy** in your browser — max per payment, daily cap, vendor allowlist, rate limit. The policy is encrypted to the enclave's public key *before it leaves your browser*, so nobody outside the enclave ever sees the plaintext.
3. **Your agent calls a paid API.** The API returns `402 Payment Required`.
4. **The agent asks AgentVault to pay.** The enclave decrypts your policy, checks every rule against the request, and — only if all rules pass — signs a payment authorization bound to that exact vendor, amount, and single-use nonce. If the request fails any rule, no signature is ever produced. The agent gets back only *"payment declined by policy"* — not which rule, not what your budget is.
5. **The vault settles.** It independently verifies the enclave's signature against Flare's on-chain TEE registry, checks its own public hard caps, and pays the vendor. The agent retries the API call with proof of payment. Data flows.

At no point does the agent hold a key. At no point can the AgentVault operator move your funds. At no point is your policy readable by anyone outside the enclave — including us.

### The 30-second version

```
                   ┌──────────────┐
   Owner ─────────►│  AgentVault  │◄────── Funds
   (deposits +     │   (Coston2)  │◄────── Owner-only pause/withdraw
    writes policy) └──────┬───────┘
                          │  verifies enclave signature
                          │  + enforces hard caps
                          ▼
                   ┌──────────────┐
                   │   Vendor     │
                   └──────────────┘
                          ▲
                          │  paid on approval
   Agent ─── pay ──►┌─────┴────────┐
   request          │  FCC Enclave │◄───── Private policy
                    │  (attested)  │       (encrypted, evaluated
                    └──────────────┘        in TEE, invisible
                        checks policy       to everyone else)
                        signs if allowed
                        refuses otherwise
```

---

## What makes this different

There is a specific gap in the agent-payments landscape, and AgentVault fills it precisely:

| Approach | Private policy | Verifiable enforcement | Non-custodial funds |
|---|:---:|:---:|:---:|
| Raw key in agent environment | — | — | ✓ |
| Public allowance contracts (Permit2, ERC-7702 session keys) | — | ✓ | ✓ |
| Custodial platforms (Coinbase, Circle, Skyfire) | — | — | — |
| Small pre-funded hot wallets | — | — | ✓ |
| **AgentVault** | **✓** | **✓** | **✓** |

The private + verifiable + non-custodial combination is what Flare Confidential Compute makes possible. Every other stack either shows the world your policy, asks you to trust an unverifiable backend, or holds custody of your funds.

---

## Quickstart

### Prerequisites

- **Node.js** 20+ · **Docker** · **Foundry** (`forge`, `cast`) · **jq**
- A funded [Coston2 wallet](https://faucet.flare.network/coston2)
- An [ngrok](https://ngrok.com) account (free tier works)

### Install the SDK

```bash
npm install @agentvault/sdk
```

### Create a vault

```typescript
import { AgentVault } from "@agentvault/sdk";

const vault = await AgentVault.create({
  chain: "coston2",
  ownerKey: process.env.OWNER_KEY,
});

await vault.deposit("10.0"); // 10 C2FLR
```

### Set a policy

```typescript
await vault.setPolicy({
  maxPerPayment: "0.15",           // USD-equivalent
  dailyCap: "5.00",
  vendors: ["weather-api", "research-api"],
  rateLimit: { perHour: 10 },
});
```

The policy is encrypted in your browser or client process before it ever leaves your machine. The enclave is the only place it exists in plaintext.

### Point your agent at it

```typescript
import { AgentVaultClient } from "@agentvault/sdk";

const av = new AgentVaultClient({
  vaultAddress: "0x...", // your vault
  agentCredential: process.env.AGENT_CREDENTIAL,
});

// When your agent hits a 402:
const proof = await av.pay({
  vendor: "weather-api",
  amount: "0.10",
  requestHash: hashOf(theRequestYoureAboutToRetry),
});

// Then retry your API call with `proof` in the payment header.
```

If the policy allows it, `av.pay()` returns a payment proof. If it doesn't, it throws `PaymentDeclinedByPolicy` — no details about which rule failed, no hint at your budget.

### Watch the dashboard

Point your browser at your vault's dashboard to see balance, policy summary, spend history including blocked attempts, remaining budget, and the pause/withdraw controls. Only you can see the policy in plaintext.

---

## Architecture

Four components, one continuous story:

**`AgentVault.sol` — the vault contract (Coston2)**
Holds funds. Accepts `pay()` only with a valid signed authorization from a registered enclave. Independently validates nonce, expiry, vendor, amount, request hash, and chain ID against the on-chain [`TeeMachineRegistry`](https://dev.flare.network/fcc/overview). Enforces public hard rails (per-transaction max, global daily ceiling) as a second layer of defense beneath the private policy. Owner keeps unilateral, permissionless pause and withdraw — even if the enclave and operator vanish, funds are never stuck.

**The FCC extension — the private policy engine**
A [Flare Confidential Compute](https://dev.flare.network/fcc/overview) extension running inside an attested TEE. Holds the enclave's signing keypair. Receives your encrypted policy, decrypts it inside the enclave, and evaluates every payment request against every rule before signing. Rolling counters (daily caps, hourly rate limits) live in enclave-sealed state. The code identity of this extension is registered on-chain and cryptographically verifiable — you don't have to trust the operator's promise that the right code is running.

**The SDK (TypeScript)**
Wraps every interaction: vault creation, deposits, policy encryption, payment requests, dashboard queries. About 50 lines of integration surface for an agent developer.

**The dashboard**
Web UI for the owner. Vault status, policy summary, spend history including blocked attempts, remaining budget, and the pause/withdraw controls.

### Two-layer defense

AgentVault's security is not "trust the enclave." It's **two layers that both have to hold**:

- **Layer 1 (private):** The FCC enclave evaluates rich rules — rolling windows, per-vendor budgets, rate limits, request-hash binding — against your encrypted policy. Sign only on pass.
- **Layer 2 (public):** The vault contract enforces hard caps in plain Solidity. Even a fully compromised enclave cannot exceed these limits.

Neither layer alone is the security story. Both together bound total exposure.

---

## Security model

Precise language, on purpose. AgentVault is a trust-*minimized* delegation product, not a trust-*eliminating* one — and its documentation is disciplined about the difference.

### What AgentVault guarantees

- The agent never receives or holds the signing key. Its API credential authorizes only *requests*, is revocable at any time, and moves no funds by itself.
- Every payment authorization is bound to a single-use nonce, an expiry, an exact vendor, an exact amount, a specific request hash, and the chain ID. A leaked signature is useless outside its exact intended context.
- The AgentVault operator (whoever runs the enclave) *cannot* read your policy, *cannot* extract the signing key, and *cannot* spend your funds. They *can* refuse to serve you — and the owner escape hatch (permissionless pause + withdraw) means the worst-case outcome is "payments stop," never "funds stuck."
- The extension's code identity is attested on-chain via Flare's [`TeeExtensionRegistry`](https://dev.flare.network/fcc/overview). Anyone can verify which exact code is producing the signatures the vault accepts.

### What AgentVault does not claim

- **Not "impossible to drain."** A vault contract is code, and code has bugs. What AgentVault provides is a *narrow, bounded surface* for how funds can leave — one that no amount of agent misbehavior alone can exploit, and one whose bounds are enforced by two independent layers.
- **Not "the enclave can never fail."** TEE attestation proves *code identity*, not the absence of bugs in that code. Enclave downtime pauses payments — a liveness trade the owner escape hatch mitigates.
- **Not "high-frequency payment atomicity solved."** Concurrent-payment race conditions in 402-style flows are an open research problem. AgentVault is designed for low-volume delegated spending and says so.

### Confidentiality has a security function, not just a privacy aesthetic

A prompt injector cannot reason its way around limits it cannot observe. Vendors cannot price-discriminate against known budgets. Competitors cannot read your vendor relationships. Policy secrecy isn't a nice-to-have — it's part of the threat model.

---

## Roadmap

**Now**
- Coston2 testnet deployment
- Three rule types: max per payment · daily cap · vendor allowlist + rate limit
- TypeScript SDK · owner dashboard · 402-style demo API

**Next**
- FTSO-based USD-denominated policies (spend "$0.15 USD," not "0.023 C2FLR")
- Integration with Flare's x402 facilitator when it ships
- Songbird / Flare mainnet deployment
- Additional payment assets

**Later**
- Multi-agent policies (one owner, many agents, per-agent sub-budgets)
- PMW / XRPL settlement (pay XRPL vendors from a Flare-side vault)
- Hosted AgentVault service (self-serve, enclave managed for you)
- Audit + production security guarantees

---

## FAQ

**Isn't this just x402 with extra steps?**
No. x402 is a payment interaction pattern — it standardizes *how* a payment is requested and settled. AgentVault is the spending-authority layer x402 deliberately does not specify: *who holds the agent's spending authority, and what bounds it*. The x402 protocol has to answer that question every time it's used; AgentVault is one answer, compatible with the pattern.

**Why does the policy need to be private?**
Two reasons. First, a security reason: an adversary (including a prompt-injected agent) can't reason around limits it can't observe. Second, a business reason: your vendor relationships and budget allocations are information you might not want visible to competitors, vendors, or chain observers.

**Can't I just use a public allowance contract?**
You can, and for simple visible caps they work fine. But public contracts leak your entire policy to the world, express rich rules poorly (rolling windows, per-vendor rate limits, USD denomination), and have no privacy option. AgentVault is what you reach for when those tradeoffs matter.

**How is this different from Coinbase Agentic Wallets?**
Coinbase enforces rich policies custodially — the rules live on Coinbase's servers, Coinbase can read them, Coinbase holds custody. AgentVault enforces rich policies non-custodially — the rules live inside an attested enclave nobody (including us) can read into, and you retain custody.

**What chains does this work on?**
Coston2 (Flare testnet) today. Songbird and Flare mainnet on the roadmap. The concept is chain-agnostic in principle, but AgentVault's specific trust model depends on Flare's protocol-level TEE attestation registries — porting to another chain means porting or reproducing that infrastructure.

---

## Contributing

AgentVault was originally built for the Flare Summer Signal hackathon (Bounty 2: Confidential Compute Apps). Contributions, issues, and questions are welcome.

- **Bugs and feature requests:** [TBD — GitHub issues link]
- **Security concerns:** [TBD — security policy / contact]

---

## Links

- [Live demo](TBD)
- [Deployed contracts on Coston2](TBD)
- [Flare Confidential Compute docs](https://dev.flare.network/fcc/overview)
- [Flare Developer Hub](https://dev.flare.network)

---

## License

[TBD]

---

<div align="center">

*Built on [Flare](https://flare.network) — the blockchain for data.*

</div>