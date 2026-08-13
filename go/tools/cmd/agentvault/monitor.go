package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sign-extension/tools/pkg/fccutils"
	"sign-extension/tools/pkg/ownerjournal"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto/ecies"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type monitorChainReader interface {
	ActiveMachine(context.Context) (common.Address, error)
	Paused(context.Context) (bool, error)
	PolicyEpoch(context.Context) (uint64, error)
	VaultBalance(context.Context) (*big.Int, error)
}

type monitorDecrypt func(*ecdsa.PrivateKey, []byte) ([]byte, error)

type ownerDecisionDetail struct {
	Timestamp     int64    `json:"timestamp"`
	PayTo         string   `json:"payTo"`
	USD           string   `json:"usd"`
	FailedRuleIDs []string `json:"failedRuleIds"`
}

type monitorEntrySource func() ([]ownerjournal.Entry, error)

func newMonitorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "monitor",
		Short: "Watch verified Owner-only payment outcomes.",
		RunE:  runMonitorCmd,
	}
}

func runMonitorCmd(cmd *cobra.Command, _ []string) error {
	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		return fmt.Errorf("load AgentVault instance: %w", err)
	}
	if inst.ChainID != int64(fccutils.Coston2ChainID) {
		return fmt.Errorf("monitor supports Coston2 chain ID %d only; instance has %d", fccutils.Coston2ChainID, inst.ChainID)
	}
	chain, err := newChainHealthReader(inst)
	if err != nil {
		return fmt.Errorf("open read-only Vault state: %w", err)
	}
	ownerKey, clearRaw, err := promptPrivateKey(os.Stdin, cmd.OutOrStdout(), term.ReadPassword)
	if err != nil {
		return err
	}
	monitorKey, _, err := ownerMonitorKey(ownerKey)
	clearRaw()
	if ownerKey.D != nil {
		ownerKey.D.SetInt64(0)
	}
	if err != nil {
		return err
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return fmt.Errorf("resolve home directory for Owner journal")
	}
	journalDir := filepath.Join(home, ".agentvault", "events")
	source := func() ([]ownerjournal.Entry, error) {
		return ownerjournal.ReadEntries(journalDir)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "vault: %s\n", inst.Vault)
	return runMonitor(cmd.Context(), cmd.OutOrStdout(), source, chain, monitorKey, decryptOwnerDetail, 250*time.Millisecond)
}

func decryptOwnerDetail(key *ecdsa.PrivateKey, ciphertext []byte) ([]byte, error) {
	if key == nil || len(ciphertext) == 0 {
		return nil, errors.New("monitor key or ciphertext unavailable")
	}
	plain, err := ecies.ImportECDSA(key).Decrypt(ciphertext, nil, nil)
	if err != nil {
		return nil, err
	}
	return plain, nil
}

func runMonitor(ctx context.Context, out io.Writer, source monitorEntrySource, chain monitorChainReader, monitorKey *ecdsa.PrivateKey, decrypt monitorDecrypt, pollInterval time.Duration) error {
	if pollInterval <= 0 {
		pollInterval = 250 * time.Millisecond
	}
	renderMonitorHeader(ctx, out, chain)
	seen := make(map[string]string)
	render := func() error {
		entries, err := source()
		if err != nil {
			return fmt.Errorf("read Owner journal: %w", err)
		}
		for _, entry := range entries {
			fingerprint := monitorEntryFingerprint(entry)
			if seen[entry.AttemptID] == fingerprint {
				continue
			}
			seen[entry.AttemptID] = fingerprint
			renderMonitorRecord(ctx, out, entry, chain, monitorKey, decrypt)
		}
		return nil
	}
	if err := render(); err != nil {
		return err
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := render(); err != nil {
				fmt.Fprintf(out, "UNAVAILABLE — journal read failed: %v\n", err)
			}
		}
	}
}

func monitorEntryFingerprint(entry ownerjournal.Entry) string {
	if entry.Err != nil || entry.Record == nil {
		return "unavailable"
	}
	data, err := json.Marshal(entry.Record)
	if err != nil {
		return "unavailable"
	}
	return string(data)
}

func renderMonitorHeader(ctx context.Context, out io.Writer, chain monitorChainReader) {
	fmt.Fprintln(out, "AgentVault Owner monitor — SIMULATED / Coston2 testnet")
	fmt.Fprintln(out, "policy acceptance: UNKNOWN — not retained by the demo monitor")
	fmt.Fprintln(out, "retention: latest 256 local attempts")
	if balance, err := chain.VaultBalance(ctx); err != nil || balance == nil {
		fmt.Fprintln(out, "vault balance: UNAVAILABLE")
	} else {
		fmt.Fprintf(out, "vault balance: %s atomic USDT0\n", balance.String())
	}
	if paused, err := chain.Paused(ctx); err != nil {
		fmt.Fprintln(out, "pause state: UNAVAILABLE")
	} else {
		fmt.Fprintf(out, "pause state: %t\n", paused)
	}
	if epoch, err := chain.PolicyEpoch(ctx); err != nil {
		fmt.Fprintln(out, "policy epoch: UNAVAILABLE")
	} else {
		fmt.Fprintf(out, "policy epoch: %d\n", epoch)
	}
	if machine, err := chain.ActiveMachine(ctx); err != nil || machine == (common.Address{}) {
		fmt.Fprintln(out, "active machine: UNAVAILABLE")
	} else {
		fmt.Fprintf(out, "active machine: %s (current pin; historical rotation verification deferred)\n", machine.Hex())
	}
}

