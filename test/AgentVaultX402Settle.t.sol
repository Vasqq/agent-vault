// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import { Test } from "forge-std/Test.sol";

import { AgentVault } from "../contracts/AgentVault.sol";
import { ITeeExtensionRegistry } from "../contracts/interfaces/ITeeExtensionRegistry.sol";
import { ITeeMachineRegistry } from "../contracts/interfaces/ITeeMachineRegistry.sol";
import { MockTeeRegistry } from "./mocks/MockTeeRegistry.sol";
import { SettlementUSDT0 } from "./mocks/SettlementUSDT0.sol";
import { X402Facilitator } from "./mocks/X402Facilitator.sol";

/// @title Agent x402 settle — money moves through the stock path (v4 pivot, M4)
/// @notice Consumes the agent-built payloads emitted by the Go agent client
///         (test/vectors/x402_settle.json single; x402_fixture.json = the API-07
///         3-settle fixture) and settles them through the STOCK path:
///         facilitator → token.transferWithAuthorization → Vault.isValidSignature.
///         The EIP-3009 `from` (Vault) and EIP-712 verifyingContract (token) are
///         baked into the signature, so the token + vault are placed at exactly the
///         vector's fixed addresses via `deployCodeTo`, and the chainId is pinned.
contract AgentVaultX402SettleTest is Test {
    uint8 internal constant PRODUCTION = 2;
    uint256 internal constant EXT_ID = 0x10000;

    struct Env {
        X402Facilitator facilitator;
        SettlementUSDT0 token;
        AgentVault vault;
        address machine;
        address vendor;
        uint256 funding;
    }

    /// Deploy the token + vault at the vector's fixed addresses, wire the registry,
    /// fund the vault, and pin the machine — so a Go-signed authorization validates.
    function _deploy(string memory json) internal returns (Env memory e) {
        address tokenAddr = vm.parseJsonAddress(json, ".verifyingContract");
        address vaultAddr = vm.parseJsonAddress(json, ".vault");
        e.machine = vm.parseJsonAddress(json, ".machine");
        e.vendor = vm.parseJsonAddress(json, ".to");
        e.funding = vm.parseUint(vm.parseJsonString(json, ".fundingAtomic"));
        uint256 chainId = vm.parseJsonUint(json, ".chainId");

        vm.chainId(chainId); // pin chainId BEFORE construction (token caches its EIP-712 domain)

        MockTeeRegistry reg = new MockTeeRegistry();
        deployCodeTo("SettlementUSDT0.sol:SettlementUSDT0", tokenAddr);
        deployCodeTo("AgentVault.sol:AgentVault", abi.encode(tokenAddr, address(reg), address(reg)), vaultAddr);

        e.token = SettlementUSDT0(tokenAddr);
        e.vault = AgentVault(vaultAddr);

        reg.registerSender(EXT_ID, vaultAddr);
        e.vault.initialize(address(this)); // deployer = this (deployCodeTo ran the ctor as this)
        e.vault.setExtensionId(EXT_ID);
        reg.setMachine(e.machine, PRODUCTION, EXT_ID);
        e.vault.setActiveMachine(e.machine);

        e.token.mint(vaultAddr, e.funding);

        e.facilitator = new X402Facilitator(address(0xFEE), 0);
        e.facilitator.addSupportedToken(tokenAddr);
    }

    function _payload(Env memory e, string memory json, string memory base)
        internal
        view
        returns (X402Facilitator.PaymentPayload memory p)
    {
        p.from = vm.parseJsonAddress(json, ".vault");
        p.to = e.vendor;
        p.token = address(e.token);
        p.value = vm.parseUint(vm.parseJsonString(json, string.concat(base, "value")));
        p.validAfter = vm.parseUint(vm.parseJsonString(json, string.concat(base, "validAfter")));
        p.validBefore = vm.parseUint(vm.parseJsonString(json, string.concat(base, "validBefore")));
        p.nonce = vm.parseJsonBytes32(json, string.concat(base, "nonce"));
        p.v = uint8(vm.parseJsonUint(json, string.concat(base, "v")));
        p.r = vm.parseJsonBytes32(json, string.concat(base, "r"));
        p.s = vm.parseJsonBytes32(json, string.concat(base, "s"));
    }

    // DONE-WHEN 2 — the FIRST full deterministic settle: money moves.
    function test_SingleSettle_MovesMoney() public {
        string memory json = vm.readFile("test/vectors/x402_settle.json");
        Env memory e = _deploy(json);
        // The single vector carries `value` at top level; payload fields share that scope.
        X402Facilitator.PaymentPayload memory p = _payload(e, json, ".");

        uint256 vaultBefore = e.token.balanceOf(address(e.vault));
        uint256 vendorBefore = e.token.balanceOf(e.vendor);

        e.facilitator.settlePayment(p);

        assertEq(e.token.balanceOf(address(e.vault)), vaultBefore - p.value, "vault debited exactly value");
        assertEq(e.token.balanceOf(e.vendor), vendorBefore + p.value, "vendor credited exactly value");
        assertEq(e.vault.balance(), e.token.balanceOf(address(e.vault)), "balance() tracks live token balance");
    }

    // DONE-WHEN 2 — a tampered `to` (redirect) makes the token digest mismatch, so
    // isValidSignature recovers the wrong signer → InvalidSignature revert.
    function test_TamperedTo_Reverts() public {
        string memory json = vm.readFile("test/vectors/x402_settle.json");
        Env memory e = _deploy(json);
        X402Facilitator.PaymentPayload memory p = _payload(e, json, ".");
        p.to = address(0xA77ACC); // redirect after signing
        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        e.facilitator.settlePayment(p);
    }

    function test_TamperedValue_Reverts() public {
        string memory json = vm.readFile("test/vectors/x402_settle.json");
        Env memory e = _deploy(json);
        X402Facilitator.PaymentPayload memory p = _payload(e, json, ".");
        p.value = p.value * 10; // inflate after signing
        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        e.facilitator.settlePayment(p);
    }

    // DONE-WHEN 3 — the canonical API-07 fixture: three 0.12 settlements move money,
    // no fee anywhere (each exactly 0.12); the 4th was declined agent-side (Go).
    function test_Fixture_ThreeSettleNoFee() public {
        string memory json = vm.readFile("test/vectors/x402_fixture.json");
        Env memory e = _deploy(json);
        uint256 value = vm.parseUint(vm.parseJsonString(json, ".value"));

        assertEq(e.funding, 1_000_000, "API-07 deposits 1.00 USDT0");
        assertEq(value, 120_000, "API-07 prices the resource at 0.12 USDT0");

        uint256 vaultStart = e.token.balanceOf(address(e.vault));
        uint256 vendorStart = e.token.balanceOf(e.vendor);

        for (uint256 i = 0; i < 3; i++) {
            string memory base = string.concat(".payments[", vm.toString(i), "].");
            X402Facilitator.PaymentPayload memory p;
            p.from = vm.parseJsonAddress(json, ".vault");
            p.to = e.vendor;
            p.token = address(e.token);
            p.value = value;
            p.validAfter = vm.parseUint(vm.parseJsonString(json, string.concat(base, "validAfter")));
            p.validBefore = vm.parseUint(vm.parseJsonString(json, string.concat(base, "validBefore")));
            p.nonce = vm.parseJsonBytes32(json, string.concat(base, "nonce"));
            p.v = uint8(vm.parseJsonUint(json, string.concat(base, "v")));
            p.r = vm.parseJsonBytes32(json, string.concat(base, "r"));
            p.s = vm.parseJsonBytes32(json, string.concat(base, "s"));

            uint256 vaultBefore = e.token.balanceOf(address(e.vault));
            uint256 vendorBefore = e.token.balanceOf(e.vendor);
            e.facilitator.settlePayment(p);
            // exact settlement: exactly `value` moved, no fee taken.
            assertEq(e.token.balanceOf(address(e.vault)), vaultBefore - value, "payment debits exactly 0.12 (no fee)");
            assertEq(e.token.balanceOf(e.vendor), vendorBefore + value, "vendor credited exactly 0.12 (no fee)");
        }

        // 3 × 0.12 = 0.36 out of 1.00 → 0.64 left; vendor holds 0.36.
        assertEq(e.token.balanceOf(address(e.vault)), vaultStart - 3 * value, "vault down exactly 0.36");
        assertEq(e.token.balanceOf(e.vendor), vendorStart + 3 * value, "vendor up exactly 0.36");
        assertEq(e.vault.balance(), 640_000, "Vault live balance = 0.64 after three 0.12 settlements");
    }
}
