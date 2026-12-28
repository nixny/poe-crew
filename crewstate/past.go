package crewstate

import (
	"cmp"
	"slices"

	"poecrew/gameplay"
	"poecrew/triggers"
)

// Past is a line of the player's game log from before the app was there, or from while it was not ("read the log
// again", nixny, 28.12.).
type Past struct {
	Kind      string // death, level
	Character string
	Class     string // level
	Level     int    // level
	AreaID    string // death: where it happened
	Area      string
	At        int64
}

// Past counts such lines, in any order and at time now, and tells how many deaths and level-ups were new. The caller
// has sorted out what was counted before. Only the characters the player lists count: the log has everybody's lines who
// played along.
//
// It is quiet: no card, nothing in the crew's feed. And what goes on right now stays as it is (where the player is, who
// plays, the current streak), for the game may be running meanwhile.
func (g *Game) Past(m *Member, lines []Past, now int64) (deaths, levels int) {
	p := m.P
	var fresh, listed []DeathRec
	if g.Crew != nil {
		listed = g.Crew.History.Deaths
		if !slices.IsSortedFunc(listed, byTime) { // one that arrived late
			listed = slices.SortedStableFunc(slices.Values(listed), byTime)
		}
	}
	for _, l := range lines {
		ch := m.Char(clip(l.Character, 32))
		if ch == nil || l.At <= 0 || l.At > now {
			continue
		}
		switch l.Kind {
		case "level":
			if l.Level < 1 || l.Level > 100 {
				continue
			}
			if class := clip(l.Class, 32); triggers.Ascendancy(class) && !slices.Contains(p.Ascended, class) && len(p.Ascended) < maxNames {
				p.Ascended = append(p.Ascended, class)
			}
			// The highest level says how the character is now. At the same one, the line knows the class better than a
			// player who picked the base class in the profile.
			if class := clip(l.Class, 32); l.Level > ch.Level || l.Level == ch.Level && !triggers.Ascendancy(ch.Class) {
				ch.Level, ch.Class = l.Level, cmp.Or(class, ch.Class)
			}
			if ch.Reached(l.Level, l.At) {
				levels++
			}
		case "death":
			// What the game answered to /deaths has every death until then in it: such a line only tells when and where one
			// of them was. More lines than that were another character's of the same name.
			if ch.DeathsWhole && (ch.WholeAt == 0 || l.At <= ch.WholeAt) {
				n := 0
				for _, k := range ch.DeathsBy {
					n += k
				}
				if n >= ch.Deaths {
					continue
				}
			} else {
				ch.Deaths++
			}
			ch.Died(GamePart(clip(l.AreaID, 60)))
			deaths++
			rec := DeathRec{At: l.At, Acc: m.ID, Part: PartOf(l.AreaID, p.ActBest), Act: GamePart(clip(l.AreaID, 60)),
				Old: true}
			if gameplay.Place(l.Area) {
				rec.Area = clip(l.Area, 60)
			}
			if hasDeath(listed, rec) {
				continue // of a character that was taken out of the profile and is back: the crew's list kept it
			}
			p.diedIn(rec.Area)
			fresh = append(fresh, rec)
		}
	}
	if g.Crew != nil && len(fresh) > 0 {
		slices.SortStableFunc(fresh, byTime)
		all := make([]DeathRec, 0, len(listed)+len(fresh)) // a new list: somebody may be reading the one there is
		for _, d := range listed {
			for len(fresh) > 0 && fresh[0].At < d.At {
				all, fresh = append(all, fresh[0]), fresh[1:]
			}
			all = append(all, d)
		}
		all = keepLast(append(all, fresh...))
		g.Crew.History.Deaths = all
		n, last := 0, int64(0)
		for _, d := range all {
			if d.Acc != m.ID {
				continue
			}
			if n++; d.At-last > triggers.StreakWindow {
				n = 1
			}
			p.StreakBest, last = max(p.StreakBest, n), d.At
		}
	}
	if deaths+levels > 0 {
		m.Award(-now) // reached long ago, nobody knows when: at the latest now
	}
	return deaths, levels
}

func byTime(a, b DeathRec) int { return cmp.Compare(a.At, b.At) }

// hasDeath tells whether the list, in the order of time, has this death: read from the log before, or noted while it
// happened, at the time it reached the server.
func hasDeath(list []DeathRec, r DeathRec) bool {
	from, _ := slices.BinarySearchFunc(list, DeathRec{At: r.At - 3}, byTime)
	for _, d := range list[from:] {
		if d.At > r.At+15 {
			break
		}
		if d.Acc == r.Acc && d.Area == r.Area && (!d.Old || d.At == r.At) {
			return true
		}
	}
	return false
}
