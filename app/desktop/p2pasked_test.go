package main

import (
	"os"
	"testing"
	"time"

	"poecrew/app/core"
)

// Ben sits behind a firewall: he can ask, but nobody reaches him. What Anna's app saw right after its start waited two
// minutes for him (found by the Mac session, 25.12.). His asking is an exchange with the crew too, unless he knows
// events of Anna that her copy has lost: then those come first, and no number is given twice.
func TestAskedByOneNobodyReaches(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna := player(t)
	anna.do(t, "create", p2pIn{Crew: "Wand", Name: "Anna", Consent: true})
	ben := mateJoins(t, anna.code(t), "Ben")
	pr, _ := ben.n.Store.Profile(ben.n.ID.ID())
	pr.Addrs = []string{"http://127.0.0.1:1"}
	if _, err := ben.n.SetProfile(pr); err != nil {
		t.Fatal(err)
	}
	addr := func() string {
		t.Helper()
		up := ""
		waitFor(t, "Anna is there", func() bool {
			run := anna.p2pNow()
			run.mu.Lock()
			defer run.mu.Unlock()
			up = run.addr
			return run.up && up != ""
		})
		return up
	}
	ask := func() {
		t.Helper()
		if err := ben.n.Sync(t.Context(), addr()); err != nil {
			t.Fatal(err)
		}
	}
	me := anna.p2pNow().node.ID.ID()
	bens := func() (n int) {
		for _, e := range ben.n.Store.Feed(100) {
			if e.Type == "death" && e.Player == me {
				n++
			}
		}
		return n
	}
	dies := func(line string) {
		anna.p2pEvent(&core.LogEvent{Kind: "death", Character: "Hero", Line: line})
	}
	again := func() {
		anna.p2pStop()
		anna.gate.seen(&anna.gate.asked)
		anna.resumeP2P()
	}
	ask()
	anna.plays("Hero")
	again()
	_, path, _ := anna.p2pPaths()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	dies("aaaaaaaaaaaa")
	time.Sleep(time.Second) // a round of Anna's own, which reaches nobody
	if n := anna.p2pNow().node.Store.NextSeq(me); n != 1 {
		t.Fatalf("numbered before anybody was met (next %d)", n)
	}
	ask()
	if bens() != 1 {
		t.Fatalf("Ben asked and got %d deaths", bens())
	}

	// Anna's copy is one from before that death.
	anna.p2pStop()
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	again()
	dies("bbbbbbbbbbbb")
	ask() // brings the lost one back
	if n := anna.p2pNow().node.Store.NextSeq(me); n != 2 {
		t.Fatalf("the new death took the number of the lost one (next %d)", n)
	}
	ask()
	if a, b := anna.deathsOf(anna), bens(); a != 2 || b != 2 {
		t.Fatalf("deaths: Anna has %d, Ben %d, want 2", a, b)
	}
}
