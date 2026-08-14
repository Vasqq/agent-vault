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
	ownerKey, err := loadOwnerPrivateKeyFromWorkingDirectory()
	if err != nil {
		return fmt.Errorf("read Owner key: %w", err)
	}
	monitorKey, _, err := ownerMonitorKey(ownerKey)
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
	monitorColor = monitorColorEnabled(cmd.OutOrStdout())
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
	fmt.Fprintln(out, "┌─ AgentVault Owner monitor ─────────────────────────────────────────")
	if balance, err := chain.VaultBalance(ctx); err != nil || balance == nil {
		writeMonitorHeaderField(out, "vault balance", "UNAVAILABLE")
	} else {
		writeMonitorHeaderField(out, "vault balance", balance.String()+" atomic USDT0")
	}
	if epoch, err := chain.PolicyEpoch(ctx); err != nil {
		writeMonitorHeaderField(out, "policy epoch", "UNAVAILABLE")
	} else {
		writeMonitorHeaderField(out, "policy epoch", fmt.Sprintf("%d", epoch))
	}
	if paused, err := chain.Paused(ctx); err != nil {
		writeMonitorHeaderField(out, "pause", "UNAVAILABLE")
	} else {
		writeMonitorHeaderField(out, "pause", fmt.Sprintf("%t", paused))
	}
	if machine, err := chain.ActiveMachine(ctx); err != nil || machine == (common.Address{}) {
		writeMonitorHeaderField(out, "active machine", "UNAVAILABLE")
	} else {
		writeMonitorHeaderField(out, "active machine", machine.Hex()+" (current pin; historical rotation verification deferred)")
	}
	fmt.Fprintln(out, "│ retention: latest 256 local attempts")
	fmt.Fprintln(out, "│ policy acceptance: UNKNOWN — not retained by the demo monitor")
	fmt.Fprintln(out, "└──────────────────────────────────────────────────────────────────")
}

func renderMonitorRecord(ctx context.Context, out io.Writer, entry ownerjournal.Entry, chain monitorChainReader, monitorKey *ecdsa.PrivateKey, decrypt monitorDecrypt) {
	if entry.Err != nil || entry.Record == nil {
		writeMonitorBlock(out, "UNAVAILABLE", entry.AttemptID, "", "record/result unavailable")
		return
	}
	record := *entry.Record
	if record.State != ownerjournal.StateTerminal || record.ActionResponse == nil {
		writeMonitorBlock(out, "UNAVAILABLE", entry.AttemptID, "", fmt.Sprintf("terminal result unavailable (state=%s)", record.State))
		return
	}
	if len(record.InstructionID) != 66 || !strings.HasPrefix(record.InstructionID, "0x") {
		writeMonitorBlock(out, "UNVERIFIED", entry.AttemptID, record.InstructionID, "invalid FCC instruction ID; policy detail not decrypted")
		return
	}
	instructionID := common.HexToHash(record.InstructionID)
	machine, err := chain.ActiveMachine(ctx)
	if err != nil || machine == (common.Address{}) {
		writeMonitorBlock(out, "UNVERIFIED", entry.AttemptID, record.InstructionID, "current active machine unavailable; policy detail not decrypted")
		return
	}
	signer, err := fccutils.VerifyActionResponse(record.ActionResponse, fccutils.VerifyActionResponseOptions{
		ChainID:       fccutils.Coston2ChainID,
		InstructionID: instructionID,
		ActiveMachine: machine,
	})
	if err != nil {
		writeMonitorBlock(out, "UNVERIFIED", entry.AttemptID, record.InstructionID, fmt.Sprintf("%v; policy detail not decrypted", err))
		return
	}
	if record.TerminalStatus == ownerjournal.StatusAuthorized {
		writeMonitorBlock(out, "AUTHORIZED", entry.AttemptID, record.InstructionID,
			fmt.Sprintf("envelope: %s signer=%s current_machine=%s", monitorColorize(ansiGreen, "VERIFIED"), signer.Hex(), machine.Hex()),
			"settlement=UNVERIFIED — authorization is not proof of payment",
		)
		return
	}
	if record.TerminalStatus != ownerjournal.StatusDeclined {
		writeMonitorBlock(out, "UNAVAILABLE", entry.AttemptID, record.InstructionID, "terminal status unavailable")
		return
	}
	plain, err := decrypt(monitorKey, record.ActionResponse.Result.Data)
	if err != nil {
		writeMonitorBlock(out, "DECLINED", entry.AttemptID, record.InstructionID, "DECRYPTION FAILED — verified envelope; policy detail not shown")
		return
	}
	detail, err := parseOwnerDecisionDetail(plain)
	for i := range plain {
		plain[i] = 0
	}
	if err != nil {
		writeMonitorBlock(out, "DECLINED", entry.AttemptID, record.InstructionID, "DECRYPTION FAILED — verified envelope; policy detail not shown")
		return
	}
	writeMonitorBlock(out, "DECLINED", entry.AttemptID, record.InstructionID,
		fmt.Sprintf("envelope: %s signer=%s current_machine=%s", monitorColorize(ansiGreen, "VERIFIED"), signer.Hex(), machine.Hex()),
		fmt.Sprintf("observed_at: %s", record.UpdatedAt.UTC().Format(time.RFC3339)),
		fmt.Sprintf("rule fired: %s", strings.Join(detail.FailedRuleIDs, ",")),
		fmt.Sprintf("amount: usd=%s payTo=%s", detail.USD, detail.PayTo),
		fmt.Sprintf("timestamp: %d", detail.Timestamp),
	)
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
