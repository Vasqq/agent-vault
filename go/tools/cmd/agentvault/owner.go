// owner.go is Task 1 of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// the three commands a developer runs once to bring their own Vault to
// life — 'agentvault fund <amount>' (ONB-03), 'agentvault policy set …'
// (ONB-04), and 'agentvault credential mint' (ONB-05).
//
// It invents no new crypto or on-chain surface. Every signature, ABI call,
// and encryption scheme here re-authors the same logic
// go/tools/cmd/x402-demo/main.go and go/tools/cmd/mint-credential/main.go
// already prove live on Coston2 — mint→approve→deposit, the §2 policy JSON
// + ECIES-to-the-enclave submission via setPolicy, and the
// 256-bit-credential + sha256(credential) digest. This file is new
// orchestration over go/tools/pkg/support, go/tools/pkg/fccutils, and
// go/pkg/policy (imported, never modified); go/pkg/x402, contracts/, and
// go/internal/extension are untouched.
//
// Each command's on-chain capability is expressed as a small interface
// (funder, policySetter) so its orchestration is unit-testable without a
// live chain — mirroring the seam shape already established by
// go/tools/pkg/agentpay's chainReader and go/tools/cmd/agentvault-gateway's
// relayer.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"sign-extension/pkg/policy"
	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/support"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"

	"github.com/spf13/cobra"
)

// instructionFee is the §6.1 FCC instruction fee 'policy set' forwards with
// setPolicy — matches the tools' DefaultFee, the same constant every other
// instruction-submitting driver in this repo uses (x402-demo, agentvault-
// gateway).
var instructionFee = big.NewInt(1_000_000_000_000)

// reHexAddress/reDigest validate CLI-supplied strings that would otherwise
// silently mangle through common.HexToAddress/hex.DecodeString into a
// DIFFERENT-but-still-validly-shaped value instead of failing loudly — a
// malformed --vendor address becoming the zero address in a live policy
// would silently brick every payment (ONB-02: state the fix, never succeed
// on garbage).
var (
	reHexAddress = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
	reDigest     = regexp.MustCompile(`^0x[0-9a-fA-F]{64}$`)
)

// validateVendorAddress reports whether s is a canonical 0x-prefixed,
// 40-hex-char address string. This cannot be replaced by simply calling
// common.HexToAddress and checking for an error — HexToAddress has none to
// give: it silently left-pads a too-short hex string into a DIFFERENT,
// still validly-shaped 20-byte address rather than failing (e.g.
// "0x00000000000000000000000000000000000bEE", 38 hex chars — a shorthand
// that is fine as a Go common.Address literal in test fixtures, but would
// silently become the WRONG vendor if it ever reached here from a typoed
// --vendor flag). Extracted as its own pure function — not inlined in
// runPolicySetCmd — so it is directly unit-testable without cobra or the
// os.Exit path inside failWith.
func validateVendorAddress(s string) error {
	if !reHexAddress.MatchString(s) {
		return fmt.Errorf("--vendor %q is not a 0x-prefixed 40-hex-char address", s)
	}
	return nil
}

// validateCredentialDigest reports whether s is a well-formed policy
// digest — "0x" + 64 hex chars, the exact shape 'agentvault credential
// mint' prints. Same rationale as validateVendorAddress: extracted so it
// is directly unit-testable.
func validateCredentialDigest(s string) error {
	if !reDigest.MatchString(s) {
		return fmt.Errorf("--credential-digest %q is not \"0x\" + 64 hex chars", s)
	}
	return nil
}

// ---- shared ABI fragments --------------------------------------------------
//
// Each fragment exposes only the methods its command needs — mirrors
// agentvault-gateway's single-method vaultABI (a deliberate, minimal
// capability surface, not an oversight).

const fundTokenABI = `[
 {"type":"function","name":"mint","stateMutability":"nonpayable","inputs":[{"name":"to","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"approve","stateMutability":"nonpayable","inputs":[{"name":"spender","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[{"name":"","type":"bool"}]}
]`

