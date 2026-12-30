package main

// The crafting helper (nixny, 30.12.): the player copies an item (craftkey.go), says once what they want on such an item,
// and Crew says what to click next, what the way there costs on average, how likely it works, and which other ways there
// are. The card in the overlay and the window "Crafting" (web/crafting.js) show the same: one item, one plan, one answer.
//
// The working out is package craft, which knows nothing of the app. Its rules come from the game's files, the prices
// from the currency exchange (prices.go). How often a modifier comes up is not published by anybody: every chance is an
// estimate, and both places say so. What a finished item sells for the app does not know and does not claim to.

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	craftKept   = 30 // kinds of items whose plan is remembered
	craftFound  = 30 // kinds of items shown while searching
	craftLately = 5  // and of those looked at last
)

type craftState struct {
	front atomic.Bool // the game is in front (craftkey.go)
	calc  sync.Mutex  // one working out at a time
	held  atomic.Bool // the plan over the game has the menu keys (craftmenu.go)
	esc   atomic.Bool // and Esc, as long as it can be seen

	mu    sync.Mutex
	n     int64 // goes up with every question: the answer to an older one is dropped
	item  *craft.Found
	text  string          // as it was copied; "": chosen in the window
	with  time.Time       // when it was last worked on; zero: never (craftFollows)
	demo  *core.CraftPlan // the example's plan: never kept
	res   craftResult
	news  *craftNews   // what the last click did
	last  *craft.Step  // the click that was counted last
	tries int          // how often in a row, without a goal
	kept  []*craft.Way // the ways the card still shows while the next ones are worked out
	ticks []string     // the steps of the way the player has ticked off without copying the item (nixny, 30.12.), from the first on

	goOn int // goes up when the window is to go to what is asked next (craftGoOn)

	pin  bool // its card is in the overlay: only where the player has pinned it in the window (nixny, 30.12.)
	away bool // but Esc has closed it, until the item is copied again

	plan      bool      // the full plan is open over the game; over another program it is hidden
	shown     bool      // and its page is there: until then nothing is to be seen
	chat      bool      // its keys are the game's until the item is copied again
	at        time.Time // the last key on it, or the last copy
	row, rows int       // the row of it the keys are on, and how many there are
}

// craftNews is what changed on the item since the press before, for the first thing the player wants to know: did it work?
type craftNews struct {
	Same   bool       `json:"same,omitempty"`   // copied again, and nothing is different
	Gained []int      `json:"gained,omitempty"` // lines of the item
	Fixed  []int      `json:"fixed,omitempty"`  // fractured now
	Rolled []int      `json:"rolled,omitempty"` // the same modifier with another value
	Lost   []craftOff `json:"lost,omitempty"`
	Missed bool       `json:"missed,omitempty"` // more than the one click: not counted as spent
	Prep   bool       `json:"prep,omitempty"`   // the click was only there to prepare
}

type craftOff struct {
	Text string `json:"text"`
	Goal bool   `json:"goal,omitempty"` // it was one of the goals
}

// craftChange compares the same item before and after; nil: it is another one.
func craftChange(old, now *craft.Found, goals []craft.Goal) *craftNews {
	if old.Base != now.Base || old.Level != now.Level || old.Rarity > now.Rarity || old.Rarity == craft.Rare && old.Name != now.Name || len(old.Lines) == 0 && len(now.Lines) == 0 {
		return nil
	}
	n, left := &craftNews{}, map[string]int{}
	for _, l := range old.Lines {
		left[strings.Join(l.Text, ", ")]++
	}
	for i, l := range now.Lines {
		if k := strings.Join(l.Text, ", "); left[k] > 0 {
			left[k]--
			if l.Fractured && !slices.ContainsFunc(old.Lines, func(o craft.Line) bool { return o.Fractured && strings.Join(o.Text, ", ") == k }) {
				n.Fixed = append(n.Fixed, i)
			}
		} else {
			n.Gained = append(n.Gained, i)
		}
	}
	var lost []craft.Line // the lines of n.Lost
	for _, l := range old.Lines {
		k := strings.Join(l.Text, ", ")
		if left[k] == 0 {
			continue
		}
		if left[k]--; l.Hidden { // revealed
			continue
		}
		lost = append(lost, l)
		n.Lost = append(n.Lost, craftOff{k, !l.Hidden && slices.ContainsFunc(goals, func(g craft.Goal) bool { return g.Reached(l.Mod) })})
	}
	// No click changes all of a magic item: then it is another one. It has no name to tell by.
	if old.Rarity == craft.Magic && now.Rarity == craft.Magic && len(old.Lines) > 0 && len(old.Lines) == len(n.Lost) && len(now.Lines) > 0 && len(now.Lines) == len(n.Gained) {
		return nil
	}
	// The same modifier with another value (a Divine Orb, a catalyst) is neither won nor lost.
	n.Gained = slices.DeleteFunc(n.Gained, func(i int) bool {
		m := now.Lines[i].Mod
		k := slices.IndexFunc(lost, func(l craft.Line) bool { return m != nil && l.Mod == m && !now.Lines[i].Hidden && !l.Hidden })
		if k < 0 {
			return false
		}
		n.Lost, lost, n.Rolled = slices.Delete(n.Lost, k, k+1), slices.Delete(lost, k, k+1), append(n.Rolled, i)
		return true
	})
	n.Same = len(n.Gained)+len(n.Rolled)+len(n.Lost)+len(n.Fixed) == 0 && old.Rarity == now.Rarity
	return n
}

func sameStep(a, b *craft.Step) bool {
	return a != nil && b != nil && a.Do == b.Do && slices.Equal(a.Uses, b.Uses)
}

// craftResult is the answer to the last question.
type craftResult struct {
	Wait   bool
	Err    string // why there is none (craftErrors), "goals": nothing wanted yet, "prices": none to be had
	Ways   []*craft.Way
	prices *craftPrices
}

var craftErrors = map[error]string{
	craft.ErrNoItem: "noitem", craft.ErrBase: "base", craft.ErrUnique: "unique", craft.ErrUnknown: "unknown", craft.ErrShort: "short",
	craft.ErrGoals: "goals", craft.ErrTogether: "together", craft.ErrStuck: "stuck", craft.ErrNever: "never", craft.ErrHidden: "hidden", craft.ErrNoWay: "noway",
}

