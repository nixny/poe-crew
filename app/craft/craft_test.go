package craft

import (
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// prices of an hour in the league of 1.0, 30.12.2026, in exalted orbs.
var testPrices = map[string]float64{
	"CurrencyUpgradeToMagic": 0.27, "CurrencyUpgradeToMagic2": 0.45, "CurrencyUpgradeToMagic3": 18.2,
	"CurrencyAddModToMagic": 0.28, "CurrencyAddModToMagic2": 0.48, "CurrencyAddModToMagic3": 67.5,
	"CurrencyUpgradeMagicToRare": 1.05, "CurrencyUpgradeMagicToRare2": 3.15, "CurrencyUpgradeMagicToRare3": 26.9,
	"CurrencyAddModToRare": 1, "CurrencyAddModToRare2": 6.3, "CurrencyAddModToRare3": 992,
	"CurrencyRerollRare": 30.8, "CurrencyRerollRare2": 86.6, "CurrencyRerollRare3": 1610,
	"CurrencyUpgradeToRare": 1.3, "CurrencyRemoveMod": 214, "CurrencyFractureRare": 1460,
	"OmenOnChaosLowestLevelMod": 2186, "OmenOnChaosPrefix": 2649, "OmenOnChaosSuffix": 2590,
	"OmenOnExaltAddTwoMods": 6.6, "OmenOnExaltAddPrefixes": 23.6, "OmenOnExaltAddSuffixes": 13.2,
	"OmenOnAnnulRemovePrefixes": 3328, "OmenOnAnnulRemoveSuffixes": 2895, "OmenOnAnnulRemoveAbyssMod": 7331,
	"OmenOnAbyssRerollOptions": 1013, "OmenOnAbyssAddPrefixes": 127, "OmenOnAbyssAddSuffixes": 97,
	"OmenOnAbyssGuarenteeLichTypeMod1": 2.5, "OmenOnAbyssGuarenteeLichTypeMod2": 4.9, "OmenOnAbyssGuarenteeLichTypeMod3": 16.2,
	"OmenOnPerfectEssencePrefix": 76, "OmenOnPerfectEssenceSuffix": 161,
	"AbyssalBenchTicketWeapon": 3.9, "AbyssalBenchTicketWeaponHigh": 2950, "AbyssalBenchTicketArmour": 6.5, "AbyssalBenchTicketArmourHigh": 947,
	"AbyssalBenchTicketJewellery": 35.8, "AbyssalBenchTicketJewelleryHigh": 956,
	"ConquerorsReforgeWeapon": 304, "ConquerorsReforgeWeaponHigh": 2434, "ConquerorsReforgeArmour": 148, "ConquerorsReforgeArmourHigh": 2498,
	"ConquerorsReforgeJewellery": 692, "ConquerorsReforgeJewelleryHigh": 2502,
	"CurrencyGreaterEssenceLife": 2.3, "CurrencyGreaterEssenceFireResist": 3.4, "CurrencyGreaterEssenceSpeed": 16.2, "CurrencyGreaterEssencePhysical": 2.7,
	"CurrencyPerfectEssenceLife": 2.8, "CurrencyCorruptedEssenceHysteria": 239,
}

func testPrice(id string) float64 { return testPrices[id[len(cur):]] }

func mod(t testing.TB, id string) *Mod {
	m := lists().byID[id]
	if m == nil {
		t.Fatalf("no modifier %s", id)
	}
	return m
}

func ask(t testing.TB, base string, level int, r Rarity, have []Have, goals ...string) *Ask {
	b := FindBase(base)
	if b == nil {
		t.Fatalf("no base %s", base)
	}
	q := &Ask{Item: &Item{Base: b, Level: level, Rarity: r, Mods: have}, Price: testPrice, New: 1, Click: 3.7}
	for _, g := range goals {
		q.Goals = append(q.Goals, Goal{Mod: mod(t, g)})
	}
	return q
}

// Every step in every situation leads somewhere with a chance of 1 in all, and no situation has more than it can.
func TestChancesAddUp(t *testing.T) {
	t.Parallel()
	for _, q := range []*Ask{
		ask(t, "Sapphire Ring", 82, Normal, nil, "IncreasedLife8", "FireResist6", "ColdResist6"),
		ask(t, "Heavy Belt", 60, Rare, []Have{{Mod: mod(t, "IncreasedLife3")}, {Mod: mod(t, "Strength2"), Fractured: true}}, "IncreasedLife7", "FireResist5"),
		ask(t, "Attuned Wand", 82, Rare, nil, "EssenceSpellSkillLevel1H1", "SpellCriticalStrikeChance4"),
		ask(t, "Linen Belt", 82, Rare, []Have{{Mod: mod(t, "AttackerTakesDamage6")}}, "AbyssModBeltAmanamuSuffixThornsBaseCriticalStrikeChance", "IncreasedLife5"),
	} {
		p := q.plan()
		for i := range p.opts {
			if f := p.free(&p.at[i]); f[0] < 0 || f[1] < 0 {
				t.Fatalf("%+v holds too much: %v", p.at[i], f)
			}
			for _, o := range p.opts[i] {
				for g := range p.other {
					sum := 0.0
					for _, x := range p.after(p.other[g][o.nr], p.at[i]) {
						if x.p < 0 || x.p > 1+1e-9 {
							t.Fatalf("%v %v: chance %v", p.at[i], o.step, x.p)
						}
						sum += x.p
					}
					if math.Abs(sum-1) > 1e-9 {
						t.Fatalf("%v %v: chances add up to %v", p.at[i], o.step, sum)
					}
				}
			}
		}
		t.Logf("%s: %d situations", q.Item.Base.En, len(p.at))
	}
}

func show(t *testing.T, q *Ask) []*Way {
	t.Helper()
	began := time.Now()
	ways, err := q.Ways()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s, level %d, %d goals: %v", q.Item.Base.En, q.Item.Level, len(q.Goals), time.Since(began).Round(time.Millisecond))
	name := func(s *Step) string {
		n := s.Do
		for _, u := range s.Uses {
			n += " " + u[len(cur):]
		}
		return n
	}
	for _, w := range ways {
		t.Logf("  %s: works %.2f, mean %.0f, luck %.0f/%.0f/%.0f, clicks %.0f; next %s, hit %.3f, lose %.2f", w.Kind, w.Works, w.Mean,
			w.Luck(0.1), w.Luck(0.5), w.Luck(0.9), w.Steps, name(w.Next), w.Hit, w.Lose)
		for _, u := range w.Uses[:min(4, len(w.Uses))] {
			t.Logf("      %.1f × %s (%.1f)", u.Times, name(u.Step), u.Price)
		}
	}
	return ways
}

func TestWaysLook(t *testing.T) {
	t.Parallel()
	ring := show(t, ask(t, "Sapphire Ring", 82, Normal, nil, "IncreasedLife8", "FireResist6", "ColdResist6"))
	for _, w := range ring[1:] {
		switch {
		case w.Kind == "cheap" && w.Mean[Middle] >= ring[0].Mean[Middle], w.Kind == "fast" && w.Steps >= ring[0].Steps:
			t.Errorf("%s is not", w.Kind)
		}
	}
	show(t, ask(t, "Heavy Belt", 80, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "FireResist6")}, {Mod: mod(t, "Strength2")}}, "IncreasedLife8", "FireResist5", "ColdResist5", "LightningResist5"))
	show(t, ask(t, "Sapphire Ring", 82, Normal, nil, "IncreasedLife8", "AddedFireDamage9", "IncreasedMana10", "FireResist6", "ColdResist6", "LightningResist6"))
	show(t, ask(t, "Gemini Bow", 82, Normal, nil, "LocalIncreasedPhysicalDamagePercent7", "LocalAddedPhysicalDamage8", "LocalIncreasedAttackSpeed3"))
}

