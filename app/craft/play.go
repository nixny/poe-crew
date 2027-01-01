package craft

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

// Trying things out (nixny, 31.12.): an item that exists in Crew alone, every currency the calculation knows, and before each click the
// chance of everything that can come of it. The rules are the ones of the ways (RULES.md), done to the modifiers themselves.

// Piece is a modifier on the item that is played with.
type Piece struct {
	Have
	Text []string  // as it was copied; nil: from the lists, with Roll
	Roll []float64 // where in each of its ranges its values are, 0 to 1
}

// Play is that item. Well are the modifiers shown at the Well of Souls, one of which has to be taken.
type Play struct {
	*Kit
	Rarity Rarity
	Mods   []Piece
	shift  [2]int // more or fewer places, without what modifiers on it change about them
	Well   []*Mod
	Echo   bool // three others can be shown once
	echoes Tool
}

// Kit is what stays the same while an item is played with.
type Kit struct {
	Item  *Item // it began as this one
	Goals []Goal
	all   []weighed
	best  map[string]int // the highest level of each type
	base  []string
}

type weighed struct {
	*Mod
	w    float64
	fits bool // while nothing on the item adds a tag
}

// Tool is a currency with the omens that are active. Marks are the modifiers that Forgemarks replace.
type Tool struct {
	Do    string   `json:"do"`
	ID    string   `json:"id"`
	Omens []string `json:"omens"`
	Marks []int    `json:"marks"`
}

func NewKit(it *Item, goals []Goal) *Kit {
	k := &Kit{Item: it, Goals: goals, best: map[string]int{}, base: it.Base.Tags}
	for _, m := range it.Base.Of() {
		if m.Level > it.Level || m.Crafted {
			continue
		}
		k.all = append(k.all, weighed{m, Middle.weight(it.Base, m), true})
		if !m.Desecrated {
			k.best[m.Type] = max(k.best[m.Type], m.Level)
		}
	}
	return k
}

// Play is the item as it was copied. text are the lines of it, as many as it has modifiers.
func (k *Kit) Play(lines []Line) *Play {
	p := &Play{Kit: k, Rarity: k.Item.Rarity, shift: k.Item.Base.Shift}
	if s := k.Item.Shift; s != nil {
		own := rooms(k.Item.Mods)
		p.shift = [2]int{s[prefix] - own[prefix], s[suffix] - own[suffix]}
	}
	for i, h := range k.Item.Mods {
		x := Piece{Have: h, Roll: []float64{0.5}}
		if i < len(lines) {
			x.Text = lines[i].Text
		}
		p.Mods = append(p.Mods, x)
	}
	return p
}

// White is a new, plain one.
func (k *Kit) White() *Play { return &Play{Kit: k, shift: k.Item.Base.Shift} }

func (p *Play) clone() *Play {
	q := *p
	q.Mods = slices.Clone(p.Mods)
	return &q
}

// Now is the item for the calculation.
func (p *Play) Now() *Item {
	it := *p.Item
	it.Rarity, it.Mods = p.Rarity, make([]Have, len(p.Mods))
	for i, x := range p.Mods {
		it.Mods[i] = x.Have
	}
	shift := p.places(0)
	it.Shift = &shift
	return &it
}

// places is how many more there are than others of its class have, beside n.
func (p *Play) places(n int) [2]int {
	out := [2]int{p.shift[prefix] + n, p.shift[suffix] + n}
	for i := range p.Mods {
		out[prefix] += p.Mods[i].room[prefix]
		out[suffix] += p.Mods[i].room[suffix]
	}
	return out
}

func (p *Play) slots(r Rarity) [2]int {
	shift := p.places(0)
	return (&Item{Base: p.Item.Base, Shift: &shift}).slots(r)
}

// Room is how many places are free now, and how many there are: a magic item has one each.
func (p *Play) Room() (free, most [2]int) {
	most = p.slots(p.Rarity)
	free = most
	for _, x := range p.Mods {
		free[side(x.Suffix)]--
	}
	return [2]int{max(0, free[0]), max(0, free[1])}, most
}

// Goal is the goal this modifier reaches, below 0: none.
func (k *Kit) Goal(m *Mod) int {
	return slices.IndexFunc(k.Goals, func(g Goal) bool { return g.Reached(m) })
}

func (p *Play) has(goal int) bool {
	return slices.ContainsFunc(p.Mods, func(x Piece) bool { return p.Goals[goal].Reached(x.Mod) })
}

// Done says whether all goals are on it.
func (p *Play) Done() bool {
	return Met(p.Goals, p.has)
}

// ── The currencies ──

