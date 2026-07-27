// Package authz implements the canonical AgentVault PaymentAuthorization and
// its §3 registered-TEE signing digest.
//
// This is the enclave-side (signing) half of the cross-language crypto spine.
// The Solidity Vault reconstructs the same authBytes and digest and recovers
// the signer with ecrecover (VLT-15). The two implementations are proven
// byte-identical by a shared test vector (see authz_test.go, which emits
// test/vectors/payment_auth.json, consumed by the Foundry parity test).
//
// Profile (§3, normative):
//
//	PaymentAuthorization(bytes32 profile, address vault, uint256 chainId,
//	    address to, uint256 value, bytes32 resourceHash, bytes32 requestId,
//	    uint256 validAfter, uint256 validBefore, bytes32 nonce, uint64 policyEpoch)
//
//	authBytes = abi.encode(<the 11 fields above, in order>)
//	messageHash = keccak256(authBytes)
//	digest = keccak256("\x19Ethereum Signed Message:\n32" ‖ messageHash)   (EIP-191)
//	signature = r(32) ‖ s(32) ‖ vRaw(1),  vRaw ∈ {0,1}
package authz

import (
	"crypto/ecdsa"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// profilePreimage is the exact §3 domain string keccak256-hashed into the
// profile constant. It must never change without a version bump.
const profilePreimage = "AgentVaultPaymentAuthorization:v1"

// ProfileV1 returns the §3 profile constant keccak256("AgentVaultPaymentAuthorization:v1").
func ProfileV1() [32]byte {
	return crypto.Keccak256Hash([]byte(profilePreimage))
}

// PaymentAuthorization is the §3 tuple the registered TEE machine signs and the
// Vault verifies at settle.
type PaymentAuthorization struct {
	Profile      [32]byte
	Vault        common.Address
	ChainID      *big.Int
	To           common.Address
	Value        *big.Int
	ResourceHash [32]byte
	RequestID    [32]byte
	ValidAfter   *big.Int
	ValidBefore  *big.Int
	Nonce        [32]byte
	PolicyEpoch  uint64
}

// authArgs is the ABI schema of the §3 tuple. Every field is a static (fixed
// 32-byte word) type, so the packed encoding is a bare concatenation of eleven
// 32-byte words with no offsets — byte-identical to Solidity abi.encode over
// the same field types (bytes32, address, uint256, ..., uint64).
func authArgs() abi.Arguments {
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	addressTy, _ := abi.NewType("address", "", nil)
	uint256Ty, _ := abi.NewType("uint256", "", nil)
	uint64Ty, _ := abi.NewType("uint64", "", nil)
	return abi.Arguments{
		{Type: bytes32Ty}, // profile
		{Type: addressTy}, // vault
		{Type: uint256Ty}, // chainId
		{Type: addressTy}, // to
		{Type: uint256Ty}, // value
		{Type: bytes32Ty}, // resourceHash
		{Type: bytes32Ty}, // requestId
		{Type: uint256Ty}, // validAfter
		{Type: uint256Ty}, // validBefore
		{Type: bytes32Ty}, // nonce
		{Type: uint64Ty},  // policyEpoch
	}
}

// AuthBytes returns abi.encode of the §3 tuple: the canonical bytes submitted
// to the sign server and reconstructed by the Vault.
func (a PaymentAuthorization) AuthBytes() ([]byte, error) {
	return authArgs().Pack(
		a.Profile,
		a.Vault,
		a.ChainID,
		a.To,
		a.Value,
		a.ResourceHash,
		a.RequestID,
		a.ValidAfter,
		a.ValidBefore,
		a.Nonce,
		a.PolicyEpoch,
	)
}

// DecodeAuthBytes is the exact inverse of AuthBytes: it unpacks the eleven §3
// fields from the canonical abi.encode bytes the enclave signed. The settle
// driver uses it to reconstruct the tuple it submits to Vault.settle.
func DecodeAuthBytes(b []byte) (PaymentAuthorization, error) {
	vals, err := authArgs().Unpack(b)
	if err != nil {
		return PaymentAuthorization{}, err
	}
	if len(vals) != 11 {
		return PaymentAuthorization{}, errBadFieldCount(len(vals))
	}
	return PaymentAuthorization{
		Profile:      vals[0].([32]byte),
		Vault:        vals[1].(common.Address),
		ChainID:      vals[2].(*big.Int),
		To:           vals[3].(common.Address),
		Value:        vals[4].(*big.Int),
		ResourceHash: vals[5].([32]byte),
		RequestID:    vals[6].([32]byte),
		ValidAfter:   vals[7].(*big.Int),
		ValidBefore:  vals[8].(*big.Int),
		Nonce:        vals[9].([32]byte),
		PolicyEpoch:  vals[10].(uint64),
	}, nil
}

func errBadFieldCount(n int) error {
	return fmt.Errorf("authBytes: decoded %d fields, want 11", n)
}

// MessageHash returns keccak256(authBytes) — the value the sign server hashes
// before applying the EIP-191 prefix.
func (a PaymentAuthorization) MessageHash() ([]byte, error) {
	b, err := a.AuthBytes()
	if err != nil {
		return nil, err
	}
	return crypto.Keccak256(b), nil
}

// Digest returns the §3 signing digest:
//
//	keccak256("\x19Ethereum Signed Message:\n32" ‖ keccak256(authBytes))
//
// accounts.TextHash applies the EIP-191 personal-sign prefix; with a 32-byte
// input it produces exactly the "\n32" form the tee-node sign server uses.
func (a PaymentAuthorization) Digest() ([]byte, error) {
	mh, err := a.MessageHash()
	if err != nil {
		return nil, err
	}
	return accounts.TextHash(mh), nil
}

// Sign produces the §3 signature over the digest: 65 bytes r ‖ s ‖ vRaw with
// vRaw ∈ {0,1} (the raw recovery id, as the sign server emits). The Vault
// normalizes v = vRaw + 27 before ecrecover.
func Sign(a PaymentAuthorization, priv *ecdsa.PrivateKey) ([]byte, error) {
	digest, err := a.Digest()
	if err != nil {
		return nil, err
	}
	return crypto.Sign(digest, priv)
}
