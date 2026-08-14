package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var commonClientEnv = []string{
	"HOME", "PATH", "SHELL", "TERM", "COLORTERM", "LANG", "LC_ALL", "LC_CTYPE",
	"TMPDIR", "USER", "LOGNAME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "NO_COLOR",
}
var codexClientEnv = []string{"CODEX_HOME", "OPENAI_API_KEY"}
var claudeClientEnv = []string{"CLAUDE_CONFIG_DIR", "ANTHROPIC_API_KEY"}
var forbiddenClientEnv = []string{
	"DEPLOYMENT_PRIVATE_KEY", "DEPLOYMENT_PTE_KEY", "AGENTVAULT_OWNER_KEY", "OWNER_PRIVATE_KEY",
	"AGENTVAULT_RELAY_KEY", "AGENTVAULT_VENDOR_KEY", "AGENTVAULT_CREDENTIAL", "PRIVATE_KEY",
	"PROXY_PRIVATE_KEY", "FOUNDRY_PRIVATE_KEY", "MNEMONIC",
}

type childRunner interface {
	Run(context.Context, string, []string, []string, string, io.Reader, io.Writer, io.Writer) error
}

type execChildRunner struct{}

func (execChildRunner) Run(ctx context.Context, name string, args, env []string, dir string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var captured bytes.Buffer
	stderrWriters := []io.Writer{&captured}
	if stderr != nil {
		stderrWriters = append([]io.Writer{stderr}, stderrWriters...)
	}
	cmd.Env, cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, dir, stdin, stdout, io.MultiWriter(stderrWriters...)
	if err := cmd.Run(); err != nil {
		if detail := strings.TrimSpace(captured.String()); detail != "" {
			return fmt.Errorf("%w: %s", err, detail)
		}
		return err
	}
	return nil
}

func newAgentCmd() *cobra.Command {
	agent := &cobra.Command{Use: "agent", Short: "Launch a coding agent without Owner or infrastructure secrets."}
	start := &cobra.Command{Use: "start", Short: "Register AgentVault MCP and start Codex or Claude Code.", RunE: runAgentStartCmd}
	start.Flags().String("client", "", "required coding client: codex or claude (Cursor deferred)")
	_ = start.MarkFlagRequired("client")
	agent.AddCommand(start)
	return agent
}

func isSupportedAgentClient(client string) bool { return client == "codex" || client == "claude" }

func registrationCommand(client string, inst Instance, credential, binPath string) (string, []string, error) {
	if client == "cursor" {
		return "", nil, fmt.Errorf("Cursor launcher is deferred; use codex or claude")
	}
	if !isSupportedAgentClient(client) {
		return "", nil, fmt.Errorf("unsupported agent client %q", client)
	}
	args := []string{"mcp", "add", "agentvault"}
	flag := "--env"
	if client == "claude" {
		args = append(args, "-s", "local")
		flag = "-e"
	}
	for _, item := range mcpEnvVars(inst, credential) {
		args = append(args, flag, item.Name+"="+item.Value)
	}
	args = append(args, "--", binPath)
	return client, args, nil
}

func buildClientEnv(client string, parent []string) ([]string, error) {
	allowed := make(map[string]struct{})
	for _, name := range commonClientEnv {
		allowed[name] = struct{}{}
	}
	extra := codexClientEnv
	if client == "claude" {
		extra = claudeClientEnv
	}
	if !isSupportedAgentClient(client) {
		return nil, fmt.Errorf("unsupported agent client %q", client)
	}
	for _, name := range extra {
		allowed[name] = struct{}{}
	}
	forbidden := make(map[string]struct{}, len(forbiddenClientEnv))
	for _, name := range forbiddenClientEnv {
		forbidden[name] = struct{}{}
	}
	values := make(map[string]string)
	for _, entry := range parent {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, bad := forbidden[name]; bad && value != "" {
			return nil, fmt.Errorf("forbidden secret %s is present in the parent environment", name)
		}
		if _, ok := allowed[name]; ok {
			values[name] = value
		}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, name+"="+values[name])
	}
	return result, nil
}

func rejectKnownRepoSecretFiles(repoRoot string) error { return rejectRepoPrivateKeys(repoRoot) }

func startAgent(ctx context.Context, runner childRunner, client string, inst Instance, credential, binPath, dir string, parentEnv []string, stdin io.Reader, stdout, stderr io.Writer) error {
	env, err := buildClientEnv(client, parentEnv)
	if err != nil {
		return err
	}
	name, addArgs, err := registrationCommand(client, inst, credential, binPath)
	if err != nil {
		return err
	}
	removeArgs := []string{"mcp", "remove", "agentvault"}
	if client == "claude" {
		removeArgs = []string{"mcp", "remove", "-s", "local", "agentvault"}
	}
	if err := runner.Run(ctx, name, removeArgs, env, dir, nil, stdout, stderr); err != nil && !missingMCPRegistration(err) {
		return fmt.Errorf("remove prior local AgentVault MCP registration: %w", err)
	}
	if err := runner.Run(ctx, name, addArgs, env, dir, nil, stdout, stderr); err != nil {
		return fmt.Errorf("register AgentVault MCP: %w", err)
	}
	fmt.Fprintln(stdout, "AgentVault launcher supplies no Owner or infrastructure keys to the client or MCP. This is not a sandbox against a malicious process running as the same OS user.")
	if err := runner.Run(ctx, name, nil, env, dir, stdin, stdout, stderr); err != nil {
		return fmt.Errorf("run %s: %w", client, err)
	}
	return nil
}

func missingMCPRegistration(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "not found") || strings.Contains(message, "no mcp server named")
}

func runAgentStartCmd(cmd *cobra.Command, _ []string) error {
	client, _ := cmd.Flags().GetString("client")
	client = strings.ToLower(strings.TrimSpace(client))
	if client == "cursor" {
		return fmt.Errorf("Cursor launcher is deferred; use --client codex or --client claude")
	}
	if !isSupportedAgentClient(client) {
		return fmt.Errorf("--client must be codex or claude")
	}
	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	if err := rejectKnownRepoSecretFiles(repoRoot); err != nil {
		return err
	}
	if _, err := exec.LookPath(client); err != nil {
		return fmt.Errorf("%s executable is not on PATH", client)
	}
	binPath, err := exec.LookPath("agentvault-mcp")
	if err != nil {
		return fmt.Errorf("agentvault-mcp executable is not on PATH")
	}
	raw, clearRaw, err := promptHidden(os.Stdin, cmd.OutOrStdout(), term.ReadPassword, "Agent Credential")
	if err != nil {
		return err
	}
	credential := string(raw)
	clearRaw()
	if strings.TrimSpace(credential) == "" {
		return fmt.Errorf("Agent Credential is required")
	}
	return startAgent(cmd.Context(), execChildRunner{}, client, inst, credential, binPath, cwd, os.Environ(), os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr())
}
