package craft

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
)

// Step is something to do with the item: a currency, perhaps with omens in the inventory.
type Step struct {
	Do    string   // what happens: "magic", "augment", "regal", "alchemy", "exalt", "chaos", "annul", "fracture", "essence", "swap", "bone", "forge", "blood", "new"
	Uses  []string // ids of what is used up, the currency first
	Adds  []*Mod   // the modifier an essence is sure to add; if there are several, one of them
	Price float64  // of all of it, in exalted orbs
}

// Way is one way to the goals. Every number is an estimate: see Guess.
type Way struct {
	Kind   string     // "best", "on" (the best that goes on with this item, if another one is better), "cheap", "fast", "safe"
	Next   *Step      // what to do now; nil: nothing can be done
	Hit    [3]float64 // the chance that it brings a goal closer, for each Guess
	Lose   float64    // the chance that it takes something wanted away
	Mean   [3]float64 // the average cost in exalted orbs, for each Guess
	Unseen float64    // the average for somebody who copies the item only when a goal has come
	Works  float64    // how often it ends with what was wanted, 0 to 1; below 1 it can end where nothing sensible is left
	Steps  float64    // clicks on the item, on average
	Costs  []float64  // of many tries, the lowest first
	done   []float64  // of those that ended with what was wanted
	Uses   []Use      // what is used up on average, the most expensive first
	Path   []Stage    // how it goes from here when it works, Next first
	Ranks  []Rank     // what can be clicked now, and what the way costs on average then (Ask.Compare)
	plan   *plan      // for Guide
	pick   []int
	Fresh  []Stage // and with a new plain item, if the way can come to that and Path does not
	Dead   bool    // this item cannot have the goals any more, because of what is fractured (Ask.Blocked): every way begins with another
}

// Stage is one step of the way as it goes when each step works, for somebody who wants to see the whole of it.
type Stage struct {
	*Step
	Hit  float64 // the chance that it works: that it brings one of Gets or, where it brings none, gets on at all
	Gets []int   // the goals it can bring
	Wins int     // and how many of them at once
	Have int     // how many are there afterwards
	Lose float64 // the chance that it takes one that is there away
	// Cost is its share of what the way costs on average, with everything that goes wrong on it until it has worked, and Left what is
	// to be paid after it. The shares of all steps add up to the average of the way.
	Cost, Left float64
	Else       *Step // what to do if it does not; the same step: again. nil: it always works, or nothing is left then
	// Miss is what follows without a look at what came, as long as no goal shows up: these clicks, one after the other, and then
	// from Back on again (0: from this step). Back below 0: after the last of them, or where Miss is empty after this step, the
	// next click depends on what is on the item.
	Miss []*Step
	Back int
}

// Use is how often a step is needed on average.
type Use struct {
	*Step
	Times float64
}

// Luck is the cost that this share of all tries stays below: 0.5 is the middle one.
func (w *Way) Luck(share float64) float64 {
	if len(w.Costs) == 0 {
		return 0
	}
	return w.Costs[min(int(share*float64(len(w.Costs))), len(w.Costs)-1)]
}

// Within is the chance to be done for no more than this.
func (w *Way) Within(cost float64) float64 {
	if len(w.Costs) == 0 {
		return w.Works
	}
	n, _ := slices.BinarySearch(w.done, math.Nextafter(cost, math.Inf(1)))
	return float64(n) / float64(len(w.Costs))
}

// Done is the cost below which this share of the tries that ended with what was wanted were done.
func (w *Way) Done(share float64) float64 {
	if len(w.done) == 0 {
		return 0
	}
	return w.done[min(int(share*float64(len(w.done))), len(w.done)-1)]
}

// Ask is a question to the helper.
type Ask struct {
	Item    *Item
	Goals   []Goal
	Price   func(id string) float64 // in exalted orbs; 0: not known, then it is not used
	New     float64                 // what another plain item of this kind costs; below 0: there is none
	Keep    bool                    // the ways can be followed click by click (Way.Guide); that takes some 30 MB and more
	Compare bool                    // every click that can be done now is compared (Way.Ranks)
	Click   float64                 // what a click counts beside its price: about a hundredth of a Divine Orb
}

var (
	ErrGoals    = errors.New("no goals, or too many")
	ErrTogether = errors.New("these goals cannot be on one item")
	ErrStuck    = errors.New("the item cannot be changed any more")
	ErrNever    = errors.New("the item cannot have this")
	ErrHidden   = errors.New("a modifier has to be revealed at the Well of Souls first")
	ErrNoWay    = errors.New("nothing leads there")
)

