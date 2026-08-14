package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// mcpTestInstance reuses config_test.go's testInstance() — the same
// fully-populated Coston2-shaped Instance every other CLI test in this
// package cross-checks against, so a reader can compare expected strings
// here directly against docs/MCP_SERVER.md's worked example.
func mcpTestInstance() Instance {
	return testInstance()
}

// assertContainsAll fails with the exact missing needle(s) rather than a
// single generic mismatch — non-vacuous per-field coverage instead of one
// substring check standing in for eleven.
func assertContainsAll(t *testing.T, output string, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(output, n) {
			t.Errorf("output missing %q\n--- output ---\n%s", n, output)
		}
	}
}

// --- mcpEnvVars: the shared data both renderers and tests key off --------

// TestMCPEnvVars_OrderAndCount pins the eleven REQUIRED AGENTVAULT_* names
// (docs/MCP_SERVER.md: "All required except the last" — the twelfth,
// AGENTVAULT_POLL_TIMEOUT, is optional and appears in none of the three
// clients' worked examples, so it is deliberately excluded here) in the
// exact order that doc lists them, and confirms the credential slot carries
// whatever caller-supplied value it was given.
func TestMCPEnvVars_OrderAndCount(t *testing.T) {
	inst := mcpTestInstance()
	vars := mcpEnvVars(inst, "CRED-PLACEHOLDER")

	wantNames := []string{
		"AGENTVAULT_CREDENTIAL", "AGENTVAULT_VAULT", "AGENTVAULT_PROXY_URL",
		"AGENTVAULT_GATEWAY_URL", "AGENTVAULT_RPC_URL", "AGENTVAULT_SCHEME",
		"AGENTVAULT_NETWORK", "AGENTVAULT_ASSET", "AGENTVAULT_CHAIN_ID",
		"AGENTVAULT_TOKEN_NAME", "AGENTVAULT_TOKEN_VERSION",
	}
	if len(vars) != len(wantNames) {
		t.Fatalf("mcpEnvVars returned %d entries, want %d: %v", len(vars), len(wantNames), vars)
	}
	for i, name := range wantNames {
		if vars[i].Name != name {
			t.Errorf("vars[%d].Name = %q, want %q", i, vars[i].Name, name)
		}
	}
	if vars[0].Value != "CRED-PLACEHOLDER" {
		t.Errorf("AGENTVAULT_CREDENTIAL value = %q, want the passed credentialValue", vars[0].Value)
	}
	if vars[7].Value != inst.USDT0 {
		t.Errorf("AGENTVAULT_ASSET value = %q, want Instance.USDT0 %q", vars[7].Value, inst.USDT0)
	}
}

// --- per-client renderers -------------------------------------------------

// TestMCPConfig_ClaudeOneLiner is the brief's named test (ONB-06): the
// Claude Code output contains the exact "claude mcp add agentvault"
// invocation and every one of the eleven required AGENTVAULT_* env flags
// populated from Instance — not a subset, not a generic template. It also
// covers both credential paths: the default placeholder, and an explicitly
// passed --credential value printed literally.
func TestMCPConfig_ClaudeOneLiner(t *testing.T) {
	inst := mcpTestInstance()

	t.Run("placeholder credential (no --credential passed)", func(t *testing.T) {
		out, err := renderMCPConfig("claude", inst, resolveCredentialValue(""), "/path/to/agentvault-mcp")
		if err != nil {
			t.Fatalf("renderMCPConfig(claude): %v", err)
		}
		assertContainsAll(t, out,
			"claude mcp add agentvault",
			"-e AGENTVAULT_CREDENTIAL=$AGENTVAULT_CREDENTIAL",
			"-e AGENTVAULT_VAULT="+inst.Vault,
			"-e AGENTVAULT_PROXY_URL="+inst.ProxyURL,
			"-e AGENTVAULT_GATEWAY_URL="+inst.GatewayURL,
			"-e AGENTVAULT_RPC_URL="+inst.RPCURL,
			"-e AGENTVAULT_SCHEME="+inst.Scheme,
			"-e AGENTVAULT_NETWORK="+inst.Network,
			"-e AGENTVAULT_ASSET="+inst.USDT0,
			"-e AGENTVAULT_CHAIN_ID="+strconv.FormatInt(inst.ChainID, 10),
			`-e AGENTVAULT_TOKEN_NAME="`+inst.TokenName+`"`,
			"-e AGENTVAULT_TOKEN_VERSION="+inst.TokenVersion,
			"-- '/path/to/agentvault-mcp'",
		)
		if strings.Contains(out, "AGENTVAULT_POLL_TIMEOUT") {
			t.Errorf("output includes the optional AGENTVAULT_POLL_TIMEOUT, want it omitted (no worked example sets it):\n%s", out)
		}
	})

	t.Run("explicit --credential value is printed literally", func(t *testing.T) {
		out, err := renderMCPConfig("claude", inst, resolveCredentialValue("deadbeef00112233"), "/path/to/agentvault-mcp")
		if err != nil {
			t.Fatalf("renderMCPConfig(claude): %v", err)
		}
		if !strings.Contains(out, "-e AGENTVAULT_CREDENTIAL=deadbeef00112233") {
			t.Errorf("output with --credential passed does not print the literal value:\n%s", out)
		}
		if strings.Contains(out, "$AGENTVAULT_CREDENTIAL") {
			t.Errorf("output with --credential passed still contains the placeholder:\n%s", out)
		}
	})
}

