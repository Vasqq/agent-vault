package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"errors"
	"math/big"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sign-extension/tools/pkg/ownerjournal"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	csigning "github.com/flare-foundation/go-flare-common/pkg/signing"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"
)

const monitorAttemptID = "00112233445566778899aabbccddeeff"

type fakeMonitorChain struct {
	machine    common.Address
	activeErr  error
	paused     bool
	pausedErr  error
	epoch      uint64
	epochErr   error
	balance    *big.Int
	balanceErr error
}

func (f fakeMonitorChain) ActiveMachine(context.Context) (common.Address, error) {
	return f.machine, f.activeErr
}
func (f fakeMonitorChain) Paused(context.Context) (bool, error)        { return f.paused, f.pausedErr }
func (f fakeMonitorChain) PolicyEpoch(context.Context) (uint64, error) { return f.epoch, f.epochErr }
func (f fakeMonitorChain) VaultBalance(context.Context) (*big.Int, error) {
	return f.balance, f.balanceErr
}

func signedMonitorRecord(t *testing.T, machineKeyHex string, responseID, journalID common.Hash, status uint8, ciphertext []byte) (ownerjournal.Record, common.Address) {
	t.Helper()
	machineKey, err := crypto.HexToECDSA(machineKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	response := &teetypes.ActionResponse{Result: teetypes.ActionResult{ID: responseID, SubmissionTag: teetypes.End, Status: status, Data: ciphertext}}
	resultHash := response.Result.Hash()
	payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, 114, common.BytesToHash(resultHash)).Hash()
	if err != nil {
		t.Fatal(err)
	}
	signature, err := crypto.Sign(accounts.TextHash(payloadHash[:]), machineKey)
	if err != nil {
		t.Fatal(err)
	}
	response.Signature = signature
	record := ownerjournal.Record{
		SchemaVersion:           ownerjournal.SchemaVersion,
		AttemptID:               monitorAttemptID,
		RequestCiphertextSHA256: strings.Repeat("a", 64),
		CreatedAt:               time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC),
		UpdatedAt:               time.Date(2026, 8, 12, 10, 0, 1, 0, time.UTC),
		State:                   ownerjournal.StateTerminal,
		InstructionID:           journalID.Hex(),
		TerminalStatus:          ownerjournal.StatusDeclined,
		ActionResponse:          response,
	}
	if status == 1 {
		record.TerminalStatus = ownerjournal.StatusAuthorized
	}
	return record, crypto.PubkeyToAddress(machineKey.PublicKey)
}

func monitorKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestCommandTree_HasMonitor(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"monitor"})
	if err != nil || cmd == nil || cmd.Name() != "monitor" {
		t.Fatalf("monitor command missing: cmd=%v err=%v", cmd, err)
	}
}

func TestMonitor_HeaderIsSimulatedAndExplicitlyUnknown(t *testing.T) {
	var out bytes.Buffer
	chain := fakeMonitorChain{machine: common.HexToAddress("0x1234"), paused: false, epoch: 5, balance: big.NewInt(4200000)}
	renderMonitorHeader(context.Background(), &out, chain)
	text := out.String()
	for _, want := range []string{"SIMULATED", "Coston2", "policy acceptance: UNKNOWN", "latest 256 local attempts", "4200000", "policy epoch: 5"} {
		if !strings.Contains(text, want) {
			t.Errorf("header missing %q:\n%s", want, text)
		}
	}
}

func TestMonitor_DeclineShowsSameAttemptAndVerifiedDetail(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	var out bytes.Buffer
	decrypt := func(_ *ecdsa.PrivateKey, got []byte) ([]byte, error) {
		if string(got) != "ciphertext" {
			t.Fatalf("ciphertext = %q", got)
		}
		return []byte(`{"timestamp":1786528800,"payTo":"0x000000000000000000000000000000000000bEEF","usd":"1.25","failedRuleIds":["max_per_payment"]}`), nil
	}
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), decrypt)
	text := out.String()
	for _, want := range []string{monitorAttemptID, id.Hex(), "DECLINED", "VERIFIED", machine.Hex(), "failedRuleIds=[max_per_payment]", "usd=1.25"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
}

