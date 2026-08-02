// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

// TODO: Replace local interfaces with imports from flare-smart-contracts-v2 once published.
import { ITeeExtensionRegistry } from "./interfaces/ITeeExtensionRegistry.sol";
import { ITeeMachineRegistry } from "./interfaces/ITeeMachineRegistry.sol";
import { IERC1271 } from "@openzeppelin/contracts/interfaces/IERC1271.sol";
import { ECDSA } from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import { MessageHashUtils } from "@openzeppelin/contracts/utils/cryptography/MessageHashUtils.sol";

/// @dev Minimal USDT0 surface. `transfer`/`transferFrom` are declared to return
///      a bool for `abi.encodeCall` type-checking, but the Vault uses a
///      SafeERC20-style wrapper that also tolerates tokens (like USDT/USDT0)
///      that return no value.
interface IERC20 {
    function transfer(address to, uint256 value) external returns (bool);
    function transferFrom(address from, address to, uint256 value) external returns (bool);
    function balanceOf(address account) external view returns (uint256);
    function decimals() external view returns (uint8);
}

/// @title AgentVault
/// @author AgentVault
/// @notice Singleton USDT0 custody vault, sole `InstructionSender` for its FCC
///         extension, and — post-pivot (§O) — the keyless EIP-1271 payer that
///         authorizes standard x402 / EIP-3009 settlements on its own behalf.
///
/// @dev Security posture (see docs/REQUIREMENTS.md VLT-01…36):
///      - Non-upgradeable; no delegatecall / admin key / self-destruct (VLT-05).
///      - The Vault holds NO signing key. Settlement is authorized by the pinned
///        `activeMachine` (a registered Flare TEE) via the EIP-1271 view
///        `isValidSignature` (VLT-15/16/27/31); the settlement token performs the
///        transfer, consumes the nonce, and enforces the validity window (§DEP:
///        VLT-19/20/25/26/28). The Vault's authorizer is view-only and makes no
///        state change (VLT-27), so it has no reentrancy surface.
///      - `balance()` is the live USDT0 token balance (no recorded accumulator);
///        `withdraw` bounds on it and is `nonReentrant`, and the SafeERC20 token
///        transfer is the atomic debit (VLT-32) — nothing can drift from true
///        holdings.
///      - Safe ERC-20 wrapper tolerates non-bool-returning USDT0 and reverts on
///        a `false` return or a failed call.
///      - Owner-gated authority (VLT-04). Assets leave only via the settlement
///        token's `transferWithAuthorization` (EIP-1271-authorized) and Owner
///        `withdraw` (VLT-06); the Vault accepts no bare native value (VLT-08).
contract AgentVault is IERC1271 {
    // ------------------------------------------------------------------
    // Constants
    // ------------------------------------------------------------------

    /// @notice EIP-1271 magic value for a valid signature:
    ///         bytes4(keccak256("isValidSignature(bytes32,bytes)")).
    bytes4 private constant MAGIC_VALUE = 0x1626ba7e;
    /// @notice EIP-1271 sentinel for an invalid signature.
    bytes4 private constant INVALID = 0xffffffff;

    /// @notice Op-type for AgentVault policy-gated instructions (§6.1).
    bytes32 private constant OP_TYPE_VAULT = bytes32("VAULT");
    /// @notice Op-command for the SET_POLICY instruction (§6.1).
    bytes32 private constant OP_COMMAND_SET_POLICY = bytes32("SET_POLICY");
    /// @notice Op-command for the REQUEST_PAY instruction (§6.1).
    bytes32 private constant OP_COMMAND_REQUEST_PAY = bytes32("REQUEST_PAY");

    /// @notice Registry `TeeStatus.PRODUCTION` on the Coston2 new diamond
    ///         { NONE, INITIALIZED, PRODUCTION, SUSPENDED, PAUSED, BANNED }.
    uint8 private constant STATUS_PRODUCTION = 2;

    /// @notice First public extension id (registry reserves ids below this).
    uint256 private constant FIRST_PUBLIC_EXTENSION_ID = 0x10000;

    // ------------------------------------------------------------------
    // Immutable configuration (VLT-03, §6)
    // ------------------------------------------------------------------

    /// @notice The sole Settlement Asset (Coston2 USDT0). Immutable (VLT-03).
    address public immutable USDT0;
    /// @notice TEE extension registry (Flare TEE manager diamond).
    ITeeExtensionRegistry public immutable TEE_EXTENSION_REGISTRY;
    /// @notice TEE machine registry (Flare TEE manager diamond).
    ITeeMachineRegistry public immutable TEE_MACHINE_REGISTRY;

    // ------------------------------------------------------------------
    // State (authoritative, on-chain — §5)
    // ------------------------------------------------------------------

    /// @notice The single Owner (VLT-01), set once at initialization (VLT-02).
    address public owner;
    /// @notice Monotonic policy epoch, stamped into every REQUEST_PAY (VLT-09/13).
    uint64 public policyEpoch;
    /// @notice Pause flag (VLT-11/31).
    bool public paused;
    /// @notice The pinned active TEE machine (VLT-36).
    address public activeMachine;

    /// @dev The deployer, recorded at construction, is the only address
    ///      permitted to initialize — this closes the front-running window
    ///      between deployment and the Owner's `initialize` call.
    address private immutable _deployer;
    bool private _initialized;
    uint256 private _extensionId;
    uint256 private _reentry = 1;

    // ------------------------------------------------------------------
    // Events (§6)
    // ------------------------------------------------------------------

    event Deposited(address indexed from, uint256 amount);
    event PolicySet(uint64 policyEpoch);
    event PaymentRequested(bytes32 instructionId);
    event Withdrawn(address indexed to, uint256 amount);
    event Paused();
    event Unpaused();
    event ActiveMachineSet(address indexed oldTee, address indexed newTee);

    // ------------------------------------------------------------------
    // Modifiers
    // ------------------------------------------------------------------

    modifier onlyOwner() {
        require(msg.sender == owner, "Vault: not owner");
        _;
    }

    /// @dev Minimal non-reentrancy guard for the fund-moving path (`withdraw`).
    modifier nonReentrant() {
        require(_reentry == 1, "Vault: reentrant");
        _reentry = 2;
        _;
        _reentry = 1;
    }

    // ------------------------------------------------------------------
    // Construction & initialization
    // ------------------------------------------------------------------

    /// @param _usdt0 Immutable USDT0 token address (§6). Must have code and a
    ///        decimal count representable by the §6.2 profile (≤ 8).
    /// @param _extReg TEE extension registry.
    /// @param _machineReg TEE machine registry.
    constructor(
        address _usdt0,
        ITeeExtensionRegistry _extReg,
        ITeeMachineRegistry _machineReg
    ) {
        require(_usdt0 != address(0), "Vault: zero token");
        require(_usdt0.code.length > 0, "Vault: token has no code");
        require(address(_extReg) != address(0) && address(_extReg).code.length > 0, "Vault: bad ext registry");
        require(
            address(_machineReg) != address(0) && address(_machineReg).code.length > 0,
            "Vault: bad machine registry"
        );
        require(IERC20(_usdt0).decimals() <= 8, "Vault: unsupported decimals"); // §6.2

        USDT0 = _usdt0;
        TEE_EXTENSION_REGISTRY = _extReg;
        TEE_MACHINE_REGISTRY = _machineReg;
        _deployer = msg.sender;
    }

    /// @notice Records the single Owner. Callable exactly once (VLT-01/02) and
    ///         only by the deployer (closes the initialization front-run).
    function initialize(address _owner) external {
        require(msg.sender == _deployer, "Vault: not deployer");
        require(!_initialized, "Vault: already initialized");
        require(_owner != address(0), "Vault: zero owner");
        _initialized = true;
        owner = _owner;
    }

    /// @notice Caches this contract's extension id (set-once), verifying in O(1)
    ///         that the registry records this Vault as `expectedId`'s
    ///         InstructionsSender. The deployer supplies the id it registered.
    /// @dev Taking the id explicitly (rather than scanning `0x10000..
    ///      nextPublicExtensionId`) closes both the unbounded-scan gas-DoS and
    ///      the lowest-matching-id binding of a foreign extension: a single
    ///      staticcall pins the id to the one whose sender is this Vault.
    function setExtensionId(uint256 expectedId) external {
        require(_extensionId == 0, "Vault: ext id set");
        require(expectedId >= FIRST_PUBLIC_EXTENSION_ID, "Vault: reserved ext id");
        require(
            TEE_EXTENSION_REGISTRY.getTeeExtensionInstructionsSender(expectedId) == address(this),
            "Vault: not ext sender"
        );
        _extensionId = expectedId;
    }

    /// @notice The cached extension id (0 until `setExtensionId`).
    function extensionId() external view returns (uint256) {
        return _extensionId;
    }

    // ------------------------------------------------------------------
    // Deposit (VLT-07/08)
    // ------------------------------------------------------------------

    /// @notice The Vault's live USDT0 token balance — the single source of truth for
    ///         its monetary exposure (VLT-21). Post-pivot there is no recorded
    ///         accumulator: settlement moves real USDT0 through the token and the
    ///         view-only `isValidSignature` (VLT-27) never writes balance state, so
    ///         the live token balance is the only honest figure.
    function balance() public view returns (uint256) {
        return IERC20(USDT0).balanceOf(address(this));
    }

    /// @notice Deposits USDT0 into the Vault so `balance()` reflects the amount
    ///         received (VLT-07). Not payable — bare native value reverts (VLT-08).
    function deposit(uint256 amount) external {
        require(amount > 0, "Vault: zero deposit");
        uint256 pre = IERC20(USDT0).balanceOf(address(this));
        _safeTransferFrom(msg.sender, address(this), amount);
        uint256 received = IERC20(USDT0).balanceOf(address(this)) - pre;
        emit Deposited(msg.sender, received);
    }

    // ------------------------------------------------------------------
    // Machine pin & rotation (VLT-36)
    // ------------------------------------------------------------------

    /// @notice Pins the active TEE machine. Requires PRODUCTION status and this
    ///         Vault's extension. Sets it if unset; otherwise rotation is only
    ///         permitted while paused. Changing a set machine while unpaused
    ///         reverts. Owner-only (VLT-04/36).
    function setActiveMachine(address teeId) external onlyOwner {
        require(_extensionId != 0, "Vault: ext id unset");
        require(teeId != address(0), "Vault: zero machine");
        require(TEE_MACHINE_REGISTRY.getTeeMachineStatus(teeId) == STATUS_PRODUCTION, "Vault: machine not production");
        require(TEE_MACHINE_REGISTRY.getExtensionId(teeId) == _extensionId, "Vault: machine wrong extension");

        address old = activeMachine;
        if (old != address(0)) {
            require(paused, "Vault: rotate only while paused");
        }
        activeMachine = teeId;
        emit ActiveMachineSet(old, teeId);
    }

    // ------------------------------------------------------------------
    // Policy & payment request (VLT-09/10/11/12/13/14)
    // ------------------------------------------------------------------

    /// @notice Increments `policyEpoch`, forwards the instruction fee, sends a
    ///         SET_POLICY instruction to the pinned machine, and emits PolicySet.
    ///         Owner-only (VLT-04/09/10/14).
    function setPolicy(bytes calldata blob) external payable onlyOwner {
        require(activeMachine != address(0), "Vault: no active machine"); // VLT-14
        policyEpoch += 1;
        bytes memory message = abi.encode(policyEpoch, blob); // §6.1 SET_POLICY
        _sendInstruction(OP_COMMAND_SET_POLICY, message);
        emit PolicySet(policyEpoch);
    }

    /// @notice Forwards an opaque encrypted request to the pinned machine,
    ///         stamping the current `policyEpoch` (VLT-12/13). Permissionless but
    ///         reverts while paused (VLT-11) or if no machine is pinned (VLT-14).
    function requestPayment(bytes calldata encReq) external payable returns (bytes32 instructionId) {
        require(!paused, "Vault: paused"); // VLT-11
        require(activeMachine != address(0), "Vault: no active machine"); // VLT-14
        bytes memory message = abi.encode(policyEpoch, encReq); // §6.1 REQUEST_PAY, current epoch
        instructionId = _sendInstruction(OP_COMMAND_REQUEST_PAY, message);
        emit PaymentRequested(instructionId);
    }

    // ------------------------------------------------------------------
    // EIP-1271 authorizer (VLT-15/16/27/31) — the settlement surface
    // ------------------------------------------------------------------

    /// @notice EIP-1271 authorizer the settlement token calls (through OZ
    ///         `SignatureChecker` via `STATICCALL`) to decide whether this Vault
    ///         authorizes a payment (§3, VLT-15/16/27/31).
    /// @param hash      The settlement token's EIP-712 digest (raw, un-prefixed);
    ///                  the token binds the exact `from`=Vault / `to` / `value`
    ///                  into it (VLT-17, token-enforced).
    /// @param signature The pinned machine's 65-byte `r‖s‖v` signature.
    /// @return `0x1626ba7e` iff the Vault is not paused AND the signer recovered
    ///         under the TEE `/sign` (EIP-191) convention is the pinned
    ///         `activeMachine`, registry-attested `PRODUCTION`, and a member of
    ///         this Vault's extension; otherwise `0xffffffff`.
    /// @dev View-only authorizer (VLT-27): reads only `paused`, `activeMachine`,
    ///      `_extensionId`, and two `view` registry lookups — no state change, no
    ///      state-changing/reentrant call. The registry reads are `view`, so they
    ///      succeed under the token's `SignatureChecker` `STATICCALL`. `tryRecover`
    ///      (not `recover`) is used so a malformed signature yields an invalid
    ///      answer rather than a revert — the correct behavior for an EIP-1271
    ///      responder (VLT-15; PoC `POC_NOTE.md` §2). The EIP-191 prefix is applied
    ///      HERE, on the raw digest the token passes — the one load-bearing
    ///      hash-domain handoff (§3).
    function isValidSignature(bytes32 hash, bytes calldata signature) external view override returns (bytes4) {
        if (paused) return INVALID; // VLT-31

        (address signer, ECDSA.RecoverError err,) =
            ECDSA.tryRecover(MessageHashUtils.toEthSignedMessageHash(hash), signature);
        if (err != ECDSA.RecoverError.NoError) return INVALID; // VLT-15: answer, don't throw

        if (signer != activeMachine) return INVALID; // VLT-16: pinned machine

        // VLT-16: static (view) registry reads — the recovered signer must be
        // attested PRODUCTION and a member of this Vault's extension.
        if (TEE_MACHINE_REGISTRY.getTeeMachineStatus(signer) != STATUS_PRODUCTION) return INVALID;
        if (TEE_MACHINE_REGISTRY.getExtensionId(signer) != _extensionId) return INVALID;

        return MAGIC_VALUE; // VLT-15
    }

    // ------------------------------------------------------------------
    // Pause / withdraw (escape hatch — VLT-31/32/33/34)
    // ------------------------------------------------------------------

    /// @notice Pauses settlement authorization and requestPayment. Owner-only
    ///         (VLT-04/11/31).
    function pause() external onlyOwner {
        paused = true;
        emit Paused();
    }

    /// @notice Unpauses. Owner-only (VLT-04).
    function unpause() external onlyOwner {
        paused = false;
        emit Unpaused();
    }

    /// @notice Withdraws USDT0 to the Owner. Bounded by the live token balance
    ///         (VLT-33); the SafeERC20 transfer is the atomic debit (VLT-32 — the
    ///         Vault holds no accumulator to decrement) and the call is
    ///         non-reentrant. No precondition beyond Owner origin and a sufficient
    ///         live balance (VLT-34); works while paused (VLT-31).
    function withdraw(uint256 amount) external onlyOwner nonReentrant {
        require(amount <= balance(), "Vault: insufficient balance"); // VLT-33
        _safeTransfer(owner, amount); // token transfer is the atomic debit (VLT-32)
        emit Withdrawn(owner, amount);
    }

    // ------------------------------------------------------------------
    // Internals
    // ------------------------------------------------------------------

    /// @dev Builds a §6.1 instruction addressed to the single pinned machine and
    ///      forwards `msg.value` as the instruction fee.
    function _sendInstruction(bytes32 opCommand, bytes memory message) private returns (bytes32) {
        address[] memory teeIds = new address[](1);
        teeIds[0] = activeMachine;
        address[] memory cosigners = new address[](0);

        ITeeExtensionRegistry.TeeInstructionParams memory params = ITeeExtensionRegistry.TeeInstructionParams({
            opType: OP_TYPE_VAULT,
            opCommand: opCommand,
            message: message,
            cosigners: cosigners,
            cosignersThreshold: 0,
            claimBackAddress: msg.sender
        });

        return TEE_EXTENSION_REGISTRY.sendInstructions{value: msg.value}(teeIds, params);
    }

    /// @dev SafeERC20-style transfer: succeeds on empty return (USDT-style) or a
    ///      `true` bool; reverts on `false` or a failed call.
    function _safeTransfer(address to, uint256 value) private {
        _callToken(abi.encodeCall(IERC20.transfer, (to, value)));
    }

    function _safeTransferFrom(address from, address to, uint256 value) private {
        _callToken(abi.encodeCall(IERC20.transferFrom, (from, to, value)));
    }

    function _callToken(bytes memory data) private {
        (bool ok, bytes memory ret) = USDT0.call(data);
        require(ok && (ret.length == 0 || abi.decode(ret, (bool))), "Vault: token transfer failed");
    }
}
