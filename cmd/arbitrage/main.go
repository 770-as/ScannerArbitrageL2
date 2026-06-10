// Command arbitrage runs the cross-DEX flash-loan arbitrage strategy end to end:
//
//	Step 1  Stream raw pool reserves over per-block WebSocket loops.
//	Step 2  Watch the mempool for a price-moving victim swap and simulate the
//	        skewed pool state with the constant-product (x*y=k) formula.
//	Step 3  Solve in closed form for the profit-maximizing flash-borrow size.
//	Step 4  Build the atomic execution bundle and submit it to an MEV relay.
//
// All transports are simulated so the full decision pipeline is runnable
// offline; the math (Steps 2 & 3) and the bundle encoding (Step 4) are real.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"market-scanner/internal/dex"
	"market-scanner/internal/model"
)

// envFloat reads a float64 from an env var, returning def when unset/invalid.
func envFloat(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

// envBool reads a boolean from an env var, returning def when unset/invalid.
// Accepts 1/0, true/false, yes/no, on/off.
func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "":
		return def
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

// executorAddr is the DynamicExecutor deployment. In production this differs per
// network; point it at your per-chain deployment via the ARB_EXECUTOR env var.
const executorAddr = "0x00000000000000000000000000000000DEAdEXEC"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Pick the target chain. Default to a cheap, high-activity L2 (Base) so a
	// beginner bot never burns mainnet-sized gas. NEVER default to Ethereum.
	netName := os.Getenv("ARB_NETWORK")
	if netName == "" {
		netName = dex.DefaultNetworkName
	}
	net, ok := dex.NetworkByName(netName)
	if !ok {
		log.Fatalf("unknown network %q; supported: %v", netName, dex.SupportedNetworks())
	}
	executor := executorAddr
	if v := os.Getenv("ARB_EXECUTOR"); v != "" {
		executor = v
	}

	// Rule 3: route privately by default to hide trade params from copycats.
	private := envBool("ARB_PRIVATE", true)
	sub := dex.ResolveSubmission(net, private, os.Getenv("ARB_BUILDER_URL"))

	fmt.Println("=================================================================")
	fmt.Println("CROSS-DEX FLASH-LOAN ARBITRAGE ENGINE (long-tail hunter)         ")
	fmt.Println("=================================================================")
	fmt.Printf("Network:   %s (chainID %d)%s\n", net.Name, net.ChainID, l2Badge(net))
	fmt.Printf("Gas/tx:    ~$%.4f (blob/EIP-4844)  |  Aave V3 Pool: %s\n", net.GasCostUSD, net.AaveV3Pool)
	fmt.Printf("Submit:    %s [%s]\n", sub.URL, submitLabel(sub))
	fmt.Printf("Focus:     long-tail USDC pools (dominated majors are skipped)\n")
	if !net.IsL2() {
		log.Printf("[WARN] Running on Ethereum Mainnet (~$%.0f/tx). Prefer an L2 (%v) for a beginner bot.",
			net.GasCostUSD, dex.SupportedNetworks())
	}
	if private && sub.IsPlaceholder {
		log.Printf("[WARN] ARB_PRIVATE is on but no builder configured; using a PLACEHOLDER endpoint. Set ARB_BUILDER_URL to a real private builder/Protect relay.")
	}
	if !private {
		log.Printf("[WARN] Private routing OFF: trades go to the PUBLIC mempool and can be frontrun by copycats (Rule 3).")
	}

	poolUpdates := make(chan model.Pool, 64)
	pendingSwaps := make(chan model.PendingSwap, 64)

	var wg sync.WaitGroup

	// Step 1: reserve stream.
	wg.Add(1)
	go func() {
		defer wg.Done()
		dex.StartReserveStream(ctx, poolUpdates)
	}()

	// Step 2 (front): mempool watcher.
	wg.Add(1)
	go func() {
		defer wg.Done()
		dex.StartMempoolWatcher(ctx, pendingSwaps)
	}()

	// Single owner of pool state => no shared-memory races.
	wg.Add(1)
	go func() {
		defer wg.Done()
		runEvaluator(ctx, net, executor, sub, poolUpdates, pendingSwaps)
	}()

	<-ctx.Done()
	log.Println("[SYSTEM] Shutdown signal received; draining workers...")
	wg.Wait()
	log.Println("[SYSTEM] Arbitrage engine offline.")
}

func l2Badge(n dex.Network) string {
	if n.IsL2() {
		return "  [L2 - low risk]"
	}
	return "  [MAINNET - high gas]"
}

func submitLabel(s dex.Submission) string {
	switch {
	case s.Private && s.IsPlaceholder:
		return "PRIVATE (placeholder)"
	case s.Private:
		return "PRIVATE builder"
	default:
		return "PUBLIC mempool"
	}
}

// poolKey scopes the in-memory book per exchange AND pair so multiple long-tail
// markets can be tracked at once.
func poolKey(exchange, pair string) string { return exchange + "|" + pair }

// runEvaluator owns the in-memory pool book and reacts to mempool events.
func runEvaluator(ctx context.Context, net dex.Network, executor string, sub dex.Submission, poolUpdates <-chan model.Pool, pendingSwaps <-chan model.PendingSwap) {
	pools := make(map[string]model.Pool)
	var block uint64 = 21_000_000

	for {
		select {
		case <-ctx.Done():
			return
		case p := <-poolUpdates:
			pools[poolKey(p.Exchange, p.Pair)] = p
			block++
		case sw := <-pendingSwaps:
			evaluatePending(ctx, net, executor, sub, pools, sw, block)
		}
	}
}

