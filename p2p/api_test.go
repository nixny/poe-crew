package p2p

import (
	"encoding/json"
	"maps"
	"poecrew/crewstate"
	"reflect"
	"testing"
	"time"
)

// The crew pages without a server: every copy answers the same, in the server's shape (package crewstate).
func TestCrewPages(t *testing.T) {
	a, b, _ := crewOfThree(t)
	lists(a.n, "AnnaChar")
	lists(b.n, "BenChar")
	at := t0
	add := func(n *Node, e Event) {
		at = at.Add(time.Minute)
		if _, err := n.AddEventAt(e, at); err != nil {
			t.Fatal(err)
		}
	}
	add(a.n, Event{Type: "area", Area: "Clearfell", AreaID: "G1_2"})
	add(a.n, Event{Type: "level", Character: "AnnaChar", Class: "Warrior", Level: 15})
	add(a.n, Event{Type: "death", Character: "AnnaChar"})
	add(a.n, Event{Type: "stat", Stat: "played", Value: 7200})
	add(a.n, Event{Type: "act", AreaID: "G2_1", Part: "act", N: 2})
	add(a.n, Event{Type: "map", AreaID: "MapCrypt", Area: "Crypt", Level: 70, Value: 120, Boss: "The Bodach"})
	add(b.n, Event{Type: "death", Character: "BenChar"})
	mustSync(t, a, b)
	mustSync(t, b, a)

	sa, sb := a.n.Store.APIStats(crewstate.StatsQuery{}), b.n.Store.APIStats(crewstate.StatsQuery{})
	if !reflect.DeepEqual(sa, sb) {
		t.Fatalf("copies differ:\n%+v\n%+v", sa, sb)
	}
	var anna *struct{}
	for _, c := range sa.Characters {
		if c.Name == "AnnaChar" {
			anna = &struct{}{}
			if c.Level != 15 || c.Deaths != 1 || c.DeathsBy["a1"] != 1 || c.Played != 7200 || len(c.LevelAt) != 15 {
				t.Fatalf("AnnaChar: %+v", c)
			}
		}
	}
	if anna == nil || len(sa.Players) != 3 || sa.MapBest[0].Map != "Crypt" || sa.MapBest[0].By != "Anna" || sa.Crowns["king"][0] != a.n.ID.ID() {
		t.Fatalf("stats: %+v", sa)
	}

	runs := a.n.Store.APIMaps(crewstate.MapQuery{N: 9})
	if !reflect.DeepEqual(runs, b.n.Store.APIMaps(crewstate.MapQuery{N: 9})) || runs.More || len(runs.Maps) != 1 || runs.Maps[0].Boss != "The Bodach" ||
		runs.Maps[0].Level != 15 || runs.Maps[0].Secs != 120 || len(a.n.Store.APIMaps(crewstate.MapQuery{N: 9, Account: b.n.ID.ID()}).Maps) != 0 {
		t.Fatalf("map runs: %+v", runs)
	}

	feed := a.n.Store.APIFeed("")
	if !reflect.DeepEqual(feed, b.n.Store.APIFeed("")) || len(feed) != 5 || feed[0].Kind != "level" || feed[0].Name != "Anna" ||
		feed[4].Kind != "death" || feed[4].Name != "Ben" {
		t.Fatalf("feed: %+v", feed)
	}

	me := a.n.Store.APIMe(a.n.ID.ID(), func(s string) string { return "/pic/" + s })
	if me.Name != "Anna" || me.Rank == 0 || me.Level != 15 || me.Crew == nil || me.Crew.Role != RoleCreator ||
		len(me.Characters) != 1 || me.Session != "app" {
		t.Fatalf("me: %+v", me)
	}
	cr := b.n.Store.APICrew(b.n.ID.ID(), at.Unix(), nil)
	if cr == nil || cr.MyRole != RoleMember || len(cr.Members) != 3 || cr.Members[0].Role != RoleCreator ||
		cr.Members[0].Area != "Clearfell" || cr.MaxMembers != MaxMembers || cr.Members[0].Status != "live" {
		t.Fatalf("crew: %+v", cr)
	}
	if cs := cr.Members[0].Characters; len(cs) != 1 || !cs[0].Now { // her level-up named it, as on a server
		t.Fatalf("the one played last: %+v", cs)
	}
	ml := a.n.Store.APIMedia(func(sum, ext string) string { return "/blob/" + sum + "." + ext })
	if ml.Media == nil || ml.Usage["sound"] == nil || ml.Quota == 0 || len(ml.Themes) == 0 {
		t.Fatalf("media: %+v", ml)
	}
	// The same keys a server sends.
	for _, v := range []any{sa, feed, me, cr, ml} {
		if _, err := json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
}

// Ben plays along in Anna's party, and her game log has his level-ups and deaths too. They count for nobody until one of
// the two lists that hero: then everything since its first level-up counts, for that one only, and no card comes late.
func TestSuggestedCharacters(t *testing.T) {
	a, b, _ := crewOfThree(t)
	at := t0
	for _, e := range []Event{{Type: "level", Character: "BenHero", Class: "Witch", Level: 7}, {Type: "death", Character: "BenHero"}} {
		at = at.Add(time.Minute)
		for _, p := range []*peer{a, b} {
			if _, err := p.n.AddEventAt(e, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	mustSync(t, a, b)
	suggested := func(p *peer) []*crewstate.Character { return p.n.Store.APIMe(p.n.ID.ID(), nil).Suggested }
	for _, p := range []*peer{a, b} {
		sg := suggested(p)
		if len(sg) != 1 || sg[0].Name != "BenHero" || sg[0].Class != "Witch" || sg[0].Level != 7 || sg[0].Deaths != 1 {
			t.Fatalf("suggested: %+v", sg)
		}
		if deaths(p.n, b.n.ID.ID()) != 0 || len(p.n.Store.Feed(10)) != 0 || len(p.n.Store.APIFeed("")) != 0 {
			t.Fatal("counts though nobody lists it")
		}
	}
	lists(b.n, "BenHero")
	mustSync(t, a, b)
	for _, p := range []*peer{a, b} {
		if deaths(p.n, b.n.ID.ID()) != 1 || deaths(p.n, a.n.ID.ID()) != 0 || len(suggested(p)) != 0 {
			t.Fatalf("Ben %d deaths, Anna %d, suggested %+v", deaths(p.n, b.n.ID.ID()), deaths(p.n, a.n.ID.ID()), suggested(p))
		}
		f := p.n.Store.Feed(10)
		if len(f) != 2 || len(f[0].Cards)+len(f[1].Cards) != 0 {
			t.Fatalf("feed: %+v", f)
		}
	}
}

// The game's own numbers (/deaths, /played) count the same in everybody's copy, also for a character that is listed only
// later.
func TestDeathsToldP2P(t *testing.T) {
	a, b, _ := crewOfThree(t)
	lists(b.n, "Hero")
	for _, e := range []Event{{Type: "level", Character: "Hero", Level: 20}, {Type: "stat", Stat: "deaths", Value: 37}, {Type: "stat", Stat: "played", Value: 7200},
		{Type: "death", Character: "Hero"}, {Type: "stat", Stat: "login"}, {Type: "stat", Stat: "deaths", Value: 80}, {Type: "stat", Stat: "played", Value: 60},
		{Type: "level", Character: "Alt", Level: 5}, {Type: "stat", Stat: "login"}, {Type: "level", Character: "Hero", Level: 21}} {
		if _, err := b.n.AddEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []map[string][2]int{{"Hero": {38, 7200}}, {"Hero": {38, 7200}, "Alt": {80, 60}}} {
		mustSync(t, a, b)
		got := map[string][2]int{}
		for _, c := range a.n.Store.APIStats(crewstate.StatsQuery{}).Characters {
			got[c.Name] = [2]int{c.Deaths, int(c.Played)}
		}
		if !maps.Equal(got, want) {
			t.Fatalf("Anna sees %v, want %v", got, want)
		}
		lists(b.n, "Alt")
	}
}

// A run in which a character died that the player had not taken into the profile yet: without a server it is counted
// again once they do.
func TestRunOfASuggestedCharacter(t *testing.T) {
	a, _, _ := crewOfThree(t)
	for i, e := range []Event{{Type: "level", Character: "NewHero", Class: "Witch", Level: 70},
		{Type: "map", AreaID: "MapCrypt", Area: "Crypt", Level: 70, Value: 200, Died: map[string]int{"NewHero": 1, "Friend": 2}, LostBy: []string{"NewHero", "Friend"}}} {
		if _, err := a.n.AddEventAt(e, t0.Add(time.Duration(i+1)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	maps := func() (ms crewstate.MapStats) {
		for _, p := range a.n.Store.APIStats(crewstate.StatsQuery{}).Players {
			if p.Account == a.n.ID.ID() {
				ms = p.Maps
			}
		}
		return ms
	}
	if ms := maps(); ms.Total != 1 || ms.Clean != 1 || ms.Deaths != 0 || ms.Lost != 0 {
		t.Fatalf("only suggested: %+v", ms)
	}
	lists(a.n, "NewHero")
	if ms := maps(); ms.Total != 1 || ms.Clean != 0 || ms.Deaths != 1 || ms.Lost != 1 {
		t.Fatalf("taken over: %+v", ms)
	}
}
