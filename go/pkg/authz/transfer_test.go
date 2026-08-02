package authz

import (
	"crypto/ecdsa"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// eip3009Key is the fixed machine key (priv == 0x5eed) standing in for the
// registered TEE machine, so the emitted vector is byte-stable across runs.
func eip3009Key(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := crypto.ToECDSA(common.LeftPadBytes(big.NewInt(0x5eed).Bytes(), 32))
	if err != nil {
		t.Fatalf("build eip3009 key: %v", err)
	}
	return k
}

const eip3009Resource = "https://weather.example.com/v1/current?city=NYC"

func fixtureDomain() EIP712Domain {
	return EIP712Domain{
		Name:              "Mock USDT0",
		Version:           "1",
		ChainID:           big.NewInt(114),
		VerifyingContract: common.HexToAddress("0x420f9B89B7C65f1DeAe0Adb5f390904261165B71"),
	}
}

func fixtureReqID() [32]byte        { return crypto.Keccak256Hash([]byte("agentvault-request-id-fixture")) }
func fixtureResourceHash() [32]byte { return crypto.Keccak256Hash([]byte(eip3009Resource)) }

func fixtureAuth3009(t *testing.T) TransferAuthorization {
	t.Helper()
	nonce, err := ContextNonce(fixtureReqID(), fixtureResourceHash(), 1)
	if err != nil {
		t.Fatalf("context nonce: %v", err)
	}
	return TransferAuthorization{
		From:        common.HexToAddress("0x1111111111111111111111111111111111111111"),
		To:          common.HexToAddress("0x2222222222222222222222222222222222222222"),
		Value:       big.NewInt(120000), // 0.12 USDT0 @ 6 decimals
		ValidAfter:  big.NewInt(0),
		ValidBefore: big.NewInt(1893456000),
		Nonce:       nonce,
	}
}

// DONE-WHEN 1 — the context nonce: keccak256(abi.encode(requestId, resourceHash,
// policyEpoch)), deterministic and unique per request, binding resource + epoch.
func TestContextNonce_FormulaDeterministicUnique(t *testing.T) {
	reqID := fixtureReqID()
	resHash := fixtureResourceHash()

	got, err := ContextNonce(reqID, resHash, 1)
	if err != nil {
		t.Fatalf("ContextNonce: %v", err)
	}

	// (a) equals an independent keccak256(abi.encode(bytes32,bytes32,uint64)).
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	uint64Ty, _ := abi.NewType("uint64", "", nil)
	packed, err := (abi.Arguments{{Type: bytes32Ty}, {Type: bytes32Ty}, {Type: uint64Ty}}).Pack(reqID, resHash, uint64(1))
	if err != nil {
		t.Fatalf("independent pack: %v", err)
	}
	want := crypto.Keccak256Hash(packed)
	if common.Hash(got) != want {
		t.Fatalf("nonce = %s\nwant keccak256(abi.encode(...)) = %s", common.Hash(got).Hex(), want.Hex())
	}

	// (b) deterministic.
	if again, _ := ContextNonce(reqID, resHash, 1); got != again {
		t.Fatalf("nonce not deterministic")
	}

	// (c) a context commitment: unique per requestId, and bound to resource + epoch.
	if n, _ := ContextNonce(crypto.Keccak256Hash([]byte("different-request")), resHash, 1); n == got {
		t.Fatalf("nonce not unique per requestId")
	}
	if n, _ := ContextNonce(reqID, crypto.Keccak256Hash([]byte("other-resource")), 1); n == got {
		t.Fatalf("nonce not bound to resourceHash")
	}
	if n, _ := ContextNonce(reqID, resHash, 2); n == got {
		t.Fatalf("nonce not bound to policyEpoch")
	}
	if got == ([32]byte{}) {
		t.Fatalf("nonce is the zero hash")
	}
}

// DONE-WHEN 2 — signing the EIP-712 PREIMAGE the way POST /sign does
// (EIP-191(keccak256(preimage))) yields a signature that recovers to the signer
// over toEthSignedMessageHash(digest) — exactly what the milestone-2 Vault's
// isValidSignature computes.
func TestPreimageSign_RecoversSignerOverDigest(t *testing.T) {
	priv := eip3009Key(t)
	signer := crypto.PubkeyToAddress(priv.PublicKey)
	dom := fixtureDomain()
	auth := fixtureAuth3009(t)

	pre, err := dom.SigningPreimage(auth)
	if err != nil {
		t.Fatalf("SigningPreimage: %v", err)
	}
	// The preimage is exactly abi.encodePacked(0x1901, domSep, structHash).
	if len(pre) != 66 || pre[0] != 0x19 || pre[1] != 0x01 {
		t.Fatalf("preimage shape wrong: len=%d prefix=0x%02x%02x", len(pre), pre[0], pre[1])
	}

	digest, err := dom.Digest(auth)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}
	// digest == keccak256(preimage) (the token's _hashTypedDataV4 output).
	if common.Hash(digest) != crypto.Keccak256Hash(pre) {
		t.Fatalf("digest != keccak256(preimage)")
	}

	sig, err := SignPreimage(pre, priv)
	if err != nil {
		t.Fatalf("SignPreimage: %v", err)
	}
	if len(sig) != 65 {
		t.Fatalf("signature length = %d, want 65", len(sig))
	}
	// The assembled signature normalizes to v ∈ {27,28} for the token/Vault.
	if sig[64] != 27 && sig[64] != 28 {
		t.Fatalf("v = %d, want 27 or 28 (normalized)", sig[64])
	}

	got, err := RecoverSigner(digest, sig)
	if err != nil {
		t.Fatalf("RecoverSigner: %v", err)
	}
	if got != signer {
		t.Fatalf("recovered signer %s, want %s", got.Hex(), signer.Hex())
	}
}

