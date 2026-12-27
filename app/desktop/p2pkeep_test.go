package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
)

// The run of a deleted crew stays behind as its ghost and still writes its copy now and then. By then the game log
// belongs to what came after that crew: the ghost must not take the place in it back to the day of the deletion.
func TestGhostLeavesTheLogPlaceAlone(t *testing.T) {
	a := ghostApp(t)
	run := a.p2pNow()
	owed := true
	waitFor(t, "the place in the log on disk", func() bool { a.logPlace(run, 500, &owed); return !owed })
	if _, err := a.p2pAction("end", p2pIn{Name: "Weg"}); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.set.LogOffset = 9000 // days later: the log loop has read on without a crew
	a.save()
	a.mu.Unlock()
	run.node.Changed() // a member of the deleted crew was reached
	waitFor(t, "the ghost wrote its copy", func() bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		return !run.dirty
	})
	time.Sleep(300 * time.Millisecond)
	s, err := core.LoadSettings(a.settingsPath)
	if err != nil || s.LogOffset != 9000 {
		t.Fatalf("the ghost took the place in the log back to %d (%v)", s.LogOffset, err)
	}
}

// The app ends hard while it waits for a member who does not answer. What the others have heard of by then must be in
// the copy on disk: else the next number is given twice. And when the line is read again at the next start, the death
// still counts once, also if the copy had lost it and got it back from the others.
func TestHardEndAfterTheOthersKnow(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Hart", Name: "Anna", Consent: true})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	waitFor(t, "both know each other", func() bool {
		return len(anna.p2pNow().node.Store.Players()) == 2 && len(ben.p2pNow().node.Store.Players()) == 2
	})
	ben.plays("Hero")
	hold, in := make(chan struct{}), make(chan struct{}, 100)
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		in <- struct{}{}
		<-hold
		http.Error(w, "x", http.StatusInternalServerError)
	}))
	t.Cleanup(silent.Close)
	t.Cleanup(func() { close(hold) })
	time.Sleep(time.Second) // what joining set off is written
	_, path, _ := ben.p2pPaths()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ben.mu.Lock()
	ben.set.P2PPeers = []string{silent.URL}
	ben.mu.Unlock()
	ben.p2pNudge()
	<-in // Ben's round waits now

	line := &core.LogEvent{Kind: "death", Character: "Hero", Line: "abcdef012345"}
	ben.p2pEvent(line)
	waitFor(t, "Anna hears of the death", func() bool { return anna.deathsOf(ben) == 1 })
	onDisk, err := os.ReadFile(path) // the PC goes off now
	if err != nil {
		t.Fatal(err)
	}
	deaths := func(b []byte) (n int) {
		f := path + ".look"
		os.WriteFile(f, b, 0o600)
		defer os.Remove(f)
		st, err := p2p.LoadStore(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range st.Feed(100) {
			if e.Type == "death" {
				n++
			}
		}
		return n
	}
	if deaths(onDisk) != 1 {
		t.Fatal("Anna has the death, Ben's copy on disk does not")
	}

	for what, copy := range map[string][]byte{"with the death in the copy": onDisk, "with a copy from before": before} {
		dir := t.TempDir()
		key, _, _ := ben.p2pPaths()
		again := testApp(t)
		again.settingsPath = dir + "/settings.json"
		again.set.Onboarded, again.set.P2P = true, true
		k2, p2, _ := again.p2pPaths()
		b, err := os.ReadFile(key)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(again.p2pDir(), 0o700)
		os.WriteFile(k2, b, 0o600)
		os.WriteFile(p2, copy, 0o600)
		if deaths(copy) > 1 {
			t.Fatal("test: two deaths")
		}
		again.gate.seen(&again.gate.asked)
		again.resumeP2P()
		t.Cleanup(again.p2pStop)
		again.p2pEvent(line) // the line is read again
		waitFor(t, "the crew was reached "+what, func() bool {
			run := again.p2pNow()
			run.mu.Lock()
			defer run.mu.Unlock()
			return run.synced
		})
		counts := func(line string) (n int) { // by the line: Anna may have heard of the next death of the round before
			for _, e := range again.p2pNow().node.Store.Feed(100) {
				if e.Type == "death" && e.Line == line {
					n++
				}
			}
			return n
		}
		if n := counts(line.Line); n != 1 {
			t.Fatalf("%s: read again, the death counts %d times", what, n)
		}
		next := "next " + what
		again.p2pEvent(&core.LogEvent{Kind: "death", Character: "Hero", Line: next})
		if n := counts(next); n != 1 {
			t.Fatalf("%s: the next death counts %d times", what, n)
		}
		again.p2pStop()
	}
}
