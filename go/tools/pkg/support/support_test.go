package support

import (
	"encoding/hex"
	stderrors "errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/crypto"
	"sign-extension/tools/pkg/configs"
)

func captureDefaultPrivateKeyStderr(t *testing.T, run func()) string {
	t.Helper()
	original := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = writer
	defer func() { os.Stderr = original }()
	run()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func unsetDefaultPrivateKeyForTest(t *testing.T) {
	t.Helper()
	original, existed := os.LookupEnv("DEPLOYMENT_PRIVATE_KEY")
	if err := os.Unsetenv("DEPLOYMENT_PRIVATE_KEY"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("DEPLOYMENT_PRIVATE_KEY", original)
			return
		}
		_ = os.Unsetenv("DEPLOYMENT_PRIVATE_KEY")
	})
}

func TestDefaultPrivateKey_AmbientKeySkipsMissingDotEnvWarning(t *testing.T) {
	t.Chdir(t.TempDir())
	keyHex := strings.Repeat("1", 64)
	t.Setenv("DEPLOYMENT_PRIVATE_KEY", keyHex)

	var gotHex string
	output := captureDefaultPrivateKeyStderr(t, func() {
		key, err := DefaultPrivateKey()
		if err != nil {
			t.Fatalf("DefaultPrivateKey: %v", err)
		}
		gotHex = hex.EncodeToString(crypto.FromECDSA(key))
	})
	if gotHex != keyHex {
		t.Fatalf("key = %s, want ambient key %s", gotHex, keyHex)
	}
	if strings.Contains(output, "Error loading .env") {
		t.Fatalf("valid ambient key still attempted noisy .env loading:\n%s", output)
	}
}

func TestDefaultPrivateKey_LoadsDotEnvWhenAmbientKeyMissing(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	unsetDefaultPrivateKeyForTest(t)
	keyHex := strings.Repeat("2", 64)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DEPLOYMENT_PRIVATE_KEY="+keyHex+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := DefaultPrivateKey()
	if err != nil {
		t.Fatalf("DefaultPrivateKey: %v", err)
	}
	if got := hex.EncodeToString(crypto.FromECDSA(key)); got != keyHex {
		t.Fatalf("key = %s, want .env key %s", got, keyHex)
	}
}

func TestDefaultPrivateKey_NoKeyPreservesExplicitHardhatFallback(t *testing.T) {
	t.Chdir(t.TempDir())
	unsetDefaultPrivateKeyForTest(t)

	var gotIsFallback bool
	output := captureDefaultPrivateKeyStderr(t, func() {
		key, err := DefaultPrivateKey()
		if err != nil {
			t.Fatalf("DefaultPrivateKey: %v", err)
		}
		gotIsFallback = key == configs.PrvWithFunds
	})
	if !gotIsFallback {
		t.Fatal("missing key did not retain the explicit Hardhat development fallback")
	}
	for _, want := range []string{"using hardcoded Hardhat dev key", "only has funds on local devnets"} {
		if !strings.Contains(output, want) {
			t.Errorf("fallback warning missing %q:\n%s", want, output)
		}
	}
}

// mockDataError implements the ErrorData() interface used by go-ethereum
// JSON-RPC error types.
type mockDataError struct {
	msg  string
	data interface{}
}

func (e *mockDataError) Error() string          { return e.msg }
func (e *mockDataError) ErrorData() interface{} { return e.data }

// makeRevertHex creates valid ABI-encoded Error(string) revert data as hex.
func makeRevertHex(msg string) string {
	selector := crypto.Keccak256([]byte("Error(string)"))[:4]
	stringTy, _ := abi.NewType("string", "", nil)
	args := abi.Arguments{{Type: stringTy}}
	encoded, _ := args.Pack(msg)
	return hex.EncodeToString(append(selector, encoded...))
}

// --- decodeRevertFromError tests ---

