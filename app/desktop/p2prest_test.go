package main

import (
	"net"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
)

// A crew without a server rests like every other (live.go): at rest its copy stays open for the app page and the
// dashboard, nobody can reach this app and it asks nobody; when it wakes it opens the way again and catches up.
func TestCrewWithoutServerRests(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited in vain: %s", what)
			}
		}
	}
	up := func(a *app) bool {
		run := a.p2pNow()
		run.mu.Lock()
		defer run.mu.Unlock()
		return run.up
	}
	addrOf := func(a *app) string {
		run := a.p2pNow()
		run.mu.Lock()
		defer run.mu.Unlock()
		return strings.TrimPrefix(run.addr, "http://")
	}
	sleep := func(a *app) { // nobody asked for a long time
		old := time.Now().Add(-time.Hour).UnixNano()
		a.gate.asked.Store(old)
		a.gate.invite.Store(old)
		a.p2pNudge()
	}

	anna, ben := testApp(t), testApp(t)
	anna.set.Onboarded, ben.set.Onboarded = true, true // the assistant is done: it does not keep the apps awake
	anna.gate.seen(&anna.gate.asked)                   // what handleP2P does for every action of the player
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Ruhe", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(anna.p2pStop)
	wait("Anna's way opens after creating", func() bool { return up(anna) })
	out, err := anna.p2pAction("invite", p2pIn{Name: "Ben", Days: 1})
	if err != nil {
		t.Fatal(err)
	}
	anna.gate.asked.Store(0)
	if !anna.awake() {
		t.Fatal("an invitation was just made: the app has to stay reachable for the friend")
	}
	ben.gate.seen(&ben.gate.asked)
	if _, err := ben.p2pAction("join", p2pIn{Code: out.(map[string]any)["code"].(string), Name: "Ben", Consent: true}); err != nil {
		t.Fatalf("join: %v", err)
	}
	t.Cleanup(ben.p2pStop)
	wait("Anna learns of Ben", func() bool { return len(anna.p2pNow().node.Store.Players()) == 2 })

	// Anna rests.
	was := addrOf(anna)
	sleep(anna)
	wait("Anna's way closes at rest", func() bool { return !up(anna) })
	if c, err := net.DialTimeout("tcp", was, time.Second); err == nil {
		c.Close()
		t.Fatal("at rest the app still listens for the others")
	}
	st := anna.p2pState()
	if st["resting"] != true || st["running"] != true || st["crew"] != "Ruhe" || len(st["players"].([]p2p.PlayerStats)) != 2 {
		t.Fatalf("at rest the app page still shows the crew, marked as resting: resting=%v running=%v crew=%v", st["resting"], st["running"], st["crew"])
	}
	if got := anna.p2pNow().addr; got == "" {
		t.Fatal("the own address is forgotten at rest; the next invitation would lack it")
	}

	// Ben plays meanwhile. Anna hears nothing of it while she rests.
	ben.gate.seen(&ben.gate.asked)
	ben.plays("Benchar")
	ben.p2pEvent(&core.LogEvent{Kind: "level", Character: "Benchar", Class: "Monk", Level: 12})
	has := func(a *app) bool {
		for _, it := range a.p2pNow().node.Store.Feed(20) {
			if it.Character == "Benchar" && it.Level == 12 {
				return true
			}
		}
		return false
	}
	wait("Ben's own level is recorded", func() bool { return has(ben) })
	time.Sleep(1500 * time.Millisecond)
	if has(anna) || up(anna) {
		t.Fatal("at rest nothing should arrive")
	}

	// The dashboard is opened: Anna wakes and catches up.
	anna.gate.seen(&anna.gate.asked)
	anna.p2pNudge()
	wait("Anna's way opens again", func() bool { return up(anna) })
	wait("Anna catches up on what Ben did", func() bool { return has(anna) })
	if st := anna.p2pState(); st["resting"] != false {
		t.Fatal("awake again, but the state still says resting")
	}
}

