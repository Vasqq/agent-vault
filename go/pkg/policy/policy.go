// Package policy implements the enclave's private four-rule spending policy:
// the §2 closed schema (parse + validate), the §6.2 deterministic USDT0→USD
// conversion, and the ENC-12/13/14 rule engine (inclusive boundaries, fixed
// order, multi-cause recording) with the ENC-15/16 issuance counters.
//
// It is deliberately pure and I/O-free so every rule boundary is unit-testable
// in isolation. The extension handler wires decryption, credential auth, epoch
// checks, signing, and result encryption around it.
package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

// Rule identifiers recorded in the owner-facing refusal detail (ENC-14/18) and
// surfaced in the §12 demo ("failed rule: budget-window").
const (
	RuleVendorAllowlist = "vendor-allowlist"
	RuleMaxPerPayment   = "max-per-payment"
	RuleBudgetWindow    = "budget-window"
	RuleRateLimit       = "rate-limit"
)

// usdScale is the 1e8 fixed-point scale all USD values are carried in.
var usdScale = big.NewInt(100_000_000)

var (
	reAddress = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
	reHash32  = regexp.MustCompile(`^0x[0-9a-fA-F]{64}$`)
	rePubKey  = regexp.MustCompile(`^0x04[0-9a-fA-F]{128}$`)
	reAmount  = regexp.MustCompile(`^\d{1,9}(\.\d{1,2})?$`)
)

// Policy is a validated §2 policy: machine-populated metadata plus the four
// Owner-configured rules. Monetary rule values are 1e8-fixed USD.
type Policy struct {
	OwnerAddress          common.Address
	VaultAddress          common.Address
	ChainID               int64
	PolicyEpoch           uint64
	CredentialHash        [32]byte
	OwnerMonitoringPubKey []byte // uncompressed secp256k1 (65 bytes, 0x04‖X‖Y)

	MaxPerPayment   *big.Int // 1e8 fixed USD
	BudgetAmount    *big.Int // 1e8 fixed USD
	BudgetSeconds   int64
	VendorAllowlist []common.Address
	RateMaxPayments int64
	RateSeconds     int64
}

// ParseUSDAmount parses a §2 USD amount string (1–9 integer digits, ≤2
// fractional digits) into 1e8 fixed point.
func ParseUSDAmount(s string) (*big.Int, error) {
	if !reAmount.MatchString(s) {
		return nil, fmt.Errorf("invalid USD amount %q", s)
	}
	intPart := s
	fracPart := ""
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			intPart, fracPart = s[:i], s[i+1:]
			break
		}
	}
	// pad the fractional part to exactly 2 digits (hundredths).
	for len(fracPart) < 2 {
		fracPart += "0"
	}
	whole, ok := new(big.Int).SetString(intPart, 10)
	if !ok {
		return nil, fmt.Errorf("invalid USD amount %q", s)
	}
	hundredths, ok := new(big.Int).SetString(fracPart, 10)
	if !ok {
		return nil, fmt.Errorf("invalid USD amount %q", s)
	}
	// value_1e8 = whole*1e8 + hundredths*1e6
	out := new(big.Int).Mul(whole, usdScale)
	out.Add(out, new(big.Int).Mul(hundredths, big.NewInt(1_000_000)))
	return out, nil
}

// USDFromAtomic converts an atomic USDT0 value to 1e8-fixed USD per §6.2:
// usd_1e8 = valueAtomic × 10^(8 − usdt0Decimals), defined only for decimals ≤ 8
// (so the conversion needs no division or rounding).
func USDFromAtomic(valueAtomic *big.Int, usdt0Decimals int) (*big.Int, error) {
	if usdt0Decimals < 0 || usdt0Decimals > 8 {
		return nil, fmt.Errorf("unsupported USDT0 decimals %d (§6.2 requires ≤ 8)", usdt0Decimals)
	}
	factor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(8-usdt0Decimals)), nil)
	return new(big.Int).Mul(valueAtomic, factor), nil
}

// USD1e8ToString renders a 1e8-fixed USD value as a "d.dd" string for the
// owner-facing refusal detail.
func USD1e8ToString(v *big.Int) string {
	whole := new(big.Int).Quo(v, usdScale)
	rem := new(big.Int).Rem(v, usdScale)
	hundredths := new(big.Int).Quo(rem, big.NewInt(1_000_000))
	return fmt.Sprintf("%s.%02d", whole.String(), hundredths.Int64())
}

// ---- §2 schema ---------------------------------------------------------------

type amountJSON struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

type budgetJSON struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	Seconds  int64  `json:"seconds"`
}

type rateJSON struct {
	MaxPayments int64 `json:"maxPayments"`
	Seconds     int64 `json:"seconds"`
}

