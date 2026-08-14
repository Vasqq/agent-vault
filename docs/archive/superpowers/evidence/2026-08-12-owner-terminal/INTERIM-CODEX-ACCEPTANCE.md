# Owner-terminal interim acceptance — Codex complete, Claude deferred

Recorded: 2026-08-12T17:15:33+02:00

Status: **CODEX-ONLY INTERIM ACCEPTANCE READY**. Liam explicitly authorized the interim
scope after Claude Code reached its external weekly account limit. This artifact does not
claim a connected Claude decline; that proof remains deferred until the account resets.

## Retained SIMULATED instance

- Network: Coston2, SIMULATED disclosure shown by the CLI and monitor.
- Vault: `0xD1911792B6841Fbf2B494A7e37bF9950519b9F21`.
- Vault balance at final read: `600000` atomic USDT0.
- Policy epoch: `8`.
- Pause state: `false`.
- Current active machine: `0x3a72f095DB1cF38cA72C38f950270bE428c87b87`.
- Gateway `/health`: HTTP 200 with `{"status":"ok"}`.
- Proxy reachable: yes.

## Connected Codex four-rule lab — complete

For every row, the connected Agent received a flat `DECLINED` with the public attempt ID
and no Owner detail. The Owner monitor displayed the same attempt ID, required the signed
FCC result ID to equal the retained instruction ID, verified the envelope against the
current pinned machine, and only then decrypted the policy decision detail.

| Rule | Agent/Owner attempt ID | FCC instruction ID | Owner result |
| --- | --- | --- | --- |
| vendor allowlist | `69fc7a83f75d81c797a9b3bf5c9e8103` | `0x3ebbc4759e31cce62ec5e2880aaef3c2215e2ac661af70e9ac04f3114d53e2c0` | `VERIFIED`, `[vendor-allowlist]` |
| budget window | `300ec35dd3731752f3d30f56af423612` | `0x0764aa7d95cda6707efcdfed531974de7f5c52c2c2b392b15281abb3499f7ecc` | `VERIFIED`, `[budget-window]` |
| max per payment | `1cfdf9b9539cb1a86cf180271babc575` | `0x44a3c7a450ebeaac93946259f3ee9f9980a58632c31b380dc4b2adc279e8ebd1` | `VERIFIED`, `[max-per-payment]` |
| rate limit | `3145ae446b986a6927e35b5ad100a826` | `0xa6994650fe0a354e9563f80f3abd8dc7b8e1faa5d7031a9ed74f9f1c99f5aadb` | `VERIFIED`, `[rate-limit]` |

The rate-limit proof used separate terminal requests after Codex interpreted the original
burst prompt concurrently. Incomplete concurrent attempts were never resubmitted; after the
Gateway restart they rendered `UNCERTAIN`. `attempt_id` correlation is operational metadata,
not a cryptographic binding or spending authority.

## Process-level boundary — PASS by variable names only

No raw environment dump was retained. Exact live processes and containers were inspected,
but evidence records only the result:

- Gateway: PASS — dedicated `AGENTVAULT_RELAY_KEY` present; Owner, Vendor, proxy, Credential,
  deployment, mnemonic, and generic `PRIVATE_KEY` names absent.
- Primary and secondary Vendors: PASS — Vendor `PRIVATE_KEY` present; Owner, relay, proxy,
  Credential, deployment, and mnemonic names absent.
- Proxy: PASS — `PROXY_PRIVATE_KEY` present; Owner, relay, Vendor, Credential, deployment,
  mnemonic, and generic `PRIVATE_KEY` names absent.
- Enclave: PASS — no Owner, relay, Vendor, proxy, Credential, deployment, mnemonic, or generic
  private-key variable names present.
- Tunnel: PASS — no Owner, relay, Vendor, proxy, Credential, deployment, mnemonic, or generic
  private-key variable names present.
- Earlier connected Codex and Claude-launcher checks: PASS — no Owner or infrastructure key
  names on either client; `AGENTVAULT_CREDENTIAL` appeared only on the corresponding MCP
  process.
- Repository `.env`: PASS — no nonempty private-key assignments.
- `config/coston2/x402-demo.env`: PASS — no nonempty private-key assignments.

A transient Gateway service-key handling issue was detected during orchestration before the
accepted runs. That service key was treated as compromised, replaced, and the replacement
Gateway was funded and launched under `env -i` before connected acceptance. No raw key is
retained in this evidence.

This proves only that the launcher and orchestration do not supply Owner/infrastructure keys
to the client or MCP. It is not a sandbox against a malicious process running as the same OS
user.

## Restart, corruption, and unavailable behavior — PASS

- The Gateway was restarted with the same scrubbed service environment and journal path.
- A fresh Owner monitor reloaded retained records and rendered the canonical vendor-allowlist
  decline with the original attempt ID and FCC instruction ID as `VERIFIED`.
- A valid record was copied byte-for-byte to a backup outside the journal. Journal and backup
  directories were mode `0700`; valid and backup records were mode `0600`.
- Malformed public attempt `c88378addbecdf52b88b8bb98daf37e4` was installed by atomic
  rename as a mode-`0600` journal record.
- The monitor rendered that attempt as `UNAVAILABLE — record/result unavailable` while the
  intact retained decline remained `VERIFIED`.
- The valid record remained byte-identical to its backup. The malformed record was moved,
  not deleted, into a mode-`0700` quarantine directory with file mode `0600`.

## Final hard Regression Gate — PASS

Run after the live process and corruption checks:

- `cd go && go test ./... -race -count=1`: PASS.
- `cd go/tools && go test ./... -race -count=1`: PASS.
- `forge test`: PASS — 59 passed, 0 failed, 0 skipped.
- `./scripts/test-checkpoint1-packaging.sh`: PASS.
- Protected manifest comparison against `scripts/demo-baseline.sha256`: PASS, no diff.
- `git diff --exit-code -- go/pkg/x402 contracts go/internal/extension`: PASS, no diff.

The branded demo was not refreshed. Its previously recorded receipt epoch 3 versus live epoch
drift remains stale retained evidence, not a code-regression signal and not part of the hard
gate.

## Explicit deferral

Connected Claude decline acceptance is **DEFERRED**, not passed. Claude Code `v2.1.220`
launched through the scrubbed AgentVault launcher, but the signed-in account blocked before
an MCP call because its weekly limit had been reached. See
`LIVE-BLOCKER-CLAUDE-LIMIT.md`. No PAID follow-on was started. No commit or push was created.

Verification used the current `activeMachine`; historical machine-rotation reconstruction is
out of this MVP. Full PAID verification was not required for this Journey 7.5 interim proof.
