// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

// DynamicExecutor is the on-chain half of the cross-DEX arbitrage strategy.
//
// The whole point of this contract is ATOMICITY: the flash-borrow, the buy on
// Exchange A, the sell on Exchange B, and the loan repayment all happen inside a
// single transaction triggered by Aave's flashLoanSimple callback. If the trade
// is not profitable at the final step, the `require` in executeOperation reverts
// the ENTIRE transaction — the flash loan is unwound, no swaps persist, and you
// only ever pay gas. You can never be left holding an asset you cannot dump.
//
// The off-chain Go bot computes the optimal borrow size and a `minProfit` floor,
// then ABI-encodes a call to executeArbitrage() and submits it via an MEV relay
// (mainnet) or the sequencer (L2).

interface IERC20 {
    function transfer(address to, uint256 amount) external returns (bool);
    function approve(address spender, uint256 amount) external returns (bool);
    function balanceOf(address account) external view returns (uint256);
}

interface IUniswapV2Pair {
    function swap(uint256 amount0Out, uint256 amount1Out, address to, bytes calldata data) external;
    function token0() external view returns (address);
    function token1() external view returns (address);
    function getReserves() external view returns (uint112 reserve0, uint112 reserve1, uint32 blockTimestampLast);
}

interface IAaveV3Pool {
    function flashLoanSimple(
        address receiverAddress,
        address asset,
        uint256 amount,
        bytes calldata params,
        uint16 referralCode
    ) external;
}

contract DynamicExecutor {
    address public immutable owner;
    IAaveV3Pool public immutable POOL;

    modifier onlyOwner() {
        require(msg.sender == owner, "Not owner");
        _;
    }

    /// @param aaveV3Pool The Aave V3 Pool address for the target network.
    constructor(address aaveV3Pool) {
        owner = msg.sender;
        POOL = IAaveV3Pool(aaveV3Pool);
    }

    /// @notice Entry point called by the Go bot via signed calldata.
    /// @param buyPool      V2 pool to BUY the base token on (Exchange A, cheap).
    /// @param sellPool     V2 pool to SELL the base token on (Exchange B, rich).
    /// @param borrowToken  The quote token (e.g. USDC) flash-borrowed from Aave.
    /// @param borrowAmount Optimal Δx the off-chain engine solved for.
    /// @param minProfit    Atomic guard: revert unless realized profit >= this.
    /// @param swapData     Reserved for router-specific packed instructions.
    function executeArbitrage(
        address buyPool,
        address sellPool,
        address borrowToken,
        uint256 borrowAmount,
        uint256 minProfit,
        bytes calldata swapData
    ) external onlyOwner {
        bytes memory params = abi.encode(buyPool, sellPool, minProfit, swapData);
        // Kicks off the atomic sequence; Aave calls executeOperation() below.
        POOL.flashLoanSimple(address(this), borrowToken, borrowAmount, params, 0);

        // Anything left after the loan is repaid is pure profit -> owner.
        uint256 remaining = IERC20(borrowToken).balanceOf(address(this));
        if (remaining > 0) {
            IERC20(borrowToken).transfer(owner, remaining);
        }
    }

    /// @notice Aave V3 flash-loan callback. Runs inside the same transaction.
    function executeOperation(
        address asset,
        uint256 amount,
        uint256 premium,
        address initiator,
        bytes calldata params
    ) external returns (bool) {
        require(msg.sender == address(POOL), "Caller not Aave Pool");
        require(initiator == address(this), "Bad initiator");

        (address buyPool, address sellPool, uint256 minProfit, ) =
            abi.decode(params, (address, address, uint256, bytes));

        // Leg 1: quote(asset) -> base on the cheap pool.
        address baseToken = _otherToken(buyPool, asset);
        uint256 baseOut = _swapV2(buyPool, asset, amount);

        // Leg 2: base -> quote(asset) on the rich pool.
        _swapV2(sellPool, baseToken, baseOut);

        uint256 amountOwed = amount + premium;
        uint256 endBalance = IERC20(asset).balanceOf(address(this));

        // ---- THE ATOMIC PROFIT GUARANTEE ----
        // If the spread evaporated (a competitor front-ran a leg, reserves
        // moved, etc.), this reverts the whole transaction. Capital is never
        // at risk; the worst case is the gas for a reverted tx.
        require(endBalance >= amountOwed + minProfit, "Arbitrage Unprofitable: reverting");

        // Let Aave pull back principal + premium.
        IERC20(asset).approve(address(POOL), amountOwed);
        return true;
    }

    /// @dev Uniswap-V2 swap of `amountIn` of `tokenIn` through `pair`.
    function _swapV2(address pair, address tokenIn, uint256 amountIn) internal returns (uint256 amountOut) {
        (uint112 r0, uint112 r1, ) = IUniswapV2Pair(pair).getReserves();
        address t0 = IUniswapV2Pair(pair).token0();
        (uint256 reserveIn, uint256 reserveOut) =
            tokenIn == t0 ? (uint256(r0), uint256(r1)) : (uint256(r1), uint256(r0));

        // Constant product with the 0.30% fee (matches the off-chain math).
        uint256 amountInWithFee = amountIn * 997;
        amountOut = (amountInWithFee * reserveOut) / (reserveIn * 1000 + amountInWithFee);

        IERC20(tokenIn).transfer(pair, amountIn);
        (uint256 amount0Out, uint256 amount1Out) =
            tokenIn == t0 ? (uint256(0), amountOut) : (amountOut, uint256(0));
        IUniswapV2Pair(pair).swap(amount0Out, amount1Out, address(this), new bytes(0));
    }

    /// @dev Returns the non-`token` side of a V2 pair.
    function _otherToken(address pair, address token) internal view returns (address) {
        address t0 = IUniswapV2Pair(pair).token0();
        address t1 = IUniswapV2Pair(pair).token1();
        return token == t0 ? t1 : t0;
    }

    /// @notice Escape hatch to recover any stranded tokens.
    function rescue(address token) external onlyOwner {
        IERC20(token).transfer(owner, IERC20(token).balanceOf(address(this)));
    }
}
