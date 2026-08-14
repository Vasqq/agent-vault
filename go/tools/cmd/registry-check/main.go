// registry-check: standalone test for §16.4 / §21 step 4 de-risking.
// Queries the Flare TeeMachineRegistry to verify that a known TEE machine
// is registered, active (PRODUCTION), and belongs to the expected extension.
//
// This proves a Solidity contract can do the same lookup via the same interface.
package main

import (
	"context"
	"flag"

	"sign-extension/tools/pkg/configs"
	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/support"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/flare-foundation/go-flare-common/pkg/logger"
	"github.com/flare-foundation/tee-node/pkg/types"
	"github.com/pkg/errors"
)

func main() {
	af := flag.String("a", configs.AddressesFile, "file with deployed addresses")
	cf := flag.String("c", configs.ChainNodeURL, "chain node url")
	pf := flag.String("p", configs.ExtensionProxyURL, "extension proxy url")
	instructionSenderF := flag.String("instructionSender", "", "InstructionSender contract address (for cross-check)")
	teeIdOverride := flag.String("teeId", "", "override teeId address (skip proxy lookup)")
	flag.Parse()

	testSupport, err := support.DefaultSupport(*af, *cf)
	if err != nil {
		fccutils.FatalWithCause(err)
	}

	// Step 1: Get TEE machine identity
	var teeId common.Address
	if *teeIdOverride != "" {
		teeId = common.HexToAddress(*teeIdOverride)
		logger.Infof("Step 1: Using provided teeId: %s", teeId.Hex())
	} else {
		logger.Infof("Step 1: Fetching TEE public key from extension proxy...")
		teeInfo, err := fccutils.TeeInfo(*pf)
		if err != nil {
			fccutils.FatalWithCause(errors.Errorf("fetch TEE info: %s", err))
		}

		ecdsaPub, err := types.ParsePubKey(teeInfo.MachineData.PublicKey)
		if err != nil {
			fccutils.FatalWithCause(errors.Errorf("parse TEE public key: %s", err))
		}

		teeId = crypto.PubkeyToAddress(*ecdsaPub)
		logger.Infof("  TEE machine address (teeId): %s", teeId.Hex())
	}

	// Step 2: Query registry for machine status
	logger.Infof("Step 2: Querying TeeMachineRegistry.GetTeeMachineStatus(%s)...", teeId.Hex())
	callOpts := &bind.CallOpts{Context: context.Background()}

	status, err := testSupport.TeeMachineRegistry.GetTeeMachineStatus(callOpts, teeId)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("GetTeeMachineStatus failed: %s", err))
	}
	// TeeStatus enum from the verified MachineManagerFacet source on the NEW
	// diamond (0x1a9C4A0f…): { NONE, INITIALIZED, PRODUCTION, SUSPENDED, PAUSED,
	// BANNED } — PRODUCTION == 2. The old diamond (0x004224fa…) used a different
	// ordering where PRODUCTION == 1; the migration shifted it (see
	// check-tee-state/main.go, the authoritative reference).
	statusNames := []string{"NONE", "INITIALIZED", "PRODUCTION", "SUSPENDED", "PAUSED", "BANNED"}
	statusName := "UNKNOWN"
	if int(status) < len(statusNames) {
		statusName = statusNames[status]
	}
	const production = 2
	logger.Infof("  Status: %s (%d)", statusName, status)
	if status != production {
		fccutils.FatalWithCause(errors.Errorf("FAIL: expected PRODUCTION (2), got %s (%d)", statusName, status))
	}
	logger.Infof("  PASSED: machine is PRODUCTION")

	// Step 3: Query registry for extension membership
	logger.Infof("Step 3: Querying TeeMachineRegistry.GetExtensionId(%s)...", teeId.Hex())
	extensionId, err := testSupport.TeeMachineRegistry.GetExtensionId(callOpts, teeId)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("GetExtensionId failed: %s", err))
	}
	if extensionId == nil || extensionId.Sign() == 0 {
		fccutils.FatalWithCause(errors.Errorf("FAIL: GetExtensionId returned zero — machine not associated with any extension"))
	}
	logger.Infof("  Extension ID: %s", extensionId.String())
	logger.Infof("  PASSED: machine belongs to extension %s", extensionId.String())

	// Step 4: Cross-check — extension's InstructionSender matches our contract
	if *instructionSenderF != "" {
		logger.Infof("Step 4: Cross-checking extension InstructionSender...")
		instructionSenderAddress := common.HexToAddress(*instructionSenderF)

		registeredSender, err := testSupport.TeeExtensionRegistry.GetTeeExtensionInstructionsSender(
			callOpts, extensionId,
		)
		if err != nil {
			fccutils.FatalWithCause(errors.Errorf("GetTeeExtensionInstructionsSender failed: %s", err))
		}
		if registeredSender != instructionSenderAddress {
			fccutils.FatalWithCause(errors.Errorf(
				"FAIL: extension %s InstructionSender is %s, expected %s",
				extensionId.String(), registeredSender.Hex(), instructionSenderAddress.Hex(),
			))
		}
		logger.Infof("  Extension InstructionSender: %s (matches)", registeredSender.Hex())
		logger.Infof("  PASSED: full chain verified — teeId → extension → our contract")
	} else {
		logger.Infof("Step 4: Skipped (no --instructionSender flag)")
	}

	logger.Infof("")
	logger.Infof("=== Registry verification PASSED ===")
	logger.Infof("A Solidity contract can call these same functions on the same registry")
	logger.Infof("to verify that a signature came from a registered, active FCC enclave.")
}
