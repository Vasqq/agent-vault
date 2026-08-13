package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

// --- fakeDemoRunner --------------------------------------------------------

// fakeDemoRunner is a demoRunner test double — no subprocess, no chain, no
// gas spent — mirroring up_test.go's countingUpRunner and control_test.go's
// fakeVaultController. It records every (Instance, credential, outDir)
// triple it was called with so a test can assert 'demo' forwards the
// INSTANCE'S OWN endpoints (and the resolved credential) to the runner,
// never a hardcoded fixture.
type fakeDemoRunner struct {
	calls       int
	insts       []Instance
	credentials []string
	outDirs     []string
	result      demoResult
	err         error
}

func (f *fakeDemoRunner) Run(ctx context.Context, inst Instance, credential, outDir string) (demoResult, error) {
	f.calls++
	f.insts = append(f.insts, inst)
	f.credentials = append(f.credentials, credential)
	f.outDirs = append(f.outDirs, outDir)
	return f.result, f.err
}

// wantDemoResult mirrors the branded arc's own proven outcome
// (go/tools/cmd/x402-demo/main.go's hard assertions ~:746-754: exactly 3
// settlements, the 4th round declined by ONLY budget-window) — this is what
// the driver's own receipts.json actually contains after a real run.
// 'agentvault demo' must surface it unchanged, never recompute or
// reparametrize it.
func wantDemoResult() demoResult {
	return demoResult{
		Settles:      []string{"0xaaa1", "0xaaa2", "0xaaa3"},
		DeclineRound: 4,
		DeclineRules: []string{"budget-window"},
		OutDir:       "/tmp/demo-out",
	}
}

// --- TestDemo_RunsBrandedArc (the brief's named test) ----------------------

// TestDemo_RunsBrandedArc is the brief's named test (ONB-07): 'demo' invokes
// the branded arc's runner seam EXACTLY once, forwarding the INSTANCE'S OWN
// endpoints and the resolved credential (not a hardcoded fixture), and
// surfaces its 3-settle+decline outcome unchanged.
func TestDemo_RunsBrandedArc(t *testing.T) {
	inst := testInstance()
	dr := &fakeDemoRunner{result: wantDemoResult()}
	outDir := "/tmp/demo-out"

	got, err := runDemo(context.Background(), dr, inst, "a-real-credential", outDir)
	if err != nil {
		t.Fatalf("runDemo: %v", err)
	}

	if dr.calls != 1 {
		t.Fatalf("demoRunner invoked %d times, want exactly 1", dr.calls)
	}
	if dr.insts[0] != inst {
		t.Errorf("demoRunner.Run called with Instance %+v, want the instance's own endpoints %+v", dr.insts[0], inst)
	}
	if dr.credentials[0] != "a-real-credential" {
		t.Errorf("demoRunner.Run called with credential %q, want %q", dr.credentials[0], "a-real-credential")
	}
	if dr.outDirs[0] != outDir {
		t.Errorf("demoRunner.Run called with outDir %q, want %q", dr.outDirs[0], outDir)
	}

	if len(got.Settles) != 3 {
		t.Errorf("Settles = %v, want exactly 3 (the branded arc's proven settlement count — never reparametrized)", got.Settles)
	}
	if got.DeclineRound != 4 {
		t.Errorf("DeclineRound = %d, want 4", got.DeclineRound)
	}
	if !reflect.DeepEqual(got.DeclineRules, []string{"budget-window"}) {
		t.Errorf("DeclineRules = %v, want [\"budget-window\"]", got.DeclineRules)
	}
}

// TestRunDemo_PropagatesError proves a failing run (e.g. the reference
// server unreachable, or the driver's own SET_POLICY/round loop failing)
// surfaces as an error, not a silent zero-value success.
func TestRunDemo_PropagatesError(t *testing.T) {
	dr := &fakeDemoRunner{err: errors.New("boom: driver exited 1")}
	if _, err := runDemo(context.Background(), dr, testInstance(), "cred", "/tmp/x"); err == nil {
		t.Fatal("runDemo with a failing runner: got nil error")
	}
}

