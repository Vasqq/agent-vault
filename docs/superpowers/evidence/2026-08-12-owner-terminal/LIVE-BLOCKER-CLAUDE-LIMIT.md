# Task 8 live blocker — Claude Code weekly limit

Recorded: 2026-08-12T16:12:46+02:00

## Result

Task 8 resumed successfully through the retained Coston2 SIMULATED stack, the complete
connected Codex four-rule lab, and launch of the required Claude Code client. Claude Code
then refused the connected task because the signed-in account had reached its weekly limit;
the client displayed a reset time of 20:00 Europe/Zagreb. No Claude payment attempt was
created, and no Claude acceptance was claimed.

This is an external account-availability blocker, not an AgentVault, FCC, Vault, Gateway, or
MCP failure. The clean launcher environment contained no alternate Anthropic API credential.

## Verified retained state at stop

- Gateway `/health`: HTTP 200, `{"status":"ok"}`.
- Proxy reachable: yes.
- Vault: `0xD1911792B6841Fbf2B494A7e37bF9950519b9F21`.
- Vault balance: `600000` atomic USDT0.
- Policy epoch: `8`.
- Vault paused: `false`.
- Current active machine: `0x3a72f095DB1cF38cA72C38f950270bE428c87b87`.
- Machine status: `2 (PRODUCTION)` and present in the active TEE set before acceptance.
- Frozen spine: unchanged by `git diff --exit-code -- go/pkg/x402 contracts go/internal/extension`.
- No commit or push was created. Optional PAID work remains unstarted.

## Completed connected Codex evidence

All Agent results remained policy-blind. The Owner monitor matched the same public
`attempt_id`, required the FCC result ID match, verified the current pinned machine signer,
and only then decrypted the policy decision detail.

| Rule | Public attempt ID | FCC instruction ID | Owner result |
| --- | --- | --- | --- |
| vendor allowlist | `69fc7a83f75d81c797a9b3bf5c9e8103` | `0x3ebbc4759e31cce62ec5e2880aaef3c2215e2ac661af70e9ac04f3114d53e2c0` | `VERIFIED`, `[vendor-allowlist]` |
| budget window | `300ec35dd3731752f3d30f56af423612` | `0x0764aa7d95cda6707efcdfed531974de7f5c52c2c2b392b15281abb3499f7ecc` | `VERIFIED`, `[budget-window]` |
| max per payment | `1cfdf9b9539cb1a86cf180271babc575` | `0x44a3c7a450ebeaac93946259f3ee9f9980a58632c31b380dc4b2adc279e8ebd1` | `VERIFIED`, `[max-per-payment]` |
| rate limit | `3145ae446b986a6927e35b5ad100a826` | `0xa6994650fe0a354e9563f80f3abd8dc7b8e1faa5d7031a9ed74f9f1c99f5aadb` | `VERIFIED`, `[rate-limit]` |

The rate-limit rehearsal also exposed that one natural-language burst caused Codex to issue
concurrent requests through a single Gateway signer. The retained incomplete attempts were
not resubmitted; after Gateway restart they rendered `UNCERTAIN`. The rule was then proven
with separate one-request turns. A bounded 1 C2FLR top-up restored the low-balance gas-only
Gateway account after nine FCC submissions; top-up transaction:
`0x159837f9832465c598ff8d69ef021ea5b79dd9be829134f0beb874e62aa71a5b`.

## Claude launcher evidence

- Real client: Claude Code `v2.1.220`.
- `agentvault agent start --client claude` registered the local AgentVault MCP server and
  launched Claude from the repository working directory.
- Process-variable-name audit: launcher `PASS`, Claude `PASS`, MCP `PASS`; no Owner,
  Gateway, Vendor, proxy, deployment, mnemonic, or generic private-key variable names were
  present.
- `AGENTVAULT_CREDENTIAL` was present on the MCP process only.
- The launcher printed the honest same-user limitation; no sandbox claim was made.
- The first-run case where no old Claude MCP registration exists was fixed additively under
  TDD. Focused race tests passed, followed by the complete hard Regression Gate.
- Claude blocked before invoking MCP: weekly usage limit reached; reset shown as 20:00
  Europe/Zagreb.

## Regression evidence after the Claude first-run fix

- `cd go && go test ./... -race -count=1`: PASS.
- `cd go/tools && go test ./... -race -count=1`: PASS.
- `forge test`: PASS, 59 passed / 0 failed / 0 skipped.
- `./scripts/test-checkpoint1-packaging.sh`: PASS.
- Protected manifest comparison: PASS, no diff.
- Protected git diff: PASS, no diff.
- `validate-demo.sh` was not refreshed; its previously recorded receipts epoch 3 versus live
  epoch drift remains a stale-evidence diagnostic, not part of the hard gate.

## Remaining work after account availability returns

1. Run one real connected Claude policy decline and capture same-attempt Owner verification.
2. Replace the explicit interim status with final two-client acceptance evidence.

All authorized non-Claude Task 8 work is complete in `INTERIM-CODEX-ACCEPTANCE.md`: the
infrastructure name-only audit, restart/corruption isolation, final hard Regression Gate, plan
notes, and `docs/EXECUTION_PLAN.md` interim record.

`attempt_id` correlation remains operational metadata. Verification used the current
`activeMachine`. No malicious same-user isolation is claimed.
