package model

// Listing is the standardized payload format used by the engine.
type Listing struct {
	AssetID        string  `json:"asset_id"`
	CollectionSlug string  `json:"collection_slug"`
	PriceETH       float64 `json:"price_eth"`
	Marketplace    string  `json:"marketplace"`
}

// AssetTraits is static, per-asset metadata loaded into the evaluator ahead of
// time. It lets the engine value an individual token against a rarity-aware
// tier floor instead of only the collection-wide floor.
type AssetTraits struct {
	AssetID     string  `json:"asset_id"`
	RarityScore float64 `json:"rarity_score"`
	TierFloor   float64 `json:"tier_floor"`
}
