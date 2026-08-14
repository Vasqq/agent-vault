# Owner Monitor — Legibility Pass + Disclosure Relocation

**Date:** 2026-08-14
**Owner (product):** Liam · **Orchestrator:** implementation orchestrator (this chat)
**Surface:** `go/tools/cmd/agentvault/` (owner CLI). Frozen spine (`go/pkg/x402`, `contracts/`, `go/internal/extension`) is **out of scope and untouched.**
**Traces to:** ONB-16 (monitor verify/decrypt + honest labels), DASH-14 (dashboard sibling), JOURNEY_PLAN §7.5 (Agent-flat-DECLINED vs Owner-sees-rule contrast), EXECUTION_PLAN finding 11 (two-view product-story gap). ONB-12 amended (see §4). DM-01/02 preserved.

## 1. Problem

`agentvault monitor` is the Owner terminal — a poll-and-append stream over the local Owner
journal that, per attempt, verifies the native FCC envelope **before** decrypting the Owner-only
`failedRuleIds`. Its output today is a wall of single-line `key=value` records plus a flat header
stack. It is hard to read, and it is the Owner half of the demo's headline contrast (Agent sees
flat `DECLINED`; Owner sees *which rule fired and why*). Separately, the SIMULATED disclosure is
printed twice on `agentvault monitor` (global `PersistentPreRunE` stderr banner **and** the monitor
header's own `— SIMULATED / Coston2 testnet` line), which the Owner finds noisy.

## 2. Goals / Non-goals

**Goals**
- Reformat the monitor's *rendered output* into a titled header panel + per-attempt labeled blocks
  with aligned fields, a status glyph, optional color, and dividers — legible at a glance.
- Relocate the SIMULATED disclosure per §4 so the monitor is data-focused.

**Non-goals (explicitly untouched)**
- The verify-before-decrypt **logic and ordering** (ONB-16 security invariant).
- Journal I/O, decrypt/parse, chain reads, the poll loop's **append-only** nature (no redraw/TUI).
- The frozen spine. No new heavy dependency (no bubbletea/lipgloss). No `--json` behavior change.

## 3. Design — rendering

Append-only model stays. Only the strings emitted by `renderMonitorHeader` and
`renderMonitorRecord` change (plus small helpers, possibly a new `monitorview.go`).

**Header → titled panel.** Bordered panel, aligned label/value columns. Carries: vault balance
(raw atomic value preserved), policy epoch, pause, active machine, retention (`latest 256 local
attempts`), and `policy acceptance: UNKNOWN` (honest monitor-behavior label — kept, it is
monitoring context, not a SIMULATED disclaimer). **No SIMULATED line here** (moved per §4).

**Each attempt → a labeled block**, not a single wall-line:
- Glance line: `● DECLINED  attempt ec225f88…  10:00:01Z` — truncated IDs **for the eye only**.
- Indented labeled fields: `rule fired`, `amount`, `envelope`, and the **full** `attempt_id` and
  `instruction_id` on their own line. Truncation is sugar layered on top; the full value is ALWAYS
  present, so the Owner can correlate to the Agent's `attempt_id` (journey 7.5) and the tests that
  assert full `id.Hex()` still hold.
- A thin divider between records.

**Honest-claim labels preserved verbatim in meaning** (restyle around them, never soften):
`DECLINED`, `AUTHORIZED`, `VERIFIED`, `UNVERIFIED`, `UNAVAILABLE`, `DECRYPTION FAILED`,
`settlement=UNVERIFIED`, `authorization is not proof of payment`, `current active machine`
(rotation limitation), `policy detail not decrypted`, and never the token `PAID` for an authorized
result.

**Color (honesty-critical):**
- `DECLINED` → red · `AUTHORIZED` → **amber, never green** (green reads as "paid"; an authorized
  result is explicitly *not* settled) · `UNVERIFIED`/`UNAVAILABLE`/`DECRYPTION FAILED` → dim.
- `VERIFIED` may be a muted green (it refers to real envelope verification), kept subtle.
- Color gates **off** unless stdout is a real TTY (`golang.org/x/term.IsTerminal`, already vendored)
  and `NO_COLOR` is unset. Mirror the existing package-level `jsonOutput` presentation switch in
  `output.go` with a package-level `monitorColor` set once in `runMonitorCmd`. Tests run color-off →
  deterministic substring assertions.
- Box-drawing/glyphs are UTF-8 (terminal is UTF-8); no ASCII-fallback needed for the demo.

## 4. Design — SIMULATED disclosure relocation (product decision, Liam, informed)

**Decision:** the SIMULATED disclosure shows only where a user reads deliberately, not as a
per-command runtime nag.
- **KEEP (full paragraph):** `agentvault up`, every command's `--help` template, and the README
  getting-started (ONB-13, already present at README line 3 — leave untouched).
- **REMOVE:** the `PersistentPreRunE` per-command stderr banner (`main.go:67`) and the monitor
  header's `— SIMULATED / Coston2 testnet` line.

**TRAP — do not lose the disclosure on `up`.** `up.go` prints **no** banner of its own today; it
inherits the global `PersistentPreRunE` banner. Removing that global banner means the implementer
MUST explicitly print the full `simulatedBanner` at the start of `agentvault up`, or the disclosure
disappears from `up` too. Also keep it in the help template (`root.SetHelpTemplate`, `main.go:74`).

**Requirement edits (make in lockstep with code + tests, as one reviewable change):**
- **ONB-12** — rewrite to: *"`agentvault up`, the getting-started doc, and every command's
  `--help` shall lead with the SIMULATED + testnet disclosure and shall make no claim of REAL
  confidentiality or hardware attestation; other subcommands' runtime output need not repeat it."*
- **DM-02** — **no edit.** It never said "every command"; `up`+help+README satisfy "shall disclose."

## 5. Regression discipline (TDD, red-first)

Baseline is green (`go test ./cmd/agentvault/ -run 'TestMonitor|TestCommandTree_HasMonitor'` → ok).
The layout + disclosure changes move substrings, so `monitor_test.go` assertions are **rewritten
red-first, in lockstep**, and new tests are added to lock the new contract:
- `TestMonitor_HeaderIsSimulatedAndExplicitlyUnknown` → becomes header **omits** SIMULATED, but
  still contains `policy acceptance: UNKNOWN`, `latest 256 local attempts`, the raw balance, epoch.
- New: header/record contain the **full** `attempt_id` and `instruction_id` (truncation is
  additive, never a replacement).
- New: `AUTHORIZED` is **not** wrapped by a green escape (assert amber/no-green) and never emits
  `PAID`.
- New: a divider appears between consecutive records.
- New: a golden-block assertion capturing the full DECLINED render, so the format cannot silently
  drift again.
- New (main/up): `agentvault up` output contains the full `simulatedBanner`; a non-`up`, non-help
  subcommand's runtime output does **not** print it; `--help` still leads with it.
- Every honest-claim phrase in §3 still asserted present on the relevant path.

Then implement the smallest code that greens them. `go vet` clean. Manual visual smoke: render
sample records to a real TTY (seed a journal or `go run`), capture the output as evidence.

## 6. Files in scope

- `go/tools/cmd/agentvault/monitor.go` (render funcs) — and optionally a new
  `go/tools/cmd/agentvault/monitorview.go` for formatting/color helpers.
- `go/tools/cmd/agentvault/monitor_test.go` (rewritten + new assertions).
- `go/tools/cmd/agentvault/main.go` (remove `PersistentPreRunE` banner; keep help-template lead).
- `go/tools/cmd/agentvault/up.go` (+ `up_test.go`) — explicitly print full banner on `up`.
- `docs/REQUIREMENTS.md` — ONB-12 amendment only.
- **Do NOT touch:** README disclosure, the frozen spine, verify/decrypt logic/ordering, `--json`.

## 6b. Follow-up v2 — suppress transient/redundant rows (2026-08-14, post-live)

**Problem (observed live):** every attempt renders twice — a gray `UNAVAILABLE … terminal
result unavailable (state=PENDING)` block while in-flight (`monitor.go:181-182`), then again
as its real `AUTHORIZED`/`DECLINED` outcome, because the `seen[attempt]==fingerprint` dedup
(`monitor.go:112-115`) re-renders when the record's fingerprint changes on the PENDING→terminal
transition. This doubles rows and breaks the row-for-row match with the Agent terminal (Owner
should see exactly "4 AUTHORIZED, 5th DECLINED" per rule-lab phase).

**Fix (PRIMARY, requirement-safe):** render each attempt **exactly once, at its terminal
outcome.** Hold non-terminal (in-flight/PENDING) records — do not render them. When the record
reaches a terminal status, render it once (`AUTHORIZED` / `DECLINED`, or `UNVERIFIED` if envelope
verification fails per ONB-16). Track a per-`attempt_id` "rendered-terminal" set so a post-terminal
fingerprint change (e.g. `updatedAt` bump) cannot re-render it. Genuinely corrupt/missing records
(`entry.Err` / nil `Record`) still render `UNAVAILABLE` per ONB-16.

**ONB-16 doc note (in lockstep):** add one clause clarifying that the monitor holds non-terminal
in-flight records until terminal and renders only corrupt/missing data as `UNAVAILABLE` — so the
requirement matches the code rather than being coded around. DM-02 unaffected.

**SECONDARY (investigate, do NOT silently drop labels):** the block of `UNVERIFIED … signer …
does not match current active machine` rows are **stale records from prior deploys** — the journal
at `~/.agentvault/events` is not scoped to the current vault/machine, so a re-deploy inherits
earlier instances' events. The honest fix is **journal scoping** (namespace events by the current
vault, so a fresh instance starts clean), which removes them *at the source* with no ONB-16
conflict. If journal scoping is not a small, frozen-spine-safe change, DEFER it and document that a
fresh instance does not show them — do **not** hide the ONB-16 `UNVERIFIED` label as a shortcut.

## 7. Done when

- Monitor renders the panel header + labeled per-attempt blocks with aligned fields, status
  glyph/color (TTY-gated, `NO_COLOR`-honoring), full IDs preserved, dividers between records.
- No SIMULATED marker anywhere in monitor runtime output; full disclosure present on `agentvault
  up`, `--help`, and README.
- All monitor/up/main tests green (rewritten + new); `go vet` clean; visual smoke captured.
- ONB-12 amended; DM-02 unchanged; evidence appended to `docs/EXECUTION_PLAN.md`.
