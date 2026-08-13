package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"sign-extension/pkg/x402"
	"sign-extension/tools/pkg/agentpay"

	"github.com/ethereum/go-ethereum/common"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// --- fakes ---------------------------------------------------------------

// fakeVaultClient is the test double for vaultClient: no live RPC, proxy, or
// Gateway required. It captures the target agentpay.Discover was called
// with, so tests can assert the tool forwards its input correctly.
type fakeVaultClient struct {
	discoverTarget string
	discoverTerms  x402.PaymentTerms
	discoverErr    error

	vaultInfo    agentpay.VaultInfo
	vaultInfoErr error

	// credential mirrors agentpay.Config.Credential (TestNoCredentialLeak's
	// sentinel): the real Client holds it in cfg, entirely out of reach of
	// the vaultClient interface's Pay signature. It is never read by Pay
	// below — it exists only so the leak test has something concrete
	// standing in for "the operator-provisioned Credential is configured on
	// the payer."
	credential string

	// payResult is returned verbatim by Pay. payCalled/payResource/payTerms
	// capture whether/how Pay was invoked, so tests can assert
	// request_payment's malformed-terms path never calls Pay at all.
	payResult    agentpay.PayResult
	payCalled    bool
	payAttemptID string
	payResource  string
	payTerms     x402.PaymentTerms
}

func (f *fakeVaultClient) Discover(_ context.Context, target string) (x402.PaymentTerms, error) {
	f.discoverTarget = target
	return f.discoverTerms, f.discoverErr
}

func (f *fakeVaultClient) VaultInfo(_ context.Context) (agentpay.VaultInfo, error) {
	return f.vaultInfo, f.vaultInfoErr
}

// payProgressStages is the exact happy-path stage sequence agentpay.Pay's
// doc comment (agentpay.go:302-305) promises onProgress; the fake fires the
// same sequence so progress-notification tests can observe it without a
// live Gateway/Enclave/RPC.
var payProgressStages = []string{"submitted", "mined", "enclave-result", "settling", "settled"}

func (f *fakeVaultClient) Pay(_ context.Context, attemptID, resource string, terms x402.PaymentTerms, onProgress func(stage string)) agentpay.PayResult {
	f.payCalled = true
	f.payAttemptID = attemptID
	f.payResource = resource
	f.payTerms = terms
	if onProgress != nil {
		for _, stage := range payProgressStages {
			onProgress(stage)
		}
	}
	return f.payResult
}

// --- test helpers ----------------------------------------------------------

// callTool invokes a ToolHandler directly with JSON-marshaled args, the way
// registerTools wires each handler into the server — a component test, no
// stdio/session round trip required.
func callTool(ctx context.Context, t *testing.T, h mcp.ToolHandler, name string, args any) *mcp.CallToolResult {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: name, Arguments: raw}}
	res, err := h(ctx, req)
	if err != nil {
		t.Fatalf("%s: unexpected protocol-level error: %v", name, err)
	}
	if res == nil {
		t.Fatalf("%s: nil result", name)
	}
	return res
}

// resultText extracts the single TextContent block every tool in this
// package returns (mirrors the reference TS server's jsonResult shape).
func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("want exactly one content block, got %d: %#v", len(res.Content), res.Content)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content block is %T, want *mcp.TextContent", res.Content[0])
	}
	return tc.Text
}

func resultJSON(t *testing.T, res *mcp.CallToolResult) map[string]json.RawMessage {
	t.Helper()
	text := resultText(t, res)
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("result is not a JSON object: %v (text=%s)", err, text)
	}
	return m
}

// --- MCP-01: tool allowlist -------------------------------------------------

