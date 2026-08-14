package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// simulatedBanner is the ONB-12 / DM-01/02 honest disclosure. It leads
// every 'agentvault' command's help text and every subcommand's startup
// (see newRootCmd's PersistentPreRunE in main.go): this MVP's
// confidentiality and hardware attestation are SIMULATED, and a compromised
// host could forge payments up to the Vault's deposited balance. It never
// claims REAL confidentiality or hardware attestation — verbatim per the
// plan (docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md),
// do not reword.
const simulatedBanner = "SIMULATED demo on Coston2 testnet — confidentiality and hardware attestation are simulated; a compromised host could forge up to the deposited balance. The Vault checks, replay/window, pause, and Owner exit hold in both modes."

// jsonOutput is bound to the root command's global --json persistent flag
// (main.go) and read by emit. A package-level var rather than a parameter
// threaded through every subcommand because it is a single cross-cutting
// presentation switch, the same shape as cobra's own PersistentFlags model:
// bound once at the root, read everywhere a command produces output.
var jsonOutput bool

// emit prints a command's result: indented JSON on stdout when --json is
// set (jsonOutput), or a human-readable line otherwise. Every subcommand's
// success path is meant to funnel through this so --json is honored
// uniformly instead of each command hand-rolling its own output format.
//
// The human path special-cases string and fmt.Stringer so simple messages
// print as plain text rather than a quoted Go value; anything else falls
// back to a %+v struct dump, which is legible but not meant to be
// machine-parsed — callers that need structure should pass --json.
func emit(v any) {
	if jsonOutput {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			failWith(fmt.Sprintf("encode --json output: %v", err), "re-run without --json, or report this as a bug")
		}
		return
	}
	switch t := v.(type) {
	case string:
		fmt.Println(t)
	case fmt.Stringer:
		fmt.Println(t.String())
	default:
		fmt.Printf("%+v\n", t)
	}
}

// failWith reports a command failure and exits — the ONLY error-reporting
// path 'agentvault' subcommands use (ONB-02: clig.dev "state the fix").
// problem names what's wrong; fix is the concrete next command or action
// that resolves it. The message goes to stderr as "<problem>. Fix: <fix>",
// never a raw stack trace or Go panic, and the process exits 1.
//
// Centralizing this (rather than letting each command format its own
// error) is what makes ONB-02 hold uniformly across every subcommand,
// including ones added by later tasks: get the wording right once, here.
func failWith(problem, fix string) {
	fmt.Fprintf(os.Stderr, "%s. Fix: %s\n", problem, fix)
	os.Exit(1)
}
