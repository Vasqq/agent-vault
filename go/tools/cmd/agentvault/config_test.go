package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// testInstance is a fully-populated Instance mirroring the shape of the
// real Coston2 deployment (config/coston2/x402-demo.env, docs/MCP_SERVER.md)
// — every field non-empty, so a round-trip bug in any one of them is
// caught.
func testInstance() Instance {
	return Instance{
		RPCURL:        "https://coston2-api.flare.network/ext/C/rpc",
		ProxyURL:      "http://localhost:6674",
		GatewayURL:    "http://localhost:8790",
		ServerURL:     "http://localhost:4021",
		Vault:         "0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C",
		USDT0:         "0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8",
		Facilitator:   "0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3",
		ActiveMachine: "0x4bf82c0518349587fB69bE0EB447ce6cA2CA7C29",
		Network:       "flare-coston2",
		Scheme:        "exact",
		TokenName:     "Mock USDT0",
		TokenVersion:  "1",
		ChainID:       114,
	}
}

// TestInstance_SaveLoadRoundTrip is the ONB config-model test the brief
// names: save an Instance, load it back from the same path, and assert the
// loaded value equals the original field-for-field. Instance holds only
// comparable (string/int64) fields, so a plain == is a valid, exact
// equality check — no reflect.DeepEqual needed.
func TestInstance_SaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "instance.json")

	want := testInstance()
	if err := want.Save(path); err != nil {
		t.Fatalf("Save(%q): %v", path, err)
	}

	got, err := LoadInstance(path)
	if err != nil {
		t.Fatalf("LoadInstance(%q): %v", path, err)
	}

	if got != want {
		t.Errorf("round-trip mismatch:\n got:  %+v\n want: %+v", got, want)
	}
}

// TestInstance_SaveCreatesParentDir proves Save works on a first run, when
// ~/.agentvault/ (or whatever directory holds the config file) does not
// exist yet — the common case for a brand new clone.
func TestInstance_SaveCreatesParentDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "instance.json")

	if err := testInstance().Save(path); err != nil {
		t.Fatalf("Save(%q) with a missing parent dir: %v", path, err)
	}
	if _, err := LoadInstance(path); err != nil {
		t.Fatalf("LoadInstance(%q) after Save created the parent dir: %v", path, err)
	}
}

// TestLoadInstance_Missing is the brief's second named test: loading a
// config file that does not exist must fail with a clear, specific message
// naming the missing path, not a bare "no such file or directory" — a
// first-time developer needs to be told what's wrong (ONB-02).
//
// It deliberately does NOT assert the error names "agentvault up" (an
// earlier version of this test did): naming the FIX is the caller's job
// via failWith(problem, fix) — see config.go's LoadInstance doc comment —
// so this test instead asserts the inverse, that LoadInstance's own error
// carries no embedded "Fix:" of its own. A prior version embedded
// "Fix: run 'agentvault up' first" directly in this error, which meant
// every caller that (correctly) also supplied its own fix via
// failWith(err.Error(), "run 'agentvault up' first") printed the fix
// TWICE. See TestLoadInstance_MissingComposesToSingleFix below for the
// end-to-end proof that the doubling is gone.
func TestLoadInstance_Missing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "does-not-exist.json")

	_, err := LoadInstance(path)
	if err == nil {
		t.Fatal("LoadInstance on a missing file: got nil error, want one naming the problem")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("LoadInstance error = %q, want it to name the missing path %q", err.Error(), path)
	}
	if strings.Contains(err.Error(), "Fix:") {
		t.Errorf("LoadInstance error = %q, must not embed its own \"Fix:\" — that's the caller's job (failWith)", err.Error())
	}
}

// TestLoadInstance_MissingComposesToSingleFix is the end-to-end proof for
// the doubled-"Fix:" bug fix: when a caller formats LoadInstance's error
// through the EXACT "<problem>. Fix: <fix>" pattern failWith itself uses
// (see output.go's failWith and owner.go's runFundCmd/runPolicySetCmd,
// which both call failWith(err.Error(), "run 'agentvault up' first")), the
// composed message carries exactly ONE "Fix:" clause.
func TestLoadInstance_MissingComposesToSingleFix(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "does-not-exist.json")

	_, err := LoadInstance(path)
	if err == nil {
		t.Fatal("LoadInstance on a missing file: got nil error")
	}

	composed := fmt.Sprintf("%s. Fix: %s", err.Error(), "run 'agentvault up' first")
	if n := strings.Count(composed, "Fix:"); n != 1 {
		t.Errorf("composed failWith-style message = %q, contains %d \"Fix:\" clauses, want exactly 1", composed, n)
	}
}

// TestDefaultInstancePath_UnderHome proves the default config path resolves
// under $HOME/.agentvault/instance.json when $HOME is set — the documented
// default (the plan's Task 0 ambiguity resolution).
func TestDefaultInstancePath_UnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	got := defaultInstancePath()
	want := filepath.Join(home, ".agentvault", "instance.json")
	if got != want {
		t.Errorf("defaultInstancePath() = %q, want %q", got, want)
	}
}
