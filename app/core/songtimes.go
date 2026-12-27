package core

// The first crew's cutting times (nixny, 27.12.): which part of which song or clip collection it used. Whoever puts
// the same download into a list gets these times filled in and only has to listen and confirm. The list holds names
// and numbers, no sound: every crew gets its own files.
//
// A download is recognised by its name: download sites name the file after the video, more or less ("AC/DC - Highway
// to Hell (Official Video)" becomes "AC DC Highway to Hell Official Video.mp3"), and many write the title into the
// file as well. So names are compared as sets of words, without case, punctuation and the words such sites add.

import (
	_ "embed"
	"encoding/json"
	"strings"
	"unicode"
)

//go:embed songtimes.json
var songTimesJSON []byte

// SongCut is one known download: the parts the first crew took from it.
type SongCut struct {
	Title string       `json:"title,omitempty"` // a song's proper name ("Artist – Song"); empty for clip collections
	Keys  []string     `json:"keys,omitempty"`  // names the download goes by
	ID    string       `json:"id,omitempty"`    // the video's id, where known (some sites put it into the file name)
	Clips [][2]float64 `json:"clips"`           // [from, to] in seconds
	Order []int        `json:"order,omitempty"` // each clip's place in a playlist shared with other downloads
	Note  string       `json:"note,omitempty"`  // "live": the times fit the live version; "unsure": the source may have been shorter
}

var songCuts = func() []SongCut {
	var out []SongCut
	if err := json.Unmarshal(songTimesJSON, &out); err != nil {
		panic("songtimes.json: " + err.Error())
	}
	return out
}()

// filler are words a download's name has or lacks by chance. "live" is not among them: a live version has other times.
var filler = map[string]bool{"official": true, "video": true, "music": true, "audio": true, "lyrics": true, "lyric": true,
	"hd": true, "hq": true, "4k": true, "upgrade": true, "remastered": true, "remaster": true, "mp3": true, "visualizer": true,
	"ft": true, "feat": true, "featuring": true, "and": true, "the": true, "by": true}

// songWords are the words of a name that tell songs apart.
func songWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if !filler[w] {
			out[w] = true
		}
	}
	return out
}

// KnownSong finds the download among the first crew's: by the video's id in the file name, or by the words of the file
// name, the title in the file, or artist and title together. Of several that fit, the one with the most words in
// common wins; nil if none fits.
func KnownSong(file, title, artist string) *SongCut {
	if i := strings.LastIndex(file, "."); i > 0 {
		file = file[:i]
	}
	var names []map[string]bool
	for _, n := range []string{file, title, artist + " " + title} {
		if w := songWords(n); len(w) > 0 {
			names = append(names, w)
		}
	}
	var best *SongCut
	score := 0
	for i := range songCuts {
		c := &songCuts[i]
		if c.ID != "" && strings.Contains(file, c.ID) {
			return c
		}
		for _, k := range c.Keys {
			key := songWords(k)
			if len(key) < 2 {
				continue
			}
			for _, n := range names {
				if s := songFit(key, n); s > score {
					best, score = c, s
				}
			}
		}
	}
	return best
}

// songFit says how well a download's words fit a known name: every word of the shorter one must be in the other, and
// a short name is not enough against a much longer one. More words in common fit better, the same words best, and
// the same version (live or not) better than the other; 0 is no fit.
func songFit(key, name map[string]bool) int {
	small, big := key, name
	if len(small) > len(big) {
		small, big = big, small
	}
	if len(small) < 2 || len(big)-len(small) > 4 && len(small) < 4 {
		return 0
	}
	for w := range small {
		if !big[w] {
			return 0
		}
	}
	score := 4 * len(small)
	if len(small) == len(big) {
		score += 2
	}
	if key["live"] == name["live"] {
		score++
	}
	return score
}