// ToolBox are all currencies for this kind of item, in the order they are used in, each with the least item level and the highest.
func (k *Kit) ToolBox() (out []Tool) {
	put := func(do string, l []orb) {
		for _, o := range l {
			out = append(out, Tool{Do: do, ID: o.id})
		}
	}
	put("magic", transmutes)
	put("augment", augments)
	put("regal", regals)
	out = append(out, Tool{Do: "alchemy", ID: idAlchemy})
	put("exalt", exalts)
	put("chaos", chaoses)
	out = append(out, Tool{Do: "annul", ID: idAnnul}, Tool{Do: "fracture", ID: idFracture}, Tool{Do: "divine", ID: idValues})
	for _, e := range k.Item.Base.essences() {
		do := "essence"
		if e.swaps {
			do = "swap"
		}
		if !slices.ContainsFunc(out, func(t Tool) bool { return t.ID == e.id }) {
			out = append(out, Tool{Do: do, ID: e.id})
		}
	}
	put("bone", bones[k.Item.Base.boneKind()])
	put("forge", marks[k.Item.Base.kind()])
	for _, v := range vials {
		if len(k.Item.Base.blood(v.tag)) > 0 {
			out = append(out, Tool{Do: "blood", ID: v.id})
		}
	}
	return out
}

const idValues = cur + "CurrencyModValues"

// OmensFor are the omens that do something for this currency.
func (k *Kit) OmensFor(do string) []string {
	switch do {
	case "exalt":
		return append(omenExalt[:len(omenExalt):len(omenExalt)], idExaltTwo)
	case "chaos":
		return append(omenChaos[:len(omenChaos):len(omenChaos)], idWhittling)
	case "annul":
		return append(omenAnnul[:len(omenAnnul):len(omenAnnul)], omenAnnulDark)
	case "swap":
		return omenEssence[:]
	case "bone":
		out := slices.Clone(omenBone[:])
		if x := k.Item.Base.boneKind(); x == "weapon" || x == "jewellery" {
			for _, lord := range []string{"ulaman_mod", "amanamu_mod", "kurgal_mod"} {
				out = append(out, omenLord[lord])
			}
		}
		return append(out, idEchoes)
	}
	return nil
}

func (t *Tool) with(id string) bool { return slices.Contains(t.Omens, id) }

// side is the one its omens leave: either, if they say nothing about it.
func (t *Tool) side() int {
	for _, id := range t.Omens {
		switch OmenDoes(id) {
		case "prefix":
			return prefix
		case "suffix":
			return suffix
		}
	}
	return either
}

func (t *Tool) lord() string {
	for lord, id := range omenLord {
		if t.with(id) {
			return lord
		}
	}
	return ""
}

func (t *Tool) orb() orb {
	for _, l := range [][]orb{transmutes, augments, regals, exalts, chaoses} {
		if i := slices.IndexFunc(l, func(o orb) bool { return o.id == t.ID }); i >= 0 {
			return l[i]
		}
	}
	for _, m := range []map[string][]orb{bones, marks} {
		for _, l := range m {
			if i := slices.IndexFunc(l, func(o orb) bool { return o.id == t.ID }); i >= 0 {
				return l[i]
			}
		}
	}
	if t.Do == "blood" {
		return orb{t.ID, 65, 0}
	}
	return orb{id: t.ID}
}

func (k *Kit) essence(id string) *essence {
	for _, e := range k.Item.Base.essences() {
		if e.id == id {
			return &e
		}
	}
	return nil
}

// blood are those that a Bloodmark in this place can become.
func (p *Play) blood(t *Tool) []*Mod {
	for _, v := range vials {
		if v.id == t.ID && len(t.Marks) == 1 {
			return slices.DeleteFunc(p.Item.bloodOf(v.tag), func(m *Mod) bool { return p.taken(m, t.Marks[0]) })
		}
	}
	return nil
}

// Uses are the ids of all it uses up.
func (t *Tool) Uses() []string {
	if t.Do == "forge" {
		return slices.Repeat([]string{t.ID}, max(1, len(t.Marks)))
	}
	return append([]string{t.ID}, t.Omens...)
}

