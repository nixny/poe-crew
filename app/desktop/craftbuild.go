package main

import (
	"regexp"
	"strconv"
	"strings"

	"poecrew/app/craft"
)

// The player's build may say what its author wears, in the game's own words ("+140 to maximum Life"): the window
// "Crafting" then shows those modifiers first, each with the tier the author has. Only exact words count; what a guide
// says in sentences of its own is left alone.

var (
	craftNumber = regexp.MustCompile(`\((-?[\d.]+)-(-?[\d.]+)\)|\d+(?:\.\d+)?`)
	craftListed = regexp.MustCompile(`^\s*(?:\d+\.|[-•*])\s+`) // "3. +20 to …"
)

// craftShape is a modifier's text without its numbers, and the first of them, the lower end of a range.
func craftShape(text string) (shape string, first float64) {
	if m := craftNumber.FindStringSubmatch(text); m != nil {
		n := m[1]
		if n == "" {
			n = m[0]
		}
		first, _ = strconv.ParseFloat(n, 64)
	}
	return strings.ToLower(strings.TrimSpace(craftNumber.ReplaceAllString(text, "#"))), first
}

// buildWishes are the modifiers of the build's piece of this kind, by the first tier of each.
func (a *app) buildWishes(f *craft.Found, choices []craft.Choice) map[*craft.Mod]*craft.Mod {
	file, b, who, _ := a.buildNow()
	if b == nil {
		return nil
	}
	level := who.Level
	if level == 0 {
		level = f.Level
	}
	if parts := a.buildActs(file, b); len(parts) > 0 {
		i := actAt(parts, level)
		b = wornUntil(parts[i].f, parts[:i], level)
	}
	return wishesOf(b, level, f, choices)
}

func wishesOf(b *buildFile, level int, f *craft.Found, choices []craft.Choice) map[*craft.Mod]*craft.Mod {
	var worn []string // the piece of this very kind, else the first of its class
	for _, s := range b.Slots {
		if l := s.Levels.span(); level < l[0] || level > l[1] {
			continue
		}
		first, rest, _ := strings.Cut(plainText(s.Text), "\n")
		base := craft.FindBase(strings.TrimSpace(first))
		if base == nil || base.Class != f.Base.Class || rest == "" || worn != nil && base != f.Base {
			continue
		}
		worn = strings.Split(rest, "\n")
		if base == f.Base {
			break
		}
	}
	out := map[*craft.Mod]*craft.Mod{}
	for _, line := range worn {
		shape, have := craftShape(craftListed.ReplaceAllString(line, ""))
		same := func(special, twice bool) bool {
			for _, c := range choices {
				m := c.Tiers[0]
				if c.Why != "" || (m.Desecrated || m.Crafted) != special || len(m.En) != 1 {
					continue
				}
				if s, _ := craftShape(m.En[0]); s != shape || !twice && out[m] != nil { // two may read the same, a prefix and a suffix
					continue
				}
				best := (*craft.Mod)(nil) // the best tier that is no better than the author's, else the lowest
				for _, t := range c.Tiers {
					if t.Level > f.Level {
						continue
					}
					best = t
					if _, low := craftShape(t.En[0]); low <= have {
						break
					}
				}
				if best != nil {
					out[m] = best
				}
				return true
			}
			return false
		}
		_ = same(false, false) || same(true, false) || same(false, true)
	}
	return out
}
