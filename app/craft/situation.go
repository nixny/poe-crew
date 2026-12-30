package craft

import (
	"math"
	"slices"
)

// Goal is a wanted modifier: this one, in the tier that needs Level or in a better one.
type Goal struct {
	Mod *Mod // the least tier that is good enough
}

func (g *Goal) reached(m *Mod) bool {
	return m.Type == g.Mod.Type && m.Suffix == g.Mod.Suffix && m.Desecrated == g.Mod.Desecrated && m.Level >= g.Mod.Level
}

const maxGoals = 6

// What stands in a goal's place.
const (
	missing = iota
	there
	blocked // by a lower tier, or by another modifier of its group, or by one that keeps it away
	thereLocked
	blockedLocked // the same, fractured: nothing can take it away
	across        // blocked by one that stands on the other side
	along         // blocked by the same modifier as another goal, which has the place
	acrossLocked
)

const locked = thereLocked - there // from a state to the same one, fractured

const fast = 15

const (
	prefix = iota
	suffix
	either
)

// situation is an item as the calculation sees it. Which modifier exactly takes an unwanted place does not matter, only
// that it does; that keeps the number of situations small enough to weigh them all.
type situation struct {
	rarity uint8
	goal   [maxGoals]uint8
	junk   [2]uint8 // unwanted prefixes and suffixes
	locked [2]uint8 // the same, fractured
	// The desecrated modifier (an item has one at most) and the crafted one: 0 none, 1 an unwanted prefix, 2 an unwanted
	// suffix, 3+i goal i, fast one that is fractured and nobody asked for.
	desecrated, crafted uint8
}

// key is the situation as one number, for an order that is always the same.
func (s *situation) key() (k uint64) {
	for _, x := range s.goal {
		k = k<<3 | uint64(x)
	}
	for _, x := range [...]uint8{s.junk[0], s.junk[1], s.locked[0], s.locked[1], s.desecrated, s.crafted, s.rarity} {
		k = k<<4 | uint64(x)
	}
	return k
}

// levels are the weights of what can be added when only modifiers from a level on may come.
type levels struct {
	want  [maxGoals]float64
	block []blocker
	junk  [2]float64 // everything that is neither, by side
	one   [2]float64 // the part of it that a single unwanted modifier takes out, by being there
}

// blocker is all unwanted modifiers that stand in the way of the same goals.
type blocker struct {
	share, bar goalSet // goals of its group; goals that it keeps away by a tag
	side       int
	w          float64
}

type goalSet uint8

func (g goalSet) has(i int) bool { return g>>i&1 > 0 }

// bench is what the item and the goals are, for a whole calculation.
type bench struct {
	base  *Base
	most  [3][2]int // prefixes and suffixes, by rarity
	level int
	guess Guess
	goals []Goal
	pool  []*Mod
	byMin map[int]*levels
	dark  *levels // the desecrated modifiers
	below [maxGoals]float64
	bars  [maxGoals]goalSet // the goals that this one keeps away once it is there
	pairs [maxGoals]goalSet // the goals that one modifier can block together with this one
}

func newBench(it *Item, goals []Goal, guess Guess) *bench {
	b := &bench{base: it.Base, level: it.Level, guess: guess, goals: goals, byMin: map[int]*levels{}}
	for r := range b.most {
		b.most[r] = it.slots(Rarity(r))
	}
	for _, m := range it.Base.Of() {
		if m.Level <= it.Level && !m.Crafted {
			b.pool = append(b.pool, m)
		}
	}
	for i, g := range goals {
		for j := range goals {
			if i != j && !b.fits(j, g.Mod) {
				b.bars[i] |= 1 << j
			}
		}
	}
	for _, h := range it.Mods {
		b.pair(b.blocks(h.Mod))
	}
	b.dark = b.sum(func(m *Mod) bool { return m.Desecrated })
	for i := range goals { // how likely an unwanted modifier has a lower level than this goal
		low, all := 0.0, 0.0
		for _, m := range b.pool {
			if !m.Desecrated {
				all++
				if m.Level < goals[i].Mod.Level {
					low++
				}
			}
		}
		if all > 0 {
			b.below[i] = low / all
		}
	}
	return b
}

