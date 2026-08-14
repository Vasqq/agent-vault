// vault-demo drives the canonical AgentVault "fourth-declines" demo (API-07) on
// Coston2 through the live FCC path:
//
//	deposit 1.00 USDT0 → Vault.setPolicy(fixture) → four Vault.requestPayment
//	rounds. For each round the pinned TEE machine decrypts the request, evaluates
//	the private four-rule policy, and — when it passes — builds and machine-signs
//	a §3 PaymentAuthorization and encrypts it to the round's Reply Key. The driver
//	decrypts it and calls Vault.settle (USDT0 moves). The first three 0.12 payments
//	settle; the fourth reaches 0.48 attempted spend and is declined by ONLY the
//	private budget-window rule. The agent sees a flat decline; the driver (playing
//	the Owner-monitor) decrypts the owner-only ENC-18 detail naming "budget-window".
//
// The signer is the registered activeMachine, so the stack is SIMULATED but the
// identity closure is real (G4). It is the one-command way for a human to watch
// the North Star promise — "a spending budget, not a payment key" — on-chain.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"strings"

	"sign-extension/pkg/authz"
	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/support"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/flare-foundation/go-flare-common/pkg/logger"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// instructionFee is the §6.1 instruction fee forwarded with setPolicy and
// requestPayment, matching the tools' DefaultFee.
var instructionFee = big.NewInt(1_000_000_000_000)

// authTuple mirrors the Solidity PaymentAuthorizationLib.PaymentAuthorization
// struct. The abi tags pin each field to its ABI component name so go-ethereum
// packs the tuple deterministically (field-name capitalisation differs, e.g.
// chainId→ChainID, so the tags are load-bearing).
type authTuple struct {
	Profile      [32]byte       `abi:"profile"`
	Vault        common.Address `abi:"vault"`
	ChainID      *big.Int       `abi:"chainId"`
	To           common.Address `abi:"to"`
	Value        *big.Int       `abi:"value"`
	ResourceHash [32]byte       `abi:"resourceHash"`
	RequestID    [32]byte       `abi:"requestId"`
	ValidAfter   *big.Int       `abi:"validAfter"`
	ValidBefore  *big.Int       `abi:"validBefore"`
	Nonce        [32]byte       `abi:"nonce"`
	PolicyEpoch  uint64         `abi:"policyEpoch"`
}

func toTuple(a authz.PaymentAuthorization) authTuple {
	return authTuple{
		Profile: a.Profile, Vault: a.Vault, ChainID: a.ChainID, To: a.To, Value: a.Value,
		ResourceHash: a.ResourceHash, RequestID: a.RequestID, ValidAfter: a.ValidAfter,
		ValidBefore: a.ValidBefore, Nonce: a.Nonce, PolicyEpoch: a.PolicyEpoch,
	}
}

const vaultABI = `[
 {"type":"function","name":"deposit","stateMutability":"nonpayable","inputs":[{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"setPolicy","stateMutability":"payable","inputs":[{"name":"blob","type":"bytes"}],"outputs":[]},
 {"type":"function","name":"requestPayment","stateMutability":"payable","inputs":[{"name":"encReq","type":"bytes"}],"outputs":[{"name":"instructionId","type":"bytes32"}]},
 {"type":"function","name":"settle","stateMutability":"nonpayable","inputs":[
   {"name":"auth","type":"tuple","components":[
     {"name":"profile","type":"bytes32"},{"name":"vault","type":"address"},{"name":"chainId","type":"uint256"},
     {"name":"to","type":"address"},{"name":"value","type":"uint256"},{"name":"resourceHash","type":"bytes32"},
     {"name":"requestId","type":"bytes32"},{"name":"validAfter","type":"uint256"},{"name":"validBefore","type":"uint256"},
     {"name":"nonce","type":"bytes32"},{"name":"policyEpoch","type":"uint64"}]},
   {"name":"sig","type":"bytes"}],"outputs":[]},
 {"type":"function","name":"balance","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint256"}]},
 {"type":"function","name":"paused","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"bool"}]},
 {"type":"function","name":"activeMachine","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"address"}]},
 {"type":"function","name":"policyEpoch","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint64"}]}
]`

