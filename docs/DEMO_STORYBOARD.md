# AgentVault — 07-31 Demo Storyboard (pre-recorded terminal demo)

*2026-07-30 · Status: design approved (brainstorming); numbers reconciled to the UNMODIFIED
reference server (2026-07-30, live-run rework). This is a **demo presentation artifact, not a
product surface** — it renders the already-specified demo (North Star §12, the seven beats)
human-legibly for the pre-recorded pitch. It adds **no product requirements**; it MUST
faithfully render §12 and honor the §14 honest-claim discipline (SIMULATED; real on-chain
evidence only; never claim a connected LLM agent).*

> **Numbers note (binding, 2026-07-30):** Flare's reference x402 server hardcodes
> `premium-data` at **$0.10** (`server.ts` `BigInt(100000)`), not env-configurable. To keep the
> server genuinely **UNMODIFIED** (a load-bearing §10/§14/§20 honesty claim) we adapt the
> *private policy* instead of the vendor: **budget $0.35** (not $0.40). The pattern is
> identical — three $0.10 pulls pass (`1.00 → 0.90 → 0.80 → 0.70`), the fourth reaches
> **$0.40 > $0.35** and is declined single-cause by the private budget-window rule; the Owner
> then `withdraw(0.70)`. The illustrative figures below were $0.12/$0.40/$0.48/0.64; the
> shape, the seven beats, the agent-blind asymmetry, and every judge-sentence element are
> unchanged.

## Purpose & constraints

- **Purpose:** a pre-recorded terminal video that lands AgentVault's core promises for the
  07-31 pitch — *a budget, not a key*; private-policy enforcement; the **agent-blind /
  owner-in-control asymmetry**; non-custodial owner exit; and **standard-x402** settlement
  on Flare.
- **Pre-recorded** (only the pitch is live) → production value over live robustness. Capture
  ONE clean run while the FCC stack is up.