// fits says whether goal i can still come when this modifier is there: some keep others away with a tag they give the item.
func (b *bench) fits(i int, there *Mod) bool {
	return len(there.adds) == 0 || !b.goals[i].Mod.fits(b.base.Tags) || b.goals[i].Mod.fits(append(slices.Clone(b.base.Tags), there.adds...))
}

// blocks are the goals an unwanted modifier stands in the way of.
func (b *bench) blocks(m *Mod) (share, bar goalSet) {
	for i := range b.goals {
		if m.shares(b.goals[i].Mod) {
			share |= 1 << i
		} else if !b.fits(i, m) {
			bar |= 1 << i
		}
	}
	return share, bar
}

func (b *bench) pair(share, bar goalSet) {
	for i := range b.goals {
		if all := share | bar; all.has(i) {
			b.pairs[i] |= all &^ (1 << i)
		}
	}
}

func side(suf bool) int {
	if suf {
		return suffix
	}
	return prefix
}

// goalOf is the goal that this modifier reaches; below 0: none.
func (b *bench) goalOf(m *Mod) int {
	return slices.IndexFunc(b.goals, func(g Goal) bool { return g.reached(m) })
}

func (b *bench) sum(may func(*Mod) bool) *levels {
	l := &levels{}
	groups := [2]map[string]float64{{}, {}}
	for _, m := range b.pool {
		if !may(m) {
			continue
		}
		x := side(m.Suffix)
		if i := b.goalOf(m); i >= 0 {
			l.want[i] += b.guess.weight(b.base, m)
		} else if share, bar := b.blocks(m); share|bar != 0 {
			b.pair(share, bar)
			k := slices.IndexFunc(l.block, func(o blocker) bool { return o.share == share && o.bar == bar && o.side == x })
			if k < 0 {
				k, l.block = len(l.block), append(l.block, blocker{share, bar, x, 0})
			}
			l.block[k].w++
		} else {
			group := m.Type
			if len(m.Groups) > 0 {
				group = m.Groups[0]
			}
			l.junk[x]++
			groups[x][group]++
		}
	}
	for s := range groups { // which one it is follows the weights, so the heavy ones are out more often
		if l.junk[s] > 0 {
			for _, w := range groups[s] {
				l.one[s] += w * w / l.junk[s]
			}
		}
	}
	return l
}

// from are the modifiers a currency with a minimum modifier level can add. "Added random modifiers are at least this
// level or higher, except if a specific modifier type would be excluded entirely": then its best tier stays.
func (b *bench) from(level int) *levels {
	l := b.byMin[level]
	if l == nil {
		best := map[string]int{}
		for _, m := range b.pool {
			if !m.Desecrated {
				best[m.Type] = max(best[m.Type], m.Level)
			}
		}
		l = b.sum(func(m *Mod) bool {
			return !m.Desecrated && (m.Level >= level || best[m.Type] < level && m.Level == best[m.Type])
		})
		b.byMin[level] = l
	}
	return l
}

func (b *bench) used(s *situation) (n [2]int) {
	for i := range b.goals {
		if s.goal[i] != missing && s.goal[i] != along {
			n[b.sideOf(s, i)]++
		}
	}
	for x := range n {
		n[x] += int(s.junk[x]) + int(s.locked[x])
	}
	return n
}

// sideOf is the side on which a goal, or what blocks it, takes a place.
func (b *bench) sideOf(s *situation, i int) int {
	x := side(b.goals[i].Mod.Suffix)
	if s.goal[i] == across || s.goal[i] == acrossLocked {
		return 1 - x
	}
	return x
}

