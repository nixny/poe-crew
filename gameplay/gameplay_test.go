package gameplay

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC)

func at(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

func TestPart(t *testing.T) {
	for id, want := range map[string][2]int{"G1_1": {1, 1}, "G3_town": {3, 3}, "P2_4": {2, 102}, "C_G1_5": {1, 201}, "MapCrypt": {0, 1000}, "MapHideoutX": {0, 0}, "HideoutFelled": {0, 0}} {
		_, n, rank := Part(id)
		if n != want[0] || rank != want[1] {
			t.Errorf("%s: %d %d, want %v", id, n, rank, want)
		}
	}
}

// Acts: only a new best counts, the first known place is no news; maps: runs, deaths, lost, continued; crashes.
func TestTracker(t *testing.T) {
	var tr Tracker
	var got []Found
	feed := func(e Event) { got = append(got, tr.Feed(e)...) }
	feed(Event{Kind: "session_start", At: at(0)})
	feed(Event{Kind: "area_gen", AreaID: "G1_1", At: at(1)})
	feed(Event{Kind: "area_gen", AreaID: "G2_1", At: at(100)})
	feed(Event{Kind: "area_gen", AreaID: "G1_town", At: at(150)}) // back: no news
	if len(got) != 1 || got[0].Kind != "act" || got[0].N != 2 || got[0].Part != "act" {
		t.Fatalf("acts: %+v", got)
	}
	got = nil
	// A clean map, then one with a death long before leaving, then a lost one.
	feed(Event{Kind: "area_gen", AreaID: "MapCrypt", AreaLevel: 70, Seed: "1", At: at(200)})
	feed(Event{Kind: "area_name", Area: "(null)", At: at(200)}) // while it loads: no place
	feed(Event{Kind: "area_name", Area: "Crypt", At: at(201)})
	feed(Event{Kind: "area_name", Area: "Atlas", At: at(202)}) // the world map was opened
	feed(Event{Kind: "area_gen", AreaID: "HideoutFelled", At: at(400)})
	feed(Event{Kind: "area_gen", AreaID: "MapBog", AreaLevel: 72, Seed: "2", At: at(500)})
	feed(Event{Kind: "death", Character: "Hero", At: at(510)})
	feed(Event{Kind: "death", Character: "Friend", At: at(690)}) // plays along; the crew's state knows whose is whose
	feed(Event{Kind: "area_gen", AreaID: "HideoutFelled", At: at(700)})
	feed(Event{Kind: "area_gen", AreaID: "MapBog", AreaLevel: 72, Seed: "2", At: at(720)}) // back into the same map
	feed(Event{Kind: "death", Character: "Hero", At: at(730)})
	feed(Event{Kind: "death", Character: "Hero", At: at(800)})
	feed(Event{Kind: "area_gen", AreaID: "HideoutFelled", At: at(850)})
	if len(got) != 4 {
		t.Fatalf("expected endgame act + 3 runs: %+v", got)
	}
	if got[0].Kind != "act" || got[0].Part != "endgame" {
		t.Fatalf("endgame: %+v", got[0])
	}
	if r := got[1]; r.Kind != "map" || r.Area != "Crypt" || r.Seconds != 200 || r.Died != nil || r.LostBy != nil || r.AreaLevel != 70 {
		t.Fatalf("clean run: %+v", r)
	}
	if r := got[2]; !maps.Equal(r.Died, map[string]int{"Hero": 1, "Friend": 1}) || !slices.Equal(r.LostBy, []string{"Friend"}) || r.Continued {
		t.Fatalf("run with an early death: %+v", r)
	}
	if r := got[3]; !maps.Equal(r.Died, map[string]int{"Hero": 2}) || !slices.Equal(r.LostBy, []string{"Hero"}) || !r.Continued || r.Seconds != 130 {
		t.Fatalf("lost and continued: %+v", r)
	}
	got = nil
	// A gap over 5 minutes ends a run at its last line; a session that never closed is a crash at the next start.
	feed(Event{Kind: "area_gen", AreaID: "MapCrypt", Seed: "9", At: at(1000)})
	feed(Event{Kind: "crit", Text: "[CRIT Client 1] Vulkan device lost", At: at(1100)})
	feed(Event{Kind: "session_start", At: at(5000)})
	if len(got) != 2 || got[0].Kind != "map" || got[0].Seconds != 100 || got[1].Kind != "crash" || got[1].Reason != "graphics" {
		t.Fatalf("gap and crash: %+v", got)
	}
	got = nil
	feed(Event{Kind: "area_gen", AreaID: "G1_1", At: at(5010)})
	feed(Event{Kind: "session_end", At: at(5100)})
	if got = append(got, tr.Exit(at(5200))...); len(got) != 0 {
		t.Fatalf("a clean end was taken for a crash: %+v", got)
	}
	feed(Event{Kind: "session_start", At: at(6000)})
	feed(Event{Kind: "area_gen", AreaID: "G1_1", At: at(6010)})
	if got = tr.Exit(at(6100)); len(got) != 1 || got[0].Kind != "crash" || got[0].Reason != "" {
		t.Fatalf("game gone without a clean end: %+v", got)
	}
}

func TestCrashReasonAndTier(t *testing.T) {
	for line, want := range map[string]string{"[CRIT Client] Desync": "desync", "Deadlock detected": "hang", "[EXCEPTION] out of memory": "memory", "[CRIT x] whatever": "error", "normal line": ""} {
		if got := CrashReason(line); got != want {
			t.Errorf("%q: %q", line, got)
		}
	}
	if Tier(65) != 1 || Tier(79) != 15 || Tier(82) != 16 {
		t.Fatal("tiers")
	}
}

// Time away from the keyboard during a map is not map time (version 1); outside a map nothing is noted, and a pause
// past the run's end (the log fell silent, the run ended at its last line) is not taken off.
func TestMapLessAFK(t *testing.T) {
	t0 := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	var tr Tracker
	tr.AFK(at(-600), at(-100)) // in town: nothing
	tr.Feed(Event{Kind: "area_gen", AreaID: "MapCrypt", AreaLevel: 70, Seed: "1", At: at(0)})
	tr.Feed(Event{Kind: "death", At: at(100)})
	tr.AFK(at(120), at(225)) // the whole pause when going away
	tr.AFK(at(225), at(240)) // then step by step
	tr.Feed(Event{Kind: "area_name", Area: "x", At: at(300)})
	out := tr.Feed(Event{Kind: "area_gen", AreaID: "G3_town", At: at(400)})
	// The map run, then the campaign place the player came back to (reported by its own best, see the Tracker).
	if len(out) != 2 || out[0].Kind != "map" || out[0].Seconds != 400-120 || out[1].Kind != "act" {
		t.Fatalf("run %+v", out)
	}
	// A long pause: the log falls silent at 550, the run ends there; the pause after it is not taken off.
	tr.Feed(Event{Kind: "area_gen", AreaID: "MapBog", Seed: "2", At: at(500)})
	tr.Feed(Event{Kind: "death", At: at(550)})
	tr.AFK(at(530), at(1500))
	out = tr.Feed(Event{Kind: "area_gen", AreaID: "G3_town", At: at(1600)})
	if len(out) != 1 || out[0].Seconds != 30 {
		t.Fatalf("pause past the end: %+v", out)
	}
}

// The endgame's time between maps counts by place (version 1's otherBy); before the first map nothing counts,
// and a gap of the log (game closed) ends the stay at the last line.
func TestOutside(t *testing.T) {
	at := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	tr := &Tracker{}
	gen := func(min int, id string) {
		tr.Feed(Event{Kind: "area_gen", AreaID: id, At: at.Add(time.Duration(min) * time.Minute)})
	}
	gen(0, "G1_town")                                           // campaign: not counted
	gen(2, "MapAlpha")                                          // first map: the endgame begins
	gen(5, "HideoutFelled")                                     // 3 minutes in a map, then hideout
	gen(7, "MapBeta")                                           // 2 minutes in the hideout
	gen(9, "G_Endgame_Town")                                    // a town
	tr.Feed(Event{Kind: "death", At: at.Add(10 * time.Minute)}) // last line before the game closed
	gen(60, "MapGamma")                                         // the gap: the town ends at the last line (1 minute)
	if o := tr.Outside(); o["hideout"] != 120 || o["town"] != 60 || len(o) != 2 {
		t.Fatalf("outside: %v", o)
	}
	if o := tr.Outside(); o != nil {
		t.Fatalf("not taken: %v", o)
	}
}

// Taken along into a map before the campaign is done: the acts after it are still reported, and the endgame once
// more when the player comes back to it (the crew's state decides what counts).
func TestActsAfterAnEarlyMap(t *testing.T) {
	at := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	tr := &Tracker{}
	var got []string
	gen := func(id string) {
		at = at.Add(time.Minute)
		for _, f := range tr.Feed(Event{Kind: "area_gen", AreaID: id, At: at}) {
			if f.Kind == "act" {
				got = append(got, f.Part+strconv.Itoa(f.N))
			}
		}
	}
	for _, id := range []string{"G1_1", "G2_1", "MapAlpha", "G2_3", "G3_1", "G1_4", "G4_1", "MapBeta", "MapGamma", "G4_2"} {
		gen(id)
	}
	// G1_1 is the first known place (no news), G2_3 and G1_4 are not further, MapGamma comes without a new act.
	want := "act2 endgame0 act3 act4 endgame0"
	if s := strings.Join(got, " "); s != want {
		t.Fatalf("reported %q, want %q", s, want)
	}
	if tr.ActBest != EndgameRank || tr.CampBest != 4 {
		t.Fatalf("best %d, campaign %d", tr.ActBest, tr.CampBest)
	}
}

// Who died in a run, by name: the log has everybody's deaths, and the crew's state knows whose characters they are.
func TestWhoDiedInARun(t *testing.T) {
	type death struct {
		who string
		at  int
	}
	for _, x := range []struct {
		what   string
		deaths []death
		died   map[string]int
		lostBy []string
	}{
		{"nobody", nil, nil, nil},
		{"a friend, the player leaves 40 s later", []death{{"Friend", 60}}, map[string]int{"Friend": 1}, []string{"Friend"}},
		{"the player early, a friend late", []death{{"Hero", 1}, {"Friend", 60}}, map[string]int{"Hero": 1, "Friend": 1}, []string{"Friend"}},
		{"two characters of one player", []death{{"Hero", 2}, {"Alt", 50}, {"Alt", 60}}, map[string]int{"Hero": 1, "Alt": 2}, []string{"Alt"}},
	} {
		tr := Tracker{ActBest: EndgameRank}
		tr.Feed(Event{Kind: "area_gen", AreaID: "MapCrypt", AreaLevel: 70, Seed: "1", At: at(0)})
		for _, d := range x.deaths {
			tr.Feed(Event{Kind: "death", Character: d.who, At: at(d.at)})
		}
		got := tr.Feed(Event{Kind: "area_gen", AreaID: "HideoutFelled", At: at(100)})
		if len(got) != 1 || !maps.Equal(got[0].Died, x.died) || !slices.Equal(got[0].LostBy, x.lostBy) {
			t.Errorf("%s: %+v", x.what, got)
		}
	}
}

// A quiet map: nobody dies or levels up for longer than MapGap, but the game goes on writing lines. It is one run of
// its whole length. Only when the log itself is silent was the game closed.
func TestQuietMap(t *testing.T) {
	run := func(lines ...int) (secs []int) {
		tr := Tracker{ActBest: EndgameRank}
		fs := tr.Feed(Event{Kind: "area_gen", AreaID: "MapCrypt", Seed: "5", At: at(0)})
		for _, s := range lines {
			fs = append(fs, tr.Feed(Event{Kind: "line", At: at(s)})...)
		}
		for _, f := range append(fs, tr.Feed(Event{Kind: "area_gen", AreaID: "HideoutX", At: at(900)})...) {
			secs = append(secs, f.Seconds)
		}
		return secs
	}
	if got := run(100, 350, 600, 890); !slices.Equal(got, []int{900}) {
		t.Errorf("a quiet map of 15 minutes: %v", got)
	}
	if got := run(100, 200, 890); !slices.Equal(got, []int{200}) {
		t.Errorf("the game was closed after 200 s: %v", got)
	}
}

// A run's boss is who talked most in it, at least twice; who died around its last words has not beaten it.
func TestMapBoss(t *testing.T) {
	type said struct {
		at  int
		who string
	}
	for _, c := range []struct {
		name  string
		said  []said
		died  []said
		boss  string
		loser []string
	}{
		{name: "nobody talks"},
		{name: "once is no boss", said: []said{{50, "The Bodach"}}},
		{name: "most lines", said: []said{{10, "Doryani, Lost"}, {20, "Doryani, Lost"}, {30, "The Bodach"}, {40, "The Bodach"}, {50, "The Bodach"}}, boss: "The Bodach"},
		{name: "as many: the last one", said: []said{{10, "The Bodach"}, {20, "The Bodach"}, {30, "Lord of the Pit"}, {40, "Lord of the Pit"}}, boss: "Lord of the Pit"},
		{name: "never a boss", said: []said{{10, "The King in the Mists"}, {20, "The King in the Mists"}}},
		{name: "deaths around its last words", said: []said{{10, "The Bodach"}, {100, "The Bodach"}},
			died: []said{{94, "Before"}, {95, "Hero"}, {120, "Hero"}, {130, "Friend"}, {131, "After"}}, boss: "The Bodach", loser: []string{"Hero", "Friend"}},
	} {
		tr := Tracker{ActBest: EndgameRank}
		tr.Feed(Event{Kind: "speak", Character: "The Bodach", At: at(-20)}) // before the map
		tr.Feed(Event{Kind: "area_gen", AreaID: "MapCrypt", Seed: "5", At: at(0)})
		for s := range 200 {
			for _, x := range c.said {
				if x.at == s {
					tr.Feed(Event{Kind: "speak", Character: x.who, At: at(s)})
				}
			}
			for _, x := range c.died {
				if x.at == s {
					tr.Feed(Event{Kind: "death", Character: x.who, At: at(s)})
				}
			}
		}
		got := tr.Feed(Event{Kind: "area_gen", AreaID: "MapBog", Seed: "6", At: at(200)})
		if len(got) != 1 || got[0].Boss != c.boss || !slices.Equal(got[0].BossDied, c.loser) {
			t.Errorf("%s: %+v", c.name, got)
		}
		if got = tr.Feed(Event{Kind: "area_gen", AreaID: "HideoutX", At: at(300)}); len(got) != 1 || got[0].Boss != "" || got[0].BossDied != nil {
			t.Errorf("%s, the map after it: %+v", c.name, got)
		}
	}
}

// What the game writes where an area's name belongs is not always one (version 1).
func TestPlace(t *testing.T) {
	for name, want := range map[string]bool{"Crypt": true, "The Riverbank": true, "Atlas of Bones": true, "Act 3 Camp": true,
		"(null)": false, "(unknown)": false, "Act 3": false, "Act 10": false, "Atlas": false, "": false, " ": false} {
		if Place(name) != want {
			t.Errorf("%q is a place: %v", name, !want)
		}
	}
}
