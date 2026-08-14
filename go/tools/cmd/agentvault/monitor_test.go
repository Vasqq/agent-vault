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

// lineContaining returns the first line of text that contains needle, or ""
// — used to assert a label and its value are associated without pinning the
// exact column-padding whitespace between them.
func lineContaining(text, needle string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, needle) {
			return line
		}
	}
	return ""
}

// TestMonitor_HeaderOmitsSimulatedButKeepsMonitorContext is the spec's
// rewritten header test (2026-08-14 legibility design §5): the SIMULATED
// disclosure is relocated off the monitor's per-command runtime output (to
// 'agentvault up', --help, and README), but the header keeps every honest
// monitor-behavior label — policy acceptance is explicitly UNKNOWN, and the
// live chain values (balance, epoch) are still present.
func TestMonitor_HeaderOmitsSimulatedButKeepsMonitorContext(t *testing.T) {
	var out bytes.Buffer
	chain := fakeMonitorChain{machine: common.HexToAddress("0x1234"), paused: false, epoch: 5, balance: big.NewInt(4200000)}
	renderMonitorHeader(context.Background(), &out, chain, false)
	text := out.String()
	if strings.Contains(text, "SIMULATED") {
		t.Errorf("monitor header must not print the SIMULATED disclosure (relocated to up/--help/README):\n%s", text)
	}
	for _, want := range []string{"policy acceptance: UNKNOWN", "latest 256 local attempts"} {
		if !strings.Contains(text, want) {
			t.Errorf("header missing verbatim %q:\n%s", want, text)
		}
	}
	// Vault balance renders in human USDT0 (fund's formatUSDT0), not raw
	// atomic units — a demo judge reads "4.20 USDT0", not "4200000".
	if line := lineContaining(text, "vault balance"); !strings.Contains(line, formatUSDT0(big.NewInt(4200000))+" USDT0") {
		t.Errorf("header vault balance line missing human-readable amount: %q\nfull:\n%s", line, text)
	}
	if strings.Contains(text, "atomic USDT0") {
		t.Errorf("header vault balance line must not use the raw atomic unit label:\n%s", text)
	}
	if line := lineContaining(text, "policy epoch"); !strings.Contains(line, "5") {
		t.Errorf("header policy epoch line missing value: %q\nfull:\n%s", line, text)
	}
}

// TestMonitor_HeaderUnavailableBalanceUnaffectedByHumanFormat locks the
// UNAVAILABLE path (chain read failure) as untouched by the human-balance
// change — it must never attempt to format a nil/errored balance.
func TestMonitor_HeaderUnavailableBalanceUnaffectedByHumanFormat(t *testing.T) {
	var out bytes.Buffer
	chain := fakeMonitorChain{machine: common.HexToAddress("0x1234"), balanceErr: errors.New("rpc down")}
	renderMonitorHeader(context.Background(), &out, chain, false)
	if line := lineContaining(out.String(), "vault balance"); !strings.Contains(line, "UNAVAILABLE") {
		t.Errorf("header vault balance line = %q, want UNAVAILABLE", line)
	}
}

// TestMonitor_HeaderSinceStartShowsSessionOnlyRetention is the new
// --since-start flag's header contract: when the flag is on, the retention
// line must say session-only rather than claiming a 256-attempt local
// backlog the monitor is deliberately not showing.
func TestMonitor_HeaderSinceStartShowsSessionOnlyRetention(t *testing.T) {
	var out bytes.Buffer
	chain := fakeMonitorChain{machine: common.HexToAddress("0x1234"), balance: big.NewInt(1000000)}
	renderMonitorHeader(context.Background(), &out, chain, true)
	text := out.String()
	if strings.Contains(text, "latest 256 local attempts") {
		t.Errorf("--since-start header must not claim the retained-backlog retention line:\n%s", text)
	}
	if !strings.Contains(text, "session") {
		t.Errorf("--since-start header must explain session-only retention:\n%s", text)
	}
}

