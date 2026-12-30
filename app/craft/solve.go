package craft

import (
	"math"
	"math/rand/v2"
	"slices"
)

// The best way as a whole, not step by step: every situation the item can be in has a price, namely what it still costs
// from there on average, and in every situation the step with the lowest price is taken. This is a Markov decision
// process, solved by improving a policy until nothing can be improved.

type outcome struct {
	p  float64
	to int
}

// option is a step that is possible in a situation.
type option struct {
	step *Step
	nr   int // of the step
	out  []outcome
}

type graph struct {
	opts [][]option // per situation, the cheapest first; none and not done: only giving up is left
	done []bool
	hub  int // the situation most ways come back to
}

type arrow struct {
	p  float64
	to int32
}

const giveUp = -1

// solve returns what every situation still costs from there on, and the option to take there (giveUp: stop). each is
// counted for every step on top of its price, stop is what giving up costs, and may says which options may be used (nil:
// all). pick is a policy to start from, or nil.
func (g *graph) solve(each, stop float64, may func(int, *option) bool, pick []int) ([]float64, []int) {
	n := len(g.opts)
	value := make([]float64, n)
	if pick == nil {
		pick = make([]int, n)
		for i := range pick {
			pick[i] = giveUp
		}
	} else {
		pick = slices.Clone(pick)
	}
	cost := func(s *Step) float64 { return s.Price + each }
	for i := range value {
		if !g.done[i] {
			value[i] = stop
		}
	}
	if pick[0] != giveUp {
		g.evaluate(value, pick, stop, cost)
	}
	fresh := true // the values are exactly those of the policy
	for round := 0; round < 4000; round++ {
		changed := false
		for i := n - 1; i >= 0; i-- {
			if g.done[i] {
				continue
			}
			best, now := value[i], pick[i]
			for k := range g.opts[i] {
				o := &g.opts[i][k]
				c := cost(o.step)
				if c >= best { // and all after it cost more still
					break
				}
				if k == now && fresh || may != nil && !may(i, o) {
					continue
				}
				sum, same := c, 0.0
				for _, x := range o.out {
					if x.to == i { // a step back to the same situation: again
						same += x.p
					} else {
						sum += x.p * value[x.to]
					}
				}
				if same < 1-1e-12 && sum/(1-same) < best*(1-1e-9) {
					best, pick[i], changed = sum/(1-same), k, true
				}
			}
			value[i] = best
		}
		if !changed && fresh {
			break
		}
		// Working out a policy costs as much as many looks at all options, so it has some rounds to get better first.
		if fresh = !changed || round%5 == 4; fresh {
			g.evaluate(value, pick, stop, cost)
		}
	}
	return value, pick
}

// evaluate works out the values of a fixed policy, exactly. Rare modifiers take thousands of tries, so going through the
// situations again and again until nothing changes would take as many rounds. But nearly all tries come back to the same
// place, the plain item. With that place taken as given, few circles are left: groups of situations that lead to each
// other. They are taken in order, what comes last first; inside a group one situation after the other is taken out by
// going past it. Every value is then a fixed part and a chance not to come back to the plain item, and that gives its own.
func (g *graph) evaluate(value []float64, pick []int, stop float64, cost func(*Step) float64) {
	n := len(value)
	base, leave := make([]float64, n), make([]float64, n)
	hub := g.hub
	free := !g.done[hub] && pick[hub] != giveUp
	fixed := func(i int) bool { return g.done[i] || pick[i] == giveUp || i == hub && free }
	for i := range base {
		if !(i == hub && free) && fixed(i) {
			leave[i] = 1
			if !g.done[i] {
				base[i] = value[i] // giving up has its value already
			}
		}
	}
	at := make([]int32, n) // where in its group a situation is
	for i := range at {
		at[i] = -1
	}
	g.groups(pick, fixed, func(group []int32) {
		if len(group) == 1 {
			i := group[0]
			o, same, b, l := &g.opts[i][pick[i]], 0.0, 0.0, 0.0
			for _, x := range o.out {
				if x.to == int(i) {
					same += x.p
				} else {
					b, l = b+x.p*base[x.to], l+x.p*leave[x.to]
				}
			}
			if same >= 1 {
				base[i], leave[i] = stop, 1
				return
			}
			base[i], leave[i] = (cost(o.step)+b)/(1-same), l/(1-same)
			return
		}
		g.circle(group, at, pick, base, leave, stop, cost)
	})
	h := 0.0
	if free {
		o := &g.opts[hub][pick[hub]]
		b, l := cost(o.step), 0.0
		for _, x := range o.out {
			b, l = b+x.p*base[x.to], l+x.p*leave[x.to]
		}
		if h = stop; l > 0 {
			h = min(stop, b/l)
		}
		value[hub] = h
	}
	for i := range value {
		if !fixed(i) {
			value[i] = base[i]
			if l := 1 - leave[i]; l > 0 && free {
				value[i] += l * h
			}
			value[i] = min(stop, value[i])
		}
	}
}

