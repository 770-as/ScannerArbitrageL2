// Package dex implements the off-chain brain of the cross-DEX flash-loan
// arbitrage strategy: it streams pool reserves, watches the mempool for
// price-moving victim swaps, runs constant-product simulations, solves for the
// profit-maximizing borrow size, and emits an atomic execution bundle for an
// MEV relay.
package dex

import "market-scanner/internal/model"

// SwapFee is the standard Uniswap-V2-style LP fee retained on every swap (0.30%).
const SwapFee = 0.003

// GetAmountOut is the Uniswap V2 constant-product output amount for a swap.
//
// It is the closed form of x*y = k with the LP fee applied to the input:
//
//	amountInWithFee = amountIn * (1 - fee)
//	amountOut       = (amountInWithFee * reserveOut) / (reserveIn + amountInWithFee)
//
// reserveIn/reserveOut are the reserves of the token being sold / bought.
func GetAmountOut(amountIn, reserveIn, reserveOut, fee float64) float64 {
	if amountIn <= 0 || reserveIn <= 0 || reserveOut <= 0 {
		return 0
	}
	amountInWithFee := amountIn * (1 - fee)
	return (amountInWithFee * reserveOut) / (reserveIn + amountInWithFee)
}

// PriceImpact returns the fractional price move a swap of amountIn (selling the
// base token when sellBase is true) would cause on the pool, in [0,1).
func PriceImpact(p model.Pool, amountIn float64, sellBase bool, fee float64) float64 {
	before := p.Price()
	after := ApplyVictimSwap(p, model.PendingSwap{AmountIn: amountIn, SellBase: sellBase}, fee).Price()
	if before == 0 {
		return 0
	}
	d := (after - before) / before
	if d < 0 {
		return -d
	}
	return d
}

// ApplyVictimSwap returns the pool reserves AFTER a pending swap executes. This
// is how the bot predicts the skewed state a victim's mempool trade will create,
// so it can back-run it in the very next transaction of the same block.
func ApplyVictimSwap(p model.Pool, sw model.PendingSwap, fee float64) model.Pool {
	np := p
	if sw.SellBase {
		// Selling base (token0) into the pool: reserve0 grows, reserve1 shrinks,
		// base price (reserve1/reserve0) falls.
		out := GetAmountOut(sw.AmountIn, p.Reserve0, p.Reserve1, fee)
		np.Reserve0 = p.Reserve0 + sw.AmountIn
		np.Reserve1 = p.Reserve1 - out
	} else {
		// Buying base with quote (token1 -> token0): reserve1 grows, reserve0
		// shrinks, base price rises.
		out := GetAmountOut(sw.AmountIn, p.Reserve1, p.Reserve0, fee)
		np.Reserve1 = p.Reserve1 + sw.AmountIn
		np.Reserve0 = p.Reserve0 - out
	}
	if np.Reserve0 < 0 {
		np.Reserve0 = 0
	}
	if np.Reserve1 < 0 {
		np.Reserve1 = 0
	}
	return np
}
