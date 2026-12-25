package triggers

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Both languages have the same pots with the same sizes, so a line reference means the same line in each.
func TestLinesMatch(t *testing.T) {
	shape := func(lang string) map[string]any {
		b, err := Lines.ReadFile("lines/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var f map[string]json.RawMessage
		json.Unmarshal(b, &f)
		out := map[string]any{}
		for _, k := range []string{"roast", "gen", "crew", "crew_solo", "streak"} {
			var l []string
			json.Unmarshal(f[k], &l)
			out[k] = len(l)
		}
		for _, k := range []string{"death", "level"} {
			var m map[string][]string
			json.Unmarshal(f[k], &m)
			sizes := map[string]int{}
			for kk, v := range m {
				sizes[kk] = len(v)
			}
			out[k] = sizes
		}
		var fix, regeln map[string]string
		json.Unmarshal(f["fix"], &fix)
		json.Unmarshal(f["regeln"], &regeln)
		keys := []string{}
		for k := range fix {
			keys = append(keys, "fix/"+k)
		}
		for _, k := range []string{"roast_prefix", "level_generic", "streak_generic"} {
			if regeln[k] == "" {
				t.Errorf("%s: regeln.%s missing", lang, k)
			}
		}
		out["fix"] = len(keys)
		return out
	}
	if de, en := shape("de"), shape("en"); !reflect.DeepEqual(de, en) {
		t.Fatalf("de %v\nen %v", de, en)
	}
}

// fixed returns the same number every time (0.5: no 12 % chance comes up).
func fixed(v float64) Rand { return func() float64 { return v } }

func death(n, streak, roasts, crew int) []Card {
	return ForDeath(Death{Name: "Anna", Deaths: n, CrewDeaths: crew, Streak: streak, Rand: fixed(0.5)})
}

// The milestones of version 1, in its order: 100th › 69th › 35th › streak › plain.
func TestDeathRules(t *testing.T) {
	c := death(100, 3, 2, 101)[0]
	if c.Kind != "death" || c.Milestone != 100 || c.Song != "death" || c.Line.Pot != "death" || c.Line.Key != "100" || c.Count != 3 || c.Fun {
		t.Fatalf("100th: %+v %+v", c, c.Line)
	}
	if c := death(1200, 1, 0, 1)[0]; c.Line.Pot != "gen" || c.Line.Idx != 12%4 {
		t.Fatalf("1200th: %+v", c.Line)
	}
	if c := death(69, 1, 1, 70)[0]; c.Song != "nice" || c.Line.Key != "69" || c.Milestone != 69 {
		t.Fatalf("69th: %+v", c)
	}
	if c := death(70, 1, 2, 71)[0]; c.Milestone != 70 || (c.Tone != "gong" && c.Song != "death") || c.Line.Pot != "roast" || !c.Line.Prefix || c.Line.N != 70 {
		t.Fatalf("70th: %+v %+v", c, c.Line)
	}
	if c := death(13, 4, 0, 50)[0]; c.Kind != "streak" || c.Count != 4 || c.Line.Pot != "streak" || c.Line.Idx != 2 || c.Line.N != 4 {
		t.Fatalf("streak: %+v %+v", c, c.Line)
	}
	if c := death(13, 30, 0, 50)[0]; c.Line.Idx != -1 {
		t.Fatalf("long streak: %+v", c.Line)
	}
	if c := death(42, 1, 0, 50)[0]; c.Line == nil || c.Line.Pot != "fix" || c.Line.Key != "42" {
		t.Fatalf("42nd: %+v", c)
	}
	if c := death(13, 1, 0, 50)[0]; c.Line != nil || c.Milestone != 0 || c.Song != "" {
		t.Fatalf("plain: %+v", c)
	}
	cs := death(13, 1, 0, 500)
	if len(cs) != 2 || cs[1].Kind != "crew" || cs[1].Count != 500 || cs[1].Line.Idx != 1 || cs[1].Song != "crew" {
		t.Fatalf("crew 500: %+v", cs)
	}
	// Low dice: the 35th plays a death song, a plain death the fun sound, a streak rolls its playlist.
	if c := ForDeath(Death{Name: "A", Deaths: 70, CrewDeaths: 1, Streak: 1, Rand: fixed(0.01)})[0]; c.Song != "death" || c.Tone != "" {
		t.Fatalf("35th with song: %+v", c)
	}
	if c := ForDeath(Death{Name: "A", Deaths: 13, CrewDeaths: 1, Streak: 2, Rand: fixed(0.01)})[0]; !c.Fun || !c.Playlist {
		t.Fatalf("low dice: %+v", c)
	}
	no := false // a streak keeps the roll of its second death
	if c := ForDeath(Death{Name: "A", Deaths: 13, CrewDeaths: 1, Streak: 3, StreakList: &no, Rand: fixed(0.01)})[0]; c.Playlist {
		t.Fatalf("streak rolled again: %+v", c)
	}
}

// Roasts come in turn without repeating until the pot is used up, then a fresh round (version 1's pickRoast).
func TestRoastsInTurn(t *testing.T) {
	n := pots["roast"]
	var used []int
	seen := map[int]bool{}
	for k := 0; k < n; k++ {
		c := ForDeath(Death{Name: "A", Deaths: 35, CrewDeaths: 1, Streak: 1, RoastsUsed: used})[0]
		i := c.Line.Idx
		if seen[i] || i < 0 || i >= n {
			t.Fatalf("pick %d: %d again or out of range", k, i)
		}
		seen[i] = true
		used = append(used, i)
	}
	if left := RoastsLeft(used); len(left) != n {
		t.Fatalf("after a full round %d left, want all %d", len(left), n)
	}
	if left := RoastsLeft(append(used, 3)); len(left) != n-1 || slices.Contains(left, 3) {
		t.Fatalf("second round: %v", left)
	}
}

// The 12 % chances come out near 12 %.
func TestChance(t *testing.T) {
	fun, song := 0, 0
	const runs = 20000
	for i := 0; i < runs; i++ {
		c := ForDeath(Death{Deaths: 13, CrewDeaths: 1, Streak: 1})[0]
		if c.Fun {
			fun++
		}
		c = ForDeath(Death{Deaths: 35, CrewDeaths: 1, Streak: 1})[0]
		if c.Song != "" {
			song++
		}
	}
	for name, got := range map[string]int{"fun": fun, "35 song": song} {
		if p := float64(got) / runs; p < 0.11 || p > 0.13 {
			t.Errorf("%s: %.3f", name, p)
		}
	}
}

// Level-ups as in version 1: below 70 only every 5th, song levels with a line.
func TestLevelRules(t *testing.T) {
	for lv, want := range map[int]string{3: "none", 5: "plain", 15: "song", 23: "none", 30: "song", 35: "plain", 40: "song", 50: "song", 55: "plain", 60: "song", 70: "song", 71: "plain", 75: "song", 80: "song", 81: "plain", 82: "song", 91: "song", 100: "song"} {
		c, ok := ForLevel("Anna", lv, nil)
		got := "plain"
		if !ok {
			got = "none"
		} else if c.Song != "" {
			got = "song"
		}
		if got != want {
			t.Errorf("level %d: %s, want %s", lv, got, want)
		}
	}
	if c, _ := ForLevel("Anna", 60, nil); c.Line.Key != "60" || c.Line.N != 60 || c.Line.Name != "Anna" {
		t.Fatalf("level 60 line: %+v", c.Line)
	}
}

func TestActMapCrash(t *testing.T) {
	if c := ForAct(Act{Part: "act", N: 3, First: true}); c.Song != "act" || !c.First || c.Count != 3 {
		t.Fatalf("act 3: %+v", c)
	}
	if c := ForAct(Act{Part: "interlude", N: 1}); c.Song != "" {
		t.Fatalf("interlude: %+v", c)
	}
	if cs := ForMap(MapRun{Deaths: 6, Total: 7}); len(cs) != 1 || cs[0].Msg != "deadly" {
		t.Fatalf("deadly: %+v", cs)
	}
	if cs := ForMap(MapRun{Clean: 2, Total: 3}); len(cs) != 1 || !cs[0].Own || cs[0].Count != 2 {
		t.Fatalf("chime: %+v", cs)
	}
	for n, song := range map[int]string{5: "", 10: "", 20: "", 25: "map", 30: "", 50: "map", 75: "map"} {
		if cs := ForMap(MapRun{Clean: n, Total: 90}); cs[0].Count != n || cs[0].Song != song {
			t.Fatalf("clean streak %d: %+v", n, cs)
		}
	}
	cs := ForMap(MapRun{Area: "Crypt", Seconds: 90, Clean: 7, Total: 50, CrewBest: 120, AreaLevel: 75, BestTier: 8})
	if len(cs) != 2 || cs[0].Count != 7 || cs[1].Kind != "record" || cs[1].Num != 90 || cs[1].Was != 120 {
		t.Fatalf("best time (and only two cards): %+v", cs)
	}
	never := Rand(func() float64 { return 0.999 })
	for n, song := range map[int]string{1715: "", 1750: "death"} {
		if cs := ForDeath(Death{Deaths: n, CrewDeaths: n, Solo: true, Rand: never}); len(cs) != 1 || cs[0].Song != song {
			t.Fatalf("death %d alone: %+v", n, cs)
		}
	}
	if cs := ForDeath(Death{Deaths: 1750, CrewDeaths: 1750, Rand: never}); len(cs) != 2 || cs[0].Song != "" || cs[1].Song != "crew" {
		t.Fatalf("death 1750 in a crew: %+v", cs)
	}
	if cs := ForMap(MapRun{Area: "Crypt", Seconds: 90, CrewBest: 90, BestBy: "Mara"}); len(cs) != 1 || cs[0].Msg != "best_tie" || cs[0].With != "Mara" {
		t.Fatalf("best time equalled: %+v", cs)
	}
	if cs := ForMap(MapRun{Area: "Crypt", Seconds: 80, CrewBest: 90, BestBy: "Mara"}); len(cs) != 1 || cs[0].Msg != "best" || cs[0].With != "" {
		t.Fatalf("best time beaten: %+v", cs)
	}
	if cs := ForMap(MapRun{Seconds: 50, Clean: 1, Total: 2, CrewBest: 120}); len(cs) != 1 {
		t.Fatalf("a run under 60 s is no best time: %+v", cs)
	}
	if cs := ForMap(MapRun{Deaths: 1, AreaLevel: 75, BestTier: 8, Total: 9}); len(cs) != 1 || cs[0].Msg != "tier" || cs[0].Num != 11 {
		t.Fatalf("tier: %+v", cs)
	}
	if c := ForCrash(3, "graphics"); c.Count != 3 || c.Tone != "crashstreak" || c.Msg != "graphics" {
		t.Fatalf("crash: %+v", c)
	}
}

func TestAscendOvertakeCrownsMiles(t *testing.T) {
	if !Ascended("Witch", "Infernalist") || Ascended("Infernalist", "Blood Mage") || Ascended("Witch", "") {
		t.Fatal("ascended")
	}
	ps := []MapPlayer{{ID: "a", Runs: 40, Clean: 32, Deaths: 12, FastRuns: 30, FastSecs: 3000}, {ID: "b", Runs: 36, Clean: 36, Deaths: 0, FastRuns: 25, FastSecs: 2000},
		{ID: "c", Runs: 24, Clean: 24, Deaths: 0, FastRuns: 24, FastSecs: 1440}} // c has the best averages, of too few runs
	before := Crowns(ps)
	if before["king"][0] != "a" || before["fast"][0] != "b" || before["safe"][0] != "b" || before["clean"][0] != "b" {
		t.Fatalf("crowns: %v", before)
	}
	// Speed counts its own runs: one short or lost run too few, and only the other two crowns are c's.
	ps[2].Runs, ps[2].Clean = 25, 25
	if c := Crowns(ps); c["fast"][0] != "b" || len(c["safe"]) != 2 || len(c["clean"]) != 2 {
		t.Fatalf("25 runs, 24 for speed: %v", c)
	}
	ps[2].Runs, ps[2].Clean = 24, 24
	ps[1].Runs, ps[1].Clean = 40, 40 // b draws level on runs: a shared crown
	names := func(ids []string) string { return strings.Join(ids, ",") }
	cs := ForCrowns(before, Crowns(ps), "b", names)
	if len(cs) != 1 || cs[0].Msg != "crown_tie" || cs[0].Part != "king" || cs[0].Area != "a" {
		t.Fatalf("tie: %+v", cs)
	}
	ps[1].Runs = 41
	if cs := ForCrowns(before, Crowns(ps), "b", names); len(cs) != 1 || cs[0].Msg != "crown" || cs[0].Area != "a" {
		t.Fatalf("new king: %+v", cs)
	}
	if cs := ForCrowns(map[string][]string{}, Crowns(ps), "b", names); len(cs) != 0 {
		t.Fatalf("a first holder is no news: %+v", cs)
	}
	if _, keys := ForMiles(60, 20, 14, nil); len(keys) != 0 {
		t.Fatalf("14 clean runs in a row: %v", keys)
	}
	if cards, keys := ForMiles(60, 20, 15, nil); len(cards) != 1 || cards[0].Part != "clean" || cards[0].Num != 15 || keys[0] != "clean15" {
		t.Fatalf("15 clean runs in a row: %+v %v", cards, keys)
	}
	cards, keys := ForMiles(75, 50, 3, []string{"lvl68"})
	if len(cards) != 1 || cards[0].Area != "maps50" || len(keys) != 3 {
		t.Fatalf("miles: %+v %v", cards, keys)
	}
	if cards, _ := ForMiles(75, 50, 3, append(keys, "lvl68")); len(cards) != 0 {
		t.Fatalf("again: %+v", cards)
	}
}
