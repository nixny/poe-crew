package main

import (
	"errors"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
)

// The game log read again in a crew without a server: not before the crew was asked what it knows, then once, and the
// others get the numbers.
func TestHistoryWithoutAServer(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna, ben := player(t), player(t)
	if _, _, err := anna.p2pHistory(nil); err == nil {
		t.Error("no crew, and no error")
	}
	anna.do(t, "create", p2pIn{Crew: "Verlauf", Name: "Anna", Consent: true})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	run := anna.p2pNow()
	me := run.node.ID.ID()
	waitFor(t, "both know each other", func() bool {
		return len(run.node.Store.Players()) == 2 && len(ben.p2pNow().node.Store.Players()) == 2
	})
	pr, _ := run.node.Store.Profile(me)
	pr.Characters = []p2p.Character{{Name: "IceAnna"}}
	if _, err := run.node.SetProfile(pr); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-100 * 24 * time.Hour).Unix()
	lines := []*core.LogEvent{
		{Kind: "level", Character: "IceAnna", Class: "Witch", Level: 2, At: at, Line: "aaaaaaaaaaaa"},
		{Kind: "death", Character: "IceAnna", Area: "Clearfell", AreaID: "G1_2", At: at + 60, Line: "bbbbbbbbbbbb"},
		{Kind: "death", Character: "Fremder", At: at + 61, Line: "cccccccccccc"},
		{Kind: "area_name", Area: "Clearfell", At: at, Line: "dddddddddddd"},
	}
	deaths, levels := 0, 0
	waitFor(t, "the lines are taken", func() bool {
		d, l, err := anna.p2pHistory(lines)
		if err != nil && !errors.Is(err, errHistoryLater) {
			t.Fatal(err)
		}
		deaths, levels = deaths+d, levels+l
		return err == nil
	})
	if d, l, err := anna.p2pHistory(lines); d+l != 0 || err != nil {
		t.Errorf("the second time: %d deaths, %d levels, %v", d, l, err)
	}
	waitFor(t, "Ben has the numbers", func() bool {
		for _, p := range ben.p2pNow().node.Store.Players() {
			if ch := p.Characters["IceAnna"]; p.ID == me && ch != nil {
				return ch.Deaths == 1 && ch.Level == 2 && p.Deaths == 1
			}
		}
		return false
	})
}

// Right after the app's start the crew was not reached yet: the lines are not kept here, the caller is to come again.
func TestHistoryWaitsForTheCrew(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Reihe", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	run := a.p2p
	a.mu.Lock()
	a.set.P2PPeers = []string{"http://127.0.0.1:1"} // a crew mate the app has not reached yet
	a.mu.Unlock()
	a.plays("A")
	line := []*core.LogEvent{{Kind: "death", Character: "A", At: time.Now().Unix() - 1000, Line: "aaaaaaaaaaaa"}}
	if _, _, err := a.p2pHistory(line); !errors.Is(err, errHistoryLater) {
		t.Fatalf("%v, want errHistoryLater", err)
	}
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "A", Line: "bbbbbbbbbbbb"})
	run.mu.Lock()
	run.synced = true
	run.mu.Unlock()
	if d, _, err := a.p2pHistory(line); d != 1 || err != nil {
		t.Fatalf("%d deaths, %v", d, err)
	}
	if p := run.node.Store.Players()[0]; p.Deaths != 2 { // the live one that waited, and the one from the log
		t.Errorf("%d deaths, want 2", p.Deaths)
	}
}
