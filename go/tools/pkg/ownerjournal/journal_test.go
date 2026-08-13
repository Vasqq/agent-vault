package ownerjournal

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
)

const (
	testAttemptA = "00112233445566778899aabbccddeeff"
	testAttemptB = "ffeeddccbbaa99887766554433221100"
)

func testJournalDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "journal")
}

func testResponse(id common.Hash, status uint8, ciphertext string) *teetypes.ActionResponse {
	return &teetypes.ActionResponse{
		Result: teetypes.ActionResult{
			ID:            id,
			SubmissionTag: teetypes.End,
			Status:        status,
			Log:           "payment declined",
			Version:       "1",
			Data:          []byte(ciphertext),
		},
		Signature:      []byte{1, 2, 3},
		ProxySignature: []byte{4, 5, 6},
	}
}

func completeTestAttempt(t *testing.T, store *Store, attemptID string, request []byte, n int) Record {
	t.Helper()
	begin, err := store.Begin(attemptID, request)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if begin.Disposition != BeginNew {
		t.Fatalf("Begin disposition = %v, want BeginNew", begin.Disposition)
	}
	id := common.BigToHash(big.NewInt(int64(n + 1)))
	record, err := store.Complete(attemptID, TerminalUpdate{
		InstructionID:  id,
		RequestTxHash:  common.BigToHash(big.NewInt(1)),
		Status:         StatusDeclined,
		ActionResponse: testResponse(id, 0, fmt.Sprintf("encrypted-%d", n)),
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	return record
}

func TestStore_BeginCompleteRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "journal")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	completeTestAttempt(t, store, testAttemptA, []byte("opaque ciphertext"), 1)

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	record, err := reopened.Get(testAttemptA)
	if err != nil {
		t.Fatal(err)
	}
	if record.SchemaVersion != SchemaVersion || record.State != StateTerminal || record.TerminalStatus != StatusDeclined {
		t.Fatalf("unexpected record: %#v", record)
	}
	if got := string(record.ActionResponse.Result.Data); got != "encrypted-1" {
		t.Fatalf("ciphertext = %q", got)
	}
	path := filepath.Join(dir, testAttemptA+".json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("journal record: %s", path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
}

func TestStore_SameAttemptSameDigestTerminalReplay(t *testing.T) {
	store, err := Open(testJournalDir(t))
	if err != nil {
		t.Fatal(err)
	}
	want := completeTestAttempt(t, store, testAttemptA, []byte("same"), 1)
	got, err := store.Begin(testAttemptA, []byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Disposition != BeginTerminalReplay || got.Record.InstructionID != want.InstructionID {
		t.Fatalf("replay = %#v", got)
	}
}

func TestStore_SameAttemptDifferentDigestConflicts(t *testing.T) {
	store, err := Open(testJournalDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("different")); !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
}

func TestStore_RestartTurnsPendingIntoUncertain(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("request")); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	record, err := reopened.Get(testAttemptA)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != StateUncertain {
		t.Fatalf("state = %s", record.State)
	}
	reopenedAgain, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	record, err = reopenedAgain.Get(testAttemptA)
	if err != nil || record.State != StateUncertain {
		t.Fatalf("second reopen = %#v, %v", record, err)
	}
}

func TestStore_UncertainNeverBeginsAgain(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("request")); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	result, err := store.Begin(testAttemptA, []byte("request"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Disposition != BeginUncertain {
		t.Fatalf("disposition = %v", result.Disposition)
	}
}

func TestStore_CorruptAttemptUnavailableButOthersLoad(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	completeTestAttempt(t, store, testAttemptA, []byte("valid"), 1)
	if err := os.WriteFile(filepath.Join(dir, testAttemptB+".json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Get(testAttemptB); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("corrupt Get = %v", err)
	}
	if _, err := reopened.Get(testAttemptA); err != nil {
		t.Fatalf("valid Get = %v", err)
	}
	entries := reopened.List()
	found := false
	for _, entry := range entries {
		if entry.AttemptID == testAttemptB && errors.Is(entry.Err, ErrUnavailable) && entry.Record == nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("corrupt entry missing: %#v", entries)
	}
}

func TestStore_RejectsPartialUnsupportedAndInconsistentRecords(t *testing.T) {
	cases := map[string]string{
		"partial":      `{"schemaVersion":1}`,
		"unsupported":  `{"schemaVersion":2,"attemptId":"` + testAttemptA + `"}`,
		"inconsistent": `{"schemaVersion":1,"attemptId":"` + testAttemptA + `","requestCiphertextSha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdAt":"2026-08-12T10:00:00Z","updatedAt":"2026-08-12T10:00:00Z","state":"TERMINAL","instructionId":"0x0101010101010101010101010101010101010101010101010101010101010101","terminalStatus":"DECLINED"}`,
	}
	for name, contents := range cases {
		t.Run(name, func(t *testing.T) {
			dir := testJournalDir(t)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, testAttemptA+".json"), []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			store, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Get(testAttemptA); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("Get = %v", err)
			}
		})
	}
}

func TestStore_RetentionKeepsLatest256TerminalAttempts(t *testing.T) {
	store, err := Open(testJournalDir(t))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxAttempts+1; i++ {
		attempt := fmt.Sprintf("%032x", i+1)
		completeTestAttempt(t, store, attempt, []byte(attempt), i)
	}
	entries := store.List()
	if len(entries) != MaxAttempts {
		t.Fatalf("entries = %d", len(entries))
	}
	if _, err := store.Get(fmt.Sprintf("%032x", 1)); err == nil {
		t.Fatal("oldest terminal attempt was retained")
	}
	if _, err := store.Get(fmt.Sprintf("%032x", MaxAttempts+1)); err != nil {
		t.Fatalf("newest missing: %v", err)
	}
}

func TestStore_RetentionNeverDeletesPendingOrUncertain(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxAttempts; i++ {
		attempt := fmt.Sprintf("%032x", i+1)
		if _, err := store.Begin(attempt, []byte(attempt)); err != nil {
			t.Fatal(err)
		}
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptB, []byte("overflow")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("overflow = %v", err)
	}
	if len(store.List()) != MaxAttempts {
		t.Fatalf("retention deleted nonterminal record")
	}
}

func TestStore_DirectoryAndFileModes(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "owner-events")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("ciphertext")); err != nil {
		t.Fatal(err)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	fileInfo, err := os.Stat(filepath.Join(dir, testAttemptA+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode = %o", dirInfo.Mode().Perm())
	}
	if fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %o", fileInfo.Mode().Perm())
	}
}

