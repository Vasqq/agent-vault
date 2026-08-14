# AgentVault Onboarding & Packaging (Run-Your-Own) — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL — use `superpowers:test-driven-development` for every task (write the failing test, watch it fail, minimal idiomatic code, watch it pass) and `superpowers:systematic-debugging` for any failure. Work task-by-task, top to bottom. Steps use `- [ ]`. This plan fixes the **files, interfaces, and acceptance tests**; you write the implementation bodies test-first, idiomatically, matching surrounding Go/CLI style. **Do NOT auto-commit** — stop at each task end, report evidence, and flag a commit point (the Owner commits).

**Goal:** Ship a thin `agentvault` Owner CLI + a one-command stack so a developer clones the repo, stands up their **own** isolated AgentVault instance, connects their **own** agent, and trips all four policy rules themselves — no dashboard, testnet + SIMULATED.

**Architecture:** A single new Go CLI (`go/tools/cmd/agentvault`) with subcommands that **compose the already-proven code and scripts** — it re-uses `go/tools/cmd/x402-demo`'s on-chain logic (mint/deposit/setPolicy/pause/withdraw), `mint-credential`, the `agentvault-gateway`/`agentvault-mcp` binaries, and the shell scripts (`x402-server.sh`, `x402-policy-setup.sh`, `x402-demo-branded.sh`). It **invents no new engine** and touches no frozen tree. The one-command `up` orchestrates the enclave (Docker + tunnel) + gateway + reference server + own-vault deploy + machine registration, mirroring Flare's own `full-setup.sh`/`use-chain.sh`/`sync-env.sh` shape. A README is the getting-started.

**Tech Stack:** Go (`go/tools` module); `spf13/cobra` (or the stdlib `flag` if the team prefers — Task 0 pins it); the existing `pkg/support`/`pkg/fccutils`; the proven drivers + scripts; Foundry/Docker/ngrok-or-cloudflared for the stack; Flare Coston2.

## Global Constraints

