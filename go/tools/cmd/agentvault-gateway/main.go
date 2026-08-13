// Command agentvault-gateway is the Owner-run relay: the ONLY component
// that ever submits the on-chain Vault.requestPayment. It holds a gas-only
// EOA key (AGENTVAULT_RELAY_KEY) that signs nothing but that one contract
// call, plus the fixed FCC instruction fee that call carries — the relay
// never decides how much to pay whom. The enclave alone signs the actual
// EIP-3009 payment authorization; this service never sees plaintext (the
// request it relays and the result it returns are both opaque ciphertext)
// and never links the code that could build a payment authorization or a
// token transfer (see TestRelay_HoldsNoPaymentKey in main_test.go).
//
// go/tools/pkg/agentpay (the MCP agent surface's x402 orchestration) and the
// MCP server itself hold no key and construct no chain transaction — they
// POST here instead. This is the endpoint agentpay.Config.GatewayURL points
// at.
//
// Wire contract (matches go/tools/pkg/agentpay's gatewayRequest/
// gatewayResponse byte-for-byte — see go/tools/pkg/agentpay/agentpay.go):
//
//	POST {baseURL}/relay
//	→ {"attemptId":"<public 128-bit hex>","encReq":"<base64 ECIES ciphertext>"}
//	← {"status": "OK" | "DECLINED" | "VAULT_PAUSED",
//	   "resultCiphertext": "<base64>",                OK only
//	   "instructionId": "0x<hex>"}                    OK/DECLINED only
//
// Relay logic (mirrors go/tools/cmd/x402-http-agent's inline requestPayment
// + poll, re-authored as a service):
//  1. base64-decode encReq → bytes (never decrypted — can't be, it's
//     encrypted to the enclave).
//  2. Submit Vault.requestPayment(bytes), payable, signed by the relay key.
//     A revert (paused Vault) → VAULT_PAUSED.
//  3. Parse instructionId from the TeeInstructionsSent event in the receipt.
//  4. Poll fccutils.ActionResult: Result.Status == 1 → OK (resultCiphertext
//     = base64(Result.Data)); otherwise → DECLINED (uniform, no reason).
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"

	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/ownerjournal"
	"sign-extension/tools/pkg/support"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/flare-foundation/go-flare-common/pkg/logger"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
)

// instructionFee is the fixed FCC instruction fee every requestPayment call
// carries (mirrors x402-http-agent's instructionFee — go/tools/cmd/x402-http-agent/main.go:43).
// It is a protocol cost, not a spend decision: the same constant on every
// call, regardless of what the (opaque, unread) request asks for.
var instructionFee = big.NewInt(1_000_000_000_000)

// vaultABI exposes exactly ONE method. This is the entire on-chain
// capability surface the relay key is ever used through — there is no
// token-transfer or EIP-3009-authorization method to invoke even by
// accident (TestRelay_HoldsNoPaymentKey asserts this).
const vaultABI = `[
 {"type":"function","name":"requestPayment","stateMutability":"payable","inputs":[{"name":"encReq","type":"bytes"}],"outputs":[{"name":"instructionId","type":"bytes32"}]}
]`

const (
	statusOK          = "OK"
	statusDeclined    = "DECLINED"
	statusVaultPaused = "VAULT_PAUSED"
)

// relayRequest/relayResponse are the wire types for POST /relay — they must
// match go/tools/pkg/agentpay's gatewayRequest/gatewayResponse byte-for-byte.
type relayRequest struct {
	AttemptID string `json:"attemptId"`
	EncReq    string `json:"encReq"`
}

type relayResponse struct {
	Status           string `json:"status"`
	ResultCiphertext string `json:"resultCiphertext,omitempty"`
	InstructionID    string `json:"instructionId,omitempty"`
}

// relayer is the on-chain capability this service holds. It is deliberately
// narrow: submit requestPayment, report whether it reverted (Vault paused)
// or which instructionId it produced. There is no second method — nothing
// here can construct a token transfer or an EIP-3009 authorization.
type relaySubmission struct {
	InstructionID common.Hash
	TxHash        common.Hash
	Broadcast     bool
	Reverted      bool
}

type relayer interface {
	RequestPayment(ctx context.Context, encReq []byte) (relaySubmission, error)
}

type resultPoller func(context.Context, string, common.Hash) (*teetypes.ActionResponse, error)

// gateway serves POST /relay. Production wiring (main) injects a
// chainRelayer backed by a live chain + the AGENTVAULT_RELAY_KEY signer;
// tests inject a fake relayer and a stub proxy (httptest.Server) — no live
// chain required.
type gateway struct {
	relay      relayer
	proxyURL   string
	journal    *ownerjournal.Store
	pollResult resultPoller
	inflight   sync.Map
}

