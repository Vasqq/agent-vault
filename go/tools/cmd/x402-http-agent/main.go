// x402-http-agent drives the AgentVault agent against a REAL, unmodified x402
// HTTP server (Flare's reference scripts/x402/server.ts): it fetches a protected
// resource, receives a standard HTTP 402 Payment Required with the `accepts`
// terms, requests a payment from the Vault's enclave for exactly those terms,
// decrypts the machine-signed EIP-3009 authorization (go/pkg/x402), builds the
// standard base64 X-PAYMENT header, and re-requests the resource with it. The
// server verifies + settles through the SAME on-chain X402Facilitator → token
// transferWithAuthorization → the Vault's EIP-1271 isValidSignature, and returns
// the paid data. This is the full end-to-end "the agent pays a standard x402
// endpoint" run (402 → X-PAYMENT → data), non-custodially.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/x402"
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

var instructionFee = big.NewInt(1_000_000_000_000)

// The 402 `accepts` entry (§4) the reference server advertises.
type acceptEntry struct {
	Scheme            string `json:"scheme"`
	Network           string `json:"network"`
	MaxAmountRequired string `json:"maxAmountRequired"`
	Resource          string `json:"resource"`
	PayTo             string `json:"payTo"`
	Asset             string `json:"asset"`
	MaxTimeoutSeconds int    `json:"maxTimeoutSeconds"`
	Extra             struct {
		TokenAddress       string `json:"tokenAddress"`
		FacilitatorAddress string `json:"facilitatorAddress"`
		ChainID            int    `json:"chainId"`
	} `json:"extra"`
}

type paymentRequired struct {
	X402Version string        `json:"x402Version"`
	Accepts     []acceptEntry `json:"accepts"`
}

// serverPayload is the reference server's expected X-PAYMENT JSON (it carries an
// explicit `token` field alongside the standard EIP-3009 authorization).
type serverPayload struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Token       string `json:"token"`
	Value       string `json:"value"`
	ValidAfter  string `json:"validAfter"`
	ValidBefore string `json:"validBefore"`
	Nonce       string `json:"nonce"`
	V           uint8  `json:"v"`
	R           string `json:"r"`
	S           string `json:"s"`
}

const vaultABI = `[
 {"type":"function","name":"setPolicy","stateMutability":"payable","inputs":[{"name":"blob","type":"bytes"}],"outputs":[]},
 {"type":"function","name":"requestPayment","stateMutability":"payable","inputs":[{"name":"encReq","type":"bytes"}],"outputs":[{"name":"instructionId","type":"bytes32"}]},
 {"type":"function","name":"balance","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint256"}]},
 {"type":"function","name":"activeMachine","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"address"}]},
 {"type":"function","name":"policyEpoch","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint64"}]}
]`

const tokenABI = `[
 {"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"name":"a","type":"address"}],"outputs":[{"name":"","type":"uint256"}]},
 {"type":"function","name":"DOMAIN_SEPARATOR","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"bytes32"}]}
]`