const ownerVaultABI = `[
 {"type":"function","name":"deposit","stateMutability":"nonpayable","inputs":[{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"balance","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint256"}]},
 {"type":"function","name":"setPolicy","stateMutability":"payable","inputs":[{"name":"blob","type":"bytes"}],"outputs":[]},
 {"type":"function","name":"policyEpoch","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint64"}]}
 ,{"type":"function","name":"activeMachine","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"address"}]}
]`

// newOwnerChainHandle dials the chain, loads the Owner key, and wraps them
// in a support.Support — the exact ingredients 'fund' and 'policy set' both
// need. It deliberately calls support.NewSupport (not support.DefaultSupport)
// with an empty &support.Addresses{}: neither command touches any TEE facet
// except TeeVerification.ParseTeeInstructionsSent, which — per
// agentvault-gateway's own documented finding — decodes a log purely from
// its ABI event signature and never compares log.Address to the bound
// contract's own address. That means this CLI needs no deployed-addresses
// JSON file at all (Instance already carries everything else), unlike
// x402-demo's support.DefaultSupport.
func newOwnerChainHandle(rpcURL string, ownerKey *ecdsa.PrivateKey) (*support.Support, error) {
	if ownerKey == nil {
		return nil, fmt.Errorf("Owner key is required")
	}
	chainClient, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", rpcURL, err)
	}
	s, err := support.NewSupport(ownerKey, chainClient, &support.Addresses{})
	if err != nil {
		return nil, fmt.Errorf("build chain support: %w", err)
	}
	return s, nil
}

// send submits method(args...) against contract signed by s.Prv, waits for
// it to mine, and returns the receipt — the shared send helper 'fund' and
// 'policy set' both build on (mirrors x402-demo's own `send` closure and
// agentvault-gateway's chainRelayer.RequestPayment).
func send(ctx context.Context, s *support.Support, contract *bind.BoundContract, value *big.Int, method string, args ...interface{}) (*types.Receipt, error) {
	return sendTracked(ctx, s, contract, value, method, nil, args...)
}

func sendTracked(ctx context.Context, s *support.Support, contract *bind.BoundContract, value *big.Int, method string, submitted func(common.Hash), args ...interface{}) (*types.Receipt, error) {
	opts, err := bind.NewKeyedTransactorWithChainID(s.Prv, s.ChainID)
	if err != nil {
		return nil, err
	}
	if value != nil {
		opts.Value = value
	}
	tx, err := contract.Transact(opts, method, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return waitForSubmittedTransaction(tx, nil, submitted, func(tx *types.Transaction) (*types.Receipt, error) {
		return bind.WaitMined(ctx, s.ChainClient, tx)
	})
}

func waitForSubmittedTransaction(tx *types.Transaction, txErr error, submitted func(common.Hash), wait func(*types.Transaction) (*types.Receipt, error)) (*types.Receipt, error) {
	if txErr != nil {
		return nil, txErr
	}
	if tx == nil {
		return nil, fmt.Errorf("transaction submission returned no transaction")
	}
	if submitted != nil {
		submitted(tx.Hash())
	}
	return wait(tx)
}

// ---- credential mint (ONB-05) ---------------------------------------------

// credentialMintResult is the JSON object 'agentvault credential mint'
// emits: exactly {credential, digest}, mirroring mint-credential's own
// mintOutput shape byte-for-byte.
type credentialMintResult struct {
	Credential string `json:"credential"`
	Digest     string `json:"digest"`
}

func (r credentialMintResult) String() string {
	return fmt.Sprintf(
		"Credential (shown exactly once — store it in your password manager): %s\n"+
			"Policy digest (pass to 'agentvault policy set --credential-digest'): %s",
		r.Credential, r.Digest,
	)
}

// mintCredential generates a fresh credential (64 lowercase hex chars,
// encoding 32 bytes of crypto/rand entropy) and its policy digest,
// "0x"+hex(sha256([]byte(credential))) — re-authored verbatim from
// go/tools/cmd/mint-credential/main.go's mint() (ONB-05 names this exact
// logic). Not imported from that package: mint-credential is its own
// standalone command (package main), not a library this CLI can call into,
// and the brief is explicit that reusing these few lines directly is not a
// crypto duplication.
//
// Pure and offline: crypto/rand + sha256 only. Its signature — no context,
// no RPC client, no URL parameter — means there is no network handle to
// dial through, so it is structurally incapable of making a chain call
// (see TestCredentialMint_NoChainCall in owner_test.go).
func mintCredential() (credential, digest string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("credential mint: generate entropy: %w", err)
	}
	credential = hex.EncodeToString(buf)
	sum := sha256.Sum256([]byte(credential))
	digest = "0x" + hex.EncodeToString(sum[:])
	return credential, digest, nil
}

