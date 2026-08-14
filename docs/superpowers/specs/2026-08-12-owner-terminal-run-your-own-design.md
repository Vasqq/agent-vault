# AgentVault Run-Your-Own Owner Terminal — Demo Design

**Date:** 2026-08-12  
**Status:** Approved by Liam (2026-08-12)  
**Scope:** Coston2, SIMULATED, connected-agent demo MVP

## 1. Decision and success criterion

AgentVault will add a persistent `agentvault monitor` command backed by a bounded, Gateway-owned local ciphertext journal. The existing MCP `attempt_id` will travel as public correlation metadata from MCP through `agentpay` to the Gateway. For a connected-agent policy decline:

- the Agent terminal receives only `DECLINED` and the public `attempt_id`;
- the Owner terminal displays the same `attempt_id`, the FCC `instructionId`, verification state, and—only after verification—the decrypted `payTo`, `usd`, and `failedRuleIds` from the FCC result.

This same-attempt contrast is the demo MVP. A feature that does not help produce or protect this evidence is secondary.

The accepted architecture is:

- `agentvault up` remains finite and directs the Owner to `agentvault monitor`;
- the Gateway journal is the primary Owner-event transport;
- `agentvault monitor` is the persistent Owner view;
- both Codex and Claude Code are required launch clients;
- Cursor is deferred;
- the implementation remains additive to `go/tools` and does not modify `go/pkg/x402`, `contracts/`, or `go/internal/extension`.

## 2. Product and trust claims

The demo may claim:

> AgentVault's launcher does not supply the Owner signing key or infrastructure service keys to the coding-agent or MCP child processes. Policy decline detail remains encrypted in the local journal and is shown only after the Owner monitor verifies the FCC result and decrypts it with the Owner-monitoring key.

The demo must also say:

> This is process-level secret hygiene for a SIMULATED testnet demo, not a sandbox against a malicious process running as the same OS user. A same-user process may be able to inspect readable files, debugger interfaces, or sibling-process state allowed by the host OS.

The design does not claim that:

- file mode `0600` isolates data from another process running as the same OS user;
- `attempt_id` is cryptographically bound to an FCC result or settlement;
- a local journal mapping creates a spending or authorization guarantee;
- `ActionResult.Log`, operation metadata, or every serialized envelope field is signed;
- the demo provides production confidentiality, remote attestation, multi-user isolation, or a malicious-agent sandbox;
- model reasoning is revealed. The UI term is **policy decision detail**.

## 3. Exact terminal and process lifecycle

### 3.1 Owner terminal

The supported sequence is:

```text
agentvault up
agentvault fund ...
agentvault credential mint
agentvault policy set ...
agentvault monitor
```

`agentvault up` performs setup and orchestration, leaves the enclave/proxy, Gateway, Vendor, and tunnel running, and exits with:

```text
Next: agentvault monitor
```

When an Owner signing key is needed, the Owner CLI obtains it through a hidden prompt into a mutable byte buffer. It does not write the raw key to the repository `.env`, the instance file, the event journal, shell startup files, client configuration, or command-line arguments. A short-lived foreground operation may hold it in memory long enough to sign or fund the requested operation, then overwrites the input buffer and releases its references. This is best-effort in-process handling, not a claim that the Go runtime or OS leaves no transient memory copy.

`agentvault policy set` derives the monitoring public key with the existing `ownerMonitorKey` derivation and embeds that key in the encrypted policy. It must verify the returned native FCC envelope before reporting policy acceptance as known.

`agentvault monitor` prompts for the Owner key without echo, derives the same monitoring private key in memory, and overwrites the mutable raw-key input buffer as soon as derivation completes. The derived key remains only in the monitor process memory for the monitoring session. The monitor does not require or receive a signing operation after startup.

### 3.2 Agent terminal

The supported launch commands are:

```text
agentvault agent start --client codex
agentvault agent start --client claude
```

Both routes use one launcher implementation with client-specific registration and executable arguments. The launcher:

1. loads only public instance configuration;
2. obtains the Credential through hidden input if it is not already present in the client's local MCP configuration;
3. rejects a contaminated parent environment when a forbidden Owner or infrastructure variable is present;
4. constructs a new allowlisted environment rather than copying the parent environment and deleting selected names;
5. runs the existing client-specific MCP registration shape;
6. starts Codex or Claude Code with the same allowlisted environment policy.

