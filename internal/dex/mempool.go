package dex

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"time"

	"market-scanner/internal/model"
)

// StartMempoolWatcher is the front-half of Step 2: it surfaces pending swaps that
// will move a pool's price. In production it subscribes to a pending-tx / private
// order-flow feed and decodes router swaps. Here it injects small victim swaps,
// mostly on long-tail pools (Rule 1) plus the occasional major so the engine can
// demonstrate skipping a bot-dominated market.
func StartMempoolWatcher(ctx context.Context, out chan<- model.PendingSwap) {
	log.Println("[MEMPOOL] Pending-tx listener armed; watching long-tail order flow.")

	select {
	case <-time.After(2 * time.Second):
	case <-ctx.Done():
		return
	}

	// Base victim templates (small sizes => low-margin, blob-cheap trades).
	victims := []model.PendingSwap{
		{Exchange: "UniswapV2", Pair: "UNI/USDC", AmountIn: 900, SellBase: true},
		{Exchange: "UniswapV2", Pair: "LINK/USDC", AmountIn: 350, SellBase: true},
		{Exchange: "UniswapV2", Pair: "AERO/USDC", AmountIn: 5000, SellBase: true},
		{Exchange: "UniswapV2", Pair: "WETH/USDC", AmountIn: 60, SellBase: true}, // dominated -> skipped
	}

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	i := 0
	for {
		select {
		case <-ctx.Done():
			log.Println("[MEMPOOL] Listener stopped.")
			return
		case <-ticker.C:
			tmpl := victims[i%len(victims)]
			i++
			sw := tmpl
			sw.AmountIn = tmpl.AmountIn * (0.85 + rng.Float64()*0.3) // +/-15%
			sw.TxHash = fmt.Sprintf("0xVICTIM%06x", rng.Intn(0xFFFFFF))

			log.Printf("[MEMPOOL] Pending swap %s: sell %.0f on %s (%s, %s)",
				sw.TxHash, sw.AmountIn, sw.Pair, sw.Exchange, PairTier(sw.Pair))
			select {
			case out <- sw:
			case <-ctx.Done():
				return
			}
		}
	}
}