// open says whether a goal can come: it is not there or blocked, and no other goal that is there keeps it away.
func (b *bench) open(s *situation, i int) bool {
	if s.goal[i] != missing {
		return false
	}
	for j := range b.goals {
		if has(s.goal[j]) && b.bars[j].has(i) {
			return false
		}
	}
	return true
}

// put puts an unwanted modifier on the item, and says in which place it is. ok is false if it cannot come.
func (b *bench) put(s situation, share, bar goalSet, x int) (t situation, place uint8, ok bool) {
	place = uint8(1 + x)
	for i := range b.goals {
		if share.has(i) && s.goal[i] != missing || bar.has(i) && has(s.goal[i]) {
			return s, 0, false
		}
	}
	for i := range b.goals {
		if !(share | bar).has(i) || s.goal[i] != missing {
			continue
		}
		switch {
		case place >= 3:
			s.goal[i] = along
			continue
		case side(b.goals[i].Mod.Suffix) == x:
			s.goal[i] = blocked
		default:
			s.goal[i] = across
		}
		place = uint8(3 + i)
	}
	if place < 3 {
		s.junk[x]++
	}
	return s, place, true
}

func (b *bench) free(s *situation) [2]int {
	n, most := b.used(s), b.most[s.rarity]
	return [2]int{most[0] - n[0], most[1] - n[1]}
}

func (b *bench) met(s *situation) bool {
	for i := range b.goals {
		if !has(s.goal[i]) {
			return false
		}
	}
	return true
}

func has(state uint8) bool { return state == there || state == thereLocked }

// loose says whether something that can be taken away is there.
func loose(state uint8) bool { return state == there || state == blocked || state == across }

// fractured says whether something on it is.
func (s *situation) fractured() bool {
	for _, x := range s.goal {
		if x == thereLocked || x == blockedLocked || x == acrossLocked {
			return true
		}
	}
	return s.locked[prefix]+s.locked[suffix] > 0
}

// spread is what may come out, with its chances.
type spread map[situation]float64

// then does something to every situation of a spread; one where it cannot be done stays as it is.
func (d spread) then(f func(s situation) spread) spread {
	out := spread{}
	for s, p := range d {
		x := f(s)
		if len(x) == 0 {
			out[s] += p
		}
		for t, q := range x {
			out[t] += p * q
		}
	}
	return out
}

// add puts one modifier of these on the item, on one side or either.
func (b *bench) add(s situation, l *levels, on int) spread {
	free, out, all := b.free(&s), spread{}, 0.0
	put := func(t situation, w float64) {
		out[t] += w
		all += w
	}
	for x := range 2 {
		if free[x] <= 0 || on != either && on != x {
			continue
		}
		for i := range b.goals {
			if l.want[i] > 0 && side(b.goals[i].Mod.Suffix) == x && b.open(&s, i) {
				t := s
				t.goal[i] = there
				put(t, l.want[i])
			}
		}
		for _, m := range l.block {
			if m.side == x {
				if t, _, ok := b.put(s, m.share, m.bar, x); ok {
					put(t, m.w)
				}
			}
		}
		if w := l.junk[x] - l.one[x]*float64(s.junk[x]+s.locked[x]); w > 0 {
			t := s
			t.junk[x]++
			put(t, w)
		}
	}
	for t := range out {
		out[t] /= all
	}
	return out
}

// remove takes one modifier away, any with the same chance.
func (b *bench) remove(s situation, on int) spread {
	out, all := spread{}, 0.0
	for i := range b.goals {
		if loose(s.goal[i]) && (on == either || on == b.sideOf(&s, i)) {
			out[b.without(s, uint8(3+i))]++
			all++
		}
	}
	for x := range 2 {
		if on == either || on == x {
			b.unwanted(s, x, func(t situation, n float64) {
				out[t] += n
				all += n
			})
		}
	}
	for t := range out {
		out[t] /= all
	}
	return out
}