const tokenABI = `[
 {"type":"function","name":"mint","stateMutability":"nonpayable","inputs":[{"name":"to","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"approve","stateMutability":"nonpayable","inputs":[{"name":"spender","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[{"name":"","type":"bool"}]},
 {"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"name":"a","type":"address"}],"outputs":[{"name":"","type":"uint256"}]},
 {"type":"function","name":"decimals","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint8"}]}
]`

func main() {
	af := flag.String("a", "../../config/coston2/deployed-addresses.json", "deployed addresses file")
	cf := flag.String("c", "https://coston2-api.flare.network/ext/C/rpc", "chain node url")
	pf := flag.String("proxy", "http://localhost:6674", "extension proxy url")
	vaultF := flag.String("vault", "", "AgentVault address (required)")
	usdt0F := flag.String("usdt0", "", "USDT0 token address (required)")
	toF := flag.String("to", "", "vendor payTo address (required)")
	resourceF := flag.String("resource", "https://api.example.com/v1/report", "the paid resource string")
	credF := flag.String("credential", "demo-credential", "the Agent credential secret")
	valueF := flag.String("value", "120000", "payment value in atomic USDT0 units (6 decimals)")
	depositF := flag.String("deposit", "1000000", "USDT0 to mint+deposit before the run (atomic units)")
	maxPerF := flag.String("max", "0.15", "policy maxPerPayment (USD)")
	budgetF := flag.String("budget", "0.40", "policy budget window amount (USD)")
	rateF := flag.Int("rate", 4, "policy rate limit (max payments in the window)")
	roundsF := flag.Int("rounds", 4, "number of payment attempts")
	mintF := flag.Bool("mint", true, "mint the deposit to the owner first (mock USDT0)")
	flag.Parse()

	if *vaultF == "" || *usdt0F == "" || *toF == "" {
		logger.Fatal("--vault, --usdt0 and --to are required")
	}
	vault := common.HexToAddress(*vaultF)
	usdt0 := common.HexToAddress(*usdt0F)
	to := common.HexToAddress(*toF)
	value, ok := new(big.Int).SetString(*valueF, 10)
	if !ok {
		logger.Fatalf("bad --value %q", *valueF)
	}
	deposit, ok := new(big.Int).SetString(*depositF, 10)
	if !ok {
		logger.Fatalf("bad --deposit %q", *depositF)
	}

	s, err := support.DefaultSupport(*af, *cf)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	owner := crypto.PubkeyToAddress(s.Prv.PublicKey)
	ctx := context.Background()

	vAbi, err := abi.JSON(strings.NewReader(vaultABI))
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	tAbi, err := abi.JSON(strings.NewReader(tokenABI))
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	vaultC := bind.NewBoundContract(vault, vAbi, s.ChainClient, s.ChainClient, s.ChainClient)
	tokenC := bind.NewBoundContract(usdt0, tAbi, s.ChainClient, s.ChainClient, s.ChainClient)

	newOpts := func() *bind.TransactOpts {
		o, err := bind.NewKeyedTransactorWithChainID(s.Prv, s.ChainID)
		if err != nil {
			fccutils.FatalWithCause(err)
		}
		return o
	}
	send := func(c *bind.BoundContract, opts *bind.TransactOpts, method string, args ...interface{}) *types.Receipt {
		tx, err := c.Transact(opts, method, args...)
		if err != nil {
			fccutils.FatalWithCause(fmt.Errorf("%s: %w", method, err))
		}
		r, err := bind.WaitMined(ctx, s.ChainClient, tx)
		if err != nil {
			fccutils.FatalWithCause(err)
		}
		if r.Status != 1 {
			fccutils.FatalWithCause(fmt.Errorf("%s reverted, tx %s", method, r.TxHash.Hex()))
		}
		logger.Infof("  %s mined: %s", method, r.TxHash.Hex())
		return r
	}
	tokenBal := func(a common.Address) *big.Int {
		var out []interface{}
		if err := tokenC.Call(&bind.CallOpts{Context: ctx}, &out, "balanceOf", a); err != nil {
			fccutils.FatalWithCause(err)
		}
		return out[0].(*big.Int)
	}
	vaultBalance := func() *big.Int {
		var out []interface{}
		if err := vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "balance"); err != nil {
			fccutils.FatalWithCause(err)
		}
		return out[0].(*big.Int)
	}
	vaultEpoch := func() uint64 {
		var out []interface{}
		if err := vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "policyEpoch"); err != nil {
			fccutils.FatalWithCause(err)
		}
		return out[0].(uint64)
	}
	activeMachine := func() common.Address {
		var out []interface{}
		if err := vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "activeMachine"); err != nil {
			fccutils.FatalWithCause(err)
		}
		return out[0].(common.Address)
	}

	logger.Infof("=== AgentVault fourth-declines demo (API-07) ===")
	logger.Infof("owner=%s vault=%s usdt0=%s", owner.Hex(), vault.Hex(), usdt0.Hex())

	// --- Step 0: the Enclave public key (ECIES recipient) from the proxy /info --
	logger.Infof("Step 0: fetch the Enclave public key from proxy %s", *pf)
	teeInfo, err := fccutils.TeeInfo(*pf)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("fetch /info: %w", err))
	}
	encPub, err := teetypes.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("parse enclave public key: %w", err))
	}
	teeID := crypto.PubkeyToAddress(*encPub)
	am := activeMachine()
	logger.Infof("  /info teeId = %s | Vault.activeMachine = %s", teeID.Hex(), am.Hex())
	if teeID != am {
		fccutils.FatalWithCause(fmt.Errorf("proxy /info teeId %s != Vault.activeMachine %s — re-pin the machine", teeID.Hex(), am.Hex()))
	}

	// --- Step 1: fund the Vault -------------------------------------------------
	if *mintF {
		logger.Infof("Step 1a: mint %s USDT0 to owner", deposit)
		send(tokenC, newOpts(), "mint", owner, deposit)
	}
	logger.Infof("Step 1b: approve + deposit %s USDT0 into the Vault", deposit)
	send(tokenC, newOpts(), "approve", vault, deposit)
	send(vaultC, newOpts(), "deposit", deposit)
	logger.Infof("  Vault.balance = %s | vendor USDT0 = %s", vaultBalance(), tokenBal(to))

	// --- Step 2: SET_POLICY (the API-07 fixture) --------------------------------
	// The Owner-Monitoring keypair — the driver plays the Owner-monitor and holds
	// its private key to decrypt the owner-only refusal detail (ENC-18).
	omPriv, omPub := genKeypair()
	newEpoch := vaultEpoch() + 1
	policyJSON := buildPolicyJSON(owner, vault, newEpoch, *credF, omPub, to, *maxPerF, *budgetF, *rateF)
	logger.Infof("Step 2: SET_POLICY (epoch %d): maxPerPayment %s, budget %s, allowlist=[%s], rate=%d",
		newEpoch, *maxPerF, *budgetF, to.Hex(), *rateF)
	blob := eciesEnc(encPub, policyJSON)
	spOpts := newOpts()
	spOpts.Value = instructionFee
	spReceipt := send(vaultC, spOpts, "setPolicy", blob)
	spInstr, err := instructionIDFromReceipt(s, spReceipt)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	logger.Infof("  SET_POLICY instructionId = %s; waiting for the Enclave to accept…", spInstr.Hex())
	spResp, err := fccutils.ActionResult(*pf, spInstr)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("fetch SET_POLICY result: %w", err))
	}
	if spResp.Result.Status != 1 {
		fccutils.FatalWithCause(fmt.Errorf("Enclave rejected SET_POLICY (status %d): %s", spResp.Result.Status, spResp.Result.Log))
	}
	logger.Infof("  Enclave accepted policy; Vault.policyEpoch = %d", vaultEpoch())

	// --- Step 3: N payment rounds ----------------------------------------------
	var settleHashes []string
	var declineRound int
	var declineRules []string
	for i := 1; i <= *roundsF; i++ {
		logger.Infof("--- Round %d: 0.12 USDT0 to the vendor ---", i)
		reqID := random32()
		replyPriv, replyPub := genKeypair()
		reqJSON := buildRequestJSON(*credF, reqID, newEpoch, replyPub, to, usdt0, value, *resourceF)
		encReq := eciesEnc(encPub, reqJSON)

		opts := newOpts()
		opts.Value = instructionFee
		receipt := send(vaultC, opts, "requestPayment", encReq)
		instrID, err := instructionIDFromReceipt(s, receipt)
		if err != nil {
			fccutils.FatalWithCause(err)
		}
		resp, err := fccutils.ActionResult(*pf, instrID)
		if err != nil {
			fccutils.FatalWithCause(fmt.Errorf("fetch round %d result: %w", i, err))
		}

		if resp.Result.Status == 1 {
			// The Enclave authorized: decrypt (authBytes, sig) with the Reply Key.
			inner := eciesDec(replyPriv, resp.Result.Data)
			authBytes, sig, err := abiDecodeTwo(inner)
			if err != nil {
				fccutils.FatalWithCause(fmt.Errorf("decode reply payload: %w", err))
			}
			auth, err := authz.DecodeAuthBytes(authBytes)
			if err != nil {
				fccutils.FatalWithCause(err)
			}
			if got := recoverSigner(auth, sig); got != teeID {
				fccutils.FatalWithCause(fmt.Errorf("authorization signer %s != machine %s", got.Hex(), teeID.Hex()))
			}
			beforeV, beforeVendor := vaultBalance(), tokenBal(to)
			sr := send(vaultC, newOpts(), "settle", toTuple(auth), sig)
			settleHashes = append(settleHashes, sr.TxHash.Hex())
			logger.Infof("  SETTLED: Vault.balance %s → %s | vendor %s → %s", beforeV, vaultBalance(), beforeVendor, tokenBal(to))
			continue
		}

		// status 0 → the Agent sees only a flat decline.
		logger.Infof("  AGENT sees: DECLINED (uniform, log=%q) — no reason exposed to the requester", resp.Result.Log)
		if len(resp.Result.Data) > 0 {
			// The Owner-monitor decrypts the ENC-18 detail.
			detail := eciesDec(omPriv, resp.Result.Data)
			var d struct {
				Timestamp     int64    `json:"timestamp"`
				PayTo         string   `json:"payTo"`
				USD           string   `json:"usd"`
				FailedRuleIDs []string `json:"failedRuleIds"`
			}
			if err := json.Unmarshal(detail, &d); err != nil {
				fccutils.FatalWithCause(fmt.Errorf("owner-detail JSON: %w", err))
			}
			logger.Infof("  OWNER-MONITOR decrypts ENC-18 detail: payTo=%s usd=%s failedRules=%v", d.PayTo, d.USD, d.FailedRuleIDs)
			declineRound = i
			declineRules = d.FailedRuleIDs
		} else {
			logger.Warnf("  decline carried no owner-detail (pre-auth/stale/replay refusal, not a policy-rule decline)")
			declineRound = i
		}
	}

	// --- Summary + honest-claim assertions -------------------------------------
	logger.Infof("=== done ===")
	for i, h := range settleHashes {
		logger.Infof("SETTLE %d: %s", i+1, h)
	}
	if len(settleHashes) != 3 {
		fccutils.FatalWithCause(fmt.Errorf("expected 3 settlements, got %d", len(settleHashes)))
	}
	if declineRound != 4 {
		fccutils.FatalWithCause(fmt.Errorf("expected the 4th round to be declined, got round %d", declineRound))
	}
	if len(declineRules) != 1 || declineRules[0] != "budget-window" {
		fccutils.FatalWithCause(fmt.Errorf("expected single-cause budget-window decline, got %v", declineRules))
	}
	logger.Infof("RESULT: first three 0.12 payments settled on-chain; the fourth was declined by ONLY the budget-window rule.")
}

