# AgentVault — Onboarding UX/UI Research (for a product decision)

*2026-08-07 · Research & discovery only — no build. This is the information to decide the direction with; the options at the end are choices, not a plan. Written for product (plain language, minimal jargon).*

---

## TL;DR — the six things that matter

1. **The bar is ~2 minutes with zero setup.** Coinbase's agent wallet gets a developer from nothing to "my agent can spend" in *under 2 minutes* (CLI) / *5 minutes* (no-code MCP), with **no API key** — verified against their own docs. Ours, honestly, is **hours** for a newcomer starting cold (because they have to stand up a confidential-compute machine), or ~10 manual steps if the stack is already up.
2. **The whole gap is on the *owner + enclave* side, not the agent side.** Connecting the agent (`mcp add`) is already close to field-standard. The pain is everything the *Owner* must do first: run the enclave, fund the vault, set the policy, wire 14 env vars.
3. **The field has converged on a template we can borrow wholesale** — vault-once/grant-narrowly/revoke; a three-tier approval vocabulary; an activity-log-first dashboard; a named test sandbox; a kill switch; one-URL MCP connect. None of it is novel anymore, so it's low-risk to adopt the *shape* and spend our creativity elsewhere.
4. **Our two real edges — agent-blindness and decentralized FCC — are unique in this field, but both cut against the grain and must be *explained as features*, not assumed.** Every competitor lets the agent *see* its budget; nobody makes it blind. Nobody competes on decentralization. These are genuine differentiators *and* an explanation burden.
5. **The single highest-leverage move is "let them succeed before they set anything up."** The best-practice research is blunt: defer friction until after the first win. For us that means a developer should *see a real pay-and-decline before funding a vault or running an enclave*.
6. **Our headline phrase is unclaimed.** No competitor uses "spending budget, not a payment key." Coinbase even validates the adjacent phrasing ("your agent can't change these — only you can"). It's ours to own.

---

## 1. What the leaders actually do (competitive landscape)

| Product | Agent-side onboarding | Owner dashboard | Time to first success | Trust model |
|---|---|---|---|---|
| **Coinbase Agentic Wallet** | `npx @coinbase/payments-mcp` → *just ask the agent "show me my wallet"* → email verify. **No API key.** | Companion app: two fields **Max per call / Max per session**; "Discover" tab of payable services | **~2 min (CLI) / 5 min (MCP)** — verified | MPC keyshare **on Coinbase's infra**, Coinbase runs the TEE |
| **PayBox (MoonPay)** | Email+passkey → vault a credential → paste **one MCP URL** into Claude → pick an approval mode | Overview / Credentials / Agents / **Approvals (audit log)** / Plugins | "Minutes" (but live app-store reviews report auth failures) | Non-custodial via MoonPay/Sodot **centralized MPC** |
| **Skyfire** | Magic-link → **auto-creates a pre-funded agent + wallet** → Playground → generate key → mint token | Agent dashboard + Playground; "transaction monitoring" | "A few minutes" (vendor-claimed) | Identity-first ("Know Your Agent"); vendor cloud |
| **Crossmint** | Dev console (staging/prod) → fund wallet → server signer → **user approves via one-time email code** | Dev-facing console; owner consent is a **point-of-sale modal**, not a standing dashboard | Same-day (not timed) | Onchain / card-network enforced; vendor cloud |
| **Payman** | `pip install paymanai` → **sandbox test-dollars** → create-payee → send-payment | "Paygent Central": policies, **kill switch**, audit trails, UAT sandbox | Fast for sandbox; production is "Schedule Demo" | Bank-partnered, custodial-adjacent |

