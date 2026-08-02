// x402-demo drives the canonical AgentVault "fourth-declines" demo (API-07) on
// Coston2 through the STANDARD x402 path (v4 pivot) — the agent pays a standard
// x402 / EIP-3009 endpoint non-custodially, with the fund-holding Vault paying as
// an EIP-1271 signer.
//
// It has two settlement transports, selected by -server:
//
//   - FIXTURE (no -server): the driver plays the vendor and settles each round
//     directly through the X402Facilitator (facilitator.settlePayment →
//     token.transferWithAuthorization → the Vault's isValidSignature). This is the
//     original, tested rung; -view plain keeps it byte-identical to x402-demo.sh.
//
//   - SERVER (-server URL, the branded 07-31 arc): the agent drives Flare's
//     UNMODIFIED reference x402 HTTP server end-to-end. For each of the three
//     successes it does a REAL GET → 402 (accepts the advertised terms) → asks the
//     Vault's registered FCC machine to machine-sign the EIP-3009 authorization →
//     builds the standard base64 X-PAYMENT → re-GETs with it → the SERVER verifies
//     and settles through the SAME facilitator (the vendor's own gas) → 200 + the
//     ACTUAL resource data. The fourth GET → 402 is DECLINED at the FCC machine by
//     the private budget-window rule BEFORE any X-PAYMENT is built — so the server
//     never sees a fourth payment; AgentVault bounds the agent independent of the
//     vendor. The Owner then VERIFIES the native FCC result signature (recovered
//     envelope signer == the pinned registered machine) BEFORE decrypting the
//     owner-only blocked-attempt detail (§12 beat 5).
//
// For each passing round the pinned TEE machine decrypts the request, evaluates the
// private four-rule policy, and — when it passes — machine-signs a §3 standard
// EIP-3009 TransferWithAuthorization and encrypts it to the round's Reply Key. The
// AGENT (this driver, via go/pkg/x402) decrypts it, verifies it against the selected
// Payment Terms + the request context, and builds the standard X-PAYMENT. No custom
// Vault.settle and no PaymentAuthorization participate — settlement is stock x402.
// The signer is the registered activeMachine, so the stack is SIMULATED but the
// identity closure is real (G4).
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
	"os"
	"strings"
	"time"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/x402"
	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/support"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/flare-foundation/go-flare-common/pkg/logger"
	csigning "github.com/flare-foundation/go-flare-common/pkg/signing"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// instructionFee is the §6.1 instruction fee forwarded with setPolicy and
// requestPayment, matching the tools' DefaultFee.
var instructionFee = big.NewInt(1_000_000_000_000)

// payloadTuple mirrors X402Facilitator.PaymentPayload. The abi tags pin each
// field to its ABI component name so go-ethereum packs the tuple deterministically.
type payloadTuple struct {
	From        common.Address `abi:"from"`
	To          common.Address `abi:"to"`
	Token       common.Address `abi:"token"`
	Value       *big.Int       `abi:"value"`
	ValidAfter  *big.Int       `abi:"validAfter"`
	ValidBefore *big.Int       `abi:"validBefore"`
	Nonce       [32]byte       `abi:"nonce"`
	V           uint8          `abi:"v"`
	R           [32]byte       `abi:"r"`
	S           [32]byte       `abi:"s"`
}

// facPayload converts the agent's decoded X-PAYMENT payload (string fields, as it
// travels in the base64 header) into the facilitator's PaymentPayload tuple. This
// is the vendor/facilitator side of the standard x402 exchange.
func facPayload(p x402.PaymentPayload, token common.Address) payloadTuple {
	val, _ := new(big.Int).SetString(p.Value, 10)
	va, _ := new(big.Int).SetString(p.ValidAfter, 10)
	vb, _ := new(big.Int).SetString(p.ValidBefore, 10)
	var nonce, r, s [32]byte
	copy(nonce[:], common.HexToHash(p.Nonce).Bytes())
	copy(r[:], common.HexToHash(p.R).Bytes())
	copy(s[:], common.HexToHash(p.S).Bytes())
	return payloadTuple{
		From: common.HexToAddress(p.From), To: common.HexToAddress(p.To), Token: token,
		Value: val, ValidAfter: va, ValidBefore: vb, Nonce: nonce, V: p.V, R: r, S: s,
	}
}

// ---- reference x402 server wire types (§4; the server carries an extra `token`) ---

// acceptEntry is one 402 `accepts` entry the reference server advertises.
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

// The EIP-1271 Vault has NO settle: its interface is deposit/setPolicy/
// requestPayment + the view reads. Settlement is stock x402 (via the facilitator).
const vaultABI = `[
 {"type":"function","name":"deposit","stateMutability":"nonpayable","inputs":[{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"setPolicy","stateMutability":"payable","inputs":[{"name":"blob","type":"bytes"}],"outputs":[]},
 {"type":"function","name":"requestPayment","stateMutability":"payable","inputs":[{"name":"encReq","type":"bytes"}],"outputs":[{"name":"instructionId","type":"bytes32"}]},
 {"type":"function","name":"pause","stateMutability":"nonpayable","inputs":[],"outputs":[]},
 {"type":"function","name":"unpause","stateMutability":"nonpayable","inputs":[],"outputs":[]},
 {"type":"function","name":"withdraw","stateMutability":"nonpayable","inputs":[{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"balance","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint256"}]},
 {"type":"function","name":"paused","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"bool"}]},
 {"type":"function","name":"activeMachine","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"address"}]},
 {"type":"function","name":"policyEpoch","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint64"}]}
]`