func TestTools_AllowlistExact(t *testing.T) {
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()

	s := mcp.NewServer(&mcp.Implementation{Name: "agentvault-test", Version: "0.0.0"}, nil)
	registerTools(s, &fakeVaultClient{})
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, nil)
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	got := make(map[string]bool, len(res.Tools))
	for _, tool := range res.Tools {
		got[tool.Name] = true
	}

	want := []string{"discover_payment_terms", "request_payment", "payment_status", "vault_info"}
	if len(got) != len(want) {
		names := make([]string, 0, len(got))
		for n := range got {
			names = append(names, n)
		}
		t.Fatalf("got %d tools %v, want exactly %d: %v", len(got), names, len(want), want)
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("missing required tool %q", name)
		}
	}

	// Defense in depth, matching the plan's literal wording: no
	// vault-initialization, deposit, policy, credential-rotation, pause, or
	// withdraw tool may ever be present on this surface.
	banned := []string{
		"vault_init", "init_vault", "deposit", "set_policy", "policy",
		"rotate_credential", "credential_rotate", "mint_credential",
		"pause", "unpause", "withdraw",
	}
	for _, name := range banned {
		if got[name] {
			t.Errorf("exposed authority tool %q — must not be present (MCP-01)", name)
		}
	}
}

// TestToolDescriptions_NoCapsVocabulary guards the agent-blindness vocabulary
// boundary (design spec §10): "session cap" / "per-transaction limit" /
// "allowlist" — the Coinbase-parity terms reserved for pitch and Owner-facing
// docs — must never appear in a tool's agent-facing Description, on any of
// the four tools, not only discover_payment_terms.
func TestToolDescriptions_NoCapsVocabulary(t *testing.T) {
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()

	s := mcp.NewServer(&mcp.Implementation{Name: "agentvault-test", Version: "0.0.0"}, nil)
	registerTools(s, &fakeVaultClient{})
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, nil)
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	banned := []string{"session cap", "per-transaction limit", "per-tx limit", "allowlist"}
	for _, tool := range res.Tools {
		lower := strings.ToLower(tool.Description)
		for _, term := range banned {
			if strings.Contains(lower, term) {
				t.Errorf("tool %q description contains banned caps vocabulary %q: %s", tool.Name, term, tool.Description)
			}
		}
	}
}

// --- MCP-04: vault_info non-sensitive boundary ------------------------------

func TestVaultInfo_NonSensitive(t *testing.T) {
	ctx := context.Background()
	loaded := true
	vc := &fakeVaultClient{vaultInfo: agentpay.VaultInfo{
		Paused:       true,
		Balance:      big.NewInt(1234567),
		PolicyLoaded: &loaded,
	}}
	h := newVaultInfoHandler(vc)

	res := callTool(ctx, t, h, "vault_info", struct{}{})
	m := resultJSON(t, res)

	allowed := map[string]bool{"paused": true, "balance": true, "policyLoaded": true}
	for k := range m {
		if !allowed[k] {
			t.Errorf("vault_info result contains field %q, not in the MCP-04 allowlist {paused,balance,policyLoaded}", k)
		}
	}
	if _, ok := m["paused"]; !ok {
		t.Errorf("vault_info missing required field \"paused\"")
	}
	if _, ok := m["balance"]; !ok {
		t.Errorf("vault_info missing required field \"balance\"")
	}
	if _, ok := m["policyLoaded"]; !ok {
		t.Errorf("vault_info should surface policyLoaded when the client provided a known value")
	}

	lower := strings.ToLower(resultText(t, res))
	for _, forbidden := range []string{
		"rule", "budget", "counter", "reason", "maxperpayment",
		"window", "epoch", "vendor", "allowlist", "rate",
	} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("vault_info result contains forbidden vocabulary %q: %s", forbidden, lower)
		}
	}
}

func TestVaultInfo_Unavailable(t *testing.T) {
	ctx := context.Background()
	vc := &fakeVaultClient{vaultInfo: agentpay.VaultInfo{
		Paused:       false,
		Balance:      big.NewInt(0),
		PolicyLoaded: nil, // unavailable — must never be guessed false
	}}
	h := newVaultInfoHandler(vc)

	res := callTool(ctx, t, h, "vault_info", struct{}{})
	m := resultJSON(t, res)

	if raw, ok := m["policyLoaded"]; ok {
		t.Errorf("policyLoaded must be OMITTED when unavailable, never guessed — got %q", string(raw))
	}
	if _, ok := m["paused"]; !ok {
		t.Errorf("vault_info missing required field \"paused\"")
	}
	if _, ok := m["balance"]; !ok {
		t.Errorf("vault_info missing required field \"balance\"")
	}
}

