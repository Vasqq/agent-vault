# AgentVault Run-Your-Own Owner Terminal Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `subagent-driven-development` (recommended) or `executing-plans` to implement this plan task-by-task. Use `test-driven-development` for every product slice and `systematic-debugging` before changing code in response to any unexpected failure. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make a connected Codex or Claude Code payment decline show flat `DECLINED` plus a public `attempt_id` to the Agent while the Owner monitor shows that same ID and verified/decrypted `failedRuleIds` for the same attempt.

**Architecture:** MCP's existing random attempt ID travels as public operational metadata through `agentpay` to a Gateway-owned, file-per-attempt ciphertext journal. The persistent Owner monitor reads that bounded journal, verifies the native FCC envelope, signed instruction ID, and current active machine in that order, and only then derives/decrypts Owner policy decision detail. Owner, Gateway, Vendor, proxy, MCP, Codex, and Claude receive explicit least-secret process environments; the boundary is honest process hygiene, not a same-user sandbox.

**Tech Stack:** Go 1.25.1, Cobra, go-ethereum, Flare `tee-node` native `ActionResponse`, ECIES, MCP Go SDK, shell orchestration, Foundry, Coston2 chain ID 114.

**Approved design:** `docs/superpowers/specs/2026-08-12-owner-terminal-run-your-own-design.md`

## Global Constraints

- The judge path is decline-first: Agent `DECLINED` + `attempt_id`; Owner same `attempt_id` + verified/decrypted `failedRuleIds`.
- `agentvault up` remains finite and ends with `Next: agentvault monitor`.
- Codex and Claude Code launchers are both required. Cursor remains supported only by the pre-existing `mcp-config` command and is deferred from `agent start`.
- Agent-visible MCP output stays closed. Preserve the existing PAID shape and the flat DECLINED shape.
- The journal contains signed envelopes/ciphertext, never a plaintext Owner detail, Owner key, Credential, reply private key, bearer Authorization, or infrastructure key.
- `attempt_id` to `instructionId` is operational metadata, never a cryptographic or spending claim.
- Current-machine verification is the MVP rule. A historical-machine result is `UNVERIFIED` and is not decrypted.
- Full PAID receipt/log verification is optional, last, and the first slice cut if it threatens the decline judge path.
- Do not edit `go/pkg/x402`, `contracts/`, or `go/internal/extension`. If primary evidence proves one is required, stop and give Liam one concrete exception proposal before editing.
- Preserve the working `agentvault demo` path.
- Every product task starts with failing focused tests, implements only enough to pass, then runs the complete hard Regression Gate before the next task starts.
- Do not deploy or mutate Coston2 until the live-acceptance task explicitly calls for it and Liam is present for credentialed/on-chain steps.
- Do not begin Task 1 until Liam has approved this plan and Task 0 has recorded a green baseline.

---

## Regression Gate

This hard gate is non-negotiable because AgentVault's current payment, decline, contract, and packaging paths are green. `validate-demo.sh` is a separate retained-live-evidence diagnostic: it is recorded, but stale `demo-out` epoch drift does not block Owner-terminal implementation when the hard gate is green.

### Baseline commands

Run from the repository root before Task 1:

```bash
git rev-parse HEAD
git status --short
(cd go && go test ./... -race -count=1)
(cd go/tools && go test ./... -race -count=1)
forge test
./scripts/test-checkpoint1-packaging.sh
protected_now="$(mktemp)"
find go/pkg/x402 contracts go/internal/extension -type f \( -name '*.go' -o -name '*.sol' \) -print0 \
  | sort -z \
  | xargs -0 env LC_ALL=C LANG=C shasum -a 256 > "$protected_now"
diff <(grep '^[0-9a-f]' scripts/demo-baseline.sha256) "$protected_now"
git diff --exit-code -- go/pkg/x402 contracts go/internal/extension
rm -f "$protected_now"
```

Expected:

- both race-enabled Go module suites exit 0;
- Foundry exits 0 with zero failed tests;
- packaging checkpoint exits 0;
- both protected-tree comparisons produce no diff;
- `git status --short` is recorded so pre-existing user work is distinguishable from this feature.

Immediately append a dated **Execution Baseline** subsection to this plan containing: HEAD, pre-existing status, every hard-gate command, exit code, terse pass summary, and the protected-tree digest result. Copy the same evidence into `docs/EXECUTION_PLAN.md` only in Task 8. If any hard-gate command is red, stop and report it to Liam; do not fix forward into Owner-terminal work.

Run `./scripts/validate-demo.sh` separately at Task 0 and record its result verbatim as a diagnostic. Do not reinterpret a red diagnostic as green. A failure caused solely by retained `demo-out` evidence naming an older policy epoch than the current live Vault is recorded as `BLOCKED BY STALE DEMO-OUT / LIVE EPOCH DRIFT` and does not fail the hard gate. Do not refresh the branded demo or otherwise mutate Coston2 to clear that diagnostic. Any other validation failure must be reported to Liam before implementation continues.

### After every implementation task

After Tasks 1 through 8, and after the PAID follow-on if it is separately approved and executed, re-run the entire hard-gate command block above. A task is not complete and the next task must not start until every hard-gate command is green. Record each result under that task's execution notes in this plan. `validate-demo.sh` need not be rerun after each slice. If a hard-gate regression appears, use `systematic-debugging`, correct only the current slice, and rerun both focused tests and the full hard gate.

### Atomic wire cutover

`attemptId` becoming required on Gateway `POST /relay` is a deliberate incompatibility with today's `{"encReq": ...}` request. Task 3 changes all three participants—MCP, `agentpay`, and Gateway—in one slice and one commit. Do not commit, deploy, or hand off an intermediate state. The standalone journal in Task 2 must not change `/relay`.

### Frozen-spine stop rule

Before and after every task, confirm `git diff --exit-code -- go/pkg/x402 contracts go/internal/extension`. If a focused test suggests a frozen-tree change, preserve the failure and stop. Escalate one smallest exception proposal to Liam; do not edit the tree.

---

## File and interface map

### New files

- `go/tools/pkg/fccutils/envelope.go`: native FCC result verification shared by monitor and policy set.
- `go/tools/pkg/fccutils/envelope_test.go`: signed-field, wrong-chain, wrong-ID, and wrong-machine tests.
- `go/tools/pkg/ownerjournal/journal.go`: version-1 record, validation, atomic persistence, retention, restart, and idempotency.
- `go/tools/pkg/ownerjournal/journal_test.go`: filesystem, concurrency, corruption, and retention tests.
- `go/tools/cmd/agentvault/monitor.go`: persistent line-oriented Owner monitor and verification-before-decryption.
- `go/tools/cmd/agentvault/monitor_test.go`: monitor output, state, rotation, and no-decrypt-on-failure tests.
- `go/tools/cmd/agentvault/secretinput.go`: hidden Owner/Credential input, mutable-buffer clearing, and private-key parsing.
- `go/tools/cmd/agentvault/secretinput_test.go`: no-environment fallback and buffer-clearing tests.
- `go/tools/cmd/agentvault/servicesecrets.go`: `~/.agentvault/service-secrets.json`, distinct EOAs, and funding seam.
- `go/tools/cmd/agentvault/servicesecrets_test.go`: schema, modes, identities, reuse, and funding-target tests.
- `go/tools/cmd/agentvault/agent.go`: Codex/Claude registration and scrubbed process launcher.
- `go/tools/cmd/agentvault/agent_test.go`: exact argument and child-environment proofs for both clients.

### Modified files

- `go/tools/cmd/agentvault-gateway/main.go`, `main_test.go`: journal integration, strict relay method/body, `GET /health`, durable-before-response, and full response retention.
- `go/tools/pkg/agentpay/agentpay.go`, `agentpay_test.go`: `attemptID` parameter and required Gateway wire field; existing outcome shape unchanged.
- `go/tools/cmd/agentvault-mcp/tools.go`, `tools_test.go`: pass the already-generated ID into `Pay`; result remains unchanged.
- `go/tools/cmd/agentvault/main.go`, `monitor_test.go`, and `agent_test.go`: register and test `monitor` and `agent start --client codex|claude`.
- `go/tools/cmd/agentvault/health.go`: reuse current read-only chain state for monitor headers.
- `go/tools/cmd/agentvault/owner.go`, `owner_test.go`: explicit prompted key injection and policy-set FCC verification.
- `go/tools/cmd/agentvault/control.go`, tests: use explicit Owner key instead of `DEPLOYMENT_PRIVATE_KEY`.
- `go/tools/cmd/agentvault/up.go`, `up_test.go`: hidden Owner key, service keys, safe child inputs, preflight, and final monitor instruction.
- `go/tools/cmd/agentvault/config.go`, `config_test.go`: remove stale environment-key documentation; keep instance public-only.
- `go/tools/cmd/agentvault/mcpconfig.go`, `mcpconfig_test.go`: structured Codex/Claude registration arguments shared with `agent start`; existing rendered commands remain valid.
- `scripts/agentvault-up.sh`, script fixture tests: stdin Owner key, distinct Gateway/Vendor keys, non-mutating health, no inherited Owner key.
- `scripts/x402-server.sh`, `go/tools/cmd/agentvault/vendors_script_test.go`: accept the Vendor service key as upstream `PRIVATE_KEY` without an Owner-key fallback.
- `README.md`, `docs/JOURNEY_PLAN.md`, `docs/REQUIREMENTS.md`, `docs/MCP_SERVER.md`, `docs/PROMPTS.md`, `docs/EXECUTION_PLAN.md`, `go/tools/cmd/agentvault/readme_test.go`, and `scripts/test-checkpoint1-packaging.sh`: approved lifecycle, requirement deltas, cold-user instructions, and evidence in Task 8 only.

### Stable cross-task interfaces

Use these exact signatures unless a failing compile-time proof requires a mechanical adjustment:

```go
// go/tools/pkg/fccutils/envelope.go
type VerifyActionResponseOptions struct {
	ChainID       uint64
	InstructionID common.Hash
	ActiveMachine common.Address
}
func VerifyActionResponse(resp *teetypes.ActionResponse, opts VerifyActionResponseOptions) (common.Address, error)

// go/tools/pkg/ownerjournal/journal.go
type State string
const (
	StatePending   State = "PENDING"
	StateTerminal  State = "TERMINAL"
	StateUncertain State = "UNCERTAIN"
)
type TerminalStatus string
const (
	StatusAuthorized TerminalStatus = "AUTHORIZED"
	StatusDeclined   TerminalStatus = "DECLINED"
)
type Record struct {
	SchemaVersion           int                       `json:"schemaVersion"`
	AttemptID               string                    `json:"attemptId"`
	RequestCiphertextSHA256 string                    `json:"requestCiphertextSha256"`
	CreatedAt               time.Time                 `json:"createdAt"`
	UpdatedAt               time.Time                 `json:"updatedAt"`
	State                   State                     `json:"state"`
	InstructionID           string                    `json:"instructionId,omitempty"`
	RequestTxHash           string                    `json:"requestTxHash,omitempty"`
	TerminalStatus          TerminalStatus            `json:"terminalStatus,omitempty"`
	ActionResponse          *teetypes.ActionResponse  `json:"actionResponse,omitempty"`
	SettlementTxHash        string                    `json:"settlementTxHash,omitempty"`
	SettlementVerification string                    `json:"settlementVerification,omitempty"`
}
type BeginDisposition int
const (
	BeginNew BeginDisposition = iota
	BeginTerminalReplay
	BeginInFlight
	BeginUncertain
)
type BeginResult struct {
	Disposition BeginDisposition
	Record      Record
}
type Entry struct {
	AttemptID string
	Record    *Record
	Err       error
}
type TerminalUpdate struct {
	InstructionID  common.Hash
	RequestTxHash  common.Hash
	Status         TerminalStatus
	ActionResponse *teetypes.ActionResponse
}
func Open(dir string) (*Store, error)
func (s *Store) Begin(attemptID string, encReq []byte) (BeginResult, error)
func (s *Store) Complete(attemptID string, update TerminalUpdate) (Record, error)
func (s *Store) MarkUncertain(attemptID string, requestTxHash common.Hash) error
func (s *Store) Get(attemptID string) (Record, error)
func (s *Store) List() []Entry

// go/tools/cmd/agentvault-gateway/main.go
type relaySubmission struct {
	InstructionID common.Hash
	TxHash        common.Hash
	Broadcast     bool
	Reverted      bool
}
type relayer interface {
	RequestPayment(context.Context, []byte) (relaySubmission, error)
}

// cut over atomically in Task 3
func (c *agentpay.Client) Pay(ctx context.Context, attemptID, resource string, terms x402.PaymentTerms, onProgress func(stage string)) agentpay.PayResult
```

