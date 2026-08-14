// monitorview.go is the 2026-08-14 owner-monitor legibility pass
// (docs/superpowers/specs/2026-08-14-owner-monitor-legibility-design.md):
// pure rendering/formatting helpers for monitor.go's header panel and
// per-attempt blocks. No verify/decrypt/journal/chain logic lives here —
// only how the already-decided strings are laid out on screen.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// monitorColor gates ANSI color on the monitor's rendered output. Mirrors
// output.go's jsonOutput: a single package-level presentation switch, set
// once in runMonitorCmd from a real TTY check (never inferred mid-render).
// Tests run with a bytes.Buffer (not an *os.File), so monitorColor defaults
// false there — deterministic, color-free substring assertions.
var monitorColor bool

// monitorColorEnabled decides monitorColor's value for a real run: only a
// genuine terminal on out, and only when the user hasn't opted out via the
// standard NO_COLOR convention.
func monitorColorEnabled(out io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := out.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

const (
	ansiReset = "\x1b[0m"
	ansiRed   = "\x1b[31m"
	ansiAmber = "\x1b[33m"
	ansiGreen = "\x1b[32m"
	ansiDim   = "\x1b[2m"
)

// monitorColorize wraps s in code's ANSI escape when monitorColor is on,
// and returns s unchanged otherwise.
func monitorColorize(code, s string) string {
	if !monitorColor {
		return s
	}
	return code + s + ansiReset
}

// monitorStatusColor is the honesty-critical color mapping (design §3):
// DECLINED is red, AUTHORIZED is amber and NEVER green (green would read as
// "paid", and an authorized result is explicitly not settled), VERIFIED is
// a muted green (it refers to real envelope verification), and every other
// label (UNVERIFIED/UNAVAILABLE/DECRYPTION FAILED) is dim.
func monitorStatusColor(status string) string {
	switch status {
	case "DECLINED":
		return ansiRed
	case "AUTHORIZED":
		return ansiAmber
	case "VERIFIED":
		return ansiGreen
	default:
		return ansiDim
	}
}

// monitorDivider is the thin rule printed after every per-attempt block.
const monitorDivider = "────────────────────────────────────────────────────────────────────"

// truncateMonitorID renders a short glance-line form of a hex ID —
// truncation is additive eye-sugar only; writeMonitorBlock always also
// prints the id's full value on its own line.
func truncateMonitorID(id string) string {
	clean := strings.TrimPrefix(id, "0x")
	if len(clean) <= 12 {
		return id
	}
	return clean[:12] + "…"
}

// writeMonitorBlock renders one labeled per-attempt block: a glance line
// (status glyph + status label + truncated attempt id), the full
// attempt_id and (when known) instruction_id each on their own line, any
// additional labeled detail lines, and a trailing divider.
func writeMonitorBlock(out io.Writer, status, attemptID, instructionID string, lines ...string) {
	color := monitorStatusColor(status)
	glyph := monitorColorize(color, "●")
	label := monitorColorize(color, status)
	fmt.Fprintf(out, "%s %s  attempt %s\n", glyph, label, truncateMonitorID(attemptID))
	fmt.Fprintf(out, "    attempt_id:     %s\n", attemptID)
	if instructionID != "" {
		fmt.Fprintf(out, "    instruction_id: %s\n", instructionID)
	}
	for _, line := range lines {
		fmt.Fprintf(out, "    %s\n", line)
	}
	fmt.Fprintln(out, monitorDivider)
}

// monitorHeaderFieldWidth is the padded label width for the header panel's
// aligned data fields (vault balance / policy epoch / pause / active
// machine) — the two purely descriptive fields (retention, policy
// acceptance) are printed as their own literal phrases instead, since the
// design's §5 test contract quotes them verbatim ("policy acceptance:
// UNKNOWN", "latest 256 local attempts").
const monitorHeaderFieldWidth = 16

func writeMonitorHeaderField(out io.Writer, label, value string) {
	fmt.Fprintf(out, "│ %-*s%s\n", monitorHeaderFieldWidth, label+":", value)
}
