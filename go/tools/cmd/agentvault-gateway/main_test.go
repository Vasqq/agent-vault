package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sign-extension/tools/pkg/ownerjournal"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
)

// fakeRelayer is the "stub Vault" side of these tests: a relayer test
// double standing in for the real on-chain Vault.requestPayment submission
// (mirrors go/tools/pkg/agentpay's own fakeReader test-double pattern — no
// live chain in unit tests). It records exactly what it was asked to relay,
// to prove the ciphertext passes through unmodified.
type fakeRelayer struct {
	instrID   common.Hash
	reverted  bool
	err       error
	broadcast bool
	txHash    common.Hash
	calls     int
	gotEncReq []byte
}

func (f *fakeRelayer) RequestPayment(ctx context.Context, encReq []byte) (relaySubmission, error) {
	f.calls++
	f.gotEncReq = append([]byte(nil), encReq...)
	return relaySubmission{InstructionID: f.instrID, TxHash: f.txHash, Broadcast: f.broadcast, Reverted: f.reverted}, f.err
}

// stubProxy starts an httptest.Server standing in for the Enclave's
// /action/result/<id> endpoint — fccutils.ActionResult's real target, used
// unmodified by the gateway. It always answers 200 immediately so tests
// don't pay ActionResult's 2s retry backoff.
func stubProxy(t *testing.T, status uint8, data []byte, log string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		instructionID := common.HexToHash(filepath.Base(r.URL.Path))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(teetypes.ActionResponse{
			Result:         teetypes.ActionResult{ID: instructionID, Status: status, Data: data, Log: log},
			Signature:      []byte("fcc-signature"),
			ProxySignature: []byte("proxy-signature"),
		})
	}))
}

func testJournal(t *testing.T) *ownerjournal.Store {
	t.Helper()
	store, err := ownerjournal.Open(filepath.Join(t.TempDir(), "journal"))
	if err != nil {
		t.Fatalf("Open journal: %v", err)
	}
	return store
}

// postRelay POSTs a relayRequest carrying base64(rawEncReq) to gw's /relay
// and decodes the JSON relayResponse.
func postRelay(t *testing.T, gw *gateway, rawEncReq []byte) relayResponse {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(gw.handleRelay))
	defer srv.Close()

	body, err := json.Marshal(relayRequest{AttemptID: "00112233445566778899aabbccddeeff", EncReq: base64.StdEncoding.EncodeToString(rawEncReq)})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	resp, err := http.Post(srv.URL+"/relay", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /relay: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /relay status = %d, want 200", resp.StatusCode)
	}
	var got relayResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return got
}

func relayHTTP(t *testing.T, gw *gateway, method, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, "/relay", strings.NewReader(body))
	recorder := httptest.NewRecorder()
	gw.handleRelay(recorder, req)
	return recorder.Code, recorder.Body.String()
}

// TestRelay_SubmitsAndPolls is plan Task 1b Step 1: with a stub Vault (a
// fakeRelayer) and a stub proxy, POST /relay must submit the opaque encReq
// through the relayer unmodified and return the polled result's ciphertext,
// base64-encoded, plus the instructionId.
func TestRelay_AuthorizedJournalsFullSignedResponseAndPreservesOKReply(t *testing.T) {
	wantInstrID := common.HexToHash("0xaaaa")
	wantData := []byte("enclave-reply-key-ciphertext")
	relay := &fakeRelayer{instrID: wantInstrID}

	proxy := stubProxy(t, 1, wantData, "")
	defer proxy.Close()

	gw := &gateway{relay: relay, proxyURL: proxy.URL, journal: testJournal(t)}
	opaque := []byte("agentpay's ECIES ciphertext, opaque to the gateway")

	got := postRelay(t, gw, opaque)

	if got.Status != statusOK {
		t.Fatalf("status = %q, want %q", got.Status, statusOK)
	}
	if got.InstructionID != wantInstrID.Hex() {
		t.Fatalf("instructionId = %q, want %q", got.InstructionID, wantInstrID.Hex())
	}
	wantCT := base64.StdEncoding.EncodeToString(wantData)
	if got.ResultCiphertext != wantCT {
		t.Fatalf("resultCiphertext = %q, want %q", got.ResultCiphertext, wantCT)
	}
	if !bytes.Equal(relay.gotEncReq, opaque) {
		t.Fatalf("relayer received %q, want %q — encReq must pass through unmodified (opaque)", relay.gotEncReq, opaque)
	}
	if relay.calls != 1 {
		t.Fatalf("relayer called %d times, want 1", relay.calls)
	}
	record, err := gw.journal.Get("00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatalf("journal Get: %v", err)
	}
	if record.TerminalStatus != ownerjournal.StatusAuthorized || record.ActionResponse == nil || !bytes.Equal(record.ActionResponse.Result.Data, wantData) {
		t.Fatalf("authorized response not retained: %#v", record)
	}
}

