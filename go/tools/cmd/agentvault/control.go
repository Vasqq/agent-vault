// control.go is Task 4 of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// the three chain-only Owner controls — 'agentvault pause', 'agentvault
// unpause', and 'agentvault withdraw [amount]' (ONB-11). These are the
// Owner's escape hatch (contracts/AgentVault.sol's own VLT-31/32/33/34
// doc comments, ~:304-329): pause makes the next requestPayment revert
// on-chain, withdraw pulls USDT0 straight to the Owner with no off-chain
// service involved, and both work while the enclave AND the gateway are
// offline — they touch only the chain.
//
// Re-authors nothing new: pause()/unpause()/withdraw(uint256) are the
// exact sends go/tools/cmd/x402-demo/main.go's beat 6 already proves live
// on Coston2 (~:775-796), and the Owner-key signing path is owner.go's own
// newOwnerChainHandle/send/sendOrRevertErr (Task 1) — REUSED here, not
// re-derived, so there is exactly one place in this CLI that dials the
// chain and signs with DEPLOYMENT_PRIVATE_KEY.
//
// Deliberately narrow: vaultController below exposes only the four methods
// these three commands need (Pause/Unpause/Withdraw/VaultBalance) — no
// proxy URL, no gateway URL, nothing that could make 'pause' or 'withdraw'
// accidentally depend on either being up (ONB-11's own "works with the
// enclave and gateway offline").
package main

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"
	"strings"

	"sign-extension/tools/pkg/support"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	"github.com/spf13/cobra"
)

// controlVaultABI exposes only the four Vault methods pause/unpause/
// withdraw need — mirrors owner.go's ownerVaultABI and health.go's
// healthVaultABI (a deliberate minimal-capability-surface per contract
// handle, not an oversight). balance() is read before a withdraw to
// enforce ONB-11's "reject an over-balance amount before sending" — the
// same live balance (VLT-21: USDT0.balanceOf(vault), no separate
// accumulator) owner.go's chainFunder and health.go's chainHealthReader
// already read.
const controlVaultABI = `[
 {"type":"function","name":"pause","stateMutability":"nonpayable","inputs":[],"outputs":[]},
 {"type":"function","name":"unpause","stateMutability":"nonpayable","inputs":[],"outputs":[]},
 {"type":"function","name":"withdraw","stateMutability":"nonpayable","inputs":[{"name":"amount","type":"uint256"}],"outputs":[]},
 {"type":"function","name":"balance","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"uint256"}]}
]`

// vaultController is the on-chain capability pause/unpause/withdraw need:
// three Owner-signed sends plus the one read withdraw's pre-flight check
// needs. Production (chainVaultController) signs with the Owner key via
// owner.go's newOwnerChainHandle; tests inject a fake — no live chain, no
// proxy, no gateway (mirrors owner.go's funder/policySetter seams).
type vaultController interface {
	Pause(ctx context.Context) error
	Unpause(ctx context.Context) error
	Withdraw(ctx context.Context, amount *big.Int) (*types.Receipt, error)
	VaultBalance(ctx context.Context) (*big.Int, error)
}

// chainVaultController is the production vaultController: mirrors
// x402-demo's beat 6 pause()/unpause()/withdraw(amount) sends (main.go
// ~:778-796) against the Owner's own deployed Vault. It reuses owner.go's
// newOwnerChainHandle + send/sendOrRevertErr — the SAME Owner-key signing
// path 'fund' and 'policy set' already use — rather than dialing the chain
// or loading the Owner key a second time.
type chainVaultController struct {
	s      *support.Support
	vaultC *bind.BoundContract
}

func newChainVaultController(inst Instance, ownerKey *ecdsa.PrivateKey) (*chainVaultController, error) {
	s, err := newOwnerChainHandle(inst.RPCURL, ownerKey)
	if err != nil {
		return nil, err
	}
	vAbi, err := abi.JSON(strings.NewReader(controlVaultABI))
	if err != nil {
		return nil, fmt.Errorf("internal: parse vault ABI: %w", err)
	}
	vault := common.HexToAddress(inst.Vault)
	return &chainVaultController{
		s:      s,
		vaultC: bind.NewBoundContract(vault, vAbi, s.ChainClient, s.ChainClient, s.ChainClient),
	}, nil
}

func (c *chainVaultController) Pause(ctx context.Context) error {
	return sendOrRevertErr(ctx, c.s, c.vaultC, "pause")
}

func (c *chainVaultController) Unpause(ctx context.Context) error {
	return sendOrRevertErr(ctx, c.s, c.vaultC, "unpause")
}

