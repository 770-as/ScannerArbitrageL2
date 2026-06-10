package dex

import (
	"context"
	"log"
	"math/rand"
	"time"

	"market-scanner/internal/model"
)

// StartReserveStream is Step 1: the raw reserve stream. In production it keeps
// persistent per-block WebSocket reads of each pool's (reserve0, reserve1). Here
// it seeds a watchlist that follows Rule 1 — several long-tail USDC pools (UNI,
// LINK, plus an ecosystem token) carrying a STANDING cross-DEX imbalance because
// the big bots ignore them, alongside one dominated major (WETH/USDC) that the
// engine will deliberately skip. Long-tail quotes are USDC so the borrow token
// matches the network's quote asset.
func StartReserveStream(ctx context.Context, out chan<- model.Pool) {
	log.Println("[STREAM] Reserve WebSocket loops established; focusing on long-tail USDC pools.")

	// Standing imbalances: Uniswap is priced below SushiSwap on each long-tail
	// pair, an open arb the majors don't bother sniping.
	pools := []model.Pool{
		// UNI/USDC  (~$8.00 vs ~$8.20)
		{Exchange: "UniswapV2", Pair: "UNI/USDC", Address: "0x1d42064Fc4Beb5F8aAF85F4617AE8b3b5B8Bd801", Reserve0: 600_000, Reserve1: 4_800_000},
		{Exchange: "SushiSwap", Pair: "UNI/USDC", Address: "0xDafd66636E2561b0284EDdE37e42d192F2844D40", Reserve0: 500_000, Reserve1: 4_100_000},
		// LINK/USDC (~$15.00 vs ~$15.25)
		{Exchange: "UniswapV2", Pair: "LINK/USDC", Address: "0x88D97d199b9ED37C29D846d00D443dE980832a22", Reserve0: 200_000, Reserve1: 3_000_000},
		{Exchange: "SushiSwap", Pair: "LINK/USDC", Address: "0xC40D16476380e4037e6b1A2594cAF6a6cc8Da967", Reserve0: 180_000, Reserve1: 2_745_000},
		// AERO/USDC ecosystem token (~$1.20 vs ~$1.22)
		{Exchange: "UniswapV2", Pair: "AERO/USDC", Address: "0x7f9DA9F9C9C8E2B6f0d6E8F0a2c4e1B3a5C7D9E1", Reserve0: 800_000, Reserve1: 960_000},
		{Exchange: "SushiSwap", Pair: "AERO/USDC", Address: "0x9aB3c2D4E5F60718293A4b5C6d7E8f90A1B2c3D4", Reserve0: 750_000, Reserve1: 915_000},
		// Dominated major, kept aligned; the engine will SKIP it (Rule 1).
		{Exchange: "UniswapV2", Pair: "WETH/USDC", Address: "0xB4e16d0168e52d35CaCD2c6185b44281Ec28C9Dc", Reserve0: 1_000, Reserve1: 3_000_000},
		{Exchange: "SushiSwap", Pair: "WETH/USDC", Address: "0x397FF1542f962076d0BFE58eA045FfA2d347ACa0", Reserve0: 1_200, Reserve1: 3_600_000},
	}

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	for _, p := range pools {
		select {
		case out <- p:
		case <-ctx.Done():
			return
		}
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("[STREAM] Reserve stream closed.")
			return
		case <-ticker.C:
			for i := range pools {
				// Small independent drift; long-tail imbalances persist because
				// no one is racing to close them.
				drift := 1 + (rng.Float64()-0.5)*0.002
				pools[i].Reserve0 *= drift
				select {
				case out <- pools[i]:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}
