package server

import (
	"testing"
	"time"
)

// Events that waited (the app was started after playing, or the server was away) count at the time they happened:
// deaths hours apart are no streak, and the history stays in the order things happened.
func TestLateEventsKeepTheirTime(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna"}}})
	ben.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceBen"}}})
	start := ts.now
	ts.now = start.Add(10 * time.Hour)
	ben.must("/api/v2/app/events", map[string]any{"epoch": "b", "events": []map[string]any{{"seq": 1, "kind": "death", "character": "IceBen"}}})
	ts.now = ts.now.Add(time.Minute)
	clock := ts.now.Add(-7 * time.Minute) // Anna's PC is seven minutes slow
	at := func(ago time.Duration) int64 { return clock.Add(-ago).Unix() }
	anna.must("/api/v2/app/events", map[string]any{"epoch": "a", "now": clock.Unix(), "events": []map[string]any{
		{"seq": 1, "kind": "death", "character": "IceAnna", "at": at(9 * time.Hour)},
		{"seq": 2, "kind": "death", "character": "IceAnna", "at": at(6 * time.Hour)},
		{"seq": 3, "kind": "death", "character": "IceAnna", "at": at(3 * time.Hour)},
		{"seq": 4, "kind": "death", "character": "IceAnna", "at": at(3*time.Hour + time.Minute)}, // clock went back: not before the last one
		{"seq": 5, "kind": "death", "character": "IceAnna", "at": at(20 * time.Second)},          // just now: the time it arrives, as ever
		{"seq": 6, "kind": "death", "character": "IceAnna", "at": clock.Add(time.Hour).Unix()},   // nonsense: now
		{"seq": 7, "kind": "death", "character": "IceAnna"},
	}})
	now := ts.now
	_, f := ben.get("/api/v2/crew/feed")
	var got []int64
	for _, x := range f["feed"].([]any) {
		got = append(got, int64(x.(map[string]any)["at"].(float64)))
	}
	want := []int64{now.Add(-9 * time.Hour).Unix(), now.Add(-6 * time.Hour).Unix(), now.Add(-3 * time.Hour).Unix(), now.Add(-3 * time.Hour).Unix(),
		now.Add(-time.Minute).Unix(), now.Unix(), now.Unix(), now.Unix()}
	if len(got) != len(want) {
		t.Fatalf("feed %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d at %d, want %d (%v)", i, got[i], want[i], got)
		}
	}
	for _, a := range ts.s.st.Accounts {
		if a.Name == "Anna" && a.StreakBest != 3 { // only the last three are together
			t.Fatalf("longest streak %d, want 3", a.StreakBest)
		}
	}
	// Never before the player was here at all.
	anna.must("/api/v2/app/events", map[string]any{"epoch": "new", "now": clock.Unix(), "events": []map[string]any{{"seq": 1, "kind": "death", "character": "IceAnna", "at": 5}}})
	_, f = ben.get("/api/v2/crew/feed")
	if x := f["feed"].([]any); int64(x[0].(map[string]any)["at"].(float64)) < start.Unix() {
		t.Fatalf("an event from before the account: %v", x[0])
	}
}

// Two PCs of one player: a batch whose answer got lost on one is sent again after the other reported something.
func TestTwoPCsCountOnce(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna", "Ben")[0]
	send := func(epoch string, seqs ...int) float64 {
		t.Helper()
		var ev []map[string]any
		for _, s := range seqs {
			ev = append(ev, map[string]any{"seq": s, "kind": "area_name", "area": "Town"})
		}
		return anna.must("/api/v2/app/events", map[string]any{"epoch": epoch, "events": ev})["accepted"].(float64)
	}
	if send("home", 1, 2, 3) != 3 || send("laptop", 1, 2) != 2 {
		t.Fatal("new numbers were not taken")
	}
	if n := send("home", 2, 3); n != 0 {
		t.Fatalf("sent again after the other PC, %v events counted twice", n)
	}
	if send("home", 4) != 1 || send("laptop", 2, 3) != 1 {
		t.Fatal("each PC goes on where it was")
	}
	for _, e := range []string{"c", "d", "e", "f", "g", "h"} { // many installations: only the latest are remembered
		send(e, 1)
	}
	for _, a := range ts.s.st.Accounts {
		if len(a.EventPast) > eventPastMax {
			t.Fatalf("%d installations remembered", len(a.EventPast))
		}
	}
}