The agent starts in the user's intended working directory. A clean environment is not permission isolation: the agent can still access workspace files available to the same OS user. Therefore the repository must not contain the Owner key or infrastructure service keys.

Before setup or agent launch, AgentVault checks the repository-root `.env` and `config/coston2/x402-demo.env` when present. A private-key assignment in either known runtime file is a hard failure with an instruction to remove it and use the hidden prompt/service-secret flow. This is a focused onboarding preflight, not a claim that AgentVault scans every file the same-user agent could read.

### 3.3 Background infrastructure

After `agentvault up` exits, the process and key allocation is:

| Process | May receive | Must not receive |
|---|---|---|
| Gateway | dedicated Gateway service key, public instance configuration, journal path | Owner signing key, Owner-monitoring key, Credential, Vendor key |
| Vendor/reference server | dedicated Vendor settlement service key, public server configuration | Owner signing key, Owner-monitoring key, Credential, Gateway key |
| Enclave service | public chain, proxy, and governance configuration | every private key and Credential |
| Proxy service | `PROXY_PRIVATE_KEY` generated for that proxy run and public chain configuration | Owner signing key, Owner-monitoring key, Credential, Gateway or Vendor key |
| Tunnel | local port and tunnel configuration | every private key and Credential |
| MCP server | Credential and public instance configuration | Owner signing key, monitoring key, Gateway/Vendor/proxy keys |
| Codex/Claude process | allowlisted client/auth/user environment | Owner signing key, monitoring key, Gateway/Vendor/proxy keys, MCP Credential as ambient child environment |
| Owner monitor | derived Owner-monitoring key in memory, public instance configuration, ciphertext journal | Gateway/Vendor/proxy keys, MCP Credential |

The Gateway and Vendor service keys are separate low-balance Coston2 EOAs. On first setup, AgentVault generates and stores them outside the repository in `~/.agentvault/service-secrets.json`, with directory mode `0700` and file mode `0600`. The file never contains the Owner key. Subsequent `up` runs reuse the same service identities. Setup funds only the shortfall to the configured demo balance target; the initial target is **1 C2FLR per service key**. These are operationally separated generic EOAs, not cryptographically restricted gas-only accounts.

The Gateway must not fall back to the Owner key when `AGENTVAULT_RELAY_KEY` is absent. Missing service-key configuration is a startup error. The Vendor must receive its own service key as the upstream `PRIVATE_KEY`, never `DEPLOYMENT_PRIVATE_KEY` sourced from the Owner environment.

The service-secret file has its own versioned schema:

```json
{
  "schemaVersion": 1,
  "gatewayPrivateKey": "0x-prefixed 32-byte private key",
  "vendorPrivateKey": "0x-prefixed 32-byte private key"
}
```

Public addresses are derived from the keys when read; they are not accepted as independent identity fields.

### 3.4 Exact process environment contract

All background children are started with newly constructed environments. They do not inherit the Owner CLI's environment wholesale. `PATH`, `HOME`, locale, terminal, and temporary-directory variables may be copied from the common launcher allowlist below when the child tool requires them. In addition, the AgentVault-specific contract is:

