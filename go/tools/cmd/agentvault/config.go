package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Instance is a developer's own run-your-own AgentVault instance: the
// deployed contract addresses and service endpoints this CLI operates
// against. It is loaded from and saved to a local JSON config file — by
// default ~/.agentvault/instance.json, or ./.agentvault.json if $HOME can't
// be resolved (see defaultInstancePath).
//
// Deliberately absent: any signing key or bearer secret. Those come from
// the environment (DEPLOYMENT_PRIVATE_KEY for the Owner/deploy key,
// AGENTVAULT_RELAY_KEY for the gateway's gas-only relay key — see
// docs/MCP_SERVER.md), never from this file, so the config is safe to
// print, commit to a personal dotfiles repo, or hand to `agentvault
// doctor` without leaking anything.
type Instance struct {
	RPCURL     string `json:"rpcUrl"`
	ProxyURL   string `json:"proxyUrl"`
	GatewayURL string `json:"gatewayUrl"`
	ServerURL  string `json:"serverUrl"`

	Vault         string `json:"vault"`
	USDT0         string `json:"usdt0"`
	Facilitator   string `json:"facilitator"`
	ActiveMachine string `json:"activeMachine"`

	Network      string `json:"network"`
	Scheme       string `json:"scheme"`
	TokenName    string `json:"tokenName"`
	TokenVersion string `json:"tokenVersion"`

	ChainID int64 `json:"chainId"`
}

// defaultInstancePath returns the default Instance config file location:
// ~/.agentvault/instance.json. If $HOME can't be resolved (a minimal
// container/CI environment with no home directory), it falls back to
// ./.agentvault.json in the current working directory instead of failing
// outright.
func defaultInstancePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".agentvault.json"
	}
	return filepath.Join(home, ".agentvault", "instance.json")
}

// LoadInstance reads and parses the Instance config at path. A missing file
// is reported as a clear, specific problem statement naming the path —
// rather than surfacing the bare os.ErrNotExist a first-time developer has
// no way to act on: the file not existing yet is the *expected* state
// before their first 'agentvault up', not a surprising failure.
//
// Deliberately PLAIN: no embedded "Fix: ..." of its own. ONB-02's
// fix-naming is the CALLER's job via failWith(problem, fix) — every caller
// in this package already does exactly that (e.g. runFundCmd/
// runPolicySetCmd in owner.go both call
// failWith(err.Error(), "run 'agentvault up' first")). An earlier version
// of this message embedded "Fix: run 'agentvault up' first" itself, so
// routing it through failWith printed the fix TWICE ("...Fix: run
// 'agentvault up' first. Fix: run 'agentvault up' first") — fixed by
// making LoadInstance state only the problem and trusting callers to
// supply the one fix that actually prints.
func LoadInstance(path string) (Instance, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Instance{}, fmt.Errorf("no instance config at %s", path)
		}
		return Instance{}, fmt.Errorf("read instance config %s: %w", path, err)
	}
	var inst Instance
	if err := json.Unmarshal(data, &inst); err != nil {
		return Instance{}, fmt.Errorf("parse instance config %s: %w", path, err)
	}
	return inst, nil
}

// Save writes i to path as indented JSON, creating the parent directory
// (e.g. ~/.agentvault/) if it doesn't exist yet — the common case on a
// developer's first 'agentvault up'. File permissions are kept
// owner-only (0600 file, 0700 dir): the config holds no secrets today, but
// it does hold live contract addresses and endpoints an Owner would not
// want world-readable.
func (i Instance) Save(path string) error {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create config directory %s: %w", dir, err)
		}
	}
	data, err := json.MarshalIndent(i, "", "  ")
	if err != nil {
		return fmt.Errorf("encode instance config: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write instance config %s: %w", path, err)
	}
	return nil
}