func runCredentialMintCmd(cmd *cobra.Command, args []string) error {
	credential, digest, err := mintCredential()
	if err != nil {
		failWith(fmt.Sprintf("mint credential: %v", err), "re-run 'agentvault credential mint'")
		return nil
	}
	emit(credentialMintResult{Credential: credential, Digest: digest})
	return nil
}

// ---- fund (ONB-03) ---------------------------------------------------------

// funder is the on-chain capability 'agentvault fund' needs: mint testnet
// USDT0 to the Owner, approve the Vault to pull it, deposit into the Vault,
// and read the Vault's resulting balance (VLT-07: balance() is the live
// USDT0.balanceOf(vault) — the Vault keeps no separate accumulator).
// Production (chainFunder) signs with the Owner key; tests inject a fake —
// no live chain required.
type funder interface {
	Mint(ctx context.Context, amount *big.Int) error
	Approve(ctx context.Context, amount *big.Int) error
	Deposit(ctx context.Context, amount *big.Int) error
	VaultBalance(ctx context.Context) (*big.Int, error)
}

// runFund is ONB-03's orchestration: mint -> approve -> deposit, then
// report the Vault balance immediately before and after. It touches nothing
// beyond f — no dashboard, no HTTP call of its own.
func runFund(ctx context.Context, f funder, amount *big.Int) (pre, post *big.Int, err error) {
	pre, err = f.VaultBalance(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read Vault balance: %w", err)
	}
	if err := f.Mint(ctx, amount); err != nil {
		return nil, nil, fmt.Errorf("mint testnet USDT0: %w", err)
	}
	if err := f.Approve(ctx, amount); err != nil {
		return nil, nil, fmt.Errorf("approve Vault to pull the deposit: %w", err)
	}
	if err := f.Deposit(ctx, amount); err != nil {
		return nil, nil, fmt.Errorf("deposit into Vault: %w", err)
	}
	post, err = f.VaultBalance(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read post-deposit Vault balance: %w", err)
	}
	return pre, post, nil
}

// chainFunder is the production funder: mirrors x402-demo's mint/approve/
// deposit sequence (main.go ~:496-503) against the deployed token + Vault.
type chainFunder struct {
	s      *support.Support
	tokenC *bind.BoundContract
	vaultC *bind.BoundContract
	owner  common.Address
	vault  common.Address
}

func newChainFunder(inst Instance, ownerKey *ecdsa.PrivateKey) (*chainFunder, error) {
	s, err := newOwnerChainHandle(inst.RPCURL, ownerKey)
	if err != nil {
		return nil, err
	}
	tAbi, err := abi.JSON(strings.NewReader(fundTokenABI))
	if err != nil {
		return nil, fmt.Errorf("internal: parse token ABI: %w", err)
	}
	vAbi, err := abi.JSON(strings.NewReader(ownerVaultABI))
	if err != nil {
		return nil, fmt.Errorf("internal: parse vault ABI: %w", err)
	}
	vault := common.HexToAddress(inst.Vault)
	return &chainFunder{
		s:      s,
		tokenC: bind.NewBoundContract(common.HexToAddress(inst.USDT0), tAbi, s.ChainClient, s.ChainClient, s.ChainClient),
		vaultC: bind.NewBoundContract(vault, vAbi, s.ChainClient, s.ChainClient, s.ChainClient),
		owner:  crypto.PubkeyToAddress(s.Prv.PublicKey),
		vault:  vault,
	}, nil
}

