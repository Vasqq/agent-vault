// health.go is Task 3 of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// 'agentvault status' (ONB-09) and 'agentvault doctor' (ONB-10) — the two
// commands that turn today's SILENT failures (a stuck enclave epoch, an
// unfunded Vault, a down proxy) into a report that names the fault and the
// exact command that fixes it (ONB-02).
//
// Both commands are read-only — no signing key, no chain transaction, no
// enclave instruction. That is a deliberate departure from owner.go's
// pattern (fund/policy set both dial through newOwnerChainHandle, which
// requires DEPLOYMENT_PRIVATE_KEY): a developer running 'agentvault doctor'
// to find out why something is broken should not ALSO need their signing
// key configured just to read chain state. newChainHealthReader dials the
// chain directly (ethclient.Dial, no key) — mirrors
// go/tools/pkg/agentpay's own New/boundChainReader, which reads the exact
// same four view methods for the same reason.
//
// The chain reads themselves invent nothing new: activeMachine/paused/
// policyEpoch (Vault) and balanceOf (token) are the same four reads
// go/tools/cmd/x402-demo/main.go's dashboard section makes and
// go/tools/pkg/agentpay/agentpay.go's chainReader already wraps.
//
// --- Fix (live validation against the real Coston2 enclave) ---------------
// An earlier version of this file read the Enclave proxy's GET /state for
// two things: a reachability signal, and the enclave's in-memory
// policyLoaded/policyEpoch (for status's enclave fields and doctor's
// epoch-drift check). That was WRONG. Live validation confirmed, three
// ways: (1) against the real proxy, GET /info -> 200 but GET /state -> 404;
// (2) the architecture doc (§T) states "the ext-proxy is externally
// read-only (GET /info, GET /action/result/{id})" — /state is never in that
// list; (3) /state is the enclave's own LOCALHOST-only endpoint INSIDE the
// TEE (ENC-19) — it answers the enclave process itself, not requests
// arriving through the external ext-proxy. Against a healthy, reachable
// enclave, the old code always saw its own GET /state 404 and reported
// "proxy reachable: false" / doctor's "enclave/proxy not reachable" — a
// false alarm on every healthy instance — and the epoch-drift comparison
// could never fire at all (there was never a real enclave epoch to compare
// against).
//
// The fix: reachability is now GET /info via the proven fccutils.TeeInfo
// helper (the exact call owner.go's runPolicySet already makes for the same
// endpoint) — reachable = TeeInfo succeeds. There is no substitute for the
// removed enclave-value reads: the enclave's in-memory policyLoaded/
// policyEpoch are not observable from outside the TEE at all, by design, so
// status no longer reports them and doctor no longer performs a live
// epoch-drift COMPARISON — it prints an always-present guidance note
// instead (epochDriftGuidance). See task-3-report.md's "Fix" section for
// the full incident writeup.
package main

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"sign-extension/tools/pkg/fccutils"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"

	"github.com/spf13/cobra"
)

// --- the healthReader seam ---------------------------------------------

// healthReader is the on-chain + proxy read surface 'status' and 'doctor'
// both need. Production (chainHealthReader) dials the chain directly and
// calls the proxy over HTTP; tests inject a fake — mirrors
// go/tools/pkg/agentpay's chainReader/fakeReader seam (agentpay_test.go).
type healthReader interface {
	ActiveMachine(ctx context.Context) (common.Address, error)
	Paused(ctx context.Context) (bool, error)
	PolicyEpoch(ctx context.Context) (uint64, error)
	VaultBalance(ctx context.Context) (*big.Int, error)
	// ProxyReachable reports whether the Enclave proxy answered a GET
	// /info — the only externally-observable reachability signal (see this
	// file's header comment for why GET /state cannot be used here at
	// all). Never fabricated as true when the proxy is actually down.
	ProxyReachable(ctx context.Context) bool
}

// healthVaultABI/healthTokenABI expose only the view methods status/doctor
// need — the same reads go/tools/cmd/x402-demo's dashboard section and
// go/tools/pkg/agentpay's chainReader already make against the identical
// Vault/token contracts.
const healthVaultABI = `[
 {"type":"function","name":"activeMachine","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"address"}]},
 {"type":"function","name":"paused","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"bool"}]},
 {"type":"function","name":"policyEpoch","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint64"}]}
]`

const healthTokenABI = `[
 {"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"name":"a","type":"address"}],"outputs":[{"name":"","type":"uint256"}]}
]`

