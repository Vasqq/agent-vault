# AgentVault handoff: define the Owner terminal for run-your-own

You are taking over a focused AgentVault product-engineering design session.

Work from the canonical repository:

`/Users/liampereira/Documents/Code/agent-vault`

The active Codex chat owns the separate README-remediation work. Do not edit `README.md`, implementation files, requirements, journeys, or `docs/EXECUTION_PLAN.md` in this session until Liam approves a design and confirms that the Codex writer is paused. For now, investigate and discuss.

## Goal

Define the missing Owner-terminal experience for AgentVault's run-your-own flow.

The product promise is not merely that an agent receives a flat `DECLINED`. The Owner must be able to watch the same payment attempt, verify that the result came from the pinned Flare FCC machine, decrypt the private decision detail, and understand what happened without exposing that information or the Owner signing key to the agent.

The landing page already presents this as AgentVault's signature experience:

- Agent terminal: the Owner gives the coding agent ordinary tasks; the agent sees payments succeed or a flat decline and never sees private policy limits or failed rules.
- Owner terminal: the Owner sees AgentVault state, payment activity, settlement evidence, and the verified/decrypted private reason for the same declined request.

The current run-your-own README does not deliver that experience. This session must determine what it should be, how it fits the product, and the smallest sound architecture that can implement it.

## Required operating method

1. Read and follow `docs/ORCHESTRATOR.md` in full.
2. Invoke the `brainstorming` skill before proposing a design.
3. Read the authority chain in this order:
   1. `AGENTVAULT_NORTH_STAR.md`
   2. `docs/JOURNEY_PLAN.md`, especially section 7
   3. `docs/REQUIREMENTS.md`, especially ENC-17/18, MCP-03/05/06, and ONB-01/04/06/08/09/10/13
   4. `docs/EXECUTION_PLAN.md`, especially the 2026-08-11 human judge rehearsal and findings 7, 10, 11, 12, 13, and 14
   5. `docs/DEMO_STORYBOARD.md`
   6. `docs/PROMPTS.md`
   7. `docs/MCP_SERVER.md`
   8. Relevant source and tests
4. Inspect the landing-page promise as evidence, without editing it:
   - `/Users/liampereira/Documents/Code/agent-vault-landing/docs/DESIGN_PLAN.md`
   - `/Users/liampereira/Documents/Code/agent-vault-landing/index.html`
   - `/Users/liampereira/Documents/Code/agent-vault-landing/script.js`
5. Use primary source and executable evidence. Do not infer current behavior from documentation alone.
6. Ask Liam one question at a time only when the answer changes the product. For engineering mechanics, investigate and recommend.
7. After understanding the problem, present two or three concrete approaches with tradeoffs and one recommendation.
8. Do not implement anything in this session until Liam approves the design. After approval, use `writing-plans`; implementation must later use test-driven development, systematic debugging for failures, and independent execution-first review.

## Established product intent

The North Star says:

- "Give your AI agent a spending budget, not a payment key."
- The singleton MVP serves one Owner and one Agent.
- The Agent holds only a revocable Credential, signs nothing, and sends no transaction.
- The Owner keeps unilateral pause and withdrawal.
- The Agent must not receive the Owner signing key or private policy details.
- The sanctioned demo is Coston2 + SIMULATED and must be labeled honestly.

Journey 7.5 already requires the missing behavior:

> Their agent attempts each; the agent sees only a flat `DECLINED` (blind), while the Owner sees which rule fired and why.

The landing-page design is equally explicit:

> Two-terminal hero — agent view (blind DECLINED) vs owner view (decrypted failedRuleIds).

Treat that contrast as a product requirement to realize, not decorative landing-page copy to weaken.

## What the human judge rehearsal proved

The human tester successfully:

- deployed their own Coston2 AgentVault instance;
- connected Codex;
- triggered all four policy outcomes;
- observed the agent receive flat declines;
- proved pause, unpause, and withdrawal.

But during the four-rule lab:

- the only meaningful user-facing terminal was Codex;
- the other terminal was merely a foreground x402 vendor server;
- no Owner terminal showed the private result for the same attempt;
- the returned MCP `attempt_id` was not used to produce an Owner-side reveal;
- the scripted `agentvault demo` had its own Owner view, but it used a separate policy and no connected coding agent, so it did not close Journey 7.5.

This is a real gap between the product promise and the run-your-own experience.

## Critical new security evidence

The current README says to run the whole quickstart in one terminal, exports `.env`, and later launches Codex/Claude from that shell.

Process inspection during the rehearsal, performed without printing any secret, confirmed:

- the parent shell did not expose the key in its command text;
- the running Codex child process had `DEPLOYMENT_PRIVATE_KEY` present in its inherited environment.

Therefore the current onboarding can give the coding-agent runtime access to the Owner signing key through its shell tools. This contradicts the North Star, even though `agentvault-mcp` itself is configured only with the Credential.

The new design must establish and test a real process-level boundary:

- Owner-side processes may receive `DEPLOYMENT_PRIVATE_KEY`;
- the coding-agent process must not inherit it;
- the MCP server receives only the Credential and public instance configuration;
- no Owner-only detail appears in MCP tool results, model-visible logs, or agent-readable output.

Do not solve this only with README wording. Define an onboarding shape that makes the safe path hard to misuse.

## Relevant current implementation facts to verify

Use source inspection to confirm or correct each fact:

