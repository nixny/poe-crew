package craft

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

func player(q *Ask) *Play { return NewKit(q.Item, q.Goals).Play(nil) }

// Whatever currency is used on whatever item: what was said before the click is what comes, as often as it was said, and the item never
// has more than it can.
func TestPlayOdds(t *testing.T) {
	for n, q := range []*Ask{
		ask(t, "Greatsword", 81, Rare, []Have{{Mod: mod(t, "LocalIncreasedPhysicalDamagePercent4")}, {Mod: mod(t, "LocalIncreasedAttackSpeed3")}, {Mod: mod(t, "Strength3")}, {Mod: mod(t, "LocalAddedColdDamageTwoHand4")}}, "LocalIncreasedPhysicalDamagePercent6", "LocalIncreasedAttackSpeed3", "LocalAddedFireDamageTwoHand5"),
		ask(t, "Sapphire Ring", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife6")}, {Mod: mod(t, "FireResist4")}, {Mod: mod(t, "ColdResist2")}, {Mod: mod(t, "Strength2")}, {Mod: mod(t, "IncreasedMana4")}, {Mod: mod(t, "AddedFireDamage4")}}, "IncreasedLife6", "ChaosResist4"),
		ask(t, "Heavy Belt", 60, Magic, []Have{{Mod: mod(t, "IncreasedLife5")}}, "IncreasedLife4", "FireResist4"),
		ask(t, "Sekhema Sandals", 82, Normal, nil, "MovementVelocity4", "FireResist4"),
		ask(t, "Gemini Bow", 82, Rare, []Have{{Mod: mod(t, "LocalAddedFireDamage7"), Fractured: true}, {Mod: mod(t, "LocalIncreasedAttackSpeed3")}, {Mod: mod(t, "LocalIncreasedPhysicalDamagePercent3"), Dark: true}}, "LocalIncreasedAttackSpeed3"),
		ask(t, "Ruby", 82, Rare, []Have{{Mod: mod(t, "JewelFireDamage")}, {Mod: mod(t, "JewelLifeRegeneration")}, {Mod: mod(t, "JewelArmour")}}, "JewelFireDamage", "CraftedJewelAdditionalSuffixAllowed", "JewelCriticalDamage"),
		ask(t, "Time-Lost Sapphire", 82, Rare, []Have{{Mod: mod(t, "JewelRadiusColdDamage")}, {Mod: mod(t, "JewelRadiusManaonKill")}}, "JewelRadiusColdDamage", "JewelRadiusCastSpeed"),
		ask(t, "Topaz Ring", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife6")}, {Mod: mod(t, "FireResist4")}, {Mod: mod(t, "ColdResist2")}, {Mod: mod(t, "IncreasedMana4")}}, "ConquerorsMarakethRingReservationEfficiency1", "AlloyAttackSpeedRing1"),
	} {
		t.Run(q.Item.Base.En, func(t *testing.T) {
			t.Parallel()
			p, r, tried := player(q), rand.New(rand.NewPCG(5, uint64(n))), 0
			for _, tool := range p.ToolBox() {
				sets := [][]string{nil}
				for _, o := range p.OmensFor(tool.Do) {
					sets = append(sets, []string{o})
					if o == idExaltTwo || o == idEchoes || o == idWhittling {
						sets = append(sets, []string{p.OmensFor(tool.Do)[1], o})
					}
				}
				for _, set := range sets {
					tool.Omens, tool.Marks = set, nil
					if tool.Do == "forge" {
						tool.Marks = []int{0, 1}
					} else if tool.Do == "blood" {
						tool.Marks = []int{1}
					}
					if why := p.Why(tool); why != "" {
						continue
					}
					tried++
					name := strings.TrimPrefix(strings.ReplaceAll(strings.Join(tool.Uses(), " "), cur, ""), "Currency")
					o, hit, lose := p.Odds(tool), 0.0, 0.0
					const runs = 5000
					gone, come := make([]float64, len(p.Mods)), map[*Mod]float64{}
					for range runs {
						now, c := p.Use(r, tool)
						for _, x := range c.Gone {
							gone[slices.IndexFunc(p.Mods, func(y Piece) bool { return y.Mod == x.Mod })] += 1.0 / runs
						}
						if tool.Do == "forge" {
							for _, x := range c.Come {
								come[x.Mod] += 1.0 / runs / float64(len(c.Come))
							}
						} else if len(c.Come) > 0 { // of two or four the first: what is said is for one throw
							come[c.Come[0].Mod] += 1.0 / runs
						}
						got := func(m *Mod) bool { g := p.Goal(m); return g >= 0 && !p.has(g) }
						won := slices.ContainsFunc(c.Come, func(x Piece) bool { return got(x.Mod) || tool.Do == "alchemy" && p.Goal(x.Mod) >= 0 })
						if len(now.Well) > 0 {
							for _, m := range now.Well {
								come[m] += 1.0 / runs
							}
							won = slices.ContainsFunc(now.Well, got)
							if now.Echo {
								won = won || slices.ContainsFunc(now.Others(r).Well, got)
							}
							now, _ = now.Take(r, r.IntN(len(now.Well)))
						}
						if won {
							hit += 1.0 / runs
						}
						if slices.ContainsFunc(c.Gone, func(x Piece) bool { return p.Goal(x.Mod) >= 0 }) {
							lose += 1.0 / runs
						}
						it := now.Now()
						if n := it.slots(it.Rarity); now.count(prefix) > n[prefix] || now.count(suffix) > n[suffix] {
							t.Fatalf("%s: %d and %d", name, now.count(prefix), now.count(suffix))
						}
						for i, x := range now.Mods {
							if slices.ContainsFunc(now.Mods[:i], func(y Piece) bool { return y.shares(x.Mod) }) || x.Level > it.Level {
								t.Fatalf("%s: %s cannot be there", name, x.ID)
							}
						}
					}
					near(t, name+" hit", hit, o.Hit, 0.035)
					near(t, name+" lose", lose, o.Lose, 0.035)
					for i, x := range o.Gone {
						near(t, name+" gone", gone[i], x, 0.035)
					}
					sum := 0.0
					for _, x := range o.Come {
						sum += x.P
						near(t, name+" "+x.ID, come[x.Mod], x.P, 0.035)
						delete(come, x.Mod)
					}
					if want := map[bool]float64{true: 3, false: 1}[o.Shown]; len(o.Come) > 0 && math.Abs(sum-want) > 0.1 {
						t.Errorf("%s: %v in all", name, sum)
					}
					if tool.Do != "divine" {
						for m := range come {
							t.Errorf("%s: %s came and was not said", name, m.ID)
						}
					}
				}
			}
			t.Logf("%d ways to click", tried)
		})
	}
}

// Playing the way to its end thousands of times comes to what the way says it costs, with every currency there is.
func TestGuide(t *testing.T) {
	for _, q := range []*Ask{
		ask(t, "Sapphire Ring", 82, Normal, nil, "IncreasedLife7", "FireResist6"),
		ask(t, "Sekhema Sandals", 82, Normal, nil, "MovementVelocity5", "FireResist5", "ColdResist5"),
		ask(t, "Heavy Belt", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "Strength3")}}, "IncreasedLife8", "FireResist6", "ColdResist6"),
		ask(t, "Greatsword", 81, Rare, []Have{{Mod: mod(t, "GlobalMeleeSkillGemLevelTwoHandWeapon4"), Fractured: true}}, "GlobalMeleeSkillGemLevelTwoHandWeapon4", "LocalIncreasedPhysicalDamagePercent6", "LocalIncreasedAttackSpeed6"),
	} {
		t.Run(q.Item.Base.En, func(t *testing.T) {
			t.Parallel()
			if q.Item.Fractured() {
				q.New = -1
			}
			q.Keep = true
			ways, err := q.Ways()
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range ways {
				g := w.Guide()
				if g == nil {
					continue
				}
				p := player(q)
				left, next, ok := g.At(p, true)
				if !ok || next == nil || math.Abs(left/w.Mean[Middle]-1) > 1e-6 {
					t.Errorf("%s: %v, %v left of %v", w.Kind, next, left, w.Mean[Middle])
				}
				for _, x := range g.Ranks(p, true)[:1] { // the way begins with the best click, but for what a click itself counts
					if x.Cost > left*1.0001 || left > x.Cost+q.Click*w.Steps {
						t.Errorf("%s: %+v beside %.1f", w.Kind, x, left)
					}
				}
				out := g.Run(p, true, 2000, 4*time.Second, 7)
				t.Logf("%-5s said %.0f, counted %.0f; nine of ten %.0f, %.0f; clicks %.0f, %.0f; %d tries, %d lost", w.Kind, w.Mean[Middle], out.Mean(), w.Luck(0.9), out.Costs[len(out.Costs)*9/10], w.Steps, out.Clicks, len(out.Costs), out.Lost)
				near(t, w.Kind+" average", out.Mean()/w.Mean[Middle], 1, 0.13)
				if out.Lost*50 > len(out.Costs) {
					t.Errorf("%s: %d tries lost of %d", w.Kind, out.Lost, len(out.Costs))
				}
			}
		})
	}
}

func TestWords(t *testing.T) {
	x := Piece{Have: Have{Mod: &Mod{En: []string{"Adds (6-9) to (10-16) Cold Damage"}, De: []string{"(-30-50)% und (0.5-1.2)"}}}, Roll: []float64{0, 0.999}}
	if a, b := x.Words(false), x.Words(true); a != "Adds 6 to 16 Cold Damage" || b != "-30% und 1.2" {
		t.Errorf("%q %q", a, b)
	}
}
