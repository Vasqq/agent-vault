# AgentVault MCP Agent Surface — Design Spec

*2026-08-04 · Milestone: the agent-connection surface · **Rev 2** — revised the same day per an independent pre-implementation review (findings folded in; see the changelog at the end). Status: **awaiting Owner re-approval** before writing-plans. Additive to `docs/REQUIREMENTS.md` v4; the only existing-requirement change is a one-clause edit to the SDK-06 **requirement text** (§6).*

---

## 1. Purpose & scope

**What:** a thin **MCP server** — the agent-connection surface — so a real terminal LLM agent (**Claude Code / Codex**) can pay standard x402 endpoints under the Owner's private FCC policy, **holding no key and signing nothing.**

**Why:** it closes the one gap between "AgentVault works when *we* drive it" and "any AI agent plugs in and is protected." Today the "agent" is a deterministic Go driver; a judge sees plumbing, not a product. MCP is the ignition the user turns — directly serving judging criteria #1 (product usefulness) and #5 (clarity/future potential).

**In scope:** an MCP server (Go, stdio) exposing four agent-safe tools over an x402 **orchestration** it owns; a minimal Credential-mint helper; standard `mcp add` installation; a hard regression gate.

**Out of scope (deferred, not deleted):** the Owner Dashboard (next milestone); a remote MCP + OAuth server (the hosted §19 roadmap); Base / Coinbase-Bazaar payees (roadmap); multi-agent / multi-vault. **No custom Vendor or bespoke settlement scheme** — North Star §11 bans these outright. (If a "real weather" demo is ever pursued, it means pointing Flare's *reference* server at a live upstream per API-08, **never** a bespoke Vendor — see §14.)

**Frozen-baseline commitment:** this milestone adds an *interface + orchestration* only. It does **not** touch the Vault, the policy engine, the settlement path, the seven locked actors, or the trust model. The crypto core `go/pkg/x402` and the protected trees (`contracts/`, `go/internal/extension`) stay **byte-unchanged** (SHA-256 gate green); the new orchestration lives in **new** code. The single existing-requirement change is a one-clause edit to the **SDK-06 requirement text in `docs/REQUIREMENTS.md`** — a different artifact from the protected code tree (§6).

## 2. Glossary (read this first)

- **"SDK" / Agent SDK / client core** — read this as two layers, neither of which is a public library anyone imports:
  - **The x402 crypto core** already in the repo at `go/pkg/x402` — six **pure helpers**: term-select (SDK-01), reply-decrypt + verify-and-build-payload (the crypto half of SDK-04), X-PAYMENT encode/decode, decline-mapping (SDK-05). This is *not* a complete engine.
  - **The orchestration** — request-build/encrypt (SDK-02), `/info` verify (SDK-08), the Gateway relay (`Vault.requestPayment` + poll `/action/result`), the SDK-04 *resource retry*, and the SDK-06 body/tx-hash fetch. Today this lives **inline in the driver mains** (`go/tools/cmd/x402-*`), not in a reusable package. This milestone re-homes it into **new** code the MCP server calls.
- **Credential** — a 256-bit scoped bearer secret. Its SHA-256 digest lives in the private policy; the plaintext is presented *only* inside the orchestration's encrypted request, never returned.
- **Locked actors** — Owner · Agent · Vault · Enclave · Gateway · Vendor · Service Operator (unchanged).

## 3. Where it sits — the first-time onboarding sequence

Two setup surfaces; the **Credential is the bridge** between them.

1. *(prereq)* Owner has Coston2 C2FLR (gas) + USDT0 (budget).
2. *(prereq)* The Enclave/proxy is running — self-hosted (Docker) today; the provider runs it in the hosted §19 product.
3. **Vault setup (Owner, one-time):** initialize + fund the Vault, set the 4-rule policy, mint the Credential. **Terminal scripts today; the Dashboard milestone later.**
4. **Agent connection (Owner, per agent) — THIS MILESTONE:** `claude mcp add` / `codex mcp add` the AgentVault MCP server, carrying the Credential.
5. **Use:** the Owner talks to the agent; it pays under policy and is declined at the budget.

MCP is **stage 4 of 5** — meaningless before the vault is live + funded. The agent never sets up or funds; it only spends *within* the already-set policy.

## 4. Architecture

**Call path (unchanged behind the tools):**

```
Agent runtime (Claude Code / Codex)
  → MCP server (stdio) ── owns the x402 ORCHESTRATION (new code) ──┐
      SDK-08 /info verify → SDK-02 build+encrypt request           │  calls go/pkg/x402
      → Gateway relay: Vault.requestPayment + poll /action/result  │  (crypto core, unchanged):
      → SDK-04 decrypt+verify + resource retry → SDK-06 body+txHash │  SelectTerms, DecryptReply,
  ← Vendor (Flare reference x402 server, unmodified)               │  VerifyAndBuild, Enc/DecXPayment,
      ← facilitator → token.transferWithAuthorization              │  MapDeclineReason
        → Vault.isValidSignature (EIP-1271)  ──────────────────────┘
```

- **The MCP server is a thin tool-and-transport layer over an orchestration it *owns* — it does *not* merely delegate to `go/pkg/x402`.** The orchestration (SDK-02/04-retry/06/07/08 + the Gateway relay) is authored as **new** code — a new package (e.g. `go/pkg/sdk`) or inside the server — informed by the existing driver mains, and calls `go/pkg/x402` for the crypto core only. The existing drivers and `go/pkg/x402` are left byte-unchanged so the demo and the SHA-256 gate stay green.
- **`request_payment` is synchronous** (returns the terminal result on success) and **emits MCP progress notifications** during the on-chain wait so compliant clients reset their tool timeout — the standard pattern for long-running MCP tools. It also returns an **`attempt_id`** so a client-timed-out call can be reconciled (see `payment_status`, §5, and the latency note §13). *[S: MCP lifecycle spec — progress notifications + `resetTimeoutOnProgress`]*
- **Transport = stdio (local).** Correct for the self-hosted MVP: the server carries *the Owner's* Credential and drives *the Owner's* Vault, so it runs on the Owner's machine. (Remote MCP + OAuth — how PayBox and Coinbase's hosted products work — is the §19 hosted step.)
- **Language = Go.** Wraps the existing tested crypto core in-process; no crypto re-implementation. The exact Go MCP library is pinned at plan time (§13).
- **Configuration (out-of-band, via env):** `AGENTVAULT_CREDENTIAL`, `AGENTVAULT_VAULT`, proxy / Gateway / RPC endpoints, and the settlement `(scheme, network, asset)` the orchestration matches on.
- **The Gateway is a separate, Owner-run relay** (a locked actor) that holds the **gas-only** key and submits `Vault.requestPayment`; the MCP server and `agentpay` hold **no** key and construct **no** chain transaction — they POST ciphertext to it. Keys and transactions stay off the agent runtime (the North Star promise; what Coinbase/PayBox do). The hosted §19 product runs the Gateway for the user.
- **Attempt log:** the server keeps a **best-effort, in-memory** map keyed by `attempt_id` (status + settlement result), so `payment_status` can reconcile an attempt whose synchronous return was cut off by a client timeout. Lost on restart — consistent with the Enclave's own ephemeral state; not authoritative (chain settlement is).