// groups calls f for every group of situations that lead to each other under a policy, those that others lead to first
// (Tarjan's way to find them).
func (g *graph) groups(pick []int, fixed func(int) bool, f func(group []int32)) {
	type frame struct{ at, next int32 }
	n := len(pick)
	seen, low, on := make([]int32, n), make([]int32, n), make([]bool, n)
	var stack []int32
	var calls []frame
	count := int32(0)
	enter := func(i int) {
		count++
		seen[i], low[i], on[i] = count, count, true
		stack, calls = append(stack, int32(i)), append(calls, frame{int32(i), 0})
	}
	for i := range n {
		if seen[i] > 0 || fixed(i) {
			continue
		}
		for enter(i); len(calls) > 0; {
			c := &calls[len(calls)-1]
			at := c.at
			if out := g.opts[at][pick[at]].out; int(c.next) < len(out) {
				to := out[c.next].to
				c.next++
				if fixed(to) {
					continue
				}
				if seen[to] == 0 {
					enter(to)
				} else if on[to] {
					low[at] = min(low[at], seen[to])
				}
				continue
			}
			calls = calls[:len(calls)-1]
			if len(calls) > 0 {
				up := calls[len(calls)-1].at
				low[up] = min(low[up], low[at])
			}
			if low[at] == seen[at] {
				k := slices.Index(stack, at)
				for _, x := range stack[k:] {
					on[x] = false
				}
				f(stack[k:])
				stack = stack[:k]
			}
		}
	}
}

// circle works out one group. at is all -1, before and after.
func (g *graph) circle(group, at []int32, pick []int, base, leave []float64, stop float64, cost func(*Step) float64) {
	type row struct {
		out         []arrow // inside the group, in order; places in it, not situations
		b, l, other float64 // what is certain so far; the chance to be done; the chance to be out of the group
		in          []int32 // who leads here; some may not any more
		gone        bool
	}
	rows := make([]row, len(group))
	for k, i := range group {
		at[i] = int32(k)
	}
	for k, i := range group {
		o, r := &g.opts[i][pick[i]], &rows[k]
		r.b = cost(o.step)
		for _, x := range o.out {
			if to := at[x.to]; to >= 0 {
				r.out = append(r.out, arrow{x.p, to})
				rows[to].in = append(rows[to].in, int32(k))
			} else {
				r.b, r.l, r.other = r.b+x.p*base[x.to], r.l+x.p*leave[x.to], r.other+x.p
			}
		}
		slices.SortFunc(r.out, func(a, b arrow) int { return int(a.to - b.to) })
	}
	order := make([]int32, 0, len(group))
	var merged []arrow
	for range rows {
		best, least := int32(-1), math.MaxInt
		for k := range rows { // the one that makes the fewest new arrows
			if r := &rows[k]; !r.gone && len(r.in)*len(r.out) < least {
				best, least = int32(k), len(r.in)*len(r.out)
			}
		}
		r := &rows[best]
		r.gone = true
		order = append(order, best)
		away := r.other // summed up rather than 1 minus the rest: that would lose very small chances
		kept := r.out[:0]
		for _, x := range r.out {
			if x.to != best {
				away += x.p
				kept = append(kept, x)
			}
		}
		r.out = kept
		if away <= 0 { // it never ends
			r.b, r.l, r.other, away = stop, 1, 1, 1
		}
		for x := range r.out {
			r.out[x].p /= away
		}
		r.b, r.l, r.other = r.b/away, r.l/away, r.other/away
		for _, k := range r.in {
			q := &rows[k]
			if q.gone {
				continue
			}
			x, ok := slices.BinarySearchFunc(q.out, best, func(a arrow, to int32) int { return int(a.to - to) })
			if !ok {
				continue
			}
			p := q.out[x].p
			q.b, q.l, q.other = q.b+p*r.b, q.l+p*r.l, q.other+p*r.other
			merged = merged[:0]
			u, v := q.out, r.out
			for len(u) > 0 || len(v) > 0 {
				switch {
				case len(u) > 0 && u[0].to == best:
					u = u[1:]
				case len(v) == 0 || len(u) > 0 && u[0].to < v[0].to:
					merged, u = append(merged, u[0]), u[1:]
				case len(u) > 0 && u[0].to == v[0].to:
					merged, u, v = append(merged, arrow{u[0].p + p*v[0].p, u[0].to}), u[1:], v[1:]
				default:
					merged = append(merged, arrow{p * v[0].p, v[0].to})
					rows[v[0].to].in = append(rows[v[0].to].in, k)
					v = v[1:]
				}
			}
			q.out = append(q.out[:0], merged...)
		}
	}
	for _, k := range slices.Backward(order) {
		r := &rows[k]
		for _, x := range r.out {
			r.b, r.l = r.b+x.p*rows[x.to].b, r.l+x.p*rows[x.to].l
		}
		base[group[k]], leave[group[k]] = r.b, r.l
	}
	for _, i := range group {
		at[i] = -1
	}
}