// TestMonitorCmd_HasSinceStartFlag locks the flag's existence and --help
// text so 'agentvault monitor --help' documents the backlog-skipping
// behavior.
func TestMonitorCmd_HasSinceStartFlag(t *testing.T) {
	cmd := newMonitorCmd()
	flag := cmd.Flags().Lookup("since-start")
	if flag == nil {
		t.Fatal("monitor command has no --since-start flag")
	}
	if flag.DefValue != "false" {
		t.Fatalf("--since-start default = %q, want false (retained-then-follow stays the default behavior)", flag.DefValue)
	}
	if !strings.Contains(flag.Usage, "backlog") {
		t.Fatalf("--since-start usage does not explain it skips the retained backlog: %q", flag.Usage)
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
	for _, want := range []string{monitorAttemptID, id.Hex(), "DECLINED", "VERIFIED", machine.Hex(), "rule fired: max_per_payment", "usd=1.25"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
}

// TestMonitor_DeclinedGoldenBlock locks the exact rendered shape of a
// DECLINED block (2026-08-14 legibility design §5's "golden-block
// assertion... so the format cannot silently drift again"): status glyph
// line, full attempt_id/instruction_id on their own lines, the verified
// envelope line, and the decrypted policy decision detail — with color off
// (the default for a non-TTY io.Writer in tests).
func TestMonitor_DeclinedGoldenBlock(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("ciphertext"))
	decrypt := func(_ *ecdsa.PrivateKey, _ []byte) ([]byte, error) {
		return []byte(`{"timestamp":1786528800,"payTo":"0x000000000000000000000000000000000000bEEF","usd":"1.25","failedRuleIds":["max_per_payment"]}`), nil
	}
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), decrypt)

	want := "● DECLINED  attempt " + truncateMonitorID(monitorAttemptID) + "\n" +
		"    attempt_id:     " + monitorAttemptID + "\n" +
		"    instruction_id: " + id.Hex() + "\n" +
		"    envelope: VERIFIED signer=" + machine.Hex() + " current_machine=" + machine.Hex() + "\n" +
		"    observed_at: 2026-08-12T10:00:01Z\n" +
		"    rule fired: max_per_payment\n" +
		"    amount: usd=1.25 payTo=0x000000000000000000000000000000000000bEEF\n" +
		"    timestamp: 1786528800\n" +
		monitorDivider + "\n"

	if out.String() != want {
		t.Fatalf("golden DECLINED render mismatch:\n--- got ---\n%s\n--- want ---\n%s", out.String(), want)
	}
}