// Check says whether the goals can be on one item of this kind and level.
func (q *Ask) Check() error {
	if len(q.Goals) == 0 || len(q.Goals) > maxGoals {
		return ErrGoals
	}
	if q.Item.Stuck != "" {
		return ErrStuck
	}
	if slices.ContainsFunc(q.Item.Mods, func(h Have) bool { return h.Hidden }) {
		return ErrHidden
	}
	need, _ := needed(q.Goals)
	var first error
	for _, g := range q.Goals {
		if !q.Item.Base.Can(g.Mod) || g.Mod.Level > q.Item.Level {
			return ErrNever
		}
	}
	for set := range 1 << len(q.Goals) { // of a choice it is enough if some of them go together
		var some []Goal
		left := need
		for i, g := range q.Goals {
			if in := set>>i&1 > 0; g.Any == 0 && !in {
				left = -1
			} else if in {
				if some = append(some, g); g.Any > 0 {
					left--
				}
			}
		}
		if left != 0 {
			continue
		}
		err := q.fit(some)
		if err == nil {
			return nil
		}
		first = cmp.Or(first, err)
	}
	return cmp.Or(first, ErrGoals)
}

// Blocked says that only what is fractured on this item stands in the way of the goals: a plain one can have them. That is how it
// ends when a Bloodmark brings another modifier than the wanted one.
func (q *Ask) Blocked() bool {
	return q.Item.Fractured() && errors.Is(q.Check(), ErrTogether) && (&Ask{Item: &Item{Base: q.Item.Base, Level: q.Item.Level}, Goals: q.Goals}).Check() == nil
}

// fit says whether these can be on it together.
func (q *Ask) fit(goals []Goal) error {
	b := &bench{base: q.Item.Base, goals: goals}
	n, dark, made, blood, more := [2]int{}, 0, 0, 0, rooms(q.Item.Mods)
	for i, g := range goals {
		for j, o := range goals[:i] {
			if g.Mod.shares(o.Mod) || !b.fits(i, o.Mod) && !b.fits(j, g.Mod) {
				return ErrTogether
			}
		}
		n[side(g.Mod.Suffix)]++
		if g.Mod.Desecrated {
			dark++
		}
		if g.Mod.Blood {
			blood++
		} else if g.Mod.Crafted {
			made++
		}
		if !slices.ContainsFunc(q.Item.Mods, func(h Have) bool { return g.Reached(h.Mod) }) {
			more[prefix] += g.Mod.room[prefix]
			more[suffix] += g.Mod.room[suffix]
		}
	}
	for _, h := range q.Item.Mods { // what is fractured keeps its place
		if h.Fractured {
			i := slices.IndexFunc(goals, func(g Goal) bool { return g.Reached(h.Mod) })
			if blood > 0 && !(i >= 0 && goals[i].Mod.Blood) { // it takes one fractured modifier at most
				return ErrTogether
			}
			if i < 0 {
				n[side(h.Suffix)]++
				if b.ward(h.Mod).blocks() != 0 {
					return ErrTogether
				}
			}
		}
	}
	most, own := q.Item.slots(Rare), rooms(q.Item.Mods)
	if n[prefix] > most[prefix]-own[prefix]+more[prefix] || n[suffix] > most[suffix]-own[suffix]+more[suffix] || dark > 1 || made > 1 || blood > 1 {
		return ErrTogether
	}
	return nil
}

// do is a step with what it makes of a situation; nothing: it cannot be used there.
type do struct {
	step *Step
	on   func(s situation) spread
}

// together does several things at once. A mistake in one of them is passed on to the caller, who can catch it: left alone in
// its goroutine it would end the app in the middle of the game.
type together struct {
	all    sync.WaitGroup
	broken atomic.Value
}

func (t *together) run(work func()) {
	t.all.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				t.broken.Store(fmt.Sprintf("%v\n%s", r, debug.Stack()))
			}
		}()
		work()
	})
}

func (t *together) wait() {
	t.all.Wait()
	if r := t.broken.Load(); r != nil {
		panic(r)
	}
}

