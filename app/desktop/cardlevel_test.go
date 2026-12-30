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

// A card has the level of the character it is about, a small number at the picture (nixny, 30.12.), as the server names it.
// Where it names none (a hidden character) the card has none either: no guess from an earlier entry. A server until 2.0 names
// a hidden one's with a death: from it no death's level is taken.
func TestCardLevelFromTheFeed(t *testing.T) {
	var mu sync.Mutex
	var feed []core.FeedItem
	levels := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/me":
			json.NewEncoder(w).Encode(map[string]any{"id": "acc-me", "name": "nixny", "crew": map[string]any{"id": "crew-1", "name": "Testcrew"}})
		case "/api/v2/crew/feed":
			json.NewEncoder(w).Encode(map[string]any{"feed": feed, "levels": levels})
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
	if len(got) != 3 || got[0].Level != 0 || got[1].Level != 0 || got[2].Level != 96 {
		t.Fatalf("levels on the cards: %+v", got)
	}
	for _, levels = range []bool{true, false} {
		mu.Lock()
		now++
		feed = append(feed[:0], core.FeedItem{At: now, Kind: "death", Account: "ida", Name: "Ida", Character: "IdaChar", Level: 97, Cards: []triggers.Card{{Kind: "death"}}})
		mu.Unlock()
		last := a.cards.after(0)
		a.feedOnce(&st)
		got := a.cards.after(last[len(last)-1].ID)
		if want := map[bool]int{true: 97}[levels]; len(got) != 1 || got[0].Level != want {
			t.Errorf("a death, levels %v: %+v, want %d", levels, got, want)
		}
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
	// Two at once, as over Discord: each card has the level of its own character.
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "FrostOne"})
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "HammerOne"})
	a.p2pCards(a.p2p, seen, 0)
	for _, e := range a.cards.after(0) {
		if want := map[string]int{"FrostOne": 31, "HammerOne": 88}[e.Character]; e.Level != want {
			t.Errorf("two at once: %s has level %d on the card, want %d", e.Character, e.Level, want)
		}
	}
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