// Why is why a currency cannot be used now, "" if it can.
func (p *Play) Why(t Tool) string {
	o, on := t.orb(), t.side()
	free, _ := p.Room()
	loose := func(on int) (n int) {
		for _, x := range p.Mods {
			if !x.Fractured && (on == either || on == side(x.Suffix)) {
				n++
			}
		}
		return n
	}
	room := free[0] + free[1]
	if on != either {
		room = free[on]
	}
	fixed := slices.ContainsFunc(p.Mods, func(x Piece) bool { return x.Fractured })
	switch {
	case p.Item.Stuck != "":
		return "stuck"
	case len(p.Well) > 0:
		return "well"
	case p.Item.Level < o.level:
		return "low"
	case o.most > 0 && p.Item.Level > o.most:
		return "high"
	}
	switch t.Do {
	case "magic":
		if p.Rarity != Normal {
			return "normal"
		}
	case "augment":
		if p.Rarity != Magic {
			return "magic"
		} else if room == 0 {
			return "full"
		}
	case "regal":
		if p.Rarity != Magic {
			return "magic"
		}
	case "alchemy":
		if p.Rarity == Rare {
			return "plain"
		} else if fixed {
			return "fixed"
		}
	case "exalt":
		if p.Rarity != Rare {
			return "rare"
		} else if room == 0 {
			return "full"
		} else if t.with(idExaltTwo) && room < 2 {
			return "two"
		}
	case "chaos", "annul", "divine":
		if t.Do != "chaos" && p.Rarity == Normal || t.Do == "chaos" && p.Rarity != Rare {
			return map[bool]string{true: "rare", false: "empty"}[t.Do == "chaos"]
		} else if t.with(omenAnnulDark) {
			if !slices.ContainsFunc(p.Mods, func(x Piece) bool { return x.dark() && !x.Fractured }) {
				return "nodark"
			}
		} else if loose(on) == 0 {
			return "empty"
		}
	case "fracture":
		n := 0
		for _, x := range p.Mods {
			if !x.dark() {
				n++
			}
		}
		if p.Rarity != Rare {
			return "rare"
		} else if fixed {
			return "fixed"
		} else if n < 4 {
			return "four"
		}
	case "essence", "swap":
		e := p.essence(t.ID)
		if want := map[bool]Rarity{true: Rare, false: Magic}[t.Do == "swap"]; e == nil || p.Rarity != want {
			return map[bool]string{true: "rare", false: "magic"}[t.Do == "swap"]
		}
		if slices.ContainsFunc(p.Mods, func(x Piece) bool { return x.Made }) {
			return "made"
		} else if e.locks && fixed {
			return "fixed"
		}
		may := p.open(e)
		if len(may) == 0 {
			return "group"
		}
		for _, m := range may {
			x := side(m.Suffix)
			if m.Level > p.Item.Level {
				return "low"
			}
			if t.Do == "swap" && free[x] == 0 {
				if on != either && on != x {
					return "side"
				} else if loose(x) == 0 {
					return "empty"
				}
			} else if t.Do == "swap" && loose(on) == 0 {
				return "empty"
			} else if t.Do == "essence" && p.slots(Rare)[x] <= p.count(x) {
				return "full"
			}
		}
	case "bone":
		if p.Rarity != Rare {
			return "rare"
		} else if slices.ContainsFunc(p.Mods, func(x Piece) bool { return x.dark() }) {
			return "dark"
		} else if room == 0 && loose(on) == 0 {
			return "empty"
		}
	case "forge", "blood":
		if p.Rarity != Rare {
			return "rare"
		} else if fixed {
			return "fixed"
		}
		for i, m := range t.Marks {
			if m < 0 || m >= len(p.Mods) || slices.Contains(t.Marks[:i], m) || p.Mods[m].Made || p.Mods[m].dark() {
				return "mark"
			}
		}
		if len(t.Marks) == 0 || t.Do == "blood" && (len(t.Marks) > 1 || !p.Mods[t.Marks[0]].Suffix) {
			return "mark"
		}
	default:
		return "stuck"
	}
	return ""
}

// open are those of an essence whose group is not on the item yet. Of several the others can still come (assumed).
func (p *Play) open(e *essence) (out []*Mod) {
	for _, m := range e.mods {
		if !slices.ContainsFunc(p.Mods, func(o Piece) bool { return o.shares(m) }) {
			out = append(out, m)
		}
	}
	return out
}

func (x *Piece) dark() bool { return x.Dark || x.Desecrated }

func (p *Play) count(x int) (n int) {
	for _, m := range p.Mods {
		if side(m.Suffix) == x {
			n++
		}
	}
	return n
}

// ── What can come ──

// Come is a modifier that can come, with its chance.
type Come struct {
	*Mod
	P float64
}

// pool is what an ordinary currency can add now, with the weights of the middle guess. without: a modifier of the item that is gone by
// then, below 0: none; most: the places there are.
func (p *Play) pool(least, on, without int, most [2]int, put func(m *Mod, w float64)) {
	var tags []string
	for i, x := range p.Mods {
		if i == without {
			continue
		}
		most[side(x.Suffix)]--
		if len(x.adds) > 0 {
			if tags == nil {
				tags = slices.Clone(p.base)
			}
			tags = append(tags, x.adds...)
		}
	}
	for _, m := range p.all {
		if x := side(m.Suffix); m.Desecrated || most[x] <= 0 || on != either && on != x || m.Level < least && !(p.best[m.Type] < least && m.Level == p.best[m.Type]) ||
			p.taken(m.Mod, without) || tags != nil && !m.Mod.fits(tags) {
			continue
		}
		put(m.Mod, m.w)
	}
}

