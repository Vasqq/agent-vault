package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"sign-extension/pkg/policy"
	"sign-extension/tools/pkg/fccutils"

	"github.com/ethereum/go-ethereum/accounts"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	csigning "github.com/flare-foundation/go-flare-common/pkg/signing"
)

func TestSendOrRevertReceipt_NilReceiptFailsClosed(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("nil receipt panicked: %v", recovered)
		}
	}()

	_, err := validateSendOrRevertReceipt("withdraw", (*types.Receipt)(nil), nil)
	if err == nil || !strings.Contains(err.Error(), "no transaction receipt") {
		t.Fatalf("nil receipt error = %v, want explicit receipt error", err)
	}
}

func TestWaitForSubmittedTransaction_RecordsBroadcastBeforeReceiptFailure(t *testing.T) {
	tx := types.NewTx(&types.LegacyTx{Nonce: 7, To: ptrAddress(common.HexToAddress("0x1111111111111111111111111111111111111111"))})
	recorded := false
	_, err := waitForSubmittedTransaction(tx, nil, func(got common.Hash) {
		if got != tx.Hash() {
			t.Fatalf("recorded hash = %s, want %s", got.Hex(), tx.Hash().Hex())
		}
		recorded = true
	}, func(got *types.Transaction) (*types.Receipt, error) {
		if !recorded {
			t.Fatal("receipt wait started before broadcast was recorded")
		}
		return nil, context.DeadlineExceeded
	})
	if !errors.Is(err, context.DeadlineExceeded) || !recorded {
		t.Fatalf("receipt=%v err=%v recorded=%t", nil, err, recorded)
	}
}

func ptrAddress(a common.Address) *common.Address { return &a }

// --- credential mint (ONB-05) -------------------------------------------

var (
	credentialPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	digestPattern     = regexp.MustCompile(`^0x[0-9a-f]{64}$`)
)

// TestCredentialMint_DigestMatches is the load-bearing credential test
// (mirrors go/tools/cmd/mint-credential's own TestMint_DigestMatches): it
// checks mintCredential()'s digest against the REAL enclave check,
// go/pkg/policy.CredentialMatches (ENC-09), not a private re-hash of the
// same logic.
func TestCredentialMint_DigestMatches(t *testing.T) {
	credential, digest, err := mintCredential()
	if err != nil {
		t.Fatalf("mintCredential: %v", err)
	}

	if !credentialPattern.MatchString(credential) {
		t.Fatalf("credential = %q, want 64 lowercase hex chars (32 bytes of entropy)", credential)
	}
	if !digestPattern.MatchString(digest) {
		t.Fatalf("digest = %q, want \"0x\" + 64 lowercase hex chars", digest)
	}

	raw, err := hex.DecodeString(strings.TrimPrefix(digest, "0x"))
	if err != nil {
		t.Fatalf("decode digest: %v", err)
	}
	var hash [32]byte
	copy(hash[:], raw)

	if !policy.CredentialMatches(credential, hash) {
		t.Fatalf("policy.CredentialMatches(%q, %x) = false, want true — "+
			"mintCredential()'s digest must validate against the real ENC-09 check", credential, hash)
	}
}

// TestCredentialMint_DistinctEachCall proves mintCredential draws fresh
// entropy every call rather than returning a fixture value.
func TestCredentialMint_DistinctEachCall(t *testing.T) {
	c1, d1, err := mintCredential()
	if err != nil {
		t.Fatalf("mintCredential: %v", err)
	}
	c2, d2, err := mintCredential()
	if err != nil {
		t.Fatalf("mintCredential: %v", err)
	}
	if c1 == c2 {
		t.Fatalf("two mintCredential() calls returned the same credential %q", c1)
	}
	if d1 == d2 {
		t.Fatalf("two mintCredential() calls returned the same digest %q", d1)
	}
}