func TestStore_AtomicConcurrentReaders(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("ciphertext")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, testAttemptA+".json")
	stop := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			var record Record
			if err := json.Unmarshal(data, &record); err != nil {
				select {
				case errCh <- err:
				default:
				}
				return
			}
		}
	}()
	id := common.HexToHash("0x1234")
	_, err = store.Complete(testAttemptA, TerminalUpdate{InstructionID: id, Status: StatusDeclined, ActionResponse: testResponse(id, 0, "encrypted")})
	close(stop)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errCh:
		t.Fatalf("reader saw partial JSON: %v", err)
	default:
	}
}

func TestStore_ConcurrentBeginSubmitsOnce(t *testing.T) {
	store, err := Open(testJournalDir(t))
	if err != nil {
		t.Fatal(err)
	}
	const workers = 32
	results := make(chan BeginDisposition, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := store.Begin(testAttemptA, []byte("same"))
			if err != nil {
				errs <- err
				return
			}
			results <- result.Disposition
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	newCount := 0
	for result := range results {
		if result == BeginNew {
			newCount++
		}
	}
	if newCount != 1 {
		t.Fatalf("BeginNew count = %d", newCount)
	}
}

func TestStore_RejectsSymlinkAttemptFile(t *testing.T) {
	dir := testJournalDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, testAttemptA+".json")); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(testAttemptA); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Get = %v", err)
	}
	if _, err := store.Begin(testAttemptA, []byte("ciphertext")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Begin = %v", err)
	}
}

func TestRecord_JSONContainsCiphertextButNoPlaintextSecrets(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ownerKey := "OWNER_PRIVATE_KEY_SENTINEL"
	credential := "CREDENTIAL_SENTINEL"
	authorization := "Authorization: Bearer BEARER_SENTINEL"
	replyKey := "REPLY_PRIVATE_KEY_SENTINEL"
	policyDetail := `{"failedRuleIds":["per_payment_cap"]}`
	ciphertext := "04f00dciphertext-only"
	_ = []string{ownerKey, credential, authorization, replyKey, policyDetail}
	id := common.HexToHash("0xbeef")
	if _, err := store.Begin(testAttemptA, []byte("opaque-encrypted-request")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Complete(testAttemptA, TerminalUpdate{InstructionID: id, Status: StatusDeclined, ActionResponse: testResponse(id, 0, ciphertext)}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, testAttemptA+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "0x"+hex.EncodeToString([]byte(ciphertext))) {
		t.Fatalf("ciphertext missing: %s", data)
	}
	for _, secret := range []string{ownerKey, credential, authorization, replyKey, policyDetail, "failedRuleIds"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("journal contains plaintext sentinel %q", secret)
		}
	}
}

func TestValidateAttemptID(t *testing.T) {
	if err := ValidateAttemptID(testAttemptA); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", strings.ToUpper(testAttemptA), testAttemptA + "00", "not-hex-not-hex-not-hex-not-hex!"} {
		if err := ValidateAttemptID(invalid); err == nil {
			t.Fatalf("ValidateAttemptID(%q) succeeded", invalid)
		}
	}
}

func TestStore_UnsafeExistingModesRejected(t *testing.T) {
	dir := testJournalDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("Open accepted 0755 directory")
	}
}

func TestStore_MarkUncertainPersistsRequestTx(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("request")); err != nil {
		t.Fatal(err)
	}
	tx := common.HexToHash("0x1234")
	if err := store.MarkUncertain(testAttemptA, tx); err != nil {
		t.Fatal(err)
	}
	record, err := store.Get(testAttemptA)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != StateUncertain || record.RequestTxHash != tx.Hex() {
		t.Fatalf("record = %#v", record)
	}
	if record.UpdatedAt.Before(record.CreatedAt) || record.UpdatedAt.Location() != time.UTC {
		t.Fatalf("timestamps = %v %v", record.CreatedAt, record.UpdatedAt)
	}
}

func TestReadEntries_DoesNotRecoverOrMutatePendingRecord(t *testing.T) {
	dir := testJournalDir(t)
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(testAttemptA, []byte("request")); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, testAttemptA+".json"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ReadEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Record == nil || entries[0].Record.State != StatePending {
		t.Fatalf("entries = %#v", entries)
	}
	after, err := os.ReadFile(filepath.Join(dir, testAttemptA+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("read-only snapshot mutated pending record")
	}
}
