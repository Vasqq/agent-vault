package extension

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"sign-extension/pkg/authz"
	"sign-extension/pkg/policy"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/flare-foundation/go-flare-common/pkg/tee/instruction"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

// ---- deployment fixtures (must match the Extension the tests build) ----------

var (
	tOwner  = common.HexToAddress("0xA0A7D885BeC0E9B466AdAbb036B203624b35c788")
	tVault  = common.HexToAddress("0x9b6D1f3ff6D6f00Bb074E94738d5855defEcf0a1")
	tUSDT0  = common.HexToAddress("0x420f9B89B7C65f1DeAe0Adb5f390904261165B71")
	tVendor = common.HexToAddress("0x2222222222222222222222222222222222222222")
)

// tNow is the fixed clock the test Extension reads (quarantine + windows).
var tNow = time.Unix(2_000_000_000, 0)

const tResource = "https://api.example.com/v1/report"

// machineKey is a fixed secp256k1 key standing in for the registered TEE machine
// identity: the enclave signs the §3 authBytes through the fake node's /sign,
// and encRequest/policyBlob are ECIES-decrypted through the fake node's /decrypt
// with this same key.
func machineKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := crypto.ToECDSA(common.LeftPadBytes(big.NewInt(0x5eed).Bytes(), 32))
	if err != nil {
		t.Fatalf("machine key: %v", err)
	}
	return k
}

// fakeNode replicates the tee-node localhost endpoints the enclave calls:
// POST /sign (keccak256 → EIP-191 → sign with the machine key) and POST /decrypt
// (ECIES-decrypt with the machine key). It returns the server and machine address.
func fakeNode(t *testing.T, key *ecdsa.PrivateKey) (*httptest.Server, common.Address) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sign":
			var req teetypes.SignRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if len(req.Message) == 0 {
				http.Error(w, "message is required", http.StatusBadRequest)
				return
			}
			msgHash := crypto.Keccak256(req.Message)
			sig, err := crypto.Sign(accounts.TextHash(msgHash), key)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(teetypes.SignResponse{Message: req.Message, Signature: sig})
		case "/decrypt":
			var req teetypes.DecryptRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			pt, err := teeutils.Decrypt(req.EncryptedMessage, key)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(teetypes.DecryptResponse{DecryptedMessage: pt})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, crypto.PubkeyToAddress(key.PublicKey)
}

func portOf(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return p
}

// newTestExtension wires an Extension to the fake node with the deployment
// fixtures and a satisfied quarantine (startedAt an hour before the fixed clock).
func newTestExtension(signPort int) *Extension {
	return &Extension{
		signPort:      signPort,
		vaultAddr:     tVault,
		chainID:       big.NewInt(114),
		ownerAddr:     tOwner,
		usdt0Addr:     tUSDT0,
		usdt0Decimals: 6,
		usdt0Name:     "Mock USDT0",
		usdt0Version:  "1",
		quarantine:    300 * time.Second,
		startedAt:     tNow.Add(-time.Hour),
		nowFn:         func() time.Time { return tNow },
		counters:      policy.NewCounters(),
		consumed:      make(map[[32]byte]bool),
	}
}

func newKeypair(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	k, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	return k, crypto.FromECDSAPub(&k.PublicKey)
}

func encToMachine(t *testing.T, key *ecdsa.PrivateKey, plaintext []byte) []byte {
	t.Helper()
	ct, err := teeutils.Encrypt(plaintext, &key.PublicKey)
	if err != nil {
		t.Fatalf("ECIES encrypt to machine: %v", err)
	}
	return ct
}

