package extension

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"time"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/policy"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/flare-foundation/go-flare-common/pkg/tee/instruction"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// authValidityWindow is the §3 issuance window: validBefore = now + 300s.
const authValidityWindow = 300 * time.Second

// declinedLog is the single non-sensitive literal every payment refusal carries
// (§6.1, ENC-17): the requester and Gateway learn nothing beyond "declined".
const declinedLog = "payment declined"

// reRequestID matches the §6.1 Request ID: a lowercase 0x-prefixed 32-byte hex.
var reRequestID = regexp.MustCompile(`^0x[0-9a-f]{64}$`)

// reReplyPubKey matches an uncompressed secp256k1 public key (0x04‖X‖Y).
var reReplyPubKey = regexp.MustCompile(`^0x04[0-9a-fA-F]{128}$`)

// parsedRequest is the validated §6.1 REQUEST_PAY plaintext.
type parsedRequest struct {
	Credential  string
	RequestID   [32]byte
	PolicyEpoch uint64
	ReplyPubKey []byte // 65-byte uncompressed secp256k1
	PayTo       common.Address
	Value       *big.Int
	Resource    string
}

// processSetPolicy loads a §2 policy from a SET_POLICY instruction (ENC-03…06):
// decrypt the blob via the localhost sign server, validate the closed schema,
// deployment binding, and epoch, then store it, advance last-seen epoch, and
// reset the in-memory counters and consumed-Request-ID set.
func (e *Extension) processSetPolicy(action teetypes.Action, df *instruction.DataFixed) teetypes.ActionResult {
	if len(df.OriginalMessage) == 0 {
		return buildResult(action, df, nil, 0, fmt.Errorf("originalMessage is empty"))
	}

	instrEpoch, blob, err := decodeSetPolicyMessage(df.OriginalMessage)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("decoding SET_POLICY message: %v", err))
	}

	// ENC-03: ECIES-decrypt via the localhost sign server; on failure keep state.
	plaintext, err := decryptViaNode(e.signPort, blob)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("DECRYPT_FAILED: %v", err))
	}

	// ENC-04: §2 schema + deployment binding + body/instruction epoch equality.
	p, err := policy.Parse(plaintext)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("INVALID_POLICY: %v", err))
	}
	if err := p.MatchesDeployment(e.ownerAddr, e.vaultAddr, e.chainID.Int64()); err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("INVALID_POLICY: %v", err))
	}
	if p.PolicyEpoch != instrEpoch {
		return buildResult(action, df, nil, 0, fmt.Errorf("INVALID_POLICY: body epoch %d != instruction epoch %d", p.PolicyEpoch, instrEpoch))
	}

	e.mu.Lock()
	// ENC-05: the instruction epoch must be strictly greater than last-seen.
	if instrEpoch <= e.lastEpoch {
		e.mu.Unlock()
		return buildResult(action, df, nil, 0, fmt.Errorf("STALE_POLICY: epoch %d <= last-seen %d", instrEpoch, e.lastEpoch))
	}
	// ENC-06: accept — store, advance epoch, reset counters + consumed IDs.
	stored := p
	e.policy = &stored
	e.lastEpoch = instrEpoch
	e.counters.Reset()
	e.consumed = make(map[[32]byte]bool)
	e.mu.Unlock()

	data, err := abiEncodeUint64(instrEpoch)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("encoding result: %v", err))
	}
	return buildResult(action, df, data, 1, nil)
}

