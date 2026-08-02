// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import "@openzeppelin/contracts/access/Ownable.sol";
import "@openzeppelin/contracts/utils/ReentrancyGuard.sol";

/**
 * @title IEIP3009
 * @notice Interface for EIP-3009 transferWithAuthorization
 */
interface IEIP3009 {
    function transferWithAuthorization(
        address from,
        address to,
        uint256 value,
        uint256 validAfter,
        uint256 validBefore,
        bytes32 nonce,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) external;

    function receiveWithAuthorization(
        address from,
        address to,
        uint256 value,
        uint256 validAfter,
        uint256 validBefore,
        bytes32 nonce,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) external;

    function authorizationState(address authorizer, bytes32 nonce) external view returns (bool);
    // solhint-disable-next-line func-name-mixedcase
    function DOMAIN_SEPARATOR() external view returns (bytes32);
}

/**
 * @title X402Facilitator
 * @notice Facilitator contract for x402 payment protocol using EIP-3009.
 * @dev Flare's reference facilitator, used UNMODIFIED (API-09, §DEP). Verifies and
 *      settles payments with `transferWithAuthorization`. It is a pure dependency:
 *      no AgentVault code participates in settlement beyond the Vault's view-only
 *      `isValidSignature` invoked by the token.
 */
contract X402Facilitator is Ownable, ReentrancyGuard {
    struct PaymentRecord {
        address from;
        address to;
        address token;
        uint256 amount;
        uint256 timestamp;
        bool settled;
    }

    struct PaymentPayload {
        address from;
        address to;
        address token;
        uint256 value;
        uint256 validAfter;
        uint256 validBefore;
        bytes32 nonce;
        uint8 v;
        bytes32 r;
        bytes32 s;
    }

    // Supported EIP-3009 tokens
    mapping(address => bool) public supportedTokens;

    // Payment records for idempotency
    mapping(bytes32 => PaymentRecord) public payments;

    // Fee configuration (basis points, 100 = 1%)
    uint256 public feeBps;
    address public feeRecipient;

    event TokenAdded(address indexed token);
    event TokenRemoved(address indexed token);
    event PaymentVerified(bytes32 indexed paymentId, address from, address to, uint256 amount);
    event PaymentSettled(bytes32 indexed paymentId, address from, address to, uint256 amount);
    event FeeUpdated(uint256 newFeeBps);
    event FeeRecipientUpdated(address newRecipient);

    error TokenNotSupported();
    error PaymentAlreadySettled();
    error AuthorizationAlreadyUsed();
    error InvalidPaymentPayload();
    error SettlementFailed();

    constructor(address _feeRecipient, uint256 _feeBps) Ownable(msg.sender) {
        feeRecipient = _feeRecipient;
        feeBps = _feeBps;
    }

    function addSupportedToken(address token) external onlyOwner {
        supportedTokens[token] = true;
        emit TokenAdded(token);
    }

    function removeSupportedToken(address token) external onlyOwner {
        supportedTokens[token] = false;
        emit TokenRemoved(token);
    }

    function setFeeBps(uint256 _feeBps) external onlyOwner {
        require(_feeBps <= 1000, "Fee too high"); // Max 10%
        feeBps = _feeBps;
        emit FeeUpdated(_feeBps);
    }

    function setFeeRecipient(address _feeRecipient) external onlyOwner {
        require(_feeRecipient != address(0), "Invalid recipient");
        feeRecipient = _feeRecipient;
        emit FeeRecipientUpdated(_feeRecipient);
    }

    /**
     * @notice Settle a payment using EIP-3009 transferWithAuthorization
     */
    function settlePayment(PaymentPayload calldata payload) external nonReentrant returns (bytes32 paymentId) {
        if (!supportedTokens[payload.token]) revert TokenNotSupported();

        paymentId = _getPaymentId(payload);

        if (payments[paymentId].settled) revert PaymentAlreadySettled();

        IEIP3009 token = IEIP3009(payload.token);

        if (token.authorizationState(payload.from, payload.nonce)) {
            revert AuthorizationAlreadyUsed();
        }

        token.transferWithAuthorization(
            payload.from,
            payload.to,
            payload.value,
            payload.validAfter,
            payload.validBefore,
            payload.nonce,
            payload.v,
            payload.r,
            payload.s
        );

        payments[paymentId] = PaymentRecord({
            from: payload.from,
            to: payload.to,
            token: payload.token,
            amount: payload.value,
            timestamp: block.timestamp,
            settled: true
        });

        emit PaymentSettled(paymentId, payload.from, payload.to, payload.value);

        return paymentId;
    }

    /**
     * @notice Settle payment using receiveWithAuthorization (front-running protected)
     */
    function settlePaymentAsPayee(PaymentPayload calldata payload) external nonReentrant returns (bytes32 paymentId) {
        if (!supportedTokens[payload.token]) revert TokenNotSupported();
        if (payload.to != msg.sender) revert InvalidPaymentPayload();

        paymentId = _getPaymentId(payload);

        if (payments[paymentId].settled) revert PaymentAlreadySettled();

        IEIP3009 token = IEIP3009(payload.token);

        if (token.authorizationState(payload.from, payload.nonce)) {
            revert AuthorizationAlreadyUsed();
        }

        token.receiveWithAuthorization(
            payload.from,
            payload.to,
            payload.value,
            payload.validAfter,
            payload.validBefore,
            payload.nonce,
            payload.v,
            payload.r,
            payload.s
        );

        payments[paymentId] = PaymentRecord({
            from: payload.from,
            to: payload.to,
            token: payload.token,
            amount: payload.value,
            timestamp: block.timestamp,
            settled: true
        });

        emit PaymentSettled(paymentId, payload.from, payload.to, payload.value);

        return paymentId;
    }

    function verifyPayment(PaymentPayload calldata payload) external view returns (bytes32 paymentId, bool valid) {
        paymentId = _getPaymentId(payload);

        if (!supportedTokens[payload.token]) {
            return (paymentId, false);
        }
        if (payments[paymentId].settled) {
            return (paymentId, false);
        }

        IEIP3009 token = IEIP3009(payload.token);
        if (token.authorizationState(payload.from, payload.nonce)) {
            return (paymentId, false);
        }
        if (block.timestamp <= payload.validAfter || block.timestamp >= payload.validBefore) {
            return (paymentId, false);
        }

        return (paymentId, true);
    }

    function getPayment(bytes32 paymentId) external view returns (PaymentRecord memory) {
        return payments[paymentId];
    }

    function isNonceUsed(address token, address authorizer, bytes32 nonce) external view returns (bool) {
        return IEIP3009(token).authorizationState(authorizer, nonce);
    }

    function getTokenDomainSeparator(address token) external view returns (bytes32) {
        return IEIP3009(token).DOMAIN_SEPARATOR();
    }

    function _getPaymentId(PaymentPayload calldata payload) internal pure returns (bytes32) {
        return keccak256(abi.encode(payload.from, payload.to, payload.token, payload.value, payload.nonce));
    }
}