// packEpochBytes builds the §6.1 instruction message abi.encode(uint64, bytes)
// used by both SET_POLICY (epoch, policyBlob) and REQUEST_PAY (epoch, encRequest).
func packEpochBytes(t *testing.T, epoch uint64, payload []byte) []byte {
	t.Helper()
	uint64Ty, _ := abi.NewType("uint64", "", nil)
	bytesTy, _ := abi.NewType("bytes", "", nil)
	args := abi.Arguments{{Type: uint64Ty}, {Type: bytesTy}}
	b, err := args.Pack(epoch, payload)
	if err != nil {
		t.Fatalf("pack epoch+bytes: %v", err)
	}
	return b
}

// policyJSONFixture returns the API-07 §2 policy, with the given epoch, a
// credentialHash for `credential`, and the caller's owner-monitoring pubkey.
func policyJSONFixture(t *testing.T, epoch uint64, credential string, omPub []byte, mutate func(map[string]any)) []byte {
	t.Helper()
	credHash := sha256.Sum256([]byte(credential))
	f := map[string]any{
		"ownerAddress":          tOwner.Hex(),
		"vaultAddress":          tVault.Hex(),
		"chainId":               114,
		"policyEpoch":           epoch,
		"credentialHash":        "0x" + common.Bytes2Hex(credHash[:]),
		"ownerMonitoringPubKey": "0x" + common.Bytes2Hex(omPub),
		"maxPerPayment":         map[string]any{"amount": "0.15", "currency": "USD"},
		"budgetWindow":          map[string]any{"amount": "0.40", "currency": "USD", "seconds": 3600},
		"vendorAllowlist":       []string{tVendor.Hex()},
		"rateLimit":             map[string]any{"maxPayments": 4, "seconds": 3600},
	}
	if mutate != nil {
		mutate(f)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("marshal policy fixture: %v", err)
	}
	return b
}

// setPolicy encrypts the policy JSON to the machine, wraps it in a SET_POLICY
// instruction at `epoch`, and runs the handler.
func setPolicy(t *testing.T, e *Extension, key *ecdsa.PrivateKey, epoch uint64, policyJSON []byte) teetypes.ActionResult {
	t.Helper()
	blob := encToMachine(t, key, policyJSON)
	msg := packEpochBytes(t, epoch, blob)
	df := &instruction.DataFixed{OriginalMessage: msg}
	return e.processSetPolicy(teetypes.Action{}, df)
}

// requestFields is the §6.1 REQUEST_PAY plaintext request.
type requestFields struct {
	credential  string
	requestID   [32]byte
	policyEpoch uint64
	replyPub    []byte
	payTo       common.Address
	asset       common.Address
	valueAtomic string
	resource    string
}

func defaultRequest(replyPub []byte) requestFields {
	return requestFields{
		credential:  "demo-credential",
		requestID:   crypto.Keccak256Hash([]byte("req-1")),
		policyEpoch: 1,
		replyPub:    replyPub,
		payTo:       tVendor,
		asset:       tUSDT0,
		valueAtomic: "120000", // 0.12 USDT0
		resource:    tResource,
	}
}

func (rf requestFields) json(t *testing.T) []byte {
	t.Helper()
	m := map[string]any{
		"credential":  rf.credential,
		"requestId":   common.BytesToHash(rf.requestID[:]).Hex(),
		"policyEpoch": rf.policyEpoch,
		"replyPubKey": "0x" + common.Bytes2Hex(rf.replyPub),
		"payTo":       rf.payTo.Hex(),
		"valueAtomic": rf.valueAtomic,
		"asset":       rf.asset.Hex(),
		"resource":    rf.resource,
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return b
}

// requestPay encrypts the request to the machine, wraps it in a REQUEST_PAY
// instruction stamped with `stampedEpoch`, and runs the handler.
func requestPay(t *testing.T, e *Extension, key *ecdsa.PrivateKey, stampedEpoch uint64, rf requestFields) teetypes.ActionResult {
	t.Helper()
	enc := encToMachine(t, key, rf.json(t))
	msg := packEpochBytes(t, stampedEpoch, enc)
	df := &instruction.DataFixed{OriginalMessage: msg}
	return e.processRequestPay(teetypes.Action{}, df)
}

// ---- SET_POLICY (ENC-03…06) --------------------------------------------------

func TestSetPolicy_AcceptsValidFixture(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)

	ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil))
	if ar.Status != 1 {
		t.Fatalf("status = %d, want 1 (log %s)", ar.Status, ar.Log)
	}
	// Success data is abi.encode(uint64 policyEpoch).
	epoch := decodeUint64(t, ar.Data)
	if epoch != 1 {
		t.Errorf("result epoch = %d, want 1", epoch)
	}
	if e.policy == nil || e.lastEpoch != 1 {
		t.Errorf("policy not stored / lastEpoch = %d", e.lastEpoch)
	}
}