- **Gateway:** `AGENTVAULT_RELAY_KEY`, `AGENTVAULT_VAULT`, `AGENTVAULT_RPC_URL`, `AGENTVAULT_PROXY_URL`, `AGENTVAULT_GATEWAY_PORT`, and `AGENTVAULT_JOURNAL_DIR`. Only `AGENTVAULT_RELAY_KEY` is secret.
- **Vendor/reference server:** `X402_TOKEN_ADDRESS`, `X402_FACILITATOR_ADDRESS`, `X402_PAYEE_ADDRESS`, `PRIVATE_KEY`, `COSTON2_RPC_URL`, and `X402_PORT`. `PRIVATE_KEY` is populated only from `vendorPrivateKey`.
- **Proxy:** `PROXY_PRIVATE_KEY` plus public file/port configuration already required by the proxy. The key is freshly generated for that proxy run and never equals either service key or the Owner key.
- **Enclave:** `MODE`, `CHAIN_ID`, `INITIAL_OWNER`, `GOVERNANCE_SIGNERS`, `GOVERNANCE_THRESHOLD`, `PROXY_URL`, `CONFIG_PORT`, `SIGN_PORT`, `EXTENSION_PORT`, `LOG_LEVEL`, and `CHAIN_URL`. It receives no private key.
- **Tunnel:** tool path, local proxy URL/port, and tool-specific public configuration only. It receives no AgentVault key or Credential.
- **MCP:** exactly `AGENTVAULT_CREDENTIAL`, `AGENTVAULT_VAULT`, `AGENTVAULT_PROXY_URL`, `AGENTVAULT_GATEWAY_URL`, `AGENTVAULT_RPC_URL`, `AGENTVAULT_SCHEME`, `AGENTVAULT_NETWORK`, `AGENTVAULT_ASSET`, `AGENTVAULT_CHAIN_ID`, `AGENTVAULT_TOKEN_NAME`, and `AGENTVAULT_TOKEN_VERSION`; optional `AGENTVAULT_POLL_TIMEOUT` is allowed. Only `AGENTVAULT_CREDENTIAL` is secret.
- **Owner commands and monitor:** the Owner signing key enters through hidden standard input, never an environment variable. These commands load public values from `~/.agentvault/instance.json`. The monitor's derived key has no environment-variable representation.

The setup process may use the prompted Owner key for short-lived foreground chain transactions. Before it starts any background child, it constructs that child's environment from this contract; it never exports or forwards the raw Owner key.

### 3.5 Launcher environment contract

The shared base allowlist is:

```text
HOME
PATH
SHELL
TERM
COLORTERM
LANG
LC_ALL
LC_CTYPE
TMPDIR
USER
LOGNAME
XDG_CONFIG_HOME
XDG_CACHE_HOME
XDG_DATA_HOME
NO_COLOR
```

Codex may additionally receive:

```text
CODEX_HOME
OPENAI_API_KEY
```

Claude Code may additionally receive:

```text
CLAUDE_CONFIG_DIR
ANTHROPIC_API_KEY
```

Only variables set in the parent and present in the applicable allowlist are copied. Client-specific authentication names may be extended only by a deliberate, tested change to this list.

The launcher fails before registration or client execution if any of these known secret-bearing variables is present in the parent environment:

```text
DEPLOYMENT_PRIVATE_KEY
DEPLOYMENT_PTE_KEY
AGENTVAULT_OWNER_KEY
OWNER_PRIVATE_KEY
AGENTVAULT_RELAY_KEY
AGENTVAULT_VENDOR_KEY
AGENTVAULT_CREDENTIAL
PRIVATE_KEY
PROXY_PRIVATE_KEY
FOUNDRY_PRIVATE_KEY
MNEMONIC
```

The allowlist is the security mechanism; the forbidden-name check is a clear failure mode for unsafe onboarding. Tests must inspect the actual environment seen by fake Codex and Claude child processes and by their MCP registration subprocesses.

The Credential is supplied to the trusted, short-lived MCP registration subprocess using the existing client-specific configuration mechanism and is subsequently supplied to the MCP child. It must not be copied into the final coding-client process as an ambient environment variable. The current registration CLIs may transiently receive the Credential as a command argument while writing client-local MCP configuration; the demo must not describe that configuration or the registration process as a same-user secret boundary.

## 4. Owner event journal

### 4.1 Ownership and location

The Owner-run Gateway is the journal's sole writer. The monitor is read-only. The default location is:

```text
~/.agentvault/events/
```

The directory is mode `0700`. Each attempt is represented by one file named `<attempt_id>.json`, mode `0600`. File-per-attempt storage makes corruption and rotation local to one attempt and allows the monitor to tail the directory without a shared append parser.

The journal retains the latest 256 attempts. It is a bounded demo transport, not indefinite history.

### 4.2 Version 1 record

The schema is:

```json
{
  "schemaVersion": 1,
  "attemptId": "32 lowercase hex characters",
  "requestCiphertextSha256": "64 lowercase hex characters",
  "createdAt": "RFC3339Nano UTC timestamp",
  "updatedAt": "RFC3339Nano UTC timestamp",
  "state": "PENDING | TERMINAL | UNCERTAIN",
  "instructionId": "optional 0x-prefixed 32-byte hex",
  "requestTxHash": "optional 0x-prefixed 32-byte hex",
  "terminalStatus": "optional AUTHORIZED | DECLINED",
  "actionResponse": { "optional": "full raw native FCC ActionResponse JSON object" },
  "settlementTxHash": "optional reported 0x-prefixed 32-byte hex",
  "settlementVerification": "optional NOT_CHECKED | VERIFIED | UNVERIFIED"
}
```