// The whole way, for somebody who wants to see it: it begins with the next click, comes to an end, and every step in it
// can work.
func TestPath(t *testing.T) {
	t.Parallel()
	for _, q := range []*Ask{
		ask(t, "Sekhema Sandals", 82, Rare, []Have{{Mod: mod(t, "MovementVelocity5")}, {Mod: mod(t, "IncreasedLife6")}, {Mod: mod(t, "FireResist7")}}, "MovementVelocity5", "IncreasedLife6", "FireResist7", "ColdResist5", "LightningResist5"),
		ask(t, "Gemini Bow", 82, Normal, nil, "LocalIncreasedPhysicalDamagePercent7", "LocalAddedPhysicalDamage8", "LocalIncreasedAttackSpeed3"),
		ask(t, "Heavy Belt", 80, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "FireResist6")}, {Mod: mod(t, "Strength2")}}, "IncreasedLife8", "FireResist5", "ColdResist5", "LightningResist5"),
		// The best way leads over another item here.
		ask(t, "Sekhema Sandals", 67, Rare, []Have{{Mod: mod(t, "LifeRegeneration8_")}, {Mod: mod(t, "ReducedLocalAttributeRequirements1")}, {Mod: mod(t, "LocalEnergyShieldAndStunThreshold1")}, {Mod: mod(t, "ReducedFreezeDuration2")}}, "ReducedFreezeDuration2", "IncreasedMana7", "FireResist5"),
	} {
		for _, w := range show(t, q) {
			if len(w.Path) == 0 || len(w.Path) > 12 || w.Path[0].Step != w.Next {
				t.Fatalf("%s %s: %d steps", q.Item.Base.En, w.Kind, len(w.Path))
			}
			got := 0
			for _, h := range q.Goals {
				if slices.ContainsFunc(q.Item.Mods, func(m Have) bool { return h.Reached(m.Mod) }) {
					got++
				}
			}
			for i, s := range w.Path {
				if s.Do == "new" {
					got = 0
				}
				got += s.Wins
				if s.Have != got {
					t.Errorf("%s %s, step %d: %d goals there, counted %d", q.Item.Base.En, w.Kind, i+1, s.Have, got)
				}
				if s.Hit <= 0 || s.Hit > 1+1e-9 || s.Wins > len(s.Gets) || (s.Wins > 0) != (len(s.Gets) > 0) || s.Hit < 0.99 && s.Else == nil && w.Works > 0.99 {
					t.Errorf("%s %s, step %d: %+v", q.Item.Base.En, w.Kind, i+1, s)
				}
			}
			if w.Works > 0.99 && got < len(q.Goals) {
				t.Errorf("%s %s ends with %d of %d", q.Item.Base.En, w.Kind, got, len(q.Goals))
			}
			if n := len(w.Fresh); n > 0 && (w.Fresh[0].Do == "new" || w.Fresh[n-1].Have < len(q.Goals)) {
				t.Errorf("%s %s with a new one: %+v", q.Item.Base.En, w.Kind, w.Fresh)
			}
		}
	}
}