func TestMonitor_VerifiesBeforeDecrypt(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	verified := false
	decrypt := func(_ *ecdsa.PrivateKey, _ []byte) ([]byte, error) {
		verified = true
		return []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`), nil
	}
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), decrypt)
	if !verified || !strings.Contains(out.String(), "VERIFIED") {
		t.Fatalf("verification/decrypt order output: %s", out.String())
	}
}

func assertMonitorDoesNotDecrypt(t *testing.T, record ownerjournal.Record, chain fakeMonitorChain) string {
	t.Helper()
	var calls atomic.Int32
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, chain, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		calls.Add(1)
		return nil, errors.New("must not decrypt")
	})
	if calls.Load() != 0 {
		t.Fatalf("decrypt calls = %d, want 0", calls.Load())
	}
	if !strings.Contains(out.String(), "UNVERIFIED") || !strings.Contains(out.String(), "policy detail not decrypted") {
		t.Fatalf("output = %s", out.String())
	}
	return out.String()
}

func TestMonitor_WrongEnvelopeDoesNotDecrypt(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	record.ActionResponse.Result.Data[0] ^= 0xff
	assertMonitorDoesNotDecrypt(t, record, fakeMonitorChain{machine: machine})
}

func TestMonitor_WrongInstructionIDDoesNotDecrypt(t *testing.T) {
	responseID := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", responseID, common.HexToHash("0x9999"), 0, []byte("ciphertext"))
	assertMonitorDoesNotDecrypt(t, record, fakeMonitorChain{machine: machine})
}

func TestMonitor_CurrentMachineMismatchDoesNotDecrypt(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, _ := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	text := assertMonitorDoesNotDecrypt(t, record, fakeMonitorChain{machine: common.HexToAddress("0x9999")})
	if !strings.Contains(text, "current active machine") {
		t.Fatalf("rotation limitation not explicit: %s", text)
	}
}

func TestMonitor_ZeroOrUnavailableMachineDoesNotDecrypt(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, _ := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	for name, chain := range map[string]fakeMonitorChain{
		"zero":        {},
		"unavailable": {activeErr: errors.New("rpc down")},
	} {
		t.Run(name, func(t *testing.T) { assertMonitorDoesNotDecrypt(t, record, chain) })
	}
}

func TestMonitor_CorruptRecordIsUnavailableAndOthersContinue(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	entries := []ownerjournal.Entry{{AttemptID: "ffeeddccbbaa99887766554433221100", Err: ownerjournal.ErrUnavailable}, {AttemptID: monitorAttemptID, Record: &record}}
	var out bytes.Buffer
	for _, entry := range entries {
		renderMonitorRecord(context.Background(), &out, entry, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
			return []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`), nil
		})
	}
	if !strings.Contains(out.String(), "UNAVAILABLE") || !strings.Contains(out.String(), "VERIFIED") {
		t.Fatalf("output = %s", out.String())
	}
}

func TestMonitor_VerifiedButUndecryptableShowsNoPartialDetail(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		return nil, errors.New("wrong key")
	})
	if !strings.Contains(out.String(), "DECRYPTION FAILED — verified envelope; policy detail not shown") || strings.Contains(out.String(), "failedRuleIds=") {
		t.Fatalf("output = %s", out.String())
	}
}

func TestMonitor_DefaultDecryptUsesOwnerMonitorKey(t *testing.T) {
	ownerKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	derived, _, err := ownerMonitorKey(ownerKey)
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`)
	ciphertext, err := teeutils.Encrypt(plain, &derived.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decryptOwnerDetail(derived, ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("decrypted = %q", got)
	}
}

func TestMonitor_AuthorizedDoesNotClaimPaid(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 1, []byte("reply ciphertext"))
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		t.Fatal("authorized result must not be Owner-detail decrypted")
		return nil, nil
	})
	if !strings.Contains(out.String(), "AUTHORIZED") || strings.Contains(out.String(), "PAID") {
		t.Fatalf("output = %s", out.String())
	}
}

func TestMonitor_RendersRetainedRecordsThenFollows(t *testing.T) {
	id1, id2 := common.HexToHash("0x1234"), common.HexToHash("0x5678")
	record1, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id1, id1, 0, []byte("one"))
	record2, _ := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id2, id2, 0, []byte("two"))
	record2.AttemptID = "ffeeddccbbaa99887766554433221100"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	source := func() ([]ownerjournal.Entry, error) {
		if calls.Add(1) == 1 {
			return []ownerjournal.Entry{{AttemptID: record1.AttemptID, Record: &record1}}, nil
		}
		cancel()
		return []ownerjournal.Entry{{AttemptID: record1.AttemptID, Record: &record1}, {AttemptID: record2.AttemptID, Record: &record2}}, nil
	}
	var out bytes.Buffer
	err := runMonitor(ctx, &out, source, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		return []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`), nil
	}, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), record1.AttemptID) != 1 || strings.Count(out.String(), record2.AttemptID) != 1 {
		t.Fatalf("records not rendered exactly once: %s", out.String())
	}
}

func TestMonitor_RawOwnerKeyIsNotReadFromEnvironment(t *testing.T) {
	t.Setenv("DEPLOYMENT_PRIVATE_KEY", strings.Repeat("1", 64))
	_, _, err := promptPrivateKey(nil, &bytes.Buffer{}, func(int) ([]byte, error) { return nil, errors.New("no terminal input") })
	if err == nil || !strings.Contains(err.Error(), "no terminal input") {
		t.Fatalf("promptPrivateKey used ambient environment: %v", err)
	}
}