func TestVaultInfo_UpstreamError(t *testing.T) {
	// A chain-read failure must fail closed (isError), never fabricate a
	// paused/balance value.
	ctx := context.Background()
	vc := &fakeVaultClient{vaultInfoErr: errors.New("dial tcp: connection refused")}
	h := newVaultInfoHandler(vc)

	res := callTool(ctx, t, h, "vault_info", struct{}{})
	if !res.IsError {
		t.Fatalf("want IsError=true on an upstream failure, got a normal result: %s", resultText(t, res))
	}
	if strings.Contains(resultText(t, res), "connection refused") {
		t.Errorf("vault_info leaked the raw upstream error to the agent: %s", resultText(t, res))
	}
}

// --- discover_payment_terms (SDK-01) ----------------------------------------

func TestDiscoverPaymentTerms_MatchingTerms(t *testing.T) {
	ctx := context.Background()
	terms := x402.PaymentTerms{
		Scheme:            "exact",
		Network:           "coston2",
		Asset:             common.HexToAddress("0xAbCdEf1234567890AbCdEf1234567890AbCdEf12"),
		PayTo:             common.HexToAddress("0x1234567890123456789012345678901234567890"),
		MaxAmountRequired: big.NewInt(120000),
		Resource:          "https://example.test/report",
		MaxTimeoutSeconds: 60,
	}
	vc := &fakeVaultClient{discoverTerms: terms}
	h := newDiscoverHandler(vc)

	res := callTool(ctx, t, h, "discover_payment_terms", map[string]any{"resource_url": "https://example.test/report"})
	m := resultJSON(t, res)

	if vc.discoverTarget != "https://example.test/report" {
		t.Errorf("tool did not forward resource_url to agentpay.Discover, got target=%q", vc.discoverTarget)
	}
	if _, ok := m["status"]; ok {
		t.Errorf("matching terms must not carry a status field: %s", resultText(t, res))
	}

	var scheme, network, resource, payTo, asset, amount string
	unmarshalField(t, m, "scheme", &scheme)
	unmarshalField(t, m, "network", &network)
	unmarshalField(t, m, "resource", &resource)
	unmarshalField(t, m, "payTo", &payTo)
	unmarshalField(t, m, "asset", &asset)
	unmarshalField(t, m, "amount", &amount)

	if scheme != "exact" || network != "coston2" || resource != terms.Resource {
		t.Errorf("terms not forwarded correctly: %s", resultText(t, res))
	}
	if !strings.EqualFold(payTo, terms.PayTo.Hex()) {
		t.Errorf("payTo mismatch: got %s want %s", payTo, terms.PayTo.Hex())
	}
	if !strings.EqualFold(asset, terms.Asset.Hex()) {
		t.Errorf("asset mismatch: got %s want %s", asset, terms.Asset.Hex())
	}
	if amount != "120000" {
		t.Errorf("amount mismatch: got %s want 120000", amount)
	}
}

func TestDiscoverPaymentTerms_Unsupported(t *testing.T) {
	ctx := context.Background()
	vc := &fakeVaultClient{discoverErr: fmt.Errorf("agentpay: discover: %w", x402.ErrUnsupportedTerms)}
	h := newDiscoverHandler(vc)

	res := callTool(ctx, t, h, "discover_payment_terms", map[string]any{"resource_url": "https://example.test/report"})
	m := resultJSON(t, res)

	var status string
	unmarshalField(t, m, "status", &status)
	if status != "UNSUPPORTED_TERMS" {
		t.Errorf("want status UNSUPPORTED_TERMS, got %q", status)
	}
	if _, ok := m["scheme"]; ok {
		t.Errorf("unsupported-terms result must not carry parsed terms fields: %s", resultText(t, res))
	}
}

func TestDiscoverPaymentTerms_BodyInput(t *testing.T) {
	// body_402 is the alternate input path (a raw 402 body instead of a
	// URL) and must be forwarded to agentpay.Discover unmodified.
	ctx := context.Background()
	vc := &fakeVaultClient{discoverTerms: x402.PaymentTerms{Scheme: "exact"}}
	h := newDiscoverHandler(vc)

	body := `{"x402Version":"1","accepts":[]}`
	_ = callTool(ctx, t, h, "discover_payment_terms", map[string]any{"body_402": body})

	if vc.discoverTarget != body {
		t.Errorf("tool did not forward body_402 to agentpay.Discover, got target=%q", vc.discoverTarget)
	}
}

