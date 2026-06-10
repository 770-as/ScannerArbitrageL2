package dex

import (
	"testing"

	"market-scanner/internal/model"
)

// TestOptimalArbIsMaximum confirms the calculus-derived x* beats every nearby
// borrow size: a brute-force scan must not find a more profitable amount.
func TestOptimalArbIsMaximum(t *testing.T) {
	// Buy pool is cheap (price 2900), sell pool is rich (price 3000).
	buy := model.Pool{Exchange: "UniswapV2", Pair: "WETH/USDC", Reserve0: 1100, Reserve1: 3_190_000}  // 2900
	sell := model.Pool{Exchange: "SushiSwap", Pair: "WETH/USDC", Reserve0: 1000, Reserve1: 3_000_000} // 3000

	const fee, flashFee, gas = SwapFee, AaveFlashFee, 25.0

	res := OptimalArb(buy, sell, fee, flashFee, gas)
	if !res.Profitable {
		t.Fatalf("expected a profitable arb, got net %.4f", res.NetProfit)
	}

	// Closed-form profit must equal the simulated profit at x*.
	sim := NetProfitAt(buy, sell, res.BorrowAmount, fee, flashFee, gas)
	if diff := abs(sim - res.NetProfit); diff > 1e-6 {
		t.Fatalf("closed-form vs simulated mismatch: %.6f vs %.6f (diff %.2e)", res.NetProfit, sim, diff)
	}

	// Brute-force scan: no x within a wide window should beat x*.
	best := res.NetProfit
	for x := 1.0; x <= 4*res.BorrowAmount; x += res.BorrowAmount / 500 {
		if p := NetProfitAt(buy, sell, x, fee, flashFee, gas); p > best+1e-6 {
			t.Fatalf("scan found x=%.2f with profit %.4f > optimum %.4f at x*=%.2f",
				x, p, best, res.BorrowAmount)
		}
	}
	t.Logf("x*=%.2f USDC, net profit=%.2f USDC", res.BorrowAmount, res.NetProfit)
}

// TestNoArbWhenAligned ensures equal-priced pools yield no opportunity (the fee
// barrier must not be crossed by noise).
func TestNoArbWhenAligned(t *testing.T) {
	a := model.Pool{Exchange: "UniswapV2", Reserve0: 1000, Reserve1: 3_000_000}
	b := model.Pool{Exchange: "SushiSwap", Reserve0: 1000, Reserve1: 3_000_000}
	if res := EvaluateArb(a, b, SwapFee, AaveFlashFee, 25.0); res.Profitable {
		t.Fatalf("aligned pools should not be profitable, got net %.4f at x=%.2f", res.NetProfit, res.BorrowAmount)
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
