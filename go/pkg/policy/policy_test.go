package policy

import (
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// ---- fixtures ---------------------------------------------------------------

const (
	fixtureOwner  = "0xA0A7D885BeC0E9B466AdAbb036B203624b35c788"
	fixtureVault  = "0x9b6D1f3ff6D6f00Bb074E94738d5855defEcf0a1"
	fixtureVendor = "0x2222222222222222222222222222222222222222"
)

// ownerMonitoringPubKey returns a valid uncompressed secp256k1 public key
// string (0x04‖X‖Y) derived from a fixed private key, for the §2 metadata field.
func ownerMonitoringPubKey(t *testing.T) string {
	t.Helper()
	priv, err := crypto.ToECDSA(common.LeftPadBytes(big.NewInt(2).Bytes(), 32))
	if err != nil {
		t.Fatalf("owner-monitoring key: %v", err)
	}
	return "0x" + common.Bytes2Hex(crypto.FromECDSAPub(&priv.PublicKey))
}

// fixtureFields returns the API-07 §2 policy as a mutable field map, so a test
// can override exactly one field and re-serialize to exercise validation.
func fixtureFields(t *testing.T) map[string]any {
	t.Helper()
	credHash := sha256.Sum256([]byte("demo-credential"))
	return map[string]any{
		"ownerAddress":          fixtureOwner,
		"vaultAddress":          fixtureVault,
		"chainId":               114,
		"policyEpoch":           1,
		"credentialHash":        "0x" + common.Bytes2Hex(credHash[:]),
		"ownerMonitoringPubKey": ownerMonitoringPubKey(t),
		"maxPerPayment":         map[string]any{"amount": "0.15", "currency": "USD"},
		"budgetWindow":          map[string]any{"amount": "0.40", "currency": "USD", "seconds": 3600},
		"vendorAllowlist":       []string{fixtureVendor},
		"rateLimit":             map[string]any{"maxPayments": 4, "seconds": 3600},
	}
}

func fixtureJSON(t *testing.T, mutate func(map[string]any)) []byte {
	t.Helper()
	f := fixtureFields(t)
	if mutate != nil {
		mutate(f)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	return b
}

func mustParse(t *testing.T) Policy {
	t.Helper()
	p, err := Parse(fixtureJSON(t, nil))
	if err != nil {
		t.Fatalf("Parse fixture: %v", err)
	}
	return p
}

func usd(t *testing.T, s string) *big.Int {
	t.Helper()
	v, err := ParseUSDAmount(s)
	if err != nil {
		t.Fatalf("ParseUSDAmount(%q): %v", s, err)
	}
	return v
}

// ---- §6.2 conversion + amount parsing ---------------------------------------

func TestParseUSDAmount(t *testing.T) {
	cases := []struct {
		in   string
		want int64 // 1e8 fixed
		bad  bool
	}{
		{in: "0.15", want: 15_000_000},
		{in: "0.40", want: 40_000_000},
		{in: "0.4", want: 40_000_000},
		{in: "1", want: 100_000_000},
		{in: "1.00", want: 100_000_000},
		{in: "123456789", want: 12_345_678_900_000_000},
		{in: "0.123", bad: true},      // >2 fractional digits
		{in: "1234567890", bad: true}, // >9 integer digits
		{in: "", bad: true},
		{in: "abc", bad: true},
		{in: ".5", bad: true},
		{in: "1.", bad: true},
	}
	for _, c := range cases {
		got, err := ParseUSDAmount(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("ParseUSDAmount(%q) = %v, want error", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseUSDAmount(%q): %v", c.in, err)
			continue
		}
		if got.Int64() != c.want {
			t.Errorf("ParseUSDAmount(%q) = %d, want %d", c.in, got.Int64(), c.want)
		}
	}
}

func TestUSDFromAtomic(t *testing.T) {
	// 0.12 USDT0 at 6 decimals -> 0.12 in 1e8 fixed = 12_000_000.
	got, err := USDFromAtomic(big.NewInt(120000), 6)
	if err != nil {
		t.Fatalf("USDFromAtomic: %v", err)
	}
	if got.Int64() != 12_000_000 {
		t.Errorf("USDFromAtomic(120000,6) = %d, want 12000000", got.Int64())
	}

	// 1 atomic unit at 6 decimals -> 100 in 1e8 fixed.
	got, _ = USDFromAtomic(big.NewInt(1), 6)
	if got.Int64() != 100 {
		t.Errorf("USDFromAtomic(1,6) = %d, want 100", got.Int64())
	}

	// 8 decimals -> identity.
	got, _ = USDFromAtomic(big.NewInt(12_000_000), 8)
	if got.Int64() != 12_000_000 {
		t.Errorf("USDFromAtomic(12000000,8) = %d, want 12000000", got.Int64())
	}

	// >8 decimals cannot be represented without division: must error (§6.2).
	if _, err := USDFromAtomic(big.NewInt(1), 9); err == nil {
		t.Errorf("USDFromAtomic(1,9) should error (decimals > 8)")
	}
}

func TestUSD1e8ToString(t *testing.T) {
	cases := map[int64]string{
		12_000_000:  "0.12",
		15_000_000:  "0.15",
		40_000_000:  "0.40",
		100_000_000: "1.00",
		100:         "0.00",
	}
	for v, want := range cases {
		if got := USD1e8ToString(big.NewInt(v)); got != want {
			t.Errorf("USD1e8ToString(%d) = %q, want %q", v, got, want)
		}
	}
}

// ---- §2 schema validation ---------------------------------------------------

func TestParseValidFixture(t *testing.T) {
	p := mustParse(t)
	if p.ChainID != 114 {
		t.Errorf("chainId = %d, want 114", p.ChainID)
	}
	if p.PolicyEpoch != 1 {
		t.Errorf("policyEpoch = %d, want 1", p.PolicyEpoch)
	}
	if p.OwnerAddress != common.HexToAddress(fixtureOwner) {
		t.Errorf("ownerAddress mismatch")
	}
	if p.VaultAddress != common.HexToAddress(fixtureVault) {
		t.Errorf("vaultAddress mismatch")
	}
	if p.MaxPerPayment.Int64() != 15_000_000 {
		t.Errorf("maxPerPayment = %d, want 15000000", p.MaxPerPayment.Int64())
	}
	if p.BudgetAmount.Int64() != 40_000_000 {
		t.Errorf("budgetAmount = %d, want 40000000", p.BudgetAmount.Int64())
	}
	if p.BudgetSeconds != 3600 {
		t.Errorf("budgetSeconds = %d, want 3600", p.BudgetSeconds)
	}
	if p.RateMaxPayments != 4 {
		t.Errorf("rateMaxPayments = %d, want 4", p.RateMaxPayments)
	}
	if len(p.VendorAllowlist) != 1 || p.VendorAllowlist[0] != common.HexToAddress(fixtureVendor) {
		t.Errorf("vendorAllowlist mismatch: %v", p.VendorAllowlist)
	}
	credHash := sha256.Sum256([]byte("demo-credential"))
	if p.CredentialHash != credHash {
		t.Errorf("credentialHash mismatch")
	}
	if len(p.OwnerMonitoringPubKey) != 65 || p.OwnerMonitoringPubKey[0] != 0x04 {
		t.Errorf("ownerMonitoringPubKey not a 65-byte uncompressed key")
	}
}

func TestParseRejectsUnknownField(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) { m["extra"] = "nope" })
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted an unknown top-level field")
	}
}

