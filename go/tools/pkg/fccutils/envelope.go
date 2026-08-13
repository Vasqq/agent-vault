package fccutils

import (
	"errors"
	"fmt"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	csigning "github.com/flare-foundation/go-flare-common/pkg/signing"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
)

const Coston2ChainID = uint64(114)

// VerifyActionResponseOptions contains the three independently sourced values
// needed to authenticate a native FCC ActionResponse for the demo scope.
type VerifyActionResponseOptions struct {
	ChainID       uint64
	InstructionID common.Hash
	ActiveMachine common.Address
}

// VerifyActionResponse authenticates the native FCC envelope, then binds it
// to the expected instruction and current Vault machine. It deliberately does
// not inspect or bless unsigned fields such as Result.Log.
func VerifyActionResponse(resp *teetypes.ActionResponse, opts VerifyActionResponseOptions) (common.Address, error) {
	if resp == nil {
		return common.Address{}, errors.New("FCC envelope unavailable")
	}
	if opts.ChainID != Coston2ChainID {
		return common.Address{}, fmt.Errorf("FCC envelope: expected Coston2 chain ID %d, got %d", Coston2ChainID, opts.ChainID)
	}
	if len(resp.Signature) != crypto.SignatureLength {
		return common.Address{}, fmt.Errorf("FCC envelope: signature length %d, want %d", len(resp.Signature), crypto.SignatureLength)
	}

	resultHash := (&resp.Result).Hash()
	payloadHash, err := csigning.NewPayload(csigning.TEEActionResult, opts.ChainID, common.BytesToHash(resultHash)).Hash()
	if err != nil {
		return common.Address{}, fmt.Errorf("FCC envelope payload: %w", err)
	}
	pub, err := crypto.SigToPub(accounts.TextHash(payloadHash[:]), resp.Signature)
	if err != nil {
		return common.Address{}, fmt.Errorf("FCC envelope signature: %w", err)
	}
	signer := crypto.PubkeyToAddress(*pub)

	if resp.Result.ID != opts.InstructionID {
		return common.Address{}, fmt.Errorf("FCC instruction ID %s does not match expected %s", resp.Result.ID.Hex(), opts.InstructionID.Hex())
	}
	if opts.ActiveMachine == (common.Address{}) {
		return common.Address{}, errors.New("FCC active machine unavailable")
	}
	if signer != opts.ActiveMachine {
		return common.Address{}, fmt.Errorf("FCC signer %s does not match current active machine %s", signer.Hex(), opts.ActiveMachine.Hex())
	}
	return signer, nil
}
