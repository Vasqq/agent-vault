# AgentVault MCP Agent Surface — Implementation Plan

> **For the implementer:** REQUIRED SUB-SKILL — use `superpowers:test-driven-development` for every task (write the failing test, see it fail, minimal code, see it pass), and `superpowers:systematic-debugging` for any failure. Work task-by-task, top to bottom. Steps use `- [ ]`. This plan fixes the **files, interfaces, and acceptance tests**; you write the implementation bodies test-first, idiomatically, matching surrounding Go style.

**Goal:** Ship a thin Go/stdio MCP server so a real terminal agent (Claude Code / Codex) pays standard x402 endpoints under the Owner's private FCC policy — holding no key — closing the "no agent can connect" gap.

**Architecture:** A new `go/cmd/agentvault-mcp` server exposes four agent-safe MCP tools over a new `go/pkg/agentpay` orchestration package. `agentpay` performs the end-to-end x402 flow (build/encrypt request → Gateway relay `Vault.requestPayment` + poll `/action/result` → decrypt/verify → resource retry → status), calling the **unchanged** `go/pkg/x402` crypto core. The existing drivers, the Vault, the policy engine, and the settlement path are untouched.

**Tech Stack:** Go; a Go MCP SDK (pinned in Task 0); `go/pkg/x402` (existing crypto core); go-ethereum types; Flare Coston2 (USDT0, reference x402 server + `X402Facilitator`, unmodified).

## Global Constraints

*(Every task implicitly includes these — copied from the spec.)*
- **Additive only.** No change to the Vault, policy engine, settlement path, seven actors, or trust model. The protected trees **`go/pkg/x402`, `contracts/`, `go/internal/extension` stay byte-unchanged** (SHA-256 gate in `scripts/validate-demo.sh`). New orchestration is **new files**.
- **Module placement (confirmed by Task 0 finding).** All new code lives in the **`go/tools` module**: `go/tools/pkg/agentpay`, `go/tools/cmd/agentvault-{mcp,gateway,mint-credential}`. Reason: the core `sign-extension` module cannot import `tools/pkg/{support,fccutils}` (which the Gateway needs to sign `requestPayment` + poll `ActionResult`) without a module import cycle, and it would drag the MCP SDK into the lean crypto core. Task file paths written as `go/pkg/…` / `go/cmd/…` below map to their `go/tools/…` equivalents. Protected trees still byte-unchanged.
- **The one existing-requirement edit** is the SDK-06 clause in `docs/REQUIREMENTS.md` text (Task 7) — not the code tree.
- **Agent-blind (trust boundary).** The agent ever sees only: a single Agent Status enum, the paid resource body + public tx hash on `PAID`, and `vault_info`'s `{paused, balance, policyLoaded?}`. It **never** sees the four rules, remaining budget, counters, any Reason Code, the Credential, the Reply private key, or a bearer Authorization — including via logs, errors, or tool schemas.
- **No custom Vendor.** Pay Flare's **unmodified** reference x402 server; no bespoke Vendor or settlement scheme.
- **The on-chain relay is a separate, Owner-run Gateway** (a locked actor) holding a **gas-only** key (`AGENTVAULT_RELAY_KEY`, zero spend discretion): it submits `Vault.requestPayment` + polls the result. The MCP server and `agentpay` hold **no key** and construct **no chain transaction** — they POST the encrypted request to `GatewayURL`. Keys and transactions stay **off the agent runtime** (the North Star promise; what Coinbase/PayBox do).
- **Standard mechanics only** (x402 `exact` + EIP-3009 + EIP-1271/EIP-712 + MCP). Invent no mechanic.
- **Vocabulary:** Coinbase "session cap / per-tx limit / allowlist" language stays in pitch + Owner docs, **never** in agent-facing tool descriptions.
- **Never assume — validate with real data** (a passing test, a `curl`, a `cast`/on-chain read); never present an unchecked hypothesis as fact.
- **Do NOT auto-commit.** At each task end, stop, report evidence (command + output + tx hashes/addresses), and **flag a commit point** — the Owner controls all commits.
- **Canonical fixture** everywhere for e2e: deposit 1.00, price 0.12, `maxPerPayment` 0.15, budget window 0.40, rate ≥ 4 → first three settle, fourth declines on budget-window only.
- **Known live-stack gotcha (from prior runs):** the enclave holds `policyEpoch` in memory; if it drifts from on-chain (a re-run or an enclave restart), **every round declines with "got 0 settlements."** That is *not* a code bug — re-run `scripts/x402-policy-setup.sh` to re-align the epoch before re-testing. Applies to any task driving the live stack (Tasks 0 and 6).

