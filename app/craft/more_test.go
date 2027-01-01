package craft

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

// any makes the last n goals a choice: so many of them are enough.
func (q *Ask) any(need, n int) *Ask {
	for i := len(q.Goals) - n; i < len(q.Goals); i++ {
		q.Goals[i].Any = need
	}
	return q
}

// follow plays all ways of a question to their end and compares with what they say.
func follow(t *testing.T, q *Ask, within float64) []*Way {
	t.Helper()
	q.Keep = true
	ways, err := q.Ways()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ways {
		g := w.Guide()
		if g == nil {
			t.Logf("%s: may fail", w.Kind)
			continue
		}
		p := player(q)
		out := g.Run(p, true, 2000, 3*time.Second, 11)
		t.Logf("%-5s %-8s said %.0f, counted %.0f; clicks %.0f, %.0f; %d tries, %d lost", w.Kind, w.Next.Do, w.Mean[Middle], out.Mean(), w.Steps, out.Clicks, len(out.Costs), out.Lost)
		// A slow computer gets to few tries, and their average is off by chance: that much is allowed for. With all 2,000 it is a few percent.
		mean, n, far := out.Mean(), float64(len(out.Costs)), 0.0
		for _, c := range out.Costs {
			far += (c - mean) * (c - mean)
		}
		near(t, w.Kind+" average", mean/w.Mean[Middle], 1, max(within, 4*math.Sqrt(far)/n/w.Mean[Middle]))
		if out.Lost*50 > len(out.Costs) {
			t.Errorf("%s: %d tries lost of %d", w.Kind, out.Lost, len(out.Costs))
		}
	}
	return ways
}

// What came with the version after 2.1.1: liquid emotions, alloys, Bloodmarks, Time-Lost jewels, and goals that are a choice.
func TestNewWays(t *testing.T) {
	price := func(id string) float64 {
		if p := testPrice(id); p > 0 {
			return p
		}
		return 40
	}
	uses := func(ways []*Way, do string) bool {
		return slices.ContainsFunc(ways, func(w *Way) bool {
			return slices.ContainsFunc(w.Uses, func(u Use) bool { return u.Do == do })
		})
	}
	for _, c := range []struct {
		name string
		q    *Ask
		do   string
	}{
		{"an emotion", ask(t, "Emerald", 80, Normal, nil, "JewelMovementSpeed", "JewelAttackSpeed", "JewelLightningDamage"), "swap"},
		{"chaos resistance", ask(t, "Diamond", 80, Normal, nil, "CraftedJewelMaximumChaosResistance", "JewelCriticalDamage"), "swap"},
		{"three suffixes", ask(t, "Emerald", 80, Normal, nil, "CraftedJewelAdditionalSuffixAllowed", "JewelAttackSpeed", "JewelCriticalDamage"), "swap"},
		{"Time-Lost", ask(t, "Time-Lost Ruby", 80, Normal, nil, "JewelRadiusFireDamage", "CraftedJewelRadiusFireResistance"), "swap"},
		{"an alloy", ask(t, "Topaz Ring", 82, Normal, nil, "AlloyAttackSpeedRing1", "IncreasedLife6"), "swap"},
		{"blood", ask(t, "Topaz Ring", 82, Normal, nil, "ConquerorsMarakethRingReservationEfficiency1", "IncreasedLife6"), "blood"},
		{"blood on what is there", ask(t, "Heavy Belt", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "Strength3")}}, "IncreasedLife8", "ConquerorsBeltAdditionalCharmSlot1"), "blood"},
		{"two of three", ask(t, "Topaz Ring", 82, Normal, nil, "IncreasedLife6", "FireResist5", "ColdResist5", "ChaosResist4").any(2, 3), ""},
		{"one of two lords' groups", ask(t, "Topaz Ring", 82, Normal, nil, "IncreasedLife6", "AddedFireDamage5", "AddedColdDamage5").any(1, 2), ""},
		{"a choice that is half there", ask(t, "Heavy Belt", 82, Rare, []Have{{Mod: mod(t, "IncreasedLife8")}, {Mod: mod(t, "ColdResist5")}}, "IncreasedLife8", "FireResist5", "ColdResist5", "LightningResist5").any(2, 3), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if c.q.Price = price; len(c.q.Goals) < 2 {
				t.Fatal("no goals")
			}
			if ways := follow(t, c.q, 0.15); c.do != "" && !uses(ways, c.do) {
				t.Errorf("no way uses %q", c.do)
			}
		})
	}
}

// A choice costs less than all of it and no less than the easiest of it.
func TestChoice(t *testing.T) {
	cost := func(q *Ask) float64 {
		w, err := q.Ways()
		if err != nil {
			t.Fatal(err)
		}
		return w[0].Mean[Middle]
	}
	all := []string{"FireResist6", "ColdResist6", "ChaosResist5"}
	three, two, one := cost(ask(t, "Topaz Ring", 82, Normal, nil, all...)), cost(ask(t, "Topaz Ring", 82, Normal, nil, all...).any(2, 3)), cost(ask(t, "Topaz Ring", 82, Normal, nil, all...).any(1, 3))
	same := cost(ask(t, "Topaz Ring", 82, Normal, nil, all...).any(3, 3))
	t.Logf("three %.0f (%.0f), two %.0f, one %.0f", three, same, two, one)
	if !(three > two && two > one) || math.Abs(same/three-1) > 1e-9 {
		t.Error("the fewer of them are needed, the less it has to cost")
	}
	for _, c := range []struct {
		q    *Ask
		want error
	}{
		{ask(t, "Topaz Ring", 82, Normal, nil, "IncreasedLife6", "FireResist4", "ColdResist4", "LightningResist4", "ChaosResist4").any(3, 4), nil},
		{ask(t, "Topaz Ring", 82, Normal, nil, "IncreasedLife6", "FireResist4", "ColdResist4", "LightningResist4", "ChaosResist4").any(4, 4), ErrTogether},
		{ask(t, "Topaz Ring", 82, Normal, nil, "ConquerorsMarakethRingReservationEfficiency1", "ConquerorsMarakethRingWindSkillLevel1").any(1, 2), nil},
		{ask(t, "Topaz Ring", 82, Normal, nil, "ConquerorsMarakethRingReservationEfficiency1", "ConquerorsMarakethRingWindSkillLevel1"), ErrTogether},
		{ask(t, "Topaz Ring", 82, Rare, []Have{{Mod: mod(t, "FireResist4"), Fractured: true}}, "ConquerorsMarakethRingReservationEfficiency1"), ErrTogether},
		{ask(t, "Ruby", 82, Normal, nil, "JewelCriticalDamage", "JewelLifeRegeneration", "JewelLifeCost"), ErrTogether},
		{ask(t, "Ruby", 82, Normal, nil, "JewelCriticalDamage", "JewelLifeRegeneration", "JewelLifeCost", "CraftedJewelAdditionalSuffixAllowed"), nil},
		{ask(t, "Ruby", 82, Normal, nil, "JewelFireDamage", "JewelArmour", "CraftedJewelAdditionalSuffixAllowed"), ErrTogether},
	} {
		if err := c.q.Check(); !errors.Is(err, c.want) {
			t.Errorf("%s with %d goals: %v, want %v", c.q.Item.Base.En, len(c.q.Goals), err, c.want)
		}
	}
}