## 5. Tool surface (the entire agent-facing API)

| Tool | Input | Returns | Behind it |
|---|---|---|---|
| `discover_payment_terms` | `resource_url` or a 402 body | parsed terms `{scheme, network, asset, amount, resource, payTo}` **or** `UNSUPPORTED_TERMS` | orchestration → SDK-01 (read-only parse; no Gateway contact, no funds move) |
| `request_payment` | `resource`, `terms` | **synchronous**: `{status, attempt_id}`; on `PAID` also `{resourceBody, txHash}`; else `status` ∈ `DECLINED` / `UNSUPPORTED_TERMS` / `VAULT_PAUSED` / `ENCLAVE_UNAVAILABLE` / `SETTLEMENT_FAILED`. Emits progress notifications while awaiting settlement. | orchestration (SDK-02…08) |
| `payment_status` | `attempt_id` | the Agent Status for that attempt from the in-memory attempt log (+ `{resourceBody, txHash}` if `PAID`); reconciles a `request_payment` whose sync return was cut off by a client timeout | attempt log → SDK-05 |
| `vault_info` | — | `{paused, balance, policyLoaded?}` **only** | `paused`/`balance` = chain RPC; `policyLoaded` = enclave `/state` via proxy — **may be unavailable**, marked so (DASH-17 pattern), never guessed |

