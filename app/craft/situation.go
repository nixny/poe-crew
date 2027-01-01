package craft

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"sync"
)

// Goal is a wanted modifier: this one, in the tier that needs Level or in a better one.
type Goal struct {
	Mod *Mod // the least tier that is good enough
	Any int  // 0: it has to be there; else so many of all goals that say this have to be ("two of these three resistances")
}

// needed is how many of the goals that are a choice have to be there, and how many such goals there are.
func needed(goals []Goal) (need, of int) {
	for _, g := range goals {
		if g.Any > 0 {
			need, of = max(need, g.Any), of+1
		}
	}
	return min(need, of), of
}

// Met says whether the goals are reached: has tells it for each.
func Met(goals []Goal, has func(i int) bool) bool {
	need, _ := needed(goals)
	for i, g := range goals {
		if has(i) {
			if g.Any > 0 {
				need--
			}
		} else if g.Any == 0 {
			return false
		}
	}
	return len(goals) > 0 && need <= 0
}

// Reached says whether this modifier is good enough.
func (g *Goal) Reached(m *Mod) bool {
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
	first               bool // the item as it was copied, whose modifiers are known exactly
}

// key is the situation as one number, for an order that is always the same.
func (s *situation) key() (k uint64) {
	for _, x := range s.goal {
		k = k<<3 | uint64(x)
	}
	for _, x := range [...]uint8{s.junk[0], s.junk[1], s.locked[0], s.locked[1], s.desecrated, s.crafted, s.rarity} {
		k = k<<4 | uint64(x)
	}
	k <<= 1
	if s.first {
		k++
	}
	return k
}

// levels are the weights of what can be added when only modifiers from a level on may come.
type levels struct {
	want  [maxGoals]float64
	block []blocker
	junk  [2]float64 // everything that is neither, by side
	one   [2]float64 // the part of it that a single unwanted modifier takes out, by being there
	here  [2]float64 // what the copied item leaves of it
}

// blocker is all unwanted modifiers that stand in the way of the same goals.
type blocker struct {
	ward
	side int
	w    float64
}

// ward is how an unwanted modifier and the goals stand in each other's way. By a tag it can be in one direction only.
type ward struct {
	share, bar, kept goalSet // goals of its group; goals that it keeps away by a tag; goals that keep it away by one
}

func (w ward) blocks() goalSet { return w.share | w.bar }

type goalSet uint8

func (g goalSet) has(i int) bool { return g>>i&1 > 0 }

// bench is what the item and the goals are, for a whole calculation.
type bench struct {
	base  *Base
	most  [3][2]int // prefixes and suffixes, by rarity, without what modifiers change about that
	more  [2]int    // what an unwanted one on the item changes: it is fractured, as all of them are
	level int
	guess Guess
	goals []Goal
	pool  []*Mod
	heavy map[*Mod]float64 // how often each of them comes, by the guess
	item  *Item
	was   [2]int             // unwanted modifiers on the item
	byMin map[int]*levels    // by the minimum level of a currency
	dark  map[string]*levels // the desecrated modifiers: all, and those of each lord
	bars  [maxGoals]goalSet  // the goals that this one keeps away once it is there
	pairs [maxGoals]goalSet  // the goals that one modifier can block together with this one
}

func newBench(it *Item, goals []Goal, guess Guess) *bench {
	b := &bench{base: it.Base, level: it.Level, guess: guess, goals: goals, item: it, byMin: map[int]*levels{}, dark: map[string]*levels{}, heavy: map[*Mod]float64{}}
	own := rooms(it.Mods)
	for r := range b.most {
		b.most[r] = it.slots(Rarity(r))
		if r > 0 {
			b.most[r][prefix] -= own[prefix]
			b.most[r][suffix] -= own[suffix]
		}
	}
	b.more = rooms(slices.DeleteFunc(slices.Clone(it.Mods), func(h Have) bool { return b.goalOf(h.Mod) >= 0 }))
	for _, m := range it.Base.Of() {
		if m.Level <= it.Level && !m.Crafted {
			b.pool = append(b.pool, m)
			b.heavy[m] = guess.weight(it.Base, m)
		}
	}
	for i, g := range goals {
		for j := range goals {
			if i != j && (!b.fits(j, g.Mod) || g.Mod.shares(goals[j].Mod)) { // two of a group: a choice between them
				b.bars[i] |= 1 << j
			}
		}
	}
	for _, h := range it.Mods {
		b.pair(b.ward(h.Mod))
	}
	b.dark[""] = b.sum(func(m *Mod) bool { return m.Desecrated })
	for lord := range omenLord {
		b.dark[lord] = b.sum(func(m *Mod) bool { return m.Desecrated && slices.Contains(m.Tags, lord) })
	}
	for _, l := range minLevels() { // all at once, as the ways are worked out side by side
		b.byMin[l] = b.from(l)
	}
	s := b.see(it)
	for x := range 2 {
		b.was[x] = int(s.junk[x] + s.locked[x])
	}
	return b
}