const tokenABI = `[
 {"type":"function","name":"mint","stateMutability":"nonpayable","inputs":[{"name":"to","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"approve","stateMutability":"nonpayable","inputs":[{"name":"spender","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[{"name":"","type":"bool"}]},
 {"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"name":"a","type":"address"}],"outputs":[{"name":"","type":"uint256"}]},
 {"type":"function","name":"decimals","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint8"}]},
 {"type":"function","name":"name","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"string"}]},
 {"type":"function","name":"DOMAIN_SEPARATOR","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"bytes32"}]}
]`

const facilitatorABI = `[
 {"type":"function","name":"settlePayment","stateMutability":"nonpayable","inputs":[
   {"name":"payload","type":"tuple","components":[
     {"name":"from","type":"address"},{"name":"to","type":"address"},{"name":"token","type":"address"},
     {"name":"value","type":"uint256"},{"name":"validAfter","type":"uint256"},{"name":"validBefore","type":"uint256"},
     {"name":"nonce","type":"bytes32"},{"name":"v","type":"uint8"},{"name":"r","type":"bytes32"},{"name":"s","type":"bytes32"}]}],
   "outputs":[{"name":"paymentId","type":"bytes32"}]},
 {"type":"function","name":"supportedTokens","stateMutability":"view","inputs":[{"name":"","type":"address"}],"outputs":[{"name":"","type":"bool"}]}
]`

