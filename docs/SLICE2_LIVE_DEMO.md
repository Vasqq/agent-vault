> ⚠️ **SUPERSEDED (settlement layer), 2026-07-28 pivot.** This records the PRE-v4 custom `Vault.settle` demo, retained as the committed **FALLBACK** until the stock x402 path is green. **STILL VALID:** the machine-identity closure (G4) and the deployed addresses. The demo will be re-run on the stock EIP-3009 / EIP-1271 path (standard x402 `exact`, no `Vault.settle`, no `PaymentAuthorization`, no fee — §O). Nothing else in this file is changed.

# Spine slice 2 — live enclave wiring + first observable on-chain settle

**Status:** DONE. Deployed + configured on Coston2; handler machine-signs via
`POST /sign` (spine-debt #1 paid); machine PRODUCTION + pinned; live settle
(USDT0 moved) and reject (reverted) both mined — tx hashes in Evidence below.

Honest-claim: the stack is **SIMULATED** (`MODE=1`), but the authorization signer
is the **real registered `activeMachine`** — the identity closure is genuine (G4).
The settlement token is a **SIMULATED MockUSDT0** (6 decimals): the Flare dev hub
publishes no fixed Coston2 USDT0 contract address (the documented `0xe7cd86e13…`
is Flare **mainnet**, no code on Coston2), and Flare's own x402 demos deploy a
MockUSDT0 rather than use a canonical address. Swapping the Vault's immutable
`USDT0` to a real token later is a one-line redeploy.

## Deployed addresses (Coston2, chainId 114)

| Thing | Address |
|-------|---------|
| Diamond (TEE manager) | `0x1a9C4A0f9D76c0b1D91d22E24E573a9b377618aE` |
| **AgentVault** | `0x9b6D1f3ff6D6f00Bb074E94738d5855defEcf0a1` |
| **MockUSDT0** (SIMULATED, 6 dec) | `0x420f9B89B7C65f1DeAe0Adb5f390904261165B71` |
| Extension id (Vault-owned) | **65706** (`0x0100aa`) — InstructionsSender = the Vault |
| TEE machine (new, this slice) | `0xDd76Dadc81E8CB8Ee9D0d448D4da350A62606413` |
| Owner / deployer / feeRecipient | `0xA0A7D885BeC0E9B466AdAbb036B203624b35c788` |
| Vault fee | 100 bps (1%) |

Why a **new** extension (65706), not 65687: the Vault's `setExtensionId` requires
the Vault to be the extension's registered `InstructionsSender` (anti-DoS
hardening). 65687's sender is the standalone `InstructionSender 0x17B2b08c…`, so a
fresh extension bound to the Vault was registered. The node was rebuilt+restarted
onto 65706, minting the new machine above (the G3 ephemeral-key gotcha).

Vault config txs: `setExtensionId(65706)` `0x6bc79ee490418478b0550b139523a4510d25df764a5fc41ccf3d47199dc57d33`;
`initialize(owner)` `0x0359f9c5e85a10c8e9f9b3e7ad7e9f57eb69003885a1b42d857107913e512f30`.

## One-command demo (for Liam)

Prereqs: the live stack is up and the machine is PRODUCTION + pinned (see runbook).

```bash
./scripts/vault-demo.sh
```

It: mints + deposits 1.00 USDT0 → `Vault.requestPayment` (routes REQUEST_PAY to the
pinned machine, which builds and machine-signs the §3 PaymentAuthorization via
`POST /sign`) → pulls the ActionResult from the proxy → `Vault.settle` (0.12 USDT0
moves to the vendor, 1% fee to the owner) → resubmits a value-tampered copy and
shows `settle` revert on-chain. Override `VENDOR`/`VALUE`/`DEPOSIT`/`RESOURCE` via env.

## Runbook — re-pin after any node restart (G3 demo-ops gotcha)

In SIMULATED mode the machine key is ephemeral: **every `extension-tee` restart
mints a new machine** and requires re-register + re-pin.

