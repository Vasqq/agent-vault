// Package ownerjournal stores bounded Owner-only operational correlation data.
// It deliberately persists encrypted FCC results, never decrypted policy detail.
package ownerjournal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/common"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
)

const (
	SchemaVersion = 1
	MaxAttempts   = 256
)

var (
	ErrConflict    = errors.New("attempt_id conflicts with retained ciphertext digest")
	ErrUnavailable = errors.New("attempt unavailable")
	ErrNotFound    = errors.New("attempt not found")
)

type State string

const (
	StatePending   State = "PENDING"
	StateTerminal  State = "TERMINAL"
	StateUncertain State = "UNCERTAIN"
)

type TerminalStatus string

const (
	StatusAuthorized TerminalStatus = "AUTHORIZED"
	StatusDeclined   TerminalStatus = "DECLINED"
)

type Record struct {
	SchemaVersion           int                      `json:"schemaVersion"`
	AttemptID               string                   `json:"attemptId"`
	RequestCiphertextSHA256 string                   `json:"requestCiphertextSha256"`
	CreatedAt               time.Time                `json:"createdAt"`
	UpdatedAt               time.Time                `json:"updatedAt"`
	State                   State                    `json:"state"`
	InstructionID           string                   `json:"instructionId,omitempty"`
	RequestTxHash           string                   `json:"requestTxHash,omitempty"`
	TerminalStatus          TerminalStatus           `json:"terminalStatus,omitempty"`
	ActionResponse          *teetypes.ActionResponse `json:"actionResponse,omitempty"`
	SettlementTxHash        string                   `json:"settlementTxHash,omitempty"`
	SettlementVerification  string                   `json:"settlementVerification,omitempty"`
}

type BeginDisposition int

const (
	BeginNew BeginDisposition = iota
	BeginTerminalReplay
	BeginInFlight
	BeginUncertain
)

type BeginResult struct {
	Disposition BeginDisposition
	Record      Record
}

type Entry struct {
	AttemptID string
	Record    *Record
	Err       error
}

type TerminalUpdate struct {
	InstructionID  common.Hash
	RequestTxHash  common.Hash
	Status         TerminalStatus
	ActionResponse *teetypes.ActionResponse
}

type Store struct {
	dir         string
	mu          sync.Mutex
	records     map[string]Record
	unavailable map[string]struct{}
	now         func() time.Time
}

func ValidateAttemptID(id string) error {
	if len(id) != 32 {
		return fmt.Errorf("attempt_id must be 32 lowercase hex characters")
	}
	decoded, err := hex.DecodeString(id)
	if err != nil || hex.EncodeToString(decoded) != id {
		return fmt.Errorf("attempt_id must be 32 lowercase hex characters")
	}
	return nil
}

func Open(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("journal directory is required")
	}
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("journal directory must not be a symlink")
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("journal path is not a directory")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("inspect journal directory: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create journal directory: %w", err)
	}
	if err := validateDirectory(dir); err != nil {
		return nil, err
	}

	store := &Store{
		dir:         dir,
		records:     make(map[string]Record),
		unavailable: make(map[string]struct{}),
		now:         time.Now,
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read journal directory: %w", err)
	}
	for _, entry := range entries {
		attemptID, ok := attemptIDFromFilename(entry.Name())
		if !ok {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			store.unavailable[attemptID] = struct{}{}
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			store.unavailable[attemptID] = struct{}{}
			continue
		}
		var record Record
		if err := json.Unmarshal(data, &record); err != nil || validateRecord(attemptID, record) != nil {
			store.unavailable[attemptID] = struct{}{}
			continue
		}
		store.records[attemptID] = record
	}

	// A retained PENDING record proves the prior process did not durably record a
	// terminal result. It must never be automatically submitted again.
	for attemptID, record := range store.records {
		if record.State != StatePending {
			continue
		}
		record.State = StateUncertain
		record.UpdatedAt = store.now().UTC()
		if err := store.writeRecord(record); err != nil {
			return nil, fmt.Errorf("mark pending attempt %s uncertain: %w", attemptID, err)
		}
		store.records[attemptID] = record
	}
	return store, nil
}