func TestSetPolicy_RejectsBadSchema(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)

	bad := policyJSONFixture(t, 1, "demo-credential", omPub, func(m map[string]any) { m["chainId"] = 1 })
	ar := setPolicy(t, e, key, 1, bad)
	if ar.Status != 0 {
		t.Fatalf("status = %d, want 0 for bad schema", ar.Status)
	}
	if e.policy != nil {
		t.Errorf("policy was stored despite invalid schema")
	}
}

func TestSetPolicy_RejectsEpochMismatch(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)

	// Policy body says epoch 2 but the instruction stamps 1 (ENC-04).
	ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 2, "demo-credential", omPub, nil))
	if ar.Status != 0 {
		t.Fatalf("status = %d, want 0 for epoch mismatch", ar.Status)
	}
}

func TestSetPolicy_RejectsDeploymentMismatch(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)

	bad := policyJSONFixture(t, 1, "demo-credential", omPub, func(m map[string]any) {
		m["vaultAddress"] = "0x000000000000000000000000000000000000dEaD"
	})
	ar := setPolicy(t, e, key, 1, bad)
	if ar.Status != 0 {
		t.Fatalf("status = %d, want 0 for deployment mismatch", ar.Status)
	}
}

func TestSetPolicy_RejectsStaleEpoch(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)

	if ar := setPolicy(t, e, key, 2, policyJSONFixture(t, 2, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("epoch 2 setup status = %d, want 1", ar.Status)
	}
	// Epoch 1 is not strictly greater than last-seen 2 (ENC-05).
	ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil))
	if ar.Status != 0 {
		t.Fatalf("status = %d, want 0 for stale epoch", ar.Status)
	}
	if e.lastEpoch != 2 {
		t.Errorf("lastEpoch = %d, want 2 (unchanged)", e.lastEpoch)
	}
}

func TestSetPolicy_AcceptResetsCounters(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)

	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("setup status %d", ar.Status)
	}
	// Dirty the counters, then accept epoch 2 — ENC-06 resets them.
	e.counters.RecordIssuance(big.NewInt(12_000_000), tNow)
	e.consumed[[32]byte{1}] = true
	if ar := setPolicy(t, e, key, 2, policyJSONFixture(t, 2, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("epoch 2 status %d", ar.Status)
	}
	if e.counters.WindowSum(3600, tNow).Sign() != 0 {
		t.Errorf("counters not reset on policy accept")
	}
	if len(e.consumed) != 0 {
		t.Errorf("consumed Request IDs not reset on policy accept")
	}
}

// ---- REQUEST_PAY refusals (ENC-02/09/10/11/17) -------------------------------

func TestRequestPay_NoPolicyRefused(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, replyPub := newKeypair(t)

	ar := requestPay(t, e, key, 1, defaultRequest(replyPub))
	if ar.Status != 0 {
		t.Fatalf("status = %d, want 0 (NO_POLICY)", ar.Status)
	}
	if len(ar.Data) != 0 {
		t.Errorf("NO_POLICY refusal must carry no owner-detail data")
	}
	if ar.Log != "payment declined" {
		t.Errorf("log = %q, want uniform 'payment declined'", ar.Log)
	}
}