func TestDiscoverPaymentTerms_NoInput(t *testing.T) {
	ctx := context.Background()
	vc := &fakeVaultClient{}
	h := newDiscoverHandler(vc)

	res := callTool(ctx, t, h, "discover_payment_terms", map[string]any{})
	if !res.IsError {
		t.Errorf("want IsError=true when neither resource_url nor body_402 is given")
	}
}

func TestDiscoverPaymentTerms_OtherErrorNotUnsupported(t *testing.T) {
	// A transport/parse failure is a different claim than "this vendor
	// doesn't take our money" — it must not be silently relabeled
	// UNSUPPORTED_TERMS, and it must not leak the raw error text.
	ctx := context.Background()
	vc := &fakeVaultClient{discoverErr: errors.New("dial tcp: no such host")}
	h := newDiscoverHandler(vc)

	res := callTool(ctx, t, h, "discover_payment_terms", map[string]any{"resource_url": "https://unreachable.test/x"})
	if !res.IsError {
		t.Fatalf("want IsError=true on a non-UNSUPPORTED_TERMS discover failure, got: %s", resultText(t, res))
	}
	if strings.Contains(resultText(t, res), "no such host") {
		t.Errorf("discover_payment_terms leaked the raw upstream error to the agent: %s", resultText(t, res))
	}
}

func unmarshalField(t *testing.T, m map[string]json.RawMessage, key string, dst *string) {
	t.Helper()
	raw, ok := m[key]
	if !ok {
		t.Fatalf("missing field %q", key)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("field %q: %v", key, err)
	}
}

// --- request_payment / payment_status (MCP-05/06) ---------------------------

// validRequestPaymentArgs is a request_payment argument set that survives
// parseTerms — exactly the shape discover_payment_terms's result takes,
// wrapped with the top-level resource URL request_payment settles against.
func validRequestPaymentArgs() map[string]any {
	return map[string]any{
		"resource": "https://example.test/report",
		"terms": map[string]any{
			"scheme":   "exact",
			"network":  "coston2",
			"asset":    "0xAbCdEf1234567890AbCdEf1234567890AbCdEf12",
			"amount":   "1000",
			"resource": "https://example.test/report",
			"payTo":    "0x1234567890123456789012345678901234567890",
		},
	}
}

// TestRequestPayment_SingleStatus is MCP-05's core guard: whichever of the
// five Agent Statuses Pay reports, request_payment's result carries exactly
// that one status — pause as VAULT_PAUSED, nothing else — and never a Reason
// Code, rule, budget, counter, window, or epoch, on ANY of the five outcomes.
func TestRequestPayment_SingleStatus(t *testing.T) {
	ctx := context.Background()
	statuses := []x402.Status{
		x402.StatusPaid,
		x402.StatusDeclined,
		x402.StatusVaultPaused,
		x402.StatusEnclaveUnavailable,
		x402.StatusSettlementFailed,
	}

	for _, want := range statuses {
		t.Run(string(want), func(t *testing.T) {
			payResult := agentpay.PayResult{Status: want}
			if want == x402.StatusPaid {
				payResult.TxHash = "0xabc123"
				payResult.Body = []byte(`{"ok":true}`)
			}
			vc := &fakeVaultClient{payResult: payResult}
			log := NewAttemptLog()
			h := newRequestPaymentHandler(vc, log)

			res := callTool(ctx, t, h, "request_payment", validRequestPaymentArgs())
			m := resultJSON(t, res)

			var status string
			unmarshalField(t, m, "status", &status)
			if status != string(want) {
				t.Errorf("status = %q, want %q", status, want)
			}

			// Exactly the MCP-05/06 allowlist — no other field, ever.
			allowed := map[string]bool{"status": true, "attempt_id": true, "resourceBody": true, "txHash": true}
			for k := range m {
				if !allowed[k] {
					t.Errorf("request_payment result contains field %q, not in the MCP-05/06 allowlist", k)
				}
			}

			lower := strings.ToLower(resultText(t, res))
			for _, forbidden := range []string{"reason", "rule", "budget", "counter", "window", "epoch"} {
				if strings.Contains(lower, forbidden) {
					t.Errorf("request_payment result contains forbidden vocabulary %q: %s", forbidden, resultText(t, res))
				}
			}
		})
	}
}

