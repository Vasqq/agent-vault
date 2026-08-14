# Standard-x402 / EIP-1271 go-live — the agent pays a standard x402 endpoint (Coston2)

**Status:** DONE (2026-07-30). The deterministically-proven stock-x402 core is LIVE on
Coston2. An AgentVault agent pays a **standard x402 / EIP-3009** endpoint **non-custodially**,
with the fund-holding Vault paying as an **EIP-1271** signer — money moving on-chain through
`X402Facilitator → SettlementUSDT0.transferWithAuthorization → AgentVault.isValidSignature`.
Both rungs landed:

- **Fixture (direct facilitator):** 1.00 deposit → three 0.12 settlements → fourth flat-declined
  by ONLY the budget-window rule, **no fee**. Balance `1.00 → 0.64`, vendor `0 → 0.36`.
- **HTTP-402 (the pivot's headline):** the agent drove Flare's **unmodified reference x402
  server**, discovered a real `402 Payment Required`, paid it, and got the gated data
  (`402 → X-PAYMENT → 200 + data`). `0.10` settled vault→payee, no fee.

**Honest-claim: SIMULATED (`MODE=1`) + a SIMULATED `SettlementUSDT0` (name "Mock USDT0", 6
dec).** The authorization signer is the **real registered `activeMachine`** and the identity
closure is genuine (recovered signer == pinned `activeMachine` == proxy `/info` teeId). The
fourth decline is caused by the **actual budget-window rule** (single-cause), verified by the
owner-decrypted detail, not asserted. **No protocol fee anywhere** (§O-D; facilitator
`feeBps == 0`). Flare's reference `X402Facilitator` and reference x402 server are used
**UNMODIFIED**; the only patched contract is the token (the one-line OZ `SignatureChecker`
swap — the OWNED half of API-10).

## Deployed addresses (Coston2, chainId 114)

| Thing | Address | Deploy tx |
|-------|---------|-----------|
| **SettlementUSDT0** (SIMULATED, 6 dec, patched token) | `0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8` | `0x723be7e9f3e5f7b9aff9e3abf8fd1972d40e0c06d9251dac4b455ac69bd0ff27` |
| **AgentVault** (EIP-1271 payer) | `0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C` | `0x536b306a118adef08e0cf84942e468d45fd8d9aeae7d6c08be67e5d9e2554c86` |
| **X402Facilitator** (Flare ref, UNMODIFIED, feeBps 0) | `0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3` | `0x823a31d886c9f42df21e9b088ec2212b7052bf82438a21f32fd4a9fdb07cb05c` |
| Extension id (Vault-owned) | **65848** (`0x10138`) — InstructionsSender = the Vault | (register-extension) |
| TEE machine (teeId, PRODUCTION) | `0x5000fbf0E824c19d3c99812007cDc5823dEB0510` | (register-tee) |
| Diamond (FlareTeeManager, ext+machine registry) | `0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE` | — |
| Owner / deployer / server settle-relay / vendor | `0xA0A7…35c788` / vendor `0x2222…2222` | — |

**Config txs:** `initialize(owner)` `0x9fdc269296ffb0ca0feea8e286e7d9c4f9fba918e43d74d02c5db6d87d10d2ab`;
`setExtensionId(65848)` `0x761b69c2883ba404edd3ce408806aa7cebf21d80da3b9f871e955bbb74371253`;
`facilitator.addSupportedToken` `0xdadb0e9257d948553745afea1394cd1587e3d80b83178f80b4eed76ae35115eb`;
`setActiveMachine` `0x023307c4f62bfcd0ad6e52cee90821f710ceb72ddbfa5b95d29d05db56533b59`.

**Token-domain alignment (the load-bearing gotcha) — VERIFIED before the first settle.**
The enclave signs the EIP-3009 authorization over the settlement TOKEN's EIP-712 domain. The
agent/enclave domain separator (`EIP712Domain("Mock USDT0","1",114,token)`) was independently
recomputed and equals the token's on-chain `DOMAIN_SEPARATOR()`:
`0xd1f078046d97845d2de3b6620a7a4b37758acadec33c8ce3307c8b956512f0d6`. The `x402-demo` /
`x402-http-agent` drivers also assert this at Step 0 and halt before spending on any mismatch.

## One-command demos (for Liam)

Prereqs: the live stack is up (`./scripts/start-services.sh --chain coston2`), the machine is
PRODUCTION and pinned as the Vault's `activeMachine`, and the node has been up past the 300s
ENC-10 quarantine. `config/coston2/x402-demo.env` carries the three deployed addresses.

**Fixture (direct facilitator — the demo-proven rung):**
```bash
./scripts/x402-demo.sh
```
Fetches the enclave key → mints+deposits 1.00 → `setPolicy` (max 0.15, budget 0.40,
allowlist=[vendor], rate 4) → four `requestPayment` rounds. For each pass the enclave
machine-signs the EIP-3009 auth (`POST /sign` over the preimage); the driver decrypts the
reply-key result via `go/pkg/x402`, builds the standard X-PAYMENT, and settles through
`facilitator.settlePayment`. First three 0.12 settle; the fourth is a flat DECLINED (the
owner-monitor decrypts `budget-window`). Asserts exactly 3 settles + a single-cause decline +
balance `1.00 → 0.64` (no fee).

**HTTP-402 (the agent pays a REAL x402 server end-to-end):**
```bash
# 1. Bring up Flare's reference server (unmodified) with OUR on-chain addresses:
cd ../flare-hardhat-starter && npx --yes yarn@1.22.22 install --frozen-lockfile
X402_TOKEN_ADDRESS=0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8 \
X402_FACILITATOR_ADDRESS=0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3 \
X402_PAYEE_ADDRESS=0x2222222222222222222222222222222222222222 \
PRIVATE_KEY=<deployer> COSTON2_RPC_URL=https://coston2-api.flare.network/ext/C/rpc \
X402_PORT=3402 node_modules/.bin/ts-node scripts/x402/server.ts &
# 2. Drive the agent against it:
cd ../agent-vault && set -a && . ./.env && set +a && cd go/tools
go run ./cmd/x402-http-agent -vault 0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C \
  -usdt0 0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8 \
  -server http://localhost:3402 -path /api/premium-data
```
GET the resource → 402 with `accepts` terms → `setPolicy` for exactly those terms → enclave
authorizes → agent builds the standard base64 X-PAYMENT → re-GET with the header → the server
verifies + settles through the SAME facilitator → returns the paid data.

## Evidence

### Fixture run (Phase C, epoch 1) — mined on Coston2 2026-07-30

| Round | requestPayment tx | settle tx | result |
|-------|-------------------|-----------|--------|
| 1 | `0x932b2ef02f3417bb21bc6bdabd411e5aa706479d67821747515e6d24e2275f2a` | `0xafbc16cbb3dc600f9287ec4ad00eb2518595cb2fb2cf3464cf6394a75b743385` | **settled** 0.12 (1.00→0.88) |
| 2 | `0x3aeb02c87d7bdf66f7989aba494981981bc3fab3f719afc30a7e15f248eed781` | `0xcfdd92017056b6c684ce705cb271dbb593c2c709a97d6bd72496a6ea01559553` | **settled** (0.88→0.76) |
| 3 | `0xe9eded18e27ceef8da1c35bdcf87676da348f77a24d711f6db3f6cca00a241a4` | `0x5c55e180dfc002bde154faa6ee1dcf96df69fdb5ab0839e9e4ad6523e08942bd` | **settled** (0.76→0.64) |
| 4 | `0xaf987fccb01d1dfb94317ebb2e75aeee3927622db09cc9602eb65ff49567fa94` | — | **DECLINED — budget-window** |

- **SET_POLICY (epoch 1):** `0xadf1d39d1bfb8b492d4f5dce3384f17a98f2e19cfbc25ec4828630cc0e136fe2`
  (instructionId `0x3f7d721c922b3c8f2ae563a86e64c5cd37592519d3ec2e997cdd92dabb9155cd`); enclave
  accepted (status 1), `Vault.policyEpoch` → 1. Supporting: mint
  `0xcfe7fdaedb9b9a83c3f9c41eb2d778c06beb7f08507c61fdbbc0e74891da1f67`, approve
  `0x3ab8046fbffb42eac793397ececcccaf92ddfef83b60ee34b459e4656af39c79`, deposit
  `0x667a989a03e49c6133e8216d3d3e2b3c5da1a703dc7ad9ac8418b9c4b6eeda9a`.
- **Money moved, exactly 0.12, no fee:** settle #1 receipt shows the token `Transfer`
  vault→vendor of `0x1d4c0` (120000 = 0.12) and the facilitator `PaymentSettled(vault, vendor,
  120000)`; the `0x1000…002` logs are Flare's native gas-reward distribution, not a token fee.
  Independent reads after the run: `Vault.balance() = 640000`, `token.balanceOf(vendor) =
  360000`, `facilitator.feeBps() = 0`.
- **Fourth-decline asymmetry (ENC-17/18):** the agent sees `DECLINED` (log "payment declined",
  no reason); the owner-monitor decrypts `{ payTo: 0x2222…2222, usd: "0.12", failedRuleIds:
  ["budget-window"] }` — 0.36 + 0.12 = 0.48 > 0.40 budget (allowlist, max-per-payment, rate all
  pass). Real base64 X-PAYMENT headers were emitted each settling round (logged by the driver).

### HTTP-402 run (Phase D, epoch 2) — Flare reference server UNMODIFIED

- **SET_POLICY (epoch 2):** `0xc213a3a85171cddd58c0eb58d983f78a1af2822117126f4eb08e1874acbb8498`
  (allowlist=[payTo from the 402], max 0.15, budget 0.40, rate 4).
- **requestPayment:** `0x7f5dbddc779fb91afb6779b5c313b1a4626b6313cc4500143968d73bfc066ccf`.
- **settle (server → facilitator):** `0xe3eb90abd824edcdf5cee2e40658637f0674656da2c1c8137dd82ebdef267b34`
  — the reference server's own wallet relayed `facilitator.settlePayment`.
- **On-chain move:** `Vault.balance 640000 → 540000 (−100000 = 0.10, exact, no fee)`; payee
  `360000 → 460000`. The server returned HTTP 200 with the gated content (the "secret") and an
  `X-Payment-Response` header carrying the settle tx hash + paymentId.

## Live-ops runbook (the pivot deploy sequence — NOT stock pre-build.sh)

Stock `pre-build.sh` deploys `InstructionSender.sol`; the pivot needs the **AgentVault itself**
as the extension's registered `InstructionsSender` (its `setExtensionId` staticcall-verifies
this). Sequence:

1. `forge create` the token, the vault (`AgentVault(token, diamond, diamond)`), and the
   facilitator (`X402Facilitator(feeRecipient, 0)`); `facilitator.addSupportedToken(token)`.
2. `register-extension --instructionSender <VAULT>` → a fresh Vault-owned extension id.
3. `vault.initialize(owner)`; `vault.setExtensionId(<id>)`.
4. Write `config/extension.env` (VAULT_ADDRESS, EXTENSION_ID, INSTRUCTION_SENDER=VAULT,
   OWNER_ADDRESS, USDT0_ADDRESS, USDT0_DECIMALS=6, CHAIN_ID=114). **USDT0_NAME/USDT0_VERSION
   are intentionally omitted** — this file is BOTH bash-sourced by `start-services.sh` AND a
   docker `env_file`, and a value with a space ("Mock USDT0") is unsafe to quote consistently;
   the enclave `config.go` defaults already match the token.
5. `docker rmi agent-vault-extension-tee:latest` then `start-services.sh --chain coston2`
   (rebuilds the EIP-3009 handler; the `env_file` forwards the config; mints a new machine).
6. `post-build.sh` (register-tee → PRODUCTION; re-run until `status==2`);
   `vault.setActiveMachine(<teeId>)` (first pin — no pause needed).