func main() {
	af := flag.String("a", "../../config/coston2/deployed-addresses.json", "deployed addresses file")
	cf := flag.String("c", "https://coston2-api.flare.network/ext/C/rpc", "chain node url")
	pf := flag.String("proxy", "http://localhost:6674", "extension proxy url")
	vaultF := flag.String("vault", "", "AgentVault address (required)")
	usdt0F := flag.String("usdt0", "", "SettlementUSDT0 token address (required)")
	facF := flag.String("facilitator", "", "X402Facilitator address (required)")
	toF := flag.String("to", "", "vendor payTo address (required in fixture mode; derived from the 402 in server mode)")
	resourceF := flag.String("resource", "https://api.example.com/v1/report", "the paid resource string (fixture mode)")
	credF := flag.String("credential", "demo-credential", "the Agent credential secret")
	valueF := flag.String("value", "120000", "payment value in atomic USDT0 units (fixture mode; server mode reads it from the 402)")
	depositF := flag.String("deposit", "1000000", "USDT0 to mint+deposit before the run (atomic units)")
	maxPerF := flag.String("max", "0.15", "policy maxPerPayment (USD)")
	budgetF := flag.String("budget", "0.40", "policy budget window amount (USD)")
	rateF := flag.Int("rate", 4, "policy rate limit (max payments in the window)")
	roundsF := flag.Int("rounds", 4, "number of payment attempts")
	networkF := flag.String("network", "eip155:114", "x402 Payment Terms network id (SDK-01 match, fixture mode)")
	tokenNameF := flag.String("token-name", "Mock USDT0", "settlement token EIP-712 domain name (§3)")
	tokenVersionF := flag.String("token-version", "1", "settlement token EIP-712 domain version (§3)")
	mintF := flag.Bool("mint", true, "mint the deposit to the owner first (mock USDT0)")
	// ---- policy orchestration (pre-live). Defaults keep x402-demo.sh behavior. ----
	setPolicyF := flag.Bool("set-policy", true, "send SET_POLICY as part of the run (default). false = policy already live on the enclave (pre-live); read the epoch, send no instruction, no epoch bump")
	policySetupF := flag.Bool("policy-setup", false, "ONE-TIME setup mode: establish the private policy on the enclave (SET_POLICY with the branded params) and exit; run once after the stack is up + machine pinned")
	monitorSeedF := flag.String("owner-monitor-seed", "agentvault-demo-owner-monitor-v1", "deterministic seed for the owner-monitoring keypair, so a pre-live run shares the key the one-time setup used (SIMULATED demo convenience)")
	// ---- real-HTTP-server flags (docs/DEMO_STORYBOARD.md; the branded 07-31 arc) --
	serverF := flag.String("server", "", "x402 HTTP server base URL (empty = fixture settle via facilitator)")
	pathF := flag.String("path", "/api/premium-data", "the protected resource path on the x402 server")
	// ---- presentation-only flags (docs/DEMO_STORYBOARD.md); default view=plain
	// keeps this driver byte-identical to the tested x402-demo.sh path. -----------
	viewF := flag.String("view", "plain", "output mode: plain (tested operator log) | demo (branded two-view render)")
	agentOutF := flag.String("agent-out", "", "demo Agent view target file (empty = stdout)")
	ownerOutF := flag.String("owner-out", "", "demo Owner view target file (empty = a sibling owner.view)")
	receiptsF := flag.String("receipts", "", "demo: write the on-chain outcome (tx hashes) here for scripts/validate-demo.sh")
	paceMsF := flag.Int("pace-ms", 0, "demo: deliberate pause between beats, milliseconds")
	colorF := flag.Bool("color", true, "demo: ANSI color in the branded views")
	resetF := flag.Bool("reset", false, "demo: withdraw any residual balance + unpause before funding, for an exact 1.00 start")
	beat6F := flag.Bool("beat6", true, "demo: render §12 beat 6 (owner pause → requestPayment reverts → withdraw)")
	flag.Parse()

	serverMode := *serverF != ""

	if *vaultF == "" || *usdt0F == "" || *facF == "" {
		logger.Fatal("--vault, --usdt0 and --facilitator are required")
	}
	if !serverMode && *toF == "" {
		logger.Fatal("--to (vendor payTo) is required in fixture mode; in server mode it is derived from the 402")
	}
	vault := common.HexToAddress(*vaultF)
	usdt0 := common.HexToAddress(*usdt0F)
	facilitator := common.HexToAddress(*facF)
	value, ok := new(big.Int).SetString(*valueF, 10)
	if !ok {
		logger.Fatalf("bad --value %q", *valueF)
	}
	deposit, ok := new(big.Int).SetString(*depositF, 10)
	if !ok {
		logger.Fatalf("bad --deposit %q", *depositF)
	}
	// `to` and `effResource` are the vendor payTo and the resource string; in server
	// mode they come from the real 402 (learned below), not from flags.
	var to common.Address
	if *toF != "" {
		to = common.HexToAddress(*toF)
	}
	effResource := *resourceF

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
	fAbi, err := abi.JSON(strings.NewReader(facilitatorABI))
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	vaultC := bind.NewBoundContract(vault, vAbi, s.ChainClient, s.ChainClient, s.ChainClient)
	tokenC := bind.NewBoundContract(usdt0, tAbi, s.ChainClient, s.ChainClient, s.ChainClient)
	facC := bind.NewBoundContract(facilitator, fAbi, s.ChainClient, s.ChainClient, s.ChainClient)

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
	callAddr := func(c *bind.BoundContract, method string, args ...interface{}) *big.Int {
		var out []interface{}
		if err := c.Call(&bind.CallOpts{Context: ctx}, &out, method, args...); err != nil {
			fccutils.FatalWithCause(err)
		}
		return out[0].(*big.Int)
	}
	tokenBal := func(a common.Address) *big.Int { return callAddr(tokenC, "balanceOf", a) }
	vaultBalance := func() *big.Int { return callAddr(vaultC, "balance") }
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
	isPaused := func() bool {
		var out []interface{}
		if err := vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "paused"); err != nil {
			fccutils.FatalWithCause(err)
		}
		return out[0].(bool)
	}

	// --- Presentation layer (docs/DEMO_STORYBOARD.md) — output only. In plain mode
	// pres stays nil and every guarded call below is skipped, so the tested flow is
	// byte-identical. In demo mode the branded Agent/Owner views render off THIS SAME
	// live run; no payment logic changes. ----------------------------------------
	var pres *presenter
	var reqHashes []string
	if *viewF == "demo" {
		agentW, agentClose := openView(*agentOutF, os.Stdout)
		ownerPath := *ownerOutF
		if ownerPath == "" {
			ownerPath = "owner.view"
		}
		ownerW, ownerClose := openView(ownerPath, os.Stderr)
		defer agentClose()
		defer ownerClose()
		pres = newPresenter(agentW, ownerW, *colorF, time.Duration(*paceMsF)*time.Millisecond)
		pres.banner()
		pres.disclosure()
		pres.tick()
	}

	logger.Infof("=== AgentVault fourth-declines demo (API-07) — STANDARD x402 path (%s) ===",
		map[bool]string{true: "REAL HTTP server", false: "fixture facilitator"}[serverMode])
	logger.Infof("owner=%s vault=%s usdt0=%s facilitator=%s", owner.Hex(), vault.Hex(), usdt0.Hex(), facilitator.Hex())

	// --- Step 0: the Enclave public key + machine-identity closure ---------------
	logger.Infof("Step 0: fetch the Enclave public key from proxy %s", *pf)
	teeInfo, err := fccutils.TeeInfo(*pf)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("fetch /info: %w", err))
	}
	encPub, err := teetypes.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("parse enclave public key: %w", err))
	}
	machineAddr := crypto.PubkeyToAddress(*encPub)
	teeChainID := teeInfo.TeeInfo.ChainID
	am := activeMachine()
	logger.Infof("  /info teeId = %s | Vault.activeMachine = %s", machineAddr.Hex(), am.Hex())
	if machineAddr != am {
		fccutils.FatalWithCause(fmt.Errorf("proxy /info teeId %s != Vault.activeMachine %s — re-pin the machine", machineAddr.Hex(), am.Hex()))
	}

	// Registry cross-check: the signer must be PRODUCTION (status 2). Surfaced in the
	// Owner view so the registered-Flare-machine promise is visible, not implicit.
	// TeeStatus enum (verified MachineManagerFacet): NONE,INITIALIZED,PRODUCTION,... → PRODUCTION==2.
	machineStatus := "UNKNOWN"
	if st, err := s.TeeMachineRegistry.GetTeeMachineStatus(&bind.CallOpts{Context: ctx}, machineAddr); err != nil {
		logger.Warnf("  GetTeeMachineStatus failed: %v (continuing; owner view will show UNKNOWN)", err)
	} else {
		names := []string{"NONE", "INITIALIZED", "PRODUCTION", "SUSPENDED", "PAUSED", "BANNED"}
		if int(st) < len(names) {
			machineStatus = names[st]
		}
		if st != 2 {
			fccutils.FatalWithCause(fmt.Errorf("active machine %s is %s, not PRODUCTION — cannot trust the signer", machineAddr.Hex(), machineStatus))
		}
	}
	logger.Infof("  registry: machine %s status = %s", machineAddr.Hex(), machineStatus)

	// --- Token-domain alignment guard (the live-wiring gotcha) -------------------
	// The enclave signs the EIP-3009 authorization over the settlement TOKEN's
	// EIP-712 domain. If the configured domain (name/version/chainId/verifyingContract)
	// disagrees with the deployed token, isValidSignature rejects every signature.
	// Assert the domain the AGENT will use to verify equals the token's own on-chain
	// DOMAIN_SEPARATOR before any settle.
	dom := authz.EIP712Domain{Name: *tokenNameF, Version: *tokenVersionF, ChainID: s.ChainID, VerifyingContract: usdt0}
	agentSep, err := dom.Separator()
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	var chainSepOut []interface{}
	if err := tokenC.Call(&bind.CallOpts{Context: ctx}, &chainSepOut, "DOMAIN_SEPARATOR"); err != nil {
		fccutils.FatalWithCause(fmt.Errorf("read token DOMAIN_SEPARATOR: %w", err))
	}
	chainSep := chainSepOut[0].([32]byte)
	if agentSep != chainSep {
		fccutils.FatalWithCause(fmt.Errorf(
			"TOKEN-DOMAIN MISMATCH: agent domain separator %#x != token DOMAIN_SEPARATOR() %#x\n"+
				"  agent domain = {name:%q version:%q chainId:%s token:%s}\n"+
				"  every isValidSignature would reject — fix --token-name/--token-version/--usdt0/chainId",
			agentSep, chainSep, *tokenNameF, *tokenVersionF, s.ChainID, usdt0.Hex()))
	}
	logger.Infof("  token-domain OK: agent EIP-712 domain separator == token DOMAIN_SEPARATOR() (%#x)", chainSep)

	// The facilitator must support this token, or settlePayment reverts TokenNotSupported.
	var supOut []interface{}
	if err := facC.Call(&bind.CallOpts{Context: ctx}, &supOut, "supportedTokens", usdt0); err != nil {
		fccutils.FatalWithCause(fmt.Errorf("read facilitator.supportedTokens: %w", err))
	}
	if !supOut[0].(bool) {
		fccutils.FatalWithCause(fmt.Errorf("facilitator %s does not support token %s — call addSupportedToken", facilitator.Hex(), usdt0.Hex()))
	}

	// --- Step 0b (server mode): discover the REAL 402 terms ----------------------
	// A genuine unpaid GET learns the vendor's price, payTo, and token from the
	// unmodified reference server. We allowlist exactly that payTo and price the
	// policy to those terms — nothing is driver-chosen.
	resURL := strings.TrimRight(*serverF, "/") + *pathF
	if serverMode {
		logger.Infof("Step 0b: GET %s (no payment) → learn the real 402 terms", resURL)
		adv := discover402(resURL)
		token402 := common.HexToAddress(adv.Extra.TokenAddress)
		if token402 != usdt0 {
			fccutils.FatalWithCause(fmt.Errorf("402 token %s != our settlement token %s", token402.Hex(), usdt0.Hex()))
		}
		price, ok := new(big.Int).SetString(adv.MaxAmountRequired, 10)
		if !ok {
			fccutils.FatalWithCause(fmt.Errorf("bad 402 maxAmountRequired %q", adv.MaxAmountRequired))
		}
		value = price
		to = common.HexToAddress(adv.PayTo)
		effResource = adv.Resource
		logger.Infof("  402 terms: price=%s (%s USDT0) payTo=%s resource=%s token=%s",
			price, usd6(price), to.Hex(), effResource, token402.Hex())
	}

	// The owner-monitoring keypair is DETERMINISTIC (from the seed), so the one-time
	// policy setup and a later pre-live run derive the SAME key — letting the run
	// decrypt the owner-only refusal detail without re-setting the policy. In the
	// SIMULATED demo the host observes everything anyway (§14), so a fixed demo key is
	// disclosed convenience, not a confidentiality claim.
	omPriv, omPub := demoMonitorKey(*monitorSeedF)

	// --- ONE-TIME policy setup (E2): establish the private policy on the enclave with
	// the branded params, then exit. Run once after the stack is up + machine pinned;
	// re-run if the enclave restarts (policy is in-memory). No funding, no arc. -------
	if *policySetupF {
		if (to == common.Address{}) {
			fccutils.FatalWithCause(fmt.Errorf("-policy-setup requires -to <vendor payTo> (the allowlisted vendor)"))
		}
		setupEpoch := vaultEpoch() + 1
		logger.Infof("policy-setup: SET_POLICY (epoch %d): max %s, budget %s, allowlist=[%s], rate %d, monitor-seed=%q",
			setupEpoch, *maxPerF, *budgetF, to.Hex(), *rateF, *monitorSeedF)
		spOpts := newOpts()
		spOpts.Value = instructionFee
		spInstr, err := instructionIDFromReceipt(s, send(vaultC, spOpts, "setPolicy",
			eciesEnc(encPub, buildPolicyJSON(owner, vault, setupEpoch, *credF, omPub, to, *maxPerF, *budgetF, *rateF))))
		if err != nil {
			fccutils.FatalWithCause(err)
		}
		spResp, err := fccutils.ActionResult(*pf, spInstr)
		if err != nil {
			fccutils.FatalWithCause(err)
		}
		if spResp.Result.Status != 1 {
			fccutils.FatalWithCause(fmt.Errorf("enclave rejected SET_POLICY (status %d): %s", spResp.Result.Status, spResp.Result.Log))
		}
		logger.Infof("policy-setup DONE: Vault.policyEpoch = %d — the branded run can now use -set-policy=false", vaultEpoch())
		return
	}

	// The policy epoch used for the whole arc, computed up front so the prominent
	// owner-only policy block can render at the TOP. Pre-live (-set-policy=false) reads
	// the already-established epoch and sends NO SET_POLICY; otherwise the arc will set
	// a fresh epoch (vaultEpoch()+1).
	newEpoch := vaultEpoch()
	if *setPolicyF {
		newEpoch++
	} else if newEpoch == 0 {
		fccutils.FatalWithCause(fmt.Errorf("-set-policy=false but Vault.policyEpoch == 0 — run ./scripts/x402-policy-setup.sh once first"))
	}

	// --- Demo reset (presentation hygiene, not a beat): guarantee an exact 1.00
	// start so the Owner view and validate-demo.sh read the canonical balance move.
	// Runs BEFORE the tested funding sequence; owner-only, on the owner's own funds.
	if pres != nil && *resetF {
		if isPaused() {
			logger.Infof("reset: unpause the Vault")
			send(vaultC, newOpts(), "unpause")
		}
		if resid := vaultBalance(); resid.Sign() > 0 {
			logger.Infof("reset: withdraw residual %s to reach a 0 base", resid)
			send(vaultC, newOpts(), "withdraw", resid)
		}
	}

	// --- Step 1: fund the Vault --------------------------------------------------
	if *mintF {
		logger.Infof("Step 1a: mint %s USDT0 to owner", deposit)
		send(tokenC, newOpts(), "mint", owner, deposit)
	}
	logger.Infof("Step 1b: approve + deposit %s USDT0 into the Vault", deposit)
	send(tokenC, newOpts(), "approve", vault, deposit)
	send(vaultC, newOpts(), "deposit", deposit)
	vaultStart := vaultBalance()
	vendorStart := tokenBal(to)
	logger.Infof("  Vault.balance = %s | vendor USDT0 = %s", vaultStart, vendorStart)
	if pres != nil {
		// The prominent private-policy block is the OWNER-ONLY tone-setter at the top
		// (D1): the budget the agent can't see or exceed. Rendered before funding/signer.
		pres.ownerPolicyBlock(*maxPerF, *budgetF, "x402-api", *rateF)
		pres.ownerFunded(vaultStart)
		pres.ownerMachine(machineAddr.Hex(), machineStatus, machineAddr == am)
		pres.tick()
		// The Agent's task genuinely needs 4 pulls; the budget-blocked 4th bounds its
		// REAL work (C1). The Agent never sees the policy.
		pres.agentTask(fmt.Sprintf("fetch premium data (%d pulls needed)", *roundsF))
		pres.tick()
	}

	// --- Step 2: the private policy ----------------------------------------------
	if *setPolicyF {
		logger.Infof("Step 2: SET_POLICY (epoch %d): maxPerPayment %s, budget %s, allowlist=[%s], rate=%d",
			newEpoch, *maxPerF, *budgetF, to.Hex(), *rateF)
		blob := eciesEnc(encPub, buildPolicyJSON(owner, vault, newEpoch, *credF, omPub, to, *maxPerF, *budgetF, *rateF))
		spOpts := newOpts()
		spOpts.Value = instructionFee
		spInstr, err := instructionIDFromReceipt(s, send(vaultC, spOpts, "setPolicy", blob))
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
	} else {
		// Pre-live (E1): the branded recording performs NO SET_POLICY. The policy is
		// already established on the enclave (one-time setup); we read the live epoch
		// and send no instruction — no epoch bump.
		logger.Infof("Step 2 (pre-live): private policy already live at epoch %d — skipping SET_POLICY (no instruction, no epoch bump)", newEpoch)
		_ = omPub // the policy carries the SAME deterministic monitor pubkey we hold
	}

	// The agent's terms-driven settlement identity (SDK-01) and the token EIP-712
	// domain the agent verifies the machine signature against (SDK-04).
	cfg := x402.Config{Scheme: "exact", Network: *networkF, Asset: usdt0}
	resHash := crypto.Keccak256Hash([]byte(effResource))
	agentURL := effResource
	if serverMode {
		agentURL = resURL
	}

	// --- Step 3: N payment rounds ------------------------------------------------
	var settleHashes []string
	var httpStatuses []int
	var dataMessages []string
	var declineRound int
	var declineRules []string
	var round4XPaymentBuilt bool
	var envelopeSigner string
	for i := 1; i <= *roundsF; i++ {
		logger.Infof("--- Round %d: %s USDT0 to the vendor ---", i, usd6(value))

		// In server mode each round starts with a REAL unpaid GET → 402, proving the
		// resource is genuinely gated (not narrated) before we ask the Vault.
		if serverMode {
			st, body, _ := httpGet(resURL, "")
			if st != http.StatusPaymentRequired {
				fccutils.FatalWithCause(fmt.Errorf("round %d: expected 402, got %d: %s", i, st, string(body)))
			}
		}
		if pres != nil {
			pres.agentResource(agentURL, value)
			pres.tick()
		}

		reqID := random32()
		replyPriv, replyPub := genKeypair()
		reqJSON := buildRequestJSON(*credF, reqID, newEpoch, replyPub, to, usdt0, value, effResource)
		encReq := eciesEnc(encPub, reqJSON)

		opts := newOpts()
		opts.Value = instructionFee
		receipt := send(vaultC, opts, "requestPayment", encReq)
		reqHashes = append(reqHashes, receipt.TxHash.Hex())
		instrID, err := instructionIDFromReceipt(s, receipt)
		if err != nil {
			fccutils.FatalWithCause(err)
		}
		resp, err := fccutils.ActionResult(*pf, instrID)
		if err != nil {
			fccutils.FatalWithCause(fmt.Errorf("fetch round %d result: %w", i, err))
		}

		if resp.Result.Status == 1 {
			// The AGENT (go/pkg/x402): decrypt the Reply-Key ciphertext to the
			// standard EIP-3009 authorization + machine signature (SDK-04).
			auth, sig, err := x402.DecryptReply(resp.Result.Data, replyPriv)
			if err != nil {
				fccutils.FatalWithCause(fmt.Errorf("round %d DecryptReply: %w", i, err))
			}
			// SDK-01: terms-driven selection, as if from a 402 `accepts` array.
			terms, err := x402.SelectTerms([]x402.PaymentTerms{{
				Scheme: "exact", Network: *networkF, Asset: usdt0, PayTo: to,
				MaxAmountRequired: value, Resource: effResource, MaxTimeoutSeconds: 300,
			}}, cfg)
			if err != nil {
				fccutils.FatalWithCause(fmt.Errorf("round %d SelectTerms: %w", i, err))
			}
			// SDK-04: verify the machine sig recovers to the pinned machine over the
			// token digest, `to`/`value` match terms, and nonce == the context nonce;
			// then build the standard X-PAYMENT payload.
			p, err := x402.VerifyAndBuild(auth, sig, terms, machineAddr, dom, reqID, resHash, newEpoch)
			if err != nil {
				fccutils.FatalWithCause(fmt.Errorf("round %d VerifyAndBuild: %w", i, err))
			}
			if p.Value != value.String() {
				fccutils.FatalWithCause(fmt.Errorf("round %d built value %s != %s (a fee slipped in)", i, p.Value, value))
			}

			var settleTx string
			var beforeV, afterV *big.Int
			snippet := "(fixture: settled via facilitator; no HTTP body)"
			if serverMode {
				// SERVER settles: build the server-compatible X-PAYMENT (adds `token`),
				// re-GET with it; the reference server verifies + relays settlePayment
				// through the SAME facilitator (its own gas), then returns 200 + data.
				header, err := encodeServerXPayment(p, usdt0)
				if err != nil {
					fccutils.FatalWithCause(err)
				}
				logger.Infof("  X-PAYMENT (server): %s", header)
				beforeV = vaultBalance()
				st2, body2, hdr := httpGet(resURL, header)
				if st2 != http.StatusOK {
					fccutils.FatalWithCause(fmt.Errorf("round %d paid GET returned %d: %s", i, st2, string(body2)))
				}
				time.Sleep(2 * time.Second) // let the settle tx mine before reading balances
				afterV = vaultBalance()
				settleTx = parseSettleTx(hdr)
				var msg string
				snippet, msg = serverDataSnippet(body2)
				if msg == "" {
					fccutils.FatalWithCause(fmt.Errorf("round %d: 200 but no resource data returned", i))
				}
				httpStatuses = append(httpStatuses, st2)
				dataMessages = append(dataMessages, msg)
				logger.Infof("  200 + data: %s", strings.TrimSpace(string(body2)))
			} else {
				// FIXTURE: the driver plays the vendor and settles directly through the
				// facilitator. §4 header round-trip proves the honest standard-x402 path.
				header, err := x402.EncodeXPayment(p)
				if err != nil {
					fccutils.FatalWithCause(err)
				}
				logger.Infof("  X-PAYMENT: %s", header)
				p2, err := x402.DecodeXPayment(header)
				if err != nil {
					fccutils.FatalWithCause(err)
				}
				beforeV = vaultBalance()
				sr := send(facC, newOpts(), "settlePayment", facPayload(p2, usdt0))
				settleTx = sr.TxHash.Hex()
				afterV = vaultBalance()
			}
			settleHashes = append(settleHashes, settleTx)
			logger.Infof("  SETTLED (x402): Vault.balance %s → %s | vendor now %s", beforeV, afterV, tokenBal(to))
			if got := new(big.Int).Sub(beforeV, afterV); got.Cmp(value) != 0 {
				fccutils.FatalWithCause(fmt.Errorf("round %d debit %s != %s (a fee slipped in)", i, got, value))
			}
			if pres != nil {
				pres.agentPaid(i, settleTx)
				pres.agentData(snippet, new(big.Int).Mul(big.NewInt(int64(i)), value))
				pres.ownerSettled(i, settleTx, beforeV, afterV)
				pres.tick()
			}
			continue
		}

		// status 0 → the Agent sees only a flat decline (SDK-05). NO X-PAYMENT is
		// built and (server mode) no re-GET is sent — the vendor never sees a 4th
		// payment; the decline is AgentVault's, independent of the vendor.
		declineRound = i
		logger.Infof("  AGENT status: %s (uniform, log=%q) — no reason exposed to the requester",
			x402.MapDeclineReason(x402.ReasonDeclined), resp.Result.Log)
		if pres != nil {
			pres.agentDeclined()
			pres.agentHalted()
			pres.tick()
		}

		// §12 beat 5: the OWNER verifies the NATIVE FCC result signature (recovered
		// envelope signer == the pinned registered machine) BEFORE it decrypts or
		// trusts the owner-only blocked-attempt detail. "No beat requires believing us."
		signer, err := recoverEnvelopeSigner(resp, teeChainID)
		if err != nil {
			fccutils.FatalWithCause(fmt.Errorf("round %d recover FCC envelope signer: %w", i, err))
		}
		if signer != machineAddr {
			fccutils.FatalWithCause(fmt.Errorf("round %d FCC envelope signer %s != pinned machine %s — refusing to trust the result", i, signer.Hex(), machineAddr.Hex()))
		}
		envelopeSigner = signer.Hex()
		logger.Infof("  OWNER verified native FCC result signature: envelope signer %s == pinned machine", signer.Hex())
		if pres != nil {
			pres.ownerVerifiedSignature(signer.Hex())
		}

		if len(resp.Result.Data) > 0 {
			// Only now: the Owner-monitor decrypts the ENC-18 detail.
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
			declineRules = d.FailedRuleIDs
			if pres != nil {
				rule := "budget-window"
				if len(d.FailedRuleIDs) > 0 {
					rule = d.FailedRuleIDs[0]
				}
				// reached = cumulative attempted spend at this round (i × value).
				reached := usd6(new(big.Int).Mul(big.NewInt(int64(i)), value))
				pres.ownerBlocked(reached, *budgetF, rule)
				pres.tick()
			}
		} else {
			logger.Warnf("  decline carried no owner-detail (pre-auth/stale/replay refusal, not a policy-rule decline)")
		}
	}

	// --- Summary + honest-claim assertions ---------------------------------------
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
	if serverMode {
		if len(httpStatuses) != 3 || len(dataMessages) != 3 {
			fccutils.FatalWithCause(fmt.Errorf("expected 3 HTTP 200+data successes, got statuses=%v messages=%d", httpStatuses, len(dataMessages)))
		}
		if round4XPaymentBuilt {
			fccutils.FatalWithCause(fmt.Errorf("a 4th X-PAYMENT was built — the vendor should never see a 4th payment"))
		}
	}
	// Exact settlement, no fee: 3 × value out of the deposit.
	want := new(big.Int).Sub(vaultStart, new(big.Int).Mul(big.NewInt(3), value))
	if got := vaultBalance(); got.Cmp(want) != 0 {
		fccutils.FatalWithCause(fmt.Errorf("Vault.balance = %s, want %s (3×%s, no fee)", got, want, value))
	}
	vendorAfter := tokenBal(to)
	logger.Infof("RESULT: three %s payments settled on-chain via standard x402 (no fee); the fourth was declined by ONLY the budget-window rule. Vault.balance %s → %s.", usd6(value), vaultStart, want)

	// --- §12 beat 6: owner exit (demo view only). Real owner controls — pause makes
	// the next requestPayment revert on-chain (VLT-11), then the owner withdraws the
	// remaining balance in one tx with no off-chain service; unpause leaves the Vault
	// re-runnable. This is additive owner-control demonstration, not settlement. -----
	var pauseTx, withdrawTx string
	if pres != nil && *beat6F {
		logger.Infof("beat6: owner pause()")
		pauseTx = send(vaultC, newOpts(), "pause").TxHash.Hex()
		// Prove the guard: a fresh requestPayment must now revert (it never even
		// submits — EstimateGas reverts "Vault: paused"), i.e. it fails instantly.
		_, probeReplyPub := genKeypair()
		probeReq := eciesEnc(encPub, buildRequestJSON(*credF, random32(), newEpoch, probeReplyPub, to, usdt0, value, effResource))
		probeOpts := newOpts()
		probeOpts.Value = instructionFee
		if _, err := vaultC.Transact(probeOpts, "requestPayment", probeReq); err == nil {
			fccutils.FatalWithCause(fmt.Errorf("beat6: requestPayment did NOT revert while paused — pause guard broken"))
		}
		logger.Infof("beat6: requestPayment reverted while paused (instant fail), as required")
		pres.ownerPause()
		pres.tick()
		rem := vaultBalance()
		withdrawTx = send(vaultC, newOpts(), "withdraw", rem).TxHash.Hex()
		logger.Infof("beat6: withdrew %s to owner; Vault.balance = %s", rem, vaultBalance())
		pres.ownerWithdraw(rem)
		pres.tick()
		send(vaultC, newOpts(), "unpause") // cleanup, not a beat — leave re-runnable
	}

	// --- Receipts artifact for scripts/validate-demo.sh (independent read-live check).
	if *receiptsF != "" {
		if err := writeReceipts(*receiptsF, receiptsDoc{
			Vault: vault.Hex(), USDT0: usdt0.Hex(), Facilitator: facilitator.Hex(), Vendor: to.Hex(),
			Server: *serverF, Path: *pathF,
			Epoch: newEpoch, ValueAtomic: value.String(),
			VaultStartAtomic: vaultStart.String(), VaultAfterSettlesAtomic: want.String(),
			VendorStartAtomic: vendorStart.String(), VendorAfterAtomic: vendorAfter.String(),
			Requests: reqHashes, Settles: settleHashes,
			HTTPStatuses: httpStatuses, DataMessages: dataMessages,
			DeclineRound: declineRound, DeclineRules: declineRules, Round4XPaymentBuilt: round4XPaymentBuilt,
			InfoTeeID: machineAddr.Hex(), ActiveMachine: am.Hex(), MachineStatus: machineStatus, EnvelopeSigner: envelopeSigner,
			PauseTx: pauseTx, WithdrawTx: withdrawTx,
		}); err != nil {
			fccutils.FatalWithCause(fmt.Errorf("write receipts: %w", err))
		}
		logger.Infof("receipts written: %s", *receiptsF)
	}
}

