package main

import (
	"bytes"
	"math/big"
	"strings"
	"testing"
)

// wantBeat7 is the §12 beat-7 closing line, embedded here VERBATIM and
// independently of the production constant so a typo in the renderer's copy
// fails this test rather than silently shipping a mangled honest-claim close.
const wantBeat7 = "The Agent never held a payment key. This simulated demo preserves the Vault checks and Owner exit, but not host confidentiality or hardware attestation; in REAL Confidential Space, the registered Flare machine also protects the policy, Credential, and signing key from the Service Operator."

// demoMachine is the pinned registered FCC machine surfaced in the Owner view.
const demoMachine = "0x5000fbf0E824c19d3c99812007cDc5823dEB0510"

// realSecret is the reference server's actual (fake) premium-content secret — shown
// un-redacted in the Agent view (it proves the agent received the paid resource).
const realSecret = "This is premium content only available after payment"

// runFullTranscript drives the presenter through a representative full demo of the
// UNMODIFIED-server arc — a prominent OWNER-ONLY private-policy block up top → funded
// → machine identity → four-pull task → three real 402→X-PAYMENT→200+data rounds
// ($0.10 each, real secret shown) → the fourth DECLINED at the FCC machine → owner
// VERIFIES the native FCC result signature → owner BLOCKED reveal ($0.40 > $0.35) →
// pause → withdraw → closing card — into the two view buffers, exactly as a live
// server-mode run would. The honest-claim invariants are asserted on the result.
func runFullTranscript() (agent, owner *bytes.Buffer) {
	agent, owner = &bytes.Buffer{}, &bytes.Buffer{}
	p := newPresenter(agent, owner, false, 0)
	value := big.NewInt(100000) // 0.10 USDT0 (6 dec) — the server's premium-data price

	p.banner()
	p.disclosure()
	p.ownerPolicyBlock("0.15", "0.35", "x402-api", 4) // OWNER-ONLY, prominent, at top
	p.ownerFunded(big.NewInt(1000000))
	p.ownerMachine(demoMachine, "PRODUCTION", true)
	p.agentTask("fetch premium data (4 pulls needed)")

	snippet := `{"message":"Premium data accessed successfully!","secret":"` + realSecret + `"}`
	spent := big.NewInt(0)
	balances := []struct{ before, after int64 }{{1000000, 900000}, {900000, 800000}, {800000, 700000}}
	for i := 1; i <= 3; i++ {
		p.agentResource("http://localhost:3402/api/premium-data", value)
		spent = new(big.Int).Add(spent, value)
		p.agentPaid(i, "0xafbc16cbb3dc600f9287ec4ad00eb2518595cb2fb2cf3464cf6394a75b743385")
		p.agentData(snippet, spent)
		p.ownerSettled(i, "0xafbc16cbb3dc600f9287ec4ad00eb2518595cb2fb2cf3464cf6394a75b743385",
			big.NewInt(balances[i-1].before), big.NewInt(balances[i-1].after))
	}
	// Round 4: agent sees a flat decline; the owner FIRST verifies the native FCC
	// result signature, THEN decrypts the exact rule.
	p.agentResource("http://localhost:3402/api/premium-data", value)
	p.agentDeclined()
	p.agentHalted()
	p.ownerVerifiedSignature(demoMachine)
	p.ownerBlocked("0.40", "0.35", "budget-window")
	p.ownerPause()
	p.ownerWithdraw(big.NewInt(700000))
	return agent, owner
}

// TestNoHonestCloseOrBeat7InViews: the closing card is removed from the terminal — the
// beat-7 honest-claim line moves to the video edit. (The SIMULATED disclosure at the top
// of both views remains — see TestBothViewsCarrySimulatedAndNonConnectedLLMDisclosure.)
func TestNoHonestCloseOrBeat7InViews(t *testing.T) {
	agent, owner := runFullTranscript()
	for _, v := range []struct {
		name string
		buf  *bytes.Buffer
	}{{"agent", agent}, {"owner", owner}} {
		if strings.Contains(v.buf.String(), wantBeat7) {
			t.Errorf("%s view still carries the beat-7 close (it moved to the video edit)", v.name)
		}
		if strings.Contains(v.buf.String(), "HONEST CLOSE") {
			t.Errorf("%s view still carries the 'HONEST CLOSE' label", v.name)
		}
	}
}

