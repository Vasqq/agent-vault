package main

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// --- pause / unpause / withdraw (ONB-11) ------------------------------------

// fakeVaultController is a vaultController test double — no chain, no
// bind.BoundContract, and structurally no proxy/gateway client at all (its
// Go type has no field for one) — mirroring owner_test.go's fakeFunder/
// fakePolicySetter. calls records every method invoked, in order, so a
// test can assert pause/unpause invoke ONLY their one send and nothing
// else (ONB-11: chain-only, no proxy/enclave/gateway dependency).
type fakeVaultController struct {
	balance *big.Int
	calls   []string

	withdrawAmt        *big.Int
	withdrawTx         common.Hash
	withdrawReceipt    *types.Receipt
	withdrawReceiptSet bool

	pauseErr, unpauseErr, withdrawErr, balanceErr error
	postBalanceErr                                error
	balanceReads                                  int
}

func (f *fakeVaultController) Pause(ctx context.Context) error {
	f.calls = append(f.calls, "pause")
	return f.pauseErr
}

func (f *fakeVaultController) Unpause(ctx context.Context) error {
	f.calls = append(f.calls, "unpause")
	return f.unpauseErr
}

func (f *fakeVaultController) Withdraw(ctx context.Context, amount *big.Int) (*types.Receipt, error) {
	f.calls = append(f.calls, "withdraw")
	f.withdrawAmt = amount
	if f.withdrawErr == nil {
		f.balance = new(big.Int).Sub(f.balance, amount)
	}
	if f.withdrawErr != nil {
		return nil, f.withdrawErr
	}
	if f.withdrawReceiptSet {
		return f.withdrawReceipt, nil
	}
	return &types.Receipt{TxHash: f.withdrawTx, Status: types.ReceiptStatusSuccessful}, nil
}

func (f *fakeVaultController) VaultBalance(ctx context.Context) (*big.Int, error) {
	f.calls = append(f.calls, "balance")
	f.balanceReads++
	if f.balanceReads > 1 && f.postBalanceErr != nil {
		return nil, f.postBalanceErr
	}
	return f.balance, f.balanceErr
}

// TestPause_SendsPauseOnly is plan Task 4 Step 1 (ONB-11): pause calls the
// Vault pause() and NOTHING else. No httptest.Server is ever stood up in
// this test — the fakeVaultController's Go type has no proxy/gateway field
// to call even if runPause tried to — so a regression that made pause
// depend on the enclave or gateway would show up as a changed
// vaultController interface, not a passing test that happens not to
// exercise the new dependency.
func TestPause_SendsPauseOnly(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(1_000_000)}

	if err := runPause(context.Background(), f); err != nil {
		t.Fatalf("runPause: %v", err)
	}

	if !reflect.DeepEqual(f.calls, []string{"pause"}) {
		t.Fatalf("calls = %v, want exactly [\"pause\"] (no balance read, no unpause/withdraw, no proxy/enclave/gateway dependency)", f.calls)
	}
}

// TestUnpause_SendsUnpauseOnly is symmetric with TestPause_SendsPauseOnly.
func TestUnpause_SendsUnpauseOnly(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(1_000_000)}

	if err := runUnpause(context.Background(), f); err != nil {
		t.Fatalf("runUnpause: %v", err)
	}

	if !reflect.DeepEqual(f.calls, []string{"unpause"}) {
		t.Fatalf("calls = %v, want exactly [\"unpause\"]", f.calls)
	}
}

// TestPause_PropagatesError proves a failing/reverted pause send (e.g. a
// non-Owner key) surfaces as an error rather than a silent success.
func TestPause_PropagatesError(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(0), pauseErr: errors.New("boom: pause reverted")}
	if err := runPause(context.Background(), f); err == nil {
		t.Fatal("runPause with a failing send: got nil error")
	}
}

// TestUnpause_PropagatesError is symmetric with TestPause_PropagatesError.
func TestUnpause_PropagatesError(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(0), unpauseErr: errors.New("boom: unpause reverted")}
	if err := runUnpause(context.Background(), f); err == nil {
		t.Fatal("runUnpause with a failing send: got nil error")
	}
}

