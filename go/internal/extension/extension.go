package extension

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"sign-extension/internal/config"
	"sign-extension/pkg/policy"
	"sign-extension/pkg/types"

	"github.com/ethereum/go-ethereum/common"
	"github.com/flare-foundation/go-flare-common/pkg/tee/instruction"
	teetypes "github.com/flare-foundation/tee-node/pkg/types"
	teeutils "github.com/flare-foundation/tee-node/pkg/utils"

	"github.com/flare-foundation/tee-node/pkg/processorutils"

	secp256k1 "github.com/decred/dcrd/dcrec/secp256k1/v4"
)

// Extension holds mutable state for the sign extension. Access is serialized
// by the mutex; the framework dispatches actions serially anyway, but the
// state read in stateHandler is concurrent with action processing.
type Extension struct {
	mu     sync.RWMutex
	Server *http.Server

	// signPort is the TEE node's /decrypt endpoint port, used by handleKeyUpdate.
	signPort int

	// privateKey is the secp256k1 private key delivered via UPDATE_KEY. May be nil
	// before the first successful UPDATE_KEY instruction. It is used only by the
	// base KEY ops; the VAULT authorization path never touches an imported key.
	privateKey *secp256k1.PrivateKey

	// vaultAddr and chainID are bound into every §3 PaymentAuthorization so the
	// Vault's settle checks (auth.vault == address(this), auth.chainId ==
	// block.chainid) pass. Sourced from config (VAULT_ADDRESS / CHAIN_ID).
	vaultAddr common.Address
	chainID   *big.Int

	// ownerAddr, usdt0Addr, usdt0Decimals bind policy/request validation to the
	// deployment: the loaded policy's ownerAddress must equal ownerAddr (ENC-04),
	// every request's asset must equal usdt0Addr (§6.1), and usdt0Decimals drives
	// the §6.2 USD conversion.
	ownerAddr     common.Address
	usdt0Addr     common.Address
	usdt0Decimals int

	// usdt0Name and usdt0Version are the settlement token's EIP-712 domain
	// name/version (§3), bound into the domain separator used to hash the EIP-3009
	// authorization the enclave signs. Sourced from config (USDT0_NAME/USDT0_VERSION).
	usdt0Name    string
	usdt0Version string

	// quarantine is the ENC-10 startup window; startedAt is process start. While
	// nowFn()-startedAt < quarantine, REQUEST_PAY is refused.
	quarantine time.Duration
	startedAt  time.Time

	// nowFn is the clock read for quarantine + rolling windows, injectable so
	// tests can pin it. (The §3 EIP-3009 nonce is now a deterministic context
	// commitment — keccak256(requestId, resourceHash, policyEpoch) — so there is
	// no random-nonce source to inject.)
	nowFn func() time.Time

	// Private, best-effort policy state (§5), guarded by mu. policy is nil until
	// a SET_POLICY is accepted; lastEpoch is the last accepted SET_POLICY epoch
	// (ENC-05); counters are the rolling budget/rate lists (ENC-15/16); consumed
	// tracks Request IDs already used under the loaded epoch (ENC-21). All reset
	// on each accepted policy (ENC-06).
	policy    *policy.Policy
	lastEpoch uint64
	counters  *policy.Counters
	consumed  map[[32]byte]bool
}