func near(t *testing.T, what string, got, want, by float64) {
	t.Helper()
	if math.Abs(got-want) > by*max(1, math.Abs(want)) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// The solver against sums done by hand.
func TestSolveByHand(t *testing.T) {
	a, b, back := &Step{Do: "a", Price: 1}, &Step{Do: "b", Price: 10}, &Step{Do: "new", Price: 2}
	// 0 -a-> done 1/4, else stays: 4 tries. -b-> always done: 10. So 4.
	g := &graph{done: []bool{false, true}, opts: [][]option{{{step: a, out: []outcome{{0.75, 0}, {0.25, 1}}}, {step: b, out: []outcome{{1, 1}}}}, nil}}
	v, pick := g.solve(0, 1e9, nil, nil)
	near(t, "tries", v[0], 4, 1e-6)
	if pick[0] != 0 {
		t.Error("the dear step was taken")
	}
	// When a click counts 5 more: a is 4 × 6 = 24, b is 15.
	if v, pick = g.solve(5, 1e9, nil, nil); pick[0] != 1 {
		t.Error("the quick step was not taken")
	}
	near(t, "quick", v[0], 15, 1e-6)
	// 0 -a-> 1; 1 -a-> done 1/10, else spoilt (2); 2 -new-> 0. V0 = 1+V1, V1 = 1+0.9·(2+V0): V0 = 38.
	g = &graph{done: []bool{false, false, false, true}, opts: [][]option{
		{{step: a, out: []outcome{{1, 1}}}}, {{step: a, out: []outcome{{0.9, 2}, {0.1, 3}}}}, {{step: back, out: []outcome{{1, 0}}}}, nil}}
	v, pick = g.solve(0, 1e9, nil, nil)
	near(t, "starting over", v[0], 38, 1e-6)
	costs, _, _ := g.walk(pick, 1)
	sum := 0.0
	for _, c := range costs {
		sum += c
	}
	near(t, "walked", sum/float64(len(costs)), 38, 0.08)
	// Without a way back it ends in 2, and giving up costs 7: V0 = 2 + 0.9·7.
	g.opts[2] = nil
	v, pick = g.solve(0, 7, nil, nil)
	near(t, "giving up", v[0], 7, 1e-6) // 8.3 to try, 7 to leave it
	if v, pick = g.solve(0, 100, nil, nil); pick[0] != 0 {
		t.Error("gave up too early")
	}
	near(t, "trying", v[0], 92, 1e-6)
}

// The best way against plain value iteration, which is slow but has no tricks.
func TestSolvePlain(t *testing.T) {
	t.Parallel()
	q := ask(t, "Heavy Belt", 60, Magic, []Have{{Mod: mod(t, "IncreasedLife7")}}, "IncreasedLife6", "FireResist3")
	p := q.plan()
	value, _ := p.solve(0, 1e9, nil, nil)
	plain := make([]float64, len(p.at))
	for range 3000 {
		for i := len(plain) - 1; i >= 0; i-- {
			if p.done[i] {
				continue
			}
			best := math.Inf(1)
			for _, o := range p.opts[i] {
				v := o.step.Price
				for _, x := range o.out {
					v += x.p * plain[x.to]
				}
				best = min(best, v)
			}
			plain[i] = best
		}
	}
	for i := range plain {
		near(t, "value", value[i], plain[i], 1e-3)
	}
	t.Logf("%d situations, %.1f from the start", len(plain), plain[0])
}

// The situations against single throws with real modifiers: groups, sides and levels one by one.
func TestAddAgainstThrows(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	for _, c := range []struct {
		base  string
		level int
		have  []string
		goals []string
	}{
		{"Sapphire Ring", 82, nil, []string{"IncreasedLife8", "FireResist6", "ColdResist6"}},
		{"Sapphire Ring", 70, []string{"IncreasedLife3", "Strength2", "ColdResist7"}, []string{"IncreasedLife7", "FireResist4", "ColdResist6"}},
		{"Gemini Bow", 82, []string{"LocalAddedFireDamage2", "LocalAddedColdDamage3", "LocalAddedLightningDamage5"}, []string{"LocalIncreasedAttackSpeed3"}},
	} {
		q := ask(t, c.base, c.level, Rare, nil, c.goals...)
		for _, h := range c.have {
			q.Item.Mods = append(q.Item.Mods, Have{Mod: mod(t, h)})
		}
		b := newBench(q.Item, q.Goals, Even)
		want, got := b.add(b.see(q.Item), b.from(0), either), map[situation]float64{}
		open := q.Item.Open()
		const n = 200000
		for range n {
			it := *q.Item
			it.Mods = append(slices.Clone(it.Mods), Have{Mod: open[r.IntN(len(open))]})
			got[b.see(&it)] += 1.0 / n
		}
		for s := range got {
			if want[s] == 0 {
				t.Errorf("%s: %+v came up, but should not", c.base, s)
			}
		}
		for s, p := range want { // what an unwanted modifier takes out of the pool is only known on average
			near(t, c.base, got[s], p, 0.012)
		}
	}
}

func TestRules(t *testing.T) {
	q := ask(t, "Sapphire Ring", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "Strength2")}, {Mod: mod(t, "Dexterity2")}, {Mod: mod(t, "AddedFireDamage2")}},
		"IncreasedLife7", "FireResist6")
	b := newBench(q.Item, q.Goals, Even)
	s := b.see(q.Item)
	if f := b.free(&s); f != [2]int{1, 1} {
		t.Errorf("free: %v", f)
	}
	// Removing: one of four, the wanted one with 1/4.
	d := b.remove(s, either)
	less := s
	less.junk[suffix]--
	near(t, "life lost", d[b.without(s, 3)], 0.25, 1e-9)
	near(t, "a suffix gone", d[less], 0.5, 1e-9)
	// A suffix omen never touches the life.
	for x := range b.remove(s, suffix) {
		if x.goal[0] != there {
			t.Error("the omen for suffixes took a prefix")
		}
	}
	// Four can be fractured: each with 1/4. With a desecrated one among them only three can: not possible.
	near(t, "life fractured", b.fracture(s)[b.lock(s, 3)], 0.25, 1e-9)
	dark := s
	dark.desecrated = 1 + suffix
	if b.fracture(dark) != nil {
		t.Error("three are not enough for a Fracturing Orb")
	}
	// Nothing takes away what is fractured.
	for x := range b.remove(b.lock(s, 3), either) {
		if x.goal[0] != thereLocked {
			t.Error("a fractured modifier is gone")
		}
	}
	// One crafted modifier at most, and it stays the one when fractured.
	life := &essence{mods: []*Mod{mod(t, "IncreasedLife7")}}
	made := situation{rarity: uint8(Rare), junk: [2]uint8{1, 1}, crafted: 1 + suffix}
	if b.give(made, life) != nil || b.swap(made, either, life) != nil {
		t.Error("a second crafted modifier")
	}
	if b.give(b.lock(made, 1+suffix), life) != nil {
		t.Error("a second crafted modifier beside a fractured one")
	}
	// A full side makes a Perfect Essence take one of that side.
	full := situation{rarity: uint8(Rare), junk: [2]uint8{3, 2}}
	for x, p := range b.swap(full, either, life) {
		if x.junk != [2]uint8{2, 2} || x.goal[0] != there || p != 1 {
			t.Errorf("swap on a full side: %+v %v", x, p)
		}
	}
	// The minimum level: tiers below it are out, but the best tier of a kind that has none above stays.
	from := b.from(50)
	for _, m := range b.pool {
		if m.Type == "AllAttributes" && m.Level >= 50 {
			t.Skip("the example has changed")
		}
	}
	if from.want[0] == 0 || from.junk[0] >= b.from(0).junk[0] {
		t.Error("the minimum level does nothing")
	}
	// Rings that have other places.
	if n := (&Item{Base: FindBase("Penumbra Ring")}).slots(Rare); n != [2]int{5, 1} {
		t.Errorf("Penumbra Ring: %v", n)
	}
	if n := (&Item{Base: FindBase("Penumbra Ring")}).slots(Magic); n != [2]int{3, 0} {
		t.Errorf("a magic Penumbra Ring: %v", n)
	}
}

