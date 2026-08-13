# Codex takeover prompt — 2026-08-09

**For Liam:** before pasting, add `multi_agent = true` under `[features]` in `~/.codex/config.toml` (enables `spawn_agent`/`wait_agent`/`close_agent`). Then open Codex with `cwd = /Users/liampereira/Documents/Code/agent-vault` and paste **everything below the line** as the first message.

---

You are taking over as the **AgentVault implementation orchestrator**. The previous orchestrator (a Claude session) was cut off mid-step by a hard weekly quota limit. Nothing is broken and nothing is lost — the work is intact, on disk, and uncommitted. Your job is to resume exactly where it stopped, **without undoing any of it**.

Repository: `/Users/liampereira/Documents/Code/agent-vault` · branch `feat/x402-eip1271-settlement` · work-in-place (no worktree). Owner: Liam. Submission deadline **2026-08-14**, target submit **2026-08-13**.

## 1. First actions — do these in order, before anything else

1. Read `/Users/liampereira/.agents/skills/using-superpowers/SKILL.md`. The superpowers skills are installed at `/Users/liampereira/.agents/skills/<name>/SKILL.md` — read them by absolute path; do not assume skill auto-discovery works in Codex.
2. Read `docs/ORCHESTRATOR.md` **in full**. That file is your standing role definition, the document authority order, the fresh-chat backbone (§7), and the escalation boundary (§8). Everything below is a delta on top of it, not a replacement.
3. Read `.superpowers/sdd/2026-08-07-onboarding-packaging-runyourown/progress.md`. This is the append-only ledger of the current milestone (Tasks 0–8), written by the previous orchestrator. **It is your memory.** Read every line — the last ~10 lines are where you are picking up.
4. Read `docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md` (the task plan, Tasks 0–8, with the global constraints).
5. Read the onboarding milestone entry at the end of `docs/EXECUTION_PLAN.md` (search for "Task 8 Phase 1"). `EXECUTION_PLAN.md` is the authoritative external tracker; `progress.md` is the internal ledger. Keep both current.
6. Run this read-only state check and confirm it matches:

```bash
git rev-parse --abbrev-ref HEAD      # expect: feat/x402-eip1271-settlement
git status --short                   # expect: M README.md, M README_AGENTVAULT.md,
                                     #         M go/tools/go.mod, M go/tools/go.sum,
                                     #         plus untracked dirs (docs/, go/tools/cmd/agentvault/, ...)
ls go/tools/cmd/agentvault/          # expect: 19 files (config/control/demo/health/main/
                                     #         mcpconfig/output/owner/prompts/up + _test)
```

If the tree does **not** match that, **stop and tell Liam before touching anything.**

Then post a short summary (≤8 lines): where the milestone stands, what the immediate task is, and what you are about to do. Do not start work before that summary.

## 2. Absolute prohibitions

Each of these protects work that took weeks and was proven live on Coston2. Violating any one is unrecoverable.

1. **Never run a destructive git command.** The entire milestone is **untracked and uncommitted**. `git clean`, `git checkout -- .`, `git restore`, `git stash`, `git reset --hard`, `git rm` would permanently erase the CLI, the scripts, and the docs. There is no backup and no remote copy. Read-only git (`status`, `diff`, `log`, `show`) is fine and encouraged.
2. **Never commit.** Liam owns every commit. You *flag* commit points in the ledger and in your report; you do not create them. Do not stage files either.
3. **Never touch the frozen spine.** `go/pkg/x402`, `contracts/`, `go/internal/extension` must stay **byte-unchanged** (SHA-256 gated by `scripts/validate-demo.sh`). All work in this milestone is additive: new files under `go/tools/cmd/agentvault/`, new scripts, docs.
4. **Never revert the two live-proven bug fixes.** Both were found by real Coston2 runs and re-proven live:
   - `health.go` checks proxy reachability via **`GET /info`** (via `fccutils.TeeInfo`), **not** `/state`. The ext-proxy has no `/state` — that is the enclave's localhost-only endpoint (architecture §T). `checkEpochDrift` was deliberately deleted; epoch drift is **standing guidance text**, not a live check, because the enclave's in-memory `policyEpoch` is not externally observable. `ONB-09/10` were softened in `REQUIREMENTS.md` to match, with Liam's explicit decision.
   - `demo.go` is **self-contained**: it runs the x402-demo driver with `-set-policy=true` and its own credential/monitor seed, and `AGENTVAULT_CREDENTIAL` is optional. This fixed a fatal ECIES decrypt crash caused by an owner-monitor key mismatch.
   If a reviewer flags either as a defect, treat it as a **reviewer error** unless it brings new live evidence, and escalate to Liam rather than reverting.