---

### Task 0: Validate-first spike — pin the MCP library + measure real latency

*Hypothesize → prove, before building. No production code lands here; this de-risks Tasks 1–3.*

**Files:**
- Create (throwaway, deleted at task end): `go/tools/cmd/mcp-spike/main.go`
- Produce: a short findings note appended to `docs/EXECUTION_PLAN.md`.

- [ ] **Step 1 — Choose + wire a Go MCP SDK.** Evaluate `github.com/modelcontextprotocol/go-sdk` (official) vs `github.com/mark3labs/mcp-go`. Add the chosen one to `go.mod`. Requirement: stdio transport **and** progress-notification support.
- [ ] **Step 2 — Prove it connects to both target clients.** Build a throwaway server exposing one `ping` tool that returns `"pong"`. Register it in Claude Code (`claude mcp add mcp-spike -- go run ./go/tools/cmd/mcp-spike`) and Codex (`codex mcp add …`). Verify `claude mcp list` shows it connected and the tool is callable from each.
  - Expected: `pong` returned in both clients. Record exact commands.
- [ ] **Step 3 — Prove progress notifications reset the client timeout.** Add a `slow` tool that sleeps 90 s while emitting a progress notification every 10 s. Call it from Claude Code and Codex.
  - Expected: completes without a tool-timeout (the default is ~60 s; progress must extend it). If a client still times out (see claude-code #58687), record the real ceiling — that is the hard budget.
- [ ] **Step 4 — Measure a real Coston2 payment round-trip.** Run the existing driver end-to-end against the live stack (`go/tools/cmd/x402-http-agent`), timing one full `discover → requestPayment → enclave result → settle` round with `time`/log timestamps.
  - Expected: a concrete millisecond figure. This sets `EnclavePollTimeout` and the documented client timeout in Task 3.
- [ ] **Step 5 — Record findings + delete the spike.** Append to `docs/EXECUTION_PLAN.md`: chosen library + version, both-client connection evidence, the progress-notification result + measured client ceiling, and the measured round-trip latency. Delete `go/tools/cmd/mcp-spike`. Flag commit point.

**Done when:** the MCP library is pinned in `go.mod` with real evidence it does stdio + progress notifications in Claude Code and Codex, and the Coston2 round-trip latency is a measured number (not an assumption).

---

### Task 1: `go/pkg/agentpay` — the x402 orchestration (new code, over unchanged `x402`)

**Files:**
- Create: `go/pkg/agentpay/agentpay.go`, `go/pkg/agentpay/agentpay_test.go`
- Reference (read, do not modify): `go/tools/cmd/x402-http-agent/main.go:198-318,347` (the inline orchestration to re-author as a package), `go/pkg/x402/client.go` (crypto core to call).

**Interfaces — Produces:**
```go
package agentpay

type Config struct {
    Credential string          // bearer secret; presented only inside encRequest
    Vault      common.Address
    ProxyURL, GatewayURL, RPCURL string
    Scheme, Network string
    Asset      common.Address
    EnclavePollTimeout time.Duration // from Task 0 measurement
}

type PayResult struct {
    Status x402.Status // PAID | DECLINED | UNSUPPORTED_TERMS | VAULT_PAUSED | ENCLAVE_UNAVAILABLE | SETTLEMENT_FAILED
    TxHash string       // set on PAID
    Body   []byte       // Vendor's 200 body, set on PAID (SDK-06)
}

type VaultInfo struct {
    Paused       bool
    Balance      *big.Int
    PolicyLoaded *bool   // nil = unavailable (proxy /state down); never guessed
}

func New(cfg Config) (*Client, error)
func (c *Client) Discover(ctx context.Context, target string) (x402.PaymentTerms, error) // target = resource URL or raw 402 body; wraps x402.ErrUnsupportedTerms
func (c *Client) Pay(ctx context.Context, resource string, terms x402.PaymentTerms, onProgress func(stage string)) PayResult // synchronous; onProgress("submitted"|"mined"|"enclave-result"|"settling"|"settled")
func (c *Client) VaultInfo(ctx context.Context) (VaultInfo, error)
```

- [ ] **Step 1 — Failing test: `Discover` selects matching terms.** Test `TestDiscover_SelectsConfiguredTerms`: stub a 402 body with an `accepts` entry matching `cfg.(Scheme,Network,Asset)`; assert `Discover` returns those terms. Add `TestDiscover_UnsupportedTerms`: non-matching entry → `errors.Is(err, x402.ErrUnsupportedTerms)` and **no** Gateway/RPC call made (assert via a nil/failing transport).
- [ ] **Step 2 — Run, verify fail.** `go test ./go/pkg/agentpay/ -run TestDiscover -v` → FAIL (undefined).
- [ ] **Step 3 — Implement `Discover`** by lifting the parse/select logic from the driver, calling `x402.SelectTerms`. No funds move.
- [ ] **Step 4 — Run, verify pass.**
- [ ] **Step 5 — Failing tests: `Pay` happy path + declines.** With mocked Gateway (returns a Reply-Key ciphertext built via `x402` test helpers) and a stub Vendor returning 200+body: `TestPay_PAID` asserts `Status==PAID`, `Body` non-empty, `TxHash` set, and `onProgress` was called with the ordered stages. `TestPay_Declined` (enclave uniform decline) → `Status==DECLINED`, empty Body. `TestPay_Paused` (Vault paused → requestPayment reverts) → `VAULT_PAUSED`. `TestPay_EnclaveTimeout` (poll exceeds `EnclavePollTimeout`) → `ENCLAVE_UNAVAILABLE`. `TestPay_FrontRun` (consumed nonce on first settle) → exactly one retry then result.
- [ ] **Step 6 — Run, verify fail.**
- [ ] **Step 7 — Implement `Pay`** (SDK-08 `/info` verify → SDK-02 build+encrypt → **POST the encrypted request to `GatewayURL` and poll the returned result** → SDK-04 decrypt/verify via `x402.DecryptReply`/`VerifyAndBuild` → X-PAYMENT retry → SDK-06 body/txHash → SDK-07 retry-once), re-authored from the driver. `agentpay` **constructs no chain transaction and holds no gas key** — the Gateway (Task 1b) performs the on-chain `requestPayment` relay. Call `onProgress` at each stage. **Never log the Credential, Reply key, or Authorization.**
- [ ] **Step 8 — Implement + test `VaultInfo`:** `TestVaultInfo_ProxyDown` → `PolicyLoaded==nil`; paused/balance from RPC.
- [ ] **Step 9 — Run full package tests; confirm `go/pkg/x402` untouched** (`git diff --stat go/pkg/x402` empty). Flag commit point.

**Done when:** `go test ./go/pkg/agentpay/` green; `go/pkg/x402` byte-unchanged.

---

### Task 1b: `agentvault-gateway` — the Owner-run relay (gas-only, zero spend discretion)

*The distinct Gateway actor. Keeps the gas key and the on-chain transaction OFF the agent runtime, so the MCP server can literally hold no key (MCP-02). Build alongside Task 1.*

**Files:**
- Create: `go/cmd/agentvault-gateway/main.go`, `go/cmd/agentvault-gateway/main_test.go`
- Reference (read): `go/tools/cmd/x402-http-agent/main.go` (the inline `requestPayment` + poll logic to re-author as a service).

**Interfaces — Produces:** a small HTTP relay. `POST /relay` with `{encReq, ...public correlation}` → submits `Vault.requestPayment(encReq)` (gas + instruction fee, signed by `AGENTVAULT_RELAY_KEY`), records `instructionId`, polls `/action/result`, returns `{resultCiphertext, instructionId}` (or a uniform decline / `VAULT_PAUSED`). **Consumes (env):** `AGENTVAULT_RELAY_KEY` (gas-only EOA), Vault addr, RPC URL, proxy URL. **This is the endpoint `agentpay.Config.GatewayURL` points at (Task 1).**

- [ ] **Step 1 — Failing test: relay submits `requestPayment` + polls.** `TestRelay_SubmitsAndPolls`: with a stub Vault + proxy, `POST /relay` sends a `requestPayment` carrying the opaque `encReq` and returns the polled result ciphertext.
- [ ] **Step 2 — Failing test: gas-only, zero spend discretion.** `TestRelay_HoldsNoPaymentKey`: the service constructs **no** EIP-3009 authorization and **no** token transfer; it cannot move Vault funds (only relays). Assert the relay key is used solely to sign `requestPayment`.
- [ ] **Step 3 — Failing test: paused → `VAULT_PAUSED`.** `TestRelay_PausedReverts`: paused Vault → `requestPayment` reverts → relay returns `VAULT_PAUSED`.
- [ ] **Step 4 — Run (fail) → implement** (re-author the driver's relay as an HTTP service; the relay key signs only `requestPayment`) → run (pass).
- [ ] **Step 5 — Commit point.**

**Done when:** `agentvault-gateway` relays ciphertext via `Vault.requestPayment` with a gas-only key, holds no payment-signing key, surfaces pause — with green tests.

---

### Task 2: MCP server scaffold + `vault_info` + `discover_payment_terms`

**Files:**
- Create: `go/cmd/agentvault-mcp/main.go`, `go/cmd/agentvault-mcp/tools.go`, `go/cmd/agentvault-mcp/tools_test.go`
- Reference: `../fce-weather-insurance-x402-agent/frontend/mcp-server/{server,tools}.ts` (tool-registration *shape* only — do not copy its custodial model).

**Interfaces — Consumes:** `agentpay.New/Config/Discover/VaultInfo` (Task 1). **Produces:** a runnable stdio MCP server reading config from env (`AGENTVAULT_CREDENTIAL`, `AGENTVAULT_VAULT`, `AGENTVAULT_PROXY_URL`, `AGENTVAULT_GATEWAY_URL`, `AGENTVAULT_RPC_URL`, `AGENTVAULT_SCHEME/NETWORK/ASSET`).

- [ ] **Step 1 — Failing test: tool allowlist (MCP-01).** `TestTools_AllowlistExact`: register tools, assert the exposed set is exactly `{discover_payment_terms, request_payment, payment_status, vault_info}` and contains no init/deposit/policy/rotate/pause/withdraw tool.
- [ ] **Step 2 — Run, verify fail.**
- [ ] **Step 3 — Implement the server scaffold** (stdio transport via the Task-0 library; parse env config into `agentpay.Config`; register the four tool names). Print the SIMULATED disclosure to stderr on startup (DM-02).
- [ ] **Step 4 — Run, verify pass.**
- [ ] **Step 5 — Failing test: `vault_info` non-sensitive only (MCP-04).** `TestVaultInfo_NonSensitive`: given an `agentpay.VaultInfo`, the tool returns only `{paused, balance, policyLoaded?}`; assert the serialized result contains no rule/budget/counter/reason field. `TestVaultInfo_Unavailable`: `PolicyLoaded==nil` → field omitted/marked unavailable, never `false`-guessed.
- [ ] **Step 6 → 8 — fail → implement `vault_info` + `discover_payment_terms` (delegating to `agentpay`) → pass.** `discover_payment_terms` returns parsed terms or `UNSUPPORTED_TERMS`; agent-facing description says only that the resource is *paid* and the tool reports its terms — **no** caps vocabulary.
- [ ] **Step 9 — Commit point.**

**Done when:** the server builds, connects over stdio (manual `claude mcp add` smoke check), and `vault_info` + `discover_payment_terms` pass component tests including the non-sensitive boundary.

---

### Task 3: `request_payment` (sync + progress + attempt_id) + `payment_status`

**Files:**
- Modify: `go/cmd/agentvault-mcp/tools.go` (+ `tools_test.go`)
- Create: `go/cmd/agentvault-mcp/attemptlog.go` (+ test)

**Interfaces — Produces:** `type AttemptLog` — a mutex-guarded in-memory `map[string]agentpay.PayResult`; `func (l *AttemptLog) Put(id string, r PayResult)`, `func (l *AttemptLog) Get(id string) (PayResult, bool)`. `request_payment` returns `{status, attempt_id, txHash?, resourceBody?}`; `payment_status(attempt_id)` returns the stored result.

- [ ] **Step 1 — Failing test: one status, no reason code (MCP-05).** `TestRequestPayment_SingleStatus`: for each `agentpay.PayResult` status, the tool returns exactly one status; a declined result returns `DECLINED` with **no** reason field; a paused result returns `VAULT_PAUSED`. Assert no Reason Code appears anywhere in the response.
- [ ] **Step 2 — Failing test: body + txHash on PAID (MCP-06).** `TestRequestPayment_PaidReturnsBody`: PAID result → response includes the resource body and tx hash.
- [ ] **Step 3 — Failing test: progress + attempt_id + reconciliation.** `TestRequestPayment_EmitsProgress` (progress notifications fire during `Pay`); `TestRequestPayment_ReturnsAttemptID`; `TestPaymentStatus_Reconciles`: after a `request_payment`, `payment_status(attempt_id)` returns the same terminal result from the log.
- [ ] **Step 4 — Run, verify all fail.**
- [ ] **Step 5 — Implement** `request_payment`: generate `attempt_id`; call `agentpay.Pay(..., onProgress=emitMCPProgress)`; store the result in `AttemptLog`; return `{status, attempt_id, +body/txHash on PAID}`. Set the enclave-poll timeout from Task 0; document the required MCP client timeout in Task 5. Implement `payment_status` as an `AttemptLog` lookup. **Credential never enters a tool arg, result, or log.**
- [ ] **Step 6 — Run, verify pass.**
- [ ] **Step 7 — Failing test: credential confinement (MCP-03).** `TestNoCredentialLeak`: run a full `request_payment` with a sentinel Credential; assert the sentinel appears in **no** tool result and **no** captured log/stderr line.
- [ ] **Step 8 — Run, verify pass; commit point.**

**Done when:** all four tools pass component tests; MCP-03/04/05/06 each have a green test; a sentinel-credential leak test passes.

---

### Task 4: `mint-credential` helper

**Files:**
- Create: `go/tools/cmd/mint-credential/main.go`, `main_test.go`

- [ ] **Step 1 — Failing test.** `TestMint_DigestMatches`: output is JSON `{credential: <64 hex chars>, digest: "0x"+hex(sha256(credentialBytes))}`; assert digest == recomputed SHA-256; assert credential is 32 bytes of entropy.
- [ ] **Step 2 — Failing test: no chain side effects.** `TestMint_NoChainCalls`: the tool makes no RPC/`SET_POLICY` call (no network client constructed). *(Guards the epoch-drift trap: the helper emits only the secret+digest; the digest is fed into the one-time `x402-policy-setup.sh` run separately.)*
- [ ] **Step 3 → 5 — fail → implement (crypto/rand 32 bytes; sha256; print JSON) → pass → commit point.**

**Done when:** `mint-credential` emits a valid secret+digest and provably issues no on-chain call.

---

### Task 5: Install docs + onboarding

**Files:**
- Create: `docs/MCP_SERVER.md`

- [ ] **Step 1 — Write install one-liners** for Claude Code (`claude mcp add agentvault --env AGENTVAULT_CREDENTIAL=… --env AGENTVAULT_VAULT=0x… -- agentvault-mcp`), Codex (`codex mcp add …` / `[mcp_servers.agentvault]` block), and Cursor (`~/.cursor/mcp.json` command+env block). Use the **measured** client-timeout guidance from Task 0 (document `MCP_TIMEOUT`/equivalent if the round-trip needs it).
- [ ] **Step 2 — Write the onboarding sequence** (stages 0–5 from the spec): funds → enclave running → init+fund vault + policy + `mint-credential` → `mcp add` → use. State plainly that vault setup is terminal scripts today (Dashboard later) and the agent never funds/sets up.
- [ ] **Step 3 — Verify the commands** against the built binary (`claude mcp add …` then `claude mcp list` shows connected). Commit point.

**Done when:** a reader can copy the commands and connect the server to Claude Code and Codex.

---

### Task 6: End-to-end on Coston2 + regression gate

**Files:**
- Create: `scripts/mcp-e2e.sh` (drives an MCP client / MCP inspector against the running stack)

- [ ] **Step 1 — Stage the fixture** on the live Coston2 stack: Vault funded 1.00 USDT0, policy live (`maxPerPayment` 0.15, budget 0.40, demo Vendor allowlisted, rate ≥ 4), Credential minted + wired.
- [ ] **Step 2 — Drive the canonical run** through the MCP server: three `request_payment` calls to the reference server's paid resource settle (`PAID` + real tx hash + body); the **fourth declines** (`DECLINED`) on the budget-window rule only.
  - Expected evidence: 3 settlement tx hashes (real, on Coston2 explorer), Vault balance 1.00 → 0.64, the 4th produces no settlement and the agent sees only `DECLINED`.
- [ ] **Step 3 — Prove the boundary live:** confirm the agent transcript/logs never contain the Credential, a Reason Code, or any policy value.
- [ ] **Step 4 — Regression gate:** run `scripts/validate-demo.sh` (Foundry + `go test ./...` both modules + SHA-256 of protected trees) → all green; `git diff --stat go/pkg/x402 contracts go/internal/extension` empty.
- [ ] **Step 5 — Record evidence** in `docs/EXECUTION_PLAN.md` (commands, tx hashes, balances, gate result). Commit point.

**Done when:** the canonical 3-settle + 4th-decline runs **through a real MCP client** on Coston2 with tx evidence, and the full regression gate is green.

---

### Task 7: Doc-sync — REQUIREMENTS + ARCHITECTURE

**Files:**
- Modify: `docs/REQUIREMENTS.md`, `docs/ARCHITECTURE.md`

- [ ] **Step 1 — SDK-06 clause:** append to SDK-06 "…and the Vendor's 200 response body." (text only).
- [ ] **Step 2 — Fold in MCP-01…06** as the additive block (from the spec §6), classified OWNED, with traces.
- [ ] **Step 3 — Sync `ARCHITECTURE.md` §8.1** to MCP-01…06 (add MCP-06; note `request_payment` is synchronous + `payment_status` reconciliation + the in-memory attempt log). Update the §4 vocabulary note to "Owner/pitch only."
- [ ] **Step 4 — Confirm counts** (requirement family totals reflect +6 MCP, one SDK-06 clause). Commit point.

**Done when:** REQUIREMENTS + ARCHITECTURE reflect the shipped surface; no other requirement changed.

---

## Self-Review (against the spec)

**Spec coverage:** MCP-01 → Task 2 (allowlist test); MCP-02 → Tasks 1–3 (tools over `agentpay`); MCP-03 → Task 3 (credential-leak test); MCP-04 → Task 2 (`vault_info` non-sensitive); MCP-05 → Task 3 (single status); MCP-06 → Task 3 (body+txHash) + Task 7 (SDK-06 text); latency/timeout (§13) → Task 0 (measured) + Task 3 (applied); mint-helper/no-SET_POLICY (§12) → Task 4; regression gate (§11) → Task 6; install (§7 J0) → Task 5; vocabulary placement (§10) → Tasks 2/7; e2e canonical fixture → Task 6. All spec sections map to a task.

**Placeholder scan:** no TBD/TODO; open questions from spec §13 are resolved as concrete Task 0 steps (measure/pin), not deferred.

**Type consistency:** `agentpay.Config/PayResult/VaultInfo` and `Discover/Pay/VaultInfo` signatures defined in Task 1 are consumed unchanged in Tasks 2–3; `AttemptLog.Put/Get` defined and used in Task 3; env var names identical across Tasks 2, 3, 5.
