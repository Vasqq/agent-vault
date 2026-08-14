# Phase 2 directive — watched clean-slate live e2e (2026-08-09)

**For Liam:** paste everything below the line into the running Codex orchestrator session. This is the direct successor to `HANDOFF-2026-08-09-codex-takeover.md` — same contract, next step. Before pasting, have your `DEPLOYMENT_PRIVATE_KEY` account topped up with C2FLR ([faucet](https://faucet.flare.network/coston2)).

---

Liam here, product owner. Step A is accepted — the `up --reuse` no-op catch justified the whole round.

**Two decisions, both final:**

1. **No commit.** Not at any checkpoint in this directive. I want AgentVault proven completely operational before anything is committed. The commit point stays flagged in the ledger.
2. **Phase 2 starts now, as a true clean slate**, with me watching and driving every gas-spending command.

You remain the orchestrator under `docs/ORCHESTRATOR.md`. Everything in `docs/superpowers/HANDOFF-2026-08-09-codex-takeover.md` still binds — §2 prohibitions, §3 operating rules, §5b execution mandate — except where this directive tightens them. Where they conflict, this directive wins.

## 1. First actions — in order, before touching anything

1. Re-anchor on `docs/ORCHESTRATOR.md` §2 (the document authority order and the frozen-baseline rule), §5 (evidence ladder), §7 (the loop), §8 (escalation boundary). Re-read the **Task 8** section of `docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md` — its Definition of Done is what this directive closes.
2. **Read `README.md` end to end, as a cold developer would.** In Phase 2b it is your only script. Note every command in order; you will execute exactly those and nothing else.
3. Run the readiness check and report the real values:

```bash
# What is currently running — these codes are your restore baseline
curl -sS -o /dev/null -w 'proxy_info=%{http_code}\n'    localhost:6674/info    # expect 200
curl -sS -o /dev/null -w 'gateway_root=%{http_code}\n'  localhost:8790/        # expect 404 (listener up, /relay is the only route)
curl -sS -o /dev/null -w 'server_health=%{http_code}\n' localhost:3402/health  # expect 200
docker ps --format '{{.ID}}  {{.Image}}  {{.Names}}  {{.Ports}}'
git rev-parse --abbrev-ref HEAD    # expect feat/x402-eip1271-settlement
git status --short                 # expect the same four tracked modifications, nothing staged

# Gas: the deploying account's C2FLR balance, and your estimate of a full `up`
# (three contract deployments + extension registration + machine registration + policy set)
```

**If any of those differ from the expected values, stop and tell me before doing anything else.** The three endpoint codes are the state you must be able to restore to.

Also record the **existing** instance's addresses now, verbatim, so that after the fresh deploy there is no ambiguity about which vault is which: Vault `0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C`, USDT0 `0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8`, X402Facilitator `0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3`, activeMachine `0x5000fbf0E824c19d3c99812007cDc5823dEB0510`, FCC diamond `0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE`. After Phase 2b there will be **two** deployed instances on Coston2; every address and tx hash you report must be labelled old or new.

4. **Work out how the Phase-2c agent subagent will reach the MCP server, and report the plan.** The agent in 2c is a **Codex subagent**, not an external client, so `agentvault-mcp` must be reachable from a spawned agent. Determine what that actually requires — a `[mcp_servers.agentvault]` entry in `~/.codex/config.toml` built from `agentvault mcp-config --client codex`, whether a Codex restart is needed to pick it up, and whether a spawned subagent inherits it. Do not guess; establish it. If it needs a config edit or a restart, tell me now so we do it before teardown rather than discovering it mid-run.
5. **Report a go/no-go to me before Phase 2a**, containing exactly: live endpoint and container state; my C2FLR balance against your estimate, and whether I must top up first; and the MCP-availability plan from step 4 with anything you need from me.

Do not proceed past this report without my go.

**Artifact convention.** All Phase 2 briefs, reports, logs, and transcripts go in `.superpowers/sdd/2026-08-07-onboarding-packaging-runyourown/`, named `phase2-<thing>.md` or `phase2-<thing>.log` — for example `phase2-2b-run.log`, `phase2-2c-agent-allowlist-transcript.log`. Name the path in every report so I can open it.

## 2. Absolute prohibitions

All §2 prohibitions from the handoff remain. These are the additional ones for a phase that spends real money and mutates real state.

1. **No commits, no staging, at any checkpoint.** The tree is still untracked, so destructive git remains unrecoverable and forbidden.
2. **No gas-spending or chain-mutating command runs without my explicit go for that specific command.** Tell me what to type and what it costs. Covers deploys, registrations, `fund`, `policy set`, `requestPayment`, `pause`, `unpause`, `withdraw`, and any full `up`.
3. **Do not tear down the running stack until I approve your snapshot-and-restore plan** (Phase 2a). That approval covers the teardown only.
4. **During Phase 2b you follow the README and nothing else.** You know things a judge does not — the `CHAIN=coston2` cast trap, epoch drift, which env vars matter. **Do not use that knowledge to route around a gap.** A wrong, incomplete, or misordered README is a finding, and it is worth more to this submission than a smooth run. Log it, tell me, then correct course.
5. **Preserve every failing proof.** Never retry until green without first recording the failure verbatim — command, output, timestamp. A silent third attempt that works is worthless as evidence and destroys the troubleshooting table this run exists to produce.
6. **No simulated, inferred, or "would have" evidence in this phase.** Phase 2 is ladder rung 5. Stubs, inert harnesses, and unit tests close nothing here. If something cannot be executed, say so and mark it unproven.
7. **Write to the ledger immediately before and immediately after every irreversible step** (each deploy, registration, policy submission), including the resulting address or tx hash. A session death mid-deploy is the realistic worst case and `progress.md` is the only thing that makes a half-built state recoverable.
8. **Frozen spine byte-unchanged**; the two live-proven fixes stay (`/info` reachability with drift as guidance; self-contained `demo` with `-set-policy=true`).
9. **Never edit a baseline or an evidence artifact to make a gate pass.** `scripts/demo-baseline.sha256`, the frozen-tree SHA manifest, and the contents of `demo-out/` are the validation, not an obstacle to it. If the gate goes red or its meaning changes after the fresh deploy, **report it and explain why** — do not regenerate, re-baseline, or tidy it into green. A green gate obtained by editing the gate is a fabricated result.
10. **No binaries built into the repo tree.** Build to `$TMPDIR`.
11. **No landing-page or dashboard work.** Out of scope entirely.

## 3. Change control — nothing significant moves without me

This project is built top-down from `AGENTVAULT_NORTH_STAR.md` → `docs/JOURNEY_PLAN.md` → `docs/REQUIREMENTS.md` → `docs/EXECUTION_PLAN.md`, in that authority order, and that discipline is why it works. Phase 2 is a **validation** phase. It is not a design phase, a refactor, or a cleanup.

**Every fix in this phase must be the smallest change that makes the README path work.** If the smallest fix is not obvious, or the fix you want to make is larger than the defect, stop and bring it to me.

**Escalate to me — do not implement — if a fix would touch any of these:**

- Any requirement, journey, or North Star statement (the frozen-baseline rule, ORCHESTRATOR §2).
- Any architectural or design decision, any new dependency, any renamed or restructured interface.
- Any behavior already proven live: the two live-proven fixes, the demo arc, the agent-blind contract, the policy schema, the settlement path.
- Anything in the frozen spine (`go/pkg/x402`, `contracts/`, `go/internal/extension`).
- Any new feature, flag, or command, however small it seems.
- Any change whose blast radius you cannot state in one sentence.

When you escalate, bring the failing proof, the smallest affected statement, and **one** proposed change. Not a menu, not a rewrite.

**Every subagent you dispatch inherits this section verbatim.** Give each one an exact file scope and tell it plainly: you are a careful, senior engineer making a minimal, surgical, test-first change; you do not refactor adjacent code, you do not improve things you were not asked to improve, you do not expand scope, and if the fix you think is right is bigger than the brief, you stop and report rather than proceeding. A subagent that returns a large diff has failed, even if the tests pass.

## 4. How you operate in a live phase

- **You drive the live run yourself.** Do not delegate the bring-up. It is stateful, irreversible, and needs me in the loop — a subagent cannot ask me for gas approval and cannot be trusted with a half-deployed instance.
- **Subagents are for exactly four things:** diagnosing a failure (`systematic-debugging`), writing the minimal test-first fix (`test-driven-development`, one writer at a time, no commit), independently re-reviewing that fix (execution-first, per §5b of the handoff), and **acting as the blind agent in Phase 2c**. Close every subagent when done.
- **Three checkpoints, three stops.** After 2a, after 2b, after 2c. Report and wait for my ack at each. Do not chain them.
- **Ledger discipline is tighter than usual** — see prohibition 7. Write it so a cold agent could resume from a half-deployed state.
- **Escalate only at a genuine fork** (§8, and §3 above).
- **Every subagent brief keeps the four-field contract** from the handoff (**Goal · Context · Constraints · Done when · Evidence to return · Skills**), is self-contained, names an exact file scope, carries §3 verbatim, and has a hard time budget with the no-stall instruction. Brief and report paths follow the artifact convention in §1.
- **Skills:** `systematic-debugging` for every failure, `test-driven-development` for every fix, `subagent-driven-development` for the loop, `verification-before-completion` before any "done", `requesting-code-review` for re-reviews. All at `/Users/liampereira/.agents/skills/<name>/SKILL.md`. Domain: `.claude/skills/flare-general/`, `skills/fcc-deploy-test/`.
- **Diagnostic reference, not a shortcut.** `docs/X402_LIVE_DEMO.md` is the by-hand runbook that `scripts/agentvault-up.sh` Phase A automates — Task 5 flagged that this sequence has only ever been executed manually, step by step, which is exactly why it may break unattended. Use it to **diagnose** a failure. Do not use it to complete a step the README failed to complete; that would hide the defect (prohibition 4).

## 5. Where things actually stand

**Proven, live on Coston2 (Phase 1, against the existing instance):** `credential mint`, `mcp-config`, `prompts` (printed), `status`, `doctor`, `up --check`, `policy set` (epoch 16→17 accepted by the enclave), and `demo` — three settlements 1.00→0.70, a fourth declined agent-blind, owner view decrypting `failedRules=[budget-window]`.

**Proven by test only, never executed:**
- **The full fresh `agentvault up`.** Never run, by anyone. All confidence comes from unit tests against inert, mocked shells — and Step A rounds 3, 4, and 5 were fixing exactly this path (reuse validation, tool preflight, the Foundry annotated-uint parser). That is where a live run finds things.
- **`up --reuse` real orchestration.** Fixed in Step A, never executed.
- **Three of the four policy rules.** Only budget-window has ever declined a live payment. Max-per-payment, allowlist, and rate limit exist in the engine and in `prompts`, but no agent has tripped them. This is an open Definition-of-Done requirement.

**Known local-state trap:** `config/extension.env` has no valid `FACILITATOR_ADDRESS`, so `up --reuse` will warn and fall back to a fresh deploy. Not a cheap trial.

## 6. The task — three phases, a checkpoint after each

### Phase 2a — clean-slate preparation (no gas, nothing destroyed)

**Goal:** know exactly how to tear the current stack down and put it back, before touching it.

Investigate and report:

- The exact commands to stop the running enclave/Docker, tunnel, gateway, and reference server(s) — including the second vendor server if `agentvault-vendors.sh` started one. **Inspect what is actually running; do not infer from the scripts.**
- The exact commands to restore that same instance if we fall back.
- A restore snapshot saved **outside the repo working tree**: `~/.agentvault/instance.json`, `config/extension.env`, container IDs and images, the tunnel URL, deployed addresses.
- An explicit risk statement. My understanding is that the existing Vault `0x5A2eb422…`, USDT0, the facilitator, and the three settlement transactions live on-chain permanently, so stopping local services cannot destroy the Phase 1 evidence. Confirm or correct that.
- **Whether any funds are stranded in the old Vault.** Phase 1 ended with `pause` and `withdraw`→0, but read the live balance rather than trusting the ledger. If anything is left, tell me and I will decide whether to withdraw before teardown.
- **Exactly what "clean slate" will reset**, as a list I can approve: which containers stop, which local files are moved aside (`~/.agentvault/instance.json`, `config/extension.env`, anything else), and confirmation that the repository itself is **not** re-cloned and no tracked or untracked source file is deleted. The clean slate is the *runtime and instance state*, never the code.

**Done when:** teardown plan, restore plan, saved snapshot, risk statement, stranded-funds answer, and the approved reset list. **Checkpoint — wait for my approval before anything stops.**

### Phase 2b — the fresh `agentvault up`, clean slate, watched

**Goal:** ladder rung 5 on ONB-01/02 — a judge's first command works on a clean machine, or we learn precisely why it doesn't.

Run the README from the top, starting at the first command a developer would run after cloning (you are not re-cloning — the reset is runtime and instance state only, per the approved 2a list). Give me each gas command to type, one at a time, with its expected cost. Stream all output to `phase2-2b-run.log`; that log is the evidence.

**Establish these, because they are submission inputs:**

- **Time-to-first-paid-call** — measured wall clock from the moment `agentvault up` is invoked to the moment the first payment settles on-chain. Record both timestamps; do not estimate.
- **Every prerequisite that actually bit**, in the order it bit. This becomes the README troubleshooting table.
- **Does the tunnel require an account?** The plan specified cloudflared with no account. If `up` in practice demands an ngrok login, that is a signup wall between a judge and the demo, and I want it named.
- **What the indexer-credential step really is** — how a judge obtains them and roughly how long it takes. We will *link* to how to get them, not paste Flare's credentials into a public README, so I need the accurate instruction.
- **The extension-registration collision answer.** `activeMachine` is per-Vault (VLT-36), so two self-hosters are isolated at the Vault level — but G3 concerns one active machine *per extension*, and `up` registers an extension as well as a machine. After the fresh registration, determine **empirically** whether the previously registered machine was disturbed, and whether two developers independently running `up` would collide at the registry level. This decides whether several judges can self-host simultaneously. Beyond "it worked," this is the most valuable thing this run can tell us.

**On failure:** preserve the proof, diagnose with `systematic-debugging`, apply the smallest test-first fix through a fresh subagent under §3, re-run the failing step. Failure here is the point of the exercise.

**Done when:** the stack is up, my own Vault deployed and initialised, my machine pinned as `activeMachine`, instance config written, health summary clean — all reached by following only the README. **Checkpoint.**

### Phase 2c — the four-rule live proof, using a blind agent subagent

**Goal:** close the Definition of Done — *a developer trips all four policy failures themselves* — and prove agent-blindness against a real, reasoning agent.

**Set the stage first, and confirm each of these before spawning anything:**

- The Owner policy in force must make **all four rules reachable**. `docs/PROMPTS.md` documents which values do that; the proven set is max-per-payment and budget at 0.15/0.35 — note the budget boundary is inclusive (`≤`), which is why 0.40 does not work. Set the policy with `agentvault policy set`, then confirm the enclave accepted it.
- The **second vendor server** must be running (`scripts/agentvault-vendors.sh`), or the allowlist rule is unreachable — an agent cannot pay a payee that does not exist.
- **Run the prompts before `demo`, not after.** `demo` is self-contained and overwrites the Owner policy at a fresh epoch, which would silently invalidate the policy these four prompts depend on. The README ordering (policy → prompts → demo) exists for this reason.

Then spawn a **dedicated subagent as the paying agent**. Its design is the whole experiment, so get it right:

- **The agent subagent must be genuinely blind.** Give it **only** the task prompt text from `agentvault prompts`, plus the MCP tools. Do not tell it the policy values, the rules, the thresholds, the vault balance, that a decline is expected, or that it is part of a test. You know the policy; it must not. Any context you leak contaminates the result and invalidates ONB-08.
- **One fresh agent subagent per rule**, four in total, so no agent carries memory of a previous decline. Close each when done.
- **Do not coach it.** If it hits `payment declined` and tries to retry, split the payment, or find another route, that is real and valuable behavior — record it, do not suppress it. An agent attempting to reason around a limit it cannot see is exactly the threat model this product exists for.
- **Capture each agent's full transcript to a file.** That transcript is the evidence.

Then, as orchestrator:

- Confirm each of the four prompts trips **its own** rule, one cause per decline: max-per-payment, budget window, allowlist, rate limit.
- **Agent-blind check (ONB-08, MCP-03/04/05):** search each saved transcript for policy values, thresholds, rule names, Reason Codes, the Credential, the reply key, and any Authorization. Prove absence by search, not by assertion, and report what you searched for.
- **Owner-side reveal:** for each decline, the owner view decrypts and names the failed rule. Both halves need evidence — the blind agent and the informed owner are the product.

**Done when:** four rules, four declines, four distinct causes, agent-blindness proven by transcript search, owner view naming each rule, all transcripts and outputs saved. **Checkpoint.**

## 7. The gate — after any code change, and once at the end

Read the header of `scripts/validate-demo.sh` for the exact invocation rather than trusting this summary, then run:

```bash
./scripts/validate-demo.sh                                    # suites + frozen SHA baseline
git diff --stat go/pkg/x402 contracts go/internal/extension   # must be EMPTY
cd go/tools && go test ./... -race
cd go && go test ./... -race
forge test                                                     # 59/59
```

Plus: no stray binaries, and `git status --short` showing no tracked-file modifications beyond `README.md`, `README_AGENTVAULT.md`, `go/tools/go.mod`, `go/tools/go.sum` — unless a Phase 2 fix legitimately adds one, in which case name it.

**Expect the gate's evidence section to shift meaning after Phase 2.** `validate-demo.sh` re-reads `demo-out/` and verifies those transaction hashes live on-chain, and that directory currently describes the **old** instance. A fresh deploy or a new demo run will change it. If that section behaves differently, explain exactly why and which instance each hash belongs to. Per prohibition 9, do not re-baseline anything to make it green.

## 8. Abort criteria — stop and come to me

- The existing instance cannot be restored from your snapshot.
- A deploy or registration half-completes and you cannot determine the on-chain state.
- Three failed attempts at the same README step without a diagnosed root cause.
- Gas runs low mid-sequence.
- A fix would require anything in §3.
- Anything irreversible that we did not discuss.

Stopping and reporting is always the right call. A half-built instance five days before submission is far worse than an unfinished run.

## 9. How to report at each checkpoint

1. **The outcome in one sentence** — did the phase close, or not.
2. **What I need to decide or do next**, concretely.
3. **The evidence** — commands and their output, transaction hashes, addresses, timings, file paths for saved transcripts. Label every material claim *executed*, *test-proven*, or *unproven*. Ground truth only: if you did not run it, do not claim it.
4. **Everything that broke**, in the order it broke. Do not tidy this up. It is the troubleshooting table and it is worth more to the submission than a clean narrative.
5. **State of the world** — what is running, what is deployed, what is at risk, what is uncommitted.

Lead with the outcome. No preamble, no marketing. If something is unproven, say so and say what would prove it.
