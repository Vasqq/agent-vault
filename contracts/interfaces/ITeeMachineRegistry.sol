// SPDX-License-Identifier: MIT
pragma solidity >=0.7.6 <0.9;

// TODO: Replace this minimal interface with the full import once flare-smart-contracts-v2
// is published as a package:
//   import { ITeeMachineRegistry } from "flare-smart-contracts-v2/contracts/userInterfaces/tee/ITeeMachineRegistry.sol";
interface ITeeMachineRegistry {
    function getRandomTeeIds(uint256 _extensionId, uint256 _count)
        external view returns (address[] memory);

    /// @notice Registry status of a TEE machine. On the Coston2 new diamond the
    ///         TeeStatus enum is { NONE, INITIALIZED, PRODUCTION, SUSPENDED,
    ///         PAUSED, BANNED } so PRODUCTION == 2. Used by VLT-16/36.
    function getTeeMachineStatus(address _teeId) external view returns (uint8);

    /// @notice The extension a TEE machine belongs to. Used by VLT-16/36 to pin
    ///         the machine to this Vault's extension.
    function getExtensionId(address _teeId) external view returns (uint256);
}