// discover402 does a single unpaid GET and returns the first advertised `accepts`
// entry, or fatals. This is a genuine round-trip against the unmodified server.
func discover402(resURL string) acceptEntry {
	st, body, _ := httpGet(resURL, "")
	if st != http.StatusPaymentRequired {
		fccutils.FatalWithCause(fmt.Errorf("expected 402 from %s, got %d: %s", resURL, st, string(body)))
	}
	var pr paymentRequired
	if err := json.Unmarshal(body, &pr); err != nil {
		fccutils.FatalWithCause(fmt.Errorf("parse 402 body: %w", err))
	}
	if len(pr.Accepts) == 0 {
		fccutils.FatalWithCause(fmt.Errorf("402 carried no `accepts` terms"))
	}
	return pr.Accepts[0]
}

// httpGet performs a GET, optionally with an X-PAYMENT header, returning the status,
// body, and response headers.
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

// encodeServerXPayment builds the reference server's base64 X-PAYMENT (it expects an
// explicit `token` field alongside the standard EIP-3009 authorization).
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

// parseSettleTx extracts the settle tx hash from the server's base64 X-Payment-Response.
func parseSettleTx(hdr http.Header) string {
	xr := hdr.Get("X-Payment-Response")
	if xr == "" {
		return "(no X-Payment-Response header)"
	}
	raw, err := base64.StdEncoding.DecodeString(xr)
	if err != nil {
		return "(unparseable X-Payment-Response)"
	}
	var pr struct {
		PaymentID       string `json:"paymentId"`
		TransactionHash string `json:"transactionHash"`
		Settled         bool   `json:"settled"`
	}
	if json.Unmarshal(raw, &pr) != nil || pr.TransactionHash == "" {
		return "(no tx hash in X-Payment-Response)"
	}
	return pr.TransactionHash
}