*(Every task implicitly includes these — copied from the journeys §7 + the `ONB` requirements.)*
- **Additive only.** No change to the Vault, policy engine, settlement path, the MCP surface, the seven actors, or the trust model. The frozen trees **`go/pkg/x402`, `contracts/`, `go/internal/extension` stay byte-unchanged** (SHA-256 gate in `scripts/validate-demo.sh`). New CLI = new files under `go/tools/cmd/agentvault`.
- **Reuse, don't reinvent.** Lift on-chain logic from `go/tools/cmd/x402-demo/main.go` (it already does mint/approve/deposit, `setPolicy`, pause, withdraw against the deployed Vault) and shell out to the proven scripts for stack bring-up. Match Flare's reference agent shape (`../fce-weather-insurance-x402-agent`: `full-setup.sh`, `use-chain.sh`, `sync-env.sh`, cloudflared-no-account, troubleshooting table).
- **Standard & familiar** to terminal + agentic-coding developers: one-command up; `mcp add` one-liner; a config file; `--json` + real `--help`; **errors that state the fix** (clig.dev), never a raw stack trace (ONB-02).
- **Run-your-own = singleton per instance.** Each command operates on *this developer's own* deployed Vault + registered machine. No multi-tenancy. Testnet USDT0; C2FLR for gas; shared indexer creds.
- **Agent-blind preserved.** Nothing the CLI emits for the agent (mcp-config, prompts) exposes the policy values, budget, counters, a Reason Code, the Credential beyond its one env slot, the Reply key, or a bearer Authorization (ONB-06/08; MCP-03/04/05).
- **Honest framing.** Every command + the README lead with the SIMULATED + testnet disclosure; no REAL-confidentiality/attestation claim (ONB-12; §14 banned claims). Keep our current vocabulary (do not rename to match competitors).
- **Canonical addresses (Coston2, this repo's deployed instance — the CLI reads these from config, never hard-codes):** Vault `0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C`, USDT0 `0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8`, X402Facilitator `0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3`, FCC diamond `0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE`. A fresh clone deploys its **own** Vault, so these are defaults/examples, not constants.
- **Known live-stack gotchas to design around:** the repo `.env` sets `CHAIN=coston2` which breaks `cast` unless run from a clean dir with `CHAIN` unset (the CLI uses go-ethereum directly, avoiding this — but `doctor` should flag it if a user is on `cast`); the enclave holds `policyEpoch` in memory (drift → every request declines → re-run policy-setup — `doctor` detects and fixes this); `x402-demo` hard-asserts exactly 3 settlements (so `demo` reuses it as-is, don't reparametrize its round count).
- **No source control by the implementer.** Flag commit points; the Owner commits.

---

### Task 0: CLI scaffold — command tree, config model, honest banner, error style

**Files:**
- Create: `go/tools/cmd/agentvault/main.go`, `go/tools/cmd/agentvault/config.go`, `go/tools/cmd/agentvault/config_test.go`, `go/tools/cmd/agentvault/output.go`, `go/tools/cmd/agentvault/output_test.go`
- Reference (read): `go/tools/cmd/x402-demo/main.go` (the flags + on-chain helpers to reuse), `docs/MCP_SERVER.md` (env names), `config/coston2/x402-demo.env` (config shape).

**Interfaces — Produces:**
```go
package main
// Instance is the developer's own run-your-own instance, loaded from/saved to
// the config file (default ~/.agentvault/instance.json or ./.agentvault.json).
type Instance struct {
    RPCURL, ProxyURL, GatewayURL, ServerURL string
    Vault, USDT0, Facilitator, ActiveMachine string // 0x… hex
    Network, Scheme, TokenName, TokenVersion string
    ChainID int64
    // Secrets are NOT stored here; keys come from env (DEPLOYMENT_PRIVATE_KEY, AGENTVAULT_RELAY_KEY).
}
func LoadInstance(path string) (Instance, error)
func (i Instance) Save(path string) error
// emit prints human text by default, or JSON when --json is set; err states the fix.
func emit(v any)              // human/JSON result
func failWith(fix string)     // ONB-02: "<problem>. Fix: <command>" to stderr, exit 1 — never a stack trace
const simulatedBanner = "SIMULATED demo on Coston2 testnet — confidentiality and hardware attestation are simulated; a compromised host could forge up to the deposited balance. The Vault checks, replay/window, pause, and Owner exit hold in both modes."
```

- [ ] **Step 1 — Pin the CLI framework.** Evaluate `spf13/cobra` vs stdlib `flag`. Add the choice to `go/tools/go.mod`. Requirement: subcommands, `--help` per command, a global `--json` flag. Record the choice in a one-line note.
- [ ] **Step 2 — Failing test: config round-trips (ONB config model).** `TestInstance_SaveLoadRoundTrip`: save an `Instance`, load it, assert equality; `TestLoadInstance_Missing` → a `failWith`-style error naming the fix (`run 'agentvault up' first`).
- [ ] **Step 3 — Failing test: honest banner + error style (ONB-02/12).** `TestBanner_Present`: the root command's help/startup contains `simulatedBanner`. `TestFailWith_StatesFix`: `failWith("Docker is not running", "start Docker Desktop")` writes a message containing both the problem and the fix to **stderr** and exits non-zero, with no "panic"/stack-trace text.
- [ ] **Step 4 — Run, verify fail.**
- [ ] **Step 5 — Implement** the command tree (`agentvault` root with `--json`, subcommand stubs for `up/fund/policy/credential/mcp-config/status/doctor/pause/withdraw/demo/prompts`), the `Instance` load/save, `emit`, `failWith`, and the banner. Stubs return "not implemented" cleanly.
- [ ] **Step 6 — Run, verify pass; `go build ./...` green; flag commit point.**

**Done when:** `agentvault --help` lists the subcommands and shows the SIMULATED banner; config round-trips; errors state the fix; the frozen trees are untouched.

---

### Task 1: Owner setup — `fund`, `policy set`, `credential mint` (ONB-03/04/05)

**Files:**
- Create: `go/tools/cmd/agentvault/owner.go`, `go/tools/cmd/agentvault/owner_test.go`
- Reference (read, reuse the logic): `go/tools/cmd/x402-demo/main.go` (mint→approve→deposit at ~:496-503; `setPolicy` build+submit at ~:520-539; `buildPolicyJSON`, `eciesEnc`), `go/tools/cmd/mint-credential/main.go` (the exact 256-bit + `sha256(credential string)` digest — reuse verbatim).

**Interfaces — Consumes:** `Instance` (Task 0). **Produces:** `agentvault fund <amount>`, `agentvault policy set --max --budget --seconds --rate --vendor…`, `agentvault credential mint`.

- [ ] **Step 1 — Failing test: fund deposits (ONB-03).** `TestFund_DepositsAndBalanceReflects`: with an injected chain client (a `funder` interface stub mirroring the driver's mint/approve/deposit calls), `fund 1000000` calls mint→approve→deposit and the reported post-balance == pre + amount. Assert no dashboard/HTTP dependency.
- [ ] **Step 2 — Failing test: credential mint (ONB-05).** `TestCredential_MintDigestMatches`: output JSON `{credential:<64 hex>, digest:0x+sha256(credential string)}`; assert digest == recompute; `TestCredential_NoChainCall`: no network client constructed (reuse `mint-credential`'s own proven test shape).
- [ ] **Step 3 — Failing test: policy set composes the closed schema (ONB-04).** `TestPolicySet_ComposesClosedSchema`: given the four rule values, the built Policy JSON validates against the §2 closed schema (all four rules present, metadata machine-populated) and is submitted via a `setPolicy`-shaped call that advances the epoch (assert the epoch arg = current+1). Reuse the driver's `buildPolicyJSON`.
- [ ] **Step 4 — Run (fail) → implement** the three subcommands, lifting the driver's on-chain helpers (do not duplicate crypto — call the same `support`/contract paths). `fund` mints+approves+deposits; `credential mint` reuses the `mint-credential` core; `policy set` composes + submits + confirms enclave acceptance (poll `ActionResult`).
- [ ] **Step 5 — Run (pass); `git diff --stat` frozen trees empty; commit point.**

**Done when:** `agentvault fund/policy set/credential mint` work against a stub chain in tests; funding needs no dashboard; the credential digest matches ENC-09; policy set advances the epoch.

---

### Task 2: `agentvault mcp-config` (ONB-06)

**Files:**
- Create: `go/tools/cmd/agentvault/mcpconfig.go`, `mcpconfig_test.go`
- Reference (read): `docs/MCP_SERVER.md` (the exact `claude mcp add` / Codex / Cursor forms + the 11 `AGENTVAULT_*` env names).

**Interfaces — Consumes:** `Instance` + the Credential (from env `AGENTVAULT_CREDENTIAL`, never stored). **Produces:** `agentvault mcp-config [--client claude|codex|cursor]` prints the ready-to-paste registration.

- [ ] **Step 1 — Failing test: exact per-client output (ONB-06).** `TestMcpConfig_ClaudeOneLiner`: output contains `claude mcp add agentvault` and every required `--env AGENTVAULT_* = <the instance value>` populated from `Instance`; `TestMcpConfig_Cursor` emits the `mcp.json` block. **`TestMcpConfig_NoExtraSecret`:** the output contains only the Credential env (a placeholder or the env-passed value), and **never** a reply-key, relay key, or any Authorization — assert those substrings are absent.
- [ ] **Step 2 — Run (fail) → implement** the three client renderers off `Instance`. Credential is referenced as an env var name, not printed as a value unless the user explicitly passed it.
- [ ] **Step 3 — Run (pass); commit point.**

**Done when:** `agentvault mcp-config --client claude|codex|cursor` prints a correct, paste-ready registration carrying no secret beyond the Credential env slot.

---

### Task 3: `status` + `doctor` (ONB-09/10, ONB-02 preflight)

**Files:**
- Create: `go/tools/cmd/agentvault/health.go`, `health_test.go`
- Reference (read): the driver's chain reads (`activeMachine()`, `paused()`, `policyEpoch()`, token `balanceOf`), `fccutils.TeeInfo`/`/state`, `[[project_prelive_epoch_gotcha]]` (the epoch-drift fault).

**Interfaces — Consumes:** `Instance`, a `health` reader interface (chain + proxy) injectable for tests. **Produces:** `agentvault status`, `agentvault doctor`.

- [ ] **Step 1 — Failing test: status non-guessing (ONB-09).** `TestStatus_ReportsAndMarksUnavailable`: with a reader returning balance/epoch/activeMachine/paused, `status` reports them; when the proxy is down, `policyLoaded`/enclave fields are marked **unavailable** (not `false`/`0`).
- [ ] **Step 2 — Failing tests: doctor detects each fault WITH a fix (ONB-10).** One test per fault, each asserting the report names the fault **and** the fix command: `TestDoctor_EnclaveUnreachable` (proxy 000 → "enclave/proxy not reachable at <url>. Fix: run 'agentvault up' / check the tunnel"); `TestDoctor_EpochDrift` (on-chain `policyEpoch` ≠ enclave `/state` epoch → "policy epoch drift. Fix: re-run 'agentvault policy set'"); `TestDoctor_Unfunded` (balance 0 → "Fix: agentvault fund <amount>"); `TestDoctor_MissingConfig`.
- [ ] **Step 3 — Run (fail) → implement** `status` (chain + proxy reads, unavailable-marking) and `doctor` (the four checks, each returning `{ok bool, problem, fix}`); exit non-zero if any check fails.
- [ ] **Step 4 — Run (pass); commit point.**

**Done when:** `status` never fabricates a value; `doctor` detects the four common faults and prints the exact fix command for each.

---

### Task 4: `pause` + `withdraw` (ONB-11)

**Files:**
- Create: `go/tools/cmd/agentvault/control.go`, `control_test.go`
- Reference (read): the driver's `pause`/`unpause`/`withdraw` sends (x402-demo beat6 ~:775-796).

**Interfaces — Consumes:** `Instance` + owner key (env). **Produces:** `agentvault pause`, `agentvault unpause`, `agentvault withdraw [amount]`.

- [ ] **Step 1 — Failing test (ONB-11).** `TestPause_SendsPauseOnly` (calls the Vault `pause`, no enclave/gateway dependency); `TestWithdraw_TransfersToOwner` (withdraw of the live balance; `+1` over balance is rejected before send); assert both work with the proxy/gateway readers absent (chain-only).
- [ ] **Step 2 — Run (fail) → implement** the three subcommands as chain-only owner sends (reuse the driver's calls).
- [ ] **Step 3 — Run (pass); commit point.**

**Done when:** pause/unpause/withdraw are chain-only and function with the enclave + gateway offline.

---

### Task 5: `agentvault up` — the one-command stack (ONB-01)

*The big integrator. It orchestrates existing, proven pieces — it must not re-implement the enclave or the settlement.*

**Files:**
- Create: `go/tools/cmd/agentvault/up.go`, `up_test.go`; `scripts/agentvault-up.sh` (the orchestration the command shells out to, composed from the existing scripts).
- Reference (read): `scripts/x402-server.sh`, `scripts/x402-policy-setup.sh`, `scripts/x402-demo-branded.sh` (server bring-up + health-wait pattern), `../fce-weather-insurance-x402-agent/scripts/full-setup.sh` + `sync-env.sh` + `use-chain.sh` (the shape to mirror), the deploy/register tooling under `go/tools/cmd/` (`deploy-contract`, `register-tee`, `register-extension`).

**Interfaces — Produces:** `agentvault up` → brings up enclave (Docker + tunnel; ngrok **or** cloudflared no-account) + gateway (`:8790`) + reference server (`:3402`), deploys+initializes the caller's **own** Vault, registers the caller's machine as `activeMachine`, writes the `Instance` config, prints a health summary. `--reuse` skips redeploy when an `Instance` already exists.

- [ ] **Step 1 — Preflight (ONB-02).** Failing test `TestUp_PreflightNamesMissing`: with Docker/key/tunnel/creds absent, `up` (dry-run mode `--check`) reports each missing prerequisite + its fix, and does not start anything.
- [ ] **Step 2 — Compose the orchestration.** Failing test `TestUp_WritesInstanceConfig`: after a stubbed successful bring-up (the shell steps mocked), `up` writes a complete `Instance` (all addresses/URLs populated) and the health summary asserts stack reachability. (The full live bring-up is exercised in Task 8 e2e, not a unit test.)
- [ ] **Step 3 — Run (fail) → implement** `agentvault-up.sh` by composing the existing scripts in order — start reference server (health-wait on `:3402/health`), start gateway, bring up the enclave + tunnel, deploy+init the Vault, register the machine, run `policy set` (fresh epoch), `sync-env`-style write the `Instance` — and have `up.go` invoke it, parse results, and write config. Mirror `full-setup.sh` idempotence.
- [ ] **Step 4 — Run unit tests (pass). Full live bring-up deferred to Task 8. Commit point.**

**Done when:** `agentvault up` (with prerequisites met) stands up the full stack + the caller's own vault/machine + config in one command, and fails fast with named fixes when a prerequisite is missing.

---

### Task 6: `demo` + resource variety + `prompts` recipes (ONB-07/08)

**Files:**
- Create: `go/tools/cmd/agentvault/demo.go`, `go/tools/cmd/agentvault/prompts.go`, `prompts_test.go`, `docs/PROMPTS.md`; extend `scripts/agentvault-up.sh` (or a `scripts/agentvault-vendors.sh`) to start a **second** unmodified reference-server instance with a different payee (the "cafe API") + a higher-priced resource, so each rule is reachable by prompt.
- Reference (read): `scripts/x402-demo-branded.sh` (the committed arc `demo` wraps), `../flare-hardhat-starter/scripts/x402/server.ts` (`PAID_RESOURCES`: `/api/premium-data` 0.10, `/api/report` 0.50; `X402_PAYEE_ADDRESS` env for a second vendor).

**Interfaces — Produces:** `agentvault demo` (runs the branded arc via the existing script), `agentvault prompts` (prints the per-rule task prompts), `docs/PROMPTS.md`.

- [ ] **Step 1 — Failing test: demo delegates to the proven arc (ONB-07).** `TestDemo_RunsBrandedArc`: `demo` invokes `x402-demo-branded.sh` (or the driver) unchanged and surfaces its 3-settle+decline outcome. (Do not reparametrize the driver's asserted round count.)
- [ ] **Step 2 — Failing test: prompt recipes are agent-blind and one-per-rule (ONB-08).** `TestPrompts_OnePerRuleBlind`: `prompts` output has one task prompt per rule (max-per-payment, budget, allowlist, rate); **each prompt names only a task/URL and never a number, limit, budget, or rule name** — assert the forbidden substrings (`0.`, `budget`, `limit`, `cap`, `allowlist`, `rate`, `rule`) are absent from every prompt. Assert each targets the resource/vendor that trips its rule (the expensive resource for max-per-payment, the second vendor for allowlist, repeated calls for budget/rate).
- [ ] **Step 3 — Run (fail) → implement** `demo` (thin wrapper), `prompts` + `docs/PROMPTS.md` (the four blind task prompts, each pointing at the right endpoint), and the second-vendor/higher-price wiring in the stack scripts (reference server, unmodified, env-configured for a second payee).
- [ ] **Step 4 — Run (pass); commit point.**

**Done when:** `agentvault demo` runs the committed arc; `agentvault prompts` gives four agent-blind task prompts, one per rule, each reaching its rule via the instance's resource variety.

---

### Task 7: README getting-started (ONB-13/12)

**Files:**
- Create/replace: `README.md` (the single canonical getting-started); retire/redirect the stale `README_AGENTVAULT.md`.
- Reference (read): `docs/MCP_SERVER.md` (fold its good structure in), `../fce-weather-insurance-x402-agent/README.md` (prereqs + troubleshooting-table shape).

- [ ] **Step 1 — Write the golden path**: SIMULATED/testnet disclosure first (ONB-12) → prerequisites (Docker, funded Coston2 key + [faucet](https://faucet.flare.network/coston2), tunnel, shared indexer creds) → `agentvault up` → `fund` → `policy set` → `credential mint` → `mcp-config` (the `mcp add` one-liner) → `demo` → the four `prompts` to trip each rule → `status`/`doctor`/`pause`/`withdraw`. One copy-paste block per step.
- [ ] **Step 2 — Troubleshooting table** (clig.dev/Flare shape): the `CHAIN=coston2` cast gotcha, epoch drift, unfunded vault, tunnel change — each with the `agentvault doctor`/fix command.
- [ ] **Step 3 — Explain the edges in plain words**: agent-blind ("your agent can't see or reason about your limits") and decentralized FCC ("enforced in a Flare confidential-compute machine, not our servers"). Keep current vocabulary.
- [ ] **Step 4 — Verify** every command against the built CLI. Commit point.

**Done when:** a reader can follow only the README from clone → own instance → first payment → tripping all four rules, disclosure-first.

---

### Task 8: End-to-end cold run + regression gate (Definition of Done)

**Files:**
- Create: `scripts/agentvault-e2e.sh` (drives the README path on a fresh instance).

- [ ] **Step 1 — Cold run**: from a clean state, follow **only** the README: `agentvault up` → `fund`/`policy set`/`credential mint` → `mcp-config` → connect a real MCP client → `demo` (3 PAID + budget decline) → run each of the four `prompts` and confirm each trips its rule (the agent sees only `DECLINED`; the Owner sees which rule via the enclave result). Record the time-to-first-paid-call.
- [ ] **Step 2 — Agent-blind check**: confirm the agent transcript across all runs carries no policy value, Reason Code, Credential, reply key, or Authorization.
- [ ] **Step 3 — Regression gate**: `scripts/validate-demo.sh` SUITES + SHA-256 baseline green; `go test ./... -race` both modules green; Foundry green; `git diff --stat go/pkg/x402 contracts go/internal/extension` empty.
- [ ] **Step 4 — Record evidence** in `docs/EXECUTION_PLAN.md` (commands, timings, tx hashes, gate result). Commit point.

**Done when:** a developer, cold, following only the README, stands up their own instance and trips all four policy failures themselves — with the regression gate green and the frozen trees byte-unchanged.

---

## Self-Review (against the §7 journeys + ONB requirements)

**Coverage:** ONB-01 → Task 5 (`up`); ONB-02 → Tasks 0/3/5 (fail-fast + fixes); ONB-03/04/05 → Task 1; ONB-06 → Task 2; ONB-07 → Task 6; ONB-08 → Task 6 (blind prompts + resource variety); ONB-09/10 → Task 3; ONB-11 → Task 4; ONB-12 → Tasks 0/7 (banner + README); ONB-13 → Task 7 (README). Journeys O0→7.1 (Task 5), O1→7.2 (Task 1), O2→7.3 (Task 2), O3a→7.4 (Task 6 demo), O3b→7.5 (Task 6 prompts), O4→7.6 (Tasks 3/4), O5→7.7 (Tasks 0/7). DoD → Task 8.

**Placeholder scan:** no TBD/TODO; each task names its files, the reuse source, and concrete acceptance tests. The CLI framework and the exact second-vendor wiring are the two decisions pinned inside their tasks (0 and 6), not deferred.

**Type consistency:** `Instance` (Task 0) is consumed unchanged by Tasks 1–6; `failWith`/`emit`/`simulatedBanner` (Task 0) are used across all tasks; the reused driver helpers are called, not redefined.

**Frozen-tree safety:** every task is new files under `go/tools/cmd/agentvault` + scripts + README + `docs/PROMPTS.md`; `go/pkg/x402`, `contracts/`, `go/internal/extension` are never edited.
