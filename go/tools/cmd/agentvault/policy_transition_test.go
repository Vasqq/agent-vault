package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestPolicyTransitionMarker_AtomicModeReadAndClear(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "policy-transition.json")
	vault := common.HexToAddress("0x1111111111111111111111111111111111111111")
	if err := writePolicyTransitionUnknown(path, vault, policyTransitionSourcePolicySet, "instruction 0xabc: acceptance result unavailable"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("atomic write left unexpected files: %v", entries)
	}
	acceptance := readPolicyAcceptance(path, vault)
	if acceptance.State != policyAcceptanceUnknown || acceptance.Source != policyTransitionSourcePolicySet || !strings.Contains(acceptance.Detail, "0xabc") {
		t.Fatalf("acceptance = %+v", acceptance)
	}
	if err := clearPolicyTransition(path, vault); err != nil {
		t.Fatal(err)
	}
	if got := readPolicyAcceptance(path, vault); got.State != policyAcceptanceNotObservable {
		t.Fatalf("after clear = %+v, want NOT OBSERVABLE", got)
	}
}

func TestPolicyTransitionMarker_CorruptAndVaultMismatchUnavailable(t *testing.T) {
	t.Run("corrupt", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		got := readPolicyAcceptance(path, common.HexToAddress("0x1111111111111111111111111111111111111111"))
		if got.State != policyAcceptanceUnavailable || !strings.Contains(got.Detail, "parse") {
			t.Fatalf("corrupt marker = %+v", got)
		}
	})

	t.Run("different Vault is never applied", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		markerVault := common.HexToAddress("0x1111111111111111111111111111111111111111")
		currentVault := common.HexToAddress("0x2222222222222222222222222222222222222222")
		if err := writePolicyTransitionUnknown(path, markerVault, policyTransitionSourceDemo, "demo may have changed policy"); err != nil {
			t.Fatal(err)
		}
		got := readPolicyAcceptance(path, currentVault)
		if got.State != policyAcceptanceUnavailable || !strings.Contains(got.Detail, markerVault.Hex()) || !strings.Contains(got.Detail, currentVault.Hex()) {
			t.Fatalf("mismatched marker = %+v", got)
		}
		if err := clearPolicyTransition(path, currentVault); err == nil {
			t.Fatal("clear for a different Vault succeeded; stale evidence must be preserved")
		}
	})
}

func TestPolicySetMarker_SubmittedFailureVersusPresubmitAndSuccess(t *testing.T) {
	vault := common.HexToAddress("0x1111111111111111111111111111111111111111")
	t.Run("submitted later failure records unknown", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		ps := &chainPolicySetter{submitted: true, instructionID: common.HexToHash("0xabc")}
		if err := reconcilePolicySetMarker(path, vault, ps, assertError("poll failed")); err != nil {
			t.Fatal(err)
		}
		got := readPolicyAcceptance(path, vault)
		if got.State != policyAcceptanceUnknown || !strings.Contains(got.Detail, ps.instructionID.Hex()) {
			t.Fatalf("marker = %+v", got)
		}
	})

	t.Run("broadcast awaiting receipt records transaction", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		ps := &chainPolicySetter{submitted: true, txHash: common.HexToHash("0xdef")}
		if err := reconcilePolicySetMarker(path, vault, ps, assertError("receipt wait timed out")); err != nil {
			t.Fatal(err)
		}
		got := readPolicyAcceptance(path, vault)
		if got.State != policyAcceptanceUnknown || !strings.Contains(got.Detail, ps.txHash.Hex()) {
			t.Fatalf("marker = %+v", got)
		}
	})

	t.Run("presubmit failure records nothing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		if err := reconcilePolicySetMarker(path, vault, &chainPolicySetter{}, assertError("preflight failed")); err != nil {
			t.Fatal(err)
		}
		if got := readPolicyAcceptance(path, vault); got.State != policyAcceptanceNotObservable {
			t.Fatalf("marker = %+v, want no marker", got)
		}
	})

	t.Run("success clears matching unknown", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy-transition.json")
		if err := writePolicyTransitionUnknown(path, vault, policyTransitionSourcePolicySet, "old unknown"); err != nil {
			t.Fatal(err)
		}
		if err := reconcilePolicySetMarker(path, vault, &chainPolicySetter{submitted: true}, nil); err != nil {
			t.Fatal(err)
		}
		if got := readPolicyAcceptance(path, vault); got.State != policyAcceptanceNotObservable {
			t.Fatalf("marker = %+v, want cleared", got)
		}
	})
}

type markerTestError string

func (e markerTestError) Error() string { return string(e) }
func assertError(s string) error        { return markerTestError(s) }