func TestRequestPay_QuarantineRefused(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)
	_, replyPub := newKeypair(t)
	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("setup status %d", ar.Status)
	}
	// Move the clock to within 300s of startup.
	e.startedAt = tNow.Add(-10 * time.Second)

	ar := requestPay(t, e, key, 1, defaultRequest(replyPub))
	if ar.Status != 0 || len(ar.Data) != 0 {
		t.Fatalf("quarantine refusal: status=%d dataLen=%d, want status 0 no data", ar.Status, len(ar.Data))
	}
}

func TestRequestPay_AuthFailedRefused(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)
	_, replyPub := newKeypair(t)
	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("setup status %d", ar.Status)
	}

	rf := defaultRequest(replyPub)
	rf.credential = "wrong-credential"
	ar := requestPay(t, e, key, 1, rf)
	if ar.Status != 0 || len(ar.Data) != 0 {
		t.Fatalf("auth-failed refusal: status=%d dataLen=%d, want status 0 no data", ar.Status, len(ar.Data))
	}
}

func TestRequestPay_EpochMismatchRefused(t *testing.T) {
	key := machineKey(t)
	srv, _ := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)
	_, replyPub := newKeypair(t)
	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("setup status %d", ar.Status)
	}

	// Stamped epoch 2 != loaded policy epoch 1 (ENC-11).
	rf := defaultRequest(replyPub)
	rf.policyEpoch = 2
	ar := requestPay(t, e, key, 2, rf)
	if ar.Status != 0 || len(ar.Data) != 0 {
		t.Fatalf("epoch-mismatch refusal: status=%d dataLen=%d, want status 0 no data", ar.Status, len(ar.Data))
	}
}

func TestRequestPay_ReplayRefused(t *testing.T) {
	key := machineKey(t)
	srv, machineAddr := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)
	replyPriv, replyPub := newKeypair(t)
	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("setup status %d", ar.Status)
	}

	rf := defaultRequest(replyPub)
	first := requestPay(t, e, key, 1, rf)
	if first.Status != 1 {
		t.Fatalf("first request status = %d, want 1", first.Status)
	}
	// Sanity: the first result really is a machine-signed authorization.
	assertMachineSignedAuth(t, e, first.Data, replyPriv, machineAddr)

	// Same Request ID again → REPLAYED (uniform refusal, no data).
	second := requestPay(t, e, key, 1, rf)
	if second.Status != 0 || len(second.Data) != 0 {
		t.Fatalf("replay: status=%d dataLen=%d, want status 0 no data", second.Status, len(second.Data))
	}
}

// ---- REQUEST_PAY success (ENC-15) --------------------------------------------

func TestRequestPay_AllPassEncryptsAuthToReplyKey(t *testing.T) {
	key := machineKey(t)
	srv, machineAddr := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	_, omPub := newKeypair(t)
	replyPriv, replyPub := newKeypair(t)
	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("setup status %d", ar.Status)
	}

	ar := requestPay(t, e, key, 1, defaultRequest(replyPub))
	if ar.Status != 1 {
		t.Fatalf("status = %d, want 1 (log %s)", ar.Status, ar.Log)
	}
	auth := assertMachineSignedAuth(t, e, ar.Data, replyPriv, machineAddr)

	// §3 EIP-3009 field population from the request: from = the Vault, to = payTo,
	// value passed through, validAfter = 0, validBefore = issuance + 300.
	if auth.From != tVault {
		t.Errorf("from = %s, want vault %s", auth.From.Hex(), tVault.Hex())
	}
	if auth.To != tVendor {
		t.Errorf("to mismatch")
	}
	if auth.Value.String() != "120000" {
		t.Errorf("value = %s, want 120000", auth.Value)
	}
	if auth.ValidAfter.Sign() != 0 {
		t.Errorf("validAfter = %s, want 0", auth.ValidAfter)
	}
	if auth.ValidBefore.Int64() != tNow.Unix()+300 {
		t.Errorf("validBefore = %s, want %d", auth.ValidBefore, tNow.Unix()+300)
	}
	// The context nonce commits requestId, resourceHash, and policyEpoch (§3).
	wantNonce, err := authz.ContextNonce(defaultRequest(replyPub).requestID, crypto.Keccak256Hash([]byte(tResource)), 1)
	if err != nil {
		t.Fatalf("ContextNonce: %v", err)
	}
	if auth.Nonce != wantNonce {
		t.Errorf("nonce = %x, want context nonce %x", auth.Nonce, wantNonce)
	}
}

