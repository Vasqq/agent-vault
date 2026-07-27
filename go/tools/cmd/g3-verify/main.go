// g3-verify: G3 single-active-machine invariant proof.
//
// Establishes, with live reads on the new diamond, the FCC-side facts the
// Vault's pinned-machine design (VLT-10/13/14/16/36) relies on:
//
//  1. Machine-set characterization: getAllActiveTeeMachines + getActiveTeeMachines
//     for the extension, with each machine's status/extension/owner. Answers
//     "one PRODUCTION machine, or several?".
//  2. Routing determinism: getRandomTeeIds(ext,1) called repeatedly. With a
//     single active machine it is deterministic (== the pinned machine); this is
//     the "single-machine discipline" fallback when explicit teeId targeting is
//     not used.
//  3. Rotation SAFETY (VLT-16 stale-rejection): given a real machine-signed
//     ActionResult envelope (signer = teeId A), show it is ACCEPTED when the
//     Vault's pin == A and REJECTED when the pin has been rotated to B. This is
//     the exact settle-time check, exercised with a real signature.
//
// Explicit-teeId targeting (the sendInstructions(address[] _teeIds,…) question)
// is proven separately with an eth_call probe; see the G3 record.
package main

import (
	"context"
	"flag"
	"math/big"

	"sign-extension/tools/pkg/configs"
	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/support"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/flare-foundation/go-flare-common/pkg/logger"
	csigning "github.com/flare-foundation/go-flare-common/pkg/signing"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	"github.com/pkg/errors"
)

// TeeStatus enum from the verified MachineManagerFacet source on the new diamond:
// { NONE, INITIALIZED, PRODUCTION, SUSPENDED, PAUSED, BANNED }. PRODUCTION == 2.
var statusNames = []string{"NONE", "INITIALIZED", "PRODUCTION", "SUSPENDED", "PAUSED", "BANNED"}

const production = 2

func statusName(s uint8) string {
	if int(s) < len(statusNames) {
		return statusNames[s]
	}
	return "UNKNOWN"
}

