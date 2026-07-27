// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

// TODO: Replace local interfaces with imports from flare-smart-contracts-v2 once published.
import { ITeeExtensionRegistry } from "./interfaces/ITeeExtensionRegistry.sol";
import { ITeeMachineRegistry } from "./interfaces/ITeeMachineRegistry.sol";
import { PaymentAuthorizationLib } from "./PaymentAuthorization.sol";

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
///         extension, and settle-verifier for registered-TEE PaymentAuthorizations.
///
/// @dev Security posture (see docs/REQUIREMENTS.md VLT-01…36):
///      - Non-upgradeable; no delegatecall / admin key / self-destruct (VLT-05).
///      - Checks-Effects-Interactions on `settle` and `withdraw`: nonce
///        consumption and balance debit happen BEFORE any token transfer
///        (VLT-26/32), and both fund-moving paths are `nonReentrant` (VLT-27/32).
///      - Safe ERC-20 wrapper tolerates non-bool-returning USDT0 and reverts on
///        a `false` return or a failed call (VLT-28).
///      - Owner-gated authority (VLT-04); fee is constructor-immutable (VLT-35).
///      - Assets move only via `settle` and Owner `withdraw` (VLT-06); the Vault
///        accepts no bare native value (no `receive`/`fallback`, VLT-08).
contract AgentVault {
    using PaymentAuthorizationLib for PaymentAuthorizationLib.PaymentAuthorization;

    // ------------------------------------------------------------------
    // Constants
    // ------------------------------------------------------------------

    /// @notice Op-type for AgentVault policy-gated instructions (§6.1).
    bytes32 private constant OP_TYPE_VAULT = bytes32("VAULT");
    /// @notice Op-command for the SET_POLICY instruction (§6.1).
    bytes32 private constant OP_COMMAND_SET_POLICY = bytes32("SET_POLICY");
    /// @notice Op-command for the REQUEST_PAY instruction (§6.1).
    bytes32 private constant OP_COMMAND_REQUEST_PAY = bytes32("REQUEST_PAY");

    /// @notice Registry `TeeStatus.PRODUCTION` on the Coston2 new diamond
    ///         { NONE, INITIALIZED, PRODUCTION, SUSPENDED, PAUSED, BANNED }.
    uint8 private constant STATUS_PRODUCTION = 2;

    /// @notice Basis-points denominator for the fee.
    uint256 private constant BPS_DENOMINATOR = 10_000;

    /// @notice First public extension id (registry reserves ids below this).
    uint256 private constant FIRST_PUBLIC_EXTENSION_ID = 0x10000;

    // ------------------------------------------------------------------
    // Immutable configuration (VLT-03/35, §6)
    // ------------------------------------------------------------------

    /// @notice The sole Settlement Asset (Coston2 USDT0). Immutable (VLT-03).
    address public immutable USDT0;
    /// @notice Protocol fee in basis points. Immutable (VLT-35).
    uint16 public immutable feeBps;
    /// @notice Fee recipient. Immutable (VLT-35).
    address public immutable feeRecipient;
    /// @notice TEE extension registry (Flare TEE manager diamond).
    ITeeExtensionRegistry public immutable TEE_EXTENSION_REGISTRY;
    /// @notice TEE machine registry (Flare TEE manager diamond).
    ITeeMachineRegistry public immutable TEE_MACHINE_REGISTRY;

    // ------------------------------------------------------------------
    // State (authoritative, on-chain — §5)
    // ------------------------------------------------------------------

    /// @notice The single Owner (VLT-01), set once at initialization (VLT-02).
    address public owner;
    /// @notice Recorded USDT0 balance; sole public monetary bound (VLT-21).
    uint256 public balance;
    /// @notice Monotonic policy epoch, bound into every Authorization (VLT-09/18).
    uint64 public policyEpoch;
    /// @notice Pause flag (VLT-11/31).
    bool public paused;
    /// @notice Consumed Authorization nonces; never cleared (VLT-20/26).
    mapping(bytes32 => bool) public consumedNonce;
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

    // ------------------------------------------------------------------
    // Modifiers
    // ------------------------------------------------------------------

    modifier onlyOwner() {
        require(msg.sender == owner, "Vault: not owner");
        _;
    }

    /// @dev Minimal non-reentrancy guard for the fund-moving paths.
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
    /// @param _feeBps Immutable fee in basis points (≤ 10000).
    /// @param _feeRecipient Immutable fee recipient (non-zero).
    /// @param _extReg TEE extension registry.
    /// @param _machineReg TEE machine registry.
    constructor(
        address _usdt0,
        uint16 _feeBps,
        address _feeRecipient,
        ITeeExtensionRegistry _extReg,
        ITeeMachineRegistry _machineReg
    ) {
        require(_usdt0 != address(0), "Vault: zero token");
        require(_usdt0.code.length > 0, "Vault: token has no code");
        require(_feeBps <= BPS_DENOMINATOR, "Vault: fee too high");
        require(_feeRecipient != address(0), "Vault: zero fee recipient");
        require(address(_extReg) != address(0) && address(_extReg).code.length > 0, "Vault: bad ext registry");
        require(
            address(_machineReg) != address(0) && address(_machineReg).code.length > 0,
            "Vault: bad machine registry"
        );
        require(IERC20(_usdt0).decimals() <= 8, "Vault: unsupported decimals"); // §6.2

        USDT0 = _usdt0;
        feeBps = _feeBps;
        feeRecipient = _feeRecipient;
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

    /// @notice Deposits USDT0 and increases `balance` by the amount actually
    ///         received (VLT-07). Not payable — bare native value reverts (VLT-08).
    function deposit(uint256 amount) external {
        require(amount > 0, "Vault: zero deposit");
        uint256 pre = IERC20(USDT0).balanceOf(address(this));
        _safeTransferFrom(msg.sender, address(this), amount);
        uint256 received = IERC20(USDT0).balanceOf(address(this)) - pre;
        balance += received;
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
    // Settle (VLT-15…30)
    // ------------------------------------------------------------------

    /// @notice Verifies a registered-TEE PaymentAuthorization and settles it
    ///         exactly. Permissionless (VLT-30); the submitter has zero
    ///         discretion. Reverts while paused (VLT-31).
    /// @param auth The §3 authorization tuple.
    /// @param sig  The 65-byte §3 signature (vRaw ∈ {0,1}).
    function settle(PaymentAuthorizationLib.PaymentAuthorization calldata auth, bytes calldata sig)
        external
        nonReentrant
    {
        require(!paused, "Vault: paused"); // VLT-31

        // VLT-15: reconstruct authBytes+digest and recover the signer.
        address signer = auth.recoverSigner(sig);

        // VLT-16: signer must be the pinned machine, attested PRODUCTION, and a
        // member of this Vault's extension.
        require(signer == activeMachine, "Vault: signer not active machine");
        require(
            TEE_MACHINE_REGISTRY.getTeeMachineStatus(signer) == STATUS_PRODUCTION,
            "Vault: signer not production"
        );
        require(TEE_MACHINE_REGISTRY.getExtensionId(signer) == _extensionId, "Vault: signer wrong extension");

        // VLT-17: domain binding.
        require(auth.profile == PaymentAuthorizationLib.PROFILE, "Vault: bad profile");
        require(auth.vault == address(this), "Vault: bad vault");
        require(auth.chainId == block.chainid, "Vault: bad chain");

        // VLT-18: policy epoch must match the current on-chain epoch.
        require(auth.policyEpoch == policyEpoch, "Vault: stale epoch");

        // VLT-19: validity window.
        require(block.timestamp >= auth.validAfter, "Vault: not yet valid");
        require(block.timestamp < auth.validBefore, "Vault: expired");

        // VLT-20: nonce replay.
        require(!consumedNonce[auth.nonce], "Vault: nonce consumed");

        // VLT-22/25: fee math and deposited-balance bound.
        uint256 fee = (auth.value * feeBps) / BPS_DENOMINATOR;
        uint256 totalDebit = auth.value + fee;
        require(totalDebit <= balance, "Vault: insufficient balance");

        // VLT-26: effects BEFORE interactions (checks-effects-interactions).
        consumedNonce[auth.nonce] = true;
        balance -= totalDebit;

        // VLT-27/28: interactions — value to the vendor, fee to the recipient.
        _safeTransfer(auth.to, auth.value);
        if (fee > 0) {
            _safeTransfer(feeRecipient, fee);
        }

        // VLT-29.
        emit Settled(auth.to, auth.value, fee, auth.nonce, auth.policyEpoch, auth.resourceHash, auth.requestId);
    }

    // ------------------------------------------------------------------
    // Pause / withdraw (escape hatch — VLT-31/32/33/34)
    // ------------------------------------------------------------------

    /// @notice Pauses settle and requestPayment. Owner-only (VLT-04/11/31).
    function pause() external onlyOwner {
        paused = true;
        emit Paused();
    }

    /// @notice Unpauses. Owner-only (VLT-04).
    function unpause() external onlyOwner {
        paused = false;
        emit Unpaused();
    }

    /// @notice Withdraws USDT0 to the Owner. Debits `balance` before transfer and
    ///         is non-reentrant (VLT-32). No precondition beyond Owner origin and
    ///         sufficient balance (VLT-34); works while paused (VLT-31).
    function withdraw(uint256 amount) external onlyOwner nonReentrant {
        require(amount <= balance, "Vault: insufficient balance"); // VLT-33
        balance -= amount; // effect before interaction (VLT-32)
        _safeTransfer(owner, amount);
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
    ///      `true` bool; reverts on `false` or a failed call (VLT-28).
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
