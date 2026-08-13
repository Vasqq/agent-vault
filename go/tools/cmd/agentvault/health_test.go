package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

// fakeHealthReader is a healthReader test double — no chain, no proxy HTTP
// call — mirroring go/tools/pkg/agentpay's own chainReader/fakeReader seam.
// Errors are independent per field so partial-report tests prove every read
// survives any one sibling failure.
// proxyOK models whatever a real GET /info would have reported — see
// health.go's header comment for why this is /info now, never /state.
type fakeHealthReader struct {
	machine    common.Address
	paused     bool
	epoch      uint64
	balance    *big.Int
	machineErr error
	pausedErr  error
	epochErr   error
	balanceErr error

	proxyOK bool
}

func (f fakeHealthReader) ActiveMachine(ctx context.Context) (common.Address, error) {
	return f.machine, f.machineErr
}
func (f fakeHealthReader) Paused(ctx context.Context) (bool, error) { return f.paused, f.pausedErr }
func (f fakeHealthReader) PolicyEpoch(ctx context.Context) (uint64, error) {
	return f.epoch, f.epochErr
}
func (f fakeHealthReader) VaultBalance(ctx context.Context) (*big.Int, error) {
	return f.balance, f.balanceErr
}
func (f fakeHealthReader) ProxyReachable(ctx context.Context) bool { return f.proxyOK }

// healthyReader is a fakeHealthReader baseline where every check passes: a
// funded balance, the proxy reachable. Each doctor fault test starts here
// and mutates exactly the one field that should trip its fault, so a
// failing test can only be explained by the ONE thing it changed.
func healthyReader() fakeHealthReader {
	return fakeHealthReader{
		machine: common.HexToAddress("0x00000000000000000000000000000000000bEE"),
		paused:  false,
		epoch:   4,
		balance: big.NewInt(1_000_000),
		proxyOK: true,
	}
}

// --- status (ONB-09) --------------------------------------------------------

// TestStatus_ReportsAndMarksUnavailable is the brief's named test (ONB-09),
// updated for the /info-not-/state fix (see health.go's header comment and
// task-3-report.md's "Fix" section): status always reports the four
// chain-sourced fields correctly, regardless of proxy reachability, and
// ProxyReachable accurately reflects whether the Enclave's GET /info
// answered — never fabricated as true when the proxy is actually down.
// There is no longer a nil-able enclave VALUE field to mark unavailable:
// policyLoaded and the enclave's in-memory policyEpoch are not observable
// through the real external proxy at all (see statusReport's doc comment),
// so the only availability signal left is ProxyReachable itself.
func TestStatus_ReportsAndMarksUnavailable(t *testing.T) {
	inst := testInstance()

	t.Run("proxy reachable (GET /info succeeds): every field reported correctly", func(t *testing.T) {
		hr := healthyReader()
		report, err := runStatus(context.Background(), hr, inst)
		if err != nil {
			t.Fatalf("runStatus: %v", err)
		}
		if report.VaultBalanceAtomic == nil || *report.VaultBalanceAtomic != "1000000" {
			t.Errorf("VaultBalanceAtomic = %v, want %q", report.VaultBalanceAtomic, "1000000")
		}
		if report.PolicyEpoch == nil || *report.PolicyEpoch != 4 {
			t.Errorf("PolicyEpoch = %v, want 4", report.PolicyEpoch)
		}
		if report.ActiveMachine == nil || *report.ActiveMachine != hr.machine.Hex() {
			t.Errorf("ActiveMachine = %v, want %q", report.ActiveMachine, hr.machine.Hex())
		}
		if report.Paused == nil || *report.Paused {
			t.Errorf("Paused = true, want false")
		}
		if !report.ProxyReachable {
			t.Errorf("ProxyReachable = false, want true")
		}
	})

	t.Run("proxy unreachable (GET /info fails): chain fields still correct, ProxyReachable correctly false", func(t *testing.T) {
		hr := healthyReader()
		hr.paused = true // distinct from the "reachable" subtest's value, so a copy/paste bug can't hide behind an identical reading
		hr.proxyOK = false

		report, err := runStatus(context.Background(), hr, inst)
		if err != nil {
			t.Fatalf("runStatus: %v", err)
		}
		if report.VaultBalanceAtomic == nil || *report.VaultBalanceAtomic != "1000000" {
			t.Errorf("VaultBalanceAtomic = %v, want %q (chain reads unaffected by the proxy being down)", report.VaultBalanceAtomic, "1000000")
		}
		if report.PolicyEpoch == nil || *report.PolicyEpoch != 4 {
			t.Errorf("PolicyEpoch = %v, want 4 (chain reads unaffected by the proxy being down)", report.PolicyEpoch)
		}
		if report.Paused == nil || !*report.Paused {
			t.Errorf("Paused = false, want true (chain reads unaffected by the proxy being down)")
		}
		if report.ProxyReachable {
			t.Errorf("ProxyReachable = true, want false — must never be fabricated as reachable")
		}
	})
}