// TestMCPConfig_Codex proves the Codex form (docs/MCP_SERVER.md's
// "codex mcp add agentvault ... --env ..." one-liner) is populated the same
// way as Claude's, using Codex's own --env flag spelling. Not one of the
// brief's three named tests, but --client codex is part of this command's
// contract, so it gets the same rigor as the two named clients.
func TestMCPConfig_Codex(t *testing.T) {
	inst := mcpTestInstance()
	out, err := renderMCPConfig("codex", inst, resolveCredentialValue(""), "/path/to/agentvault-mcp")
	if err != nil {
		t.Fatalf("renderMCPConfig(codex): %v", err)
	}
	assertContainsAll(t, out,
		"codex mcp add agentvault",
		"--env AGENTVAULT_CREDENTIAL=$AGENTVAULT_CREDENTIAL",
		"--env AGENTVAULT_VAULT="+inst.Vault,
		"--env AGENTVAULT_PROXY_URL="+inst.ProxyURL,
		"--env AGENTVAULT_GATEWAY_URL="+inst.GatewayURL,
		"--env AGENTVAULT_RPC_URL="+inst.RPCURL,
		"--env AGENTVAULT_SCHEME="+inst.Scheme,
		"--env AGENTVAULT_NETWORK="+inst.Network,
		"--env AGENTVAULT_ASSET="+inst.USDT0,
		"--env AGENTVAULT_CHAIN_ID="+strconv.FormatInt(inst.ChainID, 10),
		`--env AGENTVAULT_TOKEN_NAME="`+inst.TokenName+`"`,
		"--env AGENTVAULT_TOKEN_VERSION="+inst.TokenVersion,
		"-- '/path/to/agentvault-mcp'",
	)
}

func TestMCPConfig_ShellExecutableRoundTripsAsOneArgument(t *testing.T) {
	hostile := "/tmp/Agent Vault's $dollar `tick` ; semicolon/agentvault-mcp"
	for _, client := range []string{"claude", "codex"} {
		t.Run(client, func(t *testing.T) {
			out, err := renderMCPConfig(client, mcpTestInstance(), credentialPlaceholder, hostile)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(out), "\n")
			last := strings.TrimSpace(lines[len(lines)-1])
			argText := strings.TrimPrefix(last, "-- ")
			cmd := exec.Command("sh", "-c", "set -- "+argText+"; [ \"$#\" -eq 1 ] && printf '%s' \"$1\"")
			got, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("shell parse failed: %v\nrendered: %s\noutput: %s", err, out, got)
			}
			if string(got) != hostile {
				t.Fatalf("shell parsed executable = %q, want exact %q\nrendered: %s", got, hostile, out)
			}
		})
	}
}

// cursorMCPFile mirrors the shape of a ~/.cursor/mcp.json block — used only
// to unmarshal renderCursorConfig's output back for structural assertions,
// never to construct it (renderCursorConfig hand-builds the JSON text so it
// can pin field order to docs/MCP_SERVER.md's own listing — see its doc
// comment).
type cursorMCPFile struct {
	MCPServers map[string]struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
	} `json:"mcpServers"`
}