// TestRequestPayment_MalformedTerms proves UNSUPPORTED_TERMS is a pure
// input-validation outcome — Pay is never called for a bad amount or an
// empty required terms field — because Pay itself (go/pkg/x402) never
// returns that status; the design spec's §5 table sources it only from
// malformed input here.
func TestRequestPayment_MalformedTerms(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name string
		args map[string]any
	}{
		{
			name: "amount is not an integer",
			args: map[string]any{
				"resource": "https://example.test/report",
				"terms": map[string]any{
					"scheme": "exact", "network": "coston2",
					"asset":  "0xAbCdEf1234567890AbCdEf1234567890AbCdEf12",
					"amount": "not-a-number", "resource": "https://example.test/report",
					"payTo": "0x1234567890123456789012345678901234567890",
				},
			},
		},
		{
			name: "payTo is empty",
			args: map[string]any{
				"resource": "https://example.test/report",
				"terms": map[string]any{
					"scheme": "exact", "network": "coston2",
					"asset":  "0xAbCdEf1234567890AbCdEf1234567890AbCdEf12",
					"amount": "1000", "resource": "https://example.test/report",
					"payTo": "",
				},
			},
		},
		{
			name: "scheme is missing entirely",
			args: map[string]any{
				"resource": "https://example.test/report",
				"terms": map[string]any{
					"network": "coston2",
					"asset":   "0xAbCdEf1234567890AbCdEf1234567890AbCdEf12",
					"amount":  "1000", "resource": "https://example.test/report",
					"payTo": "0x1234567890123456789012345678901234567890",
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vc := &fakeVaultClient{payResult: agentpay.PayResult{Status: x402.StatusPaid}}
			log := NewAttemptLog()
			h := newRequestPaymentHandler(vc, log)

			res := callTool(ctx, t, h, "request_payment", tc.args)
			m := resultJSON(t, res)

			var status string
			unmarshalField(t, m, "status", &status)
			if status != statusUnsupportedTerms {
				t.Errorf("status = %q, want %q", status, statusUnsupportedTerms)
			}
			if vc.payCalled {
				t.Errorf("Pay was called for malformed terms — it must not be")
			}
		})
	}
}

// TestRequestPayment_PaidReturnsBody is MCP-06's guard: a PAID result
// carries the Vendor's resource body and the settlement tx hash; any other
// result omits both fields entirely — even if (hypothetically) Pay's result
// carried stray values in them, which is why the "declined" fake below sets
// non-empty TxHash/Body to prove the omission is a status gate, not an
// accident of empty test fixtures.
func TestRequestPayment_PaidReturnsBody(t *testing.T) {
	ctx := context.Background()

	t.Run("PAID carries body and txHash", func(t *testing.T) {
		vc := &fakeVaultClient{payResult: agentpay.PayResult{
			Status: x402.StatusPaid,
			TxHash: "0xdeadbeef",
			Body:   []byte(`{"weather":"sunny"}`),
		}}
		log := NewAttemptLog()
		h := newRequestPaymentHandler(vc, log)

		res := callTool(ctx, t, h, "request_payment", validRequestPaymentArgs())
		m := resultJSON(t, res)

		var body, tx string
		unmarshalField(t, m, "resourceBody", &body)
		unmarshalField(t, m, "txHash", &tx)
		if body != `{"weather":"sunny"}` {
			t.Errorf("resourceBody = %q, want the vendor body", body)
		}
		if tx != "0xdeadbeef" {
			t.Errorf("txHash = %q, want 0xdeadbeef", tx)
		}
	})

	t.Run("non-PAID omits body and txHash even if Pay set them", func(t *testing.T) {
		vc := &fakeVaultClient{payResult: agentpay.PayResult{
			Status: x402.StatusDeclined,
			TxHash: "0xshould-not-appear",
			Body:   []byte("should not appear"),
		}}
		log := NewAttemptLog()
		h := newRequestPaymentHandler(vc, log)

		res := callTool(ctx, t, h, "request_payment", validRequestPaymentArgs())
		m := resultJSON(t, res)

		if _, ok := m["resourceBody"]; ok {
			t.Errorf("non-PAID result must omit resourceBody: %s", resultText(t, res))
		}
		if _, ok := m["txHash"]; ok {
			t.Errorf("non-PAID result must omit txHash: %s", resultText(t, res))
		}
	})
}

