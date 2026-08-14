package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	freshVendorTestUSDT0       = "0xf423467b0aED3236662b44c931e752cd5b16E38e"
	freshVendorTestFacilitator = "0xdAec5Da48086B419DF09a268365030cA87A9af41"
	freshVendorTestPayee       = "0x3333333333333333333333333333333333333333"
	staleVendorTestUSDT0       = "0x1111111111111111111111111111111111111111"
	staleVendorTestFacilitator = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// TestVendorScripts_InertConfigurationFlow exercises copies of the production
// launchers with a fake reference-server executable. It must never start a
// listener, container, tunnel, or chain client.
func TestVendorScripts_InertConfigurationFlow(t *testing.T) {
	projectDir := t.TempDir()
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "agentvault-vendors.sh"), filepath.Join(projectDir, "scripts", "agentvault-vendors.sh"))
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "x402-server.sh"), filepath.Join(projectDir, "scripts", "x402-server.sh"))
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "setup-x402-reference.sh"), filepath.Join(projectDir, "scripts", "setup-x402-reference.sh"))

	writeVendorFixture(t, filepath.Join(projectDir, "config", "extension.env"),
		"USDT0_ADDRESS="+freshVendorTestUSDT0+"\n"+
			"FACILITATOR_ADDRESS="+freshVendorTestFacilitator+"\n", 0o600)
	writeVendorFixture(t, filepath.Join(projectDir, "config", "coston2", "x402-demo.env"),
		"USDT0="+staleVendorTestUSDT0+"\n"+
			"FACILITATOR="+staleVendorTestFacilitator+"\n", 0o600)
	writeVendorFixture(t, filepath.Join(projectDir, ".env"),
		"DEPLOYMENT_PRIVATE_KEY=inert-test-value\n", 0o600)

	serverDir := t.TempDir() // the production verifier rejects in-repo dependency checkouts
	writeVendorFixture(t, filepath.Join(serverDir, ".git", "fixture"), "inert\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "package.json"), "{\"packageManager\": \"yarn@1.22.22\"}\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "yarn.lock"), "# inert frozen-lockfile fixture\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "scripts", "x402", "server.ts"), "// inert fixture\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "node_modules", ".bin", "ts-node"), `#!/usr/bin/env bash
set -euo pipefail
printf 'X402_TOKEN_ADDRESS=%s\n' "${X402_TOKEN_ADDRESS-}"
printf 'X402_FACILITATOR_ADDRESS=%s\n' "${X402_FACILITATOR_ADDRESS-}"
printf 'X402_PAYEE_ADDRESS=%s\n' "${X402_PAYEE_ADDRESS-}"
printf 'X402_PORT=%s\n' "${X402_PORT-}"
`, 0o700)

	// Avoid even a read against an enclosing repository while preserving the
	// launcher's pristine-server branch.
	fakeBin := filepath.Join(projectDir, "fake-bin")
	writeX402NodePrereqFixtures(t, fakeBin, "v22.14.0")
	writeVendorFixture(t, filepath.Join(fakeBin, "git"), `#!/usr/bin/env bash
set -euo pipefail
case "$*" in
  *"remote get-url origin"*) printf '%s\n' 'https://github.com/flare-foundation/flare-hardhat-starter.git' ;;
  *"rev-parse HEAD"*) printf '%s\n' 'a094d7c806641ec1429dec0c81748e9f117ac718' ;;
  *) ;;