// TestResultRoundTrip proves EncodeResult/DecodeResult are exact inverses — the
// §6.1 REQUEST_PAY success payload the enclave encrypts and the driver decodes.
func TestResultRoundTrip(t *testing.T) {
	priv := eip3009Key(t)
	dom := fixtureDomain()
	auth := fixtureAuth3009(t)
	pre, _ := dom.SigningPreimage(auth)
	sig, err := SignPreimage(pre, priv)
	if err != nil {
		t.Fatalf("SignPreimage: %v", err)
	}

	enc, err := auth.EncodeResult(sig)
	if err != nil {
		t.Fatalf("EncodeResult: %v", err)
	}
	got, gotSig, err := DecodeResult(enc)
	if err != nil {
		t.Fatalf("DecodeResult: %v", err)
	}
	if got.From != auth.From || got.To != auth.To || got.Value.Cmp(auth.Value) != 0 ||
		got.ValidAfter.Cmp(auth.ValidAfter) != 0 || got.ValidBefore.Cmp(auth.ValidBefore) != 0 || got.Nonce != auth.Nonce {
		t.Fatalf("auth round-trip mismatch")
	}
	if common.Bytes2Hex(gotSig) != common.Bytes2Hex(sig) {
		t.Fatalf("signature round-trip mismatch")
	}
}

// DONE-WHEN 3 — emit the shared Go↔Solidity vector consumed by the Foundry
// parity test (test/AgentVaultEip3009Parity.t.sol). Replaces the retired
// payment_auth.json parity.
func TestEmitEip3009Vector(t *testing.T) {
	priv := eip3009Key(t)
	dom := fixtureDomain()
	auth := fixtureAuth3009(t)

	sep, err := dom.Separator()
	if err != nil {
		t.Fatalf("Separator: %v", err)
	}
	sh, err := auth.StructHash()
	if err != nil {
		t.Fatalf("StructHash: %v", err)
	}
	pre, err := dom.SigningPreimage(auth)
	if err != nil {
		t.Fatalf("SigningPreimage: %v", err)
	}
	digest, err := dom.Digest(auth)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}
	sig, err := SignPreimage(pre, priv)
	if err != nil {
		t.Fatalf("SignPreimage: %v", err)
	}

	reqID := fixtureReqID()
	resHash := fixtureResourceHash()
	typehash := TransferWithAuthorizationTypehash()
	vec := map[string]any{
		"_comment":                          "Shared Go/Solidity vector for the §3 EIP-3009/EIP-712 authorization (pivot). Generated by go/pkg/authz TestEmitEip3009Vector.",
		"domainName":                        dom.Name,
		"domainVersion":                     dom.Version,
		"chainId":                           dom.ChainID.Uint64(),
		"verifyingContract":                 dom.VerifyingContract.Hex(),
		"transferWithAuthorizationTypehash": hexstr(typehash[:]),
		"from":                              auth.From.Hex(),
		"to":                                auth.To.Hex(),
		"value":                             auth.Value.String(),
		"validAfter":                        auth.ValidAfter.Uint64(),
		"validBefore":                       auth.ValidBefore.Uint64(),
		"nonce":                             hexstr(auth.Nonce[:]),
		"requestId":                         hexstr(reqID[:]),
		"resourceHash":                      hexstr(resHash[:]),
		"resourceString":                    eip3009Resource,
		"policyEpoch":                       1,
		"domainSeparator":                   hexstr(sep[:]),
		"structHash":                        hexstr(sh[:]),
		"preimage":                          hexstr(pre),
		"digest":                            hexstr(digest[:]),
		"signature":                         hexstr(sig),
		"signer":                            crypto.PubkeyToAddress(priv.PublicKey).Hex(),
	}

	out, err := json.MarshalIndent(vec, "", "  ")
	if err != nil {
		t.Fatalf("marshal vector: %v", err)
	}
	dir := filepath.Join("..", "..", "..", "test", "vectors")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir vectors: %v", err)
	}
	path := filepath.Join(dir, "eip3009_auth.json")
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
		t.Fatalf("write vector: %v", err)
	}
	t.Logf("wrote vector to %s", path)
}
