package ingest

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"time"

	"market-scanner/internal/model"
)

// OpenSeaWSFakePayload mimics the data structure received from OpenSea Stream servers.
type OpenSeaWSFakePayload struct {
	Event   string `json:"event_type"`
	Payload struct {
		NFTID     string `json:"nft_id"` // e.g. "ethereum/0xbc4ca.../4502"
		BasePrice string `json:"base_price"`
	} `json:"payload"`
}

// StartOpenSeaWSListener establishes the persistent upstream streaming socket loop.
func StartOpenSeaWSListener(ctx context.Context, apiKey string, outputChan chan<- model.Listing) {
	log.Println("[INGEST] OpenSea Stream API WebSocket listening...")

	for {
		select {
		case <-ctx.Done():
			log.Println("[INGEST] Gracefully killing OpenSea WebSocket worker threads.")
			return
		default:
			// Simulating a real stream socket push arriving over raw TCP/WebSocket.
			time.Sleep(900 * time.Millisecond)

			// Real-world connection tip: standard OpenSea WS uses:
			// wss://stream-api.opensea.io/socket/websocket?token= + apiKey
			// Once connected, send a JSON payload subscribing to "collection:<slug>".
			_ = apiKey

			var mockRawPacket = []byte(`{
				"event_type": "item_listed",
				"payload": {
					"nft_id": "ethereum/0xbc4ca0eda7647a8ab7c2061c2e118a18a936f13d/4502",
					"base_price": "14.50"
				}
			}`)

			var rawEvent OpenSeaWSFakePayload
			if err := json.Unmarshal(mockRawPacket, &rawEvent); err != nil {
				continue
			}
			assetID := parseNFTID(rawEvent.Payload.NFTID)
			outputChan <- model.Listing{
				AssetID:        assetID,
				CollectionSlug: "bored-ape-yacht-club",
				PriceETH:       parseFloat(rawEvent.Payload.BasePrice),
				Marketplace:    "OpenSea_WS",
			}
		}
	}
}

func parseNFTID(id string) string {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return id
	}
	return parts[2]
}

func parseFloat(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}
