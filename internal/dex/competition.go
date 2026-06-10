package dex

import "math"

// This file models Constraint B: the latency war. The moment an opportunity is
// large and obvious, MEV bots on co-located C++ infrastructure will win the
// inclusion race against a Go script every time. So raw profit is the wrong
// objective — we optimize EXPECTED value, where the probability of actually
// landing the trade collapses as the prize grows past the threshold that draws
// in those specialized competitors.

// Params bundles every economic and adversarial input the planner needs.
type Params struct {
	// Economics
	SwapFee  float64 // per-swap LP fee (e.g. SwapFee = 0.003)
	FlashFee float64 // flash-loan premium (e.g. AaveFlashFee = 0.0009)
	GasUSD   float64 // estimated tx cost in the quote token

	// Constraint A — capital / liquidity
	MaxPoolFraction float64 // never push more than this fraction of the input reserve
	MaxBorrowUSD    float64 // hard cap from the opportunity size (debt / victim notional); 0 = none

	// Constraint B — competition / latency
	ContestThresholdUSD float64 // net profit above which advanced bots reliably compete
	LatencyFloor        float64 // our win chance on a hotly-contested opp (slow Go bot ~0.03)
	UncontestedWinProb  float64 // our win chance on a sub-radar opp (~0.85)
}

// DefaultParams returns sensible starting values for a beginner L2 bot. gasUSD
// and the opportunity cap are supplied per-evaluation by the caller.
func DefaultParams(gasUSD float64) Params {
	return Params{
		SwapFee:             SwapFee,
		FlashFee:            AaveFlashFee,
		GasUSD:              gasUSD,
		MaxPoolFraction:     0.10,   // keep single-leg price impact modest
		MaxBorrowUSD:        0,      // set per-opportunity by the caller
		ContestThresholdUSD: 5000.0, // the "obvious $5k gap" the pros pounce on
		LatencyFloor:        0.03,
		UncontestedWinProb:  0.85,
	}
}

// WinProbability estimates the chance our bot actually lands the trade given its
// net profit. It is a logistic that sits near UncontestedWinProb while the prize
// is well below ContestThresholdUSD (the pros ignore dust), then decays toward
// LatencyFloor as the prize grows large and obvious.
func WinProbability(netProfit float64, p Params) float64 {
	if netProfit <= 0 {
		return 0
	}
	t := p.ContestThresholdUSD
	if t <= 0 {
		t = 1
	}
	scale := t / 4 // controls how sharply competition ramps in around the threshold
	sig := 1.0 / (1.0 + math.Exp((netProfit-t)/scale))
	return p.LatencyFloor + (p.UncontestedWinProb-p.LatencyFloor)*sig
}

// ExpectedValue is the risk-adjusted payoff. A lost race on an L2 typically means
// our tx reverts or is dropped, so the downside is the (tiny) gas cost.
func ExpectedValue(netProfit, winProb, gasUSD float64) float64 {
	if netProfit <= 0 {
		return netProfit
	}
	return winProb*netProfit - (1-winProb)*gasUSD
}