func TestCredentialMintResult_DirectsSecretsToHiddenPromptFlow(t *testing.T) {
	out := (credentialMintResult{Credential: "credential-value", Digest: "0xdigest-value"}).String()
	for _, want := range []string{
		"Credential (shown exactly once — store it in your password manager): credential-value",
		"Policy digest (pass to 'agentvault policy set --credential-digest'): 0xdigest-value",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("credential mint output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "AGENTVAULT_CREDENTIAL") {
		t.Errorf("credential mint output still directs the Owner to an environment variable:\n%s", out)
	}
}

// TestCredentialMint_NoChainCall is ONB-05's "make no chain call" clause.
// mintCredential's own signature takes no context, RPC client, or URL — so
// there is no network handle to dial through; this test proves it still
// runs to completion with no chain/RPC env configured at all (mirrors
// mint-credential's own TestMint_NoChainCalls dynamic half; the static
// AST-import-scan half doesn't fit here, since owner.go legitimately
// imports go-ethereum/support elsewhere for fund and policy set — see
// the task report).
func TestCredentialMint_NoChainCall(t *testing.T) {
	for _, envVar := range []string{"AGENTVAULT_RPC_URL", "CHAIN_NODE_URL", "RPC_URL", "DEPLOYMENT_PRIVATE_KEY"} {
		t.Setenv(envVar, "")
	}

	credential, digest, err := mintCredential()
	if err != nil {
		t.Fatalf("mintCredential() with no chain env configured: %v", err)
	}
	if credential == "" || digest == "" {
		t.Fatalf("mintCredential() returned an empty credential or digest")
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "owner.go", nil, 0)
	if err != nil {
		t.Fatalf("parse owner.go: %v", err)
	}
	allowed := map[string]bool{
		"make": true, "rand.Read": true, "fmt.Errorf": true,
		"hex.EncodeToString": true, "sha256.Sum256": true,
	}
	var mint *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "mintCredential" {
			mint = fn
			break
		}
	}
	if mint == nil {
		t.Fatal("owner.go has no mintCredential function")
	}
	ast.Inspect(mint.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := ""
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			name = fun.Name
		case *ast.SelectorExpr:
			if pkg, ok := fun.X.(*ast.Ident); ok {
				name = pkg.Name + "." + fun.Sel.Name
			}
		case *ast.ArrayType: // []byte(credential) conversion
			return true
		}
		if !allowed[name] {
			t.Errorf("mintCredential contains non-pure call %q at %s", name, fset.Position(call.Pos()))
		}
		return true
	})
}

