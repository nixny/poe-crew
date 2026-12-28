package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/crewstate"
	"poecrew/p2p"
)

// TestHeldEventsKeepOrder: events seen before the first exchange are shown but have no number yet, and events that come
// when the wait is over get theirs after them, so the numbers follow the game's order and each keeps the time it happened.
func TestHeldEventsKeepOrder(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Reihe", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	run := a.p2p
	a.mu.Lock()
	a.set.P2PPeers = []string{"http://127.0.0.1:1"} // a crew mate the app has not reached yet
	a.mu.Unlock()

	a.plays("A")
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "A"})
	a.p2pEvent(&core.LogEvent{Kind: "level", Character: "A", Level: 2})
	if n := run.node.Store.NextSeq(run.node.ID.ID()); n != 1 {
		t.Fatalf("events were numbered before the first exchange (next %d)", n)
	}
	feed := run.node.Store.Feed(5)
	if len(feed) != 2 {
		t.Fatalf("the player does not see them: %+v", feed)
	}
	firstAt := feed[1].At
	time.Sleep(1100 * time.Millisecond)

	run.mu.Lock()
	run.synced = true // the crew was reached, but the held events have no number yet
	run.mu.Unlock()
	a.p2pEvent(&core.LogEvent{Kind: "level", Character: "A", Level: 3})

	deadline := time.Now().Add(5 * time.Second)
	for run.node.Store.NextSeq(run.node.ID.ID()) < 4 {
		if time.Now().After(deadline) {
			t.Fatal("held events were not numbered")
		}
		time.Sleep(20 * time.Millisecond)
	}
	recs, _ := run.node.Store.Missing(p2p.Summary{CrewID: run.node.Store.CrewID()}, 100)
	var got []string
	var at []int64
	for _, r := range recs {
		if r.Kind != p2p.KindEvent || r.Author != run.node.ID.ID() {
			continue
		}
		var e p2p.Event
		json.Unmarshal([]byte(r.Body), &e)
		got = append(got, e.Type+string(rune('0'+e.Level)))
		at = append(at, r.At)
	}
	if len(got) != 3 || got[0] != "death0" || got[1] != "level2" || got[2] != "level3" {
		t.Fatalf("order %v", got)
	}
	if at[0] != firstAt || at[2] <= at[0] {
		t.Fatalf("times %v, first happened at %d", at, firstAt)
	}
}

// TestDeathKeepsArea: a death line names no area; the crew sees where the player last went.
func TestDeathKeepsArea(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Gebiet", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	a.plays("A")
	a.p2pEvent(&core.LogEvent{Kind: "area_gen", AreaID: "G1_2"})
	a.p2pEvent(&core.LogEvent{Kind: "area_name", Area: "Clearfell"})
	a.p2pEvent(&core.LogEvent{Kind: "area_name", Area: "Act 3"}) // the world map was opened
	a.p2pEvent(&core.LogEvent{Kind: "area_name", Area: "(null)"})
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "A"})
	feed := a.p2p.node.Store.Feed(5)
	if len(feed) == 0 || feed[0].Area != "Clearfell" || feed[0].AreaID != "G1_2" {
		t.Fatalf("feed %+v", feed)
	}
	// The crew pages count the death in act 1, as a server does.
	st := a.p2p.node.Store.APIStats(crewstate.StatsQuery{})
	if len(st.Characters) != 1 || st.Characters[0].DeathsBy["a1"] != 1 {
		t.Fatalf("stats %+v", st.Characters)
	}
}

// TestPageSeesChanges: crew data and overlay cards move the counter the app page watches for live updates.
func TestPageSeesChanges(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	a.cards.onPush = a.bump
	if _, err := a.p2pAction("create", p2pIn{Crew: "Live", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	a.plays("A")
	n0 := a.changes.Load()
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "A"})
	if a.changes.Load() == n0 {
		t.Fatal("a new event did not tell the page")
	}
	n1 := a.changes.Load()
	a.cards.push(overlayEvent{Kind: "death"})
	if a.changes.Load() == n1 {
		t.Fatal("a new card did not tell the page")
	}
}