// TestMonitor_FullIDsAlwaysPresentEvenTruncatedForDisplay proves the glance
// line's truncated attempt_id is additive eye-sugar layered on top of the
// full ID, never a replacement — the Owner must always be able to correlate
// the full attempt_id/instruction_id to the Agent's own view (journey 7.5).
func TestMonitor_FullIDsAlwaysPresentEvenTruncatedForDisplay(t *testing.T) {
	id := common.HexToHash("0xabcd")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("data"))
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		return []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`), nil
	})
	text := out.String()
	if !strings.Contains(text, monitorAttemptID) {
		t.Errorf("full attempt_id missing from output:\n%s", text)
	}
	if !strings.Contains(text, id.Hex()) {
		t.Errorf("full instruction_id missing from output:\n%s", text)
	}
	truncated := truncateMonitorID(monitorAttemptID)
	if truncated == monitorAttemptID {
		t.Fatalf("test fixture attempt_id %q is not long enough to exercise truncation", monitorAttemptID)
	}
	if !strings.Contains(text, truncated) {
		t.Errorf("truncated glance-line form %q missing from output:\n%s", truncated, text)
	}
}

// TestMonitor_DividerBetweenRecords is the spec's new divider assertion: a
// thin divider separates consecutive per-attempt blocks, and it sits
// between them (not merely present twice anywhere in the stream).
func TestMonitor_DividerBetweenRecords(t *testing.T) {
	id1, id2 := common.HexToHash("0x1111"), common.HexToHash("0x2222")
	record1, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id1, id1, 0, []byte("one"))
	record2, _ := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id2, id2, 0, []byte("two"))
	record2.AttemptID = "ffeeddccbbaa99887766554433221100"
	decrypt := func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		return []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`), nil
	}
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: record1.AttemptID, Record: &record1}, fakeMonitorChain{machine: machine}, monitorKey(t), decrypt)
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: record2.AttemptID, Record: &record2}, fakeMonitorChain{machine: machine}, monitorKey(t), decrypt)

	text := out.String()
	if got := strings.Count(text, monitorDivider); got != 2 {
		t.Fatalf("divider count = %d, want 2 (one per record):\n%s", got, text)
	}
	idx1 := strings.Index(text, record1.AttemptID)
	idxDivider := strings.Index(text, monitorDivider)
	idx2 := strings.Index(text, record2.AttemptID)
	if idx1 < 0 || idxDivider < 0 || idx2 < 0 || !(idx1 < idxDivider && idxDivider < idx2) {
		t.Fatalf("divider not positioned between the two records:\n%s", text)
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

// TestMonitor_AuthorizedIsAmberNotGreen is the spec's honesty-critical color
// assertion: an AUTHORIZED result is explicitly not settlement, so it must
// never render green (which would read as "paid") — amber only, and only
// when color is actually on (monitorColor forced true here; the package
// default is off for a non-TTY io.Writer, which every other test relies on
// for deterministic substring assertions).
func TestMonitor_AuthorizedIsAmberNotGreen(t *testing.T) {
	old := monitorColor
	monitorColor = true
	t.Cleanup(func() { monitorColor = old })

	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 1, []byte("reply ciphertext"))
	var out bytes.Buffer
	renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		t.Fatal("authorized result must not be Owner-detail decrypted")
		return nil, nil
	})
	text := out.String()
	// The status token itself (glance-line glyph + label) must never be
	// green — only amber. VERIFIED (the envelope-verification sub-claim,
	// unrelated to settlement) may legitimately appear in muted green
	// within the same block per design §3, so this checks the glance line
	// specifically rather than the whole block.
	glanceLine := lineContaining(text, "AUTHORIZED")
	if strings.Contains(glanceLine, ansiGreen) {
		t.Fatalf("AUTHORIZED status token must never render green (reads as paid):\n%q", glanceLine)
	}
	if !strings.Contains(glanceLine, ansiAmber) {
		t.Fatalf("AUTHORIZED status token must render amber when color is on:\n%q", glanceLine)
	}
	if strings.Contains(text, "PAID") {
		t.Fatalf("output claims PAID: %s", text)
	}
}

// TestRenderMonitorRecord_PendingHeldNotRendered is the follow-up v2 fix
// (2026-08-14 legibility design §6b): a non-terminal (in-flight) record must
// not render anything — no gray "(state=PENDING)" block — and must not
// decrypt. renderMonitorRecord signals this to the caller by returning
// false, so runMonitor knows not to mark the attempt as rendered yet.
func TestRenderMonitorRecord_PendingHeldNotRendered(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("data"))
	record.State = ownerjournal.StatePending
	record.ActionResponse = nil
	var out bytes.Buffer
	rendered := renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		t.Fatal("must not decrypt a pending record")
		return nil, nil
	})
	if rendered {
		t.Fatalf("pending record must not be reported as rendered")
	}
	if out.String() != "" {
		t.Fatalf("pending record must render nothing, got: %q", out.String())
	}
}

// TestRenderMonitorRecord_TerminalMissingResponseStillRendersUnavailable
// guards the edge case a terminal record can never transition further, so
// unlike PENDING it must not be silently held forever — it renders
// UNAVAILABLE once, same as a corrupt/missing journal entry.
func TestRenderMonitorRecord_TerminalMissingResponseStillRendersUnavailable(t *testing.T) {
	id := common.HexToHash("0x1234")
	record, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("data"))
	record.ActionResponse = nil
	var out bytes.Buffer
	rendered := renderMonitorRecord(context.Background(), &out, ownerjournal.Entry{AttemptID: monitorAttemptID, Record: &record}, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		t.Fatal("must not decrypt a record with no action response")
		return nil, nil
	})
	if !rendered {
		t.Fatalf("terminal record missing its action response must still render (it can never resolve further)")
	}
	if !strings.Contains(out.String(), "UNAVAILABLE") {
		t.Fatalf("output = %s", out.String())
	}
}

