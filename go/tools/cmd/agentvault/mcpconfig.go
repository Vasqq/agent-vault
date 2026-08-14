// mcpconfig.go is Task 2 of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// 'agentvault mcp-config' (ONB-06), which prints a ready-to-paste MCP
// registration for a target client — Claude Code, Codex, or Cursor —
// populated from the developer's own Instance.
//
// This invents no new registration format: every shape below re-authors,
// parameterized by Instance, the exact forms already documented (and
// live-verified for Claude Code) in docs/MCP_SERVER.md's "Install
// one-liners" section — that file is the source of truth for what each
// client's config must look like; this file must not drift from it.
//
// The agent-blind boundary (ONB-06/MCP-03) is load-bearing here: the only
// secret-shaped value this command will ever print is AGENTVAULT_CREDENTIAL,
// and only when the Owner explicitly passes --credential — by default it
// prints the literal placeholder "$AGENTVAULT_CREDENTIAL" for the Owner to
// fill in themselves (e.g. by exporting it before pasting the one-liner, so
// shell expansion does the substitution for the Claude/Codex forms). This
// deliberately does NOT fall back to reading $AGENTVAULT_CREDENTIAL from
// this process's own environment: an ambient env var left over from an
// unrelated agentvault-mcp run silently leaking into a config block the
// Owner might paste into a chat or ticket is exactly the surprise the
// agent-blind boundary rules out. Nothing else this command prints is a
// secret: every other AGENTVAULT_* value comes straight from Instance,
// which config.go's own doc comment establishes holds no signing key or
// bearer secret. In particular AGENTVAULT_RELAY_KEY (the Gateway's own
// gas-only relay key, agentvault-gateway's concern, never this CLI's) must
// never appear here — see TestMCPConfig_NoExtraSecret.
package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// credentialPlaceholder is what 'mcp-config' prints for AGENTVAULT_CREDENTIAL
// when the Owner does not pass --credential explicitly. It doubles as a
// literal, pasteable shell variable reference: if the Owner has already
// exported AGENTVAULT_CREDENTIAL in the shell they paste the Claude/Codex
// one-liner into, "$AGENTVAULT_CREDENTIAL" expands to the real value at
// paste time with no edit required; for the Cursor JSON block (which has no
// shell to expand it) it still reads as an unambiguous "put it here"
// instruction rather than a real secret.
const credentialPlaceholder = "$AGENTVAULT_CREDENTIAL"

// mcpBinPlaceholder is what 'mcp-config' prints for the agentvault-mcp
// binary path when it cannot find one already on $PATH (resolveMCPBinPath).
// Matches docs/MCP_SERVER.md's own placeholder exactly, so an Owner who has
// read that doc recognizes it as "substitute your own path" rather than a
// broken value.
const mcpBinPlaceholder = "/path/to/agentvault-mcp"

// validMCPClients is the closed set of --client values 'mcp-config'
// accepts, in the order they're described everywhere else (brief, --help).
var validMCPClients = []string{"claude", "codex", "cursor"}

// isValidMCPClient reports whether client is one of validMCPClients. Split
// out as its own pure check — and called BEFORE runMCPConfigCmd ever
// touches Instance — so a bad --client value fails immediately with its own
// fix (ONB-02), rather than being masked behind an unrelated
// missing-Instance error if both happen to be true at once.
func isValidMCPClient(client string) bool {
	for _, c := range validMCPClients {
		if client == c {
			return true
		}
	}
	return false
}

// mcpEnvVar is one AGENTVAULT_* name/value pair. A named slice element (not
// a bare map) so mcpEnvVars can return them in a fixed, documented order —
// every renderer below depends on that order matching docs/MCP_SERVER.md's
// own listing.
type mcpEnvVar struct {
	Name  string
	Value string
}