// TestCredentialMintResult_JSONShape proves the emitted JSON carries exactly
// the two documented keys, credential and digest — an Owner is expected to
// pipe --json output straight into jq.
func TestCredentialMintResult_JSONShape(t *testing.T) {
	credential, digest, err := mintCredential()
	if err != nil {
		t.Fatalf("mintCredential: %v", err)
	}
	out, err := json.Marshal(credentialMintResult{Credential: credential, Digest: digest})
	if err != nil {
		t.Fatalf("marshal credentialMintResult: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if len(m) != 2 {
		t.Fatalf("output has %d keys, want exactly 2: %s", len(m), out)
	}
	if _, ok := m["credential"]; !ok {
		t.Fatalf("output missing %q key: %s", "credential", out)
	}
	if _, ok := m["digest"]; !ok {
		t.Fatalf("output missing %q key: %s", "digest", out)
	}
}

// --- fund (ONB-03) --------------------------------------------------------

// fakeFunder is a funder test double — no chain, no bind.BoundContract —
// mirroring go/tools/pkg/agentpay's fakeReader / go/tools/cmd/agentvault-
// gateway's fakeRelayer test-double pattern. Each step's error is injected
// independently (mintErr/approveErr/depositErr), not a single shared err,
// so a test can fail exactly one step and prove runFund halts there
// without silently continuing to the next call (see
// TestFund_PropagatesError).
type fakeFunder struct {
	balance *big.Int
	calls   []string

	mintAmt, approveAmt, depositAmt *big.Int

	mintErr, approveErr, depositErr error
}

func (f *fakeFunder) Mint(ctx context.Context, amount *big.Int) error {
	f.calls = append(f.calls, "mint")
	f.mintAmt = amount
	return f.mintErr
}

func (f *fakeFunder) Approve(ctx context.Context, amount *big.Int) error {
	f.calls = append(f.calls, "approve")
	f.approveAmt = amount
	return f.approveErr
}

func (f *fakeFunder) Deposit(ctx context.Context, amount *big.Int) error {
	f.calls = append(f.calls, "deposit")
	f.depositAmt = amount
	if f.depositErr == nil {
		f.balance = new(big.Int).Add(f.balance, amount)
	}
	return f.depositErr
}

func (f *fakeFunder) VaultBalance(ctx context.Context) (*big.Int, error) {
	return f.balance, nil
}

// TestFund_DepositsAndBalanceReflects is plan Task 1 Step 1 (ONB-03): with
// an injected funder, runFund(amount) calls mint -> approve -> deposit in
// order, and the reported post-balance equals pre + amount. No dashboard or
// HTTP dependency: fakeFunder never stands up an httptest.Server.
func TestFund_DepositsAndBalanceReflects(t *testing.T) {
	f := &fakeFunder{balance: big.NewInt(500_000)}
	amount := big.NewInt(1_000_000)

	pre, post, err := runFund(context.Background(), f, amount)
	if err != nil {
		t.Fatalf("runFund: %v", err)
	}
	if pre.Cmp(big.NewInt(500_000)) != 0 {
		t.Fatalf("pre = %s, want 500000", pre)
	}
	want := new(big.Int).Add(big.NewInt(500_000), amount)
	if post.Cmp(want) != 0 {
		t.Fatalf("post = %s, want %s (pre + amount)", post, want)
	}

	wantCalls := []string{"mint", "approve", "deposit"}
	if !reflect.DeepEqual(f.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v (mint -> approve -> deposit)", f.calls, wantCalls)
	}
	if f.mintAmt.Cmp(amount) != 0 || f.approveAmt.Cmp(amount) != 0 || f.depositAmt.Cmp(amount) != 0 {
		t.Fatalf("mint/approve/deposit amounts = %s/%s/%s, want %s each", f.mintAmt, f.approveAmt, f.depositAmt, amount)
	}
}

// TestFund_PropagatesError proves a failing chain step surfaces as an error
// rather than a silent success or a fabricated balance — and that runFund
// actually HALTS at the failing step rather than continuing on to later
// calls. Covers each of the three send steps (mint/approve/deposit)
// independently: an earlier version of this test used a single fakeFunder
// whose every method failed uniformly, which cannot distinguish "runFund
// stops after the first failure" from "runFund would have kept going
// anyway" — it only ever exercised the mint-fails branch in practice.
func TestFund_PropagatesError(t *testing.T) {
	cases := []struct {
		name      string
		injectErr func(f *fakeFunder)
		wantCalls []string // calls actually made before runFund halts
	}{
		{
			name:      "mint fails",
			injectErr: func(f *fakeFunder) { f.mintErr = errors.New("boom: mint reverted") },
			wantCalls: []string{"mint"},
		},
		{
			name:      "approve fails",
			injectErr: func(f *fakeFunder) { f.approveErr = errors.New("boom: approve reverted") },
			wantCalls: []string{"mint", "approve"},
		},
		{
			name:      "deposit fails",
			injectErr: func(f *fakeFunder) { f.depositErr = errors.New("boom: deposit reverted") },
			wantCalls: []string{"mint", "approve", "deposit"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFunder{balance: big.NewInt(500_000)}
			tc.injectErr(f)

			_, _, err := runFund(context.Background(), f, big.NewInt(1_000_000))
			if err == nil {
				t.Fatalf("runFund with %s: got nil error, want one reporting the failure", tc.name)
			}
			if !reflect.DeepEqual(f.calls, tc.wantCalls) {
				t.Fatalf("runFund with %s: calls = %v, want %v (must halt exactly at the failing step, not continue)", tc.name, f.calls, tc.wantCalls)
			}
		})
	}
}

// --- policy set (ONB-04) ---------------------------------------------------

// fakePolicySetter is a policySetter test double, mirroring agentvault-
// gateway's fakeRelayer: no chain, no bind.BoundContract. It records the
// exact blob it was asked to submit so the test can decrypt and inspect it.
type fakePolicySetter struct {
	epoch         uint64
	instrID       common.Hash
	reverted      bool
	err           error
	activeMachine common.Address
	activeErr     error

	// consistencyErr is returned by CheckPolicyConsistency — nil (the zero
	// value) mirrors fccutils.CheckFTDCProxyPolicyConsistency's own contract
	// for both "in sync" and "lookup uncertain" (only a CONFIRMED mismatch
	// returns non-nil), so existing tests need no changes to keep passing.
	consistencyErr   error
	consistencyCalls int

	calls   int
	gotBlob []byte
}

func (f *fakePolicySetter) PolicyEpoch(ctx context.Context) (uint64, error) {
	return f.epoch, nil
}

func (f *fakePolicySetter) ActiveMachine(context.Context) (common.Address, error) {
	return f.activeMachine, f.activeErr
}

func (f *fakePolicySetter) SetPolicy(ctx context.Context, blob []byte) (common.Hash, bool, error) {
	f.calls++
	f.gotBlob = append([]byte(nil), blob...)
	return f.instrID, f.reverted, f.err
}

func (f *fakePolicySetter) CheckPolicyConsistency(ctx context.Context, proxyURL string) error {
	f.consistencyCalls++
	return f.consistencyErr
}

// policyFixture is a throwaway ECIES keypair standing in for the Enclave's
// machine identity (MachineData.PublicKey) — mirrors go/tools/pkg/agentpay's
// payFixture. Real ECIES encrypt/decrypt runs against it, not a canned
// fixture.
type policyFixture struct {
	priv *ecdsa.PrivateKey
}

func newPolicyFixture(t *testing.T) *policyFixture {
	t.Helper()
	priv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate enclave key: %v", err)
	}
	return &policyFixture{priv: priv}
}

