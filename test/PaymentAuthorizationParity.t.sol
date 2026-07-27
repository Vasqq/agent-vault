// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import { Test } from "forge-std/Test.sol";
import { PaymentAuthorizationLib as P } from "../contracts/PaymentAuthorization.sol";

/// @title Cross-language digest parity
/// @notice Proves the Solidity §3 encoding/digest is byte-identical to the Go
///         enclave-side signer, and that the Go-produced signature recovers to
///         the expected signer under the Vault's verification (VLT-15).
///
/// The single source of truth is test/vectors/payment_auth.json, emitted by
/// go/pkg/authz `TestEmitVector`. This test independently reconstructs the
/// canonical bytes from the vector's *field values* and asserts they match the
/// Go-produced authBytes/messageHash/digest — so a one-byte divergence in ABI
/// packing between the two languages would fail here.
contract PaymentAuthorizationParityTest is Test {
    P.PaymentAuthorization internal auth;

    // Values carried straight from the vector for independent comparison.
    bytes internal vecAuthBytes;
    bytes32 internal vecMessageHash;
    bytes32 internal vecDigest;
    bytes internal vecSignature;
    address internal vecSigner;

    function setUp() public {
        string memory json = vm.readFile(
            string.concat(vm.projectRoot(), "/test/vectors/payment_auth.json")
        );

        auth = P.PaymentAuthorization({
            profile: vm.parseJsonBytes32(json, ".profile"),
            vault: vm.parseJsonAddress(json, ".vault"),
            chainId: vm.parseJsonUint(json, ".chainId"),
            to: vm.parseJsonAddress(json, ".to"),
            value: vm.parseJsonUint(json, ".value"),
            resourceHash: vm.parseJsonBytes32(json, ".resourceHash"),
            requestId: vm.parseJsonBytes32(json, ".requestId"),
            validAfter: vm.parseJsonUint(json, ".validAfter"),
            validBefore: vm.parseJsonUint(json, ".validBefore"),
            nonce: vm.parseJsonBytes32(json, ".nonce"),
            policyEpoch: uint64(vm.parseJsonUint(json, ".policyEpoch"))
        });

        vecAuthBytes = vm.parseJsonBytes(json, ".authBytes");
        vecMessageHash = vm.parseJsonBytes32(json, ".messageHash");
        vecDigest = vm.parseJsonBytes32(json, ".digest");
        vecSignature = vm.parseJsonBytes(json, ".signature");
        vecSigner = vm.parseJsonAddress(json, ".signer");
    }

    /// The §3 profile constant matches the Go side.
    function test_ProfileConstant() public pure {
        assertEq(P.PROFILE, keccak256("AgentVaultPaymentAuthorization:v1"), "profile constant");
    }

    /// Solidity abi.encode of the tuple is byte-identical to Go's abi packing.
    function test_AuthBytesByteIdentical() public view {
        assertEq(P.authBytes(auth), vecAuthBytes, "authBytes must match Go byte-for-byte");
        assertEq(P.authBytes(auth).length, 11 * 32, "authBytes must be 11 static words");
    }

    /// keccak256(authBytes) matches the Go messageHash.
    function test_MessageHashMatches() public view {
        assertEq(P.messageHash(auth), vecMessageHash, "messageHash parity");
    }

    /// The EIP-191 digest matches the Go digest.
    function test_DigestMatches() public view {
        assertEq(P.digest(auth), vecDigest, "digest parity");
    }

    /// The Go-signed vector recovers to the expected signer under the §3 vRaw
    /// convention (v = vRaw + 27) — the exact path the Vault uses at settle.
    function test_RecoversGoSigner() public view {
        address recovered = P.recoverSigner(auth, vecSignature);
        assertEq(recovered, vecSigner, "recovered signer must equal Go signer");
    }

    /// A single-bit tamper in any signed field changes the recovered signer
    /// (or reverts) — never silently recovering the original signer.
    function test_TamperedFieldBreaksRecovery() public view {
        P.PaymentAuthorization memory tampered = auth;
        tampered.value = auth.value + 1;
        address recovered = P.recoverSigner(tampered, vecSignature);
        assertTrue(recovered != vecSigner, "tampered value must not recover original signer");
    }
}
