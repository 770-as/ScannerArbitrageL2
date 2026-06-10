package dex

import (
	"math"

	"market-scanner/internal/model"
)

// AaveFlashFee is the Aave V3 flash-loan premium (0.09%). The principal must be
// repaid as principal * (1 + AaveFlashFee) inside the same transaction.
const AaveFlashFee = 0.0009

// OptimalArb is Step 3: it solves, in closed form, for the amount of the QUOTE
// token to flash-borrow that maximizes profit on the cycle
//
//	borrow quote -> buy base on buyPool -> sell base on sellPool -> repay quote.
//
// Derivation (Uniswap V2, fee factor f = 1 - SwapFee):
//
//	Leg A (quote->base on buyPool, reserves raIn=quote, raOut=base):
//	    base_out(x) = f*raOut*x / (raIn + f*x)
//	Leg B (base->quote on sellPool, reserves rbIn=base, rbOut=quote):
//	    quote_out(y) = f*rbOut*y / (rbIn + f*y)
//
//	Composing the two legs collapses to a single rational function:
//	    z(x) = C*x / (D + E*x),  with
//	        C = f^2 * rbOut * raOut
//	        D = raIn * rbIn
//	        E = f * (rbIn + f*raOut)
//
//	Net profit with a linear repayment cost m = (1 + AaveFlashFee):
//	    P(x) = z(x) - m*x - gas
//	    P'(x) = C*D / (D + E*x)^2 - m = 0
//	=>  (D + E*x)^2 = C*D / m
//	=>  x* = ( sqrt(C*D / m) - D ) / E
//
// x* > 0 only when f*sqrt(raIn*raOut*rbIn*rbOut) > sqrt(m)*raIn*rbIn, i.e. the
// cross-pool price gap is wide enough to overcome fees. gas shifts P down but
// not the optimal x*, so it only affects the profitability gate.
func OptimalArb(buyPool, sellPool model.Pool, fee, flashFee, gas float64) model.ArbResult {
	res := model.ArbResult{
		BuyExchange:  buyPool.Exchange,
		SellExchange: sellPool.Exchange,
		Pair:         buyPool.Pair,
		GasCost:      gas,
	}

	f := 1 - fee
	m := 1 + flashFee

	raIn, raOut := buyPool.Reserve1, buyPool.Reserve0   // quote in, base out
	rbIn, rbOut := sellPool.Reserve0, sellPool.Reserve1 // base in, quote out
	if raIn <= 0 || raOut <= 0 || rbIn <= 0 || rbOut <= 0 {
		return res
	}

	C := f * f * rbOut * raOut
	D := raIn * rbIn
	E := f * (rbIn + f*raOut)
	if E <= 0 {
		return res
	}

	x := (math.Sqrt(C*D/m) - D) / E
	if x <= 0 || math.IsNaN(x) {
		return res
	}

	z := C * x / (D + E*x) // gross quote returned
	repay := x * m
	res.BorrowAmount = x
	res.GrossReturn = z
	res.Repay = repay
	res.NetProfit = z - repay - gas
	res.Profitable = res.NetProfit > 0
	return res
}

// NetProfitAt evaluates the realized net profit for an arbitrary borrow amount x
// on the same cycle. Used for diagnostics and by the optimizer's unit test to
// confirm x* is the true maximum.
func NetProfitAt(buyPool, sellPool model.Pool, x, fee, flashFee, gas float64) float64 {
	if x <= 0 {
		return -gas
	}
	baseOut := GetAmountOut(x, buyPool.Reserve1, buyPool.Reserve0, fee)
	quoteOut := GetAmountOut(baseOut, sellPool.Reserve0, sellPool.Reserve1, fee)
	return quoteOut - x*(1+flashFee) - gas
}

// EvaluateArb tries both directions across the two pools and returns the more
// profitable UNCONSTRAINED plan. Kept for the math unit tests; production code
// should use PlanBest, which also applies the capital and competition limits.
func EvaluateArb(a, b model.Pool, fee, flashFee, gas float64) model.ArbResult {
	buyOnA := OptimalArb(a, b, fee, flashFee, gas) // buy base on A, sell on B
	buyOnB := OptimalArb(b, a, fee, flashFee, gas) // buy base on B, sell on A
	if buyOnB.NetProfit > buyOnA.NetProfit {
		return buyOnB
	}
	return buyOnA
}

// boundBorrow applies Constraint A. The calculus optimum x* is only reachable if
// the pool is deep enough and the opportunity is big enough to absorb it. We cap
// the borrow at (a) a fraction of the buy pool's input reserve to keep slippage
// sane, and (b) the size of the actual opportunity (e.g. a victim's notional or
// a borrower's debt). You can never arbitrage more than the opportunity gives.
func boundBorrow(xStar float64, buyPool model.Pool, p Params) (float64, string) {
	x := xStar
	cappedBy := "optimum"
	if p.MaxPoolFraction > 0 {
		depthCap := p.MaxPoolFraction * buyPool.Reserve1 // input leg is the quote reserve
		if depthCap < x {
			x = depthCap
			cappedBy = "liquidity-depth"
		}
	}
	if p.MaxBorrowUSD > 0 && p.MaxBorrowUSD < x {
		x = p.MaxBorrowUSD
		cappedBy = "opportunity-size"
	}
	return x, cappedBy
}

// PlanDirection produces a fully constrained, competition-aware plan for buying
// the base token on buyPool and selling it on sellPool. It (1) finds the
// unconstrained optimum, (2) caps it to what is actually executable, (3)
// recomputes the realized P&L at the capped size, and (4) scores it for the
// latency war via win probability and expected value.
func PlanDirection(buyPool, sellPool model.Pool, p Params) model.ArbResult {
	res := OptimalArb(buyPool, sellPool, p.SwapFee, p.FlashFee, p.GasUSD)
	res.UncappedBorrow = res.BorrowAmount
	if res.BorrowAmount <= 0 {
		return res
	}

	// (A) Cap to executable size, then recompute realized profit exactly.
	x, cappedBy := boundBorrow(res.BorrowAmount, buyPool, p)
	res.BorrowAmount = x
	res.CappedBy = cappedBy

	baseOut := GetAmountOut(x, buyPool.Reserve1, buyPool.Reserve0, p.SwapFee)
	quoteOut := GetAmountOut(baseOut, sellPool.Reserve0, sellPool.Reserve1, p.SwapFee)
	res.GrossReturn = quoteOut
	res.Repay = x * (1 + p.FlashFee)
	res.NetProfit = quoteOut - res.Repay - p.GasUSD
	res.Profitable = res.NetProfit > 0

	// (B) Score against the competition.
	res.WinProbability = WinProbability(res.NetProfit, p)
	res.Contested = res.NetProfit >= p.ContestThresholdUSD
	res.ExpectedValue = ExpectedValue(res.NetProfit, res.WinProbability, p.GasUSD)
	return res
}

// PlanBest evaluates both directions and returns the plan with the higher
// EXPECTED value (not raw profit) — the correct objective once the latency war
// is priced in.
func PlanBest(a, b model.Pool, p Params) model.ArbResult {
	r1 := PlanDirection(a, b, p)
	r2 := PlanDirection(b, a, p)
	if r2.ExpectedValue > r1.ExpectedValue {
		return r2
	}
	return r1
}