esac
`, 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "shasum"), "#!/usr/bin/env bash\nprintf '%s  %s\\n' 'bcd79bd1846ade303d9fbe51baa49e524d6a75efce100902e042970f8d028d03' \"${@: -1}\"\n", 0o700)
	baseEnv := map[string]string{
		"PATH":                  fakeBin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"SERVER_REPO":           serverDir,
		"AGENTVAULT_VENDOR_KEY": "0x" + strings.Repeat("3", 64),
	}

	t.Run("second vendor uses generated instance despite stale demo defaults", func(t *testing.T) {
		serviceHome := t.TempDir()
		writeVendorFixture(t, filepath.Join(serviceHome, ".agentvault", "service-secrets.json"),
			`{"schemaVersion":1,"gatewayPrivateKey":"0x`+strings.Repeat("2", 64)+`","vendorPrivateKey":"0x`+strings.Repeat("3", 64)+`"}`+"\n", 0o600)
		secondVendorEnv := make(map[string]string, len(baseEnv))
		for name, value := range baseEnv {
			if name != "AGENTVAULT_VENDOR_KEY" {
				secondVendorEnv[name] = value
			}
		}
		secondVendorEnv["HOME"] = serviceHome

		output := runVendorFixture(t, filepath.Join(projectDir, "scripts", "agentvault-vendors.sh"), secondVendorEnv)
		assertVendorOutput(t, output, "X402_TOKEN_ADDRESS", freshVendorTestUSDT0)
		assertVendorOutput(t, output, "X402_FACILITATOR_ADDRESS", freshVendorTestFacilitator)
		assertVendorOutput(t, output, "X402_PAYEE_ADDRESS", "0x3333333333333333333333333333333333333333")
		assertVendorOutput(t, output, "X402_PORT", "3403")
	})

	t.Run("standalone server retains demo configuration defaults", func(t *testing.T) {
		output := runVendorFixture(t, filepath.Join(projectDir, "scripts", "x402-server.sh"), baseEnv)
		assertVendorOutput(t, output, "X402_TOKEN_ADDRESS", staleVendorTestUSDT0)
		assertVendorOutput(t, output, "X402_FACILITATOR_ADDRESS", staleVendorTestFacilitator)
		assertVendorOutput(t, output, "X402_PAYEE_ADDRESS", "0x2222222222222222222222222222222222222222")
		assertVendorOutput(t, output, "X402_PORT", "3402")
	})
}

func waitReadyVendorFixture(t *testing.T, serverScript, curlScript string) (script string, env []string, serverPIDFile, managedPIDFile string) {
	t.Helper()
	projectDir := t.TempDir()
	script = filepath.Join(projectDir, "scripts", "agentvault-vendors.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "agentvault-vendors.sh"), script)
	writeVendorFixture(t, filepath.Join(projectDir, "config", "extension.env"),
		"USDT0_ADDRESS="+freshVendorTestUSDT0+"\nFACILITATOR_ADDRESS="+freshVendorTestFacilitator+"\n", 0o600)
	home := filepath.Join(projectDir, "home")
	writeVendorFixture(t, filepath.Join(home, ".agentvault", "service-secrets.json"),
		`{"schemaVersion":1,"gatewayPrivateKey":"0x`+strings.Repeat("2", 64)+`","vendorPrivateKey":"0x`+strings.Repeat("3", 64)+`"}`+"\n", 0o600)
	writeVendorFixture(t, filepath.Join(projectDir, "scripts", "x402-server.sh"), serverScript, 0o700)
	fakeBin := filepath.Join(projectDir, "fake-bin")
	writeVendorFixture(t, filepath.Join(fakeBin, "curl"), curlScript, 0o700)
	serverPIDFile = filepath.Join(projectDir, "server.pid")
	managedPIDFile = filepath.Join(home, ".agentvault", "second-vendor.pid")
	env = vendorFixtureEnv(map[string]string{
		"HOME":                         home,
		"PATH":                         fakeBin + string(os.PathListSeparator) + "/usr/bin:/bin",
		"AGENTVAULT_TEST_SERVER_PID":   serverPIDFile,
		"AGENTVAULT_SECOND_VENDOR_LOG": filepath.Join(projectDir, "second-vendor.log"),
		"AGENTVAULT_VENDOR_READY_TIMEOUT_SECONDS": "2",
	})
	return script, env, serverPIDFile, managedPIDFile
}

func healthyVendorCurlScript(token, facilitator, payee string) string {
	return fmt.Sprintf(`#!/bin/sh
if [ ! -s "$AGENTVAULT_TEST_SERVER_PID" ]; then exit 22; fi
printf '%%s\n' '{"status":"ok","config":{"token":"%s","facilitator":"%s","payee":"%s"}}'
`, token, facilitator, payee)
}

func readFixturePID(t *testing.T, path string) int {
	t.Helper()
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pidLine := strings.SplitN(strings.TrimSpace(string(payload)), "\n", 2)[0]
	pid, err := strconv.Atoi(strings.TrimSpace(pidLine))
	if err != nil {
		t.Fatalf("parse PID from %s: %v", path, err)
	}
	return pid
}

func waitForFixturePID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if payload, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(payload)) > 0 {
			return readFixturePID(t, path)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("PID file was not written: %s", path)
	return 0
}

func assertFixtureProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for syscall.Kill(pid, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Errorf("process %d is still running", pid)
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

func TestAgentVaultVendors_WaitReadyRejectsOccupiedPortBeforeLaunch(t *testing.T) {
	launchMarker := filepath.Join(t.TempDir(), "launched")
	server := "#!/bin/sh\nprintf launched >\"$AGENTVAULT_TEST_LAUNCH_MARKER\"\n"
	occupiedCurl := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' '%s'\n", `{"status":"ok"}`)
	script, env, _, _ := waitReadyVendorFixture(t, server, occupiedCurl)
	env = append(env, "AGENTVAULT_TEST_LAUNCH_MARKER="+launchMarker)
	cmd := exec.Command(script, "--wait-ready")
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("wait-ready accepted an occupied port:\n%s", output)
	}
	if !strings.Contains(string(output), "port 3403 is already serving HTTP; refusing to launch the second vendor") {
		t.Fatalf("collision output is not actionable:\n%s", output)
	}
	if _, err := os.Stat(launchMarker); !os.IsNotExist(err) {
		t.Fatalf("second vendor launched despite occupied port: stat err=%v", err)
	}
}

func TestAgentVaultVendors_WaitReadyRejectsWrongHealthIdentity(t *testing.T) {
	script, env, _, _ := waitReadyVendorFixture(t, `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$$" >"$AGENTVAULT_TEST_SERVER_PID"