func (c *chainVaultController) Withdraw(ctx context.Context, amount *big.Int) (*types.Receipt, error) {
	return sendOrRevertReceipt(ctx, c.s, c.vaultC, "withdraw", amount)
}

func (c *chainVaultController) VaultBalance(ctx context.Context) (*big.Int, error) {
	var out []interface{}
	if err := c.vaultC.Call(&bind.CallOpts{Context: ctx}, &out, "balance"); err != nil {
		return nil, err
	}
	return out[0].(*big.Int), nil
}

// ---- pause / unpause (ONB-11) ----------------------------------------------

// runPause is ONB-11's pause orchestration: calls vc.Pause and NOTHING
// else — no balance read, no proxy/enclave/gateway call — so pausing a
// Vault is possible with every off-chain piece of this stack down.
func runPause(ctx context.Context, vc vaultController) error {
	return vc.Pause(ctx)
}

// runUnpause is symmetric with runPause.
func runUnpause(ctx context.Context, vc vaultController) error {
	return vc.Unpause(ctx)
}

// pauseStateResult is the shared 'agentvault pause'/'agentvault unpause'
// --json shape: the single boolean either command changed.
type pauseStateResult struct {
	Paused bool `json:"paused"`
}

func (r pauseStateResult) String() string {
	if r.Paused {
		return "Vault paused — requestPayment now reverts instantly until 'agentvault unpause'"
	}
	return "Vault unpaused — requestPayment is enabled again"
}

func runPauseCmd(cmd *cobra.Command, args []string) error {
	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}
	ownerKey, err := loadOwnerPrivateKeyFromWorkingDirectory()
	if err != nil {
		failWith(fmt.Sprintf("read Owner key: %v", err), "put DEPLOYMENT_PRIVATE_KEY in the private root .env and run 'chmod 600 .env'; do not export or source it")
		return nil
	}
	vc, err := newChainVaultController(inst, ownerKey)
	if err != nil {
		failWith(fmt.Sprintf("connect to chain: %v", err), "check Instance.RPCURL and the Owner key in the private root .env")
		return nil
	}
	if err := runPause(cmd.Context(), vc); err != nil {
		failWith(fmt.Sprintf("pause: %v", err), "check the Owner key holds C2FLR for gas, then re-run 'agentvault pause'")
		return nil
	}
	emit(pauseStateResult{Paused: true})
	return nil
}

func runUnpauseCmd(cmd *cobra.Command, args []string) error {
	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}
	ownerKey, err := loadOwnerPrivateKeyFromWorkingDirectory()
	if err != nil {
		failWith(fmt.Sprintf("read Owner key: %v", err), "put DEPLOYMENT_PRIVATE_KEY in the private root .env and run 'chmod 600 .env'; do not export or source it")
		return nil
	}
	vc, err := newChainVaultController(inst, ownerKey)
	if err != nil {
		failWith(fmt.Sprintf("connect to chain: %v", err), "check Instance.RPCURL and the Owner key in the private root .env")
		return nil
	}
	if err := runUnpause(cmd.Context(), vc); err != nil {
		failWith(fmt.Sprintf("unpause: %v", err), "check the Owner key holds C2FLR for gas, then re-run 'agentvault unpause'")
		return nil
	}
	emit(pauseStateResult{Paused: false})
	return nil
}

// ---- withdraw (ONB-11) ------------------------------------------------------

// runWithdraw is ONB-11's withdraw orchestration. amount == nil means
// "withdraw the full live balance" ('agentvault withdraw' with no
// argument); a non-nil amount is used as-is UNLESS it exceeds the live
// balance, in which case it is rejected here — before vc.Withdraw is ever
// called — so an Owner typo never pays gas for a guaranteed on-chain
// revert (the contract has the same guard, VLT-33's
// require(amount <= balance()) in contracts/AgentVault.sol ~:326, but
// discovering that after paying gas is worse than a local check that
// costs nothing).
type withdrawExecution struct {
	Amount      *big.Int
	PostBalance *big.Int
	TxHash      common.Hash
}

