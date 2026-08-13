package fccutils

import (
	"crypto/ecdsa"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	csigning "github.com/flare-foundation/go-flare-common/pkg/signing"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
)

const testCoston2ChainID = uint64(114)

func signTestActionResponse(t *testing.T, key *ecdsa.PrivateKey, chainID uint64, result teetypes.ActionResult) *teetypes.ActionResponse {
	t.Helper()
	arHash := (&result).Hash()
	payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, chainID, common.BytesToHash(arHash)).Hash()
	if err != nil {
		t.Fatalf("payload hash: %v", err)
	}
	sig, err := crypto.Sign(accounts.TextHash(payloadHash[:]), key)
	if err != nil {
		t.Fatalf("sign envelope: %v", err)
	}
	return &teetypes.ActionResponse{Result: result, Signature: sig}
}

func testActionResult() teetypes.ActionResult {
	return teetypes.ActionResult{
		ID:            crypto.Keccak256Hash([]byte("instruction-1")),
		SubmissionTag: teetypes.End,
		Status:        0,
		Log:           "unsigned diagnostic only",
		Data:          []byte("owner-only ciphertext"),
	}
}

func verifyFixture(t *testing.T) (*ecdsa.PrivateKey, common.Address, teetypes.ActionResult, *teetypes.ActionResponse) {
	t.Helper()
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	machine := crypto.PubkeyToAddress(key.PublicKey)
	result := testActionResult()
	return key, machine, result, signTestActionResponse(t, key, testCoston2ChainID, result)
}

func assertVerifyErrorContains(t *testing.T, resp *teetypes.ActionResponse, opts VerifyActionResponseOptions, want string) {
	t.Helper()
	_, err := VerifyActionResponse(resp, opts)
	if err == nil {
		t.Fatalf("VerifyActionResponse returned nil, want error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("VerifyActionResponse error = %q, want substring %q", err, want)
	}
}

func TestVerifyActionResponse_Valid(t *testing.T) {
	_, machine, result, resp := verifyFixture(t)
	signer, err := VerifyActionResponse(resp, VerifyActionResponseOptions{
		ChainID: testCoston2ChainID, InstructionID: result.ID, ActiveMachine: machine,
	})
	if err != nil {
		t.Fatalf("VerifyActionResponse: %v", err)
	}
	if signer != machine {
		t.Fatalf("signer = %s, want %s", signer.Hex(), machine.Hex())
	}
}

func TestVerifyActionResponse_WrongChain(t *testing.T) {
	_, machine, result, resp := verifyFixture(t)
	assertVerifyErrorContains(t, resp, VerifyActionResponseOptions{
		ChainID: 113, InstructionID: result.ID, ActiveMachine: machine,
	}, "expected Coston2 chain ID 114")
}

func TestVerifyActionResponse_WrongInstructionID(t *testing.T) {
	_, machine, _, resp := verifyFixture(t)
	assertVerifyErrorContains(t, resp, VerifyActionResponseOptions{
		ChainID: testCoston2ChainID, InstructionID: common.HexToHash("0x99"), ActiveMachine: machine,
	}, "instruction ID")
}

func TestVerifyActionResponse_WrongActiveMachine(t *testing.T) {
	_, _, result, resp := verifyFixture(t)
	otherKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	assertVerifyErrorContains(t, resp, VerifyActionResponseOptions{
		ChainID: testCoston2ChainID, InstructionID: result.ID, ActiveMachine: crypto.PubkeyToAddress(otherKey.PublicKey),
	}, "does not match current active machine")
}

func TestVerifyActionResponse_TamperedSignedFields(t *testing.T) {
	_, machine, result, signed := verifyFixture(t)
	tests := map[string]func(*teetypes.ActionResponse){
		"data":           func(r *teetypes.ActionResponse) { r.Result.Data = []byte("tampered") },
		"id":             func(r *teetypes.ActionResponse) { r.Result.ID = common.HexToHash("0x1234") },
		"submission tag": func(r *teetypes.ActionResponse) { r.Result.SubmissionTag = teetypes.Submit },
		"status":         func(r *teetypes.ActionResponse) { r.Result.Status = 1 },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			copyResp := *signed
			copyResp.Result = signed.Result
			copyResp.Signature = append([]byte(nil), signed.Signature...)
			mutate(&copyResp)
			if signer, err := VerifyActionResponse(&copyResp, VerifyActionResponseOptions{
				ChainID: testCoston2ChainID, InstructionID: result.ID, ActiveMachine: machine,
			}); err == nil && signer == machine {
				t.Fatalf("tampered %s still verified as the active machine", name)
			}
		})
	}
}

func TestVerifyActionResponse_MalformedSignature(t *testing.T) {
	_, machine, result, resp := verifyFixture(t)
	resp.Signature = []byte{1, 2, 3}
	assertVerifyErrorContains(t, resp, VerifyActionResponseOptions{
		ChainID: testCoston2ChainID, InstructionID: result.ID, ActiveMachine: machine,
	}, "signature length")
}

func TestVerifyActionResponse_RejectsZeroMachine(t *testing.T) {
	_, _, result, resp := verifyFixture(t)
	assertVerifyErrorContains(t, resp, VerifyActionResponseOptions{
		ChainID: testCoston2ChainID, InstructionID: result.ID,
	}, "active machine unavailable")
}

func TestVerifyActionResponse_LogIsNotSecurityEvidence(t *testing.T) {
	_, machine, result, resp := verifyFixture(t)
	resp.Result.Log = "changed unsigned log"
	if _, err := VerifyActionResponse(resp, VerifyActionResponseOptions{
		ChainID: testCoston2ChainID, InstructionID: result.ID, ActiveMachine: machine,
	}); err != nil {
		t.Fatalf("changing unsigned Log must not alter signed-field verification: %v", err)
	}
}