func New(extensionPort, signPort int) *Extension {
	e := &Extension{
		signPort:      signPort,
		vaultAddr:     common.HexToAddress(config.VaultAddress),
		chainID:       big.NewInt(config.ChainID),
		ownerAddr:     common.HexToAddress(config.OwnerAddress),
		usdt0Addr:     common.HexToAddress(config.USDT0Address),
		usdt0Decimals: config.USDT0Decimals,
		usdt0Name:     config.USDT0Name,
		usdt0Version:  config.USDT0Version,
		quarantine:    time.Duration(config.QuarantineSeconds) * time.Second,
		startedAt:     time.Now(),
		nowFn:         time.Now,
		counters:      policy.NewCounters(),
		consumed:      make(map[[32]byte]bool),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /state", e.stateHandler)
	mux.HandleFunc("POST /action", e.actionHandler)

	e.Server = &http.Server{Addr: fmt.Sprintf(":%d", extensionPort), Handler: mux}
	return e
}

// stateHandler reports whether a key is stored, without exposing the key.
func (e *Extension) stateHandler(w http.ResponseWriter, r *http.Request) {
	e.mu.RLock()
	stateResponse := types.StateResponse{
		StateVersion: teeutils.ToHash(config.Version),
		State: types.State{
			HasKey: e.privateKey != nil,
		},
	}
	e.mu.RUnlock()

	err := json.NewEncoder(w).Encode(stateResponse)
	if err != nil {
		http.Error(w, fmt.Sprintf("sending response: %v", err), http.StatusInternalServerError)
		return
	}
}

func (e *Extension) processAction(action teetypes.Action) (int, []byte) {
	dataFixed, err := processorutils.Parse[instruction.DataFixed](action.Data.Message)
	if err != nil {
		return http.StatusBadRequest, []byte(fmt.Sprintf("decoding fixed data: %v", err))
	}

	switch {
	case dataFixed.OPType == teeutils.ToHash(config.OPTypeKey):
		return e.processKey(action, dataFixed)

	case dataFixed.OPType == teeutils.ToHash(config.OPTypeVault):
		return e.processVault(action, dataFixed)

	default:
		return http.StatusNotImplemented, []byte(fmt.Sprintf(
			"unsupported op type: received %s, expected one of [%s (%s), %s (%s)]",
			dataFixed.OPType.Hex(),
			teeutils.ToHash(config.OPTypeKey).Hex(), config.OPTypeKey,
			teeutils.ToHash(config.OPTypeVault).Hex(), config.OPTypeVault,
		))
	}
}

// processVault routes VAULT instructions by OPCommand (§6.1). REQUEST_PAY builds
// and machine-signs a §3 PaymentAuthorization; SET_POLICY is acknowledged (the
// real 4-rule policy engine is a later slice — ENC-).
func (e *Extension) processVault(action teetypes.Action, df *instruction.DataFixed) (int, []byte) {
	switch {
	case df.OPCommand == teeutils.ToHash(config.OPCommandRequestPay):
		ar := e.processRequestPay(action, df)
		b, _ := json.Marshal(ar)
		return http.StatusOK, b

	case df.OPCommand == teeutils.ToHash(config.OPCommandSetPolicy):
		ar := e.processSetPolicy(action, df)
		b, _ := json.Marshal(ar)
		return http.StatusOK, b

	default:
		return http.StatusNotImplemented, []byte(fmt.Sprintf(
			"unsupported op command: received %s, expected one of [%s (%s), %s (%s)]",
			df.OPCommand.Hex(),
			teeutils.ToHash(config.OPCommandRequestPay).Hex(), config.OPCommandRequestPay,
			teeutils.ToHash(config.OPCommandSetPolicy).Hex(), config.OPCommandSetPolicy,
		))
	}
}

// processKey routes KEY instructions by OPCommand (UPDATE or SIGN).
func (e *Extension) processKey(action teetypes.Action, df *instruction.DataFixed) (int, []byte) {
	switch {
	case df.OPCommand == teeutils.ToHash(config.OPCommandUpdate):
		ar := e.processKeyUpdate(action, df)
		b, _ := json.Marshal(ar)
		return http.StatusOK, b

	case df.OPCommand == teeutils.ToHash(config.OPCommandSign):
		ar := e.processKeySign(action, df)
		b, _ := json.Marshal(ar)
		return http.StatusOK, b

	default:
		return http.StatusNotImplemented, []byte(fmt.Sprintf(
			"unsupported op command: received %s, expected one of [%s (%s), %s (%s)]",
			df.OPCommand.Hex(),
			teeutils.ToHash(config.OPCommandUpdate).Hex(), config.OPCommandUpdate,
			teeutils.ToHash(config.OPCommandSign).Hex(), config.OPCommandSign,
		))
	}
}

// processKeyUpdate decrypts the original message via the TEE node and stores
// the resulting bytes as a secp256k1 private key.
func (e *Extension) processKeyUpdate(action teetypes.Action, df *instruction.DataFixed) teetypes.ActionResult {
	if len(df.OriginalMessage) == 0 {
		return buildResult(action, df, nil, 0, fmt.Errorf("originalMessage is empty"))
	}

	keyBytes, err := decryptViaNode(e.signPort, df.OriginalMessage)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("decryption failed: %v", err))
	}

	privKey, err := parseSecp256k1PrivateKey(keyBytes)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("invalid private key: %v", err))
	}

	e.mu.Lock()
	e.privateKey = privKey
	e.mu.Unlock()

	return buildResult(action, df, nil, 1, nil)
}

// processKeySign signs the original message with the stored private key.
// Returns ABI-encoded (bytes message, bytes signature) in ActionResult.Data.
func (e *Extension) processKeySign(action teetypes.Action, df *instruction.DataFixed) teetypes.ActionResult {
	e.mu.RLock()
	key := e.privateKey
	e.mu.RUnlock()

	if key == nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("no private key stored"))
	}
	if len(df.OriginalMessage) == 0 {
		return buildResult(action, df, nil, 0, fmt.Errorf("originalMessage is empty"))
	}

	sig, err := signECDSA(key, df.OriginalMessage)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("signing failed: %v", err))
	}

	encoded, err := abiEncodeTwo(df.OriginalMessage, sig)
	if err != nil {
		return buildResult(action, df, nil, 0, fmt.Errorf("ABI encoding failed: %v", err))
	}

	return buildResult(action, df, encoded, 1, nil)
}
