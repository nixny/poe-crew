package p2p

import (
	"reflect"
	"testing"
	"time"
)

// Events read late (the app was started after playing) go into the history where they happened, also behind what the
// others did since. Many at once must not replay the whole history for each of them.
func TestLateEventsInOrder(t *testing.T) {
	t0 := time.Now().Add(-48 * time.Hour)
	an, err := CreateCrew(newIdentity(t), "Spät", "Anna", nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	ben := newIdentity(t)
	code, err := an.MakeInvite("Ben", 72*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := DecodeInvite(code)
	if err != nil {
		t.Fatal(err)
	}
	j, err := NewRecord(ben, KindJoin, 1, t0.Unix(), Join{CrewID: an.Store.CrewID(), Name: "Ben", Invite: c.Invite})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := an.Store.Add(j); err != nil {
		t.Fatal(err)
	}
	for i := range 3000 { // Ben plays until now
		r, err := NewRecord(ben, KindEvent, int64(i+1), t0.Add(time.Duration(i)*50*time.Second).Unix(), Event{Type: "area", Area: "Town"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := an.Store.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	lists(an, "Hero")
	an.Store.Feed(1)
	from := t0.Add(time.Hour)
	start := time.Now()
	for i := range 200 { // three deaths together, then ten minutes nothing
		if _, err := an.AddEventAt(Event{Type: "death", Character: "Hero"}, from.Add(time.Duration(i/3)*10*time.Minute+time.Duration(i%3)*20*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	took := time.Since(start)
	one := time.Now()
	an.Store.mu.Lock()
	kept := an.Store.replay()
	an.Store.rp = nil
	again := an.Store.replay()
	an.Store.mu.Unlock()
	t.Logf("200 late events in %v; replaying everything twice takes %v", took, time.Since(one))
	if !reflect.DeepEqual(kept.feed, again.feed) || !reflect.DeepEqual(kept.game, again.game) {
		t.Fatal("what is kept after late events is not what a full replay gives")
	}
	if n := again.game.Member(an.ID.ID()).P.StreakBest; n != 3 {
		t.Fatalf("longest streak %d, want 3", n)
	}
	// An event never counts before the player's last one: the clock went back.
	r, err := an.AddEventAt(Event{Type: "death", Character: "Hero"}, t0)
	if err != nil || r.At < from.Unix() {
		t.Fatalf("recorded at %d (%v)", r.At, err)
	}
}
