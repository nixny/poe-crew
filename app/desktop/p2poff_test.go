package main

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
)

// One of the crew is not there, which is how it mostly is: the cards do not wait for the app that does not
// answer (found by the Mac session on 23.12.: they came 8 to 28 seconds late).
func TestCardsWhileSomeoneIsAway(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo", "Dina")
	anna, ben, cleo, dina := as[0], as[1], as[2], as[3]
	for _, a := range as {
		a.mu.Lock()
		a.set.Overlay, a.set.OverlayAnyTime = true, true
		a.mu.Unlock()
	}
	addr := strings.TrimPrefix(cleo.p2pState()["addr"].(string), "http://")
	cleo.p2pStop()
	ln, err := net.Listen("tcp", addr) // like a PC that is switched off: nothing refuses, nothing answers
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	deaths := func(a *app) (n int) {
		for _, e := range a.cards.after(0) {
			if e.Kind == "death" || e.Kind == "streak" {
				n++
			}
		}
		return n
	}
	var worst time.Duration
	for i := 1; i <= 4; i++ {
		if i%2 == 0 { // the others are in the middle of a round
			anna.p2pNudge()
			dina.p2pNudge()
			time.Sleep(time.Second)
		}
		ben.p2pEvent(&core.LogEvent{Kind: "area_name", Area: "Clearfell"}) // travels with the next round only
		t0 := time.Now()
		ben.dies()
		waitFor(t, "Ben's death is a card for everyone", func() bool { return deaths(anna) == i && deaths(dina) == i && deaths(ben) == i })
		worst = max(worst, time.Since(t0))
	}
	t.Logf("the latest card after %.1f s", worst.Seconds())
	if worst > 4*time.Second {
		t.Fatal("too late")
	}
}

// The first of the crew to play in the evening: nobody else is there, and the own cards come at once all the same, each
// of them. They waited two minutes for the crew, then came all together, the first streak cards not at all (measured by
// the Mac session on 23.12.). What has to wait is only the events' numbers.
func TestFirstToPlaySeesOwnCards(t *testing.T) {
	as := crewOf(t, "Anna", "Ben")
	anna, ben := as[0], as[1]
	addr := strings.TrimPrefix(ben.p2pState()["addr"].(string), "http://")
	ben.p2pStop()
	ln, err := net.Listen("tcp", addr) // Ben's PC is off
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	anna.plays("Hero")
	anna.p2pStop()
	anna.mu.Lock()
	anna.set.Overlay, anna.set.OverlayAnyTime = true, true
	anna.mu.Unlock()
	anna.resumeP2P() // Anna's PC starts
	node := anna.p2pNow().node
	first := node.Store.NextSeq(node.ID.ID())
	before := anna.deathsOf(anna)

	cards := func() (kinds []string) {
		for _, e := range anna.cards.after(0) {
			if e.Kind == "death" || e.Kind == "streak" {
				kinds = append(kinds, e.Kind+strconv.Itoa(e.Count))
			}
		}
		return kinds
	}
	for i, want := range []string{"death0", "streak2", "streak3", "streak4"} {
		t0 := time.Now()
		anna.p2pEvent(&core.LogEvent{Kind: "death", Character: "Hero", Line: "line" + strconv.Itoa(i)})
		for len(cards()) <= i && time.Since(t0) < 4*time.Second {
			time.Sleep(20 * time.Millisecond)
		}
		if got := cards(); len(got) != i+1 || got[i] != want {
			t.Fatalf("death %d, after %.1f s: cards %v, want %s", i+1, time.Since(t0).Seconds(), got, want)
		}
		if n := anna.deathsOf(anna); n != before+i+1 {
			t.Fatalf("the dashboard says %d deaths, want %d", n, before+i+1)
		}
	}
	if n := node.Store.NextSeq(node.ID.ID()); n != first {
		t.Fatalf("numbered before the crew was asked: next %d, was %d", n, first)
	}

	// Anna's app is closed and started again before anybody came: nothing is lost, and nothing shown twice.
	anna.p2pStop()
	shown := len(cards())
	anna.resumeP2P()
	if n := anna.deathsOf(anna); n != before+4 {
		t.Fatalf("after a restart %d deaths, want %d", n, before+4)
	}

	// Ben comes: now the events get their numbers, once, and Ben has them.
	ln.Close()
	ben.resumeP2P()
	waitFor(t, "Ben has Anna's deaths", func() bool { return ben.deathsOf(anna) == before+4 })
	node = anna.p2pNow().node
	if n := node.Store.NextSeq(node.ID.ID()); n < first+4 || anna.deathsOf(anna) != before+4 || len(cards()) != shown {
		t.Fatalf("next %d (was %d), %d deaths, cards %v", n, first, anna.deathsOf(anna), cards())
	}
}