// ---- REQUEST_PAY API-07 fourth-declines (ENC-13/14/15/18) --------------------

func TestRequestPay_FourthDeclinesBudgetWindow(t *testing.T) {
	key := machineKey(t)
	srv, machineAddr := fakeNode(t, key)
	e := newTestExtension(portOf(t, srv))
	omPriv, omPub := newKeypair(t)
	if ar := setPolicy(t, e, key, 1, policyJSONFixture(t, 1, "demo-credential", omPub, nil)); ar.Status != 1 {
		t.Fatalf("setup status %d", ar.Status)
	}

	// First three 0.12 payments settle (fresh Request IDs, fresh reply keys).
	for i := 1; i <= 3; i++ {
		replyPriv, replyPub := newKeypair(t)
		rf := defaultRequest(replyPub)
		rf.requestID = crypto.Keccak256Hash([]byte("req-" + strconv.Itoa(i)))
		ar := requestPay(t, e, key, 1, rf)
		if ar.Status != 1 {
			t.Fatalf("payment %d status = %d, want 1 (log %s)", i, ar.Status, ar.Log)
		}
		assertMachineSignedAuth(t, e, ar.Data, replyPriv, machineAddr)
	}

	// Fourth 0.12 payment: 0.36 + 0.12 = 0.48 > 0.40 budget → declined by ONLY
	// the budget-window rule (ENC-18 owner detail encrypted to the monitoring key).
	_, replyPub := newKeypair(t)
	rf := defaultRequest(replyPub)
	rf.requestID = crypto.Keccak256Hash([]byte("req-4"))
	ar := requestPay(t, e, key, 1, rf)
	if ar.Status != 0 {
		t.Fatalf("fourth status = %d, want 0 (decline)", ar.Status)
	}
	if ar.Log != "payment declined" {
		t.Errorf("agent-facing log = %q, want uniform 'payment declined'", ar.Log)
	}
	if len(ar.Data) == 0 {
		t.Fatalf("fourth decline must carry owner-detail ciphertext")
	}

	// The owner (holding the monitoring key) decrypts the reason.
	plain, err := teeutils.Decrypt(ar.Data, omPriv)
	if err != nil {
		t.Fatalf("owner decrypt of refusal detail: %v", err)
	}
	var detail struct {
		Timestamp     int64    `json:"timestamp"`
		PayTo         string   `json:"payTo"`
		USD           string   `json:"usd"`
		FailedRuleIDs []string `json:"failedRuleIds"`
	}
	if err := json.Unmarshal(plain, &detail); err != nil {
		t.Fatalf("owner-detail JSON: %v", err)
	}
	if len(detail.FailedRuleIDs) != 1 || detail.FailedRuleIDs[0] != policy.RuleBudgetWindow {
		t.Fatalf("failedRuleIds = %v, want [%s]", detail.FailedRuleIDs, policy.RuleBudgetWindow)
	}
	if detail.USD != "0.12" {
		t.Errorf("usd = %q, want 0.12", detail.USD)
	}
	if common.HexToAddress(detail.PayTo) != tVendor {
		t.Errorf("payTo = %q, want vendor", detail.PayTo)
	}
}

// ---- request schema validation (ENC-08) — pure, no node ----------------------