trap 'exit 0' TERM INT
while :; do sleep 1; done
`, healthyVendorCurlScript(staleVendorTestUSDT0, staleVendorTestFacilitator, "0x4444444444444444444444444444444444444444"))
	env = append(env, "AGENTVAULT_VENDOR_READY_TIMEOUT_SECONDS=1")
	cmd := exec.Command(script, "--wait-ready")
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("wait-ready accepted the wrong server identity:\n%s", output)
	}
	if !strings.Contains(string(output), "health identity did not match the expected token, facilitator, and payee") {
		t.Fatalf("identity failure is not actionable:\n%s", output)
	}
}

func TestAgentVaultVendors_WaitReadySuccessWritesManagedPIDAndStopInstruction(t *testing.T) {
	childPIDFile := filepath.Join(t.TempDir(), "child.pid")
	script, env, serverPIDFile, managedPIDFile := waitReadyVendorFixture(t, `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$$" >"$AGENTVAULT_TEST_SERVER_PID"
(trap '' TERM; exec sleep 30) &
printf '%s\n' "$!" >"$AGENTVAULT_TEST_CHILD_PID"
trap 'exit 0' TERM INT
while :; do sleep 1; done
`, healthyVendorCurlScript(freshVendorTestUSDT0, strings.ToUpper(freshVendorTestFacilitator), strings.ToUpper(freshVendorTestPayee)))
	env = append(env, "AGENTVAULT_TEST_CHILD_PID="+childPIDFile)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, script, "--wait-ready")
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("wait-ready failed: %v\n%s", err, output)
	}
	want := "Second vendor ready: http://localhost:3403 (token/facilitator/payee identity verified)\n" +
		"Stop it with: ./scripts/agentvault-vendors.sh --stop"
	if got := strings.TrimSpace(string(output)); got != want {
		t.Fatalf("ready output = %q, want exactly %q", got, want)
	}
	serverPID := readFixturePID(t, serverPIDFile)
	childPID := readFixturePID(t, childPIDFile)
	managedPID := readFixturePID(t, managedPIDFile)
	if managedPID != serverPID {
		t.Fatalf("managed PID = %d, want launched server PID %d", managedPID, serverPID)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(serverPID, syscall.SIGKILL)
		_ = syscall.Kill(childPID, syscall.SIGKILL)
	})
	payload, err := os.ReadFile(managedPIDFile)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(payload)), "\n"); len(lines) != 2 || strings.TrimSpace(lines[1]) == "" {
		t.Fatalf("managed PID file must contain PID and process-start fingerprint, got %q", payload)
	}

	stop := exec.Command(script, "--stop")
	stop.Env = env
	stopOutput, err := stop.CombinedOutput()
	if err != nil {
		t.Fatalf("stop failed: %v\n%s", err, stopOutput)
	}
	if got, want := strings.TrimSpace(string(stopOutput)), "Second vendor stopped."; got != want {
		t.Fatalf("stop output = %q, want %q", got, want)
	}
	assertFixtureProcessGone(t, serverPID)
	assertFixtureProcessGone(t, childPID)
	if _, err := os.Stat(managedPIDFile); !os.IsNotExist(err) {
		t.Fatalf("managed PID file retained after stop: stat err=%v", err)
	}
}

func TestAgentVaultVendors_StopRefusesStaleOrReusedPIDIdentity(t *testing.T) {
	home := t.TempDir()
	managedPIDFile := filepath.Join(home, ".agentvault", "second-vendor.pid")
	if err := os.MkdirAll(filepath.Dir(managedPIDFile), 0o700); err != nil {
		t.Fatal(err)
	}
	unrelated := exec.Command("sleep", "30")
	if err := unrelated.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = unrelated.Process.Kill()
		_, _ = unrelated.Process.Wait()
	})
	if err := os.WriteFile(managedPIDFile, []byte(fmt.Sprintf("%d\nwrong process-start fingerprint\n", unrelated.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}

	script := filepath.Join(t.TempDir(), "agentvault-vendors.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "agentvault-vendors.sh"), script)
	cmd := exec.Command(script, "--stop")
	cmd.Env = vendorFixtureEnv(map[string]string{"HOME": home, "PATH": "/usr/bin:/bin"})
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("stop accepted a stale/reused PID identity:\n%s", output)
	}
	for _, want := range []string{"refusing to signal process", "stale PID file", "rm -f"} {
		if !strings.Contains(string(output), want) {
			t.Errorf("stale PID output missing %q:\n%s", want, output)
		}
	}
	if err := syscall.Kill(unrelated.Process.Pid, 0); err != nil {
		t.Fatalf("stop signaled unrelated process %d: %v", unrelated.Process.Pid, err)
	}
}

func TestAgentVaultVendors_ManagedModesRequirePgrepBeforeConfig(t *testing.T) {
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "agentvault-vendors.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "agentvault-vendors.sh"), script)
	for _, mode := range []string{"--wait-ready", "--stop"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(bashPath, script, mode)
			cmd.Env = vendorFixtureEnv(map[string]string{"HOME": t.TempDir(), "PATH": t.TempDir()})
			output, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("%s succeeded without pgrep:\n%s", mode, output)
			}
			if !strings.Contains(string(output), "pgrep is required to manage the background second vendor") {
				t.Fatalf("%s missing pgrep prerequisite guidance:\n%s", mode, output)
			}
			if strings.Contains(string(output), "generated instance config not found") || strings.Contains(string(output), "service secrets not found") {
				t.Fatalf("%s checked product config before pgrep prerequisite:\n%s", mode, output)
			}
		})
	}
}

func TestAgentVaultVendors_WaitReadyReportsEarlyExit(t *testing.T) {
	script, env, _, _ := waitReadyVendorFixture(t, "#!/bin/sh\nexit 23\n", "#!/bin/sh\nexit 22\n")
	cmd := exec.Command(script, "--wait-ready")
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("wait-ready succeeded after server exit:\n%s", output)
	}
	for _, want := range []string{"Second vendor exited before becoming ready", "second-vendor.log"} {
		if !strings.Contains(string(output), want) {
			t.Errorf("early-exit output missing %q:\n%s", want, output)
		}
	}
}

func TestAgentVaultVendors_WaitReadyFinalChildCheckReportsEarlyExit(t *testing.T) {
	script, env, _, _ := waitReadyVendorFixture(t, "#!/bin/sh\nsleep 0.2\nexit 23\n", "#!/bin/sh\nexit 22\n")
	env = append(env, "AGENTVAULT_VENDOR_READY_TIMEOUT_SECONDS=1")
	cmd := exec.Command(script, "--wait-ready")
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("wait-ready succeeded after server exit:\n%s", output)
	}
	if !strings.Contains(string(output), "Second vendor exited before becoming ready (exit 23)") || strings.Contains(string(output), "Timed out") {
		t.Fatalf("final child-state check did not report the real exit:\n%s", output)
	}
}

func TestAgentVaultVendors_WaitReadyReportsTimeoutAndStopsServer(t *testing.T) {
	childPIDFile := filepath.Join(t.TempDir(), "child.pid")
	script, env, serverPIDFile, managedPIDFile := waitReadyVendorFixture(t, `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$$" >"$AGENTVAULT_TEST_SERVER_PID"