// buildPolicyJSON composes the §2 policy JSON with the API-07 fixture rules.
func buildPolicyJSON(owner, vault common.Address, epoch uint64, credential string, omPub []byte, vendor common.Address, maxPer, budget string, rate int) []byte {
	credHash := sha256.Sum256([]byte(credential))
	m := map[string]any{
		"ownerAddress":          owner.Hex(),
		"vaultAddress":          vault.Hex(),
		"chainId":               114,
		"policyEpoch":           epoch,
		"credentialHash":        "0x" + common.Bytes2Hex(credHash[:]),
		"ownerMonitoringPubKey": "0x" + common.Bytes2Hex(omPub),
		"maxPerPayment":         map[string]any{"amount": maxPer, "currency": "USD"},
		"budgetWindow":          map[string]any{"amount": budget, "currency": "USD", "seconds": 3600},
		"vendorAllowlist":       []string{vendor.Hex()},
		"rateLimit":             map[string]any{"maxPayments": rate, "seconds": 3600},
	}
	b, err := json.Marshal(m)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	return b
}

// buildRequestJSON constructs the plaintext §6.1 REQUEST_PAY request.
func buildRequestJSON(credential string, reqID [32]byte, epoch uint64, replyPub []byte, to, usdt0 common.Address, value *big.Int, resource string) []byte {
	m := map[string]any{
		"credential":  credential,
		"requestId":   common.BytesToHash(reqID[:]).Hex(),
		"policyEpoch": epoch,
		"replyPubKey": "0x" + common.Bytes2Hex(replyPub),
		"payTo":       to.Hex(),
		"valueAtomic": value.String(),
		"asset":       usdt0.Hex(),
		"resource":    resource,
	}
	b, err := json.Marshal(m)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	return b
}