func (p *Play) taken(m *Mod, without int) bool {
	for i, x := range p.Mods {
		if i != without && x.shares(m) {
			return true
		}
	}
	return false
}

// darkPool are the exclusive modifiers of the Well of Souls for one side.
func (p *Play) darkPool(x int, lord string, put func(m *Mod, w float64)) {
	for _, m := range p.all {
		if m.Desecrated && side(m.Suffix) == x && (lord == "" || slices.Contains(m.Tags, lord)) && !p.taken(m.Mod, -1) {
			put(m.Mod, m.w)
		}
	}
}

// gone is how likely each modifier goes, nil: none does. comes is what an essence is about to add.
func (p *Play) gone(t *Tool, comes *Mod) []float64 {
	on := t.side()
	free, _ := p.Room()
	switch t.Do {
	case "swap":
		if x := side(comes.Suffix); free[x] == 0 { // on a full side it is one of that side
			on = x
		}
	case "bone":
		if on == either && free[0]+free[1] > 0 || on != either && free[on] > 0 {
			return nil
		}
	case "chaos", "annul":
	case "forge", "blood":
		out := make([]float64, len(p.Mods))
		for _, i := range t.Marks {
			out[i] = 1
		}
		return out
	default:
		return nil
	}
	low, n := math.MaxInt, 0.0
	may := func(i int) bool {
		x := &p.Mods[i]
		return !x.Fractured && (on == either || on == side(x.Suffix)) && (!t.with(omenAnnulDark) || x.dark())
	}
	if t.with(idWhittling) {
		for i, x := range p.Mods {
			if may(i) {
				low = min(low, x.Level)
			}
		}
	}
	out := make([]float64, len(p.Mods))
	for i, x := range p.Mods {
		if may(i) && x.Level <= low {
			out[i] = 1
			n++
		}
	}
	for i := range out {
		out[i] /= max(n, 1)
	}
	return out
}

// Odds is what a click can do.
type Odds struct {
	Gone  []float64 // for each modifier on the item, the chance that it goes
	Fixed []float64 // that it is fractured
	Come  []Come    // what can come, the likeliest last tier or not: in the order of the lists; the chance is of one throw
	Times int       // how many throws one click is
	Shown bool      // three are shown at the Well of Souls: the chances are those of being among them
	Hit   float64   // the chance that a missing goal comes
	Lose  float64   // that one goes that is there
}

