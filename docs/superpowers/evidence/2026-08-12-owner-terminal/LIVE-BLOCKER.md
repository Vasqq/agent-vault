# Task 8 live-acceptance blocker — 2026-08-12

Status: **BLOCKED before connected Agent acceptance**

This artifact contains public identifiers and redacted operational facts only. It contains
no Owner key, proxy key, service key, Credential, Authorization, monitoring key, or raw
process environment.

## Successful readiness evidence

- Scope: Coston2 testnet, SIMULATED.
- Owner address: `0xA0A7D885BeC0E9B466AdAbb036B203624b35c788`.
- Retained Vault: `0xD1911792B6841Fbf2B494A7e37bF9950519b9F21`.
- Settlement token: `0xf423467b0aED3236662b44c931e752cd5b16E38e`.
- Facilitator: `0xdAec5Da48086B419DF09a268365030cA87A9af41`.
- `agentvault up --check --mcp-client codex` eventually reported every prerequisite OK,
  including Owner funding, indexer usability, client availability, and free ports.
- Codex and Claude Code executables were both present.
- Repository `DEPLOYMENT_PRIVATE_KEY` and `PROXY_PRIVATE_KEY` assignments were blanked for
  the run after loading the approved temporary Owner value into the private session.
- `~/.agentvault` is mode `0700`; its generated service-secret file is mode `0600`.
- `agentvault up --reuse` validated retained deployment state and skipped Phase A.

## Blocking FCC evidence

Two complete hidden-prompt `agentvault up --reuse --mcp-client codex` attempts and one
narrow foreground `post-build.sh` retry all failed at the same FCC availability-result
boundary. The normal Coston2 proxy returned HTTP 404 for these public instruction IDs:

- `0xe5d92f5b76d52172c0d05565dfce7bd5baca3d0b7575d8f26d8264b9d4fb5178`
- `0xd38d1036c44c38fd4d8320f389484ae8412400ffd372d8d710a841ca37fbfa58`
- `0xc8ecdad0267fe862909e07a4483d4399c9d44f0d037c66f27eb5d37309cc4da7`

The final read-only `check-tee-state` result for the retained second attempt showed:

- new machine: `0x8D82C130b4bdF6BE73882607B065016e972B7866`;
- public tunnel: `https://audit-urls-sensitivity-parameters.trycloudflare.com`;
- machine status: `1 (INITIALIZED)`, not `2 (PRODUCTION)`;
- new machine absent from the active TEE set;
- old machine `0xa4172235C36178B96abff41Cdb8DEC4f4eC93Be5` remained the only active-set member.

The new machine therefore could not be safely pinned as the Vault's `activeMachine`.
Proceeding to fund/policy/monitor or connected Codex/Claude attempts would not exercise a
valid current-machine path and would fabricate acceptance evidence.

## Cleanup and unexecuted steps

- The partial local Docker stack was stopped and ports 3402, 6674, and 8790 were verified
  free, releasing the shared indexer connection.
- No Credential was minted.
- No Owner policy was updated.
- No Codex or Claude payment attempt was made.
- No process-boundary, journal restart, or corruption acceptance claim was recorded.
- Task 8 Steps 9–14 remain unexecuted; `docs/EXECUTION_PLAN.md` was not updated with
  incomplete acceptance evidence.
- No product code, frozen-spine file, commit, or push was created during this live attempt.

Smallest recovery: wait for the Coston2 FCC availability path to recover, rerun the same
foreground registration for one running machine until it reaches `PRODUCTION`, then resume
the approved Task 8 lifecycle. Do not start the optional PAID follow-on.
