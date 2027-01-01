package craft

import (
	"cmp"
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
	header  = regexp.MustCompile(`^\{ ([^"—]*?)(?: "([^"]*)")?(?: \((?:Tier|Level): (\d+)\))?(?: \([^)]*\))?(?: — .*)? \}$`)
	itemLvl = regexp.MustCompile(`^(?:Item Level|Gegenstandsstufe): (\d+)`)
	numbers = regexp.MustCompile(`[+-]?\d[\d.,]*(?:\([^()]{0,40}\))?|[+-]?\([\d.,+-]+\)`)
	rolled  = regexp.MustCompile(`([+-]?\d[\d.]*)\((-?\d[\d.]*)-(-?\d[\d.]*)\)`)
	values  = regexp.MustCompile(`\d[\d.]*(\([^()]{0,40}\))`)
	ranges  = regexp.MustCompile(`(\d)\([^()]{0,40}\)`)
	// A Time-Lost jewel says with each modifier which passive skills have it; the lists do not.
	radius   = regexp.MustCompile(`^(?:\S+ Passive Skills in Radius also grant|\S+ passive Fertigkeiten im \S+ (?:gewähren|verleihen) \S+):? `)
	allowing = regexp.MustCompile(`^([+-]\d) (Prefix|Suffix|Präfix|Suffix)-?\s?Modif\S* (?:allowed|erlaubt)`)
)

var rarities = map[string]Rarity{"Normal": Normal, "Magic": Magic, "Magisch": Magic, "Rare": Rare, "Selten": Rare}

// unknown stands for a modifier the lists do not have, such as one of an older version or a hidden one. It takes its place.
func unknown(suf bool, name string) *Mod {
	return &Mod{ID: "?", Suffix: suf, Type: "?" + name, Name: name}
}

