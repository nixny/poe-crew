package triggers

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The crew's own choice of lines (media page, decided 21.12.): every standard line can be switched off and back
// on, and the crew can add its own lines to the groups that have lines in version 1. Changes count at once, the same
// with a server, solo and without a server. The standard lines come in each app's own language; an own line is sent
// as its text (Line.Text), the same for everyone.

// LineSet is the crew's choice. The zero value (or nil) is version 1's lines, all on.
type LineSet struct {
	Off  []string  `json:"off,omitempty"` // standard lines switched off, by LineID
	Own  []OwnLine `json:"own,omitempty"`
	Last int       `json:"last,omitempty"` // the highest number an own line got (numbers are not given again)

	ownOnly bool // OwnOnly
}

// OwnLine is a line the crew wrote.
type OwnLine struct {
	N     int    `json:"n"`     // its number in the crew (1, 2, …), never used again; Line.Idx is OwnBase+N
	Group string `json:"group"` // LineGroups
	Text  string `json:"text"`
}

// OwnBase: an own line's Line.Idx is OwnBase plus its number (the language files have fewer lines than this).
const OwnBase = 1000

// Limits of own lines. A crew without a server keeps them in its signed crew document, which must stay small.
const (
	MaxOwnLines = 30
	MaxOwnText  = 160
)

// LineGroups are the groups that have lines (version 1), in the order the media page shows them:
//
//	roast  every 35th death, in turn without repeating, for the whole crew
//	death  the 69th death and the hundreds to 1000: one of the mark's variants at random
//	gen    other hundreds from 1100: in turn by the number
//	fix    fixed numbers (42, 67): only switching off, no own lines
//	crew   the crew's every 250th death: in turn by the mark (solo mode has its own standard lines, the pot crew_solo)
//	streak a death streak: each length its line; own lines take over where none is (from 21, or switched off)
//	level  the level songs: one of the level's variants at random; own lines join every song level
var LineGroups = []string{"roast", "death", "gen", "fix", "crew", "streak", "level"}

// LineTheme is the media page's theme a group belongs to (package media).
var LineTheme = map[string]string{"roast": "deaths", "death": "deaths", "gen": "deaths", "fix": "deaths",
	"crew": "deaths", "streak": "deaths", "level": "good"}

// LineID names a standard line: pot, key if any, index ("roast/3", "death/100/2", "level/86/0"); a fixed line is
// its pot alone ("fix/42").
func LineID(pot, key string, idx int) string {
	if pot == "fix" {
		return "fix/" + key
	}
	if key != "" {
		return pot + "/" + key + "/" + strconv.Itoa(idx)
	}
	return pot + "/" + strconv.Itoa(idx)
}

func (ls *LineSet) isOff(id string) bool {
	return ls != nil && (ls.ownOnly || slices.Contains(ls.Off, id))
}

// OwnOnly is the choice as it counts while the crew has the standard lines switched off as a whole (media.StdLines):
// only its own are drawn, and a card without one has no line.
func (ls *LineSet) OwnOnly() *LineSet {
	out := &LineSet{}
	if ls != nil {
		*out = *ls
	}
	out.ownOnly = true
	return out
}

// general is a standard line that stands where no other is ("Level {Zahl}!"); nil if the standard ones are off.
func (ls *LineSet) general(l *Line) *Line {
	if ls != nil && ls.ownOnly {
		return nil
	}
	return l
}

func (ls *LineSet) own(group string) []OwnLine {
	if ls == nil {
		return nil
	}
	var out []OwnLine
	for _, o := range ls.Own {
		if o.Group == group {
			out = append(out, o)
		}
	}
	return out
}

// pool lists what can be drawn for a pot (e.g. "death/100"): its standard lines that are on, then the group's own
// lines (OwnBase+N).
func (ls *LineSet) pool(pot, key, group string) []int {
	var out []int
	p := pot
	if key != "" {
		p += "/" + key
	}
	for i := 0; i < pots[p]; i++ {
		if !ls.isOff(LineID(pot, key, i)) {
			out = append(out, i)
		}
	}
	for _, o := range ls.own(group) {
		out = append(out, OwnBase+o.N)
	}
	return out
}

// line makes the card's line for index idx of a pot: an own line carries its text.
func (ls *LineSet) line(pot, key string, idx int) *Line {
	l := &Line{Pot: pot, Key: key, Idx: idx}
	if idx >= OwnBase && ls != nil {
		for _, o := range ls.Own {
			if o.N == idx-OwnBase {
				l.Text = o.Text
			}
		}
	}
	return l
}

// crewLines are the standard lines that speak of the crew in any language, by LineID.
var crewLines = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	word := regexp.MustCompile(`(?i)\bcrew`)
	for _, lang := range []string{"de", "en"} {
		for id, t := range LineTexts(lang) {
			if word.MatchString(t) {
				out[id] = true
			}
		}
	}
	return out
})

// NamesCrew tells whether a standard line speaks of the crew, in whatever language: solo mode leaves it out in all of
// them, so the language makes no difference to what comes.
func NamesCrew(id string) bool { return crewLines()[id] }

// Alone is the choice as it counts in solo mode: the standard lines that speak of a crew are off as well. The player's
// own lines stay, whatever they say.
func (ls *LineSet) Alone() *LineSet {
	out := &LineSet{}
	if ls != nil {
		*out = *ls
	}
	out.Off = slices.Clone(out.Off)
	for id := range crewLines() {
		out.Off = append(out.Off, id)
	}
	return out
}

// RoastPool is what the 35th-death rotation draws from.
func RoastPool(ls *LineSet) []int { return ls.pool("roast", "", "roast") }

