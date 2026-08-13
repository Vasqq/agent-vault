// Package agentpay is the x402 payment orchestration AgentVault's MCP server
// (a later task) calls. It re-authors go/tools/cmd/x402-http-agent's inline
// flow as a reusable, agent-blind package: given a Vendor's x402
// PaymentRequired terms, it obtains a machine-signed EIP-3009 authorization
// for those terms from the Enclave — via a separate, Owner-run Gateway over
// HTTP, never on-chain directly — and settles against the standard x402
// Vendor. agentpay holds no signing key and constructs no chain transaction;
// go/pkg/x402 (called, never modified) is the crypto core.
package agentpay

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/x402"
	"sign-extension/tools/pkg/fccutils"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// Config configures a Client against one Vault, one Gateway, and the one
// settlement (scheme, network, asset) the orchestration matches on (SDK-01).
type Config struct {
	Credential string // bearer secret; presented only inside the encrypted request — never logged
	Vault      common.Address

	ProxyURL   string // the Enclave's proxy: GET /info, GET /state
	GatewayURL string // the separate, Owner-run relay (POST /relay); agentpay holds no key
	RPCURL     string

	Scheme  string
	Network string
	Asset   common.Address

	EnclavePollTimeout time.Duration // bounds the Gateway round trip (Task 0 measurement)

	// Beyond the plan's Task 1 Config sketch: required to build the settlement
	// token's EIP-712 domain for x402.VerifyAndBuild (SDK-04). Flagged in the
	// Task 1 report — the plan's literal listing didn't include them.
	ChainID      *big.Int
	TokenName    string
	TokenVersion string
}

// Client is the x402 orchestration entry point. Construct with New.
type Client struct {
	cfg    Config
	reader chainReader
	http   *http.Client
}

// New constructs a Client. Dialing cfg.RPCURL makes no network call itself
// (go-ethereum's HTTP RPC transport connects lazily on first use).
func New(cfg Config) (*Client, error) {
	rpc, err := ethclient.Dial(cfg.RPCURL)
	if err != nil {
		return nil, fmt.Errorf("agentpay: dial RPC: %w", err)
	}
	vAbi, err := abi.JSON(strings.NewReader(vaultABI))
	if err != nil {
		return nil, fmt.Errorf("agentpay: vault ABI: %w", err)
	}
	tAbi, err := abi.JSON(strings.NewReader(tokenABI))
	if err != nil {
		return nil, fmt.Errorf("agentpay: token ABI: %w", err)
	}
	reader := &boundChainReader{
		vaultC: bind.NewBoundContract(cfg.Vault, vAbi, rpc, rpc, rpc),
		tokenC: bind.NewBoundContract(cfg.Asset, tAbi, rpc, rpc, rpc),
	}
	return newWithReader(cfg, reader), nil
}

// newWithReader is New with an injected chainReader — used by tests to run
// without a live chain. Production always goes through New.
func newWithReader(cfg Config, r chainReader) *Client {
	return &Client{cfg: cfg, reader: r, http: &http.Client{}}
}

// --- on-chain view reads -----------------------------------------------------
//
// Vault: policyEpoch/activeMachine/paused. Token: balanceOf. agentpay reads
// only; requestPayment is deliberately absent from this ABI — the separate
// Gateway (Task 1b) is the only thing that ever submits it. agentpay holds no
// signing key and constructs no chain transaction.
const vaultABI = `[
 {"type":"function","name":"policyEpoch","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint64"}]},
 {"type":"function","name":"activeMachine","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"address"}]},
 {"type":"function","name":"paused","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"bool"}]}
]`

const tokenABI = `[
 {"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"name":"a","type":"address"}],"outputs":[{"name":"","type":"uint256"}]}
]`

// chainReader is the on-chain view surface agentpay needs. The production
// implementation (boundChainReader) wraps go-ethereum bind.BoundContract
// calls; tests inject a fake so Pay/VaultInfo run without a live chain.
type chainReader interface {
	PolicyEpoch(ctx context.Context) (uint64, error)
	ActiveMachine(ctx context.Context) (common.Address, error)
	Paused(ctx context.Context) (bool, error)
	TokenBalance(ctx context.Context, addr common.Address) (*big.Int, error)
}

type boundChainReader struct {
	vaultC *bind.BoundContract
	tokenC *bind.BoundContract
}