func TestRunDemo_PolicyTransitionMarker(t *testing.T) {
	inst := testInstance()
	vault := common.HexToAddress(inst.Vault)
	t.Run("failure records unknown", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		dr := &fakeDemoRunner{err: errors.New("driver failed")}
		if _, err := runDemoWithPolicyMarker(context.Background(), dr, inst, "cred", "/tmp/x", path); err == nil {
			t.Fatal("runDemoWithPolicyMarker failure returned nil")
		}
		got := readPolicyAcceptance(path, vault)
		if got.State != policyAcceptanceUnknown || got.Source != policyTransitionSourceDemo || !strings.Contains(got.Detail, "may have changed policy") {
			t.Fatalf("marker = %+v", got)
		}
	})

	t.Run("success clears matching marker", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		if err := writePolicyTransitionUnknown(path, vault, policyTransitionSourceDemo, "old failure"); err != nil {
			t.Fatal(err)
		}
		dr := &fakeDemoRunner{result: wantDemoResult()}
		if _, err := runDemoWithPolicyMarker(context.Background(), dr, inst, "cred", "/tmp/x", path); err != nil {
			t.Fatal(err)
		}
		if got := readPolicyAcceptance(path, vault); got.State != policyAcceptanceNotObservable {
			t.Fatalf("marker = %+v, want cleared", got)
		}
	})
}

// --- demoDriverArgs: the pure "what do we pass the driver" decision --------

// argValue returns the value following the first occurrence of flag in
// args, or "" if flag is absent — a small test helper, not production code.
func argValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

// TestDemoDriverArgs_UsesInstance is the most literal proof of the brief's
// "assert it calls the right script with the instance's endpoints": no
// subprocess, no exec — just the pure argument-building function that both
// scriptDemoRunner.Run and (transitively) 'agentvault demo' depend on.
func TestDemoDriverArgs_UsesInstance(t *testing.T) {
	inst := testInstance()
	args := demoDriverArgs("/repo", inst, "my-credential", "/repo/demo-out")

	wantPairs := map[string]string{
		"-c":             inst.RPCURL,
		"-proxy":         inst.ProxyURL,
		"-vault":         inst.Vault,
		"-usdt0":         inst.USDT0,
		"-facilitator":   inst.Facilitator,
		"-server":        inst.ServerURL,
		"-credential":    "my-credential",
		"-token-name":    inst.TokenName,
		"-token-version": inst.TokenVersion,
		"-agent-out":     filepath.Join("/repo/demo-out", "agent.view"),
		"-owner-out":     filepath.Join("/repo/demo-out", "owner.view"),
		"-receipts":      filepath.Join("/repo/demo-out", "receipts.json"),
	}
	for flag, want := range wantPairs {
		if got := argValue(args, flag); got != want {
			t.Errorf("demoDriverArgs: %s = %q, want %q (the instance's own value)", flag, got, want)
		}
	}

	// The brief's "do not reparametrize the driver's asserted round count":
	// the branded arc's own flags (the branded view, a clean 1.00 start,
	// the owner-control beat) must all still be present, unchanged, no
	// matter which instance this runs against.
	for _, want := range []string{"-view", "-reset", "-beat6"} {
		if !containsArg(args, want) {
			t.Errorf("demoDriverArgs is missing %q — the branded arc's own flags must not be dropped", want)
		}
	}

	// -set-policy=true (the live-validation fix, see demo.go's header
	// comment): 'agentvault demo' is self-contained — the driver sets its
	// OWN fresh policy each run, so its own owner-monitor decrypt of the
	// round-4 refusal detail always matches the key it just used to
	// compose that policy. -set-policy=false (the OLD, now-wrong value)
	// must never reappear: that was the exact config that hit a FATAL
	// `ECIES decrypt: invalid message` crash in live validation when the
	// policy in force came from 'agentvault policy set' instead.
	if !containsArg(args, "-set-policy=true") {
		t.Error("demoDriverArgs does not contain -set-policy=true — 'agentvault demo' must be self-contained (see demo.go's header comment)")
	}
	if containsArg(args, "-set-policy=false") {
		t.Error("demoDriverArgs contains -set-policy=false — this is the config that crashed live validation with a FATAL owner-monitor-key mismatch")
	}
}

// TestDemoDriverArgs_AddressesFileUnderRepoRoot proves the shared,
// network-wide Flare addresses file (config/coston2/deployed-addresses.json
// — NOT Vault-specific, the same file every other command in this package
// already reads via support.DefaultSupport) is resolved under the given
// repoRoot rather than hardcoded to a relative path that only works from
// one particular working directory.
func TestDemoDriverArgs_AddressesFileUnderRepoRoot(t *testing.T) {
	args := demoDriverArgs("/repo", testInstance(), "cred", "/out")
	want := filepath.Join("/repo", "config", "coston2", "deployed-addresses.json")
	if got := argValue(args, "-a"); got != want {
		t.Errorf("demoDriverArgs: -a = %q, want %q", got, want)
	}
}