---

### Task 0: Capture the mandatory green baseline

**Files:**
- Modify after successful commands: `docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md`
- Do not modify: product files or `docs/EXECUTION_PLAN.md`

**Interfaces:**
- Consumes: current working repository and retained `demo-out` evidence.
- Produces: a dated, green Execution Baseline in this plan; permission to start Task 1.

- [x] **Step 1: Record repository identity and pre-existing changes**

Run:

```bash
git rev-parse HEAD
git status --short
```

Expected: a concrete HEAD and an explicit list of pre-existing user changes. Do not clean, stage, revert, or absorb unrelated changes.

- [x] **Step 2: Run the exact hard Baseline commands from the Regression Gate**

Run the entire hard-gate block once, without omitting `-race`, packaging, or either protected-tree comparison. Run `validate-demo.sh` separately as the retained-evidence diagnostic.

Expected: every hard-gate command exits 0. A diagnostic failure solely from stale retained epoch evidence is recorded without a live refresh.

- [x] **Step 3: Append the evidence to this plan**

Append a heading containing the actual ISO-8601 execution time, followed by bullets containing the actual HEAD, exact pre-existing `git status --short`, each hard-gate command and its exit-0 summary, Foundry passed/failed/skipped counts, the separate validation-script result, and confirmation that both protected comparisons produced no output. Do not write the subsection until those concrete values exist.

- [x] **Step 4: Confirm the frozen stop rule once more**

Run:

```bash
git diff --exit-code -- go/pkg/x402 contracts go/internal/extension
```

Expected: exit 0 and no output.

## Execution Baseline — 2026-08-12T11:59:04+02:00

- HEAD: `f1823c622aef34a4c61482f0077709eefbe75feb`
- Branch: `feat/x402-eip1271-settlement`
- Workspace: normal repository checkout; Liam authorized in-place execution and prohibited commits.
- Pre-existing worktree: dirty before Owner-terminal implementation. Tracked changes were present in `.env.example`, `.gitignore`, `README.md`, `README_AGENTVAULT.md`, the Coston2 proxy template, `docker-compose.yaml`, `foundry.toml`, x402-demo files, `go/tools/go.mod`, `go/tools/go.sum`, `remappings.txt`, and several scripts. Existing untracked onboarding source, reports, docs, scripts, and `.agentvault-up/` were also present. These belong to the existing working state and must not be cleaned or reverted.
- Initial dependency check: `forge test` first failed because the ignored pinned OpenZeppelin checkout was absent. With Liam's authorization, `./scripts/setup-contract-toolchain.sh` restored OpenZeppelin `acd4ff74de833399287ed6b31b4debf6b2b35527` and regenerated ignored bindings. The entire baseline was then restarted from the beginning.
- `cd go && go test ./... -race -count=1`: **PASS** — all main-module packages green, including frozen `internal/extension` and `pkg/x402`.
- `cd go/tools && go test ./... -race -count=1`: **PASS** — all tool packages green, including `agentvault`, Gateway, MCP, `agentpay`, x402-demo, and `fccutils`.
- `forge test`: **PASS** — 59 passed, 0 failed, 0 skipped.
- `./scripts/test-checkpoint1-packaging.sh`: **PASS** — `PASS: checkpoint-1 cloneable-package fixtures`.
- protected manifest comparison against `scripts/demo-baseline.sha256`: **PASS** — no diff.
- `git diff --exit-code -- go/pkg/x402 contracts go/internal/extension`: **PASS** — no diff.
- `./scripts/validate-demo.sh`: **BLOCKED BY STALE DEMO-OUT / LIVE EPOCH DRIFT** — diagnostic result 18 PASS / 1 FAIL. The retained receipts record policy epoch 3 while the live Vault is now epoch 5 after later policy updates. Settlement receipts, the fourth FCC decline, balance movement, native FCC signer/current-machine proof, Agent blindness, and frozen-tree check all passed. This result is explicitly not called green and no branded-demo refresh or Coston2 mutation was performed.
- Hard baseline verdict: **GREEN**. Task 1 remains gated on Liam's explicit confirmation after reviewing this clarification.

---

### Task 1: Add the shared native FCC envelope verifier

**Files:**
- Create: `go/tools/pkg/fccutils/envelope.go`
- Create: `go/tools/pkg/fccutils/envelope_test.go`
- Do not modify yet: `go/tools/cmd/agentvault/owner.go`, monitor files, or the scripted demo helper

**Interfaces:**
- Consumes: `teetypes.ActionResponse`, expected chain ID, instruction ID, and current active machine.
- Produces: `fccutils.VerifyActionResponse` with mandatory envelope → ID → machine ordering.

- [ ] **Step 1: Write failing verifier tests**

Create a signing fixture that signs the upstream native recipe and table tests named:

```go
func TestVerifyActionResponse_Valid(t *testing.T)
func TestVerifyActionResponse_WrongChain(t *testing.T)
func TestVerifyActionResponse_WrongInstructionID(t *testing.T)
func TestVerifyActionResponse_WrongActiveMachine(t *testing.T)
func TestVerifyActionResponse_TamperedSignedFields(t *testing.T)
func TestVerifyActionResponse_MalformedSignature(t *testing.T)
func TestVerifyActionResponse_RejectsZeroMachine(t *testing.T)
func TestVerifyActionResponse_LogIsNotSecurityEvidence(t *testing.T)
```

The fixture must sign this exact digest:

```go
func signActionResponse(t *testing.T, key *ecdsa.PrivateKey, chainID uint64, result teetypes.ActionResult) *teetypes.ActionResponse {
	t.Helper()
	arHash := (&result).Hash()
	payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, chainID, common.BytesToHash(arHash)).Hash()
	if err != nil { t.Fatal(err) }
	sig, err := crypto.Sign(accounts.TextHash(payloadHash[:]), key)
	if err != nil { t.Fatal(err) }
	return &teetypes.ActionResponse{Result: result, Signature: sig}
}
```

Tamper subtests must independently alter `Data`, `ID`, `SubmissionTag`, and `Status`. The log test must show changing `Result.Log` does not break signer recovery and explicitly document that the monitor never treats `Log` as verified detail.

- [ ] **Step 2: Run the new tests and preserve the red result**

Run:

```bash
cd go/tools && go test ./pkg/fccutils -run '^TestVerifyActionResponse_' -count=1 -v
```

Expected: FAIL because `VerifyActionResponse` and its options type do not exist.

- [ ] **Step 3: Implement the verifier with explicit ordered errors**

Implement:

```go
type VerifyActionResponseOptions struct {
	ChainID       uint64
	InstructionID common.Hash
	ActiveMachine common.Address
}

func VerifyActionResponse(resp *teetypes.ActionResponse, opts VerifyActionResponseOptions) (common.Address, error) {
	if resp == nil { return common.Address{}, errors.New("FCC envelope unavailable") }
	if opts.ChainID != 114 { return common.Address{}, fmt.Errorf("FCC envelope: expected Coston2 chain ID 114, got %d", opts.ChainID) }
	if len(resp.Signature) != crypto.SignatureLength { return common.Address{}, fmt.Errorf("FCC envelope: signature length %d", len(resp.Signature)) }
	arHash := (&resp.Result).Hash()
	payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, opts.ChainID, common.BytesToHash(arHash)).Hash()
	if err != nil { return common.Address{}, fmt.Errorf("FCC envelope payload: %w", err) }
	pub, err := crypto.SigToPub(accounts.TextHash(payloadHash[:]), resp.Signature)
	if err != nil { return common.Address{}, fmt.Errorf("FCC envelope signature: %w", err) }
	signer := crypto.PubkeyToAddress(*pub)
	if resp.Result.ID != opts.InstructionID { return common.Address{}, fmt.Errorf("FCC instruction ID %s does not match %s", resp.Result.ID.Hex(), opts.InstructionID.Hex()) }
	if opts.ActiveMachine == (common.Address{}) { return common.Address{}, errors.New("FCC active machine unavailable") }
	if signer != opts.ActiveMachine { return common.Address{}, fmt.Errorf("FCC signer %s does not match current active machine %s", signer.Hex(), opts.ActiveMachine.Hex()) }
	return signer, nil
}
```

Keep this helper independent of decryption and journal types.

- [ ] **Step 4: Run focused tests and the existing demo verifier test**

Run:

```bash
cd go/tools && go test ./pkg/fccutils ./cmd/x402-demo -run 'TestVerifyActionResponse_|TestRecoverEnvelopeSignerMatchesMachineRecipe' -count=1 -v
```

Expected: all selected tests PASS. The existing scripted demo remains unchanged.

- [ ] **Step 5: Run and record the complete hard Regression Gate**

Run every hard-gate command in the Regression Gate, including both protected-tree checks. Do not run or refresh `validate-demo.sh` for this slice.

Expected: all green. Append Task 1 execution notes to this plan.

- [ ] **Step 6: Commit the isolated verifier slice**

```bash
git add go/tools/pkg/fccutils/envelope.go go/tools/pkg/fccutils/envelope_test.go docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git commit -m "feat: add native FCC result verifier"
```

Commit only these files and only if repository commits are authorized at execution start.

**Task 1 execution notes — 2026-08-12:**

- RED: `go test ./pkg/fccutils -run '^TestVerifyActionResponse_' -count=1 -v` failed because `VerifyActionResponse` and `VerifyActionResponseOptions` did not exist.
- GREEN: the focused verifier suite and existing `TestRecoverEnvelopeSignerMatchesMachineRecipe` passed. Coverage includes valid signer, wrong chain/ID/machine, malformed signature, signed-field tampering, zero machine, and the explicit unsigned-`Log` boundary.
- Hard Regression Gate: main Go race suite PASS; tools Go race suite PASS; Foundry 59 passed / 0 failed / 0 skipped; packaging checkpoint PASS; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun, per the clarified gate.
- Commit step intentionally skipped: Liam prohibited commits and pushes for this execution.

---

### Task 2: Add the standalone bounded Owner ciphertext journal

**Files:**
- Create: `go/tools/pkg/ownerjournal/journal.go`
- Create: `go/tools/pkg/ownerjournal/journal_test.go`
- Do not modify: Gateway wire handlers, MCP, or `agentpay`