func (r *boundChainReader) PolicyEpoch(ctx context.Context) (uint64, error) {
	var out []interface{}
	if err := r.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "policyEpoch"); err != nil {
		return 0, err
	}
	return out[0].(uint64), nil
}

func (r *boundChainReader) ActiveMachine(ctx context.Context) (common.Address, error) {
	var out []interface{}
	if err := r.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "activeMachine"); err != nil {
		return common.Address{}, err
	}
	return out[0].(common.Address), nil
}

func (r *boundChainReader) Paused(ctx context.Context) (bool, error) {
	var out []interface{}
	if err := r.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "paused"); err != nil {
		return false, err
	}
	return out[0].(bool), nil
}

func (r *boundChainReader) TokenBalance(ctx context.Context, addr common.Address) (*big.Int, error) {
	var out []interface{}
	if err := r.tokenC.Call(&bind.CallOpts{Context: ctx}, &out, "balanceOf", addr); err != nil {
		return nil, err
	}
	return out[0].(*big.Int), nil
}

// The §4 PaymentRequired `accepts` entry shape (mirrors x402-http-agent's
// acceptEntry — see go/tools/cmd/x402-http-agent/main.go).
type acceptEntry struct {
	Scheme            string `json:"scheme"`
	Network           string `json:"network"`
	MaxAmountRequired string `json:"maxAmountRequired"`
	Resource          string `json:"resource"`
	PayTo             string `json:"payTo"`
	MaxTimeoutSeconds int    `json:"maxTimeoutSeconds"`
	Extra             struct {
		TokenAddress string `json:"tokenAddress"`
	} `json:"extra"`
}

type paymentRequired struct {
	X402Version string        `json:"x402Version"`
	Accepts     []acceptEntry `json:"accepts"`
}

// Discover obtains the Vendor's x402 PaymentRequired terms — target is either
// a resource URL (Discover GETs it and expects HTTP 402) or a raw 402 JSON
// body — and selects the `accepts` entry matching this Client's configured
// (scheme, network, asset) via x402.SelectTerms (SDK-01). If none matches, it
// returns an error wrapping x402.ErrUnsupportedTerms. Read-only: no funds
// move, and no Gateway or RPC call is made either way.
func (c *Client) Discover(ctx context.Context, target string) (x402.PaymentTerms, error) {
	body, err := c.fetch402Body(ctx, target)
	if err != nil {
		return x402.PaymentTerms{}, err
	}

	var pr paymentRequired
	if err := json.Unmarshal(body, &pr); err != nil {
		return x402.PaymentTerms{}, fmt.Errorf("agentpay: parse 402 body: %w", err)
	}

	accepts := make([]x402.PaymentTerms, 0, len(pr.Accepts))
	for _, a := range pr.Accepts {
		price, ok := new(big.Int).SetString(a.MaxAmountRequired, 10)
		if !ok {
			continue // malformed entry; SelectTerms reports UnsupportedTerms if nothing else matches
		}
		accepts = append(accepts, x402.PaymentTerms{
			Scheme:            a.Scheme,
			Network:           a.Network,
			Asset:             common.HexToAddress(a.Extra.TokenAddress),
			PayTo:             common.HexToAddress(a.PayTo),
			MaxAmountRequired: price,
			Resource:          a.Resource,
			MaxTimeoutSeconds: a.MaxTimeoutSeconds,
		})
	}

	terms, err := x402.SelectTerms(accepts, x402.Config{Scheme: c.cfg.Scheme, Network: c.cfg.Network, Asset: c.cfg.Asset})
	if err != nil {
		return x402.PaymentTerms{}, fmt.Errorf("agentpay: discover: %w", err)
	}
	return terms, nil
}

