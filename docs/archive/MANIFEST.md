# Doc cleanup manifest — 2026-08-14

Submission-day documentation cleanup. Moved AI-authored planning/status/report
docs from `docs/` into `docs/archive/` (in-repo, per Liam's direction — not the
external `../agent-vault-removed-docs/` staging dir originally specified).
Nothing hard-deleted. Nothing committed — left staged/unstaged for Liam to
review and commit.

## Moved → `docs/archive/`

| File | New path | Why movable |
|---|---|---|
| `docs/ARCHITECTURE.md` | `docs/archive/ARCHITECTURE.md` | Not read by any test/script; 1 soft code-comment reference (`go/tools/cmd/agentvault-mcp/main.go:35`) — Liam approved moving despite the comment. |
| `docs/CLAUDE_CODEX_REVIEW.md` | `docs/archive/CLAUDE_CODEX_REVIEW.md` | Historical audit report; only mentioned as a footnote in REQUIREMENTS.md prose (not a functional dependency). |
| `docs/DEMO_STORYBOARD.md` | `docs/archive/DEMO_STORYBOARD.md` | Not read by any test/script; 5 soft code-comment references (`go/tools/cmd/x402-demo/main.go` ×3, `view.go`, `scripts/x402-demo-branded.sh`) — Liam approved moving. |
| `docs/EXECUTION_PLAN.md` | `docs/archive/EXECUTION_PLAN.md` | Not read by any test/script. Only appears as a path-string inside `docs/CANDIDATE_SOURCE_MANIFEST.md`'s "Must include" prose (that manifest text still contains the string; nothing dereferences the file itself) and `scripts/test-checkpoint1-packaging.sh`'s grep-check of the manifest's *text* (not of this file's existence). |
| `docs/HACKATHON.md` | `docs/archive/HACKATHON.md` | Same as above — only a path-string inside the manifest's prose/grep-check, no functional read. |
| `docs/SLICE2_LIVE_DEMO.md` | `docs/archive/SLICE2_LIVE_DEMO.md` | Not read by any test/script; 2 soft code-comment references in `scripts/agentvault-up.sh` (troubleshooting pointer) — Liam approved moving. |
| `docs/X402_LIVE_DEMO.md` | `docs/archive/X402_LIVE_DEMO.md` | Not read by any test/script; 3 soft code-comment references in `scripts/agentvault-up.sh` (troubleshooting pointer) — Liam approved moving. |
| `docs/superpowers/evidence/2026-08-12-owner-terminal/*.md` (4 files) | `docs/archive/superpowers/evidence/2026-08-12-owner-terminal/` | Internal evidence notes, only referenced by each other and by moved planning docs. No code/script references. |
| `docs/superpowers/plans/2026-08-04-mcp-agent-surface.md` | `docs/archive/superpowers/plans/` | Only referenced by other moved planning docs (EXECUTION_PLAN.md, archive handoffs). No code/script references. |
| `docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md` | `docs/archive/superpowers/plans/` | Not read by any test/script; 9 soft code-comment references as the doc-comment header on most `agentvault` CLI source files (`main.go`, `up.go`, `demo.go`, `health.go`, `control.go`, `mcpconfig.go`, `output.go`, `owner.go`, `prompts.go`) — Liam approved moving despite the density of references. |
| `docs/superpowers/plans/2026-08-12-owner-terminal-run-your-own.md` | `docs/archive/superpowers/plans/` | No references found anywhere. |
| `docs/superpowers/specs/2026-08-04-mcp-agent-surface-design.md` | `docs/archive/superpowers/specs/` | Not read by any test/script; 1 soft code-comment reference (`go/tools/cmd/agentvault-mcp/main.go:6`) — Liam approved moving. |
| `docs/superpowers/specs/2026-08-12-owner-terminal-run-your-own-design.md` | `docs/archive/superpowers/specs/` | Only referenced by its own sibling plan doc (also moved). |
| `README_AGENTVAULT.md` | `docs/archive/README_AGENTVAULT.md` | Already a 1-line retired stub ("This file is retired — see README.md"). Listed in `docs/CANDIDATE_SOURCE_MANIFEST.md`'s "Must include" prose but **not** in its strict `git ls-files --error-unmatch` commit-proof — safe to move; manifest prose is now stale on this one point (flagged below). |

All moves used `git mv`, so history is preserved (shown as `R` renames in `git status`).

## Kept in place — hard-referenced (would break `go test`/`go vet`/the packaging gate if moved)