func TestParseRejectsUnknownNestedField(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) {
		m["rateLimit"] = map[string]any{"maxPayments": 4, "seconds": 3600, "burst": 2}
	})
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted an unknown nested field")
	}
}

func TestParseRejectsBadChainId(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) { m["chainId"] = 1 })
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted chainId != 114")
	}
}

func TestParseRejectsMissingRule(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) { delete(m, "budgetWindow") })
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted a policy missing budgetWindow")
	}
}

func TestParseRejectsEmptyAllowlist(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) { m["vendorAllowlist"] = []string{} })
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted an empty vendorAllowlist (minItems 1)")
	}
}

func TestParseRejectsOversizeAllowlist(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) {
		list := make([]string, 33)
		for i := range list {
			list[i] = fixtureVendor
		}
		m["vendorAllowlist"] = list
	})
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted a vendorAllowlist over 32 items")
	}
}

func TestParseRejectsBadAddress(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) { m["vaultAddress"] = "0xnothex" })
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted a malformed vaultAddress")
	}
}

func TestParseRejectsBadOwnerMonitoringPubKey(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) { m["ownerMonitoringPubKey"] = "0x05" + "aa" })
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted a malformed ownerMonitoringPubKey")
	}
}

func TestParseRejectsBadAmount(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) {
		m["maxPerPayment"] = map[string]any{"amount": "0.123", "currency": "USD"}
	})
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted an amount with >2 fractional digits")
	}
}

