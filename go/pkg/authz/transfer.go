package authz

// EIP-3009 / EIP-712 signing spine (v4 pivot, §3).
//
// This is the enclave-side production signing profile: the standard EIP-3009
// TransferWithAuthorization, hashed via the settlement token's own EIP-712 domain,
// signed by submitting the EIP-712 PREIMAGE to the tee-node POST /sign endpoint
// (which computes EIP-191(keccak256(message)), so the preimage yields
// EIP-191(digest)). The milestone-2 Vault's isValidSignature recovers the signer
// over toEthSignedMessageHash(digest); the output of this package is exactly what
// it accepts (proven by the Go unit tests here and the shared Foundry parity
// vector test/vectors/eip3009_auth.json).
//
// It REPLACES the retired custom PaymentAuthorization/authBytes signing in the
// enclave path. (The legacy PaymentAuthorization type in authz.go is retained only
// for the not-yet-reworked vault-demo driver; the enclave no longer uses it.)

import (
	"crypto/ecdsa"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// The two EIP-712 type strings. These are the exact preimages the settlement
// token hashes (SettlementUSDT0 uses OZ EIP712 + this EIP-3009 typehash).
const (
	eip712DomainType = "EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"
	// solhint-style single line: must match SettlementUSDT0.TRANSFER_WITH_AUTHORIZATION_TYPEHASH.
	transferWithAuthorizationType = "TransferWithAuthorization(address from,address to,uint256 value,uint256 validAfter,uint256 validBefore,bytes32 nonce)"
)

// TransferAuthorization is the standard EIP-3009 TransferWithAuthorization the
// enclave signs on the fund-holding Vault's behalf (§3): from = the Vault.
type TransferAuthorization struct {
	From        common.Address
	To          common.Address
	Value       *big.Int
	ValidAfter  *big.Int
	ValidBefore *big.Int
	Nonce       [32]byte
}

// EIP712Domain is the settlement token's own EIP-712 domain (§3):
// { name: token.name(), version: "1", chainId, verifyingContract: token }.
type EIP712Domain struct {
	Name              string
	Version           string
	ChainID           *big.Int
	VerifyingContract common.Address
}

// EIP712DomainTypehash = keccak256(eip712DomainType).
func EIP712DomainTypehash() [32]byte {
	return crypto.Keccak256Hash([]byte(eip712DomainType))
}

// TransferWithAuthorizationTypehash = keccak256(transferWithAuthorizationType);
// equals SettlementUSDT0.TRANSFER_WITH_AUTHORIZATION_TYPEHASH.
func TransferWithAuthorizationTypehash() [32]byte {
	return crypto.Keccak256Hash([]byte(transferWithAuthorizationType))
}

// ContextNonce returns the §3 context-commitment nonce:
//
//	keccak256(abi.encode(bytes32 requestId, bytes32 resourceHash, uint64 policyEpoch))
//
// Unique per request, and binding the resource and epoch into the EIP-3009 nonce
// even though the token stores only the 32-byte nonce — so the Owner/Dashboard can
// recompute it to correlate a settlement to its request.
func ContextNonce(requestID, resourceHash [32]byte, policyEpoch uint64) ([32]byte, error) {
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	uint64Ty, _ := abi.NewType("uint64", "", nil)
	args := abi.Arguments{{Type: bytes32Ty}, {Type: bytes32Ty}, {Type: uint64Ty}}
	packed, err := args.Pack(requestID, resourceHash, policyEpoch)
	if err != nil {
		return [32]byte{}, fmt.Errorf("pack context nonce: %w", err)
	}
	return toArr(crypto.Keccak256(packed)), nil
}

// Separator returns the EIP-712 domainSeparator, byte-identical to OpenZeppelin
// EIP712._domainSeparatorV4():
//
//	keccak256(abi.encode(DOMAIN_TYPEHASH, keccak256(name), keccak256(version), chainId, verifyingContract))
func (d EIP712Domain) Separator() ([32]byte, error) {
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	uint256Ty, _ := abi.NewType("uint256", "", nil)
	addressTy, _ := abi.NewType("address", "", nil)
	args := abi.Arguments{{Type: bytes32Ty}, {Type: bytes32Ty}, {Type: bytes32Ty}, {Type: uint256Ty}, {Type: addressTy}}
	packed, err := args.Pack(
		EIP712DomainTypehash(),
		toArr(crypto.Keccak256([]byte(d.Name))),
		toArr(crypto.Keccak256([]byte(d.Version))),
		d.ChainID,
		d.VerifyingContract,
	)
	if err != nil {
		return [32]byte{}, fmt.Errorf("pack domain separator: %w", err)
	}
	return toArr(crypto.Keccak256(packed)), nil
}

// StructHash returns keccak256(abi.encode(TYPEHASH, from, to, value, validAfter,
// validBefore, nonce)) — the EIP-712 hashStruct of the TransferWithAuthorization.
func (a TransferAuthorization) StructHash() ([32]byte, error) {
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	addressTy, _ := abi.NewType("address", "", nil)
	uint256Ty, _ := abi.NewType("uint256", "", nil)
	args := abi.Arguments{
		{Type: bytes32Ty}, // typehash
		{Type: addressTy}, // from
		{Type: addressTy}, // to
		{Type: uint256Ty}, // value
		{Type: uint256Ty}, // validAfter
		{Type: uint256Ty}, // validBefore
		{Type: bytes32Ty}, // nonce
	}
	packed, err := args.Pack(TransferWithAuthorizationTypehash(), a.From, a.To, a.Value, a.ValidAfter, a.ValidBefore, a.Nonce)
	if err != nil {
		return [32]byte{}, fmt.Errorf("pack struct hash: %w", err)
	}
	return toArr(crypto.Keccak256(packed)), nil
}

// SigningPreimage returns the EIP-712 preimage abi.encodePacked(0x1901,
// domainSeparator, structHash) — the exact bytes submitted as the POST /sign
// `message` (NOT the digest). The node hashes it with keccak256 (yielding the
// digest) and signs the EIP-191 form.
func (d EIP712Domain) SigningPreimage(a TransferAuthorization) ([]byte, error) {
	sep, err := d.Separator()
	if err != nil {
		return nil, err
	}
	sh, err := a.StructHash()
	if err != nil {
		return nil, err
	}
	pre := make([]byte, 0, 2+32+32)
	pre = append(pre, 0x19, 0x01)
	pre = append(pre, sep[:]...)
	pre = append(pre, sh[:]...)
	return pre, nil
}

// Digest returns keccak256(SigningPreimage) — the settlement token's
// _hashTypedDataV4 output, i.e. the `hash` the Vault's isValidSignature receives.
func (d EIP712Domain) Digest(a TransferAuthorization) ([32]byte, error) {
	pre, err := d.SigningPreimage(a)
	if err != nil {
		return [32]byte{}, err
	}
	return toArr(crypto.Keccak256(pre)), nil
}

// NormalizeV returns a copy of the 65-byte signature with v ∈ {27,28}. The tee-node
// (and go-ethereum crypto.Sign) emit vRaw ∈ {0,1}; the token/Vault consume {27,28}.
func NormalizeV(sig []byte) ([]byte, error) {
	if len(sig) != 65 {
		return nil, fmt.Errorf("signature length = %d, want 65", len(sig))
	}
	out := make([]byte, 65)
	copy(out, sig)
	if out[64] < 27 {
		out[64] += 27
	}
	return out, nil
}

// SignPreimage mimics the tee-node POST /sign over the EIP-712 preimage: it computes
// EIP-191(keccak256(preimage)) and signs with priv, returning the 65-byte r‖s‖v
// signature normalized to v ∈ {27,28}. This is a test/local stand-in for the
// registered TEE machine key; production signing goes through POST /sign.
func SignPreimage(preimage []byte, priv *ecdsa.PrivateKey) ([]byte, error) {
	// keccak256(preimage) == digest; accounts.TextHash applies the EIP-191 prefix.
	h := accounts.TextHash(crypto.Keccak256(preimage))
	sig, err := crypto.Sign(h, priv)
	if err != nil {
		return nil, err
	}
	return NormalizeV(sig)
}

// RecoverSigner recovers the address that produced `sig` under the TEE convention —
// exactly what the Vault's isValidSignature computes:
// ECDSA.tryRecover(toEthSignedMessageHash(digest), sig). Accepts v ∈ {27,28} or {0,1}.
func RecoverSigner(digest [32]byte, sig []byte) (common.Address, error) {
	if len(sig) != 65 {
		return common.Address{}, fmt.Errorf("signature length = %d, want 65", len(sig))
	}
	s := make([]byte, 65)
	copy(s, sig)
	if s[64] >= 27 {
		s[64] -= 27 // go-ethereum SigToPub wants the raw recovery id {0,1}
	}
	pub, err := crypto.SigToPub(accounts.TextHash(digest[:]), s)
	if err != nil {
		return common.Address{}, err
	}
	return crypto.PubkeyToAddress(*pub), nil
}

// resultArgs is the §6.1 REQUEST_PAY success payload ABI schema:
// abi.encode(address from, address to, uint256 value, uint256 validAfter,
// uint256 validBefore, bytes32 nonce, bytes signature).
func resultArgs() abi.Arguments {
	addressTy, _ := abi.NewType("address", "", nil)
	uint256Ty, _ := abi.NewType("uint256", "", nil)
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	bytesTy, _ := abi.NewType("bytes", "", nil)
	return abi.Arguments{
		{Type: addressTy}, {Type: addressTy}, {Type: uint256Ty},
		{Type: uint256Ty}, {Type: uint256Ty}, {Type: bytes32Ty}, {Type: bytesTy},
	}
}

// EncodeResult ABI-encodes the §6.1 REQUEST_PAY success payload the enclave
// ECIES-encrypts to the Reply Key.
func (a TransferAuthorization) EncodeResult(sig []byte) ([]byte, error) {
	return resultArgs().Pack(a.From, a.To, a.Value, a.ValidAfter, a.ValidBefore, a.Nonce, sig)
}

// DecodeResult is the exact inverse of EncodeResult (used by tests and the driver).
func DecodeResult(b []byte) (TransferAuthorization, []byte, error) {
	vals, err := resultArgs().Unpack(b)
	if err != nil {
		return TransferAuthorization{}, nil, err
	}
	if len(vals) != 7 {
		return TransferAuthorization{}, nil, fmt.Errorf("result: decoded %d fields, want 7", len(vals))
	}
	return TransferAuthorization{
		From:        vals[0].(common.Address),
		To:          vals[1].(common.Address),
		Value:       vals[2].(*big.Int),
		ValidAfter:  vals[3].(*big.Int),
		ValidBefore: vals[4].(*big.Int),
		Nonce:       vals[5].([32]byte),
	}, vals[6].([]byte), nil
}

func toArr(b []byte) [32]byte {
	var a [32]byte
	copy(a[:], b)
	return a
}
