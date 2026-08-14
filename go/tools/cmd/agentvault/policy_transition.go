package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

const (
	policyAcceptanceNotObservable = "NOT OBSERVABLE"
	policyAcceptanceUnknown       = "UNKNOWN"
	policyAcceptanceUnavailable   = "UNAVAILABLE"

	policyTransitionSourcePolicySet = "policy-set"
	policyTransitionSourceDemo      = "demo"
)

type policyAcceptance struct {
	State  string `json:"state"`
	Source string `json:"source,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type policyTransitionMarker struct {
	SchemaVersion int    `json:"schemaVersion"`
	Vault         string `json:"vault"`
	Source        string `json:"source"`
	State         string `json:"state"`
	Detail        string `json:"detail"`
	RecordedAt    string `json:"recordedAt"`
}

func defaultPolicyTransitionPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".agentvault-policy-transition.json"
	}
	return filepath.Join(home, ".agentvault", "policy-transition.json")
}

func writePolicyTransitionUnknown(path string, vault common.Address, source, detail string) error {
	marker := policyTransitionMarker{
		SchemaVersion: 1,
		Vault:         vault.Hex(),
		Source:        source,
		State:         policyAcceptanceUnknown,
		Detail:        detail,
		RecordedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	}
	data, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return fmt.Errorf("encode policy-transition marker: %w", err)
	}
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create policy-transition directory %s: %w", dir, err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".policy-transition-*")
	if err != nil {
		return fmt.Errorf("create policy-transition marker: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("protect policy-transition marker: %w", err)
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("write policy-transition marker: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync policy-transition marker: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close policy-transition marker: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("publish policy-transition marker: %w", err)
	}
	return nil
}

func loadPolicyTransition(path string) (policyTransitionMarker, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return policyTransitionMarker{}, err
	}
	var marker policyTransitionMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		return policyTransitionMarker{}, fmt.Errorf("parse policy-transition marker: %w", err)
	}
	if marker.SchemaVersion != 1 || marker.State != policyAcceptanceUnknown ||
		!common.IsHexAddress(marker.Vault) || marker.Source == "" || strings.TrimSpace(marker.Detail) == "" {
		return policyTransitionMarker{}, fmt.Errorf("parse policy-transition marker: invalid schema")
	}
	return marker, nil
}

func readPolicyAcceptance(path string, vault common.Address) policyAcceptance {
	marker, err := loadPolicyTransition(path)
	if os.IsNotExist(err) {
		return policyAcceptance{State: policyAcceptanceNotObservable}
	}
	if err != nil {
		return policyAcceptance{State: policyAcceptanceUnavailable, Detail: err.Error()}
	}
	markerVault := common.HexToAddress(marker.Vault)
	if markerVault != vault {
		return policyAcceptance{
			State:  policyAcceptanceUnavailable,
			Detail: fmt.Sprintf("policy-transition marker belongs to Vault %s, current Vault is %s", markerVault.Hex(), vault.Hex()),
		}
	}
	return policyAcceptance{State: marker.State, Source: marker.Source, Detail: marker.Detail}
}

func clearPolicyTransition(path string, vault common.Address) error {
	marker, err := loadPolicyTransition(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	markerVault := common.HexToAddress(marker.Vault)
	if markerVault != vault {
		return fmt.Errorf("refuse to clear policy-transition marker for Vault %s while current Vault is %s", markerVault.Hex(), vault.Hex())
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove policy-transition marker: %w", err)
	}
	return nil
}

func reconcilePolicySetMarker(path string, vault common.Address, ps *chainPolicySetter, runErr error) error {
	if runErr == nil {
		return clearPolicyTransition(path, vault)
	}
	if ps == nil || !ps.submitted {
		return nil
	}
	detail := "policy transaction was submitted, but enclave policy acceptance is unknown"
	if ps.instructionID != (common.Hash{}) {
		detail = fmt.Sprintf("instruction %s was submitted, but enclave policy acceptance is unknown", ps.instructionID.Hex())
	} else if ps.txHash != (common.Hash{}) {
		detail = fmt.Sprintf("policy transaction %s was submitted, but its receipt or enclave policy acceptance is unknown", ps.txHash.Hex())
	}
	return writePolicyTransitionUnknown(path, vault, policyTransitionSourcePolicySet, detail)
}
