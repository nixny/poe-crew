package media

import (
	"fmt"
	"strings"
	"testing"
)

// GIFs by their id on Giphy: once in a list, all of a request or nothing, and the list the caller holds stays as it was.
func TestGiphy(t *testing.T) {
	const a, b = "o14YPU6vooy0o", "1T96TRBBGYThC"
	l, n, err := AddGiphy(nil, "gif:tod100", []Giphy{{GIF: a, Name: " Face\npalm <b>"}, {GIF: a}, {GIF: b, By: "somebody", Created: 1}}, "anna", 7, 3)
	if err != nil || n != 2 || len(l) != 2 || l[0].Name != "Face palm b" || l[1].Name != "GIF" || l[1].By != "anna" || l[1].Created != 7 {
		t.Fatalf("%v %d %+v", err, n, l)
	}
	if more, n, err := AddGiphy(l, "gif:akt", []Giphy{{GIF: a}}, "", 8, 1); err != nil || n != 1 || len(more) != 3 || len(l) != 2 {
		t.Fatalf("in the other pool too: %v %d %+v", err, n, more)
	}
	for _, bad := range []struct {
		slot, gif string
		err       error
	}{{"song_good", b, ErrSlot}, {"streak:CS", b, ErrSlot}, {"", b, ErrSlot},
		{"gif:akt", "../x", ErrInput}, {"gif:akt", "abc", ErrInput}, {"gif:akt", strings.Repeat("a", 41), ErrInput}, {"gif:akt", "", ErrInput}} {
		if got, n, err := AddGiphy(l, bad.slot, []Giphy{{GIF: "goodone123"}, {GIF: bad.gif}}, "", 8, 9); err != bad.err || n != 0 || len(got) != 2 {
			t.Errorf("%+v: %v %d %d", bad, err, n, len(got))
		}
	}
	var many []Giphy
	for i := range MaxGiphy - 2 {
		many = append(many, Giphy{GIF: fmt.Sprintf("many%d", i)})
	}
	if got, _, err := AddGiphy(l, "gif:tod100", []Giphy{{GIF: "onemore1"}, {GIF: a}}, "", 9, 0); err != ErrListFull || len(got) != 2 {
		t.Fatalf("no room: %v %d", err, len(got))
	}
	if _, n, err := AddGiphy(l, "gif:tod100", []Giphy{{GIF: a}}, "", 9, 0); err != nil || n != 0 {
		t.Fatalf("one a full list has already: %v %d", err, n)
	}
	full, n, err := AddGiphy(l, NoPlace, many, "", 9, 1<<30)
	if err != nil || n != MaxGiphy-2 || !ValidGiphy(full) {
		t.Fatalf("up to the limit: %v %d", err, n)
	}
	if got, _, err := AddGiphy(full, NoPlace, []Giphy{{GIF: "onemore1"}}, "", 9, 1<<30); err != ErrQuota || len(got) != MaxGiphy {
		t.Fatalf("over the limit: %v %d", err, len(got))
	}
	// Moving one: to a list with room, away from a list where it is twice, never into a full one.
	id := l[0].ID()
	moved, err := MoveGiphy(l, id, "gif:serie", 1)
	if err != nil || len(moved) != 2 || moved[0].Slot != "gif:serie" || moved[0].Name != l[0].Name || l[0].Slot != "gif:tod100" {
		t.Fatalf("moved: %v %+v", err, moved)
	}
	twice := append(append([]Giphy(nil), l...), Giphy{GIF: a, Slot: NoPlace})
	if got, err := MoveGiphy(twice, id, NoPlace, 1); err != nil || len(got) != 2 || FindGiphy(got, id) != nil {
		t.Fatalf("to where it is already: %v %+v", err, got)
	}
	for _, bad := range []struct {
		id, slot string
		err      error
	}{{id, "gif:serie", ErrListFull}, {id, "song_good", ErrSlot}, {"giphy:gif:tod100:nothere", "gif:serie", ErrNone}} {
		if got, err := MoveGiphy(l, bad.id, bad.slot, 0); err != bad.err || len(got) != 2 {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if g := FindGiphy(l, l[1].ID()); g == nil || g.GIF != b || FindGiphy(l, b) != nil || FindGiphy(l, "") != nil {
		t.Fatalf("found: %+v", g)
	}
	if got := DropGiphy(l, l[0].ID()); len(got) != 1 || got[0].GIF != b || len(l) != 2 || l[0].GIF != a {
		t.Fatalf("dropped: %+v of %+v", got, l)
	}
	for what, bad := range map[string][]Giphy{"twice": {l[0], l[0]}, "a song list": {{GIF: a, Slot: "song_good"}},
		"no id": {{GIF: "a/b", Slot: "gif:tod100"}}, "a long name": {{GIF: a, Slot: "gif:tod100", Name: strings.Repeat("x", MaxNameBytes+1)}},
		"too many": func() (l []Giphy) {
			for i := range 3*MaxGiphy + 1 {
				l = append(l, Giphy{GIF: fmt.Sprintf("many%d", i), Slot: NoPlace})
			}
			return l
		}()} {
		if ValidGiphy(bad) {
			t.Errorf("%s passes", what)
		}
	}
	if !ValidGiphy([]Giphy{{GIF: a, Slot: "gif_later"}, {GIF: a, Slot: "gif_bad"}}) {
		t.Error("a newer version's list, or one of the old pools, locks this one out")
	}
}
