package main

import (
	"bytes"
	"math/big"
	"strings"
	"testing"

	"sign-extension/pkg/authz"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// TestSettlePackingMatchesAuthBytes proves the driver's settle ABI + authTuple
// (with its abi tags) pack the §3 tuple identically to authz.AuthBytes. Because
// all eleven fields are static, the tuple is inlined right after the 4-byte
// selector, so the packed calldata[4:4+352] must equal authBytes exactly — the
// same bytes the machine signed and the Vault reconstructs. A field-order or
// abi-tag mistake in authTuple would break this.
func TestSettlePackingMatchesAuthBytes(t *testing.T) {
	auth := authz.PaymentAuthorization{
		Profile:      authz.ProfileV1(),
		Vault:        common.HexToAddress("0x9b6D1f3ff6D6f00Bb074E94738d5855defEcf0a1"),
		ChainID:      big.NewInt(114),
		To:           common.HexToAddress("0x2222222222222222222222222222222222222222"),
		Value:        big.NewInt(120000),
		ResourceHash: crypto.Keccak256Hash([]byte("https://api.example.com/v1/report")),
		RequestID:    crypto.Keccak256Hash([]byte("req")),
		ValidAfter:   big.NewInt(0),
		ValidBefore:  big.NewInt(1893456000),
		Nonce:        crypto.Keccak256Hash([]byte("nonce")),
		PolicyEpoch:  0,
	}
	authBytes, err := auth.AuthBytes()
	if err != nil {
		t.Fatalf("AuthBytes: %v", err)
	}
	if len(authBytes) != 11*32 {
		t.Fatalf("authBytes length %d, want 352", len(authBytes))
	}

	vAbi, err := abi.JSON(strings.NewReader(vaultABI))
	if err != nil {
		t.Fatalf("parse vaultABI: %v", err)
	}
	sig := make([]byte, 65)
	packed, err := vAbi.Pack("settle", toTuple(auth), sig)
	if err != nil {
		t.Fatalf("pack settle: %v", err)
	}

	// calldata = selector(4) ++ tuple-inline(352) ++ (bytes offset/len/data)
	inlineTuple := packed[4 : 4+352]
	if !bytes.Equal(inlineTuple, authBytes) {
		t.Fatalf("packed tuple != authBytes\n got %x\nwant %x", inlineTuple, authBytes)
	}
}
