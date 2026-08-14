package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func extractBashBlocks(text string) []string {
	var (
		blocks []string
		block  []string
		inBash bool
	)
	for _, line := range strings.Split(text, "\n") {
		switch {
		case !inBash && strings.TrimSpace(line) == "```bash":
			inBash = true
			block = nil
		case inBash && strings.TrimSpace(line) == "```":
			blocks = append(blocks, strings.Join(block, "\n"))
			inBash = false
		case inBash:
			block = append(block, line)
		}
	}
	return blocks
}

func TestREADME_BashBlocksHaveValidSyntax(t *testing.T) {
	data, err := os.ReadFile("../../../../README.md")
	if err != nil {
		t.Fatal(err)
	}

	var (
		block     []string
		blockLine int
		blocks    int
		inBash    bool
	)
	for i, line := range strings.Split(string(data), "\n") {
		switch {
		case !inBash && strings.TrimSpace(line) == "```bash":
			inBash = true
			blockLine = i + 2
			block = nil
		case inBash && strings.TrimSpace(line) == "```":
			blocks++
			script := strings.Join(block, "\n") + "\n"
			cmd := exec.Command("bash", "-n")
			cmd.Stdin = strings.NewReader(script)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Errorf("README bash block starting at line %d fails bash -n: %v\n%sblock:\n%s", blockLine, err, output, script)
			}
			inBash = false
		case inBash:
			block = append(block, line)
		}
	}
	if inBash {
		t.Fatal("README has an unclosed fenced bash block")
	}
	if blocks == 0 {
		t.Fatal("README has no fenced bash blocks to validate")
	}
}

func TestREADME_OnboardingClaimsMatchCommands(t *testing.T) {
	data, err := os.ReadFile("../../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, stale := range []string{
		"Needs `AGENTVAULT_CREDENTIAL` set (step 6) and a policy already live",
		"`agentvault demo` fails \"AGENTVAULT_CREDENTIAL is not set\"",
		"`agentvault doctor` names it (the \"policy epoch\" check)",
		"default run (`AGENTVAULT_TUNNEL=none`)",
		"brings the same instance back up later without redeploying",
		"skips redeploying your Vault/token",
		"verify `ngrok config check`; `agentvault up --check` validates this",
	} {
		if strings.Contains(text, stale) {
			t.Errorf("README still contains stale claim %q", stale)
		}
	}
	for _, want := range []string{
		"ngrok",
		"cannot be detected externally", "agentvault policy set",
		"prompts", "Owner-configured policy",
		"Go 1.25.1+", "`forge`", "`cast`", "mode `0600`",
		"DEPLOYMENT_PRIVATE_KEY=", "Do not export or source `.env`",
		"ngrok config add-authtoken",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("README missing corrected onboarding claim %q", want)
		}
	}

	policy := strings.Index(text, "agentvault policy set \\")
	prompts := strings.Index(text, "### 10. Trip all four rules")
	if policy < 0 || prompts < 0 {
		t.Fatalf("README is missing the policy or rule-lab section needed for ordering regression: policy=%d prompts=%d", policy, prompts)
	}
	if policy >= prompts {
		t.Errorf("README order = policy@%d prompts@%d, want Owner policy set before the rule lab", policy, prompts)
	}
	if strings.Contains(text, "agentvault demo") {
		t.Error("README still mentions the removed agentvault demo path")
	}
}

func TestREADME_RuleLabShowsApprovedTwoPhaseSequence(t *testing.T) {
	data, err := os.ReadFile("../../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	start := strings.Index(text, "### 10. Trip all four rules")
	end := strings.Index(text, "### Owner controls")
	if start < 0 || end < 0 || end <= start {
		t.Fatalf("README missing rule-lab section boundaries: start=%d end=%d", start, end)
	}
	section := text[start:end]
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
		if !strings.Contains(section, want) {
			t.Errorf("README rule-lab section missing approved detail %q:\n%s", want, section)
		}
	}
	for _, stale := range []string{
		"Whether budget-window or rate-limit fires first depends on your own agent's pacing",
		"treat `policy set` as a deliberate, occasional action, not something to re-run casually",
	} {
		if strings.Contains(section, stale) {
			t.Errorf("README rule-lab section still contains stale single-epoch guidance %q:\n%s", stale, section)
		}
	}

	phaseA := strings.Index(section, "Phase A policy")
	vendor := phaseA + strings.Index(section[phaseA:], "vendor-allowlist")
	budget := phaseA + strings.Index(section[phaseA:], "budget-window")
	update := phaseA + strings.Index(section[phaseA:], "change only the budget to 0.50")
	phaseB := phaseA + strings.Index(section[phaseA:], "Phase B policy")
	maxPay := phaseA + strings.Index(section[phaseA:], "max-per-payment")
	rate := phaseA + strings.Index(section[phaseA:], "rate-limit")
	if !(phaseA < vendor && vendor < budget && budget < update && update < phaseB && phaseB < maxPay && maxPay < rate) {
		t.Errorf("README rule-lab order is wrong: phaseA=%d vendor=%d budget=%d update=%d phaseB=%d max=%d rate=%d\n%s",
			phaseA, vendor, budget, update, phaseB, maxPay, rate, section)
	}
}

