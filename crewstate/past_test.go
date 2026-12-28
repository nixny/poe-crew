package crewstate

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func pastGame() (*Game, *Member) {
	m := &Member{ID: "a", P: &Player{}, Chars: []*Character{{Name: "IceAnna"}}}
	return &Game{Crew: &Crew{}, Members: []*Member{m}}, m
}

// The parts of a log may come in any order and in any pieces: the numbers are the same.
func TestPastInAnyOrder(t *testing.T) {
	now := int64(1_800_000_000)
	var lines []Past
	for i := range 300 {
		at := now - 1_000_000 + int64(i)*1700
		if i%4 == 0 {
			lines = append(lines, Past{Kind: "level", Character: "IceAnna", Class: map[bool]string{true: "Witch", false: "Infernalist"}[i < 120], Level: i/4 + 1, At: at})
		} else {
			lines = append(lines, Past{Kind: "death", Character: "IceAnna", AreaID: "G1_2", Area: fmt.Sprint("Area ", i%7), At: at - int64(i%3)*1690})
		}
	}
	run := func(piece int, back bool) *Member {
		g, m := pastGame()
		d, l := 0, 0
		for i := 0; i < len(lines); i += piece {
			part := lines[i:min(i+piece, len(lines))]
			if back {
				j := len(lines) - i
				part = lines[max(0, j-piece):j]
			}
			dd, ll := g.Past(m, part, now)
			d, l = d+dd, l+ll
		}
		if d != 225 || l != 75 {
			t.Fatalf("pieces of %d: %d deaths, %d levels", piece, d, l)
		}
		return m
	}
	want := run(300, false)
	for _, got := range []*Member{run(1, false), run(7, true), run(50, true)} {
		if !reflect.DeepEqual(got.Chars[0], want.Chars[0]) || !reflect.DeepEqual(got.P.AreaDeaths, want.P.AreaDeaths) || got.P.StreakBest != want.P.StreakBest {
			t.Errorf("\n%+v, longest streak %d\n%+v, longest streak %d", got.Chars[0].Char, got.P.StreakBest, want.Chars[0].Char, want.P.StreakBest)
		}
	}
	if ch := want.Chars[0]; ch.Level != 75 || ch.Class != "Infernalist" || want.P.StreakBest < 3 {
		t.Errorf("%+v, longest streak %d", ch.Char, want.P.StreakBest)
	}
}

// Deaths read from the log are on the pages, but not in a rate over the campaign's time: the app was not there to
// measure it. What was reached with them counts, without a time it cannot know.
func TestPastOnThePages(t *testing.T) {
	g, m := pastGame()
	now := time.Now().Unix()
	g.Apply(m, Event{Kind: "area_name", Area: "The Riverbank"}, now-100, true, nil)
	g.Apply(m, Event{Kind: "death", Character: "IceAnna"}, now-90, true, nil)
	var lines []Past
	for i := range 20 {
		lines = append(lines, Past{Kind: "death", Character: "IceAnna", AreaID: "G1_2", Area: "Clearfell", At: now - 1_000_000 + int64(i)*5000})
	}
	if d, _ := g.Past(m, lines, now); d != 20 {
		t.Fatal(d)
	}
	x := g.StatsFor(StatsQuery{Now: now}).Players[0]
	if x.Camp.Deaths != 1 || x.DeathsPart.Campaign != 21 {
		t.Errorf("deaths for the campaign's rate %d, want 1; in the campaign %d, want 21", x.Camp.Deaths, x.DeathsPart.Campaign)
	}
	if at := m.P.Titles["deaths_10"]; at >= 0 {
		t.Errorf("the title for ten deaths: %d, want a time only known to be before", at)
	}
}

// The world map opened or an area still loading: the player is where they were, and dies there.
func TestNoPlace(t *testing.T) {
	g, m := pastGame()
	at := int64(1_800_000_000)
	g.Apply(m, Event{Kind: "area_name", Area: "The Riverbank"}, at, true, nil)
	for i, no := range []string{"(null)", "Act 3", "Atlas"} {
		g.Apply(m, Event{Kind: "area_name", Area: no}, at+int64(i), true, nil)
		if it := g.Apply(m, Event{Kind: "death", Character: "IceAnna", Area: no}, at+int64(i), true, nil); it.Area != "The Riverbank" {
			t.Errorf("after %q the card says %q", no, it.Area)
		}
	}
	g.Past(m, []Past{{Kind: "death", Character: "IceAnna", Area: "(null)", At: at - 1000}}, at+10)
	if !reflect.DeepEqual(m.P.AreaDeaths, map[string]int{"The Riverbank": 3}) || m.Chars[0].Deaths != 4 {
		t.Errorf("%v, %d deaths", m.P.AreaDeaths, m.Chars[0].Deaths)
	}
}
