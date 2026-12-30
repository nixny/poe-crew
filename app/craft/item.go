package craft

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Reading an item: the text the game itself puts on the clipboard when the player presses Ctrl+C over it. Since 0.5.0 it
// always names every modifier with its kind, name and tier:
//
//	{ Fractured Prefix Modifier "Stout" (Tier: 9) — Life }
//	+68(60-79) to maximum Life

// Line is a modifier as the item shows it.
type Line struct {
	Have
	Text []string // as copied, without the ranges
	Tier int      // 1 is the best; 0: it has none
	Of   int      // how many tiers there are on this kind of item
	Roll float64  // how good the values are within the tier, 0 to 1; below 0: they are fixed
	Next *Mod     // the next better tier the item's level allows
}

// Found is a copied item.
type Found struct {
	Item
	Name  string // of a rare item
	Lines []Line
}

var (
	ErrNoItem  = errors.New("no item")
	ErrBase    = errors.New("nothing the helper knows")    // a currency, a map, a flask …
	ErrUnique  = errors.New("a unique item")               // nothing can be added to it
	ErrUnknown = errors.New("the item is unidentified")    // its modifiers are not in the text
	ErrShort   = errors.New("the text names no modifiers") // copied from somebody else's offer
)

var (
	header   = regexp.MustCompile(`^\{ ([^"—]*?)(?: "([^"]*)")?(?: \((?:Tier|Level): (\d+)\))?(?: \([^)]*\))?(?: — .*)? \}$`)
	itemLvl  = regexp.MustCompile(`^(?:Item Level|Gegenstandsstufe): (\d+)`)
	numbers  = regexp.MustCompile(`[+-]?\d[\d.,]*(?:\([^)]*\))?|[+-]?\([\d.,+-]+\)`)
	rolled   = regexp.MustCompile(`([+-]?\d[\d.]*)\((-?\d[\d.]*)-(-?\d[\d.]*)\)`)
	ranges   = regexp.MustCompile(`(\d)\([^)]*\)`)
	allowing = regexp.MustCompile(`^([+-]\d) (Prefix|Suffix|Präfix|Suffix)-?\s?Modif\S* (?:allowed|erlaubt)`)
)

var rarities = map[string]Rarity{"Normal": Normal, "Magic": Magic, "Magisch": Magic, "Rare": Rare, "Selten": Rare}

// unknown stands for a modifier the lists do not have, such as one of an older version or a hidden one. It takes its place.
func unknown(suf bool, name string) *Mod {
	return &Mod{ID: "?", Suffix: suf, Type: "?" + name, Name: name}
}

// Read reads a copied item, in English or German.
func Read(text string) (*Found, error) {
	var parts [][]string
	part := []string{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "--------") {
			parts, part = append(parts, part), []string{}
		} else if line != "" {
			part = append(part, line)
		}
	}
	parts = append(parts, part)

	f, class, rarity, names := &Found{}, "", "", []string(nil)
	for _, l := range parts[0] {
		key, v, ok := strings.Cut(l, ": ")
		switch {
		case ok && (key == "Item Class" || key == "Gegenstandsklasse"):
			class = v
		case ok && (key == "Rarity" || key == "Seltenheit"):
			rarity = v
		default:
			names = append(names, l)
		}
	}
	if rarity == "" || len(names) == 0 {
		return nil, ErrNoItem
	}
	if rarity == "Unique" || rarity == "Einzigartig" {
		return nil, ErrUnique
	}
	var ok bool
	if f.Rarity, ok = rarities[rarity]; !ok {
		return nil, ErrBase
	}
	bases := findBases(names[len(names)-1], f.Rarity == Magic)
	if len(bases) == 0 {
		return nil, ErrBase
	}
	if len(names) > 1 {
		f.Name = names[0]
	}

	type raw struct {
		kind, name string
		tier       int
		text       []string
	}
	var mods []raw
	var shift [2]int
	hidden := false
	for _, p := range parts[1:] {
		var now *raw
		for _, l := range p {
			if m := allowing.FindStringSubmatch(l); m != nil {
				n, _ := strconv.Atoi(m[1])
				shift[side(m[2] == "Suffix")] += n
			}
			if m := itemLvl.FindStringSubmatch(l); m != nil {
				f.Level, _ = strconv.Atoi(m[1])
				continue
			}
			if strings.HasPrefix(l, "{") {
				now = nil
				if m := header.FindStringSubmatch(l); m != nil && strings.Contains(m[1], "fix") {
					tier, _ := strconv.Atoi(m[3])
					mods = append(mods, raw{kind: m[1], name: m[2], tier: tier})
					now = &mods[len(mods)-1]
				}
				continue
			}
			if now != nil {
				now.text = append(now.text, l)
				continue
			}
			switch l {
			case "Corrupted", "Twice Corrupted", "Verderbt", "Doppelt verderbt":
				f.Stuck = "corrupted"
			case "Mirrored", "Gespiegelt":
				f.Stuck = "mirrored"
			case "Sanctified", "Geheiligt":
				f.Stuck = "sanctified"
			}
			hidden = hidden || strings.HasPrefix(l, "Unidentified") || strings.HasPrefix(l, "Nicht identifiziert")
		}
	}
	switch {
	case hidden:
		return nil, ErrUnknown
	case f.Level == 0:
		return nil, ErrNoItem
	case f.Rarity != Normal && len(mods) == 0 && strings.Contains(text, "%"): // a rare item can be bare, but rarely is
		return nil, ErrShort
	}

	// Two kinds of items share a German name here and there: it is the one that can have what is on it.
	best := -1
	for _, b := range bases {
		found := Found{Item: Item{Base: b, Level: f.Level, Rarity: f.Rarity, Stuck: f.Stuck}, Name: f.Name}
		if shift != b.Shift {
			found.Shift = &shift
		}
		known := 0
		for _, r := range mods {
			l := b.line(r.kind, r.name, r.tier, r.text, f.Level)
			if l.ID != "?" {
				known++
			}
			found.Lines, found.Mods = append(found.Lines, l), append(found.Mods, l.Have)
		}
		if strings.HasPrefix(class, "Zwei") == strings.HasPrefix(b.Class, "Two") {
			known++
		}
		if known > best {
			best, *f = known, found
		}
	}
	return f, nil
}