// unwanted takes away each of the unwanted modifiers of a side in turn. One may be the desecrated or the crafted one.
func (b *bench) unwanted(s situation, x int, put func(t situation, n float64)) {
	n, place := float64(s.junk[x]), uint8(1+x)
	if n == 0 {
		return
	}
	rest := s
	rest.junk[x]--
	if s.desecrated == place {
		t := rest
		t.desecrated = 0
		put(t, 1)
		n--
	}
	if s.crafted == place && n > 0 {
		t := rest
		t.crafted = 0
		put(t, 1)
		n--
	}
	if n > 0 {
		put(rest, n)
	}
}

// without is the situation with the modifier in a goal's place gone.
func (b *bench) without(s situation, place uint8) situation {
	i := int(place - 3)
	if s.goal[i] != there { // what it blocked along with this goal is open again
		for j := range b.goals {
			if s.goal[j] == along && b.pairs[i].has(j) {
				s.goal[j] = missing
			}
		}
	}
	s.goal[i] = missing
	if s.desecrated == place {
		s.desecrated = 0
	}
	if s.crafted == place {
		s.crafted = 0
	}
	return s
}

// removeLowest takes away the modifier with the lowest level (Omen of Whittling). The level of an unwanted one is not
// kept, so this goes by how likely it is lower than the lowest wanted one. on: only on that side.
func (b *bench) removeLowest(s situation, on int) spread {
	keep, low := -1, 1.0
	bad, all := spread{}, 0.0
	put := func(t situation, w float64) {
		bad[t] += w
		all += w
	}
	for i := range b.goals {
		if s.goal[i] == there && (on == either || on == side(b.goals[i].Mod.Suffix)) &&
			(keep < 0 || b.goals[i].Mod.Level < b.goals[keep].Mod.Level) {
			keep = i
		}
	}
	for i := range b.goals {
		if (s.goal[i] == blocked || s.goal[i] == across) && (on == either || on == b.sideOf(&s, i)) {
			put(b.without(s, uint8(3+i)), 1)
			if keep >= 0 {
				low *= 1 - math.Max(b.below[keep], 0.5)
			}
		}
	}
	for x := range 2 {
		if n := s.junk[x]; n > 0 && (on == either || on == x) {
			b.unwanted(s, x, put)
			if keep >= 0 {
				low *= math.Pow(1-b.below[keep], float64(n))
			}
		}
	}
	out := spread{}
	if keep < 0 {
		low = 0
	} else {
		if all == 0 {
			low = 1
		}
		out[b.without(s, uint8(3+keep))] += low
	}
	for t, w := range bad {
		out[t] += (1 - low) * w / all
	}
	if low == 0 && keep >= 0 {
		delete(out, b.without(s, uint8(3+keep)))
	}
	return out
}

// give puts one of these modifiers on the item, from an essence. Nothing comes out if there is a crafted one already, if
// its side is full or its group is taken (whether the game then refuses or not is not certain; the way does without it).
func (b *bench) give(s situation, e *essence) spread {
	if s.crafted != 0 || e.locks && s.fractured() {
		return nil
	}
	out := spread{}
	for _, m := range e.mods {
		x, t := side(m.Suffix), s
		if b.free(&s)[x] <= 0 {
			return nil
		}
		if i := b.goalOf(m); i >= 0 {
			if !b.open(&s, i) {
				return nil
			}
			t.goal[i], t.crafted = there, uint8(3+i)
		} else {
			share, bar := b.blocks(m)
			var ok bool
			if t, t.crafted, ok = b.put(s, share, bar, x); !ok {
				return nil
			}
		}
		if e.locks {
			t = b.lock(t, t.crafted)
			if t.crafted < 3 {
				t.crafted = fast
			}
		}
		out[t] += 1 / float64(len(e.mods))
	}
	return out
}

