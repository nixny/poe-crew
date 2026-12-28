package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"poecrew/media"
	"poecrew/p2p"
)

// The creator changes the crew while a round waits for a member who does not answer: the others hear of every change at
// once, not when the round is over 15 seconds later (measured by the Mac session, 28.12.).
func TestCrewChangesDoNotWaitForTheSilent(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Eilig", Name: "Anna", Consent: true})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	waitFor(t, "both know each other", func() bool {
		return len(anna.p2pNow().node.Store.Players()) == 2 && len(ben.p2pNow().node.Store.Players()) == 2
	})
	hold, in := make(chan struct{}), make(chan struct{}, 100)
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		in <- struct{}{}
		<-hold
		http.Error(w, "x", http.StatusInternalServerError)
	}))
	t.Cleanup(silent.Close)
	t.Cleanup(func() { close(hold) })
	time.Sleep(time.Second)               // what joining set off is through
	for _, a := range []*app{ben, anna} { // both know the silent one: Ben does not come and ask meanwhile either
		a.mu.Lock()
		a.set.P2PPeers = []string{silent.URL}
		a.mu.Unlock()
		a.p2pNudge()
		<-in // this round waits now
	}
	time.Sleep(time.Second) // and is through with the one who answers
	run := anna.p2pNow()
	rounds := func() time.Time {
		run.mu.Lock()
		defer run.mu.Unlock()
		return run.lastSync
	}
	before := rounds()
	for i, off := range []bool{true, false, true} {
		if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error { return d.SetStdOff(media.StdGifs, off) }); err != nil {
			t.Fatal(err)
		}
		_, want := run.node.Store.Doc()
		waitFor(t, "Ben hears of the change", func() bool {
			doc, v := ben.p2pNow().node.Store.Doc()
			return v >= want && doc.StdOff.Has(media.StdGifs) == off
		})
		if rounds() != before {
			t.Fatalf("change %d came only with the end of the round", i+1)
		}
	}
}
