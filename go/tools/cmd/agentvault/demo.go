// demo.go is Task 6 (half) of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// 'agentvault demo' (ONB-07), which runs the ALREADY-COMMITTED, ALREADY-
// PROVEN branded three-settle-plus-decline arc against the developer's OWN
// instance and reports the outcome. It re-authors NOTHING about the arc
// itself — no settlement logic, no round count, no policy math lives here.
//
// It runs go/tools/cmd/x402-demo (the driver scripts/x402-demo-branded.sh
// itself wraps) DIRECTLY, rather than shelling out to that bash script —
// a deliberate choice, not a shortcut, and one the brief explicitly allows
// ("invoke that existing script (or the x402-demo driver it wraps)"). The
// wrapper script unconditionally SOURCES .env and
// config/coston2/x402-demo.env (`set -a; . file; set +a`), and BOTH files
// assign VAULT/USDT0/FACILITATOR/CHAIN_URL with a plain `=`
// (config/coston2/x402-demo.env:3-5; .env:17) — a plain shell assignment
// unconditionally overwrites whatever the same name already carries in the
// process's inherited environment. That means passing this developer's OWN
// Vault via an env override would be silently discarded the instant the
// script sources that file, and 'agentvault demo' would quietly settle
// against the ORIGINAL hackathon fixture Vault instead of the instance this
// command is supposed to run against (ONB-07: "against the instance").
// Driving the Go binary directly sidesteps this entirely: flag.Parse()
// values always win, with no shell-sourcing step in between.
//
// SELF-CONTAINED, not "against your configured policy" (deliberate, fixed
// after live validation — see below): 'agentvault demo' passes
// -set-policy=true, so EACH RUN the driver composes and submits its OWN
// fresh demo policy (max 0.15 / budget 0.35 / rate 4, vendor = whatever
// payee the primary reference server actually advertises in its 402 — the
// driver's own Step 0b discover402 learns that BEFORE Step 2's SET_POLICY,
// so the allowlist is always correct) at a fresh epoch, keyed to a
// resolved demo credential (resolveDemoCredential — $AGENTVAULT_CREDENTIAL
// if set, else the driver's own "demo-credential" default). This means
// 'agentvault demo' does NOT exercise whatever policy 'agentvault policy
// set' configured; trying THAT policy against your own agent is what the
// separate 'agentvault prompts' command is for instead. Every OTHER flag
// demoDriverArgs builds (-view demo, -reset, -beat6, -budget, and the
// address/URL/token values) is still copied from
// scripts/x402-demo-branded.sh's own `go run` invocation
// (~:87-98) or the driver's own proven defaults — the brief's "do not
// reparametrize the driver's asserted round count" still applies to the
// whole arc shape; -set-policy is the one deliberate divergence, and it is
// the driver's OWN original, more-proven default (scripts/x402-demo.sh's
// and the pre-"pre-live"-softening branded demo's own -set-policy=true) —
// not a new invention.
//
// WHY: live validation on Coston2 (2026-08-08) ran with the PRIOR design
// (-set-policy=false, requiring a caller-set policy) and hit a FATAL crash
// after a fully successful money path (3 real settlements + the real 4th
// decline): `ECIES decrypt: invalid message` at
// go/tools/cmd/x402-demo/main.go:714, the owner-view ENC-18 decrypt. Root
// cause: when the policy in force was the one 'agentvault policy set'
// (owner.go's runPolicySet) composed, its ownerMonitoringPubKey came from
// owner.go's ownerMonitorKey (Keccak256 of a domain-separated seed AND the
// Owner's own private key bytes) — structurally different from what the
// driver derives for itself via demoMonitorKey(*monitorSeedF) (Keccak256 of
// a public flag string only, go/tools/cmd/x402-demo/main.go ~:997). Two
// different keys behind the same nominal "owner monitor" concept, and the
// driver's own decrypt of the round-4 refusal detail is unconditional —
// wrong key there is fatal, not merely a blank pretty-print. -set-
// policy=true fixes this at the root: the driver sets its OWN policy with
// its OWN omPub in the SAME process run that later decrypts with omPriv
// from the SAME demoMonitorKey call, so the keys always match.
package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/spf13/cobra"
)

// demoDriverPkg is the Go package 'agentvault demo' runs, from a working
// directory of <repoRoot>/go/tools — the same "go run ./cmd/x402-demo"
// scripts/x402-demo-branded.sh itself invokes.
const demoDriverPkg = "./cmd/x402-demo"