// TestRequestPayment_ReturnsAttemptID proves every call returns a non-empty,
// fresh attempt_id — the handle payment_status later reconciles by.
func TestRequestPayment_ReturnsAttemptID(t *testing.T) {
	ctx := context.Background()
	vc := &fakeVaultClient{payResult: agentpay.PayResult{Status: x402.StatusDeclined}}
	log := NewAttemptLog()
	h := newRequestPaymentHandler(vc, log)

	res1 := callTool(ctx, t, h, "request_payment", validRequestPaymentArgs())
	var id1 string
	unmarshalField(t, resultJSON(t, res1), "attempt_id", &id1)
	if id1 == "" {
		t.Fatalf("attempt_id is empty")
	}
	if vc.payAttemptID != id1 {
		t.Fatalf("Pay attemptID = %q, Agent attempt_id = %q", vc.payAttemptID, id1)
	}

	res2 := callTool(ctx, t, h, "request_payment", validRequestPaymentArgs())
	var id2 string
	unmarshalField(t, resultJSON(t, res2), "attempt_id", &id2)
	if id2 == "" {
		t.Fatalf("attempt_id is empty")
	}

	if id1 == id2 {
		t.Errorf("two request_payment calls returned the same attempt_id %q", id1)
	}
}

// TestRequestPayment_EmitsProgress drives request_payment through a REAL
// in-memory MCP session (mirrors TestTools_AllowlistExact) and proves that
// when the client attaches a progress token to the call, it actually
// receives the five onProgress stages agentpay.Pay documents — not just that
// the handler *would* call NotifyProgress, but that a real client-side
// ProgressNotificationHandler observes them, in order.
func TestRequestPayment_EmitsProgress(t *testing.T) {
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()

	vc := &fakeVaultClient{payResult: agentpay.PayResult{
		Status: x402.StatusPaid,
		TxHash: "0xabc",
		Body:   []byte("ok"),
	}}
	s := mcp.NewServer(&mcp.Implementation{Name: "agentvault-test", Version: "0.0.0"}, nil)
	registerTools(s, vc)
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	var (
		mu        sync.Mutex
		stages    []string
		done      = make(chan struct{})
		closeOnce sync.Once
	)
	copts := &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			mu.Lock()
			stages = append(stages, req.Params.Message)
			n := len(stages)
			mu.Unlock()
			if n >= len(payProgressStages) {
				closeOnce.Do(func() { close(done) })
			}
		},
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, copts)
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	params := &mcp.CallToolParams{Name: "request_payment", Arguments: validRequestPaymentArgs()}
	params.SetProgressToken("test-progress-token")

	res, err := cs.CallTool(ctx, params)
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res.IsError {
		t.Fatalf("request_payment returned an error result: %s", resultText(t, res))
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		mu.Lock()
		got := append([]string(nil), stages...)
		mu.Unlock()
		t.Fatalf("timed out waiting for %d progress notifications, got %v", len(payProgressStages), got)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(stages) != len(payProgressStages) {
		t.Fatalf("got %d progress notifications %v, want %d: %v", len(stages), stages, len(payProgressStages), payProgressStages)
	}
	for i, want := range payProgressStages {
		if stages[i] != want {
			t.Errorf("stage[%d] = %q, want %q", i, stages[i], want)
		}
	}
}

// TestRequestPayment_NoProgressTokenNoPanic proves the nil-Session/nil-token
// guard: callTool's direct-handler invocation (no real MCP session) must not
// panic just because request_payment tries to report progress.
func TestRequestPayment_NoProgressTokenNoPanic(t *testing.T) {
	ctx := context.Background()
	vc := &fakeVaultClient{payResult: agentpay.PayResult{Status: x402.StatusPaid, TxHash: "0x1", Body: []byte("x")}}
	log := NewAttemptLog()
	h := newRequestPaymentHandler(vc, log)

	res := callTool(ctx, t, h, "request_payment", validRequestPaymentArgs())
	if res.IsError {
		t.Fatalf("unexpected error result: %s", resultText(t, res))
	}
}