// Ways works out the ways: the balanced one first, then those that differ enough from it to be worth a thought.
//
// The cheap one is the cheapest there is (nixny, 30.12.: "du musst sicher sein, dass es immer der günstigste ist"): a click counts
// only so much that of two that cost the same the shorter one is taken. If the balanced one is hardly dearer, it takes its place and
// its name.
// For that one every click counts something (Ask.Click), for the fast one ten times as much.
func (q *Ask) Ways() ([]*Way, error) {
	out, err := q.ways()
	var play *Play
	for _, w := range out {
		if q.Compare {
			if g := w.Guide(); g != nil {
				if play == nil {
					play = NewKit(q.Item, q.Goals).Play(nil)
				}
				w.Ranks = g.Ranks(play, true)
			}
		}
		if !q.Keep {
			w.plan, w.pick = nil, nil
		}
	}
	return out, err
}

func (q *Ask) ways() ([]*Way, error) {
	err := q.Check()
	dead := err != nil && q.New >= 0 && q.Blocked()
	if err != nil && !dead {
		return nil, err
	}
	p := q.plan()
	if p.done[0] {
		return nil, nil
	}
	never := 1e9
	value, pick := p.solve(q.Click, never, nil, nil)
	if value[0] >= never*0.99 { // nothing leads there, or not for sure: then as far as it goes
		never = 1e6
		if value, pick = p.solve(q.Click, never, nil, nil); pick[0] == giveUp {
			return nil, ErrNoWay
		}
	}
	best := p.way("best", pick, q.Click)
	out := []*Way{best}
	if on, stays := p.goOn(value, pick, q.Click); on != nil {
		// Nobody puts an item with something good on it away to save a twentieth, which is less than what the chances are
		// known to. Otherwise going on is only worth a word if another item is not next all the same.
		if w := p.way("on", on, q.Click); (p.has > 0 || stays) && w.Mean[Middle] <= 1.05*best.Mean[Middle] {
			w.Kind = "best"
			out[0], best = w, w
		} else if stays {
			out = append(out, w)
		}
	}

	var cheap, fast, safe *Way
	var all together
	all.run(func() {
		_, pick := p.solve(q.Click/100, never, nil, pick)
		cheap = p.way("cheap", pick, q.Click/100)
	})
	all.run(func() {
		_, pick := p.solve(q.Click*10, never, nil, pick)
		if mean, steps := p.mean(pick); steps < 0.7*best.Steps && mean < 5*best.Mean[Middle] {
			fast = p.way("fast", pick, q.Click*10)
		}
	})
	if p.has > 0 {
		all.run(func() { // it may end without the goals, so it does not pay any price for the last bit of luck
			_, pick := p.solve(q.Click, 3*best.Mean[Middle], p.keeps, nil)
			if pick[0] != giveUp {
				safe = p.way("safe", pick, q.Click)
			}
		})
	}
	all.wait()
	if cheap.Mean[Middle] > 0.95*best.Mean[Middle] && best.Steps > 0.8*cheap.Steps && best.Next.Do != "new" == (cheap.Next.Do != "new") {
		cheap.Kind = "best"
		out[0] = cheap
	} else {
		out = append(out, cheap)
	}
	if fast != nil {
		out = append(out, fast)
	}
	if safe != nil && safe.Works >= 0.1 { // below that it is a lottery ticket, not a way
		out = append(out, safe)
	}
	for _, w := range out {
		w.Dead = dead
	}
	return out, nil
}

// plan is every situation the item can come into, and every step in each, with the chances of the middle guess.
type plan struct {
	*bench
	graph
	at    []situation
	index map[situation]int
	other [3][]do // the steps with the chances of each guess
	has   int     // goals the item has already
}

const maxSituations = 60000 // never reached with six goals; a stop all the same

func (q *Ask) plan() *plan {
	p := &plan{index: map[situation]int{}}
	for g := range p.other {
		b := newBench(q.Item, q.Goals, Guess(g))
		p.other[g] = q.steps(b)
		if Guess(g) == Middle {
			p.bench = b
		}
	}
	start := p.see(q.Item)
	start.first = len(q.Item.Mods) > 0
	for i := range q.Goals {
		if has(start.goal[i]) {
			p.has++
		}
	}
	p.put(start)
	for i := 0; i < len(p.at); i++ {
		s := p.at[i]
		p.done, p.opts = append(p.done, p.met(&s)), append(p.opts, nil)
		if p.done[i] || i >= maxSituations {
			continue
		}
		for nr, d := range p.other[Middle] { // the cheapest first
			o := option{step: d.step, nr: nr, out: p.after(d, s)}
			if len(o.out) == 0 || len(o.out) == 1 && o.out[0].to == i ||
				slices.ContainsFunc(p.opts[i], func(e option) bool { return slices.Equal(e.out, o.out) }) {
				continue
			}
			p.opts[i] = append(p.opts[i], o)
		}
	}
	p.hub = p.index[situation{}]
	return p
}