7. Verify: `/info` teeId == `vault.activeMachine`; agent domain separator ==
   token `DOMAIN_SEPARATOR()`. Wait past the 300s ENC-10 quarantine, then run the demo.

## Gotchas hit this go-live

1. **Foundry auto-loads the repo `.env` (`CHAIN=coston2`)**, which is not a Foundry chain
   alias → every `forge create` / `cast` fails on `--chain`. `env -u CHAIN` does NOT help
   (forge re-loads `.env`). **Fix:** move `.env` aside for the duration (trap-restore) and pass
   the key explicitly. (Go tools are unaffected — they read `DEPLOYMENT_PRIVATE_KEY` from env.)
2. **`extension.env` is both bash-sourced and a docker `env_file`** → `USDT0_NAME=Mock USDT0`
   (unquoted space) breaks `source`. **Fix:** omit it; the enclave default matches (see step 4).
3. **The container is distroless (no `sh`)** → can't `docker compose exec`. **Fix:** read env
   via `docker inspect … .Config.Env`.
4. **`register-tee` read `status=1` on the first pass** → re-ran `post-build.sh` (idempotent) →
   `status=2`. The FTDC policy/epoch were aligned (5879==5879) so no availability-404 this run
   (it remains a transient risk during a reward-epoch rollover).
5. **`yarn` not installed** (Node 22 present) → `npx --yes yarn@1.22.22 install` for the
   reference server.
6. **The reference server's X-PAYMENT payload carries an extra `token` field** (a Flare
   convention beyond the bare §4 payload) → `x402-http-agent` builds a server-compatible payload
   that includes `token` (reusing the machine-signed auth from `go/pkg/x402.VerifyAndBuild`).

## Code delivered (additive — legacy path untouched)

- `go/tools/cmd/x402-demo` + `scripts/x402-demo.sh` — the rewired driver: agent role settles via
  `go/pkg/x402` + `facilitator.settlePayment` (no `Vault.settle`). Unit test
  `TestFacPayloadMatchesSignedAuth` proves the settled facilitator payload is byte-faithful to
  what the machine signed.
- `go/tools/cmd/x402-http-agent` — the standard HTTP-402 agent (`402 → X-PAYMENT → data`).
- `config/coston2/x402-demo.env`, updated `config/extension.env`.
- The legacy `go/tools/cmd/vault-demo` + `scripts/vault-demo.sh` (retired `Vault.settle` path)
  are left **byte-for-byte** as the committed fallback.