// TestRunMonitor_HoldsPendingUntilTerminalThenRendersOnce is the follow-up
// v2 spec's primary contract (§6b): an attempt observed first as PENDING and
// later as its terminal outcome across separate polls must produce exactly
// one rendered block total — never a gray in-flight block, never two blocks
// for the same attempt_id.
func TestRunMonitor_HoldsPendingUntilTerminalThenRendersOnce(t *testing.T) {
	id := common.HexToHash("0x1234")
	terminalRecord, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", id, id, 0, []byte("data"))
	pendingRecord := terminalRecord
	pendingRecord.State = ownerjournal.StatePending
	pendingRecord.ActionResponse = nil

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	source := func() ([]ownerjournal.Entry, error) {
		if calls.Add(1) == 1 {
			return []ownerjournal.Entry{{AttemptID: pendingRecord.AttemptID, Record: &pendingRecord}}, nil
		}
		cancel()
		return []ownerjournal.Entry{{AttemptID: terminalRecord.AttemptID, Record: &terminalRecord}}, nil
	}
	var out bytes.Buffer
	err := runMonitor(ctx, &out, source, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		return []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`), nil
	}, false, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, "state=PENDING") {
		t.Fatalf("pending record must never render a gray in-flight block: %s", text)
	}
	if !strings.Contains(text, "DECLINED") {
		t.Fatalf("terminal outcome never rendered: %s", text)
	}
	if got := strings.Count(text, monitorDivider); got != 1 {
		t.Fatalf("attempt rendered %d times, want exactly 1: %s", got, text)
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
	}, false, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), record1.AttemptID) != 1 || strings.Count(out.String(), record2.AttemptID) != 1 {
		t.Fatalf("records not rendered exactly once: %s", out.String())
	}
}

// TestRunMonitor_SinceStartSkipsBacklogRendersOnlyNewAttempts is the new
// --since-start flag's core contract: an attempt already present in the
// journal at monitor startup must never render, even once it's observed as
// terminal on a later poll (the journal is append-only, so it stays present
// in every subsequent source() read); an attempt that first appears after
// startup must render normally.
func TestRunMonitor_SinceStartSkipsBacklogRendersOnlyNewAttempts(t *testing.T) {
	idOld, idNew := common.HexToHash("0x1111"), common.HexToHash("0x2222")
	oldRecord, machine := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", idOld, idOld, 0, []byte("old"))
	newRecord, _ := signedMonitorRecord(t, "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7", idNew, idNew, 0, []byte("new"))
	newRecord.AttemptID = "ffeeddccbbaa99887766554433221100"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	source := func() ([]ownerjournal.Entry, error) {
		if calls.Add(1) == 1 {
			// Startup snapshot: only the pre-existing backlog attempt exists.
			return []ownerjournal.Entry{{AttemptID: oldRecord.AttemptID, Record: &oldRecord}}, nil
		}
		cancel()
		// The backlog attempt is still present (append-only journal) alongside the new one.
		return []ownerjournal.Entry{{AttemptID: oldRecord.AttemptID, Record: &oldRecord}, {AttemptID: newRecord.AttemptID, Record: &newRecord}}, nil
	}
	var out bytes.Buffer
	err := runMonitor(ctx, &out, source, fakeMonitorChain{machine: machine}, monitorKey(t), func(*ecdsa.PrivateKey, []byte) ([]byte, error) {
		return []byte(`{"timestamp":1,"payTo":"0xbeef","usd":"1","failedRuleIds":["rule"]}`), nil
	}, true, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, oldRecord.AttemptID) {
		t.Fatalf("--since-start must never render a backlog attempt present before startup: %s", text)
	}
	if !strings.Contains(text, newRecord.AttemptID) {
		t.Fatalf("--since-start must render an attempt first observed after startup: %s", text)
	}
	if got := strings.Count(text, monitorDivider); got != 1 {
		t.Fatalf("rendered %d blocks, want exactly 1 (only the new attempt): %s", got, text)
	}
}

func TestOwnerKeyLoaderIgnoresAmbientEnvironment(t *testing.T) {
	root := t.TempDir()
	writeOwnerEnv(t, root, "", 0o600)
	t.Setenv("DEPLOYMENT_PRIVATE_KEY", strings.Repeat("1", 64))
	_, err := loadOwnerPrivateKey(root)
	if err == nil || !strings.Contains(err.Error(), "DEPLOYMENT_PRIVATE_KEY is empty") {
		t.Fatalf("Owner-key loader used ambient environment: %v", err)
	}
}