func craftError(err error) string {
	for e, code := range craftErrors {
		if errors.Is(err, e) {
			return code
		}
	}
	return "noway"
}

// ── What is wanted ──

// craftPlan is what the player wants on this kind of item. One they never had a plan for takes that of another of its
// class (a ring for another ring) if it can have all of it.
func (a *app) craftPlan(b *craft.Base) core.CraftPlan {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.set.Craft {
		if p.Base == b.En {
			return p
		}
	}
	for _, p := range a.set.Craft {
		o := craft.FindBase(p.Base)
		if o != nil && o.Class == b.Class && len(p.Goals) > 0 && len(craftGoals(p, b)) == len(p.Goals) {
			return core.CraftPlan{Base: b.En, Goals: p.Goals, Limit: p.Limit}
		}
	}
	return core.CraftPlan{Base: b.En}
}

// planNow is the plan of the item that is looked at.
func (a *app) planNow(b *craft.Base) core.CraftPlan {
	st := &a.tools.craft
	st.mu.Lock()
	demo := st.demo
	st.mu.Unlock()
	if demo != nil && demo.Base == b.En {
		return *demo
	}
	return a.craftPlan(b)
}

// keepPlan remembers a plan, the one used last first.
func (a *app) keepPlan(p core.CraftPlan) {
	st := &a.tools.craft
	st.mu.Lock()
	demo := st.demo != nil && st.demo.Base == p.Base
	if demo {
		st.demo = &p
	}
	st.mu.Unlock()
	if demo {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	rest := slices.DeleteFunc(slices.Clone(a.set.Craft), func(o core.CraftPlan) bool { return o.Base == p.Base })
	a.set.Craft = append([]core.CraftPlan{p}, rest[:min(len(rest), craftKept-1)]...)
	a.save()
}

// craftGoals are the wishes this kind of item can have.
func craftGoals(p core.CraftPlan, b *craft.Base) []craft.Goal {
	var out []craft.Goal
	for _, id := range p.Goals {
		if m := craft.ByID(id); m != nil && b.Can(m) {
			out = append(out, craft.Goal{Mod: m})
		}
	}
	return out
}

func craftReached(f *craft.Found, g craft.Goal) bool {
	return slices.ContainsFunc(f.Mods, func(h craft.Have) bool { return !h.Hidden && g.Reached(h.Mod) })
}

func craftDone(f *craft.Found, goals []craft.Goal) bool {
	return len(goals) > 0 && !slices.ContainsFunc(goals, func(g craft.Goal) bool { return !craftReached(f, g) })
}

// craftNext: after a finished item the money counts anew for the next one.
func craftNext(plan *core.CraftPlan, f *craft.Found) {
	if plan.Done && !craftDone(f, craftGoals(*plan, f.Base)) {
		plan.Spent, plan.Done = 0, false
	}
}

func (a *app) craftFresh(f *craft.Found) {
	if plan := a.planNow(f.Base); plan.Done {
		if craftNext(&plan, f); !plan.Done {
			a.keepPlan(plan)
		}
	}
}

// ── The item ──

// craftPressed takes up the item that was copied: what the last click did to it, what that cost, and what comes next. The
// same item copied again may be a click that changed nothing on it.
func (a *app) craftPressed(f *craft.Found, text string) {
	st, now := &a.tools.craft, time.Now()
	defer a.bump()
	st.mu.Lock()
	old, same, copied, res, ways := st.item, st.item != nil && st.text == text, st.text != "", st.res, st.res.Ways
	shown, ticks := now.Sub(st.with) < craftWith, st.ticks
	if res.Wait { // clicked on before the next way was there
		ways = st.kept
	}
	if st.text != text {
		st.demo = nil // the example's plan is not for the player's own item
	}
	st.pin = st.pin && old != nil && old.Base == f.Base // pinned was the other one
	hidden, was := same && st.pin && st.away, st.news
	st.away = st.away && same
	st.mu.Unlock()

	plan := a.planNow(f.Base)
	goals := craftGoals(plan, f.Base)
	var news *craftNews
	var last *craft.Step
	if old != nil && copied && (!same || shown) { // looked at again later, the same item is no news; one chosen in the window never was in the game
		news = craftChange(old, f, goals)
	}
	if w := craftChosen(ways, plan.Way); news == nil && old != nil && copied && !same && craftAnew(w, f.Rarity == craft.Rare) { // the next one, and its first clicks were not copied
		news = craftChange(&craft.Found{Item: craft.Item{Base: f.Base, Level: f.Level}, Name: f.Name}, f, goals)
	}
	if hidden { // closed with Esc and copied again: that only brings its card back, with what it said
		news = was
	}
	if !same {
		was, w := plan, craftChosen(ways, plan.Way)
		cost, clicked := 0.0, false
		if w != nil && old != nil {
			cost, clicked = craftPaid(old, f, w)
		}
		ticked := craftTicked(w, ticks)
		if ticked > 1 || ticked == 1 && !clicked { // several clicks at once: the player has said which
			cost, clicked = 0, false
			for _, s := range w.Path[:ticked] {
				cost += s.Price
			}
		}
		if !clicked || !craftDone(old, goals) { // else more was wanted on the finished one
			craftNext(&plan, f)
		}
		if plan.Spent += cost; clicked && len(w.Path) > 0 {
			if len(w.Path[0].Gets) > 0 {
				if craftClicked(old, f, w.Next) { // else it is another one
					last = w.Next
				}
			} else if news != nil {
				news.Prep = len(w.Path) < 2 || w.Path[1].Do != "new"
			}
		}
		if news != nil && w != nil && !clicked && ticked == 0 {
			news.Missed = !craftRevealed(old, f)
		}
		done := craftDone(f, goals)
		if plan.Done = done; plan.Spent != was.Spent || done != was.Done {
			a.keepPlan(plan)
		}
	}
	st.mu.Lock()
	st.item, st.text, st.with, st.row = f, text, now, 0
	st.ticks = nil // from here on what is really on it counts
	if st.news = news; !same {
		hit := news != nil && slices.ContainsFunc(news.Gained, func(i int) bool {
			return !f.Lines[i].Hidden && slices.ContainsFunc(goals, func(g craft.Goal) bool { return g.Reached(f.Lines[i].Mod) })
		})
		switch {
		case last == nil || hit:
			st.last, st.tries = nil, 0
		case sameStep(last, st.last):
			st.tries++
		default:
			st.last, st.tries = last, 1
		}
	}
	st.mu.Unlock()
	if !same || res.Err != "" || len(res.Ways) == 0 || time.Since(res.prices.At) > time.Hour {
		a.craftAsk()
	}
}

// craftChosen is the way the player follows: the one chosen in the window, else the cheap one (nixny, 30.12.: "würde immer
// günstig standard auswählen"). Where none is worth calling that, the first is the cheapest that anybody would go. The page
// does the same (craftWay in craftwords.js).
func craftChosen(ways []*craft.Way, kind string) *craft.Way {
	for _, k := range []string{kind, "cheap"} {
		if i := slices.IndexFunc(ways, func(w *craft.Way) bool { return w.Kind == k }); i >= 0 {
			return ways[i]
		}
	}
	if len(ways) == 0 {
		return nil
	}
	return ways[0]
}

// gearStop ends the reading in of what is worn.
func (a *app) gearStop() {
	st := &a.tools.gear
	st.mu.Lock()
	defer st.mu.Unlock()
	st.until = time.Time{}
}

// craftAnew: with the next clicks of the way the player may have come to another item without copying anything. rare: to one that
// is rare already and so has another name.
func craftAnew(w *craft.Way, rare bool) bool {
	if w == nil || w.Next == nil {
		return false
	}
	if w.Next.Do == "new" {
		return true
	}
	if len(w.Path) == 0 {
		return false
	}
	s := w.Path[0]
	steps, anew := append([]*craft.Step{s.Step}, s.Miss...), false
	if s.Back >= 0 {
		steps = append(steps, steps[s.Back:]...)
	}
	for _, x := range steps {
		if anew = anew || x.Do == "new"; anew && (!rare || x.Do == "regal" || x.Do == "alchemy" || x.Do == "essence") {
			return true
		}
	}
	return false
}

// craftPaid is what the click from the way cost that made the item of the one before, and whether it was that click. Nobody
// copies the new white item before its first click, so that one may be in it already, whatever the way said about the old one.
func craftPaid(old, now *craft.Found, w *craft.Way) (float64, bool) {
	if craftClicked(old, now, w.Next) {
		return w.Next.Price, true
	}
	if old.Base == now.Base && old.Rarity >= now.Rarity {
		white := &craft.Found{Item: craft.Item{Base: now.Base, Level: now.Level}, Name: now.Name}
		if anew, first := craftStart(w); craftClicked(white, now, first) {
			return anew.Price + first.Price, true
		}
	}
	return 0, false
}

// craftStart is where the way takes a new white item, and its first click; nil: it never does.
func craftStart(w *craft.Way) (anew, first *craft.Step) {
	for _, path := range [][]craft.Stage{w.Path, w.Fresh} {
		for i, s := range path {
			steps := append([]*craft.Step{s.Step}, s.Miss...)
			at := slices.IndexFunc(steps, func(x *craft.Step) bool { return x.Do == "new" })
			switch {
			case at < 0:
			case at+1 < len(steps):
				return steps[at], steps[at+1]
			case s.Back >= 0 && len(s.Miss) > 0:
				return steps[at], steps[s.Back]
			case at == 0 && i+1 < len(path):
				return steps[0], path[i+1].Step
			}
		}
	}
	return nil, nil
}

// craftClicked tells whether the item is what the step made of the one before. The app sees the item only when the key
// is pressed, so what was spent is counted from there; what cannot have come from this one step is not counted.
func craftClicked(old, now *craft.Found, step *craft.Step) bool {
	if step == nil || old.Base != now.Base {
		return false
	}
	if step.Do == "new" {
		return now.Rarity == craft.Normal && len(now.Lines) == 0 && old.Rarity > craft.Normal
	}
	if old.Level != now.Level || old.Rarity == craft.Rare && old.Name != now.Name {
		return false
	}
	left := map[string]int{}
	for _, l := range old.Lines {
		left[strings.Join(l.Text, "\n")]++
	}
	gained, lost, fixed := 0, 0, 0
	for _, l := range old.Lines {
		if l.Fractured {
			fixed--
		}
	}
	for _, l := range now.Lines {
		if l.Fractured {
			fixed++
		}
		if k := strings.Join(l.Text, "\n"); left[k] > 0 {
			left[k]--
		} else {
			gained++
		}
	}
	for _, n := range left {
		lost += n
	}
	became := func(was, is craft.Rarity) bool { return old.Rarity == was && now.Rarity == is }
	stayed := old.Rarity == now.Rarity
	switch step.Do {
	case "magic":
		return became(craft.Normal, craft.Magic) && gained == 1 && lost == 0
	case "augment":
		return became(craft.Magic, craft.Magic) && gained == 1 && lost == 0
	case "regal":
		return became(craft.Magic, craft.Rare) && gained == 1 && lost == 0
	case "alchemy":
		return old.Rarity < craft.Rare && now.Rarity == craft.Rare
	case "exalt":
		return stayed && gained >= 1 && gained <= 2 && lost == 0
	case "annul":
		return stayed && gained == 0 && lost == 1
	case "essence":
		return now.Rarity > old.Rarity && gained <= 1 && lost == 0
	case "chaos", "swap", "bone":
		return stayed && gained == 1 && lost <= 1
	case "fracture":
		return stayed && gained == 0 && lost == 0 && fixed == 1
	case "forge":
		return stayed && gained > 0 && gained <= len(step.Uses) && lost <= len(step.Uses)
	}
	return false
}

// craftRevealed tells whether a hidden modifier was revealed at the Well of Souls and nothing else happened: that costs nothing.
func craftRevealed(old, now *craft.Found) bool {
	hidden := func(l craft.Line) bool { return l.Hidden }
	if !slices.ContainsFunc(old.Lines, hidden) || slices.ContainsFunc(now.Lines, hidden) || len(old.Lines) != len(now.Lines) {
		return false
	}
	for _, l := range old.Lines {
		if !l.Hidden && !slices.ContainsFunc(now.Lines, func(x craft.Line) bool { return slices.Equal(x.Text, l.Text) }) {
			return false
		}
	}
	return true
}

// ── The answer ──

// craftPrices are the prices an answer was worked out with.
type craftPrices struct {
	*leaguePrices
	before *leaguePrices
	Hour   int64
	At     time.Time
}

// of is what one piece costs, in exalted orbs. Omens are not traded every hour, and a single odd trade says nothing:
// then yesterday's price counts, by the worth of a divine orb.
func (p *craftPrices) of(id string) float64 {
	x := p.Items[id].Ex
	_, wild := p.sinceYesterday(p.before, id)
	if (x <= 0 || wild) && p.before != nil && p.before.Div > 0 && p.Div > 0 {
		x = p.before.Items[id].Ex / p.before.Div * p.Div
	}
	return x
}

func (a *app) craftPrices(now time.Time) *craftPrices {
	d, before := a.pricesSoon(now)
	if d == nil {
		return nil
	}
	l := a.priceLeague(d)
	if l == nil {
		return nil
	}
	p := &craftPrices{leaguePrices: l, Hour: d.Hour, At: now}
	if before != nil {
		p.before = before.league(l.Name)
	}
	return p
}

// craftAsk works out the ways for the item and its plan, beside everything else. Only the last question counts.
func (a *app) craftAsk() {
	st := &a.tools.craft
	st.mu.Lock()
	st.n++
	n, f := st.n, st.item
	st.res = craftResult{Wait: f != nil}
	st.mu.Unlock()
	if f == nil {
		return
	}
	plan := a.planNow(f.Base)
	answer := func(r craftResult) {
		st.mu.Lock()
		if st.n == n {
			st.res, st.kept = r, r.Ways
		}
		st.mu.Unlock()
		a.bump()
	}
	q := &craft.Ask{Item: &f.Item, Goals: craftGoals(plan, f.Base), New: craftNew(plan)}
	if q.New >= 0 {
		q.New = max(q.New, 0.01) // for nothing at all it would never use anything else
	}
	if err := q.Check(); err != nil {
		answer(craftResult{Err: craftError(err)})
		return
	}
	go func() {
		p := a.craftPrices(time.Now())
		if p == nil {
			answer(craftResult{Err: "prices"})
			return
		}
		st.calc.Lock()
		defer st.calc.Unlock()
		st.mu.Lock()
		late := st.n != n
		st.mu.Unlock()
		if late {
			return
		}
		defer func() { // a mistake in the working out must not end the app in the middle of the game
			if r := recover(); r != nil {
				log.Printf("crafting: %v\n%s", r, debug.Stack())
				answer(craftResult{Err: "noway"})
			}
		}()
		q.Price, q.Click = p.of, p.of(idDivine)/100
		ways, err := q.Ways()
		if err != nil {
			answer(craftResult{Err: craftError(err)})
			return
		}
		if i := slices.IndexFunc(ways, func(w *craft.Way) bool { return w.Kind == "cheap" }); i > 0 { // it comes first: it is followed without a choice
			cheap := ways[i]
			copy(ways[1:i+1], ways[:i])
			ways[0] = cheap
		}
		answer(craftResult{Ways: ways, prices: p})
	}()
}

// craftNew is what another plain item costs, below 0: there is none. Nobody publishes that; one exalted orb until the player says otherwise. Below
// 0: the player has only this one.
func craftNew(p core.CraftPlan) float64 {
	switch {
	case p.Alone:
		return -1
	case p.New != nil:
		return *p.New
	}
	return 1
}

// ── What the pages show ──

type craftLine struct {
	ID        string `json:"id,omitempty"` // of the modifier, for wanting to keep it
	Text      string `json:"text"`
	Tier      int    `json:"tier,omitempty"`
	Of        int    `json:"of,omitempty"`
	Suffix    bool   `json:"suffix,omitempty"`
	Goal      bool   `json:"goal,omitempty"` // it is what one of the goals wants
	Fractured bool   `json:"fractured,omitempty"`
	Hidden    bool   `json:"hidden,omitempty"` // not revealed at the Well of Souls yet
	Stays     bool   `json:"stays,omitempty"`  // forgemarks cannot take its place
	Bad       bool   `json:"bad,omitempty"`    // it takes the place of a goal
}

type craftGoal struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Tier   int    `json:"tier"`
	Of     int    `json:"of"`
	Suffix bool   `json:"suffix,omitempty"`
	Have   *int   `json:"have,omitempty"` // the line that is it
}

