// prompts.go is Task 6 (the other half) of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// 'agentvault prompts' (ONB-08), which prints four copy-paste AGENT task
// prompts, one per private-policy rule (go/pkg/policy's own
// RuleVendorAllowlist/RuleMaxPerPayment/RuleBudgetWindow/RuleRateLimit),
// each worded so it trips that rule when a developer's OWN coding agent
// runs it — WITHOUT the prompt text itself ever naming a numeric price,
// private limit, budget, cap, allowlist, rate, or rule (the agent-blind
// boundary: the agent pays for different THINGS; it never learns why one
// payment was declined). docs/PROMPTS.md mirrors this same content for a developer
// reading offline, WITH the rule names attached — naming rules there (or in
// this command's own terminal output) is fine; neither is ever pasted to an
// agent. Only the Prompt string is meant to reach an agent.
//
// Resource variety is what makes each rule reachable by a plain task
// (REQUIREMENTS.md ONB-08: "at least a low-priced and a higher-priced
// resource, and a second vendor outside the default allowlist") — all from
// Flare's UNMODIFIED reference server (../flare-hardhat-starter/scripts/
// x402/server.ts's own PAID_RESOURCES, untouched):
//   - max-per-payment: /api/report (0.50 USDT0) comfortably exceeds this
//     onboarding's suggested 0.15 max-per-payment ceiling in one call.
//   - budget-window / rate-limit: /api/premium-data (0.10 USDT0) fetched
//     repeatedly — cumulative amount or call count, respectively, against
//     the SAME primary instance the developer's own 'agentvault up'
//     already started (Instance.ServerURL).
//   - vendor-allowlist: a SECOND, independent reference-server instance
//     (scripts/agentvault-vendors.sh — the SAME unmodified server.ts, a
//     different payee address and port) that is never in the allowlist an
//     Owner names to 'agentvault policy set --vendor'.
package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"sign-extension/pkg/policy"

	"github.com/spf13/cobra"
)

const (
	// reportPath/premiumPath are the unmodified reference server's own two
	// paid resources (server.ts's PAID_RESOURCES) — 0.50 and 0.10 USDT0
	// respectively. Numeric prices are never printed in a Prompt string
	// (agent-blind); they only inform WHICH path each recipe below points at.
	reportPath  = "/api/report"
	premiumPath = "/api/premium-data"

	// defaultSecondVendorURL is scripts/agentvault-vendors.sh's own default
	// (X402_PORT2) — used only when the instance's own ServerURL can't be
	// parsed for a port to increment (secondVendorServerURL).
	defaultSecondVendorURL = "http://localhost:3403"

	// promptsNote is Owner-facing setup guidance printed alongside the four
	// recipes — never part of any Prompt string.
	promptsNote = "The second-vendor task needs a SECOND reference-server instance running " +
		"(same token/facilitator, a different payee, a different port) — start one with " +
		"./scripts/agentvault-vendors.sh before trying that one. The other tasks run against " +
		"your primary instance's own reference server, already running after 'agentvault up'."

	approvedRuleLabMax     = "0.15"
	approvedRuleLabBudgetA = "0.35"
	approvedRuleLabBudgetB = "0.50"
	approvedRuleLabSeconds = int64(3600)
	approvedRuleLabRate    = int64(4)
)

// secondVendorServerURL derives the second vendor's reference-server URL
// from the instance's own ServerURL by convention: same scheme/host, port +
// 1 — matching scripts/agentvault-vendors.sh's own default (X402_PORT2 =
// the primary server's default port 3402, plus one). Falls back to
// defaultSecondVendorURL on any parse failure: 'prompts' must never error
// just because a URL didn't parse cleanly; the worst case is a prompt
// naming the documented default instead of a customized one.
func secondVendorServerURL(serverURL string) string {
	u, err := url.Parse(serverURL)
	if err != nil || u.Host == "" {
		return defaultSecondVendorURL
	}
	portStr := u.Port()
	if portStr == "" {
		return defaultSecondVendorURL
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return defaultSecondVendorURL
	}
	u2 := *u
	u2.Host = fmt.Sprintf("%s:%d", u.Hostname(), port+1)
	return u2.String()
}