// sendOrRevertErr wraps send for callers (fund's three steps) that have no
// legitimate reason to ever revert in normal operation, so — unlike
// chainPolicySetter.SetPolicy, which must distinguish "reverted" as a
// reportable condition (a paused Vault) rather than a bare Go error — a
// non-1 receipt status here is folded straight into the returned error.
func sendOrRevertReceipt(ctx context.Context, s *support.Support, contract *bind.BoundContract, method string, args ...interface{}) (*types.Receipt, error) {
	r, err := send(ctx, s, contract, nil, method, args...)
	return validateSendOrRevertReceipt(method, r, err)
}

func validateSendOrRevertReceipt(method string, r *types.Receipt, err error) (*types.Receipt, error) {
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, fmt.Errorf("%s returned no transaction receipt; transaction outcome is unknown", method)
	}
	if r.Status != 1 {
		return r, fmt.Errorf("%s reverted, tx %s", method, r.TxHash.Hex())
	}
	return r, nil
}

func sendOrRevertErr(ctx context.Context, s *support.Support, contract *bind.BoundContract, method string, args ...interface{}) error {
	_, err := sendOrRevertReceipt(ctx, s, contract, method, args...)
	return err
}

func (c *chainFunder) Mint(ctx context.Context, amount *big.Int) error {
	return sendOrRevertErr(ctx, c.s, c.tokenC, "mint", c.owner, amount)
}

func (c *chainFunder) Approve(ctx context.Context, amount *big.Int) error {
	return sendOrRevertErr(ctx, c.s, c.tokenC, "approve", c.vault, amount)
}

func (c *chainFunder) Deposit(ctx context.Context, amount *big.Int) error {
	return sendOrRevertErr(ctx, c.s, c.vaultC, "deposit", amount)
}

func (c *chainFunder) VaultBalance(ctx context.Context) (*big.Int, error) {
	var out []interface{}
	if err := c.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "balance"); err != nil {
		return nil, err
	}
	return out[0].(*big.Int), nil
}

type fundResult struct {
	AmountUSDT0         string `json:"amountUsdt0"`
	AmountAtomic        string `json:"amountAtomic"`
	BalanceBeforeUSDT0  string `json:"vaultBalanceBeforeUsdt0"`
	BalanceBeforeAtomic string `json:"vaultBalanceBeforeAtomic"`
	BalanceAfterUSDT0   string `json:"vaultBalanceAfterUsdt0"`
	BalanceAfterAtomic  string `json:"vaultBalanceAfterAtomic"`
}

func (r fundResult) String() string {
	return fmt.Sprintf("Vault funded: +%s USDT0 (%s atomic); balance %s USDT0 (%s atomic) -> %s USDT0 (%s atomic)",
		r.AmountUSDT0, r.AmountAtomic, r.BalanceBeforeUSDT0, r.BalanceBeforeAtomic, r.BalanceAfterUSDT0, r.BalanceAfterAtomic)
}

func fundResultFrom(amount, before, after *big.Int) fundResult {
	return fundResult{
		AmountUSDT0: formatUSDT0(amount), AmountAtomic: amount.String(),
		BalanceBeforeUSDT0: formatUSDT0(before), BalanceBeforeAtomic: before.String(),
		BalanceAfterUSDT0: formatUSDT0(after), BalanceAfterAtomic: after.String(),
	}
}

func parseFundCommandAmount(cmd *cobra.Command, args []string) (*big.Int, error) {
	atomic, _ := cmd.Flags().GetBool("atomic")
	return parseUSDT0Amount(args[0], atomic)
}

func runFundCmd(cmd *cobra.Command, args []string) error {
	amount, err := parseFundCommandAmount(cmd, args)
	if err != nil {
		failWith(fmt.Sprintf("invalid amount %q", args[0]),
			err.Error()+"; use 'agentvault fund 1.00', or add --atomic for an intentional legacy atomic amount")
		return nil
	}

	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}

	ownerKey, err := loadOwnerPrivateKeyFromWorkingDirectory()
	if err != nil {
		failWith(fmt.Sprintf("read Owner key: %v", err), "put DEPLOYMENT_PRIVATE_KEY in the private root .env and run 'chmod 600 .env'; do not export or source it")
		return nil
	}
	f, err := newChainFunder(inst, ownerKey)
	if err != nil {
		failWith(fmt.Sprintf("connect to chain: %v", err), "check Instance.RPCURL and the Owner key in the private root .env")
		return nil
	}

	pre, post, err := runFund(cmd.Context(), f, amount)
	if err != nil {
		failWith(fmt.Sprintf("fund Vault: %v", err), "check the Owner key holds C2FLR for gas, then re-run 'agentvault fund'")
		return nil
	}

	emit(fundResultFrom(amount, pre, post))
	return nil
}