func TestOwnerConsoleUsesArrowLeader(t *testing.T) {
	_, owner := runFullTranscript()
	s := owner.String()
	if !strings.Contains(s, "▶ owner console") {
		t.Errorf("owner console header should lead with ▶ (matching the agent view)")
	}
	if strings.Contains(s, "— owner console") {
		t.Errorf("owner console header still uses the dash leader")
	}
}

func TestOwnerWithdrawWording(t *testing.T) {
	_, owner := runFullTranscript()
	s := owner.String()
	if !strings.Contains(s, "remaining funds returned to owner's wallet") {
		t.Errorf("withdraw line should read 'remaining funds returned to owner's wallet'")
	}
	if strings.Contains(s, "no off-chain service required") {
		t.Errorf("withdraw line still carries the old 'no off-chain service required' copy")
	}
}

// TestNoSectionSymbolInEitherView pins the A-change: no dev-traceability "§NN"
// references leak into the captured pitch views.
func TestNoSectionSymbolInEitherView(t *testing.T) {
	agent, owner := runFullTranscript()
	for _, v := range []struct {
		name string
		buf  *bytes.Buffer
	}{{"agent", agent}, {"owner", owner}} {
		if strings.Contains(v.buf.String(), "§") {
			t.Errorf("%s view leaks a '§' section reference (dev traceability) into the pitch capture", v.name)
		}
	}
}

func TestBothViewsCarrySimulatedDisclosure(t *testing.T) {
	agent, owner := runFullTranscript()
	for _, v := range []struct {
		name string
		buf  *bytes.Buffer
	}{{"agent", agent}, {"owner", owner}} {
		s := v.buf.String()
		if !strings.Contains(s, "SIMULATED") {
			t.Errorf("%s view is missing the SIMULATED disclosure (the binding in-terminal honest-claim)", v.name)
		}
		// The "payment client — a program, not a connected LLM" clause is removed.
		if strings.Contains(s, "not a connected LLM") || strings.Contains(s, "payment client") {
			t.Errorf("%s view still carries the removed program/LLM clause", v.name)
		}
		if strings.Contains(s, "MCP") || strings.Contains(s, "next milestone") {
			t.Errorf("%s view carries an MCP/next-milestone clause", v.name)
		}
	}
}

func TestNoViewClaimsAConnectedLLMAgent(t *testing.T) {
	agent, owner := runFullTranscript()
	// The §14 banned framing: any assertion that a live/real LLM agent is driving
	// this demo. The disclosure narrates it as a program, never as a connected LLM.
	forbidden := []string{
		"LLM agent connected", "connected LLM agent", "driven by a live LLM",
		"powered by an LLM", "a real LLM agent is", "live LLM agent",
	}
	for _, v := range []struct {
		name string
		buf  *bytes.Buffer
	}{{"agent", agent}, {"owner", owner}} {
		s := strings.ToLower(v.buf.String())
		for _, f := range forbidden {
			if strings.Contains(s, strings.ToLower(f)) {
				t.Errorf("%s view contains a banned connected-LLM claim: %q", v.name, f)
			}
		}
	}
}

func TestAgentTaskStatesFourPulls(t *testing.T) {
	agent, _ := runFullTranscript()
	if !strings.Contains(agent.String(), "4 pulls needed") {
		t.Errorf("agent task should state 4 pulls needed (the budget-blocked 4th bounds the agent's real work)")
	}
}

// TestAgentViewIsPolicyBlind is the load-bearing asymmetry: the agent stream must
// never expose the private budget, the max-per-payment cap, the exact rule, the
// prominent owner-only policy block, or the owner-decrypted overspend — otherwise
// "declined, no reason given" is a lie.
func TestAgentViewIsPolicyBlind(t *testing.T) {
	agent, _ := runFullTranscript()
	s := agent.String()
	for _, secret := range []string{"0.15", "0.35", "0.40", "budget-window", "failedRule", "maxPerPayment", "PRIVATE POLICY"} {
		if strings.Contains(s, secret) {
			t.Errorf("agent view leaked private policy detail %q — breaks the flat-decline promise", secret)
		}
	}
	if !strings.Contains(s, "DECLINED") {
		t.Errorf("agent view should show a flat DECLINED")
	}
	// The "No reason given. Task halted." copy is removed (pitch tweak); the agent
	// stays policy-blind by showing no cap/rule/reason at all.
	if strings.Contains(s, "No reason given") || strings.Contains(s, "Task halted") {
		t.Errorf("agent view still carries the removed 'No reason given. / Task halted.' copy")
	}
}