// Odds works them out; the currency can be used (Why).
func (p *Play) Odds(t Tool) *Odds {
	o := &Odds{Times: 1}
	if t.Do != "swap" {
		o.Gone = p.gone(&t, nil)
	} else {
		o.Gone = make([]float64, len(p.Mods))
		mods := p.open(p.essence(t.ID))
		for _, m := range mods {
			for i, c := range p.gone(&t, m) {
				o.Gone[i] += c / float64(len(mods))
			}
		}
	}
	for i, c := range o.Gone {
		if g := p.Goal(p.Mods[i].Mod); g >= 0 {
			o.Lose += c
		}
	}
	o.Lose = min(o.Lose, 1)
	come := map[*Mod]float64{}
	missing := func(m *Mod) bool { g := p.Goal(m); return g >= 0 && !p.has(g) }
	least, on := t.orb().level, t.side()
	_, most := p.Room()
	one := func(p *Play, without int, most [2]int, share float64) (hit float64) {
		all := 0.0
		p.pool(least, on, without, most, func(_ *Mod, w float64) { all += w })
		p.pool(least, on, without, most, func(m *Mod, w float64) {
			come[m] += share * w / all
			if missing(m) {
				hit += share * w / all
			}
		})
		return hit
	}
	switch t.Do {
	case "magic":
		o.Hit = one(p, -1, p.slots(Magic), 1)
	case "regal":
		o.Hit = one(p, -1, p.slots(Rare), 1)
	case "augment":
		o.Hit = one(p, -1, most, 1)
	case "exalt":
		o.Hit = one(p, -1, most, 1)
		if t.with(idExaltTwo) {
			o.Times = 2
			first := make([]Come, 0, len(come))
			for _, m := range p.all { // in the order of the lists, so that it is the same each time
				if c := come[m.Mod]; c > 0 {
					first = append(first, Come{m.Mod, c})
				}
			}
			for _, x := range first {
				if missing(x.Mod) {
					continue
				}
				q := p.clone()
				q.Mods = append(q.Mods, Piece{Have: Have{Mod: x.Mod}})
				hit, all := 0.0, 0.0
				q.pool(least, on, -1, most, func(m *Mod, w float64) {
					if all += w; missing(m) {
						hit += w
					}
				})
				if all > 0 {
					o.Hit += x.P * hit / all
				}
			}
		}
	case "alchemy":
		o.Times = 4
		q := p.White()
		o.Gone = make([]float64, len(p.Mods))
		for i, x := range p.Mods {
			o.Gone[i] = 1
			if p.Goal(x.Mod) >= 0 {
				o.Lose = 1
			}
		}
		missing = func(m *Mod) bool { return p.Goal(m) >= 0 }
		one(q, -1, q.slots(Rare), 1)
		if len(p.Goals) > 0 {
			white := q.Now()
			white.Rarity = Rare
			b := newBench(white, p.Goals, Middle)
			d := spread{b.see(white): 1}
			for range 4 {
				d = d.then(func(s situation) spread { return b.add(s, b.from(0), either) })
			}
			for _, s := range d.sorted() {
				if slices.ContainsFunc(s.goal[:], has) {
					o.Hit += d[s]
				}
			}
		}
	case "chaos":
		on = either // the omens say what goes; what comes finds its own place
		for i, c := range o.Gone {
			if c > 0 {
				o.Hit += one(p, i, most, c)
			}
		}
	case "essence", "swap":
		mods := p.open(p.essence(t.ID))
		for _, m := range mods {
			come[m] += 1 / float64(len(mods))
			if missing(m) {
				o.Hit += 1 / float64(len(mods))
			}
		}
	case "blood":
		mods := p.blood(&t)
		for _, m := range mods {
			come[m] = 1 / float64(len(mods))
			if missing(m) {
				o.Hit += 1 / float64(len(mods))
			}
			if come[m] > 0 {
				o.Come = append(o.Come, Come{m, come[m]})
				delete(come, m)
			}
		}
	case "fracture":
		o.Fixed = make([]float64, len(p.Mods))
		n := 0.0
		for _, x := range p.Mods {
			if !x.dark() {
				n++
			}
		}
		for i, x := range p.Mods {
			if !x.dark() {
				o.Fixed[i] = 1 / n
			}
		}
	case "bone":
		o.Shown = true
		p.shownOdds(&t, come, o, missing)
	case "forge":
		o.Times = len(t.Marks)
		q, miss := p.clone(), 1.0
		sides := [2]int{}
		for _, i := range t.Marks {
			sides[side(p.Mods[i].Suffix)]++
		}
		q.Mods = nil
		for i, x := range p.Mods {
			if !slices.Contains(t.Marks, i) {
				q.Mods = append(q.Mods, x)
			}
		}
		for x, n := range sides {
			if n > 0 {
				on = x
				hit := one(q, -1, most, float64(n)/float64(len(t.Marks)))
				miss *= math.Pow(1-hit*float64(len(t.Marks))/float64(n), float64(n))
			}
		}
		o.Hit = 1 - miss
	}
	for _, m := range p.all {
		if c := come[m.Mod]; c > 0 {
			o.Come = append(o.Come, Come{m.Mod, c})
			delete(come, m.Mod)
		}
	}
	for _, e := range p.Item.Base.essences() {
		for _, m := range e.mods {
			if c := come[m]; c > 0 {
				o.Come = append(o.Come, Come{m, c})
				delete(come, m)
			}
		}
	}
	return o
}

// shownOdds: a bone settles on a side, and then three are shown, one of them an exclusive one if there are any.
func (p *Play) shownOdds(t *Tool, come map[*Mod]float64, o *Odds, missing func(*Mod) bool) {
	least, lord, on := t.orb().level, t.lord(), t.side()
	_, most := p.Room()
	rows := []struct {
		without int
		share   float64
	}{{-1, 1}}
	if o.Gone != nil {
		rows = rows[:0]
		for i, c := range o.Gone {
			if c > 0 {
				rows = append(rows, struct {
					without int
					share   float64
				}{i, c})
			}
		}
	}
	for _, r := range rows {
		q := p.clone()
		if r.without >= 0 {
			q.Mods = slices.Delete(q.Mods, r.without, r.without+1)
		}
		var sum [2]float64
		q.pool(least, on, -1, most, func(m *Mod, w float64) { sum[side(m.Suffix)] += w })
		for x := range 2 {
			share := r.share * sum[x] / (sum[0] + sum[1])
			if !(share > 0) {
				continue
			}
			dark, looks, miss := 0.0, 3.0, 1.0
			q.darkPool(x, lord, func(_ *Mod, w float64) { dark += w })
			if dark > 0 {
				looks, miss = 2, 0
				q.darkPool(x, lord, func(m *Mod, w float64) {
					come[m] += share * w / dark
					if !missing(m) {
						miss += w / dark
					}
				})
			}
			hit := 0.0
			q.pool(least, x, -1, most, func(m *Mod, w float64) {
				come[m] += share * (1 - math.Pow(1-w/sum[x], looks))
				if missing(m) {
					hit += w / sum[x]
				}
			})
			miss *= math.Pow(1-hit, looks)
			if t.with(idEchoes) {
				miss *= miss
			}
			o.Hit += share * (1 - miss)
		}
	}
}