func (p *plan) put(s situation) int {
	n, ok := p.index[s]
	if !ok {
		n = len(p.at)
		p.index[s] = n
		p.at = append(p.at, s)
	}
	return n
}

// after is what a step makes of a situation, always in the same order.
func (p *plan) after(d do, s situation) []outcome {
	x := spread{}
	for t, c := range d.on(s) {
		t.first = false
		x[t] += c
	}
	to := make([]situation, 0, len(x))
	for t, c := range x {
		if c > 0 {
			to = append(to, t)
		}
	}
	slices.SortFunc(to, func(a, b situation) int { return cmp.Compare(a.key(), b.key()) })
	out := make([]outcome, len(to))
	for i, t := range to {
		out[i] = outcome{x[t], p.put(t)}
	}
	return out
}

// keeps says whether an option leaves everything wanted where it is.
func (p *plan) keeps(from int, o *option) bool {
	if o.step.Do == "new" {
		return false
	}
	for _, x := range o.out {
		if p.lost(from, x.to) {
			return false
		}
	}
	return true
}

func (p *plan) lost(from, to int) bool {
	for i := range p.goals {
		if has(p.at[from].goal[i]) && !has(p.at[to].goal[i]) {
			return true
		}
	}
	return false
}

// goOn is the best way that does not begin with another item, if the best of all does. A first step after which another item
// is next whatever comes of it is none. stays: it mostly goes on after the first step too.
func (p *plan) goOn(value []float64, pick []int, each float64) (on []int, stays bool) {
	if pick[0] == giveUp || p.opts[0][pick[0]].step.Do != "new" {
		return nil, false
	}
	further := func(x outcome) bool {
		return p.done[x.to] || pick[x.to] != giveUp && p.opts[x.to][pick[x.to]].step.Do != "new"
	}
	best, at := math.Inf(1), giveUp
	for k := range p.opts[0] {
		o, same := &p.opts[0][k], 0.0
		if o.step.Do == "new" || !slices.ContainsFunc(o.out, further) {
			continue
		}
		v := o.step.Price + each
		for _, x := range o.out {
			if x.to == 0 {
				same += x.p
			} else {
				v += x.p * value[x.to]
			}
		}
		if same < 1 && v/(1-same) < best {
			best, at = v/(1-same), k
		}
	}
	if at == giveUp {
		return nil, false
	}
	share := 0.0
	for _, x := range p.opts[0][at].out {
		if further(x) {
			share += x.p
		}
	}
	on = slices.Clone(pick)
	on[0] = at
	return on, share >= 0.2
}

func price(s *Step) float64 { return s.Price }
func one(*Step) float64     { return 1 }

// mean is what a policy costs on average, and how many steps it takes.
func (p *plan) mean(pick []int) (cost, steps float64) {
	f, only := p.follow(pick, func(_ int, o *option) []outcome { return o.out })
	return f.average(only, 0, price), f.average(only, 0, one)
}

// way is what is to be said about a policy. It was chosen with the middle chances and is the same with the others: the
// player follows one way, whatever the chances really are.
func (p *plan) way(kind string, pick []int, each float64) *Way {
	w := &Way{Kind: kind, plan: p, pick: pick}
	easy, on := p, pick
	if kind != "safe" { // that one keeps to the steps that take nothing away
		easy, on = p.simple(pick, each)
	}
	w.Unseen, _ = easy.mean(on)
	for g := range p.other {
		f, only := p.follow(pick, func(i int, o *option) []outcome {
			if Guess(g) == Middle {
				return o.out
			}
			return p.after(p.other[g][o.nr], p.at[i])
		})
		w.Mean[g] = f.average(only, 0, price)
		if Guess(g) == Middle {
			w.Steps = f.average(only, 0, one)
			w.Works = 1 - f.average(only, 1, func(*Step) float64 { return 0 })
			var uses map[*Step]float64
			if w.Steps > tooLong {
				w.Costs, w.done, uses = f.far(only, w.Mean[g], w.Works)
			} else {
				w.Costs, w.done, uses = f.walk(only, 1)
			}
			for s, n := range uses {
				w.Uses = append(w.Uses, Use{s, n})
			}
		}
	}
	slices.SortFunc(w.Uses, func(a, b Use) int {
		return cmp.Or(cmp.Compare(b.Times*b.Price, a.Times*a.Price), slices.Compare(a.Step.Uses, b.Step.Uses))
	})
	if pick[0] == giveUp {
		return w
	}
	w.Path, _ = p.easyPath(0, pick, each, easy, on)
	anew := slices.ContainsFunc(w.Uses, func(u Use) bool { return u.Do == "new" && u.Times >= 0.05 })
	if p.hub != 0 && anew && !slices.ContainsFunc(w.Path, func(s Stage) bool { return s.Do == "new" }) {
		w.Fresh, _ = p.easyPath(p.hub, pick, each, easy, on)
	}
	o := &p.opts[0][pick[0]]
	w.Next = o.step
	for g := range p.other {
		for _, x := range p.after(p.other[g][o.nr], p.at[0]) {
			if p.lost(0, x.to) {
				if Guess(g) == Middle {
					w.Lose += x.p
				}
			} else if p.closer(0, x.to) {
				w.Hit[g] += x.p
			}
		}
	}
	return w
}

