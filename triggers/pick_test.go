package triggers

import (
	"reflect"
	"strings"
	"testing"
)

func TestPick(t *testing.T) {
	files := []File{
		{Sum: "s1", Name: "a.mp3", List: "song_death"}, {Sum: "s2", Name: "b.mp3", List: "song_death"}, {Sum: "s3", Name: "c.mp3", List: "song_death"},
		{Sum: "l1", Name: "d.mp3", List: "song_good"},
		{Sum: "f1", Name: "furz1.mp3", List: "death_random"}, {Sum: "f2", Name: "furz2.mp3", List: "death_random"}, {Sum: "h1", Name: "hupe-1.mp3", List: "death_random"}, {Sum: "h2", Name: "hupe-2.mp3", List: "death_random"},
		{Sum: "p2", Name: "02-zwei.mp3", List: "streak:CS"}, {Sum: "p1", Name: "01-eins.mp3", List: "streak:CS"},
		{Sum: "m1", Name: "01.mp3", List: "mapserie:Go"}, {Sum: "m2", Name: "02.mp3", List: "mapserie:Go"},
		{Sum: "bad", Name: "x.gif", List: "gif_bad"}, {Sum: "good", Name: "y.gif", List: "gif_good"},
	}
	st := &PickState{}
	one := func(c Card, list string, rnd Rand) Card {
		cs := []Card{c}
		Pick(cs, files, st, list, list, rnd)
		return cs[0]
	}
	// Only a song brings a GIF, and only songs, fun sounds and playlists are the crew's: the rest is the app's own sound.
	for _, c := range []Card{{Kind: "death"}, {Kind: "death", Milestone: 35, Tone: "gong"}, {Kind: "level"}, {Kind: "act"}, {Kind: "ascend"},
		{Kind: "streak", Count: 5}, {Kind: "record", Msg: "best"}, {Kind: "record", Msg: "crown"}, {Kind: "crash"}, {Kind: "map", Count: 3, Own: true},
		{Kind: "map", Msg: "deadly"}, {Kind: "overtake", Msg: "overtaken"}} {
		if got := one(c, "", fixed(0)); !reflect.DeepEqual(got, c) {
			t.Errorf("%+v became %+v", c, got)
		}
	}
	// Songs: never one of the last two again (three songs: each round of three has all).
	seen := []string{}
	for i := 0; i < 9; i++ {
		c := one(Card{Kind: "death", Milestone: 100, Song: "death"}, "", nil)
		if seen = append(seen, c.File); c.Gif != "bad" {
			t.Fatalf("song without its GIF: %+v", c)
		}
	}
	for i := 2; i < len(seen); i++ {
		if seen[i] == seen[i-1] || seen[i] == seen[i-2] {
			t.Fatalf("a song came back too soon: %v", seen)
		}
	}
	// Two pools: deaths (also the crew's, and the 69th without a song of its own) and good news.
	for song, want := range map[string][2]string{"crew": {"s", "bad"}, "nice": {"s", "bad"}, "level": {"l", "good"}, "act": {"l", "good"}, "map": {"l", "good"}} {
		if c := one(Card{Song: song}, "", nil); !strings.HasPrefix(c.File, want[0]) || c.Gif != want[1] {
			t.Errorf("%s: %+v", song, c)
		}
	}
	files = append(files, File{Sum: "n1", List: "song_milestone", Created: 1}, File{Sum: "n2", List: "song_milestone", Created: 2})
	for range 5 { // its own song, once there is one: the newest
		if c := one(Card{Kind: "death", Milestone: 69, Song: "nice"}, "", nil); c.File != "n2" || c.Gif != "bad" {
			t.Fatalf("69th: %+v", c)
		}
	}
	// Fun sounds: the three sorts in turn (version 1's own "furz1", "furz2" are one, the crew's sounds one each).
	sorts := map[string]bool{}
	for i := 0; i < 3; i++ {
		sorts[one(Card{Kind: "death", Fun: true}, "", nil).FunSort] = true
	}
	if !reflect.DeepEqual(sorts, map[string]bool{"furz": true, "hupe-1": true, "hupe-2": true}) {
		t.Fatalf("fun sorts not in turn: %v", sorts)
	}
	// A streak playlist: clip n for the n-th step, in the order of the names; the last one repeats.
	if c := one(Card{Kind: "streak", Count: 2, Playlist: true}, "", nil); c.ListName != "streak:CS" || c.File != "p1" {
		t.Fatalf("streak 2: %+v", c)
	}
	if c := one(Card{Kind: "streak", Count: 5, Playlist: true}, "streak:CS", nil); c.File != "p2" || c.Gif != "" {
		t.Fatalf("streak 5 (last clip repeats, no GIF): %+v", c)
	}
	// A map playlist is rolled once, at the 10th map in a row, and starts there.
	for n, want := range map[int]string{5: "", 9: "", 10: "m1", 11: "", 15: ""} {
		if c := one(Card{Kind: "map", Count: n}, "", fixed(0)); c.File != want {
			t.Errorf("%d maps, the roll wins: %+v", n, c)
		}
	}
	if c := one(Card{Kind: "map", Count: 10}, "", fixed(0.12)); c.File != "" || c.ListName != "" {
		t.Errorf("the roll fails: %+v", c)
	}
	for n, want := range map[int]string{9: "", 11: "m2", 14: "m2"} {
		if c := one(Card{Kind: "map", Count: n}, "mapserie:Go", fixed(0.5)); c.File != want {
			t.Errorf("%d maps with the playlist: %+v", n, c)
		}
	}
	if c := one(Card{Kind: "map", Count: 25, Song: "map"}, "mapserie:Go", nil); c.File != "l1" || c.Gif != "good" {
		t.Errorf("25 maps: %+v", c)
	}
}

// Picked remembers the same as Pick did, so a replay of the history keeps the songs and fun sorts in turn.
func TestPickedMatchesPick(t *testing.T) {
	files := []File{{Sum: "s1", Name: "a.mp3", List: "song_death"}, {Sum: "s2", Name: "b.mp3", List: "song_death"},
		{Sum: "s3", Name: "c.mp3", List: "song_death"}, {Sum: "f1", Name: "furz1.mp3", List: "death_random"},
		{Sum: "f2", Name: "furz2.mp3", List: "death_random"}, {Sum: "f3", Name: "boing.mp3", List: "death_random"}}
	var live, replay PickState
	n := 0
	rnd := func() float64 { n++; return float64(n%7) / 7 }
	for i := 0; i < 12; i++ {
		cards := []Card{{Kind: "death", Song: "death"}, {Kind: "death", Fun: true}}
		Pick(cards, files, &live, "", "", rnd)
		Picked(cards, files, &replay)
		if !reflect.DeepEqual(live, replay) {
			t.Fatalf("step %d: pick %+v, replay %+v", i, live, replay)
		}
	}
}
