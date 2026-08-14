package agentpay

import (
	"context"
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/x402"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// unreachablePort is a loopback address nothing listens on (port 0 refuses to
// connect immediately) — used to prove "no Gateway/RPC call made": if Discover
// ever touched it, the resulting error would not be x402.ErrUnsupportedTerms.
const unreachablePort = "http://127.0.0.1:1"

func TestDiscover_SelectsConfiguredTerms(t *testing.T) {
	asset := common.HexToAddress("0x00000000000000000000000000000000000A55")
	payTo := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		fmt.Fprintf(w, `{"x402Version":"1","accepts":[{
			"scheme":"exact","network":"eip155:114",
			"maxAmountRequired":"120000","resource":"/api/report","payTo":"%s",
			"maxTimeoutSeconds":60,"extra":{"tokenAddress":"%s"}
		}]}`, payTo.Hex(), asset.Hex())
	}))
	defer vendor.Close()

	c, err := New(Config{
		RPCURL: unreachablePort, GatewayURL: unreachablePort,
		Scheme: "exact", Network: "eip155:114", Asset: asset,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	terms, err := c.Discover(context.Background(), vendor.URL+"/api/report")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if terms.Resource != "/api/report" || terms.PayTo != payTo || terms.Asset != asset {
		t.Fatalf("unexpected terms: %+v", terms)
	}
	if terms.MaxAmountRequired == nil || terms.MaxAmountRequired.String() != "120000" {
		t.Fatalf("unexpected amount: %v", terms.MaxAmountRequired)
	}
}

func TestDiscover_UnsupportedTerms(t *testing.T) {
	asset := common.HexToAddress("0x00000000000000000000000000000000000A55")
	otherAsset := common.HexToAddress("0x00000000000000000000000000000000000bad")
	payTo := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		fmt.Fprintf(w, `{"x402Version":"1","accepts":[{
			"scheme":"exact","network":"eip155:999",
			"maxAmountRequired":"120000","resource":"/api/report","payTo":"%s",
			"maxTimeoutSeconds":60,"extra":{"tokenAddress":"%s"}
		}]}`, payTo.Hex(), otherAsset.Hex())
	}))
	defer vendor.Close()

	// Gateway/RPC point at an unreachable address; Discover must never touch them
	// for an unsupported-terms result (SDK-01: no Gateway contact).
	c, err := New(Config{
		RPCURL: unreachablePort, GatewayURL: unreachablePort,
		Scheme: "exact", Network: "eip155:114", Asset: asset,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, err = c.Discover(context.Background(), vendor.URL+"/api/report")
	if !errors.Is(err, x402.ErrUnsupportedTerms) {
		t.Fatalf("expected ErrUnsupportedTerms, got %v", err)
	}
}

// TestDiscover_RawBody covers the plan's other documented Discover input mode
// — target is already a raw 402 JSON body, not a resource URL — so Discover
// parses it in-place and makes no HTTP call at all. "http://vendor.invalid"
// is never dialed: a bare JSON object is not a URL Discover would GET.
func TestDiscover_RawBody(t *testing.T) {
	asset := common.HexToAddress("0x00000000000000000000000000000000000A55")
	payTo := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	body := fmt.Sprintf(`{"x402Version":"1","accepts":[{
		"scheme":"exact","network":"eip155:114",
		"maxAmountRequired":"250000","resource":"/api/weather","payTo":"%s",
		"maxTimeoutSeconds":30,"extra":{"tokenAddress":"%s"}
	}]}`, payTo.Hex(), asset.Hex())

	c, err := New(Config{
		RPCURL: unreachablePort, GatewayURL: unreachablePort,
		Scheme: "exact", Network: "eip155:114", Asset: asset,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	terms, err := c.Discover(context.Background(), body)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if terms.Resource != "/api/weather" || terms.MaxAmountRequired.String() != "250000" {
		t.Fatalf("unexpected terms: %+v", terms)
	}
}

// --- shared Pay/VaultInfo fixtures ------------------------------------------
//
// payFixture is a self-consistent Enclave + Vault identity. The real tee-node
// /info response carries TWO separate keys — TeeInfo.PublicKey (the
// attestation/proxy-registration identity) and MachineData.PublicKey (the
// on-chain-registered machine identity the Vault's activeMachine actually
// pins to). x402-http-agent (the proven driver, main.go:179-186) derives its
// activeMachine-comparison address exclusively from MachineData.PublicKey —
// Pay must do the same (fix round 1: an earlier version wrongly gated on
// fccutils.TeeProxyId's teeID, which comes from TeeInfo.PublicKey instead).
//
// f.priv backs MachineData.PublicKey (the real settle-path signing identity —
// f.machineAddr() returns its address). f.attestPriv backs TeeInfo.PublicKey
// and is DELIBERATELY a different, unrelated key in every fixture: if Pay
// ever again keyed any check off TeeInfo.PublicKey, every test that reaches
// the SDK-08 gate would fail, since f.attestPriv's address never equals
// activeMachine (always set to f.machineAddr() below).
type payFixture struct {
	priv       *ecdsa.PrivateKey // MachineData key — SDK-08's real signing/activeMachine identity
	attestPriv *ecdsa.PrivateKey // TeeInfo key — attestation identity; must stay irrelevant to Pay
	vault      common.Address
	asset      common.Address
	payTo      common.Address
	epoch      uint64
	dom        authz.EIP712Domain
}

func newPayFixture(t *testing.T) *payFixture {
	t.Helper()
	priv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate machine key: %v", err)
	}
	attestPriv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate attestation key: %v", err)
	}
	asset := common.HexToAddress("0x00000000000000000000000000000000000A55")
	return &payFixture{
		priv:       priv,
		attestPriv: attestPriv,
		vault:      common.HexToAddress("0x00000000000000000000000000000000000dEE"),
		asset:      asset,
		payTo:      common.HexToAddress("0x00000000000000000000000000000000000bEE"),
		epoch:      7,
		dom: authz.EIP712Domain{
			Name: "Mock USDT0", Version: "1",
			ChainID: big.NewInt(114), VerifyingContract: asset,
		},
	}
}

func (f *payFixture) machineAddr() common.Address {
	return crypto.PubkeyToAddress(f.priv.PublicKey)
}

// proxyServer serves GET /info with a SignedTeeInfoResponse whose TeeInfo and
// MachineData both carry f.priv's public key, and GET /state via
// stateHandler (nil → no route registered, so the client sees connection
// behavior only up to whatever stateHandler would have done — tests that
// need "proxy has no /state at all" instead point Config.ProxyURL at a
// closed server; see TestVaultInfo_ProxyDown).
func (f *payFixture) proxyServer(t *testing.T, stateHandler http.HandlerFunc) *httptest.Server {
	t.Helper()
	machinePK := teetypes.PubKeyToStruct(&f.priv.PublicKey)
	attestPK := teetypes.PubKeyToStruct(&f.attestPriv.PublicKey)

	// TeeInfo.PublicKey and MachineData.PublicKey are deliberately DIFFERENT
	// keys here (see the payFixture doc comment) — Pay's SDK-08 gate must
	// only ever read MachineData.PublicKey. No fccutils.TeeProxyId call
	// exists in production code anymore, so no ProxySignature is needed.
	info := teetypes.SignedTeeInfoResponse{
		TeeInfoResponse: teetypes.TeeInfoResponse{
			TeeInfo: teetypes.TeeInfo{
				PublicKey: attestPK,
				ChainID:   114,
			},
			MachineData: teetypes.MachineData{
				PublicKey: machinePK,
			},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(info)
	})
	if stateHandler != nil {
		mux.HandleFunc("/state", stateHandler)
	}
	return httptest.NewServer(mux)
}

// config builds a Config wired to the given proxy/gateway URLs for this
// fixture. RPCURL is deliberately unreachable — Pay/VaultInfo reads go
// through the injected fakeReader in tests, never real RPC.
func (f *payFixture) config(proxyURL, gatewayURL string) Config {
	return Config{
		Credential:         "demo-credential",
		Vault:              f.vault,
		ProxyURL:           proxyURL,
		GatewayURL:         gatewayURL,
		RPCURL:             unreachablePort,
		Scheme:             "exact",
		Network:            "eip155:114",
		Asset:              f.asset,
		EnclavePollTimeout: 2 * time.Second,
		ChainID:            big.NewInt(114),
		TokenName:          f.dom.Name,
		TokenVersion:       f.dom.Version,
	}
}

func (f *payFixture) terms(amount *big.Int, resource string) x402.PaymentTerms {
	return x402.PaymentTerms{
		Scheme: "exact", Network: "eip155:114", Asset: f.asset, PayTo: f.payTo,
		MaxAmountRequired: amount, Resource: resource, MaxTimeoutSeconds: 60,
	}
}

// fakeReader is a chainReader test double — no chain, no bind.BoundContract.
type fakeReader struct {
	epoch   uint64
	machine common.Address
	paused  bool
	balance *big.Int
	err     error
}

func (f fakeReader) PolicyEpoch(ctx context.Context) (uint64, error) { return f.epoch, f.err }
func (f fakeReader) ActiveMachine(ctx context.Context) (common.Address, error) {
	return f.machine, f.err
}
func (f fakeReader) Paused(ctx context.Context) (bool, error) { return f.paused, f.err }
func (f fakeReader) TokenBalance(ctx context.Context, addr common.Address) (*big.Int, error) {
	return f.balance, f.err
}

// decryptedRequest is the plaintext SDK-02 request JSON agentpay ECIES-
// encrypts to the machine's public key (mirrors buildRequestJSON below).
type decryptedRequest struct {
	Credential  string `json:"credential"`
	RequestID   string `json:"requestId"`
	PolicyEpoch uint64 `json:"policyEpoch"`
	ReplyPubKey string `json:"replyPubKey"`
	PayTo       string `json:"payTo"`
	ValueAtomic string `json:"valueAtomic"`
	Asset       string `json:"asset"`
	Resource    string `json:"resource"`
}

// wireXPayment is the actual on-wire X-PAYMENT JSON shape — used to assert
// against the reference x402 server's real wire contract
// (../flare-hardhat-starter/scripts/x402/server.ts, ~lines 142-190), which
// decodes X-PAYMENT and reads `token` to resolve the settlement asset before
// calling facilitator.verifyPayment/settlePayment; a missing `token` throws
// inside ethers and the server 402s "Payment verification failed". Decoding
// into this independent wire-shape type (rather than reusing agentpay's
// internal x402.PaymentPayload) means a regression that silently drops the
// field is caught here even if that type never changes.
type wireXPayment struct {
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

// gatewayHandler builds the mock Gateway's POST /relay handler (Task 1b's
// contract, mocked per the Task 1 brief). decide inspects the decrypted
// request and picks the outcome; on gatewayStatusOK, gatewayHandler signs a
// REAL EIP-3009 authorization with f.priv and ECIES-encrypts it to the
// request's replyPubKey — a genuine Reply-Key ciphertext built via
// go/pkg/authz + go/pkg/x402's own decrypt path, not a canned fixture.
func (f *payFixture) gatewayHandler(t *testing.T, decide func(decryptedRequest) string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		var reqBody gatewayRequest
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Errorf("gateway: decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ct, err := base64.StdEncoding.DecodeString(reqBody.EncReq)
		if err != nil {
			t.Errorf("gateway: base64 decode encReq: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		plain, err := teeutils.Decrypt(ct, f.priv)
		if err != nil {
			t.Errorf("gateway: ECIES decrypt request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var dr decryptedRequest
		if err := json.Unmarshal(plain, &dr); err != nil {
			t.Errorf("gateway: parse decrypted request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		status := decide(dr)
		out := gatewayResponse{Status: status, InstructionID: "0xinstr"}
		if status == gatewayStatusOK {
			ct, err := f.signAndEncryptResult(dr)
			if err != nil {
				t.Errorf("gateway: build result: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			out.ResultCiphertext = ct
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
}

func (f *payFixture) signAndEncryptResult(dr decryptedRequest) (string, error) {
	replyPub, err := crypto.UnmarshalPubkey(common.FromHex(dr.ReplyPubKey))
	if err != nil {
		return "", fmt.Errorf("unmarshal replyPubKey: %w", err)
	}

	var reqID [32]byte = common.HexToHash(dr.RequestID)
	resHash := crypto.Keccak256Hash([]byte(dr.Resource))
	nonce, err := authz.ContextNonce(reqID, resHash, dr.PolicyEpoch)
	if err != nil {
		return "", err
	}

	value, ok := new(big.Int).SetString(dr.ValueAtomic, 10)
	if !ok {
		return "", fmt.Errorf("bad valueAtomic %q", dr.ValueAtomic)
	}

	auth := authz.TransferAuthorization{
		From:        f.vault,
		To:          common.HexToAddress(dr.PayTo),
		Value:       value,
		ValidAfter:  big.NewInt(0),
		ValidBefore: big.NewInt(9999999999),
		Nonce:       nonce,
	}
	preimage, err := f.dom.SigningPreimage(auth)
	if err != nil {
		return "", err
	}
	sig, err := authz.SignPreimage(preimage, f.priv)
	if err != nil {
		return "", err
	}
	inner, err := auth.EncodeResult(sig)
	if err != nil {
		return "", err
	}
	ct, err := teeutils.Encrypt(inner, replyPub)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ct), nil
}

func equalStages(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// --- Pay ---------------------------------------------------------------------

func TestPay_ForwardsAttemptID(t *testing.T) {
	f := newPayFixture(t)
	proxy := f.proxyServer(t, nil)
	defer proxy.Close()

	const attemptID = "00112233445566778899aabbccddeeff"
	seenAttemptID := ""
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request gatewayRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode gateway request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		seenAttemptID = request.AttemptID
		_ = json.NewEncoder(w).Encode(gatewayResponse{Status: gatewayStatusDeclined, InstructionID: common.HexToHash("0x1234").Hex()})
	}))
	defer gateway.Close()

	c := newWithReader(f.config(proxy.URL, gateway.URL), fakeReader{epoch: f.epoch, machine: f.machineAddr()})
	result := c.Pay(context.Background(), attemptID, "http://vendor.invalid/api/report", f.terms(big.NewInt(120000), "/api/report"), nil)
	if result.Status != x402.StatusDeclined {
		t.Fatalf("status = %v, want DECLINED", result.Status)
	}
	if seenAttemptID != attemptID {
		t.Fatalf("Gateway attemptId = %q, want %q", seenAttemptID, attemptID)
	}
}

func TestPay_PaidPreservesExistingOutcomeShape(t *testing.T) {
	f := newPayFixture(t)
	terms := f.terms(big.NewInt(120000), "/api/report")

	proxy := f.proxyServer(t, nil)
	defer proxy.Close()
	gateway := httptest.NewServer(f.gatewayHandler(t, func(decryptedRequest) string { return gatewayStatusOK }))
	defer gateway.Close()

	vendorCalls := 0
	var capturedPayment string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vendorCalls++
		capturedPayment = r.Header.Get("X-PAYMENT")
		if capturedPayment == "" {
			t.Errorf("vendor: missing X-PAYMENT header")
		}
		resp := []byte(`{"paymentId":"p1","transactionHash":"0xdeadbeef","settled":true}`)
		w.Header().Set("X-Payment-Response", base64.StdEncoding.EncodeToString(resp))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":"the report"}`))
	}))
	defer vendor.Close()

	c := newWithReader(f.config(proxy.URL, gateway.URL), fakeReader{epoch: f.epoch, machine: f.machineAddr(), balance: big.NewInt(1000000)})

	var stages []string
	result := c.Pay(context.Background(), "00112233445566778899aabbccddeeff", vendor.URL+"/api/report", terms, func(stage string) { stages = append(stages, stage) })

	if result.Status != x402.StatusPaid {
		t.Fatalf("status = %v, want PAID", result.Status)
	}
	if result.TxHash != "0xdeadbeef" {
		t.Fatalf("txHash = %q, want 0xdeadbeef", result.TxHash)
	}
	if string(result.Body) != `{"data":"the report"}` {
		t.Fatalf("body = %q", result.Body)
	}
	wantStages := []string{"submitted", "mined", "enclave-result", "settling", "settled"}
	if !equalStages(stages, wantStages) {
		t.Fatalf("stages = %v, want %v", stages, wantStages)
	}
	if vendorCalls != 1 {
		t.Fatalf("vendor called %d times, want 1", vendorCalls)
	}

	// The reference x402 server requires `token` in the X-PAYMENT JSON (see
	// wireXPayment's doc comment) — assert against the real wire bytes agentpay
	// sent, not agentpay's internal x402.PaymentPayload type.
	raw, err := base64.StdEncoding.DecodeString(capturedPayment)
	if err != nil {
		t.Fatalf("X-PAYMENT not valid base64: %v", err)
	}
	var wire wireXPayment
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("X-PAYMENT not valid JSON: %v", err)
	}
	if common.HexToAddress(wire.Token) != f.asset {
		t.Fatalf("X-PAYMENT token = %q, want %s (the reference server's settlement asset, terms.Asset)", wire.Token, f.asset.Hex())
	}
	if wire.From == "" || wire.To == "" || wire.Value == "" || wire.Nonce == "" || wire.R == "" || wire.S == "" {
		t.Fatalf("X-PAYMENT missing standard EIP-3009 fields: %+v", wire)
	}
}

// TestPay_MachineMismatch grounds SDK-08 in the requirement itself, not in
// whatever helper happens to implement it: the gate must reject when the
// MachineData-derived machineAddr does not equal the Vault's activeMachine —
// regardless of what TeeInfo.PublicKey (a different key entirely; see the
// payFixture doc comment) says. No Gateway call should be reachable either,
// since Pay must return before ever building or encrypting a request.
func TestPay_MachineMismatch(t *testing.T) {
	f := newPayFixture(t)
	terms := f.terms(big.NewInt(120000), "/api/report")

	proxy := f.proxyServer(t, nil)
	defer proxy.Close()

	gatewayCalled := false
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gatewayCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer gateway.Close()

	// activeMachine is a THIRD address — neither the MachineData key
	// (f.machineAddr(), the real signing identity) nor the TeeInfo
	// attestation key. machineAddr must not equal it, so the gate rejects.
	wrongActiveMachine := common.HexToAddress("0x00000000000000000000000000000000000dead")
	c := newWithReader(f.config(proxy.URL, gateway.URL), fakeReader{epoch: f.epoch, machine: wrongActiveMachine})

	result := c.Pay(context.Background(), "00112233445566778899aabbccddeeff", "http://vendor.invalid/api/report", terms, nil)

	if result.Status != x402.StatusEnclaveUnavailable {
		t.Fatalf("status = %v, want ENCLAVE_UNAVAILABLE", result.Status)
	}
	if gatewayCalled {
		t.Fatalf("gateway was called; Pay must reject on the SDK-08 mismatch before ever contacting it")
	}
}

func TestPay_DeclinedPreservesExistingOutcomeShape(t *testing.T) {
	f := newPayFixture(t)
	terms := f.terms(big.NewInt(120000), "/api/report")

	proxy := f.proxyServer(t, nil)
	defer proxy.Close()
	gateway := httptest.NewServer(f.gatewayHandler(t, func(decryptedRequest) string { return gatewayStatusDeclined }))
	defer gateway.Close()

	c := newWithReader(f.config(proxy.URL, gateway.URL), fakeReader{epoch: f.epoch, machine: f.machineAddr()})
	result := c.Pay(context.Background(), "00112233445566778899aabbccddeeff", "http://vendor.invalid/api/report", terms, nil)

	if result.Status != x402.StatusDeclined {
		t.Fatalf("status = %v, want DECLINED", result.Status)
	}
	if len(result.Body) != 0 {
		t.Fatalf("body = %q, want empty", result.Body)
	}
	if result.TxHash != "" {
		t.Fatalf("txHash = %q, want empty", result.TxHash)
	}
}

func TestPay_Paused(t *testing.T) {
	f := newPayFixture(t)
	terms := f.terms(big.NewInt(120000), "/api/report")

	proxy := f.proxyServer(t, nil)
	defer proxy.Close()
	gateway := httptest.NewServer(f.gatewayHandler(t, func(decryptedRequest) string { return gatewayStatusVaultPaused }))
	defer gateway.Close()

	c := newWithReader(f.config(proxy.URL, gateway.URL), fakeReader{epoch: f.epoch, machine: f.machineAddr()})
	result := c.Pay(context.Background(), "00112233445566778899aabbccddeeff", "http://vendor.invalid/api/report", terms, nil)

	if result.Status != x402.StatusVaultPaused {
		t.Fatalf("status = %v, want VAULT_PAUSED", result.Status)
	}
}

func TestPay_EnclaveTimeout(t *testing.T) {
	f := newPayFixture(t)
	terms := f.terms(big.NewInt(120000), "/api/report")

	proxy := f.proxyServer(t, nil)
	defer proxy.Close()

	// block is closed explicitly (not deferred) right after Pay returns, below.
	// httptest.Server.Close() (deferred) waits for in-flight handlers to
	// return; if block were only closed via defer, LIFO order would run
	// gateway.Close() first and deadlock forever waiting on a handler that's
	// still parked on <-block.
	block := make(chan struct{})
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block // never respond within the test's short EnclavePollTimeout
	}))
	defer gateway.Close()

	cfg := f.config(proxy.URL, gateway.URL)
	cfg.EnclavePollTimeout = 100 * time.Millisecond
	c := newWithReader(cfg, fakeReader{epoch: f.epoch, machine: f.machineAddr()})

	start := time.Now()
	result := c.Pay(context.Background(), "00112233445566778899aabbccddeeff", "http://vendor.invalid/api/report", terms, nil)
	close(block) // release the stuck handler so gateway.Close() can proceed
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Pay took %v, want bounded by EnclavePollTimeout", elapsed)
	}
	if result.Status != x402.StatusEnclaveUnavailable {
		t.Fatalf("status = %v, want ENCLAVE_UNAVAILABLE", result.Status)
	}
}

func TestPay_FrontRun(t *testing.T) {
	f := newPayFixture(t)
	terms := f.terms(big.NewInt(120000), "/api/report")

	proxy := f.proxyServer(t, nil)
	defer proxy.Close()
	gateway := httptest.NewServer(f.gatewayHandler(t, func(decryptedRequest) string { return gatewayStatusOK }))
	defer gateway.Close()

	var mu sync.Mutex
	var seenPayments []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempt := len(seenPayments)
		seenPayments = append(seenPayments, r.Header.Get("X-PAYMENT"))
		mu.Unlock()

		if attempt == 0 {
			w.WriteHeader(http.StatusConflict) // consumed-authorization/front-run signal (SDK-07)
			return
		}
		resp := []byte(`{"paymentId":"p1","transactionHash":"0xafter-retry","settled":true}`)
		w.Header().Set("X-Payment-Response", base64.StdEncoding.EncodeToString(resp))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":"the report"}`))
	}))
	defer vendor.Close()

	c := newWithReader(f.config(proxy.URL, gateway.URL), fakeReader{epoch: f.epoch, machine: f.machineAddr()})
	result := c.Pay(context.Background(), "00112233445566778899aabbccddeeff", vendor.URL+"/api/report", terms, nil)

	if result.Status != x402.StatusPaid {
		t.Fatalf("status = %v, want PAID after exactly one retry", result.Status)
	}
	if result.TxHash != "0xafter-retry" {
		t.Fatalf("txHash = %q", result.TxHash)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seenPayments) != 2 {
		t.Fatalf("vendor called %d times, want exactly 2 (1 + 1 retry)", len(seenPayments))
	}
	if seenPayments[0] != seenPayments[1] {
		t.Fatalf("retry X-PAYMENT differs from the original — SDK-07 requires re-presenting the IDENTICAL payload")
	}
}

// --- VaultInfo -----------------------------------------------------------

func TestVaultInfo_ProxyDown(t *testing.T) {
	f := newPayFixture(t)

	// A closed server: connections to it are refused, simulating "proxy down."
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	down.Close()

	c := newWithReader(f.config(down.URL, unreachablePort), fakeReader{
		machine: f.machineAddr(), paused: true, balance: big.NewInt(4200),
	})

	info, err := c.VaultInfo(context.Background())
	if err != nil {
		t.Fatalf("VaultInfo: %v", err)
	}
	if info.PolicyLoaded != nil {
		t.Fatalf("PolicyLoaded = %v, want nil (proxy down; never guessed)", *info.PolicyLoaded)
	}
	if !info.Paused {
		t.Fatalf("Paused = false, want true")
	}
	if info.Balance == nil || info.Balance.Cmp(big.NewInt(4200)) != 0 {
		t.Fatalf("Balance = %v, want 4200", info.Balance)
	}
}