type craftStep struct {
	Do    string   `json:"do"`
	Names []string `json:"names"`           // the currency first, then the omens that have to be active
	Count int      `json:"count,omitempty"` // how many of the currency at once, if more than one
	Omens []string `json:"omens,omitempty"` // what each omen changes, see craft.OmenDoes
	Pic   string   `json:"pic,omitempty"`
	Price float64  `json:"price"`
}

// craftStage is one step of the way as it goes when each works (craft.Stage).
type craftStage struct {
	craftStep
	Hit   float64    `json:"hit"`
	Gets  []int      `json:"gets,omitempty"` // which of the goals it can bring
	Wins  int        `json:"wins,omitempty"`
	Have  int        `json:"have"`           // how many goals are there afterwards
	Lose  float64    `json:"lose,omitempty"` // the chance that it takes a goal away
	Else  *craftStep `json:"else,omitempty"`
	Again bool       `json:"again,omitempty"` // if it does not work: the same once more
	Times float64    `json:"times"`           // how often it is needed on the whole way, on average
	// What follows without copying the item as long as no goal shows up, and where that begins again (craft.Stage).
	Miss []*craftStep `json:"miss,omitempty"`
	Back int          `json:"back"`
}

type craftBuy struct {
	Do    string  `json:"do,omitempty"` // "new": another plain item
	Name  string  `json:"name"`
	Times float64 `json:"times"`
	Price float64 `json:"price"` // of one
}