// chainHealthReader is the production healthReader: read-only, no signing
// key (see this file's header comment for why that's a deliberate
// departure from owner.go's newOwnerChainHandle).
type chainHealthReader struct {
	vaultC   *bind.BoundContract
	tokenC   *bind.BoundContract
	vault    common.Address
	proxyURL string
}

func newChainHealthReader(inst Instance) (*chainHealthReader, error) {
	rpc, err := ethclient.Dial(inst.RPCURL)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", inst.RPCURL, err)
	}
	vAbi, err := abi.JSON(strings.NewReader(healthVaultABI))
	if err != nil {
		return nil, fmt.Errorf("internal: parse vault ABI: %w", err)
	}
	tAbi, err := abi.JSON(strings.NewReader(healthTokenABI))
	if err != nil {
		return nil, fmt.Errorf("internal: parse token ABI: %w", err)
	}
	vault := common.HexToAddress(inst.Vault)
	return &chainHealthReader{
		vaultC:   bind.NewBoundContract(vault, vAbi, rpc, rpc, rpc),
		tokenC:   bind.NewBoundContract(common.HexToAddress(inst.USDT0), tAbi, rpc, rpc, rpc),
		vault:    vault,
		proxyURL: inst.ProxyURL,
	}, nil
}

func (r *chainHealthReader) ActiveMachine(ctx context.Context) (common.Address, error) {
	var out []interface{}
	if err := r.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "activeMachine"); err != nil {
		return common.Address{}, err
	}
	return out[0].(common.Address), nil
}

func (r *chainHealthReader) Paused(ctx context.Context) (bool, error) {
	var out []interface{}
	if err := r.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "paused"); err != nil {
		return false, err
	}
	return out[0].(bool), nil
}

func (r *chainHealthReader) PolicyEpoch(ctx context.Context) (uint64, error) {
	var out []interface{}
	if err := r.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "policyEpoch"); err != nil {
		return 0, err
	}
	return out[0].(uint64), nil
}

func (r *chainHealthReader) VaultBalance(ctx context.Context) (*big.Int, error) {
	var out []interface{}
	if err := r.tokenC.Call(&bind.CallOpts{Context: ctx}, &out, "balanceOf", r.vault); err != nil {
		return nil, err
	}
	return out[0].(*big.Int), nil
}

// ProxyReachable reports whether the Enclave proxy answered a GET /info —
// reuses the proven fccutils.TeeInfo helper (the exact call owner.go's
// runPolicySet already makes against the same endpoint) rather than GET
// /state. See this file's header comment for the live-validation finding
// that proved /state cannot be read through the external ext-proxy at all.
// ctx is accepted for interface consistency with this file's other
// healthReader methods; fccutils.TeeInfo itself has no context parameter to
// thread it through today.
func (r *chainHealthReader) ProxyReachable(ctx context.Context) bool {
	_, err := fccutils.TeeInfo(r.proxyURL)
	return err == nil
}

// --- status (ONB-09) ---------------------------------------------------

// statusReport is 'agentvault status'`s entire output. Each independent
// chain value is pointer-valued so an unavailable read marshals as null,
// never a guessed zero/false; Unavailable names the failed field and cause.
// ProxyReachable is concrete because GET /info either answered or it didn't.
//
// Deliberately ABSENT: policyLoaded and the enclave's own in-memory
// policyEpoch. An earlier version of this struct carried both, read from
// the proxy's GET /state — but live validation against the real Coston2
// enclave proved /state is unreachable from outside the TEE at all (see
// this file's header comment). There is no way to read the enclave's
// in-memory policy state from outside the TEE, so there is nothing here to
// mark available/unavailable — the fields simply cannot exist on this
// struct.
type statusReport struct {
	Scope              string            `json:"scope"`
	PolicyAcceptance   policyAcceptance  `json:"policyAcceptance"`
	ProxyReachable     bool              `json:"proxyReachable"`
	VaultBalanceAtomic *string           `json:"vaultBalanceAtomic"`
	PolicyEpoch        *uint64           `json:"policyEpoch"`
	ActiveMachine      *string           `json:"activeMachine"`
	Paused             *bool             `json:"paused"`
	Unavailable        map[string]string `json:"unavailable,omitempty"`
}