// ── A click ──

// Change is what a click has done.
type Change struct {
	Gone, Come, Fixed []Piece
}

func (p *Play) roll(r *rand.Rand, h Have) Piece {
	x := Piece{Have: h}
	for range max(1, len(h.Values)) {
		x.Roll = append(x.Roll, r.Float64())
	}
	return x
}

func pick(r *rand.Rand, chances []float64) int {
	x := r.Float64()
	last := -1
	for i, c := range chances {
		if c > 0 {
			if last = i; x < c {
				return i
			}
			x -= c
		}
	}
	return last
}

// throwOne picks a modifier of the pool, nil: there is none.
func (p *Play) throwOne(r *rand.Rand, least, on int, most [2]int) (out *Mod) {
	all := 0.0
	p.pool(least, on, -1, most, func(m *Mod, w float64) { // one pass: each new one takes the place with its share
		if all += w; r.Float64()*all < w {
			out = m
		}
	})
	return out
}

// Use is a click. The item it is done to stays as it is; what comes back is the one after it.
func (p *Play) Use(r *rand.Rand, t Tool) (*Play, Change) {
	q, c := p.clone(), Change{}
	least, on := t.orb().level, t.side()
	var comes *Mod
	if e := p.essence(t.ID); e != nil {
		if may := p.open(e); len(may) > 0 {
			comes = may[r.IntN(len(may))]
		}
	}
	if i := pick(r, p.gone(&t, comes)); i >= 0 && t.Do != "forge" {
		c.Gone = append(c.Gone, q.Mods[i])
		q.Mods = slices.Delete(q.Mods, i, i+1)
	}
	add := func(times, on int, h Have) {
		for range times {
			if m := q.throwOne(r, least, on, q.slots(q.Rarity)); m != nil {
				h.Mod = m
				x := q.roll(r, h)
				q.Mods, c.Come = append(q.Mods, x), append(c.Come, x)
			}
		}
	}
	switch t.Do {
	case "new":
		return p.White(), Change{Gone: p.Mods}
	case "magic":
		q.Rarity = Magic
		add(1, either, Have{})
	case "augment":
		add(1, either, Have{})
	case "regal":
		q.Rarity = Rare
		add(1, either, Have{})
	case "alchemy":
		c.Gone = q.Mods
		q.Rarity, q.Mods = Rare, nil
		add(4, either, Have{})
	case "exalt":
		add(1, on, Have{})
		if t.with(idExaltTwo) {
			add(1, on, Have{})
		}
	case "chaos":
		add(1, either, Have{})
	case "divine":
		for i, x := range q.Mods {
			if !x.Fractured {
				q.Mods[i] = q.roll(r, x.Have)
				c.Come = append(c.Come, q.Mods[i])
			}
		}
	case "fracture":
		i := pick(r, p.Odds(t).Fixed)
		q.Mods[i].Fractured = true
		c.Fixed = append(c.Fixed, q.Mods[i])
	case "essence", "swap":
		q.Rarity = Rare
		e := p.essence(t.ID)
		x := q.roll(r, Have{Mod: comes, Made: true, Fractured: e.locks})
		q.Mods, c.Come = append(q.Mods, x), append(c.Come, x)
	case "bone":
		q.Echo, q.echoes = t.with(idEchoes), t
		q.show(r)
	case "blood": // what was there has gone above
		if may := p.blood(&t); len(may) > 0 {
			x := q.roll(r, Have{Mod: may[r.IntN(len(may))], Fractured: true})
			q.Mods, c.Come = append(q.Mods, x), append(c.Come, x)
		}
	case "forge":
		q.Mods = nil
		sides := []int{}
		for i, x := range p.Mods {
			if slices.Contains(t.Marks, i) {
				c.Gone, sides = append(c.Gone, x), append(sides, side(x.Suffix))
			} else {
				q.Mods = append(q.Mods, x)
			}
		}
		for _, x := range sides {
			add(1, x, Have{Fractured: true})
		}
	}
	return q, c
}

// show opens the Well of Souls.
func (p *Play) show(r *rand.Rand) {
	least, on := p.echoes.orb().level, p.echoes.side()
	_, most := p.Room()
	if len(p.Well) > 0 { // three others: on the same side
		on = side(p.Well[0].Suffix)
	} else if m := p.throwOne(r, least, on, most); m != nil {
		on = side(m.Suffix)
	}
	p.Well = nil
	all := 0.0
	var exclusive *Mod
	p.darkPool(on, p.echoes.lord(), func(m *Mod, w float64) {
		if all += w; r.Float64()*all < w {
			exclusive = m
		}
	})
	if exclusive != nil {
		p.Well = append(p.Well, exclusive)
	}
	for tries := 0; len(p.Well) < 3 && tries < 50; tries++ {
		if m := p.throwOne(r, least, on, most); m != nil && !slices.Contains(p.Well, m) {
			p.Well = append(p.Well, m)
		}
	}
}

