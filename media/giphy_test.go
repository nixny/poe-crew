package media

import (
	"fmt"
	"strings"
	"testing"
)

// GIFs by their id on Giphy: once in a pool, all of a request or nothing, and the list the caller holds stays as it was.
func TestGiphy(t *testing.T) {
	const a, b = "o14YPU6vooy0o", "1T96TRBBGYThC"
	l, n, err := AddGiphy(nil, "gif_bad", []Giphy{{GIF: a, Name: " Face\npalm <b>"}, {GIF: a}, {GIF: b, By: "somebody", Created: 1}}, "anna", 7)
	if err != nil || n != 2 || len(l) != 2 || l[0].Name != "Face palm b" || l[1].Name != "GIF" || l[1].By != "anna" || l[1].Created != 7 {
		t.Fatalf("%v %d %+v", err, n, l)
	}
	if more, n, err := AddGiphy(l, "gif_good", []Giphy{{GIF: a}}, "", 8); err != nil || n != 1 || len(more) != 3 || len(l) != 2 {
		t.Fatalf("in the other pool too: %v %d %+v", err, n, more)
	}
	for _, bad := range []struct {
		slot, gif string
		err       error
	}{{"song_good", b, ErrGiphySlot}, {"streak:CS", b, ErrGiphySlot}, {"", b, ErrGiphySlot},
		{"gif_good", "../x", ErrGiphyID}, {"gif_good", "abc", ErrGiphyID}, {"gif_good", strings.Repeat("a", 41), ErrGiphyID}, {"gif_good", "", ErrGiphyID}} {
		if got, n, err := AddGiphy(l, bad.slot, []Giphy{{GIF: "goodone123"}, {GIF: bad.gif}}, "", 8); err != bad.err || n != 0 || len(got) != 2 {
			t.Errorf("%+v: %v %d %d", bad, err, n, len(got))
		}
	}
	var many []Giphy
	for i := range MaxGiphy - 2 {
		many = append(many, Giphy{GIF: fmt.Sprintf("many%d", i)})
	}
	full, n, err := AddGiphy(l, "gif_bad", many, "", 9)
	if err != nil || n != MaxGiphy-2 || !ValidGiphy(full) {
		t.Fatalf("up to the limit: %v %d", err, n)
	}
	if got, _, err := AddGiphy(full, "gif_bad", []Giphy{{GIF: "onemore1"}}, "", 9); err != ErrGiphyFull || len(got) != MaxGiphy {
		t.Fatalf("over the limit: %v %d", err, len(got))
	}
	if _, n, err := AddGiphy(full, "gif_bad", []Giphy{{GIF: a}}, "", 9); err != nil || n != 0 {
		t.Fatalf("one a full pool has already: %v %d", err, n)
	}
	if g := FindGiphy(l, l[1].ID()); g == nil || g.GIF != b || FindGiphy(l, b) != nil || FindGiphy(l, "") != nil {
		t.Fatalf("found: %+v", g)
	}
	if got := DropGiphy(l, l[0].ID()); len(got) != 1 || got[0].GIF != b || len(l) != 2 || l[0].GIF != a {
		t.Fatalf("dropped: %+v of %+v", got, l)
	}
	for what, bad := range map[string][]Giphy{"twice": {l[0], l[0]}, "a song list": {{GIF: a, Slot: "song_good"}},
		"no id": {{GIF: "a/b", Slot: "gif_bad"}}, "a long name": {{GIF: a, Slot: "gif_bad", Name: strings.Repeat("x", MaxNameBytes+1)}},
		"too many": append(append([]Giphy(nil), full...), Giphy{GIF: "onemore1", Slot: "gif_bad"})} {
		if ValidGiphy(bad) {
			t.Errorf("%s passes", what)
		}
	}
	if !ValidGiphy([]Giphy{{GIF: a, Slot: "gif_later"}}) {
		t.Error("a newer version's pool locks this one out")
	}
}
