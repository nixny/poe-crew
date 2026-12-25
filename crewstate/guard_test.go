package crewstate

import (
	"slices"
	"testing"
)

// A round of roasts is kept once, whatever a member's app says was told: only lines there are, none twice.
func TestRoastsUsedStaysShort(t *testing.T) {
	cr := &Crew{}
	pool := []int{0, 1, 2, 3}
	for _, x := range []struct {
		idx  int
		pool []int
		want []int
	}{
		{0, pool, []int{0}},
		{0, pool, []int{0}},
		{-5, pool, []int{0}},
		{99, pool, []int{0}},
		{2, pool, []int{0, 2}},
		{3, pool, []int{0, 2, 3}},
		{2, []int{0, 2, 3}, []int{2}}, // line 1 was switched off: with that the round was over
		{0, []int{0, 2, 3}, []int{2, 0}},
		{3, []int{0, 2, 3}, nil}, // the last one: a new round
		{1, pool, []int{1}},
	} {
		if cr.roasted(x.idx, x.pool); !slices.Equal(cr.RoastsUsed, x.want) {
			t.Fatalf("%d: %v, want %v", x.idx, cr.RoastsUsed, x.want)
		}
	}
}