1. `agentvault policy set` derives a deterministic Owner-monitoring ECIES key from the Owner signing key and places its public key in the private policy.
2. On a policy decline, the enclave emits uniform agent-facing refusal plus encrypted Owner-only detail containing payment context and failed rule IDs.
3. The scripted x402 demo verifies the native FCC `ActionResult` envelope against the pinned machine before decrypting and rendering the Owner detail.
4. `agentvault-mcp` intentionally exposes only flat Agent Status, `attempt_id`, and PAID-only body/transaction hash.
5. The MCP `attempt_id` is currently a local random identifier, separate from the FCC instruction ID.
6. `agentvault-gateway` currently returns the instruction ID but discards `ActionResult.Data` on `DECLINED`, even though that data is the Owner-encrypted detail.
7. No run-your-own Owner command currently tails, stores, retrieves, verifies, correlates, or decrypts those decline records.
8. `agentvault up` currently finishes and leaves infrastructure in the background; it is not a long-running Owner console.

These facts explain the gap but do not dictate the solution.

## Design questions to resolve

### 1. What does "run your own AgentVault" look like?

Define the exact terminal lifecycle from setup through agent activity.

At minimum distinguish:

- Owner control plane;
- coding-agent task plane;
- background infrastructure.

Clarify which terminal runs each command, which environment variables each process receives, and what remains running.

### 2. What is the Owner terminal?

Compare at least these shapes:

- `agentvault up` transitions into a persistent Owner console after setup;
- `agentvault up` remains a setup command and prints an explicit next command such as `agentvault monitor`;
- another small, terminal-native Owner surface that better fits the existing architecture.

Evaluate setup clarity, restart behavior, scripting, crash recovery, key isolation, scope, and the two-minute demo story.

Do not assume that making `up` long-running is automatically best merely because the Owner started there.

### 3. What must the Owner see?

Define a minimal, credible event model. Consider:

- instance identity and health;
- Vault address and balance;
- active machine and PRODUCTION status;
- policy epoch and whether acceptance is known or unknown;
- payment attempt correlation ID;
- payee, asset, amount, and resource context;
- PAID status and settlement transaction hash/explorer link;
- DECLINED status;
- verified FCC envelope signer compared with the pinned machine;
- decrypted failed rule IDs and relevant attempted-spend context;
- pause, unpause, funding, policy-update, and withdrawal events;
- explicit uncertainty when data is unavailable.

Call this policy decision detail, not agent "reasoning." Do not imply access to model chain-of-thought.

### 4. How is the same attempt correlated safely?

The Agent and Owner should be able to recognize the same event without exposing private detail to the Agent.

Determine whether the product should use:

- the existing MCP attempt ID;
- the FCC instruction ID;
- a deliberate mapping between them;
- or another stable public correlation handle.

Specify where that mapping lives, how long it survives, and what happens after process restarts.

### 5. How does Owner-only data reach the Owner terminal?

The Gateway currently discards encrypted decline detail. Design the smallest safe route that:

- preserves encrypted Owner detail;
- never adds it to MCP responses;
- lets the Owner verify the native FCC envelope before trusting it;
- lets only the Owner-side process decrypt it;
- avoids persisting secrets;
- has bounded retention and clear restart behavior;
- does not modify the frozen engine unless evidence proves no additive alternative works.

Compare realistic approaches such as an encrypted local event store/stream, an Owner-only local endpoint, or another bounded mechanism. Treat authentication, filesystem permissions, replay, correlation, and process compromise honestly.

### 6. How should the two user paths relate?

The current recommendation is:

- full connected-agent four-rule lab: canonical complete path;
- branded scripted demo: optional shorter fallback, not a mandatory sequel.

Test this recommendation against the North Star's 2–3 minute demo principle and the hackathon judge experience.

The connected-agent path must demonstrate the two-terminal contrast for the same live attempts. The optional scripted demo may remain a deterministic regression/showcase, but it cannot substitute for a missing Owner view in the run-your-own flow.

## Constraints

- Design first. No implementation or file edits before Liam approves.
- Do not overlap the active Codex README writer.
- Preserve the frozen spine unless primary evidence proves the requirement cannot be met additively:
  - `go/pkg/x402`
  - `contracts/`
  - `go/internal/extension`
- Keep singleton, USDT0-only, Coston2 + SIMULATED scope.
- No Owner Dashboard or web app.
- No landing-page edits.
- No multi-tenancy.
- No new trust or confidentiality claims.
- No raw Owner key in the agent process.
- No private policy details in MCP/model-visible output.
- No solution that labels infrastructure logs as the Owner experience.
- No commits, pushes, fresh deployments, or live state mutation without Liam's explicit approval.

## Required first response

After reading the authority chain, source, tests, landing evidence, and current findings, respond with:

1. A short statement of the actual product gap.
2. A source-backed diagram or plain-text flow of the current run-your-own data path, marking exactly where Owner detail is lost.
3. Two or three Owner-terminal designs with concrete tradeoffs.
4. Your recommended design and why it best serves the judge, the North Star, and implementation risk.
5. The exact proposed Agent-terminal/Owner-terminal lifecycle.
6. The security boundary that prevents the agent runtime from inheriting the Owner key.
7. The smallest requirement and journey corrections or additions needed.
8. One focused question for Liam, only if a product decision remains.

Do not write code or a design document in the first response. Discuss the recommendation with Liam first.

## Done for this design session

This design session is complete when Liam has approved:

- the role and lifecycle of the Owner terminal;
- the separation between Owner, Agent, and infrastructure processes;
- the same-attempt correlation model;
- the Owner-event transport, verification, decryption, and retention model;
- the exact information shown to each terminal;
- the optional-demo versus full-lab relationship;
- the requirement/journey changes;
- and the acceptance evidence an implementation must produce.

Only then write the approved design to a new dated spec under `docs/superpowers/specs/`, self-review it for ambiguity and scope, ask Liam to review the file, and invoke `writing-plans`. Do not implement in this chat.