// One more modifier on any kind of item, against the list of all that could come: what comes out has to be the same
// situations, with nearly the same chances. Every kind of item, with goals and modifiers by chance.
func TestAddEverywhere(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(3, 4))
	seen, tried, worst := map[*Base]bool{}, 0, 0.0
	for _, list := range lists().bases {
		for _, base := range list {
			if seen[base] || base.Class == "" {
				continue
			}
			seen[base] = true
		}
	}
	bases := slices.SortedFunc(maps.Keys(seen), func(a, b *Base) int { return strings.Compare(a.En, b.En) })
	for _, base := range bases {
		pool := base.Of()
		if len(pool) < 10 {
			continue
		}
		for range 3 {
			q := &Ask{Item: &Item{Base: base, Level: 40 + r.IntN(45), Rarity: Rare}}
			for range 1 + r.IntN(4) {
				q.Goals = append(q.Goals, Goal{Mod: pool[r.IntN(len(pool))]})
				if q.Check() != nil {
					q.Goals = q.Goals[:len(q.Goals)-1]
				}
			}
			for range r.IntN(5) {
				if open := q.Item.Open(); len(open) > 0 {
					q.Item.Mods = append(q.Item.Mods, Have{Mod: open[r.IntN(len(open))]})
				}
			}
			open := q.Item.Open()
			if len(q.Goals) == 0 || len(open) == 0 {
				continue
			}
			tried++
			b := newBench(q.Item, q.Goals, Even)
			s := b.see(q.Item)
			if x, y := q.Item.Free(); b.free(&s) != [2]int{x, y} {
				t.Fatalf("%s %+v: free %v, not %d and %d", base.En, s, b.free(&s), x, y)
			}
			want, got := map[situation]float64{}, b.add(s, b.from(0), either)
			for _, m := range open {
				it := *q.Item
				it.Mods = append(slices.Clone(it.Mods), Have{Mod: m})
				want[b.see(&it)] += 1 / float64(len(open))
			}
			sum := 0.0
			for x, p := range got {
				sum += p
				worst = max(worst, math.Abs(p-want[x]))
				if p > 0.002 && want[x] == 0 {
					t.Errorf("%s, goals %v, has %v: %+v with %.4f cannot come", base.En, names(q.Goals), have(q.Item), x, p)
				}
			}
			for x, p := range want {
				if p > 0.02 && got[x] == 0 {
					t.Errorf("%s, goals %v, has %v: %+v with %.4f is left out", base.En, names(q.Goals), have(q.Item), x, p)
				}
			}
			near(t, base.En, sum, 1, 1e-9)
		}
	}
	t.Logf("%d questions, %d kinds of items, chances off by %.3f at most", tried, len(bases), worst)
}

