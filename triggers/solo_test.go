package triggers

import (
	"slices"
	"strings"
	"testing"
)

// In solo mode no card and no standard line speaks of a crew, in either language, and wherever a line comes otherwise
// one still does. The player's own lines stay.
func TestAloneLines(t *testing.T) {
	de, en := LineTexts("de"), LineTexts("en")
	ls := &LineSet{Off: []string{"roast/0"}}
	ls.AddOwn("roast", "Die Crew bin ich.")
	alone := ls.Alone()
	if len(ls.Off) != 1 || !alone.isOff("roast/0") {
		t.Fatalf("the player's own choice: %v, alone %d", ls.Off, len(alone.Off))
	}
	left := map[string]int{}
	for id := range de {
		i := strings.LastIndex(id, "/")
		if pot := id[:i]; !strings.HasPrefix(id, "fix/") {
			left[pot] += 0
			if !alone.isOff(id) {
				left[pot]++
			}
		}
		says := strings.Contains(de[id], "Crew") || strings.Contains(strings.ToLower(en[id]), " crew")
		if says && !alone.isOff(id) {
			t.Errorf("%s comes alone: %q / %q", id, de[id], en[id])
		}
		if NamesCrew(id) && !says {
			t.Errorf("%s is left out for nothing: %q / %q", id, de[id], en[id])
		}
	}
	for pot, n := range left {
		if n == 0 && pot != "crew" {
			t.Errorf("%s: no line left", pot)
		}
	}
	if left["roast"] != 59 || left["crew_solo"] != 4 || left["gen"] != 3 || left["level/100"] != 1 {
		t.Errorf("left: %v", left)
	}
	if pool := RoastPool(alone); !slices.Contains(pool, OwnBase+1) || len(pool) != 60 {
		t.Errorf("roasts alone: %d, own line %v", len(pool), slices.Contains(pool, OwnBase+1))
	}
	if (*LineSet)(nil).Alone().isOff("crew/0") != true {
		t.Error("without a choice")
	}
}

// Every 250th death alone: a card with lines of its own, in turn, but none where the death has a card for that number.
func TestSoloMarks(t *testing.T) {
	solo := func(n int, ls *LineSet) []Card {
		return ForDeath(Death{Name: "Anna", Deaths: n, CrewDeaths: n, Streak: 1, Rand: fixed(0.5), Lines: ls.Alone(), Solo: true})
	}
	for n, idx := range map[int]int{250: 0, 750: 1, 1250: 2, 2250: 0, 2750: 1, 3750: 3} {
		c := solo(n, nil)
		if len(c) != 2 || c[1].Kind != "crew" || c[1].Count != n || c[1].Song != "crew" || c[1].Line == nil ||
			*c[1].Line != (Line{Pot: "crew_solo", Idx: idx, Name: "Anna", N: n}) {
			t.Errorf("%d: %+v", n, c)
		}
	}
	for _, n := range []int{500, 1000, 1500, 1750, 249} {
		if c := solo(n, nil); len(c) != 1 || (n != 249) != (c[0].Milestone == n) {
			t.Errorf("%d: %+v", n, c)
		}
	}
	var ls LineSet
	ls.SetOff("crew_solo/0", true)
	ls.AddOwn("crew", "{Zahl}!")
	if c := solo(250, &ls); c[1].Line.Idx != 1 {
		t.Errorf("switched off: %+v", c[1].Line)
	}
	if c := solo(1750+2000, &ls); c[1].Line.Text != "{Zahl}!" || c[1].Line.Pot != "crew_solo" {
		t.Errorf("own line: %+v", c[1].Line)
	}
	// A crew keeps both cards and its lines.
	if c := ForDeath(Death{Name: "Anna", Deaths: 500, CrewDeaths: 500, Streak: 1, Rand: fixed(0.5)}); len(c) != 2 || c[1].Line.Pot != "crew" || c[1].Line.Idx != 1 {
		t.Errorf("a crew of one: %+v", c)
	}
}

// A milestone that gets no card counts all the same, and the next biggest one gets it.
func TestQuietMiles(t *testing.T) {
	cards, keys := ForMiles(75, 50, 15, nil, "clean")
	if len(cards) != 1 || cards[0].Area != "maps50" || !slices.Contains(keys, "clean15") || len(keys) != 5 {
		t.Errorf("%+v, %v", cards, keys)
	}
	if cards, keys := ForMiles(70, 3, 15, nil, "clean", "level"); len(cards) != 0 || len(keys) != 3 {
		t.Errorf("%+v, %v", cards, keys)
	}
}