// TestRelay_Declined covers the relay logic's other polled outcome
// (Result.Status == 0): a uniform decline, carrying no ciphertext and no
// hint of the enclave's Log (the policy engine's refusal reason must never
// reach the agent surface).
func TestRelay_DeclinedJournalsFullSignedResponseBeforeFlatReply(t *testing.T) {
	relay := &fakeRelayer{instrID: common.HexToHash("0xbbbb")}
	ownerCiphertext := []byte("OWNER_ONLY_CIPHERTEXT_SENTINEL")
	proxy := stubProxy(t, 0, ownerCiphertext, "budget-window exceeded")
	defer proxy.Close()

	gw := &gateway{relay: relay, proxyURL: proxy.URL, journal: testJournal(t)}
	got := postRelay(t, gw, []byte("opaque"))

	if got.Status != statusDeclined {
		t.Fatalf("status = %q, want %q", got.Status, statusDeclined)
	}
	if got.ResultCiphertext != "" {
		t.Fatalf("resultCiphertext = %q, want empty on DECLINED", got.ResultCiphertext)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, ownerCiphertext) || bytes.Contains(encoded, []byte("budget-window")) {
		t.Fatalf("Agent response leaked Owner detail: %s", encoded)
	}
	record, err := gw.journal.Get("00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatal(err)
	}
	if record.ActionResponse == nil || !bytes.Equal(record.ActionResponse.Result.Data, ownerCiphertext) || len(record.ActionResponse.Signature) == 0 || record.InstructionID != relay.instrID.Hex() {
		t.Fatalf("full decline response not journaled: %#v", record)
	}
}

// TestRelay_PausedReverts is plan Task 1b Step 3: a paused Vault makes
// requestPayment revert (receipt status 0); the relayer reports that as
// reverted=true, and the relay must answer VAULT_PAUSED without ever
// polling the proxy — a reverted tx emits no TeeInstructionsSent event, so
// there is no instructionId to poll for.
func TestRelay_PausedReverts(t *testing.T) {
	relay := &fakeRelayer{reverted: true}
	proxyCalled := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer proxy.Close()

	gw := &gateway{relay: relay, proxyURL: proxy.URL, journal: testJournal(t)}
	got := postRelay(t, gw, []byte("opaque"))

	if got.Status != statusVaultPaused {
		t.Fatalf("status = %q, want %q", got.Status, statusVaultPaused)
	}
	if got.ResultCiphertext != "" || got.InstructionID != "" {
		t.Fatalf("VAULT_PAUSED must carry no ciphertext/instructionId, got %+v", got)
	}
	if proxyCalled {
		t.Fatalf("proxy was polled after a revert — there is no instruction to poll for")
	}
}

func TestHealth_IsNonMutating(t *testing.T) {
	relay := &fakeRelayer{}
	gw := &gateway{relay: relay, journal: testJournal(t)}
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	recorder := httptest.NewRecorder()
	gw.routes().ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("health = %d %q", recorder.Code, recorder.Body.String())
	}
	if relay.calls != 0 {
		t.Fatalf("health called relayer %d times", relay.calls)
	}
}

