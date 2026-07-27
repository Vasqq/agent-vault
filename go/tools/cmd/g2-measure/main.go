// Package main is the G2 payload-size measurement gate.
//
// It constructs the WORST-CASE instances of AgentVault's four closed payloads,
// ECIES-encrypts them under the live Enclave public key using the framework's
// exact profile (secp256k1 + AES-128 + SHA-256, §3), measures the real byte
// counts at every stage (plaintext -> ciphertext -> abi.encode message ->
// DataFixed JSON as the tee-node's Parse[] actually sees it), and then pushes
// the worst-case policy and request messages through the real InstructionSender
// -> sendInstructions path on Coston2 (carried on the live policySign handler),
// confirming acceptance and a returned result.
//
// Limits (sources):
//   - Framework instruction-payload limit: tee-node MaxInstructionSize = 100 KB,
//     enforced in pkg/processorutils.Parse[DataFixed] against the JSON-encoded
//     DataFixed (settings.go:63). OriginalMessage is hexutil.Bytes -> rides as
//     "0x"+hex (~2x) inside that JSON.
//   - Aggregated variable-message limit: MaxVariableMessageSize = 1 MB.
//   - On-chain: Coston2 block gasLimit = 28,000,000 (calldata/log gas bound).
//   - Result envelope: served off-chain by the ext-proxy via
//     GET /action/result/{id}; no on-chain size cost.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	"sign-extension/tools/pkg/configs"
	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/support"
	instrutils "sign-extension/tools/pkg/utils"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/crypto/ecies"
	"github.com/flare-foundation/go-flare-common/pkg/logger"
	"github.com/flare-foundation/go-flare-common/pkg/tee/instruction"
	"github.com/flare-foundation/tee-node/pkg/types"
)

const (
	maxInstructionSize     = 100 * 1024  // tee-node settings.MaxInstructionSize
	maxVariableMessageSize = 1024 * 1024 // tee-node settings.MaxVariableMessageSize
	coston2BlockGasLimit   = 28_000_000
)

// ---- worst-case field builders -------------------------------------------

func addr(seed int) string    { return fmt.Sprintf("0x%040x", seed+1) }    // 42 chars
func hex32() string           { return "0x" + strings.Repeat("f", 64) }    // 66 chars
func uncompressedPub() string { return "0x04" + strings.Repeat("a", 128) } // 132 chars

// policyWorstCase builds the maximally-sized §2 policy JSON: 32-vendor
// allowlist (the cap) plus max-length values on every other field.
func policyWorstCase() []byte {
	allow := make([]string, 32)
	for i := range allow {
		allow[i] = addr(i)
	}
	// Field order matches §2 schema; json.Marshal is compact (canonical size).
	p := struct {
		OwnerAddress          string   `json:"ownerAddress"`
		VaultAddress          string   `json:"vaultAddress"`
		ChainID               int      `json:"chainId"`
		PolicyEpoch           uint64   `json:"policyEpoch"`
		CredentialHash        string   `json:"credentialHash"`
		OwnerMonitoringPubKey string   `json:"ownerMonitoringPubKey"`
		MaxPerPayment         any      `json:"maxPerPayment"`
		BudgetWindow          any      `json:"budgetWindow"`
		VendorAllowlist       []string `json:"vendorAllowlist"`
		RateLimit             any      `json:"rateLimit"`
	}{
		OwnerAddress:          addr(1000),
		VaultAddress:          addr(1001),
		ChainID:               114,
		PolicyEpoch:           ^uint64(0), // max uint64 (20 digits) [A]
		CredentialHash:        hex32(),
		OwnerMonitoringPubKey: uncompressedPub(),
		MaxPerPayment:         map[string]any{"amount": "999999999.99", "currency": "USD"},
		BudgetWindow:          map[string]any{"amount": "999999999.99", "currency": "USD", "seconds": 2592000},
		VendorAllowlist:       allow,
		RateLimit:             map[string]any{"maxPayments": 10000, "seconds": 2592000},
	}
	b, _ := json.Marshal(p)
	return b
}

// requestWorstCase builds the maximally-sized §6.1 REQUEST_PAY request JSON.
func requestWorstCase(resourceLen int) []byte {
	r := struct {
		Credential  string `json:"credential"`
		RequestID   string `json:"requestId"`
		PolicyEpoch uint64 `json:"policyEpoch"`
		ReplyPubKey string `json:"replyPubKey"`
		PayTo       string `json:"payTo"`
		ValueAtomic string `json:"valueAtomic"`
		Asset       string `json:"asset"`
		Resource    string `json:"resource"`
	}{
		Credential:  hex32(),    // 256-bit secret as 0x+64 hex [A]
		RequestID:   hex32(),    // 32-byte hex
		PolicyEpoch: ^uint64(0), // [A]
		ReplyPubKey: uncompressedPub(),
		PayTo:       addr(2000),
		ValueAtomic: strings.Repeat("9", 78), // uint256-max width [A]
		Asset:       addr(2001),
		Resource:    strings.Repeat("R", resourceLen), // variable-length [A]
	}
	b, _ := json.Marshal(r)
	return b
}

