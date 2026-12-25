package p2p

import (
	"testing"
	"time"
)

// An app that ended hard reads lines of the game log again: an event of the same type from the same line is recorded
// once. Two events of different types may come from one line, and events without a line are never held to be the same.
func TestSameLogLineCountsOnce(t *testing.T) {
	id, now := newIdentity(t), time.Now()
	n, err := CreateCrew(id, "Zeile", "Anna", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	next := func() int64 { return n.Store.NextSeq(id.ID()) }
	add := func(e Event, at time.Time) Record {
		t.Helper()
		r, err := n.AddEventAt(e, at)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := add(Event{Type: "map", AreaID: "MapX", Line: "aaaa"}, now)
	add(Event{Type: "area", Area: "Town", Line: "aaaa"}, now)
	add(Event{Type: "death", Character: "aaaa", Line: "bbbb"}, now)
	if next() != 4 {
		t.Fatalf("next %d, want 4", next())
	}
	if again := add(Event{Type: "map", AreaID: "MapX", Line: "aaaa"}, now.Add(time.Hour)); again.Sig != first.Sig || next() != 4 {
		t.Fatalf("read again it was recorded again (next %d)", next())
	}
	add(Event{Type: "death", Character: "Hero", Line: "aaaa"}, now) // "aaaa" stands in the other death's body, as a name
	add(Event{Type: "death", Character: "Hero"}, now)
	add(Event{Type: "death", Character: "Hero"}, now)
	if next() != 7 {
		t.Fatalf("next %d, want 7", next())
	}
}