`state` is internal crash handling, not a new product workflow. `PENDING` means the Gateway accepted the correlation identifier but has not durably stored a terminal result. `TERMINAL` means the complete result was durably written. `UNCERTAIN` means an on-chain submission may have occurred but the Gateway cannot prove the corresponding durable terminal record after a crash or error.

The journal stores the full raw signed `ActionResponse` returned by the FCC path. Decline policy detail remains ECIES ciphertext inside that response. An authorized response may contain an encrypted authorization payload; it remains encrypted and is never decoded into a bearer Authorization in the journal.

The journal must never contain:

- the Owner signing key or derived monitoring private key;
- the Credential;
- a reply private key;
- a plaintext bearer Authorization or `X-PAYMENT` value;
- plaintext policy decision detail;
- decrypted rule, budget, counter, payee, or policy values;
- Gateway, Vendor, or proxy private keys.

### 4.3 Durable write and retention rules

Every create or update uses a same-directory temporary file, explicit mode `0600`, file synchronization, atomic rename, and directory synchronization. The implementation rejects symlink targets and validates that both directory and retained files have the expected ownership-safe modes before use.

The Gateway writes `PENDING` before submitting the encrypted request. It writes the complete `TERMINAL` record before returning the flattened Agent response. It must not report a terminal outcome that the Owner monitor cannot reload after a normal process restart.

Retention is by `createdAt`, with `attempt_id` as a deterministic tie-breaker. Before accepting a 257th attempt, the writer removes the oldest `TERMINAL` records until the count is 255, then creates the new record. It never removes `PENDING`, `UNCERTAIN`, or a record currently being updated. If the cap cannot be satisfied without removing one of those records, the Gateway rejects the new attempt as unavailable rather than deleting ambiguous evidence.

### 4.4 Idempotency, conflict, and corruption

The request digest is SHA-256 over the decoded opaque encrypted-request bytes received by the Gateway.

- New `attempt_id`: create `PENDING`, then submit once.
- Existing `attempt_id` with the same digest and a `TERMINAL` record: return the previously flattened result; do not submit again.
- Existing `attempt_id` with the same digest and `PENDING`: wait only for the active in-process operation within the existing Gateway timeout. If it does not complete, return unavailable; do not submit again.
- Existing `attempt_id` with the same digest and `UNCERTAIN`: return unavailable; do not submit again.
- Existing `attempt_id` with a different digest: return a correlation conflict; do not submit.
- Existing filename with malformed, partial, unsupported-version, or internally inconsistent content: preserve it, render that attempt `UNAVAILABLE`, and do not submit under that identifier.

An error after a transaction may have been broadcast is recorded as `UNCERTAIN`. Restart never automatically resubmits `PENDING` or `UNCERTAIN` records. This deliberately prefers an honest unavailable state over an accidental duplicate relay or false correlation.

A corrupt attempt does not prevent intact attempts from loading. The monitor never substitutes empty identifiers, zero values, a current event, or a guessed status for unavailable content.

The journal has no local MAC and makes no tamper-resistance claim against the same OS user. Strict schema/invariant validation detects malformed and inconsistent records; native FCC envelope verification protects the signed result fields. Local timestamps, ciphertext digests, and attempt mappings remain operational metadata and are never promoted into cryptographic evidence. Adding a local integrity key would not improve the stated same-user boundary enough to justify another demo secret.

## 5. Correlation and data flow

### 5.1 Relay request

MCP continues to generate a random 16-byte `attempt_id`, rendered as 32 lowercase hexadecimal characters. It passes that identifier into `agentpay`; `agentpay` includes it in the Gateway request beside the opaque encrypted request:

```json
{
  "attemptId": "public correlation identifier",
  "encReq": "opaque encrypted FCC request"
}
```

The Gateway accepts only `POST /relay`, validates a bounded non-empty body, validates both fields, and rejects malformed or conflicting input before calling the relayer.

