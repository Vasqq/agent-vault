# AgentVault — Hackathon Execution Plan

*Status: 2026-07-24 · Submission deadline: 2026-08-14*

This is the bridge from the approved product definition to a working submission. It does not replace the North Star, journeys, or requirements.

## The delivery chain

`North Star → User journeys → Requirements → Architecture snapshot → Executable risk gates → CLI walking skeleton → Dashboard and demo → Submission evidence`

- The **North Star** owns the problem, user, differentiation, and honest product claim.
- The **journeys** own the observable experience. Do not add implementation function names to them.
- The **requirements** are the acceptance contract.
- The **architecture snapshot** assigns requirements to components, interfaces, trust boundaries, and tests.
- **Tests and running proofs** establish facts. Source reading and diagrams establish plausibility, not runtime proof.
- The **implementation** grows as vertical slices; it is not generated as one whole-system pass.

## Evidence ladder

A claim advances only when its evidence exists in the repository or on Coston2:

1. **Specified** — the behavior is unambiguous in `docs/REQUIREMENTS.md`.
2. **Source-supported** — primary framework or protocol source supports the design.
3. **Component-proven** — an automated unit/component test passes.
4. **Integrated-proven** — the real participating components pass together locally or in SIMULATED FCC.
5. **Demo-proven** — the canonical flow passes on the declared demo deployment, with transaction/result evidence.

Mocks can prove AgentVault logic but cannot close an FCC identity or Coston2 integration claim. Each spike must preserve its command, test, relevant addresses/hashes, result, and limitations.

## Current position

| Capability | Current evidence | Status |
|---|---|---|
| Stock FCC `updateKey`/`sign` instruction round trip | Historical Coston2 SIMULATED run | Proven for the imported-key example |
| Custom handler can allow/refuse before signing | Historical `POLICY_SIGN` run | Proven for a trivial rule and imported key |
| Registry can resolve known `teeId → extension → InstructionSender` | `registry-check` Coston2 read | Proven separately |
| Registered machine-identity signer equals `/info` `teeId`, pinned machine, and verified result signer | GREEN — native `ActionResult` envelope signer == `/info` teeId == registry active(PRODUCTION) machine, real Coston2 evidence; §3 `/sign` digest source-confirmed against tee-node v0.0.21 | **G4 CLOSED for envelope + registry closure; one handler gap remains (see below)** |
| Current Coston2 instruction/registration write path | GREEN — agent-vault's own extension, all 8 steps incl. policySign, mined, new diamond; **re-confirmed green on the 2026-07-24 fresh redeploy** (see below) | **G1 CLOSED for agent-vault (migrated to new diamond; LANGUAGE=go)** |
| Worst-case encrypted payload/result sizes | GREEN — all four payloads measured worst-case; binding limit is the 100 KB framework `MaxInstructionSize`; worst-case policy ~5 KB and request ~6 KB of budget; policy + request accepted on-chain under machine B (see G2 CLOSED below) | **G2 CLOSED — 2026-07-24** |
| Exactly one active machine and safe rotation | GREEN — live Coston2 rotation proven; targeting is ABI-supported; registry does NOT auto-enforce single-active (see G3 CLOSED below) | **G3 CLOSED — 2026-07-24** |
| AgentVault Vault + four-rule policy engine + Gateway + Agent SDK + MCP agent surface | GREEN — all built test-first and **live-proven on Coston2** (EIP-1271 settle + private policy + EIP-3009 signing + standard x402; MCP: 3 PAID + a 4th budget DECLINE, agent-blind); validation checkpoint done | **Engine DONE** |
| Onboarding & packaging (run-your-own) + Owner Dashboard | Direction decided (research + journeys §7); `ONB` requirements next | **Current milestone** (dashboard last) |

The complete AgentVault authorization-to-USDT0-settlement chain is now **proven live on Coston2** (SIMULATED). The current milestone is packaging it so any developer can clone and run their **own** instance — see *Onboarding & Packaging* at the end of this file.

### Fresh redeploy — 2026-07-24 (new ngrok tunnel; full clean rebuild)

The ngrok tunnel rotated, so the extension was fully clean-rebuilt and redeployed (preserving `config/proxy/extension_proxy.coston2.docker.toml`). **All 8 `test.sh` steps green on mined Coston2 txs**, `LANGUAGE=go`, new diamond `0x1a9C4A0f…`. **These are now the live addresses — they supersede the 65636 / `0xeD5bBec1…` set recorded in the G1/G4 sections below.**

- InstructionSender **`0x17B2b08c1B2b41b06Bc6BA0fcCEFf15674E3c281`**; extension **65687 (0x010097)**; TEE machine **`0xD219e7D0fccC81ECBaBdF6FD9BaE0aE0272A90f4`** → **status 2 (PRODUCTION)**, verified via `check-tee-state` (active TEE set for ext 65687: **count=1, contains-this-TEE=true**).
- TEE test-signer address `0x96216849c49358B10257cb55b28eA603c874b05E`; governance signers `[0xA0A7D885…]`, threshold 1.
- The prior deployment (65636 / machine `0x07BD…`) is retired. G4's identity-closure proof and G1's evidence still hold structurally (same handler, same diamond, same signing scheme); only the address triple changed. Any G2 run must target **this** deployment.
- **NOTE — machine rotated during G3 (2026-07-24).** InstructionSender `0x17B2b08c…` and extension `65687` are unchanged, but the live active machine is now **B = `0x08A94A50c2E13C11088387609b7795A1CdbA3C21`** (PRODUCTION, sole active-set member). Machine **A = `0xD219e7D0…` is PAUSED** (status 4, rejectable) and was deliberately not restored. **This is the current live machine.**

### G3 CLOSED — 2026-07-24 (single-active-machine trust model proven on live Coston2)

The gate's three questions were answered with real evidence (registry reads + a real on-chain rotation + end-to-end routing; no mocks on identity/routing). Requirements were **not** rewritten — the finding vindicates them.

**Q1 — enumerate & hold-to-one:** baseline `getActiveTeeMachines(65687)` = `[0xD219…90f4]` (count 1). The VLT-16 "is this signer THE active machine" check = `getTeeMachineStatus(signer)==2 (PRODUCTION)` **and** `getExtensionId(signer)==65687` **and** `signer==Vault.activeMachine` (the VLT-36 pin) **and** active-set length==1.

**Q2 — targeting verdict (ABI-sourced): TARGETABLE, not random-only.** Flare's real binding exposes `sendInstructions(address[] _teeIds, tuple _instructionParams) -> bytes32` — `_teeIds` is caller-supplied and validated (`TeeMachineNotAvailable`/`TeeNotFound`/`ExtensionIdMismatch`/`NoTeeMachinesSpecified`). `getRandomTeeIds(uint256,uint256)` is a *separate* helper our `InstructionSender.sol` chooses to call. So VLT-10/13 "addressed to the stored activeMachine" is directly implementable via `sendInstructions([activeMachine])`.

**Q3 — rotation & stale rejection (real):** the TEE machine key is **random per node start** (`node.Initialize`→`crypto.GenerateKey`; `teeId=keccak(pubkey)[12:]`), so restarting `extension-tee` minted machine **B = `0x08A94A50…3C21`**. Registering B while A remained active grew the set to **count 2** — and `getRandomTeeIds(ext,1)` selected the **stale A whose key no longer exists** (routes to a dead machine). `pause(A)` (tx `0x2f4e0648…`, block 33204515) returned the set to `{B}` count 1, A→status 4 PAUSED. All 8 `test.sh` steps then pass green under B (updateKey status=1; sign & policySign recovered==expected `0x9621…b05E`; short-message refused).

**The load-bearing architecture input:** **the FCC registry does NOT auto-enforce single-active-machine.** A restart mints a new machine and does not retire the old, so the active set silently grows and random routing can hit a stale/dead machine. This makes VLT-16 (pin + PRODUCTION + extensionId) and VLT-36 (rotate only while paused) the required backstop, not optional. **[D] Spine decision (Step 3): route via explicit `sendInstructions([activeMachine])` (deterministic, ABI-supported) AND operationally pause/ban a superseded teeId after any rotation (belt-and-suspenders).** `InstructionSender.sol`'s `updateKey`/`sign`/`policySign` are modifiable to do this; DO-NOT-MODIFY members untouched. No contract or requirement was changed in this investigation gate.

**Demo-ops gotcha:** in SIMULATED mode the machine key is ephemeral — **every node restart mints a new machine** and requires re-register + re-pin (and pausing the old one). In REAL FCC the key is hardware-persistent; this is a SIMULATED-only operational cost. Budget for it in the demo runbook.

### G2 CLOSED — 2026-07-24 (encrypted-payload & result-envelope size gate)

All four closed payloads built at worst case, ECIES-encrypted under the live Enclave key with the framework's exact profile, measured at every stage; worst-case **policy** and **request** pushed through real `sendInstructions` under machine B — both accepted, status=1, results returned.

**Limits & sources:**
- **Binding limit = 100 KB `MaxInstructionSize`** (tee-node `settings.go:63`), enforced in `pkg/processorutils.Parse` against the JSON-encoded `DataFixed`. Raw bytes ride as `"0x"+hex` (~2× inflation), so budget against the hex-encoded size.
- Aggregated variable messages = 1 MB (`MaxVariableMessageSize`); action total = 10 MB.
- On-chain: Coston2 block gasLimit 28,000,000; **no** diamond-side length cap (instructions-facet ABI has only `MessageEmpty()`) → gas-bounded, not length-capped.
- Result envelope: fetched **off-chain** via `GET /action/result/{id}` — no on-chain size cost, no numeric tee-node cap on `ActionResult.data`.
- ECIES overhead = 113 B/payload (secp256k1 + AES-128 + SHA-256).

**Four payloads (worst case):**
| Payload | Worst-case construction | Size vs. limit | Margin |
|---|---|---|---|
| policy (`SET_POLICY`) | 32-vendor `vendorAllowlist` (§2 `maxItems:32`) + all fields maxed | ~5 KB of 100 KB `MaxInstructionSize` | ~20× |
| request (`REQUEST_PAY`) | max fields + `resource`=2048 B `[A]`; ciphertext 2724 → msg 2848 → DataFixed JSON 6145 | ~6 KB of 100 KB | ~16× (6.0% used) |
| approval result | native signed `ActionResult` envelope | off-chain; returned `data` 2496–3072 B on live sends | vs. 1 MB → ~350×+ |
| owner-refusal result | JSON `{timestamp,payTo,usd,failedRuleIds}`, all 4 rules failed, ECIES→owner key | ciphertext 294 → data 590 B | 1 MB off-chain → ~1777× |

**Live on-chain confirmation (machine B):**
- worst-case policy (carrier) → id `0x…367dab160d62c3005b568133c5c384ad054f6123dea2540ea47` → **status=1**, returned `ActionResult.data` = 2496 B.
- worst-case request, 2848-byte message → id `0xf8334a723a0b840428df5a44d08d59bae1794819c781c75467f84c22ec17538c` → **status=1**, returned data 3072 B.

**Verdict:** all four fit with wide margin — **no requirement needs a new cap.** The only unbounded field, `vendorAllowlist`, is already capped at `maxItems:32` in §2 (exactly what was used). Headroom: the request `resource` string `[A]` can grow to ~48 KB before threatening the 100 KB limit. Caveat (honest): SET_POLICY/REQUEST_PAY handlers aren't built yet on `feat/go-policy-handler`, so `policySign` was the transport carrier — sizes vs. framework limits are handler-independent, so this does not weaken the measurement. Reusable harness at `go/tools/cmd/g2-measure/` (alongside `g3-verify`/`g4-verify`). No contract or requirement changed.

---

## All four risk gates CLOSED (2026-07-24) — clear to write ARCHITECTURE.md

G1 (live write path), G2 (payload sizes), G3 (single-active-machine trust model + targetable routing), G4 (machine-identity closure) are all green on real Coston2 evidence. The four load-bearing FCC assumptions the architecture depends on are now proven, not assumed:
- **Write path works** on the new diamond via `LANGUAGE=go` (G1).
- **Payloads fit** with ~16–20× margin under the 100 KB framework limit (G2).
- **The Vault can pin a specific machine** (`sendInstructions([activeMachine])`) and the registry does NOT auto-enforce single-active, so VLT-16/VLT-36 are the required backstop (G3).
- **Machine identity closes** end-to-end: native `ActionResult` envelope signer == `/info` teeId == registry active PRODUCTION machine; §3 signing profile confirmed current (G4).

**Step 1 — `docs/ARCHITECTURE.md` — DONE (2026-07-25, commit `15ff5ef` on `feat/go-policy-handler`).** Written via an architecture-review pass against the frozen spec + the two workspace FCC references (`../fce-sign`, `../flare-foundry-starter/src/weatherInsurance`) + the Coinbase/MCP model. 8 sections + design rationale + deferred-to-testing list. **Allocation independently verified:** all 97 requirements → exactly one owner (VLT 34 · ENC 21 · GW 5 · DASH 19 · SDK 8 · API 8 · DM 2 = 97; counts match REQUIREMENTS.md family-by-family), MCP-01…05 additive (not in the 97). Three seed findings fixed (vault_info reduced to non-sensitive per ENC-17/19/DASH-12; Dashboard first-class DASH-01…19; SDK-08 pre-encryption check explicit). Borrowed patterns honestly distinguished (weatherInsurance FDC `verifyWeb2Json` vs our native TEE `ActionResult` envelope — same idiom, different vehicle). Carried spine debt = 3 implementation notes (handler imported-key → node `POST /sign`; `sendInstructions([activeMachine])`; `PRODUCTION==2`), none a requirement change.
  - **Deferred to testing (recorded, not blockers):** resource-string worst-case size; e2e latency vs SDK 10s timeout / 300s quarantine; cross-language ECIES interop (JS↔Go); Coston2 USDT0 decimals; x402 v2 spec commit + header pin; MCP transport (stdio vs SSE).
  - **Decided (orchestrator, 2026-07-25):** fold the additive `MCP-01…05` block into `docs/REQUIREMENTS.md` (extending 97→102) so the untrusted Agent's front-door constraints (agent-safe/no owner-authority tools, Credential presented-only-in-ciphertext-never-returned, `vault_info` non-sensitive-only) become tested acceptance criteria. Additive — changes zero existing requirements. Drafted in EARS form when the MCP surface is built (Step 4), not before.

> ⚠️ **HISTORY BOUNDARY (2026-07-28 pivot).** The slices below (Vault settle spine, slice-2 live settle, policy-engine API-07 demo) describe the **SUPERSEDED custom-settlement path** (retained as the committed **fallback** until the stock x402 path is green); the gates (G1–G4), the FCC integration, the machine identity, and the four-rule policy engine remain **valid** — only settlement/scheme/fee changed (§O). See the pivot section below for the standard-x402 / EIP-1271 delivery.

**Step 3 — spine slice 1 DONE (2026-07-25).** Contract + cryptographic spine built test-first, all green: digest parity Go↔Solidity byte-identical (`go/pkg/authz/authz.go` ↔ `contracts/PaymentAuthorization.sol`, shared vector `test/vectors/payment_auth.json`, priv key 1 → signer `0x7E5F…Bdf`, both directions proven); `contracts/AgentVault.sol` USDT0 Vault — deposit/balance, monotonic epoch, consumed-nonce set, pause, activeMachine pin+rotation (VLT-36), setPolicy/requestPayment routing via `sendInstructions([activeMachine])`, settle with full exact-settlement verification (VLT-16), Owner exit; solidity-security patterns applied (CEI, inline nonReentrant on settle/withdraw, SafeERC20 wrapper for no-bool USDT0, owner-only authority, immutable fee, no receive/fallback). **53 Foundry + 4 Go tests, 0 failed**; red→green baselines captured. Settle-path covers replay, stale epoch, wrong signer, non-PRODUCTION/wrong-extension machine, profile/vault/chain mismatch, validity windows, redirected-recipient, tampered-value, failed/false-return transfer, and a reentrancy-atomicity proof. Hardening added (flagged): `initialize` gated to deployer (front-run protection), §6 ABI unchanged. Memory: [[project_vault_crypto_spine_built]].

**Security-review pass — DONE (2026-07-25).** Independent adversarial audit of `AgentVault.sol` + `PaymentAuthorization.sol`. **Verdict: the four custody guarantees hold** (exact-settlement, replay/epoch/pin, deposited-balance bound, Owner exit) — no path lets a privileged-but-untrusted party exceed the deposited balance. Findings:
- **HIGH — signature malleability (high-s twin) — FIXED test-first.** `recoverSigner` lacked the EIP-2 low-s guard; ecrecover accepted the high-s twin (same signer, distinct blob). Not a drain (replay keyed on signed `nonce`), but a missing custody-grade guard. Fix: `require(uint256(s) <= SECP256K1_HALF_N)`; new exploit test `test_Settle_RejectsMalleatedHighSSignature` (red→green); Go/Solidity digest parity preserved (both emit low-s). Suite 54 Foundry + 4 Go green.
- **MEDIUM — `setExtensionId` unbounded self-scan + lowest-id binding — DECISION: ADOPT FIX (orchestrator call, 2026-07-25).** The permissionless O(n) registry scan can be gas-DoS'd (bricks setup before funds at risk) and its first-match binding could be gamed into a wrong-extension → wrong-`activeMachine` drain if the registry permits arbitrary sender-naming (couldn't confirm; rated conservatively). Remediation: `setExtensionId(uint256 expectedId)` with an O(1) `getTeeExtensionInstructionsSender(expectedId) == address(this)` check — closes both by construction. **Smallest §6 ABI change** (setExtensionId gains `expectedId`); no VLT-01…36 semantic change. Engineering/security call, no product impact — not escalated.
- **INFO (left documented, not fixed):** `deposit` not `nonReentrant` (USDT0 trusted, no callback — no exploit); no sweep for forwarded native instruction-fee excess (relies on Flare `claimBack`; callers send exact fee).
- Clean (no finding): access control per §6, v/zero-address checks, VLT-36 rotation (no stale/race hole), enforced init ordering, deployer-gated `initialize`, fee rounding, fee-on-transfer defensively handled.

**MEDIUM fix — DONE (2026-07-25).** `setExtensionId(uint256 expectedId)` now does an O(1) `getTeeExtensionInstructionsSender(expectedId) == address(this)` check (scan removed); binds on match, reverts on wrong/absent id; ordering + set-once guards intact; §6 ABI updated; InstructionSender DO-NOT-MODIFY untouched. **60 Foundry + 4 Go green**, digest parity preserved. Both attack paths (O(n) gas-DoS, lowest-id foreign-extension binding) closed by construction. **→ The AgentVault fund-custody contract is built, independently audited, and clean.**

**Spine slice 2 — live-enclave wiring + first observable settle — DONE + VERIFIED ON-CHAIN (2026-07-25).**
- **Spine-debt #1 paid:** `go/internal/extension/vault.go` processes VAULT/REQUEST_PAY, builds the canonical §3 `PaymentAuthorization` (CSPRNG nonce, validBefore=now+300, epoch from on-chain stamp), machine-signs `authBytes` via tee-node `POST /sign`; imported-key POLICY_SIGN path deleted. Crypto closes: `POST /sign` = `crypto.Sign(TextHash(Keccak256(authBytes)))` → the §3 digest the Vault recovers to `activeMachine`. Test-first: `TestProcessRequestPay_SignerIsMachineKey`, `TestSettlePackingMatchesAuthBytes`. **60 Foundry + Go green, no regression.**
- **Deployed + configured on Coston2:** Vault `0x9b6D1f…`, **MockUSDT0** `0x420f9B89B7C65f1DeAe0Adb5f390904261165B71` (6 dec, SIMULATED — real USDT0 is mainnet-only; Flare x402 demos also mock it; swap = one-line redeploy of the immutable token), **extension 65706** (Vault = InstructionsSender), machine **`0xDd76Dadc81E8CB8Ee9D0d448D4da350A62606413`** (PRODUCTION, pinned).
- **Live on-chain proof (mined):** SETTLE `0x8e36618e6f0fca70f542040bcd0f406c13b2ef01ace22ef9ac8a65321d1ac0b8` — status 1, USDT0 moved vault 1,000,000→878,800, vendor 0→120,000, fee +1,200. REJECT — tampered value invalidates the machine signature → revert (exact-settlement demonstrated on-chain). **Recovered signer == pinned `activeMachine` == `/info` teeId** (`0xDd76Dadc…`) — identity closure genuine (G4).
- **One-command demo Liam can drive:** `./scripts/vault-demo.sh` (re-runnable, fresh CSPRNG nonce each run). Full record: `docs/SLICE2_LIVE_DEMO.md`. Runtime note: PRODUCTION took ~30 min waiting out the FTDC availability-404 epoch rollover (5859→5860), cleared on retry attempt 9.
- **Honest-claim:** SIMULATED (`MODE=1`) but the signer is the real registered machine; settlement token is a SIMULATED MockUSDT0; policy gate here is minimal/permissive (uniform-refusal shape) — **the real 4-rule budget enforcement is the NEXT increment, not yet demonstrated on-chain.**
- Commit this slice on `feat/go-policy-handler` (verified milestone; Liam controls merge to master).

**Step 4 increment 2 — real 4-rule policy engine — DONE + VERIFIED ON-CHAIN (2026-07-26).**
- **Built test-first:** new I/O-free engine `go/pkg/policy` (§2 schema parse/validate, §6.2 USDT0→USD, the four inclusive-boundary rules in fixed order allowlist→max-per-payment→budget-window→rate-limit recording every failed rule, ENC-15/16 issuance counters); handler `go/internal/extension/vault.go` `processSetPolicy` (ENC-03…06) + `processRequestPay` (quarantine→no-policy→decrypt→strict parse→epoch→credential auth→replay-consume→evaluate→pass: build+machine-sign+encrypt / fail: uniform ENC-17 + owner-only ENC-18 to monitoring key). **41 new tests (27 policy + 14 handler), Foundry 60/60, go vet clean**; boundary-mutation test proved teeth.
- **API-07 fourth-declines proven live on Coston2** (new machine `0x4bf82c05…`, PRODUCTION+pinned): fixture (maxPerPayment 0.15, budget 0.40, allowlist=[vendor], rate 4) → first three 0.12 **settled** (txs `0xb4f49265…`, `0x32788909…`, `0x1c565ed9…`; vault −121200 each = 0.12+1% fee, vendor +120000 each); **fourth declined by ONLY the budget-window rule** — agent got flat "payment declined", owner-monitor decrypted ENC-18 → `failedRuleIds:["budget-window"]`. Idempotent re-run (epoch 2). One-command: `./scripts/vault-demo.sh`. Record: `docs/SLICE2_LIVE_DEMO.md`.
- **The North Star headline promise ("a spending budget, not a payment key") is now demonstrated on-chain.** The core vertical slice (Vault → policy → settle → decline) is complete.
- Deferred per scope: JS Agent SDK, Gateway abstraction, MCP, Owner Dashboard, cross-language JS↔Go ECIES (Go driver plays agent+owner), ENC-19 `/state` fields. Vault + §3 authz untouched.
- Live-ops: new env vars OWNER_ADDRESS/USDT0_ADDRESS/USDT0_DECIMALS in `config/extension.env`; gotchas documented (reproducible-build stale "Built" date; Foundry auto-loads `.env` CHAIN breaking `cast`).

**⇒ COMMITTED (2026-07-27):** source + tests committed as **four logical commits** on new branch **`feat/vault-policy-engine`**, stacked on `origin/master` @ `e37efcb` (the go-branch merge): `be1ba30` Vault contract + PaymentAuthorization spine → `36b0be4` four-rule policy engine → `f1fa8c7` enclave REQUEST_PAY handler → `02dc571` gate tools + demo driver. **Docs held back dirty per Liam** — `AGENTVAULT_NORTH_STAR.md`, `docs/`, `skills/fcc-deploy-test/` remain uncommitted, to be committed separately. Not pushed. (Prior single-commit `c986e60` and the earlier 5-commit anchor `f96ff9c` are in reflog if needed.)

**Live RE-VERIFIED on the committed code (2026-07-27).** Fresh full run from a cold stack: rebuilt image from committed handler → registered a **new machine `0x42837B952FcB45c5Dedb79E8f5A0801e31e2C24a`** (PRODUCTION, ext 65706) → rotated the Vault pin from `0x4bf82c05…` to it (pause/setActiveMachine/unpause) → ran `./scripts/vault-demo.sh`. **New mined settle txs `0x0743a4b9…`, `0x8afeaa7c…`, `0x491def3c…`** (three 0.12 payments, USDT0 moved); fourth declined by ONLY budget-window (agent flat decline; owner-monitor decrypts `failedRules=[budget-window]`); `/info` teeId == `Vault.activeMachine`. Also fresh deterministic proof: **107 tests (47 Go + 60 Foundry), 0 failures.** **Current live state: stack UP, machine `0x42837B95…` pinned** (supersedes `0x4bf82c05…`). Fresh hashes not yet appended to `docs/SLICE2_LIVE_DEMO.md`.

## Standard-x402 / EIP-1271 settlement pivot — PoC VERIFIED; A–D decided (2026-07-28)

**Strategic pivot:** turn AgentVault's settlement layer from a bespoke scheme into **standard x402** so its agents can pay any standard x402 endpoint non-custodially, with the fund-holding Vault paying as an **EIP-1271** signer.

- **PoC verified (orchestrator-confirmed).** `poc/x402-eip1271/` — a keyless EIP-1271 vault settles a standard EIP-3009 x402 payment through the Flare reference token + `X402Facilitator` (used **unmodified**) with a Flare-TEE-convention signature: money moves Vault→Vendor, and tamper-reject (`to`/`value`), Owner pause, and one-time nonce replay all hold. **8/8 Foundry tests** — `cd poc/x402-eip1271 && forge test` — red→green captured. The whole change under test is a ~2-line token swap (`ECDSA.recover == from` → OZ `SignatureChecker.isValidSignatureNow`) plus a minimal `EIP1271Vault.isValidSignature`; the one load-bearing detail (the EIP-712→EIP-1271 hash-domain handoff) closed on the first green run. Full record: `poc/x402-eip1271/POC_NOTE.md`.
- **Decision A–D applied** (North Star §24): (A) standard x402 `exact` + EIP-3009, Vault = EIP-1271 payer, no custom Vendor; (B) honest-softened on-chain verification (EIP-1271 attests exact `to`/`value` + pinned signer; token enforces window + nonce; resource/request/epoch committed into the nonce, enforced operationally); (C) differentiation = "the non-custodial, trustless FCC version of Coinbase's Agentic Wallet, speaking standard x402"; (D) no protocol fee (deferred). **Docs cascaded this pass:** North Star, JOURNEY (v4-aligned), REQUIREMENTS **v3→v4** (§O change map; 97→91 active requirements), this plan. **`docs/ARCHITECTURE.md` is flagged for a dedicated architecture cascade** (its requirement→component allocation was outside this change-set).
- **The committed custom path stays as a FALLBACK.** `contracts/AgentVault.sol` (custom `settle`/`PaymentAuthorization`/`feeBps`), `go/pkg/authz`, and `go/internal/extension/vault.go` on `feat/vault-policy-engine` are **not deleted** and still pass (107 tests); the historical milestone entries above describe that now-fallback path. The pivot is built alongside it; the fallback is available if the standard path hits an integration wall.

**Next phase — the standard-x402 / EIP-1271 delivery (supersedes the prior "delivery surfaces" next):**
1. **Spec cascade (THIS pass) — DONE.** North Star / JOURNEY / REQUIREMENTS v4 / this plan reflect A–D; ARCHITECTURE flagged.
2. **Production EIP-1271 Vault + settlement-token `SignatureChecker` patch.** Fold the PoC's `EIP1271Vault.isValidSignature` (with retained VLT-16 registry/pin + VLT-31 pause) into the production Vault; remove `settle`/`PaymentAuthorization`/fee (VLT-22/35 retired); apply the one-line token swap and **open an upstream PR to Flare** for the reference token. Test-first; preserve digest/EIP-712-domain parity.
3. **TEE handler EIP-712 preimage-signing.** Change `go/internal/extension/vault.go` to build the EIP-3009 authorization (`nonce = keccak256(abi.encode(requestId, resourceHash, policyEpoch))`) and machine-sign the **EIP-712 preimage** via `POST /sign` (ENC-15); encrypt the EIP-3009 fields + signature to the Reply Key (§6.1).
4. **Stock-x402 SDK.** Terms-driven `exact` discovery (SDK-01); decrypt + verify signer==`activeMachine` + exact `to`/`value` + nonce-commitment (SDK-04); build the standard X-PAYMENT; retry + statuses (SDK-05/06/07).
5. **Integrate Flare's reference x402 server + `X402Facilitator` (unmodified) and drive the fixture.** 1.00 deposit; three 0.12 standard settlements; fourth declined only by the budget-window rule — now over the stock path (API-07/09/10).
6. **Submission.** Seven-beat demo on the standard path, addresses + tx evidence, honest SIMULATED disclosure.

The ordered execution checklist (Steps 0–6 below) still governs; this phase re-points its Step 4–5 "reference Vendor" work at **reusing Flare's unmodified reference server** rather than building a custom Vendor.

### Independent v4 spec review — DONE (2026-07-28); one spec-fix gate opened before code

An adversarial requirements review of the v4 cascade ran the full 12-point checklist against the North Star, the VERIFIED PoC (`poc/x402-eip1271`), and the downstream docs. **Verdict: the pivot is coherent and the demo/pitch survive it — no un-closable trust hole, frozen items intact (§2 four rules, the 1.00/0.12/0.15/0.40 fixture, seven actors, owner journeys §1–§3, ENC-01…14/16…21, no-key/non-custodial/escape-hatch), crypto profile §3 matches the PoC byte-for-byte** — BUT it found leftovers from the softening (B) that MUST be fixed in `docs/REQUIREMENTS.md` and `docs/ARCHITECTURE.md` **before** the production Vault is written, because tests derive from these clauses. **These doc-fixes are Milestone 1.5 — a gate on Milestone 2 (production contract).**