func TestParseRequest_RejectsBadFields(t *testing.T) {
	valid := func() map[string]any {
		return map[string]any{
			"credential":  "c",
			"requestId":   common.BytesToHash([]byte("r")).Hex(),
			"policyEpoch": uint64(1),
			"replyPubKey": "0x" + common.Bytes2Hex(func() []byte { _, p := newKeypair(t); return p }()),
			"payTo":       tVendor.Hex(),
			"valueAtomic": "120000",
			"asset":       tUSDT0.Hex(),
			"resource":    tResource,
		}
	}
	if _, err := parseRequest(mustJSON(t, valid()), tUSDT0); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	cases := map[string]func(map[string]any){
		"unknown field":    func(m map[string]any) { m["extra"] = 1 },
		"missing payTo":    func(m map[string]any) { delete(m, "payTo") },
		"bad payTo":        func(m map[string]any) { m["payTo"] = "0xnothex" },
		"zero value":       func(m map[string]any) { m["valueAtomic"] = "0" },
		"negative value":   func(m map[string]any) { m["valueAtomic"] = "-5" },
		"wrong asset":      func(m map[string]any) { m["asset"] = tVendor.Hex() },
		"empty resource":   func(m map[string]any) { m["resource"] = "" },
		"short requestId":  func(m map[string]any) { m["requestId"] = "0x1234" },
		"bad replyPubKey":  func(m map[string]any) { m["replyPubKey"] = "0x05" },
		"empty credential": func(m map[string]any) { m["credential"] = "" },
	}
	for name, mutate := range cases {
		m := valid()
		mutate(m)
		if _, err := parseRequest(mustJSON(t, m), tUSDT0); err == nil {
			t.Errorf("%s: parseRequest accepted an invalid request", name)
		}
	}
}

// ---- helpers -----------------------------------------------------------------

// assertMachineSignedAuth decrypts the Reply-Key ciphertext, decodes the §6.1
// success payload (the EIP-3009 authorization fields + signature), reconstructs the
// settlement token's EIP-712 digest from the Extension's domain, and asserts the
// signature recovers to the machine over toEthSignedMessageHash(digest) — exactly
// what the milestone-2 Vault's isValidSignature accepts. It returns the decoded auth.
func assertMachineSignedAuth(t *testing.T, e *Extension, data []byte, replyPriv *ecdsa.PrivateKey, machineAddr common.Address) authz.TransferAuthorization {
	t.Helper()
	inner, err := teeutils.Decrypt(data, replyPriv)
	if err != nil {
		t.Fatalf("reply-key decrypt: %v", err)
	}
	auth, sig, err := authz.DecodeResult(inner)
	if err != nil {
		t.Fatalf("decode §6.1 success payload: %v", err)
	}
	// The assembled signature is normalized to v ∈ {27,28} for the token/Vault.
	if len(sig) != 65 || (sig[64] != 27 && sig[64] != 28) {
		t.Fatalf("signature shape wrong: len=%d v=%d", len(sig), sig[len(sig)-1])
	}
	dom := authz.EIP712Domain{
		Name:              e.usdt0Name,
		Version:           e.usdt0Version,
		ChainID:           e.chainID,
		VerifyingContract: e.usdt0Addr,
	}
	digest, err := dom.Digest(auth)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}
	got, err := authz.RecoverSigner(digest, sig)
	if err != nil {
		t.Fatalf("RecoverSigner: %v", err)
	}
	if got != machineAddr {
		t.Fatalf("recovered signer %s != machine %s", got.Hex(), machineAddr.Hex())
	}
	return auth
}

func decodeUint64(t *testing.T, data []byte) uint64 {
	t.Helper()
	uint64Ty, _ := abi.NewType("uint64", "", nil)
	vals, err := (abi.Arguments{{Type: uint64Ty}}).Unpack(data)
	if err != nil {
		t.Fatalf("decode uint64 result: %v", err)
	}
	return vals[0].(uint64)
}

func mustJSON(t *testing.T, m map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
