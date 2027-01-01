// Package craft is the crafting helper's calculation: what a copied item has, what it can still get, and what the ways
// to the wanted modifiers cost. It fetches nothing and never touches the game; prices come from whoever calls it.
//
// Which modifiers there are, with their tiers and values, is known from the game's own files (craft.tsv, written by
// data_gen.go). How likely each one is, is not: Grinding Gear Games does not publish it. Every chance here is an
// estimate, always given as a range (Guess).
package craft

import (
	"cmp"
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed craft.tsv
var craftTSV string

// Mod is one tier of a modifier.
type Mod struct {
	ID         string
	Suffix     bool
	Desecrated bool // comes only from the Well of Souls
	Crafted    bool // comes only from an essence, an alloy, a liquid emotion or a Bloodmark
	Blood      bool // from a Bloodmark: then it is fractured, and not the one crafted modifier
	Level      int  // the item level it needs
	Type       string
	Groups     []string // an item never has two modifiers of one group
	Tags       []string
	En, De     []string // its text, a line each, with the ranges as "(10-19)"
	Name       string
	NameDe     []string // its forms
	Values     [][2]float64

	sold  []soldAs // what the trade site calls its values
	loose bool     // its text is another one each time
	where []tagWeight
	adds  []string // tags it gives the item: they can keep other modifiers away
	room  [2]int   // more or fewer prefixes and suffixes than without it
}

type tagWeight struct {
	tag string
	on  bool
}

// Base is a kind of item, such as "Sapphire Ring".
type Base struct {
	En, De string
	Class  string
	Tags   []string
	Shift  [2]int // more or fewer prefixes and suffixes than others of its class
}

type data struct {
	mods  []*Mod
	byID  map[string]*Mod
	bases map[string][]*Base // by name in lower case, English and German
}

// lists is read when somebody uses the helper, not at the app's start.
var lists = sync.OnceValue(func() *data {
	d := &data{byID: map[string]*Mod{}, bases: map[string][]*Base{}}
	split := func(s, by string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, by)
	}
	for line := range strings.Lines(craftTSV) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		switch {
		case f[0] == "b" && len(f) == 6:
			b := &Base{En: f[1], De: f[2], Class: f[3], Tags: split(f[4], ",")}
			for x, n := range split(f[5], ",") {
				b.Shift[x], _ = strconv.Atoi(n)
			}
			en, de := strings.ToLower(b.En), strings.ToLower(b.De)
			d.bases[en] = append(d.bases[en], b)
			if de != en {
				d.bases[de] = append(d.bases[de], b)
			}
		case f[0] == "m" && len(f) == 16:
			m := &Mod{ID: f[1], Suffix: f[2] == "s", Desecrated: f[3] == "d", Crafted: f[3] == "c", Type: f[5], Groups: split(f[6], ","),
				Tags: split(f[7], ","), Name: f[9], NameDe: split(f[10], "/"), adds: split(f[12], ","),
				En: split(f[13], `\n`), De: split(f[14], `\n`)}
			m.Level, _ = strconv.Atoi(f[4])
			m.Blood = m.Crafted && strings.HasPrefix(m.ID, "Conquerors")
			for _, l := range m.En {
				if x := allowing.FindStringSubmatch(l); x != nil {
					n, _ := strconv.Atoi(x[1])
					m.room[side(x[2] == "Suffix")] += n
				}
			}
			for _, w := range split(f[8], ",") {
				tag, on, _ := strings.Cut(w, ":")
				m.where = append(m.where, tagWeight{tag, on != "0"})
			}
			for _, x := range split(f[15], ",") {
				if y := strings.Split(x, ":"); len(y) == 3 {
					least, _ := strconv.ParseFloat(y[1], 64)
					m.sold = append(m.sold, soldAs{y[0], least, strings.Contains(y[2], "f"), strings.Contains(y[2], "c")})
				}
			}
			for _, v := range split(f[11], ",") {
				lo, hi, _ := strings.Cut(v, ":")
				x, _ := strconv.ParseFloat(lo, 64)
				y, _ := strconv.ParseFloat(hi, 64)
				m.Values = append(m.Values, [2]float64{x, y})
			}
			if m.ID == "ConquerorsBeltMagebloodLegacy1" { // the files have a gap there
				m.En, m.De = []string{"Legacy of a random Utility Flask"}, []string{"Vermächtnis eines zufälligen Hilfsfläschchens"}
			}
			if len(m.En) == 0 { // Essence of Delirium
				m.loose, m.En, m.De = true, []string{"Allocates a random Notable Passive Skill"}, []string{"Teilt eine zufällige bedeutende passive Fertigkeit zu"}
			}
			d.mods = append(d.mods, m)
			d.byID[m.ID] = m
		}
	}
	return d
})

// FindBase finds a kind of item by its English or German name. A few names stand for two kinds: then it is the first.
func FindBase(name string) *Base {
	if b := lists().bases[strings.ToLower(strings.TrimSpace(name))]; len(b) > 0 {
		return b[0]
	}
	return nil
}

// ByID finds a modifier by its id in the game's files, nil: none.
func ByID(id string) *Mod { return lists().byID[id] }

// Bases are all kinds of items the helper knows, by their names.
var Bases = sync.OnceValue(func() []*Base {
	seen, out := map[*Base]bool{}, []*Base{}
	for _, bs := range lists().bases {
		for _, b := range bs {
			if !seen[b] {
				seen[b], out = true, append(out, b)
			}
		}
	}
	slices.SortFunc(out, func(a, b *Base) int { return cmp.Or(strings.Compare(a.En, b.En), strings.Compare(a.Class, b.Class)) })
	return out
})

// fits says whether the modifier can be on an item with these tags: the first one it knows decides.
func (m *Mod) fits(tags []string) bool {
	for _, w := range m.where {
		if slices.Contains(tags, w.tag) {
			return w.on
		}
	}
	return false
}

func (m *Mod) shares(o *Mod) bool {
	return slices.ContainsFunc(m.Groups, func(g string) bool { return slices.Contains(o.Groups, g) })
}

// Of are all modifiers this kind of item can have, whatever its level.
func (b *Base) Of() []*Mod {
	var out []*Mod
	for _, m := range lists().mods {
		if m.fits(b.Tags) {
			out = append(out, m)
		}
	}
	return out
}

// Tiers are the tiers of a modifier on this kind of item, the best first.
func (b *Base) Tiers(m *Mod) []*Mod {
	var out []*Mod
	for _, o := range lists().mods {
		if o.Type == m.Type && o.Suffix == m.Suffix && o.Desecrated == m.Desecrated && o.Crafted == m.Crafted && o.fits(b.Tags) {
			out = append(out, o)
		}
	}
	slices.SortStableFunc(out, func(x, y *Mod) int { return y.Level - x.Level })
	return out
}