type craftWay struct {
	Kind   string       `json:"kind"`
	Next   *craftStep   `json:"next,omitempty"`
	Path   []craftStage `json:"path,omitempty"`
	Fresh  []craftStage `json:"fresh,omitempty"` // with a new plain item, if it can come to that
	Hit    [3]float64   `json:"hit"`
	Lose   float64      `json:"lose"`
	Mean   [3]float64   `json:"mean"`
	Works  float64      `json:"works"`
	Steps  float64      `json:"steps"`
	News   float64      `json:"news"` // plain items used up
	Half   float64      `json:"half"`
	Bad    float64      `json:"bad"`
	Within *float64     `json:"within,omitempty"` // the chance to be done with what is left of the limit
	// Only for the window: what the luckiest 0 %, 2 % … 100 % of those that got there paid, and what is to be bought.
	Costs []float64  `json:"costs,omitempty"`
	Buy   []craftBuy `json:"buy,omitempty"`
}

// modText is a modifier's text in the language of the names from the game.
func modText(m *craft.Mod, lang string) string {
	if lang == "de" && len(m.De) > 0 {
		return strings.Join(m.De, ", ")
	}
	return strings.Join(m.En, ", ")
}

// craftRank is which tier of how many a modifier is on this kind of item.
func craftRank(b *craft.Base, m *craft.Mod) (tier, of int) {
	tiers := b.Tiers(m)
	if i := slices.Index(tiers, m); i >= 0 {
		return i + 1, len(tiers)
	}
	return 1, 1
}