func TestPROMPTSMarkdown_ShowsApprovedTwoPhaseRuleLab(t *testing.T) {
	data, err := os.ReadFile("../../../../docs/PROMPTS.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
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
		if !strings.Contains(text, want) {
			t.Errorf("docs/PROMPTS.md missing approved detail %q", want)
		}
	}
	for _, stale := range []string{
		"depends on your own agent's pacing",
		"if both are in reach",
		"the first one that happens to fail",
	} {
		if strings.Contains(text, stale) {
			t.Errorf("docs/PROMPTS.md still contains stale single-epoch guidance %q", stale)
		}
	}

	phaseA := strings.Index(text, "Phase A policy")
	vendor := phaseA + strings.Index(text[phaseA:], "vendor-allowlist")
	budget := phaseA + strings.Index(text[phaseA:], "budget-window")
	update := phaseA + strings.Index(text[phaseA:], "change only the budget to 0.50")
	phaseB := phaseA + strings.Index(text[phaseA:], "Phase B policy")
	maxPay := phaseA + strings.Index(text[phaseA:], "max-per-payment")
	rate := phaseA + strings.Index(text[phaseA:], "rate-limit")
	if !(phaseA < vendor && vendor < budget && budget < update && update < phaseB && phaseB < maxPay && maxPay < rate) {
		t.Errorf("docs/PROMPTS.md order is wrong: phaseA=%d vendor=%d budget=%d update=%d phaseB=%d max=%d rate=%d",
			phaseA, vendor, budget, update, phaseB, maxPay, rate)
	}
}

func TestPROMPTSMarkdown_TaskHeadingsFollowApprovedOrder(t *testing.T) {
	data, err := os.ReadFile("../../../../docs/PROMPTS.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	wantHeadings := []string{
		"### 1. Vendor allowlist",
		"### 2. Budget window",
		"### 3. Max per payment",
		"### 4. Rate limit",
	}
	indexes := make([]int, len(wantHeadings))
	for i, heading := range wantHeadings {
		indexes[i] = strings.Index(text, heading)
		if indexes[i] < 0 {
			t.Fatalf("docs/PROMPTS.md missing heading %q", heading)
		}
	}
	for i := 1; i < len(indexes); i++ {
		if !(indexes[i-1] < indexes[i]) {
			t.Fatalf("docs/PROMPTS.md task heading order = %v for %v, want strictly increasing", indexes, wantHeadings)
		}
	}
}

func TestPROMPTSMarkdown_MirrorsPaymentAuthorizedAgentTasks(t *testing.T) {
	data, err := os.ReadFile("../../../../docs/PROMPTS.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if got := strings.Count(text, "I authorize AgentVault to make"); got != 4 {
		t.Fatalf("docs/PROMPTS.md payment authorization count = %d, want exactly 4", got)
	}
	if got := strings.Count(text, "including all repeated payments"); got != 2 {
		t.Fatalf("docs/PROMPTS.md repeated-payment authorization count = %d, want exactly 2", got)
	}
	for _, rec := range buildPromptRecipes(promptsTestInstance()) {
		if !strings.Contains(text, rec.Prompt) {
			t.Errorf("docs/PROMPTS.md does not exactly mirror %q agent task:\n%s", rec.Rule, rec.Prompt)
		}
	}
}

func TestPROMPTSMarkdown_FirstAgentTaskIsSelfContained(t *testing.T) {
	data, err := os.ReadFile("../../../../docs/PROMPTS.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "There's a second data feed") {
		t.Fatal("docs/PROMPTS.md still presupposes an unestablished first data provider")
	}
	if !strings.Contains(text, "A data provider is available at http://localhost:3403/api/premium-data") {
		t.Fatal("docs/PROMPTS.md is missing the self-contained first task")
	}
}