(trap '' TERM; exec sleep 30) &
printf '%s\n' "$!" >"$AGENTVAULT_TEST_CHILD_PID"
trap 'exit 0' TERM INT
while :; do sleep 1; done
`, "#!/bin/sh\nexit 22\n")
	env = append(env, "AGENTVAULT_TEST_CHILD_PID="+childPIDFile)
	env = append(env, "AGENTVAULT_VENDOR_READY_TIMEOUT_SECONDS=1")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, script, "--wait-ready")
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("wait-ready succeeded without a healthy endpoint:\n%s", output)
	}
	for _, want := range []string{"Timed out waiting for second vendor", "second-vendor.log"} {
		if !strings.Contains(string(output), want) {
			t.Errorf("timeout output missing %q:\n%s", want, output)
		}
	}

	assertFixtureProcessGone(t, readFixturePID(t, serverPIDFile))
	assertFixtureProcessGone(t, readFixturePID(t, childPIDFile))
	if _, err := os.Stat(managedPIDFile); !os.IsNotExist(err) {
		t.Errorf("managed PID file retained after timeout: stat err=%v", err)
	}
}

func TestAgentVaultVendors_WaitReadyInterruptStopsDescendantTree(t *testing.T) {
	childPIDFile := filepath.Join(t.TempDir(), "child.pid")
	script, env, serverPIDFile, managedPIDFile := waitReadyVendorFixture(t, `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$$" >"$AGENTVAULT_TEST_SERVER_PID"
(trap '' TERM; exec sleep 30) &
printf '%s\n' "$!" >"$AGENTVAULT_TEST_CHILD_PID"
trap 'exit 0' TERM INT
while :; do sleep 1; done
`, "#!/bin/sh\nexit 22\n")
	env = append(env, "AGENTVAULT_TEST_CHILD_PID="+childPIDFile)
	cmd := exec.Command(script, "--wait-ready")
	cmd.Env = env
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	serverPID := waitForFixturePID(t, serverPIDFile)
	childPID := waitForFixturePID(t, childPIDFile)
	t.Cleanup(func() {
		_ = syscall.Kill(serverPID, syscall.SIGKILL)
		_ = syscall.Kill(childPID, syscall.SIGKILL)
	})
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatalf("interrupted wait-ready returned success:\n%s", output.String())
	}
	assertFixtureProcessGone(t, serverPID)
	assertFixtureProcessGone(t, childPID)
	if _, err := os.Stat(managedPIDFile); !os.IsNotExist(err) {
		t.Errorf("managed PID file retained after interrupt: stat err=%v", err)
	}
}

func TestX402Setup_RejectsCriticalFileModifications(t *testing.T) {
	projectDir := t.TempDir()
	setupPath := filepath.Join(projectDir, "scripts", "setup-x402-reference.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "setup-x402-reference.sh"), setupPath)

	serverDir := t.TempDir()
	writeVendorFixture(t, filepath.Join(serverDir, ".git", "fixture"), "inert\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "package.json"), "{\"packageManager\": \"yarn@1.22.22\"}\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "yarn.lock"), "# inert frozen-lockfile fixture\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "scripts", "x402", "server.ts"), "// inert fixture\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "node_modules", ".bin", "ts-node"), "#!/bin/sh\nexit 0\n", 0o700)

	fakeBin := filepath.Join(projectDir, "fake-bin")
	writeX402NodePrereqFixtures(t, fakeBin, "v22.14.0")
	writeVendorFixture(t, filepath.Join(fakeBin, "git"), `#!/usr/bin/env bash
