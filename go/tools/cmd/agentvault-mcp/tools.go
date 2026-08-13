// tools.go registers AgentVault's four agent-safe MCP tools (MCP-01) over the
// agentpay x402 orchestration (Task 1): discover_payment_terms, vault_info
// (Task 2), and request_payment/payment_status (Task 3) all have real
// bodies. request_payment runs agentpay.Pay synchronously, emitting MCP
// progress notifications while it waits on the Gateway/Enclave round trip
// and settlement; payment_status reconciles a prior attempt from the
// shared, in-memory AttemptLog (attemptlog.go) for an agent whose client
// gave up waiting on the synchronous call.
//
// Agent-blind boundary (MCP-03/04/05/06): nothing in this file ever returns
// the Credential, the Reply private key, a bearer Authorization, the four
// policy rules, remaining budget, counters, or a policy Reason Code. A
// request_payment/payment_status result carries exactly one Agent Status —
// pause surfaces only as VAULT_PAUSED — plus the Vendor's resource body and
// the settlement tx hash on PAID, and nothing else. Tool descriptions below
// state only that a resource is paid and report its terms — never
// Coinbase-style caps vocabulary ("session cap", "per-tx limit",
// "allowlist"); that vocabulary stays in pitch/Owner docs only (design spec
// §10).
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"

	"sign-extension/pkg/x402"
	"sign-extension/tools/pkg/agentpay"

	"github.com/ethereum/go-ethereum/common"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// vaultClient is the agentpay surface tools.go depends on — a pure
// testability seam (mirrors agentpay's own chainReader interface, Task 1):
// *agentpay.Client satisfies it structurally, so production wiring (main.go)
// needs no adapter, while tests inject a fake and need no live RPC, proxy,
// or Gateway.
type vaultClient interface {
	Discover(ctx context.Context, target string) (x402.PaymentTerms, error)
	VaultInfo(ctx context.Context) (agentpay.VaultInfo, error)
	Pay(ctx context.Context, attemptID, resource string, terms x402.PaymentTerms, onProgress func(stage string)) agentpay.PayResult
}

// Compile-time check that the real client satisfies the seam above.
var _ vaultClient = (*agentpay.Client)(nil)

// registerTools registers EXACTLY the four agent-safe tools (MCP-01) and no
// others: no vault-initialization, deposit, policy, credential-rotation,
// pause, or withdraw tool exists on this surface. request_payment and
// payment_status share one AttemptLog instance so a later payment_status
// call can reconcile an attempt request_payment already recorded.
func registerTools(s *mcp.Server, vc vaultClient) {
	log := NewAttemptLog()

	s.AddTool(&mcp.Tool{
		Name: "discover_payment_terms",
		Description: "Check whether a resource requires payment and, if so, report its payment terms " +
			"(scheme, network, asset, amount, resource, payTo). Read-only: never moves funds and never " +
			"contacts the enclave. Provide resource_url to fetch and probe a resource directly, or " +
			"body_402 to parse a payment-required response body you already have.",
		InputSchema: discoverInputSchema,
	}, newDiscoverHandler(vc))

	s.AddTool(&mcp.Tool{
		Name: "request_payment",
		Description: "Pay for a resource using the payment terms returned by discover_payment_terms, and " +
			"return the paid resource's content. Synchronous: this call waits for the payment to complete " +
			"before returning.",
		InputSchema: requestPaymentInputSchema,
	}, newRequestPaymentHandler(vc, log))

	s.AddTool(&mcp.Tool{
		Name: "payment_status",
		Description: "Check the outcome of a previous request_payment call by its attempt_id. Returns the " +
			"same result shape as request_payment — use this if a request_payment call did not return " +
			"before your own timeout.",
		InputSchema: paymentStatusInputSchema,
	}, newPaymentStatusHandler(log))

	s.AddTool(&mcp.Tool{
		Name: "vault_info",
		Description: "Report the Vault's current state: whether it is paused, its on-chain token balance, " +
			"and whether a private policy is currently loaded (true/false only).",
		InputSchema: emptyObjectSchema,
	}, newVaultInfoHandler(vc))
}

// emptyObjectSchema is an MCP-valid ("type":"object") schema for tools that
// take no meaningful input yet. mcp.Server.AddTool panics on a nil
// InputSchema (by design — it forces every tool author to make the "no
// input" choice explicit rather than silently accepting anything).
var emptyObjectSchema = map[string]any{"type": "object"}

var discoverInputSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"resource_url": map[string]any{
			"type":        "string",
			"description": "URL of a resource to probe. The server fetches it and reports whether it requires payment.",
		},
		"body_402": map[string]any{
			"type":        "string",
			"description": "A payment-required response body already retrieved from a resource, parsed directly instead of fetching resource_url.",
		},
	},
}