func baseName(b *craft.Base, lang string) string {
	if lang == "de" {
		return b.De
	}
	return b.En
}

func partName(id, lang string) string {
	if n := gameNames().id[id]; n != nil {
		return n.in(lang)
	}
	return id[strings.LastIndex(id, "/")+1:]
}

func craftStepOf(s *craft.Step, b *craft.Base, lang string) *craftStep {
	out := &craftStep{Do: s.Do, Price: s.Price}
	uses := s.Uses
	if s.Do == "forge" { // several of the same, no omens
		if out.Count, uses = len(uses), uses[:1]; out.Count == 1 {
			out.Count = 0
		}
	}
	for _, id := range uses {
		out.Names = append(out.Names, partName(id, lang))
		if does := craft.OmenDoes(id); does != "" {
			out.Omens = append(out.Omens, does)
		}
	}
	if s.Do == "new" {
		out.Names = []string{baseName(b, lang)}
	} else if n := gameNames().id[s.Uses[0]]; n != nil {
		out.Pic = n.Pic
	}
	return out
}

func stepKey(s craft.Stage) string { return s.Do + " " + strings.Join(s.Uses, " ") }

// craftTicked is how many steps of a way are ticked off: as far as they are the same steps.
func craftTicked(w *craft.Way, ticks []string) int {
	n := 0
	for w != nil && n < min(len(w.Path), len(ticks)) && stepKey(w.Path[n]) == ticks[n] {
		n++
	}
	return n
}

// craftAt is what a page shows when a step is ticked off there: another plan by now, or other ticks, and the tick is not for it.
func craftAt(no int64, w *craft.Way, ticked int) string {
	return fmt.Sprint(no, " ", w.Kind, " ", ticked)
}

// craftFrom is a way from its step i on, for the card: the steps before are ticked off.
func craftFrom(w craftWay, i int) craftWay {
	if i = min(i, len(w.Path)-1); i > 0 {
		s := w.Path[i]
		w.Next, w.Path, w.Lose, w.Hit = &s.craftStep, w.Path[i:], s.Lose, [3]float64{s.Hit, s.Hit, s.Hit}
	}
	return w
}

func craftWayOf(w *craft.Way, b *craft.Base, p *craftPrices, plan core.CraftPlan, lang string, all bool) craftWay {
	out := craftWay{Kind: w.Kind, Hit: w.Hit, Lose: w.Lose, Mean: w.Mean, Works: w.Works, Steps: w.Steps, Half: w.Luck(0.5), Bad: w.Luck(0.9)}
	if w.Next != nil {
		out.Next = craftStepOf(w.Next, b, lang)
	}
	stage := func(s craft.Stage) craftStage {
		x := craftStage{craftStep: *craftStepOf(s.Step, b, lang), Hit: s.Hit, Gets: s.Gets, Wins: s.Wins, Have: s.Have, Lose: s.Lose, Again: s.Else == s.Step, Back: s.Back}
		for _, m := range s.Miss {
			x.Miss = append(x.Miss, craftStepOf(m, b, lang))
		}
		if s.Else != nil && !x.Again {
			x.Else = craftStepOf(s.Else, b, lang)
		}
		for _, u := range w.Uses {
			if u.Step == s.Step {
				x.Times = u.Times
			}
		}
		return x
	}
	for _, s := range w.Path {
		out.Path = append(out.Path, stage(s))
	}
	for _, s := range w.Fresh {
		out.Fresh = append(out.Fresh, stage(s))
	}
	buy, at := []craftBuy{}, map[string]int{}
	for _, u := range w.Uses {
		if u.Do == "new" {
			out.News += u.Times
			buy = append(buy, craftBuy{Do: "new", Name: baseName(b, lang), Times: u.Times, Price: u.Price})
			continue
		}
		for _, id := range u.Step.Uses {
			i, ok := at[id]
			if !ok {
				i = len(buy)
				at[id], buy = i, append(buy, craftBuy{Name: partName(id, lang), Price: p.of(id)})
			}
			buy[i].Times += u.Times
		}
	}
	if plan.Limit > 0 {
		x := w.Within(max(plan.Limit-plan.Spent, 0))
		out.Within = &x
	}
	if all {
		slices.SortStableFunc(buy, func(x, y craftBuy) int {
			switch d := y.Times*y.Price - x.Times*x.Price; {
			case d > 0:
				return 1
			case d < 0:
				return -1
			}
			return 0
		})
		out.Buy = buy
		for i := range 51 {
			out.Costs = append(out.Costs, math.Round(w.Done(float64(i)/50)*100)/100)
		}
	}
	return out
}