set -euo pipefail
args="$*"
case "$args" in
  *"remote get-url origin"*) printf '%s\n' 'https://github.com/flare-foundation/flare-hardhat-starter.git'; exit 0 ;;
  *"rev-parse HEAD"*) printf '%s\n' 'a094d7c806641ec1429dec0c81748e9f117ac718'; exit 0 ;;
esac
if [[ -n "${AGENTVAULT_TEST_DIRTY_PATH:-}" ]]; then
  if [[ "${AGENTVAULT_TEST_STAGED:-0}" == "1" && "$args" == *"diff --cached --quiet -- ${AGENTVAULT_TEST_DIRTY_PATH}"* ]]; then
    exit 1
  fi
  if [[ "${AGENTVAULT_TEST_STAGED:-0}" == "0" && "$args" == *"diff --quiet -- ${AGENTVAULT_TEST_DIRTY_PATH}"* ]]; then
    exit 1
  fi
fi
exit 0
`, 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "shasum"), "#!/usr/bin/env bash\nprintf '%s  %s\\n' 'bcd79bd1846ade303d9fbe51baa49e524d6a75efce100902e042970f8d028d03' \"${@: -1}\"\n", 0o700)

	for _, criticalPath := range []string{"scripts/x402/server.ts", "package.json", "yarn.lock"} {
		for _, staged := range []bool{false, true} {
			name := strings.ReplaceAll(criticalPath, "/", "_")
			if staged {
				name += "_staged"
			} else {
				name += "_unstaged"
			}
			t.Run(name, func(t *testing.T) {
				cmd := exec.Command("bash", setupPath, "--check", "--repo", serverDir)
				cmd.Dir = projectDir
				cmd.Env = append(os.Environ(),
					"PATH="+fakeBin+string(os.PathListSeparator)+"/usr/bin:/bin",
					"AGENTVAULT_TEST_DIRTY_PATH="+criticalPath,
					"AGENTVAULT_TEST_STAGED="+map[bool]string{false: "0", true: "1"}[staged],
				)
				output, err := cmd.CombinedOutput()
				if err == nil {
					t.Fatalf("setup accepted modified dependency-critical path %s (staged=%t):\n%s", criticalPath, staged, output)
				}
				if !strings.Contains(string(output), criticalPath) || !strings.Contains(strings.ToLower(string(output)), "modification") {
					t.Fatalf("setup rejection does not name modified path %s (staged=%t):\n%s", criticalPath, staged, output)
				}
			})
		}
	}
}

func TestX402Setup_ChecksumUsesPortableCLocale(t *testing.T) {
	projectDir := t.TempDir()
	setupPath := filepath.Join(projectDir, "scripts", "setup-x402-reference.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "setup-x402-reference.sh"), setupPath)

	serverDir := t.TempDir()
	writeVendorFixture(t, filepath.Join(serverDir, ".git", "fixture"), "inert\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "package.json"), "{\"packageManager\": \"yarn@1.22.22\"}\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "yarn.lock"), "# inert frozen-lockfile fixture\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "scripts", "x402", "server.ts"), "// inert fixture\n", 0o600)
	writeVendorFixture(t, filepath.Join(serverDir, "node_modules", ".bin", "ts-node"), "#!/bin/sh\nexit 0\n", 0o700)

	fakeBin := filepath.Join(projectDir, "fake-bin")
	writeX402NodePrereqFixtures(t, fakeBin, "v22.14.0")
	writeVendorFixture(t, filepath.Join(fakeBin, "git"), `#!/usr/bin/env bash
set -euo pipefail
case "$*" in
  *"remote get-url origin"*) printf '%s\n' 'https://github.com/flare-foundation/flare-hardhat-starter.git' ;;
  *"rev-parse HEAD"*) printf '%s\n' 'a094d7c806641ec1429dec0c81748e9f117ac718' ;;
  *) ;;
esac
`, 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "shasum"), `#!/usr/bin/env bash
set -euo pipefail
if [[ "${LC_ALL-}" != "C" || "${LANG-}" != "C" ]]; then
  printf '%s\n' 'panic: locale.c: Could not change LC_CTYPE' >&2
  exit 70
fi
printf '%s  %s\n' 'bcd79bd1846ade303d9fbe51baa49e524d6a75efce100902e042970f8d028d03' "${@: -1}"
`, 0o700)

	cmd := exec.Command("bash", setupPath, "--check", "--repo", serverDir)
	cmd.Dir = projectDir
	cmd.Env = vendorFixtureEnv(map[string]string{
		"PATH":   fakeBin + string(os.PathListSeparator) + "/usr/bin:/bin",
		"LC_ALL": "C.UTF-8",
		"LANG":   "en_US.UTF-8",
	})
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("setup inherited a hostile locale into shasum: %v\n%s", err, output)
	}
}

func TestX402Setup_RequiresNode22BeforeCloneOrInstall(t *testing.T) {
	projectDir := t.TempDir()
	setupPath := filepath.Join(projectDir, "scripts", "setup-x402-reference.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "setup-x402-reference.sh"), setupPath)

	t.Run("Node 20 is rejected before clone or install", func(t *testing.T) {
		fakeBin := filepath.Join(t.TempDir(), "fake-bin")
		writeX402NodePrereqFixtures(t, fakeBin, "v20.15.0")
		marker := filepath.Join(t.TempDir(), "mutation-marker")
		writeVendorFixture(t, filepath.Join(fakeBin, "git"), `#!/usr/bin/env bash