// findBases finds the kinds of items of that name; a magic item's name has its modifiers around it.
func findBases(name string, within bool) []*Base {
	name = strings.ToLower(name)
	if b := lists().bases[name]; len(b) > 0 {
		return b
	}
	best := ""
	for n := range lists().bases {
		if i := strings.Index(name, n); i >= 0 && len(n) > len(best) && (i == 0 || name[i-1] == ' ') &&
			(i+len(n) == len(name) || name[i+len(n)] == ' ') && (within || i+len(n) == len(name)) { // "Superior …"
			best = n
		}
	}
	return lists().bases[best]
}

// line finds out which modifier a header with its text is.
func (b *Base) line(kind, name string, tier int, text []string, level int) Line {
	l := Line{Tier: tier, Roll: -1}
	suf := strings.Contains(kind, "Suffix")
	is := func(en, de string) bool { return strings.Contains(kind, en) || strings.Contains(kind, de) }
	l.Fractured, l.Dark, l.Made = is("Fractured", "Brüchig"), is("Desecrated", "Entweiht"), is("Crafted", "Angefertigt")
	if strings.HasPrefix(text0(text), "Desecrated ") || strings.HasPrefix(text0(text), "Entweihtes ") {
		l.Dark, l.Mod, l.Text = true, unknown(suf, name), text
		return l
	}
	mine, most := shape(text), 0
	for i, m := range lists().mods {
		if m.Suffix != suf || m.Desecrated && !l.Dark {
			continue
		}
		points := 0
		if s := shapes()[i]; mine == s[0] || mine == s[1] {
			points += 4
		}
		if name != "" && (strings.EqualFold(m.Name, name) || slices.ContainsFunc(m.NameDe, func(n string) bool { return strings.EqualFold(n, name) })) {
			points += 4
		}
		if points < 4 {
			continue
		}
		if m.Crafted == l.Made {
			points++
		}
		if m.fits(b.Tags) {
			points += 3
			if tiers := b.Tiers(m); tier > 0 && tier <= len(tiers) && tiers[tier-1] == m {
				points += 2
			}
		} else if !l.Made && !l.Fractured {
			continue
		}
		if points > most {
			most, l.Mod = points, m
		}
	}
	for _, t := range text {
		t, _, _ = strings.Cut(t, " — ")
		l.Text = append(l.Text, ranges.ReplaceAllString(t, "$1"))
	}
	if most < 8 { // name and text have to agree, or one of them with the kind of item and the tier
		l.Mod = unknown(suf, name)
		return l
	}
	tiers := b.Tiers(l.Mod)
	l.Of = len(tiers)
	if i := slices.Index(tiers, l.Mod); i >= 0 {
		l.Tier = i + 1
		if i > 0 && tiers[i-1].Level <= level {
			l.Next = tiers[i-1]
		}
	}
	sum, n := 0.0, 0.0
	for _, m := range rolled.FindAllStringSubmatch(strings.Join(text, " "), -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		lo, _ := strconv.ParseFloat(m[2], 64)
		hi, _ := strconv.ParseFloat(m[3], 64)
		if hi != lo { // "14(15-10)%" counts down: less is better there
			sum += min(1, max(0, (v-lo)/(hi-lo)))
			n++
		}
	}
	if n > 0 {
		l.Roll = sum / n
	}
	return l
}

// shape is a modifier's text without its numbers.
func shape(lines []string) string {
	s := strings.ToLower(numbers.ReplaceAllString(strings.Join(lines, " "), "#"))
	s, _, _ = strings.Cut(s, " — ")
	return s
}

// shapes are those of all modifiers, in both languages.
var shapes = sync.OnceValue(func() [][2]string {
	out := make([][2]string, len(lists().mods))
	for i, m := range lists().mods {
		out[i] = [2]string{shape(m.En), shape(m.De)}
	}
	return out
})

func text0(t []string) string {
	if len(t) == 0 {
		return ""
	}
	return t[0]
}
