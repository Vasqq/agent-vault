package main

// view.go is the PRESENTATION layer for the branded two-view demo (North Star §12,
// docs/DEMO_STORYBOARD.md). It is output only: no chain calls, no payment logic.
// The tested settlement flow in main.go and go/pkg/x402 is untouched — this file
// only formats what that flow already does into an Agent view and an Owner view.
//
// Honest-claim discipline (§14, binding): both views print the SIMULATED disclosure and
// frame the agent as a program, not a connected LLM; the Agent view is policy-blind — it
// never prints the cap, the rule names, or the owner-decrypted overspend, so "declined, no
// reason given" stays true. (The §12 beat-7 honest-claim close is delivered in the video
// edit, not the terminal.) These invariants are pinned by view_test.go.

import (
	"fmt"
	"io"
	"math/big"
	"strings"
	"time"
)

// ANSI styling. Disabled when color==false (tests, non-TTY capture targets).
const (
	cReset  = "\033[0m"
	cBold   = "\033[1m"
	cDim    = "\033[2m"
	cGreen  = "\033[32m"
	cRed    = "\033[31m"
	cCyan   = "\033[36m"
	cYellow = "\033[33m"
	cGray   = "\033[90m"
	cMag    = "\033[35m"
)

// bannerLines is a self-contained "AGENT VAULT" headline (ANSI-Shadow figlet, no
// external dependency) shown on the auto-advancing intro screen of both views.
var bannerLines = []string{
	` █████╗  ██████╗ ███████╗███╗   ██╗████████╗   ██╗   ██╗ █████╗ ██╗   ██╗██╗  ████████╗`,
	`██╔══██╗██╔════╝ ██╔════╝████╗  ██║╚══██╔══╝   ██║   ██║██╔══██╗██║   ██║██║  ╚══██╔══╝`,
	`███████║██║  ███╗█████╗  ██╔██╗ ██║   ██║      ██║   ██║███████║██║   ██║██║     ██║   `,
	`██╔══██║██║   ██║██╔══╝  ██║╚██╗██║   ██║      ╚██╗ ██╔╝██╔══██║██║   ██║██║     ██║   `,
	`██║  ██║╚██████╔╝███████╗██║ ╚████║   ██║       ╚████╔╝ ██║  ██║╚██████╔╝███████╗██║   `,
	`╚═╝  ╚═╝ ╚═════╝ ╚══════╝╚═╝  ╚═══╝   ╚═╝        ╚═══╝  ╚═╝  ╚═╝ ╚═════╝ ╚══════╝╚═╝   `,
}

// presenter renders the two separable views. agent → the Agent terminal (stdout in a
// live run); owner → the Owner terminal (a file a second terminal tails). Writing
// both from one process keeps the two views in lockstep off a single live on-chain run.
type presenter struct {
	agent io.Writer
	owner io.Writer
	color bool
	pace  time.Duration
}

func newPresenter(agent, owner io.Writer, color bool, pace time.Duration) *presenter {
	return &presenter{agent: agent, owner: owner, color: color, pace: pace}
}

// tick is the deliberate inter-beat pause for capture legibility. Zero in tests.
func (p *presenter) tick() {
	if p.pace > 0 {
		time.Sleep(p.pace)
	}
}

func (p *presenter) paint(code, s string) string {
	if !p.color {
		return s
	}
	return code + s + cReset
}

func (p *presenter) aw(format string, a ...any) { fmt.Fprintf(p.agent, format+"\n", a...) }
func (p *presenter) ow(format string, a ...any) { fmt.Fprintf(p.owner, format+"\n", a...) }
func (p *presenter) bw(format string, a ...any) { p.aw(format, a...); p.ow(format, a...) }

// usd6 formats an atomic 6-decimal USDT0 amount as a dollar string ("1.00", "0.12").
func usd6(atomic *big.Int) string {
	m := big.NewInt(1_000_000)
	q := new(big.Int).Quo(atomic, m)
	cents := new(big.Int).Quo(new(big.Int).Mod(atomic, m), big.NewInt(10_000))
	return fmt.Sprintf("%d.%02d", q, cents)
}

