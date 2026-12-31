package craft

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// throwOne puts a random modifier on a real item, as the game does it by the rules: it knows nothing of situations. The best tiers
// of what is wanted are as rare as the middle guess says.
func (b *bag) throwOne(r *rand.Rand, it *Item, least, on int) {
	free, tags := it.slots(it.Rarity), it.tags()
	for _, h := range it.Mods {
		free[side(h.Suffix)]--
	}
	b.may = b.may[:0]
	all := 0.0
	for _, x := range b.all {
		m := x.Mod
		if free[side(m.Suffix)] <= 0 || on != either && on != side(m.Suffix) || m.Level < least && !(b.best[m.Type] < least && m.Level == b.best[m.Type]) ||
			slices.ContainsFunc(it.Mods, func(h Have) bool { return h.shares(m) }) || !m.fits(tags) {
			continue
		}
		b.may, all = append(b.may, x), all+x.weight
	}
	if len(b.may) == 0 {
		return
	}
	x, k := r.Float64()*all, 0
	for ; k < len(b.may)-1 && x >= b.may[k].weight; k++ {
		x -= b.may[k].weight
	}
	it.Mods = append(it.Mods, Have{Mod: b.may[k].Mod})
}

// bag is what can come onto an item at all.
type bag struct {
	all, may []thrown
	best     map[string]int // the level of the best tier, for each type
}

type thrown struct {
	*Mod
	weight float64
}

func newBag(q *Ask) *bag {
	b := &bag{best: map[string]int{}}
	for _, m := range q.Item.Base.Of() {
		if m.Level > q.Item.Level || m.Desecrated || m.Crafted {
			continue
		}
		x := thrown{m, 1}
		if slices.ContainsFunc(q.Goals, func(g Goal) bool { return g.Reached(m) }) {
			x.weight = Middle.weight(q.Item.Base, m)
		}
		b.all, b.best[m.Type] = append(b.all, x), max(b.best[m.Type], m.Level)
	}
	return b
}

// click does a step on a real item.
func (b *bag) click(t *testing.T, r *rand.Rand, it *Item, s *Step) {
	least, on, two := 0, either, false
	for _, list := range [][]orb{transmutes, augments, regals, exalts, chaoses} {
		for _, o := range list {
			if slices.Contains(s.Uses, o.id) {
				least = o.level
			}
		}
	}
	for _, id := range s.Uses {
		switch id {
		case omenExalt[prefix]:
			on = prefix
		case omenExalt[suffix]:
			on = suffix
		case idExaltTwo:
			two = true
		}
	}
	it.Mods = slices.Clone(it.Mods)
	away := func() { k := r.IntN(len(it.Mods)); it.Mods = slices.Delete(it.Mods, k, k+1) }
	switch s.Do {
	case "new":
		it.Rarity, it.Mods = Normal, nil
	case "magic":
		it.Rarity = Magic
		b.throwOne(r, it, least, either)
	case "augment":
		b.throwOne(r, it, least, either)
	case "regal":
		it.Rarity = Rare
		b.throwOne(r, it, least, either)
	case "alchemy":
		it.Rarity, it.Mods = Rare, nil
		for range 4 {
			b.throwOne(r, it, 0, either)
		}
	case "exalt":
		b.throwOne(r, it, least, on)
		if two {
			b.throwOne(r, it, least, on)
		}
	case "chaos":
		away()
		b.throwOne(r, it, least, either)
	case "annul":
		away()
	default:
		t.Fatalf("%s is not done here", s.Do)
	}
}