func genKeypair() (*ecdsa.PrivateKey, []byte) {
	k, err := crypto.GenerateKey()
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	return k, crypto.FromECDSAPub(&k.PublicKey)
}

func eciesEnc(pub *ecdsa.PublicKey, plaintext []byte) []byte {
	ct, err := teeutils.Encrypt(plaintext, pub)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("ECIES encrypt: %w", err))
	}
	return ct
}

func eciesDec(priv *ecdsa.PrivateKey, ciphertext []byte) []byte {
	pt, err := teeutils.Decrypt(ciphertext, priv)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("ECIES decrypt: %w", err))
	}
	return pt
}

func instructionIDFromReceipt(s *support.Support, r *types.Receipt) (common.Hash, error) {
	for _, lg := range r.Logs {
		if ev, err := s.TeeVerification.ParseTeeInstructionsSent(*lg); err == nil {
			return ev.InstructionId, nil
		}
	}
	return common.Hash{}, fmt.Errorf("no TeeInstructionsSent event in receipt %s", r.TxHash.Hex())
}

func recoverSigner(a authz.PaymentAuthorization, sig []byte) common.Address {
	digest, err := a.Digest()
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	pub, err := crypto.SigToPub(digest, sig)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	return crypto.PubkeyToAddress(*pub)
}

func random32() [32]byte {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return b
}

// abiDecodeTwo decodes ABI-encoded (bytes, bytes) — the enclave's decrypted
// reply payload envelope of (authBytes, signature).
func abiDecodeTwo(data []byte) ([]byte, []byte, error) {
	if len(data) < 64 {
		return nil, nil, fmt.Errorf("data too short: %d", len(data))
	}
	read := func(off uint64) ([]byte, error) {
		if off+32 > uint64(len(data)) {
			return nil, fmt.Errorf("offset %d out of range", off)
		}
		n := new(big.Int).SetBytes(data[off : off+32]).Uint64()
		if off+32+n > uint64(len(data)) {
			return nil, fmt.Errorf("length %d out of range", n)
		}
		return data[off+32 : off+32+n], nil
	}
	a, err := read(new(big.Int).SetBytes(data[0:32]).Uint64())
	if err != nil {
		return nil, nil, err
	}
	b, err := read(new(big.Int).SetBytes(data[32:64]).Uint64())
	if err != nil {
		return nil, nil, err
	}
	return a, b, nil
}
