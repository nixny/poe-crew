package craft

import (
	"math/rand/v2"
	"testing"
)

// The chance that one Divine Orb brings all goals into the upper part, against throwing it.
func TestPolish(t *testing.T) {
	f := &Found{Item: Item{Base: FindBase("Topaz Ring"), Level: 82, Rarity: Rare}}
	for _, c := range []struct {
		id    string
		roll  float64
		fixed bool
	}{{"IncreasedLife6", 0.2, false}, {"AddedFireDamage5", 0.6, false}, {"FireResist5", 0.9, true}, {"ColdResist5", 0, false}} {
		f.Lines = append(f.Lines, Line{Have: Have{Mod: mod(t, c.id), Fractured: c.fixed}, Roll: c.roll})
	}
	goals := []Goal{{Mod: mod(t, "IncreasedLife6")}, {Mod: mod(t, "AddedFireDamage5")}, {Mod: mod(t, "FireResist5")}}
	got := f.Polish(goals)
	if len(got) != 3 {
		t.Fatalf("%v", got)
	}
	r := rand.New(rand.NewPCG(5, 5))
	for _, p := range got {
		hits := 0
		const n = 200000
		for range n {
			ok := true
			for _, g := range goals[:2] {
				sum, k := 0.0, 0.0
				for _, x := range tierSpan.FindAllStringSubmatch(g.Mod.En[0], -1) {
					var lo, hi int
					for _, d := range x[1] {
						lo = lo*10 + int(d-'0')
					}
					for _, d := range x[2] {
						hi = hi*10 + int(d-'0')
					}
					if hi > lo {
						sum, k = sum+float64(r.IntN(hi-lo+1))/float64(hi-lo), k+1
					}
				}
				ok = ok && sum/k >= p.Least-1e-9
			}
			if ok {
				hits++
			}
		}
		near(t, "the chance", p.Hit/(float64(hits)/n), 1, 0.06)
		if p.Have {
			t.Error("the life is low")
		}
	}
	if f.Lines[2].Roll = 0.3; f.Polish(goals)[0].Hit != 0 {
		t.Error("a fractured value does not change")
	}
	if got := f.Polish(goals[2:]); got != nil {
		t.Errorf("only a fractured one: %v", got)
	}
}
