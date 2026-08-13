---
name: fcc-deploy-test
description: Use when deploying and testing the FCC extension on Coston2 — after modifying handler code, contract code, or test code. Runs the full build-deploy-test loop autonomously. Also use when the user says "deploy", "test the extension", "run the deployment loop", or "validate on Coston2".
---

# FCC Deploy and Test

Run the full FCC extension deployment and test loop on Coston2 via local simulated TEE + ngrok.

## Prerequisites

Before invoking this skill, verify:

1. **ngrok is running** in a separate terminal: `ngrok http 6674`
2. **`.env`** exists at project root with `EXT_PROXY_URL` set to the ngrok forwarding URL
3. **`config/extension.env`** exists (created by a prior `pre-build.sh` run)
4. **Docker Desktop** is running

Check prerequisites with:
```bash
curl -sf http://localhost:4040/api/tunnels | jq -r '.tunnels[0].public_url' 2>/dev/null || echo "NGROK NOT RUNNING"
test -f .env && echo ".env exists" || echo ".env MISSING"
test -f config/extension.env && echo "extension.env exists" || echo "extension.env MISSING — must run pre-build.sh"
docker info >/dev/null 2>&1 && echo "Docker running" || echo "Docker NOT running"
```

## Decision: Which Steps to Run

```
Did InstructionSender.sol change?
  YES → Full loop: stop → pre-build → start → post-build → test
  NO  → Short loop: stop → start → post-build → test
```

`pre-build.sh` deploys a new contract and registers a new extension. Only needed when the Solidity contract changes. Handler-only changes (TypeScript) are picked up by `start-services.sh` which rebuilds the Docker image.

**If `config/extension.env` does not exist**, you must run `pre-build.sh` regardless.

## The Loop

Run each step sequentially. Check output after each before proceeding.

### Step 0: Stop existing services

```bash
./scripts/stop-services.sh 2>/dev/null; docker compose down 2>/dev/null; true
```

This is always safe to run. Ignore errors if nothing is running.

### Step 1: Pre-build (only if contract changed)

```bash
PRE_BUILD_FORCE=1 ./scripts/pre-build.sh
```

Use `PRE_BUILD_FORCE=1` to bypass the "extension.env already exists" guard.

**Expected output:** "Pre-build complete" with `EXTENSION_ID` and `INSTRUCTION_SENDER` values.

**If it fails:** Check `config/deploy.log` for details. Common issues:
- Insufficient funds on deployer account
- Chain RPC unreachable

### Step 2: Start services

```bash
./scripts/start-services.sh
```

**Expected output:** All three containers start (`redis`, `ext-proxy`, `extension-tee`).

**Known issue — ngrok health check timeout:** The script waits for the ngrok URL to respond. ngrok free tier may show an interstitial page that blocks automated `curl`. If the script times out but containers are running, verify manually:

```bash
curl -sf http://localhost:6674/info | jq .machineData.extensionId
```

If that returns the extension ID, the proxy is healthy. Proceed to the next step.

**Known issue — port conflict:** If redis fails with "port already allocated", a previous container is still running:

```bash
docker ps --filter "publish=6382" -q | xargs -r docker stop
```

Then retry `start-services.sh`.

### Step 3: Wait for ext-proxy health

After `start-services.sh` completes (or times out on the ngrok check), verify the proxy is actually ready:

```bash
timeout 60 bash -c 'until curl -sf http://localhost:6674/info >/dev/null 2>&1; do sleep 2; done' && echo "Proxy ready" || echo "Proxy NOT ready"
```

Do not proceed until the proxy responds.

### Step 4: Post-build

```bash
EXT_PROXY_URL=http://localhost:6674 ./scripts/post-build.sh
```

**Always use `EXT_PROXY_URL=http://localhost:6674`** to bypass the ngrok health check. The post-build script needs to reach the proxy, and localhost is reliable.

**Expected output:** "Post-build complete" after allowing TEE version, **setting TEE governance** (new self-service step), and registering the TEE machine.

**Known issue — "version already registered":** Safe to ignore. Means the code hash hasn't changed since last deploy.

**Known issue — `register-tee` reverts `InvalidTeePublicKeyOrSignature` (`0xa6f4fbde`) / `/info` has no `governanceHash`.** Post-governance-migration, the TEE node signs machine data over a `governanceHash`, and the ext-proxy must forward that field in `/info`. `start-services.sh` only builds `local/tee-proxy` **if the image is missing**, so a stale pre-migration proxy image silently drops the field → the tool sends a zero hash → register fails signature verification. Fix: force a fresh proxy build.
```bash
curl -s http://localhost:6674/info | jq .machineData.governanceHash   # null/absent == stale proxy
docker rmi local/tee-proxy:latest 2>/dev/null; ./scripts/stop-services.sh; ./scripts/start-services.sh
```
Always `docker rmi local/tee-proxy` after pulling a migration or bumping tee-proxy/tee-node deps.