// TestStatus_PropagatesChainError proves a failing chain read surfaces as an
// error rather than a silently fabricated report — mirrors owner_test.go's
// TestFund_PropagatesError.
func TestStatus_PropagatesChainError(t *testing.T) {
	cases := []struct {
		name        string
		inject      func(*fakeHealthReader)
		unavailable string
	}{
		{"balance", func(h *fakeHealthReader) { h.balanceErr = errors.New("balance unavailable") }, "vaultBalanceAtomic"},
		{"epoch", func(h *fakeHealthReader) { h.epochErr = errors.New("epoch unavailable") }, "policyEpoch"},
		{"machine", func(h *fakeHealthReader) { h.machineErr = errors.New("machine unavailable") }, "activeMachine"},
		{"paused", func(h *fakeHealthReader) { h.pausedErr = errors.New("paused unavailable") }, "paused"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hr := healthyReader()
			tc.inject(&hr)
			report, err := runStatus(context.Background(), hr, testInstance())
			if err == nil {
				t.Fatal("runStatus: got nil error, want partial-report error")
			}
			if report.Unavailable[tc.unavailable] == "" {
				t.Errorf("Unavailable does not name %q: %+v", tc.unavailable, report.Unavailable)
			}
			text := report.String()
			fieldUnavailable := false
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(line, tc.unavailable+":") && strings.HasSuffix(line, "unavailable") {
					fieldUnavailable = true
				}
			}
			if !fieldUnavailable {
				t.Errorf("human report does not explicitly mark %s unavailable:\n%s", tc.unavailable, text)
			}
			if (tc.unavailable != "vaultBalanceAtomic" && report.VaultBalanceAtomic == nil) ||
				(tc.unavailable != "policyEpoch" && report.PolicyEpoch == nil) ||
				(tc.unavailable != "activeMachine" && report.ActiveMachine == nil) ||
				(tc.unavailable != "paused" && report.Paused == nil) {
				t.Errorf("successful independent fields disappeared: %+v", report)
			}
			blob, marshalErr := json.Marshal(report)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			if !strings.Contains(string(blob), `"unavailable"`) || !strings.Contains(string(blob), `"`+tc.unavailable+`"`) {
				t.Errorf("JSON lacks explicit availability marker: %s", blob)
			}
		})
	}
}

func TestStatus_EmitsPartialReportBeforeReturningError(t *testing.T) {
	hr := healthyReader()
	hr.epochErr = errors.New("policy epoch unavailable")
	old := jsonOutput
	t.Cleanup(func() { jsonOutput = old })
	for _, jsonMode := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%t", jsonMode), func(t *testing.T) {
			jsonOutput = jsonMode
			out := captureStdout(t, func() {
				if err := emitStatus(context.Background(), hr, testInstance()); err == nil {
					t.Fatal("emitStatus returned nil error")
				}
			})
			if out == "" {
				t.Fatal("emitStatus returned an error without emitting the partial report")
			}
			if !strings.Contains(out, "unavailable") || !strings.Contains(out, "1000000") || !strings.Contains(out, hr.machine.Hex()) {
				t.Errorf("partial output lost availability or successful values:\n%s", out)
			}
		})
	}
}

