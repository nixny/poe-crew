package triggers

import (
	"reflect"
	"strings"
	"testing"

	"poecrew/media"
)

func TestPick(t *testing.T) {
	files := []File{
		{Sum: "s1", Name: "a.mp3", List: "song_death"}, {Sum: "s2", Name: "b.mp3", List: "song_death"}, {Sum: "s3", Name: "c.mp3", List: "song_death"},
		{Sum: "l1", Name: "d.mp3", List: "song_good"},
		{Sum: "f1", Name: "furz1.mp3", List: "death_random"}, {Sum: "f2", Name: "furz2.mp3", List: "death_random"}, {Sum: "h1", Name: "hupe-1.mp3", List: "death_random"}, {Sum: "h2", Name: "hupe-2.mp3", List: "death_random"},
		{Sum: "p2", Name: "02-zwei.mp3", List: "streak:CS"}, {Sum: "p1", Name: "01-eins.mp3", List: "streak:CS"},
		{Sum: "m1", Name: "01.mp3", List: "mapserie:Go"}, {Sum: "m2", Name: "02.mp3", List: "mapserie:Go"},
	}
	for _, stage := range []string{"tod100", "tod400", "tod700", "tod69", "tod35", "crew250", "level15", "level60", "level85", "level95", "akt", "serie"} {
		files = append(files, File{Sum: stage, Name: "x.gif", List: "gif:" + stage})
	}
	files = append(files, File{Sum: "nowhere", Name: "x.gif", List: "gif:none"})
	st := &PickState{}
	one := func(c Card, list string, rnd Rand) Card {
		cs := []Card{c}
		Pick(cs, files, st, list, list, 0, rnd)
		return cs[0]
	}
	// Only the occasion of a song brings a GIF, and only songs, fun sounds and playlists are the crew's: the rest is the app's own sound.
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
		if seen = append(seen, c.File); c.Gif != "tod100" {
			t.Fatalf("song without its GIF: %+v", c)
		}
	}
	for i := 2; i < len(seen); i++ {
		if seen[i] == seen[i-1] || seen[i] == seen[i-2] {
			t.Fatalf("a song came back too soon: %v", seen)
		}
	}
	// Two pools: deaths (also the crew's, and the 69th without a song of its own) and good news.
	for song, want := range map[string][2]string{"crew": {"s", "crew250"}, "nice": {"s", "tod69"}, "level": {"l", "level15"}, "act": {"l", "akt"}, "map": {"l", "serie"}} {
		if c := one(Card{Song: song}, "", nil); !strings.HasPrefix(c.File, want[0]) || c.Gif != want[1] {
			t.Errorf("%s: %+v", song, c)
		}
	}
	files = append(files, File{Sum: "n1", List: "song_milestone", Created: 1}, File{Sum: "n2", List: "song_milestone", Created: 2})
	for range 5 { // its own song, once there is one: the newest
		if c := one(Card{Kind: "death", Milestone: 69, Song: "nice"}, "", nil); c.File != "n2" || c.Gif != "tod69" {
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
	if c := one(Card{Kind: "map", Count: 25, Song: "map"}, "mapserie:Go", nil); c.File != "l1" || c.Gif != "serie" {
		t.Errorf("25 maps: %+v", c)
	}
}

// Every occasion has GIFs of its own, and the hundreds and the levels have stages. It comes also where the crew has no song.
func TestGifStages(t *testing.T) {
	songs := []File{{Sum: "d", List: "song_death"}, {Sum: "g", List: "song_good"}}
	pick := func(c Card, level int, files ...File) Card {
		cs := []Card{c}
		Pick(cs, files, &PickState{}, "", "", level, nil)
		return cs[0]
	}
	try := func(c Card, level int, want string) {
		t.Helper()
		var gifs []File
		for _, l := range []string{"tod100", "tod400", "tod700", "tod69", "tod35", "crew250", "level15", "level60", "level85", "level95", "akt", "serie", "none"} {
			gifs = append(gifs, File{Sum: l, List: "gif:" + l})
		}
		if got := pick(c, level, append(gifs, songs...)...); got.Gif != want || got.File == "" {
			t.Errorf("%+v, level %d: %+v, want %s", c, level, got, want)
		}
		if got := pick(c, level, gifs...); got.Gif != want || got.File != "" || got.Song != "" || (got.Tone == "gong") != (want == "tod35") {
			t.Errorf("%+v without a song: %+v", c, got)
		}
	}
	for n, want := range map[int]string{100: "tod100", 300: "tod100", 400: "tod400", 600: "tod400", 700: "tod700", 1500: "tod700", 35: "tod35", 350: "tod35", 1750: "tod35"} {
		try(Card{Kind: "death", Milestone: n, Song: "death"}, 0, want)
	}
	for level, want := range map[int]string{15: "level15", 50: "level15", 60: "level60", 84: "level60", 86: "level85", 94: "level85", 95: "level95", 100: "level95"} {
		try(Card{Kind: "level", Song: "level"}, level, want)
	}
	try(Card{Kind: "crew", Milestone: 500, Song: "crew"}, 0, "crew250")
	// A GIF from Giphy brings the standard one shown if it does not come: of the same stage, one the crew has there, else
	// one it took out. None if the crew plays nothing of the app's.
	const onGiphy = "giphy:o14YPU6vooy0o"
	std, cake := File{Sum: "std:song-trauer", List: "song_death"}, File{Sum: "std:gif-cakewalk", List: "gif:level60"}
	for n, stage := range map[int]string{100: "gif:tod100", 400: "gif:tod400", 700: "gif:tod700", 69: "gif:tod69", 35: "gif:tod35"} {
		c := Card{Kind: "death", Milestone: n, Song: "death"}
		if n == 69 {
			c.Song = "nice"
		}
		got := pick(c, 0, File{Sum: onGiphy, List: stage}, std, cake)
		if it := media.StdOf(got.GifAlt); got.Gif != onGiphy || it == nil || it.List != stage {
			t.Errorf("the %dth: %+v", n, got)
		}
		if got := pick(c, 0, File{Sum: onGiphy, List: stage}, File{Sum: "d", List: "song_death"}); got.Gif != onGiphy || got.GifAlt != "" {
			t.Errorf("only its own, the %dth: %+v", n, got)
		}
		if got := pick(c, 0, File{Sum: "own", List: stage}, std); got.Gif != "own" || got.GifAlt != "" {
			t.Errorf("a file, the %dth: %+v", n, got)
		}
	}
	if got := pick(Card{Kind: "death", Milestone: 100, Song: "death"}, 0, File{Sum: onGiphy, List: "gif:tod100"}, std); got.GifAlt != "" {
		t.Errorf("the app's GIFs are off, its songs are not: %+v", got)
	}
	moved := File{Sum: "std:gif-cakewalk", List: "gif:tod700"} // the crew put it there
	for range 20 {
		if got := pick(Card{Kind: "death", Milestone: 700, Song: "death"}, 0, File{Sum: onGiphy, List: "gif:tod700"}, moved, std); got.Gif == onGiphy && got.GifAlt != moved.Sum {
			t.Fatalf("one it has there: %+v", got)
		}
	}
	// A standard playlist plays in its own order, the clips the crew added to it come after.
	l := []File{{Sum: "own", Name: "00", List: "streak:std-no"}, {Sum: "std:b", Name: "a", List: "streak:std-no", Pos: 2}, {Sum: "std:a", Name: "b", List: "streak:std-no", Pos: 1}}
	for n, want := range map[int]string{2: "std:a", 3: "std:b", 4: "own", 5: "own"} {
		if got := pick(Card{Kind: "streak", Count: n, Playlist: true}, 0, l...); got.File != want {
			t.Errorf("clip at %d: %+v", n, got)
		}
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
		Pick(cards, files, &live, "", "", 0, rnd)
		Picked(cards, files, &replay)
		if !reflect.DeepEqual(live, replay) {
			t.Fatalf("step %d: pick %+v, replay %+v", i, live, replay)
		}
	}
}