func runWithdraw(ctx context.Context, vc vaultController, amount *big.Int) (withdrawExecution, error) {
	var result withdrawExecution
	balance, err := vc.VaultBalance(ctx)
	if err != nil {
		return result, fmt.Errorf("read Vault balance: %w", err)
	}
	if amount == nil {
		amount = new(big.Int).Set(balance)
	} else if amount.Cmp(balance) > 0 {
		return result, fmt.Errorf("withdraw amount %s exceeds live Vault balance %s", amount, balance)
	}
	result.Amount = new(big.Int).Set(amount)
	receipt, err := vc.Withdraw(ctx, amount)
	if err != nil {
		return result, fmt.Errorf("withdraw: %w", err)
	}
	if receipt == nil {
		return result, fmt.Errorf("withdraw returned no transaction receipt; transaction outcome is unknown")
	}
	result.TxHash = receipt.TxHash
	if receipt.Status != types.ReceiptStatusSuccessful {
		return result, fmt.Errorf("withdraw transaction %s did not succeed (receipt status %d)", result.TxHash.Hex(), receipt.Status)
	}
	post, err := vc.VaultBalance(ctx)
	if err != nil {
		return result, fmt.Errorf("withdraw mined in tx %s, but read post-withdraw Vault balance: %w", result.TxHash.Hex(), err)
	}
	result.PostBalance = post
	return result, nil
}

type withdrawResult struct {
	AmountUSDT0             string `json:"amountUsdt0"`
	AmountAtomic            string `json:"amountAtomic"`
	FromVault               string `json:"fromVault"`
	ToOwner                 string `json:"toOwner"`
	TxHash                  string `json:"txHash"`
	ExplorerURL             string `json:"explorerUrl"`
	VaultBalanceAfterUSDT0  string `json:"vaultBalanceAfterUsdt0"`
	VaultBalanceAfterAtomic string `json:"vaultBalanceAfterAtomic"`
}

func (r withdrawResult) String() string {
	return fmt.Sprintf("Withdrew %s USDT0 (%s atomic)\nFrom Vault: %s\nTo Owner: %s\nTransaction: %s\nExplorer: %s\nVault balance after: %s USDT0 (%s atomic)",
		r.AmountUSDT0, r.AmountAtomic, r.FromVault, r.ToOwner, r.TxHash, r.ExplorerURL,
		r.VaultBalanceAfterUSDT0, r.VaultBalanceAfterAtomic)
}

func withdrawResultFrom(execution withdrawExecution, owner, vault common.Address) withdrawResult {
	return withdrawResult{
		AmountUSDT0: formatUSDT0(execution.Amount), AmountAtomic: execution.Amount.String(),
		FromVault: vault.Hex(), ToOwner: owner.Hex(), TxHash: execution.TxHash.Hex(),
		ExplorerURL:            "https://coston2-explorer.flare.network/tx/" + execution.TxHash.Hex(),
		VaultBalanceAfterUSDT0: formatUSDT0(execution.PostBalance), VaultBalanceAfterAtomic: execution.PostBalance.String(),
	}
}

func withdrawFailureFix(execution withdrawExecution) string {
	if execution.TxHash != (common.Hash{}) {
		return fmt.Sprintf("do not submit another withdrawal blindly; inspect https://coston2-explorer.flare.network/tx/%s and run 'agentvault status' to reconcile the live balance", execution.TxHash.Hex())
	}
	return "do not submit another withdrawal blindly; inspect the live balance with 'agentvault status' and any known transaction hash before deciding whether to retry"
}

func runWithdrawCmd(cmd *cobra.Command, args []string) error {
	var amount *big.Int
	if len(args) == 1 {
		a, ok := new(big.Int).SetString(args[0], 10)
		if !ok || a.Sign() <= 0 {
			failWith(fmt.Sprintf("invalid amount %q", args[0]),
				"pass a positive integer of atomic USDT0 units (e.g. 1000000 = 1.00), or omit the amount to withdraw the full Vault balance")
			return nil
		}
		amount = a
	}

	inst, err := LoadInstance(defaultInstancePath())
	if err != nil {
		failWith(err.Error(), "run 'agentvault up' first")
		return nil
	}

	ownerKey, err := loadOwnerPrivateKeyFromWorkingDirectory()
	if err != nil {
		failWith(fmt.Sprintf("read Owner key: %v", err), "put DEPLOYMENT_PRIVATE_KEY in the private root .env and run 'chmod 600 .env'; do not export or source it")
		return nil
	}
	owner := crypto.PubkeyToAddress(ownerKey.PublicKey)
	vc, err := newChainVaultController(inst, ownerKey)
	if err != nil {
		failWith(fmt.Sprintf("connect to chain: %v", err), "check Instance.RPCURL and the Owner key in the private root .env")
		return nil
	}

	execution, err := runWithdraw(cmd.Context(), vc, amount)
	if err != nil {
		failWith(fmt.Sprintf("withdraw: %v", err), withdrawFailureFix(execution))
		return nil
	}

	emit(withdrawResultFrom(execution, owner, common.HexToAddress(inst.Vault)))
	return nil
}