// easyPath is the path, and beside each step what comes after it for somebody who does not copy the item: that follows the way that is
// easier to go (simple). Whoever copies it gets the cheaper click, so nobody has to and it is never for nothing.
func (p *plan) easyPath(from int, pick []int, each float64, easy *plan, on []int) ([]Stage, []int) {
	path, at := p.path(from, pick, each)
	for n, i := range at {
		as := slices.Clone(on)
		as[i] = pick[i]
		path[n].Miss, path[n].Back = easy.blind(i, as)
	}
	return path, at
}

// path follows a policy to the goals. What a step can make falls into what brings a goal and what only gets on (it makes
// room, or the item magic); it goes with the one of the two that saves more of what is still to be paid, weighed with the
// chances, and there with what is most likely, not with the luckiest. What is to be paid goes down with every step, so the
// path never comes back to a situation. each is what a click counts, as when the policy was chosen.
func (p *plan) path(from int, pick []int, each float64) (out []Stage, at []int) {
	const stop = 1e9
	value := make([]float64, len(p.opts))
	for i := range value {
		if !p.done[i] && pick[i] == giveUp {
			value[i] = stop
		}
	}
	p.evaluate(value, pick, stop, func(s *Step) float64 { return s.Price + max(each, 0.001) })
	money := make([]float64, len(p.opts)) // the same without what a click counts: this is what the player is told
	p.evaluate(money, pick, math.Inf(1), price)
	for i := from; !p.done[i] && pick[i] != giveUp; {
		o := &p.opts[i][pick[i]]
		wins := func(to int) bool { return p.closer(i, to) && !p.lost(i, to) }
		anew := false
		on := func(to int) bool { // where the next step is another item, this one got nowhere
			return value[to] < value[i] && (p.done[to] || pick[to] != giveUp && (anew || p.opts[to][pick[to]].step.Do != "new"))
		}
		saves, best, to := [2]float64{}, [2]float64{}, [2]int{giveUp, giveUp}
		look := func() {
			for _, x := range o.out {
				k := 0
				if wins(x.to) {
					k = 1
				}
				if d := x.p * (value[i] - value[x.to]); on(x.to) {
					if saves[k] += d; x.p > best[k] {
						best[k], to[k] = x.p, x.to
					}
				}
			}
		}
		if look(); to == [2]int{giveUp, giveUp} { // unless that is so whatever comes of it: then the way goes over another item
			anew = true
			look()
		}
		brings := saves[1] >= saves[0]
		next := to[0]
		if brings {
			next = to[1]
		}
		if next == giveUp {
			break
		}
		s := Stage{Step: o.step, Cost: money[i] - money[next], Left: money[next]}
		other, mass, over := map[*Step]float64{}, 0.0, 0.0
		for _, x := range o.out {
			if p.lost(i, x.to) {
				s.Lose += x.p
			}
			if on(x.to) && (wins(x.to) || !brings) {
				s.Hit += x.p
				for g := range p.goals {
					if brings && !has(p.at[i].goal[g]) && has(p.at[x.to].goal[g]) && !slices.Contains(s.Gets, g) {
						s.Gets = append(s.Gets, g)
					}
				}
				continue
			}
			if p.done[x.to] {
				continue
			}
			if pick[x.to] == giveUp {
				over += x.p
				continue
			}
			then := p.opts[x.to][pick[x.to]].step
			if other[then] += x.p; other[then] > mass {
				s.Else, mass = then, other[then]
			}
		}
		if over > mass { // mostly it is the end of this item
			s.Else = nil
		}
		if brings {
			for g := range p.goals {
				if !has(p.at[i].goal[g]) && has(p.at[next].goal[g]) {
					s.Wins++
				}
			}
		}
		for g := range p.goals {
			if has(p.at[next].goal[g]) {
				s.Have++
			}
		}
		slices.Sort(s.Gets)
		out, at = append(out, s), append(at, i)
		i = next
	}
	return out, at
}