**Interfaces:**
- Consumes: public `attempt_id`, opaque encrypted request bytes, and a full native `ActionResponse`.
- Produces: the stable `ownerjournal` API in the file map; no network behavior changes.

- [ ] **Step 1: Write failing schema, persistence, and conflict tests**

Add the exact tests:

```go
func TestStore_BeginCompleteRestart(t *testing.T)
func TestStore_SameAttemptSameDigestTerminalReplay(t *testing.T)
func TestStore_SameAttemptDifferentDigestConflicts(t *testing.T)
func TestStore_RestartTurnsPendingIntoUncertain(t *testing.T)
func TestStore_UncertainNeverBeginsAgain(t *testing.T)
func TestStore_CorruptAttemptUnavailableButOthersLoad(t *testing.T)
func TestStore_RejectsPartialUnsupportedAndInconsistentRecords(t *testing.T)
func TestStore_RetentionKeepsLatest256TerminalAttempts(t *testing.T)
func TestStore_RetentionNeverDeletesPendingOrUncertain(t *testing.T)
func TestStore_DirectoryAndFileModes(t *testing.T)
func TestStore_AtomicConcurrentReaders(t *testing.T)
func TestStore_ConcurrentBeginSubmitsOnce(t *testing.T)
func TestStore_RejectsSymlinkAttemptFile(t *testing.T)
func TestRecord_JSONContainsCiphertextButNoPlaintextSecrets(t *testing.T)
```

Use real `teetypes.ActionResponse` JSON in the round-trip test. In the no-plaintext test, write sentinels for Owner key, Credential, `Authorization: Bearer`, reply key, and decrypted `failedRuleIds` only into local test variables; assert none occurs in the serialized file while the encrypted `Result.Data` round-trips.

- [ ] **Step 2: Run tests and preserve the red result**

```bash
cd go/tools && go test ./pkg/ownerjournal -count=1 -v
```

Expected: FAIL because the package/API does not exist.

- [ ] **Step 3: Implement strict schema and validation**

Implement the stable types from the file map plus:

```go
const SchemaVersion = 1
const MaxAttempts = 256
var (
	ErrConflict    = errors.New("attempt_id conflicts with retained ciphertext digest")
	ErrUnavailable = errors.New("attempt unavailable")
)

func ValidateAttemptID(id string) error {
	if len(id) != 32 { return fmt.Errorf("attempt_id must be 32 lowercase hex characters") }
	decoded, err := hex.DecodeString(id)
	if err != nil || hex.EncodeToString(decoded) != id { return fmt.Errorf("attempt_id must be 32 lowercase hex characters") }
	return nil
}
```

`validateRecord` must require schema 1, filename/record ID equality, lowercase SHA-256 digest, UTC timestamps, legal state/status combinations, non-zero instruction ID plus non-nil response for terminal records, and `ActionResponse.Result.ID == instructionId` for terminal records.

- [ ] **Step 4: Implement atomic file-per-attempt storage**

Use same-directory `os.CreateTemp`, `Chmod(0600)`, JSON encode, `Sync`, `Close`, `Rename`, and directory `Sync`. `Open` must `MkdirAll(0700)`, reject a symlink directory or symlink attempt file, and reject unsafe permission bits. Never use a truncating in-place write.

The store keeps one mutex for record/retention operations and one in-memory per-attempt condition for same-process waiters. `Begin` computes `sha256.Sum256(encReq)`, creates `PENDING` before returning `BeginNew`, and returns the disposition rules from the design. On `Open`, every valid retained `PENDING` becomes durably `UNCERTAIN` before it can be returned. Corrupt files remain untouched; `Get` returns `ErrUnavailable`, while `List` returns an `Entry` carrying the filename's valid attempt ID and that error so the monitor can render the unavailable attempt without inventing a record.

- [ ] **Step 5: Implement deterministic bounded retention**

Count every valid attempt filename, including corrupt/unavailable files, toward the cap. Sort valid records by `CreatedAt`, then `AttemptID`. Before a new begin would exceed 256, delete only the oldest `TERMINAL` record; synchronize the directory after removal. If no terminal record can be removed, return `ErrUnavailable` and do not create or submit the new attempt.

- [ ] **Step 6: Run focused tests under the race detector**

```bash
cd go/tools && go test ./pkg/ownerjournal -race -count=1 -v
```

Expected: all journal tests PASS, including concurrent readers/begins and restart.

- [ ] **Step 7: Inspect the on-disk fixture**

Add a test log of the temporary record path and run:

```bash
cd go/tools && go test ./pkg/ownerjournal -run TestStore_BeginCompleteRestart -count=1 -v
```

Expected: the test proves mode `0600`, schema 1, ciphertext present, no plaintext private detail.

- [ ] **Step 8: Run and record the complete hard Regression Gate**

Run every hard-gate command in the Regression Gate. Expected: all green; the current Gateway request remains EncReq-only until Task 3. Append Task 2 execution notes.

- [ ] **Step 9: Commit the standalone journal**

```bash
git add go/tools/pkg/ownerjournal/journal.go go/tools/pkg/ownerjournal/journal_test.go docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git commit -m "feat: add bounded owner ciphertext journal"
```

Commit only these files and only if authorized.

**Task 2 execution notes — 2026-08-12T12:13:22+02:00:**

- RED: `go test ./pkg/ownerjournal -count=1 -v` failed because the new `ownerjournal` API did not exist.
- GREEN: `go test ./pkg/ownerjournal -race -count=1 -v` passed all journal tests. Evidence covers durable begin/complete/restart, terminal replay, digest conflict, restart-to-`UNCERTAIN`, corrupt and inconsistent records rendering unavailable, deterministic 256-attempt retention, nonterminal retention, `0700`/`0600` modes, atomic readers, concurrent begin, symlink rejection, and ciphertext-only serialization.
- Fixture inspection: `TestStore_BeginCompleteRestart` passed independently, logged the temporary record path, and asserted schema 1, mode `0600`, retained ciphertext, and no plaintext private-detail sentinels.
- No wire behavior changed: Gateway remains on its pre-Task-3 `EncReq`-only request shape.
- Hard Regression Gate: main Go race suite PASS; tools Go race suite PASS (including `ownerjournal` under race); Foundry 59 passed / 0 failed / 0 skipped; packaging checkpoint PASS; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun, per the clarified gate.
- Commit step intentionally skipped: Liam prohibited commits and pushes for this execution.

---

### Task 3: Atomically cut over `attemptId` and journal Gateway results

**Files:**
- Modify: `go/tools/cmd/agentvault-gateway/main.go`
- Modify: `go/tools/cmd/agentvault-gateway/main_test.go`
- Modify: `go/tools/pkg/agentpay/agentpay.go`
- Modify: `go/tools/pkg/agentpay/agentpay_test.go`
- Modify: `go/tools/cmd/agentvault-mcp/tools.go`
- Modify: `go/tools/cmd/agentvault-mcp/tools_test.go`

**Interfaces:**
- Consumes: `ownerjournal.Store` and MCP's existing random attempt ID.
- Produces: one atomic wire request `{"attemptId":"...","encReq":"..."}`, durable full responses before flat replies, and unchanged MCP result JSON.

- [ ] **Step 1: Change test seams first and capture the compile-time red cutover**

Change both payer interfaces to the exact signature:

```go
Pay(ctx context.Context, attemptID, resource string, terms x402.PaymentTerms, onProgress func(stage string)) agentpay.PayResult
```

Update the fake to capture `payAttemptID`, and make `TestRequestPayment_ReturnsAttemptID` assert:

```go
if fake.payAttemptID != got.AttemptID {
	t.Fatalf("Pay attemptID = %q, Agent attempt_id = %q", fake.payAttemptID, got.AttemptID)
}
```

Do not change the result struct. Run:

```bash
cd go/tools && go test ./cmd/agentvault-mcp ./pkg/agentpay ./cmd/agentvault-gateway -count=1
```

Expected: FAIL at the old signatures/wire shape. Do not commit this half-cutover.

- [ ] **Step 2: Add failing `agentpay` wire tests**

Extend the Gateway fixture to capture `gatewayRequest.AttemptID`. Add:

```go
func TestPay_ForwardsAttemptID(t *testing.T)
func TestPay_DeclinedPreservesExistingOutcomeShape(t *testing.T)
func TestPay_PaidPreservesExistingOutcomeShape(t *testing.T)
```

Use the literal ID `00112233445566778899aabbccddeeff`. Assert the Gateway sees it exactly, DECLINED still has no body/hash, and PAID still has its existing body/hash.

- [ ] **Step 3: Add failing Gateway journal and health tests**

Refactor the Gateway test seam to inject:

```go
type resultPoller func(context.Context, string, common.Hash) (*teetypes.ActionResponse, error)

type gateway struct {
	relay      relayer
	proxyURL   string
	journal    *ownerjournal.Store
	pollResult resultPoller
	inflight   sync.Map
}
```

Change the relayer seam to the stable `relaySubmission` interface in the file map. In production, set `Broadcast=true` and `TxHash=tx.Hash()` immediately after `Transact` succeeds, even if `WaitMined` later returns an error. Set `InstructionID` after parsing the successful receipt and `Reverted=true` for a mined status-0 receipt. Tests must assert that a post-broadcast wait error retains the transaction hash and becomes `UNCERTAIN` without retry.

Add exact tests:

```go
func TestHealth_IsNonMutating(t *testing.T)
func TestRelay_RequiresPOSTAndNonEmptyFields(t *testing.T)
func TestRelay_DeclinedJournalsFullSignedResponseBeforeFlatReply(t *testing.T)
func TestRelay_AuthorizedJournalsFullSignedResponseAndPreservesOKReply(t *testing.T)
func TestRelay_SameIDSameCiphertextDoesNotResubmit(t *testing.T)
func TestRelay_SameIDDifferentCiphertextReturnsConflictWithoutSubmit(t *testing.T)
func TestRelay_CorruptPendingAndUncertainReturnUnavailableWithoutSubmit(t *testing.T)
func TestRelay_JournalWriteFailureReturnsErrorNotTerminalOutcome(t *testing.T)
func TestRelay_AgentResponseAndLogsContainNoOwnerPayload(t *testing.T)
```

The decline fixture must include a real signed `ActionResponse` with ciphertext in `Result.Data`, the real `instructionId` in `Result.ID`, and an Owner-only sentinel inside encrypted bytes. Assert the file has the response/signature while the HTTP response remains exactly `status` plus `instructionId`; then assert `agentpay`/MCP remove the instruction ID from the Agent result.

- [ ] **Step 4: Implement the atomic wire signature across all participants**

Change both private wire structs to:

```go
type gatewayRequest struct {
	AttemptID string `json:"attemptId"`
	EncReq    string `json:"encReq"`
}
```

Change `agentpay.Client.Pay` and `postGateway` to accept `attemptID`, and marshal it. Change the MCP handler call to:

```go
result := vc.Pay(ctx, attemptID, in.Resource, terms, onProgress)
```

Validate the ID and non-empty decoded ciphertext in Gateway before calling `journal.Begin` or the relayer. Enforce POST and a bounded JSON body with `http.MaxBytesReader`; reject extra trailing JSON values.

- [ ] **Step 5: Integrate journal-before-submit and journal-before-reply**

Production startup requires `AGENTVAULT_JOURNAL_DIR`; it opens the journal before listening. `GET /health` returns HTTP 200 JSON `{"status":"ok"}` without a relayer or journal call.