func names(goals []Goal) (out []string) {
	for _, g := range goals {
		out = append(out, g.Mod.ID)
	}
	return out
}

func have(it *Item) (out []string) {
	for _, h := range it.Mods {
		out = append(out, h.ID)
	}
	return out
}

// Rules that once were wrong.
func TestRulesFixed(t *testing.T) {
	step := func(q *Ask, b *bench, do string, last string) func(situation) spread {
		for _, d := range q.steps(b) {
			if d.step.Do == do && d.step.Uses[len(d.step.Uses)-1] == last {
				return d.on
			}
		}
		t.Fatalf("no %s with %s", do, last)
		return nil
	}
	// The Omen of Light takes the desecrated modifier, and then there is none.
	q := ask(t, "Sapphire Ring", 82, Rare, nil, "IncreasedLife7", "FireResist6")
	b := newBench(q.Item, q.Goals, Even)
	s := situation{rarity: uint8(Rare), junk: [2]uint8{0, 2}, desecrated: 1 + suffix}
	near(t, "Omen of Light", step(q, b, "annul", omenAnnulDark)(s)[situation{rarity: uint8(Rare), junk: [2]uint8{0, 1}}], 1, 1e-9)
	// Alchemy takes a magic item too, and nothing of it stays.
	for x := range step(q, b, "alchemy", idAlchemy)(situation{rarity: uint8(Magic), junk: [2]uint8{1, 1}}) {
		if n := b.used(&x); n[0]+n[1] != 4 {
			t.Errorf("alchemy: %+v", x)
		}
	}
	// Whittling goes by the real levels, and only for the item as it was copied.
	q = ask(t, "Sapphire Ring", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "FireResist2"), Made: true}, {Mod: mod(t, "Strength8")}}, "IncreasedLife8", "ColdResist6")
	b = newBench(q.Item, q.Goals, Even)
	s = b.see(q.Item)
	if len(b.removeLowest(s, either)) > 0 {
		t.Error("Whittling where the levels are not known")
	}
	s.first = true
	for x, p := range b.removeLowest(s, either) {
		if p != 1 || x.junk != [2]uint8{0, 1} || x.crafted != 0 || x.goal[0] != there {
			t.Errorf("Whittling: %+v %v", x, p)
		}
	}
	// The Essence of the Breach adds a fractured one.
	q = ask(t, "Sapphire Ring", 82, Rare, nil, "EssenceBreach")
	b = newBench(q.Item, q.Goals, Even)
	for _, e := range q.essences(b) {
		for x := range b.swap(situation{rarity: uint8(Rare), junk: [2]uint8{1, 0}}, either, &e) {
			if x.goal[0] != thereLocked {
				t.Errorf("Breach: %+v", x)
			}
		}
	}
	// Fire and cold on one wand shut each other out.
	q = ask(t, "Attuned Wand", 82, Normal, nil, "GlobalFireSpellGemsLevelWeaponPrefix3", "FreezeDamageIncrease3")
	if err := q.Check(); !errors.Is(err, ErrTogether) {
		t.Errorf("fire and cold: %v", err)
	}
	// Nothing can desecrate a jewel, and then it says so.
	q = ask(t, "Ruby", 82, Normal, nil, "AbyssModJewelSuffixIncreasedStrength")
	if _, err := q.Ways(); !errors.Is(err, ErrNoWay) {
		t.Errorf("a desecrated jewel: %v", err)
	}
}

