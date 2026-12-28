package media

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// What the app brings along (nixny, 27.12.): sounds, songs and GIFs with free licences, in the crew's lists like its own
// files. Only the apps have the files (app/desktop/web/std); whoever draws a card needs this list alone. A card names a
// standard file as "std:<id>" where it would name one of the crew's by its fingerprint.
//
// The crew keeps only what it changed: id → "" for one it took out, or the stage it put a GIF into. Everything else is in
// the list it came with, so what a later version adds is there by itself.

//go:embed std.json
var StdJSON []byte // the whole list with titles, authors, sources and licences, for the pages

// StdItem is one of them.
type StdItem struct {
	ID   string `json:"-"`
	Kind string `json:"-"`
	List string `json:"-"` // the list it came with
	Pos  int    `json:"-"` // its place there, from 1

	Title   map[string]string `json:"title"` // de, en
	Author  string            `json:"author"`
	Source  string            `json:"source"`
	Licence string            `json:"licence"`
	Seconds float64           `json:"secs"`
	Sum     string            `json:"sum"` // sha256 of the file
}

const stdMark = "std:"

// Ref stands where a file has its fingerprint (triggers.File, Card.File, Card.Gif).
func (it *StdItem) Ref() string { return stdMark + it.ID }

// File is its name in app/desktop/web/std.
func (it *StdItem) File() string {
	if it.Kind == "gif" {
		return it.ID + ".webp"
	}
	return it.ID + ".mp3"
}

var stdItems, stdByID = func() ([]*StdItem, map[string]*StdItem) {
	var f struct {
		Lists []struct {
			Slot  string   `json:"slot"`
			Items []string `json:"items"`
		} `json:"lists"`
		Files map[string]*StdItem `json:"files"`
	}
	if err := json.Unmarshal(StdJSON, &f); err != nil {
		panic(err)
	}
	var l []*StdItem
	for _, li := range f.Lists {
		for i, id := range li.Items {
			it := f.Files[id]
			it.ID, it.List, it.Kind, it.Pos = id, li.Slot, KindOf(li.Slot), i+1
			l = append(l, it)
		}
	}
	return l, f.Files
}()

// StdOf is the standard file a card or a page names as "std:<id>", or nil: not one, or one this version does not have.
func StdOf(ref string) *StdItem {
	id, ok := strings.CutPrefix(ref, stdMark)
	if !ok {
		return nil
	}
	return stdByID[id]
}

// StdOff are the parts of what the app brings along that a crew switched off for everybody (nixny, 28.12.: a switch each).
// What it changed about single files and lines stays for when they come back.
type StdOff []string

// The parts. Sounds are the songs too, and the tones built into the app; GIFs its built-in animation too.
const (
	StdSounds = "sounds"
	StdGifs   = "gifs"
	StdLines  = "lines"
)

func (o StdOff) Has(part string) bool { return slices.Contains(o, part) }

// All tells whether nothing of the app's is left: what versions before the three switches know as "no_standard".
func (o StdOff) All() bool { return o.Has(StdSounds) && o.Has(StdGifs) && o.Has(StdLines) }

// Set returns the parts with one more or one less; "" are all of them (an app from before the three switches).
func (o StdOff) Set(part string, off bool) (StdOff, error) {
	parts := []string{part}
	switch part {
	case "":
		parts = []string{StdGifs, StdLines, StdSounds}
	case StdSounds, StdGifs, StdLines:
	default:
		return o, ErrInput
	}
	out := slices.DeleteFunc(slices.Clone(o), func(p string) bool { return slices.Contains(parts, p) })
	if off {
		out = append(out, parts...)
		slices.Sort(out)
	}
	return out, nil
}

// Settled are the parts as they count where a version before the three switches may have written: with noStandard it
// switched off everything, and it knows no parts.
func (o StdOff) Settled(noStandard bool) StdOff {
	if noStandard && !o.All() {
		o, _ = o.Set("", true)
	}
	return o
}

// List is never nil: a page tells by it that whoever answers knows the three switches.
func (o StdOff) List() []string { return append([]string{}, o...) }

// ValidStdOff checks what comes from elsewhere (a crew document without a server); a part this version does not know is
// a newer one's.
func ValidStdOff(o StdOff) bool {
	return len(o) <= 20 && !slices.ContainsFunc(o, func(p string) bool { return p == "" || len(p) > 20 })
}

// StdPlace is where a crew has a standard file: the list it plays in, or "" if it took it out.
func StdPlace(changed map[string]string, it *StdItem) string {
	at, ok := changed[it.ID]
	if !ok {
		return it.List
	}
	if it.Kind != "gif" || !isStage(at) { // a sound is in its list or out; a stage of a newer version is none here
		return ""
	}
	return at
}

func isStage(slot string) bool {
	l, ok := ListOf(slot)
	return ok && l.Mode == Gifs
}

// StdIn are the standard files that play for a crew, with the list each is in.
func StdIn(changed map[string]string) func(yield func(slot string, it *StdItem) bool) {
	return func(yield func(string, *StdItem) bool) {
		for _, it := range stdItems {
			if at := StdPlace(changed, it); at != "" && !yield(at, it) {
				return
			}
		}
	}
}

// SettleStd makes room: a standard GIF goes out of a full stage, the crew's own never does. own counts the crew's own
// files in a list. The caller's map stays as it is. (The standard song for the 69th death needs no such rule: it plays
// while the crew has none of its own, triggers.Pick.)
func SettleStd(changed map[string]string, own func(slot string) int) map[string]string {
	in, out := map[string]int{}, maps.Clone(changed)
	for slot, it := range StdIn(changed) {
		if !isStage(slot) {
			continue
		}
		if in[slot]++; own(slot)+in[slot] > GifMax {
			if out == nil {
				out = map[string]string{}
			}
			out[it.ID] = ""
		}
	}
	return out
}

// ChangeStd takes standard files out of their lists (out), or puts them back into the list they came with or, a GIF, into
// the stage slot. All of ids or, with an error, nothing. own counts the crew's own files in a list: no standard file
// takes the place of one.
func ChangeStd(changed map[string]string, ids []string, out bool, slot string, own func(slot string) int) (map[string]string, error) {
	m := maps.Clone(changed)
	if m == nil {
		m = map[string]string{}
	}
	for _, id := range ids {
		it := stdByID[id]
		if it == nil || slot != "" && (out || it.Kind != "gif" || !isStage(slot)) {
			return changed, ErrInput
		}
		to := cmp.Or(slot, it.List)
		m[id] = ""
		if out {
			continue
		}
		if GifRoom(to, own(to), m, false) == 0 {
			return changed, ErrListFull
		}
		if m[id] = to; to == it.List {
			delete(m, id)
		}
	}
	return m, nil
}

// GifRoom tells how many GIFs a list still takes: own of the crew's are in it, and the standard ones count too unless
// the crew switched its GIFs off (off).
func GifRoom(slot string, own int, changed map[string]string, off bool) int {
	if !isStage(slot) {
		return 1 << 30
	}
	n := GifMax - own
	if !off {
		for at := range StdIn(changed) {
			if at == slot {
				n--
			}
		}
	}
	return max(n, 0)
}

var stdID = regexp.MustCompile(`^[a-z0-9-]{1,60}$`)

// ValidStd checks a crew's changes that come from elsewhere (a crew document without a server). An id or a stage this
// version does not know is a newer one's.
func ValidStd(m map[string]string) bool {
	if len(m) > 5000 {
		return false
	}
	for id, slot := range m {
		if !stdID.MatchString(id) || len(slot) > 80 {
			return false
		}
	}
	return true
}