func (r statusReport) String() string {
	balance, epoch, machine, paused := "unavailable", "unavailable", "unavailable", "unavailable"
	if r.VaultBalanceAtomic != nil {
		balance = *r.VaultBalanceAtomic
	}
	if r.PolicyEpoch != nil {
		epoch = fmt.Sprintf("%d", *r.PolicyEpoch)
	}
	if r.ActiveMachine != nil {
		machine = *r.ActiveMachine
	}
	if r.Paused != nil {
		paused = fmt.Sprintf("%t", *r.Paused)
	}
	return fmt.Sprintf(
		"scope:                  %s\n"+
			"policyAcceptance:       %s\n"+
			"proxy reachable:        %t\n"+
			"vaultBalanceAtomic:     %s\n"+
			"policyEpoch:            %s\n"+
			"activeMachine:          %s\n"+
			"paused:                 %s",
		r.Scope, formatPolicyAcceptance(r.PolicyAcceptance), r.ProxyReachable, balance, epoch, machine, paused,
	)
}

const externalHealthScope = "basic externally observable state; cannot prove enclave policy acceptance"

func formatPolicyAcceptance(a policyAcceptance) string {
	value := a.State
	if a.Source != "" {
		value += " (" + a.Source + ")"
	}
	if a.Detail != "" {
		value += ": " + a.Detail
	}
	return value
}

// runStatus reads all four chain fields independently. It returns the full
// partial report plus an error after every read has been attempted.
func runStatus(ctx context.Context, hr healthReader, inst Instance) (statusReport, error) {
	report := statusReport{
		Scope:            externalHealthScope,
		PolicyAcceptance: policyAcceptance{State: policyAcceptanceNotObservable},
		ProxyReachable:   hr.ProxyReachable(ctx),
	}
	var failures []string
	balance, err := hr.VaultBalance(ctx)
	if err != nil || balance == nil {
		if err == nil {
			err = fmt.Errorf("reader returned nil balance")
		}
		if report.Unavailable == nil {
			report.Unavailable = make(map[string]string)
		}
		report.Unavailable["vaultBalanceAtomic"] = err.Error()
		failures = append(failures, fmt.Sprintf("vaultBalanceAtomic: %v", err))
	} else {
		value := balance.String()
		report.VaultBalanceAtomic = &value
	}
	epoch, err := hr.PolicyEpoch(ctx)
	if err != nil {
		if report.Unavailable == nil {
			report.Unavailable = make(map[string]string)
		}
		report.Unavailable["policyEpoch"] = err.Error()
		failures = append(failures, fmt.Sprintf("policyEpoch: %v", err))
	} else {
		report.PolicyEpoch = &epoch
	}
	machine, err := hr.ActiveMachine(ctx)
	if err != nil {
		if report.Unavailable == nil {
			report.Unavailable = make(map[string]string)
		}
		report.Unavailable["activeMachine"] = err.Error()
		failures = append(failures, fmt.Sprintf("activeMachine: %v", err))
	} else {
		value := machine.Hex()
		report.ActiveMachine = &value
	}
	paused, err := hr.Paused(ctx)
	if err != nil {
		if report.Unavailable == nil {
			report.Unavailable = make(map[string]string)
		}
		report.Unavailable["paused"] = err.Error()
		failures = append(failures, fmt.Sprintf("paused: %v", err))
	} else {
		report.Paused = &paused
	}
	if len(failures) > 0 {
		return report, fmt.Errorf("chain fields unavailable: %s", strings.Join(failures, "; "))
	}
	return report, nil
}

func runStatusWithPolicyMarker(ctx context.Context, hr healthReader, inst Instance, markerPath string) (statusReport, error) {
	report, runErr := runStatus(ctx, hr, inst)
	report.PolicyAcceptance = readPolicyAcceptance(markerPath, common.HexToAddress(inst.Vault))
	if report.PolicyAcceptance.State == policyAcceptanceUnavailable {
		markerErr := fmt.Errorf("policy acceptance unavailable: %s", report.PolicyAcceptance.Detail)
		if runErr != nil {
			return report, fmt.Errorf("%v; %w", runErr, markerErr)
		}
		return report, markerErr
	}
	return report, runErr
}

func emitStatus(ctx context.Context, hr healthReader, inst Instance) error {
	report, err := runStatus(ctx, hr, inst)
	emit(report)
	return err
}

func runStatusCmd(cmd *cobra.Command, args []string) error {
	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}
	hr, err := newChainHealthReader(inst)
	if err != nil {
		failWith(fmt.Sprintf("connect to chain: %v", err), "check Instance.RPCURL, or re-run 'agentvault up'")
		return nil
	}
	report, err := runStatusWithPolicyMarker(cmd.Context(), hr, inst, defaultPolicyTransitionPath())
	emit(report)
	if err != nil {
		failWith(fmt.Sprintf("status: %v", err), "check the chain RPC is reachable; run 'agentvault doctor' for a fuller diagnosis")
		return nil
	}
	return nil
}

// --- doctor (ONB-10) ----------------------------------------------------