func TestParseRejectsBadCurrency(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) {
		m["maxPerPayment"] = map[string]any{"amount": "0.15", "currency": "EUR"}
	})
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted currency != USD")
	}
}

func TestParseRejectsZeroEpoch(t *testing.T) {
	b := fixtureJSON(t, func(m map[string]any) { m["policyEpoch"] = 0 })
	if _, err := Parse(b); err == nil {
		t.Errorf("Parse accepted policyEpoch < 1")
	}
}

// ---- ENC-04 deployment binding ----------------------------------------------

func TestMatchesDeployment(t *testing.T) {
	p := mustParse(t)
	owner := common.HexToAddress(fixtureOwner)
	vault := common.HexToAddress(fixtureVault)

	if err := p.MatchesDeployment(owner, vault, 114); err != nil {
		t.Errorf("MatchesDeployment(correct) = %v, want nil", err)
	}
	if err := p.MatchesDeployment(common.HexToAddress("0xdead"), vault, 114); err == nil {
		t.Errorf("MatchesDeployment accepted a wrong owner")
	}
	if err := p.MatchesDeployment(owner, common.HexToAddress("0xdead"), 114); err == nil {
		t.Errorf("MatchesDeployment accepted a wrong vault")
	}
	if err := p.MatchesDeployment(owner, vault, 1); err == nil {
		t.Errorf("MatchesDeployment accepted a wrong chainId")
	}
}

// ---- ENC-09 credential authentication ---------------------------------------

func TestCredentialMatches(t *testing.T) {
	hash := sha256.Sum256([]byte("demo-credential"))
	if !CredentialMatches("demo-credential", hash) {
		t.Errorf("CredentialMatches rejected the correct credential")
	}
	if CredentialMatches("wrong", hash) {
		t.Errorf("CredentialMatches accepted a wrong credential")
	}
}

// ---- ENC-13 inclusive-boundary rule checks ----------------------------------

func eval(t *testing.T, p Policy, payTo common.Address, usdStr string, c *Counters) Decision {
	t.Helper()
	return p.Evaluate(PaymentEval{PayTo: payTo, USD1e8: usd(t, usdStr)}, c, time.Unix(1_000_000, 0))
}

func TestAllowlistBoundary(t *testing.T) {
	p := mustParse(t)
	// In the allowlist: passes.
	if d := eval(t, p, common.HexToAddress(fixtureVendor), "0.12", NewCounters()); !d.Allowed {
		t.Errorf("allowlisted vendor declined: %v", d.FailedRuleIDs)
	}
	// Not in the allowlist: fails, records vendor-allowlist.
	d := eval(t, p, common.HexToAddress("0x3333333333333333333333333333333333333333"), "0.12", NewCounters())
	if d.Allowed {
		t.Errorf("non-allowlisted vendor allowed")
	}
	if !hasRule(d, RuleVendorAllowlist) {
		t.Errorf("expected %s in %v", RuleVendorAllowlist, d.FailedRuleIDs)
	}
}