// Read reads a copied item, in English or German.
func Read(text string) (*Found, error) {
	if len(text) > 16<<10 { // no item is that long
		return nil, ErrNoItem
	}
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

	f, class, english, rarity, names := &Found{}, "", false, "", []string(nil)
	for _, l := range parts[0] {
		key, v, ok := strings.Cut(l, ": ")
		switch {
		case ok && (key == "Item Class" || key == "Gegenstandsklasse"):
			class, english = v, key == "Item Class"
		case ok && (key == "Rarity" || key == "Seltenheit"):
			rarity = v
		default:
			names = append(names, l)
		}
	}
	// "You cannot use this item. Its stats will be ignored" stands before the name, which then has a part of its own.
	if len(parts) > 1 && (len(names) > 0 && strings.HasSuffix(names[0], ".") || len(names) == 1 && strings.Contains(names[0], ". ")) {
		names = parts[1]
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
	if english { // a Ruby Charm is no Ruby; the German names do not mix
		bases = slices.DeleteFunc(bases, func(b *Base) bool { return b.Class != class })
	}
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
	hidden, short := false, false
	for _, p := range parts[1:] {
		var now *raw
		headed := false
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
				now, headed = nil, true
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
			// A modifier without a header: runes and enchantments say in brackets what they are, all else has a colon.
			short = short || !headed && f.Level > 0 && strings.ContainsAny(l, "0123456789") && !strings.Contains(l, ":") && !strings.HasSuffix(l, ")") &&
				!allowing.MatchString(l)
			hidden = hidden || strings.HasPrefix(l, "Unidentified") || strings.HasPrefix(l, "Nicht identifiziert")
		}
	}
	switch {
	case len(mods) > 12: // twice as many as an item has: several items in one text, and working that out would not end
		return nil, ErrNoItem
	case hidden:
		return nil, ErrUnknown
	case f.Level == 0:
		return nil, ErrNoItem
	case f.Rarity != Normal && len(mods) == 0 && short:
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

// findBases finds the kinds of items of that name, the longest name first. A magic item's name has its modifiers around
// it, and some of them look like the start of another kind: Heavy + Crown Mace.
func findBases(name string, within bool) []*Base {
	name = " " + strings.TrimSuffix(strings.ToLower(name), " (hochwertig)") + " " // "Superior": the German game has it behind the name
	var fit []string
	for n := range lists().bases {
		if x := " " + n + " "; strings.HasSuffix(name, x) || within && strings.Contains(name, x) { // "Superior …"
			fit = append(fit, n)
		}
	}
	slices.SortFunc(fit, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	if len(fit) > 1 && !within {
		fit = fit[:1]
	}
	var out []*Base
	for _, n := range fit {
		out = append(out, lists().bases[n]...)
	}
	return out
}

// line finds out which modifier a header with its text is.
func (b *Base) line(kind, name string, tier int, text []string, level int) Line {
	l := Line{Tier: tier, Roll: -1}
	suf := strings.Contains(kind, "Suffix")
	is := func(en, de string) bool { return strings.Contains(kind, en) || strings.Contains(kind, de) }
	l.Fractured, l.Dark, l.Made = is("Fractured", "Brüchig"), is("Desecrated", "Entweiht"), is("Crafted", "Angefertigt")
	if strings.HasPrefix(text0(text), "Desecrated ") || strings.HasPrefix(text0(text), "Entweihtes ") {
		l.Dark, l.Hidden, l.Mod, l.Text = true, true, unknown(suf, name), text
		return l
	}
	mine, most, sure := shape(text), 0, false
	own := strings.ToLower(values.ReplaceAllString(strings.Join(text, " "), "$1"))
	for i, m := range lists().mods {
		if m.Suffix != suf || m.Desecrated && !l.Dark {
			continue
		}
		points := 0
		if s := shapes()[i]; m.loose || mine == s[0] || mine == s[1] {
			points += 4
		}
		if name != "" && (strings.EqualFold(m.Name, name) || slices.ContainsFunc(m.NameDe, func(n string) bool { return strings.EqualFold(n, name) })) {
			points += 4
		}
		if points < 4 {
			continue
		}
		both := points == 8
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
		points *= 2 // one hand or two: the same text with other ranges
		if own == strings.ToLower(strings.Join(m.En, " ")) || own == strings.ToLower(strings.Join(m.De, " ")) {
			points++
		}
		if points > most {
			most, l.Mod, sure = points, m, both || points >= 20
		}
	}
	for _, t := range text {
		t, _, _ = strings.Cut(t, " — ")
		l.Text = append(l.Text, ranges.ReplaceAllString(t, "$1"))
	}
	if !sure { // name and text have to agree, or one of them with the kind of item and the tier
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

// shape is a modifier's text without its numbers. The game's own texts have a blank at the start of some lines.
func shape(lines []string) string {
	s := strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
	s = strings.ToLower(numbers.ReplaceAllString(radius.ReplaceAllString(s, ""), "#"))
	s, _, _ = strings.Cut(s, " — ")
	for _, of := range []string{"legacy of ", "vermächtnis "} { // which one it is differs
		if strings.HasPrefix(s, of) {
			return of
		}
	}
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

var within = regexp.MustCompile(`\(-?\d[\d.]*-(-?\d[\d.]*)\)`)

// rolledTo is a value within a range such as "(10-19)", at 0 to 1 of it, written as finely as the range is.
func rolledTo(s string, at float64) string {
	f := within.FindStringSubmatchIndex(s)
	from, to := s[1:f[2]-1], s[f[2]:f[3]]
	a, err1 := strconv.ParseFloat(from, 64)
	b, err2 := strconv.ParseFloat(to, 64)
	if err1 != nil || err2 != nil {
		return s
	}
	digits, unit := 0, 1.0
	for _, x := range []string{from, to} {
		if _, d, ok := strings.Cut(x, "."); ok {
			digits = max(digits, len(d))
		}
	}
	for range digits {
		unit /= 10
	}
	steps := int((b-a)/unit + 0.5)
	return strconv.FormatFloat(a+unit*float64(min(steps, int(at*float64(steps+1)))), 'f', digits, 64)
}