// evaluatePending performs Steps 2 (simulation), 3 (optimization) and 4
// (execution) for a single detected victim swap.
func evaluatePending(ctx context.Context, net dex.Network, executor string, sub dex.Submission, pools map[string]model.Pool, sw model.PendingSwap, block uint64) {
	// Rule 1: hunt the long tail. Cede the bot-saturated majors outright — we
	// can't win the inclusion race there and imbalances close in milliseconds.
	if !dex.IsLongTail(sw.Pair) {
		log.Printf("[SKIP] %s is a dominated major (institutional bots own it); hunting long-tail pools instead.", sw.Pair)
		return
	}

	target, ok := pools[poolKey(sw.Exchange, sw.Pair)]
	if !ok {
		return
	}

	// Step 2: simulate how the victim's swap skews the target pool.
	skewed := dex.ApplyVictimSwap(target, sw, dex.SwapFee)
	log.Printf("[SIM] %s %s price %.2f -> %.2f after victim swap (impact %.2f%%)",
		target.Exchange, target.Pair, target.Price(), skewed.Price(),
		dex.PriceImpact(target, sw.AmountIn, sw.SellBase, dex.SwapFee)*100)

	// Constraint A: you can never arbitrage more than the opportunity itself.
	// The realizable size of a back-run is bounded by the victim's notional, so
	// that becomes the hard borrow cap (in quote/USDC terms).
	params := dex.DefaultParams(net.GasCostUSD)
	params.MaxBorrowUSD = sw.AmountIn * target.Price() // victim notional in USDC
	if v := envFloat("ARB_MAX_BORROW_USD", 0); v > 0 {
		params.MaxBorrowUSD = v
	}
	if v := envFloat("ARB_CONTEST_THRESHOLD", 0); v > 0 {
		params.ContestThresholdUSD = v
	}

	// Rule 2: blob-cheap gas means tiny edges are still worth firing. Only this
	// small absolute floor (default $0.25) gates a trade, so $0.50-$2 runs pass.
	minNetUSD := envFloat("ARB_MIN_NET_USD", 0.25)

	// Compare the skewed pool against every other venue trading the same pair.
	for _, other := range pools {
		if other.Exchange == sw.Exchange || other.Pair != target.Pair {
			continue
		}

		// Step 3: constrained, competition-aware plan (Constraints A + B).
		res := dex.PlanBest(skewed, other, params)
		spread := other.Price() - skewed.Price()
		if spread < 0 {
			spread = -spread
		}
		log.Printf("[EVAL] %s(%.2f) vs %s(%.2f) | spread $%.2f | borrow %.0f/%.0f USDC (%s) | net $%.2f | win %.0f%% | EV $%.2f",
			skewed.Exchange, skewed.Price(), other.Exchange, other.Price(), spread,
			res.BorrowAmount, res.UncappedBorrow, res.CappedBy,
			res.NetProfit, res.WinProbability*100, res.ExpectedValue)

		if !res.Profitable || res.ExpectedValue <= 0 {
			continue
		}

		// Rule 2 floor: ignore dust below the configured absolute net profit.
		if res.NetProfit < minNetUSD {
			log.Printf("[SKIP] net $%.2f below floor $%.2f (dust).", res.NetProfit, minNetUSD)
			continue
		}

		// Constraint B: cede large/obvious gaps to faster co-located bots. We
		// would lose that inclusion race, so spending gas on it is -EV in
		// expectation; we hunt the sub-radar "sweet spot" instead.
		if res.Contested {
			log.Printf("[YIELD] $%.0f profit is above the $%.0f contest threshold (win ~%.0f%%); ceding to lower-latency competitors.",
				res.NetProfit, params.ContestThresholdUSD, res.WinProbability*100)
			continue
		}

		// Step 4: build and submit the ATOMIC bundle on the selected network.
		// The minProfit floor (a fraction of expected net) is enforced on-chain:
		// if the edge isn't there at the final step, the contract reverts the
		// whole tx and we lose only gas, never trading capital.
		guard := envFloat("ARB_MIN_PROFIT_BPS", 5000) / 10000.0 // default 50%
		minProfitUSD := res.NetProfit * guard

		buyPool, sellPool := skewed.Address, other.Address
		if res.BuyExchange == other.Exchange {
			buyPool, sellPool = other.Address, skewed.Address
		}
		cfg := dex.ExecConfig{
			Executor:     executor,
			MinProfitUSD: minProfitUSD,
			SubmitURL:    sub.URL,
			Private:      sub.Private,
		}
		bundle := dex.BuildBundle(res, net, cfg, buyPool, sellPool, block+1)

		fmt.Printf("\n[ARBITRAGE EXECUTION] block %d (atomic, revert-on-loss)\n", block+1)
		fmt.Printf("   Pair %-10s (%s)  Buy on %-10s  Sell on %-10s\n",
			target.Pair, dex.PairTier(target.Pair), res.BuyExchange, res.SellExchange)
		fmt.Printf("   Borrow %.0f USDC (capped by %s) | net $%.2f | minProfit floor $%.2f | win ~%.0f%% | EV $%.2f\n",
			res.BorrowAmount, res.CappedBy, res.NetProfit, minProfitUSD, res.WinProbability*100, res.ExpectedValue)
		fmt.Printf("   Route: %s [%s]\n", sub.URL, submitLabel(sub))
		if err := dex.SubmitToRelay(ctx, bundle); err != nil {
			log.Printf("[RELAY] submit failed: %v", err)
		}
	}
}