For `BeginNew`, submit once, poll the full response, require `result.Result.ID == instructionId`, map status 0 to `DECLINED` and 1 to `AUTHORIZED`, then call `Complete` before writing the existing flat response. For a terminal replay, derive the same flat response from the retained record. For conflict return HTTP 409. For pending/uncertain/corrupt return HTTP 503. Never put `ActionResponse.Data`, signature, or `Log` in the Agent response or logs.

If a request error occurs after the relayer could have broadcast, call `MarkUncertain`; do not call `RequestPayment` again automatically. Preserve `VAULT_PAUSED` behavior without inventing an FCC result; journal it as unavailable/non-terminal and return the existing status.

- [ ] **Step 6: Run the whole cutover test set together**

```bash
cd go/tools && go test ./cmd/agentvault-gateway ./pkg/agentpay ./cmd/agentvault-mcp -race -count=1 -v
```

Expected: all three packages PASS in the same working tree. Existing PAID, decline, timeout, progress, and Agent-leak tests remain green.

- [ ] **Step 7: Prove the old request is deliberately rejected and the new one works**

Run focused tests that POST `{"encReq":"b3BhcXVl"}` and the full request.

Expected: old request gets 400 with zero relayer calls; full request gets the previous flat response and a durable journal record.

- [ ] **Step 8: Run and record the complete hard Regression Gate**

Run every hard-gate command in the Regression Gate. Expected: all green, including existing PAID MCP and scripted-demo unit/component tests. Append Task 3 execution notes.

- [ ] **Step 9: Commit the atomic cutover as one unit**

```bash
git add go/tools/cmd/agentvault-gateway/main.go go/tools/cmd/agentvault-gateway/main_test.go \
  go/tools/pkg/agentpay/agentpay.go go/tools/pkg/agentpay/agentpay_test.go \
  go/tools/cmd/agentvault-mcp/tools.go go/tools/cmd/agentvault-mcp/tools_test.go \
  docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git commit -m "feat: correlate and journal connected payment attempts"
```

Do not split this commit or deploy any intermediate state. Commit only if authorized.

**Task 3 execution notes — 2026-08-12T12:19:58+02:00:**

- RED: the coordinated test-seam change made MCP and `agentpay` fail to compile against the old `Pay` signature, preserving proof that this was one deliberate wire cutover.
- GREEN: `go test ./cmd/agentvault-gateway ./pkg/agentpay ./cmd/agentvault-mcp -race -count=1 -v` passed with all three participants on `{"attemptId":"...","encReq":"..."}`. The existing MCP result struct and PAID/DECLINED shapes remain unchanged.
- Gateway evidence: non-mutating `GET /health`; POST/field/body validation; old EncReq-only request rejected with zero relayer calls; full authorized and declined FCC responses durably journaled before flat replies; retained terminal replay submits once; digest conflict returns 409; pending/uncertain/corrupt attempts return unavailable without submission; terminal journal-write failure never returns a terminal Agent outcome; post-broadcast wait failure retains the tx hash as `UNCERTAIN` and is not retried.
- Boundary evidence: the same MCP `attempt_id` reaches `agentpay` and Gateway; DECLINED still carries no body or tx hash to the Agent; encrypted Owner result data, FCC signature, and private `Log` are retained only in the journal and absent from Agent responses.
- Hard Regression Gate: main Go race suite PASS; tools Go race suite PASS; Foundry 59 passed / 0 failed / 0 skipped; packaging checkpoint PASS; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun. No Coston2 state was mutated.
- Commit step intentionally skipped: Liam prohibited commits and pushes for this execution.

---

### Task 4: Build the decline-first persistent Owner monitor

**Files:**
- Create: `go/tools/cmd/agentvault/monitor.go`
- Create: `go/tools/cmd/agentvault/monitor_test.go`
- Create: `go/tools/cmd/agentvault/secretinput.go`
- Create: `go/tools/cmd/agentvault/secretinput_test.go`
- Modify: `go/tools/cmd/agentvault/main.go`
- Reuse without modification where possible: `go/tools/cmd/agentvault/health.go`

**Interfaces:**
- Consumes: retained journal records, read-only Vault state, `ownerMonitorKey`, and `fccutils.VerifyActionResponse`.
- Produces: `agentvault monitor`, a line-oriented persistent Owner console that never decrypts an unverified response.

- [ ] **Step 1: Add failing command-tree and monitor result tests**

Add exact tests:

```go
func TestCommandTree_HasMonitor(t *testing.T)
func TestMonitor_HeaderIsSimulatedAndExplicitlyUnknown(t *testing.T)
func TestMonitor_DeclineShowsSameAttemptAndVerifiedDetail(t *testing.T)
func TestMonitor_VerifiesBeforeDecrypt(t *testing.T)
func TestMonitor_WrongEnvelopeDoesNotDecrypt(t *testing.T)
func TestMonitor_WrongInstructionIDDoesNotDecrypt(t *testing.T)
func TestMonitor_CurrentMachineMismatchDoesNotDecrypt(t *testing.T)
func TestMonitor_ZeroOrUnavailableMachineDoesNotDecrypt(t *testing.T)
func TestMonitor_CorruptRecordIsUnavailableAndOthersContinue(t *testing.T)
func TestMonitor_VerifiedButUndecryptableShowsNoPartialDetail(t *testing.T)
func TestMonitor_AuthorizedDoesNotClaimPaid(t *testing.T)
func TestMonitor_RendersRetainedRecordsThenFollows(t *testing.T)
func TestMonitor_RawOwnerKeyIsNotReadFromEnvironment(t *testing.T)
```

Use a `decryptCalls` counter in the three negative tests. The expected value is exactly zero. Use the same literal attempt ID in the record and expected output to prove same-attempt rendering.

- [ ] **Step 2: Run the monitor tests and preserve red evidence**

```bash
cd go/tools && go test ./cmd/agentvault -run 'TestCommandTree_HasMonitor|TestMonitor_' -count=1 -v
```

Expected: FAIL because the command and monitor types do not exist.

- [ ] **Step 3: Implement hidden Owner-key input as an injectable boundary**

Add a direct `golang.org/x/term` requirement at the already-resolved module version and implement:

```go
type hiddenReader func(fd int) ([]byte, error)

func promptHidden(in *os.File, out io.Writer, read hiddenReader, label string) ([]byte, func(), error) {
	fmt.Fprintf(out, "%s (hidden): ", label)
	raw, err := read(int(in.Fd()))
	fmt.Fprintln(out)
	cleanup := func() { for i := range raw { raw[i] = 0 } }
	if err != nil { cleanup(); return nil, func(){}, fmt.Errorf("read %s: %w", label, err) }
	return raw, cleanup, nil
}

func promptPrivateKey(in *os.File, out io.Writer, read hiddenReader) (*ecdsa.PrivateKey, func(), error) {
	raw, cleanup, err := promptHidden(in, out, read, "Owner private key")
	if err != nil { return nil, func(){}, err }
	keyBytes, err := decodePrivateKeyBytes(raw)
	if err != nil { cleanup(); return nil, func(){}, err }
	key, err := crypto.ToECDSA(keyBytes)
	for i := range keyBytes { keyBytes[i] = 0 }
	if err != nil { cleanup(); return nil, func(){}, fmt.Errorf("parse Owner key: %w", err) }
	return key, cleanup, nil
}
```

`decodePrivateKeyBytes` trims ASCII whitespace in place, strips an optional `0x`, requires exactly 64 hexadecimal characters, and uses `hex.Decode` into a 32-byte buffer without converting the raw input to an immutable string. The production caller supplies `term.ReadPassword`. Tests supply a byte-slice reader and assert both raw and decoded buffers are overwritten. Do not read `DEPLOYMENT_PRIVATE_KEY` or accept the raw key as a flag.

- [ ] **Step 4: Implement monitor seams and result states**

Use:

```go
type monitorChainReader interface {
	ActiveMachine(context.Context) (common.Address, error)
	Paused(context.Context) (bool, error)
	PolicyEpoch(context.Context) (uint64, error)
	VaultBalance(context.Context) (*big.Int, error)
}

type monitorDecrypt func(*ecdsa.PrivateKey, []byte) ([]byte, error)

type ownerDecisionDetail struct {
	Timestamp     int64    `json:"timestamp"`
	PayTo         string   `json:"payTo"`
	USD           string   `json:"usd"`
	FailedRuleIDs []string `json:"failedRuleIds"`
}
```

`renderMonitorRecord` must first call `VerifyActionResponse` with chain ID 114, the journal instruction ID, and the freshly read current machine. Only after success may it call the injected decrypt function. Decrypt with `ecies.ImportECDSA(monitorKey).Decrypt(ciphertext, nil, nil)` and require exactly the four-field JSON shape with non-empty payee/USD/rules for a policy-rule decline.

Use exactly these user-visible classes:

```text
VERIFIED
UNVERIFIED — <verification failure>; policy detail not decrypted
UNAVAILABLE — <record/result unavailable>
DECRYPTION FAILED — verified envelope; policy detail not shown
```

Never print `ActionResult.Log`.

- [ ] **Step 5: Implement the persistent line-oriented command**

Register:

```go
func newMonitorCmd() *cobra.Command {
	return &cobra.Command{Use: "monitor", Short: "Watch verified Owner-only payment outcomes.", RunE: runMonitorCmd}
}
```

The command loads `Instance`, requires chain ID 114, prompts once, derives `ownerMonitorKey`, clears the raw buffer immediately, opens `~/.agentvault/events`, prints the SIMULATED/Coston2 header and current Vault state, renders existing records sorted by `createdAt`/ID, then polls the directory every 250 ms until context cancellation. It reports policy acceptance as `UNKNOWN — not retained by the demo monitor` and retention as `latest 256 local attempts`. Atomic replacement means a poll sees only complete files.

For DECLINED, print `attempt_id`, FCC instruction ID, verified signer/current-machine match, local observed time, decrypted timestamp, payee, USD, and `failedRuleIds`. For status 1 print `AUTHORIZED`; never infer `PAID`.

- [ ] **Step 6: Run focused monitor tests under race**

```bash
cd go/tools && go test ./cmd/agentvault -run 'TestCommandTree_HasMonitor|TestMonitor_|TestPromptPrivateKey' -race -count=1 -v
```

Expected: all selected tests PASS; every negative verification test records zero decrypt calls.

- [ ] **Step 7: Run the critical same-attempt component proof**

```bash
cd go/tools && go test ./cmd/agentvault-gateway ./cmd/agentvault-mcp ./cmd/agentvault -run 'DeclinedJournals|ReturnsAttemptID|Monitor_DeclineShowsSameAttempt' -race -count=1 -v
```

Expected: PASS with the same literal attempt ID across Gateway record, MCP result, and Owner rendering.

- [ ] **Step 8: Run and record the complete hard Regression Gate**

Run every hard-gate command. Expected: all green; append Task 4 execution notes.

- [ ] **Step 9: Commit the decline money-shot monitor**

```bash
git add go/tools/cmd/agentvault/monitor.go go/tools/cmd/agentvault/monitor_test.go \
  go/tools/cmd/agentvault/secretinput.go go/tools/cmd/agentvault/secretinput_test.go \
  go/tools/cmd/agentvault/main.go \
  go/tools/go.mod go/tools/go.sum docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git commit -m "feat: add verified owner decline monitor"
```

Commit only if authorized.

**Task 4 execution notes — 2026-08-12T12:26:50+02:00:**

