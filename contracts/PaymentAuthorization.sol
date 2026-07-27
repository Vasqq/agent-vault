// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

/// @title PaymentAuthorizationLib
/// @notice The canonical AgentVault PaymentAuthorization tuple (§3) and its
///         registered-TEE signing digest, used by the Vault at settle to
///         reconstruct the signed bytes and recover the signer (VLT-15).
/// @dev This is the on-chain (verification) half of the cross-language crypto
///      spine. The enclave-side (signing) half lives in Go at
///      `go/pkg/authz`. The two are proven byte-identical by a shared test
///      vector — see test/PaymentAuthorizationParity.t.sol.
///
/// Profile (§3, normative):
///   authBytes   = abi.encode(profile, vault, chainId, to, value, resourceHash,
///                            requestId, validAfter, validBefore, nonce, policyEpoch)
///   messageHash = keccak256(authBytes)
///   digest      = keccak256("\x19Ethereum Signed Message:\n32" ‖ messageHash)
///   signature   = r(32) ‖ s(32) ‖ vRaw(1),  vRaw ∈ {0,1};  v = vRaw + 27
library PaymentAuthorizationLib {
    /// @notice The §3 tuple the registered TEE machine signs and the Vault verifies.
    struct PaymentAuthorization {
        bytes32 profile;
        address vault;
        uint256 chainId;
        address to;
        uint256 value;
        bytes32 resourceHash;
        bytes32 requestId;
        uint256 validAfter;
        uint256 validBefore;
        bytes32 nonce;
        uint64 policyEpoch;
    }

    /// @notice The §3 profile domain constant.
    bytes32 internal constant PROFILE = keccak256("AgentVaultPaymentAuthorization:v1");

    /// @notice The EIP-191 personal-sign prefix for a 32-byte message.
    bytes internal constant EIP191_PREFIX = "\x19Ethereum Signed Message:\n32";

    /// @notice Half the secp256k1 group order. A canonical (non-malleable) ECDSA
    ///         signature has `s ≤ n/2`; the high-s twin `n − s` is rejected so a
    ///         digest maps to exactly one accepted 65-byte signature (EIP-2).
    uint256 internal constant SECP256K1_HALF_N =
        0x7FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF5D576E7357A4501DDFE92F46681B20A0;

    /// @notice Returns the canonical §3 abi.encode of the tuple.
    /// @dev Every field is a static type, so this is eleven 32-byte words with
    ///      no offsets — byte-identical to the Go `abi.Arguments.Pack`.
    function authBytes(PaymentAuthorization memory a) internal pure returns (bytes memory) {
        return abi.encode(
            a.profile,
            a.vault,
            a.chainId,
            a.to,
            a.value,
            a.resourceHash,
            a.requestId,
            a.validAfter,
            a.validBefore,
            a.nonce,
            a.policyEpoch
        );
    }

    /// @notice Returns keccak256(authBytes).
    function messageHash(PaymentAuthorization memory a) internal pure returns (bytes32) {
        return keccak256(authBytes(a));
    }

    /// @notice Returns the §3 EIP-191 signing digest.
    function digest(PaymentAuthorization memory a) internal pure returns (bytes32) {
        return keccak256(abi.encodePacked(EIP191_PREFIX, messageHash(a)));
    }

    /// @notice Recovers the signer of a §3 signature over the tuple's digest.
    /// @dev Splits the 65-byte `r ‖ s ‖ vRaw` signature, normalizes
    ///      `v = vRaw + 27`, and requires `v ∈ {27,28}`. Rejects malformed
    ///      signatures, non-canonical high-s signatures (EIP-2 malleability),
    ///      and the zero address (ecrecover's failure sentinel).
    /// @param a   The authorization whose digest was signed.
    /// @param sig The 65-byte signature (vRaw ∈ {0,1}).
    /// @return The recovered signer address (never the zero address).
    function recoverSigner(PaymentAuthorization memory a, bytes memory sig)
        internal
        pure
        returns (address)
    {
        require(sig.length == 65, "PA: bad sig length");

        bytes32 r;
        bytes32 s;
        uint8 vRaw;
        assembly {
            r := mload(add(sig, 0x20))
            s := mload(add(sig, 0x40))
            vRaw := byte(0, mload(add(sig, 0x60)))
        }
        require(vRaw < 2, "PA: bad vRaw");
        // Reject the malleable high-s twin (EIP-2). `ecrecover` accepts it, so
        // the guard must live here; the registered TEE sign-server emits low-s.
        require(uint256(s) <= SECP256K1_HALF_N, "PA: high-s");
        uint8 v = vRaw + 27;

        address signer = ecrecover(digest(a), v, r, s);
        require(signer != address(0), "PA: bad signature");
        return signer;
    }
}
