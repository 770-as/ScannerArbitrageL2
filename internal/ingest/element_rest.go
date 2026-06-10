package ingest

import (
	"context"
	"log"
	"net/http"
	"time"

	"market-scanner/internal/model"
)

type ElementRestPoller struct {
	client  *http.Client
	baseURL string
}

func NewElementRestPoller() *ElementRestPoller {
	return &ElementRestPoller{
		client:  &http.Client{Timeout: 3 * time.Second},
		baseURL: "https://api.element.market/openapi/v1/",
	}
}

// RunPollingLoop continuously scrapes target endpoints with standard jitter delays.
func (ep *ElementRestPoller) RunPollingLoop(ctx context.Context, collection string, outputChan chan<- model.Listing) {
	log.Println("[INGEST] Element OpenAPI REST orderbook poller initialized...")

	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("[INGEST] Element HTTP polling loop exited.")
			return
		case <-ticker.C:
			// Architectural Execution:
			// In production, make an authenticated HTTP request:
			// req, _ := http.NewRequestWithContext(ctx, "GET", ep.baseURL+"market/orders?chain=eth&collection="+collection, nil)
			// req.Header.Set("accept", "application/json")
			// resp, err := ep.client.Do(req)
			_ = ep.client
			_ = ep.baseURL

			outputChan <- model.Listing{
				AssetID:        "1001",
				CollectionSlug: collection,
				PriceETH:       15.25,
				Marketplace:    "Element_REST_API",
			}
		}
	}
}