// Take takes one of those shown at the Well of Souls.
func (p *Play) Take(r *rand.Rand, i int) (*Play, Change) {
	q := p.clone()
	x := q.roll(r, Have{Mod: p.Well[i], Dark: true})
	q.Mods, q.Well, q.Echo = append(q.Mods, x), nil, false
	return q, Change{Come: []Piece{x}}
}

// Others has three others shown.
func (p *Play) Others(r *rand.Rand) *Play {
	q := p.clone()
	q.Echo = false
	q.show(r)
	return q
}

// ── Crew's way ──

// Guide follows a way the calculation has found, and knows for each state of the item what is still to be paid on average.
type Guide struct {
	p    *plan
	pick []int
	left []float64
	dead []float64 // the chance that it ends where nothing leads on
}

// Guide is the way itself, for an item that is played with.
func (w *Way) Guide() *Guide {
	if w.plan == nil || w.Works < 0.995 {
		return nil
	}
	g := &Guide{w.plan, w.pick, make([]float64, len(w.plan.opts)), make([]float64, len(w.plan.opts))}
	for i := range g.dead {
		if !g.p.done[i] && g.pick[i] == giveUp {
			g.dead[i] = 1
		}
	}
	g.p.evaluate(g.left, g.pick, math.Inf(1), price)
	g.p.evaluate(g.dead, g.pick, 1, func(*Step) float64 { return 0 })
	return g
}

func (g *Guide) at(p *Play, first bool) (int, bool) {
	if first {
		return 0, true
	}
	i, ok := g.p.index[g.p.see(p.Now())]
	return i, ok
}

// At is what is still to be paid on average, and what to do next. first: the item is still as it was copied.
func (g *Guide) At(p *Play, first bool) (left float64, next *Tool, ok bool) {
	i, ok := g.at(p, first)
	if !ok || len(p.Well) > 0 || !g.p.done[i] && g.pick[i] == giveUp {
		return 0, nil, false
	}
	if g.p.done[i] {
		return 0, nil, true
	}
	return g.left[i], p.toolOf(g.p.opts[i][g.pick[i]].step), true
}

// Rank is a click, and what the way to the goals costs on average if it begins with this one and goes on as Crew would.
type Rank struct {
	Tool
	Price, Cost float64
	Hit, Lose   float64
	Dead        float64 // the chance that it ends where nothing leads on
	Own         bool    // the one this way takes: it can cost a little more than the cheapest, for fewer clicks
}

// Ranks compares everything that can be clicked now, the cheapest way first (nixny, 31.12.: one is to learn how crafting works, not
// just to be told).
func (g *Guide) Ranks(p *Play, first bool) (out []Rank) {
	i, ok := g.at(p, first)
	if !ok || len(p.Well) > 0 || g.p.done[i] || i >= len(g.left) {
		return nil
	}
	var own []string
	if g.pick[i] != giveUp {
		t := p.toolOf(g.p.opts[i][g.pick[i]].step)
		own = append(t.Uses(), t.Do)
		slices.Sort(own)
	}
	s := g.p.at[i]
	for _, d := range g.p.other[Middle] {
		to := g.p.after(d, s)
		if len(to) == 0 {
			continue
		}
		x, same := Rank{Tool: *p.toolOf(d.step), Price: d.step.Price, Cost: d.step.Price}, 0.0
		for _, o := range to {
			if o.to >= len(g.left) {
				same = 1
				break
			}
			if g.p.lost(i, o.to) {
				x.Lose += o.p
			}
			if g.p.closer(i, o.to) && !g.p.lost(i, o.to) {
				x.Hit += o.p
			}
			x.Dead += o.p * g.dead[o.to]
			if x.Cost += o.p * g.left[o.to]; o.to == i {
				same += o.p
			}
		}
		if same > 0.999 { // nothing comes of it
			continue
		}
		uses := append(x.Uses(), x.Do)
		slices.Sort(uses)
		x.Own = slices.Equal(uses, own)
		if x.Dead < 0.01 { // what cannot be known that finely is not worth a word
			x.Dead = 0
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b Rank) int {
		return cmp.Or(cmp.Compare(a.Dead, b.Dead), cmp.Compare(a.Cost, b.Cost))
	})
	return out
}

