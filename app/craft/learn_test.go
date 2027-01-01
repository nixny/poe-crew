package craft

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Nothing counted changes nothing; what is counted leads to what is true, and the outer guesses close in on it.
func TestLearn(t *testing.T) {
	for _, weapon := range []bool{true, false} {
		if got := Learn(nil).at[kindOf(weapon)]; got != [3]float64{0, 1, 2} {
			t.Errorf("without a throw: %v", got)
		}
		few := Learn([]Throw{{weapon, 0, 40, 10, 10}}).at[kindOf(weapon)]
		for g := range few {
			near(t, "after one throw", few[g], float64(g), 0.15)
		}
		for _, truth := range []float64{0.2, 1, 1.8, 2.5} {
			r, in, wide := rand.New(rand.NewPCG(3, 9)), 0, [2]float64{}
			const rounds = 60
			for range rounds {
				var throws []Throw
				for n := range 400 {
					x := Throw{weapon, 0, 40 + n%30, 12, 10}
					b, s := 10*rare(weapon, true, truth), 12*rare(weapon, false, truth)
					switch y := r.Float64() * (float64(x.Plain) + b + s); {
					case y < b:
						x.Top = 1
					case y < b+s:
						x.Top = 2
					}
					if throws = append(throws, x); n == 99 {
						at := Learn(throws).at[kindOf(weapon)]
						wide[0] += (at[2] - at[0]) / rounds
					}
				}
				at := Learn(throws).at[kindOf(weapon)]
				wide[1] += (at[2] - at[0]) / rounds
				if at[0] <= truth && truth <= at[2] {
					in++
				}
			}
			t.Logf("weapon %v, true %.1f: inside %d of %d, from 2 to %.2f and %.2f wide", weapon, truth, in, rounds, wide[0], wide[1])
			if in < rounds*8/10 || wide[1] >= wide[0] || wide[0] >= 1.95 {
				t.Errorf("weapon %v, true %.1f: %d of %d inside, %v wide", weapon, truth, in, rounds, wide)
			}
		}
	}
	if w := rare(true, true, 1); math.Abs(w-0.5) > 1e-12 {
		t.Error(w)
	}
}

// Clicks on real items are read back as the throws they were, and only those that are one.
func TestThrow(t *testing.T) {
	none := func(*Mod) bool { return false }
	q := ask(t, "Topaz Ring", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife6")}, {Mod: mod(t, "FireResist4")}})
	r, p := rand.New(rand.NewPCG(1, 2)), player(q)
	top, even, n := 0, 0.0, 0
	for _, tool := range p.ToolBox() {
		for range 400 {
			if p.Why(tool) != "" {
				break
			}
			now, c := p.Use(r, tool)
			if len(now.Well) > 0 {
				break
			}
			x, ok := (&Found{Item: *now.Now()}).Throw(&Found{Item: *p.Now()}, &Step{Do: tool.Do, Uses: tool.Uses()}, none)
			want := tool.Do == "exalt" || tool.Do == "chaos" && c.Gone[0].Mod != c.Come[0].Mod
			if ok != want {
				t.Fatalf("%s: a throw is %v, want %v", tool.Do, ok, want)
			}
			if !ok {
				continue
			}
			if back, ok := ReadThrow(x.String()); !ok || back != x {
				t.Fatalf("%v is read as %v", x, back)
			}
			if tool.ID == exalts[0].id {
				n++
				w, v := rare(false, true, 1), rare(false, false, 1)
				even += (float64(x.Best)*w + float64(x.Second)*v) / (float64(x.Plain) + float64(x.Best)*w + float64(x.Second)*v)
				if x.Top > 0 {
					top++
				}
				if k := p.Goal(c.Come[0].Mod); k >= 0 {
					t.Fatal("no goals here")
				}
				if _, ok := (&Found{Item: *now.Now()}).Throw(&Found{Item: *p.Now()}, &Step{Do: tool.Do, Uses: tool.Uses()}, func(m *Mod) bool { return m == c.Come[0].Mod }); ok {
					t.Fatal("what is skipped is no throw")
				}
			}
		}
	}
	if n == 0 || math.Abs(float64(top)-even) > 4*math.Sqrt(even) {
		t.Errorf("%d of %d, %.0f expected", top, n, even)
	}
	for _, s := range []string{"", "weapon\t3\t1\t1\t1", "weapon\t1\t5\t5\t0", "other\t0\t-1\t1\t1", "x\t0\t1\t1\t1"} {
		if _, ok := ReadThrow(s); ok {
			t.Errorf("%q is read", s)
		}
	}
}
