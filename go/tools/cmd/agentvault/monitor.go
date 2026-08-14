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
	cmd := &cobra.Command{
		Use:   "monitor",
		Short: "Watch verified Owner-only payment outcomes.",
		RunE:  runMonitorCmd,
	}
	cmd.Flags().Bool("since-start", false, "render only attempts observed after this monitor run starts, skipping the retained backlog")
	return cmd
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
	sinceStart, _ := cmd.Flags().GetBool("since-start")
	monitorColor = monitorColorEnabled(cmd.OutOrStdout())
	fmt.Fprintf(cmd.OutOrStdout(), "vault: %s\n", inst.Vault)
	return runMonitor(cmd.Context(), cmd.OutOrStdout(), source, chain, monitorKey, decryptOwnerDetail, sinceStart, 250*time.Millisecond)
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

// runMonitor drives the append-only poll loop. When sinceStart is true, the
// journal's pre-existing attempt_ids are snapshotted once at startup and
// permanently excluded from rendering — even once they resolve to a
// terminal outcome on a later poll — so only attempts first observed after
// this run started are ever shown.
func runMonitor(ctx context.Context, out io.Writer, source monitorEntrySource, chain monitorChainReader, monitorKey *ecdsa.PrivateKey, decrypt monitorDecrypt, sinceStart bool, pollInterval time.Duration) error {
	if pollInterval <= 0 {
		pollInterval = 250 * time.Millisecond
	}
	renderMonitorHeader(ctx, out, chain, sinceStart)
	renderedTerminal := make(map[string]bool)
	if sinceStart {
		entries, err := source()
		if err != nil {
			return fmt.Errorf("read Owner journal: %w", err)
		}
		for _, entry := range entries {
			renderedTerminal[entry.AttemptID] = true
		}
	}
	render := func() error {
		entries, err := source()
		if err != nil {
			return fmt.Errorf("read Owner journal: %w", err)
		}
		for _, entry := range entries {
			if renderedTerminal[entry.AttemptID] {
				continue
			}
			if renderMonitorRecord(ctx, out, entry, chain, monitorKey, decrypt) {
				renderedTerminal[entry.AttemptID] = true
			}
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

func renderMonitorHeader(ctx context.Context, out io.Writer, chain monitorChainReader, sinceStart bool) {
	fmt.Fprintln(out, "┌─ AgentVault Owner monitor ─────────────────────────────────────────")
	if balance, err := chain.VaultBalance(ctx); err != nil || balance == nil {
		writeMonitorHeaderField(out, "vault balance", "UNAVAILABLE")
	} else {
		writeMonitorHeaderField(out, "vault balance", formatUSDT0(balance)+" USDT0")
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
	if sinceStart {
		fmt.Fprintln(out, "│ retention: session only — attempts observed after this run started")
	} else {
		fmt.Fprintln(out, "│ retention: latest 256 local attempts")
	}
	fmt.Fprintln(out, "│ policy acceptance: UNKNOWN — not retained by the demo monitor")
	fmt.Fprintln(out, "└──────────────────────────────────────────────────────────────────")
}

// renderMonitorRecord renders one journal entry's outcome and reports
// whether it rendered a terminal (final) block. A non-terminal in-flight
// record is held — nothing is written, and it reports false so the caller
// (runMonitor) knows to poll again rather than mark the attempt as done.
// Corrupt/missing data and terminal records both always render (and report
// true), because neither can resolve further.
func renderMonitorRecord(ctx context.Context, out io.Writer, entry ownerjournal.Entry, chain monitorChainReader, monitorKey *ecdsa.PrivateKey, decrypt monitorDecrypt) bool {
	if entry.Err != nil || entry.Record == nil {
		writeMonitorBlock(out, "UNAVAILABLE", entry.AttemptID, "", "record/result unavailable")
		return true
	}
	record := *entry.Record
	if record.State != ownerjournal.StateTerminal {
		return false
	}
	if record.ActionResponse == nil {
		writeMonitorBlock(out, "UNAVAILABLE", entry.AttemptID, "", "terminal record missing action response")
		return true
	}
	if len(record.InstructionID) != 66 || !strings.HasPrefix(record.InstructionID, "0x") {
		writeMonitorBlock(out, "UNVERIFIED", entry.AttemptID, record.InstructionID, "invalid FCC instruction ID; policy detail not decrypted")
		return true
	}
	instructionID := common.HexToHash(record.InstructionID)
	machine, err := chain.ActiveMachine(ctx)
	if err != nil || machine == (common.Address{}) {
		writeMonitorBlock(out, "UNVERIFIED", entry.AttemptID, record.InstructionID, "current active machine unavailable; policy detail not decrypted")
		return true
	}
	signer, err := fccutils.VerifyActionResponse(record.ActionResponse, fccutils.VerifyActionResponseOptions{
		ChainID:       fccutils.Coston2ChainID,
		InstructionID: instructionID,
		ActiveMachine: machine,
	})
	if err != nil {
		writeMonitorBlock(out, "UNVERIFIED", entry.AttemptID, record.InstructionID, fmt.Sprintf("%v; policy detail not decrypted", err))
		return true
	}
	if record.TerminalStatus == ownerjournal.StatusAuthorized {
		writeMonitorBlock(out, "AUTHORIZED", entry.AttemptID, record.InstructionID,
			fmt.Sprintf("envelope: %s signer=%s current_machine=%s", monitorColorize(ansiGreen, "VERIFIED"), signer.Hex(), machine.Hex()),
			"settlement=UNVERIFIED — authorization is not proof of payment",
		)
		return true
	}
	if record.TerminalStatus != ownerjournal.StatusDeclined {
		writeMonitorBlock(out, "UNAVAILABLE", entry.AttemptID, record.InstructionID, "terminal status unavailable")
		return true
	}
	plain, err := decrypt(monitorKey, record.ActionResponse.Result.Data)
	if err != nil {
		writeMonitorBlock(out, "DECLINED", entry.AttemptID, record.InstructionID, "DECRYPTION FAILED — verified envelope; policy detail not shown")
		return true
	}
	detail, err := parseOwnerDecisionDetail(plain)
	for i := range plain {
		plain[i] = 0
	}
	if err != nil {
		writeMonitorBlock(out, "DECLINED", entry.AttemptID, record.InstructionID, "DECRYPTION FAILED — verified envelope; policy detail not shown")
		return true
	}
	writeMonitorBlock(out, "DECLINED", entry.AttemptID, record.InstructionID,
		fmt.Sprintf("envelope: %s signer=%s current_machine=%s", monitorColorize(ansiGreen, "VERIFIED"), signer.Hex(), machine.Hex()),
		fmt.Sprintf("observed_at: %s", record.UpdatedAt.UTC().Format(time.RFC3339)),
		fmt.Sprintf("rule fired: %s", strings.Join(detail.FailedRuleIDs, ",")),
		fmt.Sprintf("amount: usd=%s payTo=%s", detail.USD, detail.PayTo),
		fmt.Sprintf("timestamp: %d", detail.Timestamp),
	)
	return true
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