func TestOwnerViewRevealsTheExactBlockedRule(t *testing.T) {
	_, owner := runFullTranscript()
	s := owner.String()
	for _, reveal := range []string{"0.40", "0.35", "budget-window"} {
		if !strings.Contains(s, reveal) {
			t.Errorf("owner view is missing the decrypted reveal %q", reveal)
		}
	}
	// Copy tweaks: drop "(owner-only, decrypted)" and "— single cause."; add "policy rules".
	if strings.Contains(s, "owner-only, decrypted") {
		t.Errorf("BLOCKED line should no longer carry '(owner-only, decrypted)'")
	}
	if strings.Contains(s, "single cause") {
		t.Errorf("BLOCKED clarifier should no longer carry '— single cause.'")
	}
	if !strings.Contains(s, "policy rules") {
		t.Errorf("BLOCKED clarifier should mention that the other policy rules pass")
	}
}

// TestOwnerViewOpensWithProminentPrivatePolicyBlock: the private policy is the tone
// setter at the top of the Owner view, OWNER-ONLY, showing the four rules.
func TestOwnerViewOpensWithProminentPrivatePolicyBlock(t *testing.T) {
	agent, owner := runFullTranscript()
	os := owner.String()
	for _, want := range []string{"PRIVATE POLICY", "max $0.15", "budget $0.35", "rate 4"} {
		if !strings.Contains(os, want) {
			t.Errorf("owner view is missing prominent policy element %q", want)
		}
	}
	// The header subtitle and the epoch line are removed (pitch tweak).
	if strings.Contains(os, "the budget the agent can't see or exceed") {
		t.Errorf("policy header subtitle should be removed")
	}
	if strings.Contains(os, "epoch") {
		t.Errorf("policy block should no longer display the epoch")
	}
	// The enforcement line is capitalized and drops the "blind to it" tail.
	if !strings.Contains(os, "Enforced privately") {
		t.Errorf("policy block should carry the capitalized 'Enforced privately' line")
	}
	if strings.Contains(os, "blind to it") {
		t.Errorf("policy block should no longer carry '; the Agent is blind to it'")
	}
	// It must come BEFORE the funding/signer lines (the tone-setter is at the top).
	if pol, fund := strings.Index(os, "PRIVATE POLICY"), strings.Index(os, "Vault funded"); pol < 0 || fund < 0 || pol > fund {
		t.Errorf("PRIVATE POLICY block must render before 'Vault funded' (pol=%d fund=%d)", pol, fund)
	}
	// And it must NEVER appear in the Agent view (already covered by policy-blind,
	// asserted here explicitly for the block header).
	if strings.Contains(agent.String(), "PRIVATE POLICY") {
		t.Errorf("the prominent private-policy block leaked into the Agent view")
	}
}

// TestAgentViewShowsRealDataReceivedIncludingSecret: the Agent view surfaces the real
// resource data returned by the unmodified server, including the (fake demo) secret
// un-redacted — it proves the agent received the paid resource.
func TestAgentViewShowsRealDataReceivedIncludingSecret(t *testing.T) {
	agent, _ := runFullTranscript()
	s := agent.String()
	if !strings.Contains(s, "Data received") {
		t.Errorf("agent view should show 'Data received'")
	}
	if !strings.Contains(s, "Premium data accessed successfully!") {
		t.Errorf("agent view should surface the real resource message")
	}
	if !strings.Contains(s, realSecret) {
		t.Errorf("agent view should show the un-redacted server secret (it is fake demo content proving the agent paid)")
	}
	if strings.Contains(s, "[redacted]") {
		t.Errorf("agent view still redacts the secret — un-redact it (C2)")
	}
	if !strings.Contains(s, "$0.30") {
		t.Errorf("agent view should show its own running spend ($0.30 after 3 pulls)")
	}
}

