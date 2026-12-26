package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/triggers"
)

// After a quiet start (autostart, -tray) nobody opened the app page, so nobody fetched the own profile. The feed
// loop has to do it itself, or it cannot tell which cards are one's own: every card only for the player themself
// was left out (found by the Mac session, 23.12.: "… zieht an Tim vorbei" never came). And as long as the profile
// cannot be fetched the feed waits, so nothing counts as seen before it could be shown.
func TestFeedKnowsMeWithoutThePage(t *testing.T) {
	var mu sync.Mutex
	meDown, meAsked := true, 0
	var feed []core.FeedItem
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/me":
			meAsked++
			if meDown {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": "acc-me", "name": "nixny", "crew": map[string]any{"id": "crew-1", "name": "Testcrew"}})
		case "/api/v2/crew/feed":
			json.NewEncoder(w).Encode(map[string]any{"feed": feed})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a := testApp(t)
	a.set.Server, a.set.Token, a.set.Onboarded = srv.URL, "token", true
	a.set.Overlay, a.set.OverlayAnyTime = true, true // awake without the game (live.go)
	now := time.Now().Unix()
	entry := func(at int64, account, name string, cards ...triggers.Card) core.FeedItem {
		return core.FeedItem{At: at, Kind: "act", Account: account, Name: name, Character: name + "Char", Level: 30, Cards: cards}
	}
	set := func(items ...core.FeedItem) {
		mu.Lock()
		feed = items
		mu.Unlock()
	}
	old := entry(now-60, "acc-tim", "Tim", triggers.Card{Kind: "act"})
	set(old)

	// The profile cannot be fetched: the feed waits, the starting point is not set.
	st := feedState{last: -1, seen: map[string]bool{}}
	a.feedOnce(&st)
	if st.last != -1 || len(st.seen) != 0 || len(a.cards.after(0)) != 0 {
		t.Fatalf("without a profile the feed was read: last %d, seen %d", st.last, len(st.seen))
	}

	// It can: the loop fetches it itself, and the first look only sets the starting point.
	mu.Lock()
	meDown = false
	mu.Unlock()
	a.feedOnce(&st)
	a.mu.Lock()
	known := a.me != nil && a.me.ID == "acc-me"
	a.mu.Unlock()
	if !known || st.last != now-60 || len(a.cards.after(0)) != 0 {
		t.Fatalf("first look: profile %v, last %d, cards %d", known, st.last, len(a.cards.after(0)))
	}

	// What is only for the player themself is shown: their own card, and the one meant for them alone. Somebody
	// else's own card is not.
	set(old,
		entry(now, "acc-me", "nixny", triggers.Card{Kind: "overtake", Msg: "overtook", Area: "Tim", Own: true}),
		entry(now, "acc-kai", "Kai", triggers.Card{Kind: "overtake", Msg: "overtaken", For: "acc-me"}, triggers.Card{Kind: "overtake", Msg: "overtook", Area: "nixny", Own: true}))
	a.feedOnce(&st)
	got := a.cards.after(0)
	if len(got) != 2 || got[0].Msg != "overtook" || got[0].Name != "nixny" || got[1].Msg != "overtaken" || got[1].Name != "Kai" {
		t.Fatalf("cards for the player themself: %+v", got)
	}

	// The profile was asked for until it came, and not again.
	mu.Lock()
	asked := meAsked
	mu.Unlock()
	if asked != 2 {
		t.Fatalf("profile asked %d times, want 2", asked)
	}
}

// The feed carries the crew's revision. When it is another one than the profile's, the crew changed (someone joined
// or left, a role, a name): the profile is fetched at once, and the open crew page loads its list again. Before, the
// page learned it with the profile's next look, up to a minute later. And when the server has no feed for the player
// any more, they are out of the crew: the profile says why.
func TestFeedNoticesTheCrewChanged(t *testing.T) {
	var mu sync.Mutex
	meAsked, meRev, feedRev, role, out := 0, "a", "a", "member", false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/me":
			meAsked++
			me := map[string]any{"id": "acc-me", "name": "nixny"}
			if out {
				me["crew_out"] = map[string]any{"name": "Testcrew", "why": "removed", "at": 1}
			} else {
				me["crew"] = map[string]any{"id": "crew-1", "name": "Testcrew", "role": role, "rev": meRev}
			}
			json.NewEncoder(w).Encode(me)
		case "/api/v2/crew/feed":
			if out {
				w.WriteHeader(http.StatusConflict)
				json.NewEncoder(w).Encode(map[string]string{"error": "crew.none"})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"feed": []core.FeedItem{}, "rev": feedRev})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token, a.set.Onboarded = srv.URL, "token", true
	a.set.Overlay, a.set.OverlayAnyTime = true, true // awake without the game (live.go)
	asked := func() int {
		mu.Lock()
		defer mu.Unlock()
		return meAsked
	}
	crew := func() (role, rev string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.me == nil || a.me.Crew == nil {
			return "", ""
		}
		return a.me.Crew.Role, a.me.Crew.Rev
	}
	st := feedState{last: -1, seen: map[string]bool{}}
	a.feedOnce(&st)
	a.feedOnce(&st)
	if n := asked(); n != 1 {
		t.Fatalf("nothing changed, the profile was asked for %d times", n)
	}

	// The crew is handed to this player.
	mu.Lock()
	meRev, feedRev, role = "b", "b", "creator"
	mu.Unlock()
	a.feedOnce(&st)
	if r, rev := crew(); r != "creator" || rev != "b" || asked() != 2 {
		t.Fatalf("after the crew changed: role %q, revision %q, asked %d times", r, rev, asked())
	}
	a.feedOnce(&st)
	if n := asked(); n != 2 {
		t.Fatalf("the same revision again, asked %d times", n)
	}

	// The two disagree for longer (they must not, but the app would ask with every look): once is enough.
	mu.Lock()
	feedRev = "c"
	mu.Unlock()
	a.feedOnce(&st)
	a.feedOnce(&st)
	if n := asked(); n != 3 {
		t.Fatalf("a revision the profile does not follow, asked %d times", n)
	}

	// The creator removes this player: no feed any more, and the profile says why.
	mu.Lock()
	out = true
	mu.Unlock()
	a.feedOnce(&st)
	a.mu.Lock()
	me := a.me
	a.mu.Unlock()
	if me == nil || me.Crew != nil || me.CrewOut == nil || me.CrewOut.Why != "removed" || me.CrewOut.Name != "Testcrew" {
		t.Fatalf("after being removed the profile is %+v", me)
	}
}