- **Approach A** — structured, *branded* CLI output, NOT a full TUI. Clear, clean,
  informative, a little flair. **No interactive menu** (a menu is navigation the viewer
  doesn't need in a recording; it adds dead time and drags toward a TUI).
- **Two terminals** — the **Agent** view and the **Owner** view — captured as separate clean
  runs, composed **side-by-side in the video edit**. The side-by-side at the blocked beat is
  the money-shot.
- **Resource:** the Flare x402 example's endpoints (`free` / `premium-data` / `report`),
  settled through Flare's **unmodified** reference x402 server + `X402Facilitator` + the
  patched `SettlementUSDT0`. (Weather + natural language is the **Aug-14** headline, not this.)
- **The Agent view is a REAL HTTP round-trip — critical, do NOT omit it.** For each of the 3
  successes: `GET premium-data → 402 (accepts terms) → X-PAYMENT header → 200 + the actual
  data`. The 4th declines at the **enclave** (budget) *before* any X-PAYMENT — so AgentVault
  bounds the agent **independent of the vendor** (the vendor would gladly take a 4th payment;
  AgentVault refuses to authorize it). No fixture-only shortcut that skips the HTTP transport
  or fakes the `GET`/`402`.
- **Real run:** a genuine live Coston2 run — real enclave signing, real on-chain
  settlements, real tx hashes shown as receipts. Nothing is faked or replayed as if live.
- **Honest-claim (binding):** SIMULATED (`MODE=1`, mock token); the signer is the *real*
  registered machine. The "agent" is AgentVault's **agent client (a program)** — the real
  LLM-agent-via-MCP is narrated as the *next* step, **never** as connected. Close on the §12
  beat-7 line verbatim. **The Agent view shows only the agent's own running spend, never the
  policy budget** — showing the budget would let the agent deduce the overspend and make "no
  reason given" false; the budget and the `$0.40 > $0.35` detail live only in the Owner view
  (sharpening the asymmetry, not weakening it).

## Branding (both terminals)

Auto-advancing **intro screen** — a large `AGENT VAULT` headline (figlet-style) + a one-line
pitch + `▶ an AI agent pays a standard x402 API under a private budget it can't exceed` —
pauses a beat, then proceeds straight into the run. No menu. Consistent beat markers,
color-coded status (`PAID` green / `DECLINED` red), deliberate pacing for capture.

## Storyboard — the seven beats (§12), two views

**Agent terminal (the protagonist).** Never shows a key; never shows the policy rules — it
*cannot* see them (that is the point).
```
  AGENT VAULT
  ▶ an AI agent pays a standard x402 API under a private budget it can't exceed

▸ Agent task: fetch premium data (4 pulls needed)
▸ GET   http://…/api/premium-data … 402 Payment Required — $0.10
▸ Authorize via AgentVault …    ✓ PAID   tx 0xafbc16…3385   ← clickable (OSC-8 link on the short hash)
▸ Data received: {"message":"Premium data accessed successfully!","secret":"This is premium content only available after payment"}
▸ Agent spent so far: $0.10
    … a REAL 402 → X-PAYMENT → 200+data round-trip, ×3; the real secret is shown (fake demo
      content that proves the pull); the spend line ticks 0.10 → 0.20 → 0.30 — the
      cap/budget is NEVER shown to the agent …
▸ GET   http://…/api/premium-data … 402 Payment Required — $0.10
▸ Authorize via AgentVault …    ✗ DECLINED   (no X-PAYMENT built; server never sees a 4th pay)
▸ Agent: payment declined.
```

**Owner terminal (control + the reveal).**
```
  AGENT VAULT ▶ owner console

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ PRIVATE POLICY ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
   max $0.15 per payment   ·   budget $0.35 window   ·   allowlist[x402-api]   ·   rate 4
   Enforced privately by the registered Flare FCC machine
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

✓ Vault funded: 1.00 USDT0
✓ Signer: registered Flare FCC machine 0x5000fbf0…EB0510  PRODUCTION · pinned (activeMachine == /info teeId)
  Settled  $0.10 → x402-api   tx 0xafbc16…3385   Vault: 1.00 → 0.90
  Settled  $0.10 → x402-api   tx 0xcfdd92…9553   Vault: 0.90 → 0.80
  Settled  $0.10 → x402-api   tx 0x5c55e1…42bd   Vault: 0.80 → 0.70
✓ Verified native FCC result signature: recovered signer == pinned machine 0x5000fbf0…EB0510
⚠ BLOCKED: the 4th payment would reach $0.40 > $0.35 budget.
   Rule: budget-window.   (allowlist, max-per-payment, rate — the other policy rules all pass)
✓ pause()        — the next agent payment fails instantly (requestPayment reverts on-chain)
✓ withdraw(0.70) — remaining funds returned to owner's wallet
```

*(The private-policy block is the prominent tone-setter at the TOP of the Owner view and
is OWNER-ONLY — it never appears in the Agent view; the `PRIVATE POLICY` headline is centered,
with no subtitle or epoch. The 40-char machine address is truncated so nothing wraps. The
recorded run performs NO SET_POLICY: the policy is established once beforehand via
`./scripts/x402-policy-setup.sh`; the run uses the live policy. The §12 beat-7 honest-claim
close is delivered as a card in the video EDIT, not in the terminal; the in-terminal binding
honest-claim is the SIMULATED disclosure at the top of both views.)*

**The money-shot (edit):** at the blocked beat, the two terminals side by side —
Agent: `DECLINED. No reason given.`  |  Owner: `BLOCKED: $0.40 > $0.35 budget.` Then the
honest-claim closing card (the beat-7 line, verbatim — no dev-traceability labels).

## Promise → terminal element

| Core promise | What communicates it |
|---|---|
| A budget, not a key | The Agent terminal never shows a key or the rules |
| Pays a standard x402 endpoint | The real `402` from Flare's unmodified server + the `PAID` receipts |
| Autonomous, bounded, can't overspend | `PAID`×3 with the ticking own-spend line (no cap) → `DECLINED` |
| Can't reason around the limit (private policy) | Agent: "No reason given" vs Owner: the exact decrypted rule |
| Real money, on-chain, non-custodial | Owner's balance ticking + explorer tx links |
| Owner in control / exit anytime | `pause()` (instant fail) + unilateral `withdraw()` |
| Honest trust model | The SIMULATED disclosure + verbatim §12 beat-7 close |

## Build vs. production

- **Build (implementation agent):** the two branded terminal drivers — enhance the existing,
  *tested* `x402-demo` / `x402-http-agent` (`go/pkg/x402`) with the banner, intro, beat
  headers, budget/balance lines, color, and the owner-view rendering. **Presentation only —
  do NOT change the tested payment logic.**
- **Production (edit):** side-by-side composition, callouts, titles, the honest-claim card,
  pacing.

## Validation (against upper-level mandates)

- Faithfully renders §12's seven beats; adds no behavior not already specified.
- Honors §14 honest-claim: real tx hashes, SIMULATED disclosure, no fake LLM agent, verbatim
  beat-7 close.
- Reuses the tested `go/pkg/x402` + the live drivers unchanged; a full run still produces
  **3 settlements + a single-cause budget-window decline + the real on-chain balance moves**.
  Presentation is additive; the payment logic and its tests are untouched (all suites stay
  green).

## Out of scope

Interactive menu / full TUI; weather + natural-language agent (Aug-14); MCP (next milestone);
Owner Dashboard (stretch).

## Next

Capture the clean recording while the FCC stack is up (insurance), then edit.