// ---- policy set (ONB-04) ---------------------------------------------------

// policyRules is the four Owner-configured §2 rule values 'policy set'
// composes into a Policy — already parsed/validated into concrete types by
// the CLI-flag boundary (runPolicySetCmd), so runPolicySet and
// buildPolicyJSON never have to re-derive an address or a hash from a raw
// string.
type policyRules struct {
	CredentialHash   [32]byte
	MaxPerPaymentUSD string
	BudgetUSD        string
	WindowSeconds    int64
	RateMaxPayments  int64
	Vendors          []common.Address
}

// policySetter is the on-chain capability 'agentvault policy set' needs:
// read the current policyEpoch, and submit an already-ECIES-encrypted
// setPolicy blob, reporting whether the send reverted and which FCC
// instructionId it produced. Mirrors agentvault-gateway's relayer seam
// (go/tools/cmd/agentvault-gateway/main.go) — production
// (chainPolicySetter) signs with the Owner key; tests inject a fake.
type policySetter interface {
	PolicyEpoch(ctx context.Context) (uint64, error)
	ActiveMachine(ctx context.Context) (common.Address, error)
	SetPolicy(ctx context.Context, blob []byte) (instructionID common.Hash, reverted bool, err error)
	// CheckPolicyConsistency mirrors fccutils/registration.go's pre-flight
	// (RegisterNode's fail-fast before RequestFTDCAvailabilityCheck): confirm
	// the FTDC proxy's signing policy isn't out of sync with the on-chain
	// reward epoch before SetPolicy spends gas and the enclave poll can 404
	// "no round" during a rollover. Returns nil when in sync, or when the
	// lookup itself is uncertain (fccutils.CheckFTDCProxyPolicyConsistency's
	// own contract) — only a CONFIRMED mismatch returns a non-nil error.
	CheckPolicyConsistency(ctx context.Context, proxyURL string) error
}

// buildPolicyJSON composes the §2 policy JSON blob — mirrors x402-demo's
// buildPolicyJSON (go/tools/cmd/x402-demo/main.go ~:944-963), generalized
// here for a full vendor allowlist (the CLI's --vendor is repeatable; the
// driver's fixture only ever needed one) and a pre-computed credential
// digest rather than a raw secret, since the CLI keeps 'credential mint'
// and 'policy set' two separate steps (mint-credential's own doc comment:
// the digest, not the secret, is what a policy needs).
func buildPolicyJSON(owner, vault common.Address, chainID int64, epoch uint64, credentialHash [32]byte, ownerMonitorPub []byte, vendors []common.Address, maxPerUSD, budgetUSD string, windowSeconds, rateMax int64) []byte {
	vendorHex := make([]string, len(vendors))
	for i, v := range vendors {
		vendorHex[i] = v.Hex()
	}
	m := map[string]any{
		"ownerAddress":          owner.Hex(),
		"vaultAddress":          vault.Hex(),
		"chainId":               chainID,
		"policyEpoch":           epoch,
		"credentialHash":        "0x" + common.Bytes2Hex(credentialHash[:]),
		"ownerMonitoringPubKey": "0x" + common.Bytes2Hex(ownerMonitorPub),
		"maxPerPayment":         map[string]any{"amount": maxPerUSD, "currency": "USD"},
		"budgetWindow":          map[string]any{"amount": budgetUSD, "currency": "USD", "seconds": windowSeconds},
		"vendorAllowlist":       vendorHex,
		"rateLimit":             map[string]any{"maxPayments": rateMax, "seconds": windowSeconds},
	}
	b, _ := json.Marshal(m) // a map of JSON-safe concrete types; cannot fail
	return b
}