// proxyServer serves GET /info (a SignedTeeInfoResponse carrying f.priv's
// public key as MachineData.PublicKey — the key runPolicySet must encrypt
// to, mirroring x402-demo/agentpay's SDK-08 finding: MachineData.PublicKey,
// never TeeInfo.PublicKey) and GET /action/result/<id> (always answering
// immediately, so tests don't pay fccutils.ActionResult's 2s retry
// backoff — mirrors agentvault-gateway's stubProxy).
func (f *policyFixture) proxyServer(t *testing.T, actionStatus uint8, actionLog string) *httptest.Server {
	t.Helper()
	machinePK := teetypes.PubKeyToStruct(&f.priv.PublicKey)
	info := teetypes.SignedTeeInfoResponse{
		TeeInfoResponse: teetypes.TeeInfoResponse{
			MachineData: teetypes.MachineData{PublicKey: machinePK},
		},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/info":
			_ = json.NewEncoder(w).Encode(info)
		case strings.HasPrefix(r.URL.Path, "/action/result/"):
			instructionID := common.HexToHash(strings.TrimPrefix(r.URL.Path, "/action/result/"))
			result := teetypes.ActionResult{ID: instructionID, SubmissionTag: teetypes.End, Status: actionStatus, Log: actionLog}
			payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, 114, common.BytesToHash(result.Hash())).Hash()
			if err != nil {
				t.Errorf("payload hash: %v", err)
				w.WriteHeader(500)
				return
			}
			signature, err := crypto.Sign(accounts.TextHash(payloadHash[:]), f.priv)
			if err != nil {
				t.Errorf("sign: %v", err)
				w.WriteHeader(500)
				return
			}
			_ = json.NewEncoder(w).Encode(teetypes.ActionResponse{Result: result, Signature: signature})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func testPolicyRules(vendor common.Address) policyRules {
	var digest [32]byte
	copy(digest[:], []byte("test-credential-digest-32-bytes"))
	return policyRules{
		CredentialHash:   digest,
		MaxPerPaymentUSD: "0.15",
		BudgetUSD:        "0.40",
		WindowSeconds:    3600,
		RateMaxPayments:  4,
		Vendors:          []common.Address{vendor},
	}
}

// TestPolicySet_ComposesClosedSchema is plan Task 1 Step 3 (ONB-04): given
// the four rule values, runPolicySet composes a Policy JSON that validates
// against the §2 closed schema (all four rules present, metadata machine-
// populated) and submits it via a setPolicy-shaped call that advances the
// epoch — asserted not just on the return value but on the ACTUAL submitted
// ciphertext, decrypted with the fixture's enclave key and re-parsed with
// go/pkg/policy.Parse, so a bug that returns the right epoch while
// submitting the wrong blob would still be caught.
func TestPolicySet_ComposesClosedSchema(t *testing.T) {
	f := newPolicyFixture(t)
	proxy := f.proxyServer(t, 1, "")
	defer proxy.Close()

	ps := &fakePolicySetter{epoch: 6, instrID: common.HexToHash("0xaaaa"), activeMachine: crypto.PubkeyToAddress(f.priv.PublicKey)}

	ownerPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate owner key: %v", err)
	}
	owner := crypto.PubkeyToAddress(ownerPrv.PublicKey)
	vault := common.HexToAddress("0x00000000000000000000000000000000000dEE")
	vendor := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	newEpoch, err := runPolicySet(context.Background(), ps, proxy.URL, owner, vault, 114, ownerPrv, testPolicyRules(vendor))
	if err != nil {
		t.Fatalf("runPolicySet: %v", err)
	}
	if newEpoch != 7 {
		t.Fatalf("newEpoch = %d, want 7 (current epoch 6 + 1)", newEpoch)
	}
	if ps.calls != 1 {
		t.Fatalf("SetPolicy called %d times, want 1", ps.calls)
	}

	plain, err := teeutils.Decrypt(ps.gotBlob, f.priv)
	if err != nil {
		t.Fatalf("decrypt the ACTUAL submitted blob: %v", err)
	}
	p, err := policy.Parse(plain)
	if err != nil {
		t.Fatalf("submitted policy fails the §2 closed schema: %v", err)
	}
	if p.PolicyEpoch != 7 {
		t.Fatalf("submitted policyEpoch = %d, want 7 (current+1)", p.PolicyEpoch)
	}
	if p.OwnerAddress != owner {
		t.Fatalf("submitted ownerAddress = %s, want %s", p.OwnerAddress, owner)
	}
	if p.VaultAddress != vault {
		t.Fatalf("submitted vaultAddress = %s, want %s", p.VaultAddress, vault)
	}
	if p.ChainID != 114 {
		t.Fatalf("submitted chainId = %d, want 114", p.ChainID)
	}
	if len(p.VendorAllowlist) != 1 || p.VendorAllowlist[0] != vendor {
		t.Fatalf("submitted vendorAllowlist = %v, want [%s]", p.VendorAllowlist, vendor)
	}
	wantMax, _ := policy.ParseUSDAmount("0.15")
	if p.MaxPerPayment.Cmp(wantMax) != 0 {
		t.Fatalf("submitted maxPerPayment = %s, want %s", p.MaxPerPayment, wantMax)
	}
	wantBudget, _ := policy.ParseUSDAmount("0.40")
	if p.BudgetAmount.Cmp(wantBudget) != 0 {
		t.Fatalf("submitted budgetWindow.amount = %s, want %s", p.BudgetAmount, wantBudget)
	}
	if p.BudgetSeconds != 3600 || p.RateSeconds != 3600 {
		t.Fatalf("submitted windows = budget:%d rate:%d, want 3600/3600", p.BudgetSeconds, p.RateSeconds)
	}
	if p.RateMaxPayments != 4 {
		t.Fatalf("submitted rateLimit.maxPayments = %d, want 4", p.RateMaxPayments)
	}
	if len(p.OwnerMonitoringPubKey) != 65 || p.OwnerMonitoringPubKey[0] != 0x04 {
		t.Fatalf("submitted ownerMonitoringPubKey is not an uncompressed secp256k1 key: %x", p.OwnerMonitoringPubKey)
	}
}

