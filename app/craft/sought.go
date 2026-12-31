package craft

import "slices"

// What the trade site is asked for: an item's modifiers, or the wanted ones, each by the site's own name for it.

// soldAs is one value of a modifier there.
type soldAs struct {
	stat      string
	least     float64 // at the low end of its tier; 0: it is only looked for
	fractured bool    // the site has it as a fractured one, too
	made      bool    // and as a crafted one
}

// Sought is a value to look for.
type Sought struct {
	Stats []string // any of these
	Least float64  // 0: any value
}

func seek(out []Sought, x soldAs, kinds ...string) []Sought {
	s := Sought{Least: x.least}
	for _, k := range kinds {
		s.Stats = append(s.Stats, k+".stat_"+x.stat)
	}
	if i := slices.IndexFunc(out, func(o Sought) bool { return slices.Equal(o.Stats, s.Stats) }); i >= 0 {
		out[i].Least += s.Least // the site adds up what two modifiers give
		return out
	}
	return append(out, s)
}

// Sought is what to look for to find items like this one: fixed is what is fractured on it, more its other modifiers. A value
// may be as low as its tier begins. What the site does not know is left out.
func (it *Item) Sought() (fixed, more []Sought) {
	for _, h := range it.Mods {
		if h.Hidden || h.Mod == nil {
			continue
		}
		for _, x := range h.sold {
			switch {
			case h.Fractured && x.fractured:
				fixed = seek(fixed, x, "fractured")
			case h.Fractured:
				fixed = seek(fixed, x, "explicit")
			case h.Dark:
				more = seek(more, x, "desecrated")
			case h.Made && x.made:
				more = seek(more, x, "crafted", "explicit")
			default:
				more = seek(more, x, "explicit")
			}
		}
	}
	return fixed, more
}

// SoughtGoals is what to look for to find an item that has the goals already.
func SoughtGoals(goals []Goal) (out []Sought) {
	for _, g := range goals {
		for _, x := range g.Mod.sold {
			kinds := []string{"explicit"}
			if g.Mod.Desecrated {
				kinds = []string{"desecrated"}
			}
			if x.fractured {
				kinds = append(kinds, "fractured")
			}
			if x.made {
				kinds = append(kinds, "crafted")
			}
			out = seek(out, x, kinds...)
		}
	}
	return out
}