// processRequestPay evaluates a REQUEST_PAY against the loaded policy and, on a
// full pass, builds and machine-signs the §3 PaymentAuthorization and encrypts
// it to the request's Reply Key (ENC-07…18). Every refusal returns the uniform
// status-0 shape with the "payment declined" log; only a post-authentication
// policy-rule decline carries owner-detail ciphertext.
func (e *Extension) processRequestPay(action teetypes.Action, df *instruction.DataFixed) teetypes.ActionResult {
	now := e.nowFn()

	// ENC-10: startup quarantine.
	if now.Sub(e.startedAt) < e.quarantine {
		return e.paymentRefusal(action, df, nil)
	}
	if len(df.OriginalMessage) == 0 {
		return e.paymentRefusal(action, df, nil)
	}

	// §6.1: message = abi.encode(uint64 policyEpoch, bytes encRequest). The
	// stamped epoch is authoritative (the Vault bound the current epoch).
	stampedEpoch, encRequest, err := decodeRequestPayMessage(df.OriginalMessage)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}

	e.mu.RLock()
	p := e.policy
	e.mu.RUnlock()
	if p == nil { // ENC-02: NO_POLICY
		return e.paymentRefusal(action, df, nil)
	}

	// ENC-07: ECIES-decrypt encRequest via the localhost sign server.
	plaintext, err := decryptViaNode(e.signPort, encRequest)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}
	// ENC-08: closed §6.1 request schema (+ asset == USDT0).
	req, err := parseRequest(plaintext, e.usdt0Addr)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}

	// ENC-11: stamped epoch, request epoch, and policy epoch must all agree
	// (pre-authentication → uniform refusal, no owner-detail).
	if stampedEpoch != req.PolicyEpoch || stampedEpoch != p.PolicyEpoch {
		return e.paymentRefusal(action, df, nil)
	}
	// ENC-09: Credential authentication (pre-authentication → no owner-detail).
	if !policy.CredentialMatches(req.Credential, p.CredentialHash) {
		return e.paymentRefusal(action, df, nil)
	}

	// ENC-12: deterministic USDT0 → USD.
	usd1e8, err := policy.USDFromAtomic(req.Value, e.usdt0Decimals)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}

	e.mu.Lock()
	// ENC-21: authenticated replay protection — consume the Request ID before
	// rule evaluation and signing.
	if e.consumed[req.RequestID] {
		e.mu.Unlock()
		return e.paymentRefusal(action, df, nil)
	}
	e.consumed[req.RequestID] = true

	// ENC-13/14: inclusive-boundary rules in fixed order, recording every fail.
	decision := p.Evaluate(policy.PaymentEval{PayTo: req.PayTo, USD1e8: usd1e8}, e.counters, now)
	if !decision.Allowed {
		e.mu.Unlock()
		// ENC-18: owner-only refusal detail, encrypted to the monitoring key.
		return e.policyRefusal(action, df, p, req, usd1e8, decision, now)
	}

	// ENC-15: build the §3 standard EIP-3009 authorization (context nonce), submit
	// the EIP-712 preimage to localhost POST /sign for the registered-TEE
	// signature, update budget/rate counters at issuance, then ECIES-encrypt the
	// authorization fields + signature to the Reply Key per §6.1.
	auth, err := e.buildAuthorization(stampedEpoch, req, now)
	if err != nil {
		e.mu.Unlock()
		return e.paymentRefusal(action, df, nil)
	}
	// The node hashes the submitted PREIMAGE with keccak256 (yielding the EIP-712
	// digest) and signs EIP-191(digest) — so the Vault's isValidSignature recovers
	// the machine over toEthSignedMessageHash(digest). Submit the preimage, NOT the
	// digest (§3, the one load-bearing hash-domain handoff).
	preimage, err := e.tokenDomain().SigningPreimage(auth)
	if err != nil {
		e.mu.Unlock()
		return e.paymentRefusal(action, df, nil)
	}
	rawSig, err := signViaNode(e.signPort, preimage)
	if err != nil {
		e.mu.Unlock()
		return e.paymentRefusal(action, df, nil)
	}
	// tee-node emits vRaw ∈ {0,1}; the assembled signature normalizes to v ∈ {27,28}.
	sig, err := authz.NormalizeV(rawSig)
	if err != nil {
		e.mu.Unlock()
		return e.paymentRefusal(action, df, nil)
	}
	e.counters.RecordIssuance(usd1e8, now)
	e.mu.Unlock()

	// §6.1 REQUEST_PAY success: abi.encode(from,to,value,validAfter,validBefore,nonce,signature).
	inner, err := auth.EncodeResult(sig)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}
	cipher, err := eciesEncrypt(req.ReplyPubKey, inner)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}
	return buildResult(action, df, cipher, 1, nil)
}