// doctorCheck is one named diagnostic: OK, or a problem statement paired
// with the exact command that fixes it (ONB-02). Problem/Fix are empty
// (and omitted from --json) when OK is true.
type doctorCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Problem string `json:"problem,omitempty"`
	Fix     string `json:"fix,omitempty"`
}

// epochDriftGuidance is doctor's always-present, informational note — NOT a
// pass/fail check. A live comparison of the enclave's in-memory policyEpoch
// against the Vault's own on-chain policyEpoch() would be the ideal way to
// catch this project's classic silent failure (the enclave holds
// policyEpoch in memory; after a restart it can fall behind, and every
// payment then declines with no error anywhere) — but that in-memory value
// is not observable from outside the TEE at all (see this file's header
// comment), so no live check can perform that comparison. This note is the
// next best thing: a standing reminder of the one symptom that means this
// exact failure is happening, and the fix.
const epochDriftGuidance = "Note: external checks cannot prove enclave policy acceptance. After a restart or a failed/timed-out policy update, if payments decline, inspect the transition warning and re-run 'agentvault policy set' only after reconciling the retained instance."

// doctorReport is 'agentvault doctor'`s entire output: every check that
// ran, a top-level OK for a --json consumer that only wants a pass/fail
// signal, and the always-present Guidance note.
type doctorReport struct {
	OK               bool             `json:"ok"`
	Scope            string           `json:"scope"`
	PolicyAcceptance policyAcceptance `json:"policyAcceptance"`
	Checks           []doctorCheck    `json:"checks"`
	Guidance         string           `json:"guidance"`
}

func (r doctorReport) String() string {
	var b strings.Builder
	if r.OK {
		b.WriteString("agentvault doctor: basic externally observable checks OK\n")
	} else {
		b.WriteString("agentvault doctor: issues found\n")
	}
	fmt.Fprintf(&b, "scope: %s\n", r.Scope)
	fmt.Fprintf(&b, "policyAcceptance: %s\n", formatPolicyAcceptance(r.PolicyAcceptance))
	for _, c := range r.Checks {
		mark := "OK  "
		if !c.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "[%s] %s\n", mark, c.Name)
		if !c.OK {
			fmt.Fprintf(&b, "     problem: %s\n", c.Problem)
			fmt.Fprintf(&b, "     fix:     %s\n", c.Fix)
		}
	}
	if r.Guidance != "" {
		fmt.Fprintf(&b, "%s\n", r.Guidance)
	}
	return strings.TrimRight(b.String(), "\n")
}

// checkConfig is doctor's first check, and the only one that runs before
// any chain/proxy call is attempted: an incomplete Instance would make
// every OTHER check's failure ambiguous ("is the chain down, or did we
// never have an address to call?"). loadErr is LoadInstance's own error
// (non-nil when the config file is missing entirely); inst is whatever
// LoadInstance returned (the zero Instance on error). Covers both halves
// of ONB-10's "incomplete/missing config": missing (loadErr != nil) and
// incomplete (loaded fine, but a field this command needs is blank).
func checkConfig(inst Instance, loadErr error) doctorCheck {
	const name = "instance config"
	if loadErr != nil {
		return doctorCheck{Name: name, OK: false, Problem: loadErr.Error(), Fix: "run 'agentvault up'"}
	}
	var missing []string
	if inst.RPCURL == "" {
		missing = append(missing, "rpcUrl")
	}
	if inst.ProxyURL == "" {
		missing = append(missing, "proxyUrl")
	}
	if inst.Vault == "" {
		missing = append(missing, "vault")
	}
	if inst.USDT0 == "" {
		missing = append(missing, "usdt0")
	}
	if len(missing) > 0 {
		return doctorCheck{
			Name: name, OK: false,
			Problem: fmt.Sprintf("instance config is incomplete (missing %s)", strings.Join(missing, ", ")),
			Fix:     "run 'agentvault up'",
		}
	}
	return doctorCheck{Name: name, OK: true}
}

// checkEnclaveReachable is doctor's second check: GET /info either answered
// or it didn't. ok is hr.ProxyReachable's own return value.
func checkEnclaveReachable(proxyURL string, ok bool) doctorCheck {
	const name = "enclave/proxy reachability"
	if !ok {
		return doctorCheck{
			Name: name, OK: false,
			Problem: fmt.Sprintf("enclave/proxy not reachable at %s", proxyURL),
			Fix:     "run 'agentvault up' (or check your tunnel)",
		}
	}
	return doctorCheck{Name: name, OK: true}
}

