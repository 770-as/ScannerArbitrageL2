package dex

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"
)

// TestFunctionSelector checks our keccak pipeline against well-known ERC-20
// selectors. If these match, executeArbitrage's selector is correct too.
func TestFunctionSelector(t *testing.T) {
	cases := map[string]string{
		"transfer(address,uint256)": "a9059cbb",
		"approve(address,uint256)":  "095ea7b3",
		"balanceOf(address)":        "70a08231",
	}
	for sig, want := range cases {
		got := hex.EncodeToString(FunctionSelector(sig))
		if got != want {
			t.Fatalf("selector(%q) = %s, want %s", sig, got, want)
		}
	}
}

// TestEncodeCalldataLayout verifies the ABI head/tail layout: selector + 6 head
// words + a zero-length dynamic bytes tail, with the arguments in place.
func TestEncodeCalldataLayout(t *testing.T) {
	buy := "0xB4e16d0168e52d35CaCD2c6185b44281Ec28C9Dc"
	sell := "0x397FF1542f962076d0BFE58eA045FfA2d347ACa0"
	token := "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913"
	borrow := big.NewInt(170_000_000_000) // 170k USDC (6 decimals)
	minProfit := big.NewInt(50_000_000)   // 50 USDC floor

	data := encodeCalldata(buy, sell, token, borrow, minProfit, nil)
	if !strings.HasPrefix(data, "0x") {
		t.Fatalf("calldata must be 0x-prefixed")
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(data, "0x"))
	if err != nil {
		t.Fatalf("calldata is not valid hex: %v", err)
	}

	// 4 selector + 6*32 head + 32 (empty bytes length word) = 228 bytes.
	if len(raw) != 4+6*32+32 {
		t.Fatalf("calldata length = %d, want %d", len(raw), 4+6*32+32)
	}

	wantSel := FunctionSelector(executeArbitrageSignature)
	if !strings.HasPrefix(data[2:], hex.EncodeToString(wantSel)) {
		t.Fatalf("calldata does not start with executeArbitrage selector")
	}

	// borrowAmount sits in the 4th head word (after selector + 3 address words).
	off := 4 + 3*32
	gotBorrow := new(big.Int).SetBytes(raw[off : off+32])
	if gotBorrow.Cmp(borrow) != 0 {
		t.Fatalf("borrowAmount word = %s, want %s", gotBorrow, borrow)
	}
	// minProfit is the 5th head word.
	off += 32
	gotMin := new(big.Int).SetBytes(raw[off : off+32])
	if gotMin.Cmp(minProfit) != 0 {
		t.Fatalf("minProfit word = %s, want %s", gotMin, minProfit)
	}
	// offset word must point at 0xc0 (192).
	off += 32
	gotOff := new(big.Int).SetBytes(raw[off : off+32])
	if gotOff.Int64() != 192 {
		t.Fatalf("bytes offset = %d, want 192", gotOff.Int64())
	}
}

// TestToBaseUnits checks float->base-unit conversion at USDC precision.
func TestToBaseUnits(t *testing.T) {
	got := toBaseUnits(1.5, 6)
	if got.Cmp(big.NewInt(1_500_000)) != 0 {
		t.Fatalf("toBaseUnits(1.5, 6) = %s, want 1500000", got)
	}
}
