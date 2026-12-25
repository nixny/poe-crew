package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// The app page's profile follows the server: a character added there (in the dashboard, or in solo by the first
// level-up) shows up within a minute, and a server that stops answering keeps the last profile on the page.
func TestProfileRefreshes(t *testing.T) {
	var chars atomic.Value
	chars.Store(`[]`)
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"id":"a","name":"Lena","characters":` + chars.Load().(string) + `}`))
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	count := func() int {
		a.handleState(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil))
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.me == nil {
			return -1
		}
		return len(a.me.Characters)
	}
	waitFor := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if count() == want {
				return
			}
		}
		t.Fatalf("characters never became %d (now %d)", want, count())
	}
	if count() != 0 {
		t.Fatal("first fetch")
	}
	chars.Store(`[{"id":"c","name":"VMSolo","main":true}]`)
	if count() != 0 {
		t.Fatal("fetched again before a minute passed")
	}
	a.mu.Lock()
	a.meAt = time.Time{} // a level-up was sent (events.go) or a minute passed
	a.mu.Unlock()
	waitFor(1)

	down.Store(true)
	a.mu.Lock()
	a.meAt = time.Time{}
	a.mu.Unlock()
	count()
	time.Sleep(200 * time.Millisecond)
	if count() != 1 {
		t.Fatal("a failed refresh emptied the profile")
	}
}

// "The crew could not start" is said only while a crew is switched on and does not run: after leaving it the note
// stayed on the overview until the app was started anew (found by the Mac session, 24.12.). Another error stays.
func TestCrewStartErrorGoesWithTheCrew(t *testing.T) {
	state := func(a *app) any {
		return a.handleState(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil)).(map[string]any)["error"]
	}
	for _, code := range []string{"p2p.start", "p2p.outdated"} {
		a := testApp(t)
		a.set.P2P, a.lastErr = true, code
		if got := state(a); got != code {
			t.Fatalf("%s while the crew is on and does not run: %v", code, got)
		}
		a.set.P2P = false // the player left it
		if got := state(a); got != "" {
			t.Fatalf("%s after leaving the crew: %v", code, got)
		}
	}
	a := testApp(t)
	a.lastErr = "server.unreachable"
	if got := state(a); got != "server.unreachable" {
		t.Fatalf("another error must stay: %v", got)
	}
}