const (
	pathMost   = 12
	blindMost  = 4    // more clicks than that nobody keeps in mind
	blindShare = 0.95 // so sure the next click has to be, whatever came
	simpleMost = 1.1  // what a way that is easier to go may cost more, clicks and all: far less than what the chances are known to
)

// misses is where a step leads when no goal shows up, by the click that is next there (nil: this item is at its end), and how
// likely each of these is. seen: the step can take a goal away, so what came has to be looked at.
func (p *plan) misses(set map[int]float64, pick []int) (next map[*Step]map[int]float64, mass map[*Step]float64, all float64, seen bool) {
	next, mass = map[*Step]map[int]float64{}, map[*Step]float64{}
	for _, i := range slices.Sorted(maps.Keys(set)) {
		o := &p.opts[i][pick[i]]
		for _, x := range o.out {
			lost := p.lost(i, x.to)
			if x.p == 0 || p.done[x.to] || p.closer(i, x.to) && !lost {
				continue // it is seen, and the item is copied
			}
			if lost && o.step.Do != "new" {
				return nil, nil, 0, true
			}
			var then *Step
			if pick[x.to] != giveUp {
				then = p.opts[x.to][pick[x.to]].step
			}
			if next[then] == nil {
				next[then] = map[int]float64{}
			}
			next[then][x.to] += set[i] * x.p
			mass[then] += set[i] * x.p
			all += set[i] * x.p
		}
	}
	return next, mass, all, false
}

// blind is what follows a step for somebody who only looks whether a goal has come: as long as none has, the click after it is
// (nearly) always the same one, whatever else came. A step that can take a goal away has to be looked at every time.
func (p *plan) blind(from int, pick []int) (miss []*Step, back int) {
	set, was := map[int]float64{from: 1}, []map[int]float64{}
	for len(was) <= blindMost {
		was = append(was, set)
		next, mass, all, seen := p.misses(set, pick)
		if seen {
			return miss, -1
		}
		var then *Step
		for s, m := range mass {
			if m >= blindShare*all {
				then = s
			}
		}
		if then == nil {
			return miss, -1
		}
		set = next[then]
		for k, old := range was { // the same again, as far as anybody can tell
			known := 0.0
			for i, m := range set {
				if _, ok := old[i]; ok {
					known += m
				}
			}
			if known >= blindShare*mass[then] {
				return miss, k
			}
		}
		miss = append(miss, then)
	}
	return miss[:blindMost], -1
}

// simple is a way that is easier to go, for whoever does not copy the item: where it depends on which useless modifier came what the
// next click is, the same click for all of them often costs hardly more, and then nobody has to look it up after every click (nixny, 30.12.: "blöd, dass man
// gezwungen wird zu kopieren").
func (p *plan) simple(pick []int, each float64) (*plan, []int) {
	c := *p // the other ways are worked out at the same time
	c.opts = slices.Clone(p.opts)
	p = &c
	worth := func(pick []int) float64 { mean, steps := p.mean(pick); return mean + each*steps }
	most := worth(pick) * simpleMost
	for _, from := range []int{0, p.hub} {
		_, at := p.path(from, pick, each)
		for _, i := range at {
			set := map[int]float64{i: 1}
			for range blindMost {
				next, mass, all, seen := p.misses(set, pick)
				if seen || all == 0 {
					break
				}
				steps := slices.SortedFunc(maps.Keys(mass), func(a, b *Step) int { return cmp.Compare(mass[b], mass[a]) })
				if mass[steps[0]] < blindShare*all {
					var best []int
					low := most
					for _, s := range steps[:min(3, len(steps))] {
						if s == nil {
							continue
						}
						try, there := slices.Clone(pick), 0.0
						for _, to := range next {
							for i, m := range to {
								if k := p.use(i, s); k >= 0 {
									try[i], there = k, there+m
								}
							}
						}
						if there < blindShare*all {
							continue
						}
						if x := worth(try); x <= low {
							best, low = try, x
						}
					}
					if best == nil {
						break
					}
					pick = best
					next, mass, _, _ = p.misses(set, pick)
					steps = slices.SortedFunc(maps.Keys(mass), func(a, b *Step) int { return cmp.Compare(mass[b], mass[a]) })
				}
				if len(steps) == 0 || steps[0] == nil { // with the other click there may be nothing left that misses
					break
				}
				set = next[steps[0]]
			}
		}
	}
	return p, pick
}