func TestStatus_PolicyAcceptanceScopeAndMarkerStates(t *testing.T) {
	inst := testInstance()
	vault := common.HexToAddress(inst.Vault)
	t.Run("no marker is explicitly not observable", func(t *testing.T) {
		report, err := runStatusWithPolicyMarker(context.Background(), healthyReader(), inst, filepath.Join(t.TempDir(), "missing.json"))
		if err != nil {
			t.Fatal(err)
		}
		if report.PolicyAcceptance.State != policyAcceptanceNotObservable || !strings.Contains(report.Scope, "externally observable") || !strings.Contains(report.Scope, "cannot prove enclave policy acceptance") {
			t.Fatalf("report = %+v", report)
		}
		blob, _ := json.Marshal(report)
		if !strings.Contains(string(blob), `"policyAcceptance":{"state":"NOT OBSERVABLE"`) {
			t.Fatalf("JSON = %s", blob)
		}
		if !strings.Contains(report.String(), "policyAcceptance:       NOT OBSERVABLE") {
			t.Fatalf("human output:\n%s", report.String())
		}
	})

	t.Run("matching unknown marker is surfaced", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		if err := writePolicyTransitionUnknown(path, vault, policyTransitionSourceDemo, "demo failed after it may have changed policy"); err != nil {
			t.Fatal(err)
		}
		report, err := runStatusWithPolicyMarker(context.Background(), healthyReader(), inst, path)
		if err != nil {
			t.Fatal(err)
		}
		if report.PolicyAcceptance.State != policyAcceptanceUnknown || report.PolicyAcceptance.Source != policyTransitionSourceDemo {
			t.Fatalf("report = %+v", report)
		}
		if !strings.Contains(report.String(), "UNKNOWN") || !strings.Contains(report.String(), "may have changed policy") {
			t.Fatalf("human output:\n%s", report.String())
		}
	})

	t.Run("corrupt marker is unavailable and returns issue", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		report, err := runStatusWithPolicyMarker(context.Background(), healthyReader(), inst, path)
		if err == nil || report.PolicyAcceptance.State != policyAcceptanceUnavailable {
			t.Fatalf("report=%+v err=%v", report, err)
		}
	})
}

// --- doctor (ONB-10) ---------------------------------------------------------

// TestDoctor_EnclaveUnreachable is one of the brief's four named fault
// tests, updated for the /info-not-/state fix: GET /info failing (never
// /state — see health.go's header comment) -> the report names the fault
// AND the fix command, and runDoctor returns a non-nil error.
func TestDoctor_EnclaveUnreachable(t *testing.T) {
	inst := testInstance()
	hr := healthyReader()
	hr.proxyOK = false // models GET /info failing

	report, err := runDoctor(context.Background(), hr, inst, nil)
	if err == nil {
		t.Fatal("runDoctor with the proxy down: got nil error, want one (a check failed)")
	}
	text := report.String()
	if !strings.Contains(text, "not reachable") {
		t.Errorf("report does not name the enclave/proxy-unreachable fault:\n%s", text)
	}
	if !strings.Contains(text, inst.ProxyURL) {
		t.Errorf("report does not name the proxy URL %q:\n%s", inst.ProxyURL, text)
	}
	if !strings.Contains(text, "agentvault up") {
		t.Errorf("report does not contain the fix command 'agentvault up':\n%s", text)
	}
}

// TestDoctor_Unfunded is one of the brief's four named fault tests: balance
// 0 -> the report names the fault AND the fix command.
func TestDoctor_Unfunded(t *testing.T) {
	inst := testInstance()
	hr := healthyReader()
	hr.balance = big.NewInt(0)

	report, err := runDoctor(context.Background(), hr, inst, nil)
	if err == nil {
		t.Fatal("runDoctor with an unfunded Vault: got nil error, want one (a check failed)")
	}
	text := report.String()
	if !strings.Contains(strings.ToLower(text), "unfunded") {
		t.Errorf("report does not name the unfunded-Vault fault:\n%s", text)
	}
	if !strings.Contains(text, "agentvault fund") {
		t.Errorf("report does not contain the fix command 'agentvault fund <amount>':\n%s", text)
	}
}

// TestDoctor_MissingConfig is one of the brief's four named fault tests: no
// instance config loaded -> the report names the fault AND the fix command,
// and NO chain/proxy call is ever attempted (there is no address to call —
// proven by passing a nil healthReader: if runDoctor tried to call it, this
// test would panic instead of failing an assertion).
func TestDoctor_MissingConfig(t *testing.T) {
	loadErr := fmt.Errorf("no instance config at /tmp/does-not-exist/instance.json")

	report, err := runDoctor(context.Background(), nil, Instance{}, loadErr)
	if err == nil {
		t.Fatal("runDoctor with a missing config: got nil error, want one (a check failed)")
	}
	text := report.String()
	if !strings.Contains(text, "no instance config at") {
		t.Errorf("report does not name the missing-config fault:\n%s", text)
	}
	if !strings.Contains(text, "agentvault up") {
		t.Errorf("report does not contain the fix command 'agentvault up':\n%s", text)
	}
	if len(report.Checks) != 1 {
		t.Errorf("Checks = %d entries, want exactly 1 — a missing config must short-circuit before any chain/proxy call is attempted", len(report.Checks))
	}
}

