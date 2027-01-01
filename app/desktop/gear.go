package main

import (
	"cmp"
	"fmt"
	"log"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

// Crafting begins with the build (nixny, 30.12.): its pieces with the modifiers its author has, the most important first,
// what each more of them costs, and how much of that the piece the player wears has already. Nothing tells an app what a
// character wears, so the player copies each piece once, and Crew remembers it.

const (
	gearReads = 10 * time.Minute // so long after the last piece every copied item still counts as worn
	gearFirst = 3                // the list says what so many of a piece's goals cost
	gearKept  = 16               // pieces of one character
	gearCosts = 600              // answers kept
)

type gearState struct {
	mu      sync.Mutex
	until   time.Time // copied items count as worn
	costs   map[string]*rung
	hour    string // the prices they are for
	todo    []gearAsk
	working bool
}

// gearAsk is one thing to work out: what these goals cost together.
type gearAsk struct {
	key    string
	item   *craft.Item
	goals  []craft.Goal
	new    float64
	way    string
	ladder bool // the window is waiting for it: before what the list needs
	less   bool // for handleLess
}

// rung is what a goal and all before it cost.
type rung struct {
	Cost  float64 `json:"cost"`
	Steps float64 `json:"steps"`
	Works float64 `json:"works"`
	News  float64 `json:"news,omitempty"` // plain items used up
	Err   string  `json:"err,omitempty"`
	at    time.Time
}

// gearAgain: so long after there were no prices they are asked for again.
const gearAgain = 15 * time.Second

// ── The build's pieces ──

type gearPiece struct {
	slot   buildSlot
	base   *craft.Base
	unique string
	goals  []craft.Goal
}

// gearLevel is the item level somebody of this level finds: about their own in the campaign, 82 afterwards.
func gearLevel(level int) int {
	if level == 0 || level >= 65 {
		return 82
	}
	return level
}

// gearNow are the pieces of the build that belong to the level of the character that plays.
func (a *app) gearNow() (name string, who core.CharSeen, all []core.CharSeen, out []gearPiece) {
	file, b, who, all := a.buildNow()
	if b == nil {
		return "", who, all, nil
	}
	level := who.Level
	if parts := a.buildActs(file, b); len(parts) > 0 {
		if level == 0 {
			level = 100
		}
		i := actAt(parts, level)
		b = wornUntil(parts[i].f, parts[:i], level)
	}
	if level == 0 {
		level = 100
	}
	for _, s := range b.Slots {
		if l := s.Levels.span(); level < l[0] || level > l[1] {
			continue
		}
		first, _, _ := strings.Cut(plainText(s.Text), "\n")
		p := gearPiece{slot: s, base: craft.FindBase(strings.TrimSpace(first)), unique: s.Unique}
		if p.base == nil && p.unique == "" { // a flask, or a guide in the author's own words
			continue
		}
		if p.base != nil && p.unique == "" {
			p.goals = gearGoals(s, p.base, gearLevel(who.Level))
		}
		out = append(out, p)
	}
	return b.Name, who, all, out
}

// gearGoals are the modifiers of a piece, the most important first. The build does not say which that is: a modifier of a
// good tier is there on purpose, one of a bad tier mostly came along. What does not fit beside the better ones is left out.
func gearGoals(s buildSlot, base *craft.Base, level int) []craft.Goal {
	f := &craft.Found{Item: craft.Item{Base: base, Level: level}}
	s.Levels = nil
	wishes := wishesOf(&buildFile{Slots: []buildSlot{s}}, 1, f, f.Choices())
	mods := slices.SortedFunc(maps.Values(wishes), func(x, y *craft.Mod) int {
		i, n := craftRank(base, x)
		j, m := craftRank(base, y)
		return cmp.Or(cmp.Compare(i, j), cmp.Compare(m, n), cmp.Compare(x.ID, y.ID))
	})
	var out []craft.Goal
	for _, m := range mods {
		q := &craft.Ask{Item: &f.Item, Goals: append(slices.Clone(out), craft.Goal{Mod: m})}
		if q.Check() == nil {
			out = q.Goals
		}
	}
	return out
}

// ── What the player wears ──

// gearKind is where something is worn, for comparing: a class, but any weapon for a weapon.
func gearKind(b *craft.Base) string {
	switch b.Class {
	case "Rings", "Amulets", "Belts", "Boots", "Gloves", "Helmets", "Body Armours":
		return b.Class
	case "Crest Shields", "Targes", "Tower Shields", "Bucklers", "Foci", "Quivers":
		return "offhand"
	case "Jewels":
		return ""
	}
	return "weapon"
}

// gearRead reads what the player wears; unique items have no modifiers here. nil: nothing that is worn.
func gearRead(text string) *craft.Found {
	f, err := craft.Read(text)
	if err != nil {
		it, ok := parseItem(text)
		if !ok {
			return nil
		}
		b := craft.FindBase(it.Base)
		if b == nil {
			b = craft.FindBase(it.Name)
		}
		if b == nil {
			return nil
		}
		f = &craft.Found{Item: craft.Item{Base: b}, Name: it.Name}
	}
	if gearKind(f.Base) == "" {
		return nil
	}
	return f
}

// wornBy is under which name the pieces of a character are kept: "" while the only one had none yet. a.mu is held.
func (a *app) wornBy(who core.CharSeen, all []core.CharSeen) string {
	name := strings.ToLower(who.Name)
	if len(all) < 2 && len(a.set.Worn[name]) == 0 && len(a.set.Worn[""]) > 0 {
		return ""
	}
	return name
}

// gearWear notes a piece as worn. As many of a kind stay as the build has, the newest: the one before was taken off.
func (a *app) gearWear(text string) *craft.Found {
	f := gearRead(text)
	if f == nil || len(text) > itemTextMax {
		return nil
	}
	_, who, all, pieces := a.gearNow()
	kind, most := gearKind(f.Base), 0
	for _, p := range pieces {
		if p.base != nil && gearKind(p.base) == kind {
			most++
		}
	}
	if kind == "Rings" {
		most = 2
	}
	a.mu.Lock()
	key := a.wornBy(who, all)
	kept, n := []core.WornItem{{Text: text, At: time.Now().Unix()}}, 1
	for _, w := range a.set.Worn[key] { // the newest first
		o := gearRead(w.Text)
		if o == nil || w.Text == text || len(kept) >= gearKept {
			continue
		}
		if gearKind(o.Base) == kind {
			if n >= max(most, 1) || gearSame(o, f) {
				continue
			}
			n++
		}
		kept = append(kept, w)
	}
	worn := maps.Clone(a.set.Worn)
	if worn == nil {
		worn = map[string][]core.WornItem{}
	}
	worn[key], a.set.Worn = kept, worn
	a.save()
	a.mu.Unlock()
	a.bump()
	return f
}

// gearSame: it is the same piece, changed since.
func gearSame(x, y *craft.Found) bool {
	return x.Name != "" && x.Name == y.Name && x.Base == y.Base
}

// gearReading tells whether copied items count as worn now.
func (a *app) gearReading() bool {
	st := &a.tools.gear
	st.mu.Lock()
	defer st.mu.Unlock()
	return time.Now().Before(st.until)
}

// gearNote says what was noted as worn: at which slot of the build ("": it has none for it), and how much of the build it has.
type gearNote struct {
	Slot     string
	X        int
	Kind     string // the base's name in the player's language
	Have, Of int
}

// gearTook takes a copied item for one that is worn, while the player reads theirs in. nil: it is not, and gets its card.
func (a *app) gearTook(text string) *gearNote {
	if !a.gearReading() {
		return nil
	}
	f := a.gearWear(text)
	if f == nil {
		return nil
	}
	st := &a.tools.gear
	st.mu.Lock()
	if !st.until.IsZero() { // else it was ended meanwhile
		st.until = time.Now().Add(gearReads)
	}
	st.mu.Unlock()
	out := &gearNote{Kind: baseName(f.Base, a.itemLang())}
	_, _, pieces, match := a.gearOn()
	for i, p := range pieces {
		if m := match[i]; m != nil && m.text == text {
			out.Slot, out.X, out.Have, out.Of = p.slot.Slot, p.slot.X, gearHas(m.f, p.goals), len(p.goals)
		}
	}
	return out
}

// gearOn are the pieces of the build with what is worn of each.
func (a *app) gearOn() (name string, who core.CharSeen, pieces []gearPiece, match []*gearWorn) {
	name, who, all, pieces := a.gearNow()
	a.mu.Lock()
	kept := slices.Clone(a.set.Worn[a.wornBy(who, all)])
	a.mu.Unlock()
	var worn []gearWorn
	for _, k := range kept {
		if f := gearRead(k.Text); f != nil {
			worn = append(worn, gearWorn{f, k.Text, k.At})
		}
	}
	return name, who, pieces, gearMatch(pieces, worn)
}

// gearText is what crafting begins with at a slot of the build: the piece that is worn there if it is of the build's kind (text ""
// otherwise), that kind with the item level to look for, and all the build wants on it. base "": there is nothing to craft.
func (a *app) gearText(slot string, x int) (text, base string, level int, goals []string) {
	_, who, pieces, match := a.gearOn()
	for i, p := range pieces {
		if p.slot.Slot != slot || p.slot.X != x || len(p.goals) == 0 {
			continue
		}
		if m := match[i]; m != nil && m.f.Base == p.base && m.f.Level > 0 {
			text = m.text
		}
		for _, g := range p.goals {
			goals = append(goals, g.Mod.ID)
		}
		return text, p.base.En, gearLevel(who.Level), goals
	}
	return "", "", 0, nil
}

type gearWorn struct {
	f    *craft.Found
	text string
	at   int64
}

// gearMatch says for each piece of the build what the player wears there: of several of a kind the one that has the most of it.
func gearMatch(pieces []gearPiece, worn []gearWorn) []*gearWorn {
	out, used := make([]*gearWorn, len(pieces)), map[int]bool{}
	for {
		best, piece, what := -1, 0, 0
		for i, p := range pieces {
			if out[i] != nil || p.base == nil {
				continue
			}
			for j, w := range worn {
				if used[j] || gearKind(w.f.Base) != gearKind(p.base) {
					continue
				}
				n := 100 * gearHas(w.f, p.goals)
				if w.f.Base == p.base {
					n += 2
				} else if w.f.Base.Class == p.base.Class {
					n++
				}
				if n > best {
					best, piece, what = n, i, j
				}
			}
		}
		if best < 0 {
			return out
		}
		out[piece], used[what] = &worn[what], true
	}
}

func gearHas(f *craft.Found, goals []craft.Goal) (n int) {
	for _, g := range goals {
		if craftReached(f, g) {
			n++
		}
	}
	return n
}

// ── What it costs ──

func gearKey(it *craft.Item, goals []craft.Goal, fresh float64, way string) string {
	var b strings.Builder
	fmt.Fprint(&b, craft.Learnt(), "|", it.Base.En, "|", it.Level, "|", it.Rarity, "|", it.Stuck, "|", fresh, "|", way)
	for _, h := range it.Mods {
		id := ""
		if h.Mod != nil {
			id = h.Mod.ID
		}
		fmt.Fprint(&b, "|", id, h.Fractured, h.Hidden)
	}
	ids := make([]string, len(goals))
	for i, g := range goals {
		if ids[i] = g.Mod.ID; g.Any > 0 {
			ids[i] += "?" + strconv.Itoa(g.Any)
		}
	}
	slices.Sort(ids)
	return b.String() + ">" + strings.Join(ids, ",")
}

// gearCost is what these goals cost on such an item, nil while it is worked out.
func (a *app) gearCost(it *craft.Item, goals []craft.Goal, plan core.CraftPlan, ladder bool) *rung {
	return a.gearAsked(gearAsk{item: it, goals: goals, new: craftNew(plan, it), way: plan.Way, ladder: ladder})
}

func (a *app) gearAsked(q gearAsk) *rung {
	it, goals, ladder := q.item, q.goals, q.ladder
	if err := (&craft.Ask{Item: it, Goals: goals}).Check(); err != nil {
		return &rung{Err: craftError(err)}
	}
	q.key = gearKey(it, goals, q.new, q.way)
	st := &a.tools.gear
	st.mu.Lock()
	defer st.mu.Unlock()
	if r := st.costs[q.key]; r != nil && (r.Err != "prices" || time.Since(r.at) < gearAgain) {
		return r
	}
	i := slices.IndexFunc(st.todo, func(o gearAsk) bool { return o.key == q.key })
	switch {
	case i < 0:
		st.todo = append(st.todo, q)
	case ladder:
		st.todo[i].ladder = true
	}
	if !st.working {
		st.working = true
		go a.gearWork()
	}
	return nil
}

// gearWork works out what is asked for, one after the other, and what the window waits for first.
func (a *app) gearWork() {
	st := &a.tools.gear
	for {
		st.mu.Lock()
		if len(st.todo) == 0 {
			st.working = false
			st.mu.Unlock()
			a.bump()
			return
		}
		i := max(slices.IndexFunc(st.todo, func(q gearAsk) bool { return q.ladder }), 0)
		q := st.todo[i]
		st.mu.Unlock()

		p, r := a.gearPrices(), &rung{Err: "prices", at: time.Now()}
		if p != nil {
			r = a.gearSolve(q, p)
		}
		st.mu.Lock()
		if st.costs == nil || len(st.costs) >= gearCosts {
			st.costs = map[string]*rung{}
		}
		if p == nil { // all that waits needs them: asked again when the window asks again
			for _, o := range st.todo {
				st.costs[o.key] = r
			}
			st.todo = nil
		} else {
			st.costs[q.key] = r
			st.todo = slices.DeleteFunc(st.todo, func(o gearAsk) bool { return o.key == q.key })
		}
		st.mu.Unlock()
		if q.ladder {
			a.bump()
		}
	}
}

func (a *app) gearSolve(q gearAsk, p *craftPrices) (r *rung) {
	calc := &a.tools.craft.calc // the way of the item at hand comes in between
	calc.Lock()
	defer calc.Unlock()
	defer func() { // as in craftAsk: no mistake here may end the app
		if x := recover(); x != nil {
			log.Printf("crafting costs: %v\n%s", x, debug.Stack())
			r = &rung{Err: "noway"}
		}
	}()
	if q.new >= 0 {
		q.new = max(q.new, 0.01)
	}
	ways, err := (&craft.Ask{Item: q.item, Goals: q.goals, New: q.new, Price: p.of, Click: p.of(idDivine) / 100}).Ways()
	if err != nil {
		return &rung{Err: craftError(err)}
	}
	w := craftChosen(ways, q.way)
	if w == nil { // it has them all
		return &rung{Works: 1}
	}
	return rungOf(w)
}

func rungOf(w *craft.Way) *rung {
	r := &rung{Cost: w.Mean[craft.Middle], Steps: w.Steps, Works: w.Works}
	for _, u := range w.Uses {
		if u.Do == "new" {
			r.News += u.Times
		}
	}
	return r
}

// gearPrices are the prices the costs are for. With other ones they are forgotten, also that there were none. It may take
// a while; the window asks only once there are some.
func (a *app) gearPrices() *craftPrices {
	p, hour := a.craftPrices(time.Now()), ""
	if p != nil {
		hour = p.Name + strconv.FormatInt(p.Hour, 10)
	}
	st := &a.tools.gear
	st.mu.Lock()
	defer st.mu.Unlock()
	if hour != st.hour {
		st.hour, st.costs = hour, nil
	}
	return p
}

func (a *app) gearFresh() {
	if a.tools.prices.have.Load() != nil {
		a.gearPrices()
	}
}

// ── What the window asks ──

func gearGoalOf(g craft.Goal, b *craft.Base, f *craft.Found, lang string) craftGoal {
	tier, of := craftRank(b, g.Mod)
	out := craftGoal{ID: g.Mod.ID, Text: modText(g.Mod, lang), Tier: tier, Of: of, Suffix: g.Mod.Suffix, Any: g.Any > 0}
	if f != nil {
		if i := slices.IndexFunc(f.Lines, func(l craft.Line) bool { return !l.Hidden && l.Mod != nil && g.Reached(l.Mod) }); i >= 0 {
			out.Have = &i
		}
	}
	return out
}

// handleGear lists the pieces of the build and what the player wears of them.
func (a *app) handleGear(w http.ResponseWriter, r *http.Request) any {
	type piece struct {
		Slot   string      `json:"slot"`
		X      int         `json:"x"`
		Base   string      `json:"base,omitempty"`
		Kind   string      `json:"kind,omitempty"` // the base's name in the player's language
		Class  string      `json:"class,omitempty"`
		Unique string      `json:"unique,omitempty"`
		Goals  []craftGoal `json:"goals"`
		First  int         `json:"first"`          // so many of them
		Cost   *rung       `json:"cost,omitempty"` // cost this; missing: still being worked out
		Worn   any         `json:"worn,omitempty"` // as the item of the window (craftItem), with how many of the goals it has and when it was copied
	}
	name, who, pieces, match := a.gearOn()
	lang := a.itemLang()
	a.mu.Lock()
	copies := a.set.Overlay && !a.set.OverlayHidden && !a.set.CopyCardOff
	a.mu.Unlock()
	level, out := gearLevel(who.Level), []piece{}
	a.gearFresh()
	for i, p := range pieces {
		x := piece{Slot: p.slot.Slot, X: p.slot.X, Unique: p.unique, Goals: []craftGoal{}}
		var on *craft.Found
		if m := match[i]; m != nil {
			on = m.f
			item, _ := a.craftItem(on, p.goals)
			item["have"], item["at"] = gearHas(on, p.goals), m.at
			x.Worn = item
		}
		if p.base != nil {
			x.Base, x.Kind, x.Class = p.base.En, baseName(p.base, lang), p.base.Class
			for _, g := range p.goals {
				x.Goals = append(x.Goals, gearGoalOf(g, p.base, on, lang))
			}
		}
		if x.First = min(len(p.goals), gearFirst); x.First > 0 {
			x.Cost = a.gearCost(&craft.Item{Base: p.base, Level: level}, p.goals[:x.First], a.craftPlan(p.base), false)
		}
		out = append(out, x)
	}
	return map[string]any{"build": name, "char": who.Name, "level": level, "reading": a.gearReading(), "copies": copies && hasWebView(), "pieces": out}
}

// handleGearSet begins or ends the reading in of what is worn, or notes one piece.
func (a *app) handleGearSet(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Read   *bool  `json:"read"`
		Text   string `json:"text"`   // one piece, pasted
		Last   bool   `json:"last"`   // the item copied last
		Forget string `json:"forget"` // the slot whose piece is not worn any more, "*": all
		X      int    `json:"x"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	st := &a.tools.gear
	if in.Read != nil {
		st.mu.Lock()
		if st.until = (time.Time{}); *in.Read {
			st.until = time.Now().Add(gearReads)
		}
		st.mu.Unlock()
		a.bump()
	}
	if in.Last {
		a.tools.item.mu.Lock()
		if x := a.tools.item.last; x != nil {
			in.Text = x.text
		}
		a.tools.item.mu.Unlock()
	}
	if (in.Last || in.Text != "") && a.gearWear(in.Text) == nil {
		return map[string]string{"error": "gear.not_worn"}
	}
	if in.Forget != "" {
		a.gearForget(in.Forget, in.X)
	}
	return a.handleGear(w, r)
}

func (a *app) gearForget(slot string, x int) {
	_, _, on, match := a.gearOn()
	who, all := a.whoPlays()
	a.mu.Lock()
	defer a.mu.Unlock()
	key := a.wornBy(who, all)
	kept := slices.DeleteFunc(slices.Clone(a.set.Worn[key]), func(w core.WornItem) bool {
		return slot == "*" || slices.ContainsFunc(match, func(m *gearWorn) bool {
			if m == nil || m.text != w.Text {
				return false
			}
			p := on[slices.Index(match, m)].slot
			return p.Slot == slot && p.X == x
		})
	})
	worn := maps.Clone(a.set.Worn)
	if delete(worn, key); len(kept) > 0 {
		worn[key] = kept
	}
	a.set.Worn = worn
	a.save()
}

// handleLadder says what each goal costs together with those before it, in the order the player has them. Without a kind it is
// for the item at hand.
func (a *app) handleLadder(w http.ResponseWriter, r *http.Request) any {
	type step struct {
		craftGoal
		*rung
		Wait bool `json:"wait,omitempty"`
	}
	v, st := r.URL.Query(), &a.tools.craft
	st.mu.Lock()
	f := st.item
	st.mu.Unlock()
	if name := v.Get("base"); name != "" {
		level, _ := strconv.Atoi(v.Get("level"))
		b := craft.FindBase(name)
		if b == nil || level < 1 || level > 100 {
			return map[string]string{"error": "input.invalid"}
		}
		f = &craft.Found{Item: craft.Item{Base: b, Level: level}}
	}
	out := []step{}
	if f == nil {
		return map[string]any{"rungs": out}
	}
	plan := a.planNow(f.Base)
	goals := craftGoals(plan, f.Base)
	if v.Has("goals") {
		plan = craftPick(plan, strings.Split(v.Get("goals"), ","), f.Base)
		goals = craftGoals(plan, f.Base)
	}
	goals = goals[:min(len(goals), 6)]
	a.gearFresh()
	g := &a.tools.gear
	g.mu.Lock() // what was asked before is not looked at any more
	g.todo = slices.DeleteFunc(g.todo, func(q gearAsk) bool { return q.ladder })
	g.mu.Unlock()
	wait := false
	for i, goal := range goals {
		x := step{craftGoal: gearGoalOf(goal, f.Base, f, a.itemLang())}
		if x.rung = a.gearCost(&f.Item, goals[:i+1], plan, true); x.rung == nil {
			x.Wait, wait = true, true
		}
		out = append(out, x)
	}
	return map[string]any{"wait": wait, "rungs": out}
}

// handleLess is what the item at hand costs if the goals still missing may be one tier or two lower (nixny, 31.12.: "auch
// alternativ wege anbieten, weil es perfect zu hitten ja schon immer unwahrscheinlich ist").
func (a *app) handleLess(w http.ResponseWriter, r *http.Request) any {
	type offer struct {
		Lower int         `json:"lower"`
		Goals []craftGoal `json:"goals"`
		*rung
		Wait bool `json:"wait,omitempty"`
	}
	st, out, wait := &a.tools.craft, []offer{}, false
	st.mu.Lock()
	f := st.item
	st.mu.Unlock()
	if f == nil {
		return map[string]any{"less": out}
	}
	plan := a.planNow(f.Base)
	goals, was := craftGoals(plan, f.Base), ""
	a.gearFresh()
	g := &a.tools.gear
	g.mu.Lock()
	g.todo = slices.DeleteFunc(g.todo, func(q gearAsk) bool { return q.less && !q.ladder })
	g.mu.Unlock()
	for n := 1; n <= 2; n++ {
		lower, ids, changed := slices.Clone(goals), "", false
		for i, x := range goals {
			if tiers := f.Base.Tiers(x.Mod); !craftReached(f, x) {
				if at := slices.Index(tiers, x.Mod); at >= 0 && at+1 < len(tiers) {
					lower[i].Mod, changed = tiers[min(at+n, len(tiers)-1)], true
				}
			}
			ids += lower[i].Mod.ID + " "
		}
		if !changed || ids == was {
			break
		}
		was = ids
		x := offer{Lower: n}
		for _, y := range lower {
			x.Goals = append(x.Goals, gearGoalOf(y, f.Base, f, a.itemLang()))
		}
		if x.rung = a.gearAsked(gearAsk{item: &f.Item, goals: lower, new: craftNew(plan, &f.Item), way: plan.Way, less: true}); x.rung == nil {
			x.Wait, wait = true, true
		}
		out = append(out, x)
	}
	return map[string]any{"wait": wait, "less": out}
}