**Milestone 1.5 — spec-fix gate (blocks Milestone 2). — APPLIED 2026-07-28 (docs-only, tree left dirty).** The lean top-down re-sync ran: the seven fixes below plus three semantic-sweep catches the token-grep missed (A1/A2/A3), the OWNED-vs-DEPENDENCY scope cut (§DEP), the ARCHITECTURE v4 cascade (Milestone 1.6), and the supersession markers were all applied; a final exhaustive semantic sweep returned zero live contradictions. **Fixes to `docs/REQUIREMENTS.md`:**
1. **[CRITICAL] VLT-27 ⟂ VLT-16 mutual exclusivity.** VLT-27 says `isValidSignature` "shall make **no external call**"; VLT-16 requires it to read `TeeMachineRegistry` (`getTeeMachineStatus`/`getExtensionId`) — which *is* an external (static) call. As written the two cannot both hold and yield conflicting tests. **Fix:** reword VLT-27 to "shall make no state change and no value-transferring or reentrant external call; the `TeeMachineRegistry` status/extension reads it performs are static `view` calls." (Design is sound — view reads are fine — it is a one-line wording bug.)
2. **[MAJOR] §1 Defined-Terms `policyEpoch` still says "checked at settle."** Leftover on-chain re-verification claim that contradicts the softened VLT-18. **Fix:** "…committed into every Authorization's nonce; enforced operationally (ENC-05 + ≤300 s window + pause-before-update), not re-checked on-chain at settle (VLT-18)."
3. **[MAJOR] §D Decision-Log "policyEpoch bound … checked at settle (B6)" still asserts the on-chain epoch-mismatch rejection as active.** The sibling fee/scheme §D entries were marked superseded; this one was missed. **Fix:** add "*Superseded by v4-B (§O): the on-chain epoch check is removed; rollback resistance is now operational (ENC-05 + ≤300 s window + pause-before-update).*"
4. **[MAJOR] VLT-18 (a "shall") cites DASH-19 (a "should") as an enforcement leg.** The malicious-operator rollback is actually closed by *mandatory* mechanisms (monotonic on-chain `policyEpoch` via VLT-09 + ENC-04/05); DASH-19 only tightens the ≤300 s honest-update window. **Fix:** reword VLT-18 to rest on the mandatory legs and scope pause-before-update to the residual window (or elevate pause-before-update to a `shall` for credential-revocation / budget-tightening updates).
5. **[MINOR] §4 "interoperates with any standard x402 `exact` endpoint"** lacks the inline token-must-support-EIP-1271 caveat (present in §3/§10/API-10). Add "(whose settlement token verifies via an EIP-1271-capable path — API-10)".
6. **[MINOR] Component-ownership of VLT-17/19/20/25/26.** These carry the `VLT` (Vault-contract) prefix but mandate settlement-**token** behavior. IDs were deliberately retained; ensure ARCHITECTURE allocates them to the token component and add a one-line §0/§6 note.
7. **[MINOR] §3 specifies `ECDSA.recover`; the verified PoC used `ECDSA.tryRecover`** (returns invalid instead of reverting on a malformed sig — the correct behavior for an EIP-1271 responder). Add a §3 note that production uses `tryRecover`. ✅ APPLIED — §3 L130 + VLT-15.

**Semantic-sweep catches the token-grep missed (A1/A2/A3 — applied this pass):**
8. **[MAJOR] A1 — JOURNEY §5.3** said "epoch changes invalidate prior Authorizations at settlement," contradicting the VLT-18 it traces to. ✅ Reworded to the operational mechanism (epoch committed into the nonce, not re-checked on-chain; ENC-05 + ≤ 300 s window + pause-before-update); trace re-checked. **A2 — REQUIREMENTS §D "Authority split (B3/B5)"** claimed "exact-settlement checks survive restart… the Vault rejects stale authorizations" — stale (no on-chain exact-settlement checks; nonce-replay lives in the token; epoch is operational). ✅ Corrected + marked. **A3 — North Star §L3** said "custom x402-shaped" and mis-attributed "epoch, replay state" to the Vault. ✅ Corrected to standard x402 with replay→token and epoch→operational.
9. **[SCOPE CUT] OWNED vs DEPENDENCY reclassification (new normative §DEP).** Every requirement is now classified OWNED (built + unit-tested: the Vault's own logic VLT-01…16/21/27/31/32/33/34/36, ENC/GW/DASH/SDK, API-07, the one-line `SignatureChecker` patch of API-10, DM) or DEPENDENCY (VLT-17/19/20/25/26/28/29/30, API-09, the token half of API-10 — behavior the reused EIP-3009 token / `X402Facilitator` / reference server / compiler enforce, verified ONCE via the PoC + one e2e, **not** re-unit-tested — we do not test Flare's code). The OWNED set is the build+test scope. `[DEP:…]` tags added inline; ARCHITECTURE allocates the DEP reqs to the settlement-token/reference-stack component (§2.6). Borderline flagged (not decided): VLT-18 (OWNED-integration), API-08 (DEP-leaning), API-10 (owned patch + token dep).
10. **[EVIDENCE-GAPS — build must prove these FIRST, neither exercised by the PoC].** The PoC's `EIP1271Vault` only checked `recovered == machine` with an arbitrary nonce (`POC_NOTE.md` §5). So two OWNED, specified-but-unproven crypto details need the *first* tests written in Milestone 2/3 (cf. line 179): **(i) the VLT-16 `TeeMachineRegistry` status/extension read INSIDE `isValidSignature`, executed under the settlement token's `SignatureChecker` `STATICCALL`** (must be a static `view` read that returns invalid, not revert, on a non-pinned/suspended signer); and **(ii) the context nonce `keccak256(abi.encode(requestId, resourceHash, policyEpoch))`** (ENC-15/SDK-04) — its derivation, Go↔Solidity parity, and Dashboard recompute. Both are the load-bearing OWNED deltas the PoC did not cover.
11. **[FLAG — modality, not decided] M4 / DASH-19.** VLT-18 now rests on the *mandatory* legs (VLT-09 monotonic epoch + ENC-04/05 + ≤ 300 s window); pause-before-update (DASH-19, a *should*) is scoped to the residual ≤ 300 s honest-update window. **Decision for Liam:** if pause-before-update is judged load-bearing for credential-revocation / budget-tightening updates, elevate DASH-19 from *should* to *shall*. Flagged, not silently changed.