// swap takes one modifier away and puts one of these on: a Perfect Essence and its like. If the side of the new one is
// full, it is one of that side that goes.
func (b *bench) swap(s situation, on int, e *essence) spread {
	if s.crafted != 0 {
		return nil
	}
	out := spread{}
	for _, m := range e.mods {
		one, from := *e, on
		one.mods = []*Mod{m}
		if x := side(m.Suffix); b.free(&s)[x] <= 0 {
			if on != either && on != x {
				return nil
			}
			from = x
		}
		share, _ := b.blocks(m)
		i := b.goalOf(m)
		for j := range b.goals { // its group is on the item already
			if s.goal[j] != missing && (j == i || share.has(j)) {
				return nil
			}
		}
		gone := b.remove(s, from)
		if len(gone) == 0 {
			return nil
		}
		for t, p := range gone {
			to := b.give(t, &one)
			if len(to) == 0 {
				return nil
			}
			for u, q := range to {
				out[u] += p * q / float64(len(e.mods))
			}
		}
	}
	return out
}

// lock is the situation with that place fractured.
func (b *bench) lock(s situation, place uint8) situation {
	if place >= 3 {
		s.goal[place-3] += locked
		return s
	}
	s.junk[place-1]--
	s.locked[place-1]++
	return s
}

// fracture locks one modifier in place, any with the same chance. A desecrated one cannot be, and there have to be four
// that can.
func (b *bench) fracture(s situation) spread {
	if s.rarity != uint8(Rare) || s.fractured() {
		return nil
	}
	out, all := spread{}, 0.0
	put := func(t situation, n float64) {
		out[t] += n
		all += n
	}
	for i := range b.goals {
		if loose(s.goal[i]) && s.desecrated != uint8(3+i) {
			put(b.lock(s, uint8(3+i)), 1)
		}
	}
	for x := range 2 {
		n, place := float64(s.junk[x]), uint8(1+x)
		if s.desecrated == place {
			n--
		}
		if s.crafted == place && n > 0 {
			t := b.lock(s, place)
			t.crafted = fast // and it still is the one crafted modifier
			put(t, 1)
			n--
		}
		if n > 0 {
			put(b.lock(s, place), n)
		}
	}
	if all < 4 {
		return nil
	}
	for t := range out {
		out[t] /= all
	}
	return out
}