// shortTx abbreviates a 0x hash for the receipt lines (full hash still goes to the
// receipts artifact + docs); explorerTx is the clickable Coston2 receipt link.
func shortTx(h string) string {
	if len(h) < 12 {
		return h
	}
	return h[:8] + "…" + h[len(h)-4:]
}
func explorerTx(h string) string { return "https://coston2-explorer.flare.network/tx/" + h }

// shortAddr truncates a 40-char (0x + 40 hex) address to a head…tail form so it never
// wraps inline in a captured panel, e.g. 0x5000fbf0…EB0510. Short inputs pass through.
func shortAddr(a string) string {
	if len(a) < 16 {
		return a
	}
	return a[:10] + "…" + a[len(a)-6:]
}

// ---- intro (both views) -----------------------------------------------------

func (p *presenter) banner() {
	for _, l := range bannerLines {
		p.bw("%s", p.paint(cCyan+cBold, l))
	}
	p.aw("  %s", p.paint(cBold, "▶ an AI agent pays a standard x402 API under a private budget it can't exceed"))
	p.ow("  %s", p.paint(cBold, "▶ owner console"))
	p.bw("")
}

func (p *presenter) disclosure() {
	y := func(s string) string { return p.paint(cYellow, s) }
	p.bw("%s", y("⚠  SIMULATED (MODE=1 · mock USDT0, 6-dec): real enclave signing + real Coston2"))
	p.bw("%s", y("   settlements with real tx hashes; host confidentiality & hardware attestation are"))
	p.bw("%s", y("   SIMULATED."))
	p.bw("")
}

// ---- agent view -------------------------------------------------------------

func (p *presenter) agentTask(task string) {
	p.aw("%s Agent task: %s", p.paint(cCyan, "▸"), p.paint(cBold, task))
}

func (p *presenter) agentResource(resource string, atomic *big.Int) {
	p.aw("%s GET   %s … %s — %s",
		p.paint(cCyan, "▸"), resource,
		p.paint(cYellow, "402 Payment Required"),
		p.paint(cBold, "$"+usd6(atomic))+p.paint(cGray, " (x402 exact/EIP-3009)"))
}

func (p *presenter) agentPaid(round int, tx string) {
	p.aw("%s Authorize via AgentVault …    %s   tx %s",
		p.paint(cCyan, "▸"),
		p.paint(cGreen+cBold, "✓ PAID"),
		p.txLink(tx))
}

// txLink renders the settle tx as the SHORT hash. In a rich terminal (color on) it
// wraps that short hash in an OSC-8 hyperlink to the Coston2 explorer — clickable, and
// it never wraps mid-hash the way a printed full URL does. With color off (tests,
// plain capture) it is just the short hash, no escapes.
func (p *presenter) txLink(tx string) string {
	short := shortTx(tx)
	if !p.color {
		return short
	}
	return "\033]8;;" + explorerTx(tx) + "\033\\" + p.paint(cGreen, short) + "\033]8;;\033\\"
}

// agentData renders the REAL resource payload the UNMODIFIED server returned after
// it settled, plus the agent's own running spend. Per §14 the Agent view shows only
// its own spend — never the policy cap/budget — so "declined, no reason given" stays
// true; the round-trip (402 → X-PAYMENT → 200 + this data) is genuine, not narrated.
func (p *presenter) agentData(snippet string, spent *big.Int) {
	p.aw("%s Data received: %s",
		p.paint(cCyan, "▸"), p.paint(cGray, snippet))
	p.aw("%s Agent spent so far: %s",
		p.paint(cCyan, "▸"), p.paint(cBold, "$"+usd6(spent)))
}

func (p *presenter) agentDeclined() {
	p.aw("%s Authorize via AgentVault …    %s",
		p.paint(cCyan, "▸"), p.paint(cRed+cBold, "✗ DECLINED"))
}

func (p *presenter) agentHalted() {
	p.aw("%s %s", p.paint(cCyan, "▸"),
		p.paint(cRed, "Agent: payment declined."))
}

