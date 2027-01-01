package craft

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Polish is what a Divine Orb can do for the goals that are on the item: bring all their values at once into the upper part of their tiers.
type Polish struct {
	Least float64 // how far up in the tier, 0 to 1
	Hit   float64 // the chance of one orb
	Have  bool    // they are there already
}

// Polish works that out for the upper half, the upper quarter and the upper tenth. nil: none of these values can change. Each value is
// thrown evenly within its range (assumed); of a line with several of them the middle counts, as for what the item card shows.
func (f *Found) Polish(goals []Goal) (out []Polish) {
	var lines []Line
	moves := false
	for _, l := range f.Lines {
		if l.Roll < 0 || l.Hidden || !slices.ContainsFunc(goals, func(g Goal) bool { return g.Reached(l.Mod) }) {
			continue
		}
		lines = append(lines, l)
		moves = moves || !l.Fractured
	}
	if !moves {
		return nil
	}
	for _, least := range []float64{0.5, 0.75, 0.9} {
		p := Polish{Least: least, Hit: 1, Have: true}
		for _, l := range lines {
			p.Have = p.Have && l.Roll >= least-1e-9
			if !l.Fractured {
				p.Hit *= l.Mod.above(least)
			} else if l.Roll < least-1e-9 {
				p.Hit = 0 // a fractured one keeps its values
			}
		}
		out = append(out, p)
	}
	return out
}

var tierSpan = regexp.MustCompile(`\((-?\d[\d.]*)-(-?\d[\d.]*)\)`)

// above is the chance that the modifier's values come that far up in its tier.
func (m *Mod) above(least float64) float64 {
	const fine = 2000 // steps of the sum
	sum, n := map[int]float64{0: 1}, 0
	for _, r := range tierSpan.FindAllStringSubmatch(strings.Join(m.En, " "), -1) {
		lo, _ := strconv.ParseFloat(r[1], 64)
		hi, _ := strconv.ParseFloat(r[2], 64)
		if lo == hi {
			continue
		}
		step := 1.0
		for _, s := range r[1:3] {
			if _, after, ok := strings.Cut(s, "."); ok {
				step = min(step, math.Pow(10, -float64(len(after))))
			}
		}
		k := min(int(math.Round(math.Abs(hi-lo)/step)), 500)
		next := map[int]float64{}
		for at, p := range sum {
			for i := range k + 1 {
				next[at+int(math.Round(float64(i)/float64(k)*fine))] += p / float64(k+1)
			}
		}
		sum, n = next, n+1
	}
	if n == 0 {
		return 1
	}
	p := 0.0
	for at, x := range sum {
		if float64(at) >= least*fine*float64(n)-0.5*float64(n) {
			p += x
		}
	}
	return min(p, 1)
}
