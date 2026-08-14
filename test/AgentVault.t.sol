// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import { Test } from "forge-std/Test.sol";
import { MessageHashUtils } from "@openzeppelin/contracts/utils/cryptography/MessageHashUtils.sol";
import { IERC1271 } from "@openzeppelin/contracts/interfaces/IERC1271.sol";

import { AgentVault } from "../contracts/AgentVault.sol";
import { ITeeExtensionRegistry } from "../contracts/interfaces/ITeeExtensionRegistry.sol";
import { ITeeMachineRegistry } from "../contracts/interfaces/ITeeMachineRegistry.sol";
import { MockTeeRegistry } from "./mocks/MockTeeRegistry.sol";
import { MockUSDT0 } from "./mocks/MockUSDT0.sol";
import { MockReentrantToken } from "./mocks/MockReentrantToken.sol";
import { SettlementUSDT0 } from "./mocks/SettlementUSDT0.sol";
import { X402Facilitator } from "./mocks/X402Facilitator.sol";

/// @title AgentVault EIP-1271 settlement suite (v4 pivot)
/// @notice The post-pivot owned-Vault suite. The retired custom `Vault.settle` /
///         `PaymentAuthorization` path is gone; settlement now runs the STOCK
///         x402 path — facilitator → EIP-3009 token → the Vault's EIP-1271
///         `isValidSignature` (VLT-15/16/27/31). Ordered by the milestone's
///         DONE-WHEN list:
///           1. [LOAD-BEARING] the registry read INSIDE `isValidSignature` under
///              the token's `SignatureChecker` STATICCALL — the one crypto gap the
///              PoC's pinned-address vault never exercised.
///           2. the 8 PoC cases folded against the REAL Vault.
///           3. the full owned-Vault suite (custody, epoch/routing, pause,
///              withdraw, machine pin/rotate, setExtensionId, init, constructors).
contract AgentVaultTest is Test {
    // Mirrors of the Vault events, for expectEmit.
    event Deposited(address indexed from, uint256 amount);
    event PolicySet(uint64 policyEpoch);
    event PaymentRequested(bytes32 instructionId);
    event Withdrawn(address indexed to, uint256 amount);
    event Paused();
    event Unpaused();
    event ActiveMachineSet(address indexed oldTee, address indexed newTee);

    // Registry TeeStatus enum (Coston2 new diamond).
    uint8 internal constant NONE = 0;
    uint8 internal constant INITIALIZED = 1;
    uint8 internal constant PRODUCTION = 2;
    uint8 internal constant SUSPENDED = 3;

    uint256 internal constant EXT_ID = 0x10000;
    uint256 internal constant OTHER_EXT = 0x20000;

    uint256 internal constant VALUE = 10_000_000; // 10 USDT0 @ 6 decimals
    uint256 internal constant FUNDING = 1_000 * VALUE; // vault seed

    bytes4 internal constant MAGIC_VALUE = 0x1626ba7e;
    bytes4 internal constant INVALID = 0xffffffff;

    MockTeeRegistry internal reg;
    SettlementUSDT0 internal token;
    X402Facilitator internal facilitator;
    AgentVault internal vault;

    // The pinned machine — a local key faithfully mimicking Flare's TEE `/sign`
    // convention. The vault itself holds NO private key.
    uint256 internal constant TEE_PK = 0xA11CE;
    address internal teeMachine;

    // A rogue key that is registered PRODUCTION in THIS extension but is NOT the
    // pinned machine — isolates the pin check (VLT-16 signer ≠ activeMachine).
    uint256 internal constant ROGUE_PK = 0xB0B;
    address internal rogue;

    // A plain EOA payer (backward-compat path).
    uint256 internal constant EOA_PK = 0xE0A;

    address internal vendor = address(0xBEE5);
    address internal feeRecipient = address(0xFEE);
    address internal stranger = address(0x5555);

    function setUp() public {
        teeMachine = vm.addr(TEE_PK);
        rogue = vm.addr(ROGUE_PK);

        reg = new MockTeeRegistry();
        token = new SettlementUSDT0();
        facilitator = new X402Facilitator(feeRecipient, 0);
        facilitator.addSupportedToken(address(token));

        vault = new AgentVault(
            address(token),
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );

        reg.registerSender(EXT_ID, address(vault));
        vault.initialize(address(this));
        vault.setExtensionId(EXT_ID);

        reg.setMachine(teeMachine, PRODUCTION, EXT_ID);
        vault.setActiveMachine(teeMachine);

        // A second PRODUCTION machine in the same extension, deliberately NOT pinned.
        reg.setMachine(rogue, PRODUCTION, EXT_ID);

        // Fund via the deposit flow so BOTH the actual token balance (which
        // settlement spends) and the Vault's recorded `balance` (which
        // deposit/withdraw account against) are seeded. Post-pivot these two
        // diverge once a settlement runs — settlement moves token balance via the
        // token and does NOT debit the recorded `balance` (the authorizer is
        // view-only, VLT-26/27).
        token.mint(address(this), FUNDING);
        token.approve(address(vault), FUNDING);
        vault.deposit(FUNDING);

        vm.warp(1_000_000);
    }

    // ==================================================================
    // Helpers
    // ==================================================================

    /// @dev The settlement token's EIP-712 `_hashTypedDataV4` output, reconstructed
    ///      from the token's own domain separator + typehash — the digest passed to
    ///      `isValidSignature` as `hash`.
    function _digest(address from, address to, uint256 value, uint256 va, uint256 vb, bytes32 nonce)
        internal
        view
        returns (bytes32)
    {
        bytes32 structHash =
            keccak256(abi.encode(token.TRANSFER_WITH_AUTHORIZATION_TYPEHASH(), from, to, value, va, vb, nonce));
        return keccak256(abi.encodePacked(hex"1901", token.DOMAIN_SEPARATOR(), structHash));
    }

    /// @dev TEE `/sign` convention: Flare signs EIP-191(keccak256(message)); fed the
    ///      EIP-712 preimage it yields EIP-191(digest). The token passes the RAW
    ///      digest to the vault; the vault applies the EIP-191 prefix internally.
    function _teeSign(uint256 pk, bytes32 digest) internal pure returns (uint8 v, bytes32 r, bytes32 s) {
        (v, r, s) = vm.sign(pk, MessageHashUtils.toEthSignedMessageHash(digest));
    }

    /// @dev Standard EIP-712: an EOA signs the raw 712 digest directly.
    function _eoaSign(uint256 pk, bytes32 digest) internal pure returns (uint8 v, bytes32 r, bytes32 s) {
        (v, r, s) = vm.sign(pk, digest);
    }

    function _sig(uint8 v, bytes32 r, bytes32 s) internal pure returns (bytes memory) {
        return abi.encodePacked(r, s, v);
    }

    function _payload(address from, address to, uint256 value, uint256 va, uint256 vb, bytes32 nonce, uint8 v, bytes32 r, bytes32 s)
        internal
        view
        returns (X402Facilitator.PaymentPayload memory)
    {
        return X402Facilitator.PaymentPayload({
            from: from,
            to: to,
            token: address(token),
            value: value,
            validAfter: va,
            validBefore: vb,
            nonce: nonce,
            v: v,
            r: r,
            s: s
        });
    }

    function _window() internal view returns (uint256 va, uint256 vb) {
        va = block.timestamp - 100;
        vb = block.timestamp + 100;
    }

    /// @dev Settle a TEE-signed authorization through the real facilitator path.
    function _settleFromVault(address to, uint256 value, bytes32 nonce) internal {
        (uint256 va, uint256 vb) = _window();
        bytes32 digest = _digest(address(vault), to, value, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);
        facilitator.settlePayment(_payload(address(vault), to, value, va, vb, nonce, v, r, s));
    }

    // ==================================================================
    // DONE-WHEN 1 — [LOAD-BEARING] registry read INSIDE isValidSignature,
    // under the token's SignatureChecker STATICCALL. The PoC's vault pinned a
    // plain immutable address and never did a registry read inside the view;
    // this proves the nested static registry read holds and gates settlement.
    // ==================================================================

    /// Positive: settling through the (SignatureChecker-patched) token + facilitator
    /// invokes the Vault's `isValidSignature`, which performs the nested STATIC
    /// registry read (status PRODUCTION + extension match) and returns the magic
    /// value — money moves. (VLT-15/16/26/27)
    function test_RegistryInsideStaticcall_Settles_MovesTokens() public {
        uint256 vaultBefore = token.balanceOf(address(vault));
        uint256 vendorBefore = token.balanceOf(vendor);

        _settleFromVault(vendor, VALUE, keccak256("dw1-happy"));

        assertEq(token.balanceOf(address(vault)), vaultBefore - VALUE, "vault debited exactly value");
        assertEq(token.balanceOf(vendor), vendorBefore + VALUE, "vendor credited exactly value");
    }

    /// The nested registry read really runs under a STATICCALL: invoke
    /// `isValidSignature` through a raw low-level STATICCALL (as the token's
    /// SignatureChecker does) and require the magic value. A state write inside the
    /// view — or a registry read that isn't static — would make this revert. (VLT-16/27)
    function test_RegistryInsideStaticcall_RawStaticcallReturnsMagic() public view {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("dw1-staticcall");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);

        (bool ok, bytes memory ret) =
            address(vault).staticcall(abi.encodeCall(IERC1271.isValidSignature, (digest, _sig(v, r, s))));
        assertTrue(ok, "isValidSignature must succeed under a raw STATICCALL (view-only, static reads)");
        assertEq(abi.decode(ret, (bytes4)), MAGIC_VALUE, "nested static registry read returns the magic value");
    }

    /// Negative — non-PRODUCTION signer: after the machine is pinned, its registry
    /// status is flipped to SUSPENDED. The STATIC read inside `isValidSignature`
    /// sees the live status and returns INVALID, so settlement reverts. This proves
    /// the status is consulted at settle-time (inside the view), not just at pin-time.
    function test_RegistryInsideStaticcall_NonProductionSigner_Rejected() public {
        reg.setMachine(teeMachine, SUSPENDED, EXT_ID); // still the pinned signer, no longer PRODUCTION

        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("dw1-nonprod");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);

        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), INVALID, "non-PRODUCTION signer => invalid");

        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        facilitator.settlePayment(_payload(address(vault), vendor, VALUE, va, vb, nonce, v, r, s));
    }

    /// Negative — wrong-extension signer: the pinned machine is re-registered under a
    /// different extension. The STATIC `getExtensionId` read no longer equals the
    /// Vault's `extensionId`, so `isValidSignature` returns INVALID and settle reverts.
    function test_RegistryInsideStaticcall_WrongExtensionSigner_Rejected() public {
        reg.setMachine(teeMachine, PRODUCTION, OTHER_EXT); // PRODUCTION but foreign extension

        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("dw1-wrongext");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);

        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), INVALID, "wrong-extension signer => invalid");

        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        facilitator.settlePayment(_payload(address(vault), vendor, VALUE, va, vb, nonce, v, r, s));
    }

    /// Negative — non-pinned signer: the rogue key is a genuine PRODUCTION machine in
    /// THIS extension (so the status and extension reads both pass), but it is not the
    /// pinned `activeMachine`. Only the pin check (VLT-16 signer ≠ activeMachine)
    /// rejects it — isolating the pin from the registry gates.
    function test_RegistryInsideStaticcall_NonPinnedSigner_Rejected() public {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("dw1-nonpinned");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(ROGUE_PK, digest); // valid registry entry, wrong pin

        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), INVALID, "non-pinned signer => invalid");

        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        facilitator.settlePayment(_payload(address(vault), vendor, VALUE, va, vb, nonce, v, r, s));
    }

    // ==================================================================
    // DONE-WHEN 2 — the 8 PoC cases folded against the REAL Vault.
    // ==================================================================

    /// PoC Case 1 — the vault settles through the real facilitator path, exact amount.
    function test_Poc1_VaultSettlesViaFacilitator_MovesTokens() public {
        assertGt(address(vault).code.length, 0, "vault must be a contract (keyless)");
        uint256 vaultBefore = token.balanceOf(address(vault));
        uint256 vendorBefore = token.balanceOf(vendor);

        _settleFromVault(vendor, VALUE, keccak256("poc1"));

        assertEq(token.balanceOf(address(vault)), vaultBefore - VALUE, "vault debited");
        assertEq(token.balanceOf(vendor), vendorBefore + VALUE, "vendor credited");
    }

    /// PoC Case 2a [LOAD-BEARING bridge] — the vault accepts the TEE-convention signature.
    function test_Poc2a_VaultAcceptsTeeConventionSignature() public view {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("poc2a");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);
        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), MAGIC_VALUE, "must accept the pinned TEE sig");
    }

    /// PoC Case 2b — a non-pinned key is rejected and settlement reverts.
    function test_Poc2b_NonPinnedKeyRejected_SettleReverts() public {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("poc2b");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        // A key with no registry entry at all (status NONE).
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(0xDEAD, digest);

        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), INVALID, "must reject non-pinned");
        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        facilitator.settlePayment(_payload(address(vault), vendor, VALUE, va, vb, nonce, v, r, s));
    }

    /// PoC Case 3 — a normal EOA still settles (the SignatureChecker swap is additive).
    function test_Poc3_EoaSignerStillSettles_BackwardCompatible() public {
        address eoa = vm.addr(EOA_PK);
        token.mint(eoa, VALUE);

        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("poc3");
        bytes32 digest = _digest(eoa, vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _eoaSign(EOA_PK, digest); // standard EIP-712

        uint256 vendorBefore = token.balanceOf(vendor);
        facilitator.settlePayment(_payload(eoa, vendor, VALUE, va, vb, nonce, v, r, s));
        assertEq(token.balanceOf(vendor), vendorBefore + VALUE, "EOA path still works");
    }

    /// PoC Case 4a — tampering `to` after signing invalidates the authorization.
    function test_Poc4a_TamperedTo_SettleReverts() public {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("poc4a-to");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);

        address attacker = address(0xA77ACC);
        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        facilitator.settlePayment(_payload(address(vault), attacker, VALUE, va, vb, nonce, v, r, s));
    }

    /// PoC Case 4a — tampering `value` after signing invalidates the authorization.
    function test_Poc4a_TamperedValue_SettleReverts() public {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("poc4a-value");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);

        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        facilitator.settlePayment(_payload(address(vault), vendor, VALUE * 10, va, vb, nonce, v, r, s));
    }

    /// PoC Case 4b — a paused vault refuses to authorize (owner kill-switch, VLT-31).
    function test_Poc4b_PausedVault_IsValidSignatureInvalid_SettleReverts() public {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("poc4b");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);

        vault.pause();
        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), INVALID, "paused => invalid");
        vm.expectRevert(SettlementUSDT0.InvalidSignature.selector);
        facilitator.settlePayment(_payload(address(vault), vendor, VALUE, va, vb, nonce, v, r, s));

        // Pause is load-bearing: unpausing lets the SAME authorization settle.
        vault.unpause();
        uint256 vendorBefore = token.balanceOf(vendor);
        facilitator.settlePayment(_payload(address(vault), vendor, VALUE, va, vb, nonce, v, r, s));
        assertEq(token.balanceOf(vendor), vendorBefore + VALUE, "unpaused => settles");
    }

    /// PoC Case 5 — replay protection: a signed (from, nonce) is one-shot (VLT-20, token).
    function test_Poc5_ReplaySameFromNonce_Reverts() public {
        (uint256 va, uint256 vb) = _window();
        bytes32 nonce = keccak256("poc5");
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, nonce);
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);

        facilitator.settlePayment(_payload(address(vault), vendor, VALUE, va, vb, nonce, v, r, s));
        assertTrue(token.authorizationState(address(vault), nonce), "nonce consumed by the token");

        address otherPayee = address(0xDEAD);
        vm.expectRevert(SettlementUSDT0.AuthorizationAlreadyUsed.selector);
        facilitator.settlePayment(_payload(address(vault), otherPayee, VALUE, va, vb, nonce, v, r, s));
    }

    // ==================================================================
    // DONE-WHEN 3 — full owned-Vault suite
    // ==================================================================

    // --- Deposit (VLT-07/08) ---

    function test_Deposit_IncreasesBalanceByReceived() public {
        token.mint(address(this), 500_000);
        token.approve(address(vault), 500_000);
        uint256 before = vault.balance();
        vm.expectEmit(true, false, false, true, address(vault));
        emit Deposited(address(this), 500_000);
        vault.deposit(500_000);
        assertEq(vault.balance(), before + 500_000);
    }

    /// The SafeERC20 wrapper tolerates a USDT-style token that returns no value.
    function test_Deposit_ToleratesNoReturnToken() public {
        MockUSDT0 bare = new MockUSDT0(6);
        AgentVault v2 = new AgentVault(
            address(bare), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg))
        );
        reg.registerSender(EXT_ID, address(v2));
        v2.initialize(address(this));

        bare.mint(address(this), 500_000);
        bare.approve(address(v2), 500_000);
        v2.deposit(500_000);
        assertEq(v2.balance(), 500_000, "no-return transferFrom accepted; balance credited by received");
    }

    function test_Deposit_RejectsNativeValue() public {
        (bool ok,) = address(vault).call{ value: 1 ether }("");
        assertFalse(ok, "vault must reject bare native value (VLT-08)");
    }

    // --- policyEpoch / setPolicy (VLT-09/10/14) ---

    function test_SetPolicy_IncrementsEpochForwardsFeeAndRoutes() public {
        bytes memory blob = hex"deadbeef";
        assertEq(vault.policyEpoch(), 0);

        vm.expectEmit(false, false, false, true, address(vault));
        emit PolicySet(1);
        vault.setPolicy{ value: 1 gwei }(blob);

        assertEq(vault.policyEpoch(), 1, "epoch incremented");
        assertEq(reg.lastOpType(), bytes32("VAULT"));
        assertEq(reg.lastOpCommand(), bytes32("SET_POLICY"));
        assertEq(reg.lastMessage(), abi.encode(uint64(1), blob), "SET_POLICY message format 6.1");
        assertEq(reg.lastTeeIdsLength(), 1, "routed to exactly the pinned machine");
        assertEq(reg.lastTeeIdAt(0), teeMachine);
        assertEq(reg.lastValue(), 1 gwei, "instruction fee forwarded");
    }

    function test_SetPolicy_RevertNonOwner() public {
        vm.prank(stranger);
        vm.expectRevert();
        vault.setPolicy(hex"00");
    }

    function test_SetPolicy_RevertIfActiveMachineUnset() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        vm.expectRevert();
        v2.setPolicy(hex"00"); // VLT-14
    }

    // --- requestPayment (VLT-11/12/13/14) ---

    function test_RequestPayment_RoutesAndStampsEpoch() public {
        vault.setPolicy(hex"01"); // epoch -> 1
        bytes memory encReq = hex"cafe";

        vault.requestPayment(encReq);

        assertEq(reg.lastOpCommand(), bytes32("REQUEST_PAY"));
        assertEq(reg.lastMessage(), abi.encode(uint64(1), encReq), "REQUEST_PAY message format 6.1");
        assertEq(reg.lastTeeIdsLength(), 1);
        assertEq(reg.lastTeeIdAt(0), teeMachine);
    }

    function test_RequestPayment_RevertWhenPaused() public {
        vault.pause();
        vm.expectRevert();
        vault.requestPayment(hex"00"); // VLT-11
    }

    function test_RequestPayment_RevertIfActiveMachineUnset() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        vm.expectRevert();
        v2.requestPayment(hex"00"); // VLT-14
    }

    // --- Pause + VLT-31 (paused ⇒ isValidSignature invalid) ---

    function test_Pause_Unpause() public {
        vm.expectEmit(false, false, false, false, address(vault));
        emit Paused();
        vault.pause();
        assertTrue(vault.paused());

        vm.expectEmit(false, false, false, false, address(vault));
        emit Unpaused();
        vault.unpause();
        assertFalse(vault.paused());
    }

    function test_Pause_RevertNonOwner() public {
        vm.prank(stranger);
        vm.expectRevert();
        vault.pause();
    }

    /// VLT-31 as a focused unit: while paused the authorizer returns 0xffffffff for
    /// an otherwise-valid pinned-signer authorization.
    function test_Vlt31_PausedIsValidSignatureInvalid() public {
        (uint256 va, uint256 vb) = _window();
        bytes32 digest = _digest(address(vault), vendor, VALUE, va, vb, keccak256("vlt31"));
        (uint8 v, bytes32 r, bytes32 s) = _teeSign(TEE_PK, digest);
        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), MAGIC_VALUE, "valid while unpaused");
        vault.pause();
        assertEq(vault.isValidSignature(digest, _sig(v, r, s)), INVALID, "invalid while paused");
    }

    function test_Deposit_AcceptedWhilePaused() public {
        vault.pause();
        token.mint(address(this), 10_000);
        token.approve(address(vault), 10_000);
        uint256 before = vault.balance();
        vault.deposit(10_000); // VLT-31
        assertEq(vault.balance(), before + 10_000);
    }

    // --- Withdraw (VLT-32/33/34) ---

    function test_Withdraw_DebitsBeforeTransfer() public {
        uint256 before = vault.balance();
        vm.expectEmit(true, false, false, true, address(vault));
        emit Withdrawn(address(this), 400_000);
        vault.withdraw(400_000);
        assertEq(vault.balance(), before - 400_000);
        assertEq(token.balanceOf(address(this)), 400_000);
    }

    function test_Withdraw_RevertOverBalance() public {
        vm.expectRevert();
        vault.withdraw(FUNDING + 1); // VLT-33
    }

    function test_Withdraw_WorksWhilePaused() public {
        vault.pause();
        vault.withdraw(100_000); // VLT-31/34
        assertEq(token.balanceOf(address(this)), 100_000);
    }

    function test_Withdraw_RevertNonOwner() public {
        vm.prank(stranger);
        vm.expectRevert();
        vault.withdraw(1);
    }

    /// VLT-32 non-reentrant: a malicious token that re-enters `withdraw` on payout is
    /// blocked by the guard. The vault's owner is set to the token so the re-entrant
    /// call clears `onlyOwner` and actually reaches (and trips) the nonReentrant guard.
    function test_Withdraw_NonReentrant() public {
        MockReentrantToken rtoken = new MockReentrantToken();
        AgentVault rvault = new AgentVault(
            address(rtoken), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg))
        );
        rvault.initialize(address(rtoken)); // owner = the token

        rtoken.mint(address(this), FUNDING);
        rtoken.approve(address(rvault), FUNDING);
        rvault.deposit(FUNDING); // deposit is permissionless; transferFrom does not re-enter

        // On the outer withdraw's payout transfer, the token attempts a re-entrant withdraw.
        rtoken.arm(address(rvault), abi.encodeCall(AgentVault.withdraw, (VALUE)));

        vm.prank(address(rtoken));
        rvault.withdraw(VALUE); // outer withdraw succeeds

        assertTrue(rtoken.reentryBlocked(), "re-entrant withdraw must be blocked by the guard");
        assertEq(rtoken.balanceOf(address(rvault)), FUNDING - VALUE, "only the outer withdrawal moved");
        assertEq(rvault.balance(), FUNDING - VALUE, "recorded balance debited once");
    }

    // --- setActiveMachine — pin & rotation (VLT-36) ---

    function test_SetActiveMachine_RevertChangeWhileUnpaused() public {
        address m2 = vm.addr(0xBEEF);
        reg.setMachine(m2, PRODUCTION, EXT_ID);
        vm.expectRevert();
        vault.setActiveMachine(m2); // already set & not paused → revert
    }

    function test_SetActiveMachine_RotateWhilePaused() public {
        address m2 = vm.addr(0xBEEF);
        reg.setMachine(m2, PRODUCTION, EXT_ID);
        vault.pause();
        vm.expectEmit(true, true, false, false, address(vault));
        emit ActiveMachineSet(teeMachine, m2);
        vault.setActiveMachine(m2);
        assertEq(vault.activeMachine(), m2);
    }

    function test_SetActiveMachine_RevertNonProduction() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        address m = vm.addr(0xC0DE);
        reg.setMachine(m, INITIALIZED, EXT_ID);
        vm.expectRevert();
        v2.setActiveMachine(m); // VLT-36 status
    }

    function test_SetActiveMachine_RevertWrongExtension() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        address m = vm.addr(0xC0DE);
        reg.setMachine(m, PRODUCTION, OTHER_EXT);
        vm.expectRevert();
        v2.setActiveMachine(m); // VLT-36 extension
    }

    function test_SetActiveMachine_RevertNonOwner() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        reg.setMachine(teeMachine, PRODUCTION, EXT_ID);
        vm.prank(stranger);
        vm.expectRevert();
        v2.setActiveMachine(teeMachine); // VLT-04
    }

    function test_SetActiveMachine_FirstSetWhenUnset() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        reg.setMachine(teeMachine, PRODUCTION, EXT_ID);
        v2.setActiveMachine(teeMachine); // unset → allowed unpaused
        assertEq(v2.activeMachine(), teeMachine);
    }

    function test_SetActiveMachine_RevertBeforeExtensionIdSet() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        reg.setMachine(teeMachine, PRODUCTION, EXT_ID);
        vm.expectRevert("Vault: ext id unset");
        v2.setActiveMachine(teeMachine); // premature — ext id not yet bound
    }

    // --- Initialize (VLT-01/02) ---

    function test_Initialize_RevertNonDeployer() public {
        AgentVault v2 = new AgentVault(
            address(token), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg))
        );
        vm.prank(stranger);
        vm.expectRevert();
        v2.initialize(stranger);
    }

    function test_Initialize_SetsOwnerOnce() public {
        AgentVault v2 = new AgentVault(
            address(token), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg))
        );
        v2.initialize(stranger);
        assertEq(v2.owner(), stranger);
        vm.expectRevert();
        v2.initialize(address(this)); // VLT-02 once
    }

    // --- setExtensionId — O(1) explicit-id binding ---

    function test_SetExtensionId_BindsOnMatchingId() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        v2.setExtensionId(EXT_ID);
        assertEq(v2.extensionId(), EXT_ID, "binds the supplied id");
    }

    function test_SetExtensionId_RevertWrongId() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        reg.registerSender(OTHER_EXT, address(0xBEEF)); // a different sender
        vm.expectRevert("Vault: not ext sender");
        v2.setExtensionId(OTHER_EXT); // id whose sender != v2
    }

    function test_SetExtensionId_RevertUnregisteredId() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        vm.expectRevert("Vault: not ext sender");
        v2.setExtensionId(0x30000); // senderOf == address(0)
    }

    /// O(1): binding succeeds under a tight gas cap even when the id is far above
    /// FIRST_PUBLIC_EXTENSION_ID — a linear scan would exhaust this stipend.
    function test_SetExtensionId_IsConstantTime_NoScan() public {
        uint256 highId = 0x10000 + 1_000_000;
        AgentVault v2 = _freshVaultRegisteredAt(highId);
        assertGt(reg.nextPublicExtensionId(), highId, "registry populated far past the base");

        (bool ok,) = address(v2).call{ gas: 100_000 }(abi.encodeCall(AgentVault.setExtensionId, (highId)));
        assertTrue(ok, "O(1) binding must succeed under a 100k-gas stipend");
        assertEq(v2.extensionId(), highId);
    }

    function test_SetExtensionId_RevertIfAlreadySet() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        v2.setExtensionId(EXT_ID);
        vm.expectRevert("Vault: ext id set");
        v2.setExtensionId(EXT_ID);
    }

    // --- Constructor guards (§6 / §6.2) ---

    function test_Constructor_RevertZeroToken() public {
        vm.expectRevert();
        new AgentVault(address(0), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg)));
    }

    function test_Constructor_RevertTokenNoCode() public {
        vm.expectRevert();
        new AgentVault(address(0xDEAD), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg)));
    }

    function test_Constructor_RevertBadDecimals() public {
        MockUSDT0 bigDec = new MockUSDT0(18);
        vm.expectRevert();
        new AgentVault(address(bigDec), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg)));
    }

    function test_ImmutableConfig() public view {
        assertEq(vault.USDT0(), address(token));
        assertEq(vault.extensionId(), EXT_ID);
    }

    // --- VLT-21: no public caps; balance is the sole exposure bound ---

    /// There is no configurable per-payment or daily cap: two independent
    /// authorizations whose sum is within `balance` both settle — nothing but the
    /// recorded balance bounds outflow.
    function test_Vlt21_NoPublicCaps_OnlyBalanceBounds() public {
        uint256 vendorBefore = token.balanceOf(vendor);
        _settleFromVault(vendor, VALUE, keccak256("vlt21-a"));
        _settleFromVault(vendor, VALUE * 5, keccak256("vlt21-b")); // no per-payment cap rejects the larger one
        assertEq(token.balanceOf(vendor), vendorBefore + VALUE * 6, "both settled; only balance bounds outflow");
    }

    // ==================================================================
    // v4-E balance source — `balance()` is the LIVE token balance, not a
    // recorded accumulator. Proves the post-pivot divergence is closed:
    // settlement moves real tokens via the token and the view-only authorizer
    // never debits an accumulator, so a stored accumulator would go stale.
    // ==================================================================

    /// After a settlement, `balance()` must equal the Vault's live USDT0 token
    /// balance and must have fallen by exactly the settled value. The retired
    /// accumulator would have stayed at the pre-settle figure and failed this.
    function test_BalanceSource_TracksLiveTokenBalanceAfterSettle() public {
        uint256 pre = vault.balance();
        assertEq(pre, token.balanceOf(address(vault)), "balance() == live token balance pre-settle");

        _settleFromVault(vendor, VALUE, keccak256("v4e-divergence"));

        assertEq(vault.balance(), token.balanceOf(address(vault)), "balance() tracks live token balance after settle");
        assertEq(vault.balance(), pre - VALUE, "balance() fell by exactly the settled value");
        assertLt(vault.balance(), pre, "balance() strictly decreased (a stale accumulator would not have)");
    }

    /// The Owner can withdraw the entire LIVE balance after a settlement has moved
    /// tokens out — no accumulator drift over- or under-states what is withdrawable
    /// — and one wei beyond the live balance reverts.
    function test_BalanceSource_WithdrawFullLiveBalanceAfterSettle() public {
        _settleFromVault(vendor, VALUE, keccak256("v4e-withdraw"));
        uint256 live = token.balanceOf(address(vault));
        assertEq(vault.balance(), live, "balance() == live balance after settle");

        vm.expectRevert();
        vault.withdraw(live + 1); // exceeds the live balance (VLT-33)

        vault.withdraw(live); // the full live balance is withdrawable (VLT-32/34)
        assertEq(token.balanceOf(address(vault)), 0, "vault emptied to the owner");
        assertEq(vault.balance(), 0, "balance() reads zero live balance");
    }

    // ==================================================================
    // Internal helpers
    // ==================================================================

    function _freshInitializedVaultWithoutMachine() internal returns (AgentVault v2) {
        v2 = new AgentVault(
            address(token), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg))
        );
        reg.registerSender(EXT_ID, address(v2));
        v2.initialize(address(this));
        v2.setExtensionId(EXT_ID);
    }

    function _freshVaultRegisteredAt(uint256 extId) internal returns (AgentVault v2) {
        v2 = new AgentVault(
            address(token), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg))
        );
        reg.registerSender(extId, address(v2));
        v2.initialize(address(this));
    }
}