func TestCheck(t *testing.T) {
	ring := func(level int, goals ...string) *Ask { return ask(t, "Sapphire Ring", level, Normal, nil, goals...) }
	for _, c := range []struct {
		q    *Ask
		want error
	}{
		{ring(82, "IncreasedLife7", "FireResist6"), nil},
		{ring(82), ErrGoals},
		{ring(82, "FireResist6", "FireResist5"), ErrTogether},
		{ring(82, "FireResist6", "ColdResist5", "LightningResist5", "Strength2"), ErrTogether}, // four suffixes
		{ring(10, "FireResist8"), ErrNever},
		{ring(82, "LocalIncreasedAttackSpeed3"), ErrNever},
	} {
		if err := c.q.Check(); !errors.Is(err, c.want) || c.want == nil && err != nil {
			t.Errorf("%v: %v, want %v", c.q.Goals, err, c.want)
		}
	}
	q := ring(82, "FireResist6")
	q.Item.Stuck = "corrupted"
	if _, err := q.Ways(); !errors.Is(err, ErrStuck) {
		t.Error("a corrupted item was crafted on")
	}
	q = ask(t, "Sapphire Ring", 82, Rare, []Have{{Mod: mod(t, "FireResist2"), Fractured: true}}, "FireResist6")
	if ways, err := q.Ways(); err != nil || !ways[0].Dead || ways[0].Next.Do != "new" { // that one stays for good: only another ring can
		t.Errorf("a fractured lower tier is in the way: %v", err)
	}
	if q.New = -1; !q.Blocked() {
		t.Error("a fractured lower tier is in the way, and it is not said")
	} else if _, err := q.Ways(); !errors.Is(err, ErrTogether) {
		t.Errorf("a fractured lower tier is in the way, and there is no other ring: %v", err)
	}
}

// The same question gets the same answer, to the last digit.
func TestSameAnswer(t *testing.T) {
	t.Parallel()
	ways := func() string {
		w, err := ask(t, "Heavy Belt", 60, Normal, nil, "IncreasedLife6", "FireResist3").Ways()
		if err != nil || len(w) == 0 {
			t.Fatal(w, err)
		}
		var b strings.Builder
		for _, x := range w {
			b.WriteString(x.Kind)
			for _, m := range append(x.Mean[:], x.Steps, x.Luck(0.5), x.Luck(0.9), x.Hit[1], x.Works) {
				b.WriteString(fmt.Sprintf(" %v", m))
			}
		}
		return b.String()
	}
	if a, b := ways(), ways(); a != b {
		t.Errorf("%s\n%s", a, b)
	}
}

// What the ways say has to agree with itself, also where no plain item can be bought and where they are very long.
func TestWaysAgree(t *testing.T) {
	t.Parallel()
	cheap := func(id string) float64 { // the seven basic orbs alone
		if slices.Contains([]string{transmutes[0].id, augments[0].id, regals[0].id, exalts[0].id, chaoses[0].id, idAlchemy, idAnnul}, id) {
			return testPrice(id)
		}
		return 0
	}
	for _, c := range []struct {
		q     *Ask
		new   float64
		price func(string) float64
	}{
		{ask(t, "Heavy Belt", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "Strength3")}, {Mod: mod(t, "ColdResist2")}}, "IncreasedLife8", "FireResist6"), -1, testPrice},
		{ask(t, "Primed Quiver", 75, Normal, nil, "AttackCriticalStrikeMultiplier6", "Dexterity6"), 2000, testPrice},
		{ask(t, "Sapphire Ring", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "Strength3")}}, "IncreasedLife8", "FireResist6", "ColdResist6"), 200, testPrice},
		{ask(t, "Sapphire Ring", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "Strength3")}}, "IncreasedLife8", "FireResist8", "ColdResist8"), 1, cheap},
	} {
		c.q.New, c.q.Price = c.new, c.price
		ways, err := c.q.Ways()
		if err != nil || len(ways) == 0 {
			t.Fatalf("%s: %v", c.q.Item.Base.En, err)
		}
		for _, w := range ways {
			sum, most := 0.0, w.Costs[len(w.Costs)-1]
			for _, x := range w.Costs {
				sum += x / float64(len(w.Costs))
			}
			near(t, w.Kind+" average", sum/w.Mean[Middle], 1, 0.15)
			near(t, w.Kind+" works", w.Within(most), w.Works, 0.05)
			if w.Within(most/4) > w.Within(most/2) || w.Works > 0.995 && w.Mean[Even] > w.Mean[Careful]*1.001 { // one that can fail also fails cheaply
				t.Errorf("%s: %v %v %v", w.Kind, w.Mean, w.Within(most/4), w.Within(most/2))
			}
		}
	}
}