**Known issue — `register-tee` fails with FTDC availability-check `404` (to-production step).** The `p` step polls the FTDC proxy for an availability proof; during a Coston2 reward-epoch / signing-policy rollover no proof is produced, so it 404s for minutes. Check the `policy consistency` log line: if the **on-chain reward epoch lags the signing policy** (e.g. epoch 5846 vs policy 5847), you're mid-transition — **wait for them to align, then re-run `post-build.sh`**. It is transient Coston2 infra timing, not a config error; do not chase it. (`register-tee` is idempotent — pre-registration is skipped on re-run.)

**Known issue — governance signer mismatch.** `set-governance` and the TEE node must derive the SAME `governanceHash`. Both default to `INITIAL_OWNER` (signers) / threshold 1 — confirm `INITIAL_OWNER` in `.env` is your deployer, or set `GOVERNANCE_SIGNERS`/`GOVERNANCE_THRESHOLD` identically on both sides. Mismatch → `InvalidGovernanceHash`.

### Step 5: Run tests

```bash
EXT_PROXY_URL=http://localhost:6674 ./scripts/test.sh
```

**Always use `EXT_PROXY_URL=http://localhost:6674`** for the same reason as post-build.

**Expected output:** "Tests passed" after all test steps complete.

### Interpreting test output

Each test step logs its result. The test steps for the current extension are:

| Step | What it does | Success indicator |
|------|-------------|-------------------|
| 1 | `setExtensionId` on contract | "Extension ID set" or "already set" |
| 2 | Fetch TEE public key | "Test private key address: 0x..." |
| 3 | Send `updateKey` on-chain | "updateKey instruction ID: 0x..." |
| 4 | Poll `updateKey` result | "updateKey succeeded (status=1)" |
| 5 | Send `sign` on-chain | "sign instruction ID: 0x..." |
| 6 | Verify `sign` result | "Recovered signer" matches "Expected signer" |
| 7 | Send `policySign` (real msg) | "policySign with real message: PASSED" |
| 8 | Send `policySign` (short msg) | "policySign with short message correctly refused" |

If a step fails, the error message tells you which step and why. Common patterns:

- **"no private key stored"** — `updateKey` didn't complete before `sign`/`policySign`. The `time.Sleep` may be too short; increase or retry.
- **"execution reverted (revert reason: 0x...)"** — On-chain revert. Check `fce-sign/TESTNET_DEPLOYMENT.md` troubleshooting section for the selector.
- **"policy check failed" assertion failed** — The handler's policy check didn't fire. Check that `start-services.sh` rebuilt the Docker image (look for non-CACHED ext-builder steps in the build output).

## Error Recovery

If any step fails, the safest recovery is to restart from stop:

```bash
./scripts/stop-services.sh 2>/dev/null; docker compose down 2>/dev/null; true
```

Then re-run from `start-services.sh` (or `pre-build.sh` if the contract changed).

**If the Docker image is stale** (handler changes not picked up — all build steps show CACHED):

```bash
docker rmi agent-vault-extension-tee:latest 2>/dev/null; true
```

Then re-run `start-services.sh` to force a full rebuild.

## Quick Reference — Full Loop

```bash
# Stop
./scripts/stop-services.sh 2>/dev/null; docker compose down 2>/dev/null; true

# Pre-build (only if contract changed)
# PRE_BUILD_FORCE=1 ./scripts/pre-build.sh

# Start
./scripts/start-services.sh

# Wait for proxy
timeout 60 bash -c 'until curl -sf http://localhost:6674/info >/dev/null 2>&1; do sleep 2; done'

# Post-build + test
EXT_PROXY_URL=http://localhost:6674 ./scripts/post-build.sh
EXT_PROXY_URL=http://localhost:6674 ./scripts/test.sh
```

## Quick Reference — Short Loop (handler-only changes)

```bash
./scripts/stop-services.sh 2>/dev/null; docker compose down 2>/dev/null; true
./scripts/start-services.sh
timeout 60 bash -c 'until curl -sf http://localhost:6674/info >/dev/null 2>&1; do sleep 2; done'
EXT_PROXY_URL=http://localhost:6674 ./scripts/post-build.sh
EXT_PROXY_URL=http://localhost:6674 ./scripts/test.sh
```