`GET /health` is the only readiness probe. It performs no relay, chain transaction, journal create/update, or other state mutation. Setup must stop POSTing `{}` to `/relay` as a health check.

### 5.2 Decline path

The ordered path is:

1. MCP allocates `attempt_id` and calls `agentpay` with it.
2. `agentpay` encrypts the request as today and sends `attempt_id` plus `encReq` to the Gateway.
3. The Gateway creates the `PENDING` journal record and submits the opaque request.
4. The FCC path returns a native `ActionResponse` and `instructionId`.
5. The Gateway writes the full response, instruction ID, request transaction evidence if available, and `DECLINED` into the `TERMINAL` record.
6. Only after the durable write, the Gateway returns its existing flat decline response to `agentpay`.
7. `agentpay` retains the instruction ID only for Owner-side correlation mechanics and returns no Owner detail to MCP.
8. MCP returns only `DECLINED` and the same public `attempt_id` to the coding agent.
9. The Owner monitor notices the record, verifies it in the required order, and only then decrypts and displays policy decision detail.

The FCC `instructionId` is the authoritative handle for the signed result. The local `attempt_id` to `instructionId` association is operational metadata. No authorization, spending, decryption, or settlement decision trusts the association by itself.

### 5.3 Authorized and paid path

FCC success means the request was authorized; it does not prove Vendor settlement. For the decline-first MVP, the monitor may display `AUTHORIZED` after a verified status-1 FCC envelope.

If a small follow-on adds the settlement callback, `agentpay` reports the settlement transaction hash to a narrow Gateway completion endpoint keyed by both known `attempt_id` and `instructionId`. The Gateway may store the report only for an existing matching record. The report is untrusted operational metadata. The monitor may render:

- `AUTHORIZED` when only FCC authorization is verified;
- `PAID — UNVERIFIED` when a transaction hash is merely reported;
- `PAID — VERIFIED` only after independently checking a successful Coston2 receipt and the expected USDT0 settlement evidence.

No success-path work may delay the same-attempt decline path. A missing, malformed, lost, or mismatched settlement report never changes an authorized record into verified `PAID`.

## 6. FCC verification and decryption

Verification is implemented once in a reusable additive `go/tools` helper and used by both `agentvault monitor` and `agentvault policy set`.

For a journaled result, the monitor performs this exact sequence:

1. **Envelope:** parse the native response, require the demo network to be Coston2 chain ID 114, compute the native `ActionResult` hash with that expected chain ID, recover the EIP-191 signer, and reject malformed or tampered signed fields.
2. **ID match:** require the signed `ActionResult.ID` to equal the journal's `instructionId`.
3. **Machine pin:** read the Vault's non-zero current `activeMachine` from Coston2 and require the recovered signer to equal it. An RPC/read failure or zero machine is not a match.
4. **Decrypt:** only after steps 1–3 pass, use the in-memory Owner-monitoring private key to decrypt `ActionResult.Data`.
5. **Schema:** validate the decrypted decline payload as exactly the supported policy decision detail shape before displaying it.

The native result signature binds the fields in the upstream `ActionResult.Hash` recipe: the data hash, result ID, submission-tag hash, and status. The monitor must not label unsigned fields such as `Log`, operation command, or version as verified evidence.

Historical machine reconstruction is deferred. If `activeMachine` has rotated since the request, a valid older result will not match the current pin. The MVP renders:

```text
UNVERIFIED — signer does not match the current active machine; policy detail not decrypted
```

It does not try another key, use a stale local machine snapshot as authority, or decrypt first and annotate later.

The visible result states are:

- `VERIFIED`: envelope, ID, and current-machine checks passed; decryption and schema validation succeeded;
- `UNVERIFIED`: cryptographic verification, ID correlation, or machine pin failed; do not decrypt;
- `UNAVAILABLE`: record/result is absent, incomplete, corrupt, conflicted, timed out, or uncertain;
- `DECRYPTION FAILED`: the verified envelope cannot be decrypted or the plaintext schema is invalid; show no partial private fields.

`agentvault policy set` follows the corresponding envelope and current-machine verification path before it reports acceptance as known. A timeout, missing response, invalid signature, wrong ID, or wrong signer is reported as unknown or failed, never accepted.

## 7. Terminal surfaces

### 7.1 Owner monitor

On startup the monitor displays:

- `SIMULATED` and Coston2 disclosure;
- Vault address and current balance;
- pause state and policy epoch;
- policy acceptance as `UNKNOWN — not retained by the demo monitor`; the foreground `policy set` command separately reports `VERIFIED`, `FAILED`, or `TIMED OUT` after envelope verification;
- current active machine and its verification state;
- the bounded-retention statement: latest 256 local attempts.

It then renders retained records in stable `createdAt`/`attempt_id` order and remains attached, watching for atomic file replacement until the Owner interrupts it. This is a line-oriented terminal stream, not a TUI.

For each journal event it displays only values it can source or verify:

| Field | Declined attempt | Authorized/paid attempt |
|---|---|---|
| `attempt_id` | local operational correlation | local operational correlation |
| FCC `instructionId` | signed-result identifier | signed-result identifier |
| status | `DECLINED` after envelope verification | `AUTHORIZED`, or qualified PAID state |
| FCC signer | recovered address and current-machine match state | recovered address and current-machine match state |
| observed time | local observation time, labeled local | local observation time, labeled local |
| policy detail | verified/decrypted timestamp, `payTo`, `usd`, `failedRuleIds` | unavailable/not applicable |
| settlement | not applicable | absent, reported-unverified, or independently verified |

The monitor uses the phrase **policy decision detail**, never “reasoning,” “model reasoning,” or “chain-proven attempt correlation.” Values that cannot be established are visibly `UNKNOWN`, `UNAVAILABLE`, or `UNVERIFIED`; the monitor does not render guessed zeros or stale values.

### 7.2 Agent/MCP result

The Agent boundary remains closed:

```json
{
  "status": "DECLINED",
  "attempt_id": "..."
}
```

The Agent does not receive the FCC instruction ID, reason code, failed rules, budget, counter, policy value, payee decision detail, encrypted Owner payload, signature, journal path, or a decryption endpoint.

The existing paid response remains limited to status, the same public `attempt_id`, and the current PAID-only Vendor body/transaction fields. Adding Owner journaling must not broaden MCP output.

## 8. Restart, ordering, and failure behavior

The design handles demo-relevant races as follows:

- **Journal write versus Agent response:** terminal journal rename and synchronization complete first. A failed durable write yields unavailable/error, not a flat terminal response.
- **Duplicate MCP/Gateway request:** the attempt ID plus ciphertext digest rule makes an exact retry idempotent and a changed retry conflicting.
- **Concurrent duplicate:** a per-attempt lock ensures only one submission reaches the relayer.
- **Crash before submission:** retained `PENDING` becomes unavailable on restart and is not automatically submitted.
- **Crash during or after broadcast:** mark or retain `UNCERTAIN`; never auto-resubmit. If the process dies before it can write that state, a retained non-terminal record is treated as uncertain on reload.
- **Crash after terminal rename but before HTTP response:** retry with the same ID and digest returns the stored flattened result without another submission.
- **Monitor reading during rename:** it sees either the previous complete file or the next complete file, never a partially written target.
- **Rotation while monitoring:** retention deletion and per-attempt updates share the writer lock; a file being updated is not selected for removal.
- **Corrupt record:** isolate it, preserve it for diagnosis, and display `UNAVAILABLE` for that ID.
- **Machine rotation:** current-machine mismatch is `UNVERIFIED`; no decryption.
- **Proxy result expiry:** no claim of recovery is made. Chain/proxy scanning is deferred.

These rules do not promise exact-once transaction submission across every possible process crash. They promise no automatic resubmission when submission is uncertain and no false terminal claim without a durable record.

## 9. Additive code boundaries

The intended implementation boundaries are:

- `go/tools/pkg/ownerjournal/`: schema, atomic store, retention, reload, idempotency, conflict handling;
- `go/tools/pkg/fccutils/`: shared native FCC envelope verification helper and focused tests;
- `go/tools/cmd/agentvault-gateway/`: relay validation, `GET /health`, journal integration, per-attempt coordination, optional later settlement report;
- `go/tools/pkg/agentpay/`: carry `attempt_id`, retain Gateway instruction correlation internally, optional later completion report;
- `go/tools/cmd/agentvault-mcp/`: pass its existing ID into `agentpay` without broadening MCP output;
- `go/tools/cmd/agentvault/monitor.go`: Owner monitor rendering, verification-before-decryption, explicit uncertainty states;
- `go/tools/cmd/agentvault/agent.go`: shared scrubbed launcher for Codex and Claude Code;
- `go/tools/cmd/agentvault/owner.go`: reuse `ownerMonitorKey`; make policy acceptance verify the FCC envelope;
- `go/tools/cmd/agentvault/mcpconfig.go`: reuse existing Codex and Claude registration renderers through the launcher;
- `scripts/agentvault-up.sh` and `scripts/x402-server.sh`: finite setup message, dedicated service keys, non-mutating health check, and removal of Owner-key fallback/inheritance.