// termsSchema is exactly the object discover_payment_terms's result returns
// on a match — reused verbatim as request_payment's expected "terms" input
// shape.
var termsSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"scheme":   map[string]any{"type": "string"},
		"network":  map[string]any{"type": "string"},
		"asset":    map[string]any{"type": "string"},
		"amount":   map[string]any{"type": "string"},
		"resource": map[string]any{"type": "string"},
		"payTo":    map[string]any{"type": "string"},
	},
	"required": []string{"scheme", "network", "asset", "amount", "resource", "payTo"},
}

var requestPaymentInputSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"resource": map[string]any{
			"type":        "string",
			"description": "URL of the resource to pay for and fetch.",
		},
		"terms": termsSchema,
	},
	"required": []string{"resource", "terms"},
}

var paymentStatusInputSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"attempt_id": map[string]any{
			"type":        "string",
			"description": "The attempt_id returned by a previous request_payment call.",
		},
	},
	"required": []string{"attempt_id"},
}

// jsonResult builds the single-TextContent result every tool in this file
// returns (mirrors the reference TS server's jsonResult shape). Marshaling a
// typed struct — never an ad hoc map — is what makes the MCP-04 "ONLY these
// fields" boundary enforceable by the type definitions below rather than by
// hand-built strings.
func jsonResult(v any) *mcp.CallToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return errorResult(fmt.Sprintf("internal: marshal result: %s", err))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}
}

// errorResult reports a tool-level failure to the agent (MCP protocol
// "isError", not a Go/transport error) with a message under this file's
// control — callers must never pass a wrapped upstream error string here.
func errorResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: msg}},
		IsError: true,
	}
}

// --- vault_info (MCP-04) ----------------------------------------------------

// vaultInfoResult is the ENTIRE vault_info surface (MCP-04): paused/balance
// always present; policyLoaded present only when known. PolicyLoaded is a
// pointer with `omitempty` so a nil value (unavailable) is OMITTED from the
// JSON entirely — never serialized as a guessed `false`. No rule, budget,
// counter, or Reason Code field exists on this type, so none can leak here
// by accident.
type vaultInfoResult struct {
	Paused       bool   `json:"paused"`
	Balance      string `json:"balance"`
	PolicyLoaded *bool  `json:"policyLoaded,omitempty"`
}

func newVaultInfoHandler(vc vaultClient) mcp.ToolHandler {
	return func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		info, err := vc.VaultInfo(ctx)
		if err != nil {
			// Fail closed: never fabricate paused/balance, and never leak
			// the raw RPC/transport error to the agent.
			return errorResult("vault_info: unavailable"), nil
		}
		balance := "0"
		if info.Balance != nil {
			balance = info.Balance.String()
		}
		return jsonResult(vaultInfoResult{
			Paused:       info.Paused,
			Balance:      balance,
			PolicyLoaded: info.PolicyLoaded,
		}), nil
	}
}

// --- discover_payment_terms (SDK-01) ----------------------------------------

type discoverInput struct {
	ResourceURL string `json:"resource_url,omitempty"`
	Body402     string `json:"body_402,omitempty"`
}

// discoverResult carries either the parsed terms (Status omitted) or a bare
// Status of UNSUPPORTED_TERMS (every term field omitted) — never both.
type discoverResult struct {
	Status   string `json:"status,omitempty"`
	Scheme   string `json:"scheme,omitempty"`
	Network  string `json:"network,omitempty"`
	Asset    string `json:"asset,omitempty"`
	Amount   string `json:"amount,omitempty"`
	Resource string `json:"resource,omitempty"`
	PayTo    string `json:"payTo,omitempty"`
}

const statusUnsupportedTerms = "UNSUPPORTED_TERMS"

func newDiscoverHandler(vc vaultClient) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in discoverInput
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
				return errorResult("discover_payment_terms: malformed arguments"), nil
			}
		}
		target := in.ResourceURL
		if target == "" {
			target = in.Body402
		}
		if target == "" {
			return errorResult("discover_payment_terms: resource_url or body_402 is required"), nil
		}

		terms, err := vc.Discover(ctx, target)
		if err != nil {
			if errors.Is(err, x402.ErrUnsupportedTerms) {
				return jsonResult(discoverResult{Status: statusUnsupportedTerms}), nil
			}
			// Agent-blind: a transport/parse failure is a different claim
			// than "this vendor doesn't take our money" — report only that
			// discovery failed, never the raw error text.
			return errorResult("discover_payment_terms: could not determine payment terms"), nil
		}
		return jsonResult(discoverResult{
			Scheme:   terms.Scheme,
			Network:  terms.Network,
			Asset:    terms.Asset.Hex(),
			Amount:   terms.MaxAmountRequired.String(),
			Resource: terms.Resource,
			PayTo:    terms.PayTo.Hex(),
		}), nil
	}
}

// --- request_payment / payment_status (MCP-05/06) ---------------------------