// policyJSON mirrors the §2 schema. Required fields are pointers so absence is
// distinguishable from a zero value; the decoder rejects unknown fields.
type policyJSON struct {
	OwnerAddress          *string     `json:"ownerAddress"`
	VaultAddress          *string     `json:"vaultAddress"`
	ChainID               *int64      `json:"chainId"`
	PolicyEpoch           *uint64     `json:"policyEpoch"`
	CredentialHash        *string     `json:"credentialHash"`
	OwnerMonitoringPubKey *string     `json:"ownerMonitoringPubKey"`
	MaxPerPayment         *amountJSON `json:"maxPerPayment"`
	BudgetWindow          *budgetJSON `json:"budgetWindow"`
	VendorAllowlist       *[]string   `json:"vendorAllowlist"`
	RateLimit             *rateJSON   `json:"rateLimit"`
}

// Parse decodes and validates a §2 Policy JSON against the closed schema.
// Unknown fields (top-level or nested) and any field failing its pattern/range
// make the policy invalid.
func Parse(b []byte) (Policy, error) {
	var zero Policy
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var pj policyJSON
	if err := dec.Decode(&pj); err != nil {
		return zero, fmt.Errorf("policy JSON: %w", err)
	}
	if dec.More() {
		return zero, fmt.Errorf("policy JSON: trailing data after object")
	}

	// Presence of every required field.
	if pj.OwnerAddress == nil || pj.VaultAddress == nil || pj.ChainID == nil ||
		pj.PolicyEpoch == nil || pj.CredentialHash == nil || pj.OwnerMonitoringPubKey == nil ||
		pj.MaxPerPayment == nil || pj.BudgetWindow == nil || pj.VendorAllowlist == nil ||
		pj.RateLimit == nil {
		return zero, fmt.Errorf("policy missing a required §2 field")
	}

	if !reAddress.MatchString(*pj.OwnerAddress) {
		return zero, fmt.Errorf("ownerAddress not an address")
	}
	if !reAddress.MatchString(*pj.VaultAddress) {
		return zero, fmt.Errorf("vaultAddress not an address")
	}
	if *pj.ChainID != 114 {
		return zero, fmt.Errorf("chainId must be 114, got %d", *pj.ChainID)
	}
	if *pj.PolicyEpoch < 1 {
		return zero, fmt.Errorf("policyEpoch must be ≥ 1")
	}
	if !reHash32.MatchString(*pj.CredentialHash) {
		return zero, fmt.Errorf("credentialHash not a 32-byte hash")
	}
	if !rePubKey.MatchString(*pj.OwnerMonitoringPubKey) {
		return zero, fmt.Errorf("ownerMonitoringPubKey not an uncompressed secp256k1 key")
	}

	maxPer, err := parseUSDObject(pj.MaxPerPayment.Amount, pj.MaxPerPayment.Currency)
	if err != nil {
		return zero, fmt.Errorf("maxPerPayment: %w", err)
	}
	budget, err := parseUSDObject(pj.BudgetWindow.Amount, pj.BudgetWindow.Currency)
	if err != nil {
		return zero, fmt.Errorf("budgetWindow: %w", err)
	}
	if err := checkSeconds(pj.BudgetWindow.Seconds); err != nil {
		return zero, fmt.Errorf("budgetWindow.seconds: %w", err)
	}
	if err := checkSeconds(pj.RateLimit.Seconds); err != nil {
		return zero, fmt.Errorf("rateLimit.seconds: %w", err)
	}
	if pj.RateLimit.MaxPayments < 1 || pj.RateLimit.MaxPayments > 10000 {
		return zero, fmt.Errorf("rateLimit.maxPayments out of range")
	}

	list := *pj.VendorAllowlist
	if len(list) < 1 || len(list) > 32 {
		return zero, fmt.Errorf("vendorAllowlist must have 1–32 items, got %d", len(list))
	}
	allow := make([]common.Address, len(list))
	for i, a := range list {
		if !reAddress.MatchString(a) {
			return zero, fmt.Errorf("vendorAllowlist[%d] not an address", i)
		}
		allow[i] = common.HexToAddress(a)
	}

	var credHash [32]byte
	copy(credHash[:], common.FromHex(*pj.CredentialHash))

	return Policy{
		OwnerAddress:          common.HexToAddress(*pj.OwnerAddress),
		VaultAddress:          common.HexToAddress(*pj.VaultAddress),
		ChainID:               *pj.ChainID,
		PolicyEpoch:           *pj.PolicyEpoch,
		CredentialHash:        credHash,
		OwnerMonitoringPubKey: common.FromHex(*pj.OwnerMonitoringPubKey),
		MaxPerPayment:         maxPer,
		BudgetAmount:          budget,
		BudgetSeconds:         pj.BudgetWindow.Seconds,
		VendorAllowlist:       allow,
		RateMaxPayments:       pj.RateLimit.MaxPayments,
		RateSeconds:           pj.RateLimit.Seconds,
	}, nil
}

func parseUSDObject(amount, currency string) (*big.Int, error) {
	if currency != "USD" {
		return nil, fmt.Errorf("currency must be USD")
	}
	return ParseUSDAmount(amount)
}

