package crewstate

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"poecrew/triggers"
)

func newGame(rnd triggers.Rand) *Game {
	g := &Game{Crew: &Crew{}, Rand: rnd, Files: []triggers.File{
		{Sum: "n1", Name: "nice.mp3", List: "song_milestone"}, {Sum: "s1", Name: "a.mp3", List: "song_death"},
		{Sum: "s2", Name: "b.mp3", List: "song_death"}, {Sum: "s3", Name: "c.mp3", List: "song_good"},
		{Sum: "f1", Name: "furz-1.mp3", List: "death_random"}, {Sum: "f2", Name: "boing.mp3", List: "death_random"},
		{Sum: "p1", Name: "01.mp3", List: "streak:CS"}, {Sum: "p2", Name: "02.mp3", List: "streak:CS"},
		{Sum: "m1", Name: "01.mp3", List: "mapserie:Go"}, {Sum: "g1", Name: "x.gif", List: "gif:tod100"},
	}}
	for _, id := range []string{"anna", "ben", "cleo"} {
		g.Members = append(g.Members, &Member{ID: id, Name: id, P: &Player{}, Chars: []*Character{{Name: id + "Char"}}})
	}
	return g
}

type step struct {
	player string
	at     int64
	e      Event
}

// history makes a long random game of three players: areas, levels (with an ascendancy), deaths in streaks, acts,
// map runs and crashes.
func history(seed uint64) []step {
	r := rand.New(rand.NewPCG(seed, 1))
	var out []step
	at := int64(1_700_000_000)
	level := map[string]int{}
	areas := []string{"G1_1", "G1_2", "G2_1", "C_G1_3", "MapCrypt", "MapUniqueVault", "HideoutX"}
	for range 3000 {
		at += int64(r.IntN(200)) + 1
		p := []string{"anna", "ben", "cleo"}[r.IntN(3)]
		ch := p + "Char"
		var e Event
		switch k := r.IntN(100); {
		case k < 15:
			id := areas[r.IntN(len(areas))]
			out = append(out, step{p, at, Event{Kind: "area_gen", AreaID: id}})
			e = Event{Kind: "area_name", Area: "Area " + id}
		case k < 45:
			e = Event{Kind: "death", Character: ch}
		case k < 60:
			level[p] = min(level[p]+1, 100)
			class := "Warrior"
			if level[p] > 30 {
				class = "Titan"
			}
			e = Event{Kind: "level", Character: ch, Class: class, Level: level[p]}
		case k < 68:
			n := r.IntN(4) + 1
			e = Event{Kind: "act", AreaID: "G" + string(rune('0'+n)) + "_1", Part: "act", N: n}
			if r.IntN(5) == 0 {
				e.AreaID = "MapCrypt"
			}
		case k < 92:
			e = Event{Kind: "map", AreaID: areas[4+r.IntN(2)], Area: []string{"Crypt", "Vault", "Bog"}[r.IntN(3)],
				AreaLevel: 65 + r.IntN(20), Value: int64(30 + r.IntN(400)), Deaths: max(0, r.IntN(5)-3), Lost: r.IntN(20) == 0,
				Continued: r.IntN(15) == 0, Boss: []string{"", "", "The Bodach"}[r.IntN(3)], BossDied: []string{"", ch}[r.IntN(2):][:1]}
		case k < 96:
			e = Event{Kind: "crash", Reason: "desync"}
		case k < 97:
			e = Event{Kind: "deaths", Value: int64(r.IntN(2000) + 1)}
		case k < 98:
			e = Event{Kind: "login"}
		default:
			e = Event{Kind: "played", Value: int64(r.IntN(100000) + 1)}
		}
		out = append(out, step{p, at, e})
	}
	return out
}

// The core promise: a replay of the recorded events (crew without a server) ends exactly where the live decisions
// (server, or the player's own app) left the crew: the same numbers, the same memory of picks, the same history.
func TestReplayMatchesLive(t *testing.T) {
	for seed := range uint64(8) {
		r := rand.New(rand.NewPCG(seed, 2))
		live := newGame(r.Float64)
		var feedLive []FeedItem
		type rec struct {
			step
			cards []triggers.Card
		}
		var recs []rec
		for _, s := range history(seed) {
			it := live.Apply(live.Member(s.player), s.e, s.at, true, nil)
			var cards []triggers.Card
			if it != nil {
				feedLive = append(feedLive, *it)
				cards = it.Cards
			}
			recs = append(recs, rec{s, cards})
		}
		replay := newGame(nil)
		var feedReplay []FeedItem
		for _, x := range recs {
			if it := replay.Apply(replay.Member(x.player), x.e, x.at, false, x.cards); it != nil {
				feedReplay = append(feedReplay, *it)
			}
		}
		if !reflect.DeepEqual(live.Crew, replay.Crew) {
			t.Fatalf("seed %d: crew differs:\nlive   %+v\nreplay %+v", seed, live.Crew, replay.Crew)
		}
		for i := range live.Members {
			a, b := live.Members[i], replay.Members[i]
			if !reflect.DeepEqual(a.P, b.P) || !reflect.DeepEqual(a.Chars, b.Chars) {
				t.Fatalf("seed %d: %s differs:\nlive   %+v %+v\nreplay %+v %+v", seed, a.ID, a.P, a.Chars[0], b.P, b.Chars[0])
			}
		}
		if !reflect.DeepEqual(feedLive, feedReplay) {
			t.Fatalf("seed %d: history differs (%d / %d entries)", seed, len(feedLive), len(feedReplay))
		}
		lj, _ := json.Marshal(live.Stats())
		rj, _ := json.Marshal(replay.Stats())
		if string(lj) != string(rj) {
			t.Fatalf("seed %d: stats differ", seed)
		}
		if len(feedLive) < 1000 || live.Crew.Miles == nil || len(live.Crew.Pick.SongLast) == 0 || len(live.Crew.RoastsUsed) == 0 {
			t.Fatalf("seed %d: the history did not reach everything (%d entries, miles %v, songs %v, roasts %v)", seed,
				len(feedLive), live.Crew.Miles, live.Crew.Pick.SongLast, live.Crew.RoastsUsed)
		}
	}
}

// An act, a map or a title tells the level of the character played (the number at the picture of the overlay's card), but not
// that of a hidden one.
func TestEntryLevel(t *testing.T) {
	g := newGame(rand.New(rand.NewPCG(1, 2)).Float64)
	m := g.Members[0]
	name := m.Chars[0].Name
	g.Apply(m, Event{Kind: "level", Character: name, Class: "Titan", Level: 71}, 1000, true, nil)
	run := Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 80, Value: 90}
	if it := g.Apply(m, run, 2000, true, nil); it == nil || it.Level != 71 {
		t.Fatalf("a map: %+v", it)
	}
	m.Chars[0].Hidden = true
	if it := g.Apply(m, run, 3000, true, nil); it == nil || it.Level != 0 {
		t.Fatalf("a map with a hidden character: %+v", it)
	}
	die := Event{Kind: "death", Character: name}
	if it := g.Apply(m, die, 4000, true, nil); it == nil || it.Level != 0 {
		t.Fatalf("a hidden character dies: %+v", it)
	}
	m.Chars[0].Hidden = false
	if it := g.Apply(m, die, 5000, true, nil); it == nil || it.Level != 71 {
		t.Fatalf("a death: %+v", it)
	}
}

