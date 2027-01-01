package craft

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"
)

// TestWild asks for anything on anything: each kind of item, in any state it can come to, with any goals. No answer may be nonsense, and
// what it says has to come out when it is played. WILD sets how many per class, WILDSEED which ones.
func TestWild(t *testing.T) {
	per, seed := 2, uint64(1)
	if n, _ := strconv.Atoi(os.Getenv("WILD")); n > 0 {
		per = n
	}
	if n, _ := strconv.Atoi(os.Getenv("WILDSEED")); n > 0 {
		seed = uint64(n)
	}
	classes := map[string][]*Base{}
	for _, b := range Bases() {
		classes[b.Class] = append(classes[b.Class], b)
	}
	for class, bases := range classes {
		t.Run(class, func(t *testing.T) {
			t.Parallel()
			h := fnv.New64()
			h.Write([]byte(class))
			for n := range per {
				wild(t, rand.New(rand.NewPCG(h.Sum64(), seed*1000+uint64(n))), bases)
			}
		})
	}
}

func wild(t *testing.T, r *rand.Rand, bases []*Base) {
	b := bases[r.IntN(len(bases))]
	level := []int{84, 82, 75, 65, 50, 20, 1 + r.IntN(100)}[r.IntN(7)]
	// A real history: a few clicks of anything that can be clicked.
	p := NewKit(&Item{Base: b, Level: level}, nil).Play(nil)
	if r.IntN(3) > 0 {
		for range r.IntN(7) {
			var can []Tool
			for _, x := range p.Kit.ToolBox() {
				if x.Do == "forge" || x.Do == "blood" {
					for i := range p.Mods {
						if x.Marks = []int{i}; p.Why(x) == "" {
							can = append(can, x)
							break
						}
					}
				} else if p.Why(x) == "" {
					can = append(can, x)
				}
			}
			if len(can) == 0 {
				break
			}
			next, _ := p.Use(r, can[r.IntN(len(can))])
			if len(next.Well) > 0 {
				next, _ = next.Take(r, r.IntN(len(next.Well)))
			}
			p = next
		}
	}
	it := p.Now()
	// Goals: anything it can have, and some of what is on it.
	var goals []Goal
	choices := (&Found{Item: *it}).Choices()
	for _, h := range it.Mods {
		if r.IntN(2) == 0 {
			goals = append(goals, Goal{Mod: h.Mod})
		}
	}
	for range 1 + r.IntN(3) {
		c := choices[r.IntN(len(choices))]
		goals = append(goals, Goal{Mod: c.Tiers[r.IntN(len(c.Tiers))]})
	}
	if goals = goals[:min(len(goals), 4)]; r.IntN(3) == 0 && len(goals) > 1 {
		n := 1 + r.IntN(len(goals))
		need := 1 + r.IntN(n)
		for i := range n {
			goals[i].Any = need
		}
	}
	price := func(id string) float64 {
		if p := testPrice(id); p > 0 {
			return p
		}
		return 30
	}
	q := &Ask{Item: it, Goals: goals, Price: price, New: []float64{1, 1, 40, -1}[r.IntN(4)], Keep: true, Click: 0.5}
	name := fmt.Sprintf("%s %d, %d mods, %d goals (any %d), new %.0f", b.En, level, len(it.Mods), len(goals), goals[0].Any, q.New)
	for _, h := range it.Mods {
		name += fmt.Sprintf(" +%s%s", h.ID, map[bool]string{true: "!"}[h.Fractured])
	}
	for _, g := range goals {
		name += " >" + g.Mod.ID
	}
	start := time.Now()
	ways, err := q.Ways()
	took := time.Since(start)
	if took > 60*time.Second {
		t.Errorf("%s: %v to work out", name, took)
	}
	met := Met(goals, func(i int) bool {
		return slices.ContainsFunc(it.Mods, func(h Have) bool { return goals[i].Reached(h.Mod) })
	})
	if met {
		return
	}
	if err != nil {
		if !errors.Is(err, ErrTogether) && !errors.Is(err, ErrNever) && !errors.Is(err, ErrNoWay) {
			t.Errorf("%s: %v", name, err)
		}
		return
	}
	if len(ways) == 0 {
		t.Errorf("%s: no way and no error", name)
	}
	for _, w := range ways {
		if !(w.Mean[Middle] > 0) || !(w.Mean[Even] > 0) || w.Works <= 0 || w.Works > 1+1e-9 || w.Next == nil || len(w.Path) == 0 {
			t.Errorf("%s: %s says %v, works %v", name, w.Kind, w.Mean, w.Works)
			continue
		}
		g := w.Guide()
		if g == nil || w.Kind == "fast" || w.Steps > 5000 { // of a very long way too few tries come to their end
			continue
		}
		out := g.Run(player(q), true, 1500, 1500*time.Millisecond, 7)
		if len(out.Costs) < 60 {
			continue // too long a way to say anything
		}
		spread := 0.0
		for _, c := range out.Costs {
			spread += (c - out.Mean()) * (c - out.Mean())
		}
		n := float64(len(out.Costs))
		if off := math.Abs(out.Mean() - w.Mean[Middle]); out.Lost*50 > len(out.Costs) || off > 0.12*w.Mean[Middle]+5*math.Sqrt(spread/n/n) {
			t.Errorf("%s: %s, first %s, said %.0f, counted %.0f in %d tries, %d lost", name, w.Kind, w.Next.Do, w.Mean[Middle], out.Mean(), len(out.Costs), out.Lost)
			if out.Lost > 0 {
				t.Log(g.losing(player(q)))
			}
		}
	}
}

// losing plays until a try gets lost and says where.
func (g *Guide) losing(begin *Play) string {
	r := rand.New(rand.NewPCG(7, 99))
	for range 3000 {
		p, first, was := begin, true, "the beginning"
		for n := range runSteps / 20 {
			i, ok := g.at(p, first)
			if !ok || !g.p.done[i] && g.pick[i] == giveUp {
				return fmt.Sprintf("after %d clicks, %s: known %v, %+v with %s", n, was, ok, g.p.see(p.Now()), modNames(p))
			}
			if first = false; g.p.done[i] {
				break
			}
			if n == runSteps/20-1 {
				return "too many clicks"
			}
			t := p.toolOf(g.p.opts[i][g.pick[i]].step)
			if t.Do != "new" && p.Why(*t) != "" {
				return fmt.Sprintf("after %d clicks %v is refused: %s, %+v with %s", n, *t, p.Why(*t), g.p.see(p.Now()), modNames(p))
			}
			was = fmt.Sprint(modNames(p), " by ", *t)
			p, _ = p.Use(r, *t)
			if len(p.Well) > 0 {
				k, _ := g.best(p, r)
				p, _ = p.Take(r, k)
			}
		}
	}
	return "not found again"
}

func modNames(p *Play) (s string) {
	for _, m := range p.Mods {
		s += fmt.Sprintf(" %s%s%s", m.ID, map[bool]string{true: "!"}[m.Fractured], map[bool]string{true: "*"}[m.Made])
	}
	return s
}
