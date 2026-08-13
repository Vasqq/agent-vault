// Command mint-credential is a standalone Owner CLI: it generates a fresh
// bearer Credential (the secret the Owner sets as AGENTVAULT_CREDENTIAL and
// feeds to the MCP server) and that Credential's policy digest — the value
// the Owner puts into the policy's credentialHash field via the separate,
// one-time scripts/x402-policy-setup.sh step.
//
// It makes NO network/RPC/chain call and issues NO SET_POLICY — it only
// mints the secret + digest, offline. Unlike agentvault-mcp (whose stdout is
// an MCP JSON-RPC wire protocol that nothing but the SDK may write to), this
// is a normal one-shot CLI: stdout is its intended output, a single line of
// JSON meant to be piped (e.g. to jq).
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
)

// mintOutput is the JSON object printed to stdout: exactly {credential, digest}.
type mintOutput struct {
	Credential string `json:"credential"`
	Digest     string `json:"digest"`
}

// mint generates a fresh credential (64 lowercase hex chars, encoding 32
// bytes of crypto/rand entropy) and its policy digest,
// "0x"+hex(sha256([]byte(credential))). The digest hashes the credential
// STRING's UTF-8 bytes — not the raw 32 entropy bytes — because that is
// exactly how the credential crosses into the enclave: agentpay's
// buildRequestJSON marshals it as a JSON string value
// (go/tools/pkg/agentpay/agentpay.go), and the enclave's own check,
// go/pkg/policy.CredentialMatches (ENC-09), hashes that string's bytes. A
// digest computed over the decoded entropy bytes instead would never match.
//
// Pure and offline: crypto/rand + sha256 only — no network, no RPC, no chain
// submission. That is deliberate, not incidental: it guards the epoch-drift
// trap where re-running policy setup desyncs the enclave's in-memory
// policyEpoch from the on-chain one, so this helper must never itself issue
// SET_POLICY (see TestMint_NoChainCalls in main_test.go).
func mint() (credential, digest string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("mint-credential: generate entropy: %w", err)
	}
	credential = hex.EncodeToString(buf)
	sum := sha256.Sum256([]byte(credential))
	digest = "0x" + hex.EncodeToString(sum[:])
	return credential, digest, nil
}

// mintJSON runs mint and marshals the result to the exact two-key JSON
// object this command prints to stdout. Split out from main so tests can
// assert on the emitted bytes directly, without spawning the built binary.
func mintJSON() ([]byte, error) {
	credential, digest, err := mint()
	if err != nil {
		return nil, err
	}
	return json.Marshal(mintOutput{Credential: credential, Digest: digest})
}

func main() {
	out, err := mintJSON()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}
