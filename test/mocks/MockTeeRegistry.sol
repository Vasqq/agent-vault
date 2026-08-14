// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

import { ITeeExtensionRegistry } from "../../contracts/interfaces/ITeeExtensionRegistry.sol";
import { ITeeMachineRegistry } from "../../contracts/interfaces/ITeeMachineRegistry.sol";

/// @title MockTeeRegistry
/// @notice Test double for the Flare TEE manager diamond, implementing both the
///         extension and machine registry surfaces the Vault uses. It records
///         the most recent `sendInstructions` call for assertions and lets a
///         test configure machine status / extension membership (VLT-16/36) and
///         the extension-id lookup used by `setExtensionId()`.
contract MockTeeRegistry is ITeeExtensionRegistry, ITeeMachineRegistry {
    // --- Extension registry ---
    uint256 public nextPublicExtensionId = 0x10000;
    mapping(uint256 => address) public senderOf;

    // --- Machine registry ---
    mapping(address => uint8) public statusOf;
    mapping(address => uint256) public extIdOf;

    // --- sendInstructions capture ---
    bytes32 public lastOpType;
    bytes32 public lastOpCommand;
    bytes public lastMessage;
    address[] public lastTeeIds;
    uint256 public lastValue;
    address public lastClaimBack;
    uint256 public sendCount;

    function lastTeeIdsLength() external view returns (uint256) {
        return lastTeeIds.length;
    }

    function lastTeeIdAt(uint256 i) external view returns (address) {
        return lastTeeIds[i];
    }

    // --- test configuration ---

    function registerSender(uint256 extensionId, address sender) external {
        senderOf[extensionId] = sender;
        if (extensionId + 1 > nextPublicExtensionId) {
            nextPublicExtensionId = extensionId + 1;
        }
    }

    function setMachine(address teeId, uint8 status, uint256 extensionId) external {
        statusOf[teeId] = status;
        extIdOf[teeId] = extensionId;
    }

    // --- ITeeExtensionRegistry ---

    function sendInstructions(
        address[] calldata _teeIds,
        TeeInstructionParams calldata _instructionParams
    ) external payable returns (bytes32 _instructionId) {
        lastOpType = _instructionParams.opType;
        lastOpCommand = _instructionParams.opCommand;
        lastMessage = _instructionParams.message;
        lastTeeIds = _teeIds;
        lastValue = msg.value;
        lastClaimBack = _instructionParams.claimBackAddress;
        sendCount += 1;
        return keccak256(abi.encode(sendCount, _teeIds, _instructionParams.message));
    }

    function getTeeExtensionInstructionsSender(uint256 _extensionId)
        external
        view
        returns (address)
    {
        return senderOf[_extensionId];
    }

    // --- ITeeMachineRegistry ---

    function getRandomTeeIds(uint256, uint256 _count) external pure returns (address[] memory) {
        return new address[](_count);
    }

    function getTeeMachineStatus(address _teeId) external view returns (uint8) {
        return statusOf[_teeId];
    }

    function getExtensionId(address _teeId) external view returns (uint256) {
        return extIdOf[_teeId];
    }
}
