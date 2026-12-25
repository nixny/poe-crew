package crewstate

import (
	"reflect"
	"testing"

	"poecrew/triggers"
)

// party is a crew of three playing; do applies an event at a time and tells nothing back.
type party struct {
	t *testing.T
	g *Game
}

func newParty(t *testing.T, ids ...string) *party {
	g := &Game{Crew: &Crew{}, Rand: func() float64 { return 0.99 }}
	for _, id := range ids {
		g.Members = append(g.Members, &Member{ID: id, Name: id, P: &Player{}})
	}
	return &party{t, g}
}

func (p *party) do(id string, at int64, e Event) {
	p.g.Apply(p.member(id, e.Character), e, at, true, nil)
}

// member is the player, who lists char (if any) as a character.
func (p *party) member(id, char string) *Member {
	m := p.g.Member(id)
	if char != "" && m.Char(char) == nil {
		m.Chars = append(m.Chars, &Character{Name: char})
	}
	return m
}
func (p *party) goes(id string, at int64, area, seed string) {
	p.do(id, at, Event{Kind: "area_gen", AreaID: area, Seed: seed})
}

// next: the player comes into the next act; the app tells the area first (with a server) or after it (without one).
func (p *party) next(id string, at int64, area string, n int, before bool) {
	act := Event{Kind: "act", AreaID: area, Part: "act", N: n}
	if n == 0 {
		act.Part = "interlude"
	}
	if before {
		p.goes(id, at, area, id+area)
		p.do(id, at, act)
	} else {
		p.do(id, at, act)
		p.goes(id, at, area, id+area)
	}
}

func (p *party) want(id string, want map[string]int) {
	p.t.Helper()
	got := p.g.Member(id).TitleValues()
	for k, v := range want {
		if got[k] != v {
			p.t.Errorf("%s: %s is %d, want %d (%+v)", id, k, got[k], v, p.g.Member(id).P.Bosses)
		}
	}
}

// Time together counts in the same instance at the same time, also when an app reports late, and once.
func TestTogether(t *testing.T) {
	p := newParty(t, "a", "b", "c")
	stay := func(id string, from, to int64, area, seed string) {
		p.goes(id, from, area, seed)
		for x := from + 180; x < to; x += 180 { // the counters every three minutes
			p.do(id, x, Event{Kind: "counters", Add: map[string]int64{"play_s": 180}})
		}
		p.do(id, to, Event{Kind: "session_end"})
	}
	stay("a", 1000, 8000, "MapA", "77")
	stay("b", 4000, 9000, "MapA", "77") // 4000 s with a
	stay("c", 4000, 9000, "MapA", "78") // another instance of the same map
	stay("a", 10000, 20000, "HideoutFelled", "1")
	stay("b", 10000, 20000, "HideoutFelled", "1") // everybody's hideout has the seed 1
	a, b, c := p.g.Member("a").P, p.g.Member("b").P, p.g.Member("c").P
	if a.Together["b"] != 4000 || b.Together["a"] != 4000 || len(a.Together) != 1 || c.Together != nil {
		t.Fatalf("a %v, b %v, c %v", a.Together, b.Together, c.Together)
	}
	// c's app was off the whole time and tells now where c was: with both.
	q := &party{t, p.g}
	q.g.Members = append(q.g.Members, &Member{ID: "d", P: &Player{}})
	stay("d", 5000, 7000, "MapA", "77")
	if d := p.g.Member("d").P; d.Together["a"] != 2000 || d.Together["b"] != 2000 || a.Together["d"] != 2000 {
		t.Fatalf("late: %v, a %v", d.Together, a.Together)
	}
	p.want("d", map[string]int{"together_h": 1, "together_one_h": 0})

	// The game crashed and the app went with it: nobody knows more than the last report.
	p.goes("a", 30000, "MapB", "5")
	p.goes("b", 30000, "MapB", "5")
	p.do("a", 30100, Event{Kind: "area_name", Area: "B"})
	p.do("a", 60000, Event{Kind: "session_start"})
	stay("b", 30000, 60000, "MapB", "5")
	if got := a.Together["b"] - 4000; got != 100+stayGap {
		t.Fatalf("after a crash: %d s", got)
	}
	// A day later the stays are gone, the sums stay.
	stay("a", 200000, 200100, "MapC", "9")
	if len(p.g.Crew.Stays) != 1 || a.Together["d"] != 2000 {
		t.Fatalf("%d instances kept", len(p.g.Crew.Stays))
	}
}

