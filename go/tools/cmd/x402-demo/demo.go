package main

// demo.go holds presentation-only plumbing for -view demo: opening the two view
// streams and emitting the on-chain receipts artifact that scripts/validate-demo.sh
// re-verifies live. No payment or settlement logic lives here.

import (
	"encoding/json"
	"io"
	"os"

	"github.com/flare-foundation/go-flare-common/pkg/logger"
)

// openView returns a writer for a branded view. An empty path renders to fallback
// (stdout/stderr) and a no-op closer; a path truncates+creates the file (so a
// pre-attached `tail -F` follows the run from the top) and returns its closer.
func openView(path string, fallback *os.File) (io.Writer, func()) {
	if path == "" {
		return fallback, func() {}
	}
	f, err := os.Create(path)
	if err != nil {
		logger.Fatalf("open view %s: %v", path, err)
	}
	return f, func() { _ = f.Close() }
}

// receiptsDoc is the machine-readable outcome of a live demo run. It carries only
// pointers (addresses, tx hashes, atomic amounts) — validate-demo.sh trusts none of
// the claims and re-reads every hash on-chain.
type receiptsDoc struct {
	Vault                   string   `json:"vault"`
	USDT0                   string   `json:"usdt0"`
	Facilitator             string   `json:"facilitator"`
	Vendor                  string   `json:"vendor"`
	Server                  string   `json:"server"` // "" = fixture (facilitator) settle; URL = real HTTP server
	Path                    string   `json:"path"`
	Epoch                   uint64   `json:"epoch"`
	ValueAtomic             string   `json:"valueAtomic"`
	VaultStartAtomic        string   `json:"vaultStartAtomic"`
	VaultAfterSettlesAtomic string   `json:"vaultAfterSettlesAtomic"`
	VendorStartAtomic       string   `json:"vendorStartAtomic"`
	VendorAfterAtomic       string   `json:"vendorAfterAtomic"`
	Requests                []string `json:"requests"`
	Settles                 []string `json:"settles"`
	// HTTP round-trip evidence (server mode): the 3 successes returned 200 + real data.
	HTTPStatuses []int    `json:"httpStatuses"`
	DataMessages []string `json:"dataMessages"`
	DeclineRound int      `json:"declineRound"`
	DeclineRules []string `json:"declineRules"`
	// The 4th decline happened at the FCC machine BEFORE any X-PAYMENT was built.
	Round4XPaymentBuilt bool `json:"round4XPaymentBuilt"`
	// Registered-machine identity closure: /info teeId == activeMachine == envelope signer, PRODUCTION.
	InfoTeeID      string `json:"infoTeeId"`
	ActiveMachine  string `json:"activeMachine"`
	MachineStatus  string `json:"machineStatus"`
	EnvelopeSigner string `json:"envelopeSigner"`
	PauseTx        string `json:"pauseTx"`
	WithdrawTx     string `json:"withdrawTx"`
}

func writeReceipts(path string, doc receiptsDoc) error {
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
