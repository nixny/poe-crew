package triggers

import (
	"sort"
	"strings"

	"poecrew/media"
)

// Picking the crew's own files for the decided cards (version 1: pickSong, pickFun, playlists). Whoever decides the
// card picks the files too, so everybody plays the same file.

// File is one of the crew's live files, or one the app brings along.
type File struct {
	Sum     string // its fingerprint (the app fetches and plays it by this), or "std:<id>", "giphy:<id>" (package media)
	Name    string
	List    string // the media list (media.Themes, or "streak:<name>" / "mapserie:<name>")
	Created int64
	Pos     int // a standard file's place in its playlist, from 1; the crew's own clips come after them
}

// PickState is what the crew remembers between picks (kept by the server, or derived from the history).
type PickState struct {
	SongLast map[string][]string `json:"song_last,omitempty"` // per song list: the songs played last
	FunUsed  []string            `json:"fun_used,omitempty"`  // random fun sorts used in the current round
}

// songLists are the lists a song comes from, the first with files wins: two pools, and one song for the 69th death
// (nixny, 24.12.).
var songLists = map[string][]string{
	"death": {"song_death"}, "nice": {"song_milestone", "song_death"}, "crew": {"song_death"},
	"level": {"song_good"}, "act": {"song_good"}, "map": {"song_good"},
}

// gifStage is the list the GIF of a song card comes from: each occasion has its own, and the hundreds of a player's
// deaths and the levels have stages (nixny, 27.12.). level is the one just reached.
func gifStage(c *Card, level int) string {
	n := c.Milestone
	switch {
	case c.Song == "nice":
		return "gif:tod69"
	case c.Song == "crew":
		return "gif:crew250"
	case c.Song == "act":
		return "gif:akt"
	case c.Song == "map":
		return "gif:serie"
	case c.Song == "level" && level < 60:
		return "gif:level15"
	case c.Song == "level" && level < 85:
		return "gif:level60"
	case c.Song == "level" && level < 95:
		return "gif:level85"
	case c.Song == "level":
		return "gif:level95"
	case n%100 != 0:
		return "gif:tod35"
	case n < 400:
		return "gif:tod100"
	case n < 700:
		return "gif:tod400"
	}
	return "gif:tod700"
}

// MapListFrom is the length of a clean map streak at which a playlist may come up (nixny, 24.12.; version 1: 5).
const MapListFrom = 10

// Pick fills in the crew's own files for the cards: songs avoid the last ones played; their occasion brings a GIF, also
// where the crew has no song for it (nixny, 28.12.: "soll das gif trotzdem kommen"); the random fun
// sound goes through its sorts in turn; playlists play clip n for the n-th step.
// streakList / mapList: the playlist the current streak already plays ("" = none yet). level: the player's level.
func Pick(cards []Card, files []File, st *PickState, streakList, mapList string, level int, rnd Rand) {
	r := rnd.or()
	byList := map[string][]File{}
	for _, f := range files {
		byList[f.List] = append(byList[f.List], f)
	}
	for _, l := range byList { // newest first; playlists are ordered by name when they play
		sort.Slice(l, func(i, j int) bool { return l[i].Created > l[j].Created })
	}
	playlists := func(prefix string) []string {
		var out []string
		for id := range byList {
			if strings.HasPrefix(id, prefix+":") {
				out = append(out, id)
			}
		}
		sort.Strings(out)
		return out
	}
	clip := func(list string, i int) string {
		l := append([]File(nil), byList[list]...)
		if len(l) == 0 {
			return ""
		}
		sort.Slice(l, func(a, b int) bool {
			if x, y := uint(l[a].Pos-1), uint(l[b].Pos-1); x != y { // the crew's own have none and come last
				return x < y
			}
			return strings.ToLower(l[a].Name) < strings.ToLower(l[b].Name)
		})
		return l[min(max(i, 0), len(l)-1)].Sum // the last one repeats
	}
	for i := range cards {
		c := &cards[i]
		if c.Song != "" {
			c.File = pickSong(c.Song, byList, st, r)
			stage := gifStage(c, level)
			if c.File == "" { // what is in the lists plays: with no song there, the occasion has its plain tone
				if c.Song = ""; c.Kind == "death" && c.Milestone%100 != 0 && c.Milestone != 69 {
					c.Tone = "gong" // as without the roll for a song (ForDeath)
				}
			}
			if l := byList[stage]; len(l) > 0 {
				c.Gif = l[r.pick(len(l))].Sum
				c.GifAlt = standIn(c.Gif, stage, files)
			}
			continue
		}
		switch {
		case c.Kind == "streak" && c.Playlist:
			name := streakList
			if name == "" || len(byList[name]) == 0 {
				if pl := playlists("streak"); len(pl) > 0 {
					name = pl[r.pick(len(pl))]
				} else {
					name = ""
				}
			}
			c.ListName = name
			if name == "" {
				c.Playlist = false
			} else {
				c.File = clip(name, c.Count-2)
			}
		case c.Kind == "map" && c.Msg == "" && !c.Own && c.Count >= MapListFrom:
			name := mapList
			if name == "" && c.Count == MapListFrom && r() < Chance { // the map playlist comes up once per streak (12 %)
				if pl := playlists("mapserie"); len(pl) > 0 {
					name = pl[r.pick(len(pl))]
				}
			}
			if name != "" && len(byList[name]) > 0 {
				c.ListName, c.File = name, clip(name, c.Count-MapListFrom)
			}
		}
		if c.File == "" && c.Fun {
			c.File, c.FunSort = pickFun(byList["death_random"], st, r)
			c.Fun = c.File != ""
		}
	}
}

