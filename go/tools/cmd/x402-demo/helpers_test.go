package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sign-extension/pkg/x402"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	csigning "github.com/flare-foundation/go-flare-common/pkg/signing"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
)

// TestRecoverEnvelopeSignerMatchesMachineRecipe proves recoverEnvelopeSigner (the
// §12-beat-5 native-FCC-result verification) reconstructs exactly the digest the
// machine key signs — Payload{TEE_ACTION_RESULT, chainID, ActionResult.Hash()} under
// EIP-191 — so the Owner can independently confirm a decline is machine-attested, and
// that ANY tamper of the result breaks the recovery.
func TestRecoverEnvelopeSignerMatchesMachineRecipe(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	machine := crypto.PubkeyToAddress(key.PublicKey)
	const chainID = uint64(114)

	ar := teetypes.ActionResult{
		ID:     crypto.Keccak256Hash([]byte("instruction-1")),
		Status: 0, // a decline
		Data:   []byte("owner-only ENC-18 ciphertext"),
	}

	// Sign the SAME digest recoverEnvelopeSigner reconstructs (node.Sign recipe).
	arHash := (&ar).Hash()
	payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, chainID, common.BytesToHash(arHash)).Hash()
	if err != nil {
		t.Fatalf("payload hash: %v", err)
	}
	sig, err := crypto.Sign(accounts.TextHash(payloadHash[:]), key)
	if err != nil {
		t.Fatalf("sign envelope: %v", err)
	}

	resp := &teetypes.ActionResponse{Result: ar, Signature: sig}
	got, err := recoverEnvelopeSigner(resp, chainID)
	if err != nil {
		t.Fatalf("recoverEnvelopeSigner: %v", err)
	}
	if got != machine {
		t.Errorf("recovered %s, want pinned machine %s", got.Hex(), machine.Hex())
	}

	// Tamper the result (flip status to an "allow") without re-signing: recovery must
	// no longer land on the machine — the envelope binds the whole result.
	resp.Result.Status = 1
	if bad, _ := recoverEnvelopeSigner(resp, chainID); bad == machine {
		t.Errorf("tampered result still recovered to the machine — the FCC envelope binding is broken")
	}
}

// TestEncodeServerXPaymentCarriesToken proves the server-compatible X-PAYMENT carries
// the explicit `token` field the reference server expects, alongside the standard
// EIP-3009 authorization, byte-faithfully.
func TestEncodeServerXPaymentCarriesToken(t *testing.T) {
	p := x402.PaymentPayload{
		From:  "0x1111111111111111111111111111111111111111",
		To:    "0x2222222222222222222222222222222222222222",
		Value: "100000", ValidAfter: "0", ValidBefore: "1893456000",
		Nonce: "0xabc0000000000000000000000000000000000000000000000000000000000def",
		V:     27, R: "0x" + strings.Repeat("11", 32), S: "0x" + strings.Repeat("22", 32),
	}
	token := common.HexToAddress("0x9b9B04c0743F83DAedf48A537b62f6D6E8777Be8")
	hdr, err := encodeServerXPayment(p, token)
	if err != nil {
		t.Fatalf("encodeServerXPayment: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(hdr)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	var sp serverPayload
	if err := json.Unmarshal(raw, &sp); err != nil {
		t.Fatalf("unmarshal serverPayload: %v", err)
	}
	if sp.Token != token.Hex() {
		t.Errorf("token = %q, want %q", sp.Token, token.Hex())
	}
	if sp.Value != "100000" || sp.From != p.From || sp.To != p.To || sp.Nonce != p.Nonce {
		t.Errorf("server payload dropped/mangled a field: %+v", sp)
	}
}

func TestExtractMessage(t *testing.T) {
	body := []byte(`{"message":"Premium data accessed successfully!","data":{"flarePrice":0.0234,"secret":"x"}}`)
	if got := extractMessage(body); got != "Premium data accessed successfully!" {
		t.Errorf("extractMessage = %q, want the server message", got)
	}
	if got := extractMessage([]byte("<html>not json</html>")); got != "" {
		t.Errorf("extractMessage on non-JSON = %q, want empty", got)
	}
}

func TestParseSettleTx(t *testing.T) {
	jb, _ := json.Marshal(map[string]any{"paymentId": "0x1", "transactionHash": "0xdeadbeef", "settled": true})
	h := http.Header{}
	h.Set("X-Payment-Response", base64.StdEncoding.EncodeToString(jb))
	if got := parseSettleTx(h); got != "0xdeadbeef" {
		t.Errorf("parseSettleTx = %q, want 0xdeadbeef", got)
	}
	if got := parseSettleTx(http.Header{}); !strings.Contains(got, "no X-Payment-Response") {
		t.Errorf("parseSettleTx(empty) = %q, want a 'no header' marker", got)
	}
}

// TestServerDataSnippetShowsRealSecret: the Agent-view snippet must carry the server's
// real message AND its (fake demo) secret un-redacted — proving the agent received the
// paid resource. A very long secret is trimmed with an ellipsis.
func TestServerDataSnippetShowsRealSecret(t *testing.T) {
	body := []byte(`{"message":"Premium data accessed successfully!","data":{"flarePrice":0.0234,"secret":"This is premium content only available after payment"}}`)
	snippet, msg := serverDataSnippet(body)
	if msg != "Premium data accessed successfully!" {
		t.Errorf("message = %q, want the server message", msg)
	}
	if !strings.Contains(snippet, "This is premium content only available after payment") {
		t.Errorf("snippet should carry the real secret un-redacted; got %q", snippet)
	}
	if strings.Contains(snippet, "[redacted]") {
		t.Errorf("snippet must NOT redact the secret; got %q", snippet)
	}

	// No data came back → empty message (the driver treats this as a failure).
	if _, m := serverDataSnippet([]byte("<html>nope</html>")); m != "" {
		t.Errorf("serverDataSnippet on non-JSON should report an empty message, got %q", m)
	}

	// A very long secret is trimmed with an ellipsis (keeps the view from wrapping).
	long := strings.Repeat("A", 300)
	sn, _ := serverDataSnippet([]byte(`{"message":"m","data":{"secret":"` + long + `"}}`))
	if strings.Contains(sn, long) {
		t.Errorf("serverDataSnippet did not trim a very long secret")
	}
	if !strings.Contains(sn, "…") {
		t.Errorf("trimmed secret should end with an ellipsis; got %q", sn)
	}
}

// TestDemoMonitorKeyDeterministic: the owner-monitoring keypair must be reproducible
// from a seed so the ONE-TIME policy setup and a LATER (skip-policy) branded run derive
// the SAME key — letting the run decrypt the owner-only refusal detail without setting
// a fresh policy. Different seeds must yield different keys.
func TestDemoMonitorKeyDeterministic(t *testing.T) {
	_, pubA := demoMonitorKey("agentvault-demo-owner-monitor-v1")
	_, pubB := demoMonitorKey("agentvault-demo-owner-monitor-v1")
	if !bytes.Equal(pubA, pubB) {
		t.Errorf("same seed produced different owner-monitor pubkeys — setup/run could not share the key")
	}
	_, pubC := demoMonitorKey("a-different-seed")
	if bytes.Equal(pubA, pubC) {
		t.Errorf("different seeds produced the same owner-monitor pubkey")
	}
	privA, _ := demoMonitorKey("agentvault-demo-owner-monitor-v1")
	if privA == nil {
		t.Fatalf("demoMonitorKey returned a nil private key")
	}
}