// fetch402Body returns the raw 402 JSON body, either by parsing target
// in-place (it already looks like a JSON object) or by GETing it as a
// resource URL and requiring an HTTP 402 response.
func (c *Client) fetch402Body(ctx context.Context, target string) ([]byte, error) {
	trimmed := strings.TrimSpace(target)
	if strings.HasPrefix(trimmed, "{") {
		return []byte(trimmed), nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("agentpay: build discover request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("agentpay: GET %s: %w", target, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("agentpay: read 402 body: %w", err)
	}
	if resp.StatusCode != http.StatusPaymentRequired {
		return nil, fmt.Errorf("agentpay: GET %s: expected 402, got %d", target, resp.StatusCode)
	}
	return body, nil
}

// --- Pay ---------------------------------------------------------------------

// PayResult is the terminal outcome of one Pay attempt (SDK-05) — exactly one
// Agent Status, plus the settlement tx hash and the Vendor's body on PAID
// (SDK-06). It never carries the Credential, the Reply private key, a bearer
// Authorization, or any policy detail.
type PayResult struct {
	Status x402.Status
	TxHash string // set on PAID
	Body   []byte // the Vendor's HTTP-200 body, set on PAID (SDK-06/MCP-06)
}

// VaultInfo is the non-sensitive Vault state vault_info exposes (MCP-04):
// never the four policy rules, remaining budget, counters, or a Reason Code.
type VaultInfo struct {
	Paused       bool
	Balance      *big.Int
	PolicyLoaded *bool // nil = unavailable (Enclave /state via proxy down); never guessed
}

// gatewayRequest/gatewayResponse are agentpay's HTTP contract with the
// separate, Owner-run Gateway (Task 1b: POST {GatewayURL}/relay). The Gateway
// performs the on-chain Vault.requestPayment relay + result poll that
// agentpay itself never does — agentpay holds no key and constructs no chain
// transaction. This contract is agentpay's own (Task 1b doesn't exist yet);
// flagged in the Task 1 report.
type gatewayRequest struct {
	AttemptID string `json:"attemptId"`
	EncReq    string `json:"encReq"` // base64 ECIES ciphertext; opaque to the Gateway
}

const (
	gatewayStatusOK          = "OK"
	gatewayStatusDeclined    = "DECLINED"
	gatewayStatusVaultPaused = "VAULT_PAUSED"
)

type gatewayResponse struct {
	Status           string `json:"status"`
	ResultCiphertext string `json:"resultCiphertext,omitempty"`
	InstructionID    string `json:"instructionId,omitempty"`
}

// httpStatusFrontRun is a best-effort retry trigger: an HTTP status a vendor
// may use to signal a retryable settlement conflict (SDK-07). 409 Conflict is
// the idiomatic HTTP mapping.
//
// CONFIRMED against the live reference server we ship against
// (../flare-hardhat-starter/scripts/x402/server.ts): that server returns HTTP
// 402 for every settlement-stage failure and is NOT response-idempotent (it
// re-runs verify/settle per request with no prepared-response cache). So this
// branch never fires there — a settle failure surfaces as SETTLEMENT_FAILED,
// and a consumed-nonce/front-run failure is terminal (unrecoverable by an
// identical retry; the token's one-time nonce prevents any double-settle
// regardless). The branch is retained as best-effort interop for a vendor that
// DOES signal a retryable conflict via 409. See REQUIREMENTS.md SDK-07 (v4.1).
const httpStatusFrontRun = http.StatusConflict

// Pay requests payment for terms from the Enclave — via the separate Gateway
// over HTTP, never on-chain directly (agentpay holds no key and constructs no
// chain transaction) — and, on acceptance, settles against the Vendor's
// resource with the standard x402 X-PAYMENT header. Synchronous; onProgress
// (if non-nil) is called at "submitted", "mined", "enclave-result",
// "settling", and "settled" on the happy path. Pay never logs or returns the
// Credential, the Reply private key, or a bearer Authorization.
func (c *Client) Pay(ctx context.Context, attemptID, resource string, terms x402.PaymentTerms, onProgress func(stage string)) PayResult {
	progress := func(stage string) {
		if onProgress != nil {
			onProgress(stage)
		}
	}

	// SDK-08: verify the Enclave's /info-reported machine against the Vault's
	// pinned activeMachine before encrypting anything to it. machineAddr is
	// derived from MachineData.PublicKey — the on-chain-registered machine
	// key the Vault's activeMachine actually pins to (mirrors the proven
	// driver, x402-http-agent/main.go:179-186) — and is the SAME identity
	// used below both as the ECIES encryption target and as the expected
	// signer in x402.VerifyAndBuild: one identity end to end. TeeInfo.PublicKey
	// (what fccutils.TeeProxyId parses) is a different key used in the
	// proxy/attestation-registration path, not the settle-path machine
	// identity, and must never be compared to activeMachine here (fix round 1:
	// an earlier version wrongly did, via TeeProxyId, and would have rejected
	// every payment against a live enclave).
	teeInfo, err := fccutils.TeeInfo(c.cfg.ProxyURL)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	encPub, err := teetypes.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	machineAddr := crypto.PubkeyToAddress(*encPub)
	activeMachine, err := c.reader.ActiveMachine(ctx)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	if machineAddr != activeMachine {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}

	epoch, err := c.reader.PolicyEpoch(ctx)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}

	// SDK-02: build + ECIES-encrypt the request. The Credential and Reply
	// private key live only in local variables here — never logged, never
	// returned to the caller.
	reqID, err := random32()
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	replyPriv, replyPub, err := genKeypair()
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	reqJSON := buildRequestJSON(c.cfg.Credential, reqID, epoch, replyPub, terms.PayTo, terms.Asset, terms.MaxAmountRequired, terms.Resource)
	encReq, err := teeutils.Encrypt(reqJSON, encPub)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}

	progress("submitted")

	gwResp, err := c.postGateway(ctx, attemptID, encReq)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	progress("mined")
	progress("enclave-result")

	switch gwResp.Status {
	case gatewayStatusVaultPaused:
		return PayResult{Status: x402.StatusVaultPaused}
	case gatewayStatusDeclined:
		return PayResult{Status: x402.StatusDeclined}
	case gatewayStatusOK:
		// fall through to SDK-04 decrypt/verify below.
	default:
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}

	resultCiphertext, err := base64.StdEncoding.DecodeString(gwResp.ResultCiphertext)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	auth, sig, err := x402.DecryptReply(resultCiphertext, replyPriv)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}

	dom := authz.EIP712Domain{Name: c.cfg.TokenName, Version: c.cfg.TokenVersion, ChainID: c.cfg.ChainID, VerifyingContract: c.cfg.Asset}
	resHash := crypto.Keccak256Hash([]byte(terms.Resource))
	payload, err := x402.VerifyAndBuild(auth, sig, terms, machineAddr, dom, reqID, resHash, epoch)
	if err != nil {
		return PayResult{Status: x402.StatusEnclaveUnavailable}
	}
	header, err := encodeServerXPayment(payload, terms.Asset)
	if err != nil {
		return PayResult{Status: x402.StatusSettlementFailed}
	}

	progress("settling")
	status, body, txHash, err := c.settle(ctx, resource, header)
	if err == nil && status == http.StatusOK {
		progress("settled")
		return PayResult{Status: x402.StatusPaid, TxHash: txHash, Body: body}
	}
	if status == httpStatusFrontRun {
		// SDK-07: the Vendor's standard consumed-authorization/front-run
		// settlement failure — re-present the IDENTICAL X-PAYMENT exactly once.
		status, body, txHash, err = c.settle(ctx, resource, header)
		if err == nil && status == http.StatusOK {
			progress("settled")
			return PayResult{Status: x402.StatusPaid, TxHash: txHash, Body: body}
		}
	}
	return PayResult{Status: x402.StatusSettlementFailed}
}

