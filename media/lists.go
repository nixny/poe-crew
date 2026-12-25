package media

import (
	"regexp"
	"strings"
)

// The crew's media in two themes, deaths and good news (decided 24.12.: 37 lists were too many, and a file is used again
// for everything of its pool). Each list has a kind and a mode that says how a file is chosen when it plays. Uploads go
// straight into a list; the old "slots" are these list IDs. Playlists are named by the crew: "streak:<name>" and
// "mapserie:<name>". Every other sound is the app's own, and a GIF comes only with a song.

// Mode is how a list's files are chosen.
type Mode string

const (
	One      Mode = "one"      // one file for one trigger (the newest wins)
	Pool     Mode = "pool"     // random in turn without repeating (random fun sounds: by sort)
	Songs    Mode = "songs"    // random, a song just played waits two draws
	Playlist Mode = "playlist" // in order of the file names (01-…, 02-…): clip n for the n-th step
	Gifs     Mode = "gifs"     // random GIF of the pool (only with a song)
)

// List is one list of a theme.
type List struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // sound, song, gif
	Mode Mode   `json:"mode"`
}

// Theme groups lists for the media page.
type Theme struct {
	ID    string `json:"id"`
	Group string `json:"group"` // deaths, good
	Lists []List `json:"lists"`
	// Prefix: playlists the crew names themselves in this theme ("streak", "mapserie").
	Prefix string `json:"prefix,omitempty"`
}

// Themes is the fixed structure of the media page. When each list plays is decided in package triggers.
var Themes = []Theme{
	{ID: "deaths", Group: "deaths", Prefix: "streak", Lists: []List{
		{ID: "death_random", Kind: "sound", Mode: Pool},
		{ID: "song_death", Kind: "song", Mode: Songs},
		{ID: "song_milestone", Kind: "song", Mode: One}, // the 69th death
		{ID: "gif_bad", Kind: "gif", Mode: Gifs},
	}},
	{ID: "good", Group: "good", Prefix: "mapserie", Lists: []List{
		{ID: "song_good", Kind: "song", Mode: Songs},
		{ID: "gif_good", Kind: "gif", Mode: Gifs},
	}},
}

// before are the lists until 24.12.: where their files belong now, or "" for the crew's own sounds of single occasions
// (all of kind sound), which are gone. Crews made before still have such files.
var before = map[string]string{
	"song_crew": "song_death", "song_level": "song_good", "song_act": "song_good", "song_map": "song_good",
	"gif_death": "gif_bad", "gif_streak": "gif_bad", "gif_milestone": "gif_bad", "gif_gone_dark": "gif_bad",
	"gif_level": "gif_good", "gif_act": "gif_good", "gif_map_streak": "gif_good", "gif_record": "gif_good", "gif_title": "gif_good",
	"death": "", "announcer": "", "death_milestone": "", "level": "", "act": "", "first_in_act": "", "campaign_done": "",
	"ascend": "", "map_clean": "", "map_streak": "", "eg_tier": "", "eg_unique": "", "eg_deadly": "", "eg_mile": "",
	"overtake": "", "overtaken": "", "record": "", "title": "", "crash": "", "gone_dark": "",
}

// Now is the list the files of a list belong to: itself, the pool an old one went into, or "" if there is none any more.
func Now(id string) string {
	if to, old := before[id]; old {
		return to
	}
	if _, ok := ListOf(id); ok {
		return id
	}
	return ""
}

// KindThen is KindOf that also knows the lists until 24.12.
func KindThen(id string) string {
	if to, old := before[id]; old && to == "" {
		return "sound"
	}
	return KindOf(Now(id))
}

var playlistName = regexp.MustCompile(`^(streak|mapserie):[\p{L}\p{N} _.-]{1,30}$`)

// ListOf returns the list of an ID; a crew's own playlist ("streak:Name") is a sound playlist.
func ListOf(id string) (List, bool) {
	if playlistName.MatchString(id) {
		return List{ID: id, Kind: "sound", Mode: Playlist}, true
	}
	for _, th := range Themes {
		for _, l := range th.Lists {
			if l.ID == id {
				return l, true
			}
		}
	}
	return List{}, false
}

// Slots lists, per kind, the fixed lists an upload can be placed in (the playlists come on top, see ListOf).
var Slots = func() map[string][]string {
	m := map[string][]string{}
	for _, th := range Themes {
		for _, l := range th.Lists {
			m[l.Kind] = append(m[l.Kind], l.ID)
		}
	}
	return m
}()

// ValidSlot tells whether a list (slot) takes files of this kind.
func ValidSlot(kind, slot string) bool {
	l, ok := ListOf(slot)
	return ok && l.Kind == kind
}

// KindOf returns the kind a list takes, or "".
func KindOf(slot string) string {
	l, _ := ListOf(slot)
	return l.Kind
}

// SortKey is the order of a file in a playlist: its name, numbers first ("01-…", "02-…").
func SortKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }
