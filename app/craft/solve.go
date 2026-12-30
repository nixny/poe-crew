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
		g.evaluate(value, pick, stop, 1e-3, cost)
	}
	for round := range 200 {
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
				if k == now || may != nil && !may(i, o) {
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
				if same < 1-1e-12 && sum/(1-same) < best*(1-1e-6) {
					best, pick[i], changed = sum/(1-same), k, true
				}
			}
			value[i] = best
		}
		if !changed {
			break
		}
		exact := 1e-3 // the first rounds change nearly everything anyway
		if round > 2 {
			exact = 1e-7
		}
		g.evaluate(value, pick, stop, exact, cost)
	}
	return value, pick
}

// evaluate works out the values of a fixed policy. Rare modifiers take thousands of tries, and plain sweeps would need as
// many; but nearly all those tries come back to the same place, the plain item. With that place's value taken as given,
// all others follow from it in a few sweeps, as a fixed part and a share of it, and then it follows from itself. What
// still comes back elsewhere only shrinks by the same factor each time, so the rest of it can be added at once.
func (g *graph) evaluate(value []float64, pick []int, stop, exact float64, cost func(*Step) float64) {
	n := len(value)
	// The policy in one piece, situations met later first: steps mostly lead from earlier ones to later ones.
	type row struct {
		at, from, to int32
		cost         float64
	}
	rows, outs := make([]row, 0, n), make([]arrow, 0, 8*n)
	hub := g.hub
	for i := n - 1; i >= 0; i-- {
		if g.done[i] || pick[i] == giveUp || i == hub {
			continue
		}
		o, same := &g.opts[i][pick[i]], 0.0
		from := len(outs)
		for _, x := range o.out {
			if x.to == i {
				same += x.p
			} else {
				outs = append(outs, arrow{x.p, int32(x.to)})
			}
		}
		for k := from; k < len(outs); k++ {
			outs[k].p /= 1 - same
		}
		rows = append(rows, row{int32(i), int32(from), int32(len(outs)), cost(o.step) / (1 - same)})
	}
	base, share := make([]float64, n), make([]float64, n) // value = base + share × the hub's value
	for i := range base {
		if pick[i] == giveUp && !g.done[i] {
			base[i] = value[i] // giving up has its value already
		}
	}
	free := !g.done[hub] && pick[hub] != giveUp
	if free {
		base[hub], share[hub] = 0, 1
		for i := range value { // the values so far are a good start
			if i != hub && !g.done[i] && pick[i] != giveUp {
				base[i] = max(0, value[i]-value[hub])
				share[i] = 1
			}
		}
	} else {
		copy(base, value)
	}
	hubNow := func() float64 {
		if !free {
			return 0
		}
		o := &g.opts[hub][pick[hub]]
		b, s := cost(o.step), 0.0
		for _, x := range o.out {
			b, s = b+x.p*base[x.to], s+x.p*share[x.to]
		}
		if s >= 1-1e-13 {
			return stop
		}
		return min(stop, b/(1-s))
	}
	db0, db1, ds0, ds1 := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	sweep := func(db, ds []float64) {
		for _, r := range rows {
			b, s := r.cost, 0.0
			for _, x := range outs[r.from:r.to] {
				b += x.p * base[x.to]
				s += x.p * share[x.to]
			}
			db[r.at], ds[r.at] = b-base[r.at], s-share[r.at]
			base[r.at], share[r.at] = b, s
		}
	}
	small := func(db, ds []float64, h float64) bool {
		for _, r := range rows {
			if math.Abs(db[r.at]+h*ds[r.at]) > exact*(1+base[r.at]+h*share[r.at]) {
				return false
			}
		}
		return true
	}
	ahead := func(v, d0, d1 []float64) {
		num, den := 0.0, 0.0
		for _, r := range rows {
			num += d1[r.at] * d0[r.at]
			den += d0[r.at] * d0[r.at]
		}
		f := num / den
		if den == 0 || !(f > 0) || f >= 1-1e-12 {
			return
		}
		for _, r := range rows { // a value below 0 is nonsense: then not at all
			if v[r.at]+d1[r.at]*f/(1-f) < 0 {
				return
			}
		}
		for _, r := range rows {
			v[r.at] += d1[r.at] * f / (1 - f)
		}
	}
	last := math.Inf(1)
	for range 300 {
		for range 4 {
			sweep(db0, ds0)
		}
		sweep(db1, ds1)
		h := hubNow()
		if small(db1, ds1, h) && math.Abs(h-last) <= exact*(1+h) {
			break
		}
		last = h
		ahead(base, db0, db1)
		ahead(share, ds0, ds1)
	}
	h := hubNow()
	for i := range value {
		if !g.done[i] && pick[i] != giveUp {
			value[i] = min(stop, base[i]+share[i]*h)
		}
	}
	if free {
		value[hub] = h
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
	g.evaluate(value, pick, math.Inf(1), 1e-7, cost)
	return value[0]
}

const (
	runs     = 2000
	runSteps = 4_000_000 // in all; a very long way is walked less often
)

// walk goes the way many times, because the average alone says little about luck. It returns the costs, the lowest first,
// and how often each step was needed on average.
func (g *graph) walk(pick []int, seed uint64) (costs []float64, uses map[*Step]float64) {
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
	}
	for s := range uses {
		uses[s] /= float64(len(costs))
	}
	slices.Sort(costs)
	return costs, uses
}
