package dex

import (
	"sort"
	"strings"
)

// Network captures everything the bot needs to operate on a specific EVM chain.
//
// The whole point of this struct is risk control: a beginner bot must NOT run on
// Ethereum Mainnet where a single failed tx costs $15-$50. Instead it targets
// high-activity L2s (Base, Arbitrum, Optimism) or Polygon, where Aave V3 is
// deployed and a transaction costs a fraction of a cent — letting the bot probe
// constantly with virtually zero financial risk per attempt.
type Network struct {
	Name          string
	ChainID       int64
	RPCURL        string  // node endpoint for reserve/mempool reads
	SubmitURL     string  // PUBLIC path: L2 sequencer / mainnet RPC (frontrun-exposed)
	BuilderURL    string  // PRIVATE path: builder/Protect endpoint (Rule 3); "" if unset
	AaveV3Pool    string  // Aave V3 Pool contract (flash-loan source) on this chain
	QuoteToken    string  // canonical (native) USDC address on this chain
	QuoteDecimals int     // USDC = 6 everywhere
	NativeToken   string  // gas token symbol
	GasCostUSD    float64 // typical cost of one arbitrage tx, in USD (blob-cheap on L2)
	PrivateTx     bool    // true when a private/MEV-protected submission path exists
}

// IsL2 reports whether the network is a low-cost L2/sidechain (i.e. not Ethereum
// Mainnet). The bot strongly prefers these.
func (n Network) IsL2() bool { return n.ChainID != 1 }

// networks is the supported registry. Aave V3 Pool addresses are the canonical
// deployments; Arbitrum, Optimism and Polygon share the same Pool address, while
// Base and Ethereum have their own.
var networks = map[string]Network{
	"base": {
		Name:          "Base",
		ChainID:       8453,
		RPCURL:        "https://mainnet.base.org",
		SubmitURL:     "https://mainnet.base.org", // public sequencer (frontrun-exposed)
		BuilderURL:    "",                         // set ARB_BUILDER_URL to a Base builder relay
		AaveV3Pool:    "0xA238Dd80C259a72e81d7e4664a9801593F98d1c5",
		QuoteToken:    "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913", // native USDC
		QuoteDecimals: 6,
		NativeToken:   "ETH",
		GasCostUSD:    0.002, // blob-cheap (EIP-4844)
		PrivateTx:     false,
	},
	"arbitrum": {
		Name:          "Arbitrum",
		ChainID:       42161,
		RPCURL:        "https://arb1.arbitrum.io/rpc",
		SubmitURL:     "https://arb1.arbitrum.io/rpc",
		BuilderURL:    "", // set ARB_BUILDER_URL to the Arbitrum private builder endpoint
		AaveV3Pool:    "0x794a61358D6845594F94dc1DB02A252b5b4814aD",
		QuoteToken:    "0xaf88d065e77c8cC2239327C5EDb3A432268e5831", // native USDC
		QuoteDecimals: 6,
		NativeToken:   "ETH",
		GasCostUSD:    0.01,
		PrivateTx:     false,
	},
	"optimism": {
		Name:          "Optimism",
		ChainID:       10,
		RPCURL:        "https://mainnet.optimism.io",
		SubmitURL:     "https://mainnet.optimism.io",
		BuilderURL:    "",
		AaveV3Pool:    "0x794a61358D6845594F94dc1DB02A252b5b4814aD",
		QuoteToken:    "0x0b2C639c533813f4Aa9D7837CAf62653d097Ff85", // native USDC
		QuoteDecimals: 6,
		NativeToken:   "ETH",
		GasCostUSD:    0.002,
		PrivateTx:     false,
	},
	"polygon": {
		Name:          "Polygon",
		ChainID:       137,
		RPCURL:        "https://polygon-rpc.com",
		SubmitURL:     "https://polygon-rpc.com",
		BuilderURL:    "",
		AaveV3Pool:    "0x794a61358D6845594F94dc1DB02A252b5b4814aD",
		QuoteToken:    "0x3c499c542cEF5E3811e1192ce70d8cc03d5c3359", // native USDC
		QuoteDecimals: 6,
		NativeToken:   "POL",
		GasCostUSD:    0.005,
		PrivateTx:     false,
	},
	"ethereum": {
		Name:          "Ethereum",
		ChainID:       1,
		RPCURL:        "https://eth.llamarpc.com",
		SubmitURL:     "https://eth.llamarpc.com",    // public mempool (avoid)
		BuilderURL:    "https://relay.flashbots.net", // MEV-protected bundle relay
		AaveV3Pool:    "0x87870Bca3F3fD6335C3F4ce8392D69350B4fA4E2",
		QuoteToken:    "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48",
		QuoteDecimals: 6,
		NativeToken:   "ETH",
		GasCostUSD:    35.0, // why we avoid mainnet for a beginner bot
		PrivateTx:     true,
	},
}

// DefaultNetworkName is the recommended starting chain: cheap, fast, Aave V3.
const DefaultNetworkName = "base"

// NetworkByName resolves a network by case-insensitive name.
func NetworkByName(name string) (Network, bool) {
	n, ok := networks[strings.ToLower(strings.TrimSpace(name))]
	return n, ok
}

// DefaultNetwork returns the recommended L2 to start on.
func DefaultNetwork() Network { return networks[DefaultNetworkName] }

// ExamplePrivateBuilder is a clearly-marked placeholder used only when private
// routing is requested but no real builder endpoint is configured. Replace it by
// setting ARB_BUILDER_URL to a funded Flashbots-style builder/Protect endpoint.
const ExamplePrivateBuilder = "https://example-private-builder.invalid/relay"

// Submission describes the chosen transaction broadcast path.
type Submission struct {
	URL           string
	Private       bool
	IsPlaceholder bool
}

// ResolveSubmission implements Rule 3. When private routing is requested it
// prefers builderOverride, then the network's BuilderURL, then a loud
// placeholder; otherwise it returns the public sequencer/RPC path.
func ResolveSubmission(n Network, private bool, builderOverride string) Submission {
	if !private {
		return Submission{URL: n.SubmitURL, Private: false}
	}
	if builderOverride != "" {
		return Submission{URL: builderOverride, Private: true}
	}
	if n.BuilderURL != "" {
		return Submission{URL: n.BuilderURL, Private: true}
	}
	return Submission{URL: ExamplePrivateBuilder, Private: true, IsPlaceholder: true}
}

// SupportedNetworks lists the registry keys, sorted for stable output.
func SupportedNetworks() []string {
	out := make([]string, 0, len(networks))
	for k := range networks {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
