package extension

import (
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/policy"
	"sign-extension/pkg/x402"

	"github.com/ethereum/go-ethereum/crypto"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// TestFixtureE2E_ThreeSettleFourthDecline drives the FROZEN policy engine with the
// API-07 fixture and runs each result through the AGENT CLIENT (x402): the first
// three 0.12 requests approve — the agent decrypts + builds a standard X-PAYMENT
// payload for each — and the fourth is a flat agent-side DECLINED whose owner-only
// detail decrypts to exactly the budget-window rule (no fee anywhere: 0.12 exact).
// It emits the 3 built payloads to test/vectors/x402_fixture.json, which the Foundry
// harness settles on-chain (money moves).
func TestFixtureE2E_ThreeSettleFourthDecline(t *testing.T) {
	key := machineKey(t)
	srv, machineAddr := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	omPriv, omPub := newKeypair(t)

	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("policy setup status %d", ar.Status)
	}

	// The agent's terms-driven config, from the (matched) API-07 Payment Terms.
	terms := x402.PaymentTerms{
		Scheme: "exact", Network: "eip155:114", Asset: tUSDT0, PayTo: tVendor,
		MaxAmountRequired: big.NewInt(120000), Resource: tResource, MaxTimeoutSeconds: 300,
	}
	dom := authz.EIP712Domain{Name: "Mock USDT0", Version: "1", ChainID: big.NewInt(114), VerifyingContract: tUSDT0}
	resHash := crypto.Keccak256Hash([]byte(tResource))

	type wirePayload struct {
		Nonce       string `json:"nonce"`
		V           uint8  `json:"v"`
		R           string `json:"r"`
		S           string `json:"s"`
		ValidAfter  string `json:"validAfter"`
		ValidBefore string `json:"validBefore"`
	}
	var payloads []wirePayload
	var vaultFrom, vendorTo string

	// First three: approve → agent decrypts + builds the X-PAYMENT payload.
	for i := 1; i <= 3; i++ {
		replyPriv, replyPub := newKeypair(t)
		rf := defaultRequest(replyPub)
		rf.requestID = crypto.Keccak256Hash([]byte("req-" + strconv.Itoa(i)))
		ar := requestPay(t, e, key, 1, rf)
		if ar.Status != 1 {
			t.Fatalf("round %d status = %d, want 1 (log %s)", i, ar.Status, ar.Log)
		}
		auth, sig, err := x402.DecryptReply(ar.Data, replyPriv)
		if err != nil {
			t.Fatalf("round %d DecryptReply: %v", i, err)
		}
		p, err := x402.VerifyAndBuild(auth, sig, terms, machineAddr, dom, rf.requestID, resHash, 1)
		if err != nil {
			t.Fatalf("round %d VerifyAndBuild: %v", i, err)
		}
		if p.Value != "120000" {
			t.Fatalf("round %d value = %s, want 120000 (no fee)", i, p.Value)
		}
		vaultFrom, vendorTo = p.From, p.To
		payloads = append(payloads, wirePayload{
			Nonce: p.Nonce, V: p.V, R: p.R, S: p.S, ValidAfter: p.ValidAfter, ValidBefore: p.ValidBefore,
		})
	}
	if len(payloads) != 3 {
		t.Fatalf("built %d payloads, want 3", len(payloads))
	}

	// Fourth: 0.36 + 0.12 = 0.48 > 0.40 → declined by ONLY the budget-window rule.
	_, replyPub := newKeypair(t)
	rf := defaultRequest(replyPub)
	rf.requestID = crypto.Keccak256Hash([]byte("req-4"))
	ar := requestPay(t, e, key, 1, rf)
	if ar.Status != 0 {
		t.Fatalf("4th status = %d, want 0 (decline)", ar.Status)
	}
	// The agent maps a Gateway decline to the flat DECLINED status (SDK-05).
	if got := x402.MapDeclineReason(x402.ReasonDeclined); got != x402.StatusDeclined {
		t.Fatalf("SDK-05: decline mapped to %s, want DECLINED", got)
	}
	if len(ar.Data) == 0 {
		t.Fatalf("4th decline must carry owner-detail ciphertext")
	}
	plain, err := teeutils.Decrypt(ar.Data, omPriv)
	if err != nil {
		t.Fatalf("owner decrypt: %v", err)
	}
	var detail struct {
		USD           string   `json:"usd"`
		FailedRuleIDs []string `json:"failedRuleIds"`
	}
	if err := json.Unmarshal(plain, &detail); err != nil {
		t.Fatalf("owner-detail JSON: %v", err)
	}
	if len(detail.FailedRuleIDs) != 1 || detail.FailedRuleIDs[0] != policy.RuleBudgetWindow {
		t.Fatalf("failedRules = %v, want [%s]", detail.FailedRuleIDs, policy.RuleBudgetWindow)
	}
	if detail.USD != "0.12" {
		t.Errorf("owner-detail usd = %q, want 0.12 (no fee)", detail.USD)
	}

	// Emit the fixture settle vector for the Foundry harness.
	vec := map[string]any{
		"_comment":          "API-07 fixture: 3 agent-built settle payloads (the 4th was declined by budget-window). Emitted by internal/extension TestFixtureE2E; consumed by test/AgentVaultX402Settle.t.sol.",
		"domainName":        "Mock USDT0",
		"domainVersion":     "1",
		"chainId":           uint64(114),
		"verifyingContract": tUSDT0.Hex(),
		"vault":             vaultFrom,
		"machine":           machineAddr.Hex(),
		"to":                vendorTo,
		"value":             "120000",
		"fundingAtomic":     "1000000", // 1.00 USDT0 deposit (API-07)
		"payments":          payloads,
	}
	out, err := json.MarshalIndent(vec, "", "  ")
	if err != nil {
		t.Fatalf("marshal fixture vector: %v", err)
	}
	dir := filepath.Join("..", "..", "..", "test", "vectors")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir vectors: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x402_fixture.json"), append(out, '\n'), 0o644); err != nil {
		t.Fatalf("write fixture vector: %v", err)
	}
}
