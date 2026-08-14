package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// --- fakes ---------------------------------------------------------------

// fakePrereqChecker is a prereqChecker test double — no docker, no chain
// dial, no exec.LookPath, no filesystem stat — mirroring every other seam
// in this package (fakeFunder, fakeVaultController, fakeHealthReader).
type fakePrereqChecker struct {
	dockerRunning bool

	funded     bool
	fundedAddr string
	fundedErr  error

	cloudflaredAvailable  bool
	ngrokAvailable        bool
	goAvailable           bool
	forgeAvailable        bool
	castAvailable         bool
	dockerAvailable       bool
	nodeAvailable         bool
	nodeVersion           string
	npmAvailable          bool
	npxAvailable          bool
	curlAvailable         bool
	jqAvailable           bool
	mcpClientAvailable    bool
	dockerComposeReady    bool
	indexerConfigured     bool
	indexerDBUsable       bool
	referenceServerReady  bool
	foundryProjectReady   bool
	requiredLayoutReady   bool
	externalBinariesReady bool
	portsFree             bool
	ngrokProbeErr         error
	ngrokProbeCalls       *int
}

func (f fakePrereqChecker) DockerRunning(ctx context.Context) bool { return f.dockerRunning }
func (f fakePrereqChecker) KeyFunded(ctx context.Context) (bool, string, error) {
	return f.funded, f.fundedAddr, f.fundedErr
}
func (f fakePrereqChecker) TunnelToolAvailable(tool string) bool {
	if tool == "cloudflared" {
		return f.cloudflaredAvailable
	}
	if tool == "ngrok" {
		return f.ngrokAvailable
	}
	return false
}
func (f fakePrereqChecker) ExecutableAvailable(tool string) bool {
	switch tool {
	case "go":
		return f.goAvailable
	case "forge":
		return f.forgeAvailable
	case "cast":
		return f.castAvailable
	case "docker":
		return f.dockerAvailable
	case "node":
		return f.nodeAvailable
	case "npm":
		return f.npmAvailable
	case "npx":
		return f.npxAvailable
	case "curl":
		return f.curlAvailable
	case "jq":
		return f.jqAvailable
	case "claude", "codex", "cursor":
		return f.mcpClientAvailable
	case "cloudflared":
		return f.cloudflaredAvailable
	case "ngrok":
		return f.ngrokAvailable
	default:
		return false
	}
}
func (f fakePrereqChecker) IndexerCredsConfigured() bool { return f.indexerConfigured }
func (f fakePrereqChecker) ToolVersion(ctx context.Context, tool string) (string, error) {
	if !f.ExecutableAvailable(tool) {
		return "", fmt.Errorf("%s not found", tool)
	}
	switch tool {
	case "go":
		return "go version go1.25.1 test", nil
	case "forge", "cast":
		return tool + " Version: 1.3.2-stable", nil
	case "docker":
		return "Docker version 28.3.3", nil
	case "node":
		if f.nodeVersion != "" {
			return f.nodeVersion, nil
		}
		return "v22.17.0", nil
	case "npm", "npx":
		return "10.9.2", nil
	default:
		return tool + " 1.0.0", nil
	}
}
func (f fakePrereqChecker) DockerComposeVersion(ctx context.Context) (string, error) {
	if !f.dockerComposeReady {
		return "", errors.New("docker compose unavailable")
	}
	return "Docker Compose version v2.38.2", nil
}
func (f fakePrereqChecker) IndexerDBUsable(ctx context.Context) error {
	if !f.indexerDBUsable {
		return errors.New("indexer DB unavailable")
	}
	return nil
}
func (f fakePrereqChecker) ReferenceServerReady(ctx context.Context) error {
	if !f.referenceServerReady {
		return errors.New("reference checkout unavailable")
	}
	return nil
}
func (f fakePrereqChecker) FoundryProjectReady(ctx context.Context) error {
	if !f.foundryProjectReady {
		return errors.New("Foundry dependency or generated bindings unavailable")
	}
	return nil
}
func (f fakePrereqChecker) RequiredLayoutMissing() []string {
	if !f.requiredLayoutReady {
		return []string{"scripts/setup-x402-reference.sh"}
	}
	return nil
}
func (f fakePrereqChecker) ExternalBinariesMissing() []string {
	if !f.externalBinariesReady {
		return []string{"agentvault", "agentvault-mcp"}
	}
	return nil
}
func (f fakePrereqChecker) OccupiedPorts(tunnelMode string) []int {
	if !f.portsFree {
		return []int{3402}
	}
	return nil
}
func (f fakePrereqChecker) NgrokTunnelProbe(ctx context.Context) error {
	if f.ngrokProbeCalls != nil {
		*f.ngrokProbeCalls++
	}
	return f.ngrokProbeErr
}

// allMissingPrereqChecker is every prerequisite absent — TestUp_PreflightNamesMissing's fixture.
func allMissingPrereqChecker() fakePrereqChecker {
	return fakePrereqChecker{}
}

// allPresentPrereqChecker is every prerequisite met — the fixture every
// "orchestration should actually run" test starts from.
func allPresentPrereqChecker() fakePrereqChecker {
	return fakePrereqChecker{
		dockerRunning:         true,
		funded:                true,
		fundedAddr:            "0xA0A7D885BeC0E9B466AdAbb036B203624b35c788",
		cloudflaredAvailable:  true,
		ngrokAvailable:        true,
		goAvailable:           true,
		forgeAvailable:        true,
		castAvailable:         true,
		dockerAvailable:       true,
		nodeAvailable:         true,
		npmAvailable:          true,
		npxAvailable:          true,
		curlAvailable:         true,
		jqAvailable:           true,
		mcpClientAvailable:    true,
		dockerComposeReady:    true,
		indexerConfigured:     true,
		indexerDBUsable:       true,
		referenceServerReady:  true,
		foundryProjectReady:   true,
		requiredLayoutReady:   true,
		externalBinariesReady: true,
		portsFree:             true,
	}
}

// countingUpRunner is an upRunner test double: no subprocess, no Docker, no
// chain — records every call (and the reuse flag each was made with) so a
// test can assert the orchestration seam ran exactly N times, mirroring
// control_test.go's fakeVaultController.calls recorder.
type countingUpRunner struct {
	calls  int
	reuses []bool
	result upResult
	err    error
}

func (r *countingUpRunner) Run(ctx context.Context, reuse bool) (upResult, error) {
	r.calls++
	r.reuses = append(r.reuses, reuse)
	return r.result, r.err
}

// wantUpResult is a fully-populated upResult mirroring the real Coston2
// shape (same addresses/ports testInstance() in config_test.go uses,
// ServerURL corrected to :3402 — the reference server's real default port,
// scripts/x402-server.sh's own X402_PORT default) with every health signal
// true, so a bug that drops any one field is caught.
func wantUpResult() upResult {
	return upResult{
		RPCURL:        "https://coston2-api.flare.network/ext/C/rpc",
		ProxyURL:      "http://localhost:6674",
		GatewayURL:    "http://localhost:8790",
		ServerURL:     "http://localhost:3402",
		Vault:         "0x5A2eb4224224aBfF6D47f4369801e6f5fb828c1C",
		USDT0:         "0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8",
		Facilitator:   "0xC7E53972de3334dD5eF56D4Ad054b6841C92DbD3",
		ActiveMachine: "0x4bf82c0518349587fB69bE0EB447ce6cA2CA7C29",
		Network:       "flare-coston2",
		Scheme:        "exact",
		TokenName:     "Mock USDT0",
		TokenVersion:  "1",
		ChainID:       114,

		ServerHealthy:     true,
		GatewayHealthy:    true,
		ProxyHealthy:      true,
		MachineProduction: true,
	}
}

// --- TestUp_PreflightNamesMissing (the brief's named test) ---------------

// TestUp_PreflightNamesMissing is the brief's Step 1 test: with every
// prerequisite absent, 'up --check' names each missing prerequisite and its
// fix, and starts nothing — the orchestration seam is never invoked.
func TestUp_PreflightNamesMissing(t *testing.T) {
	pc := allMissingPrereqChecker()
	ur := &countingUpRunner{result: wantUpResult()}
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json")

	outcome, err := orchestrateUp(context.Background(), pc, ur, instPath, true /* check */, false, "")
	if err == nil {
		t.Fatal("orchestrateUp --check with every prerequisite missing: got nil error")
	}
	if outcome.Preflight.OK {
		t.Fatal("Preflight.OK = true, want false")
	}
	if len(outcome.Preflight.Checks) < 21 {
		t.Fatalf("Checks = %d entries, want complete preflight coverage (at least 21 checks)", len(outcome.Preflight.Checks))
	}
	for _, c := range outcome.Preflight.Checks {
		if c.OK {
			t.Errorf("check %q = OK, want FAIL (every prerequisite is absent)", c.Name)
		}
		if c.Problem == "" {
			t.Errorf("check %q has no Problem text", c.Name)
		}
		if c.Fix == "" {
			t.Errorf("check %q has no Fix text (ONB-02: every failure must state the fix)", c.Name)
		}
	}

	text := strings.ToLower(outcome.Preflight.String())
	for _, want := range []string{
		"go version", "forge version", "cast version", "docker", "compose", "key", "tunnel",
		"indexer config", "indexer database", "node version", "npm version", "npx version",
		"curl", "jq", "reference server", "foundry dependency", "source layout", "agentvault-mcp", "mcp client", "required ports",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("preflight report does not name the missing prerequisite %q:\n%s", want, outcome.Preflight.String())
		}
	}

	if ur.calls != 0 {
		t.Fatalf("orchestration invoked %d times, want 0 — 'up --check' must start nothing", ur.calls)
	}
	if outcome.Instance != nil {
		t.Errorf("Instance = %+v, want nil — nothing was stood up", outcome.Instance)
	}
	if _, statErr := os.Stat(instPath); statErr == nil {
		t.Errorf("instance config written at %s despite --check with missing prerequisites", instPath)
	}
}

// TestUp_FailedPreflightBlocksOrchestrationEvenWithoutCheck proves the
// "Done when ... fails fast" half of the brief holds for plain 'agentvault
// up' too, not only '--check': a missing prerequisite must stop the command
// before any bring-up is attempted, --check or not.
func TestUp_FailedPreflightBlocksOrchestrationEvenWithoutCheck(t *testing.T) {
	pc := allMissingPrereqChecker()
	ur := &countingUpRunner{result: wantUpResult()}
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json")

	_, err := orchestrateUp(context.Background(), pc, ur, instPath, false /* not --check */, false, "")
	if err == nil {
		t.Fatal("orchestrateUp with missing prerequisites (no --check): got nil error")
	}
	if ur.calls != 0 {
		t.Fatalf("orchestration invoked %d times, want 0 — a failed preflight must fail fast even for plain 'up'", ur.calls)
	}
}

