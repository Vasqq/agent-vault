package x402

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// TestEmitX402SettleVector drives the AGENT CLIENT end-to-end on a real enclave
// reply (local machine key mimicking POST /sign) and emits the payload it builds to
// test/vectors/x402_settle.json — consumed by the Foundry
// test/AgentVaultX402Settle.t.sol, which deploys the token + vault at the baked-in
// fixed addresses and settles it through the facilitator (money moves).
//
// The EIP-3009 `from` (the Vault) and the EIP-712 verifyingContract (the token) are
// both committed into the signature, so the Foundry side must place them at exactly
// these fixed addresses (via deployCodeTo).
func TestEmitX402SettleVector(t *testing.T) {
	replyPriv, replyPub := newReplyKey(t)
	_, sig, ct := buildEnclaveReply(t, replyPub)
	machine := crypto.PubkeyToAddress(machineKey(t).PublicKey)
	reqID, resHash, epoch := reqCtx()

	// The agent client: decrypt the reply, verify, build the X-PAYMENT payload.
	auth, gotSig, err := DecryptReply(ct, replyPriv)
	if err != nil {
		t.Fatalf("DecryptReply: %v", err)
	}
	p, err := VerifyAndBuild(auth, gotSig, testTerms(), machine, testDomain(), reqID, resHash, epoch)
	if err != nil {
		t.Fatalf("VerifyAndBuild: %v", err)
	}
	// Sanity: the built payload's signature matches the emitted one.
	if p.R != "0x"+common.Bytes2Hex(sig[0:32]) {
		t.Fatalf("payload r != emitted sig r")
	}

	dom := testDomain()
	vec := map[string]any{
		"_comment":          "Agent-built x402 settle payload (single). Emitted by go/pkg/x402 TestEmitX402SettleVector; consumed by test/AgentVaultX402Settle.t.sol.",
		"domainName":        dom.Name,
		"domainVersion":     dom.Version,
		"chainId":           dom.ChainID.Uint64(),
		"verifyingContract": dom.VerifyingContract.Hex(), // the settlement token (fixed addr)
		"vault":             p.From,                       // EIP-3009 from = the Vault (fixed addr)
		"machine":           machine.Hex(),                // pinned activeMachine (signer)
		"to":                p.To,                         // vendor payTo
		"value":             p.Value,
		"validAfter":        p.ValidAfter,
		"validBefore":       p.ValidBefore,
		"nonce":             p.Nonce,
		"v":                 p.V,
		"r":                 p.R,
		"s":                 p.S,
		"fundingAtomic":     "1000000", // seed the Vault with 1.00 USDT0
	}
	writeVector(t, "x402_settle.json", vec)
}

func writeVector(t *testing.T, name string, vec map[string]any) {
	t.Helper()
	out, err := json.MarshalIndent(vec, "", "  ")
	if err != nil {
		t.Fatalf("marshal vector: %v", err)
	}
	dir := filepath.Join("..", "..", "..", "test", "vectors")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir vectors: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
		t.Fatalf("write vector: %v", err)
	}
	t.Logf("wrote vector to %s", path)
}
