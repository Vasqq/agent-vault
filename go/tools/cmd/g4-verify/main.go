// g4-verify: G4 registered-machine identity-closure proof.
//
// Given an instruction ID whose ActionResponse is stored on the extension
// proxy, this tool proves — with real captured evidence, no mocks and no
// imported-key substitution — that the machine identity (teeId) signed the
// native ActionResult envelope, and that this teeId is the registry's active
// (PRODUCTION) machine for our extension and InstructionSender.
//
// It deliberately recovers TWO signers and contrasts them:
//
//  1. INNER signature (ActionResult.Data = abi(bytes message, bytes signature)):
//     recovered over keccak256(message), NO EIP-191 prefix. This is the
//     extension's imported application key (fce-sign updateKey/sign pattern).
//     It is NOT the machine identity — it proves the §3-as-currently-coded
//     "recover authBytes signer == machine" assumption does not hold.
//
//  2. OUTER envelope signature (ActionResponse.Signature): recovered over
//     accounts.TextHash(Payload{TEE_ACTION_RESULT, chainID, ActionResult.Hash()}.Hash()).
//     This is node.Sign with the machine key. It recovers to teeId — this is
//     the real vehicle for machine-identity-signed output the Vault can trust.
//
// The proxy already enforces (2) at ingest (recoverSigner == teeID, else 403),
// so any stored ActionResponse is machine-attested; this tool reconstructs the
// digest independently and prints every intermediate value as evidence.
package main

import (
	"context"
	"flag"
	"fmt"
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

func main() {
	af := flag.String("a", configs.AddressesFile, "file with deployed addresses")
	cf := flag.String("c", configs.ChainNodeURL, "chain node url")
	pf := flag.String("p", configs.ExtensionProxyURL, "extension proxy url")
	idF := flag.String("instructionID", "", "instruction ID whose ActionResponse to verify (required)")
	instructionSenderF := flag.String("instructionSender", "", "InstructionSender contract address (for registry cross-check)")
	flag.Parse()

	if *idF == "" {
		logger.Fatal("--instructionID is required")
	}
	instructionID := common.HexToHash(*idF)

	testSupport, err := support.DefaultSupport(*af, *cf)
	if err != nil {
		fccutils.FatalWithCause(err)
	}
	callOpts := &bind.CallOpts{Context: context.Background()}

	// --- Step 1: TEE identity from /info ---
	logger.Infof("=== Step 1: TEE identity (/info) ===")
	teeInfo, err := fccutils.TeeInfo(*pf)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("fetch TEE info: %s", err))
	}
	ecdsaPub, err := teetypes.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("parse TEE public key: %s", err))
	}
	teeID := crypto.PubkeyToAddress(*ecdsaPub)
	chainID := teeInfo.TeeInfo.ChainID
	logger.Infof("  /info teeId (address of machine pubkey): %s", teeID.Hex())
	logger.Infof("  /info chainId:                           %d", chainID)
	logger.Infof("  /info extensionId:                       %s", teeInfo.MachineData.ExtensionID.Hex())
	logger.Infof("  /info governanceHash:                    %s", teeInfo.MachineData.GovernanceHash.Hex())

	// --- Step 2: fetch the stored ActionResponse ---
	logger.Infof("=== Step 2: fetch ActionResponse for %s ===", instructionID.Hex())
	resp, err := fccutils.ActionResult(*pf, instructionID)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("fetch ActionResponse: %s", err))
	}
	logger.Infof("  status:        %d", resp.Result.Status)
	logger.Infof("  opType:        %s", resp.Result.OPType.Hex())
	logger.Infof("  opCommand:     %s", resp.Result.OPCommand.Hex())
	logger.Infof("  submissionTag: %s", resp.Result.SubmissionTag)
	logger.Infof("  log:           %s", resp.Result.Log)
	logger.Infof("  envelope signature: 0x%x", []byte(resp.Signature))

	// --- Step 3: OUTER envelope recovery (machine identity) ---
	logger.Infof("=== Step 3: OUTER envelope signature -> machine identity ===")
	arHash := (&resp.Result).Hash()
	logger.Infof("  ActionResult.Hash():   0x%x", arHash)
	payload := csigning.NewPayload(csigning.TEEActionResult, chainID, common.BytesToHash(arHash))
	payloadHash, err := payload.Hash()
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("payload hash: %s", err))
	}
	logger.Infof("  Payload{TEE_ACTION_RESULT, %d, arHash}.Hash(): 0x%x", chainID, payloadHash)
	finalDigest := accounts.TextHash(payloadHash[:])
	logger.Infof("  TextHash(payloadHash) (EIP-191): 0x%x", finalDigest)

	envPub, err := crypto.SigToPub(finalDigest, resp.Signature)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("recover envelope signer: %s", err))
	}
	machineSigner := crypto.PubkeyToAddress(*envPub)
	logger.Infof("  Recovered envelope signer: %s", machineSigner.Hex())
	logger.Infof("  Expected (/info teeId):    %s", teeID.Hex())
	if machineSigner != teeID {
		fccutils.FatalWithCause(errors.Errorf("FAIL: envelope signer %s != teeId %s", machineSigner.Hex(), teeID.Hex()))
	}
	logger.Infof("  PASS: native ActionResult envelope is signed by the machine identity")

	// --- Step 4: INNER signature recovery (contrast: imported app key) ---
	logger.Infof("=== Step 4: INNER Data signature -> imported application key (contrast) ===")
	if resp.Result.Status == 1 && len(resp.Result.Data) >= 64 {
		msg, sig, decErr := abiDecodeTwo(resp.Result.Data)
		if decErr != nil {
			logger.Warnf("  could not ABI-decode Data as (bytes,bytes): %s", decErr)
		} else {
			innerHash := crypto.Keccak256(msg)
			innerPub, recErr := crypto.SigToPub(innerHash, normalizeV(sig))
			if recErr != nil {
				logger.Warnf("  could not recover inner signer: %s", recErr)
			} else {
				innerSigner := crypto.PubkeyToAddress(*innerPub)
				logger.Infof("  message (authBytes):    %q", string(msg))
				logger.Infof("  inner sig recovered over keccak256(message), no EIP-191 prefix")
				logger.Infof("  Recovered inner signer: %s", innerSigner.Hex())
				if innerSigner == teeID {
					logger.Infof("  NOTE: inner signer EQUALS teeId (machine-key signing in use)")
				} else {
					logger.Infof("  DELTA: inner signer != teeId — this is the imported application key,")
					logger.Infof("         NOT the machine identity. §3's recover-authBytes-signer model")
					logger.Infof("         does not close against the machine on the current handler.")
				}
			}
		}
	} else {
		logger.Infof("  (status=%d or no Data payload — skipping inner recovery)", resp.Result.Status)
	}

	// --- Step 5: registry cross-check teeId -> PRODUCTION -> extension -> sender ---
	logger.Infof("=== Step 5: registry cross-check ===")
	status, err := testSupport.TeeMachineRegistry.GetTeeMachineStatus(callOpts, teeID)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("GetTeeMachineStatus: %s", err))
	}
	// Authoritative TeeStatus enum from the verified MachineManagerFacet source
	// on Coston2: { NONE, INITIALIZED, PRODUCTION, SUSPENDED, PAUSED, BANNED }.
	// PRODUCTION == 2. (registry-check/main.go carries a different, incorrect
	// enum that labels 2 as PAUSED_WITH_PROOF — see check-tee-state/main.go.)
	statusNames := []string{"NONE", "INITIALIZED", "PRODUCTION", "SUSPENDED", "PAUSED", "BANNED"}
	sName := "UNKNOWN"
	if int(status) < len(statusNames) {
		sName = statusNames[status]
	}
	const production = 2
	logger.Infof("  GetTeeMachineStatus(teeId) = %s (%d)", sName, status)
	if status != production {
		fccutils.FatalWithCause(errors.Errorf("FAIL: machine not PRODUCTION (got %s)", sName))
	}
	extID, err := testSupport.TeeMachineRegistry.GetExtensionId(callOpts, teeID)
	if err != nil {
		fccutils.FatalWithCause(errors.Errorf("GetExtensionId: %s", err))
	}
	logger.Infof("  GetExtensionId(teeId)     = %s (0x%x)", extID.String(), extID)
	if *instructionSenderF != "" {
		want := common.HexToAddress(*instructionSenderF)
		got, err := testSupport.TeeExtensionRegistry.GetTeeExtensionInstructionsSender(callOpts, extID)
		if err != nil {
			fccutils.FatalWithCause(errors.Errorf("GetTeeExtensionInstructionsSender: %s", err))
		}
		logger.Infof("  InstructionsSender(extId) = %s", got.Hex())
		if got != want {
			fccutils.FatalWithCause(errors.Errorf("FAIL: sender %s != expected %s", got.Hex(), want.Hex()))
		}
		logger.Infof("  PASS: teeId -> PRODUCTION -> extension %s -> InstructionSender %s", extID.String(), got.Hex())
	}

	logger.Infof("")
	logger.Infof("=== G4 machine-identity closure: PROVEN ===")
	logger.Infof("  envelope signer == /info teeId == registry active(PRODUCTION) machine")
	logger.Infof("  teeId:            %s", teeID.Hex())
	logger.Infof("  instructionID:    %s", instructionID.Hex())
}