```bash
# 1. Rebuild+restart (picks up handler changes; mints a new machine)
docker rmi agent-vault-extension-tee:latest 2>/dev/null
./scripts/start-services.sh --chain coston2
# 2. Register the new machine under ext 65706 (retry past the FTDC 404 — see below)
EXT_PROXY_URL=http://localhost:6674 ./scripts/post-build.sh
# 3. Read the new teeId, pause the old machine, pin the new one (rotation is
#    only allowed while paused; a first pin needs no pause)
NEW=$(curl -s http://localhost:6674/info | ...derive teeId...)
cast send <VAULT> 'pause()'                    --private-key $DEPLOYMENT_PRIVATE_KEY   # only if a machine is already pinned
cast send <VAULT> 'setActiveMachine(address)' $NEW --private-key $DEPLOYMENT_PRIVATE_KEY
cast send <VAULT> 'unpause()'                  --private-key $DEPLOYMENT_PRIVATE_KEY
```

**FTDC availability 404 (transient):** `register-tee`'s to-production step polls the
Flare FTDC proxy for an availability proof; during a Coston2 reward-epoch /
signing-policy rollover it 404s for minutes (seen here: on-chain reward epoch 5859
vs FTDC policy 5860). `register-tee` is idempotent — just re-run `post-build.sh`
until `getTeeMachineStatus(teeId) == 2`. Do not chase it; it is Coston2 infra
timing, not a config error.

## Evidence

_Handler digest unit tests (deterministic, pre-live):_
- `go -C go test ./internal/extension/ ./pkg/authz/` — REQUEST_PAY builds the §3
  authorization and the machine-key signature recovers to the machine over the §3
  digest; 60/60 Foundry+Go tests green.
- `go -C go/tools test ./cmd/vault-demo/` — the driver's `settle` ABI packs the
  tuple byte-identically to `authBytes`.

_Live settle / reject (captured 2026-07-25, mined on Coston2):_

Machine pinned: `setActiveMachine(0xDd76Dadc…)` tx `0x7d9e4b3ee46967e6d5eedfda90cfc0da5aa8936a5269a93f255b35c4729772fa`.

| Step | tx hash | result |
|------|---------|--------|
| requestPayment | `0x61f39ec8302d6973c7bf8a4455f470691308bb26972b0d4c6c54c2f4d148c0ad` | instructionId `0x30ae4d692af652ec824ddf1e3b8bea166cc8f2382ac7a28cfbe0c1f515effc7b` |
| **SETTLE** | `0x8e36618e6f0fca70f542040bcd0f406c13b2ef01ace22ef9ac8a65321d1ac0b8` | **status 1 (mined, success)** |
| **REJECT** (value tampered +1) | `0x37aca4ed585a9d7043ba8cd44915a93fb2d682b4a64e79f84b610d2e8c1e25f4` | **status 0 (mined, reverted `Vault: signer not active machine`)** |

- **signer == activeMachine == `/info` teeId:** the authorization pulled from the
  ActionResult recovers to `0xDd76Dadc81E8CB8Ee9D0d448D4da350A62606413`, which equals
  `Vault.activeMachine` and the teeId derived from the proxy `/info` public key.
  The signature is the **real registered machine's**, produced via `POST /sign`.
- **USDT0 moved:** `Vault.balance` 1000000 → 878800; vendor (`0x2222…2222`) 0 → 120000;
  fee recipient (owner) +1200. Debit = value 120000 + 1% fee 1200 = 121200. Verified
  by on-chain `balanceOf` / `Vault.balance()` reads.
- **Why the reject reverts on "signer not active machine":** the Vault has no separate
  "tampered value" check — altering any signed §3 field changes the digest, so
  `ecrecover` returns a different address ≠ `activeMachine` and settle reverts. That
  *is* the exact-settlement guarantee: no term can be changed without invalidating the
  machine's signature.

