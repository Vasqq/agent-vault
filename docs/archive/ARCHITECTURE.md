# AgentVault — Architecture (v1.1 — v4 settlement cascade)

*v1.1 · 2026-07-28 · v4 cascade of the standard-x402 / EIP-1271 settlement pivot (REQUIREMENTS §O + §DEP; North Star §24; PoC `poc/x402-eip1271`). Only the settlement/scheme/fee allocation changed from v1 — custom `Vault.settle` + `PaymentAuthorization` + fee → the stock path (Vendor → facilitator → EIP-3009 token → the Vault's EIP-1271 `isValidSignature`); every VLT/ENC/GW/DASH/SDK allocation the pivot does not touch is unchanged. Authority order (frozen): AGENTVAULT_NORTH_STAR.md → docs/JOURNEY_PLAN.md → docs/REQUIREMENTS.md (v4) → docs/EXECUTION_PLAN.md. This document allocates the 97 v4 requirements to components (OWNED vs DEPENDENCY per §DEP — token-behavior reqs allocate to the settlement-token component), fixes interfaces and trust boundaries, sequences the demo, and places the four (now-closed) gates. It is evidence-ladder rung 1–2 (allocation + source-supported plausibility), not runtime proof. Epistemic tags: [D] decided, [S: source] supported, [A] assumption, [Q] open question.*

> **Honest-claim lead (§14, binding).** The MVP demo runs **SIMULATED** (`MODE=1`, `SIMULATED_TEE=true`, Coston2 + local/ngrok). In SIMULATED, policy/Credential confidentiality from the host **does not hold**, the signing key is **not** isolated, and attestation is **simulated** — a compromised host can read secrets and forge authorizations up to the deposited Vault balance. What holds in **both** modes: the Agent holds no payment key and sends no transaction; the Vendor owns settlement gas; the Gateway has zero spend discretion; the Vault, via EIP-1271 `isValidSignature`, attests the exact signed `to`/`value` and the pinned signer (registry membership) and refuses while paused; the **settlement token** enforces the validity window and one-time-nonce replay; the policy epoch is committed into the nonce and enforced operationally (not re-derived on-chain); the deposited-balance bound holds; the Owner can pause and withdraw on-chain with every off-chain service offline. No material claim in this document exceeds North Star §8/§14. Banned claims (§14) are not used anywhere here.

---

## 1. System context + authority split

### 1.1 Context

Seven locked actors (JOURNEY_PLAN): **Owner · Agent · Vendor · Vault · Enclave · Gateway · Service Operator**. Singleton MVP (North Star §11): one Owner, one Agent, one pre-deployed USDT0 Vault, one active Enclave machine, one Gateway, one reference Vendor, Coston2 USDT0 settlement only. The Vault is the extension's **sole `InstructionSender`** (§T).

```
                 ┌────────────────────────── OWNER (single EOA) ──────────────────────────┐
                 │ Owner Dashboard (browser): init/deposit/policy/credential/pause/withdraw │
                 └───────────────┬──────────────────────────────────────┬──────────────────┘
                   setPolicy(blob)│ pause/withdraw (chain-only)          │ RPC reads + proxy result reads
                                  ▼                                      ▼
   AGENT runtime            ┌──────────────── USDT0 VAULT (singleton contract) ────────────────┐
   ┌───────────────┐        │  custody + sole InstructionSender + EIP-1271 authorizer           │
   │ agentvault CLI│        │  on-chain authority state (see §1.2). sendInstructions([active])  │
   │  or MCP server│        └───────┬───────────────────────────────────────────▲──────────────┘
   │  (thin over   │  encReq         │ SET_POLICY / REQUEST_PAY instr             │ token.transferWithAuth
   │   Agent SDK)  │  (ciphertext)   ▼  (addressed to pinned activeMachine)       │ → isValidSignature [permissionless]
   └──────┬────────┘        ┌──────── ENCLAVE (FCC handler, Go, pinned TEE) ───────┐
          │ 402 / X-PAYMENT  │  4-rule private policy engine + node POST /sign      │
          ▼                  └──────────────────────┬──────────────────────────────┘
   ┌───────────────┐  req ciphertext (gas)          │ result: Reply-Key ciphertext (approve)
   │ Reference     │◀─────── GATEWAY (relay) ───────┤        or owner-key ciphertext (refuse)
   │ Vendor (API)  │  ciphertext + public correlation only; zero spend discretion
   └───────────────┘
   Service Operator = hosts Enclave/proxy (and, hosted mode, Gateway). REAL: censor-only. SIMULATED: can read + forge (disclosed).
```

The Enclave has **no off-chain ingress**: its only surfaces are the framework `POST /action` + `GET /state` on `localhost`; the ext-proxy is externally read-only (`GET /info`, `GET /action/result/{id}`). Every Agent request and Owner policy write travels the on-chain instruction path [S: base-spec; §T].

### 1.2 Authority split — who owns each state value

| State value | Owner | Survives restart? | Requirement |
|---|---|---|---|
| USDT0 `balance` | **Vault (on-chain)**; debited by the token's `transferWithAuthorization` | Yes (authoritative) | VLT-07/32; VLT-25/26 `[DEP: token]` |
| `authorizationState[from][nonce]` (consumed nonces) | **Settlement token (on-chain)** — EIP-3009, not the Vault | Yes | VLT-20/26 `[DEP: token]` |
| `policyEpoch` (monotonic) | **Vault (on-chain)**; committed into the nonce, not re-checked at settle | Yes | VLT-09/18 |
| `paused` flag | **Vault (on-chain)** — gates `isValidSignature` | Yes | VLT-11/31 |
| `activeMachine` pin, `extensionId` | **Vault (on-chain)** | Yes | VLT-36 |
| Policy plaintext + 4 rules | **Enclave (private, in-mem)** | **No** (resets) | ENC-06; §5 |
| Rolling budget list, rate list | **Enclave (private, in-mem)** | **No** (resets) | ENC-15/16; §5 |
| Consumed Request IDs | **Enclave (private, in-mem)** | **No** (resets) | ENC-21; §5 |
| `credentialHash`, owner-monitoring pubkey, last-seen epoch | **Enclave (private, in-mem)** | **No** (resets) | ENC-06/09 |
| Retained Policy JSON (for recovery), owner-monitoring **private** key | **Dashboard (browser storage)** | Yes (client) | DASH-09/10 |
| Reply **private** key (per request) | **Agent SDK (ephemeral)** | No (destroyed after 1 use) | SDK-03 |
| Credential (secret) | **Agent surface config** (issued by Dashboard) | Client-held | DASH-08; MCP-03 |

Load-bearing consequence [S: §14; EXECUTION_PLAN G3]: because in-enclave counters reset on restart and cannot be reconstructed from chain, the **honest worst-case exposure after any reset/compromise is the deposited USDT0 balance** — disclosed, not hidden behind duplicate public caps (VLT-21).

---

## 2. Component map + full requirement allocation

Six functional components + one cross-cutting deployment-mode concern own the v4 requirements allocated in the §2.1–2.7 tables below, each to **exactly one** owner within that allocation (0 unallocated, 0 double-owned). The 8 settlement-token/facilitator `[DEP]` requirements (VLT-17/19/20/25/26/28/29/30, API-09, the token half of API-10 — §DEP) allocate to the **settlement-token/reference-stack component** (§2.6): reused unmodified, verified once via the PoC + one e2e, not unit-tested by us. The **MCP agent surface** is the seventh OWNED family — **MCP-01…06**, allocated in §8.1 as a thin adapter over the Agent SDK / `go/pkg/x402` orchestration — now **built, component-tested (Tasks 2–3), and counted**; together the §2 tables and §8.1 account for all **97** v4 requirements.

**Coverage tally:** VLT 32 + ENC 21 + GW 5 + DASH 19 + SDK 8 + API 4 + DM 2 + MCP 6 = **97**. (VLT-22/23/24/35 are retired — 23/24 in v3, 22/35 in v4-fee; IDs not renumbered — so the VLT block is IDs 01–21, 25–34, 36 = 32. API-01…06 retired in v4, satisfied by the unmodified Flare reference stack — so the API block is 07/08/09/10 = 4. MCP-01…06 is the family folded in when the MCP agent surface was promoted from proposal to an OWNED, built, component-tested requirement family — §8.1; it allocates outside the §2.1–2.7 table structure but is fully counted in the 97 total.)

### 2.1 USDT0 Vault contract (singleton) — VLT-01…36 (32; **owned** except the 8 `[DEP: token]` settlement reqs, §2.6/§DEP)

Single responsibility: the on-chain authority + settlement boundary. It is one deployable that wears three faces — **fund custody**, the extension's **sole InstructionSender**, and the **EIP-1271 settle-authorizer** (`isValidSignature`, not a custom `settle`) — but is testable as one unit. Non-upgradeable, no delegatecall/admin/self-destruct (VLT-05). The token-behavior reqs (VLT-17/19/20/25/26/28/29/30) keep the VLT prefix but are enforced by the settlement token — listed here for trace, allocated for test to §2.6/§DEP.

| Req(s) | Obligation |
|---|---|
| VLT-01/02 | Record exactly one Owner at init; initializable exactly once |
| VLT-03/08 | Constructor-immutable USDT0 is the only asset; revert native value / other-asset deposits |
| VLT-04 | Revert `setActiveMachine`/`setPolicy`/`pause`/`unpause`/`withdraw` from non-Owner |
| VLT-05/06 | Non-upgradeable, no delegatecall/admin/self-destruct; USDT0 leaves only via the settlement token's `transferWithAuthorization` (authorized by `isValidSignature`) + Owner `withdraw` |
| VLT-07 | `deposit` increases `balance` by exact USDT0 received |
| VLT-09/10 | `setPolicy`: epoch++, forward the **FCC instruction fee** (not a protocol fee — none exists), emit `PolicySet`; send SET_POLICY to stored `activeMachine` |
| VLT-11/12/13 | `requestPayment`: revert if paused; treat `encReq` opaque; send REQUEST_PAY to `activeMachine`, stamp current epoch |
| VLT-14 | If `activeMachine` unset, `setPolicy`/`requestPayment` revert |
| VLT-15 (owned) | `isValidSignature(hash,sig)` view: `ECDSA.tryRecover(EIP-191(hash),sig)`; return magic `0x1626ba7e` iff unpaused **and** VLT-16 pin holds, else `0xffffffff` |
| VLT-16 (owned) | Return `0xffffffff` unless signer == `activeMachine` **and** a **static** registry read gives `PRODUCTION` (status **2**) **and** `getExtensionId(signer)` == Vault `extensionId` |
| VLT-17/19/20 **`[DEP: token]`** | Enforced by the settlement **token**, not the Vault: EIP-712 domain + `from`=Vault binding of the digest (VLT-17); validity-window revert (VLT-19); consumed-nonce replay revert (VLT-20). §2.6/§DEP |
| VLT-18 (owned-integration) | Epoch committed into the nonce; **not** re-checked on-chain. Rollback resistance = VLT-09 monotonic epoch + ENC-04/05 + ≤ 300 s window (+ pause-before-update, DASH-19) |
| VLT-21 | Expose no public per-payment/daily cap; deposited balance is sole public monetary bound |
| VLT-25 **`[DEP: token]`** | Over-balance `transferWithAuthorization` reverts via the token's ERC-20 `_transfer`; no USDT0 moves; **no fee**. §2.6/§DEP |
| VLT-26/28 **`[DEP: token]`** | The token atomically marks `authorizationState[from][nonce]` + transfers `value` Vault→`to`; whole settle reverts atomically on any failure. §2.6/§DEP |
| VLT-27 (owned) | `isValidSignature` is view-only: reads `paused` + the static VLT-16 registry check; no state change, no reentrant/state-changing external call (forced static by the token's `STATICCALL`) |
| VLT-29/30 **`[DEP: token, facilitator]`** | Observable via token `Transfer`/`AuthorizationUsed(from,nonce)` + facilitator `PaymentSettled` (no Vault `Settled` event); settlement permissionless, submitter has zero discretion. §2.6/§DEP |
| VLT-31 (owned) | While paused: `isValidSignature` returns `0xffffffff` (no settlement completes); still accept deposit + Owner `withdraw` |
| VLT-32/33/34 | `withdraw(≤balance)`: debit before transfer, non-reentrant; revert if > balance; no precondition beyond Owner origin + balance |
| VLT-36 | `setActiveMachine`: require `PRODUCTION` + Vault `extensionId`; set if unset, else only while paused; revert changing a set machine while unpaused |

### 2.2 Enclave / handler (Go, on the pinned TEE machine) — ENC-01…21 (21)

Single responsibility: the four-rule **private policy engine** + registered-TEE signing. Fail-closed by construction. Extends the fce-sign framework/app split (§8.3).

| Req(s) | Obligation |
|---|---|
| ENC-01 | Only `POST /action` + `GET /state`; register `VAULT/SET_POLICY` + `VAULT/REQUEST_PAY` handlers only |
| ENC-02 | While no policy loaded, refuse every REQUEST_PAY (`NO_POLICY`) |
| ENC-03 | SET_POLICY: ECIES-decrypt blob via node `/decrypt`; on failure retain state, status 0 `DECRYPT_FAILED` |
| ENC-04 | Reject policy failing §2 schema / vault·chain·owner mismatch / epoch ≠ instruction epoch (`INVALID_POLICY`) |
| ENC-05 | Reject SET_POLICY whose epoch ≤ last-seen (`STALE_POLICY`) |
| ENC-06 | On accept: store policy, set last-seen epoch, reset counters, status 1 + epoch |
| ENC-07/08 | REQUEST_PAY: ECIES-decrypt `encRequest` (`DECRYPT_FAILED`); reject closed-schema failure (`INVALID_REQUEST`) |
| ENC-09 | Reject if Credential SHA-256 ≠ stored `credentialHash` (`AUTH_FAILED`) |
| ENC-10 | While < 300 s since process start, refuse REQUEST_PAY (`STARTUP_QUARANTINE`) |
| ENC-11 | Refuse unless instruction epoch == request epoch == policy epoch (`STALE_POLICY`) |
| ENC-12 | Convert `valueAtomic`→USD via deterministic §6.2 profile (no oracle) |
| ENC-13/14 | Evaluate 4 rules inclusive; fixed order allowlist→max-per-payment→budget-window→rate-limit; record every failed rule id |
| ENC-15 | On pass: build §3 Authorization, sign via **node `POST /sign` (machine key)**, update counters at issuance, ECIES-encrypt (auth,sig) to Reply Key, return §6.1 success |
| ENC-16 | Never decrement counters when an issued Authorization later expires unsettled |
| ENC-17 | Uniform refusal to requester for every Reason Code (pause surfaced only by Vault); no code exposed to requester/Gateway |
| ENC-18 | On post-auth policy-rule failure, produce §6.1 owner-encrypted refusal detail; no blocked log; no owner detail for pre-auth/stale/replay refusals |
| ENC-19 | `GET /state` carries only version, `policyLoaded`, `policyEpoch`, `quarantineActive`, uptime — no policy/counters/credential/blocked detail |
| ENC-20 | Process SET_POLICY/REQUEST_PAY under the framework's exclusive handler lock |
| ENC-21 | Refuse already-consumed Request ID (`REPLAYED_REQUEST`); else mark consumed **before** rule eval + signing |

### 2.3 Gateway (capability-bounded relay) — GW-01…05 (5)

Single responsibility: pay instruction gas and relay ciphertext + public correlation only. May be Owner- or Service-Operator-operated.

| Req(s) | Obligation |
|---|---|
| GW-01 | Call `Vault.requestPayment(encRequest)` with gas + instruction fee |
| GW-02 | Record `instructionId`; poll `GET /action/result/{instructionId}` to terminal status/timeout |
| GW-03 | Return Reply-Key ciphertext unchanged; return uniform decline on refusal |
| GW-04 | Never require/receive Credential, policy, request fields, Reply private key, or Authorization in plaintext — ciphertext + public correlation only |
| GW-05 | If `requestPayment` reverts because paused, return `VAULT_PAUSED` |

### 2.4 Owner Dashboard (browser, Owner-gated) — DASH-01…19 (19)

Single responsibility: the **Owner authority + monitoring surface**. This is where all authority-changing operations and the "caps" vocabulary live — never on the Agent surface.

| Req(s) | Obligation |
|---|---|
| DASH-01 | Initialize-vault flow (record Owner + deposit) via §6 ABI; no deploy, no asset picker |
| DASH-02/03 | Present exactly the 4 §2 rules, no public cap controls; render USDT0 + USD and label `1 USDT0 = 1 USD` |
| DASH-04/05 | Policy form = 4 rules only, machine-populate all §2 metadata; block + identify invalid-schema fields client-side |
| DASH-06/07 | ECIES-encrypt policy to Enclave key **in the browser**; fetch `/info` key, derive address, verify `PRODUCTION` + extension membership before encrypting (else abort) |
| DASH-08 | Credential: `crypto.getRandomValues` 256-bit, show once, retain no copy, store only SHA-256 digest in policy |
| DASH-09/10 | Generate Owner-Monitoring keypair (pubkey in policy, private key in browser); retain Policy JSON (rules+metadata, no Credential) for recovery re-encrypt |
| DASH-11/17 | Balance, settlements, pause, epoch, `activeMachine` from Coston2 RPC only (no fee — removed §O-D); keep rendering chain data when proxy/enclave unavailable, mark unavailable (never zero) |
| DASH-12 | Show 4-rule summary from retained Policy JSON; label settlement-derived window spend **settled spend**, never authoritative remaining budget |
| DASH-13 | Spend row: timestamp, vendor, USD, settlement tx link (no fee column — removed §O-D); derived from token `Transfer`/`AuthorizationUsed` or facilitator `PaymentSettled` |
| DASH-14 | Blocked attempts: enumerate ≤ latest 256 `PaymentRequested` IDs, fetch results, verify §6.1 envelope vs `activeMachine`, decrypt owner-detail, show timestamp/vendor/USD/failed rule(s) |
| DASH-15 | Show Policy State (`NONE`/`PENDING`/`LIVE`/`UPDATING`/`RECOVERY_REQUIRED`) per §5; trust SET_POLICY result only after envelope verification |
| DASH-16 | Pause/unpause/withdraw construct chain tx only; function with Enclave + Gateway offline |
| DASH-18/19 | Credential revoke = policy update with fresh-digest (undisplayed/unretained); offer pause-before-update |

### 2.5 Agent SDK (core library) — SDK-01…08 (8)

Single responsibility: the x402 client core — discover → encrypt → relay → decrypt → verify → retry. Holds no signing key; the `agentvault` CLI and the MCP server are thin front-ends over it.

| Req(s) | Obligation |
|---|---|
| SDK-01 | Parse §4 PaymentRequired; select `(scheme,network,asset)` match; else `UNSUPPORTED_TERMS` without contacting Gateway |
| SDK-02 | Read Vault `policyEpoch`, mint fresh Request ID + ephemeral Reply Key, build closed §6.1 request, ECIES-encrypt to verified Enclave key, send ciphertext to Gateway |
| SDK-03 | Hold no payment-signing key, construct no chain tx; Reply private key used once then destroyed |
| SDK-04 | Decrypt Reply-Key ciphertext, verify §3 signature vs `activeMachine`, verify `requestId`/`resourceHash`/`to`/`value`/`policyEpoch` match, retry exact resource with §4 header |
| SDK-05 | Return exactly one Agent Status; map Gateway decline→`DECLINED`, `VAULT_PAUSED`→`VAULT_PAUSED`, unavailable/invalid-sig/10 s timeout→`ENCLAVE_UNAVAILABLE` |
| SDK-06 | On Vendor 200, return `PAID` + settlement tx hash |
| SDK-07 | On consumed-nonce/front-run failure, re-present identical payload exactly once; else any non-200/timeout→`SETTLEMENT_FAILED` |
| SDK-08 | Before encrypting: derive `/info` key address, verify == `activeMachine` + `PRODUCTION` + extension membership; on any failure `ENCLAVE_UNAVAILABLE` |

### 2.6 Reference Vendor + settlement stack (reused unmodified) — API-07/08/09/10 (4)

Single responsibility: advertise **standard x402 `exact`** terms and verify + settle them through Flare's reference x402 server + `X402Facilitator` + EIP-3009 token, **used unmodified** (plus the one-line `SignatureChecker` token patch). AgentVault builds **no** custom Vendor. This is the home of the 8 settlement-token/facilitator `[DEP]` requirements (VLT-17/19/20/25/26/28/29/30) — verified once per §DEP, not unit-tested by us.

*API-01…06 are **retired in v4** (the custom-Vendor verify / prepared-response cache / `Vault.settle` call / `Settled`-event front-run recovery / x402 failure handling are satisfied by the unmodified Flare reference x402 server + `X402Facilitator` + EIP-3009 token — API-09). IDs not reused.*

| Req(s) | Obligation |
|---|---|
| API-07 (owned fixture) | Fixture: deposit 1.00, price 0.12, `maxPerPayment` 0.15, budget 0.40, rate ≥ 4 → first three pass, fourth fails only budget window; balance stays sufficient (no fee) |
| API-08 `[DEP: reference-server]` | Serve live data from a public upstream weather API via the reference x402 server (configurable) |
| API-09 `[DEP: reference-server, facilitator]` | Settle through Flare's reference x402 server + `X402Facilitator` **unmodified** — standard 402 issuance, exact-term verify, idempotency, permissionless settle, one-time nonce, failure reasons |
| API-10 (owned patch + `[DEP: token]`) | Settlement token verifies via an EIP-1271-capable path (`SignatureChecker.isValidSignatureNow`) accepting EOA + contract signers; the **owned** half is the one-line swap, proven by folding the `poc/x402-eip1271` cases |

### 2.7 Deployment Mode (cross-cutting) — DM-01…02 (2)

Single responsibility: qualify every confidentiality/attestation claim by mode. Rendered on every user-facing surface (Dashboard mode banner, CLI/MCP disclosure, demo narration).

| Req(s) | Obligation |
|---|---|
| DM-01 | Every user-facing confidentiality/attestation claim qualified by the mode under which it holds |
| DM-02 | MVP demo runs SIMULATED and discloses that confidentiality + attestation are simulated |

---

## 3. Interfaces & trust boundaries

Per boundary: **what crosses**, **in what form**, and **the capability bound** (what the receiver cannot do).

| # | Boundary | What crosses | Form | Capability bound |
|---|---|---|---|---|
| B1 | Agent runtime ↔ MCP/CLI | tool call / result: resource, terms, Agent Status | plaintext (local) | Agent gets only `PAID`/`DECLINED`/status enum + `paused`/`balance`; never rules, budget, Reason Code, Credential, Reply key, or a bearer Authorization (ENC-17, MCP-03/04) |
| B2 | SDK ↔ Gateway | `encRequest` in; Reply-Key ciphertext / uniform decline out; `instructionId` | **ciphertext + public correlation** | Gateway cannot read request, obtain the Authorization, redirect, redeem, or invent a payment; can only censor/delay (GW-04) |
| B3 | Gateway ↔ Vault | `requestPayment(encReq)` + gas/fee | opaque bytes on-chain | Vault treats `encReq` opaque, stamps epoch, cannot read plaintext (VLT-12) |
| B4 | Vault ↔ Enclave | SET_POLICY / REQUEST_PAY instruction (`abi.encode(epoch, blob|encReq)`) | on-chain instruction, addressed to `sendInstructions([activeMachine])` | Only the pinned machine receives it; instruction carries no key material (VLT-10/13, G3) |
| B5 | Enclave → node `/decrypt` and `/sign` | ciphertext to decrypt; the **EIP-712 preimage** (`0x1901‖domainSeparator‖structHash`) to sign | localhost | `/sign` signs `EIP-191(keccak256(preimage)) = EIP-191(digest)` with the **machine key** → recovers to `teeId`; the Enclave app never holds the machine key (§3; G4) |
| B6 | Enclave → proxy result | success = ECIES(ReplyKey,(auth,sig)); refuse = ECIES(OwnerMonitoringKey,detail) or bare status 0; wrapped in native signed envelope | ciphertext inside machine-signed envelope | Gateway/Agent see only ciphertext; only SDK (Reply key) or Owner (monitoring key) can open the respective payload (ENC-15/18, GW-03) |
| B7 | SDK ↔ Vendor | 402 terms; `X-PAYMENT` PaymentPayload; 200 + SettlementResponse | plaintext **standard** x402 v2 | Vendor holds its own gas key; the presented EIP-3009 Authorization is single-use (token nonce, VLT-20 `[DEP]`) and validity-bound (token, VLT-19 `[DEP]`); the epoch is committed into the nonce, not re-checked on-chain (VLT-18) |
| B8 | Vendor → facilitator → token → Vault | `facilitator.settlePayment` → `token.transferWithAuthorization` → Vault `isValidSignature(digest,sig)` | permissionless (facilitator/token) | Submitter has zero discretion over `from`/`to`/`value`; the Vault's `isValidSignature` attests **only** the exact `to`/`value` (via the token's EIP-712 digest) + the pinned registry signer + not-paused (VLT-15/16/17/27/31); the **token** enforces the validity window + one-time nonce (VLT-19/20 `[DEP]`); epoch is operational (VLT-18). The Vault does **not** re-verify every field on-chain — softened honestly per §O-B |
| B9 | Owner ↔ Vault | `setPolicy`/`pause`/`unpause`/`withdraw`/`setActiveMachine`/`deposit` | owner-gated (+`setPolicy` browser-encrypted blob) | Only the Owner EOA; pause/withdraw work with all off-chain services offline (VLT-04, DASH-16) |
| B10 | Dashboard/SDK ↔ proxy `/info` + RPC | Enclave pubkey, registry status, chain state | read-only | Consumers verify key == `activeMachine` + `PRODUCTION` + extension **before** encrypting (DASH-07, SDK-08) |

**Confidentiality of B2/B4/B5/B6 in REAL vs SIMULATED:** in **REAL** the ciphertext and in-enclave plaintext are confidential from the host and the machine key is isolated. In **SIMULATED** the host can observe the plaintext at the Enclave and can extract the key to forge — so B5/B6 confidentiality is **stubbed** (the crypto runs, but the host sees behind it). B2's Gateway-blindness, B3's opacity-to-Vault, and B7/B8's exact-`to`/`value` EIP-1271 attestation + the token's nonce/window binding hold in **both** modes because they rest on contract logic (the EIP-1271 signer pin + the token's EIP-3009 checks), not on hardware isolation.

---

## 4. MCP agent-connection UX (concrete, post-fix — agent-safe, agent-blind)

**Model (EXECUTION_PLAN 2026-07-24 benchmark):** AgentVault mirrors the Coinbase Agentic-Wallet shape — *operator provisions a scoped, capped spend permission; the agent runtime points at it and gets bounded spend, not a key* — but rebuilt on decentralized, on-chain-attested Flare FCC instead of a centrally-operated AWS Nitro + MPC keyshare. **Deliberate divergence we preserve: our Agent is blinder than Coinbase's — it cannot read its own policy** (ENC-17, §8/§14). Scope guardrail: borrow UX shape + vocabulary only; no MPC, multi-framework adapters, Fund/Trade/Earn, gasless paymaster, or multi-chain.

**Two surfaces, cleanly split:**

- **Owner surface = Dashboard** (Owner CLI is roadmap). Owns every authority-changing op and the "caps" vocabulary — **per-transaction limit → `maxPerPayment`**, **spending limit / session cap → `budgetWindow`**, **allowlist → `vendorAllowlist`**, **rate limit → `rateLimit`** — which is **Owner/pitch-only** (Owner Dashboard + docs/pitch narration) and **never** appears in an agent-facing MCP tool name, description, or schema. The Owner sets these out-of-band; that *is* the scoped permission.
- **Agent surface = `agentvault` CLI (deterministic demo driver) + MCP server**, both thin over the Agent SDK. The MCP server runs inside the agent runtime, so — because the runtime is untrusted — it exposes **only agent-safe tools** and holds **no** authority-changing tool.

**MCP tools (the entire surface):**

| Tool | Delegates to | Returns | Agent-safe because |
|---|---|---|---|
| `discover_payment_terms(resource_url \| body_402)` | SDK-01 | parsed §4 terms or `UNSUPPORTED_TERMS` | read-only parse |
| `request_payment(resource, terms)` | SDK-02/03/04/05/06/07 + SDK-08 precheck | `PAID{txHash}` \| `DECLINED` \| `UNSUPPORTED_TERMS` \| `VAULT_PAUSED` \| `ENCLAVE_UNAVAILABLE` \| `SETTLEMENT_FAILED` | worst case is a spend **within** the Owner's already-set policy |
| `payment_status(attempt_id)` | SDK-05 | the Agent Status enum | non-sensitive |
| `vault_info()` | RPC reads | `{ paused, balance, policyLoaded? }` **only** | non-sensitive, already-public chain status; **never** the four rules, remaining budget, counters, or any Reason Code |

**Credential flow (agent identity):** the Dashboard issues the 256-bit Credential once (DASH-08); the operator configures it out-of-band into the MCP server / CLI (env/secret). The Agent's connection is that scoped Credential — like a Coinbase session permission. The MCP server presents the Credential **only inside** the SDK's ECIES `encRequest` (never in a tool arg, tool result, log, or model-visible field) and never returns the Credential, the Reply private key, or a bearer Authorization (MCP-03).

**`request_payment` path (agent → settle):**

```
Agent runtime → MCP.request_payment(resource,terms) → SDK
  SDK-08: fetch proxy /info key → derive addr → verify == activeMachine + PRODUCTION + extension  (fail → ENCLAVE_UNAVAILABLE)
  SDK-02: read Vault.policyEpoch(); mint requestId(32B CSPRNG) + ephemeral ReplyKey;
          build §6.1 request; ECIES→Enclave key; send ciphertext only  → GATEWAY
  GW-01/02: Vault.requestPayment(encReq)[gas,fee]; record instructionId; poll result
  VAULT: opaque encReq (VLT-12) → stamp epoch → REQUEST_PAY via sendInstructions([activeMachine]) (VLT-13)
  ENCLAVE: decrypt → schema → quarantine → credential → epoch-triple → replay-consume →
           4 rules → node POST /sign(EIP-712 preimage) → ECIES(EIP-3009 auth,sig)→ReplyKey (ENC-07..21, §3)
  GW-03: return ReplyKey ciphertext unchanged
  SDK-04: decrypt with ReplyKey; verify signer==activeMachine + exact fields; destroy ReplyKey
        → VENDOR (reference x402 server, unmodified): X-PAYMENT → facilitator.settlePayment
        → token.transferWithAuthorization → Vault.isValidSignature (EIP-1271) → 200+data (API-09/10)
  SDK-06: PAID{txHash}   (or ENC-17 uniform refusal → SDK-05 DECLINED)
```

---

## 5. Demo sequences (canonical 1.00 / 0.12 / 0.40 fixture)

### 5.1 SET_POLICY (beat 2)

```
Dashboard: compose Policy JSON = 4 rules + machine-populated metadata
           {ownerAddress, vaultAddress, chainId:114, policyEpoch:next, credentialHash, ownerMonitoringPubKey}   (DASH-04)
Dashboard: fetch proxy /info key → derive addr → verify PRODUCTION + getExtensionId==vault.extensionId          (DASH-07)
Dashboard: §2 validate client-side (DASH-05) → ECIES-encrypt in browser → Policy Blob                           (DASH-06)
Owner   → Vault.setPolicy(blob) [owner-gated]                                                                    (VLT-04)
Vault   : policyEpoch++ , forward FCC instruction fee, emit PolicySet, sendInstructions([activeMachine], SET_POLICY{epoch,blob}) (VLT-09/10, §6.1)
Enclave : POST /action → node /decrypt (ENC-03) → §2 + vault·chain·owner + epoch==instr (ENC-04)
          → epoch > last-seen (ENC-05) → store, reset counters, status 1 + epoch                                 (ENC-06)
Dashboard: poll /action/result/{id} → verify native envelope signer==activeMachine (DASH-15, §6.1) → NONE→PENDING→LIVE
FAIL-CLOSED: epoch advanced but status 0 / timeout → RECOVERY_REQUIRED (not prior LIVE)                          (§5, DASH-15)
```

### 5.2 REQUEST_PAY approve + settle — one of the three 0.12 passes (beat 4)

```
CLI/MCP → SDK
SDK-08 : /info key == activeMachine + PRODUCTION + extension?  (fail → ENCLAVE_UNAVAILABLE)          ← explicit pre-encryption check
SDK-02 : read policyEpoch; requestId+ReplyKey; §6.1 request; ECIES→Enclave; ciphertext → Gateway
GW-01/02: Vault.requestPayment(encReq)[gas+fee]; record instructionId; poll                          (paused → VAULT_PAUSED, GW-05/VLT-11)
Vault  : encReq opaque (VLT-12); stamp epoch; sendInstructions([activeMachine], REQUEST_PAY{epoch,encReq}) (VLT-13, G3 routing)
Enclave: decrypt (ENC-07) → §6.1 schema (ENC-08) → <300s quarantine? (ENC-10) → credential==hash (ENC-09)
         → epoch(instr==req==policy) (ENC-11) → requestId consume-before-eval, replay→REPLAYED (ENC-21)
         → valueAtomic→USD par (ENC-12) → rules allowlist→max→budget→rate, inclusive (ENC-13/14)  → PASS
         → build §3 EIP-3009 auth (nonce=keccak256(requestId,resourceHash,policyEpoch)) → node POST /sign over the EIP-712 preimage (machine key) (ENC-15, §3)
         → counters++ at issuance (ENC-15/16) → ECIES(auth,sig)→ReplyKey, status 1                  (§6.1)
GW-03  : ReplyKey ciphertext unchanged → SDK
SDK-04 : decrypt(ReplyKey); verify signer==activeMachine + requestId/resourceHash/to/value/policyEpoch; destroy ReplyKey
       → Vendor: X-PAYMENT (PaymentPayload header, §4)
Vendor+facilitator (reference stack, unmodified, API-09): verify standard X-PAYMENT → facilitator.settlePayment [Vendor gas key, permissionless VLT-30]
token.transferWithAuthorization(from,to,value,validAfter,validBefore,nonce, v,r,s):
   token binds EIP-712 domain + from=Vault → exact to/value (VLT-17 [DEP]) → validity window (VLT-19 [DEP]) → nonce unconsumed (VLT-20 [DEP])
   → SignatureChecker.isValidSignatureNow(from=Vault, digest, sig) → Vault.isValidSignature(digest,sig):
        tryRecover(EIP-191(digest)) == activeMachine + static PRODUCTION(2) + extension (VLT-15/16), unpaused (VLT-31) → magic 0x1626ba7e
   → value ≤ Vault balance (VLT-25 [DEP], ERC-20; NO fee) → atomically mark authorizationState[from][nonce] + transfer value Vault→to (VLT-26 [DEP])
   → whole settle reverts atomically on any failure (VLT-28 [DEP]) → Transfer + AuthorizationUsed events; facilitator PaymentSettled (VLT-29 [DEP])
Reference server: 200 + SettlementResponse (API-09)   →  SDK-06: PAID{txHash}
```

Runs 1–3: cumulative settled 0.36; balance (1.00 − 3·0.12 = 0.64) stays sufficient (API-07, **no fee**). Dashboard shows three settlements + explorer links (DASH-13).

### 5.3 Fourth attempt declines (beat 5) — uniform refusal + Owner-only detail

```
4th 0.12 → windowSum 0.36 + 0.12 = 0.48 > 0.40 budgetWindow → budget-window rule fails ONLY (ENC-13)
Enclave: uniform refusal to requester (ENC-17); status 0 result = ECIES(ownerMonitoringPubKey, {timestamp,payTo,usd,failedRuleIds}) (ENC-18, §6.1);
         log literal "payment declined"
GW-03 → uniform decline → SDK-05 DECLINED → MCP/CLI: DECLINED   (Agent learns nothing about why)
Dashboard (DASH-14): enumerate ≤256 PaymentRequested IDs → fetch results → verify §6.1 envelope vs activeMachine
         → decrypt owner-detail with Owner-Monitoring key → show vendor, USD, failed rule = budget window
         (labels chain history "settled spend", not authoritative remaining budget — DASH-12)
```

### 5.4 Pause + withdraw (beat 6) and machine rotation (recovery)

```
Owner → Dashboard pause() chain tx (DASH-16, VLT-04) → next requestPayment reverts (VLT-11) → SDK VAULT_PAUSED (GW-05); isValidSignature returns 0xffffffff so no settlement completes (VLT-31)
Owner → withdraw(amount ≤ balance): debit before transfer, non-reentrant (VLT-32/33/34) — works with Enclave + Gateway offline (DASH-16)

Restart / machine change (SIMULATED mints a new teeId per node start — G3):
  Enclave: no policy → fail closed (ENC-02) + 300 s quarantine (ENC-10)
  Owner: pause → setActiveMachine(newTeeId) requires PRODUCTION + extension, only while paused (VLT-36)
       → Dashboard re-encrypts retained Policy JSON to new key at next epoch (DASH-10) → setPolicy → wait LIVE → unpause
       → operationally pause/ban the superseded teeId (G3 backstop);  routing stays sendInstructions([activeMachine]) (VLT-10/13)
```

---

## 6. REAL vs SIMULATED map (§DM / §14)

| Property | REAL (GCP Confidential Space, `MODE=0`) | SIMULATED (MVP demo, `MODE=1`, Coston2 + local/ngrok) |
|---|---|---|
| Policy/Credential confidentiality from host | **Holds** | **Does not hold** — host/Operator can observe in transit + at rest |
| Signing-key isolation | **Holds** | **Does not hold** — host can extract the key + forge (max exposure = deposited balance) |
| Code/hardware attestation | **Holds** | **Simulated** — do not call it real attestation |
| Service Operator power | Censor/delay, **not spend** | Censor/delay **and forge up to deposited balance** |
| **Holds in BOTH** | Agent has no payment key + sends no tx; Vendor owns settlement gas; Gateway zero spend discretion; Vault (EIP-1271) attests exact `to`/`value` + signer pin/registry + pause; the settlement **token** enforces validity window + one-time-nonce replay; epoch committed in the nonce, enforced operationally; deposited-balance bound; Owner pause/withdraw with all off-chain services offline | (same) |

Per-component rendering: the Dashboard shows a persistent mode banner; the CLI/MCP print the SIMULATED disclosure; the demo's closing line (beat 7) discloses SIMULATED **before** any confidentiality claim (DM-01/02). B5/B6 (§3) are the boundaries whose confidentiality is *stubbed* in SIMULATED; the Vault's exact-`to`/`value` + signer-pin + pause checks and the token's validity-window + one-time-nonce checks are *real in both modes* (the epoch is operational, not an on-chain check).

---

## 7. Gate placement + carried spine debt

All four gates are **CLOSED** on real Coston2 evidence (EXECUTION_PLAN, 2026-07-24). Where each attaches:

| Gate | Attaches at | Status / evidence |
|---|---|---|
| **G1** live write path | `Vault.setPolicy`/`requestPayment` → `sendInstructions` on new diamond, `LANGUAGE=go` | **CLOSED** — all 8 `test.sh` steps mined; deployed Go extension is authoritative, TS handler reference-only [S: EXECUTION_PLAN G1] |
| **G2** payload sizes | SET_POLICY / REQUEST_PAY message build (§6.1) + result envelope | **CLOSED** — 4 payloads fit 100 KB `MaxInstructionSize` with ~16–20× margin; `vendorAllowlist maxItems:32` is the binding bound; no new cap needed [S: EXECUTION_PLAN G2] |
| **G3** single-active-machine | VLT-10/13 routing + VLT-16/36 pin | **CLOSED, vindicates reqs** — registry does **not** auto-enforce single-active; route `sendInstructions([activeMachine])` (targetable, ABI-proven) **and** operationally pause a superseded teeId. VLT-16 + VLT-36 are the required backstop [S: EXECUTION_PLAN G3] |
| **G4** identity closure | `isValidSignature` signer recovery (VLT-15/16) + native envelope (§6.1 → DASH-14/15, SDK-04) | **CLOSED** — native envelope signer == `/info` teeId == registry active PRODUCTION machine; §3 profile confirmed current [S: EXECUTION_PLAN G4] |

**Carried spine debt (implementation, not a gate or a requirement change).** These belong to the contract/crypto-spine milestone (EXECUTION_PLAN step 3):

1. **Handler imported-key → machine `POST /sign`.** `go/internal/extension/extension.go::processPolicySign` today signs `OriginalMessage` with the fce-sign **imported** key (`signECDSA`). The real REQUEST_PAY handler (`processRequestPay`) must instead build the EIP-3009 authorization and call the node **`POST /sign` over the EIP-712 preimage** (`0x1901‖domainSeparator‖structHash`; machine key, EIP-191 digest, `vRaw∈{0,1}`), so the `isValidSignature` signer (VLT-15/16) recovers to `teeId`. §3/VLT-15/16/ENC-15 already specify this — no spec edit. [S: EXECUTION_PLAN G4 "one remaining gap"; §O-A]
2. **Routing.** `InstructionSender.sol` uses `getRandomTeeIds(extId,1)`; the Vault must call `sendInstructions([activeMachine], params)`. VLT-10/13 already say "addressed to the stored `activeMachine`" — implementation note only. [S: EXECUTION_PLAN G3]
3. **Status enum.** VLT-16's `PRODUCTION` maps to numeric status **2** on the new diamond (`{NONE,INITIALIZED,PRODUCTION,SUSPENDED,PAUSED,BANNED}`). Name-based wording stands; the implementer maps to 2. [S: EXECUTION_PLAN G4]

---

## 8. Test allocation on the evidence ladder

Ladder (EXECUTION_PLAN): 1 Specified · 2 Source-supported · 3 Component-proven · 4 Integrated-proven · 5 Demo-proven. Mocks prove AgentVault logic but **cannot** close an FCC-identity or Coston2 claim — G4 stays the separate real-FCC proof (rung 5).

| Component | How proven | Rung | Notes |
|---|---|---|---|
| Vault (VLT — owned subset) | Foundry unit tests, registry + USDT0 mocks: `isValidSignature` magic/invalid + `tryRecover`; **the VLT-16 registry read inside the view under the token's `STATICCALL`** (NOT covered by the PoC — first test); paused-reject (VLT-31); tamper `to`/`value` reject (VLT-17 via token digest); deposit / epoch / pin+rotation / withdraw. **Token-enforced `[DEP]` checks (validity window, nonce replay, over-balance revert, atomic transfer — VLT-19/20/25/26/28) verified ONCE via `poc/x402-eip1271` + one e2e, not re-unit-tested. No fee math.** | 3 (DEP → 4) | Folds the 8 PoC cases; shares the EIP-3009 digest vector with the Enclave (Solidity ↔ Go) |
| Enclave (ENC-01…21) | Go component tests: 4 rules inclusive + fixed order, epoch triple, quarantine, replay consume-before-eval, uniform refusal, owner-detail ECIES, Reply-Key encrypt, fail-closed no-policy | 3 | Real node `/sign` machine-identity = **G4** (rung 5, kept separate) |
| Gateway (GW-01…05) | Component test: ciphertext-only relay, instructionId poll, uniform decline, `VAULT_PAUSED` mapping | 3 | Assert GW never sees plaintext (GW-04) |
| SDK (SDK-01…08) | Component tests: 402 parse/select, SDK-08 precheck, encrypt, SDK-04 verify, status FSM, retry-once | 3 | Reply-key destroyed-after-use assertion (SDK-03) |
| Reference stack (API-07/08/09/10) | **Owned:** API-07 fixture assertion + the one-line `SignatureChecker` token patch (fold the PoC cases). **DEP:** API-09 reference server + `X402Facilitator` verified once via **one e2e** (Milestone 5) — we do not unit-test Flare's stack. | owned 3 / DEP 4 | Unmodified Flare reference x402 server + `X402Facilitator` + EIP-3009 token |
| MCP (MCP-01…06) | Component tests: tool schema; **agent-safe boundary** (no owner-authority tool present); credential confinement (never returned/logged); `vault_info` non-sensitive-only; `request_payment`/`payment_status` PAID body+txHash (MCP-06); delegates to the x402 orchestration | 3 | Built + component-tested (Tasks 2–3); wraps `go/pkg/x402`, inherits SDK proofs |
| Dashboard (DASH-01…19) | Component tests: §2 client validation, browser ECIES, envelope verification, state machine, ≤256 blocked-attempt scan, chain-only pause/withdraw | 3 | RPC + proxy mocked for determinism |
| DM-01/02 | Snapshot/label assertions on every surface | 2–3 | Mode banner + closing-claim ordering |
| **Vertical slice** | `agentvault` CLI walking skeleton: SET_POLICY + the canonical 1.00 / three-0.12 / fourth-declines fixture on SIMULATED Coston2 | 4→5 | One command to start, one to test (EXECUTION_PLAN step 4) |

---

## Design rationale

**Confirmed correct (adopted from the proposed design):** the six-component split; the agent-safe, pay-flow-only MCP boundary; the operator-provisioned Credential presented only inside ciphertext; pinned-machine routing; the `agent → MCP → SDK → Gateway → Vault → Enclave → settle` path; the Vault absorbing the sole-InstructionSender role (§T).

**Corrected (each grounded):**
- **`vault_info` must not expose the policy.** The earlier proposal returned a policy summary in Coinbase vocabulary to the Agent — this contradicts **ENC-17** (uniform refusal; no Reason Code to requester), **ENC-19** (`/state` non-sensitive only), **DASH-12** (policy summary is Dashboard-side), and the policy-secrecy principle in North Star **§8/§14**. Fixed: `vault_info` returns only `paused`/`balance`/`policyLoaded?`; the "caps" vocabulary lives solely on the Owner Dashboard. This makes the Agent *blinder* than Coinbase's — a deliberate advantage (§5/§4).
- **Dashboard promoted to a first-class component** with its full DASH-01…19 allocation (was under-weighted in the six-component sketch).
- **SDK-08 pre-encryption check made explicit** in the REQUEST_PAY sequence (§5.2), alongside the SDK-04 result-side `signer==activeMachine` check.

**Patterns adopted from the reference implementations:**
- *From `../fce-sign`* — the **framework/app split** (`New`/`actionHandler`/`stateHandler`/`buildResult`/`decryptViaNode`/crypto helpers are DO-NOT-MODIFY; the app owns `processAction` routing + `processVault/*`). AgentVault extends it by replacing the imported-key `processPolicySign` demo with `processSetPolicy` + `processRequestPay` and adding `SET_POLICY`/`REQUEST_PAY` op-commands. The **`InstructionSender.sol` pattern** (per-op function builds `TeeInstructionParams` → `sendInstructions`) is absorbed into the Vault, with `getRandomTeeIds` swapped for `[activeMachine]` (G3). The **`decryptViaNode` `/decrypt` idiom** realizes ENC-03/07. The **`run-test` harness** shape informs the component/integration tests. [S: fce-sign `go/internal/extension/`, `contracts/InstructionSender.sol`]
- *From `../flare-foundry-starter/src/weatherInsurance/`* — the **idiom of gating a fund-moving state transition on verified attested data** (`WeatherIdAgency.resolvePolicy` pays out only after `isJsonApiProofValid`; explicit `PolicyStatus` enum guards transitions). AgentVault's EIP-1271 `isValidSignature` mirrors the shape — attest the registered signer on-chain before the settlement **token** moves funds under its EIP-3009 nonce/window guard (the Vault authorizes; the token transfers). **Honest divergence:** `WeatherIdAgency` verifies an **FDC `verifyWeb2Json` proof**, whereas AgentVault verifies the **native TEE ActionResult envelope** (`isValidSignature` signer recovery on-chain, §3/VLT-16; envelope verification off-chain, §6.1 — the vehicle proven in `go/tools/cmd/g4-verify`). Same idiom, different attestation vehicle — cited, not conflated. [S: `WeatherIdAgency.sol`; `g4-verify/main.go`]

**Where AgentVault legitimately exceeds both references:** neither has fund custody + settlement, a private multi-rule policy engine, a capability-bounded relay, an SDK, or an MCP surface. Those are AgentVault-original and carry the bulk of the 97 requirements (the settlement token/facilitator being reused unmodified, not original — §DEP).

**Scope cuts held (§11):** singleton MVP only; the vertical slice is the 1.00 / 0.12 / 0.40 fixture; MCP is a thin adapter (no MPC, multi-framework adapters, Fund/Trade/Earn, gasless, multi-chain); no public duplicate caps; no FTSO/native/XRPL/PMW.

### Deferred to testing (recorded [Q]/[A], not architecture blockers)

- **[A]** Request `resource` string worst-case size (assumed ~2 KB; headroom to ~48 KB before the 100 KB limit — G2). *Revisit if real resource URLs are larger.*
- **[A]** End-to-end instruction+result latency vs the SDK 10 s timeout (SDK-05) and the 300 s quarantine interplay. *Measure at integration; tune timeouts (§16 risk 5).*
- **[A]** Cross-language ECIES interop (browser/JS Dashboard + JS SDK ↔ Go Enclave) on the secp256k1 + AES-128 + SHA-256 profile (§3). *Verify a round-trip early in the spine.*
- **[A]** Coston2 USDT0 decimal profile (§6.2 assumes ≤ 8, no rounding). *Verify token decimals at deploy; reject otherwise.*
- **[Q]** x402 v2 exact spec commit + transport header names (§4). *Pin at implementation.*
- **[Q]** MCP transport (stdio vs SSE) for the demo host. *Decide at Step 4; does not affect any trust boundary.*

---

## 8.1 MCP Agent Surface (MCP-01…06) — applied

*Status: applied.* The MCP server's requirement family is folded into `docs/REQUIREMENTS.md` as the OWNED `## MCP Agent Surface (MCP)` section (MCP-01…06) and is part of the OWNED build+test list and the 97-requirement total (REQUIREMENTS.md §DEP, §TR). It is no longer a flagged delta or a proposal — MCP-01…06 are real, built, and component-tested requirements (Tasks 2–3). The six statements below restate that family here for architectural context (component allocation §2, trust-boundary cross-references §3); wording is kept identical to REQUIREMENTS.md, which is the normative source of truth if the two ever drift.

**MCP-01** *(ubiquitous)* The MCP server shall expose only the tools `discover_payment_terms`, `request_payment`, `payment_status`, and `vault_info`, and shall expose no vault-initialization, deposit, policy, credential-rotation, pause, or withdraw tool. [D] — Trace: §14; ENC-17
**MCP-02** *(ubiquitous)* The MCP server shall implement its tools over the x402 orchestration (SDK-01…08 behavior), calling the `go/pkg/x402` crypto core, and shall itself hold no signing key and construct no chain transaction. [D] — Trace: SDK-01…08
**MCP-03** *(ubiquitous)* The MCP server shall be configured out-of-band with the operator-provisioned Credential, present it only inside the orchestration's encrypted request, and never return the Credential, the Reply private key, or a bearer Authorization to any tool caller, log, or model-visible field. [D] — Trace: GW-04; SDK-03
**MCP-04** *(event)* When a caller invokes `vault_info`, the MCP server shall return only `paused`, on-chain `balance`, and an optional `policyLoaded` boolean, and shall never return the four policy rules, remaining budget, counters, or any Reason Code. [D] — Trace: ENC-17; ENC-19; DASH-12
**MCP-05** *(event)* When `request_payment` resolves, the MCP server shall return a single, unambiguous Agent Status (SDK-05) — surfacing pause only as `VAULT_PAUSED` and never a specific Reason Code — augmented on `PAID` per MCP-06. [D] — Trace: ENC-17; SDK-05
**MCP-06** *(event)* When `request_payment` (or `payment_status`) reports `PAID`, the MCP server shall return the Vendor's HTTP-200 resource body together with the settlement transaction hash. [D] — Trace: 4.3; SDK-06

**Implementation notes (non-normative, factual).** `request_payment` is **synchronous**: it blocks for the full x402 round trip (discover → encrypt → relay → decrypt → verify → settle) and emits MCP progress notifications while it waits. `payment_status` does not start a new attempt — it **reconciles** the outcome of a prior `request_payment` call by `attempt_id`. The server keeps a **best-effort in-memory attempt log** keyed by `attempt_id` to answer `payment_status`; the log is **lost on restart** (no persistence layer). On-chain settlement — the settlement token's `Transfer`/`AuthorizationUsed` and the facilitator's `PaymentSettled` — remains the authoritative record regardless of the attempt log's state.

No other requirement or journey change is forced by the MCP surface or the gate findings. The three carried-debt items in §7 are implementation notes against already-correct requirements, not deltas.