func TestREADME_RuleLabIncludesRunnablePhaseBPolicyCommand(t *testing.T) {
	data, err := os.ReadFile("../../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	start := strings.Index(text, "### 10. Trip all four rules")
	end := strings.Index(text, "### Owner controls")
	if start < 0 || end < 0 || end <= start {
		t.Fatalf("README missing rule-lab section boundaries: start=%d end=%d", start, end)
	}
	section := text[start:end]
	task2 := strings.Index(section, "2. budget-window")
	phaseB := strings.Index(section, "Phase B policy")
	if task2 < 0 || phaseB < 0 || phaseB <= task2 {
		t.Fatalf("README missing task-2/Phase-B anchors: task2=%d phaseB=%d", task2, phaseB)
	}
	middle := section[task2:phaseB]
	var phaseBBlock string
	for _, block := range extractBashBlocks(middle) {
		if strings.Contains(block, "agentvault policy set") && strings.Contains(block, "--budget 0.50") {
			phaseBBlock = block
			break
		}
	}
	if phaseBBlock == "" {
		t.Fatal("README rule-lab section is missing a fenced Phase B 'agentvault policy set' command between task 2 and Phase B")
	}
	for _, want := range []string{
		"agentvault policy set",
		"--max 0.15",
		"--budget 0.50",
		"--seconds 3600",
		"--rate 4",
		"--vendor 0x2222222222222222222222222222222222222222",
		"--credential-digest '<paste the Policy digest value here>'",
	} {
		if !strings.Contains(phaseBBlock, want) {
			t.Errorf("README Phase B command missing %q:\n%s", want, phaseBBlock)
		}
	}
	if strings.Contains(phaseBBlock, "--budget 0.35") {
		t.Errorf("README Phase B command still contains the Phase A budget:\n%s", phaseBBlock)
	}
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(phaseBBlock + "\n")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("README Phase B bash block fails bash -n: %v\n%sblock:\n%s", err, output, phaseBBlock)
	}
}

func TestPROMPTSMarkdown_IncludesRunnablePhaseBPolicyCommand(t *testing.T) {
	data, err := os.ReadFile("../../../../docs/PROMPTS.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	task2 := strings.Index(text, "2. budget-window")
	phaseB := strings.Index(text, "Phase B policy")
	if task2 < 0 || phaseB < 0 || phaseB <= task2 {
		t.Fatalf("docs/PROMPTS.md missing task-2/Phase-B anchors: task2=%d phaseB=%d", task2, phaseB)
	}
	middle := text[task2:phaseB]
	var phaseBBlock string
	for _, block := range extractBashBlocks(middle) {
		if strings.Contains(block, "agentvault policy set") && strings.Contains(block, "--budget 0.50") {
			phaseBBlock = block
			break
		}
	}
	if phaseBBlock == "" {
		t.Fatal("docs/PROMPTS.md is missing a fenced Phase B 'agentvault policy set' command between task 2 and Phase B")
	}
	for _, want := range []string{
		"agentvault policy set",
		"--max 0.15",
		"--budget 0.50",
		"--seconds 3600",
		"--rate 4",
		"--vendor",
		"<your reference server's payee address>",
		"--credential-digest",
		"<digest from 'agentvault credential mint'>",
	} {
		if !strings.Contains(phaseBBlock, want) {
			t.Errorf("docs/PROMPTS.md Phase B command missing %q:\n%s", want, phaseBBlock)
		}
	}
	if strings.Contains(phaseBBlock, "--budget 0.35") {
		t.Errorf("docs/PROMPTS.md Phase B command still contains the Phase A budget:\n%s", phaseBBlock)
	}
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(phaseBBlock + "\n")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("docs/PROMPTS.md Phase B bash block fails bash -n: %v\n%sblock:\n%s", err, output, phaseBBlock)
	}
}

func TestREADME_UpCommandsCoverSupportedMCPClients(t *testing.T) {
	data, err := os.ReadFile("../../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"agentvault up --check --mcp-client claude",
		"agentvault up --check --mcp-client codex",
		"agentvault up --mcp-client claude",
		"agentvault up --mcp-client codex",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("README missing MCP/config consistency text %q", want)
		}
	}
	if strings.Contains(text, "hackathon's read-only shared testnet settings") {
		t.Error("README still infers unsupported read-only DB semantics")
	}
}

func readRepoDocument(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func requireDocumentText(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("document missing %q", want)
		}
	}
}

