# AGENTVAULT — Project North Star
*Flare Summer Signal · Bounty 2 (Confidential Compute Apps) · v3.0 · July 21, 2026*
*Status: Product intent and MVP scope are aligned to `docs/REQUIREMENTS.md` v4 (the July 28, 2026 standard-x402 / EIP-1271 settlement pivot; see §24). The current implementation gates are G1–G4 in §16 and REQUIREMENTS.md §G (all closed). Supersedes the active product decisions in earlier North Star revisions while preserving their dated validation record in §24.*

**Epistemic legend — every material claim in this document carries one of four tags:**
- **[D]** Decided internally — a conclusion we reached through reasoning/discussion. Changeable by us; nobody else's authority.
- **[S: source]** Supported by source — backed by docs, transcripts, papers, articles, or repos. The source is named beside the claim.
- **[A]** Assumption — plausible, load-bearing, not yet verified. Every [A] must eventually become [S] or be removed.
- **[Q]** Open question — unresolved; tracked in §16 and §22.
**Source shorthand used throughout:**
- FCC-OV = dev.flare.network/fcc/overview
- SIGN-GUIDE = dev.flare.network/fcc/guides/sign-extension + github.com/flare-foundation/fce-sign
- HACK = DoraHacks "Flare Summer Signal" page (rules/judging/prizes, captured in HACKATHON.md)
- KICKOFF = Day 1 kickoff livestream transcript (in project; timestamps approximate)
- STP13 = Flare STP.13 proposal coverage (governance vote July 6–12; Songbird deployment; PMW XRPL-only at launch; Foundation-run TEEs on Google confidential compute)
- X402-SEC = arXiv security literature on x402: "Five Attacks on x402" (2605.11781), "Free-Riding the Agentic Web" (2605.30998), "Hardening x402: PII-Safe Agentic Payments" (2604.11430), "A402" (2603.01179), "A2A + x402" (2507.19550)
- CB-AW = current official Coinbase Developer Platform Agentic Wallet, Agentic Wallet CLI, Agentic Wallet MCP, and Non-Custodial Wallet documentation (verified July 21, 2026)
- AGT-LAND = broader agent-payments landscape reporting: spark.money "AI Agents and Crypto Payments" and fast.io "Best Payment APIs for AI Agents (2026)"
---

# 1. Project North Star

**AgentVault** — one-liner: **"Give your AI agent a spending budget, not a payment key."**

AI agents increasingly pay for APIs, data, compute, tools, and 402-gated endpoints on their Owners' behalf. The delegation problem is simple: an agent needs useful autonomy, but a payment key in an LLM-driven process is exposed to prompt injection, tool misuse, bugs, loops, and replay — with real money at the end of the failure **[S: X402-SEC]**.

**Product promise [D]: AgentVault keeps payment keys away from the Agent and uses a registered Flare FCC machine to enforce the Owner's private spending policy before USDT0 can leave an Owner-controlled on-chain Vault.** The singleton MVP serves one Owner and one Agent. The Agent holds only a revocable Credential, signs nothing, and sends no transaction. The Owner retains chain-only pause and withdrawal even if every off-chain service disappears.

Under **REAL** deployment in GCP Confidential Space, the policy and Credential are confidential from the host, the registered signing key is isolated, and code attestation holds. The sanctioned hackathon demo runs **SIMULATED**: those confidentiality, key-isolation, and hardware-attestation claims do not hold, and the host could forge authorizations up to the deposited Vault balance. Both modes retain the contract checks, replay and epoch checks, registered-machine checks, deposited-balance bound, and Owner exit **[D; S: FCC primary sources for the deployment mechanisms]**.

Why this is stronger than a generic FCC/privacy idea: FCC changes the trust model of the policy decision, the pain is validated by a broad agent-payment industry wave rather than asserted, and the whole policy-to-settlement loop is visible in one short demo (§12) **[D; S: CB-AW; AGT-LAND]**.

Why it is not "an x402 app with Flare added on": the demo speaks **standard x402** (the `exact` scheme with an EIP-3009 authorization), but the product is the **spending-authority layer** — private policy evaluation by a registered machine plus a non-custodial Vault that pays as an **EIP-1271 contract signer**. Positioned in one line: **the non-custodial, trustless (decentralized Flare FCC) version of Coinbase's Agentic Wallet — speaking standard x402** **[D]**.

# 2. Context: How We Got Here

Chronology, so future-us understands the path **[D throughout; sources noted]**:

1. Broad FCC ideation produced a scored pot (underwriting, identity, oracle, inheritance, guards, dark orders, prediction markets — see FCC_IDEATION_ROUND2.md §5 for the 22-idea universe).
2. **Dark Orders** (private conditional DEX orders) was selected first and validated deeply (DARK_ORDERS_VALIDATION_v1.1.md). It was then deprioritized for two compounding reasons: (a) the revenue thesis was gated on Flare spot volume that is currently thin — Flare DeFi TVL ~$120M concentrated in Kinetic/SparkDEX **[S: DeFiLlama + ecosystem reporting, June 2026 research pass]**; (b) category-level perception risk — confidential trading has famous precedents (Renegade, SUAVE, Aster "Hidden Orders" **[S: Aster launch coverage, March 2026 research pass]**), so judges may pattern-match it as generic even where field-convergence is low. External feedback echoed both points. The *architecture* knowledge (vault + encrypted intent + TEE-signed execution + escape hatch) transfers to AgentVault nearly intact.
3. Re-ranked ideation under monetization-weighted criteria placed **Agent Paymaster** (now AgentVault) first: it sits on the kickoff stream's least-exploited explicit signal — "if you can do something nice with payments and agents, that's also of a great use case" plus the x402 facilitator tease ("what you can do with x402 and having a facilitator… stay tuned") **[S: KICKOFF ~15:05–15:30]** — without being one of the CPO's broadcast examples (one-click yield, Hyperliquid perps, open-banking invoices **[S: KICKOFF ~12:20–25:40]**), which we treat as convergence traps precisely because every participant heard them **[D]**.
4. An independent model review contributed refinements that still hold: remove overclaims, lead with keeping keys away from the Agent, and bind every authorization to exact payment context. Its earlier recommendation for duplicate public monetary rails was superseded by requirements v3 **[D; historical review in project]**.
5. A dedicated problem-validation pass established that the naive framing ("no way to cap agent spending") is false: current products already provide self-custody/non-custodial wallets and spending controls. AgentVault therefore differentiates on private enforcement under REAL FCC, a signer tied to a registered Flare machine, an independently verifying Vault, unilateral Owner exit, and an Agent that never receives the spending key **[S: CB-AW; D for positioning]**.
6. Requirement inherited from the ideation constraints: useful beyond the Flare ecosystem, not a Flare-only demo; post-hackathon revenue without heavy distribution effort; buildable solo in ~5 weeks **[D]**.
# 3. Guiding Principles

**[D — all principles are internal decisions; several are anchored to hackathon signals as noted]**