// use is the option of a situation with this step, -1 if it changes nothing there. One that does the same as a cheaper one is not
// among the options (Ask.plan), but it can be the click that needs no look at the item. Only simple's own copy of the plan gets it.
func (p *plan) use(i int, s *Step) int {
	if k := slices.IndexFunc(p.opts[i], func(o option) bool { return o.step == s }); k >= 0 || p.done[i] {
		return k
	}
	nr := slices.IndexFunc(p.other[Middle], func(d do) bool { return d.step == s })
	if nr < 0 {
		return -1
	}
	x := map[int]float64{}
	for t, c := range p.other[Middle][nr].on(p.at[i]) {
		t.first = false
		to, ok := p.index[t]
		if !ok {
			return -1
		}
		if c > 0 {
			x[to] += c
		}
	}
	if _, same := x[i]; len(x) == 0 || len(x) == 1 && same {
		return -1
	}
	o := option{step: s, nr: nr}
	for _, to := range slices.Sorted(maps.Keys(x)) {
		o.out = append(o.out, outcome{x[to], to})
	}
	p.opts[i] = append(slices.Clone(p.opts[i]), o)
	return len(p.opts[i]) - 1
}

// closer says whether one more goal is there.
func (p *plan) closer(from, to int) bool {
	for i := range p.goals {
		if !has(p.at[from].goal[i]) && has(p.at[to].goal[i]) {
			return true
		}
	}
	return false
}

