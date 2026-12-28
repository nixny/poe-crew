package p2p

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"poecrew/crewstate"
)

func pastLines(n int, from time.Time) (out []PastLine) {
	for i := range n {
		l := PastLine{At: from.Add(time.Duration(i) * time.Hour).Unix(), Line: fmt.Sprintf("m%011d", i)}
		if i%10 == 0 && i/10+2 <= 99 {
			l.Level, l.Class = i/10+2, "Witch"
		} else {
			l.AreaID, l.Area = "G1_2", "Clearfell with \"a\" long name"
		}
		out = append(out, l)
	}
	return out
}

// The log read again without a server: everybody gets the numbers, nobody a card or a piece of news, and as often as it
// is read nothing counts twice, live or not.
func TestPast(t *testing.T) {
	a, b, _ := crewOfThree(t)
	me := a.n.ID.ID()
	lists(a.n, "AnnaSorc")
	a.n.AddEvent(Event{Type: "area", Area: "The Riverbank", AreaID: "G1_1"})
	a.n.AddEvent(Event{Type: "death", Character: "AnnaSorc", Line: "live00000001"})
	mustSync(t, b, a)
	feed := len(b.n.Store.APIFeed(b.n.ID.ID()))
	last := func(n *Node) int64 { return n.Store.replay().lastAt[me] }
	seen := last(b.n)

	old := t0.Add(-300 * 24 * time.Hour)
	lines := append(pastLines(600, old), PastLine{At: t0.Unix(), Line: "live00000001"})
	t1 := t0.Add(time.Hour)
	for _, p := range []*peer{a, b} {
		p.n.Now = func() time.Time { return t1 }
	}
	recs, deaths, levels, err := a.n.AddPast(map[string][]PastLine{"annasorc": lines, "Fremder": pastLines(5, old)})
	if err != nil || deaths != 540 || levels != 60 {
		t.Fatalf("%d deaths, %d levels, %v", deaths, levels, err)
	}
	size := 0
	for _, r := range recs {
		if len(r.Body) > maxEventBody || strings.Contains(r.Body, "Fremder") {
			t.Fatalf("a body of %d: %s", len(r.Body), r.Body)
		}
		size += len(r.Body)
	}
	t.Logf("600 lines in %d events, %d bytes", len(recs), size)
	if recs, deaths, levels, err = a.n.AddPast(map[string][]PastLine{"AnnaSorc": lines}); len(recs)+deaths+levels != 0 || err != nil {
		t.Fatalf("the second time: %d events, %d deaths, %d levels, %v", len(recs), deaths, levels, err)
	}
	mustSync(t, b, a)
	check := func(what string, n *Node, deaths int) {
		t.Helper()
		m := n.Store.replay().game.Member(me)
		if ch := m.Char("AnnaSorc"); ch.Deaths != deaths || ch.Level != 61 || ch.Class != "Witch" || ch.LevelAt[1] != old.Unix() || m.P.LastArea != "The Riverbank" || m.P.StreakN != 1 {
			t.Fatalf("%s: %+v, last area %q, streak %d", what, ch.Char, m.P.LastArea, m.P.StreakN)
		}
	}
	check("Ben", b.n, 541)
	b.n.Store.rp = nil
	check("Ben, replayed", b.n, 541)
	if n := len(b.n.Store.APIFeed(b.n.ID.ID())); n != feed {
		t.Errorf("the crew's feed: %d entries, then %d", feed, n)
	}
	if last(b.n) != seen {
		t.Error("reading the log looks like playing")
	}

	// The live reading comes across a line of these again: counted already.
	a.n.AddEvent(Event{Type: "death", Character: "AnnaSorc", Line: lines[1].Line})
	check("a line read again", a.n, 541)
	a.n.AddEvent(Event{Type: "death", Character: "AnnaSorc", Line: "live00000002"})
	if n := a.n.Store.replay().game.Member(me).Char("AnnaSorc").Deaths; n != 542 {
		t.Errorf("%d deaths, want 542", n)
	}
}

// A held event (this copy waits for the crew) that the crew has as a line of the log read again counts once. And what an
// app recorded without marks is not counted again.
func TestPastAndWhatIsKnown(t *testing.T) {
	a, b, _ := crewOfThree(t)
	me := a.n.ID.ID()
	lists(a.n, "AnnaSorc")
	mustSync(t, b, a)
	line := PastLine{At: t0.Unix() - 500, Line: "abcdefghijkl"}
	if _, n, _, err := a.n.AddPast(map[string][]PastLine{"AnnaSorc": {line}}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	mustSync(t, b, a)

	lost := &Node{ID: a.n.ID, Store: NewStore(a.n.Store.CrewID(), a.n.Store.root), Now: a.n.Now}
	all, _ := b.n.Store.Missing(Summary{CrewID: a.n.Store.CrewID()}, 100)
	for _, r := range all { // everything but Anna's events
		if r.Kind != KindEvent {
			lost.Store.Add(r)
		}
	}
	if err := lost.Hold(Event{Type: "death", Character: "AnnaSorc", Line: line.Line}, t0); err != nil {
		t.Fatal(err)
	}
	lost.Store.AddAll(all)
	lost.Settle()
	if n := lost.Store.replay().game.Member(me).Char("AnnaSorc").Deaths; n != 1 {
		t.Errorf("held and given back: %d deaths, want 1", n)
	}

	a.n.AddEventAt(Event{Type: "death", Character: "AnnaSorc"}, t0)
	a.n.AddEventAt(Event{Type: "death", Character: "AnnaSorc"}, t0.Add(time.Hour))
	a.n.Now = func() time.Time { return t0.Add(3 * time.Hour) }
	at := func(d time.Duration, mark string) PastLine { return PastLine{At: t0.Add(d).Unix(), Line: mark} }
	_, n, _, _ := a.n.AddPast(map[string][]PastLine{"AnnaSorc": {at(-time.Second, "x1"), at(time.Hour, "x2"), at(-time.Hour, "y1"), at(2*time.Hour, "y2")}})
	if n != 2 {
		t.Errorf("%d deaths beside those without marks, want 2", n)
	}
}

// With and without a server the same lines bring the same numbers.
func TestPastLikeAServer(t *testing.T) {
	a, _, _ := crewOfThree(t)
	me := a.n.ID.ID()
	lists(a.n, "AnnaSorc")
	lines := pastLines(80, t0.Add(-90*24*time.Hour))
	if _, _, _, err := a.n.AddPast(map[string][]PastLine{"AnnaSorc": lines}); err != nil {
		t.Fatal(err)
	}
	got := a.n.Store.replay().game.Member(me)
	m := &crewstate.Member{ID: me, P: &crewstate.Player{}, Chars: []*crewstate.Character{{Name: "AnnaSorc"}}}
	g := &crewstate.Game{Crew: &crewstate.Crew{}, Members: []*crewstate.Member{m}}
	e := Event{Character: "AnnaSorc", Past: lines}
	g.Past(m, e.past(), t0.Unix())
	if a, b := fmt.Sprintf("%+v %v", got.Char("AnnaSorc").Char, got.P.AreaDeaths), fmt.Sprintf("%+v %v", m.Chars[0].Char, m.P.AreaDeaths); a != b {
		t.Errorf("without a server %s\nwith one %s", a, b)
	}
}