// ownerMonitorKey derives a deterministic ECIES keypair from the Owner's own
// signing key, used only as the policy's required ownerMonitoringPubKey
// field. Deterministic (Keccak256 of a domain-separated seed -> ToECDSA,
// the same mechanism x402-demo's demoMonitorKey uses, keyed off the real
// Owner secret instead of a public demo string) rather than freshly random
// on every call, so re-running 'policy set' doesn't strand an earlier
// decline's owner-only detail behind a key nobody kept, and so a future
// command that needs to decrypt that detail can reproduce the same key with
// no new persisted storage — Instance deliberately holds no secrets (see
// config.go), and this needs none either. SIMULATED-demo scope: the host
// observes everything anyway (§14), so this is not a confidentiality
// mechanism — see the task report's assumption note.
func ownerMonitorKey(ownerPrv *ecdsa.PrivateKey) (*ecdsa.PrivateKey, []byte, error) {
	seed := crypto.Keccak256(append([]byte("agentvault-cli-owner-monitor-v1|"), crypto.FromECDSA(ownerPrv)...))
	k, err := crypto.ToECDSA(seed)
	if err != nil {
		return nil, nil, fmt.Errorf("derive owner-monitor key: %w", err)
	}
	return k, crypto.FromECDSAPub(&k.PublicKey), nil
}

// runPolicySet is ONB-04's orchestration: fetch the enclave's current
// machine public key, compose the closed §2 policy at epoch = current+1,
// ECIES-encrypt it to that key, submit it, and poll until the enclave
// confirms acceptance. Returns the new epoch on success.
func runPolicySet(ctx context.Context, ps policySetter, proxyURL string, owner, vault common.Address, chainID int64, ownerPrv *ecdsa.PrivateKey, rules policyRules) (uint64, error) {
	teeInfo, err := fccutils.TeeInfo(proxyURL)
	if err != nil {
		return 0, fmt.Errorf("fetch enclave public key from %s: %w", proxyURL, err)
	}
	// MachineData.PublicKey, never TeeInfo.PublicKey: the former is the
	// on-chain-registered machine identity that decrypts requestPayment/
	// setPolicy; the latter is a separate attestation/proxy-registration
	// key (the SDK-08 finding — see go/tools/pkg/agentpay's payFixture doc
	// comment for the historical bug this distinction fixes).
	encPub, err := teetypes.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		return 0, fmt.Errorf("parse enclave public key: %w", err)
	}

	_, omPub, err := ownerMonitorKey(ownerPrv)
	if err != nil {
		return 0, err
	}

	epoch, err := ps.PolicyEpoch(ctx)
	if err != nil {
		return 0, fmt.Errorf("read current policyEpoch: %w", err)
	}
	newEpoch := epoch + 1

	plain := buildPolicyJSON(owner, vault, chainID, newEpoch, rules.CredentialHash, omPub, rules.Vendors,
		rules.MaxPerPaymentUSD, rules.BudgetUSD, rules.WindowSeconds, rules.RateMaxPayments)
	// Validate against the real closed schema (go/pkg/policy, ENC's own
	// parser) BEFORE ever encrypting or spending gas — fail fast locally
	// rather than discovering a malformed policy only after the enclave
	// declines it.
	if _, err := policy.Parse(plain); err != nil {
		return 0, fmt.Errorf("composed policy fails the §2 schema: %w", err)
	}

	blob, err := teeutils.Encrypt(plain, encPub)
	if err != nil {
		return 0, fmt.Errorf("ECIES-encrypt policy to the enclave: %w", err)
	}

	// Pre-flight, mirroring fccutils/registration.go:139's fail-fast: if the
	// FTDC proxy's signing policy is out of sync with the on-chain reward
	// epoch (a Coston2 signing-policy rollover), the enclave's later poll for
	// acceptance will 404 "no round". Check before SetPolicy spends gas and
	// advances policyEpoch, instead of discovering the mismatch only after a
	// wasted on-chain tx and a 30s ActionResult poll.
	if err := ps.CheckPolicyConsistency(ctx, proxyURL); err != nil {
		return 0, err
	}

	instrID, reverted, err := ps.SetPolicy(ctx, blob)
	if err != nil {
		return 0, fmt.Errorf("submit setPolicy: %w", err)
	}
	if reverted {
		return 0, fmt.Errorf("setPolicy reverted on-chain (is the Vault paused?)")
	}

	resp, err := fccutils.ActionResult(proxyURL, instrID)
	if err != nil {
		return 0, fmt.Errorf("poll enclave result for setPolicy: %w", err)
	}
	activeMachine, err := ps.ActiveMachine(ctx)
	if err != nil {
		return 0, fmt.Errorf("read current activeMachine: %w", err)
	}
	if _, err := fccutils.VerifyActionResponse(resp, fccutils.VerifyActionResponseOptions{
		ChainID: uint64(chainID), InstructionID: instrID, ActiveMachine: activeMachine,
	}); err != nil {
		return 0, fmt.Errorf("verify policy acceptance: %w", err)
	}
	if resp.Result.Status != 1 {
		return 0, fmt.Errorf("enclave rejected the policy (verified status %d)", resp.Result.Status)
	}

	return newEpoch, nil
}