// Nobody is told to put a half-finished item away for a gain smaller than what the chances are known to.
func TestGoesOn(t *testing.T) {
	q := ask(t, "Heavy Belt", 80, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "FireResist6")}, {Mod: mod(t, "Strength2")}}, "IncreasedLife8", "FireResist5", "ColdResist5", "LightningResist5")
	q.New = 5
	ways, err := q.Ways()
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range ways {
		if w.Kind == "on" && w.Mean[Middle] <= 1.05*ways[0].Mean[Middle] || i > 0 && w.Kind == "best" {
			t.Errorf("%s %v beside %v", w.Kind, w.Mean, ways[0].Mean)
		}
	}
	if ways[0].Next.Do == "new" {
		t.Errorf("another item for %v", ways[0].Mean)
	}
}

func TestReadTogether(t *testing.T) { // two ways are worked out at once: they only read what they share
	q := ask(t, "Gemini Bow", 60, Magic, []Have{{Mod: mod(t, "LocalAddedFireDamage7")}}, "LocalAddedFireDamage7", "LocalIncreasedPhysicalDamagePercent6")
	b := newBench(q.Item, q.Goals, Even)
	n := len(b.byMin)
	for _, d := range q.steps(b) {
		for _, s := range []situation{{}, {rarity: uint8(Magic)}, {rarity: uint8(Rare)}, {rarity: uint8(Rare), junk: [2]uint8{2, 2}}} {
			d.on(s)
		}
	}
	if len(b.byMin) != n || len(b.dark) != len(omenLord)+1 {
		t.Error("something was worked out late")
	}
}

// Physical spell levels keep Ignite away, but come all the same when Ignite is there already.
func TestOneWay(t *testing.T) {
	q := ask(t, "Attuned Wand", 82, Normal, nil, "IgniteChanceIncrease4")
	b := newBench(q.Item, q.Goals, Even)
	w := b.ward(mod(t, "GlobalPhysicalSpellGemsLevelWeaponPrefix1"))
	if !w.bar.has(0) || w.kept != 0 {
		t.Errorf("physical levels: %+v", w)
	}
	with := situation{rarity: uint8(Rare)}
	with.goal[0] = there
	if _, _, ok := b.put(with, w, prefix); !ok {
		t.Error("physical levels do not come beside Ignite")
	}
	if t1, _, ok := b.put(situation{rarity: uint8(Rare)}, w, prefix); !ok || t1.goal[0] == missing {
		t.Error("physical levels do not block Ignite")
	}
}

// The first step is never one after which another item is next whatever comes of it.
func TestFirstStepLeadsOn(t *testing.T) {
	q := ask(t, "Ruby Ring", 82, Rare, []Have{{Mod: mod(t, "FireResist6")}, {Mod: mod(t, "Dexterity2")}, {Mod: mod(t, "Strength2")}, {Mod: mod(t, "IncreasedLife2")}}, "FireResist5", "ColdResist5")
	for _, w := range show(t, q) {
		if w.Next.Do == "exalt" && len(w.Path) > 1 && w.Path[1].Do == "new" {
			t.Errorf("%s: an exalted orb for nothing, then a new one", w.Kind)
		}
	}
}

// A hit counts only where the way goes on with it.
func TestHitGoesOn(t *testing.T) {
	q := ask(t, "Sekhema Sandals", 45, Magic, []Have{{Mod: mod(t, "LocalIncreasedEnergyShieldPercent1")}}, "IncreasedLife5", "LightningResist1", "MovementVelocity2", "ItemFoundRarityIncrease1")
	for _, w := range show(t, q) {
		if s := w.Path[0]; s.Do == "alchemy" && (s.Hit > 0.3 || s.Else == nil || s.Else.Do != "new") {
			t.Errorf("%s: %+v", w.Kind, s)
		}
	}
}

// The cheap way is the cheapest one there is, and never dearer than another one that is shown.
func TestCheapest(t *testing.T) {
	for n, q := range []*Ask{
		ask(t, "Flexile Sabatons", 82, Normal, nil, "IncreasedLife9"),
		ask(t, "Ruby Ring", 82, Normal, nil, "FireResist5", "ColdResist5"),
		ask(t, "Sekhema Sandals", 82, Normal, nil, "MovementVelocity5", "FireResist5", "ColdResist5"),
		ask(t, "Flexile Sabatons", 82, Normal, nil, "IncreasedLife9", "ColdResist6", "MovementVelocity4"),
		ask(t, "Topaz Ring", 82, Normal, nil, "IncreasedLife6", "Strength5", "ColdResist4", "FireResist4"),
		ask(t, "Sekhema Sandals", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife6")}, {Mod: mod(t, "FireResist5")}}, "MovementVelocity5", "FireResist5", "ColdResist5"),
	} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			p := q.plan()
			_, pick := p.solve(0, 1e9, nil, nil) // clicks count nothing at all
			least, _ := p.mean(pick)
			ways, err := q.Ways()
			i := slices.IndexFunc(ways, func(w *Way) bool { return w.Kind == "cheap" })
			if err != nil || len(ways) == 0 {
				t.Fatal("no way", err)
			}
			cheap := ways[max(i, 0)] // the balanced one is the cheap one, too
			if cheap.Mean[Middle] > 1.005*least {
				t.Errorf("%.1f, and it can be had for %.1f", cheap.Mean[Middle], least)
			}
			if cheap.Unseen < 0.999*cheap.Mean[Middle] || cheap.Unseen > 1.15*cheap.Mean[Middle] {
				t.Errorf("without a look %.1f, with one %.1f", cheap.Unseen, cheap.Mean[Middle])
			}
			for _, w := range ways {
				if w.Works > 0.995 && w.Mean[Middle] < 0.999*cheap.Mean[Middle] {
					t.Errorf("%s costs %.1f, the cheap way %.1f", w.Kind, w.Mean[Middle], cheap.Mean[Middle])
				}
			}
		})
	}
}

