// Command agentvault is the Owner CLI that packages AgentVault's
// already-proven, live-on-Coston2 payment engine (go/pkg/x402, contracts/,
// go/internal/extension) for a developer to run their OWN instance: stand
// up the stack, fund a Vault, set a private policy, mint a Credential,
// connect their own agent, and watch the four-rule policy engine accept and
// decline real payments. It is purely additive — new packaging over the
// existing engine, never a modification of it. Everything under
// go/tools/cmd/agentvault must leave go/pkg/x402, contracts/, and
// go/internal/extension byte-unchanged (the SHA-256 gate in
// scripts/validate-demo.sh enforces this).
//
// This file is Task 0 of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// the command tree, wired to output.go's emit/failWith/simulatedBanner and
// config.go's Instance. Every subcommand below is a stub — "not
// implemented yet" — until its own later task fills it in; none of them
// touch the chain, the enclave, or the config file yet.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func main() {
	if err := newRootCmd().Execute(); err != nil {
		// Every failure path this CLI owns reports through failWith, which
		// prints "<problem>. Fix: <fix>" to stderr and calls os.Exit(1)
		// itself (ONB-02) — so a non-nil error here only ever comes back
		// from cobra's OWN parsing (an unknown flag/command, bad args),
		// which cobra has already reported in its own standard, helpful
		// format. Nothing left to print; just set the exit code.
		os.Exit(1)
	}
}

// newRootCmd builds the full 'agentvault' command tree. Split out from
// main so tests can construct and drive it directly (Execute with SetArgs/
// SetOut/SetErr) without spawning a subprocess or touching os.Args.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "agentvault",
		Short: "Run your own AgentVault instance: fund a Vault, set a private policy, and let an agent pay for you.",
		Long: "agentvault packages AgentVault's payment engine for a developer to stand up\n" +
			"their own instance, connect their own coding agent, and see the private\n" +
			"four-rule policy engine accept and decline real payments on Coston2 testnet.\n" +
			"Nothing here claims real confidentiality or hardware attestation — see\n" +
			"the disclosure above.",
		// This CLI's own error reporting (failWith) already states the fix
		// and exits; cobra's default usage-dump-on-every-error would just
		// add noise on top of an intentional, already-clear message.
		SilenceUsage: true,
		// PersistentPreRunE, not a bare fmt.Fprintln in main: this must run
		// before every normal subcommand (ONB-12 "every command... shall
		// lead with the disclosure"), including ones added by later tasks,
		// and it must go to stderr so --json's stdout stays pure, parseable
		// JSON (mirrors agentvault-mcp's simulatedDisclosure-on-startup —
		// go/tools/cmd/agentvault-mcp/main.go). Cobra's built-in help command
		// is the sole exception because the inherited help template below
		// already writes the disclosure to stdout.
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Name() == "help" && !cmd.IsAvailableCommand() {
				return nil
			}
			fmt.Fprintln(cmd.ErrOrStderr(), simulatedBanner)
			return nil
		},
	}
	// Cobra does not run PersistentPreRunE for --help. A single inherited
	// help template is therefore the central disclosure mechanism for root,
	// top-level, and nested command help surfaces.
	root.SetHelpTemplate(simulatedBanner + "\n\n" + root.HelpTemplate())
	root.PersistentFlags().BoolVar(&jsonOutput, "json", false, "emit machine-readable JSON instead of human-readable text")

	root.AddCommand(
		newUpCmd(),
		newFundCmd(),
		newPolicyCmd(),
		newCredentialCmd(),
		newMCPConfigCmd(),
		newStatusCmd(),
		newDoctorCmd(),
		newPauseCmd(),
		newUnpauseCmd(),
		newWithdrawCmd(),
		newDemoCmd(),
		newPromptsCmd(),
		newMonitorCmd(),
		newAgentCmd(),
	)
	return root
}

// stubRunE returns a cobra RunE for a subcommand whose real implementation
// hasn't landed yet. It reports through the same failWith every other
// command failure uses — never a bare cobra "unknown command", a panic, or
// silent success — and points at the plan doc so the "fix" is genuinely
// upcoming work, not an invented dead end.
func stubRunE(name string) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		failWith(
			fmt.Sprintf("'agentvault %s' is not implemented yet", name),
			"this command lands in a later step of the onboarding CLI — see docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md",
		)
		return nil // unreachable: failWith always exits
	}
}

