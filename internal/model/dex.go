package model

// This file holds the DEX (decentralized exchange) arbitrage schemas used by the
// internal/dex engine. They are deliberately float64-based because every value
// here lives in the OFF-CHAIN simulation layer; the on-chain execution payload
// re-encodes the chosen amounts as exact uint256 base units before broadcast.

// Pool is a snapshot of a Uniswap-V2-style constant-product pool for a single
// token pair. Reserve0 is the base/volatile token (e.g. WETH) and Reserve1 is
// the quote token (e.g. USDC). The invariant Reserve0 * Reserve1 = k defines the
// pricing curve.
type Pool struct {
	Exchange string  `json:"exchange"`
	Pair     string  `json:"pair"`
	Address  string  `json:"address"`
	Reserve0 float64 `json:"reserve0"` // base token (WETH)
	Reserve1 float64 `json:"reserve1"` // quote token (USDC)
}

// Price returns the spot price of the base token quoted in the quote token
// (e.g. USDC per WETH), i.e. Reserve1 / Reserve0.
func (p Pool) Price() float64 {
	if p.Reserve0 == 0 {
		return 0
	}
	return p.Reserve1 / p.Reserve0
}

// PendingSwap is a large, not-yet-mined trade observed in the mempool. The bot
// uses it to predict how a victim's swap will skew a pool before it lands.
type PendingSwap struct {
	Exchange string  `json:"exchange"`
	Pair     string  `json:"pair"`
	TxHash   string  `json:"tx_hash"`
	AmountIn float64 `json:"amount_in"`
	// SellBase is true when the victim is selling the base token (token0 -> token1),
	// which pushes the base token's price DOWN on that pool.
	SellBase bool `json:"sell_base"`
}

// ArbResult is the output of the optimization engine: the profit-maximizing
// borrow amount for a two-pool cycle plus the full P&L breakdown, after the
// real-world capital (A) and competition (B) constraints are applied.
type ArbResult struct {
	BuyExchange  string  `json:"buy_exchange"`  // where we acquire the base token (cheap)
	SellExchange string  `json:"sell_exchange"` // where we dump it (rich)
	Pair         string  `json:"pair"`
	BorrowAmount float64 `json:"borrow_amount"` // Δx of the quote token actually borrowed (post-cap)
	GrossReturn  float64 `json:"gross_return"`  // quote token received after the round trip
	Repay        float64 `json:"repay"`         // principal + flash-loan fee owed
	GasCost      float64 `json:"gas_cost"`      // estimated gas, expressed in the quote token
	NetProfit    float64 `json:"net_profit"`    // GrossReturn - Repay - GasCost
	Profitable   bool    `json:"profitable"`

	// Constraint A — Capital / liquidity limits.
	UncappedBorrow float64 `json:"uncapped_borrow"` // the unconstrained calculus optimum Δx*
	CappedBy       string  `json:"capped_by"`       // "optimum" | "liquidity-depth" | "opportunity-size"

	// Constraint B — Competition / latency.
	WinProbability float64 `json:"win_probability"` // est. chance we win the inclusion race
	ExpectedValue  float64 `json:"expected_value"`  // WinProbability*NetProfit - (1-p)*GasCost
	Contested      bool    `json:"contested"`       // large/obvious => specialized bots win
}

// ExecutionBundle is the MEV-relay / sequencer payload that drives the on-chain
// DynamicExecutor contract through the atomic flash-loan arbitrage.
type ExecutionBundle struct {
	Network         string  `json:"network"`
	ChainID         int64   `json:"chain_id"`
	Private         bool    `json:"private"` // true => MEV-protected relay (mainnet), false => L2 sequencer
	RelayURL        string  `json:"relay_url"`
	TargetContract  string  `json:"target_contract"`
	FlashPool       string  `json:"flash_pool"`   // Aave V3 Pool we flash-borrow from
	BuyPool         string  `json:"buy_pool"`     // Exchange A (underpriced)
	SellPool        string  `json:"sell_pool"`    // Exchange B (overpriced)
	BorrowToken     string  `json:"borrow_token"` // quote token address
	BorrowBaseUnits string  `json:"borrow_base_units"`
	Selector        string  `json:"selector"`         // 0x + 4-byte keccak function selector
	Calldata        string  `json:"calldata"`         // 0x-prefixed ABI calldata for executeArbitrage
	TargetBlock     uint64  `json:"target_block"`     // block we want inclusion in
	ExpectedProfit  float64 `json:"expected_profit"`  // quote token
	MinProfit       float64 `json:"min_profit"`       // atomic revert floor, quote token
	MinProfitUnits  string  `json:"min_profit_units"` // same, in token base units
}