func (g *gateway) handleRelay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req relayRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "malformed request body", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "malformed request body", http.StatusBadRequest)
		return
	}
	if err := ownerjournal.ValidateAttemptID(req.AttemptID); err != nil {
		http.Error(w, "attemptId: invalid", http.StatusBadRequest)
		return
	}
	if req.EncReq == "" {
		http.Error(w, "encReq is required", http.StatusBadRequest)
		return
	}
	encReq, err := base64.StdEncoding.DecodeString(req.EncReq)
	if err != nil || len(encReq) == 0 {
		http.Error(w, "encReq: invalid base64", http.StatusBadRequest)
		return
	}
	if g.journal == nil {
		http.Error(w, "journal unavailable", http.StatusServiceUnavailable)
		return
	}

	begin, err := g.journal.Begin(req.AttemptID, encReq)
	if errors.Is(err, ownerjournal.ErrConflict) {
		http.Error(w, "attemptId conflicts with retained request", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "attempt unavailable", http.StatusServiceUnavailable)
		return
	}
	switch begin.Disposition {
	case ownerjournal.BeginTerminalReplay:
		response, err := flatResponse(begin.Record)
		if err != nil {
			http.Error(w, "attempt unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, response)
		return
	case ownerjournal.BeginInFlight, ownerjournal.BeginUncertain:
		http.Error(w, "attempt unavailable", http.StatusServiceUnavailable)
		return
	case ownerjournal.BeginNew:
		// Continue below. Begin was durably written before any chain submission.
	default:
		http.Error(w, "attempt unavailable", http.StatusServiceUnavailable)
		return
	}

	submission, err := g.relay.RequestPayment(r.Context(), encReq)
	if err != nil {
		if submission.Broadcast {
			if markErr := g.journal.MarkUncertain(req.AttemptID, submission.TxHash); markErr != nil {
				logger.Errorf("agentvault-gateway: persist uncertain submission: %s", markErr)
			}
		}
		logger.Errorf("agentvault-gateway: requestPayment: %s", err)
		http.Error(w, "relay unavailable", http.StatusServiceUnavailable)
		return
	}
	if submission.Reverted {
		// A reverted tx (Vault paused) emits no TeeInstructionsSent event —
		// there is no instructionId, and nothing to poll for.
		if err := g.journal.MarkUncertain(req.AttemptID, submission.TxHash); err != nil {
			http.Error(w, "journal unavailable", http.StatusInternalServerError)
			return
		}
		writeJSON(w, relayResponse{Status: statusVaultPaused})
		return
	}
	if submission.InstructionID == (common.Hash{}) {
		_ = g.journal.MarkUncertain(req.AttemptID, submission.TxHash)
		http.Error(w, "instruction unavailable", http.StatusServiceUnavailable)
		return
	}

	poll := g.pollResult
	if poll == nil {
		poll = func(_ context.Context, proxyURL string, instructionID common.Hash) (*teetypes.ActionResponse, error) {
			return fccutils.ActionResult(proxyURL, instructionID)
		}
	}
	result, err := poll(r.Context(), g.proxyURL, submission.InstructionID)
	if err != nil {
		_ = g.journal.MarkUncertain(req.AttemptID, submission.TxHash)
		logger.Errorf("agentvault-gateway: poll action result: %s", err)
		http.Error(w, "result unavailable", http.StatusServiceUnavailable)
		return
	}
	if result == nil || result.Result.ID != submission.InstructionID {
		_ = g.journal.MarkUncertain(req.AttemptID, submission.TxHash)
		http.Error(w, "result unavailable", http.StatusServiceUnavailable)
		return
	}
	terminalStatus := ownerjournal.StatusDeclined
	if result.Result.Status == 1 {
		terminalStatus = ownerjournal.StatusAuthorized
	} else if result.Result.Status != 0 {
		_ = g.journal.MarkUncertain(req.AttemptID, submission.TxHash)
		http.Error(w, "result unavailable", http.StatusServiceUnavailable)
		return
	}
	record, err := g.journal.Complete(req.AttemptID, ownerjournal.TerminalUpdate{
		InstructionID:  submission.InstructionID,
		RequestTxHash:  submission.TxHash,
		Status:         terminalStatus,
		ActionResponse: result,
	})
	if err != nil {
		logger.Errorf("agentvault-gateway: persist terminal result: %s", err)
		http.Error(w, "journal unavailable", http.StatusInternalServerError)
		return
	}
	response, err := flatResponse(record)
	if err != nil {
		http.Error(w, "result unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, response)
}

func (g *gateway) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"})
}

func (g *gateway) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/relay", g.handleRelay)
	mux.HandleFunc("/health", g.handleHealth)
	return mux
}

func flatResponse(record ownerjournal.Record) (relayResponse, error) {
	if record.State != ownerjournal.StateTerminal || record.ActionResponse == nil {
		return relayResponse{}, ownerjournal.ErrUnavailable
	}
	switch record.TerminalStatus {
	case ownerjournal.StatusDeclined:
		return relayResponse{Status: statusDeclined, InstructionID: record.InstructionID}, nil
	case ownerjournal.StatusAuthorized:
		return relayResponse{
			Status:           statusOK,
			ResultCiphertext: base64.StdEncoding.EncodeToString(record.ActionResponse.Result.Data),
			InstructionID:    record.InstructionID,
		}, nil
	default:
		return relayResponse{}, ownerjournal.ErrUnavailable
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	relayKeyHex := requireEnv("AGENTVAULT_RELAY_KEY")
	vaultAddr := common.HexToAddress(requireEnv("AGENTVAULT_VAULT"))
	rpcURL := requireEnv("AGENTVAULT_RPC_URL")
	proxyURL := requireEnv("AGENTVAULT_PROXY_URL")
	journalDir := requireEnv("AGENTVAULT_JOURNAL_DIR")
	port := os.Getenv("AGENTVAULT_GATEWAY_PORT")
	if port == "" {
		port = "8790"
	}

	prv, err := crypto.HexToECDSA(strings.TrimPrefix(strings.TrimPrefix(relayKeyHex, "0x"), "0X"))
	if err != nil {
		logger.Fatalf("AGENTVAULT_RELAY_KEY: %s", err)
	}
	chainClient, err := ethclient.Dial(rpcURL)
	if err != nil {
		logger.Fatalf("dial %s: %s", rpcURL, err)
	}
	// Zero addresses for every facet but TeeVerification are safe: this
	// service only ever calls s.TeeVerification.ParseTeeInstructionsSent,
	// which decodes a log purely from its ABI event signature —
	// bind.BoundContract.UnpackLog never compares log.Address to the bound
	// contract's own address (verified against go-ethereum v1.17.4's
	// accounts/abi/bind/v2/base.go). No other facet is touched.
	s, err := support.NewSupport(prv, chainClient, &support.Addresses{})
	if err != nil {
		logger.Fatalf("support.NewSupport: %s", err)
	}
	vAbi, err := abi.JSON(strings.NewReader(vaultABI))
	if err != nil {
		logger.Fatalf("vault ABI: %s", err)
	}
	vaultC := bind.NewBoundContract(vaultAddr, vAbi, chainClient, chainClient, chainClient)

	journal, err := ownerjournal.Open(journalDir)
	if err != nil {
		logger.Fatalf("open Owner journal: %s", err)
	}
	gw := &gateway{relay: &chainRelayer{s: s, vaultC: vaultC}, proxyURL: proxyURL, journal: journal}

	logger.Infof("agentvault-gateway listening on :%s (vault=%s relayKey=%s)",
		port, vaultAddr.Hex(), crypto.PubkeyToAddress(prv.PublicKey).Hex())
	if err := http.ListenAndServe(":"+port, gw.routes()); err != nil {
		logger.Fatalf("listen: %s", err)
	}
}

func requireEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		logger.Fatalf("%s is required", key)
	}
	return v
}