// craftView is the item, the plan and the answer, as both places show them. all: with what only the window needs.
func (a *app) craftView(all bool) map[string]any {
	st, lang := &a.tools.craft, a.itemLang()
	st.mu.Lock()
	f, res, demo, news, last, tries, goOn, ticks, no := st.item, st.res, st.demo != nil, st.news, st.last, st.tries, st.goOn, st.ticks, st.n
	st.mu.Unlock()
	out := map[string]any{"wait": res.Wait, "err": res.Err, "demo": demo, "go": goOn}
	if f == nil {
		return out
	}
	plan := a.planNow(f.Base)
	goals := craftGoals(plan, f.Base)
	out["item"], out["goals"] = a.craftItem(f, goals)
	out["done"] = craftDone(f, goals)
	chosen := craftChosen(res.Ways, plan.Way)
	n := craftTicked(chosen, ticks)
	if res.Wait {
		n = len(ticks) // the window shows the way from before meanwhile
	}
	if n > 0 {
		out["ticks"] = n
	}
	if chosen != nil {
		out["at"], out["ticked"] = craftAt(no, chosen, n), n > 0 && n == len(chosen.Path)
	}
	out["way"], out["new"], out["limit"], out["spent"] = plan.Way, craftNew(plan), plan.Limit, plan.Spent
	if p := res.prices; p != nil {
		ways := []craftWay{}
		for _, w := range res.Ways {
			x := craftWayOf(w, f.Base, p, plan, lang, all)
			if !all && w == chosen {
				x = craftFrom(x, n)
			}
			ways = append(ways, x)
		}
		out["ways"], out["div"], out["hour"], out["league"] = ways, p.Div, p.Hour, p.Name
	}
	if news != nil {
		out["news"] = news
	}
	if chosen != nil && tries > 0 && n == 0 && sameStep(last, chosen.Next) {
		out["tries"] = tries
	}
	return out
}

// craftItem is the item itself with what it rolled, and which of the goals are on it.
func (a *app) craftItem(f *craft.Found, goals []craft.Goal) (map[string]any, []craftGoal) {
	lang := a.itemLang()
	lines := make([]craftLine, len(f.Lines))
	for i, l := range f.Lines {
		lines[i] = craftLine{Text: strings.Join(l.Text, ", "), Tier: l.Tier, Of: l.Of, Suffix: l.Suffix, Fractured: l.Fractured, Hidden: l.Hidden, Stays: l.Fractured || l.Made || l.Dark}
		if l.Mod != nil && !l.Hidden {
			lines[i].ID = l.Mod.ID
		}
	}
	wants := []craftGoal{}
	for i, bad := range f.InTheWay(goals) {
		lines[i].Bad = bad
	}
	for _, g := range goals {
		x := craftGoal{ID: g.Mod.ID, Text: modText(g.Mod, lang), Suffix: g.Mod.Suffix}
		x.Tier, x.Of = craftRank(f.Base, g.Mod)
		if i := slices.IndexFunc(f.Lines, func(l craft.Line) bool { return !l.Hidden && g.Reached(l.Mod) }); i >= 0 {
			x.Have, lines[i].Goal = &i, true
		}
		wants = append(wants, x)
	}
	pre, suf := f.Free()
	room := f.Slots()
	return map[string]any{"slots": room, "base": f.Base.En, "kind": baseName(f.Base, lang), "class": f.Base.Class, "name": f.Name, "level": f.Level,
		"rarity": int(f.Rarity), "stuck": f.Stuck, "free": [2]int{pre, suf}, "lines": lines}, wants
}

// craftGoOn has a window that is open already go to what is asked next: the player comes from the key in the game or the window "Check
// an item". One opened from the app begins with the item (handleToolOpen).
func (a *app) craftGoOn() {
	st := &a.tools.craft
	st.mu.Lock()
	st.goOn++
	st.mu.Unlock()
	a.bump()
}

// craftRecent is a kind of item the player made plans for.
type craftRecent struct {
	Base  string  `json:"base"`
	Name  string  `json:"name"`
	Class string  `json:"class"`
	Goals int     `json:"goals"`
	Spent float64 `json:"spent"`
}

// handleCraft is what the window "Crafting" shows.
func (a *app) handleCraft(w http.ResponseWriter, r *http.Request) any {
	out := a.craftView(true)
	a.mu.Lock()
	out["key"], out["overlay"] = a.hotkeysNow()["craft"], a.set.Overlay && !a.set.OverlayHidden
	plans := slices.Clone(a.set.Craft)
	a.mu.Unlock()
	out["auto"] = a.copyCards()
	out["follow"], out["pin"] = out["auto"] == true && a.craftFollows(time.Now()), a.craftPinned()
	if x := a.craftLast(); x != nil {
		name, base := x.Name, x.Base
		if f, err := craft.Read(x.text); err == nil {
			name, base = f.Name, baseName(f.Base, a.itemLang()) // as the window names it, whatever the game's language is
		}
		out["last"] = map[string]string{"name": name, "base": base, "rarity": x.Rarity}
	}
	recent := []craftRecent{}
	for _, p := range plans {
		if b := craft.FindBase(p.Base); b != nil && len(p.Goals) > 0 && len(recent) < craftLately {
			recent = append(recent, craftRecent{p.Base, baseName(b, a.itemLang()), b.Class, len(p.Goals), p.Spent})
		}
	}
	out["recent"] = recent
	return out
}

// craftLast is the item copied or checked last, where the window could take it and has not: one click, and it is there.
func (a *app) craftLast() *itemAnswer {
	a.tools.craft.mu.Lock()
	text := a.tools.craft.text
	a.tools.craft.mu.Unlock()
	a.tools.item.mu.Lock()
	x := a.tools.item.last
	a.tools.item.mu.Unlock()
	if x == nil || !x.Craft || x.text == text {
		return nil
	}
	return x.in(a.itemLang())
}

// craftPinned: the card of the item that is crafted belongs into the overlay.
func (a *app) craftPinned() bool {
	st := &a.tools.craft
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.pin && st.item != nil
}