// approvalResultPlaintext returns abi.encode(PaymentAuthorization auth, bytes signature).
// PaymentAuthorization is 11 static 32-byte fields (§3) = 352 bytes inlined;
// signature is 65 bytes. Layout: 352 (auth) + 32 (bytes offset) + 32 (len) +
// 96 (65 padded to 32) = 512 bytes. Size is value-independent.
func approvalResultPlaintext() []byte {
	out := make([]byte, 0, 512)
	out = append(out, make([]byte, 11*32)...) // auth: 11 static fields, inlined (352)
	out = append(out, make([]byte, 32)...)    // offset word to bytes
	sigLen := make([]byte, 32)
	sigLen[31] = 65
	out = append(out, sigLen...)           // bytes length = 65
	out = append(out, make([]byte, 96)...) // 65 padded to 96
	return out                             // 352 + 32 + 32 + 96 = 512
}

// ownerRefusalPlaintext returns the §6.1 policy-refusal JSON with all four rules failed.
func ownerRefusalPlaintext() []byte {
	r := struct {
		Timestamp     uint64   `json:"timestamp"`
		PayTo         string   `json:"payTo"`
		USD           string   `json:"usd"`
		FailedRuleIDs []string `json:"failedRuleIds"`
	}{
		Timestamp:     ^uint64(0), // [A]
		PayTo:         addr(3000),
		USD:           "999999999.99", // [A]
		FailedRuleIDs: []string{"allowlist", "maxPerPayment", "budgetWindow", "rateLimit"},
	}
	b, _ := json.Marshal(r)
	return b
}

// ---- abi + measurement helpers -------------------------------------------

// abiEncodeUint64Bytes returns abi.encode(uint64 epoch, bytes blob).
func abiEncodeUint64Bytes(epoch uint64, blob []byte) []byte {
	word := func(n uint64) []byte { b := make([]byte, 32); new(big.Int).SetUint64(n).FillBytes(b); return b }
	pad := func(b []byte) []byte {
		if len(b)%32 == 0 {
			return b
		}
		return append(b, make([]byte, 32-len(b)%32)...)
	}
	out := word(epoch)                            // head: epoch
	out = append(out, word(64)...)                // head: offset to bytes = 0x40
	out = append(out, word(uint64(len(blob)))...) // tail: length
	out = append(out, pad(blob)...)               // tail: data
	return out
}

// dataFixedJSONSize returns the exact byte length of the DataFixed JSON that the
// tee-node's Parse[DataFixed] measures against MaxInstructionSize.
func dataFixedJSONSize(message []byte, teeID common.Address) int {
	df := instruction.DataFixed{
		InstructionID:   common.HexToHash("0x" + strings.Repeat("f", 64)),
		TeeID:           teeID,
		Timestamp:       ^uint64(0),
		RewardEpochID:   ^uint32(0),
		OPType:          common.HexToHash("0x" + strings.Repeat("f", 64)),
		OPCommand:       common.HexToHash("0x" + strings.Repeat("f", 64)),
		Cosigners:       []common.Address{},
		OriginalMessage: hexutil.Bytes(message),
	}
	b, _ := json.Marshal(df)
	return len(b)
}

func margin(used, limit int) string {
	return fmt.Sprintf("%d / %d bytes (%.3f%% used, %dx headroom)", used, limit,
		100*float64(used)/float64(limit), limit/max(used, 1))
}