// RoastsLeftIn returns the pool's lines not used in the current round, given every roast used so far in order:
// in turn without repeating; when all were used, a fresh round starts (version 1's pickRoast).
func RoastsLeftIn(pool, used []int) []int {
	in := map[int]bool{}
	for _, i := range pool {
		in[i] = true
	}
	round := map[int]bool{}
	for _, i := range used {
		if !in[i] {
			continue // switched off or deleted since
		}
		round[i] = true
		if len(round) == len(pool) {
			round = map[int]bool{}
		}
	}
	var free []int
	for _, i := range pool {
		if !round[i] {
			free = append(free, i)
		}
	}
	return free
}

// Errors of the crew's line changes (their error codes for the dashboard).
var (
	ErrLineGroup    = errors.New("lines.group")        // no such group, or one without own lines (fix)
	ErrLineText     = errors.New("lines.text")         // empty, too long, or an unknown placeholder
	ErrLineTooMany  = errors.New("lines.too_many")     // MaxOwnLines reached
	ErrLineNotFound = errors.New("not_found")          // no such line
	placeholder     = regexp.MustCompile(`\{[^{}]*\}`) // {Name}, {Zahl}
)

// AddOwn adds an own line to a group and returns its ID ("own:N").
func (ls *LineSet) AddOwn(group, text string) (string, error) {
	if !slices.Contains(LineGroups, group) || group == "fix" {
		return "", ErrLineGroup
	}
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || len([]rune(text)) > MaxOwnText {
		return "", ErrLineText
	}
	for _, p := range placeholder.FindAllString(text, -1) {
		if p != "{Name}" && p != "{Zahl}" {
			return "", ErrLineText
		}
	}
	if len(ls.Own) >= MaxOwnLines {
		return "", ErrLineTooMany
	}
	n := ls.Last + 1 // a deleted line's number is not given again: it may still be in a rotation
	for _, o := range ls.Own {
		n = max(n, o.N+1)
	}
	ls.Own = append(ls.Own, OwnLine{N: n, Group: group, Text: text})
	ls.Last = n
	return "own:" + strconv.Itoa(n), nil
}

// DeleteOwn removes an own line by its ID ("own:N").
func (ls *LineSet) DeleteOwn(id string) error {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "own:"))
	if err != nil || !strings.HasPrefix(id, "own:") {
		return ErrLineNotFound
	}
	for i, o := range ls.Own {
		if o.N == n {
			ls.Own = append(ls.Own[:i], ls.Own[i+1:]...)
			return nil
		}
	}
	return ErrLineNotFound
}

// SetOff switches a standard line off or back on.
func (ls *LineSet) SetOff(id string, off bool) error {
	if !StdLine(id) {
		return ErrLineNotFound
	}
	ls.Off = slices.DeleteFunc(ls.Off, func(s string) bool { return s == id })
	if off {
		ls.Off = append(ls.Off, id)
		slices.Sort(ls.Off)
	}
	return nil
}

// StdLine tells whether id names one of the standard lines.
func StdLine(id string) bool {
	parts := strings.Split(id, "/")
	switch {
	case len(parts) == 2 && parts[0] == "fix":
		return pots["fix/"+parts[1]] > 0
	case len(parts) == 2:
		return number(parts[1], pots[parts[0]]) && parts[0] != "death" && parts[0] != "level"
	case len(parts) == 3 && (parts[0] == "death" || parts[0] == "level"):
		return number(parts[2], pots[parts[0]+"/"+parts[1]])
	}
	return false
}

// number tells whether s is a number below n, written the one way: "007" would be another id for the same line.
func number(s string, n int) bool {
	i, err := strconv.Atoi(s)
	return err == nil && i >= 0 && i < n && strconv.Itoa(i) == s
}

// LineTexts returns the standard lines of a language ("de", "en"; others: English) by LineID.
func LineTexts(lang string) map[string]string {
	if lang != "de" {
		lang = "en"
	}
	var f struct {
		Roast  []string            `json:"roast"`
		Gen    []string            `json:"gen"`
		Crew   []string            `json:"crew"`
		Solo   []string            `json:"crew_solo"`
		Streak []string            `json:"streak"`
		Death  map[string][]string `json:"death"`
		Level  map[string][]string `json:"level"`
		Fix    map[string]string   `json:"fix"`
	}
	b, _ := Lines.ReadFile("lines/" + lang + ".json")
	json.Unmarshal(b, &f)
	out := map[string]string{}
	for pot, l := range map[string][]string{"roast": f.Roast, "gen": f.Gen, "crew": f.Crew, "crew_solo": f.Solo, "streak": f.Streak} {
		for i, t := range l {
			out[LineID(pot, "", i)] = t
		}
	}
	for pot, m := range map[string]map[string][]string{"death": f.Death, "level": f.Level} {
		for k, l := range m {
			for i, t := range l {
				out[LineID(pot, k, i)] = t
			}
		}
	}
	for k, t := range f.Fix {
		out[LineID("fix", k, 0)] = t
	}
	return out
}

// ValidLineSet checks a crew's choice as it comes from elsewhere (a crew document without a server). A line or a group
// this version does not know is one of a newer version: nothing plays or shows it here, and the rest counts.
func ValidLineSet(ls *LineSet) bool {
	if ls == nil {
		return true
	}
	if len(ls.Own) > MaxOwnLines || len(ls.Off) > 400 {
		return false
	}
	for _, id := range ls.Off {
		if id == "" || len(id) > 60 {
			return false
		}
	}
	for _, o := range ls.Own {
		if o.N < 1 || o.N > ls.Last || o.Group == "" || len(o.Group) > 20 || o.Group == "fix" ||
			o.Text == "" || len([]rune(o.Text)) > MaxOwnText {
			return false
		}
	}
	return true
}