// chainRelayer is the production relayer: the gas-only relay key signs
// EXACTLY one call, requestPayment (mirrors x402-http-agent's send +
// instructionIDFromReceipt, go/tools/cmd/x402-http-agent/main.go:135-149,
// 406-413) — nothing else. No EIP-3009/token-transfer ABI is loaded
// anywhere in this package.
type chainRelayer struct {
	s      *support.Support
	vaultC *bind.BoundContract
}

func (c *chainRelayer) RequestPayment(ctx context.Context, encReq []byte) (relaySubmission, error) {
	opts, err := bind.NewKeyedTransactorWithChainID(c.s.Prv, c.s.ChainID)
	if err != nil {
		return relaySubmission{}, err
	}
	opts.Value = instructionFee
	opts.Context = ctx

	tx, err := c.vaultC.Transact(opts, "requestPayment", encReq)
	if err != nil {
		return relaySubmission{}, err
	}
	submission := relaySubmission{TxHash: tx.Hash(), Broadcast: true}
	receipt, err := bind.WaitMined(ctx, c.s.ChainClient, tx)
	if err != nil {
		return submission, err
	}
	if receipt.Status != 1 {
		submission.Reverted = true
		return submission, nil
	}
	for _, lg := range receipt.Logs {
		if ev, err := c.s.TeeVerification.ParseTeeInstructionsSent(*lg); err == nil {
			submission.InstructionID = ev.InstructionId
			return submission, nil
		}
	}
	return submission, fmt.Errorf("no TeeInstructionsSent event in receipt %s", tx.Hash().Hex())
}
