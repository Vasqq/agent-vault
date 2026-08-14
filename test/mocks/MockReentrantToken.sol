// SPDX-License-Identifier: MIT
pragma solidity ^0.8.27;

/// @title MockReentrantToken
/// @notice USDT-style token whose `transfer` attempts to re-enter the Vault on
///         its first payout. It records whether the re-entrant call was blocked
///         (proving the Vault's `nonReentrant` guard), then completes the
///         transfer so the outer call can still succeed.
contract MockReentrantToken {
    uint8 public constant decimals = 6;

    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;

    address public vault;
    bytes public reenterCalldata;
    bool public armed;
    bool public attempted;
    bool public reentryBlocked;

    function mint(address to, uint256 amount) external {
        balanceOf[to] += amount;
    }

    function approve(address spender, uint256 amount) external returns (bool) {
        allowance[msg.sender][spender] = amount;
        return true;
    }

    /// Arm the re-entrancy: the next `transfer` will call `vault` with
    /// `callData` (e.g. an encoded `settle(...)`) before completing.
    function arm(address _vault, bytes calldata callData) external {
        vault = _vault;
        reenterCalldata = callData;
        armed = true;
        attempted = false;
        reentryBlocked = false;
    }

    function transfer(address to, uint256 amount) external {
        _maybeReenter();
        _move(msg.sender, to, amount);
    }

    function transferFrom(address from, address to, uint256 amount) external {
        uint256 a = allowance[from][msg.sender];
        require(a >= amount, "allowance");
        if (a != type(uint256).max) {
            allowance[from][msg.sender] = a - amount;
        }
        _move(from, to, amount);
    }

    function _maybeReenter() internal {
        if (armed && !attempted) {
            attempted = true;
            (bool ok, ) = vault.call(reenterCalldata);
            // If the guard is working, the re-entrant settle reverts (ok=false).
            reentryBlocked = !ok;
        }
    }

    function _move(address from, address to, uint256 amount) internal {
        require(balanceOf[from] >= amount, "balance");
        unchecked {
            balanceOf[from] -= amount;
            balanceOf[to] += amount;
        }
    }
}