// postGateway POSTs the ECIES-encrypted request to the Gateway and returns its
// parsed response, bounded by cfg.EnclavePollTimeout. Any failure — transport
// error, non-200, or a blown deadline — is reported as a single error; Pay
// maps all of them to ENCLAVE_UNAVAILABLE (J5: unreachable and timeout collapse
// to the same Agent Status).
func (c *Client) postGateway(ctx context.Context, attemptID string, encReq []byte) (gatewayResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.EnclavePollTimeout)
	defer cancel()

	reqBody, err := json.Marshal(gatewayRequest{AttemptID: attemptID, EncReq: base64.StdEncoding.EncodeToString(encReq)})
	if err != nil {
		return gatewayResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.cfg.GatewayURL, "/")+"/relay", bytes.NewReader(reqBody))
	if err != nil {
		return gatewayResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return gatewayResponse{}, fmt.Errorf("agentpay: gateway unreachable or timed out: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return gatewayResponse{}, fmt.Errorf("agentpay: gateway returned %d", resp.StatusCode)
	}
	var gr gatewayResponse
	if err := json.NewDecoder(resp.Body).Decode(&gr); err != nil {
		return gatewayResponse{}, fmt.Errorf("agentpay: decode gateway response: %w", err)
	}
	return gr, nil
}

// settle GETs resource with the given X-PAYMENT header and reports the
// Vendor's status, body, and (on 200) the settlement tx hash extracted from
// the standard X-Payment-Response header.
func (c *Client) settle(ctx context.Context, resource, xPayment string) (status int, body []byte, txHash string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resource, nil)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("X-PAYMENT", xPayment)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, "", err
	}
	return resp.StatusCode, body, extractTxHash(resp.Header), nil
}

