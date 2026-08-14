package main

import (
	"math/big"
	"os"
	"strings"
	"testing"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/x402"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestServerModeDoesNotLogXPaymentBearer(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if strings.Contains(text, `logger.Infof("  X-PAYMENT (server): %s", header)`) {
		t.Fatal("server-mode demo logs the full X-PAYMENT bearer payload")
	}
	if !strings.Contains(text, `logger.Infof("  X-PAYMENT (server): [REDACTED]")`) {
		t.Fatal("server-mode demo does not retain a safe redacted X-PAYMENT marker")
	}
}

// TestFacPayloadMatchesSignedAuth proves the driver settles EXACTLY what the
// machine signed: a locally-signed standard EIP-3009 authorization is run through
// the full agent path (x402.VerifyAndBuild → EncodeXPayment → DecodeXPayment →
// facPayload) and the resulting X402Facilitator.PaymentPayload tuple must carry
// the same from/to/value/validity/nonce and the same (v,r,s) signature bytes, and
// pack cleanly against the facilitator ABI. Any drift in facPayload or the header
// round-trip (a mis-parsed hex field, a dropped byte) breaks this — the same guard
// the legacy driver had over Vault.settle, now over the stock x402 settle.
func TestFacPayloadMatchesSignedAuth(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	machine := crypto.PubkeyToAddress(key.PublicKey)

	token := common.HexToAddress("0x420f9B89B7C65f1DeAe0Adb5f390904261165B71")
	vault := common.HexToAddress("0x9b6D1f3ff6D6f00Bb074E94738d5855defEcf0a1")
	vendor := common.HexToAddress("0x2222222222222222222222222222222222222222")
	value := big.NewInt(120000)
	epoch := uint64(1)
	resource := "https://api.example.com/v1/report"

	reqID := crypto.Keccak256Hash([]byte("req-1"))
	resHash := crypto.Keccak256Hash([]byte(resource))
	nonce, err := authz.ContextNonce(reqID, resHash, epoch)
	if err != nil {
		t.Fatalf("ContextNonce: %v", err)
	}
	auth := authz.TransferAuthorization{
		From: vault, To: vendor, Value: value,
		ValidAfter: big.NewInt(0), ValidBefore: big.NewInt(1893456000), Nonce: nonce,
	}
	dom := authz.EIP712Domain{Name: "Mock USDT0", Version: "1", ChainID: big.NewInt(114), VerifyingContract: token}

	preimage, err := dom.SigningPreimage(auth)
	if err != nil {
		t.Fatalf("SigningPreimage: %v", err)
	}
	sig, err := authz.SignPreimage(preimage, key) // v normalized to {27,28}
	if err != nil {
		t.Fatalf("SignPreimage: %v", err)
	}

	terms := x402.PaymentTerms{
		Scheme: "exact", Network: "eip155:114", Asset: token, PayTo: vendor,
		MaxAmountRequired: value, Resource: resource, MaxTimeoutSeconds: 300,
	}
	p, err := x402.VerifyAndBuild(auth, sig, terms, machine, dom, reqID, resHash, epoch)
	if err != nil {
		t.Fatalf("VerifyAndBuild: %v", err)
	}

	// §4 header round-trip: agent encodes X-PAYMENT, vendor/facilitator decodes it.
	header, err := x402.EncodeXPayment(p)
	if err != nil {
		t.Fatalf("EncodeXPayment: %v", err)
	}
	p2, err := x402.DecodeXPayment(header)
	if err != nil {
		t.Fatalf("DecodeXPayment: %v", err)
	}

	tuple := facPayload(p2, token)

	if tuple.From != vault {
		t.Errorf("from = %s, want %s", tuple.From.Hex(), vault.Hex())
	}
	if tuple.To != vendor {
		t.Errorf("to = %s, want %s", tuple.To.Hex(), vendor.Hex())
	}
	if tuple.Token != token {
		t.Errorf("token = %s, want %s", tuple.Token.Hex(), token.Hex())
	}
	if tuple.Value.Cmp(value) != 0 {
		t.Errorf("value = %s, want %s (no fee)", tuple.Value, value)
	}
	if tuple.ValidBefore.Cmp(big.NewInt(1893456000)) != 0 {
		t.Errorf("validBefore = %s, want 1893456000", tuple.ValidBefore)
	}
	if tuple.Nonce != nonce {
		t.Errorf("nonce = %#x, want %#x", tuple.Nonce, nonce)
	}

	// (v, r, s) must be the exact signature bytes the machine produced.
	if tuple.V != sig[64] {
		t.Errorf("v = %d, want %d", tuple.V, sig[64])
	}
	var wantR, wantS [32]byte
	copy(wantR[:], sig[0:32])
	copy(wantS[:], sig[32:64])
	if tuple.R != wantR {
		t.Errorf("r = %#x, want %#x", tuple.R, wantR)
	}
	if tuple.S != wantS {
		t.Errorf("s = %#x, want %#x", tuple.S, wantS)
	}

	// The tuple must pack against the facilitator ABI (component names/order).
	fAbi, err := abi.JSON(strings.NewReader(facilitatorABI))
	if err != nil {
		t.Fatalf("parse facilitatorABI: %v", err)
	}
	if _, err := fAbi.Pack("settlePayment", tuple); err != nil {
		t.Fatalf("pack settlePayment: %v", err)
	}
}