func checkSeconds(s int64) error {
	if s < 1 || s > 2592000 {
		return fmt.Errorf("must be in [1, 2592000], got %d", s)
	}
	return nil
}

// MatchesDeployment enforces the ENC-04 deployment binding: the policy's owner,
// vault, and chain must equal this deployment.
func (p Policy) MatchesDeployment(owner, vault common.Address, chainID int64) error {
	if p.OwnerAddress != owner {
		return fmt.Errorf("policy ownerAddress != deployment owner")
	}
	if p.VaultAddress != vault {
		return fmt.Errorf("policy vaultAddress != deployment vault")
	}
	if p.ChainID != chainID {
		return fmt.Errorf("policy chainId != deployment chainId")
	}
	return nil
}

// CredentialMatches reports whether SHA-256(credential) equals credentialHash
// (ENC-09). The credential is hashed exactly as the UTF-8 bytes carried in the
// request; the Dashboard/SDK produce the digest the same way (DASH-08).
func CredentialMatches(credential string, credentialHash [32]byte) bool {
	got := sha256.Sum256([]byte(credential))
	return got == credentialHash
}

// ---- ENC-12/13/14 rule engine -----------------------------------------------

// PaymentEval is a single request reduced to the two values the rules read: the
// vendor and the 1e8-fixed USD amount.
type PaymentEval struct {
	PayTo  common.Address
	USD1e8 *big.Int
}

// Decision is the outcome of Evaluate. When Allowed is false, FailedRuleIDs
// lists every failed rule in fixed order (ENC-14).
type Decision struct {
	Allowed       bool
	FailedRuleIDs []string
}

// Evaluate applies the four rules with inclusive boundaries (ENC-13) in the
// fixed order allowlist → max-per-payment → budget-window → rate-limit (ENC-14),
// recording every failed rule. It is read-only; issuance counters are updated
// separately (ENC-15) only when a request is authorized.
func (p Policy) Evaluate(ev PaymentEval, c *Counters, now time.Time) Decision {
	var failed []string

	// 1. allowlist
	if !containsAddress(p.VendorAllowlist, ev.PayTo) {
		failed = append(failed, RuleVendorAllowlist)
	}
	// 2. max-per-payment: usd ≤ maxPerPayment
	if ev.USD1e8.Cmp(p.MaxPerPayment) > 0 {
		failed = append(failed, RuleMaxPerPayment)
	}
	// 3. budget-window: windowSum + usd ≤ budgetAmount
	windowSum := c.WindowSum(p.BudgetSeconds, now)
	if new(big.Int).Add(windowSum, ev.USD1e8).Cmp(p.BudgetAmount) > 0 {
		failed = append(failed, RuleBudgetWindow)
	}
	// 4. rate-limit: windowCount + 1 ≤ maxPayments
	if int64(c.WindowCount(p.RateSeconds, now))+1 > p.RateMaxPayments {
		failed = append(failed, RuleRateLimit)
	}

	return Decision{Allowed: len(failed) == 0, FailedRuleIDs: failed}
}

func containsAddress(list []common.Address, a common.Address) bool {
	for _, x := range list {
		if x == a {
			return true
		}
	}
	return false
}

// ---- ENC-15/16 issuance counters --------------------------------------------

type budgetEntry struct {
	usd *big.Int
	ts  int64
}

// Counters hold the in-memory rolling budget and rate lists (§5). They are
// updated at issuance (ENC-15), pruned by time on read, and never decremented
// when an issued Authorization later expires unsettled (ENC-16).
type Counters struct {
	budget []budgetEntry
	rate   []int64
}

func NewCounters() *Counters { return &Counters{} }

// RecordIssuance appends one authorized payment to both rolling lists (ENC-15).
func (c *Counters) RecordIssuance(usd *big.Int, now time.Time) {
	c.budget = append(c.budget, budgetEntry{usd: new(big.Int).Set(usd), ts: now.Unix()})
	c.rate = append(c.rate, now.Unix())
}

// WindowSum prunes budget entries older than windowSeconds and returns the sum
// of the remainder (1e8-fixed USD).
func (c *Counters) WindowSum(windowSeconds int64, now time.Time) *big.Int {
	cutoff := now.Unix() - windowSeconds
	kept := c.budget[:0]
	sum := new(big.Int)
	for _, e := range c.budget {
		if e.ts > cutoff {
			kept = append(kept, e)
			sum.Add(sum, e.usd)
		}
	}
	c.budget = kept
	return sum
}

// WindowCount prunes rate entries older than windowSeconds and returns the
// number that remain.
func (c *Counters) WindowCount(windowSeconds int64, now time.Time) int {
	cutoff := now.Unix() - windowSeconds
	kept := c.rate[:0]
	for _, ts := range c.rate {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	c.rate = kept
	return len(kept)
}

// Reset clears both counters (ENC-06, on policy acceptance).
func (c *Counters) Reset() {
	c.budget = nil
	c.rate = nil
}