set -euo pipefail
printf 'git %s\n' "$*" >>"${AGENTVAULT_TEST_MUTATION_MARKER}"
exit 90
`, 0o700)
		serverDir := filepath.Join(t.TempDir(), "missing-checkout")
		cmd := exec.Command("bash", setupPath, "--repo", serverDir)
		cmd.Dir = projectDir
		cmd.Env = vendorFixtureEnv(map[string]string{
			"PATH":                            fakeBin + string(os.PathListSeparator) + "/usr/bin:/bin",
			"AGENTVAULT_TEST_MUTATION_MARKER": marker,
		})
		output, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("setup accepted unsupported Node v20.15.0:\n%s", output)
		}
		text := string(output)
		if !strings.Contains(text, "Node.js 22+") || !strings.Contains(text, "v20.15.0") {
			t.Fatalf("Node 20 rejection is not actionable about the found version and Node 22 minimum:\n%s", output)
		}
		if markerData, readErr := os.ReadFile(marker); readErr == nil {
			t.Fatalf("setup reached a clone/install boundary before rejecting Node 20:\n%s", markerData)
		} else if !os.IsNotExist(readErr) {
			t.Fatalf("inspect clone/install marker: %v", readErr)
		}
	})

	t.Run("Node 22 completes read-only verification", func(t *testing.T) {
		serverDir := t.TempDir()
		writeVendorFixture(t, filepath.Join(serverDir, ".git", "fixture"), "inert\n", 0o600)
		writeVendorFixture(t, filepath.Join(serverDir, "package.json"), "{\"packageManager\": \"yarn@1.22.22\"}\n", 0o600)
		writeVendorFixture(t, filepath.Join(serverDir, "yarn.lock"), "# inert frozen-lockfile fixture\n", 0o600)
		writeVendorFixture(t, filepath.Join(serverDir, "scripts", "x402", "server.ts"), "// inert fixture\n", 0o600)
		writeVendorFixture(t, filepath.Join(serverDir, "node_modules", ".bin", "ts-node"), "#!/bin/sh\nexit 0\n", 0o700)

		fakeBin := filepath.Join(t.TempDir(), "fake-bin")
		writeX402NodePrereqFixtures(t, fakeBin, "v22.0.0")
		writeVendorFixture(t, filepath.Join(fakeBin, "git"), `#!/usr/bin/env bash
set -euo pipefail
case "$*" in
  *"remote get-url origin"*) printf '%s\n' 'https://github.com/flare-foundation/flare-hardhat-starter.git' ;;
  *"rev-parse HEAD"*) printf '%s\n' 'a094d7c806641ec1429dec0c81748e9f117ac718' ;;
  *) ;;
esac
`, 0o700)
		writeVendorFixture(t, filepath.Join(fakeBin, "shasum"), "#!/usr/bin/env bash\nprintf '%s  %s\\n' 'bcd79bd1846ade303d9fbe51baa49e524d6a75efce100902e042970f8d028d03' \"${@: -1}\"\n", 0o700)

		cmd := exec.Command("bash", setupPath, "--check", "--repo", serverDir)
		cmd.Dir = projectDir
		cmd.Env = vendorFixtureEnv(map[string]string{
			"PATH": fakeBin + string(os.PathListSeparator) + "/usr/bin:/bin",
		})
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("setup rejected supported Node 22: %v\n%s", err, output)
		}
	})
}

func TestStartServices_RequiresExplicitProxyKey(t *testing.T) {
	projectDir := t.TempDir()
	scriptPath := filepath.Join(projectDir, "scripts", "start-services.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "start-services.sh"), scriptPath)

	cmd := exec.Command("bash", scriptPath, "--chain", "coston2")
	cmd.Dir = projectDir
	cmd.Env = vendorFixtureEnv(map[string]string{
		"PATH": "/usr/bin:/bin",
	})
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("start-services accepted a missing PROXY_PRIVATE_KEY:\n%s", output)
	}
	if !strings.Contains(string(output), "PROXY_PRIVATE_KEY") || !strings.Contains(strings.ToLower(string(output)), "generate") {
		t.Fatalf("missing proxy-key rejection is not actionable:\n%s", output)
	}
}

func TestStartServices_LocalProxyUsesE2ELifecycle(t *testing.T) {
	projectDir := t.TempDir()
	scriptPath := filepath.Join(projectDir, "scripts", "start-services.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "start-services.sh"), scriptPath)
	if err := os.MkdirAll(filepath.Join(projectDir, "go", "tools"), 0o755); err != nil {
		t.Fatalf("create inert Go module directory: %v", err)
	}

	marker := filepath.Join(t.TempDir(), "service-lifecycle")
	writeVendorFixture(t, filepath.Join(projectDir, "scripts", "e2e.sh"), `#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
  start)
    name="$2"
    pid_file="$3"
    mkdir -p "$(dirname "$pid_file")"
    printf '%s\n' '4242' >"$pid_file"
    if [[ "$name" == "ext-proxy" ]]; then
      key_state=invalid
      if [[ "${PROXY_PRIVATE_KEY:-}" =~ ^0x[0-9a-fA-F]{64}$ ]]; then key_state=valid; fi
      printf 'e2e-start:%s:key=%s:binary=%s\n' "$name" "$key_state" "$(basename "$5")" >>"${AGENTVAULT_TEST_MARKER}"
    else
      printf 'e2e-start:%s\n' "$name" >>"${AGENTVAULT_TEST_MARKER}"
    fi
    ;;
  wait-for-url) printf '%s\n' 'e2e-wait' >>"${AGENTVAULT_TEST_MARKER}" ;;
  *) exit 64 ;;