// The app starts with the PC and rests for hours before the game. What a crew without a server ties to "since the
// start" must count from when the way to the others opens: own events are not numbered before the crew was asked (a
// restored copy may lack some of its own). And before it rests again, what is new goes to the crew's meeting point.
func TestCrewWithoutServerLongRest(t *testing.T) {
	f := withHooks(t)
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited in vain: %s", what)
			}
		}
	}
	a := testApp(t)
	a.set.Onboarded = true
	a.gate.seen(&a.gate.asked)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Ruhe", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.set.P2P, a.set.P2PPeers = true, []string{"http://127.0.0.1:1"} // a crew mate nobody reaches
	a.mu.Unlock()
	a.plays("Hero")
	a.p2pStop()

	// The PC starts, nobody plays.
	a.gate.asked.Store(0)
	a.resumeP2P()
	t.Cleanup(a.p2pStop)
	run := a.p2pNow()
	state := func() (up, started bool) {
		run.mu.Lock()
		defer run.mu.Unlock()
		return run.up, !run.started.IsZero()
	}
	if up, started := state(); up || started {
		t.Fatalf("at rest since the start: way open %v, counting %v", up, started)
	}
	next := func() int64 { return run.node.Store.NextSeq(run.node.ID.ID()) }
	first := next()
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "Hero"}) // the game's first line, before the app noticed the game
	if next() != first || a.deathsOf(a) != 1 {
		t.Fatalf("numbered before the crew was asked, or not shown: next %d, %d deaths", next(), a.deathsOf(a))
	}
	a.gate.seen(&a.gate.asked)
	a.p2pNudge()
	wait("the way opens", func() bool { up, started := state(); return up && started })
	if next() != first {
		t.Fatal("two minutes for the first exchange")
	}
	run.mu.Lock()
	run.started = time.Now().Add(-3 * time.Minute) // nobody answered for that long
	run.mu.Unlock()
	a.p2pNudge()
	wait("the event is recorded after all", func() bool { return next() == first+1 })

	// One more just before the rest, for who plays later.
	a.do(t, "meet", p2pIn{Channel: testHook})
	waitFor(t, "a first round", func() bool { return a.p2pState()["meet_at"] != nil })
	time.Sleep(1500 * time.Millisecond) // it is over
	n, _ := f.count()
	a.p2pEvent(&core.LogEvent{Kind: "area_name", Area: "Clearfell"})
	a.gate.asked.Store(time.Now().Add(-time.Hour).UnixNano())
	a.p2pNudge()
	wait("the way closes", func() bool { up, _ := state(); return !up })
	wait("the last events are at the meeting point", func() bool { m, _ := f.count(); return m > n })
}

// A new address or app version is announced without losing what the player set on the profile page.
func TestAnnounceKeepsProfile(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Titel", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	n := a.p2pNow().node
	prof, _ := n.Store.Profile(n.ID.ID())
	prof.Title, prof.Characters, prof.Version = "deaths_10", []p2p.Character{{Name: "Hero", Main: true}}, "older"
	if _, err := n.SetProfile(prof); err != nil {
		t.Fatal(err)
	}
	a.p2pAnnounce()
	if p, _ := n.Store.Profile(n.ID.ID()); p.Version != version || p.Title != "deaths_10" || len(p.Characters) != 1 {
		t.Fatalf("announced: %+v", p)
	}
}