- RED: the focused monitor suite failed because `monitor`, the renderer, persistent loop, and hidden Owner-key input boundary did not exist.
- GREEN: focused monitor and hidden-input tests passed under race. The renderer authenticates the FCC envelope, matches the journal instruction ID, matches the freshly read current active machine, and only then invokes decryption. Wrong signature/data, wrong ID, wrong/zero/unavailable machine all produced `UNVERIFIED` with exactly zero decrypt calls.
- Judge-path evidence: the same public attempt handle is rendered with `DECLINED`, FCC instruction ID, verified signer/current-machine match, observed time, decrypted payee/USD, and `failedRuleIds`. Corrupt records render `UNAVAILABLE` without stopping later records; verified-but-undecryptable records render `DECRYPTION FAILED` with no partial detail; authorized records render `AUTHORIZED` and never claim `PAID`.
- Key evidence: production decryption round-tripped an ECIES detail encrypted to the deterministic `ownerMonitorKey`; raw hidden input is cleared and no ambient `DEPLOYMENT_PRIVATE_KEY` fallback is read. `golang.org/x/term v0.45.0` is now a direct dependency for hidden terminal input.
- Tail evidence: `ownerjournal.ReadEntries` is read-only and a test proves it does not recover or mutate a live `PENDING` Gateway record. Retained records render once, followed records render once, and atomic replacements remain the writer's responsibility.
- Cross-package proof: Gateway `DeclinedJournals`, MCP `ReturnsAttemptID`, and `Monitor_DeclineShowsSameAttempt` tests passed together under race.
- Hard Regression Gate: main Go race suite PASS; tools Go race suite PASS; Foundry 59 passed / 0 failed / 0 skipped; packaging checkpoint PASS; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun. No Coston2 state was mutated.
- Commit step intentionally skipped: Liam prohibited commits and pushes for this execution.

---

### Task 5: Remove Owner-key inheritance and provision separate service keys

**Files:**
- Create: `go/tools/cmd/agentvault/servicesecrets.go`
- Create: `go/tools/cmd/agentvault/servicesecrets_test.go`
- Modify: `go/tools/cmd/agentvault/secretinput.go`, `secretinput_test.go`
- Modify: `go/tools/cmd/agentvault/owner.go`, `owner_test.go`
- Modify: `go/tools/cmd/agentvault/control.go`, `control_test.go`
- Modify: `go/tools/cmd/agentvault/demo.go`, `demo_test.go`
- Modify: `go/tools/cmd/agentvault/up.go`, `up_test.go`
- Modify: `go/tools/cmd/agentvault/config.go`, `config_test.go`
- Modify: `go/tools/cmd/agentvault/main.go`, relevant command tests
- Modify: `go/tools/cmd/agentvault-gateway/main.go`, `main_test.go`
- Modify: `scripts/agentvault-up.sh`
- Modify: `scripts/x402-server.sh`
- Modify: `go/tools/cmd/agentvault/vendors_script_test.go`
- Modify: `go/tools/cmd/agentvault/readme_test.go` only for private-key source assertions; lifecycle copy waits for Task 8

**Interfaces:**
- Consumes: hidden Owner key, public instance config, Coston2 RPC, and versioned local service-secret file.
- Produces: no long-running Owner-key child, distinct Gateway/Vendor EOAs, non-mutating health, and finite `up` output.

- [ ] **Step 1: Write failing secret-boundary tests before refactoring key reads**

Add exact tests:

```go
func TestOwnerCommands_DoNotReadDeploymentPrivateKey(t *testing.T)
func TestOwnerCommands_PromptAndClearKeyBuffer(t *testing.T)
func TestDemo_PromptedOwnerKeyOnlyReachesForegroundDriver(t *testing.T)
func TestServiceSecrets_Create0600AndReuse(t *testing.T)
func TestServiceSecrets_KeysAndAddressesAreDistinct(t *testing.T)
func TestServiceSecrets_FileNeverContainsOwnerKey(t *testing.T)
func TestFundServiceKeys_TopsUpOnlyShortfallToOneC2FLR(t *testing.T)
func TestUp_RejectsPrivateKeyInKnownRepoEnvFiles(t *testing.T)
func TestUp_BackgroundChildEnvironmentsExcludeOwnerKey(t *testing.T)
func TestUp_GatewayAndVendorReceiveTheirOwnKeys(t *testing.T)
func TestUp_EndsWithNextMonitor(t *testing.T)
func TestGateway_MissingRelayKeyCannotFallback(t *testing.T)
func TestUpScript_HealthUsesGETWithoutRelay(t *testing.T)
func TestVendorScript_UsesVendorKeyNotDeploymentKey(t *testing.T)
```

Use sentinel keys and capture child environments in inert script fixtures. Assert the Owner sentinel occurs in no background marker, log, instance file, service-secret file, `.env`, or command argument.

- [ ] **Step 2: Run focused tests and preserve red evidence**

```bash
cd go/tools && go test ./cmd/agentvault ./cmd/agentvault-gateway -run 'OwnerCommands_|Demo_PromptedOwner|ServiceSecrets_|FundServiceKeys_|Up_RejectsPrivate|Up_Background|Up_GatewayAndVendor|Up_EndsWith|Gateway_Missing|UpScript_Health|VendorScript_Uses' -count=1 -v
```

Expected: FAIL against the current environment-based Owner key and fallback paths.

- [ ] **Step 3: Implement versioned service-secret storage**

Use:

```go
const serviceSecretsVersion = 1
const serviceGasTargetWei = 1_000_000_000_000_000_000

type serviceSecrets struct {
	SchemaVersion     int    `json:"schemaVersion"`
	GatewayPrivateKey string `json:"gatewayPrivateKey"`
	VendorPrivateKey  string `json:"vendorPrivateKey"`
}

func defaultServiceSecretsPath() string
func loadOrCreateServiceSecrets(path string, generate func() (*ecdsa.PrivateKey, error)) (serviceSecrets, error)
func (s serviceSecrets) validate(owner common.Address) error
```

Create `~/.agentvault` at `0700` and the file atomically at `0600`. Generate both keys with `crypto.GenerateKey`; reject equality among Owner/Gateway/Vendor addresses. Derive addresses from keys rather than storing separate address fields. Reject symlinks, unsafe modes, unknown schema, malformed keys, and partial files.

- [ ] **Step 4: Fund only the service-key shortfall in foreground Go code**

Define a test seam:

```go
type nativeFunder interface {
	BalanceAt(context.Context, common.Address, *big.Int) (*big.Int, error)
	Transfer(context.Context, *ecdsa.PrivateKey, common.Address, *big.Int) (common.Hash, error)
}

func ensureServiceFunding(ctx context.Context, f nativeFunder, ownerKey *ecdsa.PrivateKey, addresses []common.Address, target *big.Int) error
```

For each service address, read the balance and transfer only `target-balance` when positive. Wait for a successful receipt in production. This foreground operation may use the prompted Owner key; it must finish before background children start.

- [ ] **Step 5: Inject the prompted key explicitly into Owner commands**

Change:

```go
func newOwnerChainHandle(rpcURL string, ownerKey *ecdsa.PrivateKey) (*support.Support, error)
func newChainFunder(inst Instance, ownerKey *ecdsa.PrivateKey) (*chainFunder, error)
func newChainVaultController(inst Instance, ownerKey *ecdsa.PrivateKey) (*chainVaultController, error)
```

`fund`, `policy set`, `pause`, `unpause`, `withdraw`, `demo`, and `up` prompt at the last responsible moment, `defer cleanup()`, and never call `support.DefaultPrivateKey`. `credential mint`, `status`, `doctor`, and `mcp-config` remain keyless. The optional demo may pass the prompted Owner key as `DEPLOYMENT_PRIVATE_KEY` only to its synchronous foreground `x402-demo` child because that existing driver owns the demo's signing operations; it constructs a fresh child environment, waits for exit, and never exports the key to the shell or background services. `agentvault up --check` may prompt and perform read-only Owner/service balance checks, but it must not create service keys, fund accounts, start processes, or otherwise mutate state. Replace instructions telling users to export/source `DEPLOYMENT_PRIVATE_KEY` with hidden-prompt wording.

- [ ] **Step 6: Refactor `agentvault up` and its script boundary**

Before orchestration, scan only repository-root `.env` and `config/coston2/x402-demo.env`; reject non-empty assignments to private-key names listed in the approved spec. Empty template assignments remain allowed. Prompt once, validate/fund Owner and service accounts, then pass the Owner key to the foreground script through standard input—not environment or arguments—and pass only the public service-secret path as `AGENTVAULT_SERVICE_SECRETS_PATH`.

At script start use:

```bash
IFS= read -r KEY || die "Owner key was not supplied on protected stdin"
[[ "$KEY" =~ ^(0x)?[0-9a-fA-F]{64}$ ]] || die "Owner key is malformed"
```

Read Gateway/Vendor keys from the mode-checked service file. The reference server receives Vendor key as `PRIVATE_KEY`; Gateway receives Gateway key as `AGENTVAULT_RELAY_KEY`; proxy receives a fresh `PROXY_PRIVATE_KEY`; enclave/tunnel receive no private key. Never export `KEY`. Explicitly `unset DEPLOYMENT_PRIVATE_KEY` before starting any background child.

Replace the Gateway readiness POST with:

```bash
curl -sf "$GATEWAY_URL/health" >/dev/null
```

End human output with exactly `Next: agentvault monitor`; include the equivalent `next` field in JSON output without turning `up` into a persistent process.

- [ ] **Step 7: Run focused key/process tests under race**

```bash
cd go/tools && go test ./cmd/agentvault ./cmd/agentvault-gateway -race -count=1 -v
```

Expected: all tests PASS, including existing pause/withdraw/fund/demo/packaging tests. No test fixture sources an Owner key from repository `.env` as supported behavior.

- [ ] **Step 8: Run the inert packaging/key scripts**

```bash
./scripts/test-checkpoint1-packaging.sh
```

Expected: PASS with updated assertions for hidden Owner input, separate service keys, and `GET /health`; no live transaction is sent by this script.

- [ ] **Step 9: Run and record the complete hard Regression Gate**

Run every hard-gate command. Expected: all green, including the `agentvault demo` unit/component path in the Go suite. Append Task 5 execution notes.

- [ ] **Step 10: Commit the key-separation slice**

```bash
git add go/tools/cmd/agentvault/servicesecrets.go go/tools/cmd/agentvault/servicesecrets_test.go \
  go/tools/cmd/agentvault/secretinput.go go/tools/cmd/agentvault/secretinput_test.go \
  go/tools/cmd/agentvault/owner.go go/tools/cmd/agentvault/owner_test.go \
  go/tools/cmd/agentvault/control.go go/tools/cmd/agentvault/control_test.go \
  go/tools/cmd/agentvault/demo.go go/tools/cmd/agentvault/demo_test.go \
  go/tools/cmd/agentvault/up.go go/tools/cmd/agentvault/up_test.go \
  go/tools/cmd/agentvault/config.go go/tools/cmd/agentvault/config_test.go \
  go/tools/cmd/agentvault/main.go go/tools/cmd/agentvault/readme_test.go \
  go/tools/cmd/agentvault/vendors_script_test.go \
  go/tools/cmd/agentvault-gateway/main.go go/tools/cmd/agentvault-gateway/main_test.go \
  scripts/agentvault-up.sh scripts/x402-server.sh \
  docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git commit -m "feat: isolate owner and service process keys"
```

Review `git diff --cached --name-only` before committing; exclude unrelated files and commit only if authorized.