// standIn is the standard GIF shown where one from Giphy does not come (nixny, 27.12.: "es zeigt ein der kostenlosen
// standart dinger"): one the crew has in the same stage, else one the app brings for it, though the crew took it out: with
// three places it often had to, for the very GIF that is missing. None if the crew shows none of the app's GIFs, and
// without a roll, so what is drawn next stays the same.
func standIn(gif, stage string, files []File) string {
	if !media.IsGiphy(gif) {
		return ""
	}
	some := false
	for _, f := range files {
		if it := media.StdOf(f.Sum); it != nil && it.Kind == "gif" {
			if some = true; f.List == stage {
				return f.Sum
			}
		}
	}
	for at, it := range media.StdIn(nil) {
		if some && at == stage {
			return it.Ref()
		}
	}
	return ""
}

// TestCard plays one file (sum) of a list of this kind on everyone's overlay, to try it. It counts nowhere.
func TestCard(kind, sum, name string) Card {
	if kind == "gif" {
		return Card{Kind: "test", Gif: sum, Area: name}
	}
	return Card{Kind: "test", File: sum, Area: name}
}

// pickSong: random from the song's list (or the next, if that has no files); a song just played waits until two others
// were drawn (version 1's pickSong; with few songs as many as possible).
func pickSong(song string, byList map[string][]File, st *PickState, r Rand) string {
	for _, id := range songLists[song] {
		pool := byList[id]
		if len(pool) == 0 {
			continue
		}
		if id == "song_milestone" {
			pool = pool[:1] // one file: the newest
		}
		if st.SongLast == nil {
			st.SongLast = map[string][]string{}
		}
		last := st.SongLast[id]
		block := min(2, len(pool)-1)
		recent := map[string]bool{}
		for i := len(last) - 1; i >= 0 && len(recent) < block; i-- {
			recent[last[i]] = true
		}
		var free []File
		for _, f := range pool {
			if !recent[f.Sum] {
				free = append(free, f)
			}
		}
		if len(free) == 0 {
			free = pool
		}
		got := free[r.pick(len(free))].Sum
		last = append(last, got)
		if len(last) > 4 {
			last = last[len(last)-4:]
		}
		st.SongLast[id] = last
		return got
	}
	return ""
}

// pickFun: a random fun sound, sort by sort in turn without repeating (version 1's pickFun), then a random file of
// that sort. It returns the file and the sort.
func pickFun(pool []File, st *PickState, r Rand) (sum, kind string) {
	if len(pool) == 0 {
		return "", ""
	}
	sorts := map[string][]File{}
	var names []string
	for _, f := range pool {
		k := FunSort(f.Name)
		if _, ok := sorts[k]; !ok {
			names = append(names, k)
		}
		sorts[k] = append(sorts[k], f)
	}
	sort.Strings(names)
	used := map[string]bool{}
	for _, u := range st.FunUsed {
		used[u] = true
	}
	var free []string
	for _, n := range names {
		if !used[n] {
			free = append(free, n)
		}
	}
	if len(free) == 0 {
		st.FunUsed, free = nil, names
	}
	k := free[r.pick(len(free))]
	st.FunUsed = append(st.FunUsed, k)
	l := sorts[k]
	return l[r.pick(len(l))].Sum, k
}

// FunSort is the sort of a fun sound: its name without the ending, so each of the crew's sounds is one of its own, also
// "meme-01" and "meme-02". Only version 1's own "furz1", "furz2" … (over a hundred) are one sort together, as there.
func FunSort(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if i := strings.LastIndexByte(n, '.'); i > 0 && len(n)-i <= 5 {
		n = n[:i]
	}
	if strings.TrimRight(n, "0123456789") == "furz" {
		return "furz"
	}
	return n
}

// Picked brings the crew's memory of picks up to date with cards whose files were picked earlier (a replay of the
// history in a crew without a server): it changes st as Pick did when it picked them. Files that are gone since
// are skipped.
func Picked(cards []Card, files []File, st *PickState) {
	for _, c := range cards {
		if c.File == "" || c.Silent {
			continue
		}
		switch {
		case c.Song != "":
			for _, id := range songLists[c.Song] {
				if !hasFile(files, id, c.File) {
					continue
				}
				if st.SongLast == nil {
					st.SongLast = map[string][]string{}
				}
				last := append(st.SongLast[id], c.File)
				if len(last) > 4 {
					last = last[len(last)-4:]
				}
				st.SongLast[id] = last
				break
			}
		case c.Fun:
			name, sorts := "", map[string]bool{}
			for _, f := range files {
				if f.List == "death_random" {
					sorts[FunSort(f.Name)] = true
					if f.Sum == c.File {
						name = f.Name
					}
				}
			}
			if name == "" {
				continue
			}
			used := map[string]bool{}
			for _, u := range st.FunUsed {
				used[u] = true
			}
			free := false
			for k := range sorts {
				free = free || !used[k]
			}
			if !free {
				st.FunUsed = nil
			}
			st.FunUsed = append(st.FunUsed, FunSort(name))
		}
	}
}

func hasFile(files []File, list, sum string) bool {
	for _, f := range files {
		if f.List == list && f.Sum == sum {
			return true
		}
	}
	return false
}
