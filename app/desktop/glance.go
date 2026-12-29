package main

// The glance, a card of its own over the game (windows.go menuKey): the build looked at last, prices, and the item checked
// last. So the player sees them over the game, without leaving it.

import (
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

const glanceRows = 7

func (a *app) handleGlance(w http.ResponseWriter, r *http.Request) any {
	switch r.URL.Query().Get("what") {
	case "head":
		return a.glanceHead()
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
		row := priceRow{ID: id, Name: gameNames().id[id].in(lang), Pic: gameNames().id[id].Pic, Ex: l.Items[id].Ex}
		row.Change, _ = l.sinceYesterday(old, id)
		rows = append(rows, row)
	}
	return map[string]any{"league": l.Name, "div": l.Div, "chaos": l.Chaos, "rows": rows}
}

// glanceHead is what stands on the closed rows. It waits for nobody: what the app has not looked up yet is left out. The
// first time the prices are fetched beside it, and the page asks again.
func (a *app) glanceHead() any {
	out := map[string]any{"level": a.charLevel()}
	p := &a.tools.prices
	var d *digest
	if p.mu.TryLock() { // else they are being fetched, which can take a while: the page keeps the rate it had and asks again
		if d = p.now; d == nil {
			go a.pricesNow(time.Now())
		}
		p.mu.Unlock()
	}
	if d != nil {
		if l := a.priceLeague(d); l != nil {
			out["div"] = l.Div
		}
	}
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	out["item"] = st.last
	return out
}

// charLevel is the level of the character played last; 0: not known.
func (a *app) charLevel() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.set.LastChar; c != nil {
		return c.Level
	}
	return 0
}

// glanceBuild is the build looked at last, as the window shows it, with the player's level.
func (a *app) glanceBuild() any {
	a.mu.Lock()
	file := a.set.BuildOpen
	a.mu.Unlock()
	f := a.readBuildOf(file)
	if f == nil { // none looked at yet, or it is gone: the first of the list, like the window
		rows, _ := a.buildRows()
		if i := slices.IndexFunc(rows, func(r buildRow) bool { return !r.Broken }); i >= 0 {
			f = a.readBuildOf(rows[i].File)
		}
	}
	if f == nil {
		return map[string]any{"name": ""}
	}
	v := a.buildView(f)
	v["level"] = a.charLevel()
	return v
}

func (a *app) readBuildOf(file string) *buildFile {
	path, ok := a.buildPath(file)
	if !ok {
		return nil
	}
	b, err := readBuildFile(path)
	if err != nil {
		return nil
	}
	f, err := parseBuild(b)
	if err != nil {
		return nil
	}
	return f
}
