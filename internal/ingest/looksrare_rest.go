package ingest

import (
	"context"
	"log"
	"time"

	"market-scanner/internal/model"
)

// StartLooksRareRESTPoller is the REST orderbook scraper worker for LooksRare.
// It periodically snapshots the collection's active asks and forwards each one
// to the central pipeline. The HTTP call is simulated here so the engine stays
// exercisable without live credentials.
func StartLooksRareRESTPoller(ctx context.Context, collection string, outputChan chan<- model.Listing) {
	log.Println("[INGEST] LooksRare REST orderbook scraper online...")

	ticker := time.NewTicker(12 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("[INGEST] LooksRare polling loop exited.")
			return
		case <-ticker.C:
			outputChan <- model.Listing{
				AssetID:        "1001",
				CollectionSlug: collection,
				PriceETH:       16.10,
				Marketplace:    "LooksRare_REST_API",
			}
		}
	}
}
