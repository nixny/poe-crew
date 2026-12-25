package main

import "testing"

// Equal entries in the same second are told apart (two deaths of one character in one second are two cards), and a
// wave of new entries shows only its newest cards (simulation test 22.12.).
func TestFeedKeysAndWaves(t *testing.T) {
	k := feedKeys(3)
	a, b, c := k("1|death|bo"), k("1|death|bo"), k("1|level|bo")
	if a == b || a != "1|death|bo#1" || c != "1|level|bo#1" {
		t.Fatalf("keys: %q %q %q", a, b, c)
	}
	// The same feed read again gives the same keys.
	k2 := feedKeys(3)
	if k2("1|death|bo") != a || k2("1|death|bo") != b {
		t.Fatal("keys not stable between looks")
	}
	wave := make([]int, 300)
	for i := range wave {
		wave[i] = i
	}
	got := lastCards(wave)
	if len(got) != waveCards || got[0] != 300-waveCards || got[waveCards-1] != 299 {
		t.Fatalf("wave: %v", got)
	}
	if few := lastCards([]int{1, 2}); len(few) != 2 {
		t.Fatalf("few: %v", few)
	}
}
