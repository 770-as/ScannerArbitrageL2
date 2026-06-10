package dex

import "strings"

// Rule 1: hunt the long tail. Major pools (WETH/USDC, WETH/WBTC, ...) are
// saturated by institutional bots with deep capital — price imbalances there are
// arbitraged away in milliseconds. Mid/small-cap pools see far less bot
// attention, so imbalances sit open long enough for a beginner Go bot to capture
// them. The engine streams long-tail pairs and explicitly cedes the majors.

// dominatedPairs are the bot-saturated majors we deliberately avoid.
var dominatedPairs = map[string]bool{
	"WETH/USDC": true,
	"USDC/WETH": true,
	"WETH/WBTC": true,
	"WBTC/WETH": true,
	"WBTC/USDC": true,
	"WETH/USDT": true,
	"WETH/DAI":  true,
}

// IsLongTail reports whether a pair is a long-tail (non-dominated) market worth
// hunting as a beginner.
func IsLongTail(pair string) bool {
	return !dominatedPairs[strings.ToUpper(strings.TrimSpace(pair))]
}

// PairTier is a human-readable classification for logs.
func PairTier(pair string) string {
	if IsLongTail(pair) {
		return "long-tail"
	}
	return "dominated-major"
}
