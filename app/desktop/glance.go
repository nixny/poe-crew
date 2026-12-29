package main

// The overlay menu's first rows fold out (windows.go menuKey): prices, the item checked last, and what the build looked
// at last wants next. So the player sees them over the game, without leaving it.

import (
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

const glanceRows = 6

type glanceNext struct {
	Name string `json:"name"`
	Pic  string `json:"pic,omitempty"`
	From int    `json:"from,omitempty"` // the level it comes with; 0: it holds now
	Slot string `json:"slot,omitempty"`
}

func (a *app) handleGlance(w http.ResponseWriter, r *http.Request) any {
	switch r.URL.Query().Get("what") {
	case "prices":
		return a.glancePrices(time.Now())
	case "item":
		st := &a.tools.item
		st.mu.Lock()
		defer st.mu.Unlock()
		return map[string]any{"item": st.last}
	case "build":
		return a.glanceBuild()
	}
	return map[string]string{"error": "input.invalid"}
}

// glancePrices: the orbs prices are named in, then what most is spent on in the league.
func (a *app) glancePrices(now time.Time) any {
	d, before, _ := a.pricesNow(now)
	if d == nil {
		return map[string]string{"error": "prices.unreachable"}
	}
	l, lang := a.priceLeague(d), a.toolLang()
	var old *leaguePrices
	if before != nil {
		old = before.league(l.Name)
	}
	ids := []string{}
	for id, p := range l.Items {
		if id != idExalted && gameNames().id[id] != nil && p.Units >= thinUnits {
			ids = append(ids, id)
		}
	}
	weight := func(id string) float64 {
		switch id {
		case idDivine:
			return math.Inf(1)
		case idChaos:
			return math.MaxFloat64
		}
		return l.Items[id].Ex * l.Items[id].Units
	}
	slices.SortFunc(ids, func(x, y string) int {
		switch wx, wy := weight(x), weight(y); {
		case wx > wy:
			return -1
		case wx < wy:
			return 1
		}
		return strings.Compare(x, y)
	})
	rows := []priceRow{}
	for _, id := range ids[:min(len(ids), glanceRows)] {
		row := priceRow{ID: id, Name: gameNames().id[id].in(lang), Ex: l.Items[id].Ex}
		row.Change, _ = l.sinceYesterday(old, id)
		rows = append(rows, row)
	}
	return map[string]any{"league": l.Name, "div": l.Div, "chaos": l.Chaos, "rows": rows}
}

// glanceBuild: what the build looked at last brings with the next levels; if it brings nothing more, what it wears now.
func (a *app) glanceBuild() any {
	a.mu.Lock()
	file, level := a.set.BuildOpen, 0
	if c := a.set.LastChar; c != nil {
		level = c.Level
	}
	a.mu.Unlock()
	var f *buildFile
	if path, ok := a.buildPath(file); ok {
		if b, err := readBuildFile(path); err == nil {
			f, _ = parseBuild(b)
		}
	}
	if f == nil {
		return map[string]any{"name": ""}
	}
	v := a.buildView(f)
	next, now := []glanceNext{}, []glanceNext{}
	add := func(p builtPart, slot string) {
		switch {
		case p.Name == "":
		case p.Span[0] > max(level, 1):
			next = append(next, glanceNext{p.Name, p.Pic, p.Span[0], slot})
		case p.Span[1] >= level:
			now = append(now, glanceNext{p.Name, p.Pic, 0, slot})
		}
	}
	for _, s := range v["skills"].([]builtPart) {
		add(s, "")
		for _, u := range s.Supports {
			if u.Span[0] > s.Span[0] { // the ones that come with their skill are not told one by one
				add(u, "")
			}
		}
	}
	for _, g := range v["gear"].([]builtPiece) {
		add(g.builtPart, g.Slot)
	}
	slices.SortStableFunc(next, func(x, y glanceNext) int { return x.From - y.From })
	if len(next) == 0 {
		next = now
	}
	return map[string]any{"name": f.Name, "level": level, "next": next[:min(len(next), glanceRows)]}
}