// TestDoctor_ShowsDriftGuidance REPLACES the old TestDoctor_EpochDrift: a
// live epoch-drift COMPARISON is impossible (the enclave's in-memory
// policyEpoch cannot be read through the real external proxy at all — see
// health.go's header comment for the live-validation finding that proved
// this). Instead, doctor always prints a one-line guidance note naming the
// symptom and the fix — checked here on the healthy path, and proven
// "always" by also checking it survives the other two early-return paths
// (an unrelated check failing; config missing entirely).
func TestDoctor_ShowsDriftGuidance(t *testing.T) {
	t.Run("present on a fully healthy report", func(t *testing.T) {
		report, err := runDoctor(context.Background(), healthyReader(), testInstance(), nil)
		if err != nil {
			t.Fatalf("runDoctor on a healthy instance: %v", err)
		}
		if !strings.Contains(report.Guidance, "agentvault policy set") {
			t.Errorf("Guidance = %q, want it to name the fix 'agentvault policy set'", report.Guidance)
		}
		if !strings.Contains(strings.ToLower(report.Guidance), "decline") {
			t.Errorf("Guidance = %q, want it to explain the symptom (payments declining)", report.Guidance)
		}
		text := report.String()
		if !strings.Contains(text, report.Guidance) {
			t.Errorf("rendered report does not include the guidance note:\n%s", text)
		}
	})

	t.Run("still present when another check fails", func(t *testing.T) {
		hr := healthyReader()
		hr.balance = big.NewInt(0)
		report, err := runDoctor(context.Background(), hr, testInstance(), nil)
		if err == nil {
			t.Fatal("runDoctor with an unfunded Vault: got nil error")
		}
		if !strings.Contains(report.Guidance, "agentvault policy set") {
			t.Errorf("Guidance = %q, want the fix present even when another check failed", report.Guidance)
		}
	})

	t.Run("still present when config is missing entirely", func(t *testing.T) {
		report, err := runDoctor(context.Background(), nil, Instance{}, fmt.Errorf("no instance config at /tmp/does-not-exist/instance.json"))
		if err == nil {
			t.Fatal("runDoctor with a missing config: got nil error")
		}
		if !strings.Contains(report.Guidance, "agentvault policy set") {
			t.Errorf("Guidance = %q, want the fix present even when config is missing", report.Guidance)
		}
	})
}

// TestDoctor_AllHealthy_NoError proves doctor does not cry wolf: a fully
// healthy instance reports every check OK and returns a nil error. Without
// this, the fault tests above could all pass trivially if runDoctor always
// failed something.
func TestDoctor_AllHealthy_NoError(t *testing.T) {
	report, err := runDoctor(context.Background(), healthyReader(), testInstance(), nil)
	if err != nil {
		t.Fatalf("runDoctor on a healthy instance: %v", err)
	}
	if !report.OK {
		t.Errorf("report.OK = false, want true")
	}
	for _, c := range report.Checks {
		if !c.OK {
			t.Errorf("check %q = FAIL on a healthy instance (problem: %s)", c.Name, c.Problem)
		}
	}
	if len(report.Checks) != 3 {
		t.Errorf("Checks = %d entries, want exactly 3 (config, enclave reachability, funding) when everything is healthy", len(report.Checks))
	}
}

func TestDoctor_PolicyAcceptanceIsScopedAndFailsClosed(t *testing.T) {
	inst := testInstance()
	vault := common.HexToAddress(inst.Vault)
	t.Run("no marker passes only basic external checks", func(t *testing.T) {
		report, err := runDoctorWithPolicyMarker(context.Background(), healthyReader(), inst, nil, filepath.Join(t.TempDir(), "missing.json"))
		if err != nil {
			t.Fatal(err)
		}
		text := report.String()
		if !strings.Contains(text, "basic externally observable checks OK") || strings.Contains(text, "all checks OK") || report.PolicyAcceptance.State != policyAcceptanceNotObservable {
			t.Fatalf("report=%+v\n%s", report, text)
		}
	})

	t.Run("unknown marker adds FAIL and nonnil error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		if err := writePolicyTransitionUnknown(path, vault, policyTransitionSourcePolicySet, "instruction result unavailable"); err != nil {
			t.Fatal(err)
		}
		report, err := runDoctorWithPolicyMarker(context.Background(), healthyReader(), inst, nil, path)
		if err == nil || report.OK || report.PolicyAcceptance.State != policyAcceptanceUnknown {
			t.Fatalf("report=%+v err=%v", report, err)
		}
		text := report.String()
		if !strings.Contains(text, "[FAIL] policy acceptance") || !strings.Contains(text, "UNKNOWN") {
			t.Fatalf("human output:\n%s", text)
		}
		blob, _ := json.Marshal(report)
		if !strings.Contains(string(blob), `"state":"UNKNOWN"`) || !strings.Contains(string(blob), `"source":"policy-set"`) {
			t.Fatalf("JSON = %s", blob)
		}
	})

	t.Run("mismatched Vault marker fails closed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		other := common.HexToAddress("0x9999999999999999999999999999999999999999")
		if err := writePolicyTransitionUnknown(path, other, policyTransitionSourceDemo, "old instance"); err != nil {
			t.Fatal(err)
		}
		report, err := runDoctorWithPolicyMarker(context.Background(), healthyReader(), inst, nil, path)
		if err == nil || report.PolicyAcceptance.State != policyAcceptanceUnavailable || !strings.Contains(report.PolicyAcceptance.Detail, other.Hex()) {
			t.Fatalf("report=%+v err=%v", report, err)
		}
	})
}

