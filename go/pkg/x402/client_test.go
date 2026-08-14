package x402

import (
	"crypto/ecdsa"
	"math/big"
	"testing"

	"sign-extension/pkg/authz"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

const testResource = "https://weather.example.com/v1/current?city=NYC"

func machineKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := crypto.ToECDSA(common.LeftPadBytes(big.NewInt(0x5eed).Bytes(), 32))
	if err != nil {
		t.Fatalf("machine key: %v", err)
	}
	return k
}

func testDomain() authz.EIP712Domain {
	return authz.EIP712Domain{
		Name:              "Mock USDT0",
		Version:           "1",
		ChainID:           big.NewInt(114),
		VerifyingContract: common.HexToAddress("0x420f9B89B7C65f1DeAe0Adb5f390904261165B71"),
	}
}

var (
	testVendor = common.HexToAddress("0x2222222222222222222222222222222222222222")
	testAsset  = common.HexToAddress("0x420f9B89B7C65f1DeAe0Adb5f390904261165B71")
)

func testTerms() PaymentTerms {
	return PaymentTerms{
		Scheme:            "exact",
		Network:           "eip155:114",
		Asset:             testAsset,
		PayTo:             testVendor,
		MaxAmountRequired: big.NewInt(120000),
		Resource:          testResource,
		MaxTimeoutSeconds: 300,
	}
}

func testConfig() Config {
	return Config{Scheme: "exact", Network: "eip155:114", Asset: testAsset}
}

func reqCtx() (requestID, resourceHash [32]byte, epoch uint64) {
	return crypto.Keccak256Hash([]byte("req-1")), crypto.Keccak256Hash([]byte(testResource)), 1
}

// buildEnclaveReply produces exactly what the enclave emits per §6.1: the
// ECIES(replyPub, abi.encode(from,to,value,validAfter,validBefore,nonce,signature))
// ciphertext, signed by the machine key over the token's EIP-712 domain.
func buildEnclaveReply(t *testing.T, replyPub []byte) (authz.TransferAuthorization, []byte, []byte) {
	t.Helper()
	reqID, resHash, epoch := reqCtx()
	nonce, err := authz.ContextNonce(reqID, resHash, epoch)
	if err != nil {
		t.Fatalf("nonce: %v", err)
	}
	auth := authz.TransferAuthorization{
		From:        common.HexToAddress("0x1111111111111111111111111111111111111111"),
		To:          testVendor,
		Value:       big.NewInt(120000),
		ValidAfter:  big.NewInt(0),
		ValidBefore: big.NewInt(1893456000),
		Nonce:       nonce,
	}
	dom := testDomain()
	pre, err := dom.SigningPreimage(auth)
	if err != nil {
		t.Fatalf("preimage: %v", err)
	}
	sig, err := authz.SignPreimage(pre, machineKey(t))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	inner, err := auth.EncodeResult(sig)
	if err != nil {
		t.Fatalf("encode result: %v", err)
	}
	ct, err := teeutils.Encrypt(inner, mustPub(t, replyPub))
	if err != nil {
		t.Fatalf("ecies encrypt: %v", err)
	}
	return auth, sig, ct
}

func mustPub(t *testing.T, uncompressed []byte) *ecdsa.PublicKey {
	t.Helper()
	p, err := crypto.UnmarshalPubkey(uncompressed)
	if err != nil {
		t.Fatalf("unmarshal pub: %v", err)
	}
	return p
}

func newReplyKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	k, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("gen reply key: %v", err)
	}
	return k, crypto.FromECDSAPub(&k.PublicKey)
}

// SDK-04 — decrypt round-trip: the client recovers the exact EIP-3009 auth + sig.
func TestDecryptReply_RoundTrip(t *testing.T) {
	replyPriv, replyPub := newReplyKey(t)
	auth, sig, ct := buildEnclaveReply(t, replyPub)

	gotAuth, gotSig, err := DecryptReply(ct, replyPriv)
	if err != nil {
		t.Fatalf("DecryptReply: %v", err)
	}
	if gotAuth.From != auth.From || gotAuth.To != auth.To || gotAuth.Value.Cmp(auth.Value) != 0 ||
		gotAuth.ValidAfter.Cmp(auth.ValidAfter) != 0 || gotAuth.ValidBefore.Cmp(auth.ValidBefore) != 0 ||
		gotAuth.Nonce != auth.Nonce {
		t.Fatalf("auth round-trip mismatch")
	}
	if common.Bytes2Hex(gotSig) != common.Bytes2Hex(sig) {
		t.Fatalf("sig round-trip mismatch")
	}
}