// checkFunded is doctor's third check: an empty Vault is the single most
// common reason a fresh 'agentvault up' looks broken to a first-time
// developer.
func checkFunded(balance *big.Int) doctorCheck {
	const name = "Vault funding"
	if balance == nil || balance.Sign() == 0 {
		return doctorCheck{
			Name: name, OK: false,
			Problem: "Vault is unfunded (balance 0)",
			Fix:     "run 'agentvault fund <amount>'",
		}
	}
	return doctorCheck{Name: name, OK: true}
}

// runDoctor is ONB-10's orchestration: run every check that is safely
// computable and return the full report, plus a non-nil error iff at least
// one check failed (the caller — runDoctorCmd — uses that to exit
// non-zero). It does NOT fail fast on an individual check's fault — the
// whole point of 'doctor' is to name every problem at once, not stop at the
// first one — but it DOES stop early on a structural failure that makes
// further checks meaningless: an incomplete config (no addresses to call)
// or a hard chain-read error (the RPC itself is unreachable — a different,
// more fundamental problem than "the proxy is down"). Guidance
// (epochDriftGuidance) is always attached, on every path, including the
// early-return ones — it's a standing note, not conditioned on any check.
//
// There is deliberately no live epoch-drift CHECK anymore. See
// epochDriftGuidance's doc comment and this file's header comment for why:
// the enclave's in-memory policyEpoch cannot be read from outside the TEE
// at all, so no live comparison against it is possible.
func runDoctor(ctx context.Context, hr healthReader, inst Instance, loadErr error) (doctorReport, error) {
	base := doctorReport{
		Scope: externalHealthScope, PolicyAcceptance: policyAcceptance{State: policyAcceptanceNotObservable},
		Guidance: epochDriftGuidance,
	}
	cfgCheck := checkConfig(inst, loadErr)
	checks := []doctorCheck{cfgCheck}
	if !cfgCheck.OK {
		base.Checks = checks
		return base, fmt.Errorf("%s", cfgCheck.Problem)
	}

	checks = append(checks, checkEnclaveReachable(inst.ProxyURL, hr.ProxyReachable(ctx)))

	balance, err := hr.VaultBalance(ctx)
	if err != nil {
		base.Checks = checks
		return base, fmt.Errorf("read Vault balance: %w", err)
	}
	checks = append(checks, checkFunded(balance))

	nFailed := 0
	for _, c := range checks {
		if !c.OK {
			nFailed++
		}
	}
	report := base
	report.OK = nFailed == 0
	report.Checks = checks
	if nFailed > 0 {
		return report, fmt.Errorf("%d check(s) failed", nFailed)
	}
	return report, nil
}

func runDoctorWithPolicyMarker(ctx context.Context, hr healthReader, inst Instance, loadErr error, markerPath string) (doctorReport, error) {
	report, runErr := runDoctor(ctx, hr, inst, loadErr)
	if loadErr != nil || !common.IsHexAddress(inst.Vault) {
		return report, runErr
	}
	report.PolicyAcceptance = readPolicyAcceptance(markerPath, common.HexToAddress(inst.Vault))
	if report.PolicyAcceptance.State == policyAcceptanceNotObservable {
		return report, runErr
	}
	check := doctorCheck{
		Name: "policy acceptance", OK: false,
		Problem: formatPolicyAcceptance(report.PolicyAcceptance),
		Fix:     "reconcile the retained Vault and policy instruction before retrying; external checks cannot prove enclave acceptance",
	}
	report.Checks = append(report.Checks, check)
	report.OK = false
	markerErr := fmt.Errorf("policy acceptance is %s", report.PolicyAcceptance.State)
	if runErr != nil {
		return report, fmt.Errorf("%v; %w", runErr, markerErr)
	}
	return report, markerErr
}

func runDoctorCmd(cmd *cobra.Command, args []string) error {
	inst, loadErr := LoadInstance(defaultInstancePath())

	var hr healthReader
	if checkConfig(inst, loadErr).OK {
		h, err := newChainHealthReader(inst)
		if err != nil {
			failWith(fmt.Sprintf("connect to chain: %v", err), "check Instance.RPCURL, or re-run 'agentvault up'")
			return nil
		}
		hr = h
	}

	report, doctorErr := runDoctorWithPolicyMarker(cmd.Context(), hr, inst, loadErr, defaultPolicyTransitionPath())
	emit(report)
	if doctorErr != nil {
		failWith(fmt.Sprintf("doctor: %v", doctorErr), "address each 'fix' line printed above, then re-run 'agentvault doctor'")
		return nil
	}
	return nil
}