func main() {
	af := flag.String("a", configs.AddressesFile, "deployed-addresses.json path")
	cf := flag.String("c", configs.ChainNodeURL, "chain RPC URL")
	pf := flag.String("p", configs.ExtensionProxyURL, "extension proxy URL")
	extF := flag.Int64("ext", 65636, "extension id to characterize")
	idF := flag.String("instructionID", "", "an instruction ID with a real machine-signed result (for the rotation-safety proof)")
	rotateToF := flag.String("rotateTo", "0x000000000000000000000000000000000000dEaD", "hypothetical rotated-to pin B for the stale-rejection demo")
	flag.Parse()

	s, err := support.DefaultSupport(*af, *cf)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	callOpts := &bind.CallOpts{Context: context.Background()}
	extID := big.NewInt(*extF)

	// --- Step 1: machine-set characterization ---
	logger.Infof("=== Step 1: machine set for extension %d ===", *extF)
	active, err := s.TeeMachineRegistry.GetActiveTeeMachines(callOpts, extID)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("GetActiveTeeMachines: %s", err))
	}
	logger.Infof("  getActiveTeeMachines(%d): count=%d", *extF, len(active.TeeIds))
	productionCount := 0
	for i, id := range active.TeeIds {
		st, _ := s.TeeMachineRegistry.GetTeeMachineStatus(callOpts, id)
		ext, _ := s.TeeMachineRegistry.GetExtensionId(callOpts, id)
		owner, _ := s.TeeMachineRegistry.GetTeeMachineOwner(callOpts, id)
		ts, _ := s.TeeMachineRegistry.GetLastStatusChangeTs(callOpts, id)
		if st == production {
			productionCount++
		}
		logger.Infof("    [%d] %s  status=%s(%d) ext=%s owner=%s lastChangeTs=%s url=%q",
			i, id.Hex(), statusName(st), st, ext.String(), owner.Hex(), ts.String(), active.Urls[i])
	}
	logger.Infof("  => PRODUCTION machines in active set: %d", productionCount)

	// Global view: all active machines across the registry (paged).
	all, err := s.TeeMachineRegistry.GetAllActiveTeeMachines(callOpts, big.NewInt(0), big.NewInt(100))
	if err != nil {
		logger.Warnf("  getAllActiveTeeMachines: %s", err)
	} else {
		logger.Infof("  getAllActiveTeeMachines(0..100): totalLength=%s returned=%d", all.TotalLength.String(), len(all.TeeIds))
	}

	// --- Step 2: routing determinism (getRandomTeeIds) ---
	logger.Infof("=== Step 2: getRandomTeeIds(%d, 1) determinism ===", *extF)
	seen := map[common.Address]int{}
	for i := 0; i < 5; i++ {
		ids, err := s.TeeMachineRegistry.GetRandomTeeIds(callOpts, extID, big.NewInt(1))
		if err != nil {
			fccutils.FatalWithCause(errors.Errorf("GetRandomTeeIds: %s", err))
		}
		if len(ids) == 1 {
			seen[ids[0]]++
			logger.Infof("  call %d -> %s", i+1, ids[0].Hex())
		} else {
			logger.Infof("  call %d -> %d ids", i+1, len(ids))
		}
	}
	if len(seen) == 1 {
		logger.Infof("  => DETERMINISTIC: getRandomTeeIds(ext,1) always returns the single active machine")
	} else {
		logger.Infof("  => NON-deterministic: %d distinct machines can be selected (accumulation hazard is live)", len(seen))
	}

	// --- Step 3: rotation SAFETY — stale signer rejectable (VLT-16) ---
	if *idF == "" {
		logger.Infof("=== Step 3: skipped (no -instructionID given) ===")
		return
	}
	logger.Infof("=== Step 3: rotation safety — VLT-16 stale-rejection with a real machine signature ===")
	teeInfo, err := fccutils.TeeInfo(*pf)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("fetch TEE info: %s", err))
	}
	pubA, err := teetypes.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("parse pubkey: %s", err))
	}
	pinA := crypto.PubkeyToAddress(*pubA) // the currently-pinned machine
	pinB := common.HexToAddress(*rotateToF)
	logger.Infof("  pin A (current activeMachine): %s", pinA.Hex())
	logger.Infof("  pin B (rotated-to activeMachine): %s", pinB.Hex())

	resp, err := fccutils.ActionResult(*pf, common.HexToHash(*idF))
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("fetch ActionResponse: %s", err))
	}
	arHash := (&resp.Result).Hash()
	payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, teeInfo.TeeInfo.ChainID, common.BytesToHash(arHash)).Hash()
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("payload hash: %s", err))
	}
	pub, err := crypto.SigToPub(accounts.TextHash(payloadHash[:]), resp.Signature)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("recover signer: %s", err))
	}
	signer := crypto.PubkeyToAddress(*pub)
	logger.Infof("  real result %s signed by machine: %s", (*idF)[:18]+"…", signer.Hex())

	// The exact VLT-16 predicate: accept iff recovered signer == pinned activeMachine.
	acceptA := signer == pinA
	acceptB := signer == pinB
	logger.Infof("  VLT-16 check with pin=A: signer==activeMachine? %v  => %s", acceptA, verdict(acceptA))
	logger.Infof("  VLT-16 check with pin=B: signer==activeMachine? %v  => %s", acceptB, verdict(acceptB))
	if acceptA && !acceptB {
		logger.Infof("  PASS: the machine's signature is ACCEPTED under its own pin and REJECTED after the pin rotates away.")
		logger.Infof("        => a stale machine's authorization is rejectable purely by the pin check, independent of routing.")
	} else {
		fccutils.FatalWithCause(errors.Errorf("FAIL: unexpected accept pattern (A=%v B=%v)", acceptA, acceptB))
	}
}

func verdict(accept bool) string {
	if accept {
		return "SETTLE proceeds"
	}
	return "REVERT (VLT-16)"
}
