package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type capturedChild struct {
	name      string
	args, env []string
	dir       string
}
type fakeChildRunner struct {
	calls  []capturedChild
	errors []error
}

func (f *fakeChildRunner) Run(_ context.Context, name string, args, env []string, dir string, _ io.Reader, _, _ io.Writer) error {
	f.calls = append(f.calls, capturedChild{name, append([]string(nil), args...), append([]string(nil), env...), dir})
	if len(f.errors) >= len(f.calls) {
		return f.errors[len(f.calls)-1]
	}
	return nil
}

func TestCommandTree_HasAgentStart(t *testing.T) {
	cmd, _, err := newRootCmd().Find([]string{"agent", "start"})
	if err != nil || cmd == nil || cmd.Name() != "start" {
		t.Fatalf("agent start missing: %v %v", cmd, err)
	}
}

func TestAgentStart_AcceptsCodexAndClaudeOnly(t *testing.T) {
	for _, client := range []string{"codex", "claude"} {
		if !isSupportedAgentClient(client) {
			t.Errorf("%s rejected", client)
		}
	}
	for _, client := range []string{"cursor", "other", ""} {
		if isSupportedAgentClient(client) {
			t.Errorf("%s accepted", client)
		}
	}
}

func TestRegistrationArgs_CodexMatchInstalledCLIShape(t *testing.T) {
	name, args, err := registrationCommand("codex", agentTestInstance(), "credential", "/opt/agentvault-mcp")
	if err != nil {
		t.Fatal(err)
	}
	if name != "codex" || len(args) < 6 || !reflect.DeepEqual(args[:3], []string{"mcp", "add", "agentvault"}) || args[len(args)-2] != "--" || args[len(args)-1] != "/opt/agentvault-mcp" {
		t.Fatalf("%s %v", name, args)
	}
	if !containsArgPair(args, "--env", "AGENTVAULT_CREDENTIAL=credential") {
		t.Fatalf("credential env missing: %v", args)
	}
}

func TestRegistrationArgs_ClaudeMatchInstalledCLIShape(t *testing.T) {
	name, args, err := registrationCommand("claude", agentTestInstance(), "credential", "/opt/agentvault-mcp")
	if err != nil {
		t.Fatal(err)
	}
	if name != "claude" || !reflect.DeepEqual(args[:5], []string{"mcp", "add", "agentvault", "-s", "local"}) || !containsArgPair(args, "-e", "AGENTVAULT_CREDENTIAL=credential") {
		t.Fatalf("%s %v", name, args)
	}
}

func agentTestInstance() Instance {
	return Instance{RPCURL: "rpc", ProxyURL: "proxy", GatewayURL: "gateway", Vault: "vault", USDT0: "asset", Scheme: "exact", Network: "eip155:114", ChainID: 114, TokenName: "Mock USDT0", TokenVersion: "1"}
}
func containsArgPair(args []string, first, second string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == first && args[i+1] == second {
			return true
		}
	}
	return false
}

func TestAgentStart_CodexRegistrationAndClientHaveScrubbedEnv(t *testing.T) {
	testAgentEnvs(t, "codex", "OPENAI_API_KEY=openai")
}
func TestAgentStart_ClaudeRegistrationAndClientHaveScrubbedEnv(t *testing.T) {
	testAgentEnvs(t, "claude", "ANTHROPIC_API_KEY=anthropic")
}

