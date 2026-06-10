package ingest

import (
	"context"
	"log"
	"time"

	"market-scanner/internal/model"
)

// StartBlurWSListener is the isolated execution worker for Blur's optimized
// order-book stream. Blur broadcasts book adjustments instantly; this worker
// keeps a persistent loop open and forwards each event to the central pipeline.
// The transport here is simulated so the rest of the engine stays exercisable.
func StartBlurWSListener(ctx context.Context, outputChan chan<- model.Listing) {
	log.Println("[INGEST] Blur Pro-Trader Streaming Engine online...")
	for {
		select {
		case <-ctx.Done():
			return
		default:
			// Simulating instant feed injection
			time.Sleep(1500 * time.Millisecond)
			outputChan <- model.Listing{
				AssetID:        "2204",
				CollectionSlug: "bored-ape-yacht-club",
				PriceETH:       15.10,
				Marketplace:    "Blur_WS_Stream",
			}
		}
	}
}