**Task 5 execution notes — 2026-08-12T13:43:23+02:00:**

- RED: the focused boundary suite failed because service-secret storage/funding, repo-key rejection, stdin-only orchestration, separate background keys, and finite `Next: agentvault monitor` output did not exist.
- GREEN: full `agentvault` and Gateway suites passed under race, including existing `up --check`, fresh/reuse orchestration harnesses, env restoration, fund/control/demo components, and the new Owner/service boundary tests.
- Service identity evidence: versioned Gateway/Vendor keys are generated once, distinct from each other and the Owner, atomically stored under a mode-`0700` directory/mode-`0600` file, reused on restart, and topped up only by the shortfall to 1 C2FLR in foreground code.
- Process evidence: Owner commands now accept an explicitly prompted key instead of `support.DefaultPrivateKey`; `up` sends it to the foreground script on stdin, while Gateway and Vendor background commands receive their own service keys. The proxy still receives an independently generated ephemeral key. The branded demo keeps its existing foreground driver behavior via a fresh scrubbed child environment.
- Script evidence: the Gateway readiness probe is now non-mutating `GET /health`; the Vendor server consumes `AGENTVAULT_VENDOR_KEY`; inert script harnesses passed without live Docker, networking, or transactions. Human output ends with `Next: agentvault monitor`, with the same JSON `next` field.
- Packaging checkpoint PASS. Hard Regression Gate: main Go race suite PASS; tools Go race suite PASS; Foundry 59 passed / 0 failed / 0 skipped; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun. No Coston2 state was mutated.
- Commit step intentionally skipped: Liam prohibited commits and pushes for this execution.

---

### Task 6: Add the shared scrubbed Codex and Claude Code launcher

**Files:**
- Create: `go/tools/cmd/agentvault/agent.go`
- Create: `go/tools/cmd/agentvault/agent_test.go`
- Modify: `go/tools/cmd/agentvault/main.go`
- Modify: `go/tools/cmd/agentvault/mcpconfig.go`
- Modify: `go/tools/cmd/agentvault/mcpconfig_test.go`

**Interfaces:**
- Consumes: public `Instance`, hidden Credential, installed `codex` or `claude`, and the `agentvault-mcp` binary.
- Produces: `agentvault agent start --client codex|claude`, structured registration args, and identical forbidden-secret environment proofs.

- [ ] **Step 1: Write failing command/argument/environment tests**

Add exact tests:

```go
func TestCommandTree_HasAgentStart(t *testing.T)
func TestAgentStart_AcceptsCodexAndClaudeOnly(t *testing.T)
func TestRegistrationArgs_CodexMatchInstalledCLIShape(t *testing.T)
func TestRegistrationArgs_ClaudeMatchInstalledCLIShape(t *testing.T)
func TestAgentStart_CodexRegistrationAndClientHaveScrubbedEnv(t *testing.T)
func TestAgentStart_ClaudeRegistrationAndClientHaveScrubbedEnv(t *testing.T)
func TestAgentStart_ForbiddenParentVariableFailsBeforeChild(t *testing.T)
func TestAgentStart_CredentialOnlyInRegistrationArgsAndMCPConfig(t *testing.T)
func TestAgentStart_KnownRepoPrivateKeyFileFailsBeforeChild(t *testing.T)
func TestAgentStart_PreservesWorkingDirectory(t *testing.T)
func TestMCPConfig_ExistingClaudeAndCodexRenderingUnchanged(t *testing.T)
func TestAgentStart_CursorIsDeferred(t *testing.T)
```

The fake runner must capture every child name, argument, environment entry, and directory. Seed the parent with every forbidden variable plus unrelated sentinels. For accepted runs, seed only allowed/auth variables and assert exact equality with the approved allowlist.

- [ ] **Step 2: Run tests and preserve red evidence**

```bash
cd go/tools && go test ./cmd/agentvault -run 'TestCommandTree_HasAgent|TestAgentStart_|TestRegistrationArgs_|TestMCPConfig_Existing' -count=1 -v
```

Expected: FAIL because the launcher and structured args do not exist.

- [ ] **Step 3: Extract structured registration argument builders**

Implement:

```go
func registrationCommand(client string, inst Instance, credential, binPath string) (string, []string, error)
```

For Codex produce:

```text
codex mcp add agentvault --env NAME=VALUE ... -- /absolute/path/agentvault-mcp
```

For Claude produce:

```text
claude mcp add agentvault -s local -e NAME=VALUE ... -- /absolute/path/agentvault-mcp
```

Build argument slices directly; do not invoke a shell. Keep the existing `renderCodexConfig` and `renderClaudeConfig` output byte-compatible by rendering from the same `mcpEnvVars` source.

- [ ] **Step 4: Implement allowlist and fail-closed contamination checks**

Define these exact name sets:

```go
var commonClientEnv = []string{
	"HOME", "PATH", "SHELL", "TERM", "COLORTERM", "LANG", "LC_ALL", "LC_CTYPE",
	"TMPDIR", "USER", "LOGNAME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "NO_COLOR",
}
var codexClientEnv = []string{"CODEX_HOME", "OPENAI_API_KEY"}
var claudeClientEnv = []string{"CLAUDE_CONFIG_DIR", "ANTHROPIC_API_KEY"}
var forbiddenClientEnv = []string{
	"DEPLOYMENT_PRIVATE_KEY", "DEPLOYMENT_PTE_KEY", "AGENTVAULT_OWNER_KEY", "OWNER_PRIVATE_KEY",
	"AGENTVAULT_RELAY_KEY", "AGENTVAULT_VENDOR_KEY", "AGENTVAULT_CREDENTIAL", "PRIVATE_KEY",
	"PROXY_PRIVATE_KEY", "FOUNDRY_PRIVATE_KEY", "MNEMONIC",
}
```

Implement:

```go
func buildClientEnv(client string, parent []string) ([]string, error)
func rejectKnownRepoSecretFiles(repoRoot string) error
```

Parse parent entries with `strings.Cut(entry, "=")`; if a forbidden name is present with any non-empty value, return an error before removing/registering/starting anything. Copy only set variables in the applicable allowlist and sort by name for deterministic tests. Do not copy `AGENTVAULT_CREDENTIAL` into the registration subprocess environment or final client environment.

- [ ] **Step 5: Implement one runner with client-specific registration**

Use a testable runner:

```go
type childRunner interface {
	Run(ctx context.Context, name string, args, env []string, dir string, stdin io.Reader, stdout, stderr io.Writer) error
}
```

For the selected client:

1. validate executable and `agentvault-mcp` paths;
2. load public `Instance`;
3. reject contaminated env/known repo files;
4. prompt for Credential without echo and clear its mutable buffer after registration args are constructed;
5. best-effort remove only the local `agentvault` MCP entry (`codex mcp remove agentvault`; `claude mcp remove -s local agentvault`), tolerating only the documented not-found result;
6. run the exact structured add command under the scrubbed environment;
7. start `codex` or `claude` with no added flags, same scrubbed environment, inherited terminal streams, and the caller's working directory.

The final client blocks interactively until it exits. The launcher states the honest claim: it does not supply Owner/infra keys; it is not a same-user sandbox.

- [ ] **Step 6: Run fake-child environment proofs under race**

```bash
cd go/tools && go test ./cmd/agentvault -run 'TestAgentStart_|TestRegistrationArgs_|TestMCPConfig_' -race -count=1 -v
```

Expected: PASS for both Codex and Claude. Cursor is rejected by `agent start` with explicit deferred wording while existing Cursor `mcp-config` tests remain green.

- [ ] **Step 7: Run read-only installed-CLI shape checks**

```bash
codex mcp add --help >/dev/null
codex mcp remove --help >/dev/null
claude mcp add --help >/dev/null
claude mcp remove --help >/dev/null
```

Expected: all commands exit 0. These are read-only help calls; do not change live client configuration in this step.

- [ ] **Step 8: Run and record the complete hard Regression Gate**

Run every hard-gate command. Expected: all green; append Task 6 execution notes.

- [ ] **Step 9: Commit both required launchers together**

```bash
git add go/tools/cmd/agentvault/agent.go go/tools/cmd/agentvault/agent_test.go \
  go/tools/cmd/agentvault/main.go \
  go/tools/cmd/agentvault/mcpconfig.go go/tools/cmd/agentvault/mcpconfig_test.go \
  docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git commit -m "feat: launch Codex and Claude with scrubbed environments"
```

Codex and Claude land in the same required slice. Commit only if authorized.

**Task 6 execution notes — 2026-08-12T13:46:53+02:00:**

- RED: the launcher test suite failed because `agent start`, structured registration arguments, the allowlist, and the child-runner seam did not exist.
- GREEN: Codex and Claude tests passed together under race. Both use one launcher and identical contamination checks; Cursor is explicitly deferred by this command while existing Cursor `mcp-config` remains available.
- Environment evidence: every registration/remove/client child receives a deterministic sorted allowlist only. Any non-empty Owner, relay, Vendor, proxy, generic private-key, mnemonic, or ambient Credential variable aborts before the first child. Unrelated parent variables are dropped; auth/config vars are client-specific; working directory is preserved.
- Registration evidence: Codex uses `mcp add agentvault --env ... -- /absolute/agentvault-mcp`; Claude uses `mcp add agentvault -s local -e ... -- /absolute/agentvault-mcp`. Credential exists only in structured registration arguments/MCP config, never child ambient env. The launcher prints the honest same-user limitation.
- Installed CLI shape checks: `codex mcp add/remove --help` and `claude mcp add/remove --help` all exited 0 without configuration mutation.
- Hard Regression Gate: main Go race suite PASS; tools Go race suite PASS; Foundry 59 passed / 0 failed / 0 skipped; packaging checkpoint PASS; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun. No Coston2 state was mutated.
- Commit step intentionally skipped: Liam prohibited commits and pushes for this execution.
- Pre-live corrective TDD (2026-08-12T14:01:06+02:00): a focused real-runner test proved child stderr was streamed but absent from the returned error, which could make a first launch abort when the MCP registration did not yet exist. `execChildRunner` now tees stderr to the caller and a bounded error buffer, preserving the CLI's documented not-found text for the existing best-effort removal rule. The focused launcher suite passed under race and the complete hard Regression Gate remained green.

---

### Task 7: Make `agentvault policy set` verify its FCC acceptance envelope

**Files:**
- Modify: `go/tools/cmd/agentvault/owner.go`
- Modify: `go/tools/cmd/agentvault/owner_test.go`

**Interfaces:**
- Consumes: `fccutils.VerifyActionResponse`, the set-policy instruction ID, and current Vault `activeMachine`.
- Produces: policy acceptance reported as known only after native envelope, ID, and current-machine verification.

- [ ] **Step 1: Upgrade the policy-set fixture to return signed native responses**

Extend `policySetter` and its fake:

```go
type policySetter interface {
	PolicyEpoch(context.Context) (uint64, error)
	ActiveMachine(context.Context) (common.Address, error)
	SetPolicy(context.Context, []byte) (common.Hash, bool, error)
}
```

Change the proxy fixture to accept instruction ID, chain ID, signer key, status, and log; set `ActionResult.ID` and sign with the Task 1 recipe. Keep `Log` only as an unsigned fixture field.

- [ ] **Step 2: Add failing acceptance-verification tests**

Add:

```go
func TestPolicySet_VerifiesEnvelopeBeforeAcceptance(t *testing.T)
func TestPolicySet_RejectsUnsignedResponse(t *testing.T)
func TestPolicySet_RejectsWrongInstructionID(t *testing.T)
func TestPolicySet_RejectsWrongCurrentMachine(t *testing.T)
func TestPolicySet_RejectsTamperedStatus(t *testing.T)
func TestPolicySet_SignedRejectionDoesNotTrustLog(t *testing.T)
func TestPolicySet_TimeoutIsNotAccepted(t *testing.T)
```

In the success test, assert `ActiveMachine` is read and verification completes before the returned epoch is considered accepted. In the signed rejection test, assert the error identifies verified status 0 but does not repeat the unsigned `Log` sentinel.

- [ ] **Step 3: Run tests and preserve red evidence**

```bash
cd go/tools && go test ./cmd/agentvault -run '^TestPolicySet_' -count=1 -v
```

Expected: new verification tests FAIL against the current status-only trust.

- [ ] **Step 4: Implement current-machine read and verification-before-status**

Add `activeMachine` to `ownerVaultABI` and implement `chainPolicySetter.ActiveMachine`. After polling, execute:

```go
activeMachine, err := ps.ActiveMachine(ctx)
if err != nil { return 0, fmt.Errorf("read current activeMachine: %w", err) }
if _, err := fccutils.VerifyActionResponse(resp, fccutils.VerifyActionResponseOptions{
	ChainID: uint64(chainID), InstructionID: instrID, ActiveMachine: activeMachine,
}); err != nil {
	return 0, fmt.Errorf("verify policy acceptance: %w", err)
}
if resp.Result.Status != 1 {
	return 0, fmt.Errorf("enclave rejected the policy (verified status %d)", resp.Result.Status)
}
```

Do not print or trust `Result.Log`. Preserve timeout/revert error paths as failed/unknown, never accepted.

- [ ] **Step 5: Run focused policy and verifier tests**

```bash
cd go/tools && go test ./cmd/agentvault ./pkg/fccutils -run 'TestPolicySet_|TestVerifyActionResponse_' -race -count=1 -v
```

Expected: all selected tests PASS.

- [ ] **Step 6: Run and record the complete hard Regression Gate**

Run every hard-gate command. Expected: all green; append Task 7 execution notes.

- [ ] **Step 7: Commit the verified policy-acceptance slice**

```bash
git add go/tools/cmd/agentvault/owner.go go/tools/cmd/agentvault/owner_test.go \
  docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git commit -m "fix: verify policy acceptance envelopes"
```

Commit only if authorized.

**Task 7 execution notes — 2026-08-12T13:49:09+02:00:**

- RED: focused policy-set tests failed because the setter exposed no `activeMachine` read and accepted an unsigned status-only proxy response.
- GREEN: the focused policy-set and shared FCC-verifier suites passed under race with signed native fixtures covering success, wrong instruction, wrong current machine, tampered status, unsigned responses, verified rejection, and timeout.
- Verification evidence: `agentvault policy set` now reads the current Vault `activeMachine`, verifies the native FCC envelope against Coston2 chain ID 114, the submitted instruction ID, and that machine, and only then treats status 1 as accepted. A signed status-0 response reports verified rejection without trusting or echoing unsigned `Result.Log`.
- Hard Regression Gate: main Go race suite PASS; tools Go race suite PASS; Foundry 59 passed / 0 failed / 0 skipped; packaging checkpoint PASS; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun. No Coston2 state was mutated.
- Commit step intentionally skipped: Liam prohibited commits and pushes for this execution.

---

### Task 8: Update the approved product contract and prove both live clients

**Files:**
- Modify: `README.md`
- Modify: `docs/JOURNEY_PLAN.md`
- Modify: `docs/REQUIREMENTS.md`
- Modify: `docs/MCP_SERVER.md`
- Modify: `docs/PROMPTS.md`
- Modify after evidence exists: `docs/EXECUTION_PLAN.md`
- Modify: `go/tools/cmd/agentvault/readme_test.go`
- Modify: `scripts/test-checkpoint1-packaging.sh`
- Create evidence artifacts under: `docs/superpowers/evidence/2026-08-12-owner-terminal/`

**Interfaces:**
- Consumes: all required implementation slices and their green regression records.
- Produces: exact Journey/ONB changes, cold-user instructions, one canonical connected lab, one same-attempt decline through each supported client, and final evidence.

- [x] **Step 1: Write failing documentation-contract tests**

Add tests named:

```go
func TestREADME_OwnerAndAgentLifecycle(t *testing.T)
func TestREADME_CodexAndClaudeLaunchersRequiredCursorDeferred(t *testing.T)
func TestREADME_NoOwnerKeyExportOrSourceInstruction(t *testing.T)
func TestREADME_ConnectedMonitorIsCanonicalDemoOptional(t *testing.T)
func TestJourney7_SameAttemptOwnerReveal(t *testing.T)
func TestRequirements_OwnerJournalCorrelationVerificationAndIsolation(t *testing.T)
```

They must require the exact commands `agentvault monitor`, `agentvault agent start --client codex`, and `agentvault agent start --client claude`; forbid instructions to export/source `DEPLOYMENT_PRIVATE_KEY`; require the same public attempt handle and verification-before-decryption; and preserve MCP-03/05/06 and GW-03's flat Agent boundary.

Update the inert packaging script assertions to require `GET /health`, separate service-key wording, and the new finite `up` next step.

- [x] **Step 2: Run documentation tests and preserve red evidence**

```bash
cd go/tools && go test ./cmd/agentvault -run 'TestREADME_|TestJourney7_|TestRequirements_' -count=1 -v
cd ../.. && ./scripts/test-checkpoint1-packaging.sh
```

Expected: FAIL on the current onboarding text; product code remains green.

- [x] **Step 3: Apply only the approved Journey 7 deltas**

Update §7 exactly as approved:

- 7.1: finite `up`, infrastructure remains running, final monitor instruction;
- 7.3: required scrubbed Codex and Claude launch paths; Cursor deferred;
- 7.4: `agentvault demo` optional shortcut;
- 7.5: same public `attempt_id`, flat Agent decline, verified Owner detail for that connected attempt.

Do not change unrelated journeys or reopen singleton/Coston2/SIMULATED/USDT0 decisions.

- [x] **Step 4: Apply only the approved requirement deltas**

Preserve ENC-17/18, MCP-03/05/06, GW-03/04, and DASH-14/15 while clarifying the additive Owner-only storage path. Amend only the named ONB requirements from the approved design and add:

```text
ONB-14 Bounded Owner-event journal
ONB-15 Operational attempt_id ↔ instructionId correlation
ONB-16 Verified Owner monitor before decryption
ONB-17 Owner/service/agent process-level secret hygiene
```

Each uses EARS-style observable language and includes the 256 cap, modes, corrupt/restart/conflict behavior, current-machine limitation, Codex/Claude parity, and honest same-user claim. Do not make PAID verification an ONB-14–17 acceptance blocker.

- [x] **Step 5: Update cold-user documentation and prompts**

README lifecycle must be:

```text
Owner: agentvault up → fund → credential mint → policy set → monitor
Agent: agentvault agent start --client codex
   or: agentvault agent start --client claude
```

Lead with SIMULATED/Coston2 disclosure. Explain hidden Owner/Credential prompts, service keys, latest-256 retention, current-machine rotation limitation, `AUTHORIZED` versus verified PAID, and exact process-hygiene claim. Make the connected four-rule lab canonical; retain `agentvault demo` as an optional deterministic shortcut. Update `docs/MCP_SERVER.md` from manual registration toward the supported launcher while retaining low-level Codex/Claude registration reference. Update prompts without exposing rule values to the coding agent.

- [x] **Step 6: Run docs/package tests and the complete hard Regression Gate before live work**

```bash
(cd go/tools && go test ./cmd/agentvault -race -count=1)
./scripts/test-checkpoint1-packaging.sh
```

Then run every Regression Gate command. Expected: all green. If docs or packaging broke the existing demo, stop and correct this slice before any live Coston2 action.

- [x] **Step 7: Prepare a fresh evidence directory without exposing secrets**

Create `docs/superpowers/evidence/2026-08-12-owner-terminal/` with mode `0700`. Store only terminal transcripts with key/Credential values redacted, public addresses, attempt/instruction IDs, transaction hashes, test summaries, and process-variable-name checks. Never copy the service-secret file, Owner input, Credential, ciphertext decryption key, or full process environments into the repository.

**Task 8 pre-live execution notes — 2026-08-12T14:01:06+02:00:**

- RED: the new documentation-contract suite failed on the old same-shell Owner-key flow, missing monitor lifecycle, missing Codex/Claude launcher contract, old demo primacy, and absent ONB-14–17. The packaging assertions also initially failed because their new service-key patterns named the wrong internal shell variables; the assertions were corrected to match the already-implemented dedicated `GATEWAY_KEY` and `VENDOR_KEY` wiring.
- GREEN: README, Journey 7, requirements, MCP reference, prompts, and packaging assertions now pass. The canonical lifecycle is finite Owner setup ending in monitor plus a separate scrubbed Codex or Claude Agent terminal; Cursor is explicitly deferred; the connected same-attempt decline is canonical; the branded demo remains optional.
- Trust wording: docs preserve MCP-03/05/06 and GW-03/04, identify `attempt_id` correlation as operational metadata, require envelope → ID → current-machine → decrypt, document latest-256/corrupt/conflict/restart behavior, distinguish `AUTHORIZED` from verified `PAID`, and make only the honest same-user process-level claim.
- Evidence directory created mode `0700`; its instruction file is mode `0600` and contains no live identifiers or secrets. `docs/EXECUTION_PLAN.md` remains untouched until live evidence exists.
- Pre-live hard Regression Gate: main Go race suite PASS; tools Go race suite PASS; Foundry 59 passed / 0 failed / 0 skipped; packaging checkpoint PASS; protected manifest and protected git diff PASS with no output.
- Frozen spine remained unchanged. `validate-demo.sh` was not rerun or reinterpreted. No Coston2 state was mutated.
- Live Steps 8–12 are intentionally not started: they require Liam's explicit authorization before using keys, funds, or mutating Coston2.
- No commit or push was created.

**Task 8 live attempt — BLOCKED 2026-08-12T14:42:41+02:00:**

- Liam approved Steps 8–14 and explicitly waived the repository-`.env` relocation stop for this SIMULATED session. The temporary Owner value was loaded into one private in-memory shell, the repository Owner/proxy assignments were blanked without logging values, and `~/.agentvault` was tightened to mode `0700`.
- Readiness recovered after the old retained processes were stopped: Codex and Claude were installed, the Owner address was funded, the shared indexer accepted a connection after one bounded retry, all required ports were free, and the complete `up --check` preflight was green.
- Two hidden-prompt `agentvault up --reuse --mcp-client codex` attempts validated and reused the retained Phase-A deployment, prepared the dedicated service identities, started the local stack, and reached FCC machine registration. Both failed because the normal Coston2 proxy returned 404 for the availability result.
- One narrower foreground `post-build.sh` retry against the same second machine and current public tunnel failed at the identical availability-result boundary. Public instruction IDs and the redacted state check are recorded in `docs/superpowers/evidence/2026-08-12-owner-terminal/LIVE-BLOCKER.md`.
- Final read-only state: new machine `0x8D82C130b4bdF6BE73882607B065016e972B7866` remained status `1 (INITIALIZED)` and absent from the active TEE set; old machine `0xa4172235C36178B96abff41Cdb8DEC4f4eC93Be5` remained the sole active member. Pinning or continuing would not produce valid current-machine acceptance evidence.
- The partial Docker stack was stopped and ports 3402/6674/8790 were verified free. No Credential, policy update, connected Codex/Claude attempt, process-boundary claim, journal restart/corruption claim, final Regression Gate, or `docs/EXECUTION_PLAN.md` evidence update was performed.
- Stop rule applied: this is an external live FCC blocker after three consistent failures, not a code regression or a frozen-spine exception. No commit or push was created; optional PAID remains unstarted.

