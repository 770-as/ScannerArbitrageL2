package dex

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"strings"

	"market-scanner/internal/model"
)

// executeArbitrageSignature is the canonical signature of the on-chain entry
// point (see contracts/DynamicExecutor.sol). The broadcast 4-byte selector is
// keccak256(executeArbitrageSignature)[:4], computed for real below.
const executeArbitrageSignature = "executeArbitrage(address,address,address,uint256,uint256,bytes)"

// FunctionSelector returns the 4-byte Ethereum function selector for a canonical
// signature, i.e. keccak256(sig)[:4].
func FunctionSelector(sig string) []byte {
	return keccak256([]byte(sig))[:4]
}

// ExecConfig captures the execution-time choices the orchestrator makes per
// trade: which contract to call, the atomic profit floor, and the chosen
// (public vs private) broadcast path.
type ExecConfig struct {
	Executor     string
	MinProfitUSD float64
	SubmitURL    string
	Private      bool
}

// BuildBundle is the first half of Step 4: it turns the chosen ArbResult into a
// concrete, broadcastable submission targeting the DynamicExecutor contract on
// the selected network. The contract then performs, atomically in one tx:
//
//  1. Flash-borrow `borrowAmount` of the quote token from this chain's Aave V3 Pool.
//  2. Buy the underpriced base token on buyPool (Exchange A).
//  3. Sell it on sellPool (Exchange B) for more quote token.
//  4. require(endBalance >= owed + minProfit) — else the WHOLE tx reverts.
//  5. Repay principal + 0.09% premium; sweep profit to the owner.
//
// cfg.MinProfitUSD is the atomic floor: if the realized edge falls below it (a
// competitor front-ran a leg, reserves moved), the contract cancels everything
// and only gas is spent — capital is never exposed.
func BuildBundle(res model.ArbResult, net Network, cfg ExecConfig, buyPool, sellPool string, targetBlock uint64) model.ExecutionBundle {
	borrowToken := net.QuoteToken
	borrowUnits := toBaseUnits(res.BorrowAmount, net.QuoteDecimals)
	minProfitUSD := cfg.MinProfitUSD
	if minProfitUSD < 0 {
		minProfitUSD = 0
	}
	minProfitUnits := toBaseUnits(minProfitUSD, net.QuoteDecimals)

	selector := FunctionSelector(executeArbitrageSignature)

	bundle := model.ExecutionBundle{
		Network:         net.Name,
		ChainID:         net.ChainID,
		Private:         cfg.Private,
		RelayURL:        cfg.SubmitURL,
		TargetContract:  cfg.Executor,
		FlashPool:       net.AaveV3Pool,
		BuyPool:         buyPool,
		SellPool:        sellPool,
		BorrowToken:     borrowToken,
		BorrowBaseUnits: borrowUnits.String(),
		Selector:        "0x" + hex.EncodeToString(selector),
		TargetBlock:     targetBlock,
		ExpectedProfit:  res.NetProfit,
		MinProfit:       minProfitUSD,
		MinProfitUnits:  minProfitUnits.String(),
	}
	// swapData is empty: the contract derives swap amounts on-chain from reserves.
	bundle.Calldata = encodeCalldata(buyPool, sellPool, borrowToken, borrowUnits, minProfitUnits, nil)
	return bundle
}