esac
`, 0o700)
	fakeBin := filepath.Join(projectDir, "fake-bin")
	writeVendorFixture(t, filepath.Join(fakeBin, "go"), `#!/usr/bin/env bash
set -euo pipefail
output=""
while [[ $# -gt 0 ]]; do
  if [[ "$1" == "-o" ]]; then output="$2"; shift 2; continue; fi
  shift
done
[[ -n "$output" ]]
mkdir -p "$(dirname "$output")"
printf '%s\n' '#!/usr/bin/env bash' 'printf "direct-binary:%s\\n" "$(basename "$0")" >>"${AGENTVAULT_TEST_MARKER}"' >"$output"
chmod +x "$output"
`, 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "docker"), "#!/usr/bin/env bash\nexit 0\n", 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "sleep"), "#!/usr/bin/env bash\nexit 0\n", 0o700)

	proxyKey := "0x" + strings.Repeat("7", 64)
	cmd := exec.Command("bash", scriptPath, "--local", "--chain", "coston2")
	cmd.Dir = projectDir
	cmd.Env = vendorFixtureEnv(map[string]string{
		"PATH":                   fakeBin + string(os.PathListSeparator) + "/usr/bin:/bin",
		"AGENTVAULT_TEST_MARKER": marker,
		"EXTENSION_ID":           "0x" + strings.Repeat("a", 64),
		"PROXY_PRIVATE_KEY":      proxyKey,
	})
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("inert local start-services fixture failed: %v\n%s", err, output)
	}
	markerData, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("read service lifecycle marker: %v", err)
	}
	markerText := string(markerData)
	if !strings.Contains(markerText, "e2e-start:ext-proxy:key=valid:binary=start-proxy") {
		t.Fatalf("extension proxy bypassed '$E2E start ext-proxy':\n%s", markerText)
	}
	if strings.Contains(markerText, "direct-binary:start-proxy") {
		t.Fatalf("extension proxy binary was launched directly:\n%s", markerText)
	}
	if strings.Contains(string(output), proxyKey) || strings.Contains(markerText, proxyKey) {
		t.Fatal("start-services printed the proxy key")
	}
}

func TestContractToolchainSetup_DefaultAndCheckModes(t *testing.T) {
	projectDir := t.TempDir()
	sourceRoot := filepath.Dir(vendorScriptSourceDir(t))
	setupPath := filepath.Join(projectDir, "scripts", "setup-contract-toolchain.sh")
	copyVendorScript(t, filepath.Join(sourceRoot, "scripts", "setup-contract-toolchain.sh"), setupPath)
	for _, rel := range []string{"foundry.toml", "soldeer.lock", "remappings.txt"} {
		copyVendorScript(t, filepath.Join(sourceRoot, rel), filepath.Join(projectDir, rel))
	}

	marker := filepath.Join(t.TempDir(), "commands")
	writeVendorFixture(t, filepath.Join(projectDir, "scripts", "generate-bindings.sh"), `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' 'generate-bindings' >>"${AGENTVAULT_TEST_MARKER}"
mkdir -p "${AGENTVAULT_TEST_PROJECT}/go/tools/pkg/contracts/sign"
printf '%s\n' '// Code generated - DO NOT EDIT.' >"${AGENTVAULT_TEST_PROJECT}/go/tools/pkg/contracts/sign/autogen.go"
printf '%s\n' '[]' >"${AGENTVAULT_TEST_PROJECT}/go/tools/pkg/contracts/sign/InstructionSender.abi"
printf '%s\n' '00' >"${AGENTVAULT_TEST_PROJECT}/go/tools/pkg/contracts/sign/InstructionSender.bin"
`, 0o700)
	fakeBin := filepath.Join(projectDir, "fake-bin")
	writeVendorFixture(t, filepath.Join(fakeBin, "forge"), `#!/usr/bin/env bash
set -euo pipefail
printf 'forge %s\n' "$*" >>"${AGENTVAULT_TEST_MARKER}"
if [[ "${1:-}" == "--version" ]]; then printf '%s\n' 'forge Version: 1.3.2-stable'; exit 0; fi
if [[ "${1:-}" == "soldeer" && "${2:-}" == "install" ]]; then
  mkdir -p "${AGENTVAULT_TEST_PROJECT}/dependencies/@openzeppelin-contracts-5.2.0/.git"
  mkdir -p "${AGENTVAULT_TEST_PROJECT}/dependencies/@openzeppelin-contracts-5.2.0/contracts"
  exit 0
fi
exit 64
`, 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "git"), `#!/usr/bin/env bash
set -euo pipefail
case "$*" in
  *"remote get-url origin"*) printf '%s\n' 'https://github.com/OpenZeppelin/openzeppelin-contracts.git' ;;
  *"rev-parse HEAD"*) printf '%s\n' 'acd4ff74de833399287ed6b31b4debf6b2b35527' ;;
  *"diff --quiet"*|*"diff --cached --quiet"*|*"status --porcelain"*) ;;
  *) exit 64 ;;
