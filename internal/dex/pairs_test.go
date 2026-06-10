package dex

import "testing"

func TestIsLongTail(t *testing.T) {
	cases := map[string]bool{
		"UNI/USDC":  true,
		"LINK/USDC": true,
		"AERO/USDC": true,
		"WETH/USDC": false,
		"usdc/weth": false, // case-insensitive + reversed
		"WETH/WBTC": false,
		"WETH/USDT": false,
	}
	for pair, want := range cases {
		if got := IsLongTail(pair); got != want {
			t.Errorf("IsLongTail(%q) = %v, want %v", pair, got, want)
		}
	}
}

func TestResolveSubmission(t *testing.T) {
	base, _ := NetworkByName("base")    // BuilderURL == ""
	eth, _ := NetworkByName("ethereum") // BuilderURL == flashbots

	// Public routing when private is off.
	if s := ResolveSubmission(base, false, ""); s.Private || s.URL != base.SubmitURL {
		t.Errorf("public route = %+v, want public sequencer", s)
	}

	// Explicit override wins.
	if s := ResolveSubmission(base, true, "https://my-builder"); !s.Private || s.URL != "https://my-builder" || s.IsPlaceholder {
		t.Errorf("override route = %+v, want private my-builder", s)
	}

	// Network builder used when no override.
	if s := ResolveSubmission(eth, true, ""); !s.Private || s.URL != eth.BuilderURL || s.IsPlaceholder {
		t.Errorf("eth private route = %+v, want flashbots relay", s)
	}

	// Placeholder when private requested but nothing configured.
	if s := ResolveSubmission(base, true, ""); !s.Private || !s.IsPlaceholder || s.URL != ExamplePrivateBuilder {
		t.Errorf("placeholder route = %+v, want placeholder", s)
	}
}