func TestREADME_OwnerAndAgentLifecycle(t *testing.T) {
	text := readRepoDocument(t, "../../../../README.md")
	requireDocumentText(t, text,
		"Owner terminal",
		"agentvault up",
		"agentvault fund 1.00",
		"agentvault credential mint",
		"agentvault policy set",
		"agentvault monitor",
		"Next: agentvault monitor",
		"Agent terminal",
	)

	up := strings.Index(text, "### 4. Stand up your instance")
	fund := strings.Index(text, "### 5. Fund your Vault")
	credential := strings.Index(text, "### 6. Mint a Credential")
	policy := strings.Index(text, "### 7. Set your private policy")
	monitor := strings.Index(text, "### 8. Start the Owner view")
	if up < 0 || fund < 0 || credential < 0 || policy < 0 || monitor < 0 || !(up < fund && fund < credential && credential < policy && policy < monitor) {
		t.Fatalf("README does not present the Owner lifecycle in up -> fund -> credential -> policy -> monitor order")
	}
}

func TestREADME_UsesTransparentInstaller(t *testing.T) {
	text := readRepoDocument(t, "../../../../README.md")
	start := strings.Index(text, "### 1. Clone and install")
	end := strings.Index(text, "### 2. Configure Coston2")
	if start < 0 || end < 0 || end <= start {
		t.Fatalf("README missing install section boundaries: start=%d end=%d", start, end)
	}
	section := text[start:end]
	requireDocumentText(t, section,
		"source ./scripts/setup.sh",
		"./scripts/install-agentvault.sh",
		"./scripts/setup-contract-toolchain.sh",
		"./scripts/setup-x402-reference.sh",
	)
	for _, stale := range []string{"cd go/tools", "go build -o", "mkdir -p \"$AGENTVAULT_BIN_DIR\"", "export PATH="} {
		if strings.Contains(section, stale) {
			t.Errorf("README install section still contains manual build step %q", stale)
		}
	}
}

func TestCoston2Template_ProvidesEmptyOwnerKeyField(t *testing.T) {
	text := readRepoDocument(t, "../../../../.env.coston2.example")
	requireDocumentText(t, text, "https://faucet.flare.network/coston2", "DEPLOYMENT_PRIVATE_KEY=")
	assignments := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "DEPLOYMENT_PRIVATE_KEY=") {
			assignments++
			if line != "DEPLOYMENT_PRIVATE_KEY=" {
				t.Fatalf("tracked Coston2 template contains a non-empty Owner key: %q", line)
			}
		}
	}
	if assignments != 1 {
		t.Fatalf("tracked Coston2 template has %d active Owner-key fields, want exactly one empty field", assignments)
	}
}

func TestREADME_CodexAndClaudeLaunchersRequired(t *testing.T) {
	text := readRepoDocument(t, "../../../../README.md")
	requireDocumentText(t, text,
		"agentvault agent start --client codex",
		"agentvault agent start --client claude",
		"scrubbed allowlisted environment",
	)
	if strings.Contains(text, "agentvault agent start --client cursor") {
		t.Error("README advertises an unsupported Cursor launcher")
	}
}

func TestREADME_NoOwnerKeyExportOrSourceInstruction(t *testing.T) {
	text := readRepoDocument(t, "../../../../README.md")
	for _, forbidden := range []string{
		"export DEPLOYMENT_PRIVATE_KEY",
		"source .env",
		"set -a && source .env",
		"DEPLOYMENT_PRIVATE_KEY=<",
	} {
		if strings.Contains(text, forbidden) {
			t.Errorf("README still instructs the user to expose the Owner key through shell/repository state: %q", forbidden)
		}
	}
	requireDocumentText(t, text,
		"DEPLOYMENT_PRIVATE_KEY=",
		"mode `0600`",
		"Do not export or source `.env`",
		"separate low-balance keys for the Gateway and Vendor",
	)
}

func TestREADME_ConnectedMonitorIsCanonical(t *testing.T) {
	text := readRepoDocument(t, "../../../../README.md")
	requireDocumentText(t, text,
		"Keep both terminals open side by side",
		"watches verified Owner-only payment outcomes",
		"same public `attempt_id`",
		"verification before decryption",
		"latest 256 attempts",
		"current `activeMachine`",
		"`UNVERIFIED`",
		"`AUTHORIZED` is not `PAID`",
	)
	if strings.Contains(text, "agentvault demo") {
		t.Error("README still mentions the removed agentvault demo path")
	}
}