// paymentRefusal returns the uniform §6.1 payment refusal: status 0, the fixed
// "payment declined" log, and optional owner-detail ciphertext (nil for every
// refusal except a post-authentication policy-rule decline).
func (e *Extension) paymentRefusal(action teetypes.Action, df *instruction.DataFixed, data []byte) teetypes.ActionResult {
	ar := buildResult(action, df, data, 0, nil)
	ar.Log = declinedLog
	return ar
}

// policyRefusal builds the ENC-18 owner-only refusal detail — the §6.1 JSON
// { timestamp, payTo, usd, failedRuleIds } encrypted to the Owner-Monitoring
// Key — and returns it as the refusal's data. The requester still sees only the
// uniform decline.
func (e *Extension) policyRefusal(action teetypes.Action, df *instruction.DataFixed, p *policy.Policy, req parsedRequest, usd1e8 *big.Int, d policy.Decision, now time.Time) teetypes.ActionResult {
	detail := map[string]any{
		"timestamp":     now.Unix(),
		"payTo":         req.PayTo.Hex(),
		"usd":           policy.USD1e8ToString(usd1e8),
		"failedRuleIds": d.FailedRuleIDs,
	}
	plain, err := json.Marshal(detail)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}
	cipher, err := eciesEncrypt(p.OwnerMonitoringPubKey, plain)
	if err != nil {
		return e.paymentRefusal(action, df, nil)
	}
	return e.paymentRefusal(action, df, cipher)
}

// buildAuthorization populates the §3 standard EIP-3009 TransferWithAuthorization
// from a validated request: `from` = the Vault, `to` = payTo, `value` passed
// through, `validAfter` = 0, `validBefore` = issuance + 300, and `nonce` = the §3
// context commitment keccak256(abi.encode(requestId, resourceHash, policyEpoch)).
// The four-rule gate has already passed at the call site.
func (e *Extension) buildAuthorization(stampedEpoch uint64, req parsedRequest, now time.Time) (authz.TransferAuthorization, error) {
	resourceHash := crypto.Keccak256Hash([]byte(req.Resource))
	nonce, err := authz.ContextNonce(req.RequestID, resourceHash, stampedEpoch)
	if err != nil {
		return authz.TransferAuthorization{}, fmt.Errorf("deriving context nonce: %v", err)
	}
	return authz.TransferAuthorization{
		From:        e.vaultAddr,
		To:          req.PayTo,
		Value:       req.Value,
		ValidAfter:  big.NewInt(0),
		ValidBefore: big.NewInt(now.Unix() + int64(authValidityWindow.Seconds())),
		Nonce:       nonce,
	}, nil
}

// tokenDomain is the settlement token's EIP-712 domain (§3), used to hash the
// EIP-3009 authorization into the preimage submitted to POST /sign.
func (e *Extension) tokenDomain() authz.EIP712Domain {
	return authz.EIP712Domain{
		Name:              e.usdt0Name,
		Version:           e.usdt0Version,
		ChainID:           e.chainID,
		VerifyingContract: e.usdt0Addr,
	}
}

