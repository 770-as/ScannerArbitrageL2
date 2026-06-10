package dex

import (
	"testing"

	"market-scanner/internal/model"
)

// TestWinProbabilityDecreasing confirms Constraint B: the bigger and more
// obvious the prize, the lower our chance of winning the inclusion race.
func TestWinProbabilityDecreasing(t *testing.T) {
	p := DefaultParams(0.01)

	small := WinProbability(100, p)   // sub-radar
	medium := WinProbability(5000, p) // right at the threshold
	large := WinProbability(50000, p) // obvious whale gap

	if !(small > medium && medium > large) {
		t.Fatalf("win prob must decrease with size: small=%.3f medium=%.3f large=%.3f", small, medium, large)
	}
	if small < 0.6 {
		t.Fatalf("a tiny opportunity should be highly winnable, got %.3f", small)
	}
	if large > 0.15 {
		t.Fatalf("a huge obvious opportunity should be mostly lost to faster bots, got %.3f", large)
	}
}

// TestBorrowCappedByOpportunity confirms Constraint A: you cannot borrow more
// than the opportunity is worth, even if the math optimum is larger.
func TestBorrowCappedByOpportunity(t *testing.T) {
	buy := model.Pool{Exchange: "UniswapV2", Pair: "WETH/USDC", Reserve0: 1100, Reserve1: 3_190_000}  // 2900
	sell := model.Pool{Exchange: "SushiSwap", Pair: "WETH/USDC", Reserve0: 1000, Reserve1: 3_000_000} // 3000

	p := DefaultParams(25)
	p.MaxPoolFraction = 0 // isolate the opportunity cap
	p.MaxBorrowUSD = 1000

	res := PlanDirection(buy, sell, p)
	if res.UncappedBorrow <= p.MaxBorrowUSD {
		t.Fatalf("test needs an optimum above the cap; got uncapped=%.2f", res.UncappedBorrow)
	}
	if res.CappedBy != "opportunity-size" || res.BorrowAmount != 1000 {
		t.Fatalf("expected opportunity-size cap at 1000, got %.2f via %q", res.BorrowAmount, res.CappedBy)
	}
}

// TestBorrowCappedByDepth confirms the liquidity-depth guard binds when the pool
// is too shallow to absorb the optimal size.
func TestBorrowCappedByDepth(t *testing.T) {
	buy := model.Pool{Exchange: "UniswapV2", Pair: "WETH/USDC", Reserve0: 1100, Reserve1: 3_190_000}
	sell := model.Pool{Exchange: "SushiSwap", Pair: "WETH/USDC", Reserve0: 1000, Reserve1: 3_000_000}

	p := DefaultParams(25)
	p.MaxPoolFraction = 0.0001 // 0.01% of the quote reserve
	p.MaxBorrowUSD = 0

	res := PlanDirection(buy, sell, p)
	want := p.MaxPoolFraction * buy.Reserve1
	if res.CappedBy != "liquidity-depth" || res.BorrowAmount != want {
		t.Fatalf("expected liquidity-depth cap at %.2f, got %.2f via %q", want, res.BorrowAmount, res.CappedBy)
	}
}

// TestPlanYieldsContested confirms a large, obvious gap is flagged contested with
// a low win probability — the engine should plan to cede it.
func TestPlanYieldsContested(t *testing.T) {
	buy := model.Pool{Exchange: "UniswapV2", Pair: "WETH/USDC", Reserve0: 10_000, Reserve1: 28_000_000}  // 2800
	sell := model.Pool{Exchange: "SushiSwap", Pair: "WETH/USDC", Reserve0: 10_000, Reserve1: 32_000_000} // 3200

	p := DefaultParams(0.002)
	p.MaxPoolFraction = 0 // let the full optimum through to expose the contest
	p.MaxBorrowUSD = 0

	res := PlanDirection(buy, sell, p)
	if !res.Profitable {
		t.Fatalf("scenario should be nominally profitable, net=%.2f", res.NetProfit)
	}
	if res.NetProfit < p.ContestThresholdUSD {
		t.Fatalf("scenario should exceed contest threshold, net=%.2f", res.NetProfit)
	}
	if !res.Contested {
		t.Fatalf("large gap must be flagged contested")
	}
	if res.WinProbability > 0.15 {
		t.Fatalf("contested gap should have low win prob, got %.3f", res.WinProbability)
	}
	t.Logf("contested: net=$%.0f win=%.1f%% EV=$%.0f", res.NetProfit, res.WinProbability*100, res.ExpectedValue)
}