// SDK-04 — the built X-PAYMENT payload's fields equal the signed authorization.
func TestVerifyAndBuild_MatchesSignedAuth(t *testing.T) {
	replyPriv, replyPub := newReplyKey(t)
	auth, sig, ct := buildEnclaveReply(t, replyPub)
	machine := crypto.PubkeyToAddress(machineKey(t).PublicKey)
	reqID, resHash, epoch := reqCtx()

	gotAuth, gotSig, err := DecryptReply(ct, replyPriv)
	if err != nil {
		t.Fatalf("DecryptReply: %v", err)
	}
	p, err := VerifyAndBuild(gotAuth, gotSig, testTerms(), machine, testDomain(), reqID, resHash, epoch)
	if err != nil {
		t.Fatalf("VerifyAndBuild: %v", err)
	}
	if common.HexToAddress(p.From) != auth.From {
		t.Errorf("from = %s, want %s", p.From, auth.From.Hex())
	}
	if common.HexToAddress(p.To) != testVendor {
		t.Errorf("to = %s, want vendor", p.To)
	}
	if p.Value != "120000" {
		t.Errorf("value = %s, want 120000", p.Value)
	}
	if p.Nonce != "0x"+common.Bytes2Hex(auth.Nonce[:]) {
		t.Errorf("nonce mismatch")
	}
	// v,r,s must be the split signature (v ∈ {27,28}).
	if p.V != sig[64] || p.V < 27 {
		t.Errorf("v = %d, want %d (>=27)", p.V, sig[64])
	}
	if p.R != "0x"+common.Bytes2Hex(sig[0:32]) || p.S != "0x"+common.Bytes2Hex(sig[32:64]) {
		t.Errorf("r/s split mismatch")
	}
}

func TestVerifyAndBuild_Rejects(t *testing.T) {
	replyPriv, replyPub := newReplyKey(t)
	_, _, ct := buildEnclaveReply(t, replyPub)
	machine := crypto.PubkeyToAddress(machineKey(t).PublicKey)
	reqID, resHash, epoch := reqCtx()
	auth, sig, err := DecryptReply(ct, replyPriv)
	if err != nil {
		t.Fatalf("DecryptReply: %v", err)
	}

	// wrong machine.
	if _, err := VerifyAndBuild(auth, sig, testTerms(), common.HexToAddress("0xdead"), testDomain(), reqID, resHash, epoch); err == nil {
		t.Errorf("accepted a signature not from the pinned machine")
	}
	// wrong payTo in terms.
	badTerms := testTerms()
	badTerms.PayTo = common.HexToAddress("0xBEEF")
	if _, err := VerifyAndBuild(auth, sig, badTerms, machine, testDomain(), reqID, resHash, epoch); err == nil {
		t.Errorf("accepted a to that does not match terms")
	}
	// wrong value in terms.
	badVal := testTerms()
	badVal.MaxAmountRequired = big.NewInt(999999)
	if _, err := VerifyAndBuild(auth, sig, badVal, machine, testDomain(), reqID, resHash, epoch); err == nil {
		t.Errorf("accepted a value that does not match terms")
	}
	// wrong context nonce (different requestId).
	if _, err := VerifyAndBuild(auth, sig, testTerms(), machine, testDomain(), crypto.Keccak256Hash([]byte("other")), resHash, epoch); err == nil {
		t.Errorf("accepted a nonce not matching keccak256(requestId,resourceHash,epoch)")
	}
}

// SDK-01 — terms selection.
func TestSelectTerms_MatchesAndRejects(t *testing.T) {
	accepts := []PaymentTerms{
		{Scheme: "exact", Network: "eip155:1", Asset: common.HexToAddress("0xAAAA")}, // wrong network+asset
		testTerms(), // the match
	}
	got, err := SelectTerms(accepts, testConfig())
	if err != nil {
		t.Fatalf("SelectTerms: %v", err)
	}
	if got.PayTo != testVendor {
		t.Errorf("selected the wrong entry")
	}

	// No entry matches the configured (scheme,network,asset) → UNSUPPORTED_TERMS.
	none := []PaymentTerms{{Scheme: "exact", Network: "eip155:1", Asset: common.HexToAddress("0xAAAA")}}
	if _, err := SelectTerms(none, testConfig()); err != ErrUnsupportedTerms {
		t.Errorf("err = %v, want ErrUnsupportedTerms", err)
	}
}

// SDK-04/§4 — X-PAYMENT header base64(JSON) round-trip.
func TestEncodeDecodeXPayment_RoundTrip(t *testing.T) {
	replyPriv, replyPub := newReplyKey(t)
	_, _, ct := buildEnclaveReply(t, replyPub)
	machine := crypto.PubkeyToAddress(machineKey(t).PublicKey)
	reqID, resHash, epoch := reqCtx()
	auth, sig, _ := DecryptReply(ct, replyPriv)
	p, err := VerifyAndBuild(auth, sig, testTerms(), machine, testDomain(), reqID, resHash, epoch)
	if err != nil {
		t.Fatalf("VerifyAndBuild: %v", err)
	}

	header, err := EncodeXPayment(p)
	if err != nil {
		t.Fatalf("EncodeXPayment: %v", err)
	}
	got, err := DecodeXPayment(header)
	if err != nil {
		t.Fatalf("DecodeXPayment: %v", err)
	}
	if got != p {
		t.Fatalf("X-PAYMENT round-trip mismatch:\n got %+v\nwant %+v", got, p)
	}
}

// SDK-05 — status mapping.
func TestMapDeclineReason(t *testing.T) {
	cases := map[DeclineReason]Status{
		ReasonDeclined:      StatusDeclined,
		ReasonVaultPaused:   StatusVaultPaused,
		ReasonUnavailable:   StatusEnclaveUnavailable,
		ReasonInvalidResult: StatusEnclaveUnavailable,
		ReasonTimeout:       StatusEnclaveUnavailable,
	}
	for r, want := range cases {
		if got := MapDeclineReason(r); got != want {
			t.Errorf("MapDeclineReason(%d) = %s, want %s", r, got, want)
		}
	}
}