// ReadEntries takes a read-only snapshot of a journal directory. Unlike Open,
// it never performs crash recovery or writes PENDING records, so a monitor can
// safely tail the directory while the Gateway owns the writer lifecycle.
func ReadEntries(dir string) ([]Entry, error) {
	if err := validateDirectory(dir); err != nil {
		return nil, err
	}
	store := &Store{
		dir:         dir,
		records:     make(map[string]Record),
		unavailable: make(map[string]struct{}),
		now:         time.Now,
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read journal directory: %w", err)
	}
	for _, entry := range entries {
		attemptID, ok := attemptIDFromFilename(entry.Name())
		if !ok {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			store.unavailable[attemptID] = struct{}{}
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			store.unavailable[attemptID] = struct{}{}
			continue
		}
		var record Record
		if err := json.Unmarshal(data, &record); err != nil || validateRecord(attemptID, record) != nil {
			store.unavailable[attemptID] = struct{}{}
			continue
		}
		store.records[attemptID] = record
	}
	return store.List(), nil
}

func validateDirectory(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("inspect journal directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("journal directory must be a real directory")
	}
	if info.Mode().Perm() != 0o700 {
		return fmt.Errorf("journal directory mode is %o, want 0700", info.Mode().Perm())
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("journal directory is not owned by the current user")
	}
	return nil
}

func attemptIDFromFilename(name string) (string, bool) {
	if filepath.Ext(name) != ".json" {
		return "", false
	}
	id := strings.TrimSuffix(name, ".json")
	return id, ValidateAttemptID(id) == nil
}

func validateRecord(filenameAttemptID string, record Record) error {
	if record.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schema version %d", record.SchemaVersion)
	}
	if err := ValidateAttemptID(record.AttemptID); err != nil || record.AttemptID != filenameAttemptID {
		return fmt.Errorf("record attempt_id does not match filename")
	}
	if len(record.RequestCiphertextSHA256) != 64 {
		return fmt.Errorf("request ciphertext digest must be lowercase SHA-256")
	}
	digest, err := hex.DecodeString(record.RequestCiphertextSHA256)
	if err != nil || hex.EncodeToString(digest) != record.RequestCiphertextSHA256 {
		return fmt.Errorf("request ciphertext digest must be lowercase SHA-256")
	}
	if !validUTCTime(record.CreatedAt) || !validUTCTime(record.UpdatedAt) || record.UpdatedAt.Before(record.CreatedAt) {
		return fmt.Errorf("record timestamps must be ordered UTC timestamps")
	}
	if record.SettlementTxHash != "" && !validHash(record.SettlementTxHash, false) {
		return fmt.Errorf("invalid settlement transaction hash")
	}
	if record.RequestTxHash != "" && !validHash(record.RequestTxHash, false) {
		return fmt.Errorf("invalid request transaction hash")
	}
	switch record.State {
	case StatePending, StateUncertain:
		if record.InstructionID != "" || record.TerminalStatus != "" || record.ActionResponse != nil || record.SettlementTxHash != "" || record.SettlementVerification != "" {
			return fmt.Errorf("nonterminal record contains terminal fields")
		}
	case StateTerminal:
		if !validHash(record.InstructionID, true) {
			return fmt.Errorf("terminal record requires a non-zero instruction ID")
		}
		if record.TerminalStatus != StatusAuthorized && record.TerminalStatus != StatusDeclined {
			return fmt.Errorf("invalid terminal status")
		}
		if record.ActionResponse == nil {
			return fmt.Errorf("terminal record requires an action response")
		}
		instructionID := common.HexToHash(record.InstructionID)
		if record.ActionResponse.Result.ID != instructionID {
			return fmt.Errorf("action response ID does not match instruction ID")
		}
		if record.TerminalStatus == StatusDeclined && record.ActionResponse.Result.Status != 0 {
			return fmt.Errorf("declined record has non-declined action status")
		}
		if record.TerminalStatus == StatusAuthorized && record.ActionResponse.Result.Status == 0 {
			return fmt.Errorf("authorized record has declined action status")
		}
	default:
		return fmt.Errorf("invalid journal state %q", record.State)
	}
	return nil
}