Supporting txs: mint `0x055dcdbbe6c9384b4b8ffe859ea73749808b68378ca48a05f0f0b0357e415c6d`,
approve `0x9bca3b5d42574e6921f73de5916fa405681283c3436bd9c88be8e4677bd36f2d`,
deposit `0xf46fdfe38f958202bf9cb5c3475616b194807ecfaacd7826ddd9a9aca6b61824`.

---

# Slice 3 — the real four-rule private policy engine (API-07 fourth-declines)

**Status:** DONE. The permissive slice-2 gate is replaced by the real private
policy engine (ENC-03…18): SET_POLICY loading (decrypt → §2 validate → deployment
+ epoch bind → store → reset counters), REQUEST_PAY evaluation (decrypt →
Credential auth → epoch equality → quarantine → replay → §6.2 USD → four
inclusive rules in fixed order → machine-sign + Reply-Key-encrypt on pass, or the
owner-only ENC-18 refusal on a policy decline), and the ENC-17 uniform requester
refusal. Proven on Coston2: with the API-07 fixture loaded, **the first three 0.12
payments settle and the fourth is declined by ONLY the budget-window rule.**

Honest-claim: still **SIMULATED** (`MODE=1`) + MockUSDT0, but the authorization
signer is the **real registered `activeMachine`** and the fourth decline is caused
by the **actual budget-window rule** (single-cause, per API-07) — verified by the
decrypted owner-only detail, not asserted.

## What changed since slice 2

- **New machine (this slice):** `0x4bf82c05F5804053De42f99C23b03C368058f378` →
  PRODUCTION (status 2), ext 65706, pinned as `activeMachine` (rotated from the
  slice-2 machine `0xDd76Dadc…`: `ActiveMachineSet` tx
  `0x76880970cfeeedc7d80f785795e5747c0bf93c039c53071f5b7b617e8757308b`). The node
  was rebuilt onto the new handler, minting this machine (the G3 gotcha).
- **New enclave config** (in `config/extension.env`, passed to the container):
  `OWNER_ADDRESS`, `USDT0_ADDRESS`, `USDT0_DECIMALS=6` — the enclave binds the
  loaded policy's `ownerAddress` to `OWNER_ADDRESS` (ENC-04), requires every
  request `asset == USDT0_ADDRESS` (§6.1), and converts value→USD with
  `USDT0_DECIMALS` (§6.2). **Re-append these if `pre-build.sh` regenerates the file.**
- **New packages/handlers:** `go/pkg/policy` (pure, I/O-free rule engine + §2
  schema + §6.2 conversion), and the real `processSetPolicy` / `processRequestPay`
  in `go/internal/extension/vault.go`. The success path now ECIES-encrypts
  `(authBytes, signature)` to the request's Reply Key (ENC-15); the driver decrypts
  it before `settle`.

## One-command demo (for Liam)

Prereqs: the live stack is up, the machine is PRODUCTION + pinned (see the slice-2
runbook above — plus re-append the three env vars), and the node has been up longer
than the **300s startup quarantine** (ENC-10; naturally satisfied after
register+pin, or set `ENCLAVE_QUARANTINE_SECONDS` in `config/extension.env` for a
fresh restart).

```bash
./scripts/vault-demo.sh
```

It: fetches the Enclave key from proxy `/info` → mints+deposits 1.00 USDT0 →
`Vault.setPolicy` (fixture: maxPerPayment 0.15, budget 0.40, allowlist=[vendor],
rate 4; a `demo-credential` hash; an owner-monitoring keypair the driver holds) →
four `Vault.requestPayment` rounds. First three settle (USDT0 moves); the fourth is
declined — the agent sees a flat `payment declined`, and the driver (as
owner-monitor) decrypts the ENC-18 detail naming `budget-window`. The script
asserts exactly 3 settlements + a single-cause budget-window decline, else it fails.

## Evidence