// Bosses at the end of an act: who was there and had it already helped, whichever way the news arrives.
func TestActBosses(t *testing.T) {
	for _, before := range []bool{true, false} { // the area told before the act (a server) or after it
		p := newParty(t, "a", "b", "c", "d")
		// b is through act 1 long ago, c and a are not. d plays elsewhere.
		p.goes("b", 100, "G1_15", "1b")
		p.next("b", 1000, "G2_1", 2, before)
		p.goes("d", 100, "G1_1", "1d")

		p.goes("a", 5000, "G1_15", "x")
		p.goes("b", 5100, "G1_15", "x")
		p.goes("c", 5100, "G1_15", "x")
		p.next("a", 5600, "G2_1", 2, before)
		p.next("c", 5650, "G2_1", 2, before)
		p.want("a", map[string]int{"bosses_helped_by": 0, "bosses_helped": 0}) // b is still in there
		p.goes("b", 5700, "G2_2", "y")
		p.want("a", map[string]int{"bosses_helped_by": 1, "bosses_helped": 0})
		p.want("c", map[string]int{"bosses_helped_by": 1, "bosses_helped": 0}) // a and c did it together
		p.want("b", map[string]int{"bosses_helped_by": 0, "bosses_helped": 2})

		// Only passing by long before the boss, or in another instance: no help.
		p.goes("a", 6000, "G2_9", "z")
		p.goes("b", 6000, "G2_9", "z")
		p.goes("b", 6100, "G2_2", "z2")
		p.do("a", 6300, Event{Kind: "counters", Add: map[string]int64{"play_s": 1}})
		p.do("a", 6600, Event{Kind: "counters", Add: map[string]int64{"play_s": 1}})
		p.next("a", 7000, "G3_1", 3, before)
		p.next("b", 7100, "G3_1", 3, before)
		p.want("a", map[string]int{"bosses_helped_by": 1})
		p.want("b", map[string]int{"bosses_helped": 2})
	}
}

// All act bosses without a helper: only if somebody could have helped and everybody has told where they were.
func TestActBossesAlone(t *testing.T) {
	campaign := func(p *party, id string, at int64) int64 {
		for act, area := range []string{"G1_15", "G2_12", "G3_17", "G4_11"} {
			p.goes(id, at, area, id+area)
			p.do(id, at+200, Event{Kind: "counters", Add: map[string]int64{"play_s": 200}})
			next, n := []string{"G2_1", "G3_1", "G4_1", "P1_1"}[act], []int{2, 3, 4, 0}[act]
			p.next(id, at+400, next, n, act%2 == 0)
			at += 1000
		}
		return at
	}
	tick := func(p *party, id string, at int64) {
		p.do(id, at, Event{Kind: "counters", Add: map[string]int64{"play_s": 1}})
	}

	p := newParty(t, "a", "b")
	tick(p, "b", 50)
	end := campaign(p, "a", 100)
	tick(p, "a", end)
	p.want("a", map[string]int{"bosses_alone": 0}) // b has not told yet where he was
	tick(p, "b", end)
	tick(p, "a", end+10)
	p.want("a", map[string]int{"bosses_alone": 1, "bosses_helped_by": 0})
	if p.g.Member("a").P.Titles["bosses_alone"] != end+10 {
		t.Fatalf("title: %v", p.g.Member("a").P.Titles)
	}

	p = newParty(t, "a", "b") // b stays away: after a week it counts
	tick(p, "b", 50)
	end = campaign(p, "a", 100)
	tick(p, "a", end+6*86400)
	p.want("a", map[string]int{"bosses_alone": 0})
	tick(p, "a", end+7*86400)
	p.want("a", map[string]int{"bosses_alone": 1})

	p = newParty(t, "a", "b") // b helps with the third, and his app tells it only the next day
	campaign(p, "b", 100)
	end = campaign(p, "a", 10000)
	tick(p, "a", end)
	p.want("a", map[string]int{"bosses_alone": 0})
	p.goes("b", 12000, "G3_17", "aG3_17")
	p.goes("b", 12500, "G4_1", "own")
	tick(p, "b", end+86400)
	tick(p, "a", end+86400)
	p.want("a", map[string]int{"bosses_alone": 0, "bosses_helped_by": 1})
	p.want("b", map[string]int{"bosses_alone": 0, "bosses_helped": 1}) // nobody had played yet when b did his

	p = newParty(t, "a") // alone in the crew: nobody could have helped
	end = campaign(p, "a", 100)
	tick(p, "a", end+8*86400)
	p.want("a", map[string]int{"bosses_alone": 0, "together_h": 0})

	p = newParty(t, "a", "b") // the app came along in act 3: nothing is known of the first two
	tick(p, "b", 50)
	p.goes("a", 100, "G3_17", "s")
	p.next("a", 500, "G4_1", 4, true)
	p.goes("a", 600, "G4_11", "s2")
	p.next("a", 1000, "P1_1", 0, true)
	tick(p, "b", 2000)
	tick(p, "a", 2000)
	p.want("a", map[string]int{"bosses_alone": 0})
}