// TestPolicySet_EnclaveRejects covers ONB-04's other named clause —
// "confirm the enclave accepted it" — from its negative side: when the
// polled ActionResult reports Status != 1, runPolicySet must surface that
// as an error, not a silent success.
func TestPolicySet_EnclaveRejects(t *testing.T) {
	f := newPolicyFixture(t)
	proxy := f.proxyServer(t, 0, "policy JSON rejected")
	defer proxy.Close()

	ps := &fakePolicySetter{epoch: 1, instrID: common.HexToHash("0xbbbb"), activeMachine: crypto.PubkeyToAddress(f.priv.PublicKey)}
	ownerPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate owner key: %v", err)
	}
	vendor := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	_, err = runPolicySet(context.Background(), ps, proxy.URL,
		crypto.PubkeyToAddress(ownerPrv.PublicKey), common.HexToAddress("0x00000000000000000000000000000000000dEE"),
		114, ownerPrv, testPolicyRules(vendor))
	if err == nil {
		t.Fatal("runPolicySet with enclave ActionResult.Status=0: got nil error, want one reporting rejection")
	}
	if !strings.Contains(err.Error(), "verified status 0") || strings.Contains(err.Error(), "policy JSON rejected") {
		t.Fatalf("rejection trusted unsigned Log or lacked verified status: %v", err)
	}
}

func TestPolicySet_VerifiesEnvelopeBeforeAcceptance(t *testing.T) {
	f := newPolicyFixture(t)
	proxy := f.proxyServer(t, 1, "unsigned success")
	defer proxy.Close()
	ps := &fakePolicySetter{epoch: 4, instrID: common.HexToHash("0x1234"), activeMachine: crypto.PubkeyToAddress(f.priv.PublicKey)}
	ownerKey, _ := crypto.GenerateKey()
	got, err := runPolicySet(context.Background(), ps, proxy.URL, crypto.PubkeyToAddress(ownerKey.PublicKey), common.HexToAddress("0xdee"), 114, ownerKey, testPolicyRules(common.HexToAddress("0xbee")))
	if err != nil || got != 5 {
		t.Fatalf("epoch=%d err=%v", got, err)
	}
}

