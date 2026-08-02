// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import "@openzeppelin/contracts/utils/cryptography/EIP712.sol";
import "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import "@openzeppelin/contracts/utils/cryptography/SignatureChecker.sol";

/**
 * @title SettlementUSDT0
 * @notice The demo Settlement Token: Flare's reference EIP-3009 `MockUSDT0` with the
 *         ONE-LINE OpenZeppelin `SignatureChecker` swap — the OWNED half of API-10.
 * @dev This is the settlement-token verification path that lets the non-custodial,
 *      keyless AgentVault be a valid EIP-3009 payer. The pivot is a single change to
 *      `_transferWithAuthorization`:
 *
 *        - address signer = ECDSA.recover(digest, v, r, s);
 *        - if (signer != from) revert InvalidSignature();
 *        + bytes memory signature = abi.encodePacked(r, s, v);
 *        + if (!SignatureChecker.isValidSignatureNow(from, digest, signature)) revert InvalidSignature();
 *
 *      `SignatureChecker.isValidSignatureNow(from, digest, signature)` accepts BOTH:
 *        - an EOA `from` — falls back to `ECDSA.recover(digest, signature) == from`
 *          (unchanged EIP-3009 behavior); and
 *        - a contract `from` — calls `from.isValidSignature(digest, signature)` via
 *          `STATICCALL` (EIP-1271), which is how the Vault authorizes as the payer.
 *
 *      Everything else is Flare's reference token, unmodified. The EIP-3009 validity
 *      window and one-time-nonce guard (VLT-19/20/25/26/28, §DEP) live here, in the
 *      token, not in the Vault.
 */
contract SettlementUSDT0 is ERC20, EIP712 {
    using ECDSA for bytes32;

    // EIP-3009 TypeHash for transferWithAuthorization
    bytes32 public constant TRANSFER_WITH_AUTHORIZATION_TYPEHASH =
        keccak256(
            // solhint-disable-next-line max-line-length
            "TransferWithAuthorization(address from,address to,uint256 value,uint256 validAfter,uint256 validBefore,bytes32 nonce)"
        );

    // EIP-3009 TypeHash for receiveWithAuthorization (front-running protected)
    bytes32 public constant RECEIVE_WITH_AUTHORIZATION_TYPEHASH =
        keccak256(
            // solhint-disable-next-line max-line-length
            "ReceiveWithAuthorization(address from,address to,uint256 value,uint256 validAfter,uint256 validBefore,bytes32 nonce)"
        );

    // Mapping of authorizer address => nonce => state (true = used)
    mapping(address => mapping(bytes32 => bool)) public authorizationState;

    event AuthorizationUsed(address indexed authorizer, bytes32 indexed nonce);
    event AuthorizationCanceled(address indexed authorizer, bytes32 indexed nonce);

    error AuthorizationExpired();
    error AuthorizationNotYetValid();
    error AuthorizationAlreadyUsed();
    error InvalidSignature();
    error CallerMustBePayee();

    constructor() ERC20("Mock USDT0", "mUSDT0") EIP712("Mock USDT0", "1") {}

    /**
     * @notice Execute a transfer with a signed authorization from the sender
     * @dev Anyone can call this function with a valid authorization signature
     */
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
    ) external {
        _transferWithAuthorization(
            TRANSFER_WITH_AUTHORIZATION_TYPEHASH, from, to, value, validAfter, validBefore, nonce, v, r, s
        );
    }

    /**
     * @notice Execute a receive with a signed authorization - front-running protected
     * @dev Only the payee (to address) can call this function
     */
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
    ) external {
        if (to != msg.sender) revert CallerMustBePayee();
        _transferWithAuthorization(
            RECEIVE_WITH_AUTHORIZATION_TYPEHASH, from, to, value, validAfter, validBefore, nonce, v, r, s
        );
    }

    /**
     * @notice Cancel an authorization before it's used (EOA-only, out of scope for the pivot)
     */
    function cancelAuthorization(address authorizer, bytes32 nonce, uint8 v, bytes32 r, bytes32 s) external {
        if (authorizationState[authorizer][nonce]) revert AuthorizationAlreadyUsed();

        bytes32 structHash =
            keccak256(abi.encode(keccak256("CancelAuthorization(address authorizer,bytes32 nonce)"), authorizer, nonce));
        bytes32 digest = _hashTypedDataV4(structHash);
        address signer = ECDSA.recover(digest, v, r, s);

        if (signer != authorizer) revert InvalidSignature();

        authorizationState[authorizer][nonce] = true;
        emit AuthorizationCanceled(authorizer, nonce);
    }

    /**
     * @notice Mint tokens to an address (for testing / vault funding)
     */
    function mint(address to, uint256 amount) external {
        _mint(to, amount);
    }

    /**
     * @notice Get the EIP-712 domain separator
     */
    // solhint-disable-next-line func-name-mixedcase
    function DOMAIN_SEPARATOR() external view returns (bytes32) {
        return _domainSeparatorV4();
    }

    /**
     * @notice Override decimals to match USDT (6 decimals, §6.2)
     */
    function decimals() public pure override returns (uint8) {
        return 6;
    }

    /**
     * @dev Internal function to process transfer authorization.
     *      THE PIVOT: verify via `SignatureChecker.isValidSignatureNow`, which accepts
     *      BOTH an EOA (unchanged: `ECDSA.recover == from`) AND a contract signer via
     *      EIP-1271. Reassemble the facilitator's (v,r,s) into a bytes signature.
     */
    function _transferWithAuthorization(
        bytes32 typeHash,
        address from,
        address to,
        uint256 value,
        uint256 validAfter,
        uint256 validBefore,
        bytes32 nonce,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) internal {
        // Check validity window (VLT-19, enforced by the token)
        if (block.timestamp <= validAfter) revert AuthorizationNotYetValid();
        if (block.timestamp >= validBefore) revert AuthorizationExpired();

        // Check nonce hasn't been used (VLT-20, enforced by the token)
        if (authorizationState[from][nonce]) revert AuthorizationAlreadyUsed();

        bytes32 structHash = keccak256(abi.encode(typeHash, from, to, value, validAfter, validBefore, nonce));
        bytes32 digest = _hashTypedDataV4(structHash);
        bytes memory signature = abi.encodePacked(r, s, v);

        // vvv the ONE-LINE OWNED patch (API-10) vvv
        if (!SignatureChecker.isValidSignatureNow(from, digest, signature)) revert InvalidSignature();
        // ^^^ replaces `ECDSA.recover(digest, v, r, s) == from` ^^^

        // Mark nonce used and transfer atomically (VLT-26)
        authorizationState[from][nonce] = true;
        emit AuthorizationUsed(from, nonce);

        _transfer(from, to, value);
    }
}