func TestMaxPerPaymentBoundary(t *testing.T) {
	p := mustParse(t)
	vendor := common.HexToAddress(fixtureVendor)
	// usd == maxPerPayment (0.15) passes (inclusive).
	if d := eval(t, p, vendor, "0.15", NewCounters()); !d.Allowed {
		t.Errorf("usd == maxPerPayment should pass: %v", d.FailedRuleIDs)
	}
	// Just over (0.16) fails, records max-per-payment.
	d := eval(t, p, vendor, "0.16", NewCounters())
	if d.Allowed || !hasRule(d, RuleMaxPerPayment) {
		t.Errorf("usd just over maxPerPayment should fail max-per-payment: allowed=%v rules=%v", d.Allowed, d.FailedRuleIDs)
	}
}

func TestBudgetWindowBoundary(t *testing.T) {
	p := mustParse(t)
	vendor := common.HexToAddress(fixtureVendor)
	now := time.Unix(1_000_000, 0)

	// Pre-load the window with 0.28 so that windowSum+usd == 0.40 exactly passes.
	c := NewCounters()
	c.RecordIssuance(usd(t, "0.28"), now)
	if d := p.Evaluate(PaymentEval{PayTo: vendor, USD1e8: usd(t, "0.12")}, c, now); !d.Allowed {
		t.Errorf("windowSum+usd == budget should pass (inclusive): %v", d.FailedRuleIDs)
	}

	// windowSum+usd just over budget fails, records budget-window.
	c2 := NewCounters()
	c2.RecordIssuance(usd(t, "0.29"), now)
	d := p.Evaluate(PaymentEval{PayTo: vendor, USD1e8: usd(t, "0.12")}, c2, now)
	if d.Allowed || !hasRule(d, RuleBudgetWindow) {
		t.Errorf("windowSum+usd just over budget should fail budget-window: allowed=%v rules=%v", d.Allowed, d.FailedRuleIDs)
	}
}

func TestRateLimitBoundary(t *testing.T) {
	p := mustParse(t) // rateLimit.maxPayments == 4
	vendor := common.HexToAddress(fixtureVendor)
	now := time.Unix(1_000_000, 0)

	// windowCount+1 == 4 passes (inclusive): pre-load 3 issuances.
	c := NewCounters()
	for i := 0; i < 3; i++ {
		c.RecordIssuance(usd(t, "0.01"), now)
	}
	if d := p.Evaluate(PaymentEval{PayTo: vendor, USD1e8: usd(t, "0.01")}, c, now); !d.Allowed {
		t.Errorf("windowCount+1 == max should pass (inclusive): %v", d.FailedRuleIDs)
	}

	// windowCount+1 == 5 fails, records rate-limit: pre-load 4 issuances.
	c2 := NewCounters()
	for i := 0; i < 4; i++ {
		c2.RecordIssuance(usd(t, "0.01"), now)
	}
	d := p.Evaluate(PaymentEval{PayTo: vendor, USD1e8: usd(t, "0.01")}, c2, now)
	if d.Allowed || !hasRule(d, RuleRateLimit) {
		t.Errorf("windowCount+1 over max should fail rate-limit: allowed=%v rules=%v", d.Allowed, d.FailedRuleIDs)
	}
}

// ---- ENC-14 fixed order + multi-rule failure recording ----------------------

func TestFixedOrderMultiFailure(t *testing.T) {
	p := mustParse(t)
	now := time.Unix(1_000_000, 0)

	// A request that fails all four rules at once:
	//  - payTo not in allowlist
	//  - usd (0.20) > maxPerPayment (0.15)
	//  - windowSum(0.35)+usd(0.20) > budget (0.40)
	//  - windowCount+1 (5) > rate max (4)
	c := NewCounters()
	c.RecordIssuance(usd(t, "0.10"), now)
	c.RecordIssuance(usd(t, "0.10"), now)
	c.RecordIssuance(usd(t, "0.10"), now)
	c.RecordIssuance(usd(t, "0.05"), now)

	d := p.Evaluate(PaymentEval{
		PayTo:  common.HexToAddress("0x4444444444444444444444444444444444444444"),
		USD1e8: usd(t, "0.20"),
	}, c, now)

	if d.Allowed {
		t.Fatalf("expected decline")
	}
	want := []string{RuleVendorAllowlist, RuleMaxPerPayment, RuleBudgetWindow, RuleRateLimit}
	if len(d.FailedRuleIDs) != len(want) {
		t.Fatalf("failedRuleIds = %v, want %v", d.FailedRuleIDs, want)
	}
	for i := range want {
		if d.FailedRuleIDs[i] != want[i] {
			t.Fatalf("failedRuleIds order = %v, want %v", d.FailedRuleIDs, want)
		}
	}
}