**The patterns everyone converged on** (borrow the shape):
- **Two lanes.** A zero-key, "just ask the agent" path for non-technical operators, *and* a heavier scriptable path for developers who want control. (Coinbase ships both; so should our story, even if not two products.)
- **A three-tier approval vocabulary** — PayBox names it cleanly: *Always approve / Approve above a limit / Autonomous within policy*. Everyone keeps a human-in-the-loop above a threshold as the trust default; autonomy is the "advanced" mode.
- **The dashboard's spine is an activity log, not a balance.** "Who did what, was it approved, what was denied" comes first; the balance is table stakes.
- **A named sandbox with fake money** before real funds are at risk (Payman's "Test Dollars," Skyfire's pre-funded wallet, Crossmint's test card).
- **One-URL MCP connect** is now the expected minimum for hooking up an agent.
- **A named "kill switch"** as a distinct, always-available control.

---

## 2. The best-practice patterns worth stealing (well-sourced)

- **Optimize and *measure* "time to first call."** It's the metric that predicts whether a developer stays (Postman, Fern). Ours = *time to first paid call **and** first decline* — that's the KPI, not "setup completed."
- **Defer friction until after the first win.** Twilio's sandboxed first-run reportedly lifted activation 62%. → Let a developer watch a real testnet pay-and-decline *before* funding or running anything.
- **Errors and help should say *what to run next*, not just what broke** (clig.dev). Directly fixes our silent failures (the `cast` gotcha, the "everything declines" epoch drift).
- **Give the agent a narrower surface than the human** (MCP security guidance; Coinbase's own split). *This validates our architecture* — agent-blind least-privilege is a documented best practice, not our quirk.
- **Confirm rarely, and confirm specifically** (Nielsen's "cry wolf"). Routine agent payments shouldn't prompt anyone; changing a spending limit should — showing the real number.
- **Make the decline's *why* the star** (NN/g). This is our headline moment — build the screen around the reason, owner-side (the agent stays blind).
- **Disclose what the agent can and can't do *before* funds move** (NN/g trust research). For a non-custodial product this is the whole trust claim.
- **Golden path / one command.** Compress the setup toward a single guided flow (`npx vercel`, `npx awal`, `docker compose up`).
- **Machine-readable docs** (`llms.txt`, flat markdown) — because our docs' "user" is often an AI coding assistant setting up the integration. Skyfire and Crossmint already do this; near-zero cost.

---

## 3. Where AgentVault honestly stands today

**The good:** our MCP onboarding *doc* (`docs/MCP_SERVER.md`) is genuinely strong — honest framing, per-client install one-liners, a tool reference, troubleshooting. The *agent-connection* story is close to the field standard.

**The friction (all on the owner + enclave side), felt firsthand staging the demo this session:**
- Standing up the **FCC enclave** (Docker + machine registration) is the heavy lift.
- Then ~**10 manual steps**, ~4 long-running processes, 2 private keys, **14 `AGENTVAULT_*` env vars**, funding the vault via raw `cast` (which *silently* breaks on a `CHAIN=coston2` config gotcha), and re-running a policy script — with **silent failure modes**: epoch drift → "everything declines" with no actionable message; a wrong env var → a bare "unavailable."
- **No `agentvault up`** (one-command stack), **no owner CLI** (`init/fund/policy`), **no preflight/doctor**.
- **The front door is stale or missing:** two READMEs (both pre-dating the current product), no single "start here," and the "landing page" is a polished **judge-facing pitch deck** with no "Get Started" and no way for an arriving developer to actually try it.

**The one thing tooling can't erase — and we must be honest about:** using AgentVault means running a TEE enclave. Self-hosted for the MVP; a hosted service is the real "clean install" unlock (and our roadmap). A one-command stack and an owner CLI remove *almost* all the friction, but not this.

---

## 4. Our differentiators — real, but they need words

- **Agent-blindness — unique in this field.** *Every* competitor lets the agent see its budget so it can plan; none make it blind. Even Coinbase's strong line is "your agent can't *change* these" — not "can't *see* them." Ours is the stricter claim: the agent can't see or reason about the policy at all. That's a sharper edge **and** it runs against what users of the other products expect, so onboarding must *explain* it: *"the agent is blind to your limits, so it can't be prompt-injected into revealing or reasoning its way around them."*
- **Decentralized FCC — also unique, and the harder sell.** Coinbase/PayBox/Crossmint/Privy all secure keys in *their own* cloud/TEE; a keyshare or the enclave is theirs. Ours runs on Flare's confidential-compute network, independent of any single vendor. Real edge — but "decentralized TEE" is harder to land in one line than "non-custodial," and the research found **no competitor has a proven plain-language way to make this distinction stick with a non-technical audience.** That's an open UX problem for us to solve, not a pattern to copy.

Both edges are assets we currently *bury*. The onboarding's job is to make them the first thing a newcomer feels, in plain words.

---

## 5. The options menu (choices, not a plan)

**Terminal / MCP first (our stated priority):**

| Option | What it is | Effort | User time-to-value | Judge appeal | Showcases our edge |
|---|---|---|---|---|---|
| **A. One-command local demo** | `git clone && ./agentvault-demo` — a single script / `docker compose up` that stands up the *whole* stack locally and runs the pay-and-decline, zero manual wiring | Medium | Minutes (anyone with Docker) | High — "it just ran" | Shows the agent-blind decline live, locally, honestly |
| **B. Owner golden-path CLI + one honest Getting-Started + fix the front door** | `agentvault init / fund / policy / status`, a preflight "doctor," one canonical guide, retire the stale READMEs | Medium | Turns 10 raw steps → a guided path | Medium | Makes "run your own / it's really yours" real (the decentralization story) |
| **C. Hosted "try it in your agent in 2 minutes"** | We run a shared demo enclave + vault; a developer just `mcp add`s a hosted URL with a demo credential → their agent pays and gets declined, **zero local setup** | Medium-High (ops) | ~2 min — matches Coinbase | **Highest** — cold judges/devs get the "aha" instantly | Best first-run wow; needs a clear "demo/simulated, run your own for real" frame |
| — | *(the "defer friction until the first win" pattern — A and C are two ways to do it, local vs hosted)* | | | | |

**Owner / dashboard (deferred — the visual layer):**

| Option | What it is | Effort | Judge appeal | Notes |
|---|---|---|---|---|
| **D. Owner Dashboard** | Activity-log-first; a two-number spend view ("max per call / budget"); **the decline's "why" as the star**; kill switch; persistent SIMULATED banner. Extends the current landing page into the app home | High | High — it's the visual half of the pitch demo | Already specified in our docs; this is *implementation*, not new design |

---

## 6. Recommendation + open questions

**My recommendation (for us to debate, not a decision):** lead with **A + B** now, treat **C** as the stretch that matches Coinbase's zero-setup bar, and build **D** after the terminal experience lands.

- **A (one-command local demo)** buys the "aha" in a single command — the highest-leverage best-practice ("succeed before you set up"), done locally and honestly, no ops.
- **B (owner CLI + one honest guide + fixed front door)** turns our worst friction (the raw-script owner setup) into a guided path *and* is where we make the "it's really yours, decentralized, non-custodial" story tangible — our actual differentiator.
- Together A+B let us **beat the field on clarity while honoring our self-hosted/decentralized identity** — Coinbase is *fast* but sprawling and its fast path never even shows you the spend limit; we can be *fast **and** obviously safe-by-default* (the policy comes first, and the decline is the star).
- **C (hosted try-it)** is the biggest first-run wow for cold judges, but it costs ops and needs careful "this is a shared demo, simulated — run your own for the real trust story" framing so it doesn't undercut the decentralization pitch. Worth it if we have the ops budget before the deadline.
- **D (dashboard)** is the visual finale; it's already spec'd, so it's a build, not a design problem.

**Open questions for you (these change what we build):**
1. **Cold-judge first-run:** do we want them to run *one local command* (A), click a *hosted link* (C), or just watch the recording? (This is the main effort/ops fork.)
2. **First-impression emphasis:** how hard do we lean into "run your own / decentralized" (B) vs. "easiest possible try-it" (C)? They slightly tension — the easiest try-it is the *least* decentralized.
3. **Dashboard timing:** full build now, or strictly after the terminal experience is polished?
4. **Vocabulary:** do we adopt the field's ready-made framing — the three approval tiers, "your agent can't change/see this," a *named* testnet sandbox — and do we invest in a one-line way to explain "decentralized FCC" to a non-technical person?

---

## Sources (key; full lists in the research streams)

**Verified against primary source by us:** Coinbase [Agentic Wallet MCP quickstart](https://docs.cdp.coinbase.com/agentic-wallet/mcp/quickstart) ("5 minutes"; "Max per call/Max per session"; "your agent can't change these—only you can"; no API key) · [Agentic Wallet CLI quickstart](https://docs.cdp.coinbase.com/agentic-wallet/cli/quickstart) ("under 2 minutes"; no spend-limit step).

**Competitors:** [Coinbase Spend Permissions](https://docs.cdp.coinbase.com/server-wallets/v2/evm-features/spend-permissions) · [CDP Policy Engine](https://www.coinbase.com/developer-platform/discover/launches/policy-engine) · [PayBox docs](https://docs.paybox.sh/) + [FAQ](https://support.moonpay.com/en/articles/669843-paybox-faqs) · [Skyfire docs](https://docs.skyfire.xyz/docs/quickstart.md) · [Crossmint agent wallets](https://docs.crossmint.com/agents/how-agents-pay.md) · [Payman / Paygent Central](https://paymanai.com/resources/paygent-central-guide) · [Privy policy engine](https://privy.io/blog/turning-wallets-programmable-with-privy-policy-engine).

**Best practices:** [clig.dev](https://clig.dev/) · [MCP Security Best Practices](https://modelcontextprotocol.io/docs/tutorials/security/security_best_practices) · [Anthropic — Writing Effective Tools for Agents](https://www.anthropic.com/engineering/writing-tools-for-agents) · [Postman — time to first call](https://blog.postman.com/the-most-important-api-metric-is-time-to-first-call/) · [Twilio onboarding redesign](https://www.twilio.com/en-us/blog/developers/redesigning-twilio-onboarding-experience-whats-new) · [Stripe onboarding](https://docs.stripe.com/stripe-apps/onboarding) · NN/g on [dashboards](https://www.nngroup.com/articles/dashboards-preattentive/), [confirmation dialogs](https://www.nngroup.com/articles/confirmation-dialog/), [progressive disclosure](https://www.nngroup.com/articles/progressive-disclosure/), [trust](https://www.nngroup.com/articles/communicating-trustworthiness/).

*Confidence notes: competitor time-to-success figures are vendor-stated except the two Coinbase ones we verified directly; PayBox app-store rating is a small sample; some competitor dashboard layouts are described from docs, not live screenshots (their portals are login-gated).*