func TestPolicySet_RejectsWrongCurrentMachine(t *testing.T) {
	f := newPolicyFixture(t)
	proxy := f.proxyServer(t, 1, "")
	defer proxy.Close()
	ps := &fakePolicySetter{epoch: 4, instrID: common.HexToHash("0x1234"), activeMachine: common.HexToAddress("0x9999")}
	ownerKey, _ := crypto.GenerateKey()
	_, err := runPolicySet(context.Background(), ps, proxy.URL, crypto.PubkeyToAddress(ownerKey.PublicKey), common.HexToAddress("0xdee"), 114, ownerKey, testPolicyRules(common.HexToAddress("0xbee")))
	if err == nil || !strings.Contains(err.Error(), "current active machine") {
		t.Fatalf("err=%v", err)
	}
}

func TestPolicySet_RejectsUnsignedResponse(t *testing.T) {
	f := newPolicyFixture(t)
	machinePK := teetypes.PubKeyToStruct(&f.priv.PublicKey)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/info" {
			_ = json.NewEncoder(w).Encode(teetypes.SignedTeeInfoResponse{TeeInfoResponse: teetypes.TeeInfoResponse{MachineData: teetypes.MachineData{PublicKey: machinePK}}})
			return
		}
		_ = json.NewEncoder(w).Encode(teetypes.ActionResponse{Result: teetypes.ActionResult{ID: common.HexToHash("0x1234"), Status: 1}})
	}))
	defer proxy.Close()
	ps := &fakePolicySetter{epoch: 4, instrID: common.HexToHash("0x1234"), activeMachine: crypto.PubkeyToAddress(f.priv.PublicKey)}
	ownerKey, _ := crypto.GenerateKey()
	_, err := runPolicySet(context.Background(), ps, proxy.URL, crypto.PubkeyToAddress(ownerKey.PublicKey), common.HexToAddress("0xdee"), 114, ownerKey, testPolicyRules(common.HexToAddress("0xbee")))
	if err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("err=%v", err)
	}
}

// TestPolicySet_RevertedSkipsPoll mirrors agentvault-gateway's
// TestRelay_PausedReverts: a reverted setPolicy send (e.g. a paused Vault)
// emits no TeeInstructionsSent event, so runPolicySet must report the
// failure without ever polling /action/result for an instruction that does
// not exist.
func TestPolicySet_RevertedSkipsPoll(t *testing.T) {
	f := newPolicyFixture(t)
	actionCalled := false
	machinePK := teetypes.PubKeyToStruct(&f.priv.PublicKey)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/action/result/") {
			actionCalled = true
		}
		if r.URL.Path == "/info" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(teetypes.SignedTeeInfoResponse{
				TeeInfoResponse: teetypes.TeeInfoResponse{MachineData: teetypes.MachineData{PublicKey: machinePK}},
			})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer proxy.Close()

	ps := &fakePolicySetter{epoch: 1, reverted: true}
	ownerPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate owner key: %v", err)
	}
	vendor := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	_, err = runPolicySet(context.Background(), ps, proxy.URL,
		crypto.PubkeyToAddress(ownerPrv.PublicKey), common.HexToAddress("0x00000000000000000000000000000000000dEE"),
		114, ownerPrv, testPolicyRules(vendor))
	if err == nil {
		t.Fatal("runPolicySet with a reverted send: got nil error")
	}
	if actionCalled {
		t.Fatal("runPolicySet polled /action/result after a revert — there is no instruction to poll for")
	}
}