// SubmitToRelay is the second half of Step 4. On Ethereum Mainnet it broadcasts
// an MEV-protected bundle (Flashbots eth_sendBundle) so the trade cannot be
// sandwiched. On an L2 there is a single sequencer and no public reorg mempool,
// so the signed tx is sent straight to the sequencer via eth_sendRawTransaction.
// This implementation builds the exact JSON-RPC envelope and logs it; swap the
// log for an HTTPS POST to go live.
func SubmitToRelay(ctx context.Context, bundle model.ExecutionBundle) error {
	signedTx := "0x<signed-raw-tx to=" + bundle.TargetContract + " data=" + bundle.Calldata + ">"

	var rpc map[string]any
	var channel string
	switch {
	case bundle.Private && bundle.ChainID == 1:
		// Mainnet: a full Flashbots bundle targeting a specific block.
		channel = "PRIVATE-BUNDLE"
		rpc = map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "eth_sendBundle",
			"params": []any{map[string]any{
				"txs":         []string{signedTx},
				"blockNumber": fmt.Sprintf("0x%x", bundle.TargetBlock),
			}},
		}
	case bundle.Private:
		// L2: route privately through a builder/Protect endpoint so copycats
		// scanning the public mempool never see the trade (Rule 3).
		channel = "PRIVATE-BUILDER"
		rpc = map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "eth_sendPrivateRawTransaction",
			"params": []any{signedTx},
		}
	default:
		// Public sequencer/RPC — visible in the mempool, frontrun-exposed.
		channel = "PUBLIC-SEQUENCER"
		rpc = map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "eth_sendRawTransaction",
			"params": []any{signedTx},
		}
	}

	payload, err := json.Marshal(rpc)
	if err != nil {
		return fmt.Errorf("marshal bundle: %w", err)
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	// Production: http.Post(bundle.RelayURL, "application/json", bytes.NewReader(payload))
	log.Printf("[SUBMIT/%s] %s (chain %d) -> %s", channel, bundle.Network, bundle.ChainID, bundle.RelayURL)
	log.Printf("[SUBMIT] %s | atomic minProfit=%s (revert floor) | Aave V3 Pool %s",
		bundle.Selector, bundle.MinProfitUnits, bundle.FlashPool)
	log.Printf("[SUBMIT] rpc: %s", string(payload))
	return nil
}

// encodeCalldata builds real Solidity ABI calldata for executeArbitrage with the
// head/tail layout for (address,address,address,uint256,uint256,bytes):
//
//	selector(4) | buyPool | sellPool | borrowToken | borrowAmount | minProfit | offset(=0xc0) | <bytes len> | <bytes data>
func encodeCalldata(buyPool, sellPool, borrowToken string, borrowAmount, minProfit *big.Int, swapData []byte) string {
	var b strings.Builder
	b.WriteString("0x")
	b.WriteString(hex.EncodeToString(FunctionSelector(executeArbitrageSignature)))

	const headWords = 6
	head := [][]byte{
		addrWord(buyPool),
		addrWord(sellPool),
		addrWord(borrowToken),
		uintWord(borrowAmount),
		uintWord(minProfit),
		uintWord(big.NewInt(headWords * 32)), // offset to the dynamic bytes tail
	}
	for _, w := range head {
		b.WriteString(hex.EncodeToString(w))
	}

	// Dynamic tail: length-prefixed, right-padded to a 32-byte boundary.
	b.WriteString(hex.EncodeToString(uintWord(big.NewInt(int64(len(swapData))))))
	if len(swapData) > 0 {
		padded := make([]byte, ((len(swapData)+31)/32)*32)
		copy(padded, swapData)
		b.WriteString(hex.EncodeToString(padded))
	}
	return b.String()
}

// toBaseUnits converts a float amount into integer token base units (truncated).
func toBaseUnits(amount float64, decimals int) *big.Int {
	scale := big.NewFloat(1)
	ten := big.NewFloat(10)
	for i := 0; i < decimals; i++ {
		scale.Mul(scale, ten)
	}
	scaled := new(big.Float).Mul(big.NewFloat(amount), scale)
	out, _ := scaled.Int(nil)
	if out == nil {
		return big.NewInt(0)
	}
	return out
}

func leftPad32(b []byte) []byte {
	out := make([]byte, 32)
	if len(b) > 32 {
		b = b[len(b)-32:]
	}
	copy(out[32-len(b):], b)
	return out
}

func uintWord(v *big.Int) []byte { return leftPad32(v.Bytes()) }

func addrWord(addr string) []byte {
	raw, err := hex.DecodeString(strings.TrimPrefix(addr, "0x"))
	if err != nil {
		return make([]byte, 32)
	}
	return leftPad32(raw)
}
