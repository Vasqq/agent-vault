// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import { Test } from "forge-std/Test.sol";
import { AgentVault } from "../contracts/AgentVault.sol";
import { PaymentAuthorizationLib as P } from "../contracts/PaymentAuthorization.sol";
import { ITeeExtensionRegistry } from "../contracts/interfaces/ITeeExtensionRegistry.sol";
import { ITeeMachineRegistry } from "../contracts/interfaces/ITeeMachineRegistry.sol";
import { MockUSDT0 } from "./mocks/MockUSDT0.sol";
import { MockTeeRegistry } from "./mocks/MockTeeRegistry.sol";
import { MockReentrantToken } from "./mocks/MockReentrantToken.sol";

/// @title AgentVault settle-path suite
/// @notice Covers the full VLT settle path — happy path and every reject — plus
///         deposit, epoch, instruction routing, pause, withdraw, machine
///         pin/rotation, reentrancy, and constructor guards.
contract AgentVaultTest is Test {
    // Mirrors of the Vault events, for expectEmit.
    event Deposited(address indexed from, uint256 amount);
    event PolicySet(uint64 policyEpoch);
    event PaymentRequested(bytes32 instructionId);
    event Settled(
        address indexed to,
        uint256 value,
        uint256 fee,
        bytes32 nonce,
        uint64 policyEpoch,
        bytes32 resourceHash,
        bytes32 requestId
    );
    event Withdrawn(address indexed to, uint256 amount);
    event Paused();
    event Unpaused();
    event ActiveMachineSet(address indexed oldTee, address indexed newTee);

    uint8 internal constant PRODUCTION = 2;
    uint8 internal constant SUSPENDED = 3;
    uint256 internal constant EXT_ID = 0x10000;
    uint16 internal constant FEE_BPS = 250; // 2.5%
    uint256 internal constant INITIAL = 1_000_000; // 1.0 USDT0 @ 6 decimals
    uint256 internal constant VALUE = 120_000; // 0.12 USDT0
    uint256 internal constant FEE = 3_000; // floor(120000 * 250 / 10000)
    uint256 internal constant TOTAL = 123_000;

    MockTeeRegistry internal reg;
    MockUSDT0 internal token;
    AgentVault internal vault;

    uint256 internal machinePk = 0xA11CE;
    address internal machine;
    address internal feeRecipient = address(0xFEE);
    address internal vendor = address(0x2222);
    address internal stranger = address(0xBAD);

    function setUp() public {
        machine = vm.addr(machinePk);
        reg = new MockTeeRegistry();
        token = new MockUSDT0(6);

        vault = new AgentVault(
            address(token),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );

        reg.registerSender(EXT_ID, address(vault));
        vault.initialize(address(this));
        vault.setExtensionId(EXT_ID);

        reg.setMachine(machine, PRODUCTION, EXT_ID);
        vault.setActiveMachine(machine);

        token.mint(address(this), INITIAL);
        token.approve(address(vault), INITIAL);
        vault.deposit(INITIAL);
    }

    // --- helpers ---

    function baseAuth() internal view returns (P.PaymentAuthorization memory a) {
        a.profile = P.PROFILE;
        a.vault = address(vault);
        a.chainId = block.chainid;
        a.to = vendor;
        a.value = VALUE;
        a.resourceHash = keccak256("https://weather.example.com/v1/current?city=NYC");
        a.requestId = keccak256("request-1");
        a.validAfter = 0;
        a.validBefore = block.timestamp + 300;
        a.nonce = keccak256("nonce-1");
        a.policyEpoch = vault.policyEpoch();
    }

    function signAuth(uint256 pk, P.PaymentAuthorization memory a)
        internal
        pure
        returns (bytes memory)
    {
        bytes32 dig = P.digest(a);
        (uint8 v, bytes32 r, bytes32 s) = vm.sign(pk, dig);
        return abi.encodePacked(r, s, uint8(v - 27)); // §3 vRaw ∈ {0,1}
    }

    // ==================================================================
    // Settle — happy path
    // ==================================================================

    function test_Settle_HappyPath() public {
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);

        uint256 balBefore = vault.balance();

        vm.expectEmit(true, false, false, true, address(vault));
        emit Settled(vendor, VALUE, FEE, a.nonce, a.policyEpoch, a.resourceHash, a.requestId);

        vault.settle(a, sig);

        assertEq(token.balanceOf(vendor), VALUE, "vendor paid value");
        assertEq(token.balanceOf(feeRecipient), FEE, "fee recipient paid fee");
        assertEq(vault.balance(), balBefore - TOTAL, "balance debited by total");
        assertTrue(vault.consumedNonce(a.nonce), "nonce consumed");
    }

    function test_Settle_PermissionlessCaller() public {
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        vm.prank(stranger); // any address may submit
        vault.settle(a, sig);
        assertEq(token.balanceOf(vendor), VALUE);
    }

    // ==================================================================
    // Settle — rejects
    // ==================================================================

    function test_Settle_RevertReplayedNonce() public {
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        vault.settle(a, sig);

        vm.expectRevert();
        vault.settle(a, sig); // VLT-20 consumed nonce
    }

    function test_Settle_RevertStaleEpoch() public {
        P.PaymentAuthorization memory a = baseAuth();
        a.policyEpoch = vault.policyEpoch() + 1; // VLT-18 mismatch
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig);
    }

    function test_Settle_RevertWrongSigner() public {
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(0xB0B, a); // not the active machine
        vm.expectRevert();
        vault.settle(a, sig); // VLT-16 signer != activeMachine
    }

    function test_Settle_RevertNonProductionMachine() public {
        reg.setMachine(machine, SUSPENDED, EXT_ID); // status no longer PRODUCTION
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-16 status check
    }

    function test_Settle_RevertWrongExtensionMachine() public {
        reg.setMachine(machine, PRODUCTION, 0x20000); // wrong extension
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-16 extension check
    }

    function test_Settle_RevertProfileMismatch() public {
        P.PaymentAuthorization memory a = baseAuth();
        a.profile = keccak256("wrong-profile");
        bytes memory sig = signAuth(machinePk, a); // machine signs the bad profile
        vm.expectRevert();
        vault.settle(a, sig); // VLT-17 profile
    }

    function test_Settle_RevertVaultMismatch() public {
        P.PaymentAuthorization memory a = baseAuth();
        a.vault = address(0xDEAD);
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-17 vault
    }

    function test_Settle_RevertChainMismatch() public {
        P.PaymentAuthorization memory a = baseAuth();
        a.chainId = block.chainid + 1;
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-17 chainId
    }

    function test_Settle_RevertBeforeValidAfter() public {
        vm.warp(1000);
        P.PaymentAuthorization memory a = baseAuth();
        a.validAfter = block.timestamp + 100; // not yet valid
        a.validBefore = block.timestamp + 500;
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-19
    }

    function test_Settle_RevertAtOrAfterValidBefore() public {
        vm.warp(1000);
        P.PaymentAuthorization memory a = baseAuth();
        a.validAfter = 0;
        a.validBefore = block.timestamp; // >= validBefore → expired
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-19
    }

    function test_Settle_RevertOverBalance() public {
        P.PaymentAuthorization memory a = baseAuth();
        a.value = INITIAL; // totalDebit = INITIAL + fee > balance
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-25
    }

    function test_Settle_RevertWhenPaused() public {
        vault.pause();
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig); // VLT-31
    }

    /// Exact-settlement: a signed authorization cannot be redirected. Tampering
    /// any signed field while keeping the original signature changes the
    /// recovered signer, so VLT-16 rejects it.
    function test_Settle_RevertRedirectedRecipient() public {
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        a.to = stranger; // redirect after signing
        vm.expectRevert();
        vault.settle(a, sig);
    }

    function test_Settle_RevertTamperedValue() public {
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        a.value = VALUE + 1; // inflate after signing
        vm.expectRevert();
        vault.settle(a, sig);
    }

    function test_Settle_RevertFailedTransfer() public {
        token.setTransferMode(1); // transfers revert (VLT-28)
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig);
    }

    function test_Settle_RevertTransferReturnsFalse() public {
        token.setTransferMode(2); // transfers return false (VLT-28)
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        vm.expectRevert();
        vault.settle(a, sig);
    }

    /// secp256k1 group order.
    uint256 internal constant SECP256K1_N =
        0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141;

    /// @notice ECDSA malleability: every valid signature (r,s,vRaw) has a second
    ///         valid form (r, n−s, vRaw^1) that recovers the SAME signer. A
    ///         custody contract MUST reject the non-canonical high-s twin so the
    ///         signed digest maps to exactly one accepted signature. `ecrecover`
    ///         itself accepts high-s, so the guard must live in `recoverSigner`.
    function test_Settle_RejectsMalleatedHighSSignature() public {
        P.PaymentAuthorization memory a = baseAuth();
        bytes32 dig = P.digest(a);
        (uint8 v, bytes32 r, bytes32 s) = vm.sign(machinePk, dig); // canonical low-s

        // Malleate into the high-s twin: s' = n − s, v flips 27<->28.
        bytes32 sHigh = bytes32(SECP256K1_N - uint256(s));
        uint8 vRawFlipped = (v == 27) ? 1 : 0;
        bytes memory malleated = abi.encodePacked(r, sHigh, vRawFlipped);

        // The twin recovers the same signer, so without a low-s guard settle
        // would accept it — a distinct 65-byte blob authorizing the same payout.
        vm.expectRevert("PA: high-s");
        vault.settle(a, malleated);
    }

    // ==================================================================
    // Settle — CEI is atomic: a reverted transfer leaves no state change
    // ==================================================================

    function test_Settle_FailedTransferConsumesNoNonce() public {
        token.setTransferMode(1);
        P.PaymentAuthorization memory a = baseAuth();
        bytes memory sig = signAuth(machinePk, a);
        try vault.settle(a, sig) {
            assertTrue(false, "expected settle to revert");
        } catch {
            // revert unwinds the effects
        }
        assertFalse(vault.consumedNonce(a.nonce), "nonce not consumed after revert");
        assertEq(vault.balance(), INITIAL, "balance unchanged after revert");
    }

    // ==================================================================
    // Reentrancy
    // ==================================================================

    function test_Settle_NonReentrant() public {
        // Fresh vault backed by a token that re-enters settle on payout.
        MockReentrantToken rtoken = new MockReentrantToken();
        AgentVault rvault = new AgentVault(
            address(rtoken),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
        reg.registerSender(EXT_ID, address(rvault));
        rvault.initialize(address(this));
        rvault.setExtensionId(EXT_ID);
        reg.setMachine(machine, PRODUCTION, EXT_ID);
        rvault.setActiveMachine(machine);

        rtoken.mint(address(this), INITIAL);
        rtoken.approve(address(rvault), INITIAL);
        rvault.deposit(INITIAL);

        // Outer authorization.
        P.PaymentAuthorization memory a1;
        a1.profile = P.PROFILE;
        a1.vault = address(rvault);
        a1.chainId = block.chainid;
        a1.to = vendor;
        a1.value = VALUE;
        a1.resourceHash = keccak256("r");
        a1.requestId = keccak256("req-1");
        a1.validAfter = 0;
        a1.validBefore = block.timestamp + 300;
        a1.nonce = keccak256("outer");
        a1.policyEpoch = rvault.policyEpoch();
        bytes memory sig1 = signAuth(machinePk, a1);

        // Independently valid re-entrant authorization (fresh nonce): without a
        // guard it would settle a second time. Built as a genuine copy — a plain
        // `= a1` would alias the same memory struct and mutate a1.
        P.PaymentAuthorization memory a2 = P.PaymentAuthorization({
            profile: a1.profile,
            vault: a1.vault,
            chainId: a1.chainId,
            to: a1.to,
            value: a1.value,
            resourceHash: a1.resourceHash,
            requestId: a1.requestId,
            validAfter: a1.validAfter,
            validBefore: a1.validBefore,
            nonce: keccak256("reenter"),
            policyEpoch: a1.policyEpoch
        });
        bytes memory sig2 = signAuth(machinePk, a2);

        rtoken.arm(address(rvault), abi.encodeCall(AgentVault.settle, (a2, sig2)));

        rvault.settle(a1, sig1); // outer succeeds

        assertTrue(rtoken.reentryBlocked(), "reentrant settle must be blocked by the guard");
        assertEq(rtoken.balanceOf(vendor), VALUE, "only the outer payment settled");
        assertFalse(rvault.consumedNonce(a2.nonce), "reentrant nonce never consumed");
    }

    // ==================================================================
    // Deposit
    // ==================================================================

    function test_Deposit_IncreasesBalanceByReceived() public {
        token.mint(address(this), 500_000);
        token.approve(address(vault), 500_000);
        uint256 before = vault.balance();
        vm.expectEmit(true, false, false, true, address(vault));
        emit Deposited(address(this), 500_000);
        vault.deposit(500_000);
        assertEq(vault.balance(), before + 500_000);
    }

    function test_Deposit_RejectsNativeValue() public {
        (bool ok, ) = address(vault).call{value: 1 ether}("");
        assertFalse(ok, "vault must reject bare native value (VLT-08)");
    }

    // ==================================================================
    // policyEpoch / setPolicy (VLT-09/10/14)
    // ==================================================================

    function test_SetPolicy_IncrementsEpochForwardsFeeAndRoutes() public {
        bytes memory blob = hex"deadbeef";
        assertEq(vault.policyEpoch(), 0);

        vm.expectEmit(false, false, false, true, address(vault));
        emit PolicySet(1);
        vault.setPolicy{value: 1 gwei}(blob);

        assertEq(vault.policyEpoch(), 1, "epoch incremented");
        assertEq(reg.lastOpType(), bytes32("VAULT"));
        assertEq(reg.lastOpCommand(), bytes32("SET_POLICY"));
        assertEq(reg.lastMessage(), abi.encode(uint64(1), blob), "SET_POLICY message format 6.1");
        assertEq(reg.lastTeeIdsLength(), 1, "routed to exactly the pinned machine");
        assertEq(reg.lastTeeIdAt(0), machine);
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

    // ==================================================================
    // requestPayment (VLT-11/12/13/14)
    // ==================================================================

    function test_RequestPayment_RoutesAndStampsEpoch() public {
        vault.setPolicy(hex"01"); // epoch -> 1
        bytes memory encReq = hex"cafe";

        vault.requestPayment(encReq);

        assertEq(reg.lastOpCommand(), bytes32("REQUEST_PAY"));
        assertEq(reg.lastMessage(), abi.encode(uint64(1), encReq), "REQUEST_PAY message format 6.1");
        assertEq(reg.lastTeeIdsLength(), 1);
        assertEq(reg.lastTeeIdAt(0), machine);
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

    // ==================================================================
    // Pause / withdraw (VLT-31/32/33/34)
    // ==================================================================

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
        vault.withdraw(INITIAL + 1); // VLT-33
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

    function test_Deposit_AcceptedWhilePaused() public {
        vault.pause();
        token.mint(address(this), 10_000);
        token.approve(address(vault), 10_000);
        vault.deposit(10_000); // VLT-31
        assertEq(vault.balance(), INITIAL + 10_000);
    }

    // ==================================================================
    // setActiveMachine — pin & rotation (VLT-36)
    // ==================================================================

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
        emit ActiveMachineSet(machine, m2);
        vault.setActiveMachine(m2);
        assertEq(vault.activeMachine(), m2);
    }

    function test_SetActiveMachine_RevertNonProduction() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        address m = vm.addr(0xC0DE);
        reg.setMachine(m, INITIALIZED(), EXT_ID);
        vm.expectRevert();
        v2.setActiveMachine(m); // VLT-36 status
    }

    function test_SetActiveMachine_RevertWrongExtension() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        address m = vm.addr(0xC0DE);
        reg.setMachine(m, PRODUCTION, 0x20000);
        vm.expectRevert();
        v2.setActiveMachine(m); // VLT-36 extension
    }

    function test_SetActiveMachine_RevertNonOwner() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        reg.setMachine(machine, PRODUCTION, EXT_ID);
        vm.prank(stranger);
        vm.expectRevert();
        v2.setActiveMachine(machine); // VLT-04
    }

    function test_SetActiveMachine_FirstSetWhenUnset() public {
        AgentVault v2 = _freshInitializedVaultWithoutMachine();
        reg.setMachine(machine, PRODUCTION, EXT_ID);
        v2.setActiveMachine(machine); // unset → allowed unpaused
        assertEq(v2.activeMachine(), machine);
    }

    // ==================================================================
    // Initialize (VLT-01/02)
    // ==================================================================

    /// A non-deployer cannot front-run initialization to seize ownership.
    function test_Initialize_RevertNonDeployer() public {
        AgentVault v2 = new AgentVault(
            address(token),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
        vm.prank(stranger);
        vm.expectRevert();
        v2.initialize(stranger);
    }

    function test_Initialize_SetsOwnerOnce() public {
        AgentVault v2 = new AgentVault(
            address(token),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
        v2.initialize(stranger);
        assertEq(v2.owner(), stranger);
        vm.expectRevert();
        v2.initialize(address(this)); // VLT-02 once
    }

    // ==================================================================
    // Constructor guards (§6 / §6.2)
    // ==================================================================

    function test_Constructor_RevertZeroToken() public {
        vm.expectRevert();
        new AgentVault(
            address(0),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
    }

    function test_Constructor_RevertTokenNoCode() public {
        vm.expectRevert();
        new AgentVault(
            address(0xDEAD),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
    }

    function test_Constructor_RevertBadDecimals() public {
        MockUSDT0 bigDec = new MockUSDT0(18);
        vm.expectRevert();
        new AgentVault(
            address(bigDec),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
    }

    function test_ImmutableConfig() public view {
        assertEq(vault.USDT0(), address(token));
        assertEq(vault.feeBps(), FEE_BPS);
        assertEq(vault.feeRecipient(), feeRecipient);
        assertEq(vault.extensionId(), EXT_ID);
    }

    // --- internal helpers ---

    function INITIALIZED() internal pure returns (uint8) {
        return 1;
    }

    function _freshInitializedVaultWithoutMachine() internal returns (AgentVault v2) {
        v2 = new AgentVault(
            address(token),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
        reg.registerSender(EXT_ID, address(v2));
        v2.initialize(address(this));
        v2.setExtensionId(EXT_ID);
    }

    // ==================================================================
    // setExtensionId — O(1) explicit-id binding (closes the scan gas-DoS and
    // the lowest-matching-id foreign-extension binding)
    // ==================================================================

    /// A fresh, initialized vault registered as `EXT_ID`'s sender but not yet
    /// bound. `reg` records the vault at EXT_ID in setUp already, but a distinct
    /// vault needs its own registration.
    function _freshVaultRegisteredAt(uint256 extId) internal returns (AgentVault v2) {
        v2 = new AgentVault(
            address(token),
            FEE_BPS,
            feeRecipient,
            ITeeExtensionRegistry(address(reg)),
            ITeeMachineRegistry(address(reg))
        );
        reg.registerSender(extId, address(v2));
        v2.initialize(address(this));
    }

    /// (a) Binds only when the registry records this vault as expectedId's sender.
    function test_SetExtensionId_BindsOnMatchingId() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        v2.setExtensionId(EXT_ID);
        assertEq(v2.extensionId(), EXT_ID, "binds the supplied id");
    }

    /// (a) Reverts when the supplied id's sender is not this vault (mismatched id
    ///     — e.g. a foreign/attacker extension, or simply the wrong id).
    function test_SetExtensionId_RevertWrongId() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        reg.registerSender(0x20000, address(0xBEEF)); // a different sender
        vm.expectRevert("Vault: not ext sender");
        v2.setExtensionId(0x20000); // id whose sender != v2
    }

    /// (a) Reverts on an id the registry has no sender for at all.
    function test_SetExtensionId_RevertUnregisteredId() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        vm.expectRevert("Vault: not ext sender");
        v2.setExtensionId(0x30000); // senderOf == address(0)
    }

    /// (b) O(1): binding succeeds under a tight gas cap even when the id is far
    ///     above FIRST_PUBLIC_EXTENSION_ID and nextPublicExtensionId is huge.
    ///     The old scan would iterate ~1e6 times and exhaust this stipend.
    function test_SetExtensionId_IsConstantTime_NoScan() public {
        uint256 highId = 0x10000 + 1_000_000;
        AgentVault v2 = _freshVaultRegisteredAt(highId); // bumps nextPublicExtensionId past highId
        assertGt(reg.nextPublicExtensionId(), highId, "registry populated far past the base");

        // A single staticcall + SSTORE fits comfortably; an O(n) scan cannot.
        bool ok = _callSetExtensionId(v2, highId, 100_000);
        assertTrue(ok, "O(1) binding must succeed under a 100k-gas stipend");
        assertEq(v2.extensionId(), highId);
    }

    function _callSetExtensionId(AgentVault v2, uint256 id, uint256 gasCap) internal returns (bool ok) {
        (ok, ) = address(v2).call{gas: gasCap}(abi.encodeCall(AgentVault.setExtensionId, (id)));
    }

    /// Set-once still holds under the new signature.
    function test_SetExtensionId_RevertIfAlreadySet() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        v2.setExtensionId(EXT_ID);
        vm.expectRevert("Vault: ext id set");
        v2.setExtensionId(EXT_ID);
    }

    /// (c) Ordering guard: setActiveMachine before setExtensionId still reverts
    ///     (extension id unset), independent of the new signature.
    function test_SetActiveMachine_RevertBeforeExtensionIdSet() public {
        AgentVault v2 = _freshVaultRegisteredAt(EXT_ID);
        reg.setMachine(machine, PRODUCTION, EXT_ID);
        vm.expectRevert("Vault: ext id unset");
        v2.setActiveMachine(machine); // premature — ext id not yet bound
    }
}