// newUpCmd is ONB-01: stand up the local stack (enclave + tunnel, gateway,
// reference x402 server), deploy and initialize the Owner's own Vault,
// register the Owner's machine, write the instance config, print a health
// summary. RunE (runUpCmd), the preflight (ONB-02), and the orchestration
// seam live in up.go (Task 5).
func newUpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "up",
		Short: "Stand up your own AgentVault instance (enclave, gateway, Vault, machine registration).",
		RunE:  runUpCmd,
	}
	cmd.Flags().Bool("check", false, "preflight only: report readiness and start nothing (ONB-02)")
	cmd.Flags().Bool("reuse", false, "request Phase-A reuse from validated config/extension.env; missing/invalid state warns and performs a fresh deployment (spends testnet gas; reused=false); always runs Phase B")
	cmd.Flags().String("mcp-client", "claude", "supported MCP client required by the README path: claude, codex, or cursor")
	return cmd
}

// newFundCmd is ONB-03: deposit testnet USDT0 into the Owner's Vault.
// <amount> is human USDT0 by default. Existing scripts can opt into the old
// atomic-unit convention explicitly with --atomic; a bare legacy 1000000 is
// rejected rather than silently changing meaning.
func newFundCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fund <amount>",
		Short: "Deposit human USDT0 into your Vault (for example, fund 1.00).",
		Long: "Deposit a human USDT0 amount with at most 6 decimal places.\n\n" +
			"Migration: fund now interprets its positional amount as human USDT0. Existing\n" +
			"scripts that pass atomic units must add --atomic (for example, --atomic 1000000).",
		Args: cobra.ExactArgs(1),
		RunE: runFundCmd,
	}
	cmd.Flags().Bool("atomic", false, "interpret amount as legacy atomic USDT0 units (explicit compatibility mode)")
	return cmd
}

// newPolicyCmd is the 'policy' command group; 'policy set' is ONB-04.
// RunE (runPolicySetCmd) and the composition/submission logic live in
// owner.go (Task 1).
func newPolicyCmd() *cobra.Command {
	policyCmd := &cobra.Command{
		Use:   "policy",
		Short: "Manage your Vault's private four-rule policy.",
	}
	set := &cobra.Command{
		Use:   "set",
		Short: "Set the private policy (max per payment, budget window, rate limit, vendor allowlist).",
		RunE:  runPolicySetCmd,
	}
	set.Flags().String("max", "", "max USD allowed per single payment, e.g. 0.15 (required)")
	set.Flags().String("budget", "", "budget window USD amount, e.g. 0.40 (required)")
	set.Flags().Int64("seconds", 3600, "shared budget-window / rate-limit window length, in seconds")
	set.Flags().Int64("rate", 0, "max payments allowed per window (required)")
	set.Flags().StringArray("vendor", nil, "allowlisted vendor payTo address, 0x… (repeatable; at least one required)")
	set.Flags().String("credential-digest", "", "the digest printed by 'agentvault credential mint' (required)")
	policyCmd.AddCommand(set)
	return policyCmd
}

// newCredentialCmd is the 'credential' command group; 'credential mint' is
// ONB-05. RunE (runCredentialMintCmd) and mintCredential live in owner.go
// (Task 1).
func newCredentialCmd() *cobra.Command {
	credential := &cobra.Command{
		Use:   "credential",
		Short: "Manage the bearer Credential your agent uses to request payments.",
	}
	credential.AddCommand(&cobra.Command{
		Use:   "mint",
		Short: "Mint a fresh Credential and its policy digest (shown exactly once).",
		RunE:  runCredentialMintCmd,
	})
	return credential
}

// newMCPConfigCmd is ONB-06: print a ready-to-paste MCP registration for a
// target client (Claude Code / Codex / Cursor), populated with the
// instance's endpoints/addresses and the Credential env — and no other
// secret. RunE (runMCPConfigCmd) and the per-client renderers live in
// mcpconfig.go (Task 2).
func newMCPConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp-config",
		Short: "Print a ready-to-paste MCP registration for Claude Code, Codex, or Cursor.",
		RunE:  runMCPConfigCmd,
	}
	cmd.Flags().String("client", "claude", "target MCP client: claude, codex, or cursor")
	cmd.Flags().String("credential", "", "print this exact Credential value instead of a placeholder (optional — normally left for you to set as AGENTVAULT_CREDENTIAL yourself)")
	return cmd
}