func main() {
	af := flag.String("a", configs.AddressesFile, "deployed addresses file")
	cf := flag.String("c", configs.ChainNodeURL, "chain node url")
	pf := flag.String("p", configs.ExtensionProxyURL, "extension proxy url")
	isf := flag.String("instructionSender", os.Getenv("INSTRUCTION_SENDER"), "InstructionSender address")
	resourceLen := flag.Int("resourceLen", 2048, "worst-case request.resource byte length [A]")
	doSend := flag.Bool("send", true, "push worst-case policy+request on-chain via sendInstructions")
	flag.Parse()

	if *isf == "" {
		logger.Fatal("--instructionSender required (or INSTRUCTION_SENDER)")
	}
	isAddr := common.HexToAddress(*isf)

	sup, err := support.DefaultSupport(*af, *cf)
	if err != nil {
		logger.Fatalf("support: %v", err)
	}

	teeInfo, err := fccutils.TeeInfo(*pf)
	if err != nil {
		logger.Fatalf("TeeInfo: %v", err)
	}
	ecdsaPub, err := types.ParsePubKey(teeInfo.MachineData.PublicKey)
	if err != nil {
		logger.Fatalf("ParsePubKey: %v", err)
	}
	eciesPub := &ecies.PublicKey{X: ecdsaPub.X, Y: ecdsaPub.Y, Curve: ecies.DefaultCurve, Params: ecies.ECIES_AES128_SHA256}
	teeID := crypto.PubkeyToAddress(*ecdsaPub)
	logger.Infof("Live Enclave pubkey -> teeId %s", teeID.Hex())

	encrypt := func(pt []byte) []byte {
		ct, err := ecies.Encrypt(rand.Reader, eciesPub, pt, nil, nil)
		if err != nil {
			logger.Fatalf("ECIES encrypt: %v", err)
		}
		return ct
	}

	// ---- build + measure the four payloads --------------------------------
	type row struct {
		name       string
		plaintext  []byte
		ciphertext []byte
		message    []byte // abi-wrapped on-chain message (payloads 1,2); nil for results
	}
	epoch := ^uint64(0)

	pPolicy := policyWorstCase()
	cPolicy := encrypt(pPolicy)
	mPolicy := abiEncodeUint64Bytes(epoch, cPolicy)

	pReq := requestWorstCase(*resourceLen)
	cReq := encrypt(pReq)
	mReq := abiEncodeUint64Bytes(epoch, cReq)

	pAppr := approvalResultPlaintext()
	cAppr := encrypt(pAppr)

	pRef := ownerRefusalPlaintext()
	cRef := encrypt(pRef)

	rows := []row{
		{"1 policy (SET_POLICY)", pPolicy, cPolicy, mPolicy},
		{"2 request (REQUEST_PAY)", pReq, cReq, mReq},
		{"3 approval result", pAppr, cAppr, nil},
		{"4 owner-refusal result", pRef, cRef, nil},
	}

	fmt.Println("\n================ G2 PAYLOAD SIZE MEASUREMENTS ================")
	fmt.Printf("ECIES overhead (this profile): %d bytes over plaintext\n", len(cPolicy)-len(pPolicy))
	for _, r := range rows {
		fmt.Printf("\n[%s]\n", r.name)
		fmt.Printf("  plaintext (canonical JSON / abi):   %d bytes\n", len(r.plaintext))
		fmt.Printf("  ECIES ciphertext:                   %d bytes\n", len(r.ciphertext))
		if r.message != nil {
			jsz := dataFixedJSONSize(r.message, teeID)
			fmt.Printf("  abi.encode(uint64,bytes) message:   %d bytes\n", len(r.message))
			fmt.Printf("  DataFixed JSON (Parse sees this):   %s  vs MaxInstructionSize\n", margin(jsz, maxInstructionSize))
			fmt.Printf("  on-chain gas headroom:              message %d bytes << block gasLimit %d\n", len(r.message), coston2BlockGasLimit)
		} else {
			// result envelope: ActionResult.data = "0x"+hex(ciphertext); served off-chain by proxy.
			dataFieldBytes := 2*len(r.ciphertext) + 2
			fmt.Printf("  ActionResult.data ('0x'+hex):       %d bytes (served off-chain by ext-proxy; no on-chain cost)\n", dataFieldBytes)
			fmt.Printf("  vs aggregated-variable limit 1 MB:  %s\n", margin(dataFieldBytes, maxVariableMessageSize))
		}
	}

	if !*doSend {
		return
	}

	// ---- real end-to-end: push worst-case policy + request on-chain -------
	fmt.Println("\n================ REAL ON-CHAIN CONFIRMATION (machine B) ================")

	// Store a key so the policySign carrier returns status 1.
	testPrivHex := "fad9c8855b740a0b7ed4c221dbad0f33a83a49cad6b3fe8d5817ac83d38b6a19"
	testPriv, _ := hex.DecodeString(testPrivHex)
	keyCT := encrypt(testPriv)
	logger.Infof("updateKey: storing test key (ciphertext %d bytes)...", len(keyCT))
	ukID, _, err := instrutils.SendUpdateKey(sup, isAddr, keyCT)
	if err != nil {
		logger.Fatalf("updateKey send: %v", err)
	}
	time.Sleep(6 * time.Second)
	ukResp, err := fccutils.ActionResult(*pf, ukID)
	if err != nil || ukResp.Result.Status != 1 {
		logger.Fatalf("updateKey result not status 1: %+v err=%v", ukResp, err)
	}
	logger.Infof("  updateKey ok (status=1) id=%s", ukID.Hex())

	send := func(label string, message []byte) {
		logger.Infof("%s: pushing %d-byte message via sendInstructions...", label, len(message))
		id, _, err := instrutils.SendPolicySign(sup, isAddr, message)
		if err != nil {
			logger.Fatalf("%s send FAILED (size-related revert is a finding): %v", label, err)
		}
		logger.Infof("  %s instruction id: %s", label, id.Hex())
		time.Sleep(8 * time.Second)
		resp, err := fccutils.ActionResult(*pf, id)
		if err != nil {
			logger.Fatalf("%s poll: %v", label, err)
		}
		fmt.Printf("  %s ACCEPTED: status=%d, returned ActionResult.data=%d bytes (log=%q)\n",
			label, resp.Result.Status, len(resp.Result.Data), resp.Result.Log)
		if resp.Result.Status != 1 {
			logger.Fatalf("%s expected status 1, got %d", label, resp.Result.Status)
		}
	}

	send("worst-case POLICY", mPolicy)
	send("worst-case REQUEST", mReq)

	fmt.Println("\nAll worst-case payloads measured; policy + request accepted on-chain under machine B.")
}