1. **Product-first, not tech-first.** "This is not a school assignment… make something people want to use" **[S: KICKOFF ~19:25]**.
2. **Real user problem, not technology looking for a use case.** The problem statement must survive without mentioning TEEs (§4 does).
3. **Flare/FCC must be load-bearing** — stated at the precise level of §8's honest claim, never above it.
4. **Useful beyond the Flare ecosystem.** The concept is chain-agnostic; Flare is the launch venue for a reason we can defend (§7).
5. **Clear demo in 2–3 minutes**, one continuous story, no context-switching (§12).
6. **Feasible in ~5 weeks** by one person, with margin for the unknowns in §16.
7. **Minuscule but polished MVP** (§11's out-of-scope list is a commitment, not a suggestion).
8. **Avoid overclaiming.** Precise trust-model language only (§14). Absolute claims are attack surface — lesson learned twice (dLIMIT correction; "physically cannot spend" correction).
9. **No hidden infrastructure assumptions.** The MVP depends on the FCC instruction path and makes G1–G4 visible. It reuses Flare's open-source reference x402 server and `X402Facilitator` self-run and unmodified, but depends on no Flare-operated facilitator service, PMW, FTSO, native settlement, or Songbird (§10, §16).
10. **Monetization plausible without a token** (§19).
11. **Low-maintenance potential matters** — post-hackathon, this must run mostly by itself.
12. **Clarity for judges beats cleverness.** Judging explicitly rewards understandability: "Can the team explain the product, user, integration, and next steps clearly?" **[S: HACK judging criteria #5]**.
# 4. The Real Problem

Top-down, each level grounded:

**L0 — Agents now spend money.** Autonomous software initiates payments for APIs, inference, data, compute, and tools; OpenAI, Google, Coinbase, Stripe, and Mastercard all shipped agent-payment products in H1 2026 **[S: spark.money]**. Traditional rails structurally exclude agents: KYC/AML and card-network rules assume a natural person; "AI agents cannot open bank accounts. They cannot satisfy KYC requirements designed for humans" **[S: spark.money, quoting Coinbase CEO, Feb 2026]**.

**L1 — 402-style flows make machine payments natural but don't answer custody.** x402 (Coinbase, May 2025) revives HTTP 402: request → 402 + terms → retry with signed payment payload → facilitator verifies/settles on-chain → resource delivered **[S: X402-SEC, protocol descriptions]**. It reached ~130M cumulative transactions by May 2026, settled almost entirely in USDC on Base/Solana, and is integrated into Google AP2, Cloudflare, Stripe, AWS Bedrock **[S: Free-Riding, 2605.30998]**. x402 standardizes *how a payment is requested and settled*. It deliberately does not answer: **who holds the agent's spending authority, and what bounds it?** The signed payment payload has to come from *some* key governed by *some* policy — that layer is out of protocol scope **[S: X402-SEC; D for the framing]**.

**L2 — Existing answers and their tradeoffs** **[S: CB-AW; AGT-LAND unless noted]**:
- **Raw key in the agent's environment.** Unbounded loss under prompt injection, tool misuse, bugs, loops, replay — the documented x402 attack classes **[S: X402-SEC]**.
- **Human approval per payment.** Defeats autonomy; collapses at machine frequency **[D, uncontested]**.
- **Public allowance/policy contracts** (Permit2 allowances and session-key or smart-account controls). They can provide transparent, non-custodial enforcement, but the policy is public and rich rolling or relationship-sensitive rules are awkward to keep private in contract code.
- **Agentic wallet platforms.** Coinbase's current official materials describe its Agentic Wallet CLI as a self-custody wallet controlled by the agent, with private keys isolated in Coinbase infrastructure and configurable per-session/per-transaction limits; its MCP product keeps limits, transfers, and onramp actions under user control. CDP also documents non-custodial wallets for agentic applications **[S: CB-AW, verified July 21]**. These are credible alternatives, not a custodial straw man. AgentVault chooses a different authority model: funds sit in an Owner-controlled application Vault, the Agent receives a Credential rather than wallet control, private policy enforcement under REAL is tied to a registered Flare machine, and the Vault independently checks that identity and the signed payment terms before USDT0 moves **[D]**.
- **Pre-funded small hot wallets.** Caps loss per wallet but doesn't stop in-budget abuse, scales miserably (funding ops per agent), and provides no policy at all **[D]**.
**L3 — AgentVault's defensible position.** The submission is designed to demonstrate a particular combination: under REAL, private policy enforcement within registered Flare confidential compute; a Vault that, as an EIP-1271 signer, independently pins and verifies the registered signer and the exact settlement terms (`to`/`value`) on-chain — with one-time-nonce/replay and the validity window enforced by the settlement token and policy-epoch rollback resisted operationally (§8/§14/§24-B), not re-derived on-chain; Owner-controlled USDT0 with unilateral exit; an Agent that never holds the spending key; and a complete **standard x402** (`exact` + EIP-3009) policy-to-settlement loop on Flare **[D; S: FCC primary sources for the mechanism; contract-level PoC `poc/x402-eip1271`]**. G1–G4 must close before the full demonstration is claimed. We do not claim nobody else can or does provide private controls.

Who feels this: Owners — developers/small teams whose agents spend real budgets — they already treat a drained agent wallet as a quantified security/budget risk and already buy guardrails (Payman's entire product is this fear) **[S: fast.io; AGT-LAND]**.

# 5. Target User

**Primary (the only user the MVP serves) [D]:** the **Owner** *(locked actor vocabulary; full actor model in docs/REQUIREMENTS.md §1)* — a developer or small team running an AI agent that must pay for APIs, data, compute, tools, or 402-gated endpoints. Technically capable (can add an SDK or configure a Gateway), crypto-comfortable but not necessarily crypto-native, and budget-accountable because the deposited USDT0 is theirs.

**Secondary (acknowledged, not served in MVP) [D]:** agent-framework developers (LangChain/CrewAI/MCP-server authors) who might embed AgentVault; API providers experimenting with x402 monetization; crypto-native automation developers; teams running autonomous bots; future Flare-native agent flows (FAssets/PMW/XRPL settlement — roadmap only, §7/§9).

MVP discipline: one Owner, one Agent, one singleton Vault, and one reference Vendor. Every feature request from secondary personas is deferred by default **[D]**.

# 6. Core Product Thesis

**Thesis [D]:** AgentVault lets an Owner grant an AI Agent bounded request authority without giving it a payment-signing key. The Owner initializes the singleton Vault, deposits Coston2 USDT0, and configures one private spending policy. A registered FCC machine evaluates requests and signs only exact, policy-passing **EIP-3009 authorizations**. The Vault, as an **EIP-1271 payer**, independently verifies on-chain that the registered, pinned signer authorized this exact `to`/`value`; the settlement token enforces the validity window and one-time nonce; Owner pause and the deposited-balance bound remain. Resource/request/epoch context is committed by the TEE into the EIP-3009 nonce and enforced operationally, not re-derived on-chain (§14, §24-B).

Non-negotiable properties of the thesis:
- **The Agent never receives a payment-signing key and signs/sends no transaction.** It holds only a revocable Credential for making requests. The SDK encrypts each request to the verified active Enclave key **[D]**.
- **The Gateway has zero spend discretion.** It pays instruction gas and fees, relays request/result ciphertext, and sees public correlation metadata. Fresh authenticated Request IDs prevent ciphertext replay from producing multiple Authorizations; a per-request Reply Key keeps the bearer Authorization hidden from the Gateway. It can censor or delay, but cannot read, redirect, redeem, or invent a payment **[D]**.
- **Exactly one private policy contains exactly four Owner-configured rules:** maximum per payment, rolling budget window, Vendor allowlist, and rate limit. Metadata is machine-populated. USDT0 is evaluated at the labeled MVP assumption `1 USDT0 = 1 USD`; no oracle call is needed **[D]**.
- **The deposited USDT0 balance is the sole public monetary exposure bound.** There is no second set of public per-payment or daily caps. A compromised or reset Enclave can authorize up to the deposited balance; that is the disclosed limit **[D]**.
- **The Owner keeps unilateral chain-only pause and withdrawal**, exercisable with the Enclave, Gateway, and Service Operator offline **[D]**.
- **The whole system is understandable in one demo** (§12) **[D]**.
# 7. Why Flare?

- The hackathon explicitly runs a **Confidential Compute Apps bounty** ($6k pool; $4k/$2k) and judges on product usefulness, meaningful Flare integration, working demo, evidence of new work, clarity/future potential **[S: HACK]**.
- The kickoff stream named the category: payments + agents ("if you can do something nice with payments and agents, that's also of a great use case… payments that are hidden beneath, that just happen") and teased x402 facilitator news **[S: KICKOFF ~15:05–15:30]** — AgentVault is the non-obvious derivative of that signal rather than a copy of a broadcast example **[D]**.
- **FCC is directly the right primitive:** current `tee-node` source exposes localhost `POST /sign`; it Keccak-hashes the supplied bytes and signs through the TEE node's registered machine key. The current Weather Insurance guide verifies signed native `ActionResult`s on-chain. AgentVault applies those primitives to private spending policy **[S: tee-node `server.go` and `crypto.go`; Flare Weather Insurance guide, verified July 21]**.
- **Coston2 is the MVP deployment target.** C2FLR funds gas and FCC instruction fees only; USDT0 is the only Settlement Asset **[D; S: Flare network/faucet documentation]**.
- **The MVP has no outbound Enclave dependency.** It treats `1 USDT0 = 1 USD` for policy evaluation. This is a scope and reliability decision, not an FCC limitation: Flare's current Weather Insurance extension calls OpenWeatherMap from inside the Enclave **[D; S: Flare Weather Insurance guide]**.
- **FTSO-expanded pricing** is roadmap material, not an MVP dependency **[D]**.
- **PMW / FAssets / XRPL settlement is roadmap only**: STP.13 (vote July 6–12) deploys FCC to Songbird with PMW supporting XRPL payments initially, Foundation-run TEEs **[S: STP13; KICKOFF ~2:14–6:25]**. Nothing in the MVP may depend on it (§3.9).
- **Strategic framing for Flare:** the submission showcases Flare as *infrastructure for safe agentic commerce* — a new category for the chain — rather than another DeFi app; the stream explicitly invites infrastructure-need signals ("this is for sure going to be a strong signal for us to… add a specific extension that covers your use case") **[S: KICKOFF ~27:30]**.
Feasibility is strong but not complete: current source supports the design and historical experiments proved useful pieces, while G1–G4 remain explicit repository/deployment gates (§16). In particular, the exact registered-signer-to-settlement chain has not yet been proven end to end **[A]**.

# 8. Why FCC Is Load-Bearing

What FCC contributes, precisely:

1. **Registered signing identity.** The Enclave calls the TEE node's localhost `POST /sign` endpoint; the Vault recovers the signer and requires it to equal the pinned `activeMachine`, have `PRODUCTION` status, and belong to the Vault's extension **[S: tee-node source; D: v3 profile; A until G4 closes the repository-specific chain]**.
2. **Private policy evaluation under REAL.** The Dashboard and SDK encrypt to a current machine key verified through proxy `/info` plus the registry. In REAL, policy and Credential plaintext remain confidential from the host. In SIMULATED, the host can observe them; the demo says so **[D; S: FCC deployment modes]**.
3. **Confidential rule checks.** The Enclave evaluates maximum per payment, a rolling budget window, Vendor allowlist, and rate limit in private state. Policy-rule refusal detail is encrypted for the Owner; the requester and Gateway receive one uniform decline **[D]**.
4. **A capability-bounded round trip.** Exact Vendor, amount, resource, policy epoch, and Request ID are signed. The bearer Authorization is encrypted to the SDK's ephemeral Reply Key, so the Gateway never receives it in plaintext **[D]**.
5. **Independent settlement verification (EIP-1271).** The Vault does not accept "the backend said yes." Through its EIP-1271 `isValidSignature`, it verifies on-chain that the **registered, pinned `activeMachine` (PRODUCTION + extension-bound)** authorized this exact payment: the EIP-3009 signature binds `to` and `value`, the settlement token enforces the validity window and one-time nonce (replay), and Owner pause makes the Vault authorize nothing. Honestly softened: `resourceHash`, `requestId`, and `policyEpoch` are **committed by the TEE into the EIP-3009 nonce at signing** and enforced by the operational controls (ENC-05 stale-policy rejection, the ≤300 s validity window, pause-before-update), **not re-derived on-chain at settle** as the retired custom scheme did **[D; S: FCC registries and signing source; contract-level PoC `poc/x402-eip1271`]**.
6. **Policy secrecy has a security function, not just a privacy aesthetic:** an agent (or its prompt-injector) cannot reason its way around limits it cannot observe; vendors cannot price-discriminate against known budgets; competitors cannot read vendor relationships **[D]**.
**The honest caveat, binding for all materials [D]:** public contracts and current agentic wallets already enforce spending controls. We therefore never claim that agent budgets are impossible without FCC or that AgentVault uniquely solves them. The claim is narrower: AgentVault is designed to demonstrate private policy enforcement under REAL FCC, tied to a registered Flare machine and independently checked by an Owner-controlled Vault, while keeping the payment key away from the Agent.

# 9. What AgentVault Is Not

**[D — this list is a scope contract; violations require rewriting this document first]**

Not: a generic wallet · a DeFi trading bot · a marketplace of paid APIs · a multi-agent enterprise platform · an XRPL/PMW/FAssets/FTSO/native-settlement product in the MVP · a production banking platform · a project claiming SIMULATED confidentiality or real hardware attestation · a project claiming the deposited balance cannot be lost under host or Enclave compromise.

# 10. x402 / 402 Positioning

- x402/402-style flows are the **payment request/response pattern**: paid API returns `402 Payment Required` with terms; payer retries with a signed payment payload; verification/settlement happens on-chain, typically via a facilitator; production x402 settles overwhelmingly USDC on Base/Solana via EIP-3009-style authorizations **[S: X402-SEC]**.
- AgentVault occupies the layer x402 doesn't specify: **where the agent's spending authority lives and what bounds it** (§4 L1) **[D]**.
- **MVP wire profile [D]:** the demo speaks **standard x402** — the `exact` scheme with an **EIP-3009 `TransferWithAuthorization`** payload — on the Vendor-advertised network/asset (demo: Coston2 USDT0). The fund-holding Vault pays as an **EIP-1271 contract signer**: the registered TEE signs the EIP-3009 authorization, and the Vault's `isValidSignature` attests it. Proven at contract level in `poc/x402-eip1271` (8/8 tests).
- **Reference implementations [D]:** the demo SDK produces a standard X-PAYMENT header, and settlement runs the **stock x402 path** — Vendor → facilitator → EIP-3009 token → the Vault's `isValidSignature`. No custom Vendor and no `Vault.settle` is built. The demo reuses **Flare's reference x402 server and `X402Facilitator` unmodified**; the settlement token is Flare's reference `MockUSDT0` with a one-line `SignatureChecker` swap, offered upstream to Flare.
- **Interoperability boundary [D]:** AgentVault interoperates with any standard x402 `exact` endpoint. The single boundary is the **settlement token**: it must verify authorizations through an EIP-1271-capable path (OpenZeppelin `SignatureChecker`, which accepts both EOAs and contract signers) so a non-custodial Vault can be the payer. Tokens that hard-code `ECDSA.recover == from` accept EOA payers only; USDC v2.2 already accepts EIP-1271 contract signatures. Whether production third-party facilitators run the EIP-1271 verify path is a roadmap `[Q]`.
- **Pitch discipline [D]:** "AgentVault is the private, non-custodial spending-control layer for **standard** agentic x402 payments" — the honest line is "standard x402 on Flare, paid by a non-custodial vault".
# 11. MVP Scope

**In scope [D; requirements v4]:** one pre-deployed singleton Vault on Coston2 · one Owner · one Agent · one active registered Enclave machine · one Gateway · one Service Operator · one **stock x402 Vendor** (demo: Flare's reference x402 server, unmodified) · USDT0 as the sole Settlement Asset · C2FLR for gas/instruction fees only · exactly one private policy with exactly four Owner-configured rules (**maximum per payment; rolling budget window; Vendor allowlist; rate limit**) · machine-populated policy metadata · explicit `1 USDT0 = 1 USD` policy assumption · registered TEE `/sign` authorization of the EIP-3009 payment · encrypted Gateway round trip with one-time Request ID and Reply Key · **standard x402 `exact` (EIP-3009) request/pay/retry flow with the Vault as EIP-1271 payer** · Dashboard with retained policy, settled-spend history, latest 256 blocked instructions, pause, withdraw, policy lifecycle, and recovery **[D]**.

**Out of scope [D]:** C2FLR/native settlement · native asset sentinels · multiple settlement assets · FTSO conversion · public `perSettlementMax`, `dailyCeiling`, `dayOutflow`, or other duplicate monetary caps · **any AgentVault protocol/per-payment fee (deferred; §19)** · a custom Vendor or custom settlement scheme · multi-vault/multi-tenant/multi-agent use · XRPL/PMW/FAssets · TOTP/2FA · marketplace · batching/channels/high-frequency claims · production security or banking claims. FTSO-expanded pricing, third-party-facilitator EIP-1271 interoperability, and metered monetization are roadmap only.

# 12. Demo Script (2–3 minutes)

**[D]** One continuous take, two visible surfaces (terminal + dashboard), explorer tab for receipts.

> *Note: the concrete amounts below (0.12 / 0.40 / 0.36 / 0.48) are the original design figures. The binding, as-demonstrated fixture follows the **unmodified reference server's advertised price** — 0.10 USDT0 per call, 0.35 USD budget window (so three settle for 0.30 and the fourth reaches 0.40 attempted, failing only the budget-window rule) — per `docs/REQUIREMENTS.md` API-07. The narrative below is illustrative; API-07 is normative.*

1. (0:00) Owner initializes the pre-deployed singleton Vault and deposits **1.00 USDT0**. The Dashboard labels C2FLR as gas-only and shows the USDT0 balance.
2. (0:20) Owner configures the one private policy: **$0.15 maximum per payment; $0.40 rolling budget window; the demo Vendor allowlisted; a rate limit permitting at least four calls in that window**. The Dashboard labels the MVP assumption **1 USDT0 = 1 USD**, verifies the active machine key, encrypts in the browser, and submits the policy through the Vault's instruction path. The narrated demo allows for on-chain instruction/result latency.
3. (0:40) Terminal: agent given a task ("compile a weather risk brief"). It calls the paid API → **402 Payment Required** on screen.
4. (0:55) The Vendor quotes **0.12 USDT0**. For each call, the SDK creates a fresh Request ID and Reply Key, encrypts the exact request, and sends ciphertext to the Gateway. The Gateway pays gas and relays it through `Vault.requestPayment`; the registered Enclave approves and encrypts the **EIP-3009 authorization + signature** to the Reply Key; the Vendor submits a standard **X-PAYMENT**, and the **facilitator settles it through the EIP-3009 token, which calls the Vault's `isValidSignature`** — USDT0 moves Vault→Vendor with the Vendor's own gas key. Three calls pass. The Dashboard shows three settlements (**0.36 USDT0 settled**) and explorer links. The Vault balance stays ample, so balance is not a competing refusal cause.
5. (1:45) The fourth **0.12 USDT0** attempt reaches **0.48 cumulative attempted spend** and fails only the private rolling budget-window rule. The Agent sees a flat decline. The Owner's Dashboard verifies the native FCC result signature, decrypts the Owner-only blocked-attempt explanation, and continues to label chain history as **settled spend**, not authoritative remaining budget.
6. (2:10) The Owner hits **pause**; the Agent's next attempt fails instantly (the Vault's `requestPayment` reverts on-chain before reaching the Enclave); the Owner withdraws remaining funds in one transaction.
7. (2:30) Closing line: **"The Agent never held a payment key. This simulated demo preserves the Vault checks and Owner exit, but not host confidentiality or hardware attestation; in REAL Confidential Space, the registered Flare machine also protects the policy, Credential, and signing key from the Service Operator."**
Judge-friendliness: every beat is observable (402 in terminal, tx in explorer, tick in dashboard); no beat requires believing us **[D]**.

# 13. Current MVP Topology (Architecture Input, Not an Architecture Draft)

Requirements v3 fixes the product-level topology below. The architecture phase may choose implementation structure within it, but must not reopen these product decisions **[D]**.

- **Singleton Vault:** one pre-deployed, non-upgradeable Coston2 contract is initialized for one Owner. It holds only USDT0 for settlement, is the extension's sole `InstructionSender`, pins one active machine, **pays as an EIP-1271 signer via `isValidSignature`**, and preserves pause, withdrawal, balance, and `policyEpoch` on-chain (nonce-replay is enforced by the EIP-3009 settlement token, not by the Vault).
- **Dashboard:** composes exactly four private rules, machine-populates metadata, retains the Owner's local/encrypted policy configuration, verifies `/info` against the registry, encrypts policy submissions, verifies native FCC result signatures, and drives `NONE → PENDING → LIVE → UPDATING/RECOVERY_REQUIRED`.
- **Agent SDK and Gateway:** the SDK verifies the active machine, creates a one-time Request ID and Reply Key, encrypts exact terms, and sends ciphertext to the Gateway. The Gateway pays `requestPayment` gas/instruction fees and polls the public proxy for the result. It never receives plaintext or the bearer Authorization.
- **Enclave:** receives `SET_POLICY` and `REQUEST_PAY` through the on-chain instruction path and framework `POST /action`. It has no custom public payment route. It keeps private policy, counters, and consumed Request IDs in memory; evaluates USDT0 at par; signs the **EIP-3009 authorization** through localhost `POST /sign` (submitting the EIP-712 preimage); and encrypts the authorization + signature to the Reply Key.
- **Vendor:** a **stock x402 Vendor** (demo: Flare's reference server, unmodified) advertises standard `exact`/EIP-3009 terms, owns the gas key, and settles via the **facilitator → EIP-3009 token → Vault `isValidSignature`** path, returning the resource plus the settlement tx hash.
- **Proxy:** exposes `/info` and result lookup. It is not a custom payment handler.
- **No outbound Enclave dependency:** the MVP needs no RPC, FTSO, or price API inside the Enclave. This is a reliability choice, not a categorical FCC networking rule.

An accepted policy submission always advances the chain epoch. If the matching Enclave result fails or times out, the state is `RECOVERY_REQUIRED`, not the prior `LIVE`. Restart loses policy, counters, and Request IDs; recovery advances the epoch and re-encrypts the retained policy to the verified current machine key. If machine identity changed, the Owner pauses, rotates, recovers to `LIVE`, then unpauses **[D]**.

# 14. Security / Trust Model Notes

**[D — binding language and design commitments]**

| Property | REAL — GCP Confidential Space | SIMULATED — sanctioned hackathon demo |
|---|---|---|
| Policy/Credential confidentiality from host | Holds | Does not hold; host can observe them |
| Registered signing-key isolation | Holds | Does not hold; host controls the signing environment |
| Code/hardware attestation | Holds | Simulated; do not call it real attestation |
| Service Operator power | Can censor or delay, not spend | Can censor/delay and can forge up to deposited balance |

**Holds in both modes:** the Agent has no payment-signing key and sends no transaction; the Vendor owns settlement gas; the Gateway has no spend discretion; the Vault, **via EIP-1271**, enforces the exact signed `to`/`value` and the pinned registry-attested signer; the **EIP-3009 settlement token** enforces the validity window and one-time nonce replay; Owner pause makes the Vault authorize nothing; the deposited balance bounds settlement; the Owner can pause and withdraw on-chain without any off-chain service. Epoch/resource/request binding is committed by the TEE into the EIP-3009 nonce and enforced operationally (ENC-05 + ≤300 s window + pause-before-update), not re-derived on-chain.

- **Authorization profile:** the standard **EIP-3009 `TransferWithAuthorization`** (`from`=Vault, `to`=Vendor, `value`, `validAfter`=0, `validBefore`=issuance+300, `nonce`) signed by the registered TEE. The `nonce` is `keccak256(abi.encode(requestId, resourceHash, policyEpoch))` — a context commitment binding the request, resource, and epoch even though the token stores only the nonce, so the Dashboard/Owner can recompute it to correlate.
- **Registered signer:** the TEE node's localhost `POST /sign` endpoint signs the EIP-712 preimage of the EIP-3009 authorization with the registered machine key. The Vault's `isValidSignature` accepts only the pinned `activeMachine` with `PRODUCTION` status and the Vault's extension. The full mechanism is proven at contract level (`poc/x402-eip1271`) and closed on FCC by G4.
- **Gateway:** request ciphertext replay consumes no second Authorization because authenticated Request IDs are one-time. Reply-Key encryption prevents the Gateway from redeeming a successful bearer Authorization. The Gateway can censor or delay, but cannot redirect, redeem, or invent a payment.
- **Private rule state:** policy, rolling counters, and Request IDs are best-effort Enclave state and disappear on restart. The Dashboard never labels settlement-derived spend as the Enclave's exact remaining budget because issued-but-unsettled Authorizations are counted privately.
- **Recovery / epoch-rollback resistance:** each accepted policy submission advances `policyEpoch`. Because the epoch is no longer re-checked on-chain at settle, rollback resistance is now the composite of: the TEE refusing to sign under a stale policy (ENC-05), the ≤300 s EIP-3009 validity window expiring in-flight authorizations, and the pause-before-update flow (DASH-19) blocking settlement across the transition — so an epoch rollback moves no funds. Updates fail closed. A post-epoch rejection/timeout becomes `RECOVERY_REQUIRED`. Recovery re-encrypts the retained policy at the next epoch; machine changes require pause → rotate → recover to `LIVE` → unpause. Counters reset, so honest worst-case exposure after compromise/reset is the deposited USDT0 balance.
- **Owner monitoring:** policy-rule refusals carry Owner-only encrypted detail inside signed native FCC results; requester and Gateway see a flat decline. The Dashboard verifies the native result signature first and considers at most the latest 256 payment instructions.
- **Banned claims:** "impossible to drain"; "the Service Operator cannot read" without REAL qualification; "simulated attestation is real"; "the full registered-signer settlement chain is already proven"; or any bound smaller than the deposited balance under host/Enclave compromise.
# 15. Validated Assumptions

- Agentic payments are a real, growing, industry-validated category — five major-company product launches in H1 2026 alone **[S: spark.money; AGT-LAND]**.
- x402/402-style flows are real infrastructure (~130M cumulative txs; enterprise absorption) and create a natural need for an agent-side spending-authority layer **[S: Free-Riding 2605.30998; X402-SEC]**.
- Giving an agent a raw key is a documented-bad security model (attack classes cataloged) **[S: X402-SEC]**.
- Human approval per payment defeats autonomy at machine frequency **[D, uncontested premise of the entire category]**.
- Current Coinbase Agentic Wallet documentation describes self-custody/non-custodial behavior plus per-session and per-transaction controls; AgentVault must differentiate on its own trust model rather than deny those capabilities **[S: CB-AW, July 21]**.
- Current `tee-node` source confirms that localhost `POST /sign` uses the TEE node key after Keccak hashing and EIP-191 signing; current Weather Insurance guidance verifies a native signed result on-chain **[S: primary Flare source, July 21]**.
- Current Weather Insurance guidance performs an outbound weather API request from the Enclave, so FCC does not categorically forbid outbound networking. AgentVault simply has no outbound dependency in its MVP **[S]**.
- Historical July 14–15 work proved custom allow/refuse signing with an imported deterministic application key. The July 17 registry tool separately proved machine status, extension membership, and InstructionSender lookup. These were separate proofs, not a complete signature → registered-machine → settlement chain **[S: §24]**.
- The demo story is clear and judge-compatible (observable beats; §12) **[D]**.
- The idea is broader than Flare while giving Flare a load-bearing role (§7, §8) **[D]**.
- Plausible non-token monetization paths exist (§19) **[D, mechanism; A, scale]**.
- The kickoff stream explicitly invited payments+agents products and product-first submissions **[S: KICKOFF]**.
# 16. Implementation Gates and Open Questions

No product-level conflict was found between requirements v3 and current primary Flare source. Four implementation gates remain visible **[A unless noted]**:

1. **G1 — Coston2 instruction/registration integration.** Current configured `sendInstructions` and TEE-registration attempts revert `only reward offers manager` (observed since July 17). The observation is proven; root cause and ownership are not. It blocks the live instruction write path and therefore demo beats 2, 4, and 5. Do not call it external, environmental, or "not our code" without evidence.
2. **G2 — message/result sizes.** Confirm limits for the encrypted policy, encrypted request, Reply-Key-encrypted success result, and Owner-key-encrypted refusal result. Reduce closed payloads within scope or use a Flare-sanctioned reference mechanism if required.
3. **G3 — active-machine invariant.** Confirm the deployment can enforce exactly one active machine for the extension or can pin an explicit machine list through registration/rotation.
4. **G4 — identity closure.** From the custom handler in SIMULATED mode, call localhost `POST /sign` with fixed v3 authorization bytes; recover the signer with the exact v3 digest; prove it equals proxy `/info` `teeId` and the registry-verified Vault `activeMachine`; and verify one native signed `ActionResult` envelope. Source semantics are confirmed, but this exact repository chain has not run.

Non-blocking product/roadmap questions: how judges weight SIMULATED versus REAL deployment; the future hosted multi-tenant extension model; and whether production third-party x402 facilitators run the off-chain EIP-1271 verify path a contract payer needs. None changes the singleton MVP **[Q]**.
# 17. Risks

**[D — ranked, brutal]**

1. **G1 blocks the live instruction path.** Until diagnosed and cleared or Flare provides a sanctioned route, the core live demo is no-go. Its ownership is unknown (§16).
2. **G4 identity closure is not yet proven in this repository.** Source feasibility is not a substitute for the exact signer → `/info` → registry → `activeMachine` → settlement test.
3. **SIMULATED trust is weaker.** A compromised host can read policy/Credential and forge up to the deposited balance. The demo must lead with this disclosure rather than imply REAL guarantees.
4. **Restart resets private counters.** Epoch recovery prevents stale policy reuse but cannot reconstruct issued-Authorization counters; the deposited balance is the honest worst-case bound after reset.
5. **On-chain-per-request latency.** Every payment request waits for instruction and result processing. This is an accepted MVP consequence; the demo script must leave enough time and avoid high-frequency claims.
6. **Settlement-token EIP-1271 boundary.** A standard x402 token that hard-codes `ECDSA.recover == from` accepts EOA payers only, so a non-custodial Vault cannot pay through it unmodified. The demo token carries the one-line `SignatureChecker` swap (to be upstreamed); production targets like USDC v2.2 already accept EIP-1271 payers. Every product surface must state this token boundary rather than imply every x402 token works unmodified.
7. **Over-scoping.** Native assets, FTSO, duplicate public caps, multi-tenancy, PMW/XRPL, and facilitator work are easy distractions; §11 is binding.
8. **Demo flakiness and stale placeholders.** Use scripted fallbacks, preflight the chain and proxy, and check shipped environment templates for unresolved placeholders before any run (§24).
9. **Security or competitive overclaim.** "Impossible to drain," unqualified confidentiality, and "Coinbase is custodial" would undermine an otherwise credible submission.
# 18. How To Avoid Failure

**[D]** Clear G1–G4 in the order that maximizes independent evidence. Keep the vertical slice USDT0-only and singleton. Do not add an outbound price dependency. Make on-chain instruction latency visible in rehearsal timing. Use the exact API-07 demo fixture every time (1.00 deposit · the unmodified reference server's advertised 0.10 price · 0.35 budget · rate ≥ 4 — the original 0.12/0.40 figures predate the unmodified-server pricing). Keep the Agent deterministic for the payment beats, with an LLM wrapper only where it cannot destabilize settlement. Preflight the proxy, machine identity, policy state, gas balances, and USDT0 balance. Apply §14 wording to every UI, README, slide, and spoken claim.

# 19. Monetization / Post-Hackathon Potential

**Paths [D]:** hosted REAL AgentVault service (we run the attested Enclave; developers self-serve) · usage fee (bps) per authorized payment (**roadmap; the MVP charges no protocol fee — the on-chain fee parameters are removed, §11/§24-D**) · monthly plan per Agent/project for teams · API fees for the policy-signing infrastructure if frameworks embed it · paid dashboards/alerts/audit-logs tier · integration fees from API providers or Agent frameworks (later; requires BD, so not load-bearing).

**Why plausible [S: AGT-LAND; D]:** Owners already pay for every layer of their stack; spend-safety purchases are loss-prevention with a quantifiable counterfactual (Payman's existence proves willingness-to-pay for exactly this fear); usage-based pricing rides payment volume with near-zero marginal cost — compatible with the low-maintenance requirement.

**Blockers, honestly [S/D as noted]:** agentic payments are early and hype-cyclical — x402 monthly volume peaked late 2025 and has since contracted **[S: Free-Riding 2605.30998]**; x402's long-term dominance isn't guaranteed (five competing protocols from majors **[S: spark.money]** — mitigated by being protocol-agnostic at the authority layer); security expectations for custody-adjacent products can get heavy (audits) before serious money arrives; without real payment volume, revenue is deferred — the same structural bet as every product on a young chain, stated openly (§2, inherited lesson).

# 20. Hackathon Submission Positioning

**[D, structured against HACK submission requirements [S]]**

- **Bounty:** Confidential Compute Apps. (Secondary interop relevance only if XRPL stretch ships — do not claim otherwise.)
- **Product description:** AgentVault keeps payment keys away from the Agent. A registered Flare FCC machine enforces the Owner's private four-rule policy before USDT0 can leave an Owner-controlled Vault; the Owner retains unilateral pause and withdrawal.
- **Target user:** developers and small teams running AI agents that pay for APIs, data, and tools.
- **How it uses Flare:** the Coston2 FCC instruction path carries encrypted policy/payment requests; the TEE node's registered machine key signs exact **EIP-3009** authorizations; the Vault **pays as an EIP-1271 signer** and independently verifies that identity; USDT0 settles on Coston2 **through a standard x402 facilitator**. Under REAL, Confidential Space protects policy, Credential, and signing key from the Service Operator. FTSO-expanded pricing and PMW/XRPL are roadmap only.
- **Program-original work target:** the EIP-1271-payer Vault contract, the policy engine, the standard-x402 SDK, the Dashboard, and the settlement token's one-line `SignatureChecker` swap; fce-sign and Flare's reference x402 server/`X402Facilitator` remain acknowledged templates (reused unmodified, not rebuilt). The final submission must claim only artifacts actually completed during the program. Delta-clarity is a judged criterion **[S: HACK #4]**.
- **Deployment claim:** describe deployed addresses only after they exist. Until then this README/North Star describes the requirements target and historical feasibility work, not a finished system.
- **Demo:** §12 live with a recorded backup; disclose SIMULATED before the closing security claim.
- **Roadmap:** **upstream the settlement-token `SignatureChecker` (EIP-1271) patch to Flare** · production x402 facilitators verifying EIP-1271 payers · FTSO-expanded pricing · additional settlement assets · multi-vault/multi-agent service · PMW/XRPL · metered/hosted monetization · REAL deployment hardening and audit.
- **The sentence judges should remember:** *"AgentVault keeps the Agent away from payment keys and uses a registered Flare FCC machine to enforce the Owner's private policy before USDT0 can leave the Owner's Vault."*

# 21. What To Validate Before Architecture and Implementation

**[D — current order]**

1. Diagnose G1 with evidence and clear the live Coston2 instruction/registration path or obtain a Flare-sanctioned path.
2. Measure G2 payload/result size limits using the exact closed v3 shapes.
3. Confirm G3's single-active-machine pin and rotation invariant on the intended deployment.
4. Execute G4 exactly: `/sign` identity closure plus one verified native `ActionResult` envelope.
5. Draft the architecture against requirements v3 and `docs/JOURNEY_PLAN.md`; do not revive v1/v2 assets, caps, crypto profile, routes, or restart reconstruction.
6. Implement the smallest vertical slice and prove the canonical first-three-pass/fourth-declines demo on Coston2.

# 22. Questions for Flare Support

1. What current Coston2 state or authorization condition causes the observed `only reward offers manager` revert, and which component owns the remedy? **[G1; do not presuppose the answer]**
2. What are the enforced instruction-message and signed-result size limits for the intended Coston2 deployment? **[G2]**
3. What sanctioned deployment/registration method guarantees one active machine or lets the extension pin an explicit machine list during rotation? **[G3]**
4. How do judges want SIMULATED limitations presented relative to an optional REAL Confidential Space deployment? **[non-blocking judging question]**
# 23. Final Working Decision

**We are proceeding with AgentVault as a focused Flare Summer Signal FCC submission under requirements v3.** The product is one Owner, one Agent, one USDT0 Vault, one private four-rule policy, one capability-bounded Gateway, one registered-machine signer, one restart model, and one canonical demo **[D]**.

The documentation is now the input to architecture drafting; it is not evidence that architecture or implementation is complete. G1 is a live-demo go/no-go. G2–G4 are mandatory closure spikes before or during implementation. No low-level product choice in requirements v3 needs to be escalated back to Liam unless primary evidence later proves a genuine product-level conflict.

# 24. Validation Log

*Running log of §21 checkpoint runs. Newest entries are at the top. Historical references to numbered §16 items mean the version of §16 that existed at that date; current gates are named G1–G4. Each entry preserves the result, evidence boundary, new facts/questions, and lessons from that run.*

---

## Standard-x402 / EIP-1271 Settlement Pivot — PoC proven; A–D decided (July 28, 2026)

**Milestone:** de-risk and decide the settlement-layer pivot from the bespoke `agentvault-exact-evm` scheme + custom `PaymentAuthorization` to **standard x402** (`exact` + EIP-3009) with the fund-holding Vault paying as a non-custodial **EIP-1271** signer.

**Result: PASS (GREEN — contract-level PoC, 8/8 tests).** `poc/x402-eip1271/` proves a keyless EIP-1271 vault settles a standard EIP-3009 x402 payment through the Flare reference token + `X402Facilitator` (used unmodified) with a Flare-TEE-convention signature: money moves Vault→Vendor, and tamper-reject (`to`/`value`), Owner pause, and one-time nonce replay all hold. The whole change under test is a ~2-line token swap (`ECDSA.recover == from` → OpenZeppelin `SignatureChecker.isValidSignatureNow`) plus a minimal `EIP1271Vault.isValidSignature`. The one load-bearing detail — the EIP-712→EIP-1271 hash-domain handoff (the token passes the raw digest as EIP-1271 `hash`; the vault applies the EIP-191 prefix, matching Flare `/sign`) — closed on the first green run. `poc/x402-eip1271/POC_NOTE.md` + `test/X402Eip1271Poc.t.sol` carry the exact, verified mechanics.

**Decision (A–D), applied across the doc chain this pass:**
- **A — reverse "not stock x402."** Agents pay STANDARD x402 endpoints; the Vault is an EIP-1271 payer; `agentvault-exact-evm` and the custom `PaymentAuthorization` are replaced by stock x402 `exact` + EIP-3009. No custom Vendor is built.
- **B — soften on-chain settlement verification, honestly.** Via EIP-1271 the Vault verifies the registered TEE authorized the EXACT payment (`value`/`to` bound in the EIP-3009 signature, replay-protected by the token, pausable, registry-attested signer — retained on Flare). `resourceHash`/`requestId`/`policyEpoch` are committed by the TEE into the EIP-3009 nonce at signing and enforced operationally (ENC-05 + ≤300 s validity window + pause-before-update), **not re-derived on-chain at settle**.
- **C — differentiation line:** "the non-custodial, trustless (decentralized Flare FCC) version of Coinbase's Agentic Wallet — speaking standard x402."
- **D — monetization deferred:** the MVP has NO protocol fee; `feeBps`/`feeRecipient`/per-payment fee are removed from the Vault, SDK, and demo scope; §19 monetization stays open (roadmap).

**Evidence boundary:** contract-level mechanics only — a local key mimics the TEE `/sign` convention, and Flare's reference server + facilitator are used unmodified. The live-enclave wiring (real FCC `/sign` producing the EIP-3009 signature over the EIP-712 preimage), the standard-x402 SDK, and the reference-server integration are the mechanical follow-on (EXECUTION_PLAN new phase). The demo settlement token is Flare's reference `MockUSDT0` + the one-line `SignatureChecker` swap (to be upstreamed); real USDC v2.2 already accepts EIP-1271 payers. The retired custom path stays committed as a fallback.

**Docs cascaded this pass:** North Star §1/§8/§9/§10/§11/§12/§13/§14/§18/§19/§20 + this entry; `docs/JOURNEY_PLAN.md` §4/§5.4/§5.5/§6.1; `docs/REQUIREMENTS.md` v3→v4 (§3/§4/§6/§6.1, VLT/ENC/DASH/SDK/API families, §O change map, §TR); `docs/EXECUTION_PLAN.md` new phase. **`docs/ARCHITECTURE.md` is flagged for a dedicated architecture cascade** — its settle-path/scheme/fee allocation was outside this change-set.

---

## G4 CLOSED — machine-identity closure proven; no §3 fork (July 23, 2026)

**Milestone:** close G4 — prove the Vault can verify a payment authorization was produced by the registered machine identity, on the migrated Go stack (tee-node v0.0.21 / tee-proxy v0.0.18), and reconcile §3.

**Result: PASS (GREEN, real Coston2 evidence). The anticipated §3 trust-model fork did not occur — §3 was already correct; the *handler* is what lags it.**

- **§3 is not stale.** On reading §3 it explicitly specifies the machine `POST /sign` endpoint (cites a tee-node commit + `pkg/utils/crypto.go` EIP-191) and *rejects* the imported application key. Its digest — `keccak256("\x19Ethereum Signed Message:\n32" ‖ keccak256(authBytes))`, vRaw∈{0,1} — is byte-exact to tee-node v0.0.21 `utils.Sign`. **No §3 edit.** The stale artifact is the current handler, which still signs with the fce-sign imported key (`0x96216849…`) that §3 says to replace.
- **Machine-identity closure — proven via the native `ActionResult` envelope.** From the live green stack (machine `0x07BD1A4444C8177117F84E5582ad8ACfcFfa7D22`, ext **65636**, InstructionSender `0xeD5bBec1…`), a real `VAULT`/`POLICY_SIGN` allow result (instruction `0x65f0a023…`, fixed vector) was independently verified: `ActionResult.Hash 0x5b72ab32…` → `Payload{TEE_ACTION_RESULT,114,·}.Hash 0x28600930…` → EIP-191 `TextHash 0x7e5dc959…` → **recovered envelope signer `0x07BD1A44…` == `/info` teeId == registry active(PRODUCTION) machine**. The proxy already enforces this equality at ingest (403 `errInvalidTeeID` otherwise). Tool: `go/tools/cmd/g4-verify`.
- **Delta captured live:** the inner `Data` signature recovers to the imported key `0x96216849…`, not teeId — the current handler does not yet sign the Vault authorization with the machine identity.
- **Registry closure:** teeId → PRODUCTION (status **2**) → ext 65636 → InstructionSender `0xeD5bBec1…`, **sole active machine (count 1)**. `registry-check` + `check-tee-state`.

**New [S] facts worth carrying forward:**
- **Two machine-identity vehicles, both already in the spec, different consumers:** settle path (VLT-15/16, §3) recovers the machine `/sign` signer over `authBytes`; Dashboard path (§6.1 envelope, DASH-14/15) verifies the native envelope. Complementary.
- **Status-enum migrated with the diamond.** Old diamond (§24 step-4 record) `{INITIALIZED=0, PRODUCTION=1, …}`; **new diamond verified `MachineManagerFacet` `{NONE=0, INITIALIZED=1, PRODUCTION=2, SUSPENDED=3, PAUSED=4, BANNED=5}` — PRODUCTION==2.** `registry-check` carried the old ordering and was fixed. Settle-path Solidity checking the status *number* must use 2 (VLT-16 refers to `PRODUCTION` by name, so its wording stands).
- **One remaining gap (milestone-3, no decision needed):** `internal/extension/extension.go::processPolicySign` must call the node `POST /sign` over `authBytes` (machine key) instead of imported-key local signing. Small, fully spec'd change; entry point for the contract/crypto spine.

**Evidence boundary:** this closes the machine-identity closure (native envelope) + registry chain with real captured digests/addresses/instruction IDs. The §3 settle-leg (handler calls `/sign`, recover `authBytes` signer == machine) is source-confirmed and shares identical `node.Sign` machinery with the proven envelope, but gains its own *runtime* evidence only once the handler is made §3-compliant.

---

## G1 CLEARED — agent-vault green on the migrated diamond (July 22, 2026)

**Milestone:** close G1 for agent-vault's own extension on the redeployed FCC diamond — all 8 `test.sh` steps green on real mined transactions, including our custom policy-gated signing (steps 7–8).

**Result: PASS (GREEN, mined).**
- New diamond `0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE` (old `0x004224fa…` retired). InstructionSender `0xeD5bBec19a855EF94CcBAbb9212D86931Cf6889C`; extension **65636**; TEE machine `0x07BD1A4444C8177117F84E5582ad8ACfcFfa7D22` → **PRODUCTION (status 2)**; governance = deployer `0xA0A7D885…` alone, threshold 1, hash `0x0a92a8cf…`.
- Steps 1–6 green (updateKey `0x52cc16b6…` status 1; sign `0x07631ad6…` recovered==expected). **Step 7 policySign allow `0x73d8f8e8…` signed, recovered==expected. Step 8 policySign refuse `0x9a0166f3…` status 0, log "policy check failed: message too short".**

**Root cause of the whole G1 saga (now settled):** Flare redeployed the FCC diamond (old→new) with a self-service TEE-governance model (`SetNewTeeGovernance`, deployer-alone default). The old `only reward offers manager` revert was an artifact of the pre-migration diamond. fce-sign upstream migrated in `c88ad14`; agent-vault synced it on branch `sync-new-diamond`.

**New [S] facts worth carrying forward:**
- **Only the Go FCC framework is current.** The migration updated the Go node (tee-node v0.0.21) for the new tee-proxy v0.0.18 domain-separated signing; `typescript/`/`python/` were not updated. A TS/Python extension panics the proxy at startup (`verifying response signature: signature check fail`). agent-vault's handler was therefore ported TS→Go; the TS handler + vitest remain as reference logic. Use `LANGUAGE=go`.
- Two deploy traps (now in the fcc-deploy-test skill): stale `local/tee-proxy` image drops `governanceHash` from `/info` → `InvalidTeePublicKeyOrSignature` (force `docker rmi local/tee-proxy`); FTDC availability-check 404 during a reward-epoch transition (wait for on-chain epoch to catch up to the signing policy).

**Evidence boundary:** this is real mined Coston2 evidence for the imported-key round trip + policy allow/refuse via the registered TEE machine. It does not by itself close G4 (the exact registered-signer `/sign` → settlement identity proof) — that remains its own spike.

---

## Requirements v3 Product Convergence (July 21, 2026)

*Superseded in part by the July 28, 2026 pivot entry above: the `agentvault-exact-evm` custom scheme and custom `PaymentAuthorization` named below are replaced by standard x402 `exact` + EIP-3009 with an EIP-1271 Vault payer, and the protocol fee is removed. The rest of this entry (singleton, USDT0-only, four-rule policy, deposited-balance bound, Gateway round trip, registered-machine identity, epoch recovery, canonical demo) stands.*

**Milestone:** Active North Star, journey, and product README aligned to `docs/REQUIREMENTS.md` v3 before architecture drafting.

**Current decisions:** singleton one-Owner/one-Agent Vault; Coston2 USDT0 only; C2FLR gas only; one four-rule private policy; deposited balance as sole public monetary exposure bound; encrypted Gateway instruction round trip; registered machine `/sign` identity; custom `agentvault-exact-evm`; fail-closed epoch recovery; settlement-derived monitoring without exact-budget claims; canonical 1.00 / 0.12 / 0.40 demo; explicit REAL versus SIMULATED trust model.

**Primary-source recheck:** current `tee-node` source still implements localhost `POST /sign` by Keccak-hashing the supplied message and signing through the TEE node key with the EIP-191 profile. Current Flare Weather Insurance guidance verifies signed native `ActionResult`s and also calls an outbound weather API, confirming that "no outbound dependency" is an AgentVault scope choice rather than an FCC prohibition. Current official Coinbase docs describe Agentic Wallet self-custody/non-custodial behavior and per-session/per-transaction controls, so the competitive claim now rests on AgentVault's targeted registered-Flare-identity, independently checking Owner Vault, no-key Agent, and policy-to-settlement loop.

**Evidence boundary:** the July 14–15 imported-key allow/refuse experiment and July 17 registry lookup remain valid separate proofs. They did not prove the exact `/sign` signer → proxy `/info` teeId → registry-verified `activeMachine` → settlement chain. That repository-specific closure is G4. G1–G4 remain visible in §16 and requirements §G.

---

## Historical — Requirements v2 Remediation (July 20, 2026; Superseded by v3)

*This entry records what the v2 audit concluded at the time. Its EIP-712 profile, dual assets, FTSO stamping, public hard rails, and related restart model are not current product behavior.*

**Milestone:** Two independent expert audits (Claude Opus 4.8-max, GPT-5.6-sol-max; both blind, same prompt) rated docs/REQUIREMENTS.md v1 **"Not ready to drive architecture."** Convergent structural blockers remediated against **primary framework evidence** (fce-sign source, base-spec, openapi, run-test, Flare Docs MCP), not model consensus. Result: REQUIREMENTS.md rewritten to **v2**.

**Load-bearing evidence findings (primary source):**
- **Enclave ingress is the on-chain instruction path only.** The extension HTTP server binds `localhost` and exposes exactly `POST /action` + `GET /state`; app code registers handlers, not routes (base-spec). The ext-proxy is externally **read-only**: `GET /info`, `GET /action/result/{id}` (run-test, tee_calls.go). Official docs describe instruction relaying by data providers with 50%+ signing weight. ⇒ the v1 "direct HTTPS Agent→Enclave" and "Owner-read HTTPS endpoint" are **unsupported**. Agent requests and Owner reads use the instruction path / chain, not custom Enclave routes.
- **Historical v2 evidence boundary:** the repository path examined during the audit used localhost TEE-node calls and had no proven chain/FTSO RPC. v2 therefore stamped price/epoch into instructions. Current Weather Insurance primary source proves outbound Enclave API calls are possible; v3 makes no categorical networking claim and needs no outbound dependency.
- **One random machine per instruction** (`getRandomTeeIds(id,1)`); stale simulated teeIds remain PRODUCTION after restart. ⇒ MVP **pins exactly one active machine**; rotation is Owner-only, while paused.
- **One InstructionSender per extension** (registry). ⇒ **singleton vault = the extension's sole InstructionSender**; "create vault" = initialize, not deploy; multi-vault = multi-extension = roadmap.
- **Historical v2 signing profile:** `signECDSA` hashing led v2 to an imported-key EIP-712 design. Requirements v3 supersedes it with custom `PaymentAuthorization` bytes signed by the registered TEE node through localhost `POST /sign`.

**Historical v2 architecture decisions (all superseded where they conflict with v3):**
- **Superseded monetary decision:** v2 put per-UTC-day outflow and duplicate hard rails on-chain. v3 removes them; private counters reset and the deposited USDT0 balance is the sole public monetary exposure bound.
- **Vault verification** = signer is the extension's single active registered machine (registry PRODUCTION + extension membership) — phrased as an "attested-signer verifier" so the Base/EIP-1271 roadmap is not foreclosed; Coston2 profile = registry lookup.
- **Partly preserved settlement decision:** checks-effects-interactions, non-reentrancy, non-upgradeability, single initialization, and restricted asset exits survive. Native transfer and the UTC day bucket do not; v3 settles USDT0 only.
- **Superseded x402/crypto decision:** v2 used an EIP-712 scheme and dual USDT0/native encodings. v3 uses the custom non-EIP-712 `PaymentAuthorization`, `agentvault-exact-evm`, and USDT0 only.

**Findings accepted/merged:** ingress (Codex B1); single-machine/topology (Codex B2 + Claude B1); counter model (Claude B3 + Codex B5); vault atomicity (Claude B4 + Codex B7); crypto profile (Codex B4 + Claude C5); policy rollback + lifecycle (Codex B6/B8 + Claude B2); x402 wire (Codex B3); demo double-refusal (both); plus the C-tier: init tuple/getters, monetary profile, wire schemas, refusal-logging feasibility, API free-replay, normative policy JSON Schema, log/reorg bounds, SDK retry FSM, simulated-TEE scoping, registry-coupling abstraction, fee immutability, GET /state governance. **Rejected/deferred:** none rejected on merit; multi-tenancy and outbound-RPC hardening explicitly deferred to roadmap.

**Observed go/no-go gate:** configured Coston2 `sendInstructions` and TEE-registration attempts have reverted `only reward offers manager` since July 17. This blocks the write path and demo beats 2/4/5. Read-only registry queries remained available. The observation is proven; the root cause and owning component were not established. Requirements v3 carries this as G1 without calling it external, environmental, or "not our code."

**Historical v2 conclusion:** the specification was ready for another audit, subject to its integration and size/machine spikes. Requirements v3 now governs implementation readiness through G1–G4.

---

## Historical — Design Session (July 18–19, 2026; Superseded Where v3 Differs)

**Milestone:** Post-validation design round per §23 — user journeys walked, forks resolved, requirements extracted. Not a §21 checkpoint; logged here because it resolved then-current §16 items and amended §14/§20.

**Outputs at the time:**
- `docs/JOURNEY_PLAN.md` (session tracker) and `docs/REQUIREMENTS.md` — 95 EARS/INCOSE-format requirements across five components (VLT/ENC/DASH/SDK/API), journey Sections 1–4 confirmed, each requirement traced to journey node + §12 demo beat.
- **Forks resolved then:** four policy rules survived into v3; FTSO conversion, dual assets, and an authenticated Owner-read Enclave endpoint did not. Real USDT0 settlement and Vendor self-settlement survive.
- **x402 decision then:** v2 adopted an EIP-3009/EIP-712-shaped payload. v3 supersedes that profile with `PaymentAuthorization` while preserving the Vendor-verifies-and-self-settles interaction.

**New [S] facts:**
- Real-vendor paper test: stock x402 vendors reject AgentVault payloads at three independent points — network (no Flare in `accepts`), signature semantics (signer ≠ `from` under the Enclave/Vault split), and settlement target (`vault.settle()` rather than `token.transferWithAuthorization`). The rejection evidence remains valid. The old conclusion that this was a custody distinction is superseded: the incompatibility comes from AgentVault's custom signer, network, and settlement profile, not from whether a wallet is custodial.
- The July 19 comparison characterized Coinbase's trust direction as custodial. **Superseded July 21:** current official docs describe Agentic Wallet self-custody/non-custodial behavior and spending/session controls. Active comparisons no longer make a custody claim.
- USDC v2.2 `FiatTokenV2_2.transferWithAuthorization` accepts EIP-1271 contract signatures (verified in source) — multi-chain vault path added to §20 roadmap.
- USDT0 faucet-available on Coston2 (10/day, faucet.flare.network).

**New [Q] surfaced:** Do production x402 facilitators' off-chain verify steps support EIP-1271 payers? (Roadmap-relevant, not MVP.)

**Lessons:**
- Check every proposed interface against the locked interaction matrix before presenting — the SO↔Vault violation was caught one section late.
- Historical lesson at the time favored EIP-3009/EIP-712 shapes. Requirements v3 deliberately uses a custom profile because the registered TEE signer is not the fund-holding Vault; the broader lesson to minimize novelty still stands.

---

## Historical — §21 Registry Lookup Spike (July 17, 2026; Not Full Identity Closure)

**Milestone:** Can repository tooling query the on-chain relationship from a known `teeId` to `PRODUCTION` status, extension, and InstructionSender?

**Result: PASS.**
- Wrote `go/tools/cmd/registry-check/main.go` — a standalone tool that queries the Flare `TeeMachineRegistry` (via the `FlareTeeManager` diamond at `0x004224fa1BF1Acd3D233f011FB03b8dd5fA5d41F`) using the Go bindings from `go-flare-common/pkg/contracts/tee/machinemanager`.
- Queried with `teeId` `0x1fCa16B7156c15F2f650F73eD758cED85A64bc77` (the machine registered in step 1 on July 14).
- `GetTeeMachineStatus(teeId)` → `PRODUCTION (1)` ✓
- `GetExtensionId(teeId)` → `483` (the extension registered in step 1) ✓
- `GetTeeExtensionInstructionsSender(483)` → `0x947E8C4c8055a34267533E5d0bb056B446eA4781` (our step 1 InstructionSender) ✓
- Registry relationship verified: known `teeId → extension → our contract`.

**What this proves:**
The required registry relationships are readable on Coston2, and a Solidity contract can call the same view functions. This experiment supplied a known `teeId`; it did **not** recover that address from the imported application-key signature used in the earlier sign prototype. The signature proof and registry proof were separate.

**The full ITeeMachineRegistry interface (from `skills/create-extension/references/ITeeMachineRegistry.sol`) exposes:**
- `getTeeMachineStatus(address _teeId) → TeeStatus` (enum: INITIALIZED=0, PRODUCTION=1, PAUSED_WITH_PROOF=2, PAUSED=3, PAUSED_FOR_UPGRADE=4, REPLICATING=5, BANNED=6)
- `getExtensionId(address _teeId) → uint256`
- `getActiveTeeMachines(uint256 _extensionId) → (address[], string[])`
- `getRandomTeeIds(uint256 _extensionId, uint256 _count) → address[]`

**Current status:** registry lookup is proven. Requirements v3 G4 still must close the exact registered `/sign` identity and native-result path end to end.

**New [S] facts worth carrying forward:**
- The `go-flare-common` package (`machinemanager.MachineManager`) already provides Go bindings for the full `TeeMachineRegistry` interface including `GetTeeMachineStatus` and `GetExtensionId`. No custom bindings needed for off-chain verification.
- The `teeId` address is `crypto.PubkeyToAddress(teePublicKey)` — standard Ethereum address derivation from the TEE node's secp256k1 public key. Current tee-node source therefore supports G4's expectation that a localhost `/sign` signature made by the machine key recovers the registered `teeId`; the repository still has to execute that equality proof.
- The vault contract's interface to the registry is minimal: our stub `ITeeMachineRegistry.sol` only had `getRandomTeeIds`. The full interface (in `skills/create-extension/references/`) adds `getTeeMachineStatus`, `getExtensionId`, and `getActiveTeeMachines`. The vault contract needs the expanded interface.
- Each observed simulated Docker restart generated a new `teeId`, while the prior `teeId` remained `PRODUCTION`. This creates a concrete pin/rotation hazard and motivates G3.

**New [Q] surfaced:**
- **[Q, new July 17; now G1]** `sendInstructions` and TEE machine registration reverted with `only reward offers manager` on Coston2. This blocked the stateful test path but did not affect read-only registry queries. Root cause and ownership were not established.

**Lessons for future validation runs:**
- **Separate read-only verification from stateful operations.** The registry lookup succeeded despite the instruction path being blocked. It proved the registry relation without proving the full signing pipeline.
- **Simulated TEE key rotation creates hidden state dependencies.** Each Docker restart produces a different `teeId`. Tests that depend on a registered machine will fail against the new key unless re-registration succeeds. Either pin the simulated key (if the framework supports it) or accept that re-registration is a prerequisite.

**What Step 4 does NOT prove** (and thus does NOT retag [Q] items to [S]):
- An imported prototype signature recovers the registered `teeId` — it does not.
- The v3 custom handler's localhost `/sign` output recovers proxy `/info` `teeId` and the Vault's `activeMachine`.
- One native `ActionResult` envelope verifies under that same pinned identity.
- The recovered registered signer can complete a v3 settlement. These are G4.
- Judges will accept a simulated-TEE submission (then-§16 item 3 — office-hours question).
- Per-Owner key/policy isolation inside one extension (then-§16 item 12 — multi-tenancy pattern).
- The `sendInstructions` / machine registration path currently works on Coston2 (new [Q] — "only reward offers manager" error).

---

## Historical — §21 Custom Imported-Key Policy Spike (July 15, 2026)

**Milestone:** Confirm the handler can be customized (inject a trivial rule before signing) — then-§16 item 1 customization half.

**Result: PASS.**
- Modified `InstructionSender` (reusing step 1's deployment at `0x95Fdc3A427db3370282470209a658615F609F15C`, extension 500) with a new `policySign()` function routed through `OP_TYPE_VAULT` / `OP_COMMAND_POLICY_SIGN` — a distinct instruction type from the template's `KEY/SIGN`.
- TypeScript handler extended with `handlePolicySign`: evaluates a trivial policy (message must be >= 2 bytes) before signing. Refusal returns `status: 0` with `"policy check failed: message too short"`.
- Existing `updateKey` + `sign` flow verified unchanged (steps 1-6 of test suite pass identically to step 1).
- `policySign` with a real message: signed successfully, ecrecover verified signer matches the stored test key (step 7).
- `policySign` with a 1-byte message (`0x00`): refused by the policy check. Log-message assertion confirmed the refusal came from the policy handler specifically, not a generic guard (step 8).
- All 8 test steps pass end-to-end on Coston2 via local simulated TEE + ngrok.

**Scope note added July 21:** this handler used the imported deterministic application key from the fce-sign experiment. It proved custom allow/refuse gating and encrypted handling, not that the payment signer was the registered TEE machine.

**Three things proven:**
1. The fce-sign extension can be forked into agent-vault and rebuilt with modifications.
2. A custom instruction type + handler can be added without breaking the existing sign flow.
3. A policy check can gate signing — some requests get signed, others get refused, and refusal is observable.

**Historical §16 item resolved at the time:** 1 (then fully [S] — both run and customization proven).

**New [S] facts worth carrying forward:**
- The Flare `TeeExtensionRegistry.sendInstructions()` rejects instructions with zero-length `message` bytes (reverts with custom selector `0x3b06a1be`). Policy checks that need to test refusal on "empty" input must use a non-empty payload (e.g., single byte `0x00`) that passes the registry but fails the handler's policy. This is a registry-level constraint, not documented in the sign-extension guide.
- Custom `opType`/`opCommand` pairs route cleanly through the framework: Solidity `bytes32("VAULT")` / `bytes32("POLICY_SIGN")` → TypeScript `framework.handle("VAULT", "POLICY_SIGN", handler)` works without modification to the ext-proxy, tee-node, or framework internals.
- Go contract bindings regenerate automatically via `pre-build.sh` → `generate-bindings.sh` when new Solidity functions are added. No manual intervention required.
- Docker layer caching is invalidated correctly when `typescript/` source changes — the `COPY typescript/ ./` step detects file modifications and rebuilds from there.

**New [Q] surfaced:** None.

**Lessons for future validation runs:**
- **Test the on-chain path for edge-case inputs before assuming the handler will see them.** The original policy rule ("refuse zero-length messages") was untestable because the Flare registry rejects empty `bytes` at the contract level — the instruction never reaches the handler. The fix (change to "refuse messages < 2 bytes," send `0x00`) took one iteration to discover and adapt. When designing handler-level checks, verify that the test payload can survive the contract → registry → ext-proxy → handler pipeline.
- **Assert on the specific error message, not just the status code.** The code review caught that `status == 0` alone doesn't prove the *policy* refused the request — a pre-existing guard could produce the same status. Adding a `strings.Contains(log, "policy check failed")` assertion made the proof rigorous. This pattern applies to all future handler tests: always verify the *reason* for refusal, not just the fact of it.
- **The `EXT_PROXY_URL` in `.env` overrides auto-detection in all scripts.** When the ngrok free tier's interstitial page blocks automated `curl` health checks, scripts that read `EXT_PROXY_URL` from `.env` will time out even though the ext-proxy is healthy on `localhost:6674`. Workaround: override with `EXT_PROXY_URL=http://localhost:6674` or ensure ngrok is on a paid plan.

**What Step 2 does NOT prove** (and thus does NOT retag [Q] items to [S]):
- The imported application-key signer equals the registered TEE machine — it does not establish that equality.
- The v3 `/sign` identity closure or native signed-result verification (G4).
- Judges will accept a simulated-TEE submission (then-§16 item 3 — office-hours question).
- Per-Owner key/policy isolation inside one extension (then-§16 item 12 — multi-tenancy pattern).
---

## Historical — §21 Stock fce-sign Run (July 14, 2026)

**Milestone:** Run `fce-sign` end-to-end on Coston2, untouched (per the official sign-extension guide, local simulated TEE via ngrok tunnel).

**Result: PASS.**
- `InstructionSender` deployed at `0x947E8C4c8055a34267533E5d0bb056B446eA4781` (Coston2).
- Extension 483 registered on the FCC diamond (`FlareTeeManager` at `0x004224fa1BF1Acd3D233f011FB03b8dd5fA5d41F`).
- TEE machine `0x1fCa16B7156c15F2f650F73eD758cED85A64bc77` completed the full lifecycle: pre-registered → attestation requested → availability check passed → promoted to production.
- End-to-end `updateKey` + `sign` round-trip succeeded through the live Coston2 instruction path in SIMULATED mode. The recovered signer matched the imported test key held by the extension. This proved the stock imported-key round trip; it did not prove that signer was the registered machine identity.
**Historical §16 items resolved at the time:** 1 (partial), 2, 3 (partial), 4 (partial), 5. Those retags belonged to the North Star revision current on July 14; requirements v3 and G1–G4 now govern.

**New [S] facts worth carrying forward:**
- Coston2 FCC diamond: `0x004224fa1BF1Acd3D233f011FB03b8dd5fA5d41F`. All calls route through it via facets (`MachineManagerFacet`, `VerificationFacet`, `InstructionsFacet`, etc.).
- `getRandomTeeIds(extensionId, count)` reverts with custom selector `0xd65ac61e` when the pool has fewer than `count` machines — useful as a registry health-check probe.
- The `register-tee -command rRap` flag is load-bearing; the capital `R` re-issues fresh attestation challenges on re-runs and avoids `Verification.ChallengeExpired`.
- Coston2 indexer at `34.38.42.208:3306`; database `indexer`; per-developer credentials granted by Flare support/X on same-day turnaround. No VPN required.
- Simulated-TEE mode pair: `SIMULATED_TEE=true` in `.env` + `MODE=1` injected by Docker Compose. Real-TEE mode pair: `SIMULATED_TEE=false` + `MODE=0` baked into the image (requires devops handoff to GCP Confidential Space).
**New [Q] surfaced:** then-§16 item 12 — per-Owner key/policy isolation inside one extension (multi-tenancy pattern).

**Lessons for future validation runs:**
- **Angle-bracket placeholders in shipped `.env` templates are silent time bombs.** The same class of bug caused both an `EXT_PROXY_URL=<your_ngrok_url>` bash-source parse error (immediate, loud) *and* an `INITIAL_OWNER` Owner mismatch that took the longest of any issue to diagnose (silent, on-chain revert with opaque custom selector `0xd65ac61e`). Grep for `<.*>` in `.env` after every `use-chain.sh` run before doing anything downstream.
- **When an on-chain call reverts with a custom selector against a pre-public framework whose contract source isn't vendored in the repo, check the primary doc's troubleshooting section *first*.** Reverse-engineering error selectors via keccak256 guessing is a low-yield search over enormous space. The exact `INITIAL_OWNER` failure mode was documented in `TESTNET_DEPLOYMENT.md` line 649 in plain English — should have been checked earlier.
- **The credential channel that worked:** Flare support portal or X DM with a project description. Same-day turnaround.
**What Step 1 does NOT prove** (and thus does NOT retag [Q] items to [S]):
- The imported test-key signature connects to the registered machine identity or a v3 Vault settlement.
- The localhost `/sign` machine-key identity closure or native `ActionResult` verification (G4).
- The handler can be customized to insert a policy check before signing (then-§16 item 1 customization half — this became the July 15 step).
- Judges will accept a simulated-TEE submission (then-§16 item 3 remainder — office-hours question).
---
