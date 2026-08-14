package main

import (
	"bytes"
	"encoding/json"
	"math/big"
	"reflect"
	"strings"
	"testing"
	"time"

	"sign-extension/pkg/policy"

	"github.com/ethereum/go-ethereum/common"
)

// promptsTestInstance mirrors config_test.go's testInstance() but pins a
// distinctive, PARSEABLE ServerURL ("http://host:port") so
// secondVendorServerURL's port+1 derivation is exercised the same way
// 'agentvault prompts' will really see it, rather than accidentally only
// ever testing the fallback path.
func promptsTestInstance() Instance {
	inst := testInstance()
	inst.ServerURL = "http://localhost:3402"
	return inst
}

// --- TestPrompts_OnePerRuleBlind (the brief's named test) -------------------

// TestPrompts_OnePerRuleBlind is the brief's named test (ONB-08):
// buildPromptRecipes returns exactly one recipe per policy rule, and every
// recipe's Prompt string — the ONLY text meant to ever reach an agent —
// contains NONE of the forbidden substrings that would leak a number,
// price, limit, budget, cap, allowlist, rate, rule, or policy name. It also
// proves each prompt targets the resource/vendor that trips ITS rule, so
// the "blind" prompts are not just vague filler that happens to pass the
// substring check.
func TestPrompts_OnePerRuleBlind(t *testing.T) {
	inst := promptsTestInstance()
	recipes := buildPromptRecipes(inst)

	if len(recipes) != 4 {
		t.Fatalf("buildPromptRecipes returned %d recipes, want exactly 4 (one per policy rule)", len(recipes))
	}

	wantRules := map[string]bool{
		policy.RuleVendorAllowlist: false,
		policy.RuleMaxPerPayment:   false,
		policy.RuleBudgetWindow:    false,
		policy.RuleRateLimit:       false,
	}

	// The brief's own forbidden-substring list, verbatim (case-insensitive).
	forbidden := []string{"0.", "budget", "limit", "cap", "allowlist", "rate", "rule", "policy", "max"}

	for _, rec := range recipes {
		if _, known := wantRules[rec.Rule]; !known {
			t.Errorf("recipe has unknown Rule %q, want one of the four policy.Rule* IDs", rec.Rule)
			continue
		}
		if wantRules[rec.Rule] {
			t.Errorf("rule %q appears more than once — want exactly one recipe per rule", rec.Rule)
		}
		wantRules[rec.Rule] = true

		if rec.Prompt == "" {
			t.Errorf("rule %q has an empty Prompt", rec.Rule)
		}
		if rec.Explanation == "" {
			t.Errorf("rule %q has an empty Explanation", rec.Rule)
		}

		lower := strings.ToLower(rec.Prompt)
		for _, f := range forbidden {
			if strings.Contains(lower, f) {
				t.Errorf("rule %q Prompt contains forbidden substring %q (must stay agent-blind):\n%s", rec.Rule, f, rec.Prompt)
			}
		}
	}

	for rule, seen := range wantRules {
		if !seen {
			t.Errorf("no recipe found for rule %q", rule)
		}
	}

	// Assert each prompt targets the resource/vendor that trips its rule.
	byRule := map[string]promptRecipe{}
	for _, rec := range recipes {
		byRule[rec.Rule] = rec
	}

	vendor1 := inst.ServerURL
	vendor2 := secondVendorServerURL(inst.ServerURL)
	if vendor2 == vendor1 {
		t.Fatalf("secondVendorServerURL(%q) = %q, want a DIFFERENT vendor endpoint", vendor1, vendor2)
	}

	if got := byRule[policy.RuleMaxPerPayment].Prompt; !strings.Contains(got, vendor1) || !strings.Contains(got, reportPath) {
		t.Errorf("max-per-payment prompt = %q, want it to target the expensive resource %s%s", got, vendor1, reportPath)
	}
	if got := byRule[policy.RuleBudgetWindow].Prompt; !strings.Contains(got, vendor1) || !strings.Contains(got, premiumPath) {
		t.Errorf("budget-window prompt = %q, want it to target the repeatable resource %s%s", got, vendor1, premiumPath)
	}
	if got := byRule[policy.RuleRateLimit].Prompt; !strings.Contains(got, vendor1) || !strings.Contains(got, premiumPath) {
		t.Errorf("rate-limit prompt = %q, want it to target the repeatable resource %s%s", got, vendor1, premiumPath)
	}
	if got := byRule[policy.RuleVendorAllowlist].Prompt; !strings.Contains(got, vendor2) {
		t.Errorf("vendor-allowlist prompt = %q, want it to target the second vendor %s", got, vendor2)
	}
	if got := byRule[policy.RuleVendorAllowlist].Prompt; strings.Contains(got, vendor1) {
		t.Errorf("vendor-allowlist prompt = %q, must NOT also mention the first (allowlisted) vendor %s", got, vendor1)
	}
	if got := byRule[policy.RuleVendorAllowlist].Prompt; !strings.HasPrefix(got, "A data provider is available at ") || strings.Contains(strings.ToLower(got), "second data") {
		t.Errorf("vendor-allowlist prompt is not self-contained and order-neutral: %q", got)
	}

	// budget-window and rate-limit must read as genuinely different tasks
	// (different cadence wording) even though they target the same
	// resource — otherwise a developer pasting either "prompt" would just
	// be running the identical task twice.
	if byRule[policy.RuleBudgetWindow].Prompt == byRule[policy.RuleRateLimit].Prompt {
		t.Error("budget-window and rate-limit prompts are identical, want distinct task wording")
	}
	if got := strings.ToLower(byRule[policy.RuleBudgetWindow].Prompt); !strings.Contains(got, "four fetch attempts") || !strings.Contains(got, "complete all four attempts") {
		t.Errorf("budget-window prompt does not require all four attempts: %q", byRule[policy.RuleBudgetWindow].Prompt)
	}
	if got := strings.ToLower(byRule[policy.RuleRateLimit].Prompt); !strings.Contains(got, "five fetch attempts") || !strings.Contains(got, "complete all five attempts") {
		t.Errorf("rate-limit prompt does not require all five attempts: %q", byRule[policy.RuleRateLimit].Prompt)
	}
}