func TestREADME_ConnectedTwoTerminalJudgeStory(t *testing.T) {
	text := readRepoDocument(t, "../../../../README.md")
	requireDocumentText(t, text,
		"`Credential`: 64 lowercase hex characters with no `0x` prefix",
		"`Policy digest`: `0x` followed by 64 lowercase hex characters",
		"Paste it into the Agent launcher's hidden prompt in step 9",
		"Paste it into `--credential-digest` in step 7 and again in the Phase B policy update",
		"maximum payment (`--max 0.15`): up to 0.15 USD per payment",
		"rolling budget window (`--budget 0.35`, `--seconds 3600`): up to 0.35 USD during any one-hour window",
		"Vendor allowlist (`--vendor`): payments only to the listed address",
		"rate limit (`--rate 4`, `--seconds 3600`): up to four approved payments during that same one-hour window",
		"a fourth would bring the rolling total to 0.40, so the policy declines it",
		"agentvault agent start --client codex",
		"agentvault agent start --client claude",
		"Press Ctrl-C in the Owner terminal",
		"You can restart `agentvault monitor` to review the final results; its mode-`0600` journal persists across the restart",
		"./scripts/agentvault-vendors.sh --wait-ready",
		"Second vendor ready: http://localhost:3403 (token/facilitator/payee identity verified)",
		"./scripts/agentvault-vendors.sh --stop",
	)
	for _, forbidden := range []string{
		"PASTE_POLICY_DIGEST_HERE",
		"agentvault agent start --client claude\n# or\nagentvault agent start --client codex",
		"Use `agentvault agent start --client claude` for Claude",
		"Leave that running in its own terminal",
		"./scripts/agentvault-vendors.sh --wait-ready && agentvault monitor",
		"./scripts/agentvault-vendors.sh >\"$HOME/.agentvault/second-vendor.log\" 2>&1 &",
		"returns only after `/health` responds",
		`kill "$(cat "$HOME/.agentvault/second-vendor.pid")"`,
		"port collision, or early process exit names that log",
	} {
		if strings.Contains(text, forbidden) {
			t.Errorf("README retains non-executable or non-canonical onboarding text %q", forbidden)
		}
	}

	codex := strings.Index(text, "agentvault agent start --client codex")
	claude := strings.Index(text, "agentvault agent start --client claude")
	if codex < 0 || claude < 0 || codex > claude {
		t.Fatalf("README must present the live-proven Codex path before Claude: codex=%d claude=%d", codex, claude)
	}
}

func TestJourney7_SameAttemptOwnerReveal(t *testing.T) {
	text := readRepoDocument(t, "../../../../docs/JOURNEY_PLAN.md")
	requireDocumentText(t, text,
		"Next: agentvault monitor",
		"agentvault agent start --client codex",
		"agentvault agent start --client claude",
		"Cursor launcher is deferred",
		"optional deterministic shortcut",
		"same public `attempt_id`",
		"verified and decrypted `failedRuleIds`",
	)
}

func TestRequirements_OwnerJournalCorrelationVerificationAndIsolation(t *testing.T) {
	text := readRepoDocument(t, "../../../../docs/REQUIREMENTS.md")
	requireDocumentText(t, text,
		"**ONB-14**",
		"**ONB-15**",
		"**ONB-16**",
		"**ONB-17**",
		"latest 256 attempts",
		"same `attempt_id` and same ciphertext digest",
		"operational metadata",
		"verify the native FCC envelope",
		"before decrypting",
		"current `activeMachine`",
		"agentvault agent start --client codex",
		"agentvault agent start --client claude",
		"same OS user",
	)

	for _, preserved := range []string{"**GW-03**", "**GW-04**", "**MCP-03**", "**MCP-05**", "**MCP-06**"} {
		if !strings.Contains(text, preserved) {
			t.Errorf("requirements lost preserved boundary %s", preserved)
		}
	}
	if !strings.Contains(text, "uniform decline") || !strings.Contains(text, "never return") {
		t.Error("requirements no longer state the flat, closed Agent-visible boundary")
	}
}

func TestREADMEAndAuthority_HealthDoesNotClaimPolicyAcceptance(t *testing.T) {
	readme := readRepoDocument(t, "../../../../README.md")
	requireDocumentText(t, readme,
		"basic externally observable state",
		"cannot prove enclave policy acceptance",
		"failed or timed-out policy update",
		"do not rerun the optional demo blindly",
	)
	for _, stale := range []string{
		"instance health + chain state",
		"always prints drift guidance",
		"while all checks pass",
	} {
		if strings.Contains(readme, stale) {
			t.Errorf("README retains overclaim %q", stale)
		}
	}

	requirements := readRepoDocument(t, "../../../../docs/REQUIREMENTS.md")
	requireDocumentText(t, requirements,
		"**ONB-10**",
		"cannot prove enclave policy acceptance",
		"failed or timed-out policy transition",
	)
	journey := readRepoDocument(t, "../../../../docs/JOURNEY_PLAN.md")
	requireDocumentText(t, journey,
		"**7.6 O4 — Stay in control.**",
		"cannot prove enclave policy acceptance",
		"failed or timed-out policy transition",
	)
}
