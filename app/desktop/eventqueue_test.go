package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"poecrew/app/core"
)

// eventServer stands in for the crew's server: it counts every number once, as the real one does, refuses a
// request with an event of kind "bad" (as it refuses what it cannot read), and can be away.
type eventServer struct {
	mu       sync.Mutex
	down     bool
	account  string
	crew     string
	seq      int64
	got      []int64 // the numbers it counted, in the order they came
	deaths   int     // how many of them were deaths
	requests int
	srv      *httptest.Server
}

func newEventServer(t *testing.T) *eventServer {
	e := &eventServer{account: "acc-1", crew: "crew-1"}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/api/v2/me":
			json.NewEncoder(w).Encode(map[string]any{"id": e.account, "name": "nixny", "crew": map[string]any{"id": e.crew}})
		case "/api/v2/app/events":
			e.requests++
			var in struct {
				Events []core.SeqEvent `json:"events"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			if slices.ContainsFunc(in.Events, func(x core.SeqEvent) bool { return x.Kind == "bad" }) {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": "input.invalid"})
				return
			}
			n := 0
			for _, x := range in.Events {
				if x.Seq > e.seq {
					e.seq = x.Seq
					e.got = append(e.got, x.Seq)
					if x.Kind == "death" {
						e.deaths++
					}
					n++
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "accepted": n, "seq": e.seq})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *eventServer) set(f func()) {
	e.mu.Lock()
	f()
	e.mu.Unlock()
}

// queueApp is an app signed in to that server, awake, with events waiting.
func queueApp(t *testing.T, e *eventServer, kinds ...string) *app {
	a := testApp(t)
	a.set.Server, a.set.Token, a.set.Onboarded, a.set.EventEpoch = e.srv.URL, "token", true, "epoch"
	a.set.Overlay, a.set.OverlayAnyTime = true, true // awake without the game (live.go)
	for _, k := range kinds {
		a.set.EventSeq++
		a.set.EventQueue = append(a.set.EventQueue, core.SeqEvent{Seq: a.set.EventSeq, LogEvent: core.LogEvent{Kind: k, At: 1000 + a.set.EventSeq}})
	}
	a.queueNew = true
	return a
}

func waiting(a *app) []int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []int64
	for _, e := range a.set.EventQueue {
		out = append(out, e.Seq)
	}
	return out
}

// The app ends while the server cannot be reached: what waited is sent after the next start, with the same numbers
// (the user's wish behind it: nothing of an evening is lost because the server was away when the game was closed).
func TestQueueOutlivesTheApp(t *testing.T) {
	e := newEventServer(t)
	e.set(func() { e.down = true })
	a := queueApp(t, e, "death", "level", "map")
	st := sendState{max: sendMax}
	a.sendQueued(&st, true)
	if got := waiting(a); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("the server is away, waiting: %v", got)
	}
	a.mu.Lock()
	a.save() // what the app does every quarter minute and when it ends
	a.mu.Unlock()

	// The next start: another app from the same file.
	set, err := core.LoadSettings(a.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	b := testApp(t)
	b.settingsPath, b.set = a.settingsPath, set
	if got := waiting(b); !slices.Equal(got, []int64{1, 2, 3}) || b.set.EventSeq != 3 {
		t.Fatalf("after the restart: waiting %v, numbering at %d", got, b.set.EventSeq)
	}
	if b.set.EventQueue[0].At != 1001 {
		t.Fatalf("the event's own time is gone: %+v", b.set.EventQueue[0])
	}
	e.set(func() { e.down = false })
	st = sendState{max: sendMax}
	b.sendQueued(&st, true)
	if !slices.Equal(e.got, []int64{1, 2, 3}) || len(waiting(b)) != 0 {
		t.Fatalf("server counted %v, still waiting %v", e.got, waiting(b))
	}
	// Sent again all the same (ended before the file knew): the server counts nothing twice.
	b.mu.Lock()
	b.set.EventQueue = slices.Clone(set.EventQueue[:0])
	b.set.EventQueue = append(b.set.EventQueue, core.SeqEvent{Seq: 2, LogEvent: core.LogEvent{Kind: "level"}}, core.SeqEvent{Seq: 3, LogEvent: core.LogEvent{Kind: "map"}})
	b.queueNew = true
	b.mu.Unlock()
	st.last = st.last.Add(-sendEvery * 2)
	b.sendQueued(&st, true)
	if !slices.Equal(e.got, []int64{1, 2, 3}) || len(waiting(b)) != 0 {
		t.Fatalf("after sending twice: server counted %v, waiting %v", e.got, waiting(b))
	}
}

// The queue is on disk before anything is sent: an event the server has seen keeps its number over a hard end.
func TestQueueIsWrittenBeforeSending(t *testing.T) {
	e := newEventServer(t)
	a := queueApp(t, e, "death")
	var onDisk []int64
	e.srv.Config.Handler = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/app/events" { // the moment the server sees the request
				if set, err := core.LoadSettings(a.settingsPath); err == nil {
					for _, x := range set.EventQueue {
						onDisk = append(onDisk, x.Seq)
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}(e.srv.Config.Handler)
	st := sendState{max: sendMax}
	a.sendQueued(&st, true)
	if !slices.Equal(onDisk, []int64{1}) || !slices.Equal(e.got, []int64{1}) {
		t.Fatalf("on disk when the server saw it: %v; server counted %v", onDisk, e.got)
	}
}

// A request the server refuses must not block what comes after it: half as many each time, and the one event it
// cannot take is dropped.
func TestQueueDropsOnlyTheBrokenEvent(t *testing.T) {
	e := newEventServer(t)
	a := queueApp(t, e, "death", "level", "bad", "map", "death", "act", "level", "map")
	st := sendState{max: sendMax}
	for i := 0; i < 20 && len(waiting(a)) > 0; i++ {
		a.sendQueued(&st, true)
	}
	if !slices.Equal(e.got, []int64{1, 2, 4, 5, 6, 7, 8}) || len(waiting(a)) != 0 {
		t.Fatalf("server counted %v, still waiting %v, after %d requests", e.got, waiting(a), e.requests)
	}
	if st.max != sendMax {
		t.Fatalf("the next request carries %d events, want the usual %d again", st.max, sendMax)
	}
}

// The queue belongs to the server, the account and the crew: signed in as someone else, or in another crew, what
// waited is not theirs and is not sent.
func TestQueueBelongsToItsOwner(t *testing.T) {
	e := newEventServer(t)
	a := queueApp(t, e, "death", "level")
	a.set.EventQueueFor = e.srv.URL + "|acc-1|crew-1"
	e.set(func() { e.account = "acc-2" }) // another account signs in on this PC
	st := sendState{max: sendMax}
	a.sendQueued(&st, true)
	if len(e.got) != 0 || len(waiting(a)) != 0 || a.set.EventQueueFor != e.srv.URL+"|acc-2|crew-1" {
		t.Fatalf("server counted %v, waiting %v, owner %q", e.got, waiting(a), a.set.EventQueueFor)
	}

	// The same player in the same crew: it is sent, and a queue without a known owner (written before this) is theirs.
	b := queueApp(t, e, "death")
	st = sendState{max: sendMax}
	b.sendQueued(&st, true)
	if !slices.Equal(e.got, []int64{1}) || b.set.EventQueueFor != e.srv.URL+"|acc-2|crew-1" {
		t.Fatalf("server counted %v, owner %q", e.got, b.set.EventQueueFor)
	}
}

// The server says how far it has counted: what it has already is not sent again.
func TestQueueFollowsTheServersCount(t *testing.T) {
	e := newEventServer(t)
	a := queueApp(t, e, "death", "level", "map", "act")
	e.set(func() { e.seq = 3 }) // it has the first three from an earlier try whose answer never arrived
	st := sendState{max: 1}     // one event per request
	a.sendQueued(&st, true)
	if got := waiting(a); !slices.Equal(got, []int64{4}) {
		t.Fatalf("after the first answer still waiting: %v", got)
	}
}

// An older settings file was put back: the server has counted further than the app has numbered. The app goes on
// after the server's number, so that what happens next is counted and not taken for known.
func TestQueueNumbersGoOnAfterTheServers(t *testing.T) {
	e := newEventServer(t)
	a := queueApp(t, e, "death")
	e.set(func() { e.seq = 40 })
	st := sendState{max: sendMax}
	a.sendQueued(&st, true)
	a.mu.Lock()
	seq := a.set.EventSeq
	a.set.EventSeq++
	a.set.EventQueue = append(a.set.EventQueue, core.SeqEvent{Seq: a.set.EventSeq, LogEvent: core.LogEvent{Kind: "level", At: 2000}})
	a.queueNew = true
	a.mu.Unlock()
	if seq != 40 {
		t.Fatalf("the app numbers on from %d, the server is at 40", seq)
	}
	a.sendQueued(&st, true)
	e.set(func() {
		if !slices.Equal(e.got, []int64{41}) {
			t.Fatalf("the server counted %v, expected the next event as 41", e.got)
		}
	})
	if got := waiting(a); len(got) != 0 {
		t.Fatalf("still waiting: %v", got)
	}
}

// After a change of crew or account with nothing waiting, the first new event is counted. The queue's mark still
// named the old owner then, and the event was dropped as "not theirs".
func TestQueueAfterAChangeTakesTheNewEvents(t *testing.T) {
	add := func(a *app, kind string) {
		a.mu.Lock()
		a.set.EventSeq++
		a.queueAdd(core.SeqEvent{Seq: a.set.EventSeq, LogEvent: core.LogEvent{Kind: kind, At: 1000 + a.set.EventSeq}})
		a.mu.Unlock()
	}
	for _, known := range []bool{true, false} { // the profile already fetched after the change, or not yet
		e := newEventServer(t)
		a := queueApp(t, e) // nothing waits
		a.set.EventQueueFor = e.srv.URL + "|acc-1|crew-1"
		e.set(func() { e.crew = "crew-2" }) // the player is in another crew now
		if known {
			a.mu.Lock()
			c := a.client()
			a.mu.Unlock()
			a.fetchMe(c)
		}
		add(a, "death")
		st := sendState{max: sendMax}
		a.sendQueued(&st, true)
		if !slices.Equal(e.got, []int64{1}) || len(waiting(a)) != 0 || a.set.EventQueueFor != e.srv.URL+"|acc-1|crew-2" {
			t.Fatalf("profile known %v: server counted %v, waiting %v, owner %q", known, e.got, waiting(a), a.set.EventQueueFor)
		}
	}

	// What waited for the old crew is not the new one's, but the new event is: the old ones go when it comes in.
	e := newEventServer(t)
	a := queueApp(t, e, "death")
	a.set.EventQueueFor = e.srv.URL + "|acc-1|crew-1"
	e.set(func() { e.crew = "crew-2" })
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	a.fetchMe(c)
	add(a, "level")
	st := sendState{max: sendMax}
	a.sendQueued(&st, true)
	if !slices.Equal(e.got, []int64{2}) || len(waiting(a)) != 0 {
		t.Fatalf("a queue of the old crew: server counted %v, waiting %v", e.got, waiting(a))
	}
}
