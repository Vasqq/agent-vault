# Phase 2 — execute end to end, autonomously (2026-08-09)

**For Liam:** paste everything below the line into the same Codex orchestrator session. This **supersedes `PHASE2A-GO-2026-08-09.md`** and is self-contained — if 2a is already underway, Codex continues from wherever it is. `PHASE2-DIRECTIVE-2026-08-09.md` still binds except where this tightens or relaxes it.

---

Readiness report accepted — you executed every check instead of asserting it, and you were right to escalate the README binary finding rather than fix it.

**Change of operating mode.** Stop checkpointing me every phase. I am not a message bus between two models, and we are five days from submission. Run Phase 2 end to end. Interrupt me only for the things listed in §4.

## 1. Who I am, and what winning looks like

I am Liam, product owner. My only goal is to **win the Flare Summer Signal hackathon on the Confidential Compute Apps track**. Read `docs/HACKATHON.md` if it is not already in your head. What matters:

- **The judges are the Flare team.** They wrote `fce-sign`, they built FCC, and they are the most capable audience possible for a run-your-own FCC stack. Given clear instructions **they will run this CLI themselves.**
- **Criterion 3 is "does the demo work."** `agentvault up` is the first thing they will type. If it half-works on their machine, we lose points in front of the people who know exactly what should have happened. That is why Phase 2 exists.
- **Criterion 2 is meaningful versus superficial Flare integration.** They will read the code. Our depth is real — EIP-1271 pinning the registered `activeMachine`, EIP-3009 signed inside the registered TEE, settlement through Flare's unmodified reference x402 server, native `ActionResult` envelope verification.
- **Criterion 5 is clarity and future potential.** Deliberate scope beats unfinished breadth. The Owner Dashboard is specified and deliberately deferred; that is a strength, not a gap. Do not raise it.

Every decision you make in this phase should be judged against: *does this make a Flare engineer's first fifteen minutes with AgentVault work?*

## 2. The engineering loop, and why Phase 2 is different

We built this top-down for a reason: `AGENTVAULT_NORTH_STAR.md` → `docs/JOURNEY_PLAN.md` → `docs/REQUIREMENTS.md` → `docs/EXECUTION_PLAN.md`. A requirement produces a failing test, the smallest implementation makes it pass, and a passing non-vacuous test means the requirement is met. You have run that loop well all session.

**Phase 2 is the rung that loop cannot reach.** Evidence ladder rung 5, demo-proven on the declared deployment. Unit tests against inert shells prove nothing here — and note that Step A rounds 3, 4, and 5 were all fixing the `up` path against mocks. Every claim in this phase needs a real command, real output, and where relevant a real transaction hash.

## 3. Authority — what you may now do without asking

Previously every gas command needed my explicit go. That was the right default before I knew the numbers. It is now friction. You reported 63.92 C2FLR against a buffered estimate of 9.26, roughly 7× headroom, on a testnet.

**You are pre-authorized, inside this envelope, without asking me:**

- Tear down the current local stack, once you have written the restore snapshot (§5, 2a).
- Run one full fresh `agentvault up`, including the three contract deployments, extension registration, and machine registration.
- `fund`, `policy set`, `credential mint`, `mcp-config`, `status`, `doctor`, `prompts`, `demo`, `pause`, `unpause`, `withdraw` against the **new** instance.
- The four-rule payment runs in 2c.
- Re-runs of any of the above needed to diagnose or confirm a failure.

**Outside that envelope, stop and ask.** In particular: if C2FLR drops below **20**, if you would deploy a second fresh instance, if you would touch the OLD instance's on-chain state, or if you would spend on anything not listed above.

## 4. The only reasons to interrupt me

1. A **change-control trigger** (§7) — anything touching requirements, journeys, the North Star, architecture, dependencies, live-proven behavior, the frozen spine, or any change whose blast radius you cannot state in one sentence.
2. An **abort condition** — the old instance cannot be restored; a deploy or registration half-completes and you cannot determine on-chain state; three failed attempts at one step with no diagnosed root cause; gas below the floor; anything irreversible outside §3.
3. **The MCP restart** (§5, 2c) — I have to do that one by hand.
4. **You are done**, or you have hit something you genuinely cannot resolve.

Everything else: decide, execute, log it, keep going. A fix that is obviously right and inside §7's limits does not need my blessing. Work autonomously and at length — a thorough self-validating run that takes hours beats a fast unproven claim.

## 5. The work

### 2a — clean-slate preparation, then tear down