// ---- ENC-15/16 counter update at issuance, no decrement on expiry -----------

func TestRecordIssuanceUpdatesCounters(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	c := NewCounters()
	c.RecordIssuance(usd(t, "0.12"), now)
	c.RecordIssuance(usd(t, "0.12"), now)

	if got := c.WindowSum(3600, now); got.Int64() != 24_000_000 {
		t.Errorf("WindowSum = %d, want 24000000", got.Int64())
	}
	if got := c.WindowCount(3600, now); got != 2 {
		t.Errorf("WindowCount = %d, want 2", got)
	}
}

func TestNoDecrementOnUnsettledExpiry(t *testing.T) {
	// ENC-16: an issued Authorization that expires unsettled (its 300s validity
	// lapses) must NOT return budget. With a budget window far larger than the
	// auth validity, the issued amount remains counted.
	now := time.Unix(1_000_000, 0)
	c := NewCounters()
	c.RecordIssuance(usd(t, "0.12"), now)

	// 301s later — the auth would have expired unsettled, but the 3600s budget
	// window still holds the issuance.
	later := now.Add(301 * time.Second)
	if got := c.WindowSum(3600, later); got.Int64() != 12_000_000 {
		t.Errorf("WindowSum after unsettled expiry = %d, want 12000000 (no give-back)", got.Int64())
	}
}

func TestWindowPrunesOnRead(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	c := NewCounters()
	c.RecordIssuance(usd(t, "0.12"), now)

	// Beyond the window: the entry ages out.
	later := now.Add(3601 * time.Second)
	if got := c.WindowSum(3600, later); got.Sign() != 0 {
		t.Errorf("WindowSum past window = %d, want 0", got.Int64())
	}
	if got := c.WindowCount(3600, later); got != 0 {
		t.Errorf("WindowCount past window = %d, want 0", got)
	}
}

func TestResetClearsCounters(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	c := NewCounters()
	c.RecordIssuance(usd(t, "0.12"), now)
	c.Reset()
	if c.WindowSum(3600, now).Sign() != 0 || c.WindowCount(3600, now) != 0 {
		t.Errorf("Reset did not clear counters")
	}
}

// ---- API-07 end-to-end (pure): first three pass, fourth fails budget-window --

func TestAPI07FourthDeclinesBudgetWindow(t *testing.T) {
	p := mustParse(t)
	vendor := common.HexToAddress(fixtureVendor)
	now := time.Unix(1_000_000, 0)
	c := NewCounters()

	for i := 1; i <= 3; i++ {
		d := p.Evaluate(PaymentEval{PayTo: vendor, USD1e8: usd(t, "0.12")}, c, now)
		if !d.Allowed {
			t.Fatalf("payment %d declined, want allow: %v", i, d.FailedRuleIDs)
		}
		c.RecordIssuance(usd(t, "0.12"), now) // ENC-15 update at issuance
	}

	// Fourth: windowSum (0.36) + 0.12 = 0.48 > 0.40 budget; everything else passes.
	d := p.Evaluate(PaymentEval{PayTo: vendor, USD1e8: usd(t, "0.12")}, c, now)
	if d.Allowed {
		t.Fatalf("fourth payment allowed, want decline")
	}
	if len(d.FailedRuleIDs) != 1 || d.FailedRuleIDs[0] != RuleBudgetWindow {
		t.Fatalf("fourth decline failedRuleIds = %v, want [%s] (single cause)", d.FailedRuleIDs, RuleBudgetWindow)
	}
}

func hasRule(d Decision, id string) bool {
	for _, r := range d.FailedRuleIDs {
		if r == id {
			return true
		}
	}
	return false
}
