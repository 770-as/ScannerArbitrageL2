package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"market-scanner/internal/engine"
	"market-scanner/internal/ingest"
	"market-scanner/internal/model"
)

func main() {
	// 1. Establish central process context management for clean shutdown triggers
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	fmt.Println("=================================================================")
	fmt.Println("LAUNCHING MULTI-MARKETPLACE ALGORITHMIC AGGREGATION ENGINE       ")
	fmt.Println("=================================================================")

	// 2. Initialize our fast evaluation structure inside RAM
	evaluator := engine.NewPriceEvaluator()
	evaluator.UpdateGlobalFloor("bored-ape-yacht-club", 15.0)
	evaluator.LoadStaticMetadata("4502", model.AssetTraits{
		AssetID:     "4502",
		RarityScore: 98.7,
		TierFloor:   40.0, // High-tier target parameter
	})

	// 3. Central Channel Pipeline (All data sources merge here)
	listingPipeline := make(chan model.Listing, 500)

	// 4. Spin up the parallel platforms ingestion drivers
	openseaApiKey := os.Getenv("OPENSEA_API_KEY")
	go ingest.StartOpenSeaWSListener(ctx, openseaApiKey, listingPipeline)
	go ingest.StartBlurWSListener(ctx, listingPipeline)

	elementPoller := ingest.NewElementRestPoller()
	go elementPoller.RunPollingLoop(ctx, "bored-ape-yacht-club", listingPipeline)

	// 5. The Main Evaluation Consumer Loop
	// This loop pulls data off the pipeline channel continuously as workers write to it
	go func() {
		for listing := range listingPipeline {
			isProfitable, alertMessage := evaluator.EvaluateListing(listing)
			if isProfitable {
				fmt.Printf("\n 🌟 [ARBITRAGE TRIGGERED] 🌟\n")
				fmt.Printf("Source:  %-18s | Token ID: #%-6s | Price: %.2f ETH\n",
					listing.Marketplace, listing.AssetID, listing.PriceETH)
				fmt.Printf("Details: %s\n", alertMessage)
				fmt.Printf("Status:  Constructing execution payload target call... 🚀\n")
			}
		}
	}()

	// Keep the master process alive until a cancellation terminal command hits it (Ctrl+C)
	<-ctx.Done()
	log.Println("[SYSTEM] Stop signal registered. Safely draining network buffers...")

	close(listingPipeline)
	time.Sleep(500 * time.Millisecond) // Give consumers time to print final states cleanly
	log.Println("[SYSTEM] Processing node successfully offline.")
}