// Whoever only copies the item when a goal has come follows the way all the same: what the steps say comes next without a look is
// next, whatever useless modifier came, and that costs hardly more.
func TestBlind(t *testing.T) {
	t.Parallel()
	known, all := 0, 0
	for n, q := range []*Ask{
		ask(t, "Sapphire Ring", 82, Normal, nil, "IncreasedLife8", "FireResist6", "ColdResist6"),
		ask(t, "Sekhema Sandals", 82, Normal, nil, "MovementVelocity5", "FireResist5", "ColdResist5"),
		ask(t, "Flexile Sabatons", 82, Normal, nil, "IncreasedLife9"),
		ask(t, "Flexile Sabatons", 82, Normal, nil, "IncreasedLife9", "ColdResist6", "MovementVelocity4"),
		ask(t, "Sekhema Sandals", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife6")}, {Mod: mod(t, "FireResist5")}}, "MovementVelocity5", "FireResist5", "ColdResist5"),
	} {
		p, each := q.plan(), q.Click/10
		_, pick := p.solve(each, 1e9, nil, nil)
		worth := func(p *plan, pick []int) float64 { mean, steps := p.mean(pick); return mean + each*steps }
		was := worth(p, pick)
		easy, on := p.simple(pick, each)
		if now := worth(easy, on); now > was*(simpleMost+1e-9) {
			t.Errorf("%d: the easier way costs %.0f instead of %.0f", n, now, was)
		}
		rnd := rand.New(rand.NewPCG(1, uint64(n)))
		path, at := p.easyPath(0, pick, each, easy, on)
		first := pick
		p = easy
		for i, s := range path {
			pick := slices.Clone(on)
			pick[at[i]] = first[at[i]]
			if s.Hit < 0.995 {
				if all++; len(s.Miss) > 0 {
					known++
				}
			}
			right, wrong := 0, 0
			for range 3000 {
				now, then := at[i], append([]*Step{s.Step}, s.Miss...)
				for k := 0; ; {
					o := &p.opts[now][pick[now]]
					x, to := rnd.Float64(), 0
					for to < len(o.out)-1 && x >= o.out[to].p {
						x -= o.out[to].p
						to++
					}
					next := o.out[to].to
					if o.step.Do != "new" && p.lost(now, next) {
						t.Fatalf("%d: %v takes a goal away, and nobody looks", n, o.step)
					}
					if p.done[next] || p.closer(now, next) {
						break
					}
					if k++; k == len(then) {
						if s.Back < 0 {
							break
						}
						k = s.Back
					}
					if pick[next] == giveUp || p.opts[next][pick[next]].step != then[k] {
						wrong++
						break
					}
					right++
					now = next
				}
				if len(s.Miss) == 0 {
					break
				}
			}
			if len(s.Miss) > 0 && float64(wrong) > 0.08*float64(right+wrong) {
				t.Errorf("%d, step %d (%v): %d of %d clicks are not the ones that were said", n, i+1, s.Step, wrong, right+wrong)
			}
		}
	}
	if known*4 < all*3 {
		t.Errorf("only %d of %d steps go on without a look", known, all)
	}
}

// Where the click is exchanged for one that needs no look at the item, nothing may be left that misses (31.12.: that ended the app).
func TestSimpleLeavesNothing(t *testing.T) {
	t.Parallel()
	for _, n := range []uint64{13, 42} { // the prices have to be odd for it
		q := ask(t, "Ruby Ring", 82, Magic, []Have{{Mod: mod(t, "ChaosResist6")}, {Mod: mod(t, "IncreasedMana11")}},
			"ItemFoundRarityIncreasePrefix1", "ManaLeech2", "IncreasedAccuracy3")
		q.New, q.Click = -1, []float64{1, 0.02, 5}[n%3]
		q.Price = func(id string) float64 {
			h := fnv.New64a()
			h.Write([]byte(id))
			return math.Exp(rand.New(rand.NewPCG(h.Sum64(), n)).Float64()*8 - 2)
		}
		if _, err := q.Ways(); err != nil {
			t.Fatalf("%d: %v", n, err)
		}
	}
}

// A mistake while the ways are worked out comes to the caller, who can catch it.
func TestMistakeStaysWithTheCaller(t *testing.T) {
	done := false
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "wrong") || !done {
			t.Errorf("caught %v, the other one done: %v", r, done)
		}
	}()
	var all together
	all.run(func() { panic("wrong") })
	all.run(func() { done = true })
	all.wait()
}