// TestMCPConfig_Cursor is the brief's named test (ONB-06): the Cursor output
// is a VALID mcp.json block — parsed back with encoding/json, not just
// grepped — whose command and every one of the eleven env entries match
// Instance exactly.
func TestMCPConfig_Cursor(t *testing.T) {
	inst := mcpTestInstance()
	out, err := renderMCPConfig("cursor", inst, resolveCredentialValue(""), "/path/to/agentvault-mcp")
	if err != nil {
		t.Fatalf("renderMCPConfig(cursor): %v", err)
	}

	var parsed cursorMCPFile
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("Cursor output is not valid JSON: %v\n--- output ---\n%s", err, out)
	}

	server, ok := parsed.MCPServers["agentvault"]
	if !ok {
		t.Fatalf("mcp.json has no mcpServers.agentvault entry:\n%s", out)
	}
	if server.Command != "/path/to/agentvault-mcp" {
		t.Errorf("command = %q, want %q", server.Command, "/path/to/agentvault-mcp")
	}
	if len(server.Args) != 0 {
		t.Errorf("args = %v, want empty", server.Args)
	}

	want := map[string]string{
		"AGENTVAULT_CREDENTIAL":    "$AGENTVAULT_CREDENTIAL",
		"AGENTVAULT_VAULT":         inst.Vault,
		"AGENTVAULT_PROXY_URL":     inst.ProxyURL,
		"AGENTVAULT_GATEWAY_URL":   inst.GatewayURL,
		"AGENTVAULT_RPC_URL":       inst.RPCURL,
		"AGENTVAULT_SCHEME":        inst.Scheme,
		"AGENTVAULT_NETWORK":       inst.Network,
		"AGENTVAULT_ASSET":         inst.USDT0,
		"AGENTVAULT_CHAIN_ID":      strconv.FormatInt(inst.ChainID, 10),
		"AGENTVAULT_TOKEN_NAME":    inst.TokenName,
		"AGENTVAULT_TOKEN_VERSION": inst.TokenVersion,
	}
	if len(server.Env) != len(want) {
		t.Errorf("env has %d keys, want exactly %d: %v", len(server.Env), len(want), server.Env)
	}
	for k, v := range want {
		if server.Env[k] != v {
			t.Errorf("env[%q] = %q, want %q", k, server.Env[k], v)
		}
	}
}

// TestMCPConfig_NoExtraSecret is the brief's named test (ONB-06/MCP-03):
// across all three clients, even when the Owner passes a real-looking
// --credential value, the output must never carry the Gateway's own relay
// key, any reply/private key, or a bearer Authorization header — those
// belong to entirely different components (agentvault-gateway's
// AGENTVAULT_RELAY_KEY, the Owner's DEPLOYMENT_PRIVATE_KEY) that this
// command never reads in the first place.
func TestMCPConfig_NoExtraSecret(t *testing.T) {
	inst := mcpTestInstance()
	forbidden := []string{
		"AGENTVAULT_RELAY_KEY",
		"DEPLOYMENT_PRIVATE_KEY",
		"Authorization",
		"Bearer",
		"private key",
		"reply key",
		"relay key",
	}

	for _, client := range []string{"claude", "codex", "cursor"} {
		t.Run(client, func(t *testing.T) {
			out, err := renderMCPConfig(client, inst, resolveCredentialValue("a-real-looking-secret-credential-value"), "/path/to/agentvault-mcp")
			if err != nil {
				t.Fatalf("renderMCPConfig(%s): %v", client, err)
			}
			lower := strings.ToLower(out)
			for _, f := range forbidden {
				if strings.Contains(lower, strings.ToLower(f)) {
					t.Errorf("%s output contains forbidden substring %q:\n%s", client, f, out)
				}
			}
		})
	}
}

// TestRenderMCPConfig_UnknownClient proves an unsupported --client value is
// rejected with an error naming the bad value, not a panic or a silent
// empty-string output.
func TestRenderMCPConfig_UnknownClient(t *testing.T) {
	_, err := renderMCPConfig("bogus", mcpTestInstance(), credentialPlaceholder, "/path/to/agentvault-mcp")
	if err == nil {
		t.Fatal("renderMCPConfig(\"bogus\"): got nil error, want one naming the bad --client value")
	}
	if !strings.Contains(err.Error(), "bogus") {
		t.Errorf("error = %q, want it to name the bad value", err.Error())
	}
}

// --- small pure helpers ----------------------------------------------------

func TestResolveCredentialValue(t *testing.T) {
	if got := resolveCredentialValue(""); got != credentialPlaceholder {
		t.Errorf("resolveCredentialValue(\"\") = %q, want placeholder %q", got, credentialPlaceholder)
	}
	if got := resolveCredentialValue("abc123"); got != "abc123" {
		t.Errorf("resolveCredentialValue(\"abc123\") = %q, want \"abc123\"", got)
	}
}