// steps are all steps whose price is known, the cheapest first.
func (q *Ask) steps(b *bench) []do {
	var out []do
	add := func(step Step, on func(s situation) spread) {
		for _, id := range step.Uses {
			p := q.Price(id)
			if p <= 0 || math.IsNaN(p) {
				return
			}
			step.Price += p
		}
		out = append(out, do{&step, on})
	}
	is := func(s situation, r Rarity) bool { return s.rarity == uint8(r) }
	sides := func(plain string, omens [2]string, f func(on int, uses ...string)) {
		f(either, plain)
		f(prefix, plain, omens[prefix])
		f(suffix, plain, omens[suffix])
	}

	for _, c := range transmutes {
		if q.Item.Level < c.level {
			continue
		}
		add(Step{Do: "magic", Uses: []string{c.id}}, func(s situation) spread {
			if !is(s, Normal) {
				return nil
			}
			s.rarity = uint8(Magic)
			return b.add(s, b.from(c.level), either)
		})
	}
	for _, c := range augments {
		if q.Item.Level < c.level {
			continue
		}
		add(Step{Do: "augment", Uses: []string{c.id}}, func(s situation) spread {
			if !is(s, Magic) {
				return nil
			}
			return b.add(s, b.from(c.level), either)
		})
	}
	for _, c := range regals {
		if q.Item.Level < c.level {
			continue
		}
		add(Step{Do: "regal", Uses: []string{c.id}}, func(s situation) spread {
			if !is(s, Magic) {
				return nil
			}
			s.rarity = uint8(Rare)
			return b.add(s, b.from(c.level), either)
		})
	}
	add(Step{Do: "alchemy", Uses: []string{idAlchemy}}, func(s situation) spread {
		if is(s, Rare) || s.fractured() { // what a magic item has is lost
			return nil
		}
		d := spread{{rarity: uint8(Rare)}: 1}
		for range 4 {
			d = d.then(func(s situation) spread { return b.add(s, b.from(0), either) })
		}
		return d
	})
	for _, c := range exalts {
		if q.Item.Level < c.level {
			continue
		}
		sides(c.id, omenExalt, func(on int, uses ...string) {
			once := func(s situation) spread {
				if !is(s, Rare) {
					return nil
				}
				return b.add(s, b.from(c.level), on)
			}
			add(Step{Do: "exalt", Uses: uses}, once)
			add(Step{Do: "exalt", Uses: append(slices.Clone(uses), idExaltTwo)}, func(s situation) spread {
				if f := b.free(&s); f[0]+f[1] < 2 || on != either && f[on] < 2 {
					return nil
				}
				return once(s).then(once)
			})
		})
	}
	for _, c := range chaoses {
		if q.Item.Level < c.level {
			continue
		}
		swap := func(take func(s situation) spread, uses ...string) {
			add(Step{Do: "chaos", Uses: uses}, func(s situation) spread {
				if !is(s, Rare) {
					return nil
				}
				return take(s).then(func(s situation) spread { return b.add(s, b.from(c.level), either) })
			})
		}
		sides(c.id, omenChaos, func(on int, uses ...string) {
			swap(func(s situation) spread { return b.remove(s, on) }, uses...)
			swap(func(s situation) spread { return b.removeLowest(s, on) }, append(slices.Clone(uses), idWhittling)...)
		})
	}
	sides(idAnnul, omenAnnul, func(on int, uses ...string) {
		add(Step{Do: "annul", Uses: uses}, func(s situation) spread {
			if is(s, Normal) {
				return nil
			}
			return b.remove(s, on)
		})
	})
	add(Step{Do: "annul", Uses: []string{idAnnul, omenAnnulDark}}, func(s situation) spread {
		if s.desecrated == 0 {
			return nil
		}
		if s.desecrated >= 3 {
			return spread{b.without(s, s.desecrated): 1}
		}
		s.junk[s.desecrated-1]--
		s.desecrated = 0
		return spread{s: 1}
	})
	// Fractured modifiers multiply the situations by thirteen. With a cheap plain item they save nothing, with one for 200
	// exalted orbs up to a fifth: worth it as long as the answer still comes in a second or two.
	if len(q.Goals) <= 4 {
		add(Step{Do: "fracture", Uses: []string{idFracture}}, b.fracture)
	}
	for _, e := range q.essences(b) {
		if !e.swaps {
			add(Step{Do: "essence", Uses: []string{e.id}, Adds: e.mods}, func(s situation) spread {
				if !is(s, Magic) {
					return nil
				}
				s.rarity = uint8(Rare)
				return b.give(s, &e)
			})
			continue
		}
		sides(e.id, omenEssence, func(on int, uses ...string) {
			if on != either && !e.omens {
				return
			}
			add(Step{Do: "swap", Uses: uses, Adds: e.mods}, func(s situation) spread {
				if !is(s, Rare) {
					return nil
				}
				return b.swap(s, on, &e)
			})
		})
	}
	for _, c := range bones[q.Item.Base.boneKind()] {
		if q.Item.Level < c.level || c.most > 0 && q.Item.Level > c.most {
			continue
		}
		sides(c.id, omenBone, func(on int, uses ...string) {
			for _, lord := range b.lords() {
				for _, again := range []bool{false, true} {
					use := slices.Clone(uses)
					if lord != "" {
						use = append(use, omenLord[lord])
					}
					if again {
						use = append(use, idEchoes)
					}
					add(Step{Do: "bone", Uses: use}, func(s situation) spread {
						if !is(s, Rare) || s.desecrated != 0 {
							return nil
						}
						return b.desecrate(s, c.level, on, lord, again)
					})
				}
			}
		})
	}
	for _, c := range marks[q.Item.Base.kind()] {
		if q.Item.Level < c.level || c.most > 0 && q.Item.Level > c.most || len(q.Goals) > 3 {
			continue
		}
		for n := 1; n <= 6; n++ { // one of the material for each modifier it replaces
			uses := slices.Repeat([]string{c.id}, n)
			add(Step{Do: "forge", Uses: uses}, func(s situation) spread {
				if !is(s, Rare) {
					return nil
				}
				return b.forge(s, c.level, n)
			})
		}
	}
	if slices.ContainsFunc(q.Goals, func(g Goal) bool { return g.Mod.Blood }) {
		for _, v := range vials {
			if may := q.Item.bloodOf(v.tag); slices.ContainsFunc(may, func(m *Mod) bool { return b.goalOf(m) >= 0 }) {
				add(Step{Do: "blood", Uses: []string{v.id}}, func(s situation) spread {
					if !is(s, Rare) {
						return nil
					}
					return b.bleed(s, may)
				})
			}
		}
	}
	if q.New >= 0 {
		out = append(out, do{&Step{Do: "new", Price: q.New}, func(s situation) spread {
			if is(s, Normal) {
				return nil
			}
			return spread{situation{}: 1}
		}})
	}
	slices.SortStableFunc(out, func(a, b do) int { return cmp.Compare(a.step.Price, b.step.Price) })
	return out
}