// --- resolveDemoCredential: 'agentvault demo' does NOT hard-require -------
// $AGENTVAULT_CREDENTIAL (self-contained since -set-policy=true — the
// driver sets its own fresh policy keyed to whatever credential it's
// given, so any value, including the built-in default, is self-consistent).

// TestResolveDemoCredential_DefaultsWhenAbsent proves an empty/unset
// $AGENTVAULT_CREDENTIAL does NOT block 'agentvault demo' — it falls back
// to the driver's own "demo-credential" default rather than failWith-ing.
func TestResolveDemoCredential_DefaultsWhenAbsent(t *testing.T) {
	if got := resolveDemoCredential(""); got != demoDefaultCredential {
		t.Errorf("resolveDemoCredential(\"\") = %q, want the default %q", got, demoDefaultCredential)
	}
}

// TestResolveDemoCredential_PrefersOverride proves an explicitly-set
// $AGENTVAULT_CREDENTIAL is still honored (an OPTIONAL override, per the
// live-validation fix — never a requirement).
func TestResolveDemoCredential_PrefersOverride(t *testing.T) {
	if got := resolveDemoCredential("a-real-credential"); got != "a-real-credential" {
		t.Errorf("resolveDemoCredential(\"a-real-credential\") = %q, want it unchanged", got)
	}
}

// --- scriptDemoRunner.Run: the one genuinely new I/O path ------------------
// Mirrors up_test.go's TestScriptUpRunner_Run: exercise the REAL production
// seam (a real subprocess, real argv, real file read) against a stand-in
// command, never the real go/tools/cmd/x402-demo driver — that spends real
// Coston2 gas and is explicitly out of scope for a unit test.

// demoRunnerTestRepoRoot returns a fresh temp dir with a go/tools
// subdirectory already present — scriptDemoRunner.Run always sets the
// subprocess's cwd to <repoRoot>/go/tools (where the real "go run
// ./cmd/x402-demo" must execute from), so every scriptDemoRunner test needs
// that path to exist even when (as here) the injected command is a
// stand-in that doesn't care about its own cwd. Without this, Run would
// fail on the chdir itself, and a test asserting "err != nil" would pass
// for the wrong reason (see the fix that added this helper).
func demoRunnerTestRepoRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "go", "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestScriptDemoRunner_Run proves scriptDemoRunner.Run's actual subprocess +
// argv + receipts.json-read plumbing end to end. The stand-in command only
// has to satisfy the one contract 'demo' depends on: read the driver-style
// flags demoDriverArgs builds and write a receipts.json at the -receipts
// path — it echoes back what it received so the test can confirm the
// INSTANCE's own values (not some other fixture) reached the subprocess.
func TestScriptDemoRunner_Run(t *testing.T) {
	dir := demoRunnerTestRepoRoot(t)
	scriptPath := filepath.Join(dir, "fake-x402-demo.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
RECEIPTS=""
VAULT=""
USDT0=""
FACILITATOR=""
CREDENTIAL=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    -vault) VAULT="$2"; shift 2 ;;
    -usdt0) USDT0="$2"; shift 2 ;;
    -facilitator) FACILITATOR="$2"; shift 2 ;;
    -credential) CREDENTIAL="$2"; shift 2 ;;
    -receipts) RECEIPTS="$2"; shift 2 ;;
    *) shift ;;
  esac