#### Task 8 resumed live execution notes — 2026-08-12

- Recovery succeeded with the documented retry path. The replacement machine `0x3a72f095DB1cF38cA72C38f950270bE428c87b87` reached status `2 (PRODUCTION)`, entered the active TEE set, and was pinned through the normal paused rotation path. The retained Vault remained unpaused.
- The hidden-input Owner lifecycle completed through fund, credential mint, verified policy set, and persistent monitor. Policy resets advanced through epochs 6, 7, and 8 without exposing raw Owner or Credential values.
- The connected Codex lab proved all four intended same-attempt declines. Public attempt/instruction pairs and verified rule IDs are recorded in `docs/superpowers/evidence/2026-08-12-owner-terminal/LIVE-BLOCKER-CLAUDE-LIMIT.md`.
- A concurrent Codex burst created several incomplete Gateway journal records. None were auto-resubmitted. Gateway restart converted retained `PENDING` records to explicit `UNCERTAIN`, preserving the approved fail-closed crash rule. Separate single-request turns completed the rate-limit proof.
- The dedicated Gateway gas-only account required one bounded 1 C2FLR top-up after nine FCC submissions. No Vault funds were withdrawn and no policy or verification rule was weakened.
- Live Claude first-run exposed an additive launcher defect: the installed CLI reports a missing prior registration as `No MCP server named`, which the launcher did not classify as idempotent absence. A failing focused test was added, the smallest classifier fix landed outside the frozen spine, focused race tests passed, and the complete hard Regression Gate returned green.
- Real Claude Code `v2.1.220` then launched with a scrubbed environment and registered the AgentVault MCP server. Variable-name evidence passed for launcher, Claude, and MCP; the Credential name existed only on MCP.
- Claude stopped before an MCP call because the signed-in account had reached its weekly limit, with reset shown as 20:00 Europe/Zagreb. Step 10 therefore remains blocked and no Claude acceptance is claimed. The retained stack remains healthy. No commit/push or optional PAID work occurred.
- Liam authorized Codex-only interim acceptance while the Claude account limit remains in force. The remaining infrastructure variable-name audit passed for Gateway, both Vendors, proxy, enclave, and tunnel; repository `.env` and `config/coston2/x402-demo.env` contained no nonempty private-key assignments.
- Gateway restart/reload and corrupt-record isolation passed. A fresh monitor reloaded retained verified Codex declines with their original attempt/instruction IDs. Malformed attempt `c88378addbecdf52b88b8bb98daf37e4` rendered `UNAVAILABLE` without affecting the intact verified record, then moved to a mode-`0700` quarantine directory; the valid mode-`0600` record remained byte-identical to its external mode-`0600` backup.
- The final interim hard Regression Gate passed: both Go module suites under `-race`, Foundry 59/59, packaging checkpoint, protected manifest, and frozen-spine git diff. `validate-demo.sh` was not refreshed or reinterpreted.
- The redacted Codex-complete package is `docs/superpowers/evidence/2026-08-12-owner-terminal/INTERIM-CODEX-ACCEPTANCE.md`. Claude live decline remains explicitly deferred, not accepted. Step 15 remains unstarted; no commit or push exists.

- [x] **Step 8: Rehearse the Owner lifecycle on the retained instance**

With Liam present, run from a clean shell that has not sourced repository secrets:

```bash
agentvault up --reuse
agentvault fund 1000000
agentvault credential mint
agentvault policy set --max 0.15 --budget 0.35 --seconds 3600 --rate 4 --vendor "$VENDOR" --credential-digest "$CREDENTIAL_DIGEST"
agentvault monitor
```

The quoted shell variables contain only the public Vendor address and public credential digest. The raw Owner key and Credential enter only hidden prompts. Do not export the raw Credential as `CREDENTIAL`; the launcher will prompt for it later. Expected: `up` ends with `Next: agentvault monitor`; monitor shows SIMULATED/Coston2, Vault state, current machine, unknown retained policy acceptance, and latest-256 disclosure.

- [x] **Step 9: Prove the canonical connected Codex lab**

From a clean Agent terminal:

```bash
agentvault agent start --client codex
```

Use the public, policy-blind four-rule prompts from `docs/PROMPTS.md`. Capture one full four-rule connected lab. For every decline, record the Agent's flat JSON and Owner event. For the judge-path decline assert by machine-readable extraction that:

```text
agent.attempt_id == owner.attempt_id
owner.instructionId == owner.actionResponse.result.id
owner.verification == VERIFIED
owner.failedRuleIds contains the intended rule ID
```

The Agent transcript must contain no FCC instruction ID, rule, budget/counter/policy value, ciphertext, signature, or Owner payload. The machine-readable comparison reads the Owner monitor's redacted JSON evidence, not the journal's raw signed ciphertext.

- [ ] **Step 10: Reset policy counters and prove the same path through Claude Code — DEFERRED (weekly account limit)**

Re-run the same `agentvault policy set` command in the Owner terminal to create the next verified epoch. Start a second monitor process for the new session if needed, then start:

```bash
agentvault agent start --client claude
```

Trigger at least one connected policy decline using a policy-blind prompt. Capture the same equality/verification assertions. This must be a real Claude Code request, not only a renderer test. The four-rule lab need not be repeated in full because Codex already supplied the canonical lab.

- [x] **Step 11: Capture process-boundary evidence without recording secret values**

Identify Gateway, Vendor, proxy, enclave, tunnel, MCP, Codex, and Claude PIDs. For each process, inspect variable names and write only PASS/FAIL assertions to the evidence report:

```text
Owner key variable names absent from every long-running process
Gateway key name present only on Gateway
Vendor PRIVATE_KEY present only on Vendor
PROXY_PRIVATE_KEY present only on proxy
AGENTVAULT_CREDENTIAL present only on MCP
no infrastructure/Owner key name present on Codex or Claude
```

Also run the known repository-file preflight and record that `.env` and `config/coston2/x402-demo.env` contain no private-key assignment. Do not save `ps eww` output itself.

Because Codex and Claude runs are sequential, capture the Codex PID assertions while Codex/MCP is running and the Claude assertions while Claude/MCP is running. Do not claim both clients were simultaneously resident.

- [x] **Step 12: Prove restart reload and corrupt-record isolation**

Stop only the owned Gateway process using its exact PID, then restart the Gateway with the same public instance config, service-key file, and journal directory under its approved scrubbed service environment. Do not stop or redeploy the Vault/enclave. Restart `agentvault monitor` and prove the retained decline renders with the same attempt/instruction IDs.

For corruption evidence, copy one valid record to a mode-`0600` backup outside the journal, create one new randomly named malformed attempt file atomically in the journal, and show that monitor renders that new ID `UNAVAILABLE` while the intact decline remains verified. Move the malformed record into a mode-`0700` quarantine directory afterward; do not delete or overwrite the valid record.

- [x] **Step 13: Run the final complete hard Regression Gate**

Run every hard-gate command in the Regression Gate after all live evidence capture. Expected: all green and protected trees unchanged. Record the separate live connected Agent/Owner acceptance evidence from Steps 8–12; do not require a branded-demo refresh. Append Task 8 execution notes.

- [x] **Step 14: Record exact Codex-only interim evidence in `docs/EXECUTION_PLAN.md`**

Record command/exit summaries, public Vault/machine/service addresses, both client names, public attempt/instruction IDs, relevant Coston2 request transaction hashes, journal restart/corruption results, process-boundary PASS assertions, limitations, and links to redacted artifacts. State explicitly:

```text
attempt_id correlation is operational metadata
verification used the current activeMachine
same-user malicious-process isolation is not claimed
full PAID verification was not required for Journey 7.5
```

Do not record secrets or decrypted policy values beyond the demonstrated rule ID and public demo amount/payee already visible in the Owner transcript.

- [ ] **Step 15: Commit documentation and evidence only after the live proof is green**

```bash
git add README.md docs/JOURNEY_PLAN.md docs/REQUIREMENTS.md docs/MCP_SERVER.md docs/PROMPTS.md docs/EXECUTION_PLAN.md \
  go/tools/cmd/agentvault/readme_test.go scripts/test-checkpoint1-packaging.sh \
  docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md
git add docs/superpowers/evidence/2026-08-12-owner-terminal
git commit -m "docs: prove connected owner monitor journey"
```

Before committing, inspect every staged evidence file for secrets and commit only if authorized.

---

### Deferred follow-on: Optional PAID completion — cut by default

**Default decision:** Stop after Task 8. The approved demo MVP is complete when both supported connected clients produce the same-attempt verified decline. Do not start PAID work merely because time remains in the session.

The current approved journal does not retain independently sourced expected settlement terms, so a callback carrying only a transaction hash cannot prove an exact Vault → payee/value USDT0 transfer for that attempt. Adding payee/value fields would expand the versioned journal contract. If Liam explicitly authorizes this follow-on after reviewing Task 8 evidence, first amend the dated design with that narrow schema addition; otherwise defer it.

If authorized, use a separate plan that preserves these minimum checks:

- failing tests first for `AUTHORIZED`, reported-unverified settlement, successful receipt, exact USDT0 `Transfer(Vault,payTo,value)`, wrong token/from/to/value, failed receipt, missing/malformed hash, callback loss, duplicate callback, and attempt/instruction mismatch;
- `agentpay` reports settlement only after Vendor HTTP 200, keyed by both attempt and instruction IDs;
- Gateway accepts a report only for an existing matching terminal record;
- the local report remains operational metadata;
- monitor renders `PAID — VERIFIED` only after independent Coston2 receipt/log verification, otherwise `AUTHORIZED` or `PAID — UNVERIFIED`;
- existing MCP PAID shape remains byte-compatible;
- the complete hard Regression Gate runs green before and after the optional slice;
- no frozen-spine file changes.

---

## Critical path, safe parallelism, and stop points

The sequential critical path is Tasks 0 → 1 → 2 → 3 → 4 → 5 → 6 → 7 → 8. Task 3 is the only wire cutover and cannot be split. Task 4 closes the judge-facing feature. Tasks 5–7 close required trust and onboarding claims. Task 8 supplies the authority-text and live evidence gate.

Within a task, test fixture preparation may be reviewed in parallel, but only one writer may modify the shared working tree. Do not parallelize Tasks 3–7: they overlap command, Gateway, and onboarding files and each depends on the prior stable interfaces. Documentation drafting for Task 8 may begin read-only after Task 4, but it must not be written until Tasks 5–7 are green so the README describes the implemented behavior.

Stop immediately when:

- Task 0 or any repeated Regression Gate is red;
- a frozen-spine edit appears necessary;
- the atomic cutover cannot keep all three participants green together;
- the monitor cannot verify before decrypting;
- either required client cannot be launched without Owner/infrastructure keys;
- live evidence contradicts the approved process-isolation or correlation claim.

The first schedule cut is Task 9. No required decline, key-boundary, Codex, Claude, policy-verification, regression, or evidence task may be traded for success-path polish.