// Clone: deciding on a copy leaves the kept state as it was.
func TestClone(t *testing.T) {
	g := newGame(nil)
	for _, s := range history(3)[:800] {
		g.Apply(g.Member(s.player), s.e, s.at, true, nil)
	}
	before, _ := json.Marshal(struct {
		C *Crew
		M []*Member
	}{g.Crew, g.Members})
	c := g.Clone()
	for _, s := range history(4)[:800] {
		c.Apply(c.Member(s.player), s.e, s.at+1e7, true, nil)
	}
	after, _ := json.Marshal(struct {
		C *Crew
		M []*Member
	}{g.Crew, g.Members})
	if string(before) != string(after) {
		t.Fatal("deciding on the clone changed the original")
	}
}

// What a server does with the events, step by step: numbers, streaks, acts, maps, crash series, and the history.
func TestRules(t *testing.T) {
	g := newGame(func() float64 { return 0.99 }) // no 12 % rolls
	anna, ben := g.Member("anna"), g.Member("ben")
	at := int64(1000)
	apply := func(m *Member, e Event) *FeedItem { at += 60; return g.Apply(m, e, at, true, nil) }
	apply(anna, Event{Kind: "area_gen", AreaID: "G2_3"})
	apply(anna, Event{Kind: "area_name", Area: "Mastodon Badlands"})
	if it := apply(anna, Event{Kind: "level", Character: "AnnaChar", Class: "Warrior", Level: 15}); it == nil ||
		len(it.Cards) != 1 || it.Cards[0].Song != "level" || it.Area != "Mastodon Badlands" {
		t.Fatalf("level 15: %+v", it)
	}
	apply(anna, Event{Kind: "death", Character: "AnnaChar"})
	it := apply(anna, Event{Kind: "death", Character: "annachar"}) // case does not matter
	ch := anna.Chars[0]
	if ch.Deaths != 2 || ch.DeathsBy["a2"] != 2 || ch.LevelAt[14] == 0 || it.Cards[0].Kind != "streak" || it.Cards[0].Count != 2 {
		t.Fatalf("deaths: %+v, card %+v", ch, it.Cards)
	}
	if it := apply(anna, Event{Kind: "level", Character: "AnnaChar", Class: "Titan", Level: 16}); len(it.Cards) != 1 ||
		it.Cards[0].Kind != "ascend" || len(anna.P.Ascended) != 1 {
		t.Fatalf("ascendancy: %+v", it.Cards)
	}
	for _, level := range []int{-1, 0, 101} { // the game has none of them
		if it := apply(anna, Event{Kind: "level", Character: "AnnaChar", Class: "Warbringer", Level: level}); it != nil || ch.Level != 16 || ch.Class != "Titan" {
			t.Fatalf("level %d: %+v, %+v", level, it, ch)
		}
		if apply(anna, Event{Kind: "level", Character: "Stranger", Level: level}); len(anna.Suggested) != 0 {
			t.Fatalf("suggested with level %d", level)
		}
	}
	apply(anna, Event{Kind: "played", Value: 3600})
	if ch.Played != 3600 {
		t.Fatalf("played: %d", ch.Played)
	}
	alone := &Game{Crew: &Crew{}, Members: []*Member{{ID: "a", P: &Player{}}, {ID: "b", P: &Player{}, Gone: true}}}
	if it := alone.Apply(alone.Members[0], Event{Kind: "act", AreaID: "G2_1", Part: "act", N: 2}, at, true, nil); it.Cards[0].First {
		t.Fatal("the first of a crew alone")
	}
	if it := apply(ben, Event{Kind: "act", AreaID: "G2_1", Part: "act", N: 2}); it.Cards[0].First {
		t.Fatalf("Anna is in act 2 already: %+v", it.Cards)
	}
	apply(anna, Event{Kind: "act", AreaID: "G1_1", Part: "act", N: 1})
	if it := apply(anna, Event{Kind: "act", AreaID: "G1_2", Part: "act", N: 1}); it != nil {
		t.Fatalf("not further: %+v", it)
	}
	if it := apply(anna, Event{Kind: "act", AreaID: "G3_1", Part: "act", N: 3}); len(it.Cards) != 3 ||
		it.Cards[1].Msg != "overtook" || it.Cards[2].For != "ben" {
		t.Fatalf("overtake: %+v", it.Cards)
	}
	if it := apply(anna, Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 70, Value: 90}); it == nil ||
		g.Crew.MapBest["Crypt"] != 90 || anna.P.Maps.Total != 1 || it.Character != "annaChar" { // as the player wrote it
		t.Fatalf("map: %+v %+v", it, g.Crew)
	}
	if it := apply(anna, Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 70, Value: 90, Continued: true}); it != nil ||
		anna.P.Maps.Total != 1 {
		t.Fatal("a continued run counted again")
	}
	apply(ben, Event{Kind: "crash"})
	if it := apply(ben, Event{Kind: "crash"}); it.Cards[0].Count != 2 {
		t.Fatalf("crash series: %+v", it.Cards)
	}
	if it := apply(anna, Event{Kind: "death", Character: "Stranger"}); it != nil || len(anna.Chars) != 1 || len(anna.Suggested) != 0 {
		t.Fatal("only the player's own characters count, and a death says nothing about whose it is")
	}
	solo := &Game{Members: []*Member{{ID: "x", P: &Player{}, Chars: []*Character{{Name: "X"}}}}}
	if it := solo.Apply(solo.Members[0], Event{Kind: "death", Character: "X"}, 1, true, nil); it != nil ||
		solo.Members[0].Chars[0].Deaths != 1 {
		t.Fatal("without a crew only the player's own numbers change")
	}
}