// craftTake puts an item into the window; demo: the example's plan.
func (a *app) craftTake(f *craft.Found, text string, demo *core.CraftPlan) {
	st := &a.tools.craft
	st.mu.Lock()
	defer st.mu.Unlock()
	st.pin = st.pin && demo == nil && st.item != nil && st.item.Base == f.Base // pinned was the other one
	st.item, st.text, st.demo, st.away = f, text, demo, false
	st.news, st.last, st.tries, st.kept, st.ticks = nil, nil, 0, nil, nil
}

// handleCraftSet takes an item (copied text, or a kind and a level) or a change of the plan, and answers like handleCraft.
func (a *app) handleCraftSet(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Text  string    `json:"text"`
		Base  string    `json:"base"`
		Level int       `json:"level"`
		Slot  string    `json:"slot"` // a piece of the build (gear.go): the one that is worn there, or a new one of its kind
		X     int       `json:"x"`
		Demo  bool      `json:"demo"`
		Again bool      `json:"again"` // the same once more, after the prices could not be reached
		Goals *[]string `json:"goals"`
		First []string  `json:"first"` // the goals to begin with, where none are known for this kind
		Way   *string   `json:"way"`
		New   *float64  `json:"new"`
		Alone *bool     `json:"alone"` // there is only this one: the plan never says to take another
		Limit *float64  `json:"limit"`
		Spent *float64  `json:"spent"`
		Ticks *int      `json:"ticks"` // so many steps of the way are ticked off
		At    string    `json:"at"`    // where the page was then (craftAt)
		Last  bool      `json:"last"`  // the item copied last (craftLast)
		Pin   *bool     `json:"pin"`   // its card into the overlay, or out of it
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	if in.Last {
		if x := a.craftLast(); x != nil {
			in.Text = x.text
		}
	}
	if in.Slot != "" {
		text, base, level, _ := a.gearText(in.Slot, in.X)
		if base == "" { // another build was chosen meanwhile
			return map[string]string{"error": "input.invalid"}
		}
		if in.Text = text; text == "" {
			in.Base, in.Level = base, level
		}
	}
	if in.Text != "" || in.Base != "" || in.Pin != nil && *in.Pin { // from here on a copy is a click, not a piece that is worn
		a.gearStop()
	}
	st, show := &a.tools.craft, a.craftTake
	switch {
	case in.Demo:
		show(craftSample(a.itemLang()))
	case in.Text != "":
		f, err := craft.Read(in.Text)
		if err != nil {
			return map[string]string{"error": "craft." + craftError(err)}
		}
		show(f, in.Text, nil)
	case in.Base != "":
		b := craft.FindBase(in.Base)
		if b == nil || in.Level < 1 || in.Level > 100 {
			return map[string]string{"error": "input.invalid"}
		}
		show(&craft.Found{Item: craft.Item{Base: b, Level: in.Level}}, "", nil)
	}
	st.mu.Lock()
	f := st.item
	if st.with = time.Now(); st.demo != nil {
		st.with = time.Time{}
	}
	st.mu.Unlock()
	if f == nil {
		return map[string]string{"error": "input.invalid"}
	}
	if in.Text != "" || in.Base != "" {
		a.craftFresh(f)
	}
	plan, again := a.planNow(f.Base), in.Again || in.Demo || in.Text != "" || in.Base != ""
	was := plan
	money := func(to *float64, v *float64) bool {
		if v == nil || math.IsNaN(*v) || *v < 0 || *v > 1e9 {
			return false
		}
		*to = *v
		return true
	}
	if in.Goals == nil && len(in.First) > 0 && len(plan.Goals) == 0 {
		in.Goals = &in.First
	}
	if in.Goals != nil {
		plan.Goals = nil
		for _, g := range *in.Goals {
			if m := craft.ByID(g); m != nil && f.Base.Can(m) && len(plan.Goals) < 6 {
				plan.Goals = append(plan.Goals, g)
			}
		}
		plan.Done = craftDone(f, craftGoals(plan, f.Base)) // wanting more on it goes on with the same one
		again = again || !slices.Equal(was.Goals, plan.Goals)
	}
	if in.Way != nil && len(*in.Way) < 10 {
		plan.Way = *in.Way
	}
	if v := 0.0; money(&v, in.New) {
		plan.New, again = &v, true
	}
	if in.Alone != nil {
		plan.Alone, again = *in.Alone, true
	}
	if in.Ticks != nil {
		st.mu.Lock()
		if w := craftChosen(st.res.Ways, plan.Way); w != nil && in.At == craftAt(st.n, w, craftTicked(w, st.ticks)) {
			st.ticks = nil
			for _, s := range w.Path[:max(0, min(*in.Ticks, len(w.Path)))] {
				st.ticks = append(st.ticks, stepKey(s))
			}
		}
		st.mu.Unlock()
	}
	if in.Goals != nil && !slices.Equal(was.Goals, plan.Goals) {
		st.mu.Lock()
		st.ticks = nil
		st.mu.Unlock()
	}
	money(&plan.Limit, in.Limit)
	money(&plan.Spent, in.Spent)
	if in.Goals != nil || in.Way != nil || in.New != nil || in.Alone != nil || in.Limit != nil || in.Spent != nil {
		a.keepPlan(plan)
	}
	if again {
		st.mu.Lock()
		st.kept = nil // they were for other wishes
		st.mu.Unlock()
		a.craftAsk()
	}
	st.mu.Lock()
	if in.Pin != nil {
		st.pin, st.away = *in.Pin && st.demo == nil, false
	}
	st.mu.Unlock()
	a.cardFollows()
	a.bump()
	return a.handleCraft(w, r)
}