// TestWithdraw_TransfersToOwner is plan Task 4 Step 1 (ONB-11): withdraw
// with NO amount argument (nil) withdraws the full live balance — reads
// balance, then sends withdraw(balance), in that order.
func TestWithdraw_TransfersToOwner(t *testing.T) {
	txHash := common.HexToHash("0xabc123")
	f := &fakeVaultController{balance: big.NewInt(1_000_000), withdrawTx: txHash}

	result, err := runWithdraw(context.Background(), f, nil)
	if err != nil {
		t.Fatalf("runWithdraw: %v", err)
	}
	if result.Amount.Cmp(big.NewInt(1_000_000)) != 0 || result.PostBalance.Sign() != 0 || result.TxHash != txHash {
		t.Fatalf("result = %+v, want full amount, zero post-balance, and tx %s", result, txHash.Hex())
	}
	if f.withdrawAmt == nil || f.withdrawAmt.Cmp(big.NewInt(1_000_000)) != 0 {
		t.Fatalf("Withdraw called with %s, want 1000000", f.withdrawAmt)
	}
	wantCalls := []string{"balance", "withdraw", "balance"}
	if !reflect.DeepEqual(f.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", f.calls, wantCalls)
	}
}

// TestWithdraw_PartialAmountRequested proves an explicit amount (less than
// the full balance) is forwarded to Withdraw unchanged, not silently
// replaced by the full balance.
func TestWithdraw_PartialAmountRequested(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(1_000_000)}
	amount := big.NewInt(400_000)

	result, err := runWithdraw(context.Background(), f, amount)
	if err != nil {
		t.Fatalf("runWithdraw: %v", err)
	}
	if result.Amount.Cmp(amount) != 0 || result.PostBalance.Cmp(big.NewInt(600_000)) != 0 {
		t.Fatalf("result = %+v, want amount %s and post-balance 600000", result, amount)
	}
	if f.withdrawAmt.Cmp(amount) != 0 {
		t.Fatalf("Withdraw called with %s, want %s", f.withdrawAmt, amount)
	}
}

// TestWithdraw_OverBalanceRejected is plan Task 4 Step 1 (ONB-11): an
// amount strictly greater than the live balance is rejected LOCALLY,
// before vc.Withdraw (the send seam) is ever called — proven by asserting
// the send seam ran 0 times, not just that the returned error is non-nil
// (a doomed tx must never be submitted).
func TestWithdraw_OverBalanceRejected(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(1_000_000)}
	over := new(big.Int).Add(big.NewInt(1_000_000), big.NewInt(1)) // balance + 1

	_, err := runWithdraw(context.Background(), f, over)
	if err == nil {
		t.Fatal("runWithdraw with amount > balance: got nil error, want one rejecting it")
	}

	withdrawCalls := 0
	for _, c := range f.calls {
		if c == "withdraw" {
			withdrawCalls++
		}
	}
	if withdrawCalls != 0 {
		t.Fatalf("Withdraw (the send seam) called %d times, want 0 — an over-balance amount must be rejected before any tx is sent", withdrawCalls)
	}
}

// TestWithdraw_ExactBalanceAccepted is the boundary case for
// TestWithdraw_OverBalanceRejected: amount == balance (not >) must NOT be
// rejected.
func TestWithdraw_ExactBalanceAccepted(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(1_000_000)}
	exact := big.NewInt(1_000_000)

	result, err := runWithdraw(context.Background(), f, exact)
	if err != nil {
		t.Fatalf("runWithdraw with amount == balance: %v", err)
	}
	if result.Amount.Cmp(exact) != 0 {
		t.Fatalf("withdrawn = %s, want %s", result.Amount, exact)
	}
}

// TestWithdraw_PropagatesSendError proves a failing/reverted withdraw send
// surfaces as an error.
func TestWithdraw_PropagatesSendError(t *testing.T) {
	f := &fakeVaultController{balance: big.NewInt(1_000_000), withdrawErr: errors.New("boom: withdraw reverted")}

	_, err := runWithdraw(context.Background(), f, nil)
	if err == nil {
		t.Fatal("runWithdraw with a failing send: got nil error")
	}
}

func TestWithdraw_NilReceiptFailsClosed(t *testing.T) {
	f := &fakeVaultController{
		balance:            big.NewInt(1_000_000),
		withdrawReceiptSet: true,
		withdrawReceipt:    nil,
	}

	result, err := runWithdraw(context.Background(), f, nil)
	if err == nil || strings.Contains(err.Error(), "mined") {
		t.Fatalf("runWithdraw nil receipt: result=%+v error=%v, want non-mined fail-closed error", result, err)
	}
	if !reflect.DeepEqual(f.calls, []string{"balance", "withdraw"}) {
		t.Fatalf("calls = %v, want no successful post-balance read", f.calls)
	}
	fix := withdrawFailureFix(result)
	for _, want := range []string{"do not submit another withdrawal blindly", "live balance", "known transaction"} {
		if !strings.Contains(fix, want) {
			t.Fatalf("unknown-receipt recovery %q missing %q", fix, want)
		}
	}
}