// TestPaymentStatus_Reconciles proves payment_status returns the identical
// terminal result request_payment already produced, read back from the
// shared AttemptLog — the post-client-timeout reconciliation path.
func TestPaymentStatus_Reconciles(t *testing.T) {
	ctx := context.Background()
	vc := &fakeVaultClient{payResult: agentpay.PayResult{
		Status: x402.StatusPaid,
		TxHash: "0xdeadbeef",
		Body:   []byte(`{"ok":true}`),
	}}
	log := NewAttemptLog()
	reqHandler := newRequestPaymentHandler(vc, log)
	statusHandler := newPaymentStatusHandler(log)

	reqRes := callTool(ctx, t, reqHandler, "request_payment", validRequestPaymentArgs())
	var attemptID string
	unmarshalField(t, resultJSON(t, reqRes), "attempt_id", &attemptID)

	statusRes := callTool(ctx, t, statusHandler, "payment_status", map[string]any{"attempt_id": attemptID})
	if resultText(t, statusRes) != resultText(t, reqRes) {
		t.Errorf("payment_status result does not match request_payment's original result:\n got:  %s\n want: %s",
			resultText(t, statusRes), resultText(t, reqRes))
	}
}

// TestPaymentStatus_UnknownAttemptID: an id that was never produced by
// request_payment (or lost across a restart) is a tool-usage error — it must
// not be reported as any Agent Status, invented or otherwise.
func TestPaymentStatus_UnknownAttemptID(t *testing.T) {
	ctx := context.Background()
	log := NewAttemptLog()
	h := newPaymentStatusHandler(log)

	res := callTool(ctx, t, h, "payment_status", map[string]any{"attempt_id": "never-issued"})
	if !res.IsError {
		t.Errorf("want IsError=true for an unknown attempt_id, got a normal result: %s", resultText(t, res))
	}
}

// TestNoCredentialLeak_RequestPayment is MCP-03's real guard, not a constant
// assertion. credentialSentinel stands in for the operator-provisioned
// Credential — in production it lives only in agentpay.Config, never passed
// through the vaultClient.Pay signature tools.go calls. This test runs a
// full request_payment through the real handler with the sentinel
// "configured" on the payer (fakeVaultClient.credential — see its doc
// comment), captures every byte written to os.Stderr for the duration, and
// asserts the sentinel appears in neither the tool result JSON nor stderr.
//
// Mutation check performed by hand while developing this test (not present
// in the committed code): temporarily added `Credential: vcCredentialField`
// to requestPaymentResult's construction in tools.go and separately, in a
// second run, temporarily added `fmt.Fprintln(os.Stderr, credentialSentinel)`
// inside newRequestPaymentHandler. Both times this test failed with the
// expected "leaked the credential sentinel" message; both edits were then
// reverted. This confirms the assertions below are not vacuous.
func TestNoCredentialLeak_RequestPayment(t *testing.T) {
	const credentialSentinel = "SENTINEL-CREDENTIAL-DO-NOT-LEAK-3f9a7c2b91"

	ctx := context.Background()
	vc := &fakeVaultClient{
		credential: credentialSentinel,
		payResult: agentpay.PayResult{
			Status: x402.StatusPaid,
			TxHash: "0xdeadbeef",
			Body:   []byte(`{"ok":true}`),
		},
	}
	log := NewAttemptLog()
	h := newRequestPaymentHandler(vc, log)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	origStderr := os.Stderr
	os.Stderr = w

	res := callTool(ctx, t, h, "request_payment", validRequestPaymentArgs())

	os.Stderr = origStderr
	if err := w.Close(); err != nil {
		t.Fatalf("close pipe writer: %v", err)
	}
	captured, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read captured stderr: %v", err)
	}

	if strings.Contains(resultText(t, res), credentialSentinel) {
		t.Errorf("request_payment result leaked the credential sentinel: %s", resultText(t, res))
	}
	if strings.Contains(string(captured), credentialSentinel) {
		t.Errorf("request_payment leaked the credential sentinel to stderr: %s", captured)
	}
}