done
cat > "$RECEIPTS" <<EOF
{"vault":"$VAULT","usdt0":"$USDT0","facilitator":"$FACILITATOR","credential":"$CREDENTIAL","settles":["0xaaa1","0xaaa2","0xaaa3"],"declineRound":4,"declineRules":["budget-window"]}
EOF
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "demo-out")
	inst := testInstance()

	var stdout, stderr bytes.Buffer
	r := &scriptDemoRunner{
		repoRoot: dir,
		command:  []string{scriptPath},
		stdout:   &stdout, stderr: &stderr,
	}
	res, err := r.Run(context.Background(), inst, "a-real-credential", outDir)
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, stderr.String())
	}

	// The stand-in echoed back the flags it received — proves the
	// instance's OWN Vault/USDT0/Facilitator and the resolved credential
	// reached the real subprocess argv, not some other fixture.
	var raw struct{ Vault, USDT0, Facilitator, Credential string }
	data, err := os.ReadFile(filepath.Join(outDir, "receipts.json"))
	if err != nil {
		t.Fatalf("read receipts.json: %v", err)
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("parse receipts.json: %v", err)
	}
	if raw.Vault != inst.Vault || raw.USDT0 != inst.USDT0 || raw.Facilitator != inst.Facilitator {
		t.Errorf("stand-in observed Vault=%q USDT0=%q Facilitator=%q, want the instance's own %q/%q/%q",
			raw.Vault, raw.USDT0, raw.Facilitator, inst.Vault, inst.USDT0, inst.Facilitator)
	}
	if raw.Credential != "a-real-credential" {
		t.Errorf("stand-in observed Credential=%q, want %q", raw.Credential, "a-real-credential")
	}

	if len(res.Settles) != 3 || res.DeclineRound != 4 {
		t.Errorf("Run() = %+v, want the stand-in's canned 3-settle+decline result", res)
	}
	if res.OutDir != outDir {
		t.Errorf("Run().OutDir = %q, want %q", res.OutDir, outDir)
	}
}

// TestScriptDemoRunner_Run_ScriptFails proves a non-zero driver exit
// surfaces as an error, not a zero-value success.
func TestScriptDemoRunner_Run_ScriptFails(t *testing.T) {
	dir := demoRunnerTestRepoRoot(t)
	scriptPath := filepath.Join(dir, "fake-x402-demo.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/usr/bin/env bash\necho 'boom' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	r := &scriptDemoRunner{
		repoRoot: dir,
		command:  []string{scriptPath},
		stdout:   &stdout, stderr: &stderr,
	}
	if _, err := r.Run(context.Background(), testInstance(), "cred", filepath.Join(dir, "demo-out")); err == nil {
		t.Fatal("Run with a failing driver: got nil error")
	}
}

// TestScriptDemoRunner_Run_MissingReceipts proves a ZERO-exit driver that
// nonetheless left no receipts.json (e.g. it crashed after settling but
// before writing the artifact) surfaces as an error, not a zero-value
// demoResult presented as success.
func TestScriptDemoRunner_Run_MissingReceipts(t *testing.T) {
	dir := demoRunnerTestRepoRoot(t)
	scriptPath := filepath.Join(dir, "fake-x402-demo.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	r := &scriptDemoRunner{
		repoRoot: dir,
		command:  []string{scriptPath},
		stdout:   &stdout, stderr: &stderr,
	}
	if _, err := r.Run(context.Background(), testInstance(), "cred", filepath.Join(dir, "demo-out")); err == nil {
		t.Fatal("Run with no receipts.json written: got nil error")
	}
}

// TestNewScriptDemoRunner_MissingDriver proves the constructor fails
// clearly when go/tools/cmd/x402-demo isn't found under repoRoot (or
// repoRoot itself is unknown) — mirrors up_test.go's
// TestNewScriptUpRunner_MissingScript.
func TestNewScriptDemoRunner_MissingDriver(t *testing.T) {
	dir := t.TempDir() // no go/tools/cmd/x402-demo here
	if _, err := newScriptDemoRunner(dir, io.Discard, io.Discard); err == nil {
		t.Fatal("newScriptDemoRunner with no driver present: got nil error")
	}
	if _, err := newScriptDemoRunner("", io.Discard, io.Discard); err == nil {
		t.Fatal("newScriptDemoRunner with an empty repoRoot: got nil error")
	}
}

// TestNewScriptDemoRunner_ResolvesDriver proves the happy path: given a
// repoRoot that DOES have go/tools/cmd/x402-demo, the constructor succeeds
// and wires the production "go run ./cmd/x402-demo" command.
func TestNewScriptDemoRunner_ResolvesDriver(t *testing.T) {
	dir := t.TempDir()
	driverDir := filepath.Join(dir, "go", "tools", "cmd", "x402-demo")
	if err := os.MkdirAll(driverDir, 0o755); err != nil {
		t.Fatal(err)
	}

	r, err := newScriptDemoRunner(dir, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("newScriptDemoRunner: %v", err)
	}
	if got := strings.Join(r.command, " "); got != "go run ./cmd/x402-demo" {
		t.Errorf("command = %q, want %q", got, "go run ./cmd/x402-demo")
	}
}