// lords are the omens worth a thought: none, and those of the lords a goal belongs to.
func (b *bench) lords() []string {
	out := []string{""}
	if k := b.base.boneKind(); k != "weapon" && k != "jewellery" {
		return out
	}
	for _, g := range b.goals {
		if g.Mod.Desecrated {
			for _, t := range g.Mod.Tags {
				if omenLord[t] != "" {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// desecrate adds a hidden modifier and shows three at the Well of Souls, of which one is taken: at least one is an
// exclusive one, if this side has any, the others are taken here for ordinary ones. On a full item a modifier goes first.
func (b *bench) desecrate(s situation, level, on int, lord string, again bool) spread {
	free := b.free(&s)
	if on == either && free[prefix]+free[suffix] <= 0 || on != either && free[on] <= 0 {
		return b.remove(s, on).then(func(s situation) spread { return b.desecrate(s, level, on, lord, again) })
	}
	dark, open := b.dark, b.from(level)
	if lord != "" {
		dark = b.sum(func(m *Mod) bool { return m.Desecrated && slices.Contains(m.Tags, lord) })
	}
	out := spread{}
	total := [2]float64{} // the side is settled before the modifiers are shown; how is not known: by what there is
	for x := range 2 {
		if free[x] > 0 && (on == either || on == x) {
			total[x] = open.side(b, x)
		}
	}
	for x := range 2 {
		p := total[x] / (total[prefix] + total[suffix])
		if !(p > 0) {
			continue
		}
		// What one look shows: the chance that each goal is among the three.
		darkAll, openAll := dark.side(b, x), open.side(b, x)
		ordinary := 3
		if darkAll > 0 {
			ordinary = 2
		}
		if again {
			ordinary *= 2
		}
		miss, hit, sum := 1.0, [maxGoals]float64{}, 0.0
		for i := range b.goals {
			if side(b.goals[i].Mod.Suffix) != x || !b.open(&s, i) {
				continue
			}
			w := 0.0
			if darkAll > 0 && dark.want[i] > 0 {
				w = dark.want[i] / darkAll
				if again {
					w = 1 - (1-w)*(1-w)
				}
			} else if openAll > 0 && open.want[i] > 0 {
				w = 1 - math.Pow(1-open.want[i]/openAll, float64(ordinary))
			}
			hit[i] = w
			sum += w
			miss *= 1 - w
		}
		for i, w := range hit {
			if w > 0 {
				t := s
				t.goal[i], t.desecrated = there, uint8(3+i)
				out[t] += p * (1 - miss) * w / sum
			}
		}
		t := s
		t.junk[x]++
		t.desecrated = uint8(1 + x)
		out[t] += p * miss
	}
	return out
}

func (l *levels) side(b *bench, x int) float64 {
	sum := l.junk[x]
	for i := range b.goals {
		if side(b.goals[i].Mod.Suffix) == x {
			sum += l.want[i]
		}
	}
	for _, m := range l.block {
		if m.side == x {
			sum += m.w
		}
	}
	return sum
}

// forge replaces unwanted modifiers, n in all, by random ones, which are fractured from then on. Each new one is taken to
// stay on its side. It works once: a fractured item takes no Forgemark. Crafted and desecrated modifiers are left alone,
// as nobody knows whether they can be marked.
func (b *bench) forge(s situation, level, n int) spread {
	if s.fractured() {
		return nil
	}
	gone, sides := s, [2]int{}
	for i := range b.goals {
		if (s.goal[i] == blocked || s.goal[i] == across) && s.desecrated != uint8(3+i) && s.crafted != uint8(3+i) {
			gone = b.without(gone, uint8(3+i))
			sides[b.sideOf(&s, i)]++
		}
	}
	for x := range 2 {
		k := int(s.junk[x])
		if s.desecrated == uint8(1+x) {
			k--
		}
		if s.crafted == uint8(1+x) {
			k--
		}
		k = max(k, 0)
		gone.junk[x] -= uint8(k)
		sides[x] += k
	}
	if sides[prefix]+sides[suffix] != n { // all that are unwanted at once, as there is no second time
		return nil
	}
	d := spread{gone: 1}
	for x := range 2 {
		for range sides[x] {
			d = d.then(func(s situation) spread {
				out := spread{}
				for t, p := range b.add(s, b.from(level), x) {
					for i := range t.goal {
						if s.goal[i] == missing && t.goal[i] != missing && t.goal[i] != along {
							t.goal[i] += locked
						}
					}
					if t.junk[x] > s.junk[x] {
						t.junk[x]--
						t.locked[x]++
					}
					out[t] += p
				}
				return out
			})
		}
	}
	return d
}

// see turns the item into its situation.
func (b *bench) see(it *Item) (s situation) {
	s.rarity = uint8(it.Rarity)
	mark := func(h Have, place uint8) {
		if h.Fractured {
			s = b.lock(s, place)
			if place < 3 {
				place = fast
			}
		}
		if place != fast && (h.Dark || h.Desecrated) {
			s.desecrated = place
		}
		if h.Made {
			s.crafted = place
		}
	}
	var rest []Have
	for _, h := range it.Mods { // first what is wanted, so that nothing else takes its place
		if i := b.goalOf(h.Mod); i >= 0 && s.goal[i] == missing {
			s.goal[i] = there
			mark(h, uint8(3+i))
		} else {
			rest = append(rest, h)
		}
	}
	for _, h := range rest {
		x := side(h.Suffix)
		share, bar := b.blocks(h.Mod)
		t, place, ok := b.put(s, share, bar, x)
		if !ok { // the game has let both on it
			t, place = s, uint8(1+x)
			t.junk[x]++
		}
		s = t
		mark(h, place)
	}
	return s
}