func TestPrompts_ExplicitlyAuthorizeDiscoveredPublicPayments(t *testing.T) {
	recipes := buildPromptRecipes(promptsTestInstance())
	for _, rec := range recipes {
		lower := strings.ToLower(rec.Prompt)
		for _, want := range []string{
			"discover the public payment terms for this exact url",
			"i authorize agentvault to make",
			"discovered public price",
			"discovered public payee",
		} {
			if !strings.Contains(lower, want) {
				t.Errorf("rule %q Prompt does not explicitly authorize the public payment term %q:\n%s", rec.Rule, want, rec.Prompt)
			}
		}

		switch rec.Rule {
		case policy.RuleBudgetWindow, policy.RuleRateLimit:
			for _, want := range []string{"every payment this task requests", "including all repeated payments"} {
				if !strings.Contains(lower, want) {
					t.Errorf("repeated-payment rule %q Prompt omits %q:\n%s", rec.Rule, want, rec.Prompt)
				}
			}
		case policy.RuleVendorAllowlist, policy.RuleMaxPerPayment:
			if !strings.Contains(lower, "the one payment this task requests") {
				t.Errorf("single-payment rule %q Prompt does not authorize exactly one task payment:\n%s", rec.Rule, rec.Prompt)
			}
		default:
			t.Fatalf("unexpected recipe rule %q", rec.Rule)
		}

		for _, forbidden := range []string{
			"credential", "reply key", "private key", "authorization", "owner", "reason code", "failedrules",
		} {
			if strings.Contains(lower, forbidden) {
				t.Errorf("rule %q Prompt leaks forbidden private/Owner detail %q:\n%s", rec.Rule, forbidden, rec.Prompt)
			}
		}
	}
}

// TestPrompts_NoTwoPromptsIdentical is a stronger, general form of the
// budget-vs-rate check above: no two of the four prompts should ever
// collide, full stop.
func TestPrompts_NoTwoPromptsIdentical(t *testing.T) {
	recipes := buildPromptRecipes(promptsTestInstance())
	seen := map[string]string{}
	for _, rec := range recipes {
		if prevRule, dup := seen[rec.Prompt]; dup {
			t.Errorf("rules %q and %q share an identical Prompt: %q", prevRule, rec.Rule, rec.Prompt)
		}
		seen[rec.Prompt] = rec.Rule
	}
}

