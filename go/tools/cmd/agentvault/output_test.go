package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestFailWith_StatesFix is the brief's named error-style test (ONB-02).
// failWith calls os.Exit, so the only way to observe its REAL exit code and
// stderr output — not a simulation of them — is to run it in a subprocess:
// this test re-execs its own test binary with an env var that makes the
// child take the "helper" branch below and call the real failWith, then
// the parent asserts on the child's actual exit code and captured stderr.
// This is the standard Go idiom for testing os.Exit paths (mirrors the
// stdlib's own TestHelperProcess pattern) rather than adding an
// os.Exit-swapping seam to output.go just for testability.
func TestFailWith_StatesFix(t *testing.T) {
	if os.Getenv("AGENTVAULT_TEST_HELPER") == "failWith" {
		failWith("Docker is not running", "start Docker Desktop")
		return // unreachable: failWith always exits
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestFailWith_StatesFix$")
	cmd.Env = append(os.Environ(), "AGENTVAULT_TEST_HELPER=failWith")
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr

	err := cmd.Run()

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("failWith subprocess: expected an *exec.ExitError, got %v (stderr: %s)", err, stderr.String())
	}
	if exitErr.ExitCode() == 0 {
		t.Fatalf("failWith subprocess: exit code = 0, want non-zero")
	}

	out := stderr.String()
	if !strings.Contains(out, "Docker is not running") {
		t.Errorf("failWith stderr = %q, want it to name the problem", out)
	}
	if !strings.Contains(out, "start Docker Desktop") {
		t.Errorf("failWith stderr = %q, want it to name the fix", out)
	}
	lower := strings.ToLower(out)
	if strings.Contains(lower, "panic") || strings.Contains(out, "goroutine ") {
		t.Errorf("failWith stderr = %q, must never contain a panic/stack trace", out)
	}
}

// TestEmit_JSON proves the --json path (jsonOutput=true) writes valid,
// parseable JSON to stdout carrying the value's fields — the concrete
// behavior emit's doc comment promises beyond what TestFailWith_StatesFix
// or TestBanner_Present already cover.
func TestEmit_JSON(t *testing.T) {
	old := jsonOutput
	jsonOutput = true
	t.Cleanup(func() { jsonOutput = old })

	type result struct {
		Status string `json:"status"`
	}

	out := captureStdout(t, func() {
		emit(result{Status: "ok"})
	})

	var got result
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("emit(--json) output is not valid JSON: %v\noutput: %s", err, out)
	}
	if got.Status != "ok" {
		t.Errorf("emit(--json) round-tripped status = %q, want %q", got.Status, "ok")
	}
}

// TestEmit_Human proves the default (non-JSON) path prints human-readable
// text containing the value, not a Go %+v struct dump or empty output.
func TestEmit_Human(t *testing.T) {
	old := jsonOutput
	jsonOutput = false
	t.Cleanup(func() { jsonOutput = old })

	out := captureStdout(t, func() {
		emit("Vault funded: 1.00 USDT0")
	})

	if !strings.Contains(out, "Vault funded: 1.00 USDT0") {
		t.Errorf("emit(human) output = %q, want it to contain the message", out)
	}
}