func main() {
	af := flag.String("a", "../../config/coston2/deployed-addresses.json", "deployed addresses file")
	cf := flag.String("c", "https://coston2-api.flare.network/ext/C/rpc", "chain node url")
	pf := flag.String("proxy", "http://localhost:6674", "extension proxy url")
	serverF := flag.String("server", "http://localhost:3402", "x402 HTTP server base URL")
	pathF := flag.String("path", "/api/premium-data", "the protected resource path")
	vaultF := flag.String("vault", "", "AgentVault address (required)")
	usdt0F := flag.String("usdt0", "", "SettlementUSDT0 token address (required)")
	credF := flag.String("credential", "demo-credential", "the Agent credential secret")
	maxPerF := flag.String("max", "0.15", "policy maxPerPayment (USD)")
	budgetF := flag.String("budget", "0.40", "policy budget window amount (USD)")
	rateF := flag.Int("rate", 4, "policy rate limit (max payments in the window)")
	tokenNameF := flag.String("token-name", "Mock USDT0", "settlement token EIP-712 domain name (§3)")
	tokenVersionF := flag.String("token-version", "1", "settlement token EIP-712 domain version (§3)")
	flag.Parse()

	if *vaultF == "" || *usdt0F == "" {
		logger.Fatal("--vault and --usdt0 are required")
	}
	vault := common.HexToAddress(*vaultF)
	usdt0 := common.HexToAddress(*usdt0F)

	s, err := support.DefaultSupport(*af, *cf)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	owner := crypto.PubkeyToAddress(s.Prv.PublicKey)
	ctx := context.Background()

	vAbi, _ := abi.JSON(strings.NewReader(vaultABI))
	tAbi, _ := abi.JSON(strings.NewReader(tokenABI))
	vaultC := bind.NewBoundContract(vault, vAbi, s.ChainClient, s.ChainClient, s.ChainClient)
	tokenC := bind.NewBoundContract(usdt0, tAbi, s.ChainClient, s.ChainClient, s.ChainClient)

	newOpts := func() *bind.TransactOpts {
		o, err := bind.NewKeyedTransactorWithChainID(s.Prv, s.ChainID)
		if err != nil {
			fccutils.FatalWithCause(err)
		}
		return o
	}
	send := func(opts *bind.TransactOpts, method string, args ...interface{}) *types.Receipt {
		tx, err := vaultC.Transact(opts, method, args...)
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
	uintView := func(c *bind.BoundContract, method string, args ...interface{}) *big.Int {
		var out []interface{}
		if err := c.Call(&bind.CallOpts{Context: ctx}, &out, method, args...); err != nil {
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

	logger.Infof("=== AgentVault × standard x402 HTTP endpoint (402 → X-PAYMENT → data) ===")

	// --- Step 0: enclave key + identity/domain closure --------------------------
	teeInfo, err := fccutils.TeeInfo(*pf)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("fetch /info: %w", err))
	}
	encPub, err := teetypes.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	machineAddr := crypto.PubkeyToAddress(*encPub)
	if am := activeMachine(); machineAddr != am {
		fccutils.FatalWithCause(fmt.Errorf("/info teeId %s != activeMachine %s — re-pin", machineAddr.Hex(), am.Hex()))
	}
	dom := authz.EIP712Domain{Name: *tokenNameF, Version: *tokenVersionF, ChainID: s.ChainID, VerifyingContract: usdt0}
	agentSep, _ := dom.Separator()
	var chainSepOut []interface{}
	if err := tokenC.Call(&bind.CallOpts{Context: ctx}, &chainSepOut, "DOMAIN_SEPARATOR"); err != nil {
		fccutils.FatalWithCause(err)
	}
	if agentSep != chainSepOut[0].([32]byte) {
		fccutils.FatalWithCause(fmt.Errorf("token-domain mismatch — every isValidSignature would reject"))
	}
	logger.Infof("Step 0: teeId == activeMachine (%s); token-domain aligned", machineAddr.Hex())

	// --- Step 1: GET the protected resource → expect HTTP 402 -------------------
	resURL := strings.TrimRight(*serverF, "/") + *pathF
	logger.Infof("Step 1: GET %s (no payment) → expecting HTTP 402", resURL)
	status, body, _ := httpGet(resURL, "")
	if status != http.StatusPaymentRequired {
		fccutils.FatalWithCause(fmt.Errorf("expected 402, got %d: %s", status, string(body)))
	}
	var pr paymentRequired
	if err := json.Unmarshal(body, &pr); err != nil {
		fccutils.FatalWithCause(fmt.Errorf("parse 402 body: %w", err))
	}
	if len(pr.Accepts) == 0 {
		fccutils.FatalWithCause(fmt.Errorf("402 carried no `accepts` terms"))
	}
	adv := pr.Accepts[0]
	tokenAddr := common.HexToAddress(adv.Extra.TokenAddress)
	payTo := common.HexToAddress(adv.PayTo)
	price, ok := new(big.Int).SetString(adv.MaxAmountRequired, 10)
	if !ok {
		fccutils.FatalWithCause(fmt.Errorf("bad maxAmountRequired %q", adv.MaxAmountRequired))
	}
	logger.Infof("  402 terms: scheme=%s network=%s price=%s payTo=%s resource=%s token=%s",
		adv.Scheme, adv.Network, price, payTo.Hex(), adv.Resource, tokenAddr.Hex())
	if tokenAddr != usdt0 {
		fccutils.FatalWithCause(fmt.Errorf("402 token %s != our vault's settlement token %s", tokenAddr.Hex(), usdt0.Hex()))
	}

	// --- Step 2: SET_POLICY for exactly these terms (fresh epoch) ---------------
	// The 402's payTo must be in the allowlist and price within maxPerPayment.
	omPriv, omPub := genKeypair()
	epoch := vaultEpoch() + 1
	logger.Infof("Step 2: SET_POLICY (epoch %d): allowlist=[%s], maxPerPayment %s, budget %s, rate %d",
		epoch, payTo.Hex(), *maxPerF, *budgetF, *rateF)
	blob := eciesEnc(encPub, buildPolicyJSON(owner, vault, epoch, *credF, omPub, payTo, *maxPerF, *budgetF, *rateF))
	spOpts := newOpts()
	spOpts.Value = instructionFee
	spInstr, err := instructionIDFromReceipt(s, send(spOpts, "setPolicy", blob))
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	spResp, err := fccutils.ActionResult(*pf, spInstr)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	if spResp.Result.Status != 1 {
		fccutils.FatalWithCause(fmt.Errorf("enclave rejected SET_POLICY: %s", spResp.Result.Log))
	}
	logger.Infof("  policy accepted; policyEpoch = %d", vaultEpoch())
	_ = omPriv // owner-monitor key (unused on the success path)

	// --- Step 3: request a payment from the enclave for the 402 terms -----------
	logger.Infof("Step 3: Vault.requestPayment for the 402 resource")
	reqID := random32()
	replyPriv, replyPub := genKeypair()
	reqJSON := buildRequestJSON(*credF, reqID, epoch, replyPub, payTo, usdt0, price, adv.Resource)
	roOpts := newOpts()
	roOpts.Value = instructionFee
	instrID, err := instructionIDFromReceipt(s, send(roOpts, "requestPayment", eciesEnc(encPub, reqJSON)))
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	resp, err := fccutils.ActionResult(*pf, instrID)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	if resp.Result.Status != 1 {
		fccutils.FatalWithCause(fmt.Errorf("enclave declined the payment (log %q)", resp.Result.Log))
	}

	// --- Step 4: agent decrypts + builds the standard X-PAYMENT header ----------
	auth, sig, err := x402.DecryptReply(resp.Result.Data, replyPriv)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	terms, err := x402.SelectTerms([]x402.PaymentTerms{{
		Scheme: adv.Scheme, Network: adv.Network, Asset: tokenAddr, PayTo: payTo,
		MaxAmountRequired: price, Resource: adv.Resource, MaxTimeoutSeconds: adv.MaxTimeoutSeconds,
	}}, x402.Config{Scheme: "exact", Network: adv.Network, Asset: tokenAddr})
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("SelectTerms: %w", err))
	}
	resHash := crypto.Keccak256Hash([]byte(adv.Resource))
	p, err := x402.VerifyAndBuild(auth, sig, terms, machineAddr, dom, reqID, resHash, epoch)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("VerifyAndBuild: %w", err))
	}
	// The reference server expects the payload to also carry `token`.
	header, err := encodeServerXPayment(p, tokenAddr)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	logger.Infof("Step 4: built X-PAYMENT (value=%s, from=%s→%s)", p.Value, p.From, p.To)

	// --- Step 5: re-GET the resource WITH the X-PAYMENT header -------------------
	vaultBefore := uintView(vaultC, "balance")
	payeeBefore := uintView(tokenC, "balanceOf", payTo)
	logger.Infof("Step 5: GET %s WITH X-PAYMENT → server verifies + settles", resURL)
	status2, body2, respHdr := httpGet(resURL, header)
	if status2 != http.StatusOK {
		fccutils.FatalWithCause(fmt.Errorf("paid GET returned %d: %s", status2, string(body2)))
	}
	// Give the chain a moment; read the settled balances.
	time.Sleep(2 * time.Second)
	vaultAfter := uintView(vaultC, "balance")
	payeeAfter := uintView(tokenC, "balanceOf", payTo)

	settleTx := "(no X-Payment-Response header)"
	if xr := respHdr.Get("X-Payment-Response"); xr != "" {
		if raw, err := base64.StdEncoding.DecodeString(xr); err == nil {
			var pr2 struct {
				PaymentID       string `json:"paymentId"`
				TransactionHash string `json:"transactionHash"`
				Settled         bool   `json:"settled"`
			}
			if json.Unmarshal(raw, &pr2) == nil {
				settleTx = pr2.TransactionHash
			}
		}
	}

	logger.Infof("=== PAID — the agent paid a standard x402 endpoint end-to-end ===")
	logger.Infof("  settle tx (server → facilitator): %s", settleTx)
	logger.Infof("  Vault.balance  %s → %s (−%s)", vaultBefore, vaultAfter, new(big.Int).Sub(vaultBefore, vaultAfter))
	logger.Infof("  payee balance  %s → %s (+%s)", payeeBefore, payeeAfter, new(big.Int).Sub(payeeAfter, payeeBefore))
	logger.Infof("  resource data: %s", string(body2))

	if new(big.Int).Sub(vaultBefore, vaultAfter).Cmp(price) != 0 {
		fccutils.FatalWithCause(fmt.Errorf("vault debit != price %s (fee slipped in?)", price))
	}
	logger.Infof("RESULT: 402 → X-PAYMENT → data; exactly %s settled vault→payee via the reference server, no fee.", price)
}

func encodeServerXPayment(p x402.PaymentPayload, token common.Address) (string, error) {
	sp := serverPayload{
		From: p.From, To: p.To, Token: token.Hex(), Value: p.Value,
		ValidAfter: p.ValidAfter, ValidBefore: p.ValidBefore, Nonce: p.Nonce, V: p.V, R: p.R, S: p.S,
	}
	b, err := json.Marshal(sp)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func httpGet(url, xPayment string) (int, []byte, http.Header) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if xPayment != "" {
		req.Header.Set("X-PAYMENT", xPayment)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("GET %s: %w", url, err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body, resp.Header
}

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
	b, _ := json.Marshal(m)
	return b
}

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
	b, _ := json.Marshal(m)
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
		fccutils.FatalWithCause(err)
	}
	return ct
}

func instructionIDFromReceipt(s *support.Support, r *types.Receipt) (common.Hash, error) {
	for _, lg := range r.Logs {
		if ev, err := s.TeeVerification.ParseTeeInstructionsSent(*lg); err == nil {
			return ev.InstructionId, nil
		}
	}
	return common.Hash{}, fmt.Errorf("no TeeInstructionsSent event in receipt %s", r.TxHash.Hex())
}

func random32() [32]byte {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return b
}