// mcpEnvVars returns exactly the eleven REQUIRED AGENTVAULT_* env vars
// (docs/MCP_SERVER.md: "All required except the last" — the twelfth,
// AGENTVAULT_POLL_TIMEOUT, is optional and deliberately omitted here: none
// of the three clients' worked examples in that doc set it either), in the
// same order that doc lists them, populated from inst except for
// AGENTVAULT_CREDENTIAL, which comes from credentialValue (either the
// literal placeholder or an explicitly-passed value — see
// resolveCredentialValue).
func mcpEnvVars(inst Instance, credentialValue string) []mcpEnvVar {
	return []mcpEnvVar{
		{"AGENTVAULT_CREDENTIAL", credentialValue},
		{"AGENTVAULT_VAULT", inst.Vault},
		{"AGENTVAULT_PROXY_URL", inst.ProxyURL},
		{"AGENTVAULT_GATEWAY_URL", inst.GatewayURL},
		{"AGENTVAULT_RPC_URL", inst.RPCURL},
		{"AGENTVAULT_SCHEME", inst.Scheme},
		{"AGENTVAULT_NETWORK", inst.Network},
		// The settlement token address: USDT0 in Instance, ASSET on the
		// wire — docs/MCP_SERVER.md's own naming for this var.
		{"AGENTVAULT_ASSET", inst.USDT0},
		{"AGENTVAULT_CHAIN_ID", strconv.FormatInt(inst.ChainID, 10)},
		{"AGENTVAULT_TOKEN_NAME", inst.TokenName},
		{"AGENTVAULT_TOKEN_VERSION", inst.TokenVersion},
	}
}

// resolveCredentialValue is ONB-06's agent-blind decision: print the
// literal value ONLY when the Owner explicitly passed --credential;
// otherwise the placeholder. See this file's header comment for why it
// never reads the ambient process environment as a silent fallback.
func resolveCredentialValue(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	return credentialPlaceholder
}

// mcpBinPathFrom is resolveMCPBinPath's pure decision logic, split out so it
// is unit-testable without depending on the test runner's own $PATH: given
// what exec.LookPath("agentvault-mcp") returned, decide the path to print.
func mcpBinPathFrom(found string, lookErr error) string {
	if lookErr == nil && found != "" {
		return found
	}
	return mcpBinPlaceholder
}

// resolveMCPBinPath looks for an agentvault-mcp binary already on $PATH so
// the printed one-liner can be genuinely ready-to-paste (no edit required)
// when the Owner has already built and installed it; falls back to
// mcpBinPlaceholder otherwise, matching docs/MCP_SERVER.md's own example.
func resolveMCPBinPath() string {
	found, err := exec.LookPath("agentvault-mcp")
	return mcpBinPathFrom(found, err)
}

// jsonQuote returns s as a properly escaped, double-quoted JSON string
// literal. Used by renderCursorConfig to hand-build an ORDERED mcp.json
// block (matching docs/MCP_SERVER.md's field order exactly) while still
// guaranteeing every individual value is escaped correctly — Go's
// encoding/json can guarantee validity but not field order (map keys
// marshal alphabetically), which is the one piece worth still borrowing
// json.Marshal for rather than hand-rolling escaping.
func jsonQuote(s string) string {
	b, err := json.Marshal(s) // string marshal cannot fail
	if err != nil {
		panic(fmt.Sprintf("internal: json.Marshal(string) failed: %v", err))
	}
	return string(b)
}

// shellValue quotes v for a shell command line if it contains whitespace —
// only AGENTVAULT_TOKEN_NAME ("Mock USDT0") needs this among the eleven
// vars, matching docs/MCP_SERVER.md's own
// -e AGENTVAULT_TOKEN_NAME="Mock USDT0" example exactly.
func shellValue(v string) string {
	if strings.ContainsAny(v, " \t") {
		return strconv.Quote(v)
	}
	return v
}

// shellQuoteArg makes one exact POSIX-shell argument. It is deliberately
// separate from shellValue: the credential placeholder must remain
// expandable, while the resolved executable path is literal data.
func shellQuoteArg(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "'\"'\"'") + "'"
}

// renderClaudeConfig is the Claude Code form: docs/MCP_SERVER.md's
// live-verified "claude mcp add agentvault -s local ..." one-liner,
// parameterized by inst/credentialValue/binPath. "-s local" is carried over
// deliberately (that doc's own rationale: it keeps the Credential out of
// any project-shared .mcp.json).
func renderClaudeConfig(inst Instance, credentialValue, binPath string) string {
	var b strings.Builder
	b.WriteString("claude mcp add agentvault -s local \\\n")
	for _, v := range mcpEnvVars(inst, credentialValue) {
		fmt.Fprintf(&b, "  -e %s=%s \\\n", v.Name, shellValue(v.Value))
	}
	fmt.Fprintf(&b, "  -- %s\n", shellQuoteArg(binPath))
	return b.String()
}