func TestREADMEContainsEveryDefaultRuleLabPrompt(t *testing.T) {
	readme := readRepoDocument(t, "../../../../README.md")
	for _, recipe := range buildPromptRecipes(promptsTestInstance()) {
		if !strings.Contains(readme, recipe.Prompt) {
			t.Errorf("README missing exact %s prompt:\n%s", recipe.Rule, recipe.Prompt)
		}
	}
}

type promptsJSONPolicy struct {
	Max     string `json:"max"`
	Budget  string `json:"budget"`
	Seconds int64  `json:"seconds"`
	Rate    int64  `json:"rate"`
}

type promptsJSONPhase struct {
	Name   string            `json:"name"`
	Policy promptsJSONPolicy `json:"policy"`
	Tasks  []string          `json:"tasks"`
}

type promptsJSONUpdate struct {
	Field                string `json:"field"`
	Value                string `json:"value"`
	Accepted             bool   `json:"accepted"`
	ResetsCounters       bool   `json:"resetsCounters"`
	OnlyChangeFromPhaseA bool   `json:"onlyChangeFromPhaseA"`
}

type promptsJSONProcedure struct {
	PhaseA promptsJSONPhase  `json:"phaseA"`
	Update promptsJSONUpdate `json:"update"`
	PhaseB promptsJSONPhase  `json:"phaseB"`
}

type promptsJSONResult struct {
	Recipes   []promptRecipe       `json:"recipes"`
	Note      string               `json:"note"`
	Procedure promptsJSONProcedure `json:"procedure"`
}

// TestRunPromptsCmd_JSONIncludesStructuredApprovedProcedure drives the real
// Cobra command end to end and proves --json emits the approved rule-lab
// procedure as structured data, not only as human-only prose.
func TestRunPromptsCmd_JSONIncludesStructuredApprovedProcedure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	inst := promptsTestInstance()
	if err := inst.Save(defaultInstancePath()); err != nil {
		t.Fatalf("Save instance: %v", err)
	}

	old := jsonOutput
	t.Cleanup(func() { jsonOutput = old })

	root := newRootCmd()
	root.SetArgs([]string{"prompts", "--json"})
	var errBuf bytes.Buffer
	root.SetOut(&errBuf)
	root.SetErr(&errBuf)

	out := captureStdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Fatalf("agentvault prompts --json: %v", err)
		}
	})

	var got promptsJSONResult
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n--- stdout ---\n%s", err, out)
	}

	if got.Procedure.PhaseA.Name != "Phase A" {
		t.Fatalf("procedure.phaseA.name = %q, want %q", got.Procedure.PhaseA.Name, "Phase A")
	}
	if got.Procedure.PhaseA.Policy != (promptsJSONPolicy{Max: "0.15", Budget: "0.35", Seconds: 3600, Rate: 4}) {
		t.Fatalf("phase A policy = %+v, want max=0.15 budget=0.35 seconds=3600 rate=4", got.Procedure.PhaseA.Policy)
	}
	if !reflect.DeepEqual(got.Procedure.PhaseA.Tasks, []string{policy.RuleVendorAllowlist, policy.RuleBudgetWindow}) {
		t.Fatalf("phase A tasks = %v, want [vendor-allowlist budget-window]", got.Procedure.PhaseA.Tasks)
	}

	if got.Procedure.Update.Field != "budget" || got.Procedure.Update.Value != "0.50" {
		t.Fatalf("update = %+v, want only budget -> 0.50", got.Procedure.Update)
	}
	if !got.Procedure.Update.Accepted || !got.Procedure.Update.ResetsCounters || !got.Procedure.Update.OnlyChangeFromPhaseA {
		t.Fatalf("update semantics = %+v, want accepted=true resetsCounters=true onlyChangeFromPhaseA=true", got.Procedure.Update)
	}

	if got.Procedure.PhaseB.Name != "Phase B" {
		t.Fatalf("procedure.phaseB.name = %q, want %q", got.Procedure.PhaseB.Name, "Phase B")
	}
	if got.Procedure.PhaseB.Policy != (promptsJSONPolicy{Max: "0.15", Budget: "0.50", Seconds: 3600, Rate: 4}) {
		t.Fatalf("phase B policy = %+v, want max=0.15 budget=0.50 seconds=3600 rate=4", got.Procedure.PhaseB.Policy)
	}
	if !reflect.DeepEqual(got.Procedure.PhaseB.Tasks, []string{policy.RuleMaxPerPayment, policy.RuleRateLimit}) {
		t.Fatalf("phase B tasks = %v, want [max-per-payment rate-limit]", got.Procedure.PhaseB.Tasks)
	}

	for _, rec := range got.Recipes {
		lower := strings.ToLower(rec.Prompt)
		for _, forbidden := range []string{"0.", "budget", "limit", "cap", "allowlist", "rate", "rule", "policy", "max"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("JSON prompt for rule %q contains forbidden substring %q: %s", rec.Rule, forbidden, rec.Prompt)
			}
		}
	}
	// ONB-12 (amended 2026-08-14): the disclosure no longer repeats on every
	// command's runtime output — only 'agentvault up', --help, and the
	// README lead with it.
	if got := strings.Count(errBuf.String(), simulatedBanner); got != 0 {
		t.Fatalf("normal command banner count on stderr = %d, want exactly 0 (relocated to up/--help/README); stderr=%q", got, errBuf.String())
	}
}