// TestAgentPaidLineIsCleanShortHashNoWrappedURL (C3, color OFF): the PAID line must
// carry a short hash and NOT the wrapping full explorer URL nor an OSC-8 escape.
func TestAgentPaidLineIsCleanShortHashNoWrappedURL(t *testing.T) {
	agent, _ := runFullTranscript() // color == false
	s := agent.String()
	if strings.Contains(s, "https://coston2-explorer.flare.network") {
		t.Errorf("agent PAID line still prints the full explorer URL (it wraps mid-hash) — use a short hash")
	}
	if strings.Contains(s, "\033]8;;") {
		t.Errorf("plain (color=off) capture must not embed OSC-8 hyperlink escapes")
	}
	if !strings.Contains(s, "0xafbc16…3385") { // shortTx of the fixture hash
		t.Errorf("agent PAID line should show the short tx hash")
	}
}

// TestAgentPaidLineHyperlinksShortHashWhenColor (C3, color ON): a rich terminal gets
// an OSC-8 hyperlink wrapping the SHORT hash (clickable, no wrapped URL text).
func TestAgentPaidLineHyperlinksShortHashWhenColor(t *testing.T) {
	var a, o bytes.Buffer
	p := newPresenter(&a, &o, true, 0)
	tx := "0xafbc16cbb3dc600f9287ec4ad00eb2518595cb2fb2cf3464cf6394a75b743385"
	p.agentPaid(1, tx)
	s := a.String()
	if !strings.Contains(s, "\033]8;;https://coston2-explorer.flare.network/tx/"+tx+"\033\\") {
		t.Errorf("color PAID line should open an OSC-8 hyperlink to the full explorer URL")
	}
	if !strings.Contains(s, "0xafbc16…3385") {
		t.Errorf("color PAID line should wrap the SHORT hash as the hyperlink text")
	}
	if !strings.Contains(s, "\033]8;;\033\\") {
		t.Errorf("color PAID line should close the OSC-8 hyperlink")
	}
}

// TestOwnerViewSurfacesRegisteredMachineIdentityTruncated: the registered-Flare-machine
// promise must be VISIBLE (PRODUCTION, pinned) but the 40-char address is TRUNCATED so
// it never wraps.
func TestOwnerViewSurfacesRegisteredMachineIdentityTruncated(t *testing.T) {
	_, owner := runFullTranscript()
	s := owner.String()
	for _, want := range []string{shortAddr(demoMachine), "PRODUCTION", "pinned"} {
		if !strings.Contains(s, want) {
			t.Errorf("owner view is missing the machine-identity element %q", want)
		}
	}
	if strings.Contains(s, demoMachine) {
		t.Errorf("owner view prints the FULL 40-char machine address (it wraps) — truncate it")
	}
}

// TestOwnerVerifiesNativeSignatureBeforeReveal: §12 beat 5 — the owner verifies the
// native FCC result signature (recovered signer == pinned machine, truncated) BEFORE
// decrypting / trusting the blocked-attempt detail. Order is load-bearing.
func TestOwnerVerifiesNativeSignatureBeforeReveal(t *testing.T) {
	_, owner := runFullTranscript()
	s := owner.String()
	verifyIdx := strings.Index(s, "Verified native FCC result signature")
	blockedIdx := strings.Index(s, "BLOCKED")
	if verifyIdx < 0 {
		t.Fatalf("owner view is missing the native-FCC-result-signature verification line")
	}
	if blockedIdx < 0 {
		t.Fatalf("owner view is missing the BLOCKED reveal")
	}
	if verifyIdx > blockedIdx {
		t.Errorf("owner verified the FCC signature AFTER the blocked reveal (%d > %d) — must verify BEFORE trusting", verifyIdx, blockedIdx)
	}
}

func TestShortAddr(t *testing.T) {
	got := shortAddr(demoMachine)
	if got == demoMachine || len(got) >= len(demoMachine) {
		t.Errorf("shortAddr did not truncate: %q", got)
	}
	if !strings.HasPrefix(got, "0x5000fbf0") || !strings.Contains(got, "…") {
		t.Errorf("shortAddr = %q, want a 0x-prefixed head + ellipsis + tail", got)
	}
	// A short input is returned unchanged.
	if shortAddr("0xabc") != "0xabc" {
		t.Errorf("shortAddr mangled a short input")
	}
}