// demoDeposit/demoBudget/demoPath/demoPaceMs mirror
// scripts/x402-demo-branded.sh's own defaults (DEPOSIT/BUDGET/X402_PATH/
// PACE) verbatim — this file does not reparametrize the arc, only which
// deployed instance and credential it runs against. demoBudget is now
// LOAD-BEARING (not presentation-only): with -set-policy=true (below) it is
// the REAL budget the driver submits as part of its own fresh policy, not
// just text the Owner view prints. 0.35 is the exact, already-proven value
// for the arc's own math against the driver's own untouched defaults
// (-max 0.15, -rate 4, -rounds 4, premium-data priced at 0.10 by the
// unmodified reference server): 3×0.10 = 0.30 ≤ 0.35 (rounds 1-3 settle),
// 4×0.10 = 0.40 > 0.35 (round 4 fails budget-window alone — rate-limit's
// own inclusive boundary, windowCount+1 = 4 ≤ rate 4, still passes on
// round 4, so budget-window is the ONLY rule that fails, matching the
// driver's own hard "single-cause budget-window decline" assertion).
const (
	demoDeposit = "1000000" // 1.00 USDT0 — script's own DEPOSIT default
	demoBudget  = "0.35"    // the arc's own proven budget (now load-bearing, see above)
	demoPath    = "/api/premium-data"
	demoPaceMs  = "1100"

	// demoDefaultCredential is the credential 'agentvault demo' uses when
	// $AGENTVAULT_CREDENTIAL isn't set — matches
	// go/tools/cmd/x402-demo/main.go's own -credential flag default. Since
	// -set-policy=true makes the driver compose and submit its OWN fresh
	// policy keyed to whichever credential it's given (both the policy's
	// credentialHash and every round's request use the SAME *credF value —
	// main.go ~:456/524/583), ANY credential value is self-consistent here:
	// 'agentvault demo' never depends on a credential minted by 'agentvault
	// credential mint' or a policy set by 'agentvault policy set'.
	demoDefaultCredential = "demo-credential"
)

// resolveDemoCredential returns envValue if non-empty, else
// demoDefaultCredential. Pure and directly unit-tested (mirrors
// mcpconfig.go's resolveCredentialValue) so "'agentvault demo' works with
// $AGENTVAULT_CREDENTIAL unset" is provable without touching cobra, the
// process environment, or failWith's real os.Exit.
func resolveDemoCredential(envValue string) string {
	if envValue != "" {
		return envValue
	}
	return demoDefaultCredential
}

// demoDriverArgs is the pure "what do we pass the driver" decision — no
// subprocess, no I/O — so it is directly unit-tested
// (TestDemoDriverArgs_UsesInstance) for the exact property the brief's
// acceptance test names: 'demo' calls the driver WITH the instance's own
// endpoints, never scripts/x402-demo-branded.sh's env-sourced fixture ones.
//
// config/coston2/deployed-addresses.json (the -a flag) is the shared,
// network-wide Flare/FCC contracts registry (FTSO, FDC, the machine
// registry, ...) — NOT Vault-specific, the same file every other command in
// this package already reads via support.DefaultSupport/newOwnerChainHandle
// — so it is resolved under repoRoot, unrelated to which Vault this run
// targets.
//
// -set-policy=true (see this file's header comment for the live-validation
// fix this is): the driver composes and submits its OWN fresh policy each
// run, so 'agentvault demo' is fully self-contained — it needs no
// pre-existing 'agentvault policy set' policy and no credential minted by
// 'agentvault credential mint'.
func demoDriverArgs(repoRoot string, inst Instance, credential, outDir string) []string {
	return []string{
		"-a", filepath.Join(repoRoot, "config", "coston2", "deployed-addresses.json"),
		"-c", inst.RPCURL,
		"-proxy", inst.ProxyURL,
		"-vault", inst.Vault,
		"-usdt0", inst.USDT0,
		"-facilitator", inst.Facilitator,
		"-server", inst.ServerURL,
		"-path", demoPath,
		"-credential", credential,
		"-deposit", demoDeposit,
		"-budget", demoBudget,
		"-token-name", inst.TokenName,
		"-token-version", inst.TokenVersion,
		"-set-policy=true",
		"-view", "demo",
		"-reset",
		"-beat6",
		"-color",
		"-pace-ms", demoPaceMs,
		"-agent-out", filepath.Join(outDir, "agent.view"),
		"-owner-out", filepath.Join(outDir, "owner.view"),
		"-receipts", filepath.Join(outDir, "receipts.json"),
	}
}