func TestUp_NgrokTunnelProbeFailureBlocksOrchestrationBeforeGas(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
	}{
		{name: "auto fallback", mode: "auto"},
		{name: "explicit ngrok", mode: "ngrok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			pc := allPresentPrereqChecker()
			pc.cloudflaredAvailable = false
			pc.ngrokProbeErr = errors.New("authentication failed")
			pc.ngrokProbeCalls = &calls
			ur := &countingUpRunner{result: wantUpResult()}

			outcome, err := orchestrateUp(context.Background(), pc, ur, filepath.Join(t.TempDir(), "instance.json"), false, false, tc.mode)
			if err == nil {
				t.Fatal("orchestrateUp with unusable ngrok config: got nil error")
			}
			if outcome.Preflight.OK {
				t.Fatalf("Preflight.OK = true, want false:\n%s", outcome.Preflight.String())
			}
			if calls != 1 {
				t.Fatalf("ngrok tunnel probe calls = %d, want 1", calls)
			}
			if ur.calls != 0 {
				t.Fatalf("orchestration invoked %d times, want 0 before gas-spending Phase A", ur.calls)
			}
			text := strings.ToLower(outcome.Preflight.String())
			for _, want := range []string{"ngrok", "authentication", "config", "add-authtoken", "up --check"} {
				if !strings.Contains(text, want) {
					t.Errorf("preflight failure omits actionable %q guidance:\n%s", want, outcome.Preflight.String())
				}
			}
		})
	}
}

func TestRunPreflight_NgrokTunnelProbeOnlyForSelectedNgrok(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mode      string
		cloud     bool
		wantCalls int
	}{
		{name: "auto prefers cloudflared", mode: "auto", cloud: true, wantCalls: 0},
		{name: "explicit cloudflared", mode: "cloudflared", cloud: true, wantCalls: 0},
		{name: "none", mode: "none", cloud: false, wantCalls: 0},
		{name: "auto falls back to configured ngrok", mode: "auto", cloud: false, wantCalls: 1},
		{name: "explicit configured ngrok", mode: "ngrok", cloud: false, wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			pc := allPresentPrereqChecker()
			pc.cloudflaredAvailable = tc.cloud
			pc.ngrokProbeCalls = &calls

			report := runPreflight(context.Background(), pc, tc.mode, "claude")
			if !report.OK {
				t.Fatalf("configured tunnel preflight failed:\n%s", report.String())
			}
			if calls != tc.wantCalls {
				t.Fatalf("ngrok tunnel probe calls = %d, want %d", calls, tc.wantCalls)
			}
		})
	}
}