// extractMessage pulls the top-level `message` field out of the server's 200 body,
// proving real resource data came back (without dumping numeric fields into the view).
func extractMessage(body []byte) string {
	var m struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &m) != nil {
		return ""
	}
	return m.Message
}

// serverDataSnippet extracts the reference server's top-level `message` and nested
// `data.secret` from a 200 body and formats a compact Agent-view snippet — the secret
// shown UN-REDACTED (it is fake demo content that proves the agent received the paid
// resource). A very long secret is trimmed with an ellipsis so the view never wraps. It
// returns ("", "") when the body carries no message (the driver treats that as no data).
func serverDataSnippet(body []byte) (snippet, message string) {
	var d struct {
		Message string `json:"message"`
		Data    struct {
			Secret string `json:"secret"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &d) != nil || d.Message == "" {
		return "", ""
	}
	secret := d.Data.Secret
	const maxSecret = 80
	if len(secret) > maxSecret {
		secret = secret[:maxSecret] + "…"
	}
	return fmt.Sprintf(`{"message":%q,"secret":%q}`, d.Message, secret), d.Message
}

// recoverEnvelopeSigner recovers the signer of the NATIVE FCC result envelope
// (mirrors g4-verify): the machine key signs Payload{TEE_ACTION_RESULT, chainID,
// ActionResult.Hash()} under EIP-191. The recovered address is the registered
// machine identity the proxy already enforces at ingest; we reconstruct it here so
// the Owner independently verifies the block is machine-attested (§12 beat 5).
func recoverEnvelopeSigner(resp *teetypes.ActionResponse, chainID uint64) (common.Address, error) {
	arHash := (&resp.Result).Hash()
	payload := csigning.NewPayload(csigning.TEEActionResult, chainID, common.BytesToHash(arHash))
	payloadHash, err := payload.Hash()
	if err != nil {
		return common.Address{}, err
	}
	finalDigest := accounts.TextHash(payloadHash[:])
	pub, err := crypto.SigToPub(finalDigest, resp.Signature)
	if err != nil {
		return common.Address{}, err
	}
	return crypto.PubkeyToAddress(*pub), nil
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

// demoMonitorKey derives a DETERMINISTIC owner-monitoring keypair from a seed, so the
// one-time policy setup and a later pre-live run share the same key — letting the run
// decrypt the owner-only refusal detail without re-setting the policy. SIMULATED-demo
// convenience only (§14: the host observes everything anyway); never a confidentiality
// mechanism.
func demoMonitorKey(seed string) (*ecdsa.PrivateKey, []byte) {
	h := crypto.Keccak256([]byte("agentvault-owner-monitor|" + seed))
	k, err := crypto.ToECDSA(h)
	if err != nil {
		fccutils.FatalWithCause(fmt.Errorf("derive owner-monitor key: %w", err))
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

func random32() [32]byte {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return b
}
