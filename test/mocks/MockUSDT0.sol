// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

/// @title MockUSDT0
/// @notice USDT-style ERC-20 test double: `transfer`/`transferFrom` return
///         NOTHING (no bool), exercising the Vault's SafeERC20-style wrapper.
///         `transferMode` forces failure paths for VLT-28 coverage.
contract MockUSDT0 {
    string public name = "Mock USDT0";
    string public symbol = "USDT0";
    uint8 public immutable decimals;

    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;

    /// 0 = normal (no-return), 1 = revert, 2 = return false (no state change).
    uint8 public transferMode;

    constructor(uint8 _decimals) {
        decimals = _decimals;
    }

    function mint(address to, uint256 amount) external {
        balanceOf[to] += amount;
    }

    function setTransferMode(uint8 mode) external {
        transferMode = mode;
    }

    function approve(address spender, uint256 amount) external returns (bool) {
        allowance[msg.sender][spender] = amount;
        return true;
    }

    // NOTE: no `returns (bool)` — mimics real USDT/USDT0, which returns no value.
    function transfer(address to, uint256 amount) external {
        _guardMode();
        _move(msg.sender, to, amount);
    }

    function transferFrom(address from, address to, uint256 amount) external {
        _guardMode();
        uint256 a = allowance[from][msg.sender];
        require(a >= amount, "USDT0: allowance");
        if (a != type(uint256).max) {
            allowance[from][msg.sender] = a - amount;
        }
        _move(from, to, amount);
    }

    function _move(address from, address to, uint256 amount) internal {
        require(balanceOf[from] >= amount, "USDT0: balance");
        unchecked {
            balanceOf[from] -= amount;
            balanceOf[to] += amount;
        }
    }

    /// Applies the failure mode. Mode 2 returns a bare `false` word so the
    /// wrapper's optional-return decode path is exercised.
    function _guardMode() internal view {
        if (transferMode == 1) {
            revert("USDT0: forced fail");
        }
        if (transferMode == 2) {
            assembly {
                mstore(0, 0)
                return(0, 32)
            }
        }
    }
}