// TestBuildPromptRecipes_ApprovedTwoPhaseOrder proves the actual recipe slice
// order matches the approved rule-lab sequence, not just the Owner-facing
// preamble text.
func TestBuildPromptRecipes_ApprovedTwoPhaseOrder(t *testing.T) {
	recipes := buildPromptRecipes(promptsTestInstance())
	got := make([]string, 0, len(recipes))
	for _, rec := range recipes {
		got = append(got, rec.Rule)
	}
	want := []string{
		policy.RuleVendorAllowlist,
		policy.RuleBudgetWindow,
		policy.RuleMaxPerPayment,
		policy.RuleRateLimit,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildPromptRecipes rule order = %v, want %v", got, want)
	}
}

// --- secondVendorServerURL ---------------------------------------------

// TestSecondVendorServerURL_PortPlusOne proves the port-increment
// convention scripts/agentvault-vendors.sh documents (its own X402_PORT2
// defaults to the primary server's port + 1).
func TestSecondVendorServerURL_PortPlusOne(t *testing.T) {
	got := secondVendorServerURL("http://localhost:3402")
	want := "http://localhost:3403"
	if got != want {
		t.Errorf("secondVendorServerURL(3402) = %q, want %q", got, want)
	}
}

// TestSecondVendorServerURL_FallsBackOnUnparseable proves a malformed or
// empty ServerURL falls back to the documented default rather than
// erroring — 'prompts' must never fail just because a URL couldn't be
// parsed; the worst case is a prompt naming the documented default instead
// of a customized one.
func TestSecondVendorServerURL_FallsBackOnUnparseable(t *testing.T) {
	for _, bad := range []string{"", "not a url", "http://", "http://localhost"} {
		if got := secondVendorServerURL(bad); got != defaultSecondVendorURL {
			t.Errorf("secondVendorServerURL(%q) = %q, want the documented default %q", bad, got, defaultSecondVendorURL)
		}
	}
}

// --- CLI output: rules ARE allowed to be named here (Owner-facing) ---------

// TestPromptsResult_HumanOutput_NamesRules proves the CLI's OWN
// (Owner-facing) output is allowed to, and does, name each rule — the
// agent-blind boundary is specifically about the Prompt field pasted to an
// agent, never about this command's own terminal output (docs/PROMPTS.md
// mirrors the same distinction: rule names in the doc/CLI framing, never
// inside the copy-paste prompt text itself).
func TestPromptsResult_HumanOutput_NamesRules(t *testing.T) {
	result := promptsResult{Recipes: buildPromptRecipes(promptsTestInstance()), Note: "a note"}
	out := result.String()
	for _, rule := range []string{
		policy.RuleVendorAllowlist, policy.RuleMaxPerPayment,
		policy.RuleBudgetWindow, policy.RuleRateLimit,
	} {
		if !strings.Contains(out, rule) {
			t.Errorf("prompts human output does not name rule %q:\n%s", rule, out)
		}
	}
	if !strings.Contains(out, "a note") {
		t.Errorf("prompts human output does not include the Note:\n%s", out)
	}
}