func TestAgentStart_ClaudeFirstRunIgnoresMissingPriorRegistration(t *testing.T) {
	runner := &fakeChildRunner{errors: []error{errors.New(`exit status 1: No MCP server named "agentvault" in local scope`)}}
	err := startAgent(context.Background(), runner, "claude", agentTestInstance(), "credential", "/bin/agentvault-mcp", "/work", []string{"HOME=/home/demo", "PATH=/bin"}, nil, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("first-run Claude registration failed: %v", err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls=%#v", runner.calls)
	}
}

func testAgentEnvs(t *testing.T, client, auth string) {
	t.Helper()
	parent := []string{"HOME=/home/demo", "PATH=/bin", auth, "UNRELATED=drop"}
	runner := &fakeChildRunner{errors: []error{errors.New("not found"), nil, nil}}
	err := startAgent(context.Background(), runner, client, agentTestInstance(), "credential", "/bin/agentvault-mcp", "/work", parent, nil, io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls=%#v", runner.calls)
	}
	for _, call := range runner.calls {
		joined := strings.Join(call.env, "\n")
		if strings.Contains(joined, "UNRELATED") || strings.Contains(joined, "AGENTVAULT_CREDENTIAL") || call.dir != "/work" {
			t.Fatalf("unsafe call=%#v", call)
		}
	}
}

func TestAgentStart_ForbiddenParentVariableFailsBeforeChild(t *testing.T) {
	runner := &fakeChildRunner{}
	err := startAgent(context.Background(), runner, "codex", agentTestInstance(), "credential", "/bin/agentvault-mcp", "/work", []string{"PATH=/bin", "DEPLOYMENT_PRIVATE_KEY=secret"}, nil, io.Discard, io.Discard)
	if err == nil || len(runner.calls) != 0 {
		t.Fatalf("err=%v calls=%v", err, runner.calls)
	}
}

func TestAgentStart_CredentialOnlyInRegistrationArgsAndMCPConfig(t *testing.T) {
	runner := &fakeChildRunner{errors: []error{errors.New("not found")}}
	if err := startAgent(context.Background(), runner, "codex", agentTestInstance(), "credential", "/bin/mcp", "/work", []string{"PATH=/bin"}, nil, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 3 || !containsArgPair(runner.calls[1].args, "--env", "AGENTVAULT_CREDENTIAL=credential") {
		t.Fatalf("calls=%#v", runner.calls)
	}
	if got := runner.calls[0].args; !reflect.DeepEqual(got, []string{"mcp", "remove", "agentvault"}) {
		t.Fatalf("first call = %v, want removal of the named AgentVault MCP registration", got)
	}
	if got := runner.calls[1].args; len(got) < 3 || !reflect.DeepEqual(got[:3], []string{"mcp", "add", "agentvault"}) {
		t.Fatalf("second call = %v, want named AgentVault MCP registration", got)
	}
	if got := runner.calls[2].args; len(got) != 0 {
		t.Fatalf("third call = %v, want the coding client launch after registration", got)
	}
	for _, call := range runner.calls {
		if strings.Contains(strings.Join(call.env, " "), "credential") {
			t.Fatal("credential leaked to child ambient env")
		}
	}
}

func TestAgentStart_KnownRepoPrivateKeyFileFailsBeforeChild(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("PRIVATE_KEY=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rejectKnownRepoSecretFiles(root); err == nil {
		t.Fatal("repo secret accepted")
	}
}

func TestAgentStart_PreservesWorkingDirectory(t *testing.T) {
	testAgentEnvs(t, "codex", "OPENAI_API_KEY=x")
}
func TestAgentStart_CursorIsDeferred(t *testing.T) {
	if _, _, err := registrationCommand("cursor", agentTestInstance(), "x", "/bin/mcp"); err == nil || !strings.Contains(err.Error(), "deferred") {
		t.Fatalf("err=%v", err)
	}
}

func TestMCPConfig_ExistingClaudeAndCodexRenderingUnchanged(t *testing.T) {
	inst := agentTestInstance()
	if !strings.HasPrefix(renderClaudeConfig(inst, "cred", "/bin/mcp"), "claude mcp add agentvault -s local") {
		t.Fatal("Claude rendering changed")
	}
	if !strings.HasPrefix(renderCodexConfig(inst, "cred", "/bin/mcp"), "codex mcp add agentvault") {
		t.Fatal("Codex rendering changed")
	}
}

func TestExecChildRunner_PreservesStderrInReturnedError(t *testing.T) {
	var stderr bytes.Buffer
	err := (execChildRunner{}).Run(
		context.Background(),
		"sh",
		[]string{"-c", "printf 'AgentVault registration not found' >&2; exit 1"},
		os.Environ(),
		"",
		nil,
		io.Discard,
		&stderr,
	)
	if err == nil {
		t.Fatal("failing child returned nil error")
	}
	if !strings.Contains(err.Error(), "registration not found") {
		t.Fatalf("returned error lost child stderr: %v", err)
	}
	if got := stderr.String(); got != "AgentVault registration not found" {
		t.Fatalf("streamed stderr = %q", got)
	}
}