// chainPolicySetter is the production policySetter: mirrors agentvault-
// gateway's chainRelayer, submitting setPolicy instead of requestPayment.
type chainPolicySetter struct {
	s             *support.Support
	vaultC        *bind.BoundContract
	submitted     bool
	txHash        common.Hash
	instructionID common.Hash
}

func (c *chainPolicySetter) PolicyEpoch(ctx context.Context) (uint64, error) {
	var out []interface{}
	if err := c.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "policyEpoch"); err != nil {
		return 0, err
	}
	return out[0].(uint64), nil
}

func (c *chainPolicySetter) ActiveMachine(ctx context.Context) (common.Address, error) {
	var out []interface{}
	if err := c.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "activeMachine"); err != nil {
		return common.Address{}, err
	}
	return out[0].(common.Address), nil
}

// CheckPolicyConsistency delegates to the same fccutils helper the
// registration path already uses (fccutils/registration.go:139) — c.s is
// the *support.Support this setter was constructed with, so no new chain
// wiring is needed here beyond what chainPolicySetter already holds.
func (c *chainPolicySetter) CheckPolicyConsistency(ctx context.Context, proxyURL string) error {
	return fccutils.CheckFTDCProxyPolicyConsistency(c.s, proxyURL)
}

func (c *chainPolicySetter) SetPolicy(ctx context.Context, blob []byte) (common.Hash, bool, error) {
	r, err := sendTracked(ctx, c.s, c.vaultC, instructionFee, "setPolicy", func(txHash common.Hash) {
		c.submitted = true
		c.txHash = txHash
	}, blob)
	if err != nil {
		return common.Hash{}, false, err
	}
	if r.Status != 1 {
		return common.Hash{}, true, nil
	}
	for _, lg := range r.Logs {
		if ev, err := c.s.TeeVerification.ParseTeeInstructionsSent(*lg); err == nil {
			c.instructionID = ev.InstructionId
			return ev.InstructionId, false, nil
		}
	}
	return common.Hash{}, false, fmt.Errorf("no TeeInstructionsSent event in receipt %s", r.TxHash.Hex())
}

type policySetResult struct {
	PolicyEpoch      uint64   `json:"policyEpoch"`
	MaxPerPaymentUSD string   `json:"maxPerPaymentUsd"`
	BudgetUSD        string   `json:"budgetUsd"`
	WindowSeconds    int64    `json:"windowSeconds"`
	RateMaxPayments  int64    `json:"rateMaxPayments"`
	Vendors          []string `json:"vendorAllowlist"`
}

func (r policySetResult) String() string {
	return fmt.Sprintf(
		"Policy set (epoch %d): max $%s/payment, budget $%s per %ds, rate %d/%ds, %d vendor(s) allowlisted",
		r.PolicyEpoch, r.MaxPerPaymentUSD, r.BudgetUSD, r.WindowSeconds, r.RateMaxPayments, r.WindowSeconds, len(r.Vendors),
	)
}