// The numbers a player sees, against thousands of real items crafted to the end by the same way: what it costs on average and with
// bad luck, how likely each step works, what each step costs with all that goes wrong, and what is left after it.
func TestAgainstRealItems(t *testing.T) {
	simple := func(id string) float64 { // what click can do
		if slices.Contains([]string{idAlchemy, idAnnul, idExaltTwo, omenExalt[prefix], omenExalt[suffix]}, id) ||
			slices.ContainsFunc(slices.Concat(transmutes[:2], augments[:2], regals[:2], exalts[:2], chaoses[:2]), func(o orb) bool { return o.id == id }) {
			return testPrice(id)
		}
		return 0
	}
	for n, q := range []*Ask{
		ask(t, "Sapphire Ring", 82, Normal, nil, "IncreasedLife6", "FireResist5"),
		ask(t, "Flexile Sabatons", 82, Normal, nil, "IncreasedLife8", "MovementVelocity4"),
		ask(t, "Heavy Belt", 80, Normal, nil, "IncreasedLife6", "FireResist4", "ColdResist4"),
		ask(t, "Heavy Belt", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "Strength3")}, {Mod: mod(t, "ColdResist2")}}, "IncreasedLife8", "FireResist5"),
		ask(t, "Gemini Bow", 82, Rare, []Have{{Mod: mod(t, "LocalAddedFireDamage7")}}, "LocalAddedFireDamage7", "LocalIncreasedPhysicalDamagePercent5"),
	} {
		t.Run(q.Item.Base.En, func(t *testing.T) {
			t.Parallel()
			q.Price = simple
			p := q.plan()
			_, pick := p.solve(q.Click, 1e9, nil, nil)
			w := p.way("best", pick, q.Click)
			_, at := p.path(0, pick, q.Click)
			r := rand.New(rand.NewPCG(31, uint64(n)))
			b := newBag(q)
			type visit struct{ n, hit, left float64 }
			seen, costs, clicks, strange := map[int]*visit{}, []float64{}, 0, 0
			for _, i := range at {
				seen[i] = &visit{}
			}
			for len(costs) < 20000 && clicks < 600_000 {
				it, i, cost := *q.Item, 0, 0.0
				var on []int // the steps of the path it came through, and what had been paid by then
				var paid []float64
				for !p.done[i] {
					s := p.opts[i][pick[i]].step
					if seen[i] != nil {
						on, paid = append(on, i), append(paid, cost)
					}
					b.click(t, r, &it, s)
					cost += s.Price
					clicks++
					next, ok := p.index[p.see(&it)]
					if !ok { // the sum knows the unwanted ones only on average
						strange++
						break
					}
					if v := seen[i]; v != nil && p.closer(i, next) && !p.lost(i, next) {
						v.hit++
					}
					i = next
				}
				if !p.done[i] {
					continue
				}
				costs = append(costs, cost)
				for k, i := range on {
					seen[i].n++
					seen[i].left += cost - paid[k]
				}
			}
			slices.Sort(costs)
			mean, sum := 0.0, 0.0
			for _, c := range costs {
				mean += c / float64(len(costs))
			}
			about := func(what string, got, want, by float64) {
				t.Logf("%s: %.4g, counted %.4g", what, want, got)
				if math.Abs(got-want) > by*want {
					t.Errorf("%s: %.4g is said, but %.4g comes out", what, want, got)
				}
			}
			t.Logf("%d items, %d clicks, %d left out", len(costs), clicks, strange)
			about("average", mean, w.Mean[Middle], 0.1)
			about("nine of ten", costs[len(costs)*9/10], w.Luck(0.9), 0.15)
			for k, s := range w.Path {
				sum += s.Cost
				name := s.Do + " " + strings.Join(s.Uses, " ")[len(cur):]
				if s.Do == "new" {
					name = "new"
				}
				if v := seen[at[k]]; v.n > 3000 {
					about(name+", still to pay", v.left/v.n, s.Cost+s.Left, 0.1)
					if s.Gets != nil && v.hit > 300 {
						about(name+", works", v.hit/v.n, s.Hit, 0.15)
					}
				}
			}
			near(t, "all steps together", sum, w.Mean[Middle], w.Mean[Middle]*1e-6)
			if strange > len(costs)/50 {
				t.Errorf("%d of %d are not known to the sum", strange, len(costs))
			}
		})
	}
}