func TestSystemPrereqChecker_NgrokProbeRejectsSyntaxOnlyUnauthenticatedConfig(t *testing.T) {
	binDir := t.TempDir()
	writeExecutable(t, filepath.Join(binDir, "ngrok"), `#!/bin/sh
if [ "$1 $2" = "config check" ]; then
  echo "Valid configuration file"
  exit 0
fi
echo "ERR_NGROK_4018: authentication failed: no authtoken configured" >&2
exit 1
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	checker := &systemPrereqChecker{}
	err := checker.NgrokTunnelProbe(context.Background())
	if err == nil {
		t.Fatal("syntax-valid but unauthenticated ngrok config passed readiness probe")
	}
	if text := strings.ToLower(err.Error()); !strings.Contains(text, "authentication") && !strings.Contains(text, "authtoken") {
		t.Fatalf("ngrok readiness error is not actionable: %v", err)
	}
}

func TestSystemPrereqChecker_NgrokProbeSuccessMarkerCleansUpProcess(t *testing.T) {
	binDir := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "ngrok-probe.pid")
	writeExecutable(t, filepath.Join(binDir, "ngrok"), `#!/bin/sh
if [ "$1" != "http" ]; then
  echo "expected real tunnel handshake" >&2
  exit 64
fi
echo $$ > "$NGROK_PROBE_PID_FILE"
printf '%s\n' '{"lvl":"info","msg":"started tunnel","url":"https://probe.example"}'
exec sleep 30
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("NGROK_PROBE_PID_FILE", pidFile)

	checker := &systemPrereqChecker{}
	if err := checker.NgrokTunnelProbe(context.Background()); err != nil {
		t.Fatalf("ngrok readiness probe with success marker: %v", err)
	}
	payload, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("probe did not start the fake ngrok tunnel: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(payload)))
	if err != nil {
		t.Fatalf("invalid probe pid %q: %v", payload, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		err = syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ngrok readiness probe process %d remains after successful check (kill(0)=%v)", pid, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestUp_CheckStopsBeforeOrchestrationEvenWhenHealthy is the inverse of the
// above: --check must start nothing REGARDLESS of readiness, not merely
// when something is broken (it is a dry run, not just an early-exit-on-
// failure path).
func TestUp_CheckStopsBeforeOrchestrationEvenWhenHealthy(t *testing.T) {
	pc := allPresentPrereqChecker()
	ur := &countingUpRunner{result: wantUpResult()}
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json")

	outcome, err := orchestrateUp(context.Background(), pc, ur, instPath, true, false, "")
	if err != nil {
		t.Fatalf("orchestrateUp --check with every prerequisite met: %v", err)
	}
	if !outcome.Preflight.OK {
		t.Fatalf("Preflight.OK = false, want true: %s", outcome.Preflight.String())
	}
	if ur.calls != 0 {
		t.Fatalf("orchestration invoked %d times, want 0 — --check must start nothing even when every prerequisite is met", ur.calls)
	}
	if outcome.Instance != nil {
		t.Errorf("Instance = %+v, want nil under --check", outcome.Instance)
	}
	if _, statErr := os.Stat(instPath); statErr == nil {
		t.Error("instance config written despite --check")
	}
}

// --- TestUp_WritesInstanceConfig (the brief's named test) ----------------

// TestUp_WritesInstanceConfig is the brief's Step 2 test: given a stubbed
// successful bring-up (the orchestration result injected, no shell/Docker/
// chain touched), 'up' writes a complete Instance (every field populated)
// and a health summary, and the saved config round-trips.
func TestUp_WritesInstanceConfig(t *testing.T) {
	pc := allPresentPrereqChecker()
	want := wantUpResult()
	ur := &countingUpRunner{result: want}
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json")

	outcome, err := orchestrateUp(context.Background(), pc, ur, instPath, false, false, "")
	if err != nil {
		t.Fatalf("orchestrateUp: %v", err)
	}
	if ur.calls != 1 {
		t.Fatalf("orchestration invoked %d times, want exactly 1", ur.calls)
	}
	if ur.reuses[0] != false {
		t.Errorf("orchestration invoked with reuse=%v, want false", ur.reuses[0])
	}
	if !outcome.Preflight.OK {
		t.Fatalf("Preflight.OK = false, want true: %s", outcome.Preflight.String())
	}
	if outcome.Instance == nil {
		t.Fatal("Instance = nil, want a populated Instance")
	}

	// Every field populated — reflection-based (not a hand-listed field
	// check) so this stays correct if Instance ever grows a field, and so
	// it's proving PRODUCTION code (instanceFromUpResult + orchestrateUp)
	// populates every field, not merely that a hand-built fixture does.
	v := reflect.ValueOf(*outcome.Instance)
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		name := v.Type().Field(i).Name
		switch f.Kind() {
		case reflect.String:
			if f.String() == "" {
				t.Errorf("Instance.%s is empty, want populated", name)
			}
		case reflect.Int64:
			if f.Int() == 0 {
				t.Errorf("Instance.%s is zero, want populated", name)
			}
		default:
			t.Fatalf("Instance.%s has unexpected kind %s — update this test for the new field type", name, f.Kind())
		}
	}

	// The brief's explicit "assert the saved config round-trips."
	got, err := LoadInstance(instPath)
	if err != nil {
		t.Fatalf("LoadInstance(%q): %v", instPath, err)
	}
	if got != *outcome.Instance {
		t.Errorf("round-trip mismatch:\n got:  %+v\n want: %+v", got, *outcome.Instance)
	}

	if outcome.Health == nil {
		t.Fatal("Health = nil, want a populated health summary")
	}
	if !outcome.Health.ServerHealthy || !outcome.Health.GatewayHealthy || !outcome.Health.ProxyHealthy || !outcome.Health.MachineProduction {
		t.Errorf("Health = %+v, want every signal true (the injected upResult reported all healthy)", *outcome.Health)
	}
	if outcome.Health.Reused {
		t.Error("Health.Reused = true, want false — this was a fresh bring-up, not a reuse")
	}
}

// TestUp_OrchestrationFailurePropagates proves a failing bring-up (the
// script exited non-zero) surfaces as an error and writes NO config —
// mirrors owner_test.go's TestFund_PropagatesError.
func TestUp_OrchestrationFailurePropagates(t *testing.T) {
	pc := allPresentPrereqChecker()
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json")
	ur := &countingUpRunner{err: errors.New("boom: docker compose up failed")}

	outcome, err := orchestrateUp(context.Background(), pc, ur, instPath, false, false, "")
	if err == nil {
		t.Fatal("orchestrateUp with a failing orchestration run: got nil error")
	}
	if outcome.Instance != nil {
		t.Errorf("Instance = %+v, want nil on a failed bring-up", outcome.Instance)
	}
	if _, statErr := os.Stat(instPath); statErr == nil {
		t.Error("instance config written despite a failed bring-up")
	}
}

// --- --reuse (ONB-01: shell skips Phase A; Go still runs orchestration) ---

func TestUp_ReuseRunsOrchestrationWhenInstanceExists(t *testing.T) {
	pc := allPresentPrereqChecker()
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json")

	existing := testInstance()
	if err := existing.Save(instPath); err != nil {
		t.Fatalf("Save: %v", err)
	}

	result := wantUpResult()
	result.ProxyURL = "https://fresh-tunnel.example"
	result.ActiveMachine = "0x9999999999999999999999999999999999999999"
	result.Reused = true
	ur := &countingUpRunner{result: result}
	outcome, err := orchestrateUp(context.Background(), pc, ur, instPath, false, true /* reuse */, "")
	if err != nil {
		t.Fatalf("orchestrateUp --reuse: %v", err)
	}
	if ur.calls != 1 {
		t.Fatalf("orchestration invoked %d times, want 1 — --reuse must restart services/register the machine", ur.calls)
	}
	if len(ur.reuses) != 1 || !ur.reuses[0] {
		t.Fatalf("runner reuse flags = %v, want [true]", ur.reuses)
	}
	want := instanceFromUpResult(result)
	if outcome.Instance == nil || *outcome.Instance != want {
		t.Errorf("Instance = %+v, want authoritative runner result %+v", outcome.Instance, want)
	}
	if outcome.Health == nil || !outcome.Health.Reused {
		t.Errorf("Health.Reused = %+v, want true", outcome.Health)
	}
	saved, err := LoadInstance(instPath)
	if err != nil {
		t.Fatalf("LoadInstance: %v", err)
	}
	if saved != want {
		t.Errorf("saved Instance = %+v, want runner result %+v", saved, want)
	}
}

// TestUp_ReuseFallsThroughWhenNoExistingInstance proves --reuse is "skip
// redeploy IF present," not "require presence": with nothing to reuse, it
// still brings the stack up fresh.
func TestUp_ReuseFallsThroughWhenNoExistingInstance(t *testing.T) {
	pc := allPresentPrereqChecker()
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json") // nothing written here yet

	ur := &countingUpRunner{result: wantUpResult()}
	outcome, err := orchestrateUp(context.Background(), pc, ur, instPath, false, true, "")
	if err != nil {
		t.Fatalf("orchestrateUp --reuse with no existing config: %v", err)
	}
	if ur.calls != 1 {
		t.Fatalf("orchestration invoked %d times, want exactly 1 — --reuse with nothing to reuse must still bring the stack up", ur.calls)
	}
	if ur.reuses[0] != true {
		t.Errorf("orchestration invoked with reuse=%v, want true (passed through to the script)", ur.reuses[0])
	}
	if outcome.Health == nil || outcome.Health.Reused {
		t.Errorf("Health.Reused = %+v, want false — this was a fresh bring-up", outcome.Health)
	}
}

func TestUp_ReuseDoesNotGuessWhenScriptFallsBackToFreshDeploy(t *testing.T) {
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instance.json")
	if err := testInstance().Save(instPath); err != nil {
		t.Fatal(err)
	}
	result := wantUpResult()
	result.Reused = false
	ur := &countingUpRunner{result: result}
	outcome, err := orchestrateUp(context.Background(), allPresentPrereqChecker(), ur, instPath, false, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if ur.calls != 1 || len(ur.reuses) != 1 || !ur.reuses[0] {
		t.Fatalf("runner calls/reuse = %d/%v, want 1/[true]", ur.calls, ur.reuses)
	}
	if outcome.Health == nil || outcome.Health.Reused {
		t.Errorf("Health.Reused = %+v, want false from script result", outcome.Health)
	}
}

// --- individual preflight check-builder functions -------------------------
// (direct, in addition to the orchestrateUp-level tests above — mirrors
// health_test.go's TestCheckEnclaveReachable/TestCheckEpochDrift/TestCheckFunded.)

func TestCheckDockerRunning(t *testing.T) {
	if c := checkDockerRunning(true); !c.OK {
		t.Errorf("checkDockerRunning(true) = %+v, want OK", c)
	}
	c := checkDockerRunning(false)
	if c.OK {
		t.Fatal("checkDockerRunning(false): OK = true, want false")
	}
	if !strings.Contains(c.Fix, "Docker") {
		t.Errorf("Fix = %q, want it to mention Docker", c.Fix)
	}
}

func TestCheckKeyFunded(t *testing.T) {
	if c := checkKeyFunded(true, "0xA0A7D885BeC0E9B466AdAbb036B203624b35c788", nil); !c.OK {
		t.Errorf("checkKeyFunded(funded) = %+v, want OK", c)
	}

	t.Run("key not set", func(t *testing.T) {
		c := checkKeyFunded(false, "", nil)
		if c.OK {
			t.Fatal("OK = true, want false")
		}
		if !strings.Contains(c.Problem, "Owner private key") || !strings.Contains(c.Problem, ".env") {
			t.Errorf("Problem = %q, want it to name the private .env Owner-key field", c.Problem)
		}
		if !strings.Contains(c.Fix, "faucet.flare.network") {
			t.Errorf("Fix = %q, want the Coston2 faucet URL", c.Fix)
		}
		for _, stale := range []string{"source .env", "export"} {
			if strings.Contains(c.Problem+" "+c.Fix, stale) {
				t.Errorf("Owner-key guidance still contains stale %q instruction: problem=%q fix=%q", stale, c.Problem, c.Fix)
			}
		}
	})

	t.Run("key set but unfunded", func(t *testing.T) {
		addr := "0xA0A7D885BeC0E9B466AdAbb036B203624b35c788"
		c := checkKeyFunded(false, addr, nil)
		if c.OK {
			t.Fatal("OK = true, want false")
		}
		if !strings.Contains(c.Problem, addr) {
			t.Errorf("Problem = %q, want it to name the address %q", c.Problem, addr)
		}
	})

	t.Run("chain read error", func(t *testing.T) {
		c := checkKeyFunded(false, "", errors.New("boom: dial tcp refused"))
		if c.OK {
			t.Fatal("OK = true, want false")
		}
		if !strings.Contains(c.Problem, "boom") {
			t.Errorf("Problem = %q, want it to surface the underlying error", c.Problem)
		}
		if !strings.Contains(c.Fix, "CHAIN_URL") {
			t.Errorf("Fix = %q, want RPC remediation for an RPC read error", c.Fix)
		}
	})

	t.Run("malformed key is not reported as an RPC failure", func(t *testing.T) {
		c := checkKeyFunded(false, "", errors.New("parse DEPLOYMENT_PRIVATE_KEY: invalid hex string"))
		if c.OK {
			t.Fatal("OK = true, want false")
		}
		if !strings.Contains(c.Fix, "64") || !strings.Contains(c.Fix, "DEPLOYMENT_PRIVATE_KEY") || !strings.Contains(c.Fix, ".env") {
			t.Errorf("Fix = %q, want a concrete 64-hex-character key remediation", c.Fix)
		}
		if strings.Contains(c.Fix, "source .env") || strings.Contains(c.Fix, "export") {
			t.Errorf("malformed Owner-key guidance exposes stale environment setup: problem=%q fix=%q", c.Problem, c.Fix)
		}
		if strings.Contains(c.Fix, "CHAIN_URL") {
			t.Errorf("Fix = %q, malformed key remediation must remain distinct from RPC-read remediation", c.Fix)
		}
	})
}

func TestRunPreflight_RequiredExecutablesOneAtATime(t *testing.T) {
	tests := []struct {
		name string
		drop func(*fakePrereqChecker)
		fix  string
	}{
		{name: "go", drop: func(pc *fakePrereqChecker) { pc.goAvailable = false }, fix: "go.dev/dl"},
		{name: "forge", drop: func(pc *fakePrereqChecker) { pc.forgeAvailable = false }, fix: "foundryup"},
		{name: "cast", drop: func(pc *fakePrereqChecker) { pc.castAvailable = false }, fix: "foundryup"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pc := allPresentPrereqChecker()
			tc.drop(&pc)
			report := runPreflight(context.Background(), pc, "")
			if report.OK {
				t.Fatalf("runPreflight with %s missing: OK=true\n%s", tc.name, report.String())
			}
			var found *preflightCheck
			for i := range report.Checks {
				if strings.Contains(strings.ToLower(report.Checks[i].Name), tc.name) {
					found = &report.Checks[i]
					break
				}
			}
			if found == nil {
				t.Fatalf("missing executable %q has no named check:\n%s", tc.name, report.String())
			}
			if found.OK || !strings.Contains(found.Problem, tc.name) || !strings.Contains(found.Fix, tc.fix) {
				t.Errorf("check for missing %s = %+v, want named problem and exact remediation containing %q", tc.name, *found, tc.fix)
			}
		})
	}
}

func TestUpCheck_RealCLIWithEmptyPATHNamesToolsAndStartsNothing(t *testing.T) {
	if os.Getenv("AGENTVAULT_TEST_HELPER") == "up-check-empty-path" {
		root := newRootCmd()
		root.SetArgs([]string{"up", "--check"})
		_ = root.Execute()
		return
	}

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(repo, "runner-invoked")
	stub := "#!/bin/sh\nprintf invoked > \"$AGENTVAULT_RUNNER_MARKER\"\nexit 97\n"
	if err := os.WriteFile(filepath.Join(repo, upScriptRelPath), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	writeOwnerEnv(t, repo, strings.Repeat("1", 64), 0o600)

	cmd := exec.Command(os.Args[0], "-test.run=^TestUpCheck_RealCLIWithEmptyPATHNamesToolsAndStartsNothing$")
	cmd.Dir = repo
	cmd.Env = []string{
		"AGENTVAULT_TEST_HELPER=up-check-empty-path",
		"AGENTVAULT_RUNNER_MARKER=" + marker,
		"AGENTVAULT_TUNNEL=none",
		"HOME=" + t.TempDir(),
		"PATH=" + t.TempDir(),
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("agentvault up --check with an empty PATH: exit 0, want non-zero\n%s", out)
	}
	text := string(out)
	for _, tool := range []string{"go", "forge", "cast"} {
		if !strings.Contains(text, tool) {
			t.Errorf("safe CLI preflight did not name missing %q:\n%s", tool, text)
		}
	}
	for _, fix := range []string{"go.dev/dl", "foundryup"} {
		if !strings.Contains(text, fix) {
			t.Errorf("safe CLI preflight omitted executable remediation %q:\n%s", fix, text)
		}
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("orchestration marker state = %v, want absent: --check must invoke the runner zero times", statErr)
	}
}

// TestUp_BannerAlwaysPrintedOnRuntime is the spec's "up trap" test
// (2026-08-14 owner-monitor legibility design §4/§5): now that the global
// PersistentPreRunE banner is gone, 'agentvault up' must print the full
// disclosure itself, unconditionally and first — even when preflight fails
// immediately (as it does here, on an empty PATH) — or the disclosure
// silently disappears from 'up' entirely. Mirrors
// TestUpCheck_RealCLIWithEmptyPATHNamesToolsAndStartsNothing's real-CLI
// subprocess pattern so this exercises the actual runUpCmd wiring, not a
// stand-in.
func TestUp_BannerAlwaysPrintedOnRuntime(t *testing.T) {
	if os.Getenv("AGENTVAULT_TEST_HELPER") == "up-banner-empty-path" {
		root := newRootCmd()
		root.SetArgs([]string{"up", "--check"})
		_ = root.Execute()
		return
	}

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	stub := "#!/bin/sh\nexit 97\n"
	if err := os.WriteFile(filepath.Join(repo, upScriptRelPath), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	writeOwnerEnv(t, repo, strings.Repeat("1", 64), 0o600)

	cmd := exec.Command(os.Args[0], "-test.run=^TestUp_BannerAlwaysPrintedOnRuntime$")
	cmd.Dir = repo
	cmd.Env = []string{
		"AGENTVAULT_TEST_HELPER=up-banner-empty-path",
		"AGENTVAULT_TUNNEL=none",
		"HOME=" + t.TempDir(),
		"PATH=" + t.TempDir(),
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("agentvault up --check with an empty PATH: exit 0, want non-zero\n%s", out)
	}
	text := string(out)
	if !strings.Contains(text, simulatedBanner) {
		t.Fatalf("agentvault up did not print the SIMULATED disclosure banner:\n%s", text)
	}
}

func TestCheckTunnelMode(t *testing.T) {
	cases := []struct {
		name, mode         string
		cloudflared, ngrok bool
		wantSelected       string
		wantOK             bool
	}{
		{"default prefers cloudflared", "", true, true, "cloudflared", true},
		{"auto falls back to ngrok", "auto", false, true, "ngrok", true},
		{"auto requires a tool", "auto", false, false, "", false},
		{"explicit cloudflared exact", "cloudflared", false, true, "", false},
		{"explicit ngrok exact", "ngrok", true, false, "", false},
		{"explicit none needs neither", "none", false, false, "none", true},
		{"invalid", "wireguard", true, true, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			selected, check := checkTunnelMode(tc.mode, tc.cloudflared, tc.ngrok)
			if selected != tc.wantSelected || check.OK != tc.wantOK {
				t.Fatalf("checkTunnelMode(%q, %t, %t) = (%q, %+v), want selected=%q OK=%t", tc.mode, tc.cloudflared, tc.ngrok, selected, check, tc.wantSelected, tc.wantOK)
			}
			if !check.OK && (check.Problem == "" || check.Fix == "") {
				t.Errorf("failed check is not actionable: %+v", check)
			}
			if tc.mode == "wireguard" && (!strings.Contains(check.Problem, "wireguard") || !strings.Contains(check.Fix, "auto, cloudflared, ngrok, none")) {
				t.Errorf("invalid-mode check does not name bad value and valid modes: %+v", check)
			}
		})
	}
}

func TestUpScript_TunnelDefaultAndSelectionOrder(t *testing.T) {
	data, err := os.ReadFile("../../../../scripts/agentvault-up.sh")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `AGENTVAULT_TUNNEL="${AGENTVAULT_TUNNEL:-auto}"`) {
		t.Fatal("agentvault-up.sh does not default AGENTVAULT_TUNNEL to auto")
	}
	auto := strings.Index(text, "auto)")
	cloud := strings.Index(text[auto:], "command -v cloudflared")
	ngrok := strings.Index(text[auto:], "command -v ngrok")
	if auto < 0 || cloud < 0 || ngrok < 0 || cloud >= ngrok {
		t.Fatalf("auto selection must check cloudflared before ngrok")
	}
}

func TestUpScript_ResultReportsActualPhaseAReuse(t *testing.T) {
	data, err := os.ReadFile("../../../../scripts/agentvault-up.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"reused": $REUSE_OK`) {
		t.Fatal("agentvault-up.sh result JSON does not report actual Phase A REUSE_OK")
	}
}

const (
	reuseHarnessOwner       = "0x1111111111111111111111111111111111111111"
	reuseHarnessVault       = "0x2222222222222222222222222222222222222222"
	reuseHarnessUSDT0       = "0x3333333333333333333333333333333333333333"
	reuseHarnessFacilitator = "0x4444444444444444444444444444444444444444"
	reuseHarnessOther       = "0x5555555555555555555555555555555555555555"
	reuseHarnessDiamond     = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	reuseHarnessExtensionID = "0x0000000000000000000000000000000000000000000000000000000000010000"
)

type reuseHarnessOptions struct {
	missingConfig      bool
	fresh              bool
	reachFirstCastSend bool
	reachStartServices bool
	startServicesFail  bool
	postBuildFail      bool
	config             map[string]string
	stubEnv            map[string]string
}

func validReuseConfig() map[string]string {
	return map[string]string{
		"VAULT_ADDRESS":       reuseHarnessVault,
		"USDT0_ADDRESS":       reuseHarnessUSDT0,
		"FACILITATOR_ADDRESS": reuseHarnessFacilitator,
		"EXTENSION_ID":        reuseHarnessExtensionID,
		"INSTRUCTION_SENDER":  reuseHarnessVault,
		"OWNER_ADDRESS":       reuseHarnessOwner,
		"CHAIN_ID":            "114",
		"USDT0_DECIMALS":      "6",
	}
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("write executable %s: %v", path, err)
	}
}

// runCopiedUpScriptReuseHarness executes a byte-for-byte copy of the real
// orchestration script inside a throwaway repo. Every command that could
// mutate external state (forge, cast send, go, service scripts) is shadowed
// by an inert stub. The first fresh-Phase-A command and the first Phase-B
// script both stop deliberately, so the harness can prove the reuse decision
// without Docker, a network connection, a live process, or a transaction.
func runCopiedUpScriptReuseHarness(t *testing.T, opts reuseHarnessOptions) (output, marker string) {
	t.Helper()
	repo := t.TempDir()
	for _, dir := range []string{
		filepath.Join(repo, "scripts"),
		filepath.Join(repo, "config"),
		filepath.Join(repo, "config", "coston2"),
		filepath.Join(repo, "bin"),
		filepath.Join(repo, "go", "tools"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	realScript, err := os.ReadFile("../../../../scripts/agentvault-up.sh")
	if err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(repo, upScriptRelPath)
	if err := os.WriteFile(scriptPath, realScript, 0o755); err != nil {
		t.Fatal(err)
	}

	stubDefaults := map[string]string{
		"STUB_CHAIN_ID":           "114",
		"STUB_VAULT_CODE":         "0x60006000",
		"STUB_USDT0_CODE":         "0x60006000",
		"STUB_FACILITATOR_CODE":   "0x60006000",
		"STUB_VAULT_OWNER":        reuseHarnessOwner,
		"STUB_VAULT_USDT0":        reuseHarnessUSDT0,
		"STUB_VAULT_EXTENSION_ID": "65536 [6.5536e4]",
		"STUB_REGISTRY_SENDER":    reuseHarnessVault,
		"STUB_FACILITATOR_OWNER":  reuseHarnessOwner,
		"STUB_SUPPORTED_TOKEN":    "true",
		"STUB_CAST_FAIL_MATCH":    "",
	}
	for k, v := range opts.stubEnv {
		stubDefaults[k] = v
	}
	var envFile strings.Builder
	envFile.WriteString("CHAIN=coston2\n")
	envFile.WriteString("FOUNDRY_CHAIN=coston2\n")
	envFile.WriteString("CHAIN_URL=http://rpc.invalid\n")
	envFile.WriteString("TEE_DIAMOND=" + reuseHarnessDiamond + "\n")
	if opts.reachStartServices {
		envFile.WriteString("AGENTVAULT_TUNNEL=cloudflared\n")
	} else {
		envFile.WriteString("AGENTVAULT_TUNNEL=none\n")
	}
	if opts.reachStartServices {
		envFile.WriteString("EXT_PROXY_URL=https://stale-proxy.example\n")
		envFile.WriteString("EXT_PROXY_HOST_URL=https://stale-host.example\n")
	}
	for _, key := range []string{
		"STUB_CHAIN_ID", "STUB_VAULT_CODE", "STUB_USDT0_CODE", "STUB_FACILITATOR_CODE",
		"STUB_VAULT_OWNER", "STUB_VAULT_USDT0", "STUB_VAULT_EXTENSION_ID",
		"STUB_REGISTRY_SENDER", "STUB_FACILITATOR_OWNER", "STUB_SUPPORTED_TOKEN",
		"STUB_CAST_FAIL_MATCH",
	} {
		value := strings.ReplaceAll(stubDefaults[key], "'", "'\\''")
		envFile.WriteString(key + "='" + value + "'\n")
	}
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte(envFile.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	if !opts.missingConfig {
		config := opts.config
		if config == nil {
			config = validReuseConfig()
		}
		var configFile strings.Builder
		configFile.WriteString("# inert reuse harness metadata\n")
		for _, key := range []string{
			"EXTENSION_ID", "INSTRUCTION_SENDER", "VAULT_ADDRESS", "USDT0_ADDRESS",
			"FACILITATOR_ADDRESS", "OWNER_ADDRESS", "CHAIN_ID", "USDT0_DECIMALS",
		} {
			if value, ok := config[key]; ok {
				configFile.WriteString(key + "=" + value + "\n")
			}
		}
		if err := os.WriteFile(filepath.Join(repo, "config", "extension.env"), []byte(configFile.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	markerPath := filepath.Join(repo, "commands.log")
	castStub := `#!/usr/bin/env bash
set -u
echo "cast $*" >> "$AGENTVAULT_TEST_MARKER"
if [[ -n "${STUB_CAST_FAIL_MATCH:-}" && "$*" == *"$STUB_CAST_FAIL_MATCH"* ]]; then
  exit 65
fi
case "${1:-}" in
  wallet)
	case "${2:-}" in
	  address) echo "` + reuseHarnessOwner + `" ;;
	  new)
	    fixture_key="$(printf '2%.0s' {1..64})"
	    printf '[{"address":"%s","private_key":"0x%s"}]\n' "` + reuseHarnessOther + `" "$fixture_key"
	    ;;
	  *) exit 64 ;;
	esac
    ;;
  chain-id) echo "$STUB_CHAIN_ID" ;;
  code)
    case "${2:-}" in
      "` + strings.ToLower(reuseHarnessVault) + `") echo "$STUB_VAULT_CODE" ;;
      "` + strings.ToLower(reuseHarnessUSDT0) + `") echo "$STUB_USDT0_CODE" ;;
      "` + strings.ToLower(reuseHarnessFacilitator) + `") echo "$STUB_FACILITATOR_CODE" ;;
      *) echo "0x" ;;
    esac
    ;;
  to-dec) echo 65536 ;;
  call)
    case "${3:-}" in
      'owner()(address)')
        if [[ "${2:-}" == "` + reuseHarnessVault + `" ]]; then echo "$STUB_VAULT_OWNER"; else echo "$STUB_FACILITATOR_OWNER"; fi
        ;;
      'USDT0()(address)') echo "$STUB_VAULT_USDT0" ;;
      'extensionId()(uint256)') echo "$STUB_VAULT_EXTENSION_ID" ;;
      'getTeeExtensionInstructionsSender(uint256)(address)') echo "$STUB_REGISTRY_SENDER" ;;
      'supportedTokens(address)(bool)') echo "$STUB_SUPPORTED_TOKEN" ;;
      *) exit 64 ;;
    esac
    ;;
  send)
	if [[ "${AGENTVAULT_TEST_REACH_FIRST_CAST_SEND:-}" == "1" ]]; then
	  if [[ "${CHAIN+x}" == "x" || "${FOUNDRY_CHAIN+x}" == "x" ]]; then
	    echo "cast send env DIRTY CHAIN=${CHAIN-<unset>} FOUNDRY_CHAIN=${FOUNDRY_CHAIN-<unset>}" >> "$AGENTVAULT_TEST_MARKER"
	  else
	    echo "cast send env CLEAN CHAIN=<unset> FOUNDRY_CHAIN=<unset>" >> "$AGENTVAULT_TEST_MARKER"
	  fi
	  exit 99
	fi
    echo "MUTATING cast send blocked" >> "$AGENTVAULT_TEST_MARKER"
    exit 99
    ;;
  *) exit 64 ;;
esac
`
	writeExecutable(t, filepath.Join(repo, "bin", "cast"), castStub)
	forgeStub := `#!/usr/bin/env bash
set -u
echo "forge $*" >> "$AGENTVAULT_TEST_MARKER"
case "${1:-}" in
  build)
    exit 0
    ;;
  create)
    if [[ "${CHAIN+x}" == "x" || "${FOUNDRY_CHAIN+x}" == "x" ]]; then
      echo "forge create env DIRTY CHAIN=${CHAIN-<unset>} FOUNDRY_CHAIN=${FOUNDRY_CHAIN-<unset>}" >> "$AGENTVAULT_TEST_MARKER"
    else
      echo "forge create env CLEAN CHAIN=<unset> FOUNDRY_CHAIN=<unset>" >> "$AGENTVAULT_TEST_MARKER"
    fi
	if [[ "${AGENTVAULT_TEST_REACH_FIRST_CAST_SEND:-}" != "1" ]]; then
	  exit 42
	fi
	case "${2:-}" in
	  "test/mocks/SettlementUSDT0.sol:SettlementUSDT0") echo "Deployed to: ` + reuseHarnessUSDT0 + `" ;;
	  "contracts/AgentVault.sol:AgentVault") echo "Deployed to: ` + reuseHarnessVault + `" ;;
	  "test/mocks/X402Facilitator.sol:X402Facilitator") echo "Deployed to: ` + reuseHarnessFacilitator + `" ;;
	  *) exit 64 ;;
	esac
    ;;
  *) exit 42 ;;
esac
`
	writeExecutable(t, filepath.Join(repo, "bin", "forge"), forgeStub)
	writeExecutable(t, filepath.Join(repo, "bin", "jq"), "#!/bin/sh\ncase \"${2:-}\" in\n  .gatewayPrivateKey) printf '0x'; printf '2%.0s' $(seq 1 64); printf '\\n' ;;\n  .vendorPrivateKey) printf '0x'; printf '3%.0s' $(seq 1 64); printf '\\n' ;;\n  *) cat >/dev/null; printf '0x'; printf '4%.0s' $(seq 1 64); printf '\\n' ;;\nesac\n")
	goExit := "43"
	curlExit := "1"
	x402Exit := "44"
	if opts.reachStartServices {
		goExit = "0"
		curlExit = "0"
		x402Exit = "0"
	}
	goStub := "#!/bin/sh\necho \"go $*\" >> \"$AGENTVAULT_TEST_MARKER\"\nexit " + goExit + "\n"
	if opts.reachStartServices {
		goStub = "#!/usr/bin/env bash\nPROJECT_DIR=\"$(cd \"$(dirname \"$0\")/..\" && pwd)\"\necho \"go $*\" >> \"$AGENTVAULT_TEST_MARKER\"\nif [[ \"$*\" == *\"./cmd/check-tee-state\"* ]]; then\n  env_file=absent\n  backup=absent\n  [[ -f \"$PROJECT_DIR/.env\" ]] && env_file=present\n  [[ -f \"$PROJECT_DIR/.env.agentvault-up.bak\" ]] && backup=present\n  echo \"after-post-build env_file=$env_file backup=$backup\" >> \"$AGENTVAULT_TEST_MARKER\"\n  exit 63\nfi\nexit 0\n"
	}
	writeExecutable(t, filepath.Join(repo, "bin", "go"), goStub)
	writeExecutable(t, filepath.Join(repo, "bin", "curl"), "#!/bin/sh\necho \"curl $*\" >> \"$AGENTVAULT_TEST_MARKER\"\nexit "+curlExit+"\n")
	writeExecutable(t, filepath.Join(repo, "bin", "sleep"), "#!/bin/sh\nexit 0\n")
	if opts.reachStartServices {
		writeExecutable(t, filepath.Join(repo, "bin", "cloudflared"), "#!/bin/sh\necho 'INF https://fresh-agentvault.trycloudflare.com'\n/bin/sleep 2\n")
	}
	writeExecutable(t, filepath.Join(repo, "scripts", "x402-server.sh"), "#!/bin/sh\necho phase-b-x402 >> \"$AGENTVAULT_TEST_MARKER\"\nexit "+x402Exit+"\n")
	startServicesStub := "#!/usr/bin/env bash\nset -u\nPROJECT_DIR=\"$(cd \"$(dirname \"$0\")/..\" && pwd)\"\nenv_file=absent\nif [[ -f \"$PROJECT_DIR/.env\" ]]; then\n  env_file=present\n  set -a\n  source \"$PROJECT_DIR/.env\"\n  set +a\nfi\nproxy_key=absent\nproxy_reuses_owner=no\nif [[ \"${PROXY_PRIVATE_KEY:-}\" =~ ^0x[0-9a-fA-F]{64}$ ]]; then proxy_key=valid; fi\nif [[ -n \"${PROXY_PRIVATE_KEY:-}\" && \"${PROXY_PRIVATE_KEY}\" == \"${DEPLOYMENT_PRIVATE_KEY:-}\" ]]; then proxy_reuses_owner=yes; fi\necho \"start-services url=${EXT_PROXY_URL-<unset>} env_file=$env_file owner=${INITIAL_OWNER-<unset>} governance=${GOVERNANCE_SIGNERS-<unset>} threshold=${GOVERNANCE_THRESHOLD-<unset>} proxy_key=$proxy_key proxy_reuses_owner=$proxy_reuses_owner\" >> \"$AGENTVAULT_TEST_MARKER\"\nif [[ \"${AGENTVAULT_TEST_START_SERVICES_FAIL:-0}\" == \"1\" ]]; then exit 61; fi\nexit 0\n"
	writeExecutable(t, filepath.Join(repo, "scripts", "start-services.sh"), startServicesStub)
	postBuildStub := "#!/usr/bin/env bash\nset -u\nPROJECT_DIR=\"$(cd \"$(dirname \"$0\")/..\" && pwd)\"\nenv_file=absent\nif [[ -f \"$PROJECT_DIR/.env\" ]]; then\n  env_file=present\n  set -a\n  source \"$PROJECT_DIR/.env\"\n  set +a\nfi\necho \"post-build url=${EXT_PROXY_URL-<unset>} host=${EXT_PROXY_HOST_URL-<unset>} env_file=$env_file owner=${INITIAL_OWNER-<unset>} governance=${GOVERNANCE_SIGNERS-<unset>} threshold=${GOVERNANCE_THRESHOLD-<unset>}\" >> \"$AGENTVAULT_TEST_MARKER\"\nif [[ \"${AGENTVAULT_TEST_POST_BUILD_FAIL:-0}\" == \"1\" ]]; then exit 62; fi\nexit 0\n"
	writeExecutable(t, filepath.Join(repo, "scripts", "post-build.sh"), postBuildStub)
	writeExecutable(t, filepath.Join(repo, "scripts", "use-chain.sh"), "#!/bin/sh\necho MUTATING-use-chain-blocked >> \"$AGENTVAULT_TEST_MARKER\"\nexit 99\n")

	args := []string{"--result-file", filepath.Join(repo, "result.json")}
	if !opts.fresh {
		args = append(args, "--reuse")
	}
	cmd := exec.Command(scriptPath, args...)
	cmd.Dir = repo
	serviceDir := filepath.Join(repo, "home", ".agentvault")
	if err := os.MkdirAll(serviceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	servicePath := filepath.Join(serviceDir, "service-secrets.json")
	serviceJSON := `{"schemaVersion":1,"gatewayPrivateKey":"0x` + strings.Repeat("2", 64) + `","vendorPrivateKey":"0x` + strings.Repeat("3", 64) + `"}`
	if err := os.WriteFile(servicePath, []byte(serviceJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd.Stdin = strings.NewReader(strings.Repeat("1", 64) + "\n")
	cmd.Env = []string{
		"AGENTVAULT_TEST_MARKER=" + markerPath,
		"HOME=" + filepath.Join(repo, "home"),
		"LC_ALL=C",
		"PATH=" + filepath.Join(repo, "bin") + ":/usr/bin:/bin",
		"AGENTVAULT_SERVICE_SECRETS_PATH=" + servicePath,
	}
	if opts.reachFirstCastSend {
		cmd.Env = append(cmd.Env, "AGENTVAULT_TEST_REACH_FIRST_CAST_SEND=1")
	}
	if opts.startServicesFail {
		cmd.Env = append(cmd.Env, "AGENTVAULT_TEST_START_SERVICES_FAIL=1")
	}
	if opts.postBuildFail {
		cmd.Env = append(cmd.Env, "AGENTVAULT_TEST_POST_BUILD_FAIL=1")
	}
	out, _ := cmd.CombinedOutput() // deliberate stub exits make non-zero expected
	if opts.reachStartServices {
		envAfter, envErr := os.ReadFile(filepath.Join(repo, ".env"))
		backupState := "absent"
		if _, statErr := os.Stat(filepath.Join(repo, ".env.agentvault-up.bak")); statErr == nil {
			backupState = "present"
		} else if !os.IsNotExist(statErr) {
			t.Fatal(statErr)
		}
		restored := envErr == nil && string(envAfter) == envFile.String()
		f, openErr := os.OpenFile(markerPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if openErr != nil {
			t.Fatal(openErr)
		}
		if _, writeErr := f.WriteString("after-run env_restored=" + map[bool]string{true: "yes", false: "no"}[restored] + " backup=" + backupState + "\n"); writeErr != nil {
			_ = f.Close()
			t.Fatal(writeErr)
		}
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	markerData, readErr := os.ReadFile(markerPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	return string(out), string(markerData)
}

func TestUpScript_ForgeCreateClearsInheritedFoundryChainSelectors(t *testing.T) {
	out, marker := runCopiedUpScriptReuseHarness(t, reuseHarnessOptions{fresh: true})
	if !strings.Contains(marker, "forge build") || !strings.Contains(marker, "forge create test/mocks/SettlementUSDT0.sol:SettlementUSDT0") {
		t.Fatalf("fresh inert harness did not reach the first forge create after build:\noutput:\n%s\ncommands:\n%s", out, marker)
	}
	if !strings.Contains(marker, "forge create env CLEAN CHAIN=<unset> FOUNDRY_CHAIN=<unset>") {
		t.Fatalf("first forge create inherited a Foundry chain selector from .env:\noutput:\n%s\ncommands:\n%s", out, marker)
	}
	if strings.Contains(marker, "forge create env DIRTY") {
		t.Fatalf("first forge create reported a dirty environment:\n%s", marker)
	}
	for _, forbidden := range []string{"MUTATING cast send", "MUTATING-start-services", "MUTATING-post-build", "MUTATING-use-chain"} {
		if strings.Contains(marker, forbidden) {
			t.Fatalf("inert harness reached forbidden operation %q:\n%s", forbidden, marker)
		}
	}
}

func TestUpScript_CastSendClearsInheritedFoundryChainSelectors(t *testing.T) {
	out, marker := runCopiedUpScriptReuseHarness(t, reuseHarnessOptions{fresh: true, reachFirstCastSend: true})
	for _, command := range []string{
		"forge create test/mocks/SettlementUSDT0.sol:SettlementUSDT0",
		"forge create contracts/AgentVault.sol:AgentVault",
		"forge create test/mocks/X402Facilitator.sol:X402Facilitator",
		"cast send " + reuseHarnessFacilitator + " addSupportedToken(address) " + reuseHarnessUSDT0,
	} {
		if !strings.Contains(marker, command) {
			t.Fatalf("fresh inert harness did not reach %q:\noutput:\n%s\ncommands:\n%s", command, out, marker)
		}
	}
	if strings.Contains(marker, "cast send env DIRTY") {
		t.Fatalf("first cast send inherited a Foundry chain selector from .env:\noutput:\n%s\ncommands:\n%s", out, marker)
	}
	if !strings.Contains(marker, "cast send env CLEAN CHAIN=<unset> FOUNDRY_CHAIN=<unset>") {
		t.Fatalf("first cast send did not report a clean Foundry environment:\noutput:\n%s\ncommands:\n%s", out, marker)
	}
	for _, forbidden := range []string{"MUTATING cast send", "MUTATING-start-services", "MUTATING-post-build", "MUTATING-use-chain"} {
		if strings.Contains(marker, forbidden) {
			t.Fatalf("inert harness reached forbidden operation %q:\n%s", forbidden, marker)
		}
	}
}

func TestUpScript_ServiceScriptsUseFreshProxyURLsAndRestoreEnv(t *testing.T) {
	for _, tc := range []struct {
		name              string
		startServicesFail bool
		postBuildFail     bool
	}{
		{name: "success"},
		{name: "start-services failure", startServicesFail: true},
		{name: "post-build failure", postBuildFail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, marker := runCopiedUpScriptReuseHarness(t, reuseHarnessOptions{
				reachStartServices: true,
				startServicesFail:  tc.startServicesFail,
				postBuildFail:      tc.postBuildFail,
			})
			t.Logf("inert command marker:\n%s", marker)
			ownerFlow := "owner=" + reuseHarnessOwner + " governance=" + reuseHarnessOwner + " threshold=1"
			if !strings.Contains(marker, "start-services") || !strings.Contains(marker, ownerFlow) {
				t.Fatalf("start-services did not receive the key-derived Owner/governance identity:\noutput:\n%s\ncommands:\n%s", out, marker)
			}
			if !strings.Contains(marker, "start-services url=http://localhost:6674 env_file=absent") {
				t.Fatalf("start-services did not receive the fresh local proxy URL with stale .env hidden:\noutput:\n%s\ncommands:\n%s", out, marker)
			}
			if !strings.Contains(marker, "proxy_key=valid proxy_reuses_owner=no") {
				t.Fatalf("start-services did not receive a fresh proxy key distinct from the Owner key:\noutput:\n%s\nredacted command states:\n%s", out, marker)
			}
			if strings.Contains(marker, "start-services url=https://stale-proxy.example") {
				t.Fatalf("start-services reloaded the stale EXT_PROXY_URL from .env:\n%s", marker)
			}
			if !strings.Contains(marker, "after-run env_restored=yes backup=absent") {
				t.Fatalf("original .env was not restored cleanly after the run:\n%s", marker)
			}
			if !tc.startServicesFail && !strings.Contains(marker, "post-build url=http://localhost:6674 host=https://fresh-agentvault.trycloudflare.com env_file=absent") {
				t.Fatalf("post-build did not receive the fresh proxy URLs with stale .env hidden:\noutput:\n%s\ncommands:\n%s", out, marker)
			}
			if !tc.startServicesFail && (!strings.Contains(marker, "post-build") || strings.Count(marker, ownerFlow) < 2) {
				t.Fatalf("post-build did not receive the same key-derived Owner/governance identity:\noutput:\n%s\ncommands:\n%s", out, marker)
			}
			if strings.Contains(marker, "post-build url=https://stale-proxy.example") || strings.Contains(marker, "host=https://stale-host.example") {
				t.Fatalf("post-build reloaded stale proxy configuration from .env:\n%s", marker)
			}
			if tc.startServicesFail && strings.Contains(marker, "post-build") {
				t.Fatalf("forced start-services failure continued into post-build:\n%s", marker)
			}
			if !tc.startServicesFail && !tc.postBuildFail && !strings.Contains(marker, "after-post-build env_file=present backup=absent") {
				t.Fatalf(".env was not restored immediately after successful post-build:\n%s", marker)
			}
			if tc.postBuildFail && strings.Contains(marker, "after-post-build") {
				t.Fatalf("forced post-build failure continued into machine derivation:\n%s", marker)
			}
		})
	}
}

func TestUpScript_ReuseRejectsMissingMalformedAndStaleState(t *testing.T) {
	tests := []struct {
		name       string
		options    reuseHarnessOptions
		wantOutput string
	}{
		{name: "missing config", options: reuseHarnessOptions{missingConfig: true}, wantOutput: "config/extension.env is missing"},
		{name: "missing schema field", options: func() reuseHarnessOptions {
			config := validReuseConfig()
			delete(config, "OWNER_ADDRESS")
			return reuseHarnessOptions{config: config}
		}(), wantOutput: "missing required OWNER_ADDRESS"},
		{name: "malformed address", options: func() reuseHarnessOptions {
			config := validReuseConfig()
			config["VAULT_ADDRESS"] = "garbage"
			return reuseHarnessOptions{config: config}
		}(), wantOutput: "VAULT_ADDRESS"},
		{name: "malformed extension id", options: func() reuseHarnessOptions {
			config := validReuseConfig()
			config["EXTENSION_ID"] = "garbage"
			return reuseHarnessOptions{config: config}
		}(), wantOutput: "EXTENSION_ID"},
		{name: "instruction sender mismatch", options: func() reuseHarnessOptions {
			config := validReuseConfig()
			config["INSTRUCTION_SENDER"] = reuseHarnessOther
			return reuseHarnessOptions{config: config}
		}(), wantOutput: "INSTRUCTION_SENDER"},
		{name: "metadata owner mismatch", options: func() reuseHarnessOptions {
			config := validReuseConfig()
			config["OWNER_ADDRESS"] = reuseHarnessOther
			return reuseHarnessOptions{config: config}
		}(), wantOutput: "OWNER_ADDRESS"},
		{name: "metadata chain mismatch", options: func() reuseHarnessOptions {
			config := validReuseConfig()
			config["CHAIN_ID"] = "999"
			return reuseHarnessOptions{config: config}
		}(), wantOutput: "CHAIN_ID"},
		{name: "metadata decimals mismatch", options: func() reuseHarnessOptions {
			config := validReuseConfig()
			config["USDT0_DECIMALS"] = "18"
			return reuseHarnessOptions{config: config}
		}(), wantOutput: "USDT0_DECIMALS"},
		{name: "RPC wrong chain", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_CHAIN_ID": "999"}}, wantOutput: "RPC chain ID"},
		{name: "Vault has no code", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_VAULT_CODE": "0x"}}, wantOutput: "Vault code"},
		{name: "USDT0 has no code", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_USDT0_CODE": "0x"}}, wantOutput: "USDT0 code"},
		{name: "facilitator has no code", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_FACILITATOR_CODE": "0x"}}, wantOutput: "facilitator code"},
		{name: "stale Vault owner", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_VAULT_OWNER": reuseHarnessOther}}, wantOutput: "Vault owner"},
		{name: "stale Vault token", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_VAULT_USDT0": reuseHarnessOther}}, wantOutput: "Vault USDT0"},
		{name: "stale Vault extension", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_VAULT_EXTENSION_ID": "65537 [6.5537e4]"}}, wantOutput: "Vault extensionId"},
		{name: "empty Vault extension", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_VAULT_EXTENSION_ID": ""}}, wantOutput: "Vault extensionId output is empty or malformed"},
		{name: "malformed Vault extension", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_VAULT_EXTENSION_ID": "not-a-decimal [6.5536e4]"}}, wantOutput: "Vault extensionId output is empty or malformed"},
		{name: "stale registry sender", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_REGISTRY_SENDER": reuseHarnessOther}}, wantOutput: "registry InstructionsSender"},
		{name: "stale facilitator owner", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_FACILITATOR_OWNER": reuseHarnessOther}}, wantOutput: "facilitator owner"},
		{name: "unsupported token", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_SUPPORTED_TOKEN": "false"}}, wantOutput: "facilitator supportedTokens"},
		{name: "read error", options: reuseHarnessOptions{stubEnv: map[string]string{"STUB_CAST_FAIL_MATCH": "owner()(address)"}}, wantOutput: "Vault owner read failed"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, marker := runCopiedUpScriptReuseHarness(t, tc.options)
			if strings.Contains(out, "Phase A skipped") {
				t.Fatalf("invalid/missing reuse state skipped Phase A:\n%s\ncommands:\n%s", out, marker)
			}
			if !strings.Contains(out, tc.wantOutput) {
				t.Errorf("output missing exact failed validation %q:\n%s", tc.wantOutput, out)
			}
			if !strings.Contains(out, "fresh Phase A deployment") || !strings.Contains(out, "testnet gas") || !strings.Contains(out, "reused=false") {
				t.Errorf("fallback warning does not disclose fresh Phase A, gas, and reused=false:\n%s", out)
			}
			if !strings.Contains(marker, "forge build") {
				t.Errorf("fresh Phase A fallback was not attempted through the inert forge stub:\noutput:\n%s\ncommands:\n%s", out, marker)
			}
			for _, forbidden := range []string{"MUTATING cast send", "MUTATING-start-services", "MUTATING-post-build", "MUTATING-use-chain"} {
				if strings.Contains(marker, forbidden) {
					t.Fatalf("inert harness reached forbidden operation %q:\n%s", forbidden, marker)
				}
			}
		})
	}
}

func TestUpScript_ReuseValidatesCompleteStateBeforeSkippingPhaseA(t *testing.T) {
	out, marker := runCopiedUpScriptReuseHarness(t, reuseHarnessOptions{})
	if !strings.Contains(out, "validated config/extension.env reuse state") || !strings.Contains(out, "Phase A skipped") {
		t.Fatalf("valid reuse state was not validated and skipped:\n%s\ncommands:\n%s", out, marker)
	}
	for _, read := range []string{
		"cast chain-id", "cast code " + reuseHarnessVault, "cast code " + reuseHarnessUSDT0,
		"cast code " + reuseHarnessFacilitator, "owner()(address)", "USDT0()(address)",
		"extensionId()(uint256)", "getTeeExtensionInstructionsSender(uint256)(address)",
		"supportedTokens(address)(bool)",
	} {
		if !strings.Contains(marker, read) {
			t.Errorf("valid reuse did not perform read-only validation %q:\n%s", read, marker)
		}
	}
	if strings.Contains(marker, "forge ") || strings.Contains(marker, "MUTATING") {
		t.Fatalf("valid reuse entered Phase A or a mutating stub:\n%s", marker)
	}
	if !strings.Contains(marker, "phase-b-x402") {
		t.Fatalf("valid reuse did not continue into Phase B:\n%s", marker)
	}
}

func TestUp_OrchestrationFailureGuidanceDisclosesReuseFallback(t *testing.T) {
	data, err := os.ReadFile("up.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "'agentvault up --reuse' to skip redeploying") {
		t.Fatal("orchestration failure guidance still promises --reuse skips redeploying")
	}
	for _, want := range []string{"validated config/extension.env", "fresh deployment", "testnet gas", "reused=false", "Phase B"} {
		if !strings.Contains(text, want) {
			t.Errorf("orchestration failure guidance/source is missing reuse contract %q", want)
		}
	}
}

func TestCheckIndexerCreds(t *testing.T) {
	if c := checkIndexerCreds(true); !c.OK {
		t.Errorf("checkIndexerCreds(true) = %+v, want OK", c)
	}
	c := checkIndexerCreds(false)
	if c.OK {
		t.Fatal("checkIndexerCreds(false): OK = true, want false")
	}
	if !strings.Contains(c.Problem, indexerTomlRelPath) {
		t.Errorf("Problem = %q, want it to name %s", c.Problem, indexerTomlRelPath)
	}
}

func TestVersionChecksRejectMissingMalformedAndOldTools(t *testing.T) {
	for _, tc := range []struct {
		name, got, minimum string
		want               bool
	}{
		{name: "exact Go", got: "go version go1.25.1 darwin/arm64", minimum: "1.25.1", want: true},
		{name: "supported Node", got: "v22.17.0", minimum: "22.0.0", want: true},
		{name: "Foundry annotation", got: "forge Version: 1.3.2-stable", minimum: "1.3.2", want: true},
		{name: "old", got: "Docker version 19.03.15", minimum: "20.10.0", want: false},
		{name: "malformed", got: "development build", minimum: "1.0.0", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := versionAtLeast(tc.got, tc.minimum); got != tc.want {
				t.Fatalf("versionAtLeast(%q, %q) = %t, want %t", tc.got, tc.minimum, got, tc.want)
			}
		})
	}

	failed := checkToolVersion("Go version", "go", "go version go1.24.0", "1.25.1", "install Go 1.25.1+", nil)
	if failed.OK || failed.Problem == "" || failed.Fix == "" {
		t.Fatalf("old Go check is not actionable: %+v", failed)
	}
}

func TestRunPreflight_RequiresNode22(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		wantOK        bool
	}{
		{name: "Node 20 rejected", version: "v20.15.0", wantOK: false},
		{name: "Node 22 accepted", version: "v22.0.0", wantOK: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pc := allPresentPrereqChecker()
			pc.nodeVersion = tc.version
			report := runPreflight(context.Background(), pc, "", "claude")

			var nodeCheck *preflightCheck
			for i := range report.Checks {
				if report.Checks[i].Name == "Node version" {
					nodeCheck = &report.Checks[i]
					break
				}
			}
			if nodeCheck == nil {
				t.Fatal("preflight omitted the Node version check")
			}
			if nodeCheck.OK != tc.wantOK {
				t.Fatalf("Node check for %s: OK=%t, want %t: %+v", tc.version, nodeCheck.OK, tc.wantOK, *nodeCheck)
			}
			if report.OK != tc.wantOK {
				t.Fatalf("preflight for %s: OK=%t, want %t:\n%s", tc.version, report.OK, tc.wantOK, report.String())
			}
			if !tc.wantOK {
				guidance := nodeCheck.Problem + " " + nodeCheck.Fix
				if !strings.Contains(guidance, "22") || !strings.Contains(guidance, "v20.15.0") {
					t.Fatalf("Node 20 rejection is not actionable about the found version and Node 22 minimum: %+v", *nodeCheck)
				}
			}
		})
	}
}

func TestCurlCheckRequiresUsableVersionWithoutInventedMinimum(t *testing.T) {
	legacy := checkUsableTool("curl availability/version", "curl", "curl 7.29.0", "install curl", nil)
	if !legacy.OK {
		t.Fatalf("usable legacy curl rejected without an evidence-backed minimum: %+v", legacy)
	}
	for _, failed := range []preflightCheck{
		checkUsableTool("curl availability/version", "curl", "", "install curl", nil),
		checkUsableTool("curl availability/version", "curl", "", "install curl", errors.New("not found")),
	} {
		if failed.OK || failed.Problem == "" || failed.Fix == "" {
			t.Fatalf("unusable curl check is not actionable: %+v", failed)
		}
	}
}

func TestRunPreflight_ExpandedPrerequisitesFailOneAtATime(t *testing.T) {
	tests := []struct {
		name, checkName string
		drop            func(*fakePrereqChecker)
	}{
		{name: "compose", checkName: "compose", drop: func(pc *fakePrereqChecker) { pc.dockerComposeReady = false }},
		{name: "indexer database", checkName: "indexer database", drop: func(pc *fakePrereqChecker) { pc.indexerDBUsable = false }},
		{name: "reference", checkName: "reference server", drop: func(pc *fakePrereqChecker) { pc.referenceServerReady = false }},
		{name: "Foundry project", checkName: "foundry dependency", drop: func(pc *fakePrereqChecker) { pc.foundryProjectReady = false }},
		{name: "node", checkName: "node version", drop: func(pc *fakePrereqChecker) { pc.nodeAvailable = false }},
		{name: "npm", checkName: "npm version", drop: func(pc *fakePrereqChecker) { pc.npmAvailable = false }},
		{name: "npx", checkName: "npx version", drop: func(pc *fakePrereqChecker) { pc.npxAvailable = false }},
		{name: "curl", checkName: "curl", drop: func(pc *fakePrereqChecker) { pc.curlAvailable = false }},
		{name: "jq", checkName: "jq", drop: func(pc *fakePrereqChecker) { pc.jqAvailable = false }},
		{name: "layout", checkName: "source layout", drop: func(pc *fakePrereqChecker) { pc.requiredLayoutReady = false }},
		{name: "external binaries", checkName: "external cli/mcp", drop: func(pc *fakePrereqChecker) { pc.externalBinariesReady = false }},
		{name: "MCP client", checkName: "mcp client", drop: func(pc *fakePrereqChecker) { pc.mcpClientAvailable = false }},
		{name: "ports", checkName: "required ports", drop: func(pc *fakePrereqChecker) { pc.portsFree = false }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pc := allPresentPrereqChecker()
			tc.drop(&pc)
			report := runPreflight(context.Background(), pc, "", "claude")
			if report.OK {
				t.Fatalf("preflight stayed green after dropping %s", tc.name)
			}
			var found *preflightCheck
			for i := range report.Checks {
				if strings.Contains(strings.ToLower(report.Checks[i].Name), tc.checkName) {
					found = &report.Checks[i]
					break
				}
			}
			if found == nil || found.OK || found.Problem == "" || found.Fix == "" {
				t.Fatalf("dropped %s has no actionable failing check: %+v\n%s", tc.name, found, report.String())
			}
		})
	}
}

func TestRequiredUpLayout_CoversCleanCloneExecutionDependencies(t *testing.T) {
	present := make(map[string]bool, len(requiredUpLayout))
	for _, path := range requiredUpLayout {
		present[path] = true
	}
	for _, path := range []string{
		".gitmodules", "foundry.toml", "foundry.lock", "soldeer.lock", "remappings.txt",
		"lib/forge-std", "scripts/setup-contract-toolchain.sh", "scripts/generate-bindings.sh",
		"scripts/stop-services.sh",
		"go/tools/cmd/x402-demo", "go/tools/cmd/mint-credential",
		"go/tools/cmd/register-extension", "go/tools/cmd/allow-tee-version",
		"go/tools/cmd/set-governance", "go/tools/cmd/register-tee", "go/tools/cmd/check-tee-state",
		"go/tools/pkg/agentpay", "go/tools/pkg/configs", "go/tools/pkg/fccutils",
		"go/tools/pkg/support", "go/tools/pkg/contracts", "go/tools/pkg/utils", "go/tools/pkg/validate",
	} {
		if !present[path] {
			t.Errorf("requiredUpLayout omits clean-clone execution dependency %q", path)
		}
	}
}

func TestSystemPrereqChecker_FoundryReadinessUsesCheckOnly(t *testing.T) {
	repo := t.TempDir()
	marker := filepath.Join(t.TempDir(), "contract-setup-arguments")
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatalf("create scripts fixture directory: %v", err)
	}
	writeExecutable(t, filepath.Join(repo, contractSetupRelPath), `#!/bin/sh
printf '%s\n' "$*" >"${AGENTVAULT_CONTRACT_SETUP_MARKER}"
[ "$#" -eq 1 ] && [ "$1" = "--check" ]
`)
	t.Setenv("AGENTVAULT_CONTRACT_SETUP_MARKER", marker)

	checker := &systemPrereqChecker{repoRoot: repo}
	if err := checker.FoundryProjectReady(context.Background()); err != nil {
		t.Fatalf("FoundryProjectReady: %v", err)
	}
	arguments, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("read setup marker: %v", err)
	}
	if got, want := string(arguments), "--check\n"; got != want {
		t.Fatalf("contract setup arguments = %q, want %q", got, want)
	}
}

func TestSystemPrereqChecker_RequiredLayoutDetectsMissingRuntimePaths(t *testing.T) {
	for _, target := range []string{"go/tools/cmd/x402-demo", "scripts/stop-services.sh"} {
		t.Run(strings.ReplaceAll(target, "/", "_"), func(t *testing.T) {
			repo := t.TempDir()
			for _, rel := range requiredUpLayout {
				if err := os.MkdirAll(filepath.Join(repo, rel), 0o755); err != nil {
					t.Fatalf("create required fixture path %q: %v", rel, err)
				}
			}
			checker := &systemPrereqChecker{repoRoot: repo}
			if missing := checker.RequiredLayoutMissing(); len(missing) != 0 {
				t.Fatalf("complete fixture reported missing paths: %v", missing)
			}

			if err := os.Remove(filepath.Join(repo, target)); err != nil {
				t.Fatalf("remove fixture path %q: %v", target, err)
			}
			if got, want := checker.RequiredLayoutMissing(), []string{target}; !reflect.DeepEqual(got, want) {
				t.Fatalf("missing paths = %v, want %v", got, want)
			}
		})
	}
}

func TestSystemPrereqChecker_ToolVersionUsesToolSpecificSyntax(t *testing.T) {
	fakeBin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "version-commands")
	if err := os.WriteFile(filepath.Join(fakeBin, "go"), []byte(`#!/bin/sh
printf 'go:%s\n' "$*" >>"${AGENTVAULT_VERSION_MARKER}"
if [ "$#" -eq 1 ] && [ "$1" = "version" ]; then
  printf '%s\n' 'go version go1.25.1 fixture/arch'
  exit 0
fi
exit 64
`), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeBin, "node"), []byte(`#!/bin/sh
printf 'node:%s\n' "$*" >>"${AGENTVAULT_VERSION_MARKER}"
if [ "$#" -eq 1 ] && [ "$1" = "--version" ]; then
  printf '%s\n' 'v22.14.0'
  exit 0
fi
exit 64
`), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin)
	t.Setenv("AGENTVAULT_VERSION_MARKER", marker)

	checker := &systemPrereqChecker{}
	goOutput, goErr := checker.ToolVersion(context.Background(), "go")
	nodeOutput, nodeErr := checker.ToolVersion(context.Background(), "node")
	commands, readErr := os.ReadFile(marker)
	if readErr != nil {
		t.Fatalf("read version-command marker: %v", readErr)
	}

	if goErr != nil || goOutput != "go version go1.25.1 fixture/arch" {
		t.Errorf("Go version probe = (%q, %v), want successful 'go version' output", goOutput, goErr)
	}
	if nodeErr != nil || nodeOutput != "v22.14.0" {
		t.Errorf("Node version probe = (%q, %v), want successful 'node --version' output", nodeOutput, nodeErr)
	}
	if got, want := string(commands), "go:version\nnode:--version\n"; got != want {
		t.Errorf("version commands:\n%s\nwant:\n%s", got, want)
	}
}

func TestSystemIndexerConfigMustMatchCanonicalTemplate(t *testing.T) {
	repo := t.TempDir()
	templatePath := filepath.Join(repo, indexerTomlTemplateRelPath)
	activePath := filepath.Join(repo, indexerTomlRelPath)
	canonical := `initial_signing_policy_offset = 0
chain_id = 114
[db]
host = "shared.example"
port = 3306
database = "indexer"
username = "shared"
password = "testnet"
log_queries = false
`
	for _, path := range []string{templatePath, activePath} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(canonical), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	checker := &systemPrereqChecker{repoRoot: repo}
	if !checker.IndexerCredsConfigured() {
		t.Fatal("exact canonical active config reported unconfigured")
	}
	mutated := strings.Replace(canonical, "initial_signing_policy_offset = 0", "initial_signing_policy_offset = 2", 1)
	if err := os.WriteFile(activePath, []byte(mutated), 0o600); err != nil {
		t.Fatal(err)
	}
	if checker.IndexerCredsConfigured() {
		t.Fatal("mutated working offset reported canonical")
	}
}

func TestGoMod_MySQLDriverIsDirectRequirement(t *testing.T) {
	data, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	var driverLine string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, "github.com/go-sql-driver/mysql ") {
			driverLine = strings.TrimSpace(line)
			break
		}
	}
	if driverLine == "" {
		t.Fatal("go.mod omits directly imported github.com/go-sql-driver/mysql")
	}
	if strings.Contains(driverLine, "// indirect") {
		t.Fatalf("directly imported MySQL driver is still classified indirect: %s", driverLine)
	}
}

// TestRunPreflight_AllHealthy proves preflight does not cry wolf: a fully
// healthy fixture reports every check OK — without this, the missing-
// prerequisite tests above could pass trivially if runPreflight always
// failed something (mirrors health_test.go's TestDoctor_AllHealthy_NoError).
func TestRunPreflight_AllHealthy(t *testing.T) {
	report := runPreflight(context.Background(), allPresentPrereqChecker(), "")
	if !report.OK {
		t.Errorf("report.OK = false, want true: %s", report.String())
	}
	if len(report.Checks) < 21 {
		t.Errorf("Checks = %d entries, want complete preflight coverage (at least 21 checks)", len(report.Checks))
	}
	for _, c := range report.Checks {
		if !c.OK {
			t.Errorf("check %q = FAIL on an all-present fixture (problem: %s)", c.Name, c.Problem)
		}
	}
}

// --- findRepoRoot ----------------------------------------------------------

func TestFindRepoRoot(t *testing.T) {
	root := t.TempDir()
	scriptDir := filepath.Join(root, "scripts")
	if err := os.MkdirAll(scriptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scriptDir, "agentvault-up.sh"), []byte("#!/usr/bin/env bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "go", "tools", "cmd", "agentvault")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := findRepoRoot(nested)
	if err != nil {
		t.Fatalf("findRepoRoot(%q): %v", nested, err)
	}
	// Resolve symlinks before comparing — on macOS, os.TempDir() lives
	// under /var, itself a symlink to /private/var.
	wantResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatal(err)
	}
	if gotResolved != wantResolved {
		t.Errorf("findRepoRoot(%q) = %q, want %q", nested, got, root)
	}
}

func TestFindRepoRoot_NotFound(t *testing.T) {
	dir := t.TempDir()
	if _, err := findRepoRoot(dir); err == nil {
		t.Fatal("findRepoRoot with no scripts/agentvault-up.sh anywhere above: got nil error")
	}
}

// --- newScriptUpRunner / scriptUpRunner.Run: the one genuinely new I/O ----
// path in this file (mirrors health_test.go's TestChainHealthReader_ProxyState
// pattern: exercise the REAL production seam against a stand-in, not just the
// higher-level orchestration against a fake).

func TestNewScriptUpRunner_MissingScript(t *testing.T) {
	dir := t.TempDir() // no scripts/agentvault-up.sh here
	if _, err := newScriptUpRunner(dir, io.Discard, io.Discard); err == nil {
		t.Fatal("newScriptUpRunner with no script present: got nil error")
	}
	if _, err := newScriptUpRunner("", io.Discard, io.Discard); err == nil {
		t.Fatal("newScriptUpRunner with an empty repoRoot: got nil error")
	}
}

// TestScriptUpRunner_Run proves scriptUpRunner.Run's actual subprocess +
// --result-file + JSON-parse plumbing, end to end, against a stand-in
// script (NOT the real scripts/agentvault-up.sh — that touches Docker/
// forge/a live chain, explicitly deferred to Task 8). The stand-in only
// has to satisfy the one contract 'up.go' depends on: accept
// --result-file <path> [--reuse] and write a JSON upResult there.
func TestScriptUpRunner_Run(t *testing.T) {
	dir := t.TempDir()
	scriptsDir := filepath.Join(dir, "scripts")
	if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(scriptsDir, "agentvault-up.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
RESULT_FILE=""
REUSED=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --result-file) RESULT_FILE="$2"; shift 2 ;;
    --reuse) REUSED=true; shift ;;
    *) shift ;;
  esac
done
cat > "$RESULT_FILE" <<EOF
{"rpcUrl":"https://coston2-api.flare.network/ext/C/rpc","proxyUrl":"http://localhost:6674","gatewayUrl":"http://localhost:8790","serverUrl":"http://localhost:3402","vault":"0xVAULT","usdt0":"0xUSDT0","facilitator":"0xFAC","activeMachine":"0xMACHINE","network":"flare-coston2","scheme":"exact","tokenName":"Mock USDT0","tokenVersion":"1","chainId":114,"serverHealthy":true,"gatewayHealthy":true,"proxyHealthy":true,"machineProduction":true,"reused":$REUSED}
EOF
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	r, err := newScriptUpRunner(dir, &stdout, &stderr)
	if err != nil {
		t.Fatalf("newScriptUpRunner: %v", err)
	}
	ownerKey, _ := crypto.GenerateKey()
	r.ownerKey = ownerKey
	r.rpcURL = defaultCoston2RPCURL
	r.serviceSecretsPath = filepath.Join(t.TempDir(), "keys", "service-secrets.json")
	r.funder = &keyedNativeFunder{balances: map[common.Address]*big.Int{}, transfers: map[common.Address]*big.Int{}}
	res, err := r.Run(context.Background(), true)
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, stderr.String())
	}
	if res.Vault != "0xVAULT" || res.ChainID != 114 || !res.MachineProduction || !res.Reused {
		t.Errorf("Run() = %+v, want the stand-in script's canned result", res)
	}
}

// TestScriptUpRunner_Run_ScriptFails proves a non-zero script exit
// surfaces as an error, not a zero-value success.
func TestScriptUpRunner_Run_ScriptFails(t *testing.T) {
	dir := t.TempDir()
	scriptsDir := filepath.Join(dir, "scripts")
	if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(scriptsDir, "agentvault-up.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/usr/bin/env bash\necho 'boom' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	r, err := newScriptUpRunner(dir, &stdout, &stderr)
	if err != nil {
		t.Fatalf("newScriptUpRunner: %v", err)
	}
	ownerKey, _ := crypto.GenerateKey()
	r.ownerKey = ownerKey
	r.rpcURL = defaultCoston2RPCURL
	r.serviceSecretsPath = filepath.Join(t.TempDir(), "keys", "service-secrets.json")
	r.funder = &keyedNativeFunder{balances: map[common.Address]*big.Int{}, transfers: map[common.Address]*big.Int{}}
	if _, err := r.Run(context.Background(), false); err == nil {
		t.Fatal("Run with a failing script: got nil error")
	}
}