// TestPolicySet_FailsFastOnPolicyOutOfSync is the fix for the recurring FCC
// "action result 404" during a Coston2 signing-policy rollover: runPolicySet
// must pre-flight the same fccutils.CheckFTDCProxyPolicyConsistency check
// the registration path already uses (fccutils/registration.go:139) and
// fail BEFORE spending gas on SetPolicy — not discover the mismatch only
// after a wasted on-chain tx and a 30s ActionResult poll that ends in 404.
func TestPolicySet_FailsFastOnPolicyOutOfSync(t *testing.T) {
	f := newPolicyFixture(t)
	actionCalled := false
	machinePK := teetypes.PubKeyToStruct(&f.priv.PublicKey)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/action/result/") {
			actionCalled = true
		}
		if r.URL.Path == "/info" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(teetypes.SignedTeeInfoResponse{
				TeeInfoResponse: teetypes.TeeInfoResponse{MachineData: teetypes.MachineData{PublicKey: machinePK}},
			})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer proxy.Close()

	ps := &fakePolicySetter{epoch: 6, instrID: common.HexToHash("0xaaaa"), consistencyErr: fccutils.ErrPolicyOutOfSync}
	ownerPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate owner key: %v", err)
	}
	owner := crypto.PubkeyToAddress(ownerPrv.PublicKey)
	vault := common.HexToAddress("0x00000000000000000000000000000000000dEE")
	vendor := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	_, err = runPolicySet(context.Background(), ps, proxy.URL, owner, vault, 114, ownerPrv, testPolicyRules(vendor))
	if err == nil {
		t.Fatal("runPolicySet with an out-of-sync FTDC proxy: got nil error, want a fail-fast rejection")
	}
	if !errors.Is(err, fccutils.ErrPolicyOutOfSync) {
		t.Fatalf("runPolicySet error = %v, want it to wrap fccutils.ErrPolicyOutOfSync", err)
	}
	if ps.consistencyCalls != 1 {
		t.Fatalf("CheckPolicyConsistency called %d times, want exactly 1", ps.consistencyCalls)
	}
	if ps.calls != 0 {
		t.Fatalf("SetPolicy called %d times, want 0 (no gas spent submitting into a confirmed rollover)", ps.calls)
	}
	if actionCalled {
		t.Fatal("runPolicySet polled /action/result after an out-of-sync pre-flight rejection — there is no instruction to poll for")
	}
}

// TestPolicySet_ProceedsWhenPolicyConsistencyOK proves the pre-flight is not
// a blanket block: when CheckPolicyConsistency reports nil (the same value
// fccutils.CheckFTDCProxyPolicyConsistency returns for both a confirmed
// in-sync state AND an uncertain lookup — RPC down, proxy not up yet), the
// policy update proceeds exactly as before this fix.
func TestPolicySet_ProceedsWhenPolicyConsistencyOK(t *testing.T) {
	f := newPolicyFixture(t)
	proxy := f.proxyServer(t, 1, "")
	defer proxy.Close()

	ps := &fakePolicySetter{epoch: 6, instrID: common.HexToHash("0xaaaa"), activeMachine: crypto.PubkeyToAddress(f.priv.PublicKey)}
	ownerPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate owner key: %v", err)
	}
	owner := crypto.PubkeyToAddress(ownerPrv.PublicKey)
	vault := common.HexToAddress("0x00000000000000000000000000000000000dEE")
	vendor := common.HexToAddress("0x00000000000000000000000000000000000bEE")

	newEpoch, err := runPolicySet(context.Background(), ps, proxy.URL, owner, vault, 114, ownerPrv, testPolicyRules(vendor))
	if err != nil {
		t.Fatalf("runPolicySet with an in-sync/uncertain consistency check: %v", err)
	}
	if newEpoch != 7 {
		t.Fatalf("newEpoch = %d, want 7", newEpoch)
	}
	if ps.consistencyCalls != 1 {
		t.Fatalf("CheckPolicyConsistency called %d times, want exactly 1 (the pre-flight must still run on the happy path)", ps.consistencyCalls)
	}
	if ps.calls != 1 {
		t.Fatalf("SetPolicy called %d times, want 1", ps.calls)
	}
}

// TestPolicySet_RejectsInvalidRulesLocally proves the pre-flight
// go/pkg/policy.Parse gate inside runPolicySet rejects invalid rule values
// LOCALLY — before ever calling policySetter.SetPolicy, the gas-spending
// on-chain write — so a malformed policy never costs the Owner gas or
// reaches the enclave. The load-bearing assertion is SetPolicy called 0
// times; PolicyEpoch (a free on-chain READ, needed to compute epoch+1
// before the JSON can even be composed) is allowed to have been called —
// this test only guards against spending gas on garbage, not against
// reading state.
func TestPolicySet_RejectsInvalidRulesLocally(t *testing.T) {
	f := newPolicyFixture(t)
	proxy := f.proxyServer(t, 1, "")
	defer proxy.Close()

	ownerPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate owner key: %v", err)
	}
	owner := crypto.PubkeyToAddress(ownerPrv.PublicKey)
	vault := common.HexToAddress("0x00000000000000000000000000000000000dEE")
	vendor := common.HexToAddress("0x1234567890123456789012345678901234567890")

	cases := []struct {
		name   string
		mutate func(r *policyRules)
	}{
		{
			name:   "malformed maxPerPayment",
			mutate: func(r *policyRules) { r.MaxPerPaymentUSD = "not-a-number" },
		},
		{
			name:   "empty vendor allowlist",
			mutate: func(r *policyRules) { r.Vendors = nil },
		},
		{
			name:   "bad duration (window seconds out of range)",
			mutate: func(r *policyRules) { r.WindowSeconds = 0 },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ps := &fakePolicySetter{epoch: 6, instrID: common.HexToHash("0xaaaa")}
			rules := testPolicyRules(vendor)
			tc.mutate(&rules)

			_, err := runPolicySet(context.Background(), ps, proxy.URL, owner, vault, 114, ownerPrv, rules)
			if err == nil {
				t.Fatalf("runPolicySet with %s: got nil error, want the §2 schema to reject it locally", tc.name)
			}
			if ps.calls != 0 {
				t.Fatalf("runPolicySet with %s: SetPolicy called %d times, want 0 (no gas spent submitting an invalid policy)", tc.name, ps.calls)
			}
		})
	}
}

