package p2p

import (
	"context"
	"errors"
	"testing"
)

// The creator's newest crew document can be sent right away (Publish): it reaches who has an old one or none of the
// versions between, not who was removed; and only the creator's own app sends it.
func TestCrewSince(t *testing.T) {
	ctx := context.Background()
	a, b, c := crewOfThree(t)
	rename := func(n *Node, name string) error {
		_, err := n.UpdateCrew(func(d *CrewDoc) error { d.Name = name; return nil })
		return err
	}
	mustSync(t, a, b)
	mustSync(t, a, c)
	_, v := a.n.Store.Doc()
	if _, ok := a.n.CrewSince(v); ok {
		t.Fatal("nothing changed")
	}
	for _, name := range []string{"Eins", "Zwei", "Drei"} {
		if err := rename(a.n, name); err != nil {
			t.Fatal(err)
		}
	}
	r, ok := a.n.CrewSince(v)
	if !ok || r.Seq != v+3 {
		t.Fatalf("version %d, %v; want %d", r.Seq, ok, v+3)
	}
	a.n.Publish(ctx, []string{b.srv.URL}, r)
	if d, got := b.n.Store.Doc(); got != v+3 || d.Name != "Drei" {
		t.Fatalf("Ben has %q (%d)", d.Name, got)
	}
	if _, ok := b.n.CrewSince(v); ok {
		t.Fatal("Ben's app sends the creator's change")
	}

	// Cleo is removed: the others hear it at once, her app gets nothing.
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	r, _ = a.n.CrewSince(v + 3)
	a.n.Publish(ctx, []string{b.srv.URL, c.srv.URL}, r)
	if b.n.Store.IsMember(c.n.ID.ID()) {
		t.Fatal("Ben still has Cleo in the crew")
	}
	if _, got := c.n.Store.Doc(); got > v {
		t.Fatalf("Cleo's app got version %d", got)
	}

	// A crew deleted or handed over is told by the exchange, where the app sees who knows it.
	_, v = a.n.Store.Doc()
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Creator = b.n.ID.ID(); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.n.CrewSince(v); ok {
		t.Fatal("handed over: sent by the way")
	}
	mustSync(t, a, b)
	if err := rename(a.n, "Nein"); !errors.Is(err, errNotCreatr) {
		t.Fatalf("the creator before: %v", err)
	}
	_, v = b.n.Store.Doc()
	if err := rename(b.n, "Bens"); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.n.CrewSince(v); !ok {
		t.Fatal("the new creator's change is not sent")
	}
	if _, err := b.n.UpdateCrew(func(d *CrewDoc) error { d.Ended = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.n.CrewSince(v); ok {
		t.Fatal("deleted: sent by the way")
	}
}