func validUTCTime(value time.Time) bool {
	return !value.IsZero() && value.Location() == time.UTC
}

func validHash(value string, nonzero bool) bool {
	if len(value) != 66 || !strings.HasPrefix(value, "0x") || strings.ToLower(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value[2:])
	if err != nil || len(decoded) != common.HashLength {
		return false
	}
	return !nonzero || common.BytesToHash(decoded) != (common.Hash{})
}

func (s *Store) Begin(attemptID string, encReq []byte) (BeginResult, error) {
	if err := ValidateAttemptID(attemptID); err != nil {
		return BeginResult{}, err
	}
	digest := sha256.Sum256(encReq)
	digestHex := hex.EncodeToString(digest[:])

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, unavailable := s.unavailable[attemptID]; unavailable {
		return BeginResult{}, ErrUnavailable
	}
	if record, exists := s.records[attemptID]; exists {
		if record.RequestCiphertextSHA256 != digestHex {
			return BeginResult{}, ErrConflict
		}
		disposition := BeginInFlight
		switch record.State {
		case StateTerminal:
			disposition = BeginTerminalReplay
		case StateUncertain:
			disposition = BeginUncertain
		}
		return BeginResult{Disposition: disposition, Record: cloneRecord(record)}, nil
	}
	if err := s.makeRoom(); err != nil {
		return BeginResult{}, err
	}
	now := s.now().UTC()
	record := Record{
		SchemaVersion:           SchemaVersion,
		AttemptID:               attemptID,
		RequestCiphertextSHA256: digestHex,
		CreatedAt:               now,
		UpdatedAt:               now,
		State:                   StatePending,
	}
	if err := s.writeRecord(record); err != nil {
		return BeginResult{}, err
	}
	s.records[attemptID] = record
	return BeginResult{Disposition: BeginNew, Record: cloneRecord(record)}, nil
}