func TestWithdraw_UnsuccessfulReceiptFailsClosed(t *testing.T) {
	txHash := common.HexToHash("0xdead")
	f := &fakeVaultController{
		balance:            big.NewInt(1_000_000),
		withdrawReceiptSet: true,
		withdrawReceipt:    &types.Receipt{TxHash: txHash, Status: types.ReceiptStatusFailed},
	}

	result, err := runWithdraw(context.Background(), f, nil)
	if err == nil || !strings.Contains(err.Error(), "did not succeed") {
		t.Fatalf("runWithdraw failed receipt: result=%+v error=%v, want fail-closed status error", result, err)
	}
	if result.TxHash != txHash {
		t.Fatalf("result lost failed transaction hash: %+v", result)
	}
	if !reflect.DeepEqual(f.calls, []string{"balance", "withdraw"}) {
		t.Fatalf("calls = %v, want no successful post-balance read", f.calls)
	}
}

// TestWithdraw_PropagatesBalanceReadError proves a failing balance read
// (the chain is unreachable) surfaces as an error, and that runWithdraw
// does not attempt to send afterward.
func TestWithdraw_PropagatesBalanceReadError(t *testing.T) {
	f := &fakeVaultController{balanceErr: errors.New("boom: RPC unreachable")}

	_, err := runWithdraw(context.Background(), f, nil)
	if err == nil {
		t.Fatal("runWithdraw with a failing balance read: got nil error")
	}
	if !reflect.DeepEqual(f.calls, []string{"balance"}) {
		t.Fatalf("calls = %v, want exactly [\"balance\"] (must not attempt to send after a failed balance read)", f.calls)
	}
}

func TestWithdraw_PostBalanceFailureReportsMinedTransaction(t *testing.T) {
	txHash := common.HexToHash("0xfeed")
	f := &fakeVaultController{balance: big.NewInt(1_000_000), withdrawTx: txHash, postBalanceErr: errors.New("RPC read failed")}
	result, err := runWithdraw(context.Background(), f, nil)
	if err == nil || !strings.Contains(err.Error(), txHash.Hex()) || !strings.Contains(err.Error(), "post-withdraw") {
		t.Fatalf("result=%+v error=%v, want explicit mined-tx/post-read failure", result, err)
	}
	if result.TxHash != txHash || result.Amount.Cmp(big.NewInt(1_000_000)) != 0 {
		t.Fatalf("partial result lost mined transaction evidence: %+v", result)
	}
	fix := withdrawFailureFix(result)
	if !strings.Contains(fix, "do not submit another withdrawal blindly") || !strings.Contains(fix, txHash.Hex()) || !strings.Contains(fix, "agentvault status") {
		t.Fatalf("unsafe post-mine recovery guidance: %q", fix)
	}
}

func TestWithdrawResult_ConcreteAuditEvidence(t *testing.T) {
	txHash := common.HexToHash("0x1234")
	owner := common.HexToAddress("0x1111111111111111111111111111111111111111")
	vault := common.HexToAddress("0x2222222222222222222222222222222222222222")
	r := withdrawResultFrom(withdrawExecution{
		Amount: big.NewInt(1_000_000), PostBalance: big.NewInt(0), TxHash: txHash,
	}, owner, vault)
	if r.ToOwner != owner.Hex() || r.FromVault != vault.Hex() || r.TxHash != txHash.Hex() || r.AmountUSDT0 != "1.00" || r.AmountAtomic != "1000000" || r.VaultBalanceAfterAtomic != "0" {
		t.Fatalf("withdraw result = %+v", r)
	}
	if r.ExplorerURL != "https://coston2-explorer.flare.network/tx/"+txHash.Hex() {
		t.Fatalf("explorer URL = %q", r.ExplorerURL)
	}
	text := r.String()
	for _, want := range []string{owner.Hex(), vault.Hex(), txHash.Hex(), r.ExplorerURL, "1.00 USDT0", "1000000 atomic", "0.00 USDT0", "0 atomic"} {
		if !strings.Contains(text, want) {
			t.Errorf("withdraw output missing %q:\n%s", want, text)
		}
	}
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"fromVault":"` + vault.Hex(), `"toOwner":"` + owner.Hex(), `"txHash":"` + txHash.Hex(), `"amountUsdt0":"1.00"`, `"vaultBalanceAfterAtomic":"0"`} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("withdraw JSON missing %q: %s", want, encoded)
		}
	}
}