// Two friends play together and both game logs have both of their lines: each one's hero counts for its player only. The
// other one is suggested until its player lists it, and a death alone suggests nobody.
func TestSuggested(t *testing.T) {
	g := &Game{Crew: &Crew{}}
	for _, id := range []string{"anna", "ben"} {
		g.Members = append(g.Members, &Member{ID: id, Name: id, P: &Player{}})
	}
	anna, ben := g.Members[0], g.Members[1]
	at := int64(0)
	both := func(e Event) {
		at++
		for _, m := range g.Members {
			if it := g.Apply(m, e, at, true, nil); it != nil && m.Char(e.Character) == nil {
				t.Fatalf("%s is not a character of %s: %+v", e.Character, m.ID, it)
			}
		}
	}
	names := func(m *Member) string {
		var out []string
		for _, ch := range g.SuggestedTo(m) {
			out = append(out, ch.Name)
		}
		return strings.Join(out, " ")
	}
	both(Event{Kind: "death", Character: "BenHero"})
	both(Event{Kind: "level", Character: "AnnaHero", Class: "Monk", Level: 5})
	both(Event{Kind: "level", Character: "BenHero", Class: "Witch", Level: 7})
	both(Event{Kind: "death", Character: "benhero"})
	if names(anna) != "BenHero AnnaHero" || len(anna.Chars) != 0 || anna.Deaths() != 0 || g.Crew.History.Deaths != nil {
		t.Fatalf("suggested to anna: %s, characters %v", names(anna), anna.Chars)
	}
	if ch := anna.Suggested[1]; ch.Class != "Witch" || ch.Level != 7 || ch.Deaths != 1 {
		t.Fatalf("what it did so far: %+v", ch)
	}
	c := g.Clone()
	c.Apply(c.Members[0], Event{Kind: "death", Character: "BenHero"}, at, true, nil)
	if anna.Suggested[1].Deaths != 1 {
		t.Fatal("a clone changed the game")
	}
	ben.Chars = []*Character{{Name: "BenHero"}}
	if both(Event{Kind: "death", Character: "BenHero"}); names(anna) != "AnnaHero" || names(ben) != "AnnaHero" || ben.Deaths() != 1 || anna.Deaths() != 0 {
		t.Fatalf("ben lists his: anna %s, ben %s", names(anna), names(ben))
	}
	for i := range 2 * maxSuggested {
		both(Event{Kind: "level", Character: fmt.Sprint("Other", i), Level: 1})
	}
	if len(anna.Suggested) != maxSuggested || anna.Suggested[maxSuggested-1].Name != fmt.Sprint("Other", 2*maxSuggested-1) {
		t.Fatalf("the latest ones only: %d", len(anna.Suggested))
	}
}

// The game's own count (/deaths) lifts the character that is played, never another one and never down, and says nothing
// about when, where or in what streak.
func TestDeathsTold(t *testing.T) {
	g := &Game{Crew: &Crew{}, Members: []*Member{{ID: "anna", Name: "Anna", P: &Player{},
		Chars: []*Character{{Name: "Hero"}, {Name: "Alt"}}}}}
	m := g.Members[0]
	at := int64(1_700_000_000)
	line := func(kind, name string, told int64) *FeedItem {
		at += 3600
		return g.Apply(m, Event{Kind: kind, Character: name, Level: 20, Value: told}, at, true, nil)
	}
	want := func(when string, hero, alt int) {
		t.Helper()
		if m.Chars[0].Deaths != hero || m.Chars[1].Deaths != alt {
			t.Fatalf("%s: %d and %d deaths, want %d and %d", when, m.Chars[0].Deaths, m.Chars[1].Deaths, hero, alt)
		}
	}
	line("deaths", "", 5)
	want("nobody named yet", 0, 0)
	line("death", "Hero", 0)
	want("what waited comes before the death", 6, 0)
	if it := line("deaths", "", 9); it != nil {
		t.Fatalf("an entry for it: %+v", it)
	}
	want("while the hero plays", 9, 0)
	if it := line("deaths", "", 12); it == nil || it.Kind != "title" || len(it.Cards) > 0 {
		t.Fatalf("the title for ten deaths comes without a card: %+v", it)
	}
	for _, n := range []int64{3, 0, -4, maxDeathsTold + 1, 1 << 40} {
		line("deaths", "", n)
		want(fmt.Sprint("told ", n), 12, 0)
	}
	if h := g.Crew.History.Deaths; len(h) != 1 || m.Chars[0].DeathsBy["other"] != 1 || m.P.StreakBest != 1 {
		t.Fatalf("more than the one death that was seen: %v %v, streak %d", h, m.Chars[0].DeathsBy, m.P.StreakBest)
	}
	for _, back := range []string{"login", "session_start", "session_end"} {
		alt := m.Chars[1].Deaths
		line(back, "", 0)
		line("deaths", "", 500)
		want(back+": it is not sure who plays", 12, alt)
		line(back, "", 0) // and somebody else is chosen
		line("level", "Hero", 0)
		want(back+": the number was not the hero's", 12, alt)
		line(back, "", 0)
		line("deaths", "", int64(alt+30))
		line("level", "Friend", 0) // somebody in the same group: not one of the player's
		want(back+": a friend's level-up", 12, alt)
		line("level", "Alt", 0)
		want(back+": the other one plays", 12, alt+30)
	}
	g.Crew = nil
	line("deaths", "", 200)
	want("in no crew", 12, 200)
}

// The game's play time (/played) goes to the character that is played like its deaths, and is taken as it is.
func TestPlayedTold(t *testing.T) {
	g := &Game{Crew: &Crew{}, Members: []*Member{{ID: "anna", Name: "Anna", P: &Player{LastChar: "Hero"},
		Chars: []*Character{{Name: "Hero", Char: Char{Played: 90}}, {Name: "Alt"}}}}}
	m := g.Members[0]
	for i, s := range []struct {
		kind, name string
		told       int64
		hero, alt  int64
	}{
		{"played", "", 7200, 90, 0}, // the hero was seen last, but not since the game was started
		{"level", "Friend", 0, 90, 0},
		{"level", "Hero", 0, 7200, 0},
		{"played", "", 9000, 9000, 0},
		{"played", "", 8000, 8000, 0},
		{"played", "", 0, 8000, 0},
		{"played", "", 100 * 365 * 86400, 8000, 0},
		{"level", "Alt", 0, 8000, 0}, // the hero has it, it does not go on to the next one
		{"login", "", 0, 8000, 0},
		{"played", "", 60, 8000, 0},
		{"played", "", 70, 8000, 0},
		{"deaths", "", 3, 8000, 0},
		{"level", "Alt", 0, 8000, 70},
		{"session_end", "", 0, 8000, 70},
		{"played", "", 500, 8000, 70},
		{"login", "", 0, 8000, 70},
		{"death", "Hero", 0, 8000, 70}, // it was not the hero's
	} {
		if it := g.Apply(m, Event{Kind: s.kind, Character: s.name, Level: 20, Value: s.told}, 1_700_000_000+int64(i)*3600, true, nil); it != nil && s.kind == "played" {
			t.Fatalf("%d: an entry for it: %+v", i, it)
		}
		if m.Chars[0].Played != s.hero || m.Chars[1].Played != s.alt {
			t.Fatalf("%d, %s %s %d: %d and %d seconds, want %d and %d", i, s.kind, s.name, s.told, m.Chars[0].Played, m.Chars[1].Played, s.hero, s.alt)
		}
	}
	if m.Chars[0].Deaths != 1 || m.Chars[1].Deaths != 3 {
		t.Fatalf("both numbers wait at the same time: %d and %d deaths", m.Chars[0].Deaths, m.Chars[1].Deaths)
	}
}

