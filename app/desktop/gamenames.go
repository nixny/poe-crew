package main

// The names of the game's items, in English and German (gamenames.tsv, written by gamenames_gen.go from
// repoe-fork/poe2, MIT). Read when a tool first needs them.

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
)

//go:embed gamenames.tsv
var gameNamesTSV string

type gameName struct {
	Cat, ID, En, De string
	Pic             string // its picture (buildart.go); "": none known
}

func (n *gameName) in(lang string) string {
	if lang == "de" {
		return n.De
	}
	return n.En
}

type gameNameList struct {
	id     map[string]*gameName   // by id; unique items are not in it
	name   map[string][]*gameName // by name in lower case, both languages: what the exchange may trade
	unique map[string][]*gameName // unique items by name in lower case, both languages; a few share one
	pics   map[string]bool        // every picture named here
	base   map[string][]string    // a German base type in lower case → its English names, for those few
}

// sameBase tells whether a base type from an item's text, English or German, is this English one.
func (l *gameNameList) sameBase(text, en string) bool {
	return strings.EqualFold(text, en) || slices.Contains(l.base[strings.ToLower(text)], strings.ToLower(en))
}

var gameNames = sync.OnceValue(func() *gameNameList {
	l := &gameNameList{id: map[string]*gameName{}, name: map[string][]*gameName{}, unique: map[string][]*gameName{}, base: map[string][]string{}, pics: map[string]bool{}}
	for line := range strings.Lines(gameNamesTSV) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(f) != 4 && len(f) != 5 {
			continue
		}
		n := &gameName{Cat: f[0], ID: f[1], En: f[2], De: f[3]}
		if len(f) == 5 {
			n.Pic = f[4]
			l.pics[n.Pic] = true
		}
		en, de := strings.ToLower(n.En), strings.ToLower(n.De)
		if n.Cat == "base" {
			l.base[de] = append(l.base[de], en)
			continue
		}
		if n.Cat == "unique" {
			l.unique[en] = append(l.unique[en], n)
			if de != en {
				l.unique[de] = append(l.unique[de], n)
			}
			continue
		}
		if n.Cat != "ascendancy" && !strings.HasPrefix(n.ID, "Metadata/") { // two are written "Metadata/items/…"
			n.ID = "Metadata/Items/" + n.ID
		}
		l.id[n.ID] = n
		if n.Cat == "skill" || n.Cat == "ascendancy" {
			continue
		}
		l.name[en] = append(l.name[en], n)
		if de != en {
			l.name[de] = append(l.name[de], n)
		}
	}
	return l
})