// renderCodexConfig is the Codex form: docs/MCP_SERVER.md's
// "codex mcp add agentvault ..." one-liner (the --env-flag form; that doc
// also shows an equivalent ~/.codex/config.toml hand-edit, omitted here so
// there is one canonical paste-ready output per client).
func renderCodexConfig(inst Instance, credentialValue, binPath string) string {
	var b strings.Builder
	b.WriteString("codex mcp add agentvault \\\n")
	for _, v := range mcpEnvVars(inst, credentialValue) {
		fmt.Fprintf(&b, "  --env %s=%s \\\n", v.Name, shellValue(v.Value))
	}
	fmt.Fprintf(&b, "  -- %s\n", shellQuoteArg(binPath))
	return b.String()
}

// renderCursorConfig is the Cursor form: docs/MCP_SERVER.md's
// ~/.cursor/mcp.json block. Hand-built (not struct+json.Marshal) so the
// field order matches that doc exactly rather than encoding/json's
// alphabetical map-key order; jsonQuote still guarantees every individual
// value is correctly escaped, and TestMCPConfig_Cursor parses the result
// back with encoding/json to confirm the whole block is valid JSON
// regardless of how it was assembled.
func renderCursorConfig(inst Instance, credentialValue, binPath string) string {
	vars := mcpEnvVars(inst, credentialValue)
	var b strings.Builder
	b.WriteString("{\n")
	b.WriteString("  \"mcpServers\": {\n")
	b.WriteString("    \"agentvault\": {\n")
	fmt.Fprintf(&b, "      \"command\": %s,\n", jsonQuote(binPath))
	b.WriteString("      \"args\": [],\n")
	b.WriteString("      \"env\": {\n")
	for i, v := range vars {
		comma := ","
		if i == len(vars)-1 {
			comma = ""
		}
		fmt.Fprintf(&b, "        %s: %s%s\n", jsonQuote(v.Name), jsonQuote(v.Value), comma)
	}
	b.WriteString("      }\n")
	b.WriteString("    }\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}

// renderMCPConfig dispatches to the right per-client renderer — the single
// seam every test in mcpconfig_test.go and runMCPConfigCmd both go through.
// The default case is a defensive backstop (runMCPConfigCmd already rejects
// an unknown --client via isValidMCPClient before this is ever called) kept
// in sync with validMCPClients so the two can never silently drift apart.
func renderMCPConfig(client string, inst Instance, credentialValue, binPath string) (string, error) {
	switch client {
	case "claude":
		return renderClaudeConfig(inst, credentialValue, binPath), nil
	case "codex":
		return renderCodexConfig(inst, credentialValue, binPath), nil
	case "cursor":
		return renderCursorConfig(inst, credentialValue, binPath), nil
	default:
		return "", fmt.Errorf("unknown --client %q (want %s)", client, strings.Join(validMCPClients, ", "))
	}
}

// mcpConfigResult is the JSON object 'agentvault mcp-config --json' emits;
// its String() makes the human path print exactly the config block with no
// extra wrapping, so 'agentvault mcp-config' output is directly pasteable
// with no --json flag needed.
type mcpConfigResult struct {
	Client string `json:"client"`
	Config string `json:"config"`
}

func (r mcpConfigResult) String() string { return r.Config }

// runMCPConfigCmd is ONB-06's cobra entry point: validate --client (before
// touching Instance at all), load Instance, resolve the Credential slot and
// the agentvault-mcp binary path, render, emit.
func runMCPConfigCmd(cmd *cobra.Command, args []string) error {
	client, _ := cmd.Flags().GetString("client")
	client = strings.ToLower(strings.TrimSpace(client))
	credentialFlag, _ := cmd.Flags().GetString("credential")

	if !isValidMCPClient(client) {
		failWith(fmt.Sprintf("unknown --client %q", client),
			fmt.Sprintf("pass --client %s", strings.Join(validMCPClients, ", ")))
		return nil
	}

	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}

	config, err := renderMCPConfig(client, inst, resolveCredentialValue(credentialFlag), resolveMCPBinPath())
	if err != nil {
		// Unreachable in practice — client was already validated above —
		// kept only so a future drift between validMCPClients and
		// renderMCPConfig's switch still fails loudly instead of panicking.
		failWith(err.Error(), fmt.Sprintf("pass --client %s", strings.Join(validMCPClients, ", ")))
		return nil
	}

	emit(mcpConfigResult{Client: client, Config: config})
	return nil
}