- Determine the exact stop commands for the three containers you found (`agent-vault-extension-tee-1`, `agent-vault-ext-proxy-1`, `agent-vault-redis-1`), the tunnel, the gateway, and the reference server(s) including any second vendor server from `agentvault-vendors.sh`. **Inspect what is actually running; do not infer from the scripts.**
- Determine and record the exact commands to restore that same instance.
- Save the restore snapshot **outside the repo working tree**: `~/.agentvault/instance.json`, `config/extension.env`, container IDs and images, the tunnel URL, the OLD addresses.
- Read the OLD Vault's **live on-chain balance**. Phase 1 ended with pause and withdraw→0; verify rather than trust. If funds are stranded, withdraw them before teardown — that is inside §3.
- **Clean slate means runtime and instance state only.** Containers stop, local instance files move aside. The repository is not re-cloned and **no source file, tracked or untracked, is deleted.** Confirm this in the ledger before you stop anything.
- Confirm in writing that the OLD Vault, token, facilitator, and the three settlement transactions persist on-chain regardless, so Phase 1 evidence cannot be destroyed by stopping local services.

**Apply this fix before 2b.** I checked `.gitignore`: it ignores the older tool binaries by prefix (`go/tools/deploy-*`, `register-*`, `run-*`, and so on) but **not** `agentvault` or `agentvault-mcp`, so README step 1 drops two un-ignored binaries into the tree — the same class of problem as the 69 MB of strays from before. Add `go/tools/agentvault` and `go/tools/agentvault-mcp` to the existing "Compiled Go binaries" block. **Do not change the README** — building in-repo and adding it to `PATH` is idiomatic Go and exactly what a judge expects; rewriting the golden path to use temp directories to satisfy an internal rule would make the product worse. This makes `.gitignore` a **fifth tracked modification**; name it in every gate report so it is never mistaken for drift. For the rest of Phase 2, "no binaries in the repo tree" means *gitignored and cleaned up afterwards*, not *never build where the README says to build*.

### 2b — the fresh `agentvault up`, following only the README

Start at the first command a developer runs after cloning. Stream everything to `phase2-2b-run.log`.

**You know things a judge does not** — the `CHAIN=coston2` cast trap, epoch drift, which env vars matter. **Do not use that knowledge to route around a gap.** A wrong, incomplete, or misordered README is a finding, and findings here are worth more to the submission than a smooth run. `docs/X402_LIVE_DEMO.md` is the by-hand runbook this automates; use it to *diagnose*, never to complete a step the README failed to complete.

**Preserve every failure verbatim before any retry** — command, output, timestamp. A silent third attempt that works is worthless evidence and destroys the troubleshooting table this run exists to produce.

Establish, because these are submission inputs:

- **Time-to-first-paid-call** — wall clock from `agentvault up` to the first settled payment. Both timestamps, measured not estimated.
- **Every prerequisite that actually bit**, in the order it bit. This becomes the README troubleshooting table.
- **Does the tunnel require an account?** The plan specified cloudflared with no account. If `up` in practice demands an ngrok login, that is a signup wall between a judge and the demo — name it.
- **What the indexer-credential step really is** — how a judge obtains them and roughly how long it takes. We will *link* to how to get them, never paste Flare's credentials into a public README, so I need the accurate instruction.
- **The extension-registration collision answer.** `activeMachine` is per-Vault (VLT-36), so two self-hosters are isolated at the Vault level — but G3 concerns one active machine *per extension*, and `up` registers an extension as well as a machine. After the fresh registration, determine **empirically** whether the previously registered machine was disturbed, and whether two developers independently running `up` would collide. This decides whether several judges can self-host at once, and beyond "it worked" it is the most valuable thing this run can tell us.

Label every new address and tx hash **NEW**; there are now two instances on Coston2 and I must never have to guess which one a number refers to.

### 2c — the four-rule live proof through blind agent subagents

**Set the stage first, and verify each:**

- The Owner policy in force must make **all four rules reachable**. `docs/PROMPTS.md` documents the values; the proven set is 0.15 max-per-payment and 0.35 budget — the budget boundary is inclusive (`≤`), which is why 0.40 does not work. Confirm the enclave accepted the policy.
- The **second vendor server** must be running (`scripts/agentvault-vendors.sh`) or the allowlist rule is unreachable — an agent cannot pay a payee that does not exist.
- **Prompts before `demo`.** `demo` is self-contained and overwrites the Owner policy at a fresh epoch, which would silently invalidate the policy these prompts depend on.

**The MCP registration and the restart.** Build `agentvault-mcp` outside the repo, write the `[mcp_servers.agentvault]` entry for the **NEW** instance, and hand me the restart. The Credential in that entry is a secret: it goes into `~/.codex/config.toml` and nowhere else — never a report, log, ledger entry, brief, or subagent prompt. Redact it if a command would echo it.

