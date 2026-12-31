package craft

import "slices"

// Rarity of an item, as far as crafting cares.
type Rarity int

const (
	Normal Rarity = iota
	Magic
	Rare
)

// Have is a modifier an item has.
type Have struct {
	*Mod
	Fractured bool // locked in place
	Made      bool // crafted: from an essence, an alloy or the like
	Dark      bool // from the Well of Souls
	Hidden    bool // and not revealed there yet
}

// Item is what the calculation knows of an item.
type Item struct {
	Base   *Base
	Level  int
	Rarity Rarity
	Mods   []Have
	Shift  *[2]int // more or fewer prefixes and suffixes, if the item itself says so; nil: as its kind has
	Stuck  string  // why it cannot be crafted any more: "corrupted", "mirrored", "sanctified"
}

// slots is how many prefixes and suffixes the item can have when it is of this rarity.
func (it *Item) slots(r Rarity) [2]int {
	n, more := 3, it.Base.Shift
	if it.Shift != nil {
		more = *it.Shift
	}
	switch {
	case r == Normal:
		return [2]int{}
	case r == Magic:
		n = 1
	case it.Base.Class == "Jewels":
		n = 2
	}
	return [2]int{max(0, n+more[prefix]), max(0, n+more[suffix])}
}

// Slots is how many prefixes and suffixes a rare item of this kind has: three each, a jewel two.
func (it *Item) Slots() [2]int { return it.slots(Rare) }

// Fractured says whether something on it is locked in place.
func (it *Item) Fractured() bool {
	return slices.ContainsFunc(it.Mods, func(h Have) bool { return h.Fractured })
}

// Free is how many more prefixes and suffixes a rare item of this kind can take.
func (it *Item) Free() (pre, suf int) {
	n := it.slots(Rare)
	for _, h := range it.Mods {
		n[side(h.Suffix)]--
	}
	return max(n[prefix], 0), max(n[suffix], 0)
}

func (it *Item) tags() []string {
	t := slices.Clone(it.Base.Tags)
	for _, h := range it.Mods {
		t = append(t, h.adds...)
	}
	return t
}

// Open are the modifiers a random one could be right now: the item's level is high enough, no other of their group is
// on it, and a place is free (on a rare item; a magic one can still become rare).
func (it *Item) Open() []*Mod {
	p, s := it.Free()
	tags := it.tags()
	var out []*Mod
	for _, m := range lists().mods {
		if m.Desecrated || m.Crafted || m.Level > it.Level || m.Suffix && s == 0 || !m.Suffix && p == 0 || !m.fits(tags) ||
			slices.ContainsFunc(it.Mods, func(h Have) bool { return h.shares(m) }) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Choice is a modifier the player can wish for, with all its tiers on this kind of item, the best first.
type Choice struct {
	Tiers []*Mod
	Why   string // why not: "level" (the item's level is too low for all of them), "fixed" (something fractured is in the way), "bone" (no bone for this kind)
}

// Choices are all modifiers this kind of item can have, also those that only come from the Well of Souls or an essence.
func (it *Item) Choices() []Choice {
	mods := it.Base.Of()
	for _, e := range it.Base.essences() {
		mods = append(mods, e.mods...)
	}
	fixed := [2]int{}
	for _, h := range it.Mods {
		if h.Fractured {
			fixed[side(h.Suffix)]++
		}
	}
	seen, most := map[*Mod]bool{}, it.slots(Rare)
	var out []Choice
	for _, m := range mods {
		if seen[m] || !it.Base.Can(m) { // Bloodmarks are left out: RULES.md
			continue
		}
		c := Choice{Tiers: it.Base.Tiers(m)}
		if len(c.Tiers) == 0 { // from an essence
			c.Tiers = []*Mod{m}
		}
		for _, t := range c.Tiers {
			seen[t] = true
		}
		there := slices.ContainsFunc(it.Mods, func(h Have) bool { return h.Fractured && slices.Contains(c.Tiers, h.Mod) })
		switch {
		case !there && (fixed[side(m.Suffix)] >= most[side(m.Suffix)] ||
			slices.ContainsFunc(it.Mods, func(h Have) bool { return h.Fractured && h.shares(m) })):
			c.Why = "fixed"
		case c.Tiers[len(c.Tiers)-1].Level > it.Level:
			c.Why = "level"
		case m.Desecrated && len(bones[it.Base.boneKind()]) == 0:
			c.Why = "bone"
		}
		out = append(out, c)
	}
	return out
}

// Guess is an assumption about how often each tier comes up. The game does not say: in its files a modifier can be on an
// item or it cannot, and Grinding Gear Games has only published changes ("50% more often", 1.0.1), never the chances.
//
// Counting every tier the same comes close for most: in Path of Exile 1, whose files do have the numbers, most tiers of a
// modifier are equally likely, and only the best ones sometimes are much rarer, above all on weapons. 217 Chaos Orbs that
// players counted in Path of Exile 2 say the same: the best tier came 21 times where 30 were to be expected, the second
// 30 and the third 32 times. So all is counted the same but for the two best tiers, and there are three answers.
type Guess int

const (
	Even    Guess = iota // the best tiers are as frequent as any
	Middle               // what is likely; all ways are chosen with it
	Careful              // the best tiers are rare
)

func (g Guess) weight(b *Base, m *Mod) float64 {
	tiers := b.Tiers(m)
	if g == Even || len(tiers) < 3 || m.Level < tiers[1].Level {
		return 1
	}
	best := m.Level >= tiers[0].Level
	switch {
	case g == Middle && b.weapon():
		return 0.5
	case g == Middle && best:
		return 0.7
	case g == Middle:
		return 1
	case b.weapon():
		return 0.15
	}
	return 0.3
}

// Chance is the estimated chance that a random modifier added now is one of the wanted ones.
func (it *Item) Chance(g Guess, wanted func(*Mod) bool) float64 {
	hit, all := 0.0, 0.0
	for _, m := range it.Open() {
		w := 1.0
		if wanted(m) {
			w = g.weight(it.Base, m)
			hit += w
		}
		all += w
	}
	if all == 0 {
		return 0
	}
	return hit / all
}

// InTheWay tells for each line whether it keeps a goal from coming: it is of the same group as a missing one (a lower tier
// of it), or the goals of its side need the place it takes.
func (f *Found) InTheWay(goals []Goal) []bool {
	out := make([]bool, len(f.Lines))
	room, missing := f.slots(Rare), []*Mod{}
	for _, g := range goals {
		room[side(g.Mod.Suffix)]--
		if !slices.ContainsFunc(f.Mods, func(h Have) bool { return !h.Hidden && g.Reached(h.Mod) }) {
			missing = append(missing, g.Mod)
		}
	}
	for i, l := range f.Lines {
		switch {
		case !l.Hidden && slices.ContainsFunc(goals, func(g Goal) bool { return g.Reached(l.Mod) }):
		case !l.Hidden && slices.ContainsFunc(missing, l.shares):
			out[i] = true // its place is the goal's
		default:
			room[side(l.Suffix)]--
		}
	}
	for i, l := range f.Lines {
		if room[side(l.Suffix)] < 0 && (l.Hidden || !slices.ContainsFunc(goals, func(g Goal) bool { return g.Reached(l.Mod) })) {
			out[i] = true
		}
	}
	return out
}
