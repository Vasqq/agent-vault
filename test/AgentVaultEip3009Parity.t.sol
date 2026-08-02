// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import { Test } from "forge-std/Test.sol";
import { ECDSA } from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import { MessageHashUtils } from "@openzeppelin/contracts/utils/cryptography/MessageHashUtils.sol";

import { AgentVault } from "../contracts/AgentVault.sol";
import { ITeeExtensionRegistry } from "../contracts/interfaces/ITeeExtensionRegistry.sol";
import { ITeeMachineRegistry } from "../contracts/interfaces/ITeeMachineRegistry.sol";
import { MockTeeRegistry } from "./mocks/MockTeeRegistry.sol";
import { SettlementUSDT0 } from "./mocks/SettlementUSDT0.sol";

/// @title Go↔Solidity EIP-3009 signing parity (v4 pivot)
/// @notice Consumes the shared vector emitted by `go/pkg/authz` TestEmitEip3009Vector
///         (test/vectors/eip3009_auth.json) and proves the enclave's signature is
///         exactly what the milestone-2 Vault's `isValidSignature` accepts. Replaces
///         the retired custom-scheme `payment_auth.json` parity.
///
///         Three legs:
///           A. Go's EIP-712 math == the canonical EIP-712 formula: reconstruct the
///              digest from the vector's domain + EIP-3009 fields and assert it equals
///              the Go-emitted `digest`.
///           B. The real settlement token uses that same canonical formula: a freshly
///              deployed SettlementUSDT0's DOMAIN_SEPARATOR / typehash match it. (A+B ⇒
///              the enclave, fed the token's real domain, produces the token's real digest.)
///           C. The enclave's signature recovers to the machine over
///              toEthSignedMessageHash(digest) — and the milestone-2 Vault's
///              `isValidSignature` returns the EIP-1271 magic value for it.
contract AgentVaultEip3009ParityTest is Test {
    bytes32 private constant EIP712_DOMAIN_TYPEHASH =
        keccak256("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)");
    bytes4 private constant MAGIC_VALUE = 0x1626ba7e;

    uint8 internal constant PRODUCTION = 2;
    uint256 internal constant EXT_ID = 0x10000;

    struct Vector {
        bytes32 digest;
        bytes32 domainSeparator;
        string domainName;
        string domainVersion;
        uint256 chainId;
        address verifyingContract;
        bytes32 typehash;
        address from;
        address to;
        uint256 value;
        uint256 validAfter;
        uint256 validBefore;
        bytes32 nonce;
        bytes signature;
        address signer;
    }

    function _load() internal view returns (Vector memory v) {
        string memory json = vm.readFile("test/vectors/eip3009_auth.json");
        v.digest = vm.parseJsonBytes32(json, ".digest");
        v.domainSeparator = vm.parseJsonBytes32(json, ".domainSeparator");
        v.domainName = vm.parseJsonString(json, ".domainName");
        v.domainVersion = vm.parseJsonString(json, ".domainVersion");
        v.chainId = vm.parseJsonUint(json, ".chainId");
        v.verifyingContract = vm.parseJsonAddress(json, ".verifyingContract");
        v.typehash = vm.parseJsonBytes32(json, ".transferWithAuthorizationTypehash");
        v.from = vm.parseJsonAddress(json, ".from");
        v.to = vm.parseJsonAddress(json, ".to");
        v.value = vm.parseUint(vm.parseJsonString(json, ".value"));
        v.validAfter = vm.parseJsonUint(json, ".validAfter");
        v.validBefore = vm.parseJsonUint(json, ".validBefore");
        v.nonce = vm.parseJsonBytes32(json, ".nonce");
        v.signature = vm.parseJsonBytes(json, ".signature");
        v.signer = vm.parseJsonAddress(json, ".signer");
    }

    function _canonicalDomainSeparator(string memory name, string memory version, uint256 chainId, address vc)
        internal
        pure
        returns (bytes32)
    {
        return keccak256(
            abi.encode(EIP712_DOMAIN_TYPEHASH, keccak256(bytes(name)), keccak256(bytes(version)), chainId, vc)
        );
    }

    function _digest(Vector memory v, bytes32 domSep) internal pure returns (bytes32) {
        bytes32 structHash =
            keccak256(abi.encode(v.typehash, v.from, v.to, v.value, v.validAfter, v.validBefore, v.nonce));
        return keccak256(abi.encodePacked(hex"1901", domSep, structHash));
    }

    // Leg A — Go's EIP-712 digest math is byte-identical to the canonical formula.
    function test_LegA_GoDigestMatchesCanonicalEip712() public view {
        Vector memory v = _load();
        bytes32 domSep = _canonicalDomainSeparator(v.domainName, v.domainVersion, v.chainId, v.verifyingContract);
        assertEq(domSep, v.domainSeparator, "Go domainSeparator == canonical EIP-712 formula");
        assertEq(_digest(v, domSep), v.digest, "Go digest == canonical EIP-712 digest over the vector fields");
    }

    // Leg B — the real settlement token uses that same canonical EIP-712 formula.
    function test_LegB_TokenUsesCanonicalEip712() public {
        Vector memory v = _load();
        SettlementUSDT0 token = new SettlementUSDT0();
        assertEq(token.TRANSFER_WITH_AUTHORIZATION_TYPEHASH(), v.typehash, "token EIP-3009 typehash == vector");
        // The token's own domain uses the canonical formula with its address + chainId.
        bytes32 tokenDomSep =
            _canonicalDomainSeparator(v.domainName, v.domainVersion, block.chainid, address(token));
        assertEq(token.DOMAIN_SEPARATOR(), tokenDomSep, "token DOMAIN_SEPARATOR == canonical EIP-712 formula");
    }

    // Leg C — the enclave signature recovers to the machine over the token digest,
    // and the milestone-2 Vault's isValidSignature accepts it.
    function test_LegC_SignatureRecoversAndVaultAccepts() public {
        Vector memory v = _load();

        // Recovery, exactly as isValidSignature does it (tryRecover, no revert).
        (address rec, ECDSA.RecoverError err,) =
            ECDSA.tryRecover(MessageHashUtils.toEthSignedMessageHash(v.digest), v.signature);
        assertEq(uint8(err), uint8(ECDSA.RecoverError.NoError), "well-formed signature");
        assertEq(rec, v.signer, "enclave sig recovers to the machine over toEthSignedMessageHash(digest)");

        // The literal milestone-2 acceptance: a Vault pinned to the machine returns
        // the EIP-1271 magic value for the enclave's (digest, signature).
        MockTeeRegistry reg = new MockTeeRegistry();
        SettlementUSDT0 token = new SettlementUSDT0();
        AgentVault vault =
            new AgentVault(address(token), ITeeExtensionRegistry(address(reg)), ITeeMachineRegistry(address(reg)));
        reg.registerSender(EXT_ID, address(vault));
        vault.initialize(address(this));
        vault.setExtensionId(EXT_ID);
        reg.setMachine(v.signer, PRODUCTION, EXT_ID);
        vault.setActiveMachine(v.signer);

        assertEq(
            vault.isValidSignature(v.digest, v.signature),
            MAGIC_VALUE,
            "the enclave's output is exactly what the milestone-2 Vault accepts"
        );
    }
}
