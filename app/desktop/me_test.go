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

// "No connection" goes as soon as the server answers again: the page is told although the profile is the same as before,
// and while something is wrong it asks again after seconds, not after a minute (the note stood there for up to two
// minutes after the server was back, 28.12.).
func TestServerBackIsToldAtOnce(t *testing.T) {
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"id":"a","name":"Lena","characters":[]}`))
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	shown := func() any {
		return a.handleState(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil)).(map[string]any)["error"]
	}
	if got := shown(); got != "" {
		t.Fatalf("at the start: %v", got)
	}
	// since: how long ago the last look was; the page's own look must do the rest.
	turns := func(want string, since time.Duration) {
		t.Helper()
		n := a.changes.Load()
		a.mu.Lock()
		a.meAt = time.Now().Add(-since)
		a.mu.Unlock()
		shown()
		for deadline := time.Now().Add(30 * time.Second); a.changes.Load() == n; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("the page was never told that the error is %q now", want)
			}
		}
		if got := shown(); got != want {
			t.Fatalf("error %v, want %q", got, want)
		}
	}
	down.Store(true)
	turns("network", 2*time.Minute)
	down.Store(false)
	turns("", meRetry+time.Second)
}

// What was asked with an older sign-in changes nothing when the answer comes after a new one: "your sign-in ran out"
// took the new sign-in away, and a profile came back after signing out.
func TestLateAnswerOfAnOlderSignIn(t *testing.T) {
	asked, answer := make(chan bool), make(chan int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- true
		if code := <-answer; code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		w.Write([]byte(`{"id":"old","name":"Old","characters":[]}`))
	}))
	defer srv.Close()
	for _, c := range []struct {
		name          string
		code          int
		server, token string // what the settings hold when the answer comes
	}{
		{"ran out, signed in anew", http.StatusUnauthorized, srv.URL, "new"},
		{"signed out", http.StatusOK, srv.URL, ""},
		{"another server", http.StatusOK, "http://127.0.0.1:1", "old"},
		{"server error, signed in anew", http.StatusBadGateway, srv.URL, "new"},
	} {
		a := testApp(t)
		a.set.Server, a.set.Token = srv.URL, "old"
		a.mu.Lock()
		cl := a.client()
		a.mu.Unlock()
		done := make(chan bool)
		go func() { done <- a.fetchMe(cl) }()
		<-asked
		a.mu.Lock()
		a.set.Server, a.set.Token = c.server, c.token
		a.mu.Unlock()
		answer <- c.code
		if <-done {
			t.Errorf("%s: the old answer counts as a change", c.name)
		}
		if a.set.Token != c.token || a.me != nil || a.lastErr != "" {
			t.Errorf("%s: token %q, profile %v, error %q", c.name, a.set.Token, a.me, a.lastErr)
		}
	}
}