// A crew deleted while a member rests: for the creator it is gone at once, and the member learns of it when their
// app wakes, from the ghost the creator's app keeps (found by the Mac session: before, the crew lived on there).
func TestDeletedCrewReachesRestingMember(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited in vain: %s", what)
			}
		}
	}
	up := func(run *p2pRun) bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		return run.up
	}
	anna, ben := testApp(t), testApp(t)
	anna.set.Onboarded, ben.set.Onboarded = true, true
	anna.gate.seen(&anna.gate.asked)
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Weg", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(anna.p2pStop)
	t.Cleanup(anna.ghostStop)
	out, err := anna.p2pAction("invite", p2pIn{Name: "Ben", Days: 1})
	if err != nil {
		t.Fatal(err)
	}
	ben.gate.seen(&ben.gate.asked)
	if _, err := ben.p2pAction("join", p2pIn{Code: out.(map[string]any)["code"].(string), Name: "Ben", Consent: true}); err != nil {
		t.Fatalf("join: %v", err)
	}
	t.Cleanup(ben.p2pStop)
	wait("Anna learns of Ben", func() bool { return len(anna.p2pNow().node.Store.Players()) == 2 })
	wait("Ben has Anna's address", func() bool { return len(ben.p2pPeers(ben.p2pNow())) > 0 })

	// Ben rests; Anna deletes the crew.
	benRun := ben.p2pNow()
	old := time.Now().Add(-time.Hour).UnixNano()
	ben.gate.asked.Store(old)
	ben.p2pNudge()
	wait("Ben's way closes at rest", func() bool { return !up(benRun) })
	anna.gate.seen(&anna.gate.asked)
	t0 := time.Now()
	if _, err := anna.p2pAction("end", p2pIn{Name: "Weg"}); err != nil {
		t.Fatalf("end: %v", err)
	}
	if d := time.Since(t0); d > 3*time.Second {
		t.Fatalf("deleting took %s; it must not wait for members who rest", d)
	}
	anna.mu.Lock()
	gone, ghost, endedAt := anna.p2p == nil && !anna.set.P2P, anna.ghost, anna.set.P2PEndedAt
	anna.mu.Unlock()
	if !gone || ghost == nil || endedAt == 0 {
		t.Fatal("for the creator the crew is gone at once, and its ghost stays to tell the others")
	}
	if st := anna.p2pState(); st["on"] != false || st["running"] != false {
		t.Fatalf("the app page still shows the deleted crew: %v", st)
	}
	time.Sleep(time.Second)
	if ben.p2pNow() == nil {
		t.Fatal("Ben rests: he cannot have heard yet")
	}

	// Ben's app wakes: it hears of the deletion from Anna's ghost and leaves.
	anna.gate.seen(&anna.gate.asked)
	ben.gate.seen(&ben.gate.asked)
	ben.p2pNudge()
	wait("Ben hears of the deletion and leaves", func() bool { return ben.p2pNow() == nil })
	wait("Ben is told why", func() bool {
		ben.mu.Lock()
		defer ben.mu.Unlock()
		return ben.lastErr == "p2p.crew_ended" && !ben.set.P2P
	})

	// A new crew ends the ghost.
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Neu", Name: "Anna", Consent: true}); err != nil {
		t.Fatalf("a new crew after deleting one: %v", err)
	}
	anna.mu.Lock()
	ghost, endedAt = anna.ghost, anna.set.P2PEndedAt
	anna.mu.Unlock()
	if ghost != nil || endedAt != 0 {
		t.Fatal("the ghost of the deleted crew should end when a new crew is made")
	}
	if st := anna.p2pState(); st["crew"] != "Neu" {
		t.Fatalf("the new crew: %v", st["crew"])
	}
}

// After a restart of the app the ghost goes on, until its time is over.
func TestGhostResumes(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna := testApp(t)
	anna.set.Onboarded = true
	anna.gate.seen(&anna.gate.asked)
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Weg", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := anna.p2pAction("end", p2pIn{Name: "Weg"}); err != nil {
		t.Fatal(err)
	}
	anna.ghostStop() // the app ends
	// Each start reads its settings anew: its own copy here, the loops of the app before may still be ending.
	settings := func(of *app) *core.Settings {
		of.mu.Lock()
		defer of.mu.Unlock()
		c := *of.set
		return &c
	}

	again := &app{settingsPath: anna.settingsPath, set: settings(anna), wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	again.resumeP2P()
	t.Cleanup(again.ghostStop)
	again.mu.Lock()
	g := again.ghost
	again.mu.Unlock()
	if g == nil || again.p2pNow() != nil {
		t.Fatal("after a restart the deleted crew is still passed on, and still no crew of the player")
	}
	again.ghostStop()

	// After its time: nothing is resumed for long; the loop ends the ghost and forgets the date.
	late := &app{settingsPath: anna.settingsPath, set: settings(again), wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	late.set.P2PEndedAt = time.Now().Add(-ghostKeep - time.Hour).Unix()
	late.resumeP2P()
	t.Cleanup(late.ghostStop)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		late.mu.Lock()
		done := late.ghost == nil && late.set.P2PEndedAt == 0
		late.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the ghost did not end after its time")
		}
	}
}

// A crew that cannot be opened (its port is taken, say) leaves nothing behind: the settings do not say "crew on"
// with no crew (found by the Mac session: the page showed a stopped crew until the next start).
func TestFailedCreateLeavesNoCrew(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:99999") // no such port: listening fails
	a := testApp(t)
	a.set.Onboarded = true
	if _, err := a.p2pAction("create", p2pIn{Crew: "Nichts", Name: "Anna", Consent: true}); err == nil {
		a.p2pStop()
		t.Fatal("creating should fail when the way cannot be opened")
	}
	a.mu.Lock()
	on, run := a.set.P2P, a.p2p
	a.mu.Unlock()
	if on || run != nil {
		t.Fatalf("a failed creating left a crew behind: on=%v running=%v", on, run != nil)
	}
	if st := a.p2pState(); st["on"] != false || st["running"] != false {
		t.Fatalf("the page is told of a crew that does not exist: %v", st)
	}
}