// newStatusCmd is ONB-09: report instance health and chain state (stack
// reachability, Vault balance, policyEpoch, activeMachine, paused). RunE
// (runStatusCmd) and its healthReader seam live in health.go (Task 3).
func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Report instance health and chain state.",
		RunE:  runStatusCmd,
	}
}

// newDoctorCmd is ONB-10: detect and name common failure modes (enclave/
// proxy unreachable, epoch drift, unfunded Vault, incomplete config), each
// with the command to fix it. RunE (runDoctorCmd) and the four checks live
// in health.go (Task 3).
func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose common failure modes and print the fix for each.",
		RunE:  runDoctorCmd,
	}
}

// newPauseCmd is (a third of) ONB-11: the chain-only Owner pause control,
// working with the enclave and gateway offline. RunE (runPauseCmd) and the
// vaultController seam live in control.go (Task 4).
func newPauseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "pause",
		Short: "Pause your Vault (chain-only Owner control; works with the enclave/gateway offline).",
		RunE:  runPauseCmd,
	}
}

// newUnpauseCmd is (another third of) ONB-11: the chain-only Owner unpause
// control, symmetric with newPauseCmd. RunE (runUnpauseCmd) lives in
// control.go (Task 4).
func newUnpauseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unpause",
		Short: "Unpause your Vault (chain-only Owner control; works with the enclave/gateway offline).",
		RunE:  runUnpauseCmd,
	}
}

// newWithdrawCmd is (the last third of) ONB-11: the chain-only Owner
// withdraw control. [amount] is atomic USDT0 units, matching 'fund'; when
// omitted, the full live Vault balance is withdrawn. RunE (runWithdrawCmd)
// and the pre-flight over-balance check live in control.go (Task 4).
func newWithdrawCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "withdraw [amount]",
		Short: "Withdraw your Vault's balance (chain-only Owner control; works with the enclave/gateway offline).",
		Args:  cobra.MaximumNArgs(1),
		RunE:  runWithdrawCmd,
	}
}

// newDemoCmd is ONB-07: run the committed branded arc (three settlements
// plus a fourth budget-window decline) against the instance and report the
// outcome. RunE (runDemoCmd) and the driver-invocation seam live in demo.go
// (Task 6).
func newDemoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "demo",
		Short: "Run the optional deterministic three-settle-plus-decline shortcut.",
		Long: "Run the optional deterministic shortcut: three settlements plus a decline against your instance.\n\n" +
			"Self-contained: each run resets and re-funds your Vault to exactly 1.00 USDT0,\n" +
			"then sets its OWN fresh demo policy (not whatever 'agentvault policy set'\n" +
			"configured) so the same three-settle-plus-decline arc reproduces every time.\n" +
			"Needs only a running instance ('agentvault up') and the gas-funded Owner private key\n" +
			"as DEPLOYMENT_PRIVATE_KEY in the private root .env (mode 0600). To try\n" +
			"YOUR OWN policy with your OWN agent instead, see 'agentvault prompts'.",
		RunE: runDemoCmd,
	}
}

// newPromptsCmd is ONB-08: print copy-paste agent task prompts, one per
// policy rule, that trip that rule without ever naming a limit, budget, or
// rule (agent-blind). RunE (runPromptsCmd) and the recipe content live in
// prompts.go (Task 6).
func newPromptsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "prompts",
		Short: "Print copy-paste agent task prompts that each trip a different policy rule.",
		Long: "Print copy-paste agent task prompts that each trip a different policy rule.\n\n" +
			"Each prompt names only a task and a URL — never a number, price, limit, budget,\n" +
			"or rule — so your OWN agent stays blind to the policy while running it. The\n" +
			"vendor-allowlist prompt needs a second reference-server instance; see\n" +
			"./scripts/agentvault-vendors.sh. See also docs/PROMPTS.md.",
		RunE: runPromptsCmd,
	}
}