No vault-initialization, deposit, policy, credential-rotation, pause, or withdraw tool exists on this surface.

## 6. Requirements (additive MCP block, EARS)

- **MCP-01** *(ubiquitous)* — The MCP server shall expose only the tools `discover_payment_terms`, `request_payment`, `payment_status`, and `vault_info`, and shall expose no vault-initialization, deposit, policy, credential-rotation, pause, or withdraw tool. *[Trace: J0/J3; §14; ENC-17]*
- **MCP-02** *(ubiquitous)* — The MCP server shall implement its tools over the x402 orchestration (SDK-01…08 behavior), calling the `go/pkg/x402` crypto core, and shall itself hold no signing key and construct no chain transaction. *[Trace: J1; SDK-03]*
- **MCP-03** *(ubiquitous)* — The MCP server shall be configured out-of-band with the operator-provisioned Credential, shall present it only inside the orchestration's encrypted request, and shall never return the Credential, the Reply private key, or a bearer Authorization to any tool caller, log, or model-visible field. *[Trace: J0; GW-04; SDK-03]*
- **MCP-04** *(event)* — When a caller invokes `vault_info`, the MCP server shall return only `paused`, on-chain `balance`, and an optional `policyLoaded` boolean, and shall never return the four policy rules, remaining budget, counters, or any Reason Code. *[Trace: J4; ENC-17/19; DASH-12]*
- **MCP-05** *(event)* — When `request_payment` resolves, the MCP server shall return a single, unambiguous Agent Status (SDK-05) — surfacing pause only as `VAULT_PAUSED` and never a specific Reason Code — augmented on `PAID` per MCP-06. *[Trace: J2/J3/J5; ENC-17; SDK-05]*
- **MCP-06** *(event)* — When `request_payment` (or `payment_status`) reports `PAID`, the MCP server shall return the Vendor's HTTP-200 resource body together with the settlement transaction hash. *[Trace: J1; SDK-04/06]*

**One flagged touch to an existing requirement.** MCP-06 surfaces the body the orchestration already fetches on the retry. **SDK-06** ("on Vendor 200, return PAID + settlement tx hash") gains one clause: *"…and the Vendor's 200 response body."* This is an edit to **`docs/REQUIREMENTS.md` text**, *not* to the protected code tree; the body is produced by the **new** orchestration, so `go/pkg/x402` needs zero edits. It is the **only** change to a frozen requirement.

*(Doc-sync note: `ARCHITECTURE.md` §8.1 drafts MCP-01…05; folding this block into REQUIREMENTS adds MCP-06 and the sync/attempt-log semantics — update §8.1 to match at fold-in.)*

## 7. User journeys (locked)

- **J0 — Connect.** Owner runs `claude mcp add agentvault --env AGENTVAULT_CREDENTIAL=… --env AGENTVAULT_VAULT=0x… -- agentvault-mcp` (or the Codex/Cursor equivalent); the agent gains four tools. The "connection" is the scoped Credential.
- **J1 — Pay (core loop).** *"Fetch the report at …/api/report and summarize."* → `discover_payment_terms` → `request_payment` → `PAID` + body + tx hash → the agent summarizes. Money moved Vault→Vendor; the agent held no key.
- **J2 — Decline (the wow).** The fourth call trips the private budget-window rule → flat `DECLINED`. Asked why, the agent genuinely cannot say — it received no reason. The real reason is Owner-only, out-of-band.
- **J3 — Pause (control).** Owner pauses on-chain (an Owner action, not an MCP tool); the agent's next `request_payment` → `VAULT_PAUSED`.
- **J4 — Check state.** `vault_info` → `{paused, balance, policyLoaded?}` only; `payment_status(attempt_id)` → the status for a prior attempt. Never rules/budget/counters.
- **J5 — Errors (fail-closed).** Unpayable terms → `UNSUPPORTED_TERMS` (no Gateway contact); enclave unreachable / machine unverified / poll timeout → `ENCLAVE_UNAVAILABLE`; settlement front-run → one retry, else `SETTLEMENT_FAILED`. **Note:** a *freshly-restarted or quarantined* enclave (ENC-10 300 s quarantine) or a *no-policy/recovery* state (ENC-02) surfaces to the agent as `DECLINED` (ENC-17 collapses reason codes), **not** `ENCLAVE_UNAVAILABLE` — so a healthy-but-just-restarted enclave isn't misread as a bug during the demo.