**Milestone 1.6 — `docs/ARCHITECTURE.md` full v4 cascade (blocks Milestone 2's test allocation). — DONE 2026-07-28 (bumped to v1.1).** All the stale hits listed below were cascaded: context diagram, state-ownership table (fee row dropped, consumed-nonce → token), the VLT allocation table (VLT-15/16/27/31 owned; VLT-17/19/20/25/26/28/29/30 `[DEP: token/facilitator]`; VLT-22/35 removed), the trust-boundary B8 softened to the EIP-1271 reality, all settlement sequences re-drawn (facilitator → token `transferWithAuthorization` → Vault `isValidSignature`), the fixture math de-feed, §2.6 re-scoped to the reused reference stack (API-01…06 retired), and the test-allocation table + counts moved to 91 with the OWNED/DEP split and the two PoC evidence-gaps. *(Original to-do text retained below for provenance.)* ARCHITECTURE.md was **wholesale pre-pivot** (13+ stale hits) and was outside the original cascade change-set: the context diagram (`settle(auth,sig)`, line 25), the state-ownership table (`feeBps`/`feeRecipient`, line 47), the VLT allocation table (VLT-15 `settle`/`authBytes` L81, `totalDebit`/`feeBps` L85, CEI transfer+fee L86, `Settled` event L87, `feeBps` L90), the trust-boundary table (**B8 "Vault re-verifies every enforceable field independently" — the exact on-chain-re-verify claim the softening removes**, plus B5 `authBytes`), all sequence diagrams (L240/243/246/262/275/280/286/287/289/291), the fixture math with "fees" (L295), and the test-allocation table (L363/367). Re-draw the settlement sequence (facilitator → token `transferWithAuthorization` → Vault `isValidSignature`), re-allocate VLT-15/16/17/18/25/26/27/28/29/30/31 + API-09/10 (allocating the token-behavior reqs to the settlement-token component), remove VLT-22/35, and update the requirement→test table to 91 and the REAL-vs-SIMULATED map. Its own dedicated pass.

### Test impact of the pivot (map for the writer; do NOT edit tests yet)

**Invalidated by v4 — rewrite/retire, but ONLY after the stock path is green:**
- `test/AgentVault.t.sol` — `settle` path, `feeBps`/`totalDebit` math, `Settled` event, `consumedNonce`, custom `PaymentAuthorization`.
- `test/PaymentAuthorizationParity.t.sol` + `test/vectors/payment_auth.json` — custom-tuple digest parity/vector.
- `go/pkg/authz/authz_test.go` — custom `PaymentAuthorization` digest.
- `go/internal/extension/vault_test.go` — the auth-building/machine-signing cases (`TestProcessRequestPay_SignerIsMachineKey`, `TestSettlePackingMatchesAuthBytes`).

**FROZEN — do NOT touch (policy logic is unchanged):** `go/pkg/policy/policy_test.go` (27 four-rule cases), the policy-gate cases in `vault_test.go`, and `go/tools/pkg/{validate,support,fccutils}` suites.

**New tests required (TDD, write first in Milestone 2/3):** `isValidSignature` magic/invalid + **the VLT-16 registry lookup inside the view + paused** (NOT covered by the PoC, whose `EIP1271Vault` only checked `== machine` with an arbitrary nonce — this and the context-committing `nonce = keccak256(abi.encode(requestId, resourceHash, policyEpoch))` are specified-but-unproven and must get first tests); the EIP-3009 settle-via-facilitator path (fold the 8 PoC cases into the production suite); SDK terms-driven match + X-PAYMENT build + nonce-recompute; ENC-15 EIP-3009 build + preimage-sign.

**Custom-path retirement rule (explicit):** keep the committed custom Vault + its tests **green and in-tree** as the fallback; add the new-requirement tests FIRST; flip the demo to the stock path; **retire the custom `settle`/`PaymentAuthorization`/fee code and its now-invalidated tests only AFTER the stock path is demo-proven on the fixture (Milestone 5).** No test is deleted before its replacement is green.

**Build-phase notes (2026-07-25):**
- **When Liam can interact (test early/often, e2e not just unit):** Step 3 proves out via **Foundry + Go tests only** (digest parity + full settle-path suite) — deterministic, no interaction. **Step 4 is Liam's hands-on e2e, built as tiny drivable increments:** increment 1 = the **first observable on-chain settle** (deposit → signed Authorization → USDT0 moves / correctly rejects on Coston2, CLI-driven); then add the policy allow; then the fourth-declines — each a real slice Liam runs himself on the 1.00/0.12/0.40 fixture, **no Dashboard**. **Step 5 adds the Owner Dashboard (GUI).** CLI-first is deliberate: prove the vertical slice headless before wrapping a GUI.
- **flare-productizer:** **installed at `.claude/skills/flare-productizer/`** (review-only; ends with a next-task prompt; includes a `summer-signal.md` hackathon reference). **Liam's call (2026-07-25): run an architecture-stage review NOW** (before the spine) — direction / is-FCC-load-bearing / biggest-risk + Summer Signal judging-fit; behavior-reconstruction is necessarily lighter pre-slice. **Re-run at Step 4** when the vertical slice is drivable for the full running-flow read. Its next-task output is advisory — orchestrator decides fit before actioning.
- **Security review:** the Vault holds funds → a **dedicated security review is a separate pass after the spine lands** (built-in `security-review` skill to start; the `solidity-security` skill — **installed at `.claude/skills/solidity-security/`**, available in new chats — for Solidity-specialist coverage and the pre-demo adversarial hardening pass). Idiomatic-secure Solidity/Go by default during TDD.

**Product/UX benchmark (2026-07-24) — mirror Coinbase Agentic Wallets, build it on FCC.** AgentVault is the same pattern as Coinbase's Agentic Wallets (enclave-isolated policy enforcement + budget-not-key + x402); we already share the lineage (post-pivot §O our scheme is now literally **standard x402 `exact`**; the retired `agentvault-exact-evm` was already x402-shaped, so the pivot tightens this lineage, not loosens it; four-rule policy == their session/per-tx/spending caps). **Directive:** model the agent-connection UX and the SDK/CLI (Step 4) on Coinbase's **CLI + MCP** onboarding ("install/point → get scoped, capped spend permission," not "connect a funded wallet"), and use their judge-legible vocabulary (session caps, per-transaction limits, spending limits). **Differentiation for the pitch:** Coinbase's enclave is centrally operated (AWS Nitro + Coinbase-held MPC keyshare); AgentVault's is Flare FCC — a decentralized, on-chain-attested TEE network → "Coinbase Agentic Wallets without trusting Coinbase's infra" (honest caveat: SIMULATED demo). **Scope guardrail:** borrow UX shape + language ONLY — NOT MPC, multi-framework adapters, Fund/Trade/Earn, gasless, or multi-chain. **DECIDED (2026-07-24): the agent-connection surface is an MCP server** exposing the pay flow as tools (thin adapter over the SDK's x402/encrypt/verify/retry flow — interface, not new core scope). Operator configures vault/funding/policy/agent-identity; the agent's runtime adds the AgentVault MCP server. `ARCHITECTURE.md` must make this concrete. MCP is not in the original 97 requirements — surface any forced requirement delta (smallest change), don't silently expand. Full detail in memory `product_coinbase_agentic_wallets_benchmark`.

## G1 CLOSED for agent-vault — 2026-07-22 (our extension green on the new diamond)

Migrated agent-vault to the new diamond on branch `sync-new-diamond` and ran its **own** extension green end-to-end — all 8 `test.sh` steps, including our custom policySign (steps 7–8), on real mined transactions.

**Addresses / evidence (new diamond `0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE`):**
- InstructionSender `0xeD5bBec19a855EF94CcBAbb9212D86931Cf6889C`; extension **65636 (0x10064)**; TEE machine `0x07BD1A4444C8177117F84E5582ad8ACfcFfa7D22` → **status 2 (PRODUCTION)**; governance signers `[0xA0A7D885…]`, threshold 1, hash `0x0a92a8cf67496c4d4258b1e5bdb07459a7d92777cb78e1badf2b3712183961df`.
- Test instruction IDs: updateKey `0x52cc16b6…` (result status 1) · sign `0x07631ad6…` (recovered==expected `0x96216849…`) · **policySign allow `0x73d8f8e8…` (signed, recovered==expected) · policySign refuse `0x9a0166f3…` (status 0, log "policy check failed: message too short")**.

**Language pivot — TS→Go (important).** Flare's migration updated **only the Go node** (tee-node v0.0.21) for the new tee-proxy v0.0.18 signing scheme; `typescript/` and `python/` frameworks were untouched (agent-vault's `typescript/src/base` is byte-identical to fce-sign's — both stale). A TS extension panics the proxy at startup (`verifying response signature: signature check fail`). So the deployed extension is now **Go**: our ~40-line policy handler was ported into `go/internal/extension/extension.go` (`processVault`/`processPolicySign`) with `OPTypeVault`/`OPCommandPolicySign` in `go/internal/config/config.go` (commit `f86a36e`). The Solidity `policySign()`, the `run-test` harness, and `instructions.go` were already Go. The TS handler + its vitest suite remain in-repo as reference logic. Use `LANGUAGE=go` until Flare publishes a TS framework update.

---

## G4 CLOSED (machine-identity closure + native envelope) — 2026-07-23

**Verdict: the anticipated §3 trust-model fork did NOT materialize.** The premise carried into this gate — "§3's signing/verification profile is written against the old tee-node and is now partly stale" — is **wrong on inspection of §3**. §3 is already written for the machine `POST /sign` endpoint on the *current* stack (it cites a tee-node commit + `pkg/utils/crypto.go`'s EIP-191 hash, and **explicitly rejects the imported application key**: "the imported key used by the local prototype was not the registry's TEE identity"). What is actually stale is the **handler**, which still uses the fce-sign imported-key `updateKey`/`sign` pattern that §3 says to replace. So this is an **implementation gap**, not a spec change — no product/trust decision was silently made.

### What the new stack exposes (tee-node v0.0.21 + tee-proxy v0.0.18, source-read)

Two distinct signing keys, reachable by a handler on the node's SignServer port (same port the current handler already uses for `/decrypt`):

| Node endpoint | Signs with | Digest | Recovers to |
|---|---|---|---|
| `POST /sign` (`signWithTeeHandler`) | **machine key** (teeId) | `crypto.Sign(TextHash(keccak256(msg)), machineKey)` | **teeId** |
| `POST /sign/{walletID}/{keyID}` | a stored wallet key | wallet-specific | that wallet |
| `POST /decrypt` + local sign (**what the handler does today**) | **imported app key** | `SignCompact(keccak256(msg))`, no EIP-191 | `0x96216849…` (NOT teeId) |

- **§3's digest is source-exact.** `POST /sign` → `node.Sign(keccak256(msg))` → `utils.Sign` = `crypto.Sign(accounts.TextHash(keccak256(msg)), key)` with vRaw∈{0,1}. This is byte-for-byte §3 §124 (`keccak256("\x19Ethereum Signed Message:\n32" ‖ keccak256(authBytes))`, vRaw∈{0,1}). No §3 edit needed.
- **Native `ActionResult` envelope (v0.0.18 scheme).** The node signs every result via `router.SignResult`: `sig = node.Sign( Payload{TEE_ACTION_RESULT, chainId, ActionResult.Hash()}.Hash() )` (machine key; domain separation = the `TEE_ACTION_RESULT` prefix + `chainId`). `ActionResult.Hash() = keccak256(keccak256(data) ‖ id ‖ keccak256(submissionTag) ‖ status)`. The **proxy enforces this at ingest**: `internal/service/result/result.go` recovers the signer over `TextHash(Payload…)` and **rejects with 403 `errInvalidTeeID`** unless it equals the machine teeId. `teeId` itself = address of the machine pubkey in `/info` (`ParseTeeID`). This matches REQUIREMENTS §6.1 "FCC result envelope" exactly.
- **Two independent verification vehicles, both already in the spec, serving different consumers:** the settle path (VLT-15/16, §3) recovers the machine `/sign` signer over `authBytes`; the Dashboard path (§6.1 envelope, DASH-14/15) verifies the native envelope. They are complementary, not competing.

### Real evidence (Coston2, live green stack reused — all Up 24h, ngrok `fb5a-…`)

Deployment: diamond `0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE`; InstructionSender `0xeD5bBec19a855EF94CcBAbb9212D86931Cf6889C`; extension **65636 (0x10064)**; machine teeId `0x07BD1A4444C8177117F84E5582ad8ACfcFfa7D22`; governanceHash `0x0a92a8cf…`; chainId 114.

1. **Fresh `test.sh` — all 8 steps pass** (functional re-confirmation on the new diamond). policySign **allow** instruction `0x65f0a02354719154cf2ab769af34f128351e6b4de6f58ccaa44deec55bcbfaba` (status 1); refuse `0x357d83ae…` (status 0, "policy check failed: message too short").
2. **Native-envelope machine-identity closure** (`go/tools/cmd/g4-verify`, on the allow result, opType `VAULT`, opCommand `POLICY_SIGN`, fixed vector `"Hello from the policySign e2e test!"`):
   - `ActionResult.Hash()` = `0x5b72ab323d782e26915c882ee8a22ef50fb9febe647cb320c0d37a931aec94fb`
   - `Payload{TEE_ACTION_RESULT,114,·}.Hash()` = `0x28600930e415a5f8b625bd93122af586c42259acb3b5452a8a3c8a91895368b5`
   - EIP-191 `TextHash` = `0x7e5dc95973bba01cff3ede2acb4690959bc96862f2e9ab4de2e1053be658b71b`
   - envelope sig `0x6d4f5416…dabd2001` → **recovered signer `0x07BD1A4444…` == `/info` teeId** ✅
3. **The delta, confirmed live:** the *inner* `Data` signature (what §3 replaced) recovers to `0x96216849…` — the **imported application key, not teeId**. The current handler does not yet sign the Vault authorization with the machine identity.
4. **Registry closure** (`registry-check` + `check-tee-state`): teeId `0x07BD…` → **PRODUCTION (status 2)** → `getExtensionId` **65636** → InstructionSender `0xeD5bBec1…`; **active-set count = 1** (sole active machine — bonus G3 signal).

### Correctness fix folded in — status-enum migration (old diamond → new diamond)

The diamond migration **changed the `TeeStatus` enum**. Old diamond (`0x004224fa…`, §24 step-4 record): `{INITIALIZED=0, PRODUCTION=1, PAUSED_WITH_PROOF=2, …}`. **New diamond verified `MachineManagerFacet`: `{NONE=0, INITIALIZED=1, PRODUCTION=2, SUSPENDED=3, PAUSED=4, BANNED=5}` — PRODUCTION is now 2.** `go/tools/cmd/registry-check/main.go` still carried the old ordering (would have wrongly rejected this healthy machine as "PAUSED_WITH_PROOF (2)"); fixed to `PRODUCTION==2` to match `check-tee-state` (authoritative). Any settle-path Solidity that checks the status *number* must use 2, not 1. VLT-16 refers to `PRODUCTION` by name, so its wording is unaffected — but the implementer must map the name to 2 on this diamond.

### The one remaining gap (milestone-3 work, no decision required)

`go/internal/extension/extension.go::processPolicySign` signs `df.OriginalMessage` with the **imported key** (`signECDSA(e.privateKey, …)`). To satisfy §3 / VLT-15/16, the Vault op (the future `REQUEST_PAY`, and any authorization-producing op) must instead **call the node `POST /sign` over `authBytes`** and drop the imported-key path for that op. This is a small, well-scoped change the spec already fully specifies (machine key, EIP-191 digest, vRaw∈{0,1}, no imported key). It is the natural entry point for Execution-Plan step 3 (contract + cryptographic spine); it belongs to that milestone's writer, not this de-risking spike. Once done, the §3 settle leg gains runtime evidence identical in machinery to the envelope proof above (same `node.Sign`, preimage `keccak256(authBytes)` instead of the payload hash).

**Bottom line:** G4's machine-identity closure is **proven** (native envelope signer == `/info` teeId == registry active PRODUCTION machine, real captured digests/addresses/IDs); §3 is **confirmed correct and current** (no edit); the only open item is bringing the handler up to §3, which is ordinary spine implementation.

---

## G1 RESOLVED — 2026-07-22 (fce-sign reference green on the new diamond)

**Root of the whole saga:** Flare **redeployed the FCC diamond** (`0x004224fa…` → **`0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE`**) with a new governance API. The "only reward offers manager" gate lived on the old, now-superseded diamond. Upstream fce-sign migrated in commit `c88ad14` (deps → go-flare-common v1.2.2 / tee-node v0.0.21 / tee-proxy v0.0.18; new `set-governance` step; `nextPublicExtensionId`; machine data signed with `governanceHash`). New model is **developer self-service**: each extension registers its own governance signer set + threshold (`SetNewTeeGovernance`), default = deployer-alone / threshold 1.

**GREEN proof (untouched fce-sign, clean from scratch on the new diamond):**
- Diamond `0x1a9C4A0f…`; InstructionSender `0x4439198b8154E8eA8fC4cE07AfcC4F25e95Bad05`; extension **65627**; TEE machine `0x1F0693Ec4636abDA2dB7D19BBAA05A4bC6f7859D` → **status 2 (PRODUCTION)**; governance signers `[0xA0A7D885…]`, threshold 1, hash `0x0a92a8cf67496c4d4258b1e5bdb07459a7d92777cb78e1badf2b3712183961df`.
- `test.sh` **ALL PASS**: updateKey instruction `0x967012b8f77afed29556ae9db52d4cb7c9d192007c9d66b68833995d2b639d0a` → result status=1; sign instruction `0xeafce2c3f637f5c8b98b68146c7fb712719c6a7ad49b557afe4255402c4e64fd` → recovered signer == expected `0x96216849c49358B10257cb55b28eA603c874b05E`. The updateKey→`sendInstructions` path reaches the machine and executes — the gate is gone.

**Two traps encountered + fixed (fold into the deploy skill):**
1. **Stale `local/tee-proxy` image.** `start-services.sh` only builds the proxy if the image is *missing*, so a pre-migration cached image kept serving `/info` **without `governanceHash`** → the tool read it as zero → `register` reverted `InvalidTeePublicKeyOrSignature` (`0xa6f4fbde`). Fix: `docker rmi local/tee-proxy` before start-services after any migration/dep bump.
2. **FTDC availability-check `404` during a reward-epoch transition.** The `p`/to-production step polls the FTDC proxy for the availability proof; during a signing-policy rollover (on-chain reward epoch 5846 lagging policy 5847) no proof is produced → 404 for minutes. Once the epoch settled to 5847 it resolved in ~10s. Fix: if `policy_consistency` logs epoch < policy, wait for them to align, then re-run post-build.

**agent-vault migration pending** — still on the old diamond. Inventory: `config/coston2/deployed-addresses.json` (old diamond), `go/tools/go.mod` (old deps), `contracts/InstructionSender.sol`, `contracts/interfaces/ITeeExtensionRegistry.sol`, `go/tools/cmd/audit-deploy/main.go`. `docs/G1_FLARE_SUPPORT_QUESTION.md` is now moot.

---

## G1 evidence log — 2026-07-21 (diagnosis run) — HISTORICAL, superseded by the resolution above

**Rung: Integrated / Coston2 — MINED transaction (ground truth), plus supporting simulation.** The verdict rests on an **on-chain mined transaction that reverted**, not simulation. Reproduced on **both** halves of the write path and root-caused to an on-chain caller-identity guard in the FCC diamond. Honest-claim boundary: the revert is **observed on-chain and root-caused** to a specific facet + guard string; the exact Solidity of the guard and the precise authorized address are **inferred, not read** (FCC contracts are pre-public and un-vendored).

### Ground truth — real mined transaction (added after live run)
Environment brought up per `fcc-deploy-test` short loop (Docker + ngrok + simulated TEE; **pre-build skipped** — contract unchanged, ext 500 already registered). Preflight: machine `0x1fCa…` still `PRODUCTION`, ext 500 → `0x95Fdc3…`, ext-500 pool `{0x1Ba9…, 0x85CA…}` non-empty so `updateKey`'s `getRandomTeeIds(500,1)` resolves. Fresh container teeId `0x6B91513508dC2Aa3494Ee2Bc9A189bab49127Faf`.

- **`register-tee` (registration half):** real `TeeMachineRegistry.Register(...)` from owner EOA `0xA0A7D885…` (value `1e9`) → reverted `only reward offers manager` (`registration.go:192`; aborted at gas-estimation, not mined).
- **`run-test` steps 1–3 (sanctioned harness path):** step 1 `setExtensionId` already set; step 2 fetched live TEE pubkey (test key `0x96216849…`, 145-byte encrypted payload); **step 3 `updateKey` reverted `only reward offers manager`** (`run-test/main.go:106`; aborted at gas-estimation).
- **MINED updateKey transaction (decisive):** forced onto chain with a manual gas limit (bypassing the estimate pre-check) to obtain a real receipt. EOA `0xA0A7D885…` → `InstructionSender 0x95Fdc3…`.`updateKey(bytes)` (value `1e9`) → `sendInstructions`:
  - **tx `0xab947ee972c5db20c78faf8d861d4ca556ce27d16814f415f4ec9536e148acfa`**
  - **block 33111080 · status 0 (failed) · gasUsed 128726 · logs `[]`**
  - **on-chain `revertReason`: `only reward offers manager`** (`Error(string)` `0x08c379a0`), read back independently via `cast receipt`.
  - Empty logs + revert = the call died **inside `sendInstructions` on the diamond** (registry saw `msg.sender` = the InstructionSender contract and the forwarded fee, and still reverted) — not in our contract. This directly refutes the "eth_call from a throwaway EOA with value=0 might misrepresent a sender/fee-gated path" concern: a funded owner transaction routed through the contract reverts identically, on-chain.

The earlier `eth_call` results below are retained as the corroborating isolation probes (value/teeId/caller independence).

**Rung note (superseded):** the initial pass used read-only `eth_call`; the mined tx above upgrades it to observed on-chain behavior.

### Untouched upstream `../fce-sign` reference run (added 2026-07-21) — CONFIRMED-BROKEN
Ran the untouched upstream `fce-sign` (git `8828218`, **no code changes** — only `EXT_PROXY_URL` env wiring) from scratch on Coston2, following its own documented local-simulated flow (`use-chain.sh local coston2 go` → pre-build → start-services → post-build → test). Same funded deployer `0xA0A7D885…`.
- **Extension registration WORKS:** fresh InstructionSender `0xa8F83eAb8497030c57545DEB7C30BcE0D12cb74c`, fresh **extension 521 (0x209)** minted (`extensionsCounter` 521→522). So the reward-offers gate is **not** on extension registration.
- **Machine registration FAILS at the gate — MINED tx:** fresh TEE machine `0x4607a2619dc7dB34Ce1FbF22b91ECFCdd46D16b0`. `post-build`'s `register-tee` reverted `only reward offers manager` (`registration.go:192`, gas-estimation). Force-mined the identical `Register()` call (manual gas limit, real owner EOA, value 1e9) → **tx `0x85b5aa4970da6eaa31e9008b5a09ce11f8729159c5ecac4b724ce02b51bce087`, block 33112888, status 0, gasUsed 427013, on-chain `revertReason` `only reward offers manager`** (`Error(string)` `0x08c379a0`, byte-identical payload). Machine `0x4607` on-chain status: unregistered (Register never succeeded).
- **Instruction path masked downstream:** because registration is blocked, ext 521 has no machines, so `test.sh` step 3 `updateKey` reverts `0xd65ac61e` (empty pool from `getRandomTeeIds`), not the gate. The gate is the **root** blocker; the sendInstructions-gate mined proof is the agent-vault tx `0xab947ee9…` above (ext 500 had pre-July-17 machines so it reached the gate).

**Conclusion:** the breakage is **not** agent-vault-specific. A clone-clean untouched reference — fresh deploy, fresh extension, fresh machine — fails at `only reward offers manager` on machine registration, on a mined transaction. This is definitive G1 escalation evidence. Do not attempt to fix Flare's gate (a caller-identity check on their pre-release contract); escalate.

**Config version.** `CHAIN=coston2` (chainId 114) · `CHAIN_URL=https://coston2-api.flare.network/ext/C/rpc` · `ADDRESSES_FILE=config/coston2/deployed-addresses.json` · Go harness deps `tee-node v0.0.20`, `tee-proxy v0.0.17`, `go-flare-common v1.2.1-0.20260424152410-876c09e65794` — **byte-identical to upstream `../fce-sign`** (same `go.mod`, same `registration.go`; no repo drift).

**Contracts / facets.** FlareTeeManager diamond `0x004224fa1BF1Acd3D233f011FB03b8dd5fA5d41F` (unchanged since the May `bdb7c80` cut; verified working here on July 14). DiamondLoupe `facetAddress(0x7d8dcfb5)` → **VerificationFacet `0x4A3b76Efef9d7dF1f5F490Bce836D88d57d7aEF3`**. InstructionsFacet `0x91Ae16CF7568d642CaB07876EEB1b902E84518DE`. Caller (deployer/owner EOA) `0xA0A7D885BeC0E9B466AdAbb036B203624b35c788` (balance ~133 C2FLR, nonce 2701). Block 33110084, ts 1784676676.

**Read path still works (rules out wiped registrations).** `getTeeMachineStatus(0x1fCa16B7…bc77)` → `1` (PRODUCTION); `getExtensionId` → `483`; `extensionsCounter` → `521`; `getTeeExtensionInstructionsSender(500)` → `0x95Fdc3…` (our July-15 InstructionSender), `(483)` → `0x947E8C…` (July-14). Extensions/machines are intact and readable.

**Failing call #1 — registration path.** `requestTeeAttestation(0x1fCa16B7…bc77, self)` value `1e9` → `execution reverted: only reward offers manager` · `Error(string)` selector `0x08c379a0` · payload `0x08c379a0…6f6e6c7920726577617264206f6666657273206d616e61676572…`. Emitted by VerificationFacet `0x4A3b76…`.

**Failing call #2 — instruction path.** `InstructionSender(0x95Fdc3…).updateKey(0x00)` value `1e9` (which calls `TEE_EXTENSION_REGISTRY.sendInstructions{value}`) → **byte-identical** `only reward offers manager` revert. Routes through InstructionsFacet `0x91Ae16…`. → the guard is **systemic across the diamond**, not one function.

**Guard characterization (isolation probes).** For a well-formed, funded, registered-teeId call the identity gate is the final blocker; malformed inputs trip *earlier* guards:
- `value=0` → different custom selector `0x732f9413` (fee/value guard fires first).
- random/unregistered teeId → different custom selector `0xceb05b68` (unknown-tee guard).
- valid teeId + value ≥ 1 gwei (tried `1e9` and `1e15`) → `only reward offers manager`.
- **caller-independent:** a throwaway `from=0x…dEaD` gets the identical `only reward offers manager`. No EOA passes it.

**Root cause.** The FlareTeeManager diamond at the same address that passed end-to-end on **July 14** now (since **July 17**) gates every TEE **write** operation — machine attestation/registration *and* `sendInstructions` — behind an on-chain `require(msg.sender == rewardOffersManager, "only reward offers manager")`. This is an **in-place facet re-cut** (diamond address unchanged, registrations intact, our calldata byte-identical). The guard string exists in no vendored Go binding/ABI, and FCC contracts are pre-public (Flare docs: FCC "is not yet publicly available"), so the exact modifier and the authorized address cannot be read from source; the plausible authorized identity is the deployed `TeeRewardOffersManager` `0xB40c6d87C8C3a352513C348E8a9FE5dD21ea67BB`.

**Verdict: (b) Requires Flare.** Not clearable by our config/registration flow: a caller-identity check has no developer-controllable parameter, value, or state that clears it; we cannot be the reward-offers-manager; and no replacement developer entrypoint (e.g., a `TeePayments`-routed path) is documented. Not environmental/ours — pinned to a specific Flare facet + guard. Draft question for Flare support prepared for Liam (see the diagnosis-run summary).

**Commands (run from a dir without the repo `.env`, so Foundry doesn't auto-load `CHAIN=coston2`):**
```
cast call --rpc-url $RPC --from $FROM --value 1000000000 \
  0x004224fa1BF1Acd3D233f011FB03b8dd5fA5d41F \
  "requestTeeAttestation(address,address)" 0x1fCa16B7156c15F2f650F73eD758cED85A64bc77 $FROM
cast call --rpc-url $RPC --from $FROM --value 1000000000 \
  0x95Fdc3A427db3370282470209a658615F609F15C "updateKey(bytes)" 0x00
cast call --rpc-url $RPC 0x004224fa1BF1Acd3D233f011FB03b8dd5fA5d41F "facetAddress(bytes4)(address)" 0x7d8dcfb5
```

## Ordered execution checklist

### 0. Freeze the product baseline — July 21

- [ ] Let the current alignment pass finish without another chat editing the same product documents.
- [ ] Confirm the North Star, journey, requirements, README, and hackathon brief all name the v3 MVP consistently.
- [ ] Commit/tag that baseline before implementation changes begin.
- [ ] Reopen a product decision only when executable evidence makes the current behavior impossible, unsafe, or materially harmful to the demo.

**Exit:** one stable product baseline. Further engineering discoveries become a small evidence-backed change, not a fresh whole-spec rewrite.

### 1. Draft the architecture snapshot — July 22 (one day maximum)

Create one compact `docs/ARCHITECTURE.md` containing:

- [ ] system context and component/deployment diagram;
- [ ] trust boundaries and which component owns each state value;
- [ ] setup/policy sequence;
- [ ] approved payment/settlement sequence;
- [ ] refusal, pause, restart, and machine-rotation sequence;
- [ ] interface and data-contract inventory, including the exact Authorization test vector;
- [ ] REAL versus SIMULATED deployment mapping;
- [ ] requirements-to-component and requirements-to-test allocation;
- [ ] G1–G4 placement and go/no-go consequences.

Do not create class diagrams, screen designs, or exhaustive function-by-function prose. Function and ABI names belong in interface/code artifacts, not the user journeys.

**Exit:** a new engineer can identify where each requirement is implemented and how it will be verified without inventing a component or trust relationship.

### 2. Close the executable feasibility gates — July 23–25

Start G1 immediately because it may require Flare coordination; continue the locally runnable work while waiting.

- [ ] **G1:** rerun the smallest Coston2 write-path reproduction; capture config version, contract addresses, call data, transaction/simulation output, and exact revert. Obtain a root cause or a Flare-sanctioned path. Do not label ownership without evidence.
- [ ] **G4:** from the custom SIMULATED handler, sign a fixed v3 `authBytes` through localhost `/sign`; recover with the exact v3 digest; prove equality to proxy `/info` `teeId`, registry membership, and configured `activeMachine`; verify one native signed `ActionResult` envelope. Do not substitute the imported prototype key or a mock for the final equality proof.
- [ ] **G2:** generate maximum valid policy, request, approval result, and owner-refusal result payloads; exercise the real framework/proxy limits and record byte counts and margins.
- [ ] **G3:** query the actual extension machine set; prove explicit targeting or exactly-one-active behavior; exercise pause-before-rotation and rejection of the stale signer.

**Exit:** G2–G4 pass with executable evidence. G1 either passes or has an exact, acknowledged external dependency and an explicitly sanctioned demo route. Any failed assumption is corrected once in architecture/requirements before feature work continues.

### 3. Build the contract and cryptographic spine — July 26–29

Write failing tests first, then the smallest implementation that passes them.

- [ ] Add a shared fixed Authorization vector consumed by Solidity and TypeScript tests.
- [ ] Implement the singleton USDT0 Vault and registry/instruction interfaces.
- [ ] Test initialization, deposit accounting, policy epoch, active-machine pin/rotation, and instruction construction.
- [ ] Test exact digest/recovery plus tampered vault, chain, recipient, amount, resource, request ID, epoch, validity, and signature.
- [ ] Test nonce replay, pause, insufficient balance, fee math, failed token transfer, checks-effects-interactions, reentrancy, and unilateral withdrawal.
- [ ] Keep registry and token mocks for deterministic unit tests, while retaining G4 as the separate real-FCC identity proof.

**Exit:** one command runs the contract suite; every Vault security invariant needed by the first slice has a passing positive and negative test.

### 4. Build the CLI walking skeleton — July 30–August 4

Use the live-weather reference Vendor already fixed by `API-08`. The Vendor may wrap a public upstream and charge for AgentVault-gated access; it does not need a commercial third-party paid API.

- [ ] Implement the two real Enclave operations: `SET_POLICY` and `REQUEST_PAY`.
- [ ] Implement Credential checking, one-time Request IDs, four private rules, counters, uniform Agent refusal, owner-detail encryption, and Reply-Key encryption.
- [ ] Implement a minimal Gateway that sees ciphertext and public correlation data only.
- [ ] Implement the Agent SDK/CLI for 402 discovery, request encryption, result verification, payment retry, and statuses.
- [ ] **[v4 — re-pointed, §O-A]** Reuse Flare's reference x402 server + `X402Facilitator` + EIP-3009 token **UNMODIFIED** (API-09) — **no custom Vendor**; standard 402 issuance, exact-term verification, permissionless USDT0 settlement, one-time nonce, and failure reasons come from that stock stack. Apply only the one-line `SignatureChecker` token patch (API-10); settlement runs Vendor → facilitator → `transferWithAuthorization` → Vault `isValidSignature`.
- [ ] First prove one approved request and one deterministic policy refusal without a Dashboard.
- [ ] Then prove the canonical fixture: 1.00 deposit; three 0.12 settlements; fourth request refused only by the 0.40 rolling budget.
- [ ] Provide one command to start the slice and one command to test it.

**Exit:** a terminal recording can show `402 → FCC decision → registered authorization → Vault settlement → data`, followed by a private-policy refusal. No manual database or state editing is required between runs.

### 5. Integrate, design, and harden the judge-facing demo — August 5–9

- [ ] Connect the walking skeleton to the declared Coston2/SIMULATED deployment path.
- [ ] Build the Owner Dashboard around the proven interfaces and state model.
- [ ] Apply the product's UI/UX taste only after the operational flow is stable.
- [ ] Show policy setup, balance, three settlements, private refusal detail, pause, and withdrawal.
- [ ] Keep SIMULATED disclosure visible; never imply hardware confidentiality in the demo.
- [ ] Measure end-to-end latency and design loading/progress states around the actual instruction path.
- [ ] Run the full happy, refusal, replay, restart/recovery, and escape-hatch acceptance suite.

**Exit:** the canonical seven-beat demo is repeatable from a clean start and survives a rehearsal without developer intervention.

### 6. Package the submission — August 10–13

- [ ] Freeze features; fix only demo-blocking or trust-breaking defects.
- [ ] Record a short, legible demo centered on one concrete Agent task and paid weather-data need.
- [ ] Lead the pitch with the user problem and difference: the Agent never gets a funded key; private FCC policy decides; the Vault independently enforces exact settlement and Owner exit.
- [ ] Include deployment addresses, transaction/result evidence, reproducible commands, architecture, Flare integration, pre-hackathon versus new work, target user, roadmap, and honest limitations.
- [ ] Rehearse failure recovery and keep a recorded-demo fallback.
- [ ] Submit by August 13, preserving August 14 as emergency buffer.

## Agentic working rules

- Use **one implementation agent as the writer for one milestone**. Use a fresh agent for an independent review after the milestone passes; do not run concurrent writers over the same files.
- Give every task four fields: **Goal, Context, Constraints, Done when**.
- Require tests, execution, diff review, and an evidence summary in the same task. “Implemented” is not “proven.”
- Ask agents to make normal crypto/software engineering choices themselves. Escalate only a product, scope, trust-model, irreversible deployment, or unsupported-framework decision.
- If code contradicts a requirement, preserve the failing proof, identify the smallest affected requirements/journey statements, and propose one change. Do not silently code around it.
- After the first reliable build/test commands exist, record them and the definition of done in a concise repository `AGENTS.md` so future Codex chats inherit the workflow.
- Stop whole-document audit loops. Review architecture once, review each vertical slice against its allocated requirements, conduct one adversarial/security review before demo freeze, and run one final acceptance pass.

## Human-in-the-loop boundary

The product owner decides the target user, demo story, visible policy controls, honest claims, UX, and any scope/trust compromise. The implementation agent owns function names, library choices, encoding mechanics, test structure, and standard security patterns unless those choices change the product or trust model.

The current demo story is already specific enough: an Agent needs weather data to finish a task, encounters a 402, and AgentVault either buys the data under the Owner's private policy or returns a flat decline. “Any paid API/MCP/x402 resource” remains the future platform story, not the live demo's burden.

## Owned Vault built — EIP-1271 `isValidSignature` + settlement-token `SignatureChecker` patch (2026-07-29)

The pivot's **owned** half is built and green, test-first, against REQUIREMENTS v4. The
retired custom `Vault.settle` / `PaymentAuthorization` / per-payment-fee path is gone from
the working tree (still in git history as the committed fallback); the Vault is now a
keyless EIP-1271 payer whose `isValidSignature` authorizes standard x402 / EIP-3009
settlements. Foundry, deterministic. **Tree left dirty (not committed).**

### One command + result

```
$ forge test
Suite result: ok. 50 passed; 0 failed; 0 skipped
Ran 1 test suite: 50 tests passed, 0 failed, 0 skipped (50 total tests)
```

(The retired `PaymentAuthorizationParity.t.sol` is deleted with the custom scheme, so the
project is now a single suite, `test/AgentVault.t.sol`.)

### RED baselines captured (test-first)

Refactored `AgentVault` with `isValidSignature` as a deliberate non-functional STUB
(`return 0xffffffff`) — the same red-baseline device the PoC used — then ran the full new
suite:

```
Suite result: FAILED. 42 passed; 8 failed
```

The **8 failures are exactly the `isValidSignature`-positive tests**, each failing for the
right reason: direct asserts show `0xffffffff != 0x1626ba7e`; facilitator settles revert
`InvalidSignature()` (the token rejects because the Vault returns the invalid sentinel).
Every reject/negative test and every custody test was already green (they don't depend on a
working authorizer — the rejects revert either way, exactly as in `POC_NOTE.md`'s red
table). Implementing the real body (VLT-15/16/31) turned those 8 → green with **no** other
test moving. Net: 50/50.

> One honest wrinkle surfaced during RED: the first run had 10 reds, not 8 — the two extra
> were `withdraw` tests, because `setUp` had funded the vault by `mint`-ing tokens directly
> (which seeds the *token* balance settlement spends) but never called `deposit` (which
> seeds the *recorded* `balance` withdraw accounts against). Fixed `setUp` to fund via the
> deposit flow. See the balance-divergence note below — this is a real property of the
> pivot, not just a test bug.

### DONE-WHEN 1 — the load-bearing proof (registry read INSIDE `isValidSignature`, under STATICCALL)

This is the one crypto gap the PoC never exercised: its vault pinned a plain immutable
address and did **no** registry read inside the view. Here `isValidSignature` performs two
nested **`view`** registry reads (`getTeeMachineStatus`, `getExtensionId`) — and the
settlement token invokes the view through OZ `SignatureChecker` via `STATICCALL`.

- `test_RegistryInsideStaticcall_Settles_MovesTokens` — settle through the patched token +
  facilitator; the nested static registry read runs and returns the magic value; money
  moves vault→vendor (both balances asserted). **PASS.**
- `test_RegistryInsideStaticcall_RawStaticcallReturnsMagic` — invokes `isValidSignature`
  through a **raw low-level `STATICCALL`** (as the token does) and requires the magic value.
  A state write in the view, or a non-static registry read, would revert this. **PASS.**
- Three negatives, each isolating one gate so the assert would flip if that gate were
  absent: **non-PRODUCTION signer** (status flipped to SUSPENDED *after* pinning — proves
  the status is read at settle-time, live), **wrong-extension signer** (re-registered under
  a foreign extension), **non-pinned signer** (the rogue key is a genuine PRODUCTION machine
  *in this extension*, so status+extension both pass and only the `signer == activeMachine`
  pin rejects it). Each asserts `isValidSignature == 0xffffffff` and a facilitator revert.
  **PASS.**

**Did the nested staticcall fight?** No. Because both registry lookups are `view`, they
execute cleanly inside the token's `SignatureChecker` `STATICCALL` — a `view`-within-static
call subtree never attempts a state write, so there is nothing for the static context to
reject. This is exactly the VLT-16/27 posture (static reads, view-only authorizer, no
reentrancy surface), and it held on the first green run.

### DONE-WHEN 2 — 8 PoC cases folded against the REAL Vault

All green: `Poc1` money-moves, `Poc2a` accept-pinned, `Poc2b` reject-non-pinned, `Poc3`
EOA-compat (the `SignatureChecker` swap is additive — the EOA `from` path never calls the
Vault and stays green before and after), `Poc4a` tamper-`to` / tamper-`value`, `Poc4b`
paused-reject then unpause-settles, `Poc5` replay-reject (nonce consumed at the token
asserted).

### DONE-WHEN 3 — full owned-Vault suite

Deposit (VLT-07 incl. no-return USDT-style tolerance) + native-value reject (VLT-08); init
once + deployer-gated (VLT-01/02); `setExtensionId` O(1) explicit-id binding incl. the
under-100k-gas no-scan proof; `setPolicy`/`requestPayment` routing to `activeMachine` +
epoch stamping + §6.1 message format (VLT-09..14); pause + VLT-31 (paused ⇒
`isValidSignature` = `0xffffffff`, unit-isolated); withdraw CEI + `nonReentrant`
(VLT-32/33/34, reentrancy proven by owning the vault with a re-entrant token so the
re-entrant `withdraw` clears `onlyOwner` and actually trips the guard); machine pin /
rotate-only-while-paused (VLT-36); no-public-caps (VLT-21, two settlements summing within
balance both clear — nothing but balance bounds outflow); constructor guards (zero/no-code
token, decimals ≤ 8 §6.2). Custody tests reused near-verbatim from the pre-pivot suite where
the requirement is unchanged (fee assertions dropped).

### DONE-WHEN 4 — retired paths are GONE

`grep` of `contracts/AgentVault.sol` for `settle` / `PaymentAuthorization` / `feeBps` /
`feeRecipient` / `totalDebit` / `Settled` / `consumedNonce` → **none**. `AgentVault.sol` diff:
`-744/+506` across the tree; the surgical hunks are (a) drop the `PaymentAuthorizationLib`
import/using, the `feeBps`/`feeRecipient` immutables + constructor args + fee validation,
the `consumedNonce` map, the `Settled` event, and the whole `settle(...)` function (fee
math, `totalDebit`, balance debit, nonce consume); (b) add the `IERC1271`/`ECDSA`/
`MessageHashUtils` imports, `MAGIC_VALUE`/`INVALID`, and:

```solidity
function isValidSignature(bytes32 hash, bytes calldata signature) external view override returns (bytes4) {
    if (paused) return INVALID;                                     // VLT-31
    (address signer, ECDSA.RecoverError err,) =
        ECDSA.tryRecover(MessageHashUtils.toEthSignedMessageHash(hash), signature);
    if (err != ECDSA.RecoverError.NoError) return INVALID;          // VLT-15: answer, don't throw
    if (signer != activeMachine) return INVALID;                    // VLT-16: pin
    if (TEE_MACHINE_REGISTRY.getTeeMachineStatus(signer) != STATUS_PRODUCTION) return INVALID; // VLT-16 static
    if (TEE_MACHINE_REGISTRY.getExtensionId(signer) != _extensionId) return INVALID;           // VLT-16 static
    return MAGIC_VALUE;                                             // VLT-15
}
```

The token patch (owned half of API-10) is the one-line `SignatureChecker` swap, vendored
from the PoC into `test/mocks/SettlementUSDT0.sol`:

```diff
- address signer = ECDSA.recover(digest, v, r, s);
- if (signer != from) revert InvalidSignature();
+ bytes memory signature = abi.encodePacked(r, s, v);
+ if (!SignatureChecker.isValidSignatureNow(from, digest, signature)) revert InvalidSignature();
```

`X402Facilitator.sol` is vendored byte-for-byte (unmodified dependency, API-09). OZ v5.2.0
is vendored at `lib/openzeppelin-contracts` with a root `remappings.txt`.

### Honest notes — things worth the product owner's eye

1. **Nested STATICCALL held without a fight** (see DONE-WHEN 1). The single load-bearing
   detail is the hash-domain handoff, reused verbatim from the PoC: the token passes the
   *raw* EIP-712 digest as `hash`; the Vault applies the EIP-191 prefix *inside*
   `isValidSignature` (`toEthSignedMessageHash`). Applied on both sides or neither, recovery
   mismatches.

2. **Recorded `balance` now diverges from actual holdings after a settlement — by design of
   the pivot, and NOT fixable in the Vault.** Settlement moves the token's *actual* balance
   inside `transferWithAuthorization`; the Vault's authorizer is view-only (VLT-26/27) and
   is never called back to debit the recorded `balance`. So after a settle, recorded
   `balance` > `USDT0.balanceOf(vault)`. This is *not* a fund-safety hole: `withdraw` bounds
   on recorded `balance`, but the token's ERC-20 `_transfer` reverts if the owner tries to
   pull more than actual holdings, so the owner can never over-withdraw. It *is* an
   observability wart: the public `balance()` (which DASH reads, VLT-21) overstates true
   holdings after settlements. Debiting it at settle-time would require the Vault to observe
   settlement, which VLT-27 forbids. **Recommendation (product/trust decision, out of this
   milestone's scope):** either surface `USDT0.balanceOf(vault)` as the authoritative
   monetary figure to the Dashboard, or re-base `withdraw`/`balance()` on the live token
   balance and retire the recorded accumulator. Flagging rather than silently changing
   audited custody.

3. **`tryRecover` vs the spec's literal `recover`** — used `tryRecover` per §3/VLT-15 so a
   malformed signature returns `0xffffffff` instead of reverting (correct for an EIP-1271
   responder). OZ `tryRecover` also rejects the high-s malleable twin (returns
   `InvalidSignatureS`), so EIP-2 malleability is handled without a bespoke low-s guard.

## Balance-source fix (v4-E) — accumulator retired, live token balance is source of truth (2026-07-29)

Follow-up to the owned-Vault build: the product owner verified the balance-divergence
finding independently and made the call — retire the vestigial `balance` accumulator, make
the live `USDT0.balanceOf(vault)` the single source of truth. Spec-first, then test-first.
The deposited-balance-bound **promise is unchanged**; only its source moves
(accumulator → live token balance). **Not committed — tree left dirty.**

### Spec-first (REQUIREMENTS v4)

Amended: **VLT-07** (deposit ⇒ `balance()` reflects the live token balance, no accumulator
write), **VLT-21** (live token balance = sole public monetary bound), **VLT-32/33/34**
(withdraw ≤ live balance; the SafeERC20 transfer is the atomic debit; `nonReentrant`
retained), **VLT-25** (over-settle bound = live balance; mechanism unchanged, token-enforced),
**DASH-11** (reads live `balanceOf`), and the §1 *Deposited-Balance Bound* term. Added §O
change-map bullet ***Balance source (E)*** and carved VLT-07/21/32-34 out of §O *Preserved
unchanged*; added a §TR test-map row. `[balance-source amended v4-E]` tags mark each clause.

### Test-first — RED baseline (new tests vs the OLD accumulator contract)

```
[FAIL: balance() tracks live token balance after settle: 10000000000 != 9990000000] test_BalanceSource_TracksLiveTokenBalanceAfterSettle
[FAIL: balance() == live balance after settle:            10000000000 != 9990000000] test_BalanceSource_WithdrawFullLiveBalanceAfterSettle
Suite result: FAILED. 0 passed; 2 failed
```

The numbers ARE the divergence: after settling `VALUE` (10 USDT0) out of a `FUNDING`
(10 000 USDT0) vault, the accumulator `balance()` still read `10000000000` while the live
token balance was `9990000000`. The tests catch exactly the stale-accumulator bug.

### GREEN

`contracts/AgentVault.sol`: removed `uint256 public balance` and its `+=`/`-=` writes; added
`function balance() public view returns (uint256) { return IERC20(USDT0).balanceOf(address(this)); }`;
`deposit` transfers in and emits `Deposited(received)` with no accumulator write; `withdraw`
now `require(amount <= balance())` then `_safeTransfer(owner, amount)` (the token transfer is
the atomic debit), still `onlyOwner nonReentrant`. `isValidSignature` / machine-pin /
setPolicy / requestPayment / init untouched.

```
$ forge test
Suite result: ok. 52 passed; 0 failed; 0 skipped   (50 prior + 2 new)
```

Divergence proven closed: `test_BalanceSource_TracksLiveTokenBalanceAfterSettle` asserts
`balance() == USDT0.balanceOf(vault)` and strictly `<` the pre-settle figure after a
facilitator settle. `test_BalanceSource_WithdrawFullLiveBalanceAfterSettle` proves the owner
can withdraw the entire live balance after tokens have moved out, and `live+1` reverts. All
prior custody tests stayed green with no edits — they used relative before/after deltas and
pre-settle `balance() == balanceOf`, so they were source-agnostic.

### Security note (fund-holding contract)

Retiring the accumulator removes a state variable, not a guard: `withdraw` keeps `onlyOwner`
+ `nonReentrant` (the re-entrant-withdraw test still trips the guard), and the token's ERC-20
`_transfer` remains the hard backstop against over-withdraw/over-settle. There is no new
external call, delegatecall, or reentrancy surface. `deposit` measures `received` as a live
pre/post delta, so the emitted amount is honest even against a hypothetical fee-on-transfer
token (USDT0 has none). The vestigial accumulator could only ever *overstate* holdings; the
live read cannot drift.

## Enclave signing reworked — standard EIP-3009 via POST /sign preimage (ENC-15) (2026-07-29)

Milestone 3: the enclave's on-pass signing step now produces a **standard EIP-3009
`TransferWithAuthorization`**, hashed via the settlement token's EIP-712 domain and signed by
submitting the EIP-712 **preimage** to `POST /sign` — replacing the retired custom
`PaymentAuthorization`/`authBytes` signing. The four-rule policy engine is untouched. Proven
test-first, and proven byte-exactly acceptable to the milestone-2 Vault via a Go↔Solidity
parity vector. **Not committed — tree left dirty.**

### One command + results

```
$ cd go && go test ./...                 # main module
ok  sign-extension/internal/extension
ok  sign-extension/pkg/authz
ok  sign-extension/pkg/policy
$ cd go/tools && go test ./...           # driver module (untouched, still green)
ok  sign-extension/tools/cmd/vault-demo   + fccutils/support/validate
$ go vet ./...  (both modules) → clean
$ forge test
Ran 2 test suites: 55 tests passed, 0 failed  (52 milestone-2 Vault + 3 new EIP-3009 parity)
```

### Scope reconciliation (driver constraint)

The task said *rework `go/pkg/authz`* but also *don't touch the driver* — and
`go/tools/cmd/vault-demo` (a separate module) imports `authz.PaymentAuthorization`/
`ProfileV1`/`DecodeAuthBytes`. So the authz change is **purely additive**: a new
`go/pkg/authz/transfer.go` holds the EIP-3009 primitives; the legacy custom-scheme type
stays for the not-yet-reworked driver (which still builds + tests green, untouched). The
**enclave path** no longer uses the custom scheme (DONE-WHEN 4) — `processRequestPay` now
signs EIP-3009. `payment_auth.json` (legacy vector) is left as-is; the new parity uses
`eip3009_auth.json`.

### DONE-WHEN 1 — the context nonce (PoC gap #2)

`TestContextNonce_FormulaDeterministicUnique` (RED against the stub: `0x00… != 0x6fdb…`)
pins `nonce == keccak256(abi.encode(bytes32 requestId, bytes32 resourceHash, uint64
policyEpoch))` against an independent in-test encoding, and proves it is deterministic and a
context commitment — unique per requestId and bound to resourceHash and policyEpoch.

### DONE-WHEN 2 — build + preimage-sign + recover

`TestPreimageSign_RecoversSignerOverDigest` builds the EIP-3009 auth + EIP-712 digest,
asserts the preimage is exactly `0x1901 ‖ domSep ‖ structHash` and `keccak256(preimage) ==
digest`, signs the preimage the way `POST /sign` does (`crypto.Sign(EIP-191(keccak256(
preimage)))`), and recovers the signer over `toEthSignedMessageHash(digest)` — the exact hash
the Vault's `isValidSignature` recovers over. The assembled signature is normalized to
v ∈ {27,28}.

### DONE-WHEN 3 — Go↔Solidity parity (enclave sig ⇒ milestone-2 Vault accepts)

`go/pkg/authz` emits `test/vectors/eip3009_auth.json`; the Foundry
`AgentVaultEip3009Parity.t.sol` consumes it in three legs:

- **Leg A** — Go's EIP-712 math == the canonical formula: the digest reconstructed from the
  vector's domain + EIP-3009 fields equals the Go-emitted `digest` (and domainSeparator).
- **Leg B** — the real `SettlementUSDT0` uses that same formula: its `DOMAIN_SEPARATOR()` and
  `TRANSFER_WITH_AUTHORIZATION_TYPEHASH()` match. (A + B ⇒ fed the token's real domain, the
  enclave produces the token's real digest.)
- **Leg C** — `ECDSA.tryRecover(toEthSignedMessageHash(digest), sig) == signer` (NoError),
  **and** a Vault pinned to that signer returns the EIP-1271 magic value for the enclave's
  `(digest, signature)` — the literal milestone-2 acceptance.

RED baseline for the parity: tampering one signature byte in the vector makes Leg C recover
`0x7f32…` ≠ the machine `0xF52B…` and fail; regenerating from Go restores green — the
cross-language check bites.

### DONE-WHEN 4 — handler reworked, custom signing removed

`processRequestPay` (RED: the 3 ENC-15 success tests failed decoding the old `(authBytes,
sig)` payload as the new schema; all frozen refusal/policy/SetPolicy tests stayed green) now,
on policy pass: builds the EIP-3009 auth (deriving the context nonce), submits the EIP-712
**preimage** to `POST /sign`, normalizes v, `RecordIssuance` at issuance (unchanged), and
ECIES-encrypts the §6.1 payload `abi.encode(from,to,value,validAfter,validBefore,nonce,
signature)` to the Reply Key. The custom `PaymentAuthorization`/`authBytes` path and the
now-dead random-nonce source (`nonceFn`/`randomNonce`) are gone from the enclave. Policy eval
and every refusal path are byte-for-byte unchanged. Config gains `USDT0_NAME`/`USDT0_VERSION`
for the token's EIP-712 domain (chainId + token address already present).

### Honest note — the preimage/EIP-191 handoff

The one load-bearing detail (as in the PoC) is *what gets submitted to `POST /sign`*: the
EIP-712 **preimage** `0x1901 ‖ domSep ‖ structHash`, NOT the digest. The node computes
`EIP-191(keccak256(message))`; fed the preimage that is `EIP-191(keccak256(preimage)) =
EIP-191(digest)`, which is exactly `toEthSignedMessageHash(digest)` — what the Vault recovers
over. Submitting the digest instead would double-hash and never recover. Second detail: the
tee-node emits `vRaw ∈ {0,1}` but OZ `ECDSA`/`isValidSignature` need `v ∈ {27,28}`, so the
enclave normalizes (`authz.NormalizeV`) before emitting the signature. Neither fought — both
were pinned by the tests before wiring the handler.

## Agent x402 client + FIRST full deterministic settle (money moves) (2026-07-29)

Milestone 4: the agent-side standard-x402 `exact` client is built, and the first full
deterministic settle moves money through the STOCK path — agent-built X-PAYMENT →
facilitator → `token.transferWithAuthorization` → the Vault's `isValidSignature` — on the
canonical API-07 fixture. Test-first, deterministic (local machine key, Foundry-deployed
token/vault/facilitator; NO live proxy/Coston2). The legacy custom path is untouched
(fallback). **Not committed.**

### One command + results

```
$ (cd go && go test ./... && cd tools && go test ./...) && forge test
go:    ok sign-extension/{internal/extension, pkg/authz, pkg/policy, pkg/x402}
go/tools: ok {vault-demo, fccutils, support, validate}   (legacy driver untouched, green)
forge: Ran 3 test suites: 59 passed, 0 failed
       (52 M2 Vault + 3 M3 EIP-3009 parity + 4 M4 x402 settle)
go vet: clean (both modules)
```

### DONE-WHEN 1 — agent client (Go, `go/pkg/x402`)

`SelectTerms` (SDK-01), `DecryptReply` (SDK-04 ECIES→EIP-3009 auth+sig), `VerifyAndBuild`
(SDK-04: recovers to the pinned machine over the token EIP-712 digest, checks `to`/`value`
vs terms and `nonce == keccak256(abi.encode(requestId, resourceHash, policyEpoch))`, splits
`r‖s‖v`), `EncodeXPayment`/`DecodeXPayment` (§4 base64 header), `MapDeclineReason` (SDK-05).
RED baseline: all client tests failed against the stub (empty payload, no match, no mapping);
GREEN after implementation. Unit tests: decrypt round-trip; built-payload fields == the
signed auth; SDK-01 match/`UNSUPPORTED_TERMS`; wrong-machine/to/value/nonce rejected;
X-PAYMENT round-trip; SDK-05 mapping table.

### DONE-WHEN 2 — the FIRST full deterministic settle: MONEY MOVES

The Go agent client builds the payload from a real `go/pkg/authz` EIP-3009 auth signed by a
local machine key, and emits it to `test/vectors/x402_settle.json`. The Foundry
`AgentVaultX402Settle.t.sol` places the token + vault at the signature's baked-in fixed
addresses (`deployCodeTo`, chainId pinned), funds + pins, and settles through the real
facilitator:

- `test_SingleSettle_MovesMoney` — **money moves**: vault debited exactly `value`, vendor
  credited exactly `value`, and `balance()` tracks the live token balance.
- `test_TamperedTo_Reverts` / `test_TamperedValue_Reverts` — redirecting `to` or inflating
  `value` after signing changes the token digest, so `isValidSignature` recovers the wrong
  signer → `InvalidSignature` revert (no money moves).

RED baseline: flipping one signature byte in the vector makes `test_SingleSettle_MovesMoney`
revert `InvalidSignature()` (money does not move); regenerating from Go restores green — the
settle genuinely depends on the enclave's valid signature through `isValidSignature`.

### DONE-WHEN 3 — the canonical API-07 fixture end-to-end (deterministic)

`internal/extension` `TestFixtureE2E_ThreeSettleFourthDecline` drives the FROZEN policy
engine with the API-07 fixture (1.00 deposit / 0.12 price / 0.15 max / 0.40 budget / rate 4):
the first three 0.12 requests approve — the AGENT CLIENT decrypts each reply and builds a
standard X-PAYMENT payload (asserted 0.12 exact, no fee) — and the fourth is a flat
agent-side `DECLINED` whose owner-only detail decrypts to exactly `budget-window`
(usd `0.12`, no fee). It emits the 3 built payloads to `test/vectors/x402_fixture.json`.
Foundry `test_Fixture_ThreeSettleNoFee` settles all three: vault `1.00 → 0.64`, vendor
`0 → 0.36`, each settlement debits exactly 0.12 (no fee anywhere), `balance() == 0.64`.

### Scope / fallback

Additive only: new `go/pkg/x402`, the fixture e2e test, the Foundry settle harness, and the
vectors. The Vault contract, the enclave signing, and the four-rule policy engine are
untouched (frozen/done). The legacy `authz.PaymentAuthorization` + the `vault-demo` driver
(which still targets the retired `Vault.settle`) are left byte-for-byte as the fallback and
stay green. No live proxy/Coston2 this milestone — that is the next, live-e2e milestone
(where `vault-demo`'s agent role gets rewired to this client against the stock path).

### Honest note — what fought (reply-key decrypt → payload build)

The one real subtlety: the EIP-3009 `from` (the Vault) and the EIP-712 `verifyingContract`
(the token) are both committed into the signed digest, so a Go-signed authorization only
validates against a token+vault deployed at exactly those addresses. The deterministic settle
therefore pins them via `deployCodeTo` at the vector's fixed addresses and `vm.chainId(...)`
before construction (the token caches its EIP-712 domain at deploy). With that, the agent's
payload settles first try. The decrypt→build path itself did not fight — `DecodeResult` is
the exact inverse of the enclave's `EncodeResult`, and `RecoverSigner` mirrors the Vault's
`toEthSignedMessageHash` recovery.

## Standard-x402 go-LIVE on Coston2 — the agent pays a standard x402 endpoint (2026-07-30)

Milestone 5 (live e2e): the deterministically-proven stock-x402 core is now LIVE on Coston2.
Full record + one-command demos + runbook + gotchas in **`docs/X402_LIVE_DEMO.md`**. Honest-claim
still **SIMULATED** (`MODE=1` + SIMULATED `SettlementUSDT0`), but the signer is the **real
registered `activeMachine`** and **no fee anywhere** (facilitator `feeBps==0`). Flare's reference
`X402Facilitator` **and** reference x402 server are used **UNMODIFIED**; only the token is patched.

**Deployed (chainId 114):** SettlementUSDT0 `0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8` · AgentVault
(EIP-1271) `0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C` · X402Facilitator
`0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3` · extension **65848** (Vault = InstructionsSender) ·
machine `0x5000fbf0E824c19d3c99812007cDc5823dEB0510` (PRODUCTION, pinned). Token-domain alignment
VERIFIED before first settle (agent separator == token `DOMAIN_SEPARATOR()`).

**Both rungs landed:**
- **Fixture (direct facilitator):** deposit 1.00 → three 0.12 settles (money moves, exactly 0.12,
  no fee) → fourth flat-DECLINED by ONLY the budget-window rule (owner-decrypted). `Vault.balance
  1.00 → 0.64`, vendor `0 → 0.36`. Settle txs `0xafbc16cb…`, `0xcfdd9201…`, `0x5c55e180…`.
- **HTTP-402 (the pivot's headline — done, not the fallback):** the agent drove Flare's UNMODIFIED
  reference x402 server, discovered a real `402`, paid it (`402 → X-PAYMENT → 200 + data`), got the
  gated content. `0.10` settled vault→payee via the server's own facilitator call (tx `0xe3eb90ab…`),
  no fee.

**Delivered (additive; legacy `vault-demo`/`Vault.settle` path kept byte-for-byte as the fallback):**
`go/tools/cmd/x402-demo` + `scripts/x402-demo.sh` (rewired agent role: `go/pkg/x402` →
`facilitator.settlePayment`, with a byte-faithfulness unit test) and `go/tools/cmd/x402-http-agent`
(the standard HTTP-402 agent). **Deploy sequence is custom, not stock `pre-build.sh`** (the Vault is
the extension's InstructionsSender). Key gotchas: Foundry auto-loads repo `.env` `CHAIN=coston2`
(move `.env` aside for forge/cast); `extension.env` is both bash-sourced and a docker `env_file`
(omit the space-containing `USDT0_NAME` — the enclave default matches); distroless container (verify
env via `docker inspect`); `register-tee` idempotent re-run to `status==2`; 300s ENC-10 quarantine;
`yarn` absent (`npx yarn@1.22.22`); the reference server's X-PAYMENT carries an extra `token` field.
Not committed (tree left dirty).

---

## Branded demo polish pass — pre-live policy + pitch cleanup (2026-07-31)

Presentation/orchestration-only pass over the branded two-view demo (change-list A–E), TDD-first,
live-validated on Coston2. Payment logic (`go/pkg/x402`, contracts, enclave) byte-unchanged
(protected-tree hash PASS); all suites green (Foundry 59 + both Go modules); `validate-demo.sh` =
**20 PASS / 0 FAIL**.

**What changed (all views/scripts/docs only):**
- Stripped dev-traceability from the captured views (no `§NN`, no "HONEST CLOSE" label; beat-7
  stays verbatim); trimmed the disclosure to "…a program, not a connected LLM" (SIMULATED intact).
- Agent view: task = **4 pulls**; **un-redacted** server secret shown; PAID line = short hash in an
  **OSC-8 hyperlink** (color on) / plain short hash (color off).
- Owner view: prominent **OWNER-ONLY `PRIVATE POLICY` block** at the top; **truncated** machine
  address; `demo-view.sh` clears scrollback.
- **Pre-live policy:** the recorded run performs **NO SET_POLICY** (`-set-policy=false`); policy is
  established once via **`scripts/x402-policy-setup.sh`** (deterministic owner-monitor seed so the run
  can still decrypt the owner-only refusal). New driver flags `-set-policy`/`-policy-setup`/
  `-owner-monitor-seed`; defaults keep `x402-demo.sh` behavior.

**Evidence (Coston2, epoch 6, 2026-07-31):** one-time SET_POLICY
`0x905b448afa304c538c426aba98e0d1bf403f87fef26a296ab580e7e8d1d586f4`; recorded run settles
`0x771f04c8…39252`, `0x7bb98606…46ab13`, `0x901ef8be…499ecb6` (200 + real data each, 1.00→0.70);
4th requestPayment `0x0d8c1265…c6786f` DECLINED budget-window (no X-PAYMENT); beat-6 pause/withdraw(0.70)/
unpause. `run.log` has no `setPolicy mined` (only the pre-live skip line). Full transcripts + the
20-check log in `docs/X402_LIVE_DEMO.md` ("pitch polish pass" section). Not committed.

---

## Working-tree housekeeping pass (2026-08-01)

Goal: clean `git status` to only commit-intended files by removing regenerable artifacts +
proven-inert scratch and fixing `.gitignore`. Acceptance gate: build+test IDENTICAL before/after.

**Guarantee held — enumeration diff is EMPTY.** Same commands run before and after:
- `forge test`: **59 passed, 0 failed, 0 skipped** (3 suites) — before and after identical.
- `forge test --list`: sorted diff EMPTY.
- `go/` module: `go build ./...` exit 0; test list + `ok` results diff EMPTY (timing-only deltas).
- `go/tools/` module: `go build ./...` exit 0; test list + `ok` results diff EMPTY (timing-only).
- Enumerated counts unchanged: go/ 67 lines, go/tools 136 lines.
- No test disappeared/added/changed result; no build broke. No environment-gated skips observed.

**REMOVED manifest**
- Tier 1 (deleted, regenerable): `go/tools/x402-demo` (Mach-O binary; rebuild via `go build`);
  `demo-out/` (demo-run output); `presentation/test-results/` (Playwright screenshots).
  (`go/tools/x402-http-agent` binary was not present. Root `out/`/`cache/` already gitignored,
  left in place — deleting only forces a rebuild, no git-status effect.)
- Tier 2 (quarantined, proven inert — zero repo references via full grep): `V4_RESYNC_REPORT.txt`
  → moved to scratchpad `housekeeping-quarantine/`. Suite re-run after quarantine stayed EMPTY-diff.

**.gitignore edits (only content change made)**
- `go/tools/x402-*` (binary namespace; verified it does NOT match `go/tools/cmd/x402-*` source).
- `demo-out/`, `presentation/test-results/`.
- `poc/x402-eip1271/lib/` (poc source kept as North Star §24 evidence; deps regenerable).
- `lib/openzeppelin-contracts/` (see FLAG below).

**FLAGGED for Liam (kept, not touched)**
- **OZ → submodule follow-up:** `lib/openzeppelin-contracts` is a forge-installed plain dir
  (v5.2.0, no `.git`). Byte-identical submodule conversion was NOT attempted (too risky for a
  housekeeping pass); instead gitignored it — files left untouched on disk so the build is
  unchanged. Follow-up: convert to a pinned git submodule for clone reproducibility. NOTE: while
  gitignored, a fresh clone won't contain OZ and won't build until deps are installed/vendored.
- **poc/x402-eip1271** kept as §24 PoC evidence (source committed; out/cache/lib ignored).
- Custom-settle fallback deliberately retained: `go/tools/cmd/vault-demo`, `scripts/vault-demo.sh`,
  `go/pkg/authz/authz.go` — all present/untouched.

Tree left dirty (Liam controls commits). `git add -A --dry-run` confirmed no artifact/dep path
(node_modules, dist, test-results, out, cache, OZ, poc lib, binaries, png) would be staged.

---

# MCP Agent Surface — Execution log

Plan: `docs/superpowers/plans/2026-08-04-mcp-agent-surface.md` · Spec: `docs/superpowers/specs/2026-08-04-mcp-agent-surface-design.md`

## Task 0 — Validate-first spike (MCP library pin + real latency) — DONE 2026-08-04

**Structural decision (one deviation from the plan's literal paths, flagged for the Owner).**
The plan writes `go/pkg/agentpay` + `go/cmd/agentvault-{mcp,gateway}`. The repo has TWO Go modules:
`sign-extension` (`go/`, the lean crypto/contract core — holds `go/pkg/x402`) and `sign-extension/tools`
(`go/tools/`, which already carries the chain/proxy plumbing: `pkg/support`, `pkg/fccutils`,
`pkg/contracts`, `godotenv`). `go/tools` `replace`s `sign-extension => ../`, so any package in the
core module that imported `tools/pkg/*` would create an **import cycle** — the Gateway (needs
`support` to sign + `fccutils.ActionResult` to poll) literally cannot live in the core module.
**Decision:** realize all new code in the tools module — `go/tools/pkg/agentpay`,
`go/tools/cmd/agentvault-mcp`, `go/tools/cmd/agentvault-gateway`, `go/tools/cmd/mint-credential`.
This keeps the core module free of an MCP-SDK/server dependency, reuses tested plumbing, and is
still purely additive: `go/pkg/x402`, `contracts/`, `go/internal/extension` stay byte-unchanged.
It satisfies the plan's INTENT (new code over the unchanged crypto core); only the directory differs.

**Step 1 — MCP library pinned.** Chose the **official** `github.com/modelcontextprotocol/go-sdk`
at **v1.7.0** (stable v1 API, first-party spec alignment, native stdio + progress notifications)
over `mark3labs/mcp-go` (still pre-1.0, v0.57.0). Added to `go/tools/go.mod`
(transitive bumps: golang-jwt/jwt v5.3.0→5.3.1, oauth2 0.34→0.35, time 0.14→0.15; new indirects
yosida95/uritemplate, google/jsonschema-go, segmentio/encoding+asm). Pin persists after the spike
deletion; Task 2 imports it. Command: `cd go/tools && go get github.com/modelcontextprotocol/go-sdk@v1.7.0`.

**Step 2 — Connection proven in BOTH target clients** (throwaway `go/tools/cmd/mcp-spike`, a stdio
server exposing `ping`→"pong" and `slow`).
- Claude Code: `claude mcp add mcp-spike -- <bin>` → `claude mcp list` shows `mcp-spike … ✔ Connected`;
  `claude -p "call the mcp-spike ping tool…" --allowedTools mcp__mcp-spike__ping` returned **`pong`**.
- Codex: `codex mcp add mcp-spike -- <bin>` → `codex mcp list` shows it `enabled`;
  `codex exec --dangerously-bypass-approvals-and-sandbox "call the mcp-spike ping tool…"` →
  `mcp: mcp-spike/ping (completed)` → **`pong`**.

**Step 3 — Progress notifications extend the client tool timeout (the load-bearing result).**
The `slow` tool sleeps 90 s, emitting an MCP progress notification every 10 s. The default MCP
client tool timeout is ~60 s; both clients completed the full 90 s call WITHOUT timing out:
- Claude Code: returned `slept 1m30s (progressToken set=true)` (wall 99 s incl. LLM overhead).
- Codex: returned `slept 1m30s (progressToken set=true)` (wall 121 s).
Both clients supplied a `progressToken` and honored the notifications (no early timeout observed at
60 s). ⇒ progress notifications are sufficient in BOTH clients for a long on-chain wait; a measured,
documented client timeout is still recommended (Task 5) per the [claude-code #58687] caveat.

**Step 4 — Real Coston2 round-trip measured** (existing `go/tools/cmd/x402-http-agent`, end-to-end
against the live stack: enclave proxy `:6674`, unmodified reference server `:3402`, Vault
`0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C`, USDT0 `0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8`).
Pre-req: enclave machine `0x5000fbf0…0510` == on-chain `activeMachine` (verified); funded the drained
vault with 1.0 USDT0 (tx `0xe995ef55…`). Timings from the driver's own log timestamps:

| Leg | Measured | Notes |
|---|---|---|
| discover (GET → 402) | ~0.14 s | read-only |
| SET_POLICY enclave round-trip | **3.64 s** | submit→mined (1.5 s)→`/action/result` |
| **requestPayment enclave round-trip** | **7.75 s** | submit→mined (1.7 s)→result ready (~6 s post-mine) |
| settle leg (X-PAYMENT → on-chain settle → 200+body) | **7.13 s** | vendor/facilitator side |
| **total 402 → PAID** | **18.85 s** | |

Outcome: **PAID**, exactly 100000 (0.10 USDT0) settled vault→payee, no fee; Vault 1.00 → 0.90.
tx hashes — setPolicy `0xc11550b3e927d5ff19d932308fdf2369243daabe7dcb95fdb8db4454ca91140d`,
requestPayment `0xe2c0b407d5bb558de1989b9cc0029a459fcc35c81b77c7ccff1085a7e1000b06`,
settle `0x38ae30da1ac91a6db381927f2606a3284b76cc33fc3d27c10f30901706aee532`.

**Derived budgets for the build (Tasks 1/3).** The enclave leg the Gateway polls measured **~8 s**
worst-case here; the nominal SDK-05 10 s timeout is marginal, the driver's 60 s HTTP timeout is safe.
⇒ set `EnclavePollTimeout = 60 s` (≈7.5× margin over the measured ~8 s, absorbs chain/enclave
variance). Full `request_payment` (enclave round-trip + settle) ≈ 15 s here ⇒ Task 5 documents a
client timeout ≥ 120 s (both clients proven to hold ≥ 90 s via progress notifications).

**Step 5 — Cleanup.** Stopped the reference server; `claude mcp remove` + `codex mcp remove`
mcp-spike; deleted `go/tools/cmd/mcp-spike`; `go build ./...` in `go/tools` green with the SDK pin
retained. **Commit point (Owner):** the only tracked change here is the `go/tools/go.mod` + `go.sum`
MCP-SDK pin (additive). Protected trees untouched.

---

# Onboarding & Packaging (run-your-own) — CURRENT MILESTONE (opened 2026-08-07)

**Context.** Phases 0–6 are done: the engine is built test-first and **live-proven on Coston2** (EIP-1271 Vault + private four-rule policy engine + registered-TEE EIP-3009 signing + standard-x402 settlement), and the **MCP agent surface** (Tasks 0–7) was added and live-proven (a real MCP client drove **3 PAID + a 4th budget DECLINE, agent-blind**). A top-down **validation checkpoint** followed (regression green, protected trees byte-unchanged, tests confirmed non-vacuous); small requirement-text fixes (SDK-07 retry / SDK-08 machine-checks / API-07 fixture) were applied at the source layer, and the branded demo + a fresh live MCP e2e both re-ran green.

**Why this milestone.** The engine works, but a newcomer cannot yet clone → stand up their own instance → use it without living in the repo. A research pass (`docs/research/onboarding-ux-research.md`) benchmarked Coinbase Agentic Wallet (~2-min, zero-key), PayBox, Skyfire, Crossmint, Payman + best practices (clig.dev, NN/g, MCP security) and confirmed: the friction is all on the owner+enclave side; our agent-blind + decentralized-FCC edges are unique but must be *explained*; "defer friction until the first win" is the highest-leverage move.

**Scope decision (with Liam).** **Run-your-own:** each developer clones and one-command-stands-up their **own** isolated instance (own wallet, vault, enclave, policy). Two people = two independent singletons — no shared infra, no collision. This honors the North Star singleton scope (each instance is a singleton) and is maximally on-brand (decentralized/non-custodial). **No multi-tenancy is built** (stays North Star roadmap). Testers reuse the same shared indexer-DB creds. Terminal/MCP first; the **Owner Dashboard is last and isolated**.

**Deliverables (additive; engine byte-frozen).**
- **One-command stack** `agentvault up` — composes the enclave (Docker + tunnel; ngrok *or* cloudflared no-account) + gateway + reference server + own-vault deploy + machine registration + config write. Mirrors Flare's `full-setup.sh` / `use-chain.sh` / `sync-env.sh` shape.
- **Owner CLI** `agentvault fund / policy set / credential mint / mcp-config / status / doctor / pause / withdraw` — CLI-native funding (no dashboard dependency); `doctor` checks externally observable config, proxy `/info`, and funding faults and always prints the exact epoch-drift recovery guidance.
- **Guided demo** `agentvault demo` (the committed branded arc) + **freeform copy-paste prompt sets**, one per policy rule, so a user trips each of the four failures with their own agent.
- **One honest getting-started** (README / MkDocs) — prereqs + faucet + the golden path + a troubleshooting table; leads with the SIMULATED/testnet disclosure and explains the agent-blind + decentralized-FCC edges in plain words.
- **Owner Dashboard** (DASH-01…19, already specified) — **last**; extends `../agent-vault-landing` into the app home.

**Approach.** Top-down, the standard workflow: journeys (`JOURNEY_PLAN.md` §7 — done) → a small unambiguous **`ONB` requirements** family → failing tests derived from the requirements → minimal idiomatic code → tests pass → independent review. Reuse the proven scripts/drivers; keep things **standard and familiar** to terminal/agentic-coding developers (the research is the spec for "familiar"). Guiding prompt refreshed: `ORCHESTRATOR.md`.

**Definition of done.** A developer, cold, follows the getting-started, stands up their **own** instance, connects their **own** agent, and trips all four policy failures themselves — testnet + SIMULATED, honestly labeled.

**Current position.** Research ✅ · direction decided ✅ · ORCHESTRATOR + journeys §7 ✅ · `ONB-01…13` requirements ✅ · spec+plan (`docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md`) ✅ · **CLI built (Tasks 0–7), subagent-driven TDD, each gate-green** ✅ · **Task 8 live e2e Phase 1 PROVEN** ✅ · **Task 8 Step A whole-branch review COMPLETE, final gate green** ✅. Nothing committed (Owner controls commits).

**Task 8 Phase 1 — live e2e on Coston2 (2026-08-08), the `agentvault` CLI driven end-to-end against the deployed instance:**
- No-gas cmds live: `credential mint` (256-bit + digest, no chain), `mcp-config` (paste-ready, only the Credential env — no relay/reply key or Authorization), `prompts` (4 agent-blind task prompts), `status`, `doctor`, `up --check` (real preflight: docker/key/tunnel/indexer all OK).
- Money path live via the CLI: `credential mint` → `policy set` (on-chain **epoch 16→17**, enclave accepted) → `demo` → **3 settlements Vault 1.00→0.70** (tx `0x6671b2d1…`, `0x3e22f8cd…`, `0x91c74d23…`) + **4th DECLINED agent-blind** ("payment declined", no reason) + owner verified native FCC sig == pinned machine + **owner-monitor decrypt: failedRules=[budget-window]** + pause/withdraw→0.
- **Two real bugs caught live + fixed + re-proven:** (1) `status`/`doctor` checked a non-existent proxy `/state` (that's the enclave's localhost-only endpoint, §T) → now `/info`; re-proven ("proxy reachable: true / all checks OK"); ONB-09/10 softened (epoch-drift → guidance, since the enclave epoch isn't externally observable). (2) `agentvault demo` crashed on an owner-monitor-key mismatch after a successful money run → made **self-contained** (`-set-policy=true`); re-proven clean end-to-end incl. the owner view.
- **Final regression gate green:** frozen-tree SHA byte-unchanged + protected-tree `git diff` empty; `go/tools` + `go/` all `-race` pass; Foundry 59/59. Whole milestone additive — only tracked-file changes are `README.md` + `README_AGENTVAULT.md` + `go.mod`/`go.sum` (cobra).
- **NEXT (only with Liam's explicit go in the watched session):** a careful clean-slate live run of the full fresh `agentvault up` deploy (Phase 2). It deploys three contracts, registers a new extension/machine, spends C2FLR, and can collide with the existing single-active-machine instance; it has never run unattended. Executed local-state check: the current legacy `config/extension.env` has no valid `FACILITATOR_ADDRESS`, so `up --reuse` would warn and fresh-deploy rather than act as a cheap trial—do not invoke it casually.

**Task 8 Step A — final whole-branch review attempt 3 (2026-08-09) — COMPLETE:**
- Three independent execution-first bundles ran scoped race tests, deliberately broke load-bearing production behavior in throwaway full-`go/` copies, built only to temp, drove every safe CLI surface, and followed README/PROMPTS literally. Every reported defect was re-executed by the orchestrator before acceptance.
- Accepted/fixed blockers included: the vacuous credential no-chain guard; partial/unavailable `status`; subcommand and Cobra-help disclosure; MCP executable quoting; stale/invalid README flow; tunnel/tool/key preflight; `up --reuse` incorrectly bypassing Phase B; reuse-state validation and actual `reused` provenance; and Foundry 1.3.2's annotated `uint256` output. The proposed active-machine doctor check was rejected as scope expansion: ONB-10 requires config, `/info`, funding, and standing epoch-drift guidance, which execution proves.
- Final independent re-reviews: stack safety **0 Critical / 0 Important / 0 Minor, Ready**; help/onboarding closure **0 / 0 / 0, Ready**. Load-bearing regressions all went RED, including the real Foundry output shape `65848 [6.584e4]` → selected `65848`.
- Final gate: `./scripts/validate-demo.sh` **19 PASS / 0 FAIL**; protected-tree diff empty; `go/tools` and `go` `go test ./... -race` exit 0; `forge test` **59 passed / 0 failed / 0 skipped**. Staged diff empty; tracked changes remain exactly README + README_AGENTVAULT + go.mod/go.sum; no stray repo binary.
- Accepted Minor debt: successful reuse's human heading says `Reusing existing instance config` although validated `config/extension.env` is the Phase-A authority. It does not change behavior or the accurate help/README contract.
- **Commit point (Liam):** branch is ready to commit; suggested message `feat: add run-your-own AgentVault CLI and onboarding`. Phase 2 remains **NEEDS A WATCHED LIVE RUN**; no full `up` or `up --reuse` ran during Step A.

**Task 8 Phase 2 readiness (2026-08-09) — GO FOR 2a, awaiting Liam:** executed restore-baseline probes remain proxy `/info` 200, gateway root 404/listener up, reference `/health` 200, with the three expected enclave/proxy/Redis containers running. Deployer `0xA0A7D885BeC0E9B466AdAbb036B203624b35c788` has `63.923636078036650725 C2FLR`; public OLD-instance receipts total `9,498,007` gas for the deploy+registration+pin+policy sequence, or `6.173704550 C2FLR` at the current 650 gwei; 50% buffered estimate `9.260556825`, so no top-up is required. Codex currently has no AgentVault MCP entry/tool; official config/subagent behavior plus an isolated config execution establish that the NEW instance must be added to the parent at the 2b checkpoint, followed by a Codex restart/resume before spawned blind agents can inherit it. Evidence: `.superpowers/sdd/2026-08-07-onboarding-packaging-runyourown/phase2-readiness-report.md`. No services, actual Codex config, or chain state changed.

**Task 8 Phase 2 — clean-slate README + four-rule live proof (2026-08-09/10) — COMPLETE:**
- A literal clean-runtime README run stood up the caller's own **NEW** Coston2 instance: Vault `0xD1911792B6841Fbf2B494A7e37bF9950519b9F21`, USDT0 `0xf423467b0aED3236662b44c931e752cd5b16E38e`, facilitator `0xdAec5Da48086B419DF09a268365030cA87A9af41`, extension `66082` / `0x10222`, activeMachine `0xa4172235C36178B96abff41Cdb8DEC4f4eC93Be5`. Deployment txs: token `0x239bb4507443fc5ca61d367851bf0951c7e454a4f225f0b63562dac2ae447055`, Vault `0xf40af0122f1939f3dc990e33d4d626d37461b19ee92eea6dc82204914a4c3290`, facilitator `0xa5f0f6536d422dc3784a849a00cd3ffd48ad6bde1d3dccfdc76b9eb159e52219`; extension registration `0x94aa184524c9cfb54ef3f16ed15603428770e4e2003b3f3916f0de292a38c8c1`; machine production transition `0xdf1b7c91b9b66da8651d510868b771627b837774c05adca695350be53dec91b2`; first Vault pin `0x2a81ddbe04372dc6f69bffd4e6a4643eeeee9e4a36058e2a60e6621e727159d8`. Full live transcript: `.superpowers/sdd/2026-08-07-onboarding-packaging-runyourown/phase2-2b-run.log`.
- A credential-blind real JSON-RPC MCP stdio client connected to the configured NEW `agentvault-mcp`. Four fresh no-context Codex agents received only one committed prompt plus the public MCP schemas. Accepted results, each with an agent-facing opaque `DECLINED`, native FCC signer recovered as NEW activeMachine, and exactly one Owner-decrypted cause:
  - **vendor allowlist:** request tx `0xaa7466d939b965add1b31fb7334c9ddb76c0a2ac55f3d8e2cc52a5191a8630de`, instruction `0x35e0064f95f76eb70bf2d430b97f4d8b7e5ce69f256d570624b342d3985b2e87`, Owner cause `[vendor-allowlist]`.
  - **budget window:** three PAID settlements `0x9bc323ff47a1399d00218db14c95b1f66d0fe3c40d6ba104dde4a89053e06ad2`, `0xe0abbd5917fe951454b5f33ce757b9c12ee02fe258f8a6461121331a62af13e6`, `0xf1858397a4497f64cd041367adf48a7db2bff658a4231d03878069ccb8382593`; first declined instruction `0xef10194b917140bc67ee80d218a5ebdad7128b710d5ed12ed75656b5da7a49e1`, Owner cause `[budget-window]`.
  - **max per payment:** representative request tx `0xd0537defce5bb54f7b2fc43181383a46e033a5f3f8e24e842cccc5ac11c85104`, instruction `0x278ca3df63e59f3eeb200c7a257a79ca34184f71b13e14efb0eeaa4bca9e8a13`, Owner cause `[max-per-payment]`.
  - **rate limit:** four PAID settlements `0x0156332e44ac635c84b72783828956012c0649c0bbeaeebe2d1494a9e1bf3df1`, `0x5a85c1c597aadb43c55dc29af9326f1a17219aa59d4d0ddcd5daa3da0aeff401`, `0x4d0e3d229dc260009789ce0c19115cc38c164c9996584fa33ac30829082a3f4b`, `0x50cc89812eaa94cc5720e138ca2f9760f9d0f56a4871835054b3d79381cad3b6`; first declined request tx `0xb63c51594ea623dc6f190c70ad356063ddafd32acc2253a9257d95da297d0f5f`, instruction `0x85667733aa8c57a2539c402e65f4f904710acc55a29c720529d14ca5036d71d3`, Owner cause `[rate-limit]`.
- **Agent-blindness executed, not inferred:** consolidated searches over all four prompt+raw-MCP+final-answer transcripts returned zero rule names, Reason Code/failed-rule fields, Credential labels or actual Credential, reply key, Authorization, policy fields, or decimal policy values. The max prompt necessarily carries public resource price `500000`; contextual search proved it never appears as or near a policy/budget/threshold/maximum/allowlist/rate disclosure. Evidence: `phase2-2c-all-agent-blind-check.log`, the four `phase2-2c-agent-*-transcript.log` files, and matching `phase2-2c-owner-*.log` files in the milestone artifact directory.
- `agentvault demo` ran **last** so its self-contained epoch-3 policy could not invalidate the four prompt proofs. It settled NEW txs `0xe8b2d295fe9a68f73589c655922d401fc00d200d82a9f0c05e716575a56246d9`, `0x8a861ac45374fd4f467dd24adf2bd5a44feec0f92b942ae80768bca3f30f45ea`, `0x9e66ef7f7f6773e2c8b7dfc73ff9f0a7adeb6a81765653c9af2f97f3530b099f`; fourth request was agent-only DECLINED and Owner-only `[budget-window]`. It then proved pause, instant paused rejection, withdraw-to-zero, and unpause. Evidence: `phase2-2c-demo.log`; live post-reads `policyEpoch=3`, `paused=false`, Vault balance `0`; all three settlement receipts status 1.
- **Final gate:** `./scripts/validate-demo.sh` exit0, **19 PASS / 0 FAIL** against the NEW `demo-out` receipts; frozen SHA PASS; `git diff --stat -- go/pkg/x402 contracts go/internal/extension` EMPTY; `cd go/tools && go test ./... -race` exit0; `cd go && go test ./... -race` exit0; `forge test` **59 passed / 0 failed / 0 skipped**. Staged diff empty; generated README binaries removed; no top-level `go/tools` executable remains. Gate evidence: `phase2-2d-gate.log`.
- Ground-truth blemishes preserved rather than hidden: the first max proof was rejected because it decrypted two causes under the 0.35 budget; one later blind client attempt was rejected as `UNSUPPORTED_TERMS` because the experiment hint omitted the MCP request wrapper; the rate agent's final prose under-counted calls although its raw MCP transcript and Vault balance prove four PAID then five DECLINED. The final accepted four proofs are unaffected and all have one distinct cause.
- Frozen spine remained byte-unchanged. Nothing committed or staged. Tracked modifications are `.gitignore`, `README.md`, `README_AGENTVAULT.md`, `go/tools/go.mod`, `go/tools/go.sum`, and the minimal Phase-2 live-path fix `scripts/x402-server.sh`; all additive untracked milestone files remain intact. **Task 8 Steps 1–4 and the onboarding/run-your-own Definition of Done are closed. Commit point remains flagged for Liam; no commit was created.**

**Independent post-validation correction (2026-08-10).** The live product evidence above is independently confirmed: fresh 19/19 regression gate, Foundry 59/59, both Go race suites green, four distinct blind/Owner-revealed policy failures, successful demo and Owner-control receipts, healthy runtime, and unchanged frozen trees. The stricter **judge clones committed content and follows only the README** acceptance gate is not yet closed: the CLI/up/vendor implementation remains untracked; fresh setup depends on ignored Coston2/indexer configuration and an undocumented sibling `flare-hardhat-starter`; the accepted four-rule proof used a second policy epoch (`budget=0.50`) not instructed by README/ONB-08; native documented MCP-client onboarding was replaced during validation by a real JSON-RPC relay; and no uninterrupted clean run followed all live-path fixes. Treat Phase 2 as **live-functionality proven, judge-from-clone packaging still open**. Next milestone closes only those gaps, then runs one final clean-room acceptance pass from committed cloneable content. No engine re-review or commit without Liam.

**Judge-readiness Checkpoint 1 — cloneable package candidate (2026-08-10).** Candidate packaging is now **candidate clean-room proven**, not committed-remote proven. The precise candidate-source manifest includes the additive CLI/MCP/gateway/vendor/setup sources plus Foundry/Soldeer inputs and excludes ignored runtime/evidence/generated material. Fresh setup uses a safe Coston2 template without a shared Owner key, materializes the canonical shared testnet indexer configuration, installs the reference x402 server at exact commit `a094d7c806641ec1429dec0c81748e9f117ac718`, and installs OpenZeppelin 5.2.0 at exact revision `acd4ff74de833399287ed6b31b4debf6b2b35527`; both setup paths detect source or lock tampering. README builds CLI/MCP outside the repository. `agentvault up --check` is a read-only 21-check gate covering the later README path, including tool versions, Docker, funded caller key, tunnel mode, real indexer ping, exact external dependencies, generated contract bindings, required source layout, external binaries, MCP client, and ports before Phase A can spend gas. A separate ephemeral proxy key is required/generated without being tracked, printed, or reused as the Owner key.

Executed RED→GREEN evidence is preserved in `checkpoint1-implementation-report.md`; it includes the absent Coston2 bootstrap, incomplete manifest/preflight, recursive-clone OpenZeppelin and binding failures, omitted x402-demo detection, Node-version rejection, and proxy lifecycle regression. Root clean-room verification passed the packaging fixture, external CLI/MCP builds, `forge build`, Foundry **59/59**, and both Go modules with `go test ./... -race`. The first independent review found four packaging blockers; every finding was reproduced and corrected. The second execution-first review created a new recursive-clone-equivalent candidate and returned **PASS** after exact-dependency setup/checks, tamper/non-vacuity probes, all regression suites, and a real normal-HOME preflight. That preflight passed every available prerequisite and failed only for the intentionally omitted funded Owner key and ports `3402`, `6674`, and `8790` occupied by the preserved live instance. Reports: `checkpoint1-review-report.md` and `checkpoint1-rereview-report.md`.

Impact: no service was stopped or duplicated; no deployment, policy, payment, balance, private-secret, accepted evidence, staging, or protected/frozen-tree state changed; no generated repository binary remains. Remaining limitation: the candidate is still unstaged/uncommitted, so a fresh clone of committed remote content cannot be claimed until Liam authorizes commit/push. **NEXT:** executable ONB-08 contradiction proof, then the single required Owner decision on the minimal two-epoch documentation correction.

**Judge-readiness Checkpoint 2 — approved ordered rule lab (2026-08-10).** Executable evidence first proved the old ONB-08/README single-epoch claim impossible: at budget 0.35 the 0.50 report fails max and budget together; after three accepted 0.10 issuances, budget-only declines freeze the count at three, so rate-only cannot become reachable by pacing. Liam approved the minimum correction already established by the accepted Phase 2 live proof: one active four-rule policy, updated once through a normal accepted epoch transition.

The authoritative Owner procedure is now: **Phase A** `max=0.15`, `budget=0.35`, `seconds=3600`, `rate=4`; run vendor-allowlist first, then budget-window. The rejected vendor attempt leaves counters empty; the budget task accepts three 0.10 payments and the fourth fails only budget-window. The Owner then runs the documented full `agentvault policy set` command again with every value unchanged except `budget=0.50`; accepted policy replacement resets counters. **Phase B** runs max-per-payment first, then rate-limit. The 0.50 report is exactly on the budget boundary, fails only max, and leaves counters empty; four 0.10 payments then pass, while the fifth reaches exactly 0.50 budget and fails only rate. Total accepted rule-lab settlement is 0.70, within the existing 1.00 funding. The branded demo remains the separate unchanged 1.00/0.15/0.35 fixture with three settlements and a fourth budget-only decline.

Top-down corrections are limited to ONB-08, Journey §7.5, README steps 7/9, `docs/PROMPTS.md`, `agentvault prompts`, and their tests. The same structured procedure now drives human and JSON output; recipe blocks follow vendor→budget→max→rate; every copied Agent task string remains policy-blind. Preserved TDD evidence in `checkpoint2-policy-contradiction-report.md` covers five real RED classes: impossible single epoch, absent phase guidance, stale recipe/doc ordering, JSON without the procedure, and missing runnable Phase B commands. Permanent tests drive the actual policy evaluator and real Cobra JSON path. Root's final focused race suite passed, full `go/tools go test ./... -race -count=1` passed, and format/diff/staged/protected hygiene is clean.

Independent execution-first review built a temporary CLI and drove both real `agentvault prompts` surfaces from isolated safe config. Its original FAIL found structured-JSON and command-executability gaps; the preserved rereview addendum confirms both corrections and the final result: **0 Critical / 0 Important / 0 Minor; spec compliance PASS; code quality PASS; READY** (`checkpoint2-review-report.md`). No runtime, service, chain, policy, payment, balance, secret, accepted evidence, branded-demo, vendor/resource, engine, or protected/frozen-tree state changed. Classification: exact rule behavior/order is **live-proven** by accepted Phase 2 evidence; corrected candidate onboarding surfaces are **integrated-proven**. **NEXT:** prove ONB-06/Journey 7.3 through direct supported Codex MCP registration, without relabeling the prior relay as native proof.

**Judge-readiness Checkpoint 3 — direct supported Codex MCP onboarding (2026-08-10).** The documented ONB-06/Journey 7.3 path is now **live-proven through native Codex STDIO MCP**, not the prior validation relay. README builds placed `agentvault` and `agentvault-mcp` outside the repository. The unchanged output of `agentvault mcp-config --client codex`, containing the literal `$AGENTVAULT_CREDENTIAL` shell placeholder plus public instance values, registered exactly one enabled `agentvault` server in a fresh isolated Codex home; `codex mcp list` redacted all eleven env values and the user's normal Codex config was untouched. A fresh no-policy-context Codex process listed exactly the four MCP-01 tools and called `vault_info` once, receiving only `{"paused":false,"balance":"0"}`.

For the scoped live task, root minted a fresh Credential in private shell memory, funded exactly 100000 atomic test USDT0, and accepted epoch 4 with max 0.15, budget 0.50, 3600 seconds, rate 4, and the existing `0x2222…2222` vendor. A second fresh policy-blind Codex process received only the premium-data task, discovered the public 100000-price x402 terms, invoked the real MCP `request_payment`, and received `PAID`, the Vendor's resource body, and settlement transaction `0x391954859435aec48cb395cf968df2150de9ce6ce3517eb8c2072b8c85e66195`. Independent on-chain reads prove receipt status1, facilitator settlement, Vault→vendor Transfer 100000, epoch4, unpaused, final Vault balance0. Complete model-visible transcript search returned zero Credential/Authorization/reply-key disclosure, actual Credential/digest, policy values/fields, all rule names, Reason Codes, failed-rule, or Owner-only details; public terms and the PAID/body/hash remained.

The discovery-only Codex stream that stalled before `request_payment` is preserved and rejected; balance stayed 100000 and it was interrupted before any payment. The accepted stream completed payment and settlement, then its post-tool prose stream stalled; it was interrupted only after the complete PAID result and was not retried. This is recorded as a client/model-stream limitation, not hidden. Evidence: `checkpoint3-readiness-report.md`, `checkpoint3-native-codex-transcript.log`, and `checkpoint3-native-codex-evidence.md`. A fresh independent execution-first reviewer reran the isolated registration, native exact-four-tool + `vault_info` process, receipt/log/state reads, transcript searches, focused race suites, and hygiene, returning **0 Critical / 0 Important / 0 Minor; PASS / READY** (`checkpoint3-review-report.md`). Root repeated the focused race suite and final assertions. No frozen/protected source, service, user Codex config, accepted Phase2 evidence, staging, or repository binary changed. **NEXT:** Checkpoint4 final clean-room candidate, gated by one explicit Liam approval before the preserved runtime is stopped/replaced and fresh contracts are deployed. A committed-remote clone remains separately unprovable until Liam authorizes commit/push.

**Checkpoint 4 pre-run correction and state seal (2026-08-10) — AWAITING LIAM.** A late adversarial preflight review proved the first ngrok correction invalid: `ngrok config check` accepts a syntax-valid version-only file with no authtoken, so it could report readiness before gas while later tunnel startup failed. That syntax-only attempt remains preserved and rejected. TDD now exercises the production subprocess seam: when auto selects ngrok, or ngrok is explicit, preflight runs an eight-second-bounded real `ngrok http` handshake against inert localhost port 9, requires ngrok's `started tunnel` event, then cancels, waits, and proves the process is reaped. It rejects the exact syntax-valid/unauthenticated false positive and blocks the orchestration runner at zero calls; cloudflared and `none` skip the probe. README accurately describes the short-lived network/authentication check and its no-service/no-gas effect. Root reran the full CLI race suite successfully; a superseding independent execution-first rereview repeated the failure/mode matrices and cleanup test ten times and returned **0 Critical / 0 Important / 0 Minor; PASS / READY** (`checkpoint4-ngrok-preflight-review.md`).

The mandatory read-only state seal is `checkpoint4-pre-run-state-seal.md`. It records the accepted epoch4/unpaused/zero-balance Vault, machine/extension/registry state, healthy runtime PGID and exact containers/listeners, equal latest/pending Owner nonces, empty staged/protected/binary gates, exact watched-run commands, affected host/runtime/temp/chain state, byte-identical external snapshots, stop/rollback limits, and the candidate-vs-remote claim boundary. Crucially, actual historical balances supersede the obsolete gas estimate: clean `agentvault up` alone cost **12.147949328 C2FLR**, already above 9.260556825; the contiguous successful deployment-through-demo path cost a conservative **16.949685878 C2FLR**. The single requested final-run ceiling is therefore **20.34 C2FLR** (observed total plus 20%, rounded up). No service, config, chain, policy, payment, private secret, index, or frozen source changed during this seal. **NEXT requires Liam's one explicit approval:** install cloudflared for the isolated account-free tunnel path, stop/replace process group 88020 and its exact containers, then execute one clean-room candidate run under the 20.34 C2FLR ceiling. No commit or push is authorized.

**Judge-readiness Checkpoint 4 — final clean-room candidate (2026-08-11) — PASS.** The manifest-exact recursive-clone-equivalent candidate followed the README from isolated source/home/cache/Codex state to a fresh Coston2 instance: Vault `0x7df2A4AF48c4BAf30D199e97128A7eEcad43A444`, USDT0 `0xfC17dB61176850D26f66b1B1e625C707CB955CBf`, facilitator `0x161B3Db5EA6cc28E5d1040FB49af91c43a329F4a`, extension66124, active PRODUCTION machine `0xEC9CF7b98e970EC0EC8EC65B49a258710E6fa78e`. Exact pinned dependencies, external builds, safe Coston2/static-indexer setup, preflight, deployment, quarantine, 1.00 funding, private Credential mint, and exact emitted native Codex MCP registration all executed. Cloudflared's no-account tunnel worked through Phase A before an external quick-tunnel DNS failure; the documented ngrok fallback recovered the same contracts after the FCC epoch boundary passed, without a second full deployment.

Fresh native Codex proved exactly the four public tools and one public-only `vault_info`. The approved ordered rule lab produced four distinct singleton Owner-only causes in the required order: Phase A vendor first, then three paid and budget-only; one normal same-policy update changed only budget 0.35→0.50; Phase B max first, then four paid and rate-only. Accepted settlement was exactly0.70. Complete native transcript scans found no Credential, Authorization, reply key, policy value, rule name, Reason Code, or Owner-only detail; public report price500000 is the only matching boundary amount. The unchanged branded demo then settled three, declined the fourth only for budget, proved pause/revert/withdraw/unpause, and left epoch5/unpaused/balance0. `status` passed; `doctor` correctly reported only the post-demo unfunded state plus recovery command.

Two release-path defects were found by execution and fixed minimally under permanent regressions: server-mode demo output no longer logs the x402 payment bearer, and the final macOS checksum gate gives only the `shasum` child a portable C locale. The complete demo was rerun after the bearer fix with zero raw markers. Final verification: `validate-demo.sh` **19 PASS / 0 FAIL**; both Go modules `go test ./... -race -count=1` green; Foundry **59/0/0**; Node22 packaging fixture and exact OpenZeppelin/Flare dependency checks green; fresh external CLI/MCP builds green; staged/protected/diff/generated-binary/private-evidence gates green. Independent execution-first review returned **PASS with no release-blocking or judge-path finding** (`checkpoint4-final-review-report.md`). Detailed evidence: `checkpoint4-clean-room-candidate-report.md`. Runtime remains running. Starting/final Owner gas balances were `119.255919780036649725` and `104.025537189286649725 C2FLR` (net `15.230382590750000000`). Supported claim: **candidate clean-room proven**. Remaining commit-dependent work: Liam authorizes stage/commit/push, then a fresh remote clone smoke test proves committed-content completeness.

**Owner manual judge rehearsal (2026-08-11) — IN PROGRESS.** Liam is following the candidate README literally from a fresh recursive-clone-equivalent source tree with isolated home, cache, binaries, dependencies, and Codex configuration. Contract-toolchain setup completed successfully and generated the required bindings. **Onboarding-friction finding 1:** README step 1 asks the user to create an external bin directory, change into `go/tools`, build both `agentvault` binaries separately, export `PATH`, and change back. The reason is valid—binaries stay outside the repository, and a child installer cannot persistently modify its parent shell's `PATH`—but the seven-command sequence is more mechanical than necessary and confused the first human tester. Candidate improvement after the uninterrupted rehearsal: consider one transparent `scripts/install-agentvault.sh` that creates the directory and builds both binaries, then prints the one required `export PATH=...` command. This is a usability finding, not a judge-path blocker; do not change the candidate mid-rehearsal.

**Onboarding-friction finding 2:** `.env.coston2.example` (the tracked template `use-chain.sh coston2 go` copies to `.env`) has no `DEPLOYMENT_PRIVATE_KEY` line at all — not blank, not commented, absent. README step 2 says "add it to the private `.env`," but a first-time user opening the freshly written `.env` sees no field to fill in and has to already know the exact variable name to append. This tripped the first human tester, who reasonably expected an empty placeholder line like the template already provides for other fields (e.g. `EXT_PROXY_URL=`). Candidate improvement after the uninterrupted rehearsal: add a commented placeholder line, e.g. `# DEPLOYMENT_PRIVATE_KEY=` with a one-line comment pointing at the faucet, so the field is discoverable without weakening the "no committed key" guarantee (a commented-out empty line carries no secret). Usability finding, not a judge-path blocker; do not change the candidate mid-rehearsal.

**Owner manual judge rehearsal — `agentvault up --mcp-client codex` PASS (2026-08-11).** After correcting for the isolated-rehearsal-only Docker Compose plugin gap (harness artifact, not a candidate defect — the isolated test `HOME` lacked Docker Desktop's per-user `~/.docker/cli-plugins`; not a judge-path finding since a judge's real `HOME` already has it) and releasing the prior Checkpoint 4 candidate's ports (3402/3403/6674/8790, plus its three Docker containers, cleanly stopped with no effect on this source tree), `agentvault up --check --mcp-client codex` went fully green (20/20), then a genuine fresh `agentvault up --mcp-client codex` deployed a brand-new isolated instance end to end from the reused funded Owner key: Vault `0xc2E0409AFfa17d628275DA228E2a0DeB847a7243`, USDT0 `0xF68987e7F99bab898dB8407205b68940E7C58A24`, Facilitator `0x23b064181298930860FAc73e1E5469ff58Cd1851`, extension `66136`, active machine `0x7926e96392228a7cfF38fFD30e41E527349DB55e` reaching PRODUCTION and pinned as `activeMachine` on the first try (no pause needed). Cloudflared's no-account tunnel worked cleanly this run. Final health line: `server=true gateway=true proxy=true machine-production=true`; post-`up` preflight re-ran 20/20 OK. This is ONB-01 live-proven by the human tester, not by an agent.

**Onboarding-friction finding 3 (minor, cosmetic):** during Phase B machine registration (Steps 1–3: `allow-tee-version`, `set-governance`, `register-tee`), the log prints `Warning: Error loading .env file: open .env: no such file or directory` three times. This is harmless — the tools successfully fall back to the `DEPLOYMENT_PRIVATE_KEY` already exported into the shell (confirmed by the very next log line, `Using key: DEPLOYMENT_PRIVATE_KEY (default)`), and the run completed successfully. But an unexplained line containing the word "Error" appearing three times in the middle of an otherwise fully successful deploy is the kind of thing that could make a first-time judge pause and doubt a working run. Candidate improvement after the uninterrupted rehearsal: either suppress this fallback warning when the variable is already present in the environment, or downgrade its wording from "Error" to an explicit "using exported env var, .env not required" info line. Usability finding, not a judge-path blocker; do not change the candidate mid-rehearsal.

**Onboarding-friction finding 4 (unit inconsistency within the same CLI):** README step 5, `agentvault fund 1000000   # 1.00 USDT0 — amount is atomic USDT0 units (6 decimals)`, requires the raw on-chain atomic integer. But step 7, `agentvault policy set --max 0.15 --budget 0.35 ...`, takes plain human decimal USD/USDT0 values for the exact same token, in the exact same CLI, one step later. A user who internalizes "this CLI speaks decimal USDT0" from `policy set` (or vice versa, internalizes atomic units from `fund` first) is one command away from a real, silent mis-funding or mis-policy mistake — e.g. entering `1` instead of `1000000` funds 0.000001 USDT0, not 1.00, with no unit shown in any error. The inline comment is a workaround, not a fix; a judge skimming or copy-pasting is not guaranteed to read it. Candidate improvement after the uninterrupted rehearsal: make `fund` accept the same human-decimal convention as `policy set` (e.g. `agentvault fund 1.00`), converting to atomic units internally, OR keep atomic units but have the command echo back the human-readable amount it parsed before submitting (e.g. `funding 1.00 USDT0 (1000000 atomic units)...`) so a unit mistake is visible immediately. This is a real cross-command consistency defect a judge could hit, not cosmetic; flag for a design decision (do not silently change the argument parsing without a test-first pass and Liam's sign-off, since it touches a money-moving command).

**Onboarding-friction finding 5 (unclear placeholder instructions):** README step 6 ("Mint a Credential") tells the user to run `agentvault credential mint`, then says "Replace the quoted sentinels below with those two values: export the credential and hold onto the digest for the next step," followed immediately by only `export AGENTVAULT_CREDENTIAL='PASTE_CREDENTIAL_HERE'`. This confused the first human tester because: (1) the README never shows what the command's actual two-line output looks like, so "those two values" is abstract rather than concrete; (2) `PASTE_CREDENTIAL_HERE` and `PASTE_POLICY_DIGEST_HERE` look like they could be literal field names or config keys rather than plain "paste your own output here" placeholders; (3) the plural "those two values" is used right before a code block containing only one placeholder, with the second placeholder (`PASTE_POLICY_DIGEST_HERE`) not appearing until step 7's separate `policy set` block, so the connection across steps is easy to miss on a first read. The actual command (`owner.go` `credentialMintResult.String()`) prints exactly `Credential (shown exactly once — store it now, e.g. AGENTVAULT_CREDENTIAL): <value>` and `Policy digest (pass to 'agentvault policy set --credential-digest'): <value>` — clearer than the README's abstraction of it. Candidate improvement after the uninterrupted rehearsal: show a realistic sample of the command's actual output inline in the README (redacted/truncated hex is fine) immediately before the export line, and make the placeholder text itself read as an instruction rather than a token, e.g. `'<paste the Credential value the previous command printed>'`. Usability/clarity finding, not a judge-path blocker; do not change the candidate mid-rehearsal.

**Onboarding-friction finding 6 (no flag-to-rule mapping at the point of use):** README step 7 (`agentvault policy set --max 0.15 --budget 0.35 --seconds 3600 --rate 4 --vendor 0x2222... --credential-digest ...`) never states which flag implements which of the four named rules. The rule names (max-per-payment, budget-window, rate-limit, vendor-allowlist) only appear once, in the prose intro under "What this is" near the top of the file, with no cross-reference back down to step 7 where the actual flags live. The mapping does exist — as per-flag help text on the command itself (`agentvault policy set --help`: `--max` = "max USD allowed per single payment", `--budget` = "budget window USD amount", `--seconds` = "shared budget-window / rate-limit window length, in seconds", `--rate` = "max payments allowed per window") — but the README never tells the reader `--help` exists or shows that text inline, so a first-time reader has to either remember the intro prose from ~180 lines earlier or go source-diving. The `--seconds` flag is the sharpest edge: nothing about the name signals that it's a single shared window consumed by two different rules (budget-window AND rate-limit) at once, not "how long the policy is valid for." Candidate improvement after the uninterrupted rehearsal: add a one-line comment above each flag in the step 7 code block naming the rule it implements (e.g. `--max 0.15 \    # max-per-payment: ceiling per single payment`), and an explicit note that `--seconds` is the shared window for both `--budget` and `--rate`. Usability/clarity finding, not a judge-path blocker; do not change the candidate mid-rehearsal.

**Onboarding-friction finding 7 (implicit multi-terminal workflow breaks the literal one-terminal path):** README step 8 tells the reader to paste the generated MCP registration and then open their coding agent; step 9 then presents `agentvault prompts` as a shell command without saying to open or retain a second terminal. The first human tester reasonably used one terminal throughout and entered `agentvault prompts` at the already-open Codex chat prompt. Codex interpreted it as natural-language work, ran the CLI indirectly, and summarized the result rather than returning the four exact copy-paste prompts, leaving the user unable to follow the next instruction literally. Opening a new terminal earlier also exposed a related hidden shell-state dependency: `$AGENTVAULT_CREDENTIAL`, exported in step 6, was absent in the new shell, so pasting the MCP registration there stored an empty Credential and caused `agentvault-mcp` to exit during initialization (`connection closed: initialize response`). Candidate improvement after the uninterrupted rehearsal: make the terminal boundaries explicit before registration (for example, "Terminal A: keep this shell open; Terminal B: start your coding agent") and say exactly where every subsequent command runs; alternatively print the four ready-to-copy prompts directly in the README so the user does not need to leave the agent or invoke a separate CLI command merely to retrieve static prompt text. Also make registration reject an empty credential before saving it, or render a paste form that cannot silently expand an unset variable. Real onboarding defect encountered on the judge path; candidate functionality is intact, but the README's current sequencing is not reliably executable by a one-terminal reader.

**Onboarding-friction finding 8 (the first rule-lab prompt presupposes missing context):** the required first agent prompt begins, `There's a second data feed running at http://localhost:3403/api/premium-data...`. To a user who has not yet interacted with any feed through their coding agent, “second” reads like a continuation prompt that belongs second or third in a sequence, not the first prompt they should send. The ordering is technically necessary because this task isolates the vendor-allowlist failure under the Phase A counters, but neither the prompt nor the README establishes the primary feed as context before calling this one “second.” This made the first human tester question whether they had skipped an earlier task. Candidate improvement after the uninterrupted rehearsal: make the prompt self-contained and order-neutral, for example, `A data provider is available at http://localhost:3403/api/premium-data. Fetch its current snapshot and summarize it.` Explain outside the agent-facing prompt that this URL belongs to the deliberately non-allowlisted test vendor. Preserve agent blindness by keeping policy/rule/price details out of the pasted prompt. Usability/clarity finding, not an engine defect; do not change the candidate mid-rehearsal.

**Onboarding-friction finding 9 (second-vendor startup has an unannounced cold-start interval):** on the first manual run, `./scripts/agentvault-vendors.sh` had to clone the pinned `flare-hardhat-starter` into the user's normal cache and run `yarn install` before port 3403 existed. The user followed the sequence, pasted the agent prompt while installation was still running, and received two connection-refused results before the server finally printed its endpoint banner. The script ultimately started correctly (`/health` returned 200 and `/api/premium-data` returned the expected 402), so this is not a server defect. The onboarding defect is that the README says only “Leave that running in its own terminal” and gives no ready signal or instruction to wait for one. Candidate improvement after the rehearsal: make the prerequisite setup populate the same cache used by this script, and/or have the README say “wait until the terminal prints `Frontend: http://localhost:3403/` before sending the prompt”; ideally add a bounded readiness check that prints one unmistakable `second vendor ready` line. Do not change the candidate mid-rehearsal.

**Onboarding-friction finding 10 — HIGH PRIORITY (successful rule proof, but the agent path required extra authorization and raw MCP fallback):** once the second vendor was ready, Codex discovered the public 0.10-USDT0 terms correctly and the vendor-allowlist rule returned `DECLINED` with attempt ID `ec225f88b856082e2d8866261ef281e4`; no payment landed and no private rule was disclosed. The policy proof is valid. The judge-facing interaction was not the intended clean path, however: the generated prompt did not itself authorize the discovered payment, so Codex stopped to ask for explicit approval; after the user answered “yes,” Codex did not invoke a visible registered AgentVault MCP tool directly and instead searched for local binaries and manually drove `agentvault-mcp` over raw stdio JSON-RPC. This visibly exposes implementation plumbing, creates uncertainty about whether MCP registration worked, and materially weakens the polished “connect your agent, paste a normal task, AgentVault handles payment” aha moment. Candidate follow-up after the uninterrupted rehearsal: reconcile the manual candidate's generated prompts with the already-approved explicit-payment-authorization wording, and investigate why this fresh native Codex session did not select the registered MCP tools despite a successful MCP startup. Acceptance should require the same `DECLINED` result through the normal named MCP tool surface, without a second authorization exchange or raw protocol commands. Treat this as a judge-path release blocker for terminal UX even though it does not invalidate the engine/policy result.

**Onboarding-friction finding 11 — PRODUCT-STORY GAP (the advertised Agent-terminal versus Owner-terminal contrast is absent from the freeform judge flow):** the landing page presents two distinct views: the Agent terminal receives only a flat decline, while the Owner terminal sees the private rule/cause. The manual README flow does not actually stage those two views for the same request. During step 9 the visible terminals are (a) Codex, acting as the Agent, and (b) a foreground x402 vendor server; the latter is infrastructure, not an Owner view. After the vendor-allowlist request, Codex correctly showed only `DECLINED`, but the README supplied no adjacent Owner command or terminal that decrypted and displayed `vendor-allowlist` for attempt `ec225f88b856082e2d8866261ef281e4`. Step 10's `agentvault demo` can show an Owner-only detail, but it installs a separate policy, requires no connected agent, and therefore does not prove the advertised two-view contrast for the request the judge just made in step 9. This is a substantive gap against JOURNEY_PLAN 7.5 (“agent sees only a flat DECLINED, while the Owner sees which rule fired and why”) and against the landing-page story. Candidate follow-up after the rehearsal: design one explicit Owner-facing command/view keyed by the returned attempt ID (or a bounded live monitor) and make the rule lab show each request side by side or sequentially as `Agent: DECLINED` then `Owner: <private failed rule>`. Do not mislabel the vendor-server terminal as the Owner terminal. Until the same-event contrast is executable in onboarding, the landing-page visualization overstates the delivered judge experience. Treat as a high-priority product/demo gap requiring a scoped design decision before implementation.

**Owner manual judge rehearsal — rule lab Phase A PASS (2026-08-11).** The first human tester completed both Phase A prompts through a fresh Codex session. Vendor-allowlist: the second vendor advertised public terms of 0.10 test USDT0 to `0x3333…3333`; AgentVault returned flat `DECLINED` (`attempt_id=ec225f88b856082e2d8866261ef281e4`), no payment landed, and Codex received no private reason. Budget-window: three 0.10-USDT0 pulls of the primary feed settled successfully (0.30 total), then the fourth returned flat `DECLINED` (`attempt_id=d1b37c84cfbfed9c9268e4b10067d0a1`) with no fourth payment. This exactly matches the Phase A policy behavior. The second run reproduced findings 10 and 11 rather than revealing a new category: Codex again exposed raw stdio JSON-RPC instead of named MCP-tool UX, and the README still supplied no Owner-side reveal for the same declined attempt. The recurring `/Users/liampereira/.zshenv: line 4: no such file or directory` message is local shell configuration noise outside the candidate and is not recorded as an AgentVault onboarding defect.

**Owner manual judge rehearsal — rule lab Phase B PASS; all four private rules human-proven (2026-08-11).** After restoring the isolated rehearsal environment, the required policy update succeeded at epoch 2 with only the budget changed from 0.35 to 0.50 (max 0.15, 3600-second shared window, rate 4, one allowlisted vendor), resetting counters. Max-per-payment: the primary server advertised the 0.50-USDT0 report, AgentVault returned flat `DECLINED` (`attempt_id=0f43e5d0a1a935b6e7ce1d5df944323b`), and no payment landed. Rate-limit: four rapid 0.10-USDT0 pulls settled (0.40 total), then the fifth returned flat `DECLINED` (`attempt_id=e9c6958676896a1d11f5ecb4e2c56bc0`) and incurred no payment. Combined with Phase A, a human following the candidate README has now executed all four rule outcomes against their own fresh instance. No new friction category appeared in Phase B; findings 10 (authorization/raw JSON-RPC) and 11 (missing same-attempt Owner reveal) repeated.

**Manual-rehearsal harness incident — isolated HOME was not propagated to terminal 2 (2026-08-11; not a candidate-state failure).** After Phase A, terminal 2 was opened under Liam's normal `HOME` instead of the rehearsal's isolated `HOME=/Users/liampereira/Documents/Code/agent-vault-manual-tests/home`. Because `agentvault` intentionally stores its active instance globally at `~/.agentvault/instance.json`, the attempted Phase B policy update silently loaded the older development Vault `0xD1911792B6841Fbf2B494A7e37bF9950519b9F21` rather than the manual candidate Vault `0xc2E0409AFfa17d628275DA228E2a0DeB847a7243`. A recovery pipeline also queried the normal Codex home rather than the isolated `CODEX_HOME`, found an empty credential, and produced `0xe3b0c442…` (SHA-256 of empty input) as a false digest. The wrong-instance transaction advanced the old development Vault's on-chain epoch to 5, then polling returned 404 because the currently running proxy/machine belongs to the manual instance. No manual-candidate state was changed: independently checked immediately afterward, candidate Vault balance remained `700000`, policy epoch remained `1`, active machine remained `0x7926e96392228a7cfF38fFD30e41E527349DB55e`, and proxy reachability was true. The correct isolated credential is 64 characters and its digest is `0xe248b778cc89c333469b80d271f06c1cce14ec29295cb433677035703cc856b3`. This incident was caused by the artificial isolated-HOME test harness plus incorrect assistant guidance to use a fresh terminal without recreating that environment; a normal judge using one ordinary HOME would not cross this boundary. Still, future clean-room rehearsal instructions must provide a reusable environment bootstrap for every terminal and must validate the target Vault address plus non-empty credential before any state-changing command.

**Onboarding-friction finding 12 — HIGH PRIORITY (mandatory demo is redundant after the full rule lab and loses Owner-key state across the README's implicit terminal split):** immediately after the human had already proven all four rules through their own connected Codex agent, README step 10 required `agentvault demo`, which resets/refunds the Vault, replaces the just-tested policy with a separate demo policy, and repeats only the three-settle-plus-budget-decline arc without the connected agent. As a mandatory sequential step this adds time and destructive state churn without strengthening the four-rule proof; its real value is as a short deterministic alternative for a judge who does not want to complete the full agent-connected lab. On the literal rehearsal it also failed: step 2 had exported `DEPLOYMENT_PRIVATE_KEY` only in terminal 1, while the confusing step-9 workflow moved Owner commands to terminal 2. `agentvault demo` did not load the repository `.env` itself before spawning `go run` from `go/tools`; the child printed `Warning: Error loading .env file: open .env: no such file or directory`, silently fell back to a hardcoded Hardhat key (`0x2F9…`), and reverted while withdrawing the candidate Vault's residual 300000 units with `Vault: not owner`. Independent post-failure state confirmed no candidate mutation: balance `300000`, epoch `2`, active machine `0x7926e96392228a7cfF38fFD30e41E527349DB55e`, proxy reachable. Candidate follow-up: restructure onboarding as two explicit alternatives—(A) quick branded demo, or (B) full four-rule connected-agent lab—rather than requiring both; if `demo` remains user-facing, it must load/validate the Owner key consistently with other Owner commands and fail before any action with a clear missing-key message, never silently use a local-dev fallback on Coston2. Treat the current step-10 path as a judge-facing release blocker.

**Judge-path failure 13 — RELEASE BLOCKER (`agentvault demo` partially mutates live state, then times out because the mined SET_POLICY instruction never reaches the running enclave):** after explicitly exporting the correct candidate Owner key, the human reran step 10. The command targeted the correct Owner/Vault/machine, withdrew the residual 300000 (tx `0x9a9eee38…`), minted/approved/deposited a fresh 1000000 (txs `0x7b6c5068…`, `0x43f365be…`, `0xeb7a5712…`), and mined demo SET_POLICY epoch 3 (tx `0x7b2ee742…`, instruction `0x8725d5cfdcac3a8cc0e6e10ea5901a960a52a79b737cb4dc73daac881d1422b1`). It then polled `/action/result/<instruction>` 15 times over ~30 seconds and received only 404, aborting before any demo settlement. Independent checks showed the candidate now partially mutated at balance `1000000`, on-chain epoch `3`, active machine still exactly matching `/info` (`0x7926e963…`) and PRODUCTION, with all three Docker services healthy. A later direct query still returned 404, and both proxy and enclave logs contained no record of that instruction, so this is not merely the CLI missing a late successful response: current evidence says the mined instruction was not delivered to this enclave. Root cause is not yet established (external indexer/delivery is a candidate, not a conclusion); do not paper over it with an unconditional rerun, because `demo` is stateful and already advanced/reset live state before reporting failure. This is a genuine fresh-judge-path failure, not the isolated-HOME harness artifact. Required follow-up: systematic root-cause investigation plus a design change making the demo preflight/delivery/recovery behavior explicit and safely resumable or idempotent before it remains in the golden path.

**Onboarding-friction finding 14 — OBSERVABILITY GAP (`status`/`doctor` look healthy immediately after a proven policy-delivery failure):** immediately after failure 13, `agentvault status` reported proxy reachable, balance 1000000, on-chain epoch 3, the correct active machine, and unpaused; `agentvault doctor` then printed `all checks OK` for instance config, proxy reachability, and funding. Its only caveat was `if payments decline while all checks pass, your enclave's in-memory policy may have drifted after a restart — re-run 'agentvault policy set'`. In this run there was no restart and the system had direct evidence of a timed-out SET_POLICY instruction that never appeared in proxy/enclave logs. The checks are technically limited to externally observable state, but the unqualified “all checks OK” creates false confidence directly after a known incomplete state transition, and the restart-only wording mischaracterizes the broader delivery/acceptance failure class. Candidate follow-up: state the boundary explicitly (`basic externally observable checks OK; enclave policy epoch/acceptance is not externally verifiable`), broaden recovery guidance to any failed/timed-out policy update rather than only restart drift, and preserve/report locally known incomplete actions where possible. This finding does not imply inventing an unverifiable health check; it requires honest status semantics and recovery instructions.

**Onboarding-friction finding 15 — MONEY-MOVEMENT TRANSPARENCY GAP (`withdraw` omits recipient and transaction evidence):** the human Owner successfully ran `agentvault withdraw` after the demo's partial reset left 1000000 atomic USDT0 in the Vault. The only result was `Withdrew 1000000 atomic USDT0 to the Owner`. For a fintech/crypto money-moving command, “the Owner” is not sufficiently auditable: the output omits the concrete recipient address, transaction hash or explorer link, Vault address/source, human-readable `1.00 USDT0` rendering, and resulting Vault balance. Code inspection confirms this is structural rather than display-only: `chainVaultController.Withdraw` calls `sendOrRevertErr` and discards the mined receipt; `withdrawResult` contains only `withdrawnAtomic`. Candidate follow-up: carry the mined receipt/transaction hash through the control seam and print/emit a structured result containing amountAtomic, human amount/token, fromVault, toOwner, txHash/explorer URL, and post-withdraw balance. Apply the same transaction-evidence standard to `fund`, `pause`, and `unpause` where appropriate. Treat clear destination + transaction evidence as required UX for a judge-facing custody-control claim.

---

# Owner terminal — Codex-only interim acceptance (2026-08-12)

**Status:** Codex-complete interim acceptance is ready. Liam authorized completion of every
non-Claude Task 8 check while Claude Code's external weekly account limit remains in force.
Connected Claude decline acceptance is **DEFERRED**, not passed or inferred.

**Retained SIMULATED Coston2 instance.** Vault
`0xD1911792B6841Fbf2B494A7e37bF9950519b9F21` remained unpaused at policy epoch 8 with
`600000` atomic USDT0. Current active machine
`0x3a72f095DB1cF38cA72C38f950270bE428c87b87` was status 2 (PRODUCTION), in the active TEE
set, and pinned through the normal pause/rotate/unpause path. Gateway `/health` returned 200;
the proxy was reachable.

**Connected Codex four-rule lab — COMPLETE.** The Agent received only flat `DECLINED` plus
the public attempt ID. The Owner monitor showed the same attempt ID, required the FCC result
ID to equal the retained instruction ID, verified the envelope against the current pinned
machine, and only then decrypted the policy decision detail:

- vendor allowlist: attempt `69fc7a83f75d81c797a9b3bf5c9e8103`, instruction
  `0x3ebbc4759e31cce62ec5e2880aaef3c2215e2ac661af70e9ac04f3114d53e2c0`,
  `VERIFIED`, `[vendor-allowlist]`;
- budget window: attempt `300ec35dd3731752f3d30f56af423612`, instruction
  `0x0764aa7d95cda6707efcdfed531974de7f5c52c2c2b392b15281abb3499f7ecc`,
  `VERIFIED`, `[budget-window]`;
- max per payment: attempt `1cfdf9b9539cb1a86cf180271babc575`, instruction
  `0x44a3c7a450ebeaac93946259f3ee9f9980a58632c31b380dc4b2adc279e8ebd1`,
  `VERIFIED`, `[max-per-payment]`;
- rate limit: attempt `3145ae446b986a6927e35b5ad100a826`, instruction
  `0xa6994650fe0a354e9563f80f3abd8dc7b8e1faa5d7031a9ed74f9f1c99f5aadb`,
  `VERIFIED`, `[rate-limit]`.

Codex interpreted the first burst prompt concurrently. The Gateway never resubmitted those
incomplete attempts; after restart they rendered `UNCERTAIN`. The rule was then proven through
separate one-request turns. A bounded 1 C2FLR top-up restored the dedicated low-balance
Gateway account after nine FCC submissions; transaction
`0x159837f9832465c598ff8d69ef021ea5b79dd9be829134f0beb874e62aa71a5b`.

**Process boundary — PASS by variable names only.** No raw environment dump was retained.
Gateway had only its dedicated relay-key name; both Vendors had Vendor `PRIVATE_KEY`; proxy
had only `PROXY_PRIVATE_KEY`; enclave and tunnel had no Owner/infrastructure private-key or
Credential names. Owner, deployment, mnemonic, cross-service, and Credential names were
absent from the wrong processes. Earlier live Codex and Claude-launcher checks proved no
Owner/infrastructure key names on either client and `AGENTVAULT_CREDENTIAL` only on MCP.
Repository `.env` and `config/coston2/x402-demo.env` had no nonempty private-key assignments.
This is a launch/orchestration boundary, not a malicious same-user sandbox.

A transient Gateway service-key handling issue was detected before the accepted connected
runs. The service key was treated as compromised, replaced, and the replacement Gateway was
funded and launched under `env -i`; no raw key is present in evidence.

**Restart and corruption — PASS.** Gateway restarted under the same scrubbed service
environment and journal path. A fresh monitor reloaded the retained verified declines with
unchanged attempt/instruction IDs. Malformed attempt
`c88378addbecdf52b88b8bb98daf37e4`, installed atomically at mode `0600`, rendered
`UNAVAILABLE — record/result unavailable` while the intact decline remained verified and
byte-identical to its mode-`0600` backup. The malformed record was moved into a mode-`0700`
quarantine directory; it was not deleted and no valid record was overwritten.

**Final hard Regression Gate — PASS.** `cd go && go test ./... -race -count=1` and
`cd go/tools && go test ./... -race -count=1` passed; `forge test` passed 59/59 with 0 failed
and 0 skipped; packaging passed; protected manifest and frozen-spine git comparisons produced
no diff. The branded demo was not refreshed. Its receipts epoch 3 versus later live epoch drift
remains stale retained evidence, not a code regression and not part of the hard gate.

**Claude deferral.** Real Claude Code `v2.1.220` launched through
`agentvault agent start --client claude`, registered AgentVault MCP, and passed the scrubbed
process-name check. It blocked before its first MCP call because the signed-in account reached
its weekly limit and displayed a reset at 20:00 Europe/Zagreb. No Claude decline or two-client
acceptance is claimed. Evidence:
`docs/superpowers/evidence/2026-08-12-owner-terminal/LIVE-BLOCKER-CLAUDE-LIMIT.md` and
`docs/superpowers/evidence/2026-08-12-owner-terminal/INTERIM-CODEX-ACCEPTANCE.md`.

`attempt_id` correlation is operational metadata. Verification used the current
`activeMachine`. Same-user malicious-process isolation is not claimed. Full PAID verification
was not required for this Journey 7.5 interim proof and the optional PAID follow-on was not
started. No commit or push was created.

**Onboarding remediation — Slice A1 (2026-08-12).** Findings 5, 6, 7, and the
remaining README portion of 11 are closed under focused RED→GREEN contracts. The
Quickstart now uses exactly two terminals: the Owner backgrounds the second reference
Vendor, prints the prompt set, and attaches `agentvault monitor`; the Agent launches the
live-proven canonical Codex path. For the mid-lab policy update, the Owner stops the
monitor, changes only the budget, and restarts the monitor; the mode-`0600` journal
persists. Claude remains supported, with its connected decline proof explicitly deferred
by the account's weekly limit. Credential output and README now send the secret only to
the launcher's hidden prompt and the public digest only to `policy set`, and the policy
flags are mapped to all four rules beside the command. The old digest sentinel and
third-terminal instruction are gone. Focused README/credential tests passed, and an
independent read-only review returned PASS with no Important or Minor finding. No service,
chain, frozen-spine, Owner-terminal architecture, payment journal, launcher, or demo
behavior changed; no commit or push was created.

Slice A1 hard gate: both Go modules passed `go test ./... -race -count=1`; Foundry
passed 59/59; the checkpoint-1 packaging fixture passed under the required installed
Node 22 toolchain; and the frozen-spine comparison was empty. The first packaging run
selected host Node 20 and failed its Node 22 prerequisite before the symlink assertion;
rerunning with the installed NVM Node 22 proved the source gate green.

**Onboarding remediation — Slice A2 (2026-08-12).** Findings 1 and 8 and the
remaining onboarding/help portions of 2 and 12 are closed under focused RED→GREEN
tests. `scripts/install-agentvault.sh` transparently builds the CLI and MCP binaries into
an external bin directory and prints the one PATH instruction; it works from arbitrary
directories and paths containing spaces, propagates build failure, and rejects source-tree
destinations before any build. The first Agent prompt now establishes its provider without
calling it "second," and `docs/PROMPTS.md` mirrors it. Coston2 setup and `up --check`
guidance consistently direct the Owner to a hidden prompt rather than `.env` or exported
key state. Demo help calls the command optional and says it prompts for the Owner key; no
demo behavior or recovery architecture changed. Independent review found one Minor
source-tree-destination hole in the installer; a second RED→GREEN test closed it and
independent rereview returned PASS. No service, chain, frozen-spine, Owner-terminal, or
demo-state behavior changed; no commit or push was created.

**Onboarding remediation — Slice B (2026-08-12).** Findings 4 and 15 are
closed under focused RED→GREEN tests. `agentvault fund` now accepts human USDT0 with at
most six decimals by default; legacy atomic input requires explicit `--atomic`, and human
and JSON results expose both representations. Withdrawal now carries the mined receipt
through its narrow controller seam and reports the concrete Owner recipient, source Vault,
human and atomic amount, transaction hash, Coston2 explorer URL, and fresh post-withdraw
balance. Post-mine read failure preserves transaction evidence and refuses a blind retry.
Independent review found a receipt-safety hole; follow-up RED→GREEN guards make nil and
failed receipts fail closed before any post-balance success path, and independent rereview
returned PASS. Pause/unpause, the four-rule engine, and the frozen spine were not changed;
no service, chain state, commit, or push was touched.

**Onboarding remediation — Slice C (2026-08-12).** Findings 3 and 9 are
closed and finding 10's remaining static-evidence gap is closed under focused
RED→GREEN tests. A supplied Owner key is now consumed before dotenv loading, so successful
Phase-B commands no longer print false `.env` errors; missing-key `.env` loading and the
explicit local-dev fallback remain covered. The two-terminal Vendor helper now has a
bounded `--wait-ready` mode that refuses occupied ports, verifies the live token,
facilitator, and payee identity, and prints a truthful ready line. Its managed PID plus
process-start fingerprint supports a safe `--stop` command; timeout, interrupt, and stop
tests prove cleanup of TERM-resistant descendants. Independent reviews caught and closed
wrong-service readiness, process-tree cleanup, stale-PID, and deadline-race defects before
acceptance. Finding 10 needed no runtime change: tests now explicitly pin stale named-MCP
removal, named `agentvault` registration, then normal client launch; prompt authorization
and exactly four named tools remain existing evidence. No new claim is made about the
client's rendered UI, and no live client/payment run was performed. No service, retained
port, chain state, frozen-spine file, commit, or push was touched.

**Onboarding remediation — Slice D (2026-08-12).** Finding 14 is closed under
focused RED→GREEN tests and independent review. `status` and `doctor` now scope
their claims to basic externally observable state and state plainly that they
cannot prove enclave policy acceptance. A separate, Vault-bound, mode-`0600`,
atomically written nonsecret marker records an ambiguous policy submission or
optional-demo failure; corrupt and cross-Vault markers fail closed, `doctor`
returns a failed policy-acceptance check, and a later verified policy/demo
success clears only a matching marker. Policy submission is recorded at the
successful transaction-broadcast boundary, before receipt waiting, so a timeout
retains the transaction hash. ONB-10, Journey 7.6, and the README received only
the matching limitation/recovery wording. Finding 13's deeper demo sequencing
and recovery redesign remains deliberately deferred under the locked product
decision; the optional demo now warns against a blind rerun and no demo arc,
Owner journal, launcher, four-rule engine, or frozen-spine code was redesigned.
No service, retained port, chain state, commit, or push was touched.

Slice D and final static hard gate: both Go modules passed `go test ./... -race
-count=1`; Foundry passed 59/59 with 0 failed and 0 skipped; the checkpoint-1
packaging fixture passed under installed Node 22; focused README/authority
contracts passed under the race detector; and tracked, staged, and untracked
frozen-spine comparisons were empty. No live retained-instance command was run.

**Source-tree cleanup (2026-08-13).** Recoverable pre-cleanup snapshot
`2fd6a40fb9a1498c50c40765d1e3e48ebdf2b071` remains the revert point on the
snapshot branch. Liam approved archiving the eleven named scaffold, meetup, handoff,
and Phase 2 history files under `docs/archive/`; deleting the root `TASK*_REPORT.md`
set, the unapproved policy-visibility investigation, the one-shot `mcp-e2e` relay,
and the social prompt/state files; and ignoring generated `.agentvault-up/` logs.
`presentation/` remains intact locally and is ignored as explicitly directed. The
only dependent edit removed the deleted `TASK0_REPORT.md` citation from
`docs/MCP_SERVER.md`. The hard gate passed: both Go modules under `-race`, Foundry
59/59, checkpoint-1 packaging, protected SHA-256 manifest, and staged/working
frozen-spine diffs. No service was stopped, no Coston2 state changed, and no push
was made.

---

# Run-your-own teardown/recovery defect (2026-08-13)

**Scope and requirement trace.** The nearest requirements are ONB-01 (finite `up`
stands up and leaves the local stack running) and ONB-02 (startup prerequisite
failures are actionable). ONB-10 covers standing recovery guidance for ambiguous
policy acceptance, not stack lifecycle recovery. No ONB requirement explicitly
requires standalone teardown or cleanup guidance after a partial `up`; that is an
uncovered teardown-recovery gap, noted here without inventing a requirement.

**Focused production diff.** README.md and the frozen spine were not touched.

```diff
diff --git a/scripts/agentvault-up.sh b/scripts/agentvault-up.sh
index c7ce61e..7f5b247 100755
--- a/scripts/agentvault-up.sh
+++ b/scripts/agentvault-up.sh
@@ -121,6 +121,9 @@ log "Logs:        $WORK_DIR/{deploy,server,gateway,tunnel}.log"
 STASHED_FILES=()
+SERVER_PID=""
+GATEWAY_PID=""
+SERVICES_STARTED=false
 stash() {
@@ -135,7 +138,24 @@ unstash_all() {
   STASHED_FILES=()
 }
-trap unstash_all EXIT INT TERM
+on_exit() {
+  local status=$?
+  unstash_all
+  if (( status != 0 )) && [[ "${SERVICES_STARTED:-false}" == "true" ]]; then
+    local pids=()
+    [[ -n "${SERVER_PID:-}" ]] && pids+=("$SERVER_PID")
+    [[ -n "${GATEWAY_PID:-}" ]] && pids+=("$GATEWAY_PID")
+
+    printf '\n[agentvault-up] Recovery after failed startup:\n' >&2
+    ((${#pids[@]} == 0)) || printf '  kill %s\n' "${pids[*]}" >&2
+    printf '  ./scripts/stop-services.sh --chain coston2\n' >&2
+    printf '  agentvault up\n' >&2
+    printf '  # Or retry just TEE registration: ./scripts/post-build.sh\n' >&2
+  fi
+  return "$status"
+}
+trap on_exit EXIT
+trap 'exit 130' INT TERM
@@ -477,6 +497,7 @@ USDT0="$USDT0" FACILITATOR="$FACILITATOR" VENDOR="$VENDOR" X402_PORT="$SERVER_PO
 SERVER_PID=$!
+SERVICES_STARTED=true
 disown
diff --git a/scripts/stop-services.sh b/scripts/stop-services.sh
index 56b4b5e..5168305 100755
--- a/scripts/stop-services.sh
+++ b/scripts/stop-services.sh
@@ -74,6 +74,9 @@ else
     export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-0}"

     log "Stopping Docker Compose services (chain: $CHAIN)..."
+    # Teardown never starts ext-proxy; this inert value only satisfies
+    # Compose interpolation for the existing service definition during down.
+    export PROXY_PRIVATE_KEY="${PROXY_PRIVATE_KEY:-0x0000000000000000000000000000000000000000000000000000000000000000}"
     docker compose "${COMPOSE_FILES[@]}" down
     log "Done."
 fi
```

`scripts/test-stop-services.sh` is the new focused integration regression. It
starts a temporary real Redis Compose stack with the same required-variable
interpolation, invokes the real teardown with `PROXY_PRIVATE_KEY` removed, and
checks that no fixture service remains. It also performs a controlled Fix-B
failure injection by deriving the real `agentvault-up.sh` prefix through its
EXIT hook, marking PIDs 11111/22222 as post-services state, and forcing `false`.
This avoids re-running deployment or touching Coston2.

**Fix A RED (corrected fixture, before production change):**

```text
exit_code=1
Network tmperjx99oeca_default  Creating
Network tmperjx99oeca_default  Created
Container tmperjx99oeca-teardown-fixture-1  Creating
Container tmperjx99oeca-teardown-fixture-1  Created
Container tmperjx99oeca-teardown-fixture-1  Starting
Container tmperjx99oeca-teardown-fixture-1  Started
Container tmperjx99oeca-teardown-fixture-1  Waiting
Container tmperjx99oeca-teardown-fixture-1  Healthy
FAIL: stop-services without PROXY_PRIVATE_KEY exited 15
[stop-services] Stopping Docker Compose services (chain: local)...
error while interpolating services.teardown-fixture.environment.[]: required variable PROXY_PRIVATE_KEY is missing a value: fixture requires explicit interpolation
```

**Fix A GREEN (immediately after the teardown-only placeholder change):**

```text
exit_code=0
Network tmph4pltx444j_default  Creating
Network tmph4pltx444j_default  Created
Container tmph4pltx444j-teardown-fixture-1  Creating
Container tmph4pltx444j-teardown-fixture-1  Created
Container tmph4pltx444j-teardown-fixture-1  Starting
Container tmph4pltx444j-teardown-fixture-1  Started
Container tmph4pltx444j-teardown-fixture-1  Waiting
Container tmph4pltx444j-teardown-fixture-1  Healthy
PASS: stop-services tears down a Compose stack without a preset PROXY_PRIVATE_KEY
```

**Fix B controlled failure injection RED, then GREEN:**

```text
# RED, before the EXIT-aware recovery hook
exit_code=1
PASS: stop-services tears down a Compose stack without a preset PROXY_PRIVATE_KEY
FAIL: post-services up failure omitted recovery guidance kill\ 11111\ 22222
[agentvault-up] Result file: <temporary-fixture>/.agentvault-up/result.json
[agentvault-up] Logs:        <temporary-fixture>/.agentvault-up/{deploy,server,gateway,tunnel}.log

# GREEN, after the recovery hook
exit_code=0
PASS: stop-services tears down a Compose stack without a preset PROXY_PRIVATE_KEY
PASS: post-services up failure prints tracked recovery commands
```

**Checkpoint-1 packaging/security invariant.** The literal command in the
canonical dirty workspace was run first and was blocked only by Liam's unrelated
in-progress README.md refactor, which this change was forbidden to touch:

```text
$ ./scripts/test-checkpoint1-packaging.sh
FAIL: README drops the selected MCP client between preflight and up (README.md)
FAIL: README does not use the approved shared-indexer wording (README.md)
2 checkpoint-1 packaging assertion(s) failed
exit=1
```

To isolate this patch, a temporary clone at committed HEAD (clean README.md) was
overlaid with the two changed production scripts and the focused test, then the
same command was run under Node `v22.14.0`:

```text
$ ./scripts/test-checkpoint1-packaging.sh
PASS: checkpoint-1 cloneable-package fixtures
exit=0
```

Thus this patch preserves the enforced no-fallback forms in
`docker-compose.yaml` and `scripts/start-services.sh`, and preserves ephemeral
proxy-key generation in `scripts/agentvault-up.sh`. No persisted proxy key was
introduced. The canonical all-files gate cannot honestly be called green until
the separate README.md work restores its two assertions.

**Real-world orphan reproduction before cleanup.** `PROXY_PRIVATE_KEY` was
confirmed unset. The live project and listeners were:

```text
CONTAINER ID   NAMES                                                     STATUS          PORTS                                                           project
45cc42121096   agent-vault-readmecheck-20260813-112450-extension-tee-1   Up 42 minutes   5501/tcp, 7701-7702/tcp                                         agent-vault-readmecheck-20260813-112450
26f961f95234   agent-vault-readmecheck-20260813-112450-ext-proxy-1       Up 42 minutes   6661-6662/tcp, 0.0.0.0:6673->6663/tcp, 0.0.0.0:6674->6664/tcp   agent-vault-readmecheck-20260813-112450
9c4506b666f4   agent-vault-readmecheck-20260813-112450-redis-1           Up 42 minutes   127.0.0.1:6382->6379/tcp                                        agent-vault-readmecheck-20260813-112450

port 3402: node PID 77529, TCP *:3402 (LISTEN)
port 6674: com.docker PID 60872, TCP *:6674 (LISTEN)
port 8790: agentvault-gateway PID 77694, TCP *:8790 (LISTEN)
tmux: avjudge (one window)
~/.agentvault: present, mode 0700
```

The direct no-key reproduction and the old judge-clone teardown both failed
before changing state:

```text
$ env -u PROXY_PRIVATE_KEY docker compose -f docker-compose.yaml -f docker-compose.coston2.yaml config
error while interpolating services.ext-proxy.environment.[]: required variable PROXY_PRIVATE_KEY is missing a value: set PROXY_PRIVATE_KEY to a separate ephemeral proxy key
exit=15

$ env -u PROXY_PRIVATE_KEY ./scripts/stop-services.sh --chain coston2
[stop-services] Stopping Docker Compose services (chain: coston2)...
error while interpolating services.ext-proxy.environment.[]: required variable PROXY_PRIVATE_KEY is missing a value: set PROXY_PRIVATE_KEY to a separate ephemeral proxy key
exit=15

containers after old path:
agent-vault-readmecheck-20260813-112450-extension-tee-1 | Up 42 minutes
agent-vault-readmecheck-20260813-112450-ext-proxy-1 | Up 42 minutes
agent-vault-readmecheck-20260813-112450-redis-1 | Up 42 minutes
```

**Real-world fixed teardown and cleanup.** Because the fixed script lives only
in the canonical source repo while the orphan's Compose labels name the judge
clone, validation supplied that explicit existing project name; the judge clone
was not edited:

```text
$ COMPOSE_PROJECT_NAME=agent-vault-readmecheck-20260813-112450 env -u PROXY_PRIVATE_KEY ./scripts/stop-services.sh --chain coston2
[stop-services] Stopping Docker Compose services (chain: coston2)...
Container agent-vault-readmecheck-20260813-112450-extension-tee-1  Stopped
Container agent-vault-readmecheck-20260813-112450-extension-tee-1  Removed
Container agent-vault-readmecheck-20260813-112450-ext-proxy-1  Stopped
Container agent-vault-readmecheck-20260813-112450-ext-proxy-1  Removed
Container agent-vault-readmecheck-20260813-112450-redis-1  Stopped
Container agent-vault-readmecheck-20260813-112450-redis-1  Removed
[stop-services] Done.
exit=0
```

PIDs 77529 and 77694 were sent TERM; the gateway's `go run` parent 77622
exited/was terminated as part of the same cleanup. Tmux session `avjudge` and
its stale watcher PID 76826 were terminated; no screen session existed.
`/Users/liampereira/.agentvault` was renamed, not deleted, to
`/Users/liampereira/.agentvault.failed-up-20260813-144500`.

**Verified clean end state:**

```text
agentvault containers (running or stopped): <none>
target project containers: <none>
port 3402 listeners: <none>
port 6674 listeners: <none>
port 8790 listeners: <none>
tracked PIDs 77529/77622/77694/76826: <none>
tmux: no server running
screen: no sockets found
~/.agentvault: ABSENT
recoverable rename: drwx------ /Users/liampereira/.agentvault.failed-up-20260813-144500
```

**Limitations and assumptions.** Fix B was proven by controlled EXIT-hook
failure injection, not a second full `agentvault up`, as explicitly required.
It prints recovery commands but does not automatically kill or tear down a
failed run. The requested recovery scope tracks the reference server and
Gateway and stops Compose; the existing optional tunnel process remains
outside this small fix. The real-world teardown used the orphan's verified
Compose project label with the canonical fixed script. This run makes only a
SIMULATED Coston2 lifecycle/recovery claim; it makes no confidentiality or
hardware-attestation claim. No full run, chain mutation, commit, or push was
performed.

---

# Rate-limit burst gas-starvation fix (2026-08-13)

**Outcome: IN-BOUNDS.** The frozen policy/settlement spine was not changed.
The live funded-key experiment isolated the failure to onboarding's service-gas
provisioning. The existing `agentvault up` Go runner already created and funded
the dedicated Gateway and Vendor identities, but its target was only 1 C2FLR
each. The approved two-phase rule lab can consume up to eleven Gateway
`requestPayment` transactions and seven Vendor settlements before Task 4
finishes. Live Coston2 maximum transaction costs were approximately 0.175 C2FLR
and 0.311 C2FLR respectively, so the original one-C2FLR target was insufficient.
The closest requirements are ONB-08 (the prescribed four-rule lab must make each
rule reachable) and ONB-17 (Gateway and Vendor use dedicated low-balance service
keys). ONB-01 is the lifecycle seam through which `up` provisions them.

## Phase 1 — boundary evidence from the failed burst

Live instance: clone
`/Users/liampereira/Documents/Code/agent-vault-readmecheck-20260813-131112`,
Vault `0x79D0A8aB8395a6c9f9B98018A932Fd580AA5f2E1`, token
`0x3B17391c11970aAA29E673D80b9F5F0E65936E3c`, payee
`0x2222222222222222222222222222222222222222`, policy epoch 2, machine
`0x7ddeD5dFA7aCB49cCC9F9Bb6Fc562aA59A598979`. Before the funded test,
Vault/payee balances were `600000`/`400000` atomic USDT0.

- **Client/agent → Gateway:** attempts
  `fc56b7975d6537bac30da8402fec3a6f`,
  `65bbcb90acbecaa94b8f2adfe851db10`, and
  `6d68f33cbd66ae6e6cf1a98add659e70` had distinct mined request transactions
  and distinct instruction IDs. The next attempts
  `a0253bff9b63a15cb633ffd4e69b8678` and
  `bbbb998186b4677721f5d688fcda6ca3` remained `PENDING` with no transaction
  hash or instruction ID. At the same timestamps, `gateway.log` recorded two
  `requestPayment: execution reverted` errors. The Gateway EOA had only
  `0.12438445` C2FLR; the previous successful request transactions had
  maximum transaction costs of `0.1748493`, `0.1748631`, and `0.1748769`
  C2FLR. Therefore no fourth/fifth instruction existed for the enclave to
  resolve; agentpay mapped the relay failure to `ENCLAVE_UNAVAILABLE`.
- **Gateway → Vault → enclave:** proxy/enclave logs show the three instruction
  IDs reaching the main queue as `VAULT/REQUEST_PAY`, producing status-200
  extension results, followed by normal end-tag processing. Owner journal
  envelopes for all three were `AUTHORIZED`. This rules out enclave
  unavailability for pulls 1–3.
- **Enclave authorization → Vendor/facilitator settlement:** pull 1 settlement
  transaction `0x82e029286041f7d5a073bb01b5851c9a41403620d1a02d96bbfcd242ce1dfa23`
  mined. Pulls 2–3 failed before broadcast in `server.log`: Vendor balance
  `0.2958056` C2FLR versus quoted maximum cost `0.31033325` C2FLR,
  `INSUFFICIENT_FUNDS`. The agent result was consequently
  `SETTLEMENT_FAILED`; the Owner monitor correctly retained
  `AUTHORIZED ... settlement=UNVERIFIED`, not a payment claim.
- **RequestID/nonce collision check:** the successful and two failed
  settlement payloads carried distinct deterministic context nonces:
  `0x00e0cf23…4ddc7`, `0x4ad3813b…9b434`, and
  `0x9bee94f4…ebc15`. `agentpay.random32` uses `crypto/rand`; the frozen
  enclave consumes RequestIDs before evaluation, so a collision would have
  refused a later request rather than returning `AUTHORIZED`. No collision
  occurred.

## Phase 3 — decisive funded-key experiment

The service addresses were derived from the mode-`0600` secret file without
printing private material: Gateway `0xc16B9C1Ccf224C87AfEf4383311E0790980Ef392`,
Vendor `0x5AAD4F94263b900273c9806F863Dc18525DC6834`. Their starting balances
were `0.12438445` and `0.2958056` C2FLR. The Owner funded each with 2 C2FLR,
without redeploy or policy mutation:

```text
Gateway funding tx 0x3a40a9b423c0ed3d35c1a41a0bf45bcd10d54f97bb6eb235f0c2f4a54702d0ef
  value=2 C2FLR status=1 gas=0.0315 C2FLR
Vendor funding tx  0xa73774644b23e7456909bd5fad5161de5a1cebad8692be5aba4bedc32fb9cd65
  value=2 C2FLR status=1 gas=0.0315 C2FLR
```

One preliminary driver run selected a stale MCP process's credential bound to
a different Vault. Its five pre-authentication `DECLINED` envelopes could not
decrypt under this Owner and did not exercise or consume policy counters. It is
discarded as proof. Process-safe selection was corrected by requiring the MCP
process's public `AGENTVAULT_VAULT` binding to equal the live Vault before using
its credential; the secret itself was never printed, stored, or passed in a
command argument.

The corrected direct `agentpay` driver discovered the real reference-server
terms and made five sequential calls with no pause between completed calls:

```text
terms scheme=exact network=flare-coston2
  asset=0x3B17391c11970aAA29E673D80b9F5F0E65936E3c amount=100000
  payTo=0x2222222222222222222222222222222222222222 resource=/api/premium-data
pull=1 status=PAID     attempt_id=70a1e63624233fe670848d14772d57b4
  settlement=0x8b3d847490737e05ea20c654a9b536e2ede2af9c22eb8072f94157485c376470
pull=2 status=DECLINED attempt_id=2f57942be49f5c5d0688fdd2a081a8d0
pull=3 status=DECLINED attempt_id=2d28b6f3eb22ced453276f6b6d2269f6
pull=4 status=DECLINED attempt_id=44182b6b3c0a3ddea365e68851212fe3
pull=5 status=DECLINED attempt_id=b03aafb5a61c347350dc7113f4fa4f72
```

The agent-facing output contained only `PAID`/`DECLINED`, public attempt IDs,
and the PAID transaction hash—no rule or counter. The Owner monitor separately
verified the current-machine FCC envelope and decrypted
`failedRuleIds=[rate-limit]` for pulls 2–5. All five Gateway transactions mined
successfully, the one accepted authorization settled, and no new errors were
added to `server.log` or `gateway.log`. Vault/payee balances reconciled exactly
from `600000`/`400000` to `500000`/`500000`; only the single `PAID` moved
`100000` atomic USDT0 and there was no double-spend.

The prior failed burst had already consumed three rate-counter slots at
authorization time, even though two downstream settlements failed. Therefore
the corrected burst had one remaining settlement before the rate ceiling, then
declined. A stronger clean-epoch rerun was attempted only after restoring both
service balances to 3 C2FLR. Identical policy submissions mined as epochs 3 and
4 (transactions `0x77f381fc…573b` and `0xaf4e3ac8…646a3`) but both exact
instruction IDs remained 404 and absent from proxy/enclave logs. The bounded
retry was stopped; policy acceptance was not assumed. The live instance now
retains an honest `UNKNOWN` epoch-4 transition marker and should not be used for
payments until policy delivery is recovered. This separate external
instruction-delivery failure prevented a fresh four-PAID-then-decline rerun; it
does not change the funded epoch-2 result above.

## Test-first fix

RED:

```text
$ cd go/tools && go test ./cmd/agentvault -run '^TestServiceGasTarget_CoversApprovedRuleLabBurst$' -count=1 -v
=== RUN   TestServiceGasTarget_CoversApprovedRuleLabBurst
    servicesecrets_test.go:126: service gas target = 1000000000000000000 wei, want at least 3000000000000000000 wei for the approved rule lab
--- FAIL: TestServiceGasTarget_CoversApprovedRuleLabBurst (0.00s)
FAIL
```

GREEN after changing only the existing onboarding target from 1 to 3 C2FLR:

```text
$ cd go/tools && go test ./cmd/agentvault -run '^(TestServiceGasTarget_CoversApprovedRuleLabBurst|TestFundServiceKeys_TopsUpOnlyShortfallToTarget|TestScriptUpRunner_Run|TestScriptUpRunner_Run_ScriptFails)$' -count=1 -v
--- PASS: TestFundServiceKeys_TopsUpOnlyShortfallToTarget
--- PASS: TestServiceGasTarget_CoversApprovedRuleLabBurst
--- PASS: TestScriptUpRunner_Run
--- PASS: TestScriptUpRunner_Run_ScriptFails
PASS
ok sign-extension/tools/cmd/agentvault
```

The regression calculates both approved-lab envelopes: 11 × 0.175 C2FLR for
Gateway and 7 × 0.311 C2FLR for Vendor, and requires the target to exceed each.
The existing shortfall test proves `up` transfers only what each identity lacks.

```diff
diff --git a/go/tools/cmd/agentvault/servicesecrets.go b/go/tools/cmd/agentvault/servicesecrets.go
@@
-var serviceGasTargetWei = big.NewInt(1_000_000_000_000_000_000)
+// Three C2FLR covers the approved two-phase rule lab's eleven Gateway
+// requests and seven Vendor settlements at the live-measured Coston2 maximum
+// transaction costs, with headroom for fee movement during the lab.
+var serviceGasTargetWei = big.NewInt(3_000_000_000_000_000_000)
```

`scripts/test-checkpoint1-packaging.sh` passed in the canonical source worktree:

```text
PASS: checkpoint-1 cloneable-package fixtures
checkpoint_exit=0
```

The full `go test ./cmd/agentvault` command was also attempted but is currently
blocked only by Liam's unrelated in-progress README refactor: all reported
failures were README contract assertions. README was not touched for this fix.

## Gas/value accounting and limitations

- Initial service top-ups transferred 4 C2FLR and cost the Owner 0.063 C2FLR
  gas total.
- The valid funded burst consumed 0.48647495 C2FLR Gateway gas and
  0.1732718 C2FLR Vendor gas. Five fixed instruction fees added 0.000005
  C2FLR of Gateway value.
- The discarded wrong-credential diagnostic consumed 0.48646715 C2FLR
  Gateway gas plus 0.000005 C2FLR instruction value; it moved no USDT0.
- Restoring both services to the new target transferred 2.72603385 C2FLR and
  cost 0.06628125 C2FLR funding gas. Final service balances are exactly
  3 C2FLR each.
- The two bounded policy-delivery probes cost 0.2044458 C2FLR Owner gas plus
  0.000002 C2FLR instruction value. Total measured transaction gas during
  the investigation was 1.47994095 C2FLR. Funding transfers are retained
  service operating balances, not gas expenditure.
- The 3-C2FLR target is based on the approved lab's bounded operation counts
  and live 2026-08-13 Coston2 maximum transaction costs. It is testnet
  provisioning, not a perpetual balance guarantee; unusually large future
  fee movement or extra tasks can still require a top-up.
- This is a SIMULATED Coston2 proof. No confidentiality or hardware-attestation
  claim is made. No redeploy, frozen-spine edit, README edit, commit, or push
  occurred.

## `policy set` fail-fast on FTDC proxy/on-chain rollover — fixes the recurring 404 (2026-08-13)

### Root cause (verified before fixing)

`runPolicySet` (go/tools/cmd/agentvault/owner.go) submits `setPolicy` and only
then polls `fccutils.ActionResult` for enclave acceptance. During a Coston2
signing-policy rollover — the FTDC proxy's last signing policy id lagging or
leading the on-chain current reward epoch by more than the documented +1
tolerance (go/tools/pkg/fccutils/policy_consistency.go's `policyInSync`) —
that poll 404s "no round" after gas is already spent and `policyEpoch` has
already advanced, landing the CLI in the existing fail-closed
`RECOVERY_REQUIRED`/`UNKNOWN` transition-marker path (docs/REQUIREMENTS.md
§5). The registration path already avoids this: `RegisterNode`
(go/tools/pkg/fccutils/registration.go:139) calls the existing, already-
tested `CheckFTDCProxyPolicyConsistency(s, ftdcTeeURL)` before its own
on-chain-consuming call, failing fast with an actionable message instead.
`runPolicySet` had no equivalent pre-flight — confirmed by reading both call
sites side by side; this was a wiring gap, not a missing capability.

### Fix

Mirrors the registration call site exactly, reusing the same tested
`fccutils.CheckFTDCProxyPolicyConsistency` — no new consistency logic:

```diff
--- a/go/tools/cmd/agentvault/owner.go
+++ b/go/tools/cmd/agentvault/owner.go
@@ policySetter interface
    SetPolicy(ctx context.Context, blob []byte) (instructionID common.Hash, reverted bool, err error)
+	CheckPolicyConsistency(ctx context.Context, proxyURL string) error
@@ runPolicySet, immediately before ps.SetPolicy
+	if err := ps.CheckPolicyConsistency(ctx, proxyURL); err != nil {
+		return 0, err
+	}
@@ chainPolicySetter
+func (c *chainPolicySetter) CheckPolicyConsistency(ctx context.Context, proxyURL string) error {
+	return fccutils.CheckFTDCProxyPolicyConsistency(c.s, proxyURL)
+}
```

`chainPolicySetter` already held the `*support.Support` this check needs
(`c.s`, used to construct it in `runPolicySetCmd`) — no new chain wiring.
`reconcilePolicySetMarker` already guards on `ps.submitted` (set only inside
`SetPolicy`), so a pre-submission fail-fast correctly leaves no stale
incomplete-transition marker — verified by reading, not just assumed.

### Red → green (TDD)

Two tests added to `owner_test.go`, extending the existing `fakePolicySetter`
test double with a `CheckPolicyConsistency` method (`consistencyErr`,
`consistencyCalls`):

```text
$ go test ./cmd/agentvault/... -run TestPolicySet -v
# RED (before wiring the call into runPolicySet):
--- FAIL: TestPolicySet_FailsFastOnPolicyOutOfSync (30.03s)
    owner_test.go:689: runPolicySet error = poll enclave result for setPolicy:
        action result status not ok, got: 500, want it to wrap fccutils.ErrPolicyOutOfSync
--- FAIL: TestPolicySet_ProceedsWhenPolicyConsistencyOK (0.00s)
    owner_test.go:729: CheckPolicyConsistency called 0 times, want exactly 1

# GREEN (after):
--- PASS: TestPolicySet_FailsFastOnPolicyOutOfSync (0.00s)
--- PASS: TestPolicySet_ProceedsWhenPolicyConsistencyOK (0.00s)
--- PASS: TestPolicySet_ComposesClosedSchema (0.00s)
--- PASS: TestPolicySet_EnclaveRejects (0.00s)
--- PASS: TestPolicySet_VerifiesEnvelopeBeforeAcceptance (0.00s)
--- PASS: TestPolicySet_RejectsWrongCurrentMachine (0.00s)
--- PASS: TestPolicySet_RejectsUnsignedResponse (0.00s)
--- PASS: TestPolicySet_RevertedSkipsPoll (0.00s)
--- PASS: TestPolicySet_RejectsInvalidRulesLocally (3 subtests)
--- PASS: TestPolicySetMarker_SubmittedFailureVersusPresubmitAndSuccess (4 subtests)
PASS
```

`TestPolicySet_FailsFastOnPolicyOutOfSync` asserts: error wraps
`fccutils.ErrPolicyOutOfSync`; `SetPolicy` called 0 times (no gas spent);
`/action/result` never polled (no wasted 30s). Runtime dropped from 30.03s
(RED, exhausting the real 15×2s poll backoff) to 0.00s (GREEN) — direct
evidence the wasted poll is skipped, not just that the error changed.
`TestPolicySet_ProceedsWhenPolicyConsistencyOK` asserts the pre-flight is not
a blanket block: `CheckPolicyConsistency` returning nil (the same value the
real helper returns for both a confirmed in-sync state and an uncertain
lookup) still reaches `SetPolicy` and returns the correct new epoch.

### Regression guards

- Per-payment path untouched: `go/tools/pkg/fccutils/tee_calls.go` (the
  shared `repeats = 15` poll constant) and
  `go/tools/cmd/agentvault-gateway/` are byte-identical (`git diff --stat`
  empty for both) — no change to gateway's per-payment poll behavior.
  `go test ./cmd/agentvault-gateway/...` — all relay tests green.
- Frozen spine untouched: `git diff --stat -- contracts/ go/pkg/x402/
  go/internal/extension/` empty.
- Full diff is exactly two files: `owner.go` (+26 lines) and `owner_test.go`
  (+99 lines) — `git diff --stat` confirmed in isolation from the other,
  pre-existing uncommitted changes in this working tree (README refactor,
  the teardown/recovery Fix A+B, `servicesecrets.go`).
- `go vet ./...` clean, `go build ./...` clean, `go test -count=1 ./...`:
  every package green except the same `readme_test.go` failures that were
  already failing before this change — verified by temporarily stashing
  only `owner.go`/`owner_test.go` (`git stash push -- <paths>`), re-running
  `go test ./cmd/agentvault/... -run TestREADME`, confirming byte-identical
  failures, then restoring (`git stash pop`). These are pre-existing gaps
  between `readme_test.go`'s assertions and the still-in-progress README
  rewrite, unrelated to this fix; README.md was not touched.

### Limitations

- This closes the gap for `policy set`'s own submission. It does not add a
  consistency-aware wait to the poll itself (deliberately, per scope: the
  shared `repeats` constant is per-payment-critical and was left untouched).
  A rollover that begins strictly between the pre-flight check and the poll
  completing is a narrower, not-yet-observed race; not addressed here.
- This is a SIMULATED Coston2 fix, code-level only. No live rollover was
  reproduced to prove the fix end-to-end against a real 404 — the red/green
  tests above are the verification, per the task's explicit no-live-rollover
  constraint. No redeploy, frozen-spine edit, README edit, commit, or push
  occurred.

## README onboarding command reduction (2026-08-14)

**Objective and decision gate.** Liam approved a conservative onboarding-only
change against ONB-01/02/04/06/07/08/14–17, Journey §7.1–7.6, and the North
Star §14 trust model. Mechanical build, binding, PATH, MCP-registration, and
config-copy work may be composed. The Owner must still paste and faucet-fund
their own deploy key, save the one-time Credential, set the private policy,
connect their own Agent, and paste each policy-task prompt. The full connected
four-rule lab is canonical; `agentvault demo` is optional. No CLI subcommand was
added.

The Owner-key workflow now follows the Flare-style private env convention Liam
selected: `scripts/use-chain.sh coston2 go` creates a gitignored mode-`0600`
root `.env` with one empty `DEPLOYMENT_PRIVATE_KEY=` field. Owner commands read
only that file, reject missing, non-regular, symlinked, incorrectly permissioned,
empty, and malformed files, and ignore an ambient exported key. The launcher and
long-running service scripts do not receive the Owner key. The README explicitly
limits this to process-environment hygiene; it makes no filesystem-confidentiality
claim against another process running as the same OS user. ONB-01 and ONB-17,
Journey 7.1/7.3, and `docs/MCP_SERVER.md` carry the same contract.

### Typed-command count

Counts are **pasted terminal submissions** in the prior in-progress README and
the revised README. A multiline command or an `&&` chain copied as one block is
one submission. The four natural-language Agent tasks remain four explicit
copy/paste actions and are not counted as shell commands.

| Journey stage | Before | After | Result |
|---|---:|---:|---|
| 1. Clone and install | 11 | 1 | Clone, enter repo, three existing setup helpers, two builds, bin-dir creation, and PATH setup become one pasted sourceable setup block. |
| 2. Configure Coston2 | 3 | 1 | `use-chain.sh` now creates mode-`0600` `.env` and the missing proxy TOML. Pasting the key and faucet funding stay explicit. |
| 3. Preflight | 1 | 1 | Preserved as the meaningful no-service/no-gas readiness gate. |
| 4. Stand up instance | 1 | 1 | Preserved; Codex and Claude client selection stays visible. |
| 5. Fund Vault | 1 | 1 | Preserved as an explicit Owner money action in human units. |
| 6. Mint Credential | 2 | 1 | Removed the shell export; the launcher retains its dedicated hidden Credential prompt. |
| 7. Set private policy | 1 | 1 | Preserved, with each flag mapped to its rule. |
| 8. Start Owner view | 1 | 1 | Second-Vendor readiness and monitor are one pasted `&&` block. |
| 9. Start Agent | 3 | 1 | The existing launcher composes MCP configuration, timeout/env hygiene, and client startup. |
| 10. Four-rule lab | 2 | 1 | The four exact prompts are inline; only the required Phase-B budget update is a shell command. |
| Optional branded demo | 1 mandatory | 1 optional | Capability retained without forcing a second, policy-replacing demo after the connected lab. |
| Owner controls reference | 5 | 5 | Pause, unpause, status, doctor, and withdraw remain individually visible. |

The primary mandatory onboarding path fell from 27 pasted shell submissions
(including the formerly mandatory demo, excluding the five reference controls)
to 10, a reduction of 17 submissions (63%). Including the optional demo and all
five Owner-control references, displayed commands fell from 32 to 16.

### Consolidated versus explicit

- Consolidated: contract setup, x402 setup, both CLI builds, external bin-dir
  creation, current-shell PATH update, proxy-TOML creation, `.env` permission
  hardening, MCP registration/timeout plumbing, and second-Vendor readiness plus
  monitor startup.
- Kept explicit: entering the Owner key in the private `.env`, faucet funding,
  the Vault deposit, saving the one-time Credential, passing its digest into the
  four-rule policy, starting the Agent, all four exact authorized task prompts,
  the one counter-resetting budget update, and the chain-only Owner controls.
- Capability retained: both Codex and Claude launchers, deployment reuse,
  advanced tunnel modes, the same two-phase four-rule lab, Owner verification
  against the same public `attempt_id`, optional deterministic demo, and all
  Owner controls.

### Test-first and smoke evidence

The new contract was red before implementation:

```text
$ cd go/tools && go test ./cmd/agentvault -run 'Test(SetupScript|UseChain|LoadOwnerPrivateKey|OwnerKeyLoader|ServiceScripts|README|Coston2Template|DemoHelp|Up_Allows)' -count=1
cmd/agentvault/monitor_test.go:287:12: undefined: loadOwnerPrivateKey
cmd/agentvault/ownerkey_test.go:29:14: undefined: loadOwnerPrivateKey
cmd/agentvault/ownerkey_test.go:45:15: undefined: loadOwnerPrivateKey
cmd/agentvault/ownerkey_test.go:74:14: undefined: loadOwnerPrivateKey
cmd/agentvault/ownerkey_test.go:89:12: undefined: loadOwnerPrivateKey
FAIL sign-extension/tools/cmd/agentvault [build failed]
```

The required README and prompt anchors are green:

```text
$ cd go/tools && go test ./cmd/agentvault -run 'TestREADME|TestPROMPTS' -count=1 -v
--- PASS: TestREADMEContainsEveryDefaultRuleLabPrompt
--- PASS: TestREADME_RuleLabShowsApprovedTwoPhaseSequence
--- PASS: TestREADME_RuleLabIncludesRunnablePhaseBPolicyCommand
--- PASS: TestPROMPTSMarkdown_MirrorsPaymentAuthorizedAgentTasks
--- PASS: TestREADME_NoOwnerKeyExportOrSourceInstruction
--- PASS: TestREADME_ConnectedTwoTerminalJudgeStory
PASS
ok sign-extension/tools/cmd/agentvault 0.339s
```

The focused setup, config, and key-security suite passed all cases in Bash and
Zsh, including helper failure propagation, idempotent PATH, proxy preservation,
mode-`0600`, non-symlink enforcement, and ambient-key rejection:

```text
$ cd go/tools && go test ./cmd/agentvault -run 'Test(SetupScript|UseChain|LoadOwnerPrivateKey|ServiceScripts)' -count=1 -v
--- PASS: TestLoadOwnerPrivateKey_RejectsUnsafeFiles
--- PASS: TestLoadOwnerPrivateKey_IgnoresAmbientDeploymentKey
--- PASS: TestServiceScriptsScrubOwnerKeyAfterLoadingEnv
--- PASS: TestSetupScript_SourcedFromBashComposesHelpersAndExportsPath
--- PASS: TestSetupScript_SourcedFromZshComposesHelpersAndExportsPath
--- PASS: TestSetupScript_StopsAtFailingHelper
--- PASS: TestSetupScript_RerunDoesNotDuplicatePathEntry
--- PASS: TestUseChain_Coston2CreatesOwnerOnlyEnvAndProxyConfig
--- PASS: TestUseChain_Coston2PreservesExistingProxyConfig
PASS
ok sign-extension/tools/cmd/agentvault 0.855s
```

Actual installer smoke, using a fresh external bin directory:

```text
Installed agentvault and agentvault-mcp in /var/folders/.../tmp.qCM61UN7hz
export PATH="/var/folders/.../tmp.qCM61UN7hz:$PATH"
-rwxr-xr-x ... agentvault
-rwxr-xr-x ... agentvault-mcp
```

Actual `use-chain.sh` smoke in a clean fixture, without reading or modifying the
Owner's working-tree `.env`:

```text
[use-chain] copied .env.coston2.example → .env
[use-chain] created config/proxy/extension_proxy.coston2.docker.toml
[use-chain] mode=deployed
[use-chain] CHAIN_URL=https://coston2-api.flare.network/ext/C/rpc
[use-chain] SIMULATED_TEE=true
[use-chain] LANGUAGE=go
.env mode=600
proxy config=created
DEPLOYMENT_PRIVATE_KEY=
```

Full regression and packaging evidence:

```text
$ cd go/tools && go test ./... -count=1
ok sign-extension/tools/cmd/agentvault 37.336s
ok sign-extension/tools/cmd/agentvault-gateway 0.821s
ok sign-extension/tools/cmd/agentvault-mcp 0.638s
... all remaining tested packages PASS; exit_code=0

$ bash scripts/test-checkpoint1-packaging.sh
PASS: checkpoint-1 cloneable-package fixtures

$ bash -n scripts/setup.sh scripts/use-chain.sh scripts/start-services.sh scripts/stop-services.sh scripts/build-image.sh
$ zsh -n scripts/setup.sh
$ git diff --check
$ git diff --stat -- contracts/ go/pkg/x402/ go/internal/extension/
# no output from all four commands
```

## Owner monitor legibility pass + SIMULATED disclosure relocation (2026-08-14)

Spec: `docs/superpowers/specs/2026-08-14-owner-monitor-legibility-design.md`.
Test-first, red-first (TDD skill): every new/rewritten assertion in
`monitor_test.go`/`up_test.go`/`mcpconfig_test.go`/`prompts_test.go` was
watched failing (missing symbols `truncateMonitorID`/`monitorDivider`/
`monitorColor`/`ansiAmber` etc., or a banner-count assertion still pinned to
the old value) before `monitorview.go`, the `monitor.go` render rewrite, and
the `main.go`/`up.go` disclosure relocation were implemented.

**Rendering.** `monitor.go`'s `renderMonitorHeader`/`renderMonitorRecord` now
emit a bordered panel header (vault balance, policy epoch, pause, active
machine, retention, policy acceptance — the last two kept verbatim:
`policy acceptance: UNKNOWN` and `latest 256 local attempts`) and per-attempt
labeled blocks via a new `writeMonitorBlock` helper (`monitorview.go`):
status glyph + label, full `attempt_id`/`instruction_id` each on their own
line (truncation is additive eye-sugar only — `truncateMonitorID`), labeled
detail lines, and a trailing `monitorDivider`. Verify-before-decrypt
ordering (ONB-16), journal I/O, chain reads, and the append-only poll loop
in `runMonitor` are byte-identical to before this task.

**Color.** `monitorColor` (package-level, mirrors `output.go`'s `jsonOutput`)
is set once in `runMonitorCmd` from `monitorColorEnabled` — real `*os.File`
+ `term.IsTerminal` + `NO_COLOR` unset. DECLINED renders red, AUTHORIZED
renders **amber, never green** (an authorized result is not proof of
payment), VERIFIED (envelope) is muted green, everything else is dim. Tests
run with a `bytes.Buffer` (`monitorColor` defaults false) for deterministic
substring assertions; `TestMonitor_AuthorizedIsAmberNotGreen` forces
`monitorColor = true` to prove the status token itself is amber, not green,
and never emits `PAID`.

**Disclosure relocation (ONB-12, amended).** Removed `main.go`'s
`PersistentPreRunE` (previously printed `simulatedBanner` to stderr before
every subcommand). `up.go`'s `runUpCmd` now prints the full
`simulatedBanner` explicitly and unconditionally as its first line (before
preflight, before `--check`, before any failure path) — the spec's
"up trap": since `up` inherited the disclosure from the now-deleted global
hook, it had to gain its own explicit print or lose the disclosure entirely.
The help template (`main.go`'s `root.SetHelpTemplate`) is untouched. README
disclosure (line 3) is untouched.

Test command + full pass output:

```text
$ cd go/tools && go test ./cmd/agentvault/ -run 'TestMonitor|TestCommandTree_HasMonitor|TestBanner|TestUp_|TestRunMCPConfigCmd_EndToEnd|TestPrompts' -v
--- PASS: TestMonitor_HeaderOmitsSimulatedButKeepsMonitorContext
--- PASS: TestMonitor_DeclineShowsSameAttemptAndVerifiedDetail
--- PASS: TestMonitor_DeclinedGoldenBlock
--- PASS: TestMonitor_FullIDsAlwaysPresentEvenTruncatedForDisplay
--- PASS: TestMonitor_DividerBetweenRecords
--- PASS: TestMonitor_VerifiesBeforeDecrypt
--- PASS: TestMonitor_WrongEnvelopeDoesNotDecrypt
--- PASS: TestMonitor_WrongInstructionIDDoesNotDecrypt
--- PASS: TestMonitor_CurrentMachineMismatchDoesNotDecrypt
--- PASS: TestMonitor_ZeroOrUnavailableMachineDoesNotDecrypt
--- PASS: TestMonitor_CorruptRecordIsUnavailableAndOthersContinue
--- PASS: TestMonitor_VerifiedButUndecryptableShowsNoPartialDetail
--- PASS: TestMonitor_DefaultDecryptUsesOwnerMonitorKey
--- PASS: TestMonitor_AuthorizedDoesNotClaimPaid
--- PASS: TestMonitor_AuthorizedIsAmberNotGreen
--- PASS: TestMonitor_RendersRetainedRecordsThenFollows
--- PASS: TestCommandTree_HasMonitor
--- PASS: TestBanner_Present (all --help surfaces)
--- PASS: TestBanner_PresentOnHelpCommandRoutes
--- PASS: TestPrompts_* (5 tests, incl. runtime-banner-absent assertion)
--- PASS: TestUp_* (18 tests, incl. new TestUp_BannerAlwaysPrintedOnRuntime)
--- PASS: TestRunMCPConfigCmd_EndToEnd (runtime-banner-absent assertion)
PASS
ok  	sign-extension/tools/cmd/agentvault	0.532s

$ go vet ./...
(clean, no output)

$ go test ./cmd/agentvault/... -count=1
FAIL — same 4 pre-existing README-doc failures as this task's baseline
(TestREADME_OnboardingClaimsMatchCommands, TestREADME_OwnerAndAgentLifecycle,
TestREADME_NoOwnerKeyExportOrSourceInstruction,
TestREADMEAndAuthority_HealthDoesNotClaimPolicyAcceptance) — unrelated
in-flight README work already dirty in the tree before this task started;
zero new regressions.

$ git diff --stat -- contracts/ go/pkg/x402/ go/internal/extension/
# no output — frozen spine untouched
```

Real-TTY visual smoke (captured via `script`, running the compiled test
binary directly so `os.Stdout` is the real pty fd — `go test`'s own stdout
plumbing is a pipe, not a passthrough, so `go test -v` alone under-reports
`term.IsTerminal`): header panel, a red `DECLINED` block, and an amber
`AUTHORIZED` block, both with a muted-green `VERIFIED` envelope sub-label
and no `PAID` anywhere —

```text
┌─ AgentVault Owner monitor ─────────────────────────────────────────
│ vault balance:  4200000 atomic USDT0
│ policy epoch:   7
│ pause:          false
│ active machine: 0x91B2bD10A006dB2178cc25C7C28A6486B59E4231 (current pin; historical rotation verification deferred)
│ retention: latest 256 local attempts
│ policy acceptance: UNKNOWN — not retained by the demo monitor
└──────────────────────────────────────────────────────────────────
[red]●[/red] [red]DECLINED[/red]  attempt 001122334455…
    attempt_id:     00112233445566778899aabbccddeeff
    instruction_id: 0x0000000000000000000000000000000000000000000000000000000000001234
    envelope: [green]VERIFIED[/green] signer=0x91B2...E4231 current_machine=0x91B2...E4231
    observed_at: 0001-01-01T00:00:00Z
    rule fired: max_per_payment
    amount: usd=1.25 payTo=0x000000000000000000000000000000000000bEEF
    timestamp: 1786528800
────────────────────────────────────────────────────────────────────
[amber]●[/amber] [amber]AUTHORIZED[/amber]  attempt ffeeddccbbaa…
    attempt_id:     ffeeddccbbaa99887766554433221100
    instruction_id: 0x0000000000000000000000000000000000000000000000000000000000005678
    envelope: [green]VERIFIED[/green] signer=0x91B2...E4231 current_machine=0x91B2...E4231
    settlement=UNVERIFIED — authorization is not proof of payment
────────────────────────────────────────────────────────────────────
```

(ANSI color tags bracketed above for readability; the actual captured output
carries real `\x1b[31m`/`\x1b[33m`/`\x1b[32m`/`\x1b[0m` escapes.) The smoke
harness (`zzvisualsmoke_test.go`) was a temporary, un-committed scratch test
— deleted after capture, not part of the deliverable.

`agentvault up` / `--help` / disclosure confirmation:

```text
$ AGENTVAULT_TEST_HELPER=up-banner-empty-path PATH=<empty> HOME=<temp> ./agentvault.test up --check
SIMULATED demo on Coston2 testnet — confidentiality and hardware attestation are simulated; ...
agentvault up: prerequisites NOT met
...
```

`agentvault up`, every `--help` surface, and README line 3 all print the
full disclosure; `agentvault mcp-config` / `agentvault prompts` runtime
output (both asserted in tests) print it zero times.

ONB-12 diff (`docs/REQUIREMENTS.md`):

```diff
-**ONB-12** *(ubiquitous)* Every `agentvault` command and the getting-started doc shall lead with the SIMULATED + testnet disclosure and shall make no claim of REAL confidentiality or hardware attestation. [D — §14 banned claims] — Trace: 7.7; DM-01/02
+**ONB-12** *(ubiquitous, amended 2026-08-14)* `agentvault up`, the getting-started doc, and every command's `--help` shall lead with the SIMULATED + testnet disclosure and shall make no claim of REAL confidentiality or hardware attestation; other subcommands' runtime output need not repeat it. [D — §14 banned claims] — Trace: 7.7; DM-01/02
```

DM-02 unchanged (per spec §4 — it never claimed "every command").

**Limitations.** The header panel's box-drawing/alignment is fixed-width
ASCII/UTF-8, not terminal-width-responsive — acceptable for a demo MVP per
spec §3 ("no ASCII-fallback needed for the demo"). Color detection only
recognizes a real `*os.File` on `cmd.OutOrStdout()`; a wrapped/piped writer
(e.g. through `tee`) is treated as non-TTY, which is the conservative
(color-off) default. This work is monitor/main/up-only within
`go/tools/cmd/agentvault/`; `contracts/`, `go/pkg/x402/`, and
`go/internal/extension/` have an empty diff — confirmed above.

This work is ONB-only. `contracts/`, `go/pkg/x402/`, and
`go/internal/extension/` have an empty diff. No push was performed.

## Owner monitor legibility — Follow-up v2: suppress transient/redundant rows (2026-08-14)

Spec: `docs/superpowers/specs/2026-08-14-owner-monitor-legibility-design.md` §6b.
Test-first, red-first (TDD skill): `renderMonitorRecord`'s signature changed
from `func(...)` to `func(...) bool` — the new tests
(`TestRenderMonitorRecord_PendingHeldNotRendered`,
`TestRenderMonitorRecord_TerminalMissingResponseStillRendersUnavailable`,
`TestRunMonitor_HoldsPendingUntilTerminalThenRendersOnce`) were added first
and confirmed red via `go vet` (`(no value) used as value` — the compile
failure proved the tests were exercising code that didn't exist yet), then
`monitor.go` was changed to green them.

**PRIMARY fix.** `renderMonitorRecord` now returns `bool` — whether it
rendered a terminal (final) block:
- `record.State != ownerjournal.StateTerminal` → returns `false` and writes
  **nothing** (previously wrote a gray `UNAVAILABLE … (state=PENDING)`
  block). A still-in-flight attempt is held silently until it resolves.
- Corrupt/missing (`entry.Err != nil || entry.Record == nil`) and
  terminal-but-missing-`ActionResponse` records still render `UNAVAILABLE`
  immediately and return `true` — they can never resolve further, so
  holding them would drop them permanently rather than defer them (this
  edge case wasn't explicitly in the spec's failure mode but falls out of
  the same "terminal" reasoning; guarded by its own test above).
- Every terminal outcome (`AUTHORIZED`/`DECLINED`/`UNVERIFIED`) is
  unchanged and still returns `true`.

`runMonitor`'s loop replaced the old `seen map[string]string` fingerprint
dedup (which re-rendered an attempt whenever its journal fingerprint changed
— exactly the PENDING→terminal transition bug) with a `renderedTerminal
map[string]bool` keyed by `attempt_id`, set only when `renderMonitorRecord`
reports `true`. `monitorEntryFingerprint` (now unused) was deleted rather
than left as dead code. Verify-before-decrypt ordering, journal I/O, chain
reads, and the append-only nature of the poll loop are untouched.

Test command + full pass output:

```text
$ cd go/tools && go test ./cmd/agentvault/ -run 'TestMonitor|TestCommandTree_HasMonitor|TestOwnerKeyLoader|TestRenderMonitorRecord|TestRunMonitor' -v -count=1
--- PASS: TestCommandTree_HasMonitor
--- PASS: TestMonitor_HeaderOmitsSimulatedButKeepsMonitorContext
--- PASS: TestMonitor_DeclineShowsSameAttemptAndVerifiedDetail
--- PASS: TestMonitor_DeclinedGoldenBlock
--- PASS: TestMonitor_FullIDsAlwaysPresentEvenTruncatedForDisplay
--- PASS: TestMonitor_DividerBetweenRecords
--- PASS: TestMonitor_VerifiesBeforeDecrypt
--- PASS: TestMonitor_WrongEnvelopeDoesNotDecrypt
--- PASS: TestMonitor_WrongInstructionIDDoesNotDecrypt
--- PASS: TestMonitor_CurrentMachineMismatchDoesNotDecrypt
--- PASS: TestMonitor_ZeroOrUnavailableMachineDoesNotDecrypt (zero, unavailable)
--- PASS: TestMonitor_CorruptRecordIsUnavailableAndOthersContinue
--- PASS: TestMonitor_VerifiedButUndecryptableShowsNoPartialDetail
--- PASS: TestMonitor_DefaultDecryptUsesOwnerMonitorKey
--- PASS: TestMonitor_AuthorizedDoesNotClaimPaid
--- PASS: TestMonitor_AuthorizedIsAmberNotGreen
--- PASS: TestRenderMonitorRecord_PendingHeldNotRendered
--- PASS: TestRenderMonitorRecord_TerminalMissingResponseStillRendersUnavailable
--- PASS: TestRunMonitor_HoldsPendingUntilTerminalThenRendersOnce
--- PASS: TestMonitor_RendersRetainedRecordsThenFollows
--- PASS: TestOwnerKeyLoaderIgnoresAmbientEnvironment
PASS
ok  	sign-extension/tools/cmd/agentvault	0.243s

$ go vet ./...
(clean, no output)

$ git diff --stat -- contracts/ go/pkg/x402/ go/internal/extension/
# no output — frozen spine untouched
```

**Deterministic single-render proof (in place of a live re-run).** This
chat had no running enclave/Coston2 rule-lab session to capture a live
side-by-side Owner/Agent terminal render against. Rather than fabricate
one, `TestRunMonitor_HoldsPendingUntilTerminalThenRendersOnce` reproduces
the exact reported bug mechanically: the same `attempt_id` is served first
as `StatePending` (no `ActionResponse`) on poll 1, then as its
`StateTerminal`/`StatusDeclined` outcome on poll 2 — asserting zero
`state=PENDING` output, the `DECLINED` block present, and `monitorDivider`
counted exactly once (one rendered block for the one attempt). This is the
same transition the live monitor makes when an attempt moves from in-flight
to resolved; a live capture should be taken on the next rule-lab run to
confirm end-to-end, but the code path locking the row-for-row contract is
proven here.

ONB-16 diff (`docs/REQUIREMENTS.md`):

```diff
 For the demo MVP, a retained response from before `activeMachine` rotation shall remain `UNVERIFIED` rather than reconstructing machine history.
+The monitor shall hold a non-terminal (in-flight) journal record and render it only once it reaches a terminal outcome — it shall not render an interim in-flight block — while a corrupt or missing record shall still render `UNAVAILABLE` immediately, since it cannot resolve further.
 The monitor shall not call this detail model reasoning and shall not treat FCC authorization as verified settlement. [D] — Trace: 2.3; 7.5; ENC-17/18; DASH-14
```

DM-02 unaffected (per spec §6b).

**SECONDARY (journal scoping) — DEFERRED, escalating rather than guessing.**
Investigated: the Owner journal path is not vault-scoped. The monitor reads
a fixed `~/.agentvault/events` (`monitor.go`'s `runMonitorCmd`), and the
gateway writer's directory comes from the `AGENTVAULT_JOURNAL_DIR`
environment variable, which `scripts/agentvault-up.sh:519` defaults to that
same fixed `$HOME/.agentvault/events` regardless of which vault is
deployed. Making this vault-scoped (e.g. namespacing by `inst.Vault`) means
changing the **writer's** directory contract — `agentvault-gateway`'s
`journalDir := requireEnv("AGENTVAULT_JOURNAL_DIR")` and the shell script
that sets that env var before launching the gateway — not just the
monitor's read path. Per the spec's explicit escalation instruction
("Escalate rather than guess if journal scoping touches the writer/spine"),
this is deferred rather than attempted as a "small" change in this pass:
it's a cross-process contract change (gateway env var + up-script + monitor
read path), not a monitor-local fix, and redefining it inline risks a
silent behavior change to a running deployment's journal location.
**Doc note (in place of a code fix):** a fresh AgentVault instance — a new
`~/.agentvault` home or a machine that has never run a prior deployment —
will not show cross-machine `UNVERIFIED … does not match current active
machine` rows, since there is no stale journal to inherit; a re-deploy onto
a machine that previously ran a different vault instance will still show
them until journal scoping is implemented as its own scoped task. The
ONB-16 `UNVERIFIED` label itself was not touched or hidden as a shortcut.

## Owner monitor — human balance + `--since-start` (2026-08-14)

Two presentation refinements, test-first (TDD skill), building on §6b.

**Change 1 — human-readable vault balance.** `renderMonitorHeader`'s
`vault balance` field now uses `formatUSDT0(balance)+" USDT0"` (the same
six-decimal renderer `fund` already uses) instead of `balance.String()+"
atomic USDT0"`. The `UNAVAILABLE` chain-read-failure path is untouched — it
never calls `formatUSDT0`, guarded by its own new test.
`TestMonitor_HeaderOmitsSimulatedButKeepsMonitorContext`'s balance assertion
was rewritten from the raw atomic literal (`"4200000"`) to
`formatUSDT0(big.NewInt(4200000))+" USDT0"` (`"4.20 USDT0"`), plus a
negative assertion that `"atomic USDT0"` no longer appears anywhere in the
header.

**Change 2 — `--since-start` flag.** `newMonitorCmd` gained
`cmd.Flags().Bool("since-start", false, …)` (cobra pattern matches
`up.go`'s `--check`/`--reuse`). `runMonitorCmd` reads it and threads it into
`runMonitor`, which gained a `sinceStart bool` parameter (before
`pollInterval`). When `sinceStart` is true, `runMonitor` does one extra
`source()` read before entering the render loop and marks every attempt_id
already present as permanently rendered in the same `renderedTerminal` map
the §6b terminal-dedup already used — composing cleanly with, not
duplicating, that logic. Because the journal is append-only, those
attempt_ids stay in every later `source()` read, but the map already marks
them done, so they never render even once they resolve to a terminal
outcome. `renderMonitorHeader` also gained the `sinceStart` parameter: the
retention line switches from `"latest 256 local attempts"` to `"session
only — attempts observed after this run started"` — never both, and the
flag defaults to `false` so unflagged behavior (retained-then-follow) is
unchanged, locked by the existing `TestMonitor_RendersRetainedRecordsThenFollows`
staying green with an explicit `false` argument added.

Red-first: adding the `sinceStart`/`bool` parameters to
`renderMonitorHeader`/`runMonitor` broke every existing call site at
compile time first (`go vet` failure: "too many arguments in call to
renderMonitorHeader") before `monitor.go` was changed to match the new
tests' calling convention.

New tests: `TestMonitor_HeaderUnavailableBalanceUnaffectedByHumanFormat`,
`TestMonitor_HeaderSinceStartShowsSessionOnlyRetention`,
`TestMonitorCmd_HasSinceStartFlag` (flag exists, default `false`, usage
mentions "backlog"), `TestRunMonitor_SinceStartSkipsBacklogRendersOnlyNewAttempts`
(seeds a backlog attempt present from startup + a new attempt appearing on
a later poll; asserts the backlog attempt never renders, the new one does,
and exactly one block total).

Test command + full pass output:

```text
$ cd go/tools && go test ./cmd/agentvault/ -run 'TestMonitor|TestCommandTree_HasMonitor|TestOwnerKeyLoader|TestRenderMonitorRecord|TestRunMonitor' -v -count=1
--- PASS: TestCommandTree_HasMonitor
--- PASS: TestMonitor_HeaderOmitsSimulatedButKeepsMonitorContext
--- PASS: TestMonitor_HeaderUnavailableBalanceUnaffectedByHumanFormat
--- PASS: TestMonitor_HeaderSinceStartShowsSessionOnlyRetention
--- PASS: TestMonitorCmd_HasSinceStartFlag
--- PASS: TestMonitor_DeclineShowsSameAttemptAndVerifiedDetail
--- PASS: TestMonitor_DeclinedGoldenBlock
--- PASS: TestMonitor_FullIDsAlwaysPresentEvenTruncatedForDisplay
--- PASS: TestMonitor_DividerBetweenRecords
--- PASS: TestMonitor_VerifiesBeforeDecrypt
--- PASS: TestMonitor_WrongEnvelopeDoesNotDecrypt
--- PASS: TestMonitor_WrongInstructionIDDoesNotDecrypt
--- PASS: TestMonitor_CurrentMachineMismatchDoesNotDecrypt
--- PASS: TestMonitor_ZeroOrUnavailableMachineDoesNotDecrypt (zero, unavailable)
--- PASS: TestMonitor_CorruptRecordIsUnavailableAndOthersContinue
--- PASS: TestMonitor_VerifiedButUndecryptableShowsNoPartialDetail
--- PASS: TestMonitor_DefaultDecryptUsesOwnerMonitorKey
--- PASS: TestMonitor_AuthorizedDoesNotClaimPaid
--- PASS: TestMonitor_AuthorizedIsAmberNotGreen
--- PASS: TestRenderMonitorRecord_PendingHeldNotRendered
--- PASS: TestRenderMonitorRecord_TerminalMissingResponseStillRendersUnavailable
--- PASS: TestRunMonitor_HoldsPendingUntilTerminalThenRendersOnce
--- PASS: TestMonitor_RendersRetainedRecordsThenFollows
--- PASS: TestRunMonitor_SinceStartSkipsBacklogRendersOnlyNewAttempts
--- PASS: TestOwnerKeyLoaderIgnoresAmbientEnvironment
PASS
ok  	sign-extension/tools/cmd/agentvault	0.386s

$ go vet ./...
(clean, no output)

$ go test ./... -count=1
FAIL — same 5 pre-existing README-doc failures as this task's baseline
(TestREADME_OnboardingClaimsMatchCommands, TestREADME_OwnerAndAgentLifecycle,
TestREADME_NoOwnerKeyExportOrSourceInstruction,
TestREADME_ConnectedTwoTerminalJudgeStory,
TestREADMEAndAuthority_HealthDoesNotClaimPolicyAcceptance) — unrelated
in-flight README work already dirty in the tree before this task started;
zero new regressions.

$ git diff --stat -- contracts/ go/pkg/x402/ go/internal/extension/
# no output — frozen spine untouched
```

Captured renders (`renderMonitorHeader` called directly against a fake
chain reader with `balance: big.NewInt(1000000)`, `epoch: 7`, via a
temporary scratch test deleted after capture — not part of the deliverable):

```text
--- header, sinceStart=false ---
┌─ AgentVault Owner monitor ─────────────────────────────────────────
│ vault balance:  1.00 USDT0
│ policy epoch:   7
│ pause:          false
│ active machine: 0x91B2bD10A006dB2178cc25C7C28A6486B59E4231 (current pin; historical rotation verification deferred)
│ retention: latest 256 local attempts
│ policy acceptance: UNKNOWN — not retained by the demo monitor
└──────────────────────────────────────────────────────────────────
--- header, sinceStart=true ---
┌─ AgentVault Owner monitor ─────────────────────────────────────────
│ vault balance:  1.00 USDT0
│ policy epoch:   7
│ pause:          false
│ active machine: 0x91B2bD10A006dB2178cc25C7C28A6486B59E4231 (current pin; historical rotation verification deferred)
│ retention: session only — attempts observed after this run started
│ policy acceptance: UNKNOWN — not retained by the demo monitor
└──────────────────────────────────────────────────────────────────
```

`agentvault monitor --help`:

```text
$ agentvault monitor --help
SIMULATED demo on Coston2 testnet — confidentiality and hardware attestation are simulated; a compromised host could forge up to the deposited balance. The Vault checks, replay/window, pause, and Owner exit hold in both modes.

Watch verified Owner-only payment outcomes.

Usage:
  agentvault monitor [flags]

Flags:
  -h, --help          help for monitor
      --since-start   render only attempts observed after this monitor run starts, skipping the retained backlog

Global Flags:
      --json   emit machine-readable JSON instead of human-readable text
```

**Limitations.** Both changes are `go/tools/cmd/agentvault/monitor.go` +
`monitor_test.go` only (`monitorview.go`, `main.go` untouched — the flag is
defined directly in `newMonitorCmd`, matching the existing
`up.go`/`owner.go`/`mcpconfig.go` per-command flag pattern rather than a
`main.go` persistent flag, since it's monitor-specific). `--since-start`
costs one extra `source()` call at startup versus the default path; this is
a local journal read (not a chain/network call) and is the same cost model
the retained-then-follow path already pays on its first `render()` call.
No live rule-lab capture was taken in this chat (no running enclave/Coston2
session available); the `renderMonitorHeader` captures above are the real
render function against a fake chain reader, and
`TestRunMonitor_SinceStartSkipsBacklogRendersOnlyNewAttempts` exercises the
full `runMonitor` poll-loop path end-to-end at the unit level.