// normalizeV converts a 65-byte [r,s,v] signature where v is 27/28 into the
// form SigToPub expects (v in [0,3]). The inner (imported-key) signature uses
// v in {27,28}; the outer envelope signature already uses v in {0,1}.
func normalizeV(sig []byte) []byte {
	if len(sig) != 65 {
		return sig
	}
	out := make([]byte, 65)
	copy(out, sig)
	if out[64] >= 27 {
		out[64] -= 27
	}
	return out
}

// abiDecodeTwo decodes ABI-encoded (bytes, bytes).
func abiDecodeTwo(data []byte) ([]byte, []byte, error) {
	if len(data) < 64 {
		return nil, nil, fmt.Errorf("data too short for (bytes,bytes): %d bytes", len(data))
	}
	offset1 := new(big.Int).SetBytes(data[0:32]).Uint64()
	offset2 := new(big.Int).SetBytes(data[32:64]).Uint64()

	readBytes := func(offset uint64) ([]byte, error) {
		if int(offset)+32 > len(data) {
			return nil, fmt.Errorf("offset %d out of range", offset)
		}
		length := new(big.Int).SetBytes(data[offset : offset+32]).Uint64()
		start := offset + 32
		if int(start+length) > len(data) {
			return nil, fmt.Errorf("length %d exceeds data at offset %d", length, offset)
		}
		return data[start : start+length], nil
	}

	a, err := readBytes(offset1)
	if err != nil {
		return nil, nil, err
	}
	b, err := readBytes(offset2)
	if err != nil {
		return nil, nil, err
	}
	return a, b, nil
}