// After a restart nothing of the feed is shown again: the first look only sets the starting point, also when the feed
// holds several entries of the last minutes. All but the first of them used to come up as cards once more (found by
// the Mac session, 26.12.). What happens after that look is shown as before.
func TestFirstLookAtTheFeedShowsNothing(t *testing.T) {
	var mu sync.Mutex
	var feed []core.FeedItem
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/me":
			json.NewEncoder(w).Encode(map[string]any{"id": "acc-me", "name": "nixny", "crew": map[string]any{"id": "crew-1", "name": "Testcrew"}})
		case "/api/v2/crew/feed":
			json.NewEncoder(w).Encode(map[string]any{"feed": feed})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token, a.set.Onboarded = srv.URL, "token", true
	a.set.Overlay, a.set.OverlayAnyTime = true, true // awake without the game (live.go)
	now := time.Now().Unix()
	entry := func(at int64, name string) core.FeedItem {
		return core.FeedItem{At: at, Kind: "act", Account: "acc-" + name, Name: name, Character: name + "Char", Level: 30, Cards: []triggers.Card{{Kind: "act"}}}
	}
	before := []core.FeedItem{entry(now-90, "Tim"), entry(now-60, "Kai"), entry(now-30, "Tim"), entry(now-5, "Kai")}
	mu.Lock()
	feed = before
	mu.Unlock()
	st := feedState{last: -1, seen: map[string]bool{}}
	a.feedOnce(&st)
	if got := a.cards.after(0); len(got) != 0 || st.last != now-5 {
		t.Fatalf("the first look shows %d cards of before the start (last %d): %+v", len(got), st.last, got)
	}
	a.feedOnce(&st) // and the same feed again changes nothing
	if got := a.cards.after(0); len(got) != 0 {
		t.Fatalf("the second look at the same feed shows %d cards", len(got))
	}
	mu.Lock()
	feed = append(before, entry(now, "Tim"))
	mu.Unlock()
	a.feedOnce(&st)
	if got := a.cards.after(0); len(got) != 1 || got[0].Name != "Tim" {
		t.Fatalf("what happens after the start: %+v", got)
	}
}
