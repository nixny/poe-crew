package titles

import "testing"

func TestCatalog(t *testing.T) {
	if len(All) != 111 || len(Groups) != 16 {
		t.Fatalf("%d titles in %d groups, version 1 had 111 in 16", len(All), len(Groups))
	}
	ids, v1 := map[string]bool{}, map[string]int{}
	groups := map[string]bool{}
	for _, g := range Groups {
		groups[g.ID] = true
	}
	for _, x := range All {
		if ids[x.ID] || x.ID == "" || !groups[x.Group] || x.Target <= 0 || len(x.Rarity) != 1 {
			t.Fatalf("title %+v", x)
		}
		ids[x.ID] = true
		v1[x.V1]++
	}
	// Version 1 had one name twice ("Kettenreaktion": a death streak and a crash series).
	if v1["Kettenreaktion"] != 2 || len(ByV1("Kettenreaktion")) != 2 {
		t.Fatalf("Kettenreaktion %d", v1["Kettenreaktion"])
	}
}

// Secret titles: 44 as in the design's public list; nothing of them in the public list but where they belong.
func TestSecret(t *testing.T) {
	n := 0
	for i, x := range Public() {
		if !x.Secret {
			continue
		}
		n++
		if x.V1 != "" || x.Text != "" || x.Hint != "" || x.Stat != "" || x.Target != 0 || x.ID != All[i].ID {
			t.Fatalf("public secret title %+v", x)
		}
	}
	if n != 44 || !SecretStat["crashes"] || SecretStat["deaths"] {
		t.Fatalf("%d secret, secret numbers %v", n, SecretStat)
	}
	have := map[string]int64{"deaths_10": 1, "deaths_100": 2, "crashes_30": 3}
	if Shown(None, have) != "" || Choosable(None, nil) != "" || Shown("", have) != "deaths_100" || Shown("deaths_10", have) != "deaths_10" || Shown("crashes_30", have) != "deaths_100" || Shown("level_100", have) != "deaths_100" {
		t.Fatal("shown title")
	}
}

// The clean map streaks were raised to 15, 50 and 100; who has one from before keeps it and is not given it again.
func TestCleanStreakRaised(t *testing.T) {
	have := map[string]int64{"map_clean_streak_10": 7}
	if got := Reached(map[string]int{"map_clean_streak": 14}, have); len(got) != 0 {
		t.Fatalf("14 in a row: %v", got)
	}
	if got := Reached(map[string]int{"map_clean_streak": 60}, have); len(got) != 1 || got[0] != "map_clean_streak_5" {
		t.Fatalf("60 in a row: %v", got)
	}
	if Shown("map_clean_streak_10", have) != "map_clean_streak_10" {
		t.Fatal("an old one cannot be shown any more")
	}
}

func TestReached(t *testing.T) {
	got := Reached(map[string]int{"deaths": 120, "map_fastest": 140}, map[string]int64{"deaths_10": 5})
	want := map[string]bool{"deaths_100": true, "deaths_69": true, "map_fastest_240": true, "map_fastest_150": true}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for _, id := range got {
		if !want[id] {
			t.Fatalf("%v", got)
		}
	}
	if len(Reached(map[string]int{"map_fastest": 0}, nil)) != 0 {
		t.Fatal("no run yet counts as fast")
	}
}