// demoResult is the subset of the driver's own receipts.json
// (go/tools/cmd/x402-demo/demo.go's receiptsDoc) 'agentvault demo'
// surfaces: the settlement tx hashes and the decline round's detail. Never
// reparametrized/recomputed here — these are exactly the fields the
// driver's OWN hard assertions (main.go ~:746-754: "expected 3
// settlements", "expected the 4th round to be declined", "expected
// single-cause budget-window decline") already guarantee before this file
// ever sees them.
type demoResult struct {
	Settles      []string `json:"settles"`
	DeclineRound int      `json:"declineRound"`
	DeclineRules []string `json:"declineRules"`
	OutDir       string   `json:"-"` // set by scriptDemoRunner.Run, not part of receipts.json
}

// demoRunner is the seam over "actually run the branded arc." Production
// (scriptDemoRunner) shells out to the driver; tests inject a fake — no
// subprocess, no live chain, no gas spent (mirrors up.go's upRunner).
type demoRunner interface {
	Run(ctx context.Context, inst Instance, credential, outDir string) (demoResult, error)
}

// runDemo is ONB-07's orchestration: hand the instance and credential
// straight to the runner and return exactly what it reports. Kept this
// thin deliberately — see control.go's runPause for the same "call the one
// seam and nothing else" shape — so a regression that made 'demo'
// reparametrize the arc (touch round counts, prices, or policy) would show
// up as a changed demoRunner call, not a passing test.
func runDemo(ctx context.Context, dr demoRunner, inst Instance, credential, outDir string) (demoResult, error) {
	return dr.Run(ctx, inst, credential, outDir)
}

func runDemoWithPolicyMarker(ctx context.Context, dr demoRunner, inst Instance, credential, outDir, markerPath string) (demoResult, error) {
	res, err := runDemo(ctx, dr, inst, credential, outDir)
	vault := common.HexToAddress(inst.Vault)
	if err != nil {
		markerErr := writePolicyTransitionUnknown(markerPath, vault, policyTransitionSourceDemo, "demo failed after it may have changed policy; enclave policy acceptance is unknown")
		if markerErr != nil {
			return res, fmt.Errorf("%w; record incomplete policy transition: %v", err, markerErr)
		}
		return res, err
	}
	if err := clearPolicyTransition(markerPath, vault); err != nil {
		return res, fmt.Errorf("demo completed but clear incomplete policy-transition marker: %w", err)
	}
	return res, nil
}

// scriptDemoRunner is the production demoRunner: invokes command (resolved
// by newScriptDemoRunner to ["go", "run", demoDriverPkg]) from
// <repoRoot>/go/tools, streams stdout/stderr straight through (so a
// developer watching 'agentvault demo' sees the exact same live progress —
// mint/deposit receipts, HTTP round-trips, settle tx hashes — as running
// the driver directly), and on a zero exit parses outDir/receipts.json.
// command is a field (not hardcoded inside Run) so tests can point it at a
// lightweight stand-in executable instead of the real driver — mirrors
// up.go's scriptUpRunner, except the swappable unit here is the whole
// command line, not just a script path, because production targets
// "go run <pkg>" rather than a single executable file.
type scriptDemoRunner struct {
	repoRoot       string
	command        []string // e.g. ["go", "run", "./cmd/x402-demo"]
	stdout, stderr io.Writer
	ownerKey       *ecdsa.PrivateKey
}

// newScriptDemoRunner resolves go/tools/cmd/x402-demo under repoRoot and
// fails clearly (ONB-02) if it isn't there — e.g. 'agentvault demo' run
// from outside the repo checkout, or a checkout that predates this task.
func newScriptDemoRunner(repoRoot string, stdout, stderr io.Writer) (*scriptDemoRunner, error) {
	if repoRoot == "" {
		return nil, fmt.Errorf("could not locate the agent-vault repo root — run 'agentvault demo' from inside your agent-vault repo checkout")
	}
	driverDir := filepath.Join(repoRoot, "go", "tools", "cmd", "x402-demo")
	info, err := os.Stat(driverDir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("go/tools/cmd/x402-demo not found under %s", repoRoot)
	}
	return &scriptDemoRunner{
		repoRoot: repoRoot,
		command:  []string{"go", "run", demoDriverPkg},
		stdout:   stdout, stderr: stderr,
	}, nil
}