func TestRelay_RequiresPOSTAndNonEmptyFields(t *testing.T) {
	relay := &fakeRelayer{}
	gw := &gateway{relay: relay, journal: testJournal(t)}
	cases := []struct {
		name   string
		method string
		body   string
		status int
	}{
		{"method", http.MethodGet, "", http.StatusMethodNotAllowed},
		{"old wire", http.MethodPost, `{"encReq":"b3BhcXVl"}`, http.StatusBadRequest},
		{"missing ciphertext", http.MethodPost, `{"attemptId":"00112233445566778899aabbccddeeff","encReq":""}`, http.StatusBadRequest},
		{"empty decoded ciphertext", http.MethodPost, `{"attemptId":"00112233445566778899aabbccddeeff","encReq":""}`, http.StatusBadRequest},
		{"trailing JSON", http.MethodPost, `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"b3BhcXVl"}{}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := relayHTTP(t, gw, tc.method, tc.body)
			if status != tc.status {
				t.Fatalf("status = %d, want %d", status, tc.status)
			}
		})
	}
	if relay.calls != 0 {
		t.Fatalf("invalid requests called relayer %d times", relay.calls)
	}
}

func TestRelay_SameIDSameCiphertextDoesNotResubmit(t *testing.T) {
	instructionID := common.HexToHash("0x1234")
	relay := &fakeRelayer{instrID: instructionID}
	response := &teetypes.ActionResponse{Result: teetypes.ActionResult{ID: instructionID, Status: 0, Data: []byte("ciphertext")}, Signature: []byte{1, 2, 3}}
	gw := &gateway{
		relay: relay, journal: testJournal(t),
		pollResult: func(context.Context, string, common.Hash) (*teetypes.ActionResponse, error) { return response, nil },
	}
	request := `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"b3BhcXVl"}`
	for i := 0; i < 2; i++ {
		status, body := relayHTTP(t, gw, http.MethodPost, request)
		if status != http.StatusOK || !strings.Contains(body, `"status":"DECLINED"`) {
			t.Fatalf("request %d = %d %q", i, status, body)
		}
	}
	if relay.calls != 1 {
		t.Fatalf("relayer calls = %d, want 1", relay.calls)
	}
}

func TestRelay_SameIDDifferentCiphertextReturnsConflictWithoutSubmit(t *testing.T) {
	instructionID := common.HexToHash("0x1234")
	relay := &fakeRelayer{instrID: instructionID}
	gw := &gateway{relay: relay, journal: testJournal(t), pollResult: func(context.Context, string, common.Hash) (*teetypes.ActionResponse, error) {
		return &teetypes.ActionResponse{Result: teetypes.ActionResult{ID: instructionID, Status: 0}}, nil
	}}
	first := `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"Zmlyc3Q="}`
	second := `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"c2Vjb25k"}`
	if status, _ := relayHTTP(t, gw, http.MethodPost, first); status != http.StatusOK {
		t.Fatalf("first status = %d", status)
	}
	if status, _ := relayHTTP(t, gw, http.MethodPost, second); status != http.StatusConflict {
		t.Fatalf("conflict status = %d", status)
	}
	if relay.calls != 1 {
		t.Fatalf("relayer calls = %d", relay.calls)
	}
}

func TestRelay_CorruptPendingAndUncertainReturnUnavailableWithoutSubmit(t *testing.T) {
	const request = `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"b3BhcXVl"}`
	t.Run("pending", func(t *testing.T) {
		store := testJournal(t)
		if _, err := store.Begin("00112233445566778899aabbccddeeff", []byte("opaque")); err != nil {
			t.Fatal(err)
		}
		relay := &fakeRelayer{}
		status, _ := relayHTTP(t, &gateway{relay: relay, journal: store}, http.MethodPost, request)
		if status != http.StatusServiceUnavailable || relay.calls != 0 {
			t.Fatalf("status=%d calls=%d", status, relay.calls)
		}
	})
	t.Run("uncertain", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "journal")
		store, err := ownerjournal.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Begin("00112233445566778899aabbccddeeff", []byte("opaque")); err != nil {
			t.Fatal(err)
		}
		store, err = ownerjournal.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		relay := &fakeRelayer{}
		status, _ := relayHTTP(t, &gateway{relay: relay, journal: store}, http.MethodPost, request)
		if status != http.StatusServiceUnavailable || relay.calls != 0 {
			t.Fatalf("status=%d calls=%d", status, relay.calls)
		}
	})
	t.Run("corrupt", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "journal")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "00112233445566778899aabbccddeeff.json"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		store, err := ownerjournal.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		relay := &fakeRelayer{}
		status, _ := relayHTTP(t, &gateway{relay: relay, journal: store}, http.MethodPost, request)
		if status != http.StatusServiceUnavailable || relay.calls != 0 {
			t.Fatalf("status=%d calls=%d", status, relay.calls)
		}
	})
}

func TestRelay_JournalWriteFailureReturnsErrorNotTerminalOutcome(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "journal")
	store, err := ownerjournal.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	instructionID := common.HexToHash("0x1234")
	relay := &fakeRelayer{instrID: instructionID}
	gw := &gateway{relay: relay, journal: store, pollResult: func(context.Context, string, common.Hash) (*teetypes.ActionResponse, error) {
		path := filepath.Join(dir, "00112233445566778899aabbccddeeff.json")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), path); err != nil {
			t.Fatal(err)
		}
		return &teetypes.ActionResponse{Result: teetypes.ActionResult{ID: instructionID, Status: 0, Data: []byte("OWNER_ONLY")}}, nil
	}}
	status, body := relayHTTP(t, gw, http.MethodPost, `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"b3BhcXVl"}`)
	if status != http.StatusInternalServerError || strings.Contains(body, "DECLINED") {
		t.Fatalf("response = %d %q", status, body)
	}
}

func TestRelay_AgentResponseAndLogsContainNoOwnerPayload(t *testing.T) {
	instructionID := common.HexToHash("0x1234")
	sentinel := "OWNER_ENCRYPTED_PAYLOAD_SENTINEL"
	gw := &gateway{
		relay: &fakeRelayer{instrID: instructionID}, journal: testJournal(t),
		pollResult: func(context.Context, string, common.Hash) (*teetypes.ActionResponse, error) {
			return &teetypes.ActionResponse{Result: teetypes.ActionResult{ID: instructionID, Status: 0, Data: []byte(sentinel), Log: "private rule"}, Signature: []byte("signed")}, nil
		},
	}
	status, body := relayHTTP(t, gw, http.MethodPost, `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"b3BhcXVl"}`)
	if status != http.StatusOK || strings.Contains(body, sentinel) || strings.Contains(body, "private rule") {
		t.Fatalf("Agent response leaked detail: %d %q", status, body)
	}
}

func TestRelay_PostBroadcastErrorBecomesUncertainWithoutRetry(t *testing.T) {
	txHash := common.HexToHash("0xfeed")
	relay := &fakeRelayer{broadcast: true, txHash: txHash, err: errors.New("wait mined timed out")}
	store := testJournal(t)
	gw := &gateway{relay: relay, journal: store}
	request := `{"attemptId":"00112233445566778899aabbccddeeff","encReq":"b3BhcXVl"}`
	status, _ := relayHTTP(t, gw, http.MethodPost, request)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", status)
	}
	record, err := store.Get("00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatal(err)
	}
	if record.State != ownerjournal.StateUncertain || record.RequestTxHash != txHash.Hex() {
		t.Fatalf("record = %#v", record)
	}
	status, _ = relayHTTP(t, gw, http.MethodPost, request)
	if status != http.StatusServiceUnavailable || relay.calls != 1 {
		t.Fatalf("retry status=%d relayer calls=%d", status, relay.calls)
	}
}

// TestRelay_HoldsNoPaymentKey is plan Task 1b Step 2: the service must not
// merely "not call" a payment-signing path this run — it must not LINK it.
// Two independent, structural checks:
//
//  1. This package's own (non-test) source never imports the packages that
//     can build an EIP-3009 authorization (sign-extension/pkg/authz) or a
//     signed x402 payment payload (sign-extension/pkg/x402). Those stay the
//     Enclave's exclusive capability.
//  2. The Vault ABI this service loads exposes exactly one method,
//     requestPayment — bind.BoundContract.Transact can only invoke a method
//     present in its bound ABI, so that is the entire on-chain capability
//     surface the relay key can ever be used through.
func TestRelay_HoldsNoPaymentKey(t *testing.T) {
	forbiddenImports := []string{
		`"sign-extension/pkg/authz"`,
		`"sign-extension/pkg/x402"`,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob *.go: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("glob *.go matched nothing — test not running from the package directory?")
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		for _, imp := range forbiddenImports {
			if strings.Contains(string(src), imp) {
				t.Errorf("%s imports %s — the relay must never hold payment-signing capability", f, imp)
			}
		}
	}

	vAbi, err := abi.JSON(strings.NewReader(vaultABI))
	if err != nil {
		t.Fatalf("parse vaultABI: %v", err)
	}
	if _, ok := vAbi.Methods["requestPayment"]; !ok {
		t.Fatalf("vaultABI does not expose requestPayment")
	}
	if len(vAbi.Methods) != 1 {
		names := make([]string, 0, len(vAbi.Methods))
		for name := range vAbi.Methods {
			names = append(names, name)
		}
		t.Fatalf("vaultABI exposes %v, want exactly [requestPayment] — no token-transfer/authorization method may be reachable", names)
	}
}