// extractTxHash decodes the standard §4 SettlementResponse carried base64 in
// X-Payment-Response and returns its transactionHash, or "" if absent/malformed.
func extractTxHash(h http.Header) string {
	xr := h.Get("X-Payment-Response")
	if xr == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(xr)
	if err != nil {
		return ""
	}
	var pr struct {
		TransactionHash string `json:"transactionHash"`
	}
	if json.Unmarshal(raw, &pr) != nil {
		return ""
	}
	return pr.TransactionHash
}

// serverPayload is the reference x402 server's expected X-PAYMENT JSON — the
// standard §4 EIP-3009 payload plus an explicit `token` field the server
// reads to resolve the settlement asset before calling
// facilitator.verifyPayment/settlePayment
// (../flare-hardhat-starter/scripts/x402/server.ts, ~lines 142-190). Without
// it, ethers throws ("unsupported addressable value") and the server 402s
// "Payment verification failed" — the bug this type fixes. x402.PaymentPayload
// / x402.EncodeXPayment (go/pkg/x402, never modified) stay the deliberately
// token-less standard §4 encoder; this wrapper mirrors the proven
// x402-http-agent driver (go/tools/cmd/x402-http-agent/main.go, same name,
// same field set, same json tags) so agentpay's settlement request carries
// the field this specific server's wire contract requires.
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

// encodeServerXPayment returns the base64(JSON) X-PAYMENT header value
// carrying token — mirrors x402-http-agent's encodeServerXPayment exactly.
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

// buildRequestJSON builds the SDK-02 REQUEST_PAY plaintext (mirrors
// x402-http-agent's buildRequestJSON) — credential, requestId, policyEpoch,
// replyPubKey, payTo, valueAtomic, asset, resource — ECIES-encrypted to the
// Enclave's public key before it ever leaves Pay.
func buildRequestJSON(credential string, reqID [32]byte, epoch uint64, replyPub []byte, payTo, asset common.Address, value *big.Int, resource string) []byte {
	m := map[string]any{
		"credential":  credential,
		"requestId":   common.BytesToHash(reqID[:]).Hex(),
		"policyEpoch": epoch,
		"replyPubKey": "0x" + common.Bytes2Hex(replyPub),
		"payTo":       payTo.Hex(),
		"valueAtomic": value.String(),
		"asset":       asset.Hex(),
		"resource":    resource,
	}
	b, _ := json.Marshal(m) // a map of strings/uint64; Marshal cannot fail here
	return b
}

// genKeypair generates the per-request ephemeral Reply Key (SDK-02/03).
func genKeypair() (*ecdsa.PrivateKey, []byte, error) {
	k, err := crypto.GenerateKey()
	if err != nil {
		return nil, nil, err
	}
	return k, crypto.FromECDSAPub(&k.PublicKey), nil
}

// random32 generates a fresh Request ID (SDK-02).
func random32() ([32]byte, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return b, err
}

// --- VaultInfo -----------------------------------------------------------

// VaultInfo returns the non-sensitive Vault state vault_info exposes
// (MCP-04): Paused/Balance from chain RPC; PolicyLoaded from the Enclave's
// /state via the proxy, which may be unavailable — marked nil, never guessed.
func (c *Client) VaultInfo(ctx context.Context) (VaultInfo, error) {
	paused, err := c.reader.Paused(ctx)
	if err != nil {
		return VaultInfo{}, fmt.Errorf("agentpay: read paused: %w", err)
	}
	balance, err := c.reader.TokenBalance(ctx, c.cfg.Vault)
	if err != nil {
		return VaultInfo{}, fmt.Errorf("agentpay: read balance: %w", err)
	}
	return VaultInfo{
		Paused:       paused,
		Balance:      balance,
		PolicyLoaded: c.policyLoaded(ctx),
	}, nil
}

// policyLoaded best-effort-checks the Enclave's /state via the proxy. Any
// failure — unreachable, non-200, malformed body — returns nil: "unavailable,"
// never guessed (DASH-17 pattern). The /state response shape ({"policyLoaded":
// bool}) is agentpay's own ASSUMPTION, flagged in the Task 1 report: no such
// endpoint exists anywhere in this codebase yet to mirror.
func (c *Client) policyLoaded(ctx context.Context) *bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.cfg.ProxyURL, "/")+"/state", nil)
	if err != nil {
		return nil
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var s struct {
		PolicyLoaded bool `json:"policyLoaded"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return nil
	}
	return &s.PolicyLoaded
}
