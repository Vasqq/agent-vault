// Package x402 is the agent-side standard x402 `exact` client (§4, SDK-01/04/05).
//
// The agent holds no payment-signing key (SDK-03): it receives the Enclave's
// per-request Reply-Key ciphertext, ECIES-decrypts it to the standard EIP-3009
// authorization + the pinned machine's signature, verifies the authorization
// against the selected Payment Terms and the request context, and builds the
// standard base64 X-PAYMENT header. Settlement is stock: the vendor's facilitator
// calls the token's transferWithAuthorization, which invokes the fund-holding
// Vault's EIP-1271 isValidSignature (§3). No custom Vault.settle participates.
package x402

import (
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"

	"sign-extension/pkg/authz"

	"github.com/ethereum/go-ethereum/common"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// Status is the single Agent Status returned per attempt (SDK-05).
type Status string

const (
	StatusPaid               Status = "PAID"
	StatusDeclined           Status = "DECLINED"
	StatusVaultPaused        Status = "VAULT_PAUSED"
	StatusEnclaveUnavailable Status = "ENCLAVE_UNAVAILABLE"
	StatusSettlementFailed   Status = "SETTLEMENT_FAILED"
)

// DeclineReason is the Gateway/Enclave outcome the SDK maps to a terminal Status.
type DeclineReason int

const (
	ReasonDeclined DeclineReason = iota
	ReasonVaultPaused
	ReasonUnavailable
	ReasonInvalidResult
	ReasonTimeout
)

// PaymentTerms is one §4 PaymentRequired `accepts` entry.
type PaymentTerms struct {
	Scheme            string
	Network           string
	Asset             common.Address
	PayTo             common.Address
	MaxAmountRequired *big.Int
	Resource          string
	MaxTimeoutSeconds int
}

// Config is the configured Vault's settlement identity the SDK matches on (SDK-01).
type Config struct {
	Scheme  string
	Network string
	Asset   common.Address
}

// PaymentPayload is the standard x402 EIP-3009 payload carried base64 in the
// X-PAYMENT header (§4): { from, to, value, validAfter, validBefore, nonce, v, r, s }.
type PaymentPayload struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Value       string `json:"value"`
	ValidAfter  string `json:"validAfter"`
	ValidBefore string `json:"validBefore"`
	Nonce       string `json:"nonce"`
	V           uint8  `json:"v"`
	R           string `json:"r"`
	S           string `json:"s"`
}

// ErrUnsupportedTerms is returned by SelectTerms when no advertised entry matches
// the configured (scheme, network, asset) (SDK-01).
var ErrUnsupportedTerms = errors.New("UNSUPPORTED_TERMS")

// SelectTerms picks the `accepts` entry whose (scheme, network, asset) matches the
// configured Vault's settlement token; if none matches it returns ErrUnsupportedTerms
// (SDK-01). The SDK is terms-driven: it does not hard-code network or asset.
func SelectTerms(accepts []PaymentTerms, cfg Config) (PaymentTerms, error) {
	for _, t := range accepts {
		if t.Scheme == cfg.Scheme && t.Network == cfg.Network && t.Asset == cfg.Asset {
			return t, nil
		}
	}
	return PaymentTerms{}, ErrUnsupportedTerms
}

// DecryptReply ECIES-decrypts the §6.1 Reply-Key ciphertext to the standard EIP-3009
// authorization fields and the machine signature (SDK-04). The reply private key is
// used only here and should be destroyed afterwards (SDK-03).
func DecryptReply(ciphertext []byte, replyPriv *ecdsa.PrivateKey) (authz.TransferAuthorization, []byte, error) {
	inner, err := teeutils.Decrypt(ciphertext, replyPriv)
	if err != nil {
		return authz.TransferAuthorization{}, nil, fmt.Errorf("reply-key decrypt: %w", err)
	}
	return authz.DecodeResult(inner)
}

// VerifyAndBuild verifies the decrypted authorization (SDK-04) and builds the
// X-PAYMENT PaymentPayload. It checks that the signature recovers to the pinned
// `machine` over the settlement token's EIP-712 digest, that `to`/`value` match the
// selected Payment Terms, and that `nonce == keccak256(abi.encode(requestId,
// resourceHash, policyEpoch))` for this request.
func VerifyAndBuild(
	auth authz.TransferAuthorization,
	sig []byte,
	terms PaymentTerms,
	machine common.Address,
	domain authz.EIP712Domain,
	requestID, resourceHash [32]byte,
	policyEpoch uint64,
) (PaymentPayload, error) {
	if len(sig) != 65 {
		return PaymentPayload{}, fmt.Errorf("signature length = %d, want 65", len(sig))
	}

	digest, err := domain.Digest(auth)
	if err != nil {
		return PaymentPayload{}, err
	}
	signer, err := authz.RecoverSigner(digest, sig)
	if err != nil {
		return PaymentPayload{}, fmt.Errorf("recover signer: %w", err)
	}
	if signer != machine {
		return PaymentPayload{}, fmt.Errorf("authorization signer %s != pinned machine %s", signer.Hex(), machine.Hex())
	}

	if auth.To != terms.PayTo {
		return PaymentPayload{}, fmt.Errorf("authorization to %s != terms payTo %s", auth.To.Hex(), terms.PayTo.Hex())
	}
	if terms.MaxAmountRequired == nil || auth.Value.Cmp(terms.MaxAmountRequired) != 0 {
		return PaymentPayload{}, fmt.Errorf("authorization value %s != terms amount %v", auth.Value, terms.MaxAmountRequired)
	}

	wantNonce, err := authz.ContextNonce(requestID, resourceHash, policyEpoch)
	if err != nil {
		return PaymentPayload{}, err
	}
	if auth.Nonce != wantNonce {
		return PaymentPayload{}, errors.New("authorization nonce != keccak256(requestId, resourceHash, policyEpoch)")
	}

	return PaymentPayload{
		From:        auth.From.Hex(),
		To:          auth.To.Hex(),
		Value:       auth.Value.String(),
		ValidAfter:  auth.ValidAfter.String(),
		ValidBefore: auth.ValidBefore.String(),
		Nonce:       "0x" + common.Bytes2Hex(auth.Nonce[:]),
		V:           sig[64],
		R:           "0x" + common.Bytes2Hex(sig[0:32]),
		S:           "0x" + common.Bytes2Hex(sig[32:64]),
	}, nil
}

// EncodeXPayment returns the base64(JSON) X-PAYMENT header value (§4).
func EncodeXPayment(p PaymentPayload) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// DecodeXPayment is the inverse of EncodeXPayment (vendor/facilitator side).
func DecodeXPayment(header string) (PaymentPayload, error) {
	raw, err := base64.StdEncoding.DecodeString(header)
	if err != nil {
		return PaymentPayload{}, fmt.Errorf("base64 X-PAYMENT: %w", err)
	}
	var p PaymentPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return PaymentPayload{}, fmt.Errorf("X-PAYMENT JSON: %w", err)
	}
	return p, nil
}

// MapDeclineReason maps a Gateway/Enclave outcome to the terminal Agent Status
// (SDK-05): any decline → DECLINED; VAULT_PAUSED → VAULT_PAUSED; unavailability,
// invalid result ciphertext/signature, or timeout → ENCLAVE_UNAVAILABLE.
func MapDeclineReason(r DeclineReason) Status {
	switch r {
	case ReasonVaultPaused:
		return StatusVaultPaused
	case ReasonUnavailable, ReasonInvalidResult, ReasonTimeout:
		return StatusEnclaveUnavailable
	default:
		return StatusDeclined
	}
}