// The stored types keep the server's data file names: an old file loads into them.
func TestStoredNames(t *testing.T) {
	var x struct {
		Player
		Chars []*Character `json:"characters"`
		Crew  Crew         `json:"crew"`
	}
	old := `{"last_area":"A","last_area_id":"G1_1","last_char":"C","streak_n":2,"streak_at":5,"streak_list":true,
		"streak_list_name":"streak:x","act_best":3,"ascended":["Titan"],"maps":{"total":4,"clean_runs":2,"uniques":["V"]},
		"crash_at":9,"crash_n":1,"characters":[{"id":"i","name":"C","class":"Titan","level":40,"deaths":7,
		"level_at":[1,2],"deaths_by":{"a1":7},"played":99}],"crew":{"roasts_used":[1],"map_best":{"Crypt":70},
		"map_best_by":{"Crypt":"i"},"miles":["lvl70"],"pick":{"fun_used":["furz"]}}}`
	if err := json.Unmarshal([]byte(old), &x); err != nil {
		t.Fatal(err)
	}
	c := x.Chars[0]
	if x.LastAreaID != "G1_1" || x.StreakListName != "streak:x" || x.Maps.Total != 4 || x.CrashN != 1 || c.Class != "Titan" ||
		c.Level != 40 || c.DeathsBy["a1"] != 7 || c.Played != 99 || x.Crew.MapBestBy["Crypt"] != "i" || x.Crew.Pick.FunUsed[0] != "furz" {
		t.Fatalf("%+v %+v", x, c)
	}
}

// The OBS page shows the main character, else the highest, like every other page.
func TestObsShownCharacter(t *testing.T) {
	g := &Game{Crew: &Crew{}, Members: []*Member{
		{ID: "a", Name: "Anna", P: &Player{}, Chars: []*Character{{Name: "Low", Char: Char{Level: 10}}, {Name: "High", Char: Char{Class: "Monk", Level: 40}},
			{Name: "Secret", Hidden: true, Char: Char{Level: 90, Deaths: 5}}}},
		{ID: "b", Name: "Ben", P: &Player{}, Chars: []*Character{{Name: "Main", Main: true, Char: Char{Level: 5}}, {Name: "Big", Char: Char{Level: 50, Played: 60}}}},
	}}
	o := g.Obs("C", nil, 1, "", nil)
	got := map[string]ObsPlayer{}
	for _, p := range o.Players {
		got[p.Name] = p
	}
	if a := got["Anna"]; a.Character != "High" || a.Class != "Monk" || a.Level != 40 || a.Deaths != 0 {
		t.Fatalf("highest without a main: %+v", a)
	}
	if b := got["Ben"]; b.Character != "Main" || b.Level != 5 {
		t.Fatalf("main character first: %+v", b)
	}
}

// Titles come with the events, the same live and in a replay: deaths, a death streak, deaths in one area, map runs
// (the fastest clean one, streaks, lost runs, a map above the character), crashes with their reasons.
func TestTitles(t *testing.T) {
	g := newGame(rand.New(rand.NewPCG(1, 2)).Float64)
	m := g.Members[0]
	m.Chars = []*Character{{Name: "Hero"}}
	at := int64(1_700_000_000)
	g.Apply(m, Event{Kind: "level", Character: "Hero", Level: 60}, at, true, nil)
	g.Apply(m, Event{Kind: "area_name", Area: "Clearfell"}, at, true, nil)
	for i := range 10 {
		g.Apply(m, Event{Kind: "death", Character: "Hero"}, at+int64(i*60), true, nil) // one streak of 10
	}
	for i, run := range []Event{
		{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: 70, Value: 140},
		{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: 66, Value: 1600, Deaths: 1, Lost: true},
	} {
		g.Apply(m, run, at+5000+int64(i), true, nil)
	}
	g.Apply(m, Event{Kind: "crash", Reason: "desync"}, at+6000, true, nil)
	tt := m.P.Titles
	for _, id := range []string{"deaths_10", "death_streak_10", "area_deaths_10", "map_fastest_150", "map_slowest_1500",
		"maps_lost_1", "map_ahead_10", "crashes_1", "crash_desync_1"} {
		if tt[id] == 0 {
			t.Errorf("no %s (have %v)", id, tt)
		}
	}
	if tt["deaths_10"] != at+9*60 || tt["map_fastest_150"] != at+5000 {
		t.Errorf("times: %v", tt)
	}
	if _, ok := tt["map_fastest_90"]; ok {
		t.Error("2:20 is not under 1:30")
	}
	st := g.Stats()
	if p := st.Players[0]; len(p.Titles) != len(PublicTitles(tt)) || p.Titles["maps_lost_1"] == 0 || p.Values["deaths"] != 10 ||
		p.Titles["map_slowest_1500"] != 0 || p.Values["map_slowest"] != 0 { // secret: only for its holder
		t.Errorf("stats: %+v", p)
	}
}

// The pages' numbers come from the history: deaths per part and area, streaks, the clock, the campaign with play
// time per act, map runs per level and day, the map list with best times, milestones, crowns since, today.
func TestPages(t *testing.T) {
	g := newGame(nil)
	m := g.Members[0]
	m.Chars = []*Character{{Name: "Hero"}}
	day := int64(1_767_225_600) // 2026-01-01 00:00 UTC
	g.Apply(m, Event{Kind: "level", Character: "Hero", Level: 2}, day, true, nil)
	g.Apply(m, Event{Kind: "counters", Add: map[string]int64{"play_s": 100, "afk_s": 30}, Max: map[string]int64{"afk_max_s": 20}}, day, true, nil)
	g.Apply(m, Event{Kind: "act", AreaID: "G1_1", Part: "act", N: 1}, day+10, true, nil)
	g.Apply(m, Event{Kind: "area_gen", AreaID: "G1_2"}, day+20, true, nil)
	g.Apply(m, Event{Kind: "area_name", Area: "Clearfell"}, day+20, true, nil)
	for i := range 3 {
		g.Apply(m, Event{Kind: "death", Character: "Hero"}, day+100+int64(i*60), true, nil)
	}
	g.Apply(m, Event{Kind: "counters", Add: map[string]int64{"play_s": 3600}}, day+4000, true, nil)
	g.Apply(m, Event{Kind: "act", AreaID: "G2_1", Part: "act", N: 2}, day+4000, true, nil)
	g.Apply(m, Event{Kind: "counters", Add: map[string]int64{"play_s": 7200}}, day+9000, true, nil)
	g.Apply(m, Event{Kind: "act", AreaID: "G3_1", Part: "act", N: 3}, day+9000, true, nil)
	g.Apply(m, Event{Kind: "level", Character: "Hero", Level: 64}, day+9000, true, nil)
	g.Apply(m, Event{Kind: "act", AreaID: "MapCrypt", Part: "endgame"}, day+9000, true, nil)
	g.Apply(m, Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 70, Value: 200}, day+9100, true, nil)
	g.Apply(m, Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 71, Value: 300, Deaths: 1}, day+86400+100, true, nil)
	g.Apply(m, Event{Kind: "area_gen", AreaID: "MapCrypt"}, day+86400+50, true, nil)
	g.Apply(m, Event{Kind: "death", Character: "Hero", Area: "Crypt", AreaID: "MapCrypt"}, day+86400+120, true, nil)

	st := g.StatsFor(StatsQuery{Now: day + 86400 + 200})
	var p *PagePlayer
	for _, x := range st.Players {
		if x.Account == m.ID {
			p = x.PagePlayer
		}
	}
	if p.Camp.Acts["1"] != 3600 || p.Camp.Acts["2"] != 7200 || !p.Camp.Done || p.Camp.Secs != 10800 {
		t.Errorf("campaign %+v", p.Camp)
	}
	if !reflect.DeepEqual(p.DeathsBy, map[string]int{"a1": 3, "maps": 1}) {
		t.Errorf("deaths per act %v", p.DeathsBy)
	}
	if p.DeathsPart != (Parts{3, 1}) || p.StreakBest["campaign"].N != 3 || p.StreakBest["campaign"].Area != "Clearfell" ||
		p.LastDeath.Area != "Crypt" || p.AfkSecs != 30 || p.AfkMaxSecs != 20 || p.PlaySecs != 10900 || p.MapBestMine["Crypt"] != 200 || p.Fun["rolls"] != 4 {
		t.Errorf("player %+v", p)
	}
	pg := st.Pages
	if !reflect.DeepEqual(pg.AreaDeaths["campaign"][0], AreaCount{"Clearfell", 3, []By{{m.ID, 3}}}) || len(pg.DeathStreaks) != 1 || pg.MapsByLevel["70"] != 1 ||
		len(pg.MapCatalog) != 1 || pg.MapCatalog[0].Runs != 2 || pg.MapCatalog[0].BestSecs != 200 || pg.MapCatalog[0].BestBy != m.ID ||
		len(pg.MapsByDay) != 2 || pg.Today["maps"] != 1 || pg.DeathsByHour[0] != 1 || pg.CrownSince["king"] == 0 || len(pg.Milestones) == 0 {
		t.Errorf("pages %+v", pg)
	}
	// Since: only what happened from then on.
	st = g.StatsFor(StatsQuery{Now: day + 86400 + 200, Since: day + 86400})
	if st.Pages.MapCatalog[0].Runs != 1 || len(st.Pages.AreaDeaths["campaign"]) != 0 {
		t.Errorf("since: %+v", st.Pages)
	}
	// The players' map numbers too, by the same rules as all of them: from the first run on it is the same.
	ms := func(since int64) MapStats {
		return g.StatsFor(StatsQuery{Now: day + 86400 + 200, Since: since}).Players[0].Maps
	}
	if s := ms(day + 86400); s.Total != 1 || s.Deaths != 1 || s.CleanRuns != 0 || s.Slowest != 300 || s.BestTier == 0 {
		t.Errorf("maps since: %+v", s)
	}
	if a, b := ms(0), ms(1); !reflect.DeepEqual(a, b) || a.Total != 2 || a.AheadBest != 6 {
		t.Errorf("all runs: %+v, counted again: %+v", a, b)
	}
	// Midnight in the viewer's zone: 2 hours east, the clock moves along.
	st = g.StatsFor(StatsQuery{Now: day + 86400 + 200, TZ: 120})
	if st.Pages.DeathsByHour[2] != 1 {
		t.Errorf("clock with zone: %v", st.Pages.DeathsByHour)
	}
}