// A hero the player has not listed is in the page's state, for the notice at the top; once listed it is gone from there
// and everything it did counts. The hero of a friend who lists it never comes up.
func TestFoundCharacterInTheState(t *testing.T) {
	as := crewOf(t, "Anna", "Ben")
	anna, ben := as[0], as[1]
	ben.plays("BenHero")
	names := func(a *app) (out []string) {
		for _, c := range a.p2pState()["suggested"].([]*crewstate.Character) {
			out = append(out, c.Name+" "+c.Class)
		}
		return out
	}
	anna.p2pEvent(&core.LogEvent{Kind: "level", Character: "AnnaHero", Class: "Monk", Level: 2})
	anna.p2pEvent(&core.LogEvent{Kind: "level", Character: "BenHero", Class: "Witch", Level: 9})
	anna.p2pEvent(&core.LogEvent{Kind: "death", Character: "AnnaHero"})
	waitFor(t, "only her own hero is asked about", func() bool { return slices.Equal(names(anna), []string{"AnnaHero Monk"}) })
	if n := anna.deathsOf(anna); n != 0 {
		t.Fatalf("%d deaths before she lists it", n)
	}
	anna.do(t, "profile", p2pIn{Name: "Anna", Rows: []charRow{{Name: "AnnaHero"}}})
	if n := anna.deathsOf(anna); n != 1 || len(names(anna)) != 0 {
		t.Fatalf("listed: %d deaths, still asked about %v", n, names(anna))
	}
}

// A map played together, from the lines of the game log to the numbers in both apps: each log has everybody's deaths,
// and on each player's run count those of their own characters. A short way out to the hideout does not end the run.
func TestMapDeathsOfOthers(t *testing.T) {
	as := crewOf(t, "Anna", "Ben")
	anna, ben := as[0], as[1]
	anna.plays("AnnaHero")
	ben.plays("BenHero")
	parser, err := core.NewLogParser(core.EnglishLogPatterns)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour)
	for _, a := range as {
		for _, l := range []struct {
			after int
			text  string
		}{
			{0, `Generating level 70 area "MapHive" with seed 42`},
			{1, `[SCENE] Set Source [The Hive]`},
			{50, `Generating level 70 area "HideoutFelled" with seed 1`},
			{80, `Generating level 70 area "MapHive" with seed 42`},
			{100, `: BenHero has been slain.`},
			{200, `: Stranger has been slain.`},
			{240, `: BenHero has been slain.`},
			{250, `Generating level 70 area "HideoutFelled" with seed 1`},
		} {
			at := start.Add(time.Duration(l.after) * time.Second)
			e := parser.Parse(at.Format("2006/01/02 15:04:05") + " 1000 abc [INFO Client 1] " + l.text)
			if e == nil {
				t.Fatalf("not understood: %s", l.text)
			}
			a.mu.Lock()
			found := a.track(e)
			a.mu.Unlock()
			for _, e := range append([]*core.LogEvent{e}, found...) {
				e.At = at.Unix()
				a.p2pEvent(e)
			}
		}
	}
	for _, a := range as {
		for _, p := range []struct {
			who                 *app
			clean, deaths, lost int
		}{{anna, 1, 0, 0}, {ben, 0, 2, 1}} {
			waitFor(t, "each has their own deaths", func() bool {
				for _, s := range a.p2pNow().node.Store.APIStats(crewstate.StatsQuery{}).Players {
					if s.Account == p.who.id() {
						return s.Maps.Total == 1 && s.Maps.Clean == p.clean && s.Maps.Deaths == p.deaths && s.Maps.Lost == p.lost && s.Maps.Slowest == 220
					}
				}
				return false
			})
		}
	}
}

// From the lines of the log to the log of map runs: a long quiet map with a boss that talks. The lines nobody needs
// keep the run going, and none of them reaches the crew.
func TestQuietMapFromTheLog(t *testing.T) {
	a := crewOf(t, "Anna")[0]
	a.plays("AnnaHero")
	parser, err := core.NewLogParser(core.EnglishLogPatterns)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour)
	read := func(after int, text string) {
		at := start.Add(time.Duration(after) * time.Second)
		a.mu.Lock()
		es := a.readLine(parser, at.Format("2006/01/02 15:04:05")+" 1000 abc [INFO Client 1] "+text)
		a.mu.Unlock()
		for _, e := range es {
			if !sentKinds[e.Kind] {
				t.Errorf("%q gives %+v", text, e)
			}
			e.At = at.Unix()
			a.p2pEvent(e)
		}
	}
	read(0, `Generating level 80 area "MapCrypt" with seed 42`)
	read(1, `[SCENE] Set Source [Crypt]`)
	for s := 60; s < 900; s += 60 {
		read(s, `[RENDER] nothing of interest`)
		read(s+1, `: Not enough room for item.`)
	}
	read(901, `The Bodach: You.`)
	read(930, `The Bodach: Again.`)
	read(990, `Generating level 80 area "HideoutFelled" with seed 1`)
	waitFor(t, "one run of its whole length", func() bool {
		l := a.p2pNow().node.Store.APIMaps(crewstate.MapQuery{N: 50}).Maps
		return len(l) == 1 && l[0].Secs == 990 && l[0].Boss == "The Bodach" && l[0].Map == "Crypt" && l[0].Lvl == 80
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := a.set.Counters["invfull"]; n != 14 {
		t.Errorf("the counters still count: %d", n)
	}
}