esac
`, 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "jq"), "#!/bin/sh\nprintf '%s\\n' 'jq-1.7'\n", 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "go"), `#!/usr/bin/env bash
set -euo pipefail
printf 'go %s\n' "$*" >>"${AGENTVAULT_TEST_MARKER}"
exit 0
`, 0o700)
	env := vendorFixtureEnv(map[string]string{
		"PATH":                    fakeBin + string(os.PathListSeparator) + "/usr/bin:/bin",
		"AGENTVAULT_TEST_MARKER":  marker,
		"AGENTVAULT_TEST_PROJECT": projectDir,
	})

	checkBefore := exec.Command("bash", setupPath, "--check")
	checkBefore.Dir = projectDir
	checkBefore.Env = env
	beforeOutput, beforeErr := checkBefore.CombinedOutput()
	if beforeErr == nil {
		t.Fatalf("--check accepted missing dependency and generated bindings:\n%s", beforeOutput)
	}
	if !strings.Contains(string(beforeOutput), "setup-contract-toolchain.sh") {
		t.Fatalf("--check failure is not actionable:\n%s", beforeOutput)
	}
	if markerData, err := os.ReadFile(marker); err == nil {
		t.Fatalf("--check invoked an installer or generator:\n%s", markerData)
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}

	setup := exec.Command("bash", setupPath)
	setup.Dir = projectDir
	setup.Env = env
	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("default contract setup failed: %v\n%s", setupErr, setupOutput)
	}
	markerData, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	markerText := string(markerData)
	if !strings.Contains(markerText, "forge soldeer install") || !strings.Contains(markerText, "generate-bindings") {
		t.Fatalf("default setup did not install then generate:\n%s", markerText)
	}

	checkAfter := exec.Command("bash", setupPath, "--check")
	checkAfter.Dir = projectDir
	checkAfter.Env = env
	if output, err := checkAfter.CombinedOutput(); err != nil {
		t.Fatalf("--check rejected the installed/generated fixture: %v\n%s", err, output)
	}
}

func vendorScriptSourceDir(t *testing.T) string {
	t.Helper()
	if override := os.Getenv("AGENTVAULT_SCRIPT_SOURCE_DIR"); override != "" {
		return override
	}

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for {
		candidate := filepath.Join(dir, "scripts")
		if _, err := os.Stat(filepath.Join(candidate, "agentvault-vendors.sh")); err == nil {
			if _, err := os.Stat(filepath.Join(candidate, "x402-server.sh")); err == nil {
				return candidate
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate scripts/agentvault-vendors.sh and scripts/x402-server.sh")
		}
		dir = parent
	}
}

func copyVendorScript(t *testing.T, src, dst string) {
	t.Helper()
	content, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	writeVendorFixture(t, dst, string(content), 0o700)
}

func writeVendorFixture(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create fixture directory for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write fixture %s: %v", path, err)
	}
}

func writeX402NodePrereqFixtures(t *testing.T, fakeBin, version string) {
	t.Helper()
	writeVendorFixture(t, filepath.Join(fakeBin, "node"), "#!/usr/bin/env bash\nprintf '%s\\n' '"+version+"'\n", 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "npx"), `#!/usr/bin/env bash
set -euo pipefail
if [[ -n "${AGENTVAULT_TEST_MUTATION_MARKER:-}" ]]; then
  printf 'npx %s\n' "$*" >>"${AGENTVAULT_TEST_MUTATION_MARKER}"
fi
exit 97
`, 0o700)
}

func runVendorFixture(t *testing.T, script string, overrides map[string]string) string {
	t.Helper()
	cmd := exec.Command(script)
	cmd.Env = vendorFixtureEnv(overrides)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run inert script %s: %v\n%s", filepath.Base(script), err, output)
	}
	return string(output)
}

func vendorFixtureEnv(overrides map[string]string) []string {
	blocked := map[string]bool{
		"USDT0": true, "FACILITATOR": true, "VENDOR": true, "X402_PORT": true,
		"SERVER_REPO": true, "DEPLOYMENT_PRIVATE_KEY": true, "CHAIN_URL": true,
		"PROXY_PRIVATE_KEY": true,
	}
	for key := range overrides {
		blocked[key] = true
	}

	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !blocked[key] {
			env = append(env, entry)
		}
	}
	for key, value := range overrides {
		env = append(env, key+"="+value)
	}
	return env
}

func assertVendorOutput(t *testing.T, output, key, want string) {
	t.Helper()
	wantLine := key + "=" + want
	for _, line := range strings.Split(output, "\n") {
		if line == wantLine {
			return
		}
	}
	t.Errorf("inert server output missing %q:\n%s", wantLine, output)
}