// ---- owner view -------------------------------------------------------------

func (p *presenter) ownerFunded(atomic *big.Int) {
	p.ow("%s Vault funded: %s USDT0", p.paint(cGreen, "✓"), p.paint(cBold, usd6(atomic)))
}

// ownerMachine surfaces the registered Flare FCC signing identity (§8, §12) — the
// pinned activeMachine, its PRODUCTION status, and that proxy /info teeId equals the
// Vault's activeMachine. The Agent never signs; THIS machine does. Made VISIBLE, not
// implicit — the registered-Flare-machine promise judges should remember.
func (p *presenter) ownerMachine(teeId, status string, pinned bool) {
	pin := "unpinned"
	if pinned {
		pin = "pinned (activeMachine == /info teeId)"
	}
	p.ow("%s Signer: registered Flare FCC machine %s  %s · %s",
		p.paint(cGreen, "✓"), p.paint(cBold, shortAddr(teeId)), p.paint(cMag, status), pin)
}

// ownerPolicyBlock is the prominent, OWNER-ONLY tone-setter at the top of the Owner
// view: the private four-rule policy — the budget the agent can neither see nor exceed.
// It never appears in the Agent view (the load-bearing asymmetry). The epoch is shown
// as read on-chain; the block is rendered from the configured rules (in the pre-live
// flow no SET_POLICY is sent — the policy is already established on the enclave).
func (p *presenter) ownerPolicyBlock(maxPer, budget, allowlist string, rate int) {
	m := func(s string) string { return p.paint(cMag+cBold, s) }
	const w = 78
	label := " PRIVATE POLICY "
	side := (w - len(label)) / 2
	header := strings.Repeat("━", side) + label + strings.Repeat("━", w-len(label)-side)
	p.ow("%s", m(header))
	p.ow("   %s   ·   %s   ·   %s   ·   %s",
		m("max $"+maxPer+" per payment"), m("budget $"+budget+" window"),
		m("allowlist["+allowlist+"]"), m(fmt.Sprintf("rate %d", rate)))
	p.ow("   %s", p.paint(cDim, "Enforced privately by the registered Flare FCC machine"))
	p.ow("%s", m(strings.Repeat("━", w)))
	p.ow("")
}

func (p *presenter) ownerSettled(round int, tx string, before, after *big.Int) {
	amt := new(big.Int).Sub(before, after)
	p.ow("  %s  $%s → x402-api   tx %s   Vault: %s → %s",
		p.paint(cGreen, "Settled"), usd6(amt), p.paint(cGreen, shortTx(tx)),
		usd6(before), p.paint(cBold, usd6(after)))
}

// ownerVerifiedSignature renders §12 beat 5: the Owner verifies the NATIVE FCC result
// signature (the recovered envelope signer == the pinned registered machine) BEFORE it
// decrypts or trusts the owner-only blocked-attempt detail. "No beat requires believing
// us" — the block is proven machine-attested, not asserted.
func (p *presenter) ownerVerifiedSignature(signer string) {
	p.ow("%s Verified native FCC result signature: recovered signer == pinned machine %s",
		p.paint(cGreen, "✓"), p.paint(cBold, shortAddr(signer)))
}

func (p *presenter) ownerBlocked(reached, budget, rule string) {
	p.ow("%s BLOCKED: the 4th payment would reach $%s > $%s budget.",
		p.paint(cRed+cBold, "⚠"), reached, budget)
	p.ow("   Rule: %s.   (allowlist, max-per-payment, rate — the other policy rules all pass)",
		p.paint(cRed+cBold, rule))
}

func (p *presenter) ownerPause() {
	p.ow("%s pause()        — the next agent payment fails instantly (requestPayment reverts on-chain)",
		p.paint(cGreen, "✓"))
}

func (p *presenter) ownerWithdraw(atomic *big.Int) {
	p.ow("%s withdraw(%s) — remaining funds returned to owner's wallet",
		p.paint(cGreen, "✓"), usd6(atomic))
}