func (p *Play) toolOf(s *Step) *Tool {
	t := &Tool{Do: s.Do}
	switch s.Do {
	case "new":
		return t
	case "blood": // one suffix, what is in the way of a goal first
		t.ID = s.Uses[0]
		for i, x := range p.Mods {
			if x.Suffix && p.Goal(x.Mod) < 0 && !x.Made && !x.dark() && !x.Fractured {
				if in := slices.ContainsFunc(p.Goals, func(g Goal) bool { return g.Mod.shares(x.Mod) }); in || t.Marks == nil {
					if t.Marks = []int{i}; in {
						break
					}
				}
			}
		}
		return t
	case "forge": // all that are unwanted at once
		t.ID = s.Uses[0]
		for i, x := range p.Mods {
			if p.Goal(x.Mod) < 0 && !x.Made && !x.dark() {
				t.Marks = append(t.Marks, i)
			}
		}
		return t
	}
	t.ID, t.Omens = s.Uses[0], s.Uses[1:]
	return t
}

// best is which of those at the Well of Souls to take, as the page says it: a missing goal, else one that is in no goal's way (that it can
// be cheaper to take one that is, and to have everything else fractured then, is left out), and of these what leaves the least to pay.
func (g *Guide) best(p *Play, r *rand.Rand) (int, bool) {
	at, least, bars := 0, math.Inf(1), math.MaxInt
	for i, m := range p.Well {
		if k := p.Goal(m); k >= 0 && !p.has(k) {
			return i, true
		}
		q, _ := p.Take(r, i)
		s, n := g.p.see(q.Now()), 0
		for _, x := range s.goal {
			if x != missing && !has(x) {
				n++
			}
		}
		if k, ok := g.p.index[s]; ok && (n < bars || n == bars && g.left[k] < least) {
			at, least, bars = i, g.left[k], n
		}
	}
	return at, false
}

// Tries is what came of playing a way to its end many times.
type Tries struct {
	Costs  []float64 // of each, the lowest first
	Clicks float64   // on average
	Most   int       // clicks of the longest
	Lost   int       // left out: they got to something the calculation does not know
}

func (t *Tries) Mean() (m float64) {
	for _, c := range t.Costs {
		m += c / float64(len(t.Costs))
	}
	return m
}

const triesAtOnce = 25

// Run plays the way from this item on, n times or for as long as there is time. A round is always finished, else the long ones would
// be left out and all looked cheaper than it is.
func (g *Guide) Run(p *Play, first bool, n int, time_ time.Duration, seed uint64) *Tries {
	out, end := &Tries{}, time.Now().Add(time_)
	var mu sync.Mutex
	var all together
	var round int
	clicks := 0
	for range 4 {
		all.run(func() {
			for {
				mu.Lock()
				k := round
				if k*triesAtOnce >= n || k > 0 && time.Now().After(end) {
					mu.Unlock()
					return
				}
				round++
				mu.Unlock()
				r := rand.New(rand.NewPCG(seed, uint64(k)))
				costs, sum, most, lost := []float64{}, 0, 0, 0
				for range min(triesAtOnce, n-k*triesAtOnce) {
					if cost, c, ok := g.once(p, first, r); ok {
						costs, sum, most = append(costs, cost), sum+c, max(most, c)
					} else {
						lost++
					}
				}
				mu.Lock()
				out.Costs, clicks, out.Most, out.Lost = append(out.Costs, costs...), clicks+sum, max(out.Most, most), out.Lost+lost
				mu.Unlock()
			}
		})
	}
	all.wait()
	slices.Sort(out.Costs)
	out.Clicks = float64(clicks) / float64(max(1, len(out.Costs)))
	return out
}

func (g *Guide) once(p *Play, first bool, r *rand.Rand) (cost float64, clicks int, ok bool) {
	for ; clicks < runSteps/20; clicks++ {
		i, ok := g.at(p, first)
		if !ok || !g.p.done[i] && g.pick[i] == giveUp {
			return 0, 0, false
		}
		if first = false; g.p.done[i] {
			return cost, clicks, true
		}
		s := g.p.opts[i][g.pick[i]].step
		cost += s.Price
		t := p.toolOf(s)
		if t.Do != "new" && p.Why(*t) != "" {
			return 0, 0, false
		}
		p, _ = p.Use(r, *t)
		if len(p.Well) > 0 {
			k, hit := g.best(p, r)
			if !hit && p.Echo {
				p = p.Others(r)
				k, _ = g.best(p, r)
			}
			p, _ = p.Take(r, k)
		}
	}
	return 0, 0, false
}

// Words are the lines of a modifier with its values, in one language.
func (x *Piece) Words(de bool) string {
	if x.Text != nil {
		return strings.Join(x.Text, ", ")
	}
	text := x.En
	if de && len(x.De) > 0 {
		text = x.De
	}
	n := -1
	return within.ReplaceAllStringFunc(strings.Join(text, ", "), func(s string) string {
		if n++; len(x.Roll) == 0 {
			return s
		}
		return rolledTo(s, x.Roll[n%len(x.Roll)])
	})
}
