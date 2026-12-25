package crewstate

import (
	"slices"
	"testing"

	"poecrew/triggers"
)

// Solo mode: the cards of one event name no number twice and say that they are of somebody alone; what is noted and what
// the messages say is as in a crew.
func TestSoloCards(t *testing.T) {
	type got struct {
		cards []triggers.Card
		news  []News
	}
	play := func(solo bool) (deaths map[int]got, runs map[int]got, p *party) {
		p = newParty(t, "a")
		p.g.Solo = solo
		m := p.member("a", "Hero")
		at := int64(1_000_000)
		deaths, runs = map[int]got{}, map[int]got{}
		do := func(e Event) got {
			at += 1000
			it := p.g.Apply(m, e, at, true, nil)
			for _, c := range it.Cards {
				if c.Solo != solo {
					t.Errorf("solo %v: card %+v", solo, c)
				}
			}
			return got{it.Cards, it.News}
		}
		for n := 1; n <= 500; n++ {
			deaths[n] = do(Event{Kind: "death", Character: "Hero"})
		}
		for n := 1; n <= 15; n++ { // run 2 is a higher tier (area level 79 is tier 15, 81 is 16), run 4 only a higher area level
			lvl := 79
			if n >= 2 {
				lvl = 81
			}
			if n >= 4 {
				lvl = 82
			}
			runs[n] = do(Event{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: lvl, CharLevel: 90, Value: 500 + int64(n)})
		}
		return deaths, runs, p
	}
	has := func(cards []triggers.Card, kind, msg, part string) bool {
		return slices.ContainsFunc(cards, func(c triggers.Card) bool { return c.Kind == kind && c.Msg == msg && c.Part == part })
	}
	deaths, runs, alone := play(true)
	crewDeaths, crewRuns, crew := play(false)
	for _, x := range []struct {
		name              string
		solo, crew        []triggers.Card
		kind, msg, part   string
		inSolo, inTheCrew bool
	}{
		{"250th death", deaths[250].cards, crewDeaths[250].cards, "crew", "", "", true, true},
		{"500th death", deaths[500].cards, crewDeaths[500].cards, "crew", "", "", false, true},
		{"a higher tier", runs[2].cards, crewRuns[2].cards, "map", "tier", "", true, true},
		{"its area level", runs[2].cards, crewRuns[2].cards, "map", "mile", "level", false, true},
		{"an area level alone", runs[4].cards, crewRuns[4].cards, "map", "mile", "level", true, true},
		{"15 without dying", runs[15].cards, crewRuns[15].cards, "map", "", "", true, true},
		{"the milestone for it", runs[15].cards, crewRuns[15].cards, "map", "mile", "clean", false, true},
	} {
		if has(x.solo, x.kind, x.msg, x.part) != x.inSolo || has(x.crew, x.kind, x.msg, x.part) != x.inTheCrew {
			t.Errorf("%s: solo %+v, crew %+v", x.name, x.solo, x.crew)
		}
	}
	if !slices.Equal(alone.g.Crew.Miles, crew.g.Crew.Miles) || !slices.Contains(alone.g.Crew.Miles, "clean15") {
		t.Errorf("milestones noted: solo %v, crew %v", alone.g.Crew.Miles, crew.g.Crew.Miles)
	}
	for n := range runs {
		if !slices.EqualFunc(runs[n].news, crewRuns[n].news, func(a, b News) bool { return a.Kind == b.Kind && a.ID == b.ID && a.N == b.N }) {
			t.Errorf("messages of run %d: solo %+v, crew %+v", n, runs[n].news, crewRuns[n].news)
		}
	}
	if !slices.ContainsFunc(deaths[500].news, func(n News) bool { return n.Kind == "crew" && n.N == 500 }) {
		t.Errorf("the message of the 500th death: %+v", deaths[500].news)
	}
	for n, d := range deaths {
		for _, c := range d.cards {
			if c.Line != nil && triggers.NamesCrew(triggers.LineID(c.Line.Pot, c.Line.Key, c.Line.Idx)) {
				t.Errorf("death %d: a line about the crew: %+v", n, c.Line)
			}
		}
	}
	// The lines page: no line that never comes, solo mode's own for the 250th death, and everything in a crew as before.
	lines := func(solo bool) map[string][]string {
		out := map[string][]string{}
		for _, th := range Lines(alone.g.Lines, alone.g.Crew.RoastsUsed, "de", solo).Themes {
			for _, g := range th {
				for _, it := range g.Items {
					out[g.Group] = append(out[g.Group], it.ID)
				}
				if g.Group == "roast" && solo && len(g.Used) != 500/35 {
					t.Errorf("roasts heard: %v", g.Used)
				}
			}
		}
		return out
	}
	s, c := lines(true), lines(false)
	if !slices.Equal(s["crew"], []string{"crew_solo/0", "crew_solo/1", "crew_solo/2", "crew_solo/3"}) || len(s["roast"]) != 60 || len(s["gen"]) != 3 {
		t.Errorf("lines alone: crew %v, %d roasts, gen %v", s["crew"], len(s["roast"]), s["gen"])
	}
	if !slices.Equal(c["crew"], []string{"crew/0", "crew/1", "crew/2", "crew/3"}) || len(c["roast"]) != 65 || len(c["gen"]) != 4 {
		t.Errorf("lines of a crew: crew %v, %d roasts, gen %v", c["crew"], len(c["roast"]), c["gen"])
	}
	// A line about the crew the player heard before it was left out does not count as heard any more.
	for _, g := range Lines(nil, []int{0, 51}, "de", true).Themes["deaths"] {
		if g.Group == "roast" && !slices.Equal(g.Used, []string{"roast/0"}) {
			t.Errorf("heard before: %v", g.Used)
		}
	}
}
