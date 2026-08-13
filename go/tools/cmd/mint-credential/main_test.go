package main

import (
	"encoding/hex"
	"encoding/json"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"sign-extension/pkg/policy"
)

var (
	credentialPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	digestPattern     = regexp.MustCompile(`^0x[0-9a-f]{64}$`)
)

// TestMint_DigestMatches is the load-bearing test. It does not just check
// mint()'s digest against a private re-hash of the same logic — it checks
// the pair against the REAL enclave check, go/pkg/policy.CredentialMatches
// (ENC-09). If this test is green, a live enclave holding credentialHash =
// digest will accept credential on every future payment; if it were ever
// red, every live payment using this pair would silently decline.
func TestMint_DigestMatches(t *testing.T) {
	credential, digest, err := mint()
	if err != nil {
		t.Fatalf("mint: %v", err)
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
			"mint()'s digest must validate against the real ENC-09 check", credential, hash)
	}
}

// TestMint_DistinctCredentials proves mint() draws fresh entropy on every
// call rather than returning a constant or fixture value.
func TestMint_DistinctCredentials(t *testing.T) {
	c1, d1, err := mint()
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	c2, d2, err := mint()
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if c1 == c2 {
		t.Fatalf("two mint() calls returned the same credential %q — not drawing fresh entropy", c1)
	}
	if d1 == d2 {
		t.Fatalf("two mint() calls returned the same digest %q for different credentials", d1)
	}
}

// TestMintJSON_ExactlyTwoKeys proves the JSON this command prints to stdout
// carries exactly the two documented keys, credential and digest, and
// nothing else (e.g. no stray internal/error/timestamp field), since an
// Owner is expected to pipe this output straight into jq.
func TestMintJSON_ExactlyTwoKeys(t *testing.T) {
	out, err := mintJSON()
	if err != nil {
		t.Fatalf("mintJSON: %v", err)
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not valid JSON: %v\noutput: %s", err, out)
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

// TestMint_NoChainCalls guards the epoch-drift trap: mint-credential must
// never dial the chain or issue SET_POLICY, because re-running policy setup
// desyncs the enclave's in-memory policyEpoch from the on-chain one (see
// project_prelive_epoch_gotcha). mint()'s own signature — no context, no RPC
// client, no URL parameter — already means there is no network handle to
// dial through; this test adds two checks on top of that fact:
//
//  1. mint() runs to completion successfully with no RPC/chain env
//     configured at all — there is nothing set up to dial, and it doesn't
//     need anything to be.
//  2. This package's own non-test source imports no chain/network surface
//     (go-ethereum's ethclient/rpc/bind packages, net/http, net/rpc, or this
//     repo's own support/configs/fccutils wiring that stands up a chain
//     client) — so it is structurally incapable of ever growing one without
//     this test catching the new import. This inspects only the actual
//     import declarations (via go/parser, parser.ImportsOnly), not raw file
//     text — an earlier raw-substring version of this check false-positived
//     on this very doc comment's mention of "SET_POLICY" in prose.
func TestMint_NoChainCalls(t *testing.T) {
	for _, envVar := range []string{"AGENTVAULT_RPC_URL", "CHAIN_NODE_URL", "RPC_URL"} {
		t.Setenv(envVar, "")
	}

	credential, digest, err := mint()
	if err != nil {
		t.Fatalf("mint() with no network configured: %v", err)
	}
	if credential == "" || digest == "" {
		t.Fatalf("mint() returned an empty credential or digest")
	}

	forbiddenImports := map[string]bool{
		"github.com/ethereum/go-ethereum/ethclient":         true,
		"github.com/ethereum/go-ethereum/rpc":               true,
		"github.com/ethereum/go-ethereum/accounts/abi/bind": true,
		"net/http":                          true,
		"net/rpc":                           true,
		"sign-extension/tools/pkg/support":  true,
		"sign-extension/tools/pkg/configs":  true,
		"sign-extension/tools/pkg/fccutils": true,
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob *.go: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("glob *.go matched nothing — test not running from the package directory?")
	}

	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		astFile, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		for _, imp := range astFile.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("unquote import path in %s: %v", f, err)
			}
			if forbiddenImports[path] {
				t.Errorf("%s imports %q — mint-credential must never dial the chain or submit SET_POLICY", f, path)
			}
		}
	}
}