// --- CLI-boundary validation (runPolicySetCmd's --vendor/--credential-digest checks) ---

// TestValidateVendorAddress covers the format check runPolicySetCmd applies
// to every --vendor value before it is ever converted to a common.Address.
// The "too short (38 hex chars)" case is the EXACT string this project
// found during manual smoke testing of Task 1: it is a valid Go
// common.Address LITERAL elsewhere in this file (common.HexToAddress
// silently left-pads it to a full, different 20-byte address), which is
// precisely why this check cannot be "does common.HexToAddress error" —
// it never does — and must instead be a strict shape check performed
// BEFORE any conversion.
func TestValidateVendorAddress(t *testing.T) {
	cases := []struct {
		name    string
		addr    string
		wantErr bool
	}{
		{"valid 40-hex address", "0x1234567890123456789012345678901234567890", false},
		{"too short (38 hex chars) — the exact shape common.HexToAddress silently left-pads into a different address", "0x00000000000000000000000000000000000bEE", true},
		{"too short (39 hex chars)", "0x" + strings.Repeat("1", 39), true},
		{"too long (41 hex chars)", "0x" + strings.Repeat("1", 41), true},
		{"not hex at all", "notanaddress", true},
		{"missing 0x prefix", strings.Repeat("1", 40), true},
		{"empty string", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateVendorAddress(tc.addr)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateVendorAddress(%q) error = %v, wantErr %v", tc.addr, err, tc.wantErr)
			}
		})
	}
}

// TestValidateCredentialDigest covers the format check runPolicySetCmd
// applies to --credential-digest before decoding it into the [32]byte
// CredentialHash that goes into the policy.
func TestValidateCredentialDigest(t *testing.T) {
	cases := []struct {
		name    string
		digest  string
		wantErr bool
	}{
		{"valid digest", "0x" + strings.Repeat("ab", 32), false},
		{"too short", "0xabc", true},
		{"missing 0x prefix", strings.Repeat("ab", 32), true},
		{"not hex", "0x" + strings.Repeat("zz", 32), true},
		{"empty string", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCredentialDigest(tc.digest)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateCredentialDigest(%q) error = %v, wantErr %v", tc.digest, err, tc.wantErr)
			}
		})
	}
}

// TestOwnerMonitorKey_Deterministic proves the derived owner-monitoring key
// is stable across calls for the same Owner key (needed so a later decrypt
// of an owner-only refusal detail can reproduce the same key without new
// persisted storage — see the task report's assumption note) and distinct
// across different Owners.
func TestOwnerMonitorKey_Deterministic(t *testing.T) {
	ownerPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate owner key: %v", err)
	}
	_, pub1, err := ownerMonitorKey(ownerPrv)
	if err != nil {
		t.Fatalf("ownerMonitorKey: %v", err)
	}
	_, pub2, err := ownerMonitorKey(ownerPrv)
	if err != nil {
		t.Fatalf("ownerMonitorKey: %v", err)
	}
	if !reflect.DeepEqual(pub1, pub2) {
		t.Fatalf("ownerMonitorKey(sameOwner) produced two different keys")
	}

	otherPrv, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("generate other owner key: %v", err)
	}
	_, pub3, err := ownerMonitorKey(otherPrv)
	if err != nil {
		t.Fatalf("ownerMonitorKey: %v", err)
	}
	if reflect.DeepEqual(pub1, pub3) {
		t.Fatalf("ownerMonitorKey produced the same key for two different Owners")
	}
}
