package craft

import (
	"math"
	"strconv"
	"strings"
	"sync/atomic"
)

// How rare the best tiers are nobody publishes. But each item the player copies after a click shows one throw, and what could have come
// in its place is known. So Crew counts along (nixny, 1.1.: what others have measured is theirs), and the three guesses move to what
// was counted and close in on it. With nothing counted they are what they were.

// Throw is one random modifier that came, and what there was to choose from: how many ordinary tiers, how many second and how many best ones.
type Throw struct {
	Weapon bool
	Top    int // what came: 1 a best tier, 2 a second one, 0 any other
	Plain  int
	Second int
	Best   int
}

// Lesson is what has been counted, for weapons and for everything else.
type Lesson struct {
	Of    int // how many throws it was made from
	at    [2][3]float64
	Count [2]Tally
}

// Tally is what came, and what would have come if all tiers were equally likely.
type Tally struct {
	Throws int
	Top    int     // of the two best tiers
	Even   float64 // so many of them if each tier came as often as any other
}

var lesson atomic.Pointer[Lesson]

// Learnt is how many throws the calculations use now.
func Learnt() int {
	if l := lesson.Load(); l != nil {
		return l.Count[0].Throws + l.Count[1].Throws
	}
	return 0
}

// SetLesson has all calculations from now on use what was counted; nil: nothing was.
func SetLesson(l *Lesson) { lesson.Store(l) }

func kindOf(weapon bool) int {
	if weapon {
		return 0
	}
	return 1
}

func learnt(weapon bool) [3]float64 {
	if l := lesson.Load(); l != nil {
		return l.at[kindOf(weapon)]
	}
	return [3]float64{0, 1, 2}
}

const (
	learnFrom, learnTo, learnStep = -1.5, 5.0, 0.05
	// Before anything is counted: one chance in twenty each that it lies beyond the outer guesses.
	learnWide = 0.6
)

// Learn is what these throws say. It weighs each degree of rarity with how well it explains them, and takes the middle and the two
// ends outside of which only one in twenty lies, as the guesses did before.
func Learn(throws []Throw) *Lesson {
	l := &Lesson{Of: len(throws)}
	n := int((learnTo-learnFrom)/learnStep) + 1
	for kind := range 2 {
		weapon, like, best, second := kind == 0, make([]float64, n), make([]float64, n), make([]float64, n)
		for k := range like {
			at := learnFrom + float64(k)*learnStep
			best[k], second[k] = rare(weapon, true, at), rare(weapon, false, at)
			like[k] = -(at - 1) * (at - 1) / (2 * learnWide * learnWide)
		}
		for _, t := range throws {
			all := float64(t.Plain + t.Second + t.Best)
			if t.Weapon != weapon || all <= 0 || t.Second+t.Best == 0 || t.Plain == 0 {
				continue // it says nothing
			}
			c := &l.Count[kind]
			c.Throws++
			c.Even += float64(t.Second+t.Best) / all
			if t.Top > 0 {
				c.Top++
			}
			for k := range like {
				came := 1.0
				switch t.Top {
				case 1:
					came = best[k]
				case 2:
					came = second[k]
				}
				like[k] += math.Log(came / (float64(t.Plain) + float64(t.Second)*second[k] + float64(t.Best)*best[k]))
			}
		}
		if l.at[kind] = [3]float64{0, 1, 2}; l.Count[kind].Throws == 0 {
			continue
		}
		most, sum := math.Inf(-1), 0.0
		for _, x := range like {
			most = max(most, x)
		}
		for k := range like {
			like[k] = math.Exp(like[k] - most)
			sum += like[k]
		}
		share := 0.5 * math.Erfc(1/learnWide/math.Sqrt2)
		for g, want := range [3]float64{share, 0.5, 1 - share} {
			below := 0.0
			for k, x := range like {
				if x /= sum; below+x >= want {
					l.at[kind][g] = max(0, learnFrom+(float64(k)-0.5+(want-below)/x)*learnStep)
					break
				}
				below += x
			}
		}
	}
	return l
}

// For is what was counted for this kind of item, and how often the best tier comes against an ordinary one by it: the middle guess and
// the outer ones.
func (l *Lesson) For(b *Base) (c Tally, weapon bool, best [3]float64) {
	weapon = b.weapon()
	for g := range best {
		best[g] = rare(weapon, true, l.at[kindOf(weapon)][g])
	}
	return l.Count[kindOf(weapon)], weapon, best
}

// Throw is what the click that made now of old has thrown, if exactly one random modifier came and nobody can have chosen it. skip: a
// modifier that could not be told apart (a goal, while the player copies only when one has come) is as if it did not exist; where it came,
// there is no throw.
func (f *Found) Throw(old *Found, s *Step, skip func(*Mod) bool) (Throw, bool) {
	t := Throw{Weapon: f.Base.weapon()}
	least := 0
	switch s.Do {
	case "magic", "augment", "regal", "exalt", "chaos":
		least = (&Tool{ID: s.Uses[0]}).orb().level
	default:
		return t, false
	}
	tool := Tool{Do: s.Do, ID: s.Uses[0], Omens: s.Uses[1:]}
	if tool.with(idExaltTwo) { // which one came first is not seen
		return t, false
	}
	var came *Mod
	before := make([]Have, 0, len(f.Mods))
	left := append([]Have(nil), old.Mods...)
	for _, h := range f.Mods {
		if h.ID == "?" || h.Hidden {
			return t, false
		}
		found := false
		for i, o := range left {
			if found = o.Mod == h.Mod; found {
				left = append(left[:i], left[i+1:]...)
				break
			}
		}
		switch {
		case found:
			before = append(before, h)
		case came != nil:
			return t, false
		default:
			came = h.Mod
		}
	}
	gone := 0
	if s.Do == "chaos" {
		gone = 1
	}
	if came == nil || len(left) != gone || came.Crafted || came.Desecrated || skip(came) {
		return t, false // the same one again after a chaos orb: it cannot be told which went
	}
	it := f.Item
	it.Mods = before
	p := NewKit(&it, nil).Play(nil)
	on := either
	if s.Do == "exalt" {
		on = tool.side()
	}
	_, most := p.Room()
	there := false
	p.pool(least, on, -1, most, func(m *Mod, _ float64) {
		if skip(m) || gone > 0 && m == left[0].Mod { // had the same one come again, it would not have been counted
			return
		}
		there = there || m == came
		switch f.Base.top(m) {
		case 1:
			t.Best++
		case 2:
			t.Second++
		default:
			t.Plain++
		}
	})
	t.Top = f.Base.top(came)
	return t, there // else Crew has the click wrong
}

// String and ReadThrow are a throw as a line of a file.
func (t Throw) String() string {
	kind := "other"
	if t.Weapon {
		kind = "weapon"
	}
	return strings.Join([]string{kind, strconv.Itoa(t.Top), strconv.Itoa(t.Plain), strconv.Itoa(t.Second), strconv.Itoa(t.Best)}, "\t")
}

func ReadThrow(s string) (t Throw, ok bool) {
	f := strings.Split(s, "\t")
	if len(f) < 5 || f[0] != "weapon" && f[0] != "other" {
		return t, false
	}
	n := [4]int{}
	for i := range n {
		x, err := strconv.Atoi(f[1+i])
		if err != nil || x < 0 || x > 10000 {
			return t, false
		}
		n[i] = x
	}
	t = Throw{f[0] == "weapon", n[0], n[1], n[2], n[3]}
	return t, t.Top <= 2 && (t.Top != 1 || t.Best > 0) && (t.Top != 2 || t.Second > 0) && (t.Top != 0 || t.Plain > 0)
}