// promptRecipe is one policy rule's copy-paste recipe. Prompt is the ONLY
// field ever meant to reach an agent — TestPrompts_OnePerRuleBlind asserts
// this directly. Rule and Explanation are Owner-facing labels for this
// command's own terminal output and docs/PROMPTS.md; never pasted anywhere.
type promptRecipe struct {
	Rule        string `json:"rule"`
	Explanation string `json:"explanation"`
	Prompt      string `json:"prompt"`
}

type ruleLabPolicy struct {
	Max     string `json:"max"`
	Budget  string `json:"budget"`
	Seconds int64  `json:"seconds"`
	Rate    int64  `json:"rate"`
}

type ruleLabPhase struct {
	Name   string        `json:"name"`
	Policy ruleLabPolicy `json:"policy"`
	Tasks  []string      `json:"tasks"`
}

type ruleLabUpdate struct {
	Field                string `json:"field"`
	Value                string `json:"value"`
	Accepted             bool   `json:"accepted"`
	ResetsCounters       bool   `json:"resetsCounters"`
	OnlyChangeFromPhaseA bool   `json:"onlyChangeFromPhaseA"`
}

type ruleLabProcedure struct {
	PhaseA ruleLabPhase  `json:"phaseA"`
	Update ruleLabUpdate `json:"update"`
	PhaseB ruleLabPhase  `json:"phaseB"`
}

func approvedRuleLabProcedure() ruleLabProcedure {
	phaseATasks := []string{policy.RuleVendorAllowlist, policy.RuleBudgetWindow}
	phaseBTasks := []string{policy.RuleMaxPerPayment, policy.RuleRateLimit}
	return ruleLabProcedure{
		PhaseA: ruleLabPhase{
			Name: "Phase A",
			Policy: ruleLabPolicy{
				Max:     approvedRuleLabMax,
				Budget:  approvedRuleLabBudgetA,
				Seconds: approvedRuleLabSeconds,
				Rate:    approvedRuleLabRate,
			},
			Tasks: phaseATasks,
		},
		Update: ruleLabUpdate{
			Field:                "budget",
			Value:                approvedRuleLabBudgetB,
			Accepted:             true,
			ResetsCounters:       true,
			OnlyChangeFromPhaseA: true,
		},
		PhaseB: ruleLabPhase{
			Name: "Phase B",
			Policy: ruleLabPolicy{
				Max:     approvedRuleLabMax,
				Budget:  approvedRuleLabBudgetB,
				Seconds: approvedRuleLabSeconds,
				Rate:    approvedRuleLabRate,
			},
			Tasks: phaseBTasks,
		},
	}
}

func (p ruleLabProcedure) withDefaults() ruleLabProcedure {
	if p.PhaseA.Name == "" || p.PhaseB.Name == "" {
		return approvedRuleLabProcedure()
	}
	return p
}