// TestBanner_Present is the brief's named honest-framing test (ONB-12): the
// root command's help output must contain simulatedBanner verbatim. It
// drives the real cobra help renderer end to end (newRootCmd().Execute()
// with "--help"), not just a string constant check, so it also catches the
// banner being dropped from Long by a future edit. It doubles as the
// "Done when: agentvault --help lists the subcommands" check from the plan,
// since both facts are visible in the same --help output.
func TestBanner_Present(t *testing.T) {
	helpSurfaces := [][]string{
		{"--help"}, {"up", "--help"}, {"fund", "--help"},
		{"policy", "--help"}, {"policy", "set", "--help"},
		{"credential", "--help"}, {"credential", "mint", "--help"},
		{"mcp-config", "--help"}, {"status", "--help"}, {"doctor", "--help"},
		{"pause", "--help"}, {"unpause", "--help"}, {"withdraw", "--help"},
		{"demo", "--help"}, {"prompts", "--help"},
	}
	for _, args := range helpSurfaces {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			root := newRootCmd()
			var buf bytes.Buffer
			root.SetOut(&buf)
			root.SetErr(&buf)
			root.SetArgs(args)
			if err := root.Execute(); err != nil {
				t.Fatalf("agentvault %s: %v", strings.Join(args, " "), err)
			}
			out := buf.String()
			if !strings.HasPrefix(out, simulatedBanner+"\n") {
				t.Errorf("agentvault %s help does not begin with the banner:\n%s", strings.Join(args, " "), out)
			}
			if got := strings.Count(out, simulatedBanner); got != 1 {
				t.Errorf("agentvault %s help banner count = %d, want 1:\n%s", strings.Join(args, " "), got, out)
			}
		})
	}

	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	for _, name := range []string{
		"up", "fund", "policy", "credential", "mcp-config",
		"status", "doctor", "pause", "withdraw", "demo", "prompts",
	} {
		if !strings.Contains(out, name) {
			t.Errorf("agentvault --help output does not list the %q subcommand:\n%s", name, out)
		}
	}
}

func TestDemoHelp_OptionalShortcutUsesPrivateOwnerEnv(t *testing.T) {
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"demo", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"optional deterministic shortcut", "Owner private key", "DEPLOYMENT_PRIVATE_KEY", ".env"} {
		if !strings.Contains(out, want) {
			t.Errorf("demo help missing %q:\n%s", want, out)
		}
	}
	for _, stale := range []string{"hidden prompt", "AGENTVAULT_CREDENTIAL is an optional override"} {
		if strings.Contains(out, stale) {
			t.Errorf("demo help still contains stale environment guidance %q:\n%s", stale, out)
		}
	}
}

func TestBanner_PresentOnHelpCommandRoutes(t *testing.T) {
	helpSurfaces := [][]string{
		{"help"},
		{"help", "up"},
		{"help", "demo"},
		{"help", "prompts"},
		{"help", "policy"},
	}

	for _, args := range helpSurfaces {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			root := newRootCmd()
			var stdout, stderr bytes.Buffer
			root.SetOut(&stdout)
			root.SetErr(&stderr)
			root.SetArgs(args)
			if err := root.Execute(); err != nil {
				t.Fatalf("agentvault %s: %v", strings.Join(args, " "), err)
			}

			combined := stdout.String() + stderr.String()
			if got := strings.Count(combined, simulatedBanner); got != 1 {
				t.Errorf("agentvault %s combined banner count = %d, want 1\nstdout:\n%s\nstderr:\n%s", strings.Join(args, " "), got, stdout.String(), stderr.String())
			}
			if got := strings.Count(stdout.String(), simulatedBanner); got != 1 {
				t.Errorf("agentvault %s stdout banner count = %d, want 1\nstdout:\n%s", strings.Join(args, " "), got, stdout.String())
			}
			if got := strings.Count(stderr.String(), simulatedBanner); got != 0 {
				t.Errorf("agentvault %s stderr banner count = %d, want 0\nstderr:\n%s", strings.Join(args, " "), got, stderr.String())
			}
		})
	}
}

func TestUpHelp_ReuseContractMatchesShellAuthority(t *testing.T) {
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"up", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"validated config/extension.env",
		"fresh deployment",
		"testnet gas",
		"reused=false",
		"always runs Phase B",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agentvault up --help missing reuse contract %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "instance config already exists") {
		t.Errorf("agentvault up --help still claims instance.json/config presence is the reuse predicate:\n%s", out)
	}
}

// captureStdout temporarily redirects os.Stdout to a pipe for the duration
// of f, and returns everything written to it. Standard Go testing idiom for
// code (like emit) that writes directly to os.Stdout rather than an
// injected io.Writer.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()

	f()

	if err := w.Close(); err != nil {
		t.Fatalf("close pipe writer: %v", err)
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("read pipe: %v", err)
	}
	return buf.String()
}
