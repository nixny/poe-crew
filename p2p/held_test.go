package p2p

import (
	"path/filepath"
	"testing"
	"time"
)

// deathsIn is how often a player died, as one copy shows it.
func deathsIn(s *Store, id string) int {
	for _, p := range s.Players() {
		if p.ID == id {
			return p.Deaths
		}
	}
	return -1
}

// Held events are in the player's own copy, cards and numbers and all, and nowhere else, until Settle numbers them.
func TestHeldEventsAreShownAndNotTold(t *testing.T) {
	a, b, _ := crewOfThree(t)
	id := a.n.ID.ID()
	die := func(line string, at time.Time) {
		t.Helper()
		if err := a.n.Hold(Event{Type: "death", Character: "Hero", Line: line}, at); err != nil {
			t.Fatal(err)
		}
	}
	lists(a.n, "Hero")
	first := a.n.Store.NextSeq(id)
	die("aaaa", t0.Add(time.Hour))
	die("bbbb", t0.Add(time.Hour)) // in the same second
	die("bbbb", t0.Add(time.Hour)) // the line was read again
	mustSync(t, a, b)
	mustSync(t, b, a)
	if n := deathsIn(a.n.Store, id); n != 2 || deathsIn(b.n.Store, id) != 0 || a.n.Store.NextSeq(id) != first {
		t.Fatalf("Anna sees %d deaths, Ben %d, next number %d (was %d)", n, deathsIn(b.n.Store, id), a.n.Store.NextSeq(id), first)
	}
	cards := func(s *Store) (kinds [2]string) {
		f := s.Feed(2)
		return [2]string{f[1].Cards[0].Kind, f[0].Cards[0].Kind}
	}
	if got := cards(a.n.Store); got != [2]string{"death", "streak"} {
		t.Fatalf("cards %v", got)
	}

	// They are kept with the copy.
	p := filepath.Join(t.TempDir(), "crew.json")
	if err := a.n.Store.Save(p); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStore(p)
	if err != nil || deathsIn(st, id) != 2 || st.NextSeq(id) != first {
		t.Fatalf("read from disk: %v, %d deaths, next %d", err, deathsIn(st, id), st.NextSeq(id))
	}

	recs, err := a.n.Settle()
	if err != nil || len(recs) != 2 || recs[0].Seq != first || recs[1].Seq != first+1 || recs[0].At != t0.Add(time.Hour).Unix() {
		t.Fatalf("numbered: %v %+v", err, recs)
	}
	if again, _ := a.n.Settle(); len(again) != 0 {
		t.Fatalf("numbered twice: %+v", again)
	}
	mustSync(t, a, b)
	if deathsIn(a.n.Store, id) != 2 || deathsIn(b.n.Store, id) != 2 || cards(b.n.Store) != [2]string{"death", "streak"} {
		t.Fatalf("Anna %d, Ben %d, cards %v", deathsIn(a.n.Store, id), deathsIn(b.n.Store, id), cards(b.n.Store))
	}
}

// What the wait is for: a copy that lost its player's newest events gets them back before it numbers new ones, and an
// event the others knew already is not there twice.
func TestHeldEventsAfterALoss(t *testing.T) {
	a, b, _ := crewOfThree(t)
	id := a.n.ID.ID()
	p := filepath.Join(t.TempDir(), "crew.json")
	lists(a.n, "Hero")
	if err := a.n.Store.Save(p); err != nil { // the backup
		t.Fatal(err)
	}
	for i, line := range []string{"aaaa", "bbbb"} {
		if _, err := a.n.AddEventAt(Event{Type: "death", Character: "Hero", Line: line}, t0.Add(time.Duration(i+1)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, a, b)
	st, err := LoadStore(p)
	if err != nil {
		t.Fatal(err)
	}
	a.n.Store = st
	for i, line := range []string{"bbbb", "cccc"} { // the log is read again from before the second death
		if err := a.n.Hold(Event{Type: "death", Character: "Hero", Line: line}, t0.Add(time.Duration(i+2)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, a, b)
	if n := deathsIn(a.n.Store, id); n != 3 {
		t.Fatalf("with what the others gave back: %d deaths, want 3", n)
	}
	if recs, err := a.n.Settle(); err != nil || len(recs) != 1 {
		t.Fatalf("numbered: %v %+v", err, recs)
	}
	mustSync(t, a, b)
	if x, y := deathsIn(a.n.Store, id), deathsIn(b.n.Store, id); x != 3 || y != 3 || a.n.Store.NextSeq(id) != b.n.Store.NextSeq(id) {
		t.Fatalf("Anna %d deaths, Ben %d; next %d and %d", x, y, a.n.Store.NextSeq(id), b.n.Store.NextSeq(id))
	}
}