// follow is the graph of one policy alone, from situation 0 on, with chances of its own.
func (g *graph) follow(pick []int, out func(i int, o *option) []outcome) (*graph, []int) {
	f, index := &graph{}, map[int]int{0: 0}
	for at := []int{0}; len(f.opts) < len(at); {
		i := at[len(f.opts)]
		if i == g.hub {
			f.hub = len(f.opts)
		}
		f.done = append(f.done, g.done[i])
		if g.done[i] || pick[i] == giveUp {
			f.opts = append(f.opts, nil)
			continue
		}
		o := g.opts[i][pick[i]]
		o.out = slices.Clone(out(i, &o))
		for k, x := range o.out {
			n, ok := index[x.to]
			if !ok {
				n = len(at)
				index[x.to] = n
				at = append(at, x.to)
			}
			o.out[k].to = n
		}
		f.opts = append(f.opts, []option{o})
	}
	only := make([]int, len(f.opts))
	for i, os := range f.opts {
		if len(os) == 0 {
			only[i] = giveUp
		}
	}
	return f, only
}

// average is what cost adds up to from situation 0 on, with stop for giving up.
func (g *graph) average(pick []int, stop float64, cost func(*Step) float64) float64 {
	value := make([]float64, len(g.opts))
	for i := range value {
		if !g.done[i] && pick[i] == giveUp {
			value[i] = stop
		}
	}
	g.evaluate(value, pick, math.Inf(1), cost)
	return value[0]
}

const (
	runs     = 2000
	runSteps = 4_000_000 // in all; a very long way is walked less often
)

// walk goes the way many times, because the average alone says little about luck. It returns the costs, the lowest first,
// and how often each step was needed on average.
//
// done are the costs of those tries that ended with the goals: price and success belong together, the failed tries are
// often the cheap ones.
func (g *graph) walk(pick []int, seed uint64) (costs, done []float64, uses map[*Step]float64) {
	r := rand.New(rand.NewPCG(seed, 22))
	uses = map[*Step]float64{}
	for steps := 0; len(costs) < runs && (steps < runSteps || len(costs) < 100); {
		cost, i, here := 0.0, 0, 0
		for ; !g.done[i] && pick[i] != giveUp && here < runSteps/20; here++ {
			o := &g.opts[i][pick[i]]
			cost += o.step.Price
			uses[o.step]++
			x := r.Float64()
			for _, t := range o.out {
				i = t.to
				if x -= t.p; x < 0 {
					break
				}
			}
		}
		steps += here
		costs = append(costs, cost)
		if g.done[i] {
			done = append(done, cost)
		}
	}
	for s := range uses {
		uses[s] /= float64(len(costs))
	}
	slices.Sort(costs)
	slices.Sort(done)
	return costs, done, uses
}

// tooLong is how many steps a way may take on average to be walked. One that takes longer is like throwing the same die
// again and again, and for that the spread of the costs is known.
const tooLong = 10_000

// far is what walk tells, for a way that is too long: mean is what it costs, works how often it ends with the goals.
func (g *graph) far(pick []int, mean, works float64) (costs, done []float64, uses map[*Step]float64) {
	uses = map[*Step]float64{}
	for i, os := range g.opts {
		if !g.done[i] && pick[i] != giveUp {
			if s := os[pick[i]].step; uses[s] == 0 {
				uses[s] = g.average(pick, 0, func(x *Step) float64 {
					if x == s {
						return 1
					}
					return 0
				})
			}
		}
	}
	for k := range runs {
		costs = append(costs, -mean*math.Log(1-(float64(k)+0.5)/runs))
		if int(float64(k+1)*works) > int(float64(k)*works) {
			done = append(done, costs[k])
		}
	}
	return costs, done, uses
}