_Unit tests (test-first; red→green):_ `go -C go test ./pkg/policy/ ./internal/extension/`
— **27 policy + 14 handler tests** cover every rule at its inclusive boundary
(allowlist in/out; usd == maxPerPayment passes / just-over fails; windowSum+usd ==
budget passes / just-over fails; windowCount+1 == rate passes / just-over fails),
the fixed order + multi-rule recording, counter update at issuance (ENC-15) +
no-decrement-on-expiry (ENC-16), SET_POLICY validation (bad schema/epoch/deployment
rejected, stale epoch, counter reset), Credential auth (ENC-09), quarantine,
replay, epoch equality, and the full fourth-declines flow through the handler
(owner-detail decrypts to `[budget-window]`). A mutation of the budget boundary
(`> 0` → `> 1`) turns the fourth-declines tests red at all three levels (pure
engine, pure scenario, full handler), proving the tests have teeth. Full suite
green alongside prior work: Go module + tools pass, `go vet` clean, Foundry 60/60.

_Live API-07 run (captured 2026-07-26, mined on Coston2, epoch 1):_

| Round | requestPayment tx | settle tx | result |
|-------|-------------------|-----------|--------|
| 1 | `0xa56436e1cbbca1bbc5cee6eadc9117c7c2b6c4778da978a510becb268964d7fc` | `0xb4f4926568f913dd5cfb9229b0b12f396db8bcd417b573e480d3c1ab4081b5de` | **settled** (0.12 USDT0 moved) |
| 2 | `0x3cf96447cd788c0c5e6846fc30d6b81b0da9114da6e15584da266b300b59065b` | `0x32788909e6629bd7e869b019cace9513a671ded5d4fe1c0ed34f1508f1f89bc5` | **settled** |
| 3 | `0xeb4de4a142268d8e40cb2b0aba1e1adef20afecb98130eb620805607a9ddba6c` | `0x1c565ed966087fe0e935c1d6c06c575c3dcf06e74bca1ab3e6f79b0d3d4f6e21` | **settled** |
| 4 | `0xe003892c0764c6fb505667fcdfea7e0a8bd3e4f6643376ad9adb493f981f3c29` | — | **DECLINED — budget-window** |

- **USDT0 moved:** Vault.balance `1878800 → 1757600 → 1636400 → 1515200` (−121200
  each = value 120000 + 1% fee 1200); vendor `120000 → 240000 → 360000 → 480000`.
- **SET_POLICY:** tx `0xf74dc0edc285028ba0f95bd5538dd482bc073981206603a958504d07bf937923`,
  instructionId `0x81364bbf9050d10488357ecef1ee2741dfda3ec17ada663b9dfb2a7443a9e7f3`;
  the enclave accepted it (status 1) and `Vault.policyEpoch` advanced to 1.
- **Fourth-decline asymmetry (ENC-17/18):** the agent-facing result is `status 0`,
  `log "payment declined"`, and the owner-detail ciphertext decrypts (with the
  owner-monitoring key the driver holds) to
  `{ payTo: 0x2222…2222, usd: "0.12", failedRuleIds: ["budget-window"] }` — the
  single private rule that failed (0.36 + 0.12 = 0.48 > 0.40 budget; allowlist,
  max-per-payment, and rate all pass).
- **Signer == activeMachine:** every settled authorization recovers to
  `0x4bf82c05F5804053De42f99C23b03C368058f378` == `Vault.activeMachine` == `/info`
  teeId. The demo re-runs idempotently (a second run advanced to epoch 2 and
  reproduced 3-settle / 4th-budget-window-decline).

## Deferred (not in this increment)

- JS Agent SDK, the Gateway abstraction, MCP, the Owner Dashboard, and
  cross-language (JS↔Go) ECIES — the Go driver plays both agent and owner-monitor
  (Go-side ECIES). `GET /state` still reports only `HasKey` (ENC-19's
  `policyLoaded`/`quarantineActive`/uptime fields not surfaced; not needed for the
  demo). The audited Vault logic and §3 authz/digest are unchanged.