// Playlists and fun sounds: each playlist counts once per streak, each sort once; having had every playlist stays, also
// when the crew adds one. A replay with the decided cards counts the same.
func TestPlaylistAndSoundTitles(t *testing.T) {
	file := func(list, name string) triggers.File { return triggers.File{List: list, Name: name, Sum: list + name} }
	files := []triggers.File{file("streak:A", "1"), file("streak:A", "2"), file("streak:B", "1"), file("mapserie:M", "1"),
		file("death_random", "meme-01"), file("death_random", "meme-02"), file("death_random", "furz1"), file("death_random", "furz2")}
	live, again := newParty(t, "a", "b"), newParty(t, "a", "b")
	live.g.Files, live.g.Rand = files, func() float64 { return 0 } // every roll wins, the first of all is taken
	again.g.Files = append(files, file("streak:C", "1"))           // the replay sees the crew's files of later
	at := int64(1000)
	do := func(e Event) {
		at += 60
		it := live.g.Apply(live.member("a", e.Character), e, at, true, nil)
		var cards []triggers.Card
		if it != nil {
			cards = it.Cards
		}
		again.g.Apply(again.member("a", e.Character), e, at, false, cards)
	}
	death := Event{Kind: "death", Character: "A"}
	for range 4 { // one streak, one playlist
		do(death)
	}
	live.want("a", map[string]int{"streak_playlists": 1, "all_playlists": 0})
	live.g.Files = files[2:] // the first playlist is gone: the next streak has the other
	at += 1000
	do(death)
	do(death)
	live.g.Files = files
	live.want("a", map[string]int{"streak_playlists": 2, "all_playlists": 0})
	at += 1000
	do(death)
	do(death)
	live.want("a", map[string]int{"streak_playlists": 3, "all_playlists": 1})
	for range 5 {
		at += 1000
		do(death)
	}
	live.want("a", map[string]int{"fun_kinds": 3})
	for range 12 {
		do(Event{Kind: "map", AreaID: "MapX", Area: "X", AreaLevel: 70, Value: 100})
	}
	live.want("a", map[string]int{"map_playlists": 1})
	x, y := live.g.Member("a"), again.g.Member("a")
	if !reflect.DeepEqual(x.TitleValues(), y.TitleValues()) || !reflect.DeepEqual(x.P.Titles, y.P.Titles) {
		t.Fatalf("live %v\nagain %v", x.TitleValues(), y.TitleValues())
	}

	// A crew without such sounds: a won roll is no sound.
	none := newParty(t, "a", "b")
	none.g.Rand = func() float64 { return 0 }
	none.do("a", 100, death)
	none.do("a", 160, death)
	none.want("a", map[string]int{"fun_sounds": 0, "fun_kinds": 0, "streak_playlists": 0, "all_playlists": 0})
}