func (r *scriptDemoRunner) Run(ctx context.Context, inst Instance, credential, outDir string) (demoResult, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return demoResult{}, fmt.Errorf("create demo output directory %s: %w", outDir, err)
	}

	args := append(append([]string{}, r.command[1:]...), demoDriverArgs(r.repoRoot, inst, credential, outDir)...)
	cmd := exec.CommandContext(ctx, r.command[0], args...)
	cmd.Dir = filepath.Join(r.repoRoot, "go", "tools")
	cmd.Stdout = r.stdout
	cmd.Stderr = r.stderr
	cmd.Stdin = os.Stdin
	cmd.Env = scrubbedForegroundEnv()
	if r.ownerKey != nil {
		cmd.Env = append(cmd.Env, "DEPLOYMENT_PRIVATE_KEY=0x"+common.Bytes2Hex(crypto.FromECDSA(r.ownerKey)))
	}
	if err := cmd.Run(); err != nil {
		return demoResult{}, fmt.Errorf("run the branded demo driver: %w", err)
	}

	receiptsPath := filepath.Join(outDir, "receipts.json")
	data, err := os.ReadFile(receiptsPath)
	if err != nil {
		return demoResult{}, fmt.Errorf("read demo receipts %s: %w", receiptsPath, err)
	}
	var res demoResult
	if err := json.Unmarshal(data, &res); err != nil {
		return demoResult{}, fmt.Errorf("parse demo receipts %s: %w", receiptsPath, err)
	}
	res.OutDir = outDir
	return res, nil
}

// ---- cobra wiring -----------------------------------------------------

// demoCommandResult is 'agentvault demo'`s --json/human output shape.
type demoCommandResult struct {
	Settled      int      `json:"settled"`
	Settles      []string `json:"settles"`
	DeclineRound int      `json:"declineRound"`
	DeclineRules []string `json:"declineRules"`
	OutDir       string   `json:"outDir"`
}

func demoCommandResultFrom(res demoResult) demoCommandResult {
	return demoCommandResult{
		Settled:      len(res.Settles),
		Settles:      res.Settles,
		DeclineRound: res.DeclineRound,
		DeclineRules: res.DeclineRules,
		OutDir:       res.OutDir,
	}
}

func (r demoCommandResult) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Branded demo complete: %d settlement(s) on-chain, then round %d declined (%s).\n",
		r.Settled, r.DeclineRound, strings.Join(r.DeclineRules, ", "))
	for i, h := range r.Settles {
		fmt.Fprintf(&b, "  settle %d: %s\n", i+1, h)
	}
	fmt.Fprintf(&b, "Agent/Owner views + receipts: %s\n", r.OutDir)
	return b.String()
}

// runDemoCmd is ONB-07's cobra entry point. Requires only an Instance
// ('agentvault up') — self-contained otherwise (see this file's header
// comment): $AGENTVAULT_CREDENTIAL is an OPTIONAL override
// (resolveDemoCredential), never a hard requirement, since -set-policy=true
// means the driver sets its own fresh policy keyed to whatever credential
// it's given.
func runDemoCmd(cmd *cobra.Command, args []string) error {
	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}

	credential := resolveDemoCredential(os.Getenv("AGENTVAULT_CREDENTIAL"))

	cwd, err := os.Getwd()
	if err != nil {
		failWith(fmt.Sprintf("determine working directory: %v", err), "re-run from inside your agent-vault repo checkout")
		return nil
	}
	repoRoot, _ := findRepoRoot(cwd) // "" surfaces via newScriptDemoRunner below.

	dr, err := newScriptDemoRunner(repoRoot, cmd.OutOrStdout(), cmd.ErrOrStderr())
	if err != nil {
		failWith(err.Error(), "run 'agentvault demo' from inside your agent-vault repo checkout")
		return nil
	}
	ownerKey, err := loadOwnerPrivateKey(repoRoot)
	if err != nil {
		failWith(fmt.Sprintf("read Owner key: %v", err), "put DEPLOYMENT_PRIVATE_KEY in the private root .env and run 'chmod 600 .env'; do not export or source it")
		return nil
	}
	dr.ownerKey = ownerKey

	outDir := filepath.Join(repoRoot, "demo-out")
	res, err := runDemoWithPolicyMarker(cmd.Context(), dr, inst, credential, outDir, defaultPolicyTransitionPath())
	if err != nil {
		failWith(
			fmt.Sprintf("run the branded demo: %v", err),
			"run 'agentvault status' and 'agentvault doctor' to inspect the retained instance; do not rerun the optional demo blindly",
		)
		return nil
	}

	emit(demoCommandResultFrom(res))
	return nil
}

func scrubbedForegroundEnv() []string {
	allowed := []string{"PATH", "HOME", "TMPDIR", "USER", "SHELL", "GOPATH", "GOCACHE", "GOMODCACHE", "GOPROXY", "SSL_CERT_FILE", "SERVER_REPO"}
	env := make([]string, 0, len(allowed))
	for _, name := range allowed {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}
