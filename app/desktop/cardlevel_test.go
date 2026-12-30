package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
	"poecrew/triggers"
)

// Every card says the level of the character it is about: the overlay draws the frame of that level around the picture
// (nixny, 30.12.). A server until 2.0 names it only with deaths and level-ups; the last one named holds for the rest.
func TestCardLevelFromTheFeed(t *testing.T) {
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
	a.set.Overlay, a.set.OverlayAnyTime = true, true
	now := time.Now().Unix()
	card := []triggers.Card{{Kind: "map"}}
	feed = []core.FeedItem{
		{At: now - 900, Kind: "level", Account: "tim", Name: "Tim", Character: "TimChar", Level: 71},
		{At: now - 800, Kind: "death", Account: "tim", Name: "Tim", Character: "TimOther", Level: 12},
	}
	st := feedState{last: -1, seen: map[string]bool{}}
	a.feedOnce(&st)
	mu.Lock()
	feed = append(feed,
		core.FeedItem{At: now, Kind: "map", Account: "tim", Name: "Tim", Character: "TimChar", Cards: card},
		core.FeedItem{At: now, Kind: "map", Account: "kai", Name: "Kai", Character: "TimChar", Cards: card},
		core.FeedItem{At: now, Kind: "map", Account: "ida", Name: "Ida", Character: "IdaChar", Level: 96, Cards: card})
	mu.Unlock()
	a.feedOnce(&st)
	a.feedOnce(&st) // the same feed again: nothing comes twice
	got := a.cards.after(0)
	if len(got) != 3 || got[0].Level != 71 || got[1].Level != 0 || got[2].Level != 96 {
		t.Fatalf("levels on the cards: %+v", got)
	}
}

// Without a server a map's entry has the area's level, a death none: the card takes the character's own.
func TestCardLevelP2P(t *testing.T) {
	a := testApp(t)
	a.set.Overlay, a.set.OverlayAnyTime, a.set.Onboarded = true, true, true
	id, err := p2p.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	_, _, blobs := a.p2pPaths()
	n, err := p2p.CreateCrew(id, "Ohne Server", "Anna", blobs, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.p2p = a.p2pRunOf(n, false)
	t.Cleanup(a.p2pStop)
	if _, err := a.p2pAction("profile", p2pIn{Name: "Anna", Characters: []p2p.Character{{Name: "HammerOne", Class: "Titan", Level: 88, Main: true}, {Name: "FrostOne", Class: "Sorceress", Level: 31}, {Name: "Quiet", Class: "Lich", Level: 12, Hidden: true}}}); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, step := range []struct {
		e     core.LogEvent
		level int
	}{
		{core.LogEvent{Kind: "death", Character: "FrostOne"}, 31},
		{core.LogEvent{Kind: "level", Character: "HammerOne", Class: "Titan", Level: 89}, 89},
		{core.LogEvent{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 70, Value: 90}, 89},
		{core.LogEvent{Kind: "death", Character: "Quiet"}, 0}, // a hidden character's level is not for the crew
	} {
		from := int64(0)
		for _, e := range a.cards.after(0) {
			from = e.ID
		}
		a.p2pEvent(&step.e)
		a.p2pCards(a.p2p, seen, 0)
		got := a.cards.after(from)
		if len(got) == 0 {
			t.Fatalf("%s: no card", step.e.Kind)
		}
		for _, e := range got {
			if e.Level != step.level {
				t.Errorf("%s: level %d on the card, want %d", step.e.Kind, e.Level, step.level)
			}
		}
	}
}
