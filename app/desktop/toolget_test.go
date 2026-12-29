package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Whoever is asked for prices can see what asks, and a server that says "too many requests" is left alone.
func TestToolGet(t *testing.T) {
	asked, status, after, agent := 0, 200, "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, agent = asked+1, r.Header.Get("User-Agent")
		if after != "" {
			w.Header().Set("Retry-After", after)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	get := func() error {
		r, err := toolGet(srv.Client(), srv.URL+"/x")
		if err == nil {
			r.Body.Close()
		}
		return err
	}
	if err := get(); err != nil || !strings.HasPrefix(agent, "PoECrew/"+version+" (contact: https://") {
		t.Fatalf("%v, asks as %q", err, agent)
	}
	status = 503 // no word about when: the callers' own pauses do
	get()
	if err := get(); err != nil || asked != 3 {
		t.Errorf("a server that is down: %v, asked %d times", err, asked)
	}
	status, after = 429, "1"
	get()
	if err := get(); !errors.Is(err, errToldToWait) || asked != 4 {
		t.Errorf("asked again at once: %v, %d times", err, asked)
	}
	status, after = 200, ""
	time.Sleep(1100 * time.Millisecond)
	if err := get(); err != nil || asked != 5 {
		t.Errorf("after the pause: %v, %d times", err, asked)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Duration{"": waitUsual, "x": waitUsual, "-5": waitUsual, "90": 90 * time.Second, "9999999": waitMost,
		now.Add(time.Hour).Format(http.TimeFormat): time.Hour, now.Add(-time.Hour).Format(http.TimeFormat): waitUsual} {
		if got := retryAfter(in, now); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

// A server that has nothing or says no is asked once a minute at most, also while there are no prices yet; only a line
// that is down is tried again soon.
func TestPricesPause(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; w.WriteHeader(404) }))
	old := exchangeURL
	exchangeURL = srv.URL + "/"
	defer func() { exchangeURL = old }()
	a, now := testApp(t), time.Now()
	a.pricesNow(now)
	n := asked
	if a.pricesNow(now.Add(20 * time.Second)); n == 0 || asked != n {
		t.Errorf("asked %d times, then %d", n, asked)
	}
	srv.Close()
	a.pricesNow(now.Add(2 * time.Minute))
	if !a.tools.prices.offline {
		t.Error("a line that is down looks like an answer")
	}
}