No design requirement needs a change to:

- `go/pkg/x402`;
- `contracts/`;
- `go/internal/extension`.

If implementation evidence proves the decline judge path impossible without one of those changes, work stops before editing it and Liam receives one concrete proposed exception.

## 10. Demo-scoped journey and requirement deltas

These are the exact deltas to make after this design is approved. They are not applied as part of this design session.

### Journey 7

- **7.1:** State that `agentvault up` is finite, leaves required infrastructure running, and ends with `Next: agentvault monitor`.
- **7.3:** Make `agentvault agent start --client codex` and `--client claude` the supported demo launch paths. Require the same tested secret-free child-environment contract for both. Defer Cursor.
- **7.4:** Make `agentvault demo` an optional deterministic shortcut, not a mandatory step and not evidence for the connected-agent same-attempt path.
- **7.5:** Require Agent and Owner to display the same public `attempt_id` for a connected-agent request. Require the Agent to remain flat and the Owner to verify the FCC envelope, match the signed instruction ID, pin the current active machine, and only then decrypt `failedRuleIds`.

### Existing requirements

- Preserve **ENC-17/18**: encrypted private detail remains Owner-only and authenticated-policy failures remain uniform to the Agent.
- Preserve **MCP-03/05/06**: the model-facing result remains closed, minimal, and independently correlated only by public `attempt_id`.
- Amend **GW-03** to permit a local Owner-only ciphertext journal before the Gateway flattens its Agent response; this does not broaden that response.
- Amend **GW-04** to require `GET /health` and forbid readiness probes from invoking `/relay` or a transaction-producing path.
- Preserve **DASH-14/15** as terminal-monitor behavior: private policy decision detail appears only after verification/decryption, and the connected coding agent remains a live participant.
- Amend **ONB-01/04/06/08/09/10/13** only where needed to reflect finite `up`, separate monitor, hidden Owner input, separate service keys, the clean launcher, Codex/Claude parity, explicit SIMULATED disclosure, and the connected path as canonical.

### New ONB requirements

Add four testable requirements:

1. **Bounded Owner-event journal:** Gateway persists the latest 256 encrypted/signed attempt records with the schema, permissions, atomicity, retention, restart, corruption, and no-plaintext rules in this design before returning a terminal Agent response.
2. **Operational correlation:** the existing random MCP `attempt_id` is forwarded to the Gateway and mapped to the FCC `instructionId`; equal-ID/equal-digest retries are idempotent, different digests conflict, and the mapping is explicitly non-cryptographic.
3. **Verified Owner monitor:** `agentvault monitor` displays the required public state and verifies envelope, signed ID, and current machine before decrypting policy decision detail. Unknown, unavailable, unverified, and decryption-failed states are explicit.
4. **Process-level secret hygiene:** `agentvault up` gives Gateway and Vendor distinct service keys, no long-running infrastructure receives the Owner key, and both supported launch clients pass a child-environment regression test proving forbidden variables are absent.

Full settlement verification is not an acceptance condition for these new requirements. `AUTHORIZED` is the honest success state until an independently verified receipt is implemented.

## 11. Acceptance evidence

### 11.1 Automated evidence required before the live demo

The implementation must include tests proving:

- MCP's generated `attempt_id` reaches the Gateway unchanged and is returned unchanged to the Agent;
- a declined full signed response is durably journaled before the flat response, while ciphertext, signatures, FCC instruction ID, and private detail never appear in MCP output or Agent-visible logs;
- same-ID/same-digest retries do not resubmit, and same-ID/different-digest requests conflict;
- restart reload, concurrent duplicate, atomic replacement, truncated/corrupt record isolation, and latest-256 retention behavior;
- a potentially broadcast `PENDING` or `UNCERTAIN` record is not automatically resubmitted after restart;
- verification rejects wrong chain, malformed signature, tampered signed data/status/tag/ID, wrong journal instruction ID, and wrong current active machine;
- monitor decryption is not called when envelope, ID, or machine verification fails;
- a verified valid decline decrypts and renders `payTo`, `usd`, and `failedRuleIds`;
- `agentvault policy set` does not report acceptance for unsigned, wrong-ID, wrong-signer, timed-out, or failed results;
- `GET /health` makes zero relayer calls and zero journal writes;
- Gateway startup fails without its dedicated key and never falls back to the Owner key;
- Vendor receives its distinct service key;
- fake Codex and Claude Code registration/client children see the exact allowlisted environment and none of the forbidden variables;
- no Owner key is written to repository `.env`, instance configuration, journal, service-secret file, or client command arguments;
- frozen-spine hashes remain unchanged.

Security-sensitive packages and launcher tests run with Go's race detector where applicable.

### 11.2 Cold-user and judge evidence

A cold README rehearsal must produce, without manual file editing:

1. `agentvault up` completes, background services remain healthy through `GET /health`, and the final instruction is `Next: agentvault monitor`.
2. Process-environment inspection shows the Owner signing key is absent from Gateway, Vendor, MCP, Codex, and Claude Code processes.
3. Gateway and Vendor addresses are different from each other and from the Owner address and have only the documented Coston2 demo funding.
4. `agentvault monitor` shows SIMULATED/Coston2, Vault state, current machine state, and bounded-retention disclosure.
5. A connected Codex request triggers a policy decline. Its Agent terminal shows flat `DECLINED` plus `attempt_id`; the Owner terminal shows the same ID, FCC instruction ID, verified signer/current-machine match, and decrypted `failedRuleIds`.
6. A connected Claude Code request produces the same same-attempt evidence and the same closed Agent boundary.
7. Restarting Gateway and monitor preserves and reloads a retained declined record without exposing plaintext detail on disk.
8. An intentionally corrupted copy of a record renders `UNAVAILABLE` without affecting another intact attempt.

The full four-rule connected-agent lab is canonical and must be rehearsed end-to-end on at least one of the two supported clients. The second client must still produce one live verified same-attempt decline, not merely pass a configuration renderer test. `agentvault demo` may be shown as an optional shortcut but cannot substitute for either connected-client proof.

## 12. Out of scope for this demo MVP

The following are explicitly deferred:

- Cursor launch support;
- historical `ActiveMachineSet` reconstruction or verification against a machine active at the request block;
- chain/proxy fallback scanning and recovery of expired proxy results;
- cryptographic binding of `attempt_id` to FCC instruction or settlement;
- making full Coston2 settlement-log verification a blocker for Journey 7.5;
- a complete policy-acceptance dashboard in the monitor;
- TUI, web dashboard, filtering, search, export, or indefinite history;
- multi-tenancy, multiple Owners, multiple Agents, or multiple Vaults;
- OS keychain integration, a separate OS account, containers, or a malicious same-user sandbox;
- landing-page changes;
- production-network claims, non-USDT0 assets, or non-SIMULATED confidentiality claims;
- changes to the frozen engine, contracts, or enclave extension;
- redesigning the scripted demo's separate policy/key path.

## 13. Implementation priority after approval

Planning must preserve this dependency order:

1. tests and shared FCC verifier;
2. journal and Gateway `/health`/relay integration;
3. MCP-to-Gateway `attempt_id` propagation;
4. decline monitor with verification-before-decryption;
5. Owner-key removal, dedicated Gateway/Vendor keys, and finite `up` output;
6. shared Codex/Claude scrubbed launcher and child-environment proof;
7. policy-set envelope verification;
8. live same-attempt evidence on both required clients;
9. optional PAID reporting/verification only if the decline path is complete and stable.

Slices 1–4 are the money-shot critical path. Slices 5–7 are required demo security and truthfulness. Slice 9 is the first item to cut if schedule or integration risk threatens the connected decline proof.

## 14. Approval gate

This design has no unresolved product question. Implementation planning begins only after Liam approves this dated spec. Until then, no product code, frozen-spine file, README, execution plan, journey, or requirement file is changed.