// handleCraftBases finds kinds of items by what is typed, in both languages: name or class ("schwert", "sapphire ring").
func (a *app) handleCraftBases(w http.ResponseWriter, r *http.Request) any {
	type found struct {
		Base  string `json:"base"`
		Name  string `json:"name"`
		Class string `json:"class"`
		rank  int
	}
	words, lang := foldWords(r.URL.Query().Get("q")), a.itemLang()
	out := []found{}
	if len(words) == 0 {
		return map[string]any{"bases": out}
	}
	for _, b := range craft.Bases() {
		if craft.FindBase(b.En) != b { // of two with one name the first is the one that is found
			continue
		}
		name, class := strings.Join(foldWords(b.En+" "+b.De), " "), strings.Join(foldWords(b.Class+" "+craftClassDe[b.Class]), " ")
		rank := 0
		for _, x := range words {
			switch {
			case strings.Contains(" "+name, " "+x):
			case strings.Contains(name, x):
				rank++
			case strings.Contains(class, x):
				rank += 2
			default:
				rank = -100
			}
		}
		if rank >= 0 {
			out = append(out, found{b.En, baseName(b, lang), b.Class, rank*100 + len(b.En)})
		}
	}
	slices.SortStableFunc(out, func(x, y found) int { return x.rank - y.rank })
	return map[string]any{"bases": out[:min(len(out), craftFound)]}
}

// craftClassDe helps the search: the game's files name the classes in English only. The pages have their own words.
var craftClassDe = map[string]string{"One Hand Swords": "Einhandschwert", "Two Hand Swords": "Zweihandschwert", "One Hand Maces": "Einhandstreitkolben",
	"Two Hand Maces": "Zweihandstreitkolben", "One Hand Axes": "Einhandaxt", "Two Hand Axes": "Zweihandaxt", "Daggers": "Dolch", "Claws": "Klaue", "Flails": "Flegel",
	"Spears": "Speer", "Bows": "Bogen", "Crossbows": "Armbrust", "Wands": "Zauberstab", "Sceptres": "Zepter", "Staves": "Stab", "Quarterstaves": "Kampfstab", "Rings": "Ring",
	"Amulets": "Amulett", "Belts": "Gürtel", "Boots": "Stiefel Schuhe", "Gloves": "Handschuhe", "Helmets": "Helm", "Body Armours": "Körperrüstung Brust", "Crest Shields": "Wappenschild", "Targes": "Rundschild", "Tower Shields": "Turmschild",
	"Bucklers": "Faustschild", "Quivers": "Köcher", "Foci": "Fokus", "Jewels": "Juwel", "Talismans": "Talisman", "Traps": "Falle"}

// handleCraftChoices is everything the item at hand can have, for choosing and searching.
func (a *app) handleCraftChoices(w http.ResponseWriter, r *http.Request) any {
	type tier struct {
		ID    string `json:"id"`
		Text  string `json:"text"`
		Level int    `json:"level"`
	}
	type choice struct {
		Suffix bool     `json:"suffix,omitempty"`
		From   string   `json:"from,omitempty"` // "bone": only from the Well of Souls, "essence"
		Why    string   `json:"why,omitempty"`  // why it cannot be chosen
		Not    string   `json:"not,omitempty"`  // the goal it cannot be beside
		Tags   []string `json:"tags,omitempty"`
		Find   string   `json:"find"`            // its text in both languages
		Build  string   `json:"build,omitempty"` // the player's build has it: the tier there (craftbuild.go)
		Tiers  []tier   `json:"tiers"`
	}
	st, lang := &a.tools.craft, a.itemLang()
	st.mu.Lock()
	f := st.item
	st.mu.Unlock()
	out := []choice{}
	if f == nil {
		return map[string]any{"choices": out}
	}
	choices, goals := f.Choices(), craftGoals(a.planNow(f.Base), f.Base)
	plain := &craft.Item{Base: f.Base, Level: 100} // the level has its own word
	wishes := a.buildWishes(f, choices)
	for _, c := range choices {
		m := c.Tiers[0]
		x := choice{Suffix: m.Suffix, Why: c.Why, Tags: m.Tags, Find: strings.Join(m.En, " ") + " " + strings.Join(m.De, " ")}
		switch {
		case m.Desecrated:
			x.From = "bone"
		case m.Crafted:
			x.From = "essence"
		}
		if t := wishes[m]; t != nil {
			x.Build = t.ID
		}
		for _, g := range goals {
			q := &craft.Ask{Item: plain, Goals: []craft.Goal{g, {Mod: m}}}
			if !slices.Contains(c.Tiers, g.Mod) && errors.Is(q.Check(), craft.ErrTogether) {
				x.Not = g.Mod.ID
				break
			}
		}
		for _, t := range c.Tiers {
			x.Tiers = append(x.Tiers, tier{t.ID, modText(t, lang), t.Level})
		}
		out = append(out, x)
	}
	return map[string]any{"choices": out, "level": f.Level}
}

// craftSample is a pair of boots with three of four wishes, for everyone who wants to see an answer before playing.
func craftSample(lang string) (*craft.Found, string, *core.CraftPlan) {
	text := "Item Class: Boots\nRarity: Rare\nSol Trail\nSekhema Sandals\n--------\nItem Level: 82\n--------\n" +
		"{ Prefix Modifier \"Cheetah's\" (Tier: 2) — Speed }\n30% increased Movement Speed\n" +
		"{ Prefix Modifier \"Robust\" (Tier: " + strconv.Itoa(sampleTier("IncreasedLife6")) + ") — Life }\n+92(80-99) to maximum Life\n" +
		"{ Suffix Modifier \"of Magma\" (Tier: 2) — Elemental, Fire, Resistance }\n+38(36-40)% to Fire Resistance\n"
	if lang == "de" {
		text = strings.NewReplacer("30% increased Movement Speed", "30% erhöhte Bewegungsgeschwindigkeit", " to maximum Life", " zu maximalem Leben",
			" to Fire Resistance", " zu Feuerwiderstand").Replace(text)
	}
	f, err := craft.Read(text)
	if err != nil { // the test reads it
		log.Printf("crafting example: %v", err)
		return nil, "", nil
	}
	return f, text, &core.CraftPlan{Base: f.Base.En, Goals: []string{"MovementVelocity5", "IncreasedLife6", "FireResist5", "ColdResist5"}, Limit: 200}
}

func sampleTier(id string) int {
	t, _ := craftRank(craft.FindBase("Sekhema Sandals"), craft.ByID(id))
	return t
}