func TestDecodeRevertFromError_StandardRevert(t *testing.T) {
	revertHex := "0x" + makeRevertHex("Extension ID already set.")
	err := &mockDataError{
		msg:  "execution reverted",
		data: revertHex,
	}
	result := decodeRevertFromError(err)
	if result != "Extension ID already set." {
		t.Errorf("expected %q, got %q", "Extension ID already set.", result)
	}
}

func TestDecodeRevertFromError_NoPrefix(t *testing.T) {
	revertHex := makeRevertHex("Extension ID not found.")
	err := &mockDataError{
		msg:  "execution reverted",
		data: revertHex,
	}
	result := decodeRevertFromError(err)
	if result != "Extension ID not found." {
		t.Errorf("expected %q, got %q", "Extension ID not found.", result)
	}
}

func TestDecodeRevertFromError_NoInterface(t *testing.T) {
	result := decodeRevertFromError(stderrors.New("plain error without ErrorData"))
	if result != "" {
		t.Errorf("expected empty string for plain error, got %q", result)
	}
}

func TestDecodeRevertFromError_InvalidHex(t *testing.T) {
	err := &mockDataError{
		msg:  "execution reverted",
		data: "zzzz-not-hex",
	}
	result := decodeRevertFromError(err)
	if result != "" {
		t.Errorf("expected empty string for invalid hex, got %q", result)
	}
}

func TestDecodeRevertFromError_ShortData(t *testing.T) {
	// Only 2 bytes — too short for ABI selector
	err := &mockDataError{
		msg:  "execution reverted",
		data: "0x1234",
	}
	result := decodeRevertFromError(err)
	if result != "" {
		t.Errorf("expected empty string for short data, got %q", result)
	}
}

func TestDecodeRevertFromError_NilData(t *testing.T) {
	err := &mockDataError{
		msg:  "execution reverted",
		data: nil,
	}
	result := decodeRevertFromError(err)
	if result != "" {
		t.Errorf("expected empty string for nil data, got %q", result)
	}
}

func TestDecodeRevertFromError_NonStringData(t *testing.T) {
	err := &mockDataError{
		msg:  "execution reverted",
		data: 12345,
	}
	result := decodeRevertFromError(err)
	if result != "" {
		t.Errorf("expected empty string for non-string data, got %q", result)
	}
}

func TestDecodeRevertFromError_WrongSelector(t *testing.T) {
	// Valid hex, 4+ bytes, but wrong selector (not Error(string))
	err := &mockDataError{
		msg:  "execution reverted",
		data: "0xdeadbeef00000000000000000000000000000000000000000000000000000000",
	}
	result := decodeRevertFromError(err)
	// decodeRevertFromError only tries abi.UnpackRevert which requires the Error(string) selector.
	// Wrong selector → UnpackRevert fails → returns ""
	if result != "" {
		t.Errorf("expected empty string for wrong selector, got %q", result)
	}
}

func TestDecodeRevertFromError_WrappedDataError(t *testing.T) {
	revertHex := "0x" + makeRevertHex("insufficient funds")
	innerErr := &mockDataError{
		msg:  "execution reverted",
		data: revertHex,
	}
	wrappedErr := stderrors.Join(stderrors.New("outer"), innerErr)
	result := decodeRevertFromError(wrappedErr)
	if result != "insufficient funds" {
		t.Errorf("expected %q, got %q", "insufficient funds", result)
	}
}

func TestDecodeRevertFromError_AllContractReverts(t *testing.T) {
	reverts := []string{
		"TeeExtensionRegistry cannot be zero address",
		"TeeMachineRegistry cannot be zero address",
		"TeeExtensionRegistry has no code",
		"TeeMachineRegistry has no code",
		"Extension ID already set.",
		"Extension ID not found.",
		"Extension ID is not set.",
	}

	for _, msg := range reverts {
		t.Run(msg, func(t *testing.T) {
			revertHex := "0x" + makeRevertHex(msg)
			err := &mockDataError{
				msg:  "execution reverted",
				data: revertHex,
			}
			result := decodeRevertFromError(err)
			if result != msg {
				t.Errorf("expected %q, got %q", msg, result)
			}
		})
	}
}