func TestMcpBinPathFrom(t *testing.T) {
	if got := mcpBinPathFrom("/usr/local/bin/agentvault-mcp", nil); got != "/usr/local/bin/agentvault-mcp" {
		t.Errorf("mcpBinPathFrom(found, nil) = %q, want the found path", got)
	}
	if got := mcpBinPathFrom("", errors.New("executable file not found in $PATH")); got != mcpBinPlaceholder {
		t.Errorf("mcpBinPathFrom(\"\", err) = %q, want placeholder %q", got, mcpBinPlaceholder)
	}
}

func TestShellValue(t *testing.T) {
	if got := shellValue("exact"); got != "exact" {
		t.Errorf("shellValue(no spaces) = %q, want unchanged", got)
	}
	if got := shellValue("Mock USDT0"); got != `"Mock USDT0"` {
		t.Errorf("shellValue(with space) = %q, want a quoted value", got)
	}
}

func TestIsValidMCPClient(t *testing.T) {
	for _, c := range []string{"claude", "codex", "cursor"} {
		if !isValidMCPClient(c) {
			t.Errorf("isValidMCPClient(%q) = false, want true", c)
		}
	}
	if isValidMCPClient("bogus") {
		t.Error("isValidMCPClient(\"bogus\") = true, want false")
	}
}

// --- cobra wiring ------------------------------------------------------

func TestNewMCPConfigCmd_ClientFlagDefaultsToClaude(t *testing.T) {
	cmd := newMCPConfigCmd()
	flag := cmd.Flags().Lookup("client")
	if flag == nil {
		t.Fatal("mcp-config has no --client flag")
	}
	if flag.DefValue != "claude" {
		t.Errorf("--client default = %q, want %q", flag.DefValue, "claude")
	}
}

func TestNewMCPConfigCmd_HasCredentialFlag(t *testing.T) {
	cmd := newMCPConfigCmd()
	if cmd.Flags().Lookup("credential") == nil {
		t.Fatal("mcp-config has no --credential flag")
	}
}

// TestRunMCPConfigCmd_EndToEnd drives the real 'agentvault mcp-config'
// command end to end: writes an Instance under a temp $HOME (mirroring
// config_test.go's TestDefaultInstancePath_UnderHome), executes the root
// cobra command, and confirms the printed --json output's "config" field is
// the Claude one-liner built from the loaded Instance — proving
// runMCPConfigCmd's LoadInstance -> renderMCPConfig -> emit wiring, which
// none of the renderMCPConfig-direct unit tests above exercise. Unlike
// 'fund'/'policy set', this command touches no chain, so a full run (not
// just the injected-fake path) is feasible in a unit test.
func TestRunMCPConfigCmd_EndToEnd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	inst := mcpTestInstance()
	if err := inst.Save(defaultInstancePath()); err != nil {
		t.Fatalf("Save instance: %v", err)
	}

	old := jsonOutput
	t.Cleanup(func() { jsonOutput = old })

	root := newRootCmd()
	root.SetArgs([]string{"mcp-config", "--client", "claude", "--json"})
	var errBuf bytes.Buffer
	root.SetOut(&errBuf)
	root.SetErr(&errBuf)

	out := captureStdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Fatalf("agentvault mcp-config: %v", err)
		}
	})

	var got mcpConfigResult
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n--- stdout ---\n%s", err, out)
	}
	if got.Client != "claude" {
		t.Errorf("client = %q, want %q", got.Client, "claude")
	}
	if !strings.Contains(got.Config, "claude mcp add agentvault") {
		t.Errorf("config does not contain the Claude one-liner:\n%s", got.Config)
	}
	if !strings.Contains(got.Config, "AGENTVAULT_VAULT="+inst.Vault) {
		t.Errorf("config missing the Vault address from the loaded Instance:\n%s", got.Config)
	}
	// ONB-12 (amended 2026-08-14): the disclosure no longer repeats on every
	// command's runtime output — only 'agentvault up', --help, and the
	// README lead with it.
	if got := strings.Count(errBuf.String(), simulatedBanner); got != 0 {
		t.Errorf("normal command banner count on stderr = %d, want exactly 0 (relocated to up/--help/README); stderr=%q", got, errBuf.String())
	}
}