func renderMonitorRecord(ctx context.Context, out io.Writer, entry ownerjournal.Entry, chain monitorChainReader, monitorKey *ecdsa.PrivateKey, decrypt monitorDecrypt) {
	if entry.Err != nil || entry.Record == nil {
		fmt.Fprintf(out, "attempt_id=%s UNAVAILABLE — record/result unavailable\n", entry.AttemptID)
		return
	}
	record := *entry.Record
	if record.State != ownerjournal.StateTerminal || record.ActionResponse == nil {
		fmt.Fprintf(out, "attempt_id=%s UNAVAILABLE — terminal result unavailable (state=%s)\n", entry.AttemptID, record.State)
		return
	}
	if len(record.InstructionID) != 66 || !strings.HasPrefix(record.InstructionID, "0x") {
		fmt.Fprintf(out, "attempt_id=%s UNVERIFIED — invalid FCC instruction ID; policy detail not decrypted\n", entry.AttemptID)
		return
	}
	instructionID := common.HexToHash(record.InstructionID)
	machine, err := chain.ActiveMachine(ctx)
	if err != nil || machine == (common.Address{}) {
		fmt.Fprintf(out, "attempt_id=%s status=%s instruction_id=%s UNVERIFIED — current active machine unavailable; policy detail not decrypted\n", entry.AttemptID, record.TerminalStatus, record.InstructionID)
		return
	}
	signer, err := fccutils.VerifyActionResponse(record.ActionResponse, fccutils.VerifyActionResponseOptions{
		ChainID:       fccutils.Coston2ChainID,
		InstructionID: instructionID,
		ActiveMachine: machine,
	})
	if err != nil {
		fmt.Fprintf(out, "attempt_id=%s status=%s instruction_id=%s UNVERIFIED — %v; policy detail not decrypted\n", entry.AttemptID, record.TerminalStatus, record.InstructionID, err)
		return
	}
	if record.TerminalStatus == ownerjournal.StatusAuthorized {
		fmt.Fprintf(out, "attempt_id=%s status=AUTHORIZED instruction_id=%s VERIFIED signer=%s current_machine=%s settlement=UNVERIFIED — authorization is not proof of payment\n", entry.AttemptID, record.InstructionID, signer.Hex(), machine.Hex())
		return
	}
	if record.TerminalStatus != ownerjournal.StatusDeclined {
		fmt.Fprintf(out, "attempt_id=%s UNAVAILABLE — terminal status unavailable\n", entry.AttemptID)
		return
	}
	plain, err := decrypt(monitorKey, record.ActionResponse.Result.Data)
	if err != nil {
		fmt.Fprintf(out, "attempt_id=%s status=DECLINED instruction_id=%s DECRYPTION FAILED — verified envelope; policy detail not shown\n", entry.AttemptID, record.InstructionID)
		return
	}
	detail, err := parseOwnerDecisionDetail(plain)
	for i := range plain {
		plain[i] = 0
	}
	if err != nil {
		fmt.Fprintf(out, "attempt_id=%s status=DECLINED instruction_id=%s DECRYPTION FAILED — verified envelope; policy detail not shown\n", entry.AttemptID, record.InstructionID)
		return
	}
	fmt.Fprintf(out, "attempt_id=%s status=DECLINED instruction_id=%s VERIFIED signer=%s current_machine=%s observed_at=%s policy decision detail: timestamp=%d payee=%s usd=%s failedRuleIds=[%s]\n",
		entry.AttemptID, record.InstructionID, signer.Hex(), machine.Hex(), record.UpdatedAt.UTC().Format(time.RFC3339), detail.Timestamp, detail.PayTo, detail.USD, strings.Join(detail.FailedRuleIDs, ","))
}

func parseOwnerDecisionDetail(plain []byte) (ownerDecisionDetail, error) {
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.DisallowUnknownFields()
	var detail ownerDecisionDetail
	if err := decoder.Decode(&detail); err != nil {
		return ownerDecisionDetail{}, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ownerDecisionDetail{}, errors.New("trailing policy detail")
	}
	if detail.Timestamp == 0 || strings.TrimSpace(detail.PayTo) == "" || strings.TrimSpace(detail.USD) == "" || len(detail.FailedRuleIDs) == 0 {
		return ownerDecisionDetail{}, errors.New("incomplete policy decision detail")
	}
	for _, rule := range detail.FailedRuleIDs {
		if strings.TrimSpace(rule) == "" {
			return ownerDecisionDetail{}, errors.New("empty failed rule ID")
		}
	}
	return detail, nil
}