type termsInput struct {
	Scheme   string `json:"scheme"`
	Network  string `json:"network"`
	Asset    string `json:"asset"`
	Amount   string `json:"amount"`
	Resource string `json:"resource"`
	PayTo    string `json:"payTo"`
}

type requestPaymentInput struct {
	Resource string     `json:"resource"`
	Terms    termsInput `json:"terms"`
}

// requestPaymentResult is the ENTIRE request_payment/payment_status surface
// (MCP-05/06): exactly one Agent Status plus the always-present attempt_id,
// with ResourceBody/TxHash set only on PAID. No rule, budget, counter, or
// Reason Code field exists on this type, so none can leak here by accident.
type requestPaymentResult struct {
	Status       string `json:"status"`
	AttemptID    string `json:"attempt_id"`
	ResourceBody string `json:"resourceBody,omitempty"` // set ONLY on PAID
	TxHash       string `json:"txHash,omitempty"`       // set ONLY on PAID
}

// toRequestPaymentResult maps a Pay outcome to the agent-facing result,
// gating ResourceBody/TxHash strictly on Status == PAID regardless of what
// values happen to be set on r — the single point that enforces MCP-06.
func toRequestPaymentResult(attemptID string, r agentpay.PayResult) requestPaymentResult {
	out := requestPaymentResult{Status: string(r.Status), AttemptID: attemptID}
	if r.Status == x402.StatusPaid {
		out.ResourceBody = string(r.Body)
		out.TxHash = r.TxHash
	}
	return out
}

// parseTerms reconstructs x402.PaymentTerms from request_payment's input
// terms object. It reports ok=false — UNSUPPORTED_TERMS, per the design
// spec §5 table's only source for that status on this tool — when any
// required field is empty or amount does not parse as a base-10 integer.
func parseTerms(in termsInput) (x402.PaymentTerms, bool) {
	if in.Scheme == "" || in.Network == "" || in.Asset == "" || in.Amount == "" || in.Resource == "" || in.PayTo == "" {
		return x402.PaymentTerms{}, false
	}
	amount, ok := new(big.Int).SetString(in.Amount, 10)
	if !ok {
		return x402.PaymentTerms{}, false
	}
	return x402.PaymentTerms{
		Scheme:            in.Scheme,
		Network:           in.Network,
		Asset:             common.HexToAddress(in.Asset),
		PayTo:             common.HexToAddress(in.PayTo),
		MaxAmountRequired: amount,
		Resource:          in.Resource,
	}, true
}

// newAttemptID generates a fresh random attempt identifier — crypto/rand,
// 16 bytes hex-encoded. It is NOT derived from the Credential or any other
// secret; it exists purely to correlate a request_payment call with a later
// payment_status lookup.
func newAttemptID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func newRequestPaymentHandler(vc vaultClient, log *AttemptLog) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in requestPaymentInput
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
				return errorResult("request_payment: malformed arguments"), nil
			}
		}

		attemptID, err := newAttemptID()
		if err != nil {
			return errorResult("request_payment: internal: could not generate attempt_id"), nil
		}

		terms, ok := parseTerms(in.Terms)
		if !ok {
			result := agentpay.PayResult{Status: x402.Status(statusUnsupportedTerms)}
			log.Put(attemptID, result)
			return jsonResult(toRequestPaymentResult(attemptID, result)), nil
		}

		// MCP progress notifications: only meaningful if the caller attached
		// a progress token to this call, and only possible against a real
		// session. callTool-style direct-handler tests supply neither, so
		// both must be guarded — never a panic, just a silent no-op.
		token := req.Params.GetProgressToken()
		onProgress := func(stage string) {
			if token == nil || req.Session == nil {
				return
			}
			_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
				ProgressToken: token,
				Message:       stage,
			})
		}

		result := vc.Pay(ctx, attemptID, in.Resource, terms, onProgress)
		log.Put(attemptID, result)
		return jsonResult(toRequestPaymentResult(attemptID, result)), nil
	}
}

type paymentStatusInput struct {
	AttemptID string `json:"attempt_id"`
}

func newPaymentStatusHandler(log *AttemptLog) mcp.ToolHandler {
	return func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in paymentStatusInput
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
				return errorResult("payment_status: malformed arguments"), nil
			}
		}
		if in.AttemptID == "" {
			return errorResult("payment_status: attempt_id is required"), nil
		}

		result, ok := log.Get(in.AttemptID)
		if !ok {
			// A tool-usage error, not an Agent Status: never invent a status
			// for an id we have no record of, and never say why (restart,
			// typo, or a different server instance are all indistinguishable
			// from here, and none of that is agent-blind-safe to guess at).
			return errorResult("payment_status: unknown attempt_id"), nil
		}
		return jsonResult(toRequestPaymentResult(in.AttemptID, result)), nil
	}
}