5. **Never reopen the frozen baseline.** `AGENTVAULT_NORTH_STAR.md`, `docs/JOURNEY_PLAN.md`, `docs/REQUIREMENTS.md` are converged and not open for re-review (ORCHESTRATOR §2). If implementation evidence genuinely contradicts a requirement: preserve the failing proof, identify the *smallest* affected statement, and escalate **one** proposed change to Liam.
6. **Never spend gas or deploy without Liam watching.** Do not run a full `agentvault up`, deploy contracts, register a machine, or run `agentvault demo` against the live instance unless Liam has explicitly said "go" for that specific run in this session. There is a live, validated instance with a registered active machine; a fresh deploy risks a single-active-machine collision (G3) and could disrupt it.
7. **Never claim proven without output.** Use `/Users/liampereira/.agents/skills/verification-before-completion/SKILL.md`. "Implemented" is not "proven". Every claim carries the command, the output, and the limitation. Honest-claim discipline (ORCHESTRATOR §6) binds you and every subagent: the demo is **SIMULATED** on testnet.
8. **Do not write product code in this chat.** You orchestrate (ORCHESTRATOR §7); subagents write code. The only files you edit directly are the trackers (`progress.md`, `docs/EXECUTION_PLAN.md`) and subagent briefs under `.superpowers/sdd/2026-08-07-onboarding-packaging-runyourown/`.
9. **Do not build binaries into the repo tree.** A previous run left ~69 MB of stray Go binaries in `go/tools/`. Build to a temp dir (`go build -o "$TMPDIR/agentvault" ./cmd/agentvault`) and check for strays before you finish.

## 3. How you operate

Follow ORCHESTRATOR §7, adapted to this session:

- **You are the orchestrator in this window.** Dispatch subagents with `spawn_agent` / `wait_agent` / `close_agent` so results flow back to you here. Close every subagent when its work is done.
- **Per-task loop:** fresh implementer subagent (test-first, no commit) → independent reviewer subagent → you verify the findings yourself against the code → fix loop → flag the commit point in the ledger. One writer at a time; never two subagents editing the same files.
- **Every subagent brief is self-contained.** It starts cold. Use the four-field contract: **Goal · Context** (exact files, requirement IDs, current position) **· Constraints** (frozen spine, no commits, the prohibitions in §2, don't touch out-of-scope files) **· Done when · Evidence to return · Skills to use** (absolute paths). Write each brief to `.superpowers/sdd/2026-08-07-onboarding-packaging-runyourown/task-N-brief.md` and have the subagent write its report to `task-N-report.md`.
- **Give subagents a hard budget and a decisiveness instruction.** Two previous review attempts failed: one stalled for 600 s with no output (scope too big), one died on quota. Every reviewer brief must say: *"Scope is exactly these files. Do not read the full requirements document — the criteria are inlined below. Be decisive: report your findings even if incomplete. Never stall."*
- **Execute, never infer — this binds you and every subagent.** ORCHESTRATOR §5 is the law here: *never assume — hypothesize, then validate with real factual data* (a passing test, a `curl`, a `cast`/on-chain read), never reasoning alone. A finding derived only from reading code is a **hypothesis**, and a hypothesis reported as a defect is a defect in your work. Every claim about behavior must be backed by a command you ran and its output. This repo can prove its own work — both bugs in this milestone were found by *running* things, not by reading them. Concretely: run the tests, build the binary, and drive the CLI as an end user would (§5b).
- **Assume you may be interrupted at any moment.** Append to `progress.md` after every meaningful step — dispatch, result, decision, fix, gate run. Write it so a cold agent could resume from the ledger alone. This is exactly how this handoff was possible.
- **Skills to use:** `test-driven-development` (every implementer), `systematic-debugging` (every failure), `requesting-code-review` (every review), `verification-before-completion` (before any "done"), `subagent-driven-development` (the loop), `brainstorming` → `writing-plans` (only if new design is needed). All at `/Users/liampereira/.agents/skills/<name>/SKILL.md`. Domain skills: `.claude/skills/flare-general/`, `.claude/skills/flare-ftso/`, `skills/fcc-deploy-test/`.
- **Escalate to Liam only at a genuine fork** (ORCHESTRATOR §8): product decision, trust-model change, scope change, irreversible deployment, framework wall. Library choices, function names, test structure, and code patterns are yours — decide and move.

## 4. Where the milestone actually stands

**Engine: done, validated, live on Coston2 (SIMULATED), gates G1–G4 closed.** Not in scope for change.

**Current milestone — onboarding & packaging (run-your-own), plan Tasks 0–8:**

- **Tasks 0–7: COMPLETE**, each subagent-built test-first with a green regression gate. Delivered: the `agentvault` CLI (`up`, `fund`, `policy set`, `credential mint`, `mcp-config`, `status`, `doctor`, `pause`, `unpause`, `withdraw`, `demo`, `prompts`), `scripts/agentvault-up.sh`, `scripts/agentvault-vendors.sh`, `docs/PROMPTS.md`, and a canonical `README.md` getting-started. 88 CLI tests.
- **Task 8 Phase 1 (live e2e against the existing deployed instance): PROVEN.** Live on Coston2: `credential mint` → `policy set` (on-chain epoch 16→17, enclave accepted) → `demo` (3 settlements, Vault 1.00→0.70, tx `0x6671b2d1…`, `0x3e22f8cd…`, `0x91c74d23…`, 4th payment **DECLINED agent-blind**, owner-monitor decrypt showed `failedRules=[budget-window]`, pause + withdraw→0). Plus `status`, `doctor`, `mcp-config`, `prompts`, `up --check` all live-verified. Two real bugs were found by that live run, fixed, and re-proven — the two fixes in §2.4 that you must not revert.
- **Final regression gate: GREEN** at the last run. Frozen-tree SHA byte-unchanged, protected-tree `git diff` empty, `go/tools` and `go/` all `-race` pass, Foundry 59/59. The whole milestone is additive — the only tracked-file changes are `README.md`, `README_AGENTVAULT.md`, and `go.mod`/`go.sum` (cobra).
- **Nothing is committed.** Liam holds every commit point flagged so far.

**What remains, in order:**

1. **Step A — the final whole-branch review** (your immediate task, §5). Attempt 1 stalled; attempt 2 died on quota. This is attempt 3.
2. **Step B — Phase 2: a careful, watched, clean-slate `agentvault up` fresh deploy.** Deferred by Liam's explicit decision. Gas-heavy, deploys new contracts, registers a new machine, and the enclave bring-up in `agentvault-up.sh` has **never been run unattended**. Do not start it without Liam driving.

**The Owner Dashboard (`DASH-01…19`) is OUT OF SCOPE for this session — do not plan for it, scope toward it, or raise it.** This milestone is deliberately terminal/MCP-first, and that is where the remaining effort goes. Liam will decide late whether the dashboard gets built at all. Do not treat its absence as a gap, a finding, or an incomplete requirement — a reviewer that flags "no dashboard" is out of scope and you reject it.

## 5. Your immediate task — Step A: final whole-branch review (attempt 3)

**Goal:** an independent defect-first review of everything built in Tasks 0–7, against the `ONB` acceptance criteria and the journeys, producing a triaged findings list — so Liam can commit with confidence.

**Do it as parallel, tightly scoped reviewers, not one big pass.** That is the fix for both prior failures. Suggested bundles (adjust if the code argues otherwise):

- **Bundle 1 — owner + core:** `config.go`, `output.go`, `owner.go`, `control.go` (+ their tests). Criteria: ONB-03 (fund without a dashboard), ONB-04 (policy set composes the closed schema and advances the epoch), ONB-05 (credential digest = `sha256(credential string)`), ONB-11 (pause/unpause/withdraw are chain-only and work with enclave+gateway offline), ONB-02 (errors state the fix, never a stack trace).
- **Bundle 2 — stack + health:** `health.go`, `up.go`, `main.go`, `scripts/agentvault-up.sh`, `scripts/agentvault-vendors.sh` (+ tests). Criteria: ONB-01 (one-command stack), ONB-02 (preflight names each missing prerequisite and its fix, starts nothing), ONB-09 (status never fabricates a value — unavailable is marked, not guessed), ONB-10 (doctor detects the real faults and prints the exact fix command). **Inline the §2.4 fix note in this brief** so the reviewer does not "helpfully" propose restoring `/state` or `checkEpochDrift`.
- **Bundle 3 — agent surface + docs:** `mcpconfig.go`, `demo.go`, `prompts.go` (+ tests), `docs/PROMPTS.md`, `README.md`. Criteria: ONB-06 (paste-ready registration carrying no secret beyond the Credential env slot — no relay key, reply key, or Authorization), ONB-07 (demo runs the committed arc), ONB-08 (four agent-blind prompts, one per rule, none naming a number, limit, budget, or rule name), ONB-12 (SIMULATED/testnet disclosure first), ONB-13 (README alone takes a cold reader from clone to tripping all four rules).

Each reviewer brief must state: **no edits to any file in the repository** (but see §5b — reviewers *do* run things); the exact file list; the criteria inlined (do not send them to read the 103-requirement document); the §2 prohibitions; severity buckets **Critical / Important / Minor** with a one-line justification each; and the decisiveness/no-stall instruction. Consider `/Users/liampereira/.codex/skills/.system/review-agent/SKILL.md` for the review shape.

### 5b. Every reviewer validates by executing — reading code alone is not a review

"Read-only" means **no edits to the repo**, not "don't run anything." A reviewer that only reads code produces plausible-sounding guesses. Every reviewer brief must require all four of these, and every finding must cite which one produced it:

1. **Run the tests for its bundle** — `cd go/tools && go test ./cmd/agentvault/... -race -run '<relevant>' -v`. Report the actual output, not "tests pass."
2. **Prove the load-bearing tests non-vacuous.** A green suite proves the code matches the test; it does not prove the test asserts the right thing. For the two or three tests that carry each requirement, **break the production code and confirm the test goes red.** Do this in a throwaway copy, never in the repo: `cp -R go/tools "$TMPDIR/av-mutate" && cd "$TMPDIR/av-mutate"` — mutate there, run there, delete it. If a mutation leaves the suite green, that is a **Critical** finding: the requirement is untested.
3. **Drive the CLI as an end user.** Build to temp (`cd go/tools && go build -o "$TMPDIR/agentvault" ./cmd/agentvault`) and actually run the bundle's commands, reading the output the way a developer following the README would: `--help`, `prompts`, `mcp-config --client claude|codex|cursor`, `credential mint`, `up --check`, `status`, `doctor`. Judge the real output — is the error message actionable, is the disclosure present, does the paste-ready block carry a secret it shouldn't, would a cold developer know what to do next.
4. **For docs, follow them literally.** Bundle 3 must execute the README and `docs/PROMPTS.md` command-by-command against the built binary (skipping only gas/live steps) and flag any command that does not exist, any flag that changed, and any value that contradicts the code. A previous run caught a real cross-doc bug exactly this way: `PROMPTS.md` suggested `--budget 0.40`, but the policy engine's inclusive `≤` boundary lets the 4th `$0.10` payment through, which would have broken the demo's single-cause-decline assertion.

**What reviewers may NOT execute unattended:** anything that spends gas or mutates chain state — `fund`, `policy set`, `pause`, `unpause`, `withdraw`, `demo`, and a full `agentvault up` (§2.6). Those need Liam driving. If a check genuinely requires one of them, the reviewer reports it as **"needs a live run"** with the exact command it would run, and you queue it for Liam rather than guessing the outcome. Note that most of the money path was already driven live in Task 8 Phase 1 — check the ledger before asking for a repeat.

**Before dispatching, check what's actually running** so you know how much can be validated live: `curl -sS -o /dev/null -w '%{http_code}\n' localhost:6674/info` (enclave/proxy), `:8790` (gateway), `:3402/health` (reference server). Tell each reviewer which of those are up. If the stack is down, `status`/`doctor` can still be reviewed against their stubs, but say so honestly in the report rather than reporting an unreachable stack as a defect.

**Then, as orchestrator:**

1. **Verify every finding yourself — by running it, not by reading it.** Reproduce the claimed defect with a command before you accept it. The previous orchestrator caught several reviewer errors this way, and a wrong "fix" here is worse than the finding. Reject anything that contradicts live-proven behavior, and reject any finding whose reviewer could not point to the output that produced it.
2. Fix-loop **Critical and Important only** through a fresh implementer subagent, test-first, no commit. Log Minor findings in the ledger as accepted debt.
3. Re-run the full gate after any change (§6).
4. Update `progress.md` and `docs/EXECUTION_PLAN.md`.
5. **Stop and report to Liam.** Do not roll into Step B without his ack.

## 6. The regression gate — run after any code change

Read the header of `scripts/validate-demo.sh` for the exact invocation rather than trusting this summary, then run:

```bash
./scripts/validate-demo.sh                                        # suites + SHA-256 frozen-tree baseline
git diff --stat go/pkg/x402 contracts go/internal/extension       # must be EMPTY
cd go/tools && go test ./... -race                                # all pass
cd go && go test ./... -race                                      # all pass
forge test                                                        # 59/59
```

Also confirm: no stray binaries left in the repo tree, and `git status --short` shows no new *tracked*-file modifications beyond `README.md`, `README_AGENTVAULT.md`, `go/tools/go.mod`, `go/tools/go.sum`.

## 7. How to report back to Liam

When Step A is done, give him, in plain prose and in this order:

1. **The verdict in one sentence** — is the branch ready to commit, or not.
2. **Findings that mattered** — what was real, what you fixed, what you rejected and why.
3. **Gate result** — the actual command output summary, not an assertion. Label how each material claim was established: *executed* (command + output), *test-proven* (and whether the test was checked non-vacuous), or *needs a live run* (with the exact command). Anything you could not establish that way, say so plainly.
4. **What's next and what it costs** — Step B (the watched fresh `up`) plus anything the review surfaced as worth doing, with the risk and rough time of each, so he can decide where the remaining days go. Do not propose the dashboard.
5. **The commit point** — what he should commit, and the suggested message.

Lead with the outcome. No preamble, no marketing, no unearned confidence. If something is unproven, say so and say what would prove it.