// TestCheckConfig_IncompleteFields covers checkConfig's other branch — a
// config file that loaded fine but is missing a field status/doctor's own
// reads need (ONB-10's "incomplete... config", distinct from "missing"
// entirely).
func TestCheckConfig_IncompleteFields(t *testing.T) {
	inst := testInstance()
	inst.Vault = ""

	check := checkConfig(inst, nil)
	if check.OK {
		t.Fatal("checkConfig with an empty Vault address: OK = true, want false")
	}
	if !strings.Contains(check.Problem, "vault") {
		t.Errorf("Problem = %q, want it to name the missing field %q", check.Problem, "vault")
	}
	if !strings.Contains(check.Fix, "agentvault up") {
		t.Errorf("Fix = %q, want it to contain 'agentvault up'", check.Fix)
	}
}

// --- individual check functions (direct, in addition to the runDoctor-level
// fault tests above) ----------------------------------------------------

func TestCheckEnclaveReachable(t *testing.T) {
	if c := checkEnclaveReachable("http://localhost:6674", true); !c.OK {
		t.Errorf("checkEnclaveReachable(reachable) = %+v, want OK", c)
	}
	c := checkEnclaveReachable("http://localhost:6674", false)
	if c.OK {
		t.Fatal("checkEnclaveReachable(unreachable): OK = true, want false")
	}
	if !strings.Contains(c.Problem, "http://localhost:6674") {
		t.Errorf("Problem = %q, want it to name the proxy URL", c.Problem)
	}
	if !strings.Contains(c.Fix, "agentvault up") {
		t.Errorf("Fix = %q, want it to contain 'agentvault up'", c.Fix)
	}
}

func TestCheckFunded(t *testing.T) {
	if c := checkFunded(big.NewInt(1)); !c.OK {
		t.Errorf("checkFunded(1) = %+v, want OK", c)
	}
	for _, bal := range []*big.Int{big.NewInt(0), nil} {
		c := checkFunded(bal)
		if c.OK {
			t.Fatalf("checkFunded(%v): OK = true, want false", bal)
		}
		if !strings.Contains(c.Fix, "agentvault fund") {
			t.Errorf("Fix = %q, want it to contain 'agentvault fund'", c.Fix)
		}
	}
}

// --- chainHealthReader.ProxyReachable: the one genuinely new HTTP-touching
// path (mirrors agentpay.go's own TeeInfo-based reads / agentpay_test.go's
// httptest patterns). These are also the direct regression guard for the
// live bug this fix addresses: a stub that answers GET /info but 404s on
// anything else (including /state) proves reachability now depends on
// /info alone. Under the OLD (buggy) code — which queried /state — this
// exact stub would have reported unreachable against a healthy enclave. ---

func TestChainHealthReader_ProxyReachable(t *testing.T) {
	t.Run("GET /info succeeds (200 + a valid body): reachable, even though /state 404s", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/info" {
				// Mirrors the live Coston2 finding exactly: GET /state (and
				// anything else) 404s through the real ext-proxy even when
				// the enclave is perfectly healthy.
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}))
		defer srv.Close()

		r := &chainHealthReader{proxyURL: srv.URL}
		if !r.ProxyReachable(context.Background()) {
			t.Fatal("ProxyReachable against a live /info (with /state 404ing): got false, want true — this is the exact bug this fix addresses")
		}
	})

	t.Run("GET /info absent (404): unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		r := &chainHealthReader{proxyURL: srv.URL}
		if r.ProxyReachable(context.Background()) {
			t.Fatal("ProxyReachable against a 404 /info: got true, want false")
		}
	})

	t.Run("proxy down entirely: unreachable, never fabricated as true", func(t *testing.T) {
		down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		down.Close() // closed: connections refused, simulating "proxy down"

		r := &chainHealthReader{proxyURL: down.URL}
		if r.ProxyReachable(context.Background()) {
			t.Fatal("ProxyReachable against a down proxy: got true, want false")
		}
	})
}