// A crown's "since" is when its current holders took it, not when someone joined a tie beside them. When a holder
// leaves the crew there is none, until the next run notes who has it now.
func TestCrownSince(t *testing.T) {
	g := newGame(nil)
	run := func(m *Member, at int64) {
		g.Apply(m, Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 70, Value: 200}, at, true, nil)
	}
	since := func() int64 { return g.StatsFor(StatsQuery{Now: 50}).Pages.CrownSince["king"] }
	anna, ben := g.Members[0], g.Members[1]
	run(ben, 10)
	run(anna, 15)
	run(anna, 20) // Anna alone
	run(ben, 30)  // a tie
	run(anna, 40)
	if s := since(); s != 15 {
		t.Fatalf("since %d", s)
	}
	anna.Gone = true
	if s := since(); s != 0 {
		t.Fatalf("the holder left: since %d", s)
	}
	run(ben, 45)
	if s := since(); s != 45 {
		t.Fatalf("noted again: since %d", s)
	}
}

// Who never played holds nothing up and stands in no ranking.
func TestNeverPlayed(t *testing.T) {
	g := newGame(nil)
	anna, ben, cleo := g.Members[0], g.Members[1], g.Members[2]
	cleo.Chars = []*Character{{ID: "x", Name: "Test", Char: Char{Level: 1}}}
	if o := g.Obs("Crew", nil, 0, "", nil); len(o.Players) != 3 {
		t.Fatalf("nobody played yet, the stream shows everyone: %+v", o.Players)
	}
	end := Event{Kind: "act", AreaID: "MapCrypt", Part: "endgame"}
	g.Apply(ben, Event{Kind: "counters", Add: map[string]int64{"play_s": 60}}, 5, true, nil)
	g.Apply(anna, Event{Kind: "counters", Add: map[string]int64{"play_s": 60}}, 5, true, nil)
	g.Apply(anna, end, 10, true, nil)
	if slices.Contains(g.Crew.Miles, "endall") {
		t.Fatal("Ben played and is not there yet")
	}
	g.Apply(ben, end, 20, true, nil)
	if !slices.Contains(g.Crew.Miles, "endall") {
		t.Fatal("everyone who played is in the endgame")
	}
	if o := g.Obs("Crew", nil, 0, "", nil); len(o.Players) != 2 {
		t.Fatalf("the stream's rankings: %+v", o.Players)
	}
	for _, p := range g.Stats().Players {
		if p.HasPlayed != (p.Account != "cleo") {
			t.Errorf("%s has played: %v", p.Account, p.HasPlayed)
		}
	}
}