func (s *Store) Complete(attemptID string, update TerminalUpdate) (Record, error) {
	if err := ValidateAttemptID(attemptID); err != nil {
		return Record{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, exists := s.records[attemptID]
	if !exists {
		if _, unavailable := s.unavailable[attemptID]; unavailable {
			return Record{}, ErrUnavailable
		}
		return Record{}, ErrNotFound
	}
	if record.State != StatePending {
		return Record{}, fmt.Errorf("complete attempt in state %s: %w", record.State, ErrConflict)
	}
	record.State = StateTerminal
	record.UpdatedAt = s.now().UTC()
	record.InstructionID = update.InstructionID.Hex()
	if update.RequestTxHash != (common.Hash{}) {
		record.RequestTxHash = update.RequestTxHash.Hex()
	}
	record.TerminalStatus = update.Status
	record.ActionResponse = update.ActionResponse
	if err := validateRecord(attemptID, record); err != nil {
		return Record{}, err
	}
	if err := s.writeRecord(record); err != nil {
		return Record{}, err
	}
	s.records[attemptID] = record
	return cloneRecord(record), nil
}

func (s *Store) MarkUncertain(attemptID string, requestTxHash common.Hash) error {
	if err := ValidateAttemptID(attemptID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, exists := s.records[attemptID]
	if !exists {
		if _, unavailable := s.unavailable[attemptID]; unavailable {
			return ErrUnavailable
		}
		return ErrNotFound
	}
	if record.State != StatePending {
		return fmt.Errorf("mark attempt in state %s uncertain: %w", record.State, ErrConflict)
	}
	record.State = StateUncertain
	record.UpdatedAt = s.now().UTC()
	if requestTxHash != (common.Hash{}) {
		record.RequestTxHash = requestTxHash.Hex()
	}
	if err := validateRecord(attemptID, record); err != nil {
		return err
	}
	if err := s.writeRecord(record); err != nil {
		return err
	}
	s.records[attemptID] = record
	return nil
}

func (s *Store) Get(attemptID string) (Record, error) {
	if err := ValidateAttemptID(attemptID); err != nil {
		return Record{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, unavailable := s.unavailable[attemptID]; unavailable {
		return Record{}, ErrUnavailable
	}
	record, exists := s.records[attemptID]
	if !exists {
		return Record{}, ErrNotFound
	}
	return cloneRecord(record), nil
}

func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := make([]Entry, 0, len(s.records)+len(s.unavailable))
	for attemptID, record := range s.records {
		recordCopy := cloneRecord(record)
		entries = append(entries, Entry{AttemptID: attemptID, Record: &recordCopy})
	}
	for attemptID := range s.unavailable {
		entries = append(entries, Entry{AttemptID: attemptID, Err: ErrUnavailable})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Record == nil || entries[j].Record == nil {
			if entries[i].Record == nil && entries[j].Record != nil {
				return false
			}
			if entries[i].Record != nil && entries[j].Record == nil {
				return true
			}
			return entries[i].AttemptID < entries[j].AttemptID
		}
		if entries[i].Record.CreatedAt.Equal(entries[j].Record.CreatedAt) {
			return entries[i].AttemptID < entries[j].AttemptID
		}
		return entries[i].Record.CreatedAt.Before(entries[j].Record.CreatedAt)
	})
	return entries
}

func (s *Store) makeRoom() error {
	if len(s.records)+len(s.unavailable) < MaxAttempts {
		return nil
	}
	terminals := make([]Record, 0)
	for _, record := range s.records {
		if record.State == StateTerminal {
			terminals = append(terminals, record)
		}
	}
	if len(terminals) == 0 {
		return ErrUnavailable
	}
	sort.Slice(terminals, func(i, j int) bool {
		if terminals[i].CreatedAt.Equal(terminals[j].CreatedAt) {
			return terminals[i].AttemptID < terminals[j].AttemptID
		}
		return terminals[i].CreatedAt.Before(terminals[j].CreatedAt)
	})
	oldest := terminals[0]
	if err := os.Remove(s.recordPath(oldest.AttemptID)); err != nil {
		return fmt.Errorf("remove retained terminal attempt: %w", err)
	}
	if err := syncDirectory(s.dir); err != nil {
		return err
	}
	delete(s.records, oldest.AttemptID)
	return nil
}

func (s *Store) writeRecord(record Record) error {
	if err := validateRecord(record.AttemptID, record); err != nil {
		return err
	}
	path := s.recordPath(record.AttemptID)
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return ErrUnavailable
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("inspect journal record: %w", err)
	}
	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode journal record: %w", err)
	}
	temp, err := os.CreateTemp(s.dir, ".record-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary journal record: %w", err)
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if err := temp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("set journal record mode: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write journal record: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync journal record: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("close journal record: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("install journal record: %w", err)
	}
	return syncDirectory(s.dir)
}

func syncDirectory(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open journal directory for sync: %w", err)
	}
	defer handle.Close()
	if err := handle.Sync(); err != nil {
		return fmt.Errorf("sync journal directory: %w", err)
	}
	return nil
}

func (s *Store) recordPath(attemptID string) string {
	return filepath.Join(s.dir, attemptID+".json")
}

func cloneRecord(record Record) Record {
	if record.ActionResponse == nil {
		return record
	}
	response := *record.ActionResponse
	response.Result.Data = append([]byte(nil), record.ActionResponse.Result.Data...)
	response.Result.AdditionalResultStatus = append([]byte(nil), record.ActionResponse.Result.AdditionalResultStatus...)
	response.Signature = append([]byte(nil), record.ActionResponse.Signature...)
	response.ProxySignature = append([]byte(nil), record.ActionResponse.ProxySignature...)
	record.ActionResponse = &response
	return record
}