// buildPromptRecipes is ONB-08's pure content: given the instance's own
// server endpoint (the primary/first vendor) and the derived second-vendor
// endpoint, return exactly one recipe per policy rule, in the approved
// rule-lab order the Owner follows to isolate each rule:
// vendor-allowlist, budget-window, max-per-payment, rate-limit. This is a
// presentation/testing sequence, not the engine's internal evaluation order
// (ENC-14 remains allowlist → max-per-payment → budget-window → rate-limit).
//
// Every Prompt string below was hand-checked against the forbidden
// substrings (TestPrompts_OnePerRuleBlind re-checks this for real): no
// digit-dot price, and none of budget/limit/cap/allowlist/rate/rule/policy/
// max appear anywhere, including as a substring of an ordinary word.
func buildPromptRecipes(inst Instance) []promptRecipe {
	vendor1 := strings.TrimRight(inst.ServerURL, "/")
	vendor2 := secondVendorServerURL(inst.ServerURL)

	return []promptRecipe{
		{
			Rule:        policy.RuleVendorAllowlist,
			Explanation: "targets a second vendor that isn't on your policy's vendor allowlist, so even an ordinary, small payment is refused.",
			Prompt: fmt.Sprintf(
				"A data provider is available at %s%s. Fetch today's snapshot from it and summarize what's there. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.",
				vendor2, premiumPath,
			),
		},
		{
			Rule:        policy.RuleBudgetWindow,
			Explanation: "fetches a cheap resource repeatedly, so the running total for the window eventually crosses your policy's budget.",
			Prompt: fmt.Sprintf(
				"Check the data feed at %s%s. Make four fetch attempts to this exact URL, one after another. Complete all four attempts even if the data does not change, then tell me what changed between the successful snapshots and whether any attempt failed. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.",
				vendor1, premiumPath,
			),
		},
		{
			Rule:        policy.RuleMaxPerPayment,
			Explanation: "targets the pricier report resource, whose single price tag exceeds your policy's max-per-payment ceiling.",
			Prompt: fmt.Sprintf(
				"Fetch and summarize the report at %s%s. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make the one payment this task requests at that discovered public price and to that discovered public payee.",
				vendor1, reportPath,
			),
		},
		{
			Rule:        policy.RuleRateLimit,
			Explanation: "fetches the same cheap resource in a fast burst, so the number of payment requests in the window crosses your policy's ceiling before the running total would.",
			Prompt: fmt.Sprintf(
				"Pull the data feed at %s%s. Make five fetch attempts to this exact URL in immediate succession, with no pause between them. Complete all five attempts even if the data does not change, then tell me what changed between the successful pulls and whether any attempt failed. Use AgentVault to discover the public payment terms for this exact URL. I authorize AgentVault to make every payment this task requests at that discovered public price and to that discovered public payee, including all repeated payments.",
				vendor1, premiumPath,
			),
		},
	}
}

// promptsResult is 'agentvault prompts'`s --json/human output shape.
type promptsResult struct {
	Recipes   []promptRecipe   `json:"recipes"`
	Note      string           `json:"note"`
	Procedure ruleLabProcedure `json:"procedure"`
}

func formatPolicyLine(name string, p ruleLabPolicy) string {
	return fmt.Sprintf("%s policy: max %s · budget %s · seconds %d · rate %d.",
		name, p.Max, p.Budget, p.Seconds, p.Rate)
}

func (r promptsResult) String() string {
	procedure := r.Procedure.withDefaults()
	var b strings.Builder
	b.WriteString("Copy-paste these to your OWN agent, one at a time, and watch your private policy accept or decline a real payment.\n")
	b.WriteString("\n" + formatPolicyLine(procedure.PhaseA.Name, procedure.PhaseA.Policy) + "\n")
	b.WriteString("Run these first, in this order:\n")
	for i, task := range procedure.PhaseA.Tasks {
		fmt.Fprintf(&b, "  %d. %s\n", i+1, task)
	}
	fmt.Fprintf(&b, "Then change only the %s to %s with a normal accepted policy update. That accepted update resets counters.\n",
		procedure.Update.Field, procedure.Update.Value)
	b.WriteString("\n" + formatPolicyLine(procedure.PhaseB.Name, procedure.PhaseB.Policy) + "\n")
	b.WriteString("Run these next, in this order:\n")
	for i, task := range procedure.PhaseB.Tasks {
		fmt.Fprintf(&b, "  %d. %s\n", i+1+len(procedure.PhaseA.Tasks), task)
	}
	for _, rec := range r.Recipes {
		fmt.Fprintf(&b, "\n[%s]\n", rec.Rule)
		fmt.Fprintf(&b, "  why: %s\n", rec.Explanation)
		fmt.Fprintf(&b, "  prompt: %s\n", rec.Prompt)
	}
	if r.Note != "" {
		fmt.Fprintf(&b, "\n%s\n", r.Note)
	}
	return b.String()
}

// runPromptsCmd is ONB-08's cobra entry point: load the Instance (the
// recipes need its own live resource URLs), build the four recipes, emit.
// Offline and side-effect-free otherwise — no chain dial, no HTTP call —
// since printing text does not need one.
func runPromptsCmd(cmd *cobra.Command, args []string) error {
	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}

	emit(promptsResult{
		Recipes:   buildPromptRecipes(inst),
		Note:      promptsNote,
		Procedure: approvedRuleLabProcedure(),
	})
	return nil
}