// The campaign's times: only finished places, only with the places before and after known, a total only when timed
// from the beginning.
func TestCampaign(t *testing.T) {
	recs := func(l ...int64) []ActRec { // rank, play time, …
		var out []ActRec
		for i := 0; i < len(l); i += 2 {
			out = append(out, ActRec{Acc: "a", Rank: int(l[i]), Play: l[i+1]}, ActRec{Acc: "b", Rank: 1000, Play: 1})
		}
		return out
	}
	for name, c := range map[string]struct {
		acts []ActRec
		want Camp
	}{
		"nothing noted":         {nil, Camp{Acts: map[string]int64{}}},
		"still in act 3":        {recs(2, 10, 3, 30), Camp{Secs: 100, Acts: map[string]int64{"1": 10, "2": 20}}},
		"done, six acts":        {recs(2, 10, 3, 20, 4, 30, 5, 40, 6, 50, 1000, 60), Camp{Secs: 60, Done: true, Acts: map[string]int64{"1": 10, "2": 10, "3": 10, "4": 10, "5": 10, "6": 10}}},
		"done, interludes":      {recs(2, 10, 3, 20, 4, 30, 101, 40, 102, 50, 1000, 60), Camp{Secs: 60, Done: true, Acts: map[string]int64{"1": 10, "2": 10, "3": 10, "4": 10, "101": 10, "102": 10}}},
		"act 5 missing":         {recs(2, 10, 3, 20, 4, 30, 6, 31, 1000, 60), Camp{Secs: 60, Done: true, Acts: map[string]int64{"1": 10, "2": 10, "3": 10}}},
		"first noted in act 5":  {recs(5, 10, 6, 20, 1000, 30), Camp{Done: true, Acts: map[string]int64{"6": 10}}},
		"first noted in a map":  {recs(1000, 5), Camp{Done: true, Acts: map[string]int64{}}},
		"end without play time": {recs(2, 10, 3, 20, 1000, 0), Camp{Done: true, Acts: map[string]int64{"1": 10, "2": 10}}},
	} {
		if got := campOf(c.acts, "a", 100); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// A low character in somebody else's map is not in the endgame: no place, no card. When it gets there by itself,
// the first map run counts, for the app reports each place only once.
func TestCarried(t *testing.T) {
	g := newGame(nil)
	m := g.Members[0]
	m.Chars = []*Character{{Name: "Hero"}}
	g.Apply(m, Event{Kind: "level", Character: "Hero", Level: 20}, 10, true, nil)
	g.Apply(m, Event{Kind: "act", AreaID: "G2_1", Part: "act", N: 2}, 20, true, nil)
	run := Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 76, Value: 200}
	if it := g.Apply(m, Event{Kind: "act", AreaID: "MapCrypt", Part: "endgame"}, 30, true, nil); it != nil || m.P.ActBest != 2 {
		t.Fatalf("carried: %+v, place %d", it, m.P.ActBest)
	}
	if g.Apply(m, run, 40, true, nil); m.P.ActBest != 2 || m.P.Maps.Total != 1 {
		t.Fatalf("a run while carried: place %d, %d runs", m.P.ActBest, m.P.Maps.Total)
	}
	g.Apply(m, Event{Kind: "counters", Add: map[string]int64{"play_s": 5000}}, 50, true, nil)
	g.Apply(m, Event{Kind: "level", Character: "Hero", Level: 65}, 60, true, nil)
	g.Apply(m, run, 70, true, nil)
	if c := campOf(g.Crew.History.Acts, m.ID, 9999); m.P.ActBest != 1000 || !c.Done || c.Secs != 5000 {
		t.Fatalf("arrived: place %d, %+v", m.P.ActBest, c)
	}
	// Somebody whose campaign nobody saw is in the endgame, without a time.
	b := g.Members[1]
	g.Apply(b, run, 80, true, nil)
	if c := campOf(g.Crew.History.Acts, b.ID, 9999); b.P.ActBest != 1000 || c.Done || c.Secs != 0 {
		t.Fatalf("already there: place %d, %+v", b.P.ActBest, c)
	}
}

// The stats list only the longest death streaks, but count all of them, per part and in the time span.
func TestStreakTotals(t *testing.T) {
	g := newGame(nil)
	h := &g.Crew.History
	for i := range 25 { // 25 streaks of 3 in the campaign, 1000 s apart, then one of 4 in the endgame
		for j := range 3 {
			h.death(DeathRec{At: int64(1000*(i+1) + j), Acc: "anna", Part: "campaign", Area: "Clearfell"})
		}
	}
	for j := range 4 {
		h.death(DeathRec{At: int64(90000 + j), Acc: "ben", Part: "endgame", Area: "Crypt"})
	}
	h.death(DeathRec{At: 95000, Acc: "ben", Part: "endgame", Area: "Crypt"}) // alone: no streak
	pg := g.StatsFor(StatsQuery{Now: 99000}).Pages
	if want := map[string]StreakTotal{"campaign": {25, 75}, "endgame": {1, 4}}; len(pg.DeathStreaks) != 21 || !reflect.DeepEqual(pg.StreakTotals, want) {
		t.Errorf("%d listed, all %+v", len(pg.DeathStreaks), pg.StreakTotals)
	}
	pg = g.StatsFor(StatsQuery{Now: 99000, Since: 24000}).Pages
	if want := map[string]StreakTotal{"campaign": {2, 6}, "endgame": {1, 4}}; !reflect.DeepEqual(pg.StreakTotals, want) {
		t.Errorf("since: %+v", pg.StreakTotals)
	}
}

// Two streaks of the same length that began in the same second stand in the same order for everybody, at every look.
func TestStreakOrder(t *testing.T) {
	g := newGame(nil)
	for i := range 9 {
		g.Crew.History.death(DeathRec{At: int64(1000 + i/3), Acc: []string{"cleo", "anna", "ben"}[i%3], Part: "campaign", Area: "Clearfell"})
	}
	for range 50 {
		if s := g.StatsFor(StatsQuery{Now: 99000}).Pages.DeathStreaks; len(s) != 3 || s[0].Account != "anna" || s[1].Account != "ben" || s[2].Account != "cleo" {
			t.Fatalf("%+v", s)
		}
	}
}

// A stream link for one player: only they and their entries, also far back among the others', and also before they
// ever played.
func TestObsOnlyMe(t *testing.T) {
	g := newGame(nil)
	feed := []FeedItem{{At: 1, Account: "anna", Kind: "death", Area: "Crypt"}}
	for i := range ObsFeedMax + 5 {
		feed = append(feed, FeedItem{At: int64(2 + i), Account: "ben", Kind: "death", Area: "Forge"})
	}
	g.Apply(g.Members[1], Event{Kind: "death", Character: "Ben"}, 5, true, nil)
	o := g.Obs("Crew", feed, 9, "anna", nil)
	if !o.OnlyMe || len(o.Players) != 1 || o.Players[0].Name != "anna" || len(o.Feed) != 1 || o.Feed[0].Area != "Crypt" {
		t.Fatalf("only Anna: %+v", o)
	}
	if o := g.Obs("Crew", feed, 9, "", nil); o.OnlyMe || len(o.Feed) != ObsFeedMax || len(feed) != ObsFeedMax+6 || feed[0].Account != "anna" {
		t.Fatalf("the crew, after Anna's view: %+v", o)
	}
}

// The time in the endgame is the maps and what lies between them. The app reports that second part once in all and
// once by place (hideout, town, camp): it counts once.
func TestEndgameTime(t *testing.T) {
	g := newGame(nil)
	m := g.Members[0]
	g.Apply(m, Event{Kind: "counters", Add: map[string]int64{"endgame_other_s": 900, "endgame_hideout_s": 600, "endgame_town_s": 300}}, 10, true, nil)
	g.Apply(m, Event{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: 65, Value: 200}, 20, true, nil)
	g.Apply(m, Event{Kind: "map", Area: "Forge", AreaID: "MapForge", AreaLevel: 65, Value: 100}, 400, true, nil)
	for _, p := range g.StatsFor(StatsQuery{Now: 500, Since: 300}).Players {
		want := int64(0)
		if p.Account == m.ID {
			want = 1200
		}
		if p.PagePlayer.EndgameSecs != want {
			t.Errorf("%s: %d s in the endgame, want %d", p.Account, p.PagePlayer.EndgameSecs, want)
		}
	}
}

// The curious numbers for the OBS page: per kind who leads, only among the players shown, always the same in a tie,
// and nothing for a kind nobody has.
func TestObsOdd(t *testing.T) {
	g := newGame(nil)
	anna, ben := g.Members[0], g.Members[1]
	anna.Chars, ben.Chars = []*Character{{Name: "anna"}}, []*Character{{Name: "ben"}}
	count := func(m *Member, add, mx map[string]int64) {
		g.Apply(m, Event{Kind: "counters", Add: add, Max: mx}, 10, true, nil)
	}
	count(anna, map[string]int64{"play_s": 60, "alttab": 7, "loading_ms": 999, "locked": 2}, map[string]int64{"afk_max_s": 700})
	count(ben, map[string]int64{"play_s": 60, "alttab": 7, "loading_ms": 61_500, "craftfail": 4, "endgame_hideout_s": 90}, map[string]int64{"afk_max_s": 800})
	die := func(m *Member, area string, times int) {
		for i := range times {
			g.Apply(m, Event{Kind: "area_name", Area: area}, int64(1000*i), true, nil)
			g.Apply(m, Event{Kind: "death", Character: m.Name}, int64(1000*i), true, nil)
		}
	}
	die(anna, "Forge", 2)
	die(ben, "Crypt", 1)
	die(ben, "Forge", 1)
	die(ben, "Abyss", 3) // three each: the first in the alphabet
	for range 20 {       // maps have no order of their own
		want := []ObsOdd{{Kind: "alttab", Value: 7, Name: "anna"}, {Kind: "afk", Value: 800, Name: "ben"}, {Kind: "craft", Value: 4, Name: "ben"},
			{Kind: "load", Value: 61, Name: "ben"}, {Kind: "streak", Value: 1, Name: "anna"}, {Kind: "home", Value: 90, Name: "ben"},
			{Kind: "door", Value: 2, Name: "anna"}, {Kind: "area", Value: 3, Area: "Abyss"}}
		if o := g.Obs("Crew", nil, 9, "", nil); !reflect.DeepEqual(o.Odd, want) {
			t.Fatalf("got  %+v\nwant %+v", o.Odd, want)
		}
	}
	want := []ObsOdd{{Kind: "alttab", Value: 7, Name: "anna"}, {Kind: "afk", Value: 700, Name: "anna"}, {Kind: "streak", Value: 1, Name: "anna"},
		{Kind: "door", Value: 2, Name: "anna"}, {Kind: "area", Value: 2, Area: "Forge"}}
	if o := g.Obs("Crew", nil, 9, "anna", nil); !reflect.DeepEqual(o.Odd, want) {
		t.Fatalf("only Anna: %+v", o.Odd)
	}
	anna.Gone = true // she left the crew: nothing of hers is shown any more
	for _, x := range g.Obs("Crew", nil, 9, "", nil).Odd {
		if x.Name == "anna" || x.Kind == "door" {
			t.Fatalf("still there: %+v", x)
		}
	}
	if o := newGame(nil).Obs("Crew", nil, 9, "", nil); o.Odd != nil {
		t.Fatalf("a new crew has %+v", o.Odd)
	}
}

// Where the players are in the campaign, for the OBS page: the furthest place and the last one.
func TestObsPlace(t *testing.T) {
	g := newGame(nil)
	anna, ben, cleo := g.Members[0], g.Members[1], g.Members[2]
	enter := func(m *Member, area string) { g.Apply(m, Event{Kind: "area_gen", AreaID: area}, 10, true, nil) }
	is := func(what string, m *Member, best, now int) {
		t.Helper()
		for _, p := range g.Obs("Crew", nil, 9, "", nil).Players {
			if p.Name == m.Name && (p.Rank != best || p.RankNow != now) {
				t.Errorf("%s: %d, now %d; want %d, now %d", what, p.Rank, p.RankNow, best, now)
			}
		}
	}
	is("nothing known", anna, 0, 0)
	enter(anna, "G1_2")
	is("the first act, no event says it", anna, 1, 1)
	enter(anna, "G3_town")
	g.Apply(anna, Event{Kind: "act", AreaID: "G3_town", Part: "act", N: 3}, 10, true, nil)
	enter(anna, "HideoutFelled")
	is("in the hideout", anna, 3, 3)
	enter(anna, "P2_4")
	is("interlude", anna, 102, 102)
	anna.P.ActBest = 1000
	enter(anna, "MapCrypt")
	enter(anna, "HideoutFelled")
	is("endgame", anna, 1000, 1000)
	enter(anna, "G1_1")
	is("another character begins", anna, 1000, 1)

	ben.Chars = []*Character{{Name: "Ben", Char: Char{Level: 20}}}
	enter(ben, "G2_1")
	enter(ben, "MapCrypt")
	is("a low character in somebody else's map", ben, 2, 2)

	cleo.P.LastAreaID, cleo.P.ActBest = "G2_5", 4 // kept from before the last place was noted
	is("an old state", cleo, 4, 2)
	enter(cleo, "HideoutFelled")
	is("an old state, on in the hideout", cleo, 4, 2)
}

// Overtaking in the campaign as in version 1: who is in the same act leads if they got there first, and is passed by
// whoever is in the next one before them. Going on act by act must be enough.
func TestOvertake(t *testing.T) {
	g := newGame(nil)
	anna, ben, cleo := g.Members[0], g.Members[1], g.Members[2]
	now := int64(1000)
	enter := func(m *Member, act string, n int) (passed string, first bool) {
		now += 60
		g.Apply(m, Event{Kind: "area_gen", AreaID: act}, now, true, nil)
		it := g.Apply(m, Event{Kind: "act", AreaID: act, Part: "act", N: n}, now, true, nil)
		if it == nil {
			t.Fatalf("%s in %s: nothing", m.Name, act)
		}
		for _, c := range it.Cards {
			if c.Msg == "overtook" {
				passed = c.Area
			}
		}
		return passed, it.Cards[0].First
	}
	is := func(what string, m *Member, act string, n int, passed string, first bool) {
		t.Helper()
		if p, f := enter(m, act, n); p != passed || f != first {
			t.Errorf("%s: passed %q, first %v; want %q, %v", what, p, f, passed, first)
		}
	}
	for _, m := range []*Member{anna, ben} { // the app tells the first act only as an area
		g.Apply(m, Event{Kind: "area_gen", AreaID: "G1_1"}, now, true, nil)
	}
	anna.Chars, ben.Chars = []*Character{{Name: "A", Char: Char{Level: 12}}}, []*Character{{Name: "B", Char: Char{Level: 14}}}
	is("from act 1, Ben had the higher level", anna, "G2_1", 2, "ben", true)
	is("Ben follows, Anna is there", ben, "G2_1", 2, "", false)
	is("Ben goes on first", ben, "G3_1", 3, "anna", true)
	is("Anna follows", anna, "G3_1", 3, "", false)
	is("Ben led and still does", ben, "G4_1", 4, "", true)
	is("Anna follows to act 4", anna, "G4_1", 4, "", false)
	is("Anna passes Ben again", anna, "G5_15", 5, "ben", true)

	// Cleo gets the app in act 5: nobody knows when she came there, so the others lead and she passes them.
	g.Apply(cleo, Event{Kind: "area_gen", AreaID: "G5_1"}, now, true, nil)
	is("Ben is not the first to follow", ben, "G5_1", 5, "", false)
	is("Cleo goes on before both", cleo, "G6_1", 6, "anna, ben", true)
}

// Who equals the best time of somebody else is told whose it is; one's own time comes without a name.
func TestBestTimeEqualled(t *testing.T) {
	g := newGame(nil)
	anna, ben := g.Members[0], g.Members[1]
	now := int64(1000)
	run := func(m *Member, secs int64) triggers.Card {
		now += 600
		it := g.Apply(m, Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", Seed: fmt.Sprint(now), AreaLevel: 65, Value: secs}, now, true, nil)
		if it != nil {
			for _, c := range it.Cards {
				if c.Kind == "record" && (c.Msg == "best" || c.Msg == "best_tie") {
					return c
				}
			}
		}
		return triggers.Card{}
	}
	run(anna, 100)
	if c := run(anna, 100); c.Msg != "best_tie" || c.With != "" {
		t.Errorf("her own time: %+v", c)
	}
	if c := run(ben, 100); c.Msg != "best_tie" || c.With != "anna" {
		t.Errorf("Anna's time: %+v", c)
	}
	if c := run(ben, 90); c.Msg != "best" || c.With != "" {
		t.Errorf("a new best time: %+v", c)
	}
	g.Members = slices.DeleteFunc(g.Members, func(m *Member) bool { return m == ben })
	if c := run(anna, 90); c.Msg != "best_tie" || c.With != "" {
		t.Errorf("the time of somebody who is gone: %+v", c)
	}
}

// Back into the same map is the same run, as in version 1: the parts' times and deaths add up, it is lost only if the
// last part was, and the numbers are as if the run had been told as a whole. No card comes a second time.
func TestRunInParts(t *testing.T) {
	type part struct {
		secs, deaths int
		lost         bool
	}
	at := int64(1_700_000_000)
	play := func(parts [][]part) (*Game, *Member) {
		m := &Member{ID: "anna", Name: "Anna", P: &Player{ActBest: 1000}, Chars: []*Character{{Name: "Hero", Char: Char{Level: 80}}}}
		ben := &Member{ID: "ben", Name: "Ben", P: &Player{ActBest: 1000}, Chars: []*Character{{Name: "BenHero", Char: Char{Level: 80}}}}
		g := &Game{Crew: &Crew{}, Members: []*Member{m, ben}, Rand: rand.New(rand.NewPCG(1, 2)).Float64}
		run := func(who *Member, seed string, p part, cont bool) *FeedItem {
			e := Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 75, Value: int64(p.secs), Seed: seed, Continued: cont}
			if hero := who.Chars[0].Name; p.deaths > 0 {
				e.Died = map[string]int{hero: p.deaths, "Friend": 3}
				if p.lost {
					e.LostBy = []string{hero}
				}
			}
			return g.Apply(who, e, at, true, nil)
		}
		run(m, "first", part{secs: 300}, false)
		for i, ps := range parts {
			seed := fmt.Sprint(i)
			for j, p := range ps {
				if it := run(m, seed, p, j > 0 && i%2 == 0); (it == nil) != (j > 0) { // also without the app's word for it
					t.Fatalf("run %d part %d: feed %+v", i, j, it)
				}
				if j == 0 {
					run(ben, "b"+seed, part{secs: 250 - i}, false) // meanwhile
				}
			}
		}
		return g, m
	}
	inParts, a := play([][]part{
		{{30, 0, false}, {400, 0, false}},                 // clean: not a run of 30 seconds
		{{100, 1, true}, {200, 0, false}, {10, 0, false}}, // died, left and came back: not lost
		{{70, 0, false}, {80, 2, false}, {100, 1, true}},  // clean only at first, and lost in the end
		{{90, 0, false}, {600, 0, false}},                 // the best time only until the player went back in
		{{240, 0, false}},
	})
	whole, b := play([][]part{{{430, 0, false}}, {{310, 1, false}}, {{250, 3, true}}, {{690, 0, false}}, {{240, 0, false}}})
	a.P.LastRun, b.P.LastRun = nil, nil
	if !reflect.DeepEqual(a.P.Maps, b.P.Maps) {
		t.Errorf("in parts %+v\nas a whole %+v", a.P.Maps, b.P.Maps)
	}
	if ms := a.P.Maps; ms.Total != 6 || ms.Deaths != 4 || ms.Lost != 1 || ms.CleanRuns != 4 || ms.Clean != 2 || ms.Fastest != 240 || ms.Slowest != 690 {
		t.Errorf("numbers: %+v", ms)
	}
	if !reflect.DeepEqual(inParts.Crew.History.Runs, whole.Crew.History.Runs) {
		t.Errorf("history: %+v\n%+v", inParts.Crew.History.Runs, whole.Crew.History.Runs)
	}
	if !reflect.DeepEqual(inParts.Crew.MapBest, whole.Crew.MapBest) || !reflect.DeepEqual(inParts.Crew.MapBestBy, whole.Crew.MapBestBy) {
		t.Errorf("best times: %v %v, want %v %v", inParts.Crew.MapBest, inParts.Crew.MapBestBy, whole.Crew.MapBest, whole.Crew.MapBestBy)
	}
}

// On a player's run count the deaths of all their own characters and nobody else's: a friend's death ends no clean
// streak, loses no map and makes none deadly. A character that is only suggested is not the player's yet.
func TestWhoseDeathsOnARun(t *testing.T) {
	at := int64(1_700_000_000)
	for _, x := range []struct {
		what                string
		died                map[string]int
		lostBy              []string
		clean, deaths, lost int
		deadly              bool
	}{
		{"a friend dies often and last", map[string]int{"BenHero": 6}, []string{"BenHero"}, 2, 0, 0, false},
		{"the player and a friend, the friend last", map[string]int{"Hero": 1, "BenHero": 4}, []string{"BenHero"}, 0, 1, 0, false},
		{"both characters of the player", map[string]int{"hero": 2, "Alt": 3}, []string{"ALT"}, 0, 5, 1, true},
		{"only suggested so far", map[string]int{"NewHero": 5}, []string{"NewHero"}, 2, 0, 0, false},
	} {
		m := &Member{ID: "anna", Name: "Anna", P: &Player{ActBest: 1000}, Chars: []*Character{{Name: "Hero"}, {Name: "Alt"}}}
		g := &Game{Crew: &Crew{}, Members: []*Member{m}, Rand: rand.New(rand.NewPCG(1, 2)).Float64}
		g.Apply(m, Event{Kind: "level", Character: "NewHero", Level: 2}, at, true, nil)
		run := Event{Kind: "map", AreaID: "MapCrypt", Area: "Crypt", AreaLevel: 70, Value: 200}
		g.Apply(m, run, at, true, nil)
		run.Died, run.LostBy = x.died, x.lostBy
		it := g.Apply(m, run, at+300, true, nil)
		deadly := slices.ContainsFunc(it.Cards, func(c triggers.Card) bool { return c.Msg == "deadly" })
		if ms := m.P.Maps; ms.Total != 2 || ms.Clean != x.clean || ms.Deaths != x.deaths || ms.Lost != x.lost || deadly != x.deadly {
			t.Errorf("%s: %+v, deadly %v", x.what, ms, deadly)
		}
	}
}

// The media list has one order, however its files come in: newest first, those of one second by name.
func TestSortMedia(t *testing.T) {
	want := []MediaEntry{{ID: "4", Name: "z", Created: 9}, {ID: "3", Name: "a", Created: 5}, {ID: "1", Name: "b", Created: 5}, {ID: "2", Name: "b", Created: 5}}
	for range 20 {
		got := slices.Clone(want)
		rand.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
		if SortMedia(got); !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v", got)
		}
	}
}