## Branded two-view demo (07-31 pitch) — DONE, live-validated 2026-07-30

The pre-recorded pitch render (docs/DEMO_STORYBOARD.md, North Star §12's seven beats). This is
**presentation only** — it enhances the *output* of the tested `x402-demo` driver; the payment
logic (`go/pkg/x402`, contracts, enclave) is byte-unchanged and every suite stays green.

**Two-view mechanism (chosen): ONE live run, two separable file streams.** The driver writes the
**Agent view** and the **Owner view** to two files, paced in lockstep by the single process
(`view.go` presenter). Capture side-by-side with two terminals each `tail -F`-ing one file,
started before the run; a third terminal runs the demo and carries the operator/zap log (ignored
in the edit). Rationale: it is genuinely one on-chain run (nothing faked/replayed), the two
streams stay perfectly synchronized because one process paces both, and neither view is polluted
by operator logs. The Agent view is **policy-blind** (never prints the cap, the rule, or the
decrypted overspend), so "declined — no reason given" is true; the Owner view carries the
decrypted `budget-window` reveal — the money-shot asymmetry.

**Commands (all self-contained; no reference HTTP server needed for this arc):**
```
Terminal A:  ./scripts/demo-view.sh agent          # clean Agent view (tail -F)
Terminal B:  ./scripts/demo-view.sh owner          # clean Owner view (tail -F)
Terminal C:  ./scripts/x402-demo-branded.sh        # the live run (reset→1.00, 3 PAID+decline, beat-6)
After:       ./scripts/validate-demo.sh            # the PASS/FAIL integrity log
```
Pacing is `PACE=<ms>` (default 1100). Views + `receipts.json` land in `demo-out/`. The run is
self-cleaning (beat-6 withdraws to 0, unpauses), so re-running reproduces cleanly.

**Live run evidence — Coston2, epoch 3, mined 2026-07-30** (same addresses table above):

| Round | requestPayment tx | settle tx | result |
|-------|-------------------|-----------|--------|
| 1 | `0x483f66db3ce6a7b7a08e050091025d47856d33a40ba85c212b02f7dc47da92d4` | `0x649818ace798c97d5eefea555aab0e050072854414c82d795979d213770a6ca2` | **settled** 0.12 (1.00→0.88) |
| 2 | `0xbb5609c25a27322abf7fcca0481c1eaf5c2625998c04a4efa3cc306cfef10662` | `0xcaad54048aaa65409089691af66e92830af6d1e48581686446aff6738b60fc61` | **settled** (0.88→0.76) |
| 3 | `0x5532417db70d34c015f815f7c24d0eff940caf7602709114af202b5a5cec6fdd` | `0x853b475012c79bff321581f6367207c032e56432087957eca93593b94597e256` | **settled** (0.76→0.64) |
| 4 | `0xdc5ccb8b6a5c9510db90b0c88508f65b334771c3f8121dec81085c1fb40e04d0` | — | **DECLINED — budget-window** (single cause; owner-decrypted `usd=0.12`, reaches 0.48 > 0.40) |

- SET_POLICY (epoch 3): `0xb720f7556f61442c5bcae83858fe7e17f4c90ce5716aec0a221489c1c13381c8`.
- **§12 beat 6 (owner exit), on-chain:** `pause` `0x305b0c932b11dd5d0558884419ae35f699fd54223a718daa99c603e651b4108a`
  → a fresh `requestPayment` **reverted while paused** (never submitted — instant fail) →
  `withdraw(0.64)` `0xc9e0b62bb2c47bf71068d674e62b0a2a6d4337e1f02ba976907c17473fb51a38`
  (Vault → 0) → `unpause` `0x23345c9c65256e59559b885e9c18c737841c8bd0791ed03da5c13e71a5c60ede`.

**`validate-demo.sh` — 14 PASS / 0 FAIL (live):** Foundry 59 + both Go modules green; protected
trees (`go/pkg/x402`, `contracts/`, `go/internal/extension`) byte-unchanged vs the pre-demo
baseline; `feeBps==0`; exactly 3 settlements each 0.12 vault→vendor with **one** token Transfer
(no fee) verified on-chain; 4th `requestPayment` mined yet no 4th settle; single-cause
`budget-window`; balance 1.00 → 0.64; verbatim §12 beat-7 close + SIMULATED + "not connected here"
present in both views; no banned connected-LLM claim; Agent view policy-blind.

**Two honesty calls (both §14-driven; flagged for the narration/edit):**
1. **Agent shows its own spend, not the cap.** The storyboard mockup drew `Budget used: $0.12 /
   $0.40` in the Agent terminal, but §14 (binding) makes the agent policy-blind — if it knew the
   `$0.40` cap it could deduce why the 4th failed, and "no reason given" would be a lie. The Agent
   view therefore shows `Spent so far: $0.12/$0.24/$0.36` (no cap); the `$0.40` budget and the
   decrypted `$0.48 > $0.40` live only in the Owner view. This *sharpens* the asymmetry.
2. **Fixture 402 framing.** This money-shot arc is the fixture driver (direct facilitator) — the
   only rung that produces the mandated 3-settle + budget-window-decline + 1.00→0.64. The Agent
   view renders `GET … 402 Payment Required — $0.12 (x402 exact/EIP-3009)` as the resource's x402
   `exact` terms; settlement goes through the **same `X402Facilitator`** the reference HTTP server
   uses, with the **real machine-signed base64 X-PAYMENT** (logged each round) — it simply omits
   the HTTP transport in front. The full live `402 → X-PAYMENT → data` HTTP round-trip is proven
   separately (Phase D above). The reference server was not required for this arc.

**Presentation-only diff (driver/scripts/docs/output — no payment logic):** enhanced
`go/tools/cmd/x402-demo/main.go` (guarded `-view demo` calls only; `-view plain` stays
byte-identical to the tested `x402-demo.sh` path) + new `view.go`/`view_test.go`/`demo.go`; new
`scripts/x402-demo-branded.sh`, `scripts/demo-view.sh`, `scripts/validate-demo.sh`,
`scripts/demo-baseline.sha256`. Not committed (tree left dirty).

## Branded two-view demo — REAL HTTP arc through Flare's UNMODIFIED server (07-31 pitch) — DONE, live 2026-07-30

The branded demo was reworked so the agent drives Flare's **UNMODIFIED reference x402 HTTP
server** end-to-end (docs/DEMO_STORYBOARD.md; North Star §12's seven beats), superseding the
earlier fixture-framed branded arc. It is **presentation + integration only** — the payment
logic (`go/pkg/x402`, contracts, enclave) is byte-unchanged (protected-tree hash check PASS)
and every suite stays green. The agent now: `GET → real 402 → the registered FCC machine
machine-signs the EIP-3009 auth → standard X-PAYMENT → the SERVER settles via the facilitator
→ 200 + the ACTUAL resource data`, three times; the fourth `GET → 402` is **DECLINED at the FCC
machine** by the private budget-window rule **before any X-PAYMENT is built** (the server never
sees a fourth payment). The Owner **verifies the native FCC result signature** (recovered
envelope signer == the pinned registered machine) **before** decrypting the owner-only block.

**Numbers reconciliation (binding honesty call):** Flare's reference server hardcodes
`premium-data` at **$0.10** (`server.ts` `BigInt(100000)`), not env-configurable. To keep the
server **literally unmodified** (a load-bearing §10/§14/§20 claim; `git diff` on `server.ts` is
empty), the demo adapts the **private policy** — **budget $0.35** instead of $0.40 — rather than
the vendor. The pattern is identical: three $0.10 pulls pass (`1.00 → 0.90 → 0.80 → 0.70`), the
fourth reaches **$0.40 > $0.35** and is declined single-cause by budget-window; the Owner then
`withdraw(0.70)`. The prior $0.12/$0.40/$0.48/0.64 figures were illustrative; the seven beats,
the agent-blind asymmetry, and all four judge-sentence elements are unchanged. **This is the
honest opposite of the earlier honesty-call #2**: the amount is no longer driver-chosen — it is
whatever the real 402 quotes, and the full `402 → X-PAYMENT → 200 + data` transport is live.

**Two-view mechanism (unchanged):** ONE live run; the driver writes the Agent view and the
Owner view to two files paced in lockstep; capture side-by-side with two `tail -F` terminals.
The Agent view is **policy-blind** (shows its own spend `$0.10/$0.20/$0.30`, never the budget,
the rule, or the reached-$0.40); the Owner view carries the machine identity + the decrypted
`budget-window` reveal.

**One command (self-cleaning): `./scripts/x402-demo-branded.sh`** — brings up the unmodified
reference server on `:3402` (via `scripts/x402-server.sh`, which asserts `server.ts` is
pristine), runs the arc, and tears the server down on exit. Live-run steps for Liam:
```
Terminal A:  ./scripts/demo-view.sh agent          # clean Agent view (tail -F), start FIRST
Terminal B:  ./scripts/demo-view.sh owner          # clean Owner view (tail -F), start FIRST
Terminal C:  ./scripts/x402-demo-branded.sh        # brings up server, runs, tears down
After:       ./scripts/validate-demo.sh            # the PASS/FAIL integrity log (17 checks)
```
Prereqs (same as the arc above): live stack up, machine PRODUCTION + pinned as `activeMachine`,
node past the 300s ENC-10 quarantine, reference-server deps installed (`ts-node`). Pacing is
`PACE=<ms>` (default 1100); optional `BUDGET`, `X402_PORT`, `X402_PATH`. Views + `receipts.json`
+ `server.log` land in `demo-out/`. The run is self-cleaning (beat-6 withdraws to 0, unpauses).

**Live run evidence — Coston2, epoch 4, mined 2026-07-30** (addresses in the table above):

| Round | requestPayment tx | settle tx (server → facilitator) | HTTP | result |
|-------|-------------------|----------------------------------|------|--------|
| 1 | `0x7fa00a75db42bdc0dd77979fe1deb55efab28c46fbcdefdaa9f472019cb271f8` | `0x2d6c0c63c309707ac4481f3c61c7b12f50b646cd0bd0a4bd7bd1ec838e03bf8e` | 200 | **settled** 0.10 (1.00→0.90) |
| 2 | `0x8b126e6458743d4f90ac203a091caf65c68da4550e976b8d061ea2517066fecb` | `0x9bbb716ffe4b6bf240bea2bd286c0bc6f8286bdcc91e7630ed8549b35a6d90c3` | 200 | **settled** (0.90→0.80) |
| 3 | `0xe94b2a5720be2aae74583ae07059f672b9dd9b16da2121475dbc4969170886bd` | `0xf0b1930c9be9b41a00b1fc77402e8b358f9e35d6087f3fa7e2ae20833b1434f5` | 200 | **settled** (0.80→0.70) |
| 4 | `0x69c36648bd123c97dfbe991405cd28da8792d1f8f98c746ffe132295e1c17463` | — (no X-PAYMENT built) | — | **DECLINED — budget-window** (owner-decrypted `usd=0.10`, reaches 0.40 > 0.35) |

- **SET_POLICY (epoch 4):** `0x5728307bc4a116c8dae237a4b4b8ee0ea34e3f684f69a95d2efa1954d4cfd870`
  (instructionId `0xdcb3bf50df406d534e8bcffc2cfb0fd0721381f0e1cb68fc47a5e082d5196a33`), enclave
  accepted; `Vault.policyEpoch → 4`. Budget $0.35, max $0.15, allowlist `[0x2222…2222]`, rate 4.
- **Sample 200 + data (round 1, from the unmodified server):**
  `{"message":"Premium data accessed successfully!","data":{"flarePrice":0.0234,"timestamp":…,"secret":"This is premium content only available after payment"},"paymentInfo":{"paymentId":"0x2010ba8a…","transactionHash":"0x9bbb716f…","amount":"100000"}}`
- **Machine identity (surfaced + verified):** `/info teeId == Vault.activeMachine == recovered
  native-result envelope signer == 0x5000fbf0E824c19d3c99812007cDc5823dEB0510`, registry status
  **PRODUCTION (2)** — re-read live by `validate-demo.sh`. On the 4th decline the driver
  reconstructed `Payload{TEE_ACTION_RESULT,114,ActionResult.Hash()}` under EIP-191 and recovered
  the machine signer BEFORE decrypting the block (§12 beat 5).
- **§12 beat 6 (owner exit), on-chain:** `pause` `0x364a929b8211d030fee193d3fe79b4c1f0ff5a8f86f4cbbe3090874345e7a8ab`
  → a fresh `requestPayment` **reverted while paused** (instant fail) → `withdraw(0.70)`
  `0xc7bbfea3e2b4e5df2e8bc9fbadf5be3758ed35e458eaf1cecb50566300b8cc06` (Vault → 0) → `unpause`
  `0x0c596fc35f2965c1a1a3114ec00d7dfca60375e5032cee47c1cdb425278b0e97`.

**`validate-demo.sh` — 17 PASS / 0 FAIL (live):** Foundry 59 + both Go modules green; protected
trees byte-unchanged; `feeBps==0`; exactly 3 settlements each 0.10 vault→vendor with one token
Transfer (no fee); 4th `requestPayment` mined yet no 4th settle; single-cause `budget-window`;
balance 1.00 → 0.70; verbatim §12 beat-7 + SIMULATED + "not connected here" in both views; no
banned connected-LLM claim; Agent view policy-blind — **plus the three new HTTP-arc checks:**
- **HTTP LOOP REAL** — the 3 successes each returned HTTP 200 + real resource data through the
  unmodified server.
- **DECLINE AT THE FCC MACHINE** — the 4th produced NO X-PAYMENT and NO 4th settle; the vendor
  received exactly 3×0.10; the decline was AgentVault's (budget), not the vendor's.
- **FCC MACHINE VERIFIED** — recovered envelope signer == pinned `activeMachine` == `/info`
  teeId (0x5000fbf0…), PRODUCTION (re-read on-chain: `activeMachine` + registry status 2).

**Captured views (color stripped) — the money-shot side-by-side (4th beat):**
```
AGENT                                          |  OWNER
▸ GET  …/api/premium-data … 402 — $0.10        |  ✓ Signer: registered Flare FCC machine 0x5000fbf0…  PRODUCTION · pinned
▸ Authorize via AgentVault … ✗ DECLINED        |  ✓ Verified native FCC result signature: recovered signer == pinned machine 0x5000fbf0…
▸ Agent: payment declined. No reason given.    |  ⚠ BLOCKED (owner-only, decrypted): the 4th payment would reach $0.40 > $0.35 budget.
  Task halted.                                 |     Rule: budget-window.  (allowlist, max-per-payment, rate all pass — single cause.)
```

**All four "sentence judges remember" elements shown:** (1) the Agent holds only a Credential
and signs nothing — its view never shows a key; (2) a REGISTERED FLARE FCC MACHINE enforces +
signs — teeId/PRODUCTION/pinned surfaced and the native result signature verified before trust;
(3) the Owner's PRIVATE four-rule policy decides — Agent gets a uniform decline, no reason; (4)
USDT0 leaves an Owner-controlled non-custodial Vault — Owner pause + unilateral `withdraw(0.70)`.

**Presentation-only diff (this rework):** `go/tools/cmd/x402-demo/main.go` (server-mode HTTP
round-trip + native-envelope verify + machine-identity surface; fixture path preserved for
`-server ""` / `-view plain`) + `view.go` (data / machine / signature-verify lines) +
`view_test.go` + `helpers_test.go` (envelope-recovery + server-payload unit tests) + `demo.go`
(receipts fields); new `scripts/x402-server.sh`; reworked `scripts/x402-demo-branded.sh` (server
lifecycle) + `scripts/validate-demo.sh` (server numbers + the 3 new checks); DEMO_STORYBOARD.md
numbers. `go/pkg/x402`, `contracts/`, `go/internal/extension` byte-unchanged. Not committed.

## Branded demo — pitch polish pass + PRE-LIVE policy (07-31) — DONE, live 20/20 PASS

A presentation/orchestration polish over the real-HTTP arc above (payment logic byte-unchanged;
protected-tree hash still PASS). Change-list A–E, all live-validated on Coston2 (epoch 6):

- **A/B — leaner honest-claim, same substance.** Dropped dev-traceability from the captured
  views: no `§NN` anywhere, no "HONEST CLOSE" label (the beat-7 line stays VERBATIM between the
  dividers), and the disclosure is trimmed to "This agent is AgentVault's payment client — a
  program, not a connected LLM." (MCP/next-milestone clause removed). SIMULATED substance intact.
- **C — Agent view.** Task now states **4 pulls needed** (the budget-blocked 4th bounds the
  agent's real work); the returned **secret is shown un-redacted** (fake demo content that proves
  the pull); the PAID line is a clean **short hash wrapped in an OSC-8 hyperlink** (color on) to
  the explorer — clickable, no wrapped-URL sprawl — falling back to a plain short hash with color
  off (tests/plain capture).
- **D — Owner view.** A prominent **OWNER-ONLY `PRIVATE POLICY` block** is the tone-setter at the
  top (before funding/signer): `max $0.15 · budget $0.35 · allowlist · rate 4 · epoch`. It never
  appears in the Agent view. The 40-char machine address is **truncated** (`0x5000fbf0…EB0510`)
  in both the Signer and the verified-signature lines. `demo-view.sh` clears scrollback so the
  captured panel starts at the figlet.
- **E — PRE-LIVE policy.** The **recorded run performs NO SET_POLICY** (`-set-policy=false`): the
  private policy is established **once** beforehand by **`./scripts/x402-policy-setup.sh`** (SET_POLICY
  with the branded params + a deterministic owner-monitoring seed) and the run just reads the live
  epoch and renders the block — no instruction, no epoch bump. Re-run the setup if the enclave
  restarts (policy is in-memory). The deterministic monitor key (SIMULATED-demo convenience; §14 =
  host observes everything anyway) lets the later run decrypt the owner-only refusal detail.

**Live run — Coston2, epoch 6, mined 2026-07-31 (pre-live policy):**

| Round | requestPayment tx | settle tx (server → facilitator) | HTTP | result |
|-------|-------------------|----------------------------------|------|--------|
| 1 | — | `0x771f04c8bc2b1dd5296b2c14ea0805aadd678622c426850b603ad27322e39252` | 200 | settled 0.10 (1.00→0.90) |
| 2 | — | `0x7bb986067ee128077f7ddb63fe7b986a3368ce78977fc4dfe3070de06a46ab13` | 200 | settled (0.90→0.80) |
| 3 | — | `0x901ef8be50ee7ed16d8ed97ca4f057a243d397ab4351dd56881dfd0b7499ecb6` | 200 | settled (0.80→0.70) |
| 4 | `0x0d8c12652972b83486ee5d2539e3cf6c9ffc2a32e6efffa251321ec75cc6786f` | — (no X-PAYMENT) | — | DECLINED — budget-window ($0.40 > $0.35) |

- **One-time SET_POLICY (epoch 6):** `0x905b448afa304c538c426aba98e0d1bf403f87fef26a296ab580e7e8d1d586f4`
  (via `x402-policy-setup.sh`, BEFORE the recorded run). The recorded run's `run.log` contains NO
  `setPolicy mined` / `SET_POLICY instructionId` — only the `Step 2 (pre-live): … skipping
  SET_POLICY` line.
- **Beat 6:** pause `0x65f2ceac5992a68b4171049dd8d408ac7caa9cd47e83e4eb462e3845e42ef415` →
  requestPayment reverted while paused → withdraw(0.70)
  `0xe7e7a031fef9c02ce1cc0addb502926174716a289b5f86ed7fa5f373a567cafa` → unpause
  `0x6f36f346b5fbc7076eeb0146d38f7444b984ab4136bc5276bcc410a39bfc19a0`.

**`validate-demo.sh` — 20 PASS / 0 FAIL (live):** the prior 17 (suites, protected trees, feeBps 0,
3× 0.10 vault→vendor no-fee, 4th mined no-settle, single-cause budget-window, 1.00→0.70, HTTP LOOP
REAL, DECLINE AT THE FCC MACHINE, FCC MACHINE VERIFIED, beat-7 verbatim, Agent policy-blind) plus:
`'not a connected LLM'` present, **no `§` in either view**, **policy live (epoch 6 == on-chain)**,
and **no SET_POLICY in the branded run.log** (pre-live).

**Run order for Liam:**
```
# once, after the stack is up + machine pinned + past the 300s quarantine:
./scripts/x402-policy-setup.sh              # establishes the private policy (re-run on enclave restart)
# then the two-view capture:
Terminal A:  ./scripts/demo-view.sh agent   # start FIRST
Terminal B:  ./scripts/demo-view.sh owner    # start FIRST
Terminal C:  ./scripts/x402-demo-branded.sh  # NO SET_POLICY; brings up server, runs, tears down
After:       ./scripts/validate-demo.sh       # 20-check integrity log
```

**Presentation-only diff (this polish):** `view.go` (disclosure/closingCard/PAID OSC-8/ownerPolicyBlock/
shortAddr) + `main.go` (serverDataSnippet/demoMonitorKey/-set-policy/-policy-setup/-owner-monitor-seed,
4-pull task, policy block at top) + `view_test.go`/`helpers_test.go` (new text pinned first);
`scripts/x402-policy-setup.sh` (new), `x402-demo-branded.sh` (-set-policy=false), `validate-demo.sh`
(pre-live checks + honest-claim strings), `demo-view.sh` (scrollback clear); DEMO_STORYBOARD.md
mockups. `go/pkg/x402`, `contracts/`, `go/internal/extension` byte-unchanged. Not committed.

### Pitch nitpick tweaks (07-31, live re-validated 20/20, epoch 8)

Small view polish on top of the pre-live pass: Owner console header now leads with `▶` (matching
the Agent view); the `PRIVATE POLICY` headline is **centered** with the subtitle and the epoch line
removed; the withdraw line reads **"remaining funds returned to owner's wallet"**; and the **§12
beat-7 closing card is removed from BOTH terminals** — it moves to the video EDIT. The in-terminal
binding honest-claim remains the **SIMULATED disclosure** at the top of both views (unchanged), so
`validate-demo.sh` now asserts *beat-7 absent from the terminal* + *SIMULATED present* (still 20/20).
Fresh run: settles `0x2e2f812c…`, `0xf32adae7…`, `0x836999cb…` (1.00→0.70), epoch 8, pre-live.

**Pre-live gotcha (operational):** the pre-live run reads the on-chain `policyEpoch` and the enclave
must still hold that exact epoch in memory. If they drift — the enclave restarts, or the epoch is
bumped between setup and the run — **every round declines** ("expected 3 settlements, got 0"). Fix:
re-run `./scripts/x402-policy-setup.sh` (it SET_POLICYs at `epoch+1`, re-aligning enclave⇄on-chain),
then re-run the branded demo. For a clean recording, run the setup immediately before the capture.

### Copy micro-tweaks (07-31, live 20/20, epoch 10)

Second round of pitch copy: policy block enforcement line → **"Enforced privately by the registered
Flare FCC machine"** (capitalized, drops "; the Agent is blind to it"); BLOCKED line drops
**"(owner-only, decrypted)"**; the pass clarifier reads **"(allowlist, max-per-payment, rate — the
other policy rules all pass)"** (drops "— single cause."); and the **"…a program, not a connected
LLM." clause is removed from both terminals** (the SIMULATED disclosure remains as the binding
in-terminal honest-claim; §14's ban on *claiming* a connected LLM still holds via the
no-connected-LLM-claim check). `validate-demo.sh` now asserts the clause is *removed* rather than
present. Fresh run at epoch 10 (settle `0x97b3bf…` +2 more, 1.00→0.70).