## 8. Error handling & statuses

The surface returns exactly the SDK-05 Agent Status set — `PAID`, `DECLINED`, `UNSUPPORTED_TERMS`, `VAULT_PAUSED`, `ENCLAVE_UNAVAILABLE`, `SETTLEMENT_FAILED` — and nothing internal. Every policy refusal (including quarantine/no-policy) collapses to `DECLINED` (no Reason Code to the agent). Failures fail closed. `request_payment` is synchronous with progress notifications; if a client still abandons the call (its own timeout), the payment may nonetheless settle on-chain — `payment_status(attempt_id)` is the reconciliation path, and the token's one-time nonce prevents any double-settle.

## 9. Security / trust boundary

The MCP server runs inside an **untrusted** agent runtime, so:

- **Agent-blind.** The agent sees only a status enum, the paid resource body + public tx hash on success, and non-sensitive `vault_info`. It never receives the four rules, remaining budget, counters, a Reason Code, the Credential, the Reply private key, or a bearer Authorization (MCP-03/04/05).
- **No key, no transaction.** The server signs nothing and constructs no chain transaction (MCP-02).
- **Only agent-safe tools exist** — no authority-changing tool is present to be invoked or prompt-injected (MCP-01).
- **SIMULATED disclosure** carries over unchanged (DM-01/02): the demo runs SIMULATED; confidentiality and hardware attestation do not hold; the host could forge up to the deposited balance. The Vault checks, the token's replay/window, pause, and Owner exit hold in both modes.

## 10. Competitive standard-alignment (validation)

Verified against both market leaders. Every mechanic here is the industry standard and matches Coinbase directly: **MCP** for connection, **x402 + EIP-3009 `transferWithAuthorization`** for payment, **EIP-1271 + EIP-712** for the contract signer (the foundation of Coinbase's own Spend Permissions). We invent no mechanic. We differentiate only on the **what**: decentralized **Flare FCC** enforcement (vs. centralized AWS Nitro / MoonPay MPC), **on-chain** EIP-1271 enforcement of exact terms + signer-pin + pause (vs. Coinbase's off-chain "MPC policy layer"), a **private** policy (vs. public on-chain grants), and an Owner-controlled vault with unilateral exit.

**Vocabulary placement:** use the shared vocabulary — *session cap* (= budget window), *per-transaction limit* (= max per payment), *allowlist* (= vendor allowlist) — in the **pitch and Owner-facing docs only, not in agent-facing tool descriptions.** The architecture (ARCH §8) deliberately keeps caps vocabulary off the agent surface (agent-blindness is a chosen advantage); agent-facing tool text says only that payments are *policy-bounded* and may return `DECLINED`, without implying the agent can read or infer the caps. *[S: eco.com Coinbase explainer; coinbase/spend-permissions; paybox.sh]*

## 11. Testing

- **Component tests (MCP layer):** tool schema + allowlist, incl. the 4-tool surface (MCP-01); tools run over the orchestration + crypto core, server holds no key (MCP-02); Credential never returned/logged (MCP-03); `vault_info` non-sensitive-only, `policyLoaded` may be unavailable (MCP-04); exactly one status, pause→`VAULT_PAUSED`, no Reason Code (MCP-05); `PAID` returns body + tx hash via `request_payment` and `payment_status` (MCP-06); `payment_status` reconciles a prior attempt.
- **Regression gate (hard, blocking):** all current Foundry + Go suites and `scripts/validate-demo.sh` stay green; the protected trees `go/pkg/x402`, `contracts/`, `go/internal/extension` stay **byte-unchanged** (SHA-256 gate green) — the new orchestration and the MCP server are new files, so the crypto core is untouched. (The SDK-06 change is REQUIREMENTS.md text, outside the code gate.)
- **End-to-end:** a real MCP client (or the MCP inspector/test harness) drives `discover → pay ×3 → decline` against Flare's unmodified reference x402 server on Coston2, using the canonical **1.00 / 0.12 / 0.40** fixture; the fourth call declines on the budget-window rule only. Measure the real round-trip latency here (feeds §13).