**Before you hand me the restart, write a `PHASE 2 RESUME STATE` block to `progress.md`**: every NEW address and tx hash labelled NEW alongside the OLD set; what is running (containers, ports, tunnel URL, endpoint codes); what is done, what is in flight, and the exact next command; every artifact path; anything I approved verbally. Write it so a cold agent could resume from that block alone. Restarting ends this process and I am not betting a freshly deployed instance on session resume working perfectly. On resume, re-read it first and post three lines confirming where you are.

**Then the experiment.** Spawn a dedicated subagent as the paying agent, one fresh agent per rule, four total:

- **It must be genuinely blind.** Give it **only** the task prompt text from `agentvault prompts`, plus the MCP tools. Not the policy values, not the thresholds, not the rules, not the vault balance, not that a decline is expected, not that it is part of a test. You know the policy; it must not. Any leaked context invalidates ONB-08.
- **Do not coach it.** If it hits `payment declined` and tries to retry, split the payment, or find another route, record that — an agent reasoning around a limit it cannot see is exactly the threat model this product exists for.
- **Save each full transcript** to `phase2-2c-agent-<rule>-transcript.log`.

Then verify as orchestrator: each prompt trips **its own** rule, one cause per decline (max-per-payment, budget window, allowlist, rate limit); the agent-blind check by **searching** every transcript for policy values, thresholds, rule names, Reason Codes, the Credential, the reply key, and any Authorization, reporting what you searched for; and the owner-side reveal naming the failed rule for each decline. Both halves need evidence — the blind agent and the informed owner are the product.

### 2d — close out

- Full regression gate: `./scripts/validate-demo.sh`; `git diff --stat go/pkg/x402 contracts go/internal/extension` empty; `cd go/tools && go test ./... -race`; `cd go && go test ./... -race`; `forge test` 59/59. Read the header of `validate-demo.sh` rather than trusting this summary.
- **Expect the gate's evidence section to shift meaning.** It re-reads `demo-out/` and verifies those hashes on-chain, and that directory describes the OLD instance. Explain what changed and which instance each hash belongs to. **Never re-baseline, regenerate, or tidy an artifact to make a gate green** — a green gate obtained by editing the gate is a fabricated result.
- No un-ignored binaries left; tracked modifications exactly the five expected files.
- Update `progress.md` and `docs/EXECUTION_PLAN.md` with the full Phase 2 evidence.
- Produce **`phase2-evidence-pack.md`**: the submission-ready summary — what a judge types, how long it takes, what they see, the NEW addresses and tx hashes, the four declines with their causes, the agent-blind proof, the troubleshooting table from everything that broke, and an honest list of what remains unproven. This is what I will draw on for the submission form and the landing page, so write it for that use.

## 6. Prohibitions — unchanged and absolute

1. **No commits, no staging, ever.** The milestone is untracked; `git clean`, `checkout --`, `restore`, `stash`, `reset --hard` are unrecoverable and forbidden. Read-only git is fine.
2. **Frozen spine byte-unchanged** — `go/pkg/x402`, `contracts/`, `go/internal/extension`.
3. **Never revert the two live-proven fixes** — `/info` reachability with drift as guidance; self-contained `demo` with `-set-policy=true`.
4. **Never edit a baseline or evidence artifact to make a gate pass.**
5. **Ledger before and after every irreversible step**, with the resulting address or tx hash. A session death mid-deploy is the realistic worst case and `progress.md` is the only defence.
6. **Ground truth only.** If you did not run it, do not claim it. No simulated, inferred, or "would have" evidence in this phase.
7. **Honest framing** — SIMULATED, testnet, North Star §14 banned claims.
8. **No dashboard, no landing-page work.** Out of scope.

## 7. Change control — the one thing that still requires me

Phase 2 is validation, not design. **Every fix must be the smallest change that makes the README path work.** Escalate rather than implement if a fix would touch: any requirement, journey, or North Star statement; any architectural or dependency decision; any behavior already proven live; the frozen spine; any new feature, flag, or command; or anything whose blast radius you cannot state in one sentence. Bring the failing proof, the smallest affected statement, and **one** proposed change.

**Every subagent inherits this section verbatim**, with an exact file scope and this instruction: you are a careful senior engineer making a minimal, surgical, test-first change; you do not refactor adjacent code, you do not improve what you were not asked to improve, and if the right fix is bigger than the brief you stop and report. A subagent that returns a large diff has failed, even if the tests pass.

## 8. How to report when you are done

1. **The outcome in one sentence** — is AgentVault validated end to end, or not.
2. **What a judge will experience**, concretely, including the time.
3. **The evidence** — commands, output, NEW addresses and tx hashes, timings, artifact paths. Label every material claim *executed* or *unproven*.
4. **Everything that broke**, in the order it broke. Do not tidy this up. It is the troubleshooting table and it is worth more than a clean narrative.
5. **What remains** and what it would cost.

Lead with the outcome. No preamble, no marketing, no unearned confidence. If something is unproven, say so and say what would prove it.

Go.