| File | Reference |
|---|---|
| `docs/REQUIREMENTS.md` | `go/tools/cmd/agentvault/readme_test.go` reads it via `readRepoDocument()` and asserts on exact content (lines 578, 623). Also a code comment in `prompts.go`/`agentpay.go` and a script comment in `agentvault-vendors.sh`. |
| `docs/JOURNEY_PLAN.md` | Same test file, same mechanism (lines 565, 629). |
| `docs/PROMPTS.md` | `readme_test.go` reads it via `os.ReadFile()` directly and asserts on exact content, headings, and ordering (many assertions, lines 168–367). |
| `AGENTVAULT_NORTH_STAR.md` | `docs/CANDIDATE_SOURCE_MANIFEST.md`'s commit-dependent proof runs `git ls-files --error-unmatch AGENTVAULT_NORTH_STAR.md ...` — a documented, executable gate for the submission commit. |
| `docs/ORCHESTRATOR.md` | Same `git ls-files --error-unmatch` proof, same manifest. (Not on Liam's explicit keep-list, but hard-gated the same way North Star is — kept and flagged rather than guessed at.) |
| `docs/CANDIDATE_SOURCE_MANIFEST.md` | `scripts/test-checkpoint1-packaging.sh` does `require_file "$MANIFEST"` — the packaging test fails outright if this file is missing. |
| `docs/MCP_SERVER.md` | On Liam's explicit keep-list (core doc). Also has many code-comment references in `go/tools/cmd/agentvault/mcpconfig.go` etc. |

## Kept in place — referenced from a kept doc

| File | Reference |
|---|---|
| `docs/research/onboarding-ux-research.md` | Directly pointed to as required reading by three kept core docs: `docs/ORCHESTRATOR.md` ("Direction + evidence: `docs/research/onboarding-ux-research.md`"), `docs/REQUIREMENTS.md`, and `docs/JOURNEY_PLAN.md`. |

## Left untouched — already archived / inherited / out of scope

- `docs/archive/HANDOFF-2026-08-06-resume-task3.md`, `HANDOFF-2026-08-09-codex-takeover.md`, `HANDOFF-2026-08-12-owner-terminal-run-your-own.md`, `PHASE2-DIRECTIVE-2026-08-09.md`, `PHASE2-EXECUTE-2026-08-09.md`, `PHASE2A-GO-2026-08-09.md` — already in `docs/archive/` before this cleanup started; no action needed.
- `docs/archive/SCAFFOLD_SYNC_UPDATE.md` — verified via `diff` against `../fce-sign/SCAFFOLD_SYNC_UPDATE.md`: 99% identical (only local indexer host/credentials differ), genuinely inherited upstream operational content, not AI-slop. Left in place.
- `README.md`, `LICENSE`, `DEPLOYMENT_STEPS.md`, `REPRODUCIBILITY.md`, `TESTNET_DEPLOYMENT.md`, `python/README.md`, `typescript/README.md`, `skills/create-extension/SKILL.md`, `skills/create-extension/references/base-spec.md`, `skills/fcc-deploy-test/SKILL.md` — all pre-fork (first-commit 2026-07-15, matching `../fce-sign` upstream), inherited/operational, or the asserted getting-started doc.
- `docs/superpowers/specs/2026-08-14-owner-monitor-legibility-design.md` — **untracked**, not moved per the method's explicit "ignore untracked scratch" instruction. It is the same category of doc as what moved above (AI-authored design spec); flagged here for Liam to relocate by hand if desired.

## Known stale reference (flagged, not fixed — out of scope: docs only, no manifest content edits requested)

`docs/CANDIDATE_SOURCE_MANIFEST.md`'s "Must include" prose (lines 9–14) still lists
`AGENTVAULT_NORTH_STAR.md`, `README.md`, `README_AGENTVAULT.md`, `docs/ORCHESTRATOR.md`,
`docs/JOURNEY_PLAN.md`, `docs/REQUIREMENTS.md`, `docs/EXECUTION_PLAN.md`, `docs/HACKATHON.md`,
`docs/ARCHITECTURE.md`, `docs/MCP_SERVER.md`, `docs/PROMPTS.md`, `docs/X402_LIVE_DEMO.md`,
`docs/SLICE2_LIVE_DEMO.md` as required submission content. Six of those
(`EXECUTION_PLAN.md`, `HACKATHON.md`, `ARCHITECTURE.md`, `X402_LIVE_DEMO.md`,
`SLICE2_LIVE_DEMO.md`, `README_AGENTVAULT.md`) just moved to `docs/archive/` per
Liam's explicit direction. The manifest's prose is now inaccurate on those six
paths; its strict `git ls-files --error-unmatch` commit-proof only checks
`AGENTVAULT_NORTH_STAR.md`, `README.md`, and `docs/ORCHESTRATOR.md` (all still in
place), so the actual executable gate still passes. Liam may want to update the
manifest prose separately — not done here since that's a content edit, not a move.

## Verification

- `go test ./...` (from `go/tools`): 6 pre-existing failures in `TestREADME_*`,
  all about `README.md` prose missing certain phrases (e.g. "Next: agentvault
  monitor", "scrubbed allowlisted environment"). Confirmed pre-existing and
  unrelated to this cleanup: both `README.md` and `readme_test.go` were already
  modified (`git status` showed them `M`) before this session started, and none
  of the failing assertions reference any file moved above. No move broke a
  test.
- `go vet ./...` (from `go/tools`): clean, no output.
