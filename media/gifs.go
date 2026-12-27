package media

import (
	"cmp"
	"slices"
)

// gifPools are the two GIF pools until 27.12. with the stages their GIFs go to, in this order.
var gifPools = func() map[string][]string {
	m := map[string][]string{}
	for i, pool := range []string{"gif_bad", "gif_good"} {
		for _, l := range Themes[i].Lists {
			if l.Mode == Gifs {
				m[pool] = append(m[pool], l.ID)
			}
		}
	}
	return m
}()

// GifAt is one of the crew's GIFs in a list: a file or one it keeps by its id on Giphy.
type GifAt struct {
	Key     string // whatever the caller knows it by
	Slot    string
	Created int64
}

// SettleGifs says where the GIFs of the pools until 27.12. belong now, by their keys: the oldest first, one to each
// stage of their half in turn, then the next round. What finds no room goes to NoPlace: nothing is deleted. The answer
// depends on nothing but the list, so every app of a crew without a server comes to the same one.
func SettleGifs(have []GifAt) map[string]string {
	in, wait := map[string]int{}, map[string][]GifAt{}
	for _, g := range have {
		if pool := Now(g.Slot); gifPools[pool] != nil {
			wait[pool] = append(wait[pool], g)
		} else {
			in[g.Slot]++
		}
	}
	to := map[string]string{}
	for pool, l := range wait {
		slices.SortFunc(l, func(a, b GifAt) int {
			return cmp.Or(cmp.Compare(a.Created, b.Created), cmp.Compare(a.Key, b.Key))
		})
		for round := 1; round <= GifMax; round++ {
			for _, stage := range gifPools[pool] {
				if len(l) > 0 && in[stage] < round {
					to[l[0].Key] = stage
					in[stage]++
					l = l[1:]
				}
			}
		}
		for _, g := range l {
			to[g.Key] = NoPlace
		}
	}
	return to
}