// TestPromptsResult_HumanOutput_ShowsApprovedTwoPhaseRuleLab proves the
// Owner-facing CLI framing now shows the approved two-phase sequence
// explicitly: both policy configurations, the single accepted update, and
// the exact task order the Owner should paste to the agent.
func TestPromptsResult_HumanOutput_ShowsApprovedTwoPhaseRuleLab(t *testing.T) {
	out := (promptsResult{Recipes: buildPromptRecipes(promptsTestInstance()), Note: promptsNote}).String()
	for _, want := range []string{
		"Phase A policy",
		"max 0.15",
		"budget 0.35",
		"seconds 3600",
		"rate 4",
		"vendor-allowlist",
		"budget-window",
		"change only the budget to 0.50",
		"Phase B policy",
		"budget 0.50",
		"max-per-payment",
		"rate-limit",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("prompts human output missing approved rule-lab detail %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "depends on your own agent's pacing") {
		t.Errorf("prompts human output still claims pacing decides budget-vs-rate order:\n%s", out)
	}

	phaseA := strings.Index(out, "Phase A policy")
	vendor := strings.Index(out, "vendor-allowlist")
	budget := strings.Index(out, "budget-window")
	update := strings.Index(out, "change only the budget to 0.50")
	phaseB := strings.Index(out, "Phase B policy")
	maxPay := strings.Index(out, "max-per-payment")
	rate := strings.Index(out, "rate-limit")
	if !(phaseA < vendor && vendor < budget && budget < update && update < phaseB && phaseB < maxPay && maxPay < rate) {
		t.Errorf("prompts human output order is wrong: phaseA=%d vendor=%d budget=%d update=%d phaseB=%d max=%d rate=%d\n%s",
			phaseA, vendor, budget, update, phaseB, maxPay, rate, out)
	}
}

// TestPromptsResult_HumanOutput_RecipeBlocksFollowApprovedOrder proves the
// rendered rule blocks themselves follow the approved two-phase sequence after
// the phase instructions, rather than merely mentioning the rule names there.
func TestPromptsResult_HumanOutput_RecipeBlocksFollowApprovedOrder(t *testing.T) {
	out := (promptsResult{Recipes: buildPromptRecipes(promptsTestInstance()), Note: promptsNote}).String()
	start := strings.Index(out, "  4. rate-limit\n")
	if start < 0 {
		t.Fatalf("prompts human output missing phase-instruction terminus:\n%s", out)
	}
	blocks := out[start:]
	vendor := strings.Index(blocks, "\n[vendor-allowlist]\n")
	budget := strings.Index(blocks, "\n[budget-window]\n")
	maxPay := strings.Index(blocks, "\n[max-per-payment]\n")
	rate := strings.Index(blocks, "\n[rate-limit]\n")
	if !(vendor >= 0 && budget >= 0 && maxPay >= 0 && rate >= 0) {
		t.Fatalf("missing rule block in prompts output: vendor=%d budget=%d max=%d rate=%d\n%s", vendor, budget, maxPay, rate, out)
	}
	if !(vendor < budget && budget < maxPay && maxPay < rate) {
		t.Fatalf("recipe block order = vendor:%d budget:%d max:%d rate:%d, want vendor < budget < max < rate\n%s",
			vendor, budget, maxPay, rate, out)
	}
}

// TestREADMEPolicySingleEpochCannotDemonstrateEachRuleIndependently is the
// deterministic contradiction between README steps 7/9 and ONB-08. It drives
// the real policy engine with the documented values and proves that budget
// dominance makes max-only and rate-only refusals unreachable in one epoch.
func TestREADMEPolicySingleEpochCannotDemonstrateEachRuleIndependently(t *testing.T) {
	allowedVendor := common.HexToAddress("0x2222222222222222222222222222222222222222")
	otherVendor := common.HexToAddress("0x3333333333333333333333333333333333333333")
	mustUSD := func(amount string) *big.Int {
		t.Helper()
		value, err := policy.ParseUSDAmount(amount)
		if err != nil {
			t.Fatalf("ParseUSDAmount(%q): %v", amount, err)
		}
		return value
	}
	p := policy.Policy{
		MaxPerPayment:   mustUSD("0.15"),
		BudgetAmount:    mustUSD("0.35"),
		BudgetSeconds:   3600,
		VendorAllowlist: []common.Address{allowedVendor},
		RateMaxPayments: 4,
		RateSeconds:     3600,
	}
	now := time.Unix(1_000_000, 0)
	counters := policy.NewCounters()
	evaluate := func(activePolicy policy.Policy, activeCounters *policy.Counters, vendor common.Address, amount string) policy.Decision {
		usd := mustUSD(amount)
		decision := activePolicy.Evaluate(policy.PaymentEval{PayTo: vendor, USD1e8: usd}, activeCounters, now)
		if decision.Allowed {
			activeCounters.RecordIssuance(usd, now)
		}
		return decision
	}
	assertRules := func(label string, decision policy.Decision, want ...string) {
		t.Helper()
		if decision.Allowed || !reflect.DeepEqual(decision.FailedRuleIDs, want) {
			t.Errorf("%s refusal = allowed:%v rules:%v, want %v", label, decision.Allowed, decision.FailedRuleIDs, want)
		}
	}

	// A low-priced request to the other vendor is independently reachable,
	// proving the fixture and fixed-order engine are actually being exercised.
	assertRules("second vendor", evaluate(p, counters, otherVendor, "0.10"), policy.RuleVendorAllowlist)

	// The README's higher-priced resource cannot isolate max-per-payment:
	// 0.50 is over both the 0.15 max and the 0.35 aggregate budget.
	assertRules("higher-priced report", evaluate(p, counters, allowedVendor, "0.50"),
		policy.RuleMaxPerPayment, policy.RuleBudgetWindow)

	for attempt := 1; attempt <= 3; attempt++ {
		if decision := evaluate(p, counters, allowedVendor, "0.10"); !decision.Allowed {
			t.Fatalf("low-priced payment %d = %v, want allowed", attempt, decision.FailedRuleIDs)
		}
	}
	if got := counters.WindowSum(3600, now); got.Cmp(mustUSD("0.30")) != 0 {
		t.Fatalf("window sum after three issuances = %s, want 0.30", policy.USD1e8ToString(got))
	}
	if got := counters.WindowCount(3600, now); got != 3 {
		t.Fatalf("window count after three issuances = %d, want 3", got)
	}

	// The fourth reaches 0.40 attempted, so only budget fails. Because failed
	// attempts are not issuances, repeating the task cannot advance count 3 to
	// the rate boundary: every later refusal remains budget-only.
	assertRules("fourth low-priced payment", evaluate(p, counters, allowedVendor, "0.10"), policy.RuleBudgetWindow)
	for attempt := 5; attempt <= 8; attempt++ {
		assertRules("later low-priced payment", evaluate(p, counters, allowedVendor, "0.10"), policy.RuleBudgetWindow)
		if got := counters.WindowCount(3600, now); got != 3 {
			t.Fatalf("window count after refused attempt %d = %d, want 3", attempt, got)
		}
	}

	// Non-vacuity control: the same engine and rate=4 do produce a rate-only
	// fifth refusal when a non-dominating budget permits reaching that count.
	control := p
	control.BudgetAmount = mustUSD("1.00")
	controlCounters := policy.NewCounters()
	for attempt := 1; attempt <= 4; attempt++ {
		if decision := evaluate(control, controlCounters, allowedVendor, "0.10"); !decision.Allowed {
			t.Fatalf("control payment %d = %v, want allowed", attempt, decision.FailedRuleIDs)
		}
	}
	assertRules("control fifth payment", evaluate(control, controlCounters, allowedVendor, "0.10"), policy.RuleRateLimit)
}

// TestApprovedRuleLabTwoPhaseSequence is the permanent evaluator proof for
// the approved Checkpoint 2 correction. It drives the real policy engine
// through the exact Owner-visible sequence and proves each isolated refusal,
// the accepted-update counter reset, and the exact 0.70 total accepted spend.
func TestApprovedRuleLabTwoPhaseSequence(t *testing.T) {
	allowedVendor := common.HexToAddress("0x2222222222222222222222222222222222222222")
	otherVendor := common.HexToAddress("0x3333333333333333333333333333333333333333")
	mustUSD := func(amount string) *big.Int {
		t.Helper()
		value, err := policy.ParseUSDAmount(amount)
		if err != nil {
			t.Fatalf("ParseUSDAmount(%q): %v", amount, err)
		}
		return value
	}
	newPolicy := func(budget string) policy.Policy {
		return policy.Policy{
			MaxPerPayment:   mustUSD("0.15"),
			BudgetAmount:    mustUSD(budget),
			BudgetSeconds:   3600,
			VendorAllowlist: []common.Address{allowedVendor},
			RateMaxPayments: 4,
			RateSeconds:     3600,
		}
	}
	now := time.Unix(1_000_000, 0)
	var acceptedTotal = new(big.Int)
	evaluate := func(activePolicy policy.Policy, activeCounters *policy.Counters, vendor common.Address, amount string) policy.Decision {
		usd := mustUSD(amount)
		decision := activePolicy.Evaluate(policy.PaymentEval{PayTo: vendor, USD1e8: usd}, activeCounters, now)
		if decision.Allowed {
			activeCounters.RecordIssuance(usd, now)
			acceptedTotal.Add(acceptedTotal, usd)
		}
		return decision
	}
	assertRules := func(label string, decision policy.Decision, want ...string) {
		t.Helper()
		if decision.Allowed || !reflect.DeepEqual(decision.FailedRuleIDs, want) {
			t.Fatalf("%s refusal = allowed:%v rules:%v, want %v", label, decision.Allowed, decision.FailedRuleIDs, want)
		}
	}

	phaseA := newPolicy("0.35")
	counters := policy.NewCounters()

	assertRules("phase A vendor-allowlist", evaluate(phaseA, counters, otherVendor, "0.10"), policy.RuleVendorAllowlist)
	if got := counters.WindowCount(3600, now); got != 0 {
		t.Fatalf("phase A vendor refusal advanced count to %d, want 0", got)
	}
	if got := counters.WindowSum(3600, now); got.Sign() != 0 {
		t.Fatalf("phase A vendor refusal advanced sum to %s, want 0", policy.USD1e8ToString(got))
	}

	for attempt := 1; attempt <= 3; attempt++ {
		if decision := evaluate(phaseA, counters, allowedVendor, "0.10"); !decision.Allowed {
			t.Fatalf("phase A low-priced payment %d = %v, want allowed", attempt, decision.FailedRuleIDs)
		}
	}
	assertRules("phase A budget-window", evaluate(phaseA, counters, allowedVendor, "0.10"), policy.RuleBudgetWindow)
	if got := counters.WindowCount(3600, now); got != 3 {
		t.Fatalf("phase A budget refusal advanced count to %d, want 3", got)
	}
	if got := counters.WindowSum(3600, now); got.Cmp(mustUSD("0.30")) != 0 {
		t.Fatalf("phase A budget refusal advanced sum to %s, want 0.30", policy.USD1e8ToString(got))
	}

	phaseB := newPolicy("0.50")
	counters = policy.NewCounters() // accepted setPolicy update resets counters for the new epoch
	if got := counters.WindowCount(3600, now); got != 0 {
		t.Fatalf("phase B fresh counters count = %d, want 0", got)
	}
	if got := counters.WindowSum(3600, now); got.Sign() != 0 {
		t.Fatalf("phase B fresh counters sum = %s, want 0", policy.USD1e8ToString(got))
	}

	assertRules("phase B max-per-payment", evaluate(phaseB, counters, allowedVendor, "0.50"), policy.RuleMaxPerPayment)
	if got := counters.WindowCount(3600, now); got != 0 {
		t.Fatalf("phase B max refusal advanced count to %d, want 0", got)
	}
	if got := counters.WindowSum(3600, now); got.Sign() != 0 {
		t.Fatalf("phase B max refusal advanced sum to %s, want 0", policy.USD1e8ToString(got))
	}

	for attempt := 1; attempt <= 4; attempt++ {
		if decision := evaluate(phaseB, counters, allowedVendor, "0.10"); !decision.Allowed {
			t.Fatalf("phase B low-priced payment %d = %v, want allowed", attempt, decision.FailedRuleIDs)
		}
	}
	assertRules("phase B rate-limit", evaluate(phaseB, counters, allowedVendor, "0.10"), policy.RuleRateLimit)
	if got := counters.WindowCount(3600, now); got != 4 {
		t.Fatalf("phase B rate refusal advanced count to %d, want 4", got)
	}
	if got := counters.WindowSum(3600, now); got.Cmp(mustUSD("0.40")) != 0 {
		t.Fatalf("phase B rate refusal advanced sum to %s, want 0.40", policy.USD1e8ToString(got))
	}
	if got := acceptedTotal; got.Cmp(mustUSD("0.70")) != 0 {
		t.Fatalf("accepted total = %s, want 0.70", policy.USD1e8ToString(got))
	}
}