// parseRequest strictly decodes and validates the §6.1 REQUEST_PAY plaintext
// (ENC-08). Unknown fields, a malformed field, a non-positive amount, or an
// asset other than the deployment's USDT0 make the request invalid.
func parseRequest(b []byte, usdt0 common.Address) (parsedRequest, error) {
	var zero parsedRequest
	type wire struct {
		Credential  *string `json:"credential"`
		RequestID   *string `json:"requestId"`
		PolicyEpoch *uint64 `json:"policyEpoch"`
		ReplyPubKey *string `json:"replyPubKey"`
		PayTo       *string `json:"payTo"`
		ValueAtomic *string `json:"valueAtomic"`
		Asset       *string `json:"asset"`
		Resource    *string `json:"resource"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var w wire
	if err := dec.Decode(&w); err != nil {
		return zero, fmt.Errorf("request JSON: %w", err)
	}
	if dec.More() {
		return zero, fmt.Errorf("request JSON: trailing data")
	}
	if w.Credential == nil || w.RequestID == nil || w.PolicyEpoch == nil || w.ReplyPubKey == nil ||
		w.PayTo == nil || w.ValueAtomic == nil || w.Asset == nil || w.Resource == nil {
		return zero, fmt.Errorf("request missing a required §6.1 field")
	}

	if *w.Credential == "" {
		return zero, fmt.Errorf("credential empty")
	}
	if !reRequestID.MatchString(*w.RequestID) {
		return zero, fmt.Errorf("requestId not a lowercase 0x 32-byte hex")
	}
	if !reReplyPubKey.MatchString(*w.ReplyPubKey) {
		return zero, fmt.Errorf("replyPubKey not an uncompressed secp256k1 key")
	}
	replyPub := common.FromHex(*w.ReplyPubKey)
	if _, err := crypto.UnmarshalPubkey(replyPub); err != nil {
		return zero, fmt.Errorf("replyPubKey not a valid curve point: %w", err)
	}
	if !common.IsHexAddress(*w.PayTo) {
		return zero, fmt.Errorf("payTo not an address")
	}
	if !common.IsHexAddress(*w.Asset) {
		return zero, fmt.Errorf("asset not an address")
	}
	if common.HexToAddress(*w.Asset) != usdt0 {
		return zero, fmt.Errorf("asset != deployment USDT0")
	}
	value, ok := new(big.Int).SetString(*w.ValueAtomic, 10)
	if !ok || value.Sign() <= 0 {
		return zero, fmt.Errorf("valueAtomic not a positive base-10 integer")
	}
	if *w.Resource == "" {
		return zero, fmt.Errorf("resource empty")
	}

	return parsedRequest{
		Credential:  *w.Credential,
		RequestID:   common.HexToHash(*w.RequestID),
		PolicyEpoch: *w.PolicyEpoch,
		ReplyPubKey: replyPub,
		PayTo:       common.HexToAddress(*w.PayTo),
		Value:       value,
		Resource:    *w.Resource,
	}, nil
}

// eciesEncrypt ECIES-encrypts plaintext to an uncompressed secp256k1 public key
// (§3 profile: secp256k1 + AES-128 + SHA-256, matching the tee-node endpoints).
func eciesEncrypt(pubKey []byte, plaintext []byte) ([]byte, error) {
	pub, err := crypto.UnmarshalPubkey(pubKey)
	if err != nil {
		return nil, fmt.Errorf("unmarshal recipient key: %w", err)
	}
	return teeutils.Encrypt(plaintext, pub)
}

// signViaNode submits the canonical authBytes to the TEE node's POST /sign
// endpoint (machine key). The node hashes with keccak256, applies the EIP-191
// prefix, and signs; the returned 65-byte signature (vRaw ∈ {0,1}) recovers to
// the machine identity over the §3 digest. Per REQUIREMENTS the enclave rejects
// a response whose echoed message differs from what it submitted.
func signViaNode(signPort int, message []byte) ([]byte, error) {
	url := fmt.Sprintf("http://localhost:%d/sign", signPort)
	reqBody, _ := json.Marshal(teetypes.SignRequest{Message: message})

	resp, err := http.DefaultClient.Post(url, "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("request error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("node returned %d: %s", resp.StatusCode, string(b))
	}

	var sr teetypes.SignResponse
	if err := json.NewDecoder(resp.Body).Decode(&sr); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if !bytes.Equal(sr.Message, message) {
		return nil, fmt.Errorf("sign server echoed a different message")
	}
	if len(sr.Signature) != 65 {
		return nil, fmt.Errorf("signature length = %d, want 65", len(sr.Signature))
	}
	return sr.Signature, nil
}
