package p2p

import (
	"fmt"
	"runtime"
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

// A copy that lost its last events reads their lines again while the others give them back: each counts once, also when
// both happen in the same moment.
func TestLineReadAgainWhileItComesBack(t *testing.T) {
	id, now := newIdentity(t), time.Now()
	n, err := CreateCrew(id, "Zeile", "Anna", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := n.Store.Doc()
	old := &Node{ID: id, Store: NewStore(doc.CrewID, id.ID())}
	for _, r := range n.Store.docs() {
		if _, err := old.Store.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 400 {
		e := Event{Type: "death", Character: "Hero", Line: fmt.Sprintf("line%d", i)}
		r, err := n.AddEventAt(e, now)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error)
		go func() { done <- old.Hold(e, now) }()
		if i%2 == 0 {
			runtime.Gosched()
		}
		_, err = old.Store.Add(r)
		if err2 := <-done; err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		if _, err := old.Settle(); err != nil {
			t.Fatal(err)
		}
		if a, b := old.Store.NextSeq(id.ID()), n.Store.NextSeq(id.ID()); a != b {
			t.Fatalf("round %d: %d events, want %d", i, a-1, b-1)
		}
	}
}