func runPolicySetCmd(cmd *cobra.Command, args []string) error {
	flags := cmd.Flags()
	maxUSD, _ := flags.GetString("max")
	budgetUSD, _ := flags.GetString("budget")
	seconds, _ := flags.GetInt64("seconds")
	rate, _ := flags.GetInt64("rate")
	vendorFlags, _ := flags.GetStringArray("vendor")
	credDigest, _ := flags.GetString("credential-digest")

	if maxUSD == "" || budgetUSD == "" || rate <= 0 || len(vendorFlags) == 0 || credDigest == "" {
		failWith("policy set requires --max, --budget, --rate, at least one --vendor, and --credential-digest",
			"run 'agentvault credential mint' first to get --credential-digest, then re-run with all required flags")
		return nil
	}
	if err := validateCredentialDigest(credDigest); err != nil {
		failWith(err.Error(), "pass the exact digest printed by 'agentvault credential mint'")
		return nil
	}
	vendors := make([]common.Address, 0, len(vendorFlags))
	for _, v := range vendorFlags {
		if err := validateVendorAddress(v); err != nil {
			failWith(err.Error(), "pass the vendor's payTo address exactly as advertised in its x402 402 response")
			return nil
		}
		vendors = append(vendors, common.HexToAddress(v))
	}
	rawDigest, err := hex.DecodeString(strings.TrimPrefix(credDigest, "0x"))
	if err != nil {
		failWith(fmt.Sprintf("--credential-digest %q: %v", credDigest, err), "pass the exact digest printed by 'agentvault credential mint'")
		return nil
	}
	var credHash [32]byte
	copy(credHash[:], rawDigest)

	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}

	ownerKey, err := loadOwnerPrivateKeyFromWorkingDirectory()
	if err != nil {
		failWith(fmt.Sprintf("read Owner key: %v", err), "put DEPLOYMENT_PRIVATE_KEY in the private root .env and run 'chmod 600 .env'; do not export or source it")
		return nil
	}
	s, err := newOwnerChainHandle(inst.RPCURL, ownerKey)
	if err != nil {
		failWith(fmt.Sprintf("connect to chain: %v", err), "check Instance.RPCURL and the Owner key in the private root .env")
		return nil
	}
	vAbi, err := abi.JSON(strings.NewReader(ownerVaultABI))
	if err != nil {
		failWith(fmt.Sprintf("internal: parse vault ABI: %v", err), "report this as a bug")
		return nil
	}
	vault := common.HexToAddress(inst.Vault)
	ps := &chainPolicySetter{s: s, vaultC: bind.NewBoundContract(vault, vAbi, s.ChainClient, s.ChainClient, s.ChainClient)}
	owner := crypto.PubkeyToAddress(s.Prv.PublicKey)

	newEpoch, err := runPolicySet(cmd.Context(), ps, inst.ProxyURL, owner, vault, inst.ChainID, s.Prv, policyRules{
		CredentialHash:   credHash,
		MaxPerPaymentUSD: maxUSD,
		BudgetUSD:        budgetUSD,
		WindowSeconds:    seconds,
		RateMaxPayments:  rate,
		Vendors:          vendors,
	})
	markerErr := reconcilePolicySetMarker(defaultPolicyTransitionPath(), vault, ps, err)
	if err != nil {
		problem := fmt.Sprintf("set policy: %v", err)
		if markerErr != nil {
			problem += fmt.Sprintf("; record incomplete transition: %v", markerErr)
		}
		failWith(problem, "run 'agentvault status' and 'agentvault doctor'; do not assume enclave policy acceptance after a submitted or timed-out update")
		return nil
	}
	if markerErr != nil {
		failWith(fmt.Sprintf("policy accepted, but clear incomplete-transition marker: %v", markerErr), "inspect ~/.agentvault/policy-transition.json before relying on 'agentvault doctor'")
		return nil
	}

	emit(policySetResult{
		PolicyEpoch: newEpoch, MaxPerPaymentUSD: maxUSD, BudgetUSD: budgetUSD,
		WindowSeconds: seconds, RateMaxPayments: rate, Vendors: vendorFlags,
	})
	return nil
}
