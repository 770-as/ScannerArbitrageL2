// Package engine contains the thread-safe in-memory price evaluator. Every
// ingest worker funnels normalized listings into EvaluateListing, which decides
// whether a listing is an actionable arbitrage target by comparing it against
// the live collection floor and any rarity-aware tier floor we have loaded for
// that specific asset.
package engine

import (
	"fmt"
	"sync"

	"market-scanner/internal/model"
)

// PriceEvaluator holds the hot in-RAM valuation state. It is safe for
// concurrent use by many ingest goroutines and the consumer loop.
type PriceEvaluator struct {
	mu       sync.RWMutex
	floors   map[string]float64           // collection slug -> floor price in ETH
	metadata map[string]model.AssetTraits // asset id -> static rarity metadata
}

// NewPriceEvaluator returns an empty, ready-to-use evaluator.
func NewPriceEvaluator() *PriceEvaluator {
	return &PriceEvaluator{
		floors:   make(map[string]float64),
		metadata: make(map[string]model.AssetTraits),
	}
}

// UpdateGlobalFloor sets (or refreshes) the floor price for a collection.
func (e *PriceEvaluator) UpdateGlobalFloor(collectionSlug string, floorETH float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.floors[collectionSlug] = floorETH
}

// LoadStaticMetadata registers rarity metadata for a single asset so that
// high-tier tokens are valued against their own tier floor.
func (e *PriceEvaluator) LoadStaticMetadata(assetID string, traits model.AssetTraits) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.metadata[assetID] = traits
}

// EvaluateListing reports whether the incoming listing is a profitable target
// and, if so, a human-readable rationale. It first checks any rarity-aware tier
// floor for the specific asset, then falls back to the collection floor.
func (e *PriceEvaluator) EvaluateListing(l model.Listing) (bool, string) {
	if l.PriceETH <= 0 {
		return false, ""
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	// 1. Rarity-aware path: a known high-tier asset has its own valuation.
	if traits, ok := e.metadata[l.AssetID]; ok && traits.TierFloor > 0 {
		if l.PriceETH < traits.TierFloor {
			edge := traits.TierFloor - l.PriceETH
			return true, fmt.Sprintf(
				"Rare asset (rarity %.1f) priced %.2f ETH below its tier floor %.2f ETH (est. edge %.2f ETH)",
				traits.RarityScore, l.PriceETH, traits.TierFloor, edge,
			)
		}
		return false, ""
	}

	// 2. Collection floor path: undercut detection against the global floor.
	if floor, ok := e.floors[l.CollectionSlug]; ok && floor > 0 {
		if l.PriceETH < floor {
			edge := floor - l.PriceETH
			return true, fmt.Sprintf(
				"Listed %.2f ETH under the collection floor %.2f ETH (est. edge %.2f ETH)",
				l.PriceETH, floor, edge,
			)
		}
	}

	return false, ""
}