// minLevels are the minimum modifier levels of all currencies.
var minLevels = sync.OnceValue(func() []int {
	out := []int{0}
	for _, l := range [][]orb{transmutes, augments, regals, exalts, chaoses} {
		for _, c := range l {
			out = append(out, c.level)
		}
	}
	for _, m := range []map[string][]orb{bones, marks} {
		for _, l := range m {
			for _, c := range l {
				out = append(out, c.level)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
})

// fits says whether goal i can still come when this modifier is there: some keep others away with a tag they give the item.
func (b *bench) fits(i int, there *Mod) bool {
	return len(there.adds) == 0 || !b.goals[i].Mod.fits(b.base.Tags) || b.goals[i].Mod.fits(append(slices.Clone(b.base.Tags), there.adds...))
}

// ward is what stands between an unwanted modifier and the goals.
func (b *bench) ward(m *Mod) (w ward) {
	for i := range b.goals {
		if m.shares(b.goals[i].Mod) {
			w.share |= 1 << i
			continue
		}
		if !b.fits(i, m) {
			w.bar |= 1 << i
		}
		if t := b.goals[i].Mod.adds; len(t) > 0 && m.fits(b.base.Tags) && !m.fits(append(slices.Clone(b.base.Tags), t...)) {
			w.kept |= 1 << i
		}
	}
	return w
}

func (b *bench) pair(w ward) {
	for i := range b.goals {
		if all := w.blocks(); all.has(i) {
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
	return slices.IndexFunc(b.goals, func(g Goal) bool { return g.Reached(m) })
}

func (b *bench) sum(may func(*Mod) bool) *levels {
	l, tags := &levels{}, b.item.tags()
	groups, order, dark := [2]map[string]float64{{}, {}}, [2][]string{}, false
	var junk [2][]*Mod
	for _, m := range b.pool {
		if !may(m) {
			continue
		}
		x := side(m.Suffix)
		dark = dark || m.Desecrated
		if i := b.goalOf(m); i >= 0 {
			l.want[i] += b.heavy[m]
		} else if w := b.ward(m); w != (ward{}) {
			b.pair(w)
			k := slices.IndexFunc(l.block, func(o blocker) bool { return o.ward == w && o.side == x })
			if k < 0 {
				k, l.block = len(l.block), append(l.block, blocker{w, x, 0})
			}
			l.block[k].w += b.heavy[m]
		} else {
			group := m.Type
			if len(m.Groups) > 0 {
				group = m.Groups[0]
			}
			if groups[x][group] == 0 {
				order[x] = append(order[x], group)
			}
			w := b.heavy[m]
			l.junk[x] += w
			groups[x][group] += w
			junk[x] = append(junk[x], m)
			if m.fits(tags) && !slices.ContainsFunc(b.item.Mods, func(h Have) bool { return h.shares(m) }) {
				l.here[x] += w
			}
		}
	}
	for x := range groups {
		if l.junk[x] == 0 {
			continue
		}
		if !dark { // which one it is follows the weights, so the heavy ones are out more often
			for _, g := range order[x] {
				l.one[x] += groups[x][g] * groups[x][g] / l.junk[x]
			}
			continue
		}
		n := 0.0 // an item has one desecrated modifier at most: it is ordinary ones that keep these away
		for _, m := range b.pool {
			if m.Desecrated || side(m.Suffix) != x || b.ward(m) != (ward{}) || b.goalOf(m) >= 0 {
				continue
			}
			n++
			for _, d := range junk[x] {
				if d.shares(m) {
					l.one[x] += b.heavy[d]
				}
			}
		}
		if n > 0 {
			l.one[x] /= n
		}
	}
	return l
}

// left is what there still is of the unwanted modifiers of a side that can come.
func (l *levels) left(b *bench, s *situation, x int) float64 {
	n := int(s.junk[x] + s.locked[x])
	if s.first {
		return max(0, l.here[x]-l.one[x]*float64(n-b.was[x]))
	}
	return max(0, l.junk[x]-l.one[x]*float64(n))
}

// from are the modifiers a currency with a minimum modifier level can add. "Added random modifiers are at least this
// level or higher, except if a specific modifier type would be excluded entirely": then its best tier stays.
func (b *bench) from(level int) *levels {
	if l := b.byMin[level]; l != nil {
		return l
	}
	best := map[string]int{}
	for _, m := range b.pool {
		if !m.Desecrated {
			best[m.Type] = max(best[m.Type], m.Level)
		}
	}
	return b.sum(func(m *Mod) bool {
		return !m.Desecrated && (m.Level >= level || best[m.Type] < level && m.Level == best[m.Type])
	})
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
func (b *bench) put(s situation, w ward, x int) (t situation, place uint8, ok bool) {
	place = uint8(1 + x)
	for i := range b.goals {
		if w.share.has(i) && s.goal[i] != missing || w.kept.has(i) && has(s.goal[i]) {
			return s, 0, false
		}
	}
	for i := range b.goals {
		if !w.blocks().has(i) || s.goal[i] != missing {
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
	if b.more != ([2]int{}) && s.fractured() {
		most[prefix] += b.more[prefix]
		most[suffix] += b.more[suffix]
	}
	for i := range b.goals {
		if x := b.goals[i].Mod.room; x != ([2]int{}) && has(s.goal[i]) {
			most[prefix] += x[prefix]
			most[suffix] += x[suffix]
		}
	}
	return [2]int{most[0] - n[0], most[1] - n[1]}
}

func (b *bench) met(s *situation) bool {
	return Met(b.goals, func(i int) bool { return has(s.goal[i]) })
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

// sorted are the situations in an order that is always the same: sums differ in their last digits otherwise, and with two
// steps that are equally good the player would see now this one, now that one.
func (d spread) sorted() []situation {
	out := slices.AppendSeq(make([]situation, 0, len(d)), maps.Keys(d))
	slices.SortFunc(out, func(a, b situation) int { return cmp.Compare(a.key(), b.key()) })
	return out
}

// then does something to every situation of a spread; one where it cannot be done stays as it is.
func (d spread) then(f func(s situation) spread) spread {
	out := spread{}
	for _, s := range d.sorted() {
		p, x := d[s], f(s)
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
				if t, _, ok := b.put(s, m.ward, x); ok {
					put(t, m.w)
				}
			}
		}
		if w := l.left(b, &s, x); w > 0 {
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

// removeLowest takes away the modifier with the lowest level (Omen of Whittling), on one side or either. That takes the
// real modifiers, so it is only known for the item as it was copied. For later ones it could only be guessed, and the
// guesses were far too good: what a player adds with better orbs is often higher than what is wanted.
func (b *bench) removeLowest(s situation, on int) spread {
	if !s.first {
		return nil
	}
	var low []int
	for i, h := range b.item.Mods {
		if h.Fractured || on != either && on != side(h.Suffix) {
			continue
		}
		if h.ID == "?" { // nobody knows its level
			return nil
		}
		if len(low) > 0 && h.Level < b.item.Mods[low[0]].Level {
			low = low[:0]
		}
		if len(low) == 0 || h.Level == b.item.Mods[low[0]].Level {
			low = append(low, i)
		}
	}
	out := spread{}
	for _, i := range low {
		it := *b.item
		it.Mods = slices.Delete(slices.Clone(it.Mods), i, i+1)
		t := b.see(&it)
		t.first = true // what is left is still known
		out[t] += 1 / float64(len(low))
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
			var ok bool
			if t, t.crafted, ok = b.put(s, b.ward(m), x); !ok {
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
		share := b.ward(m).share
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
		for _, t := range gone.sorted() {
			p, to := gone[t], b.give(t, &one)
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
	dark, open := b.dark[lord], b.from(level)
	out := spread{}
	total := [2]float64{} // the side is settled before the modifiers are shown; how is not known: by what there is
	for x := range 2 {
		if free[x] > 0 && (on == either || on == x) {
			total[x] = open.side(b, &s, x)
		}
	}
	for x := range 2 {
		p := total[x] / (total[prefix] + total[suffix])
		if !(p > 0) {
			continue
		}
		// What one look shows: the chance that each goal is among the three.
		darkAll, openAll := dark.side(b, &s, x), open.side(b, &s, x)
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

// side is the weight of all that can still come on a side.
func (l *levels) side(b *bench, s *situation, x int) float64 {
	sum := l.left(b, s, x)
	for i := range b.goals {
		if side(b.goals[i].Mod.Suffix) == x && l.want[i] > 0 && b.open(s, i) {
			sum += l.want[i]
		}
	}
	for _, m := range l.block {
		if m.side == x {
			if _, _, ok := b.put(*s, m.ward, x); ok {
				sum += m.w
			}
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

// bleed puts a Bloodmark in the place of an unwanted suffix, one that is in the way of a goal first. What it becomes is one of these,
// each with the same chance, as nobody knows better, and fractured.
func (b *bench) bleed(s situation, may []*Mod) spread {
	if s.fractured() {
		return nil
	}
	gone, ok := s, false
	for i := range b.goals {
		if (s.goal[i] == blocked || s.goal[i] == across) && b.sideOf(&s, i) == suffix && s.desecrated != uint8(3+i) && s.crafted != uint8(3+i) {
			gone, ok = b.without(s, uint8(3+i)), true
			break
		}
	}
	if n := int(s.junk[suffix]); !ok {
		if s.desecrated == 1+suffix {
			n--
		}
		if s.crafted == 1+suffix {
			n--
		}
		if n <= 0 {
			return nil
		}
		gone.junk[suffix]--
	}
	out, all := spread{}, 0.0
	for _, m := range may {
		t, place := gone, uint8(0)
		if i := b.goalOf(m); i >= 0 {
			if !b.open(&t, i) {
				continue
			}
			t.goal[i], place = there, uint8(3+i)
		} else if t, place, ok = b.put(gone, b.ward(m), suffix); !ok {
			continue
		}
		out[b.lock(t, place)]++
		all++
	}
	for t := range out {
		out[t] /= all
	}
	return out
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
		t, place, ok := b.put(s, b.ward(h.Mod), x)
		if !ok { // the game has let both on it
			t, place = s, uint8(1+x)
			t.junk[x]++
		}
		s = t
		mark(h, place)
	}
	return s
}
