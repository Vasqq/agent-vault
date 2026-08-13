# Owner-terminal acceptance evidence

This directory is reserved for redacted Task 8 evidence from the connected Codex and
Claude Code acceptance runs.

Allowed content:

- public Vault, machine, service, attempt, instruction, and transaction identifiers;
- redacted terminal transcripts;
- test command and exit summaries;
- PASS/FAIL assertions about process variable names;
- journal restart and corruption-isolation results.

Never store the Owner key, Credential, service-secret file, bearer Authorization, Reply
private key, monitoring private key, raw process environments, or unredacted ciphertext
decryption material here.

Liam approved Task 8 live mutation for the retained SIMULATED Coston2 instance.

- `LIVE-BLOCKER.md` records the initial retryable FTDC availability blocker.
- `LIVE-BLOCKER-CLAUDE-LIMIT.md` records the recovered stack, completed connected Codex
  four-rule evidence, scrubbed Claude launcher evidence, and the external Claude weekly-limit
  blocker that prevented final two-client acceptance.
- `INTERIM-CODEX-ACCEPTANCE.md` is the approved Codex-only interim package: complete four-rule
  same-attempt proof, infrastructure name-only audit, restart/corruption isolation, and final
  hard Regression Gate.

Final two-client acceptance remains incomplete until a real connected Claude decline is
captured after the account limit resets. All authorized non-Claude Task 8 checks are complete.