## 12. Deliverables

1. An MCP server (Go, stdio) plus the **x402 orchestration in new code** (a new package / in the server) over the unchanged `go/pkg/x402` crypto core.
2. A minimal **mint-Credential helper** — scaffolding for DASH-08 (256-bit random, shown once): it emits **only** the secret + its SHA-256 digest. The digest feeds the **one-time** `x402-policy-setup.sh` run; **the helper must not issue its own `SET_POLICY`** (that would re-trigger the enclave epoch-drift "got 0 settlements" trap).
3. Install docs: `claude mcp add` / `codex mcp add` / Cursor `mcp.json`, Credential via env.
4. Vocabulary placement per §10 (pitch/Owner docs, not agent tool text).
5. The one-clause SDK-06 edit to REQUIREMENTS.md text (§6).
6. Green regression gate (§11).

## 13. Open questions / risks (resolve at plan time)

- **Latency vs. timeouts (load-bearing for the demo).** The on-chain instruction+result round trip is *legitimately slow*; the risk is a *too-short* timeout falsely reporting `ENCLAVE_UNAVAILABLE` on a **healthy-but-slow** round. Evidence: SDK-05 nominally times out at **10 s** (REQUIREMENTS.md:281), yet the working driver uses a **60 s** HTTP timeout + a **2 s** settle sleep. Resolution (best practice): `request_payment` is synchronous with **MCP progress notifications**; the plan must **(a)** measure the real Coston2 round trip (§11 e2e), **(b)** raise the enclave-poll timeout from 10 s and document a generous MCP client timeout (MCP default is ~60 s), and **(c)** distinguish a *client-side give-up* (reconcile via `payment_status`) from a genuine *enclave-unreachable* (`ENCLAVE_UNAVAILABLE`). Caveat: some clients still time out despite progress notifications ([claude-code #58687]), so a measured, documented client timeout is required — not progress notifications alone.
- **Go MCP library** — official `modelcontextprotocol/go-sdk` vs. `mark3labs/mcp-go`. Pin in the plan (confirm stdio + progress-notification support).
- **Distribution** — `go install` binary vs. Docker vs. an `npx` wrapper, so `mcp add` is a clean one-liner. Pin in the plan.
- **Credential provisioning** — the mint helper is temporary DASH-08 scaffolding; the Dashboard supersedes it.

## 14. Not doing (explicitly)

Custom/bespoke Vendor · a real-weather endpoint via anything other than the reference server + a live upstream (API-08) · remote MCP + OAuth · Dashboard · Base/Bazaar payees · multi-agent · any change to the Vault, policy engine, settlement path, `go/pkg/x402` crypto core, actors, or trust model.

---

## Changelog — Rev 2 (independent review, 2026-08-04)

Folded in six findings + nits from the read-only review (no blockers; baseline + agent-blind trust boundary confirmed intact):
1. **Corrected the "thin shell / engine already does it" premise** — `go/pkg/x402` is six pure crypto helpers, not a complete engine; the orchestration lives in the driver mains and is re-homed to new code the server owns (§2, §4, §6 MCP-02).
2. **Fixed the byte-unchanged conflation** — `go/pkg/x402` stays 100% unchanged (new orchestration = new code); SDK-06 is a REQUIREMENTS.md *text* edit, a different artifact (§1, §6, §11).
3. **Resolved sync-vs-async + the dangling `payment_status`** — `request_payment` is synchronous, returns an `attempt_id`, emits progress notifications; `payment_status` is **kept** (reversing the earlier "drop it") and given a defined in-memory attempt log, as the post-client-timeout reconciliation path (§4, §5, §8).
4. **Re-framed the latency risk** — real danger is a too-short timeout on a healthy-but-slow round; measure + tune + distinguish client-give-up from enclave-unreachable (§13).
5. **Fixed vocabulary placement** — Coinbase caps vocabulary in pitch/Owner docs only, never agent-facing tool text (§10).
6. **Scoped the mint-Credential helper** — secret + digest only; never issues `SET_POLICY` (§12).
Nits: `vault_info.policyLoaded` may be unavailable (§5); J5 notes a restarted enclave declines rather than errors (§7); MCP-04 retyped *event*; MCP-05/06 phrasing clarified (§6); disambiguated the banned custom-Vendor wording (§1, §14).
