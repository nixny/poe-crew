package main

// Crafting without the game (nixny, 31.12.: "eine ausgeprägte Simulationsgegend … mit allen Stats, Chancen etc. angezeigt"): the item
// of the window as one that exists in Crew alone, with every currency there is. Before a click it shows the chance of everything that
// can come of it, after it how that click was against the best one, and what of it was luck: one is to learn how it goes, not just to
// be told ("man soll mit dem Tool auch lernen können, wie Crafting geht"). Nothing of it touches the game or the counted spending.

import (
	"cmp"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	simKeeps  = 400              // clicks that can be taken back
	simIdle   = 10 * time.Minute // so long after the last click the working out is let go of: it takes some 30 MB and more
	simClicks = 5000             // at most, where Crew clicks on by itself
	simTries  = 1000             // played through at once
	simTime   = 1500 * time.Millisecond
)

type simState struct {
	mu     sync.Mutex
	of     string // which item, goals and prices it is for
	kit    *craft.Kit
	begin  *craft.Play
	rank   map[*craft.Mod][2]int
	prices *craftPrices
	fresh  float64 // what a new, plain one costs
	guide  *craft.Guide
	wait   bool // the guide is being worked out
	known  [2]simKnown
	way    string
	alone  bool // the plan goes on with this item only: what a plain one costs is worked out apart from it, as the second
	own    bool // something is missing on the item as it was copied
	idle   *time.Timer
	turns  []simTurn // the last one is now
	tool   craft.Tool
	white  bool // it began with a new, plain one
}

type simKnown struct {
	guide       *craft.Guide
	wait, tried bool
}

// simTurn is the item after a click.
type simTurn struct {
	p      *craft.Play
	plain  bool // it comes from a plain one, not from the item that was copied
	first  bool // still as it was copied
	spent  float64
	clicks int
	tool   *craft.Tool
	change craft.Change
	times  int // so many clicks of the same were done at once
	mine   *simMark
	best   int // clicks that were the best or as good, of so many that could be compared
	of     int
}

// simMark is how the last click was.
type simMark struct {
	Mine, Best craft.Rank
	Luck       float64 // what came is worth so much more (below 0: less) than on average
	Known      bool    // Luck is
}

func (s *simState) now() *simTurn { return &s.turns[len(s.turns)-1] }

// again begins from the start.
func (s *simState) again(white bool) {
	s.white = white || s.kit.Item.Rarity == craft.Normal
	p := s.begin
	if white {
		p = s.kit.White()
	}
	s.turns, s.tool = []simTurn{{p: p, plain: p != s.begin, first: p == s.begin && s.own}}, craft.Tool{}
}

// craftSim is the simulator for the item of the window; nil: there is none, or no prices. Its lock is held then.
func (a *app) craftSim() *simState {
	st, s := &a.tools.craft, &a.tools.sim
	st.mu.Lock()
	f := st.item
	st.mu.Unlock()
	if f == nil {
		return nil
	}
	p := a.craftPrices(time.Now())
	if p == nil {
		return nil
	}
	plan := a.planNow(f.Base)
	goals, fresh := craftGoals(plan, f.Base), craftNew(plan, &f.Item)
	key := gearKey(&f.Item, goals, fresh, plan.Way) + p.Name + fmt.Sprint(p.Hour)
	for _, l := range f.Lines {
		key += "|" + strings.Join(l.Text, ",")
	}
	s.mu.Lock()
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idle = time.AfterFunc(simIdle, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.guide, s.known = nil, [2]simKnown{}
	})
	if s.of == key {
		a.simAim(s)
		return s
	}
	it, lines := f.Item, f.Lines
	if f.Stuck != "" || slices.ContainsFunc(it.Mods, func(h craft.Have) bool { return h.Hidden || h.Mod == nil }) {
		it, lines = craft.Item{Base: f.Base, Level: f.Level}, nil // nothing can be done to this one: a new one of its kind
	}
	s.of, s.kit, s.prices, s.rank = key, craft.NewKit(&it, goals), p, map[*craft.Mod][2]int{}
	s.begin, s.own = s.kit.Play(lines), !craftDone(f, goals)
	s.again(false)
	s.fresh, s.way, s.alone, s.known = craftFreshPrice(plan), plan.Way, fresh < 0, [2]simKnown{}
	a.simAim(s)
	return s
}

// simAim takes the calculation that knows the item as it is now, and has it made if there is none yet. Called with the lock held.
func (a *app) simAim(s *simState) {
	k := 0
	if s.alone && (s.now().plain || !s.own) {
		k = 1
	}
	x := &s.known[k]
	if !x.tried && len(s.kit.Goals) > 0 {
		x.wait, x.tried = true, true
		q := &craft.Ask{Item: s.kit.Item, Goals: s.kit.Goals, New: s.fresh, Keep: true, Price: s.prices.of, Click: s.prices.of(idDivine) / 100}
		if k == 1 || !s.own { // with everything on it there is still something to learn from a new one
			q.Item = &craft.Item{Base: s.kit.Item.Base, Level: s.kit.Item.Level}
		} else if s.alone {
			q.New = -1
		}
		go a.simGuide(s.of, k, q, s.way)
	}
	s.guide, s.wait = x.guide, x.wait
}

func (a *app) simGuide(key string, k int, q *craft.Ask, way string) {
	var g *craft.Guide
	defer func() {
		if r := recover(); r != nil {
			log.Printf("crafting, simulator: %v\n%s", r, debug.Stack())
		}
		s := &a.tools.sim
		s.mu.Lock()
		if s.of == key {
			s.known[k].guide, s.known[k].wait = g, false
			a.simAim(s)
		}
		s.mu.Unlock()
		a.bump()
	}()
	calc := &a.tools.craft.calc
	calc.Lock()
	defer calc.Unlock()
	if ways, err := q.Ways(); err == nil {
		if w := craftChosen(ways, way); w != nil {
			if g = w.Guide(); g == nil { // that one can fail: what it still costs cannot be said, so it is the best one
				if w = craftChosen(ways, ""); w != nil {
					g = w.Guide()
				}
			}
		}
	}
}

func (s *simState) price(t *craft.Tool) (sum float64) {
	if t.Do == "new" {
		return s.fresh
	}
	for _, id := range t.Uses() {
		sum += s.prices.of(id)
	}
	return sum
}

func simSame(a, b *craft.Tool) bool {
	x, y := slices.Clone(a.Uses()), slices.Clone(b.Uses())
	slices.Sort(x)
	slices.Sort(y)
	return a.Do == b.Do && slices.Equal(x, y)
}

// use clicks once.
func (s *simState) use(r *rand.Rand, t craft.Tool) {
	was := s.now()
	next := simTurn{spent: was.spent + s.price(&t), clicks: was.clicks + 1, tool: &t, times: 1, best: was.best, of: was.of, plain: was.plain || t.Do == "new"}
	next.p, next.change = was.p.Use(r, t)
	if s.guide != nil {
		ranks := s.guide.Ranks(was.p, was.first)
		if i := slices.IndexFunc(ranks, func(x craft.Rank) bool { return simSame(&x.Tool, &t) }); i >= 0 {
			next.mine = &simMark{Mine: ranks[i], Best: ranks[0]}
			next.luck(s)
			if next.of++; simGood(next.mine) == "best" {
				next.best++
			}
		}
	}
	s.turns = append(s.turns, next)
	if len(s.turns) > simKeeps {
		s.turns = slices.Delete(s.turns, 1, 2)
	}
}

// luck is worked out when it is known what came.
func (x *simTurn) luck(s *simState) {
	if x.mine == nil || x.mine.Mine.Dead > 0 || s.guide == nil {
		return
	}
	if left, _, ok := s.guide.At(x.p, false); ok {
		x.mine.Luck, x.mine.Known = x.mine.Mine.Cost-x.mine.Mine.Price-left, true
	}
}

// simGood is how a click was: what the chances are known to is no mistake. On a long way that alone would let every click pass, also an orb
// thrown away: what loses more than half of its own price is not the best one.
func simGood(m *simMark) string {
	switch more := m.Mine.Cost / max(m.Best.Cost, 0.01); {
	case m.Mine.Dead > m.Best.Dead:
		return "dead"
	case m.Mine.Own || more < 1.03 && m.Mine.Cost-m.Best.Cost <= m.Mine.Price/2:
		return "best"
	case more < 1.15:
		return "good"
	}
	return "dear"
}

// ── What the page asks ──

type simLine struct {
	craftLine
	Dark bool    `json:"dark,omitempty"`
	Gone float64 `json:"gone,omitempty"` // the chance that the chosen currency takes it off
	Fix  float64 `json:"fix,omitempty"`  // or fractures it
	Mark bool    `json:"mark,omitempty"` // it is to be replaced by a Forgemark
}

type simTool struct {
	craft.Tool
	Name  string  `json:"name"`
	Pic   string  `json:"pic,omitempty"`
	Price float64 `json:"price"`
	Why   string  `json:"why,omitempty"`  // why it cannot be used now
	Does  string  `json:"does,omitempty"` // of an omen
	On    bool    `json:"on,omitempty"`
}

type simTier struct {
	Tier  int     `json:"tier"`
	Text  string  `json:"text"`
	P     float64 `json:"p"`
	Level int     `json:"level"`
	Goal  bool    `json:"goal,omitempty"`
}

type simCome struct {
	Text   string    `json:"text"`
	Suffix bool      `json:"suffix,omitempty"`
	P      float64   `json:"p"`
	Goal   float64   `json:"goal,omitempty"` // of that, what reaches a goal
	Dark   bool      `json:"dark,omitempty"` // only from the Well of Souls
	Tiers  []simTier `json:"tiers"`
	Find   string    `json:"find"`
}

type simRank struct {
	craftStep
	Cost float64 `json:"cost"`
	Hit  float64 `json:"hit"`
	Lose float64 `json:"lose,omitempty"`
	Dead float64 `json:"dead,omitempty"`
	Own  bool    `json:"own,omitempty"` // what Crew would do
}

func simRankOf(x craft.Rank, b *craft.Base, lang string) simRank {
	st := &craft.Step{Do: x.Do, Price: x.Price}
	if x.Do != "new" {
		st.Uses = x.Uses()
	}
	return simRank{*craftStepOf(st, b, lang), x.Cost, x.Hit, x.Lose, x.Dead, x.Own}
}

// simRanks are the best of them; where a currency comes in many shapes, its two best. What Crew would do is always there.
func simRanks(all []craft.Rank, b *craft.Base, lang string) (out []simRank) {
	of := map[string]int{}
	for _, x := range all {
		if of[x.Do]++; x.Own || of[x.Do] <= 2 && len(out) < 8 {
			out = append(out, simRankOf(x, b, lang))
		}
	}
	return out
}

func (s *simState) line(x *craft.Piece, lang string) simLine {
	out := simLine{craftLine: craftLine{ID: x.ID, Text: x.Words(lang == "de"), Suffix: x.Suffix, Goal: s.kit.Goal(x.Mod) >= 0, Fractured: x.Fractured, Stays: x.Fractured || x.Made || x.Dark || x.Desecrated}, Dark: x.Dark || x.Desecrated}
	out.Tier, out.Of = s.tier(x.Mod)
	return out
}

func (s *simState) tier(m *craft.Mod) (tier, of int) {
	r, ok := s.rank[m]
	if !ok {
		r[0], r[1] = craftRank(s.kit.Item.Base, m)
		s.rank[m] = r
	}
	return r[0], r[1]
}

func (s *simState) view(lang string) map[string]any {
	x, b := s.now(), s.kit.Item.Base
	p := x.p
	free, slots := p.Room()
	out := map[string]any{"base": b.En, "kind": baseName(b, lang), "level": s.kit.Item.Level, "rarity": int(p.Rarity), "free": free, "slots": slots, "white": s.white, "own": len(s.begin.Mods) > 0,
		"spent": x.spent, "clicks": x.clicks, "undo": len(s.turns) > 1, "done": p.Done(), "div": s.prices.Div, "goals": len(s.kit.Goals), "wait": s.wait, "best": x.best, "of": x.of, "fresh": s.fresh}
	lines := make([]simLine, len(p.Mods))
	for i := range p.Mods {
		lines[i] = s.line(&p.Mods[i], lang)
	}
	wants := []craftGoal{}
	for _, g := range s.kit.Goals {
		w := craftGoal{ID: g.Mod.ID, Text: modText(g.Mod, lang), Suffix: g.Mod.Suffix, Any: g.Any > 0}
		w.Tier, w.Of = s.tier(g.Mod)
		if i := slices.IndexFunc(p.Mods, func(o craft.Piece) bool { return g.Reached(o.Mod) }); i >= 0 {
			w.Have = &i
		}
		wants = append(wants, w)
	}
	out["wants"] = wants
	if s.guide != nil {
		if first, _, ok := s.guide.At(s.begin, s.own); ok && !s.white && !s.now().plain {
			out["mean"] = first
		} else if first, _, ok := s.guide.At(s.kit.White(), false); ok && s.white {
			out["mean"] = first
		}
		if left, _, ok := s.guide.At(p, x.first); ok {
			out["left"] = left
			if ranks := s.guide.Ranks(p, x.first); len(ranks) > 0 {
				out["ranks"] = simRanks(ranks, b, lang)
			}
		}
	}
	part := func(id string) simTool {
		t := simTool{Name: partName(id, lang), Price: s.prices.of(id)}
		if n := gameNames().id[id]; n != nil {
			t.Pic = n.Pic
		}
		return t
	}
	if len(p.Well) > 0 {
		well := []simLine{}
		for _, m := range p.Well {
			well = append(well, s.line(&craft.Piece{Have: craft.Have{Mod: m}}, lang))
		}
		out["well"], out["echo"] = well, p.Echo
	}
	tools := []simTool{}
	for _, t := range s.kit.ToolBox() {
		v := part(t.ID)
		if v.Tool = t; t.Do == "forge" || t.Do == "blood" { // which ones is asked after it is chosen
			t.Marks = s.marks(t.Do)
		}
		v.Why = p.Why(t)
		tools = append(tools, v)
	}
	out["tools"] = tools
	if t := s.tool; t.Do != "" && t.Do != "new" {
		why := p.Why(t)
		v := part(t.ID)
		v.Tool, v.Price, v.Why = t, s.price(&t), why
		out["tool"] = v
		omens := []simTool{}
		for _, id := range s.kit.OmensFor(t.Do) {
			o := part(id)
			o.ID, o.Does, o.On = id, craft.OmenDoes(id), slices.Contains(t.Omens, id)
			omens = append(omens, o)
		}
		out["omens"] = omens
		for _, i := range t.Marks {
			if i >= 0 && i < len(lines) {
				lines[i].Mark = true
			}
		}
		if why == "" && t.Do != "divine" {
			o := p.Odds(t)
			for i := range lines {
				if i < len(o.Gone) {
					lines[i].Gone = o.Gone[i]
				}
				if i < len(o.Fixed) {
					lines[i].Fix = o.Fixed[i]
				}
			}
			out["odds"] = map[string]any{"times": o.Times, "shown": o.Shown, "hit": o.Hit, "lose": o.Lose, "come": s.come(o, lang)}
		}
	}
	out["lines"] = lines
	if x.tool != nil {
		out["last"] = s.lastView(x, lang)
	}
	log := []map[string]any{}
	for i := len(s.turns) - 1; i > 0 && len(log) < 30; i-- {
		log = append(log, s.lastView(&s.turns[i], lang))
	}
	out["log"] = log
	return out
}

func (s *simState) come(o *craft.Odds, lang string) []*simCome {
	out, at := []*simCome{}, map[string]*simCome{}
	for _, c := range o.Come {
		k := c.Type
		if c.Suffix {
			k += "|s"
		}
		x := at[k]
		if x == nil {
			x = &simCome{Suffix: c.Suffix, Dark: c.Desecrated, Find: strings.Join(c.En, " ") + " " + strings.Join(c.De, " ")}
			at[k], out = x, append(out, x)
		}
		tier, _ := s.tier(c.Mod)
		goal := s.kit.Goal(c.Mod) >= 0
		if x.P += c.P; goal {
			x.Goal += c.P
		}
		x.Tiers = append(x.Tiers, simTier{tier, modText(c.Mod, lang), c.P, c.Level, goal})
	}
	for _, x := range out {
		slices.SortStableFunc(x.Tiers, func(a, b simTier) int { return cmp.Compare(a.Tier, b.Tier) })
		x.Text = x.Tiers[0].Text
		x.P = min(x.P, 1)
	}
	slices.SortStableFunc(out, func(a, b *simCome) int {
		if (a.Goal > 0) != (b.Goal > 0) {
			return map[bool]int{true: -1, false: 1}[a.Goal > 0]
		}
		return cmp.Compare(b.P, a.P)
	})
	return out
}

func (s *simState) lastView(x *simTurn, lang string) map[string]any {
	lines := func(l []craft.Piece) []simLine {
		out := []simLine{}
		for i := range l {
			out = append(out, s.line(&l[i], lang))
		}
		return out
	}
	step := &craft.Step{Do: x.tool.Do, Price: s.price(x.tool)}
	if x.tool.Do != "new" {
		step.Uses = x.tool.Uses()
	}
	out := map[string]any{"step": craftStepOf(step, s.kit.Item.Base, lang), "times": x.times, "gone": lines(x.change.Gone), "come": lines(x.change.Come), "fixed": lines(x.change.Fixed)}
	if m := x.mine; m != nil && x.times == 1 {
		out["mine"], out["best"], out["good"] = simRankOf(m.Mine, s.kit.Item.Base, lang), simRankOf(m.Best, s.kit.Item.Base, lang), simGood(m)
		if m.Known {
			out["luck"] = m.Luck
		}
	}
	return out
}

// marks are the modifiers a Forgemark would be used on: chosen ones, else everything that is unwanted.
func (s *simState) marks(do string) (out []int) {
	if s.tool.Do == do && len(s.tool.Marks) > 0 {
		return s.tool.Marks
	}
	for i, m := range s.now().p.Mods {
		if s.kit.Goal(m.Mod) >= 0 || m.Made || m.Dark || m.Desecrated {
			continue
		}
		if do == "blood" { // one suffix
			if m.Suffix {
				return []int{i}
			}
			continue
		}
		out = append(out, i)
	}
	return out
}

func (a *app) handleSim(w http.ResponseWriter, r *http.Request) any {
	s := a.craftSim()
	if s == nil {
		return map[string]any{"none": true}
	}
	defer s.mu.Unlock()
	return s.view(a.itemLang())
}

// handleSimSet is a click in it.
func (a *app) handleSimSet(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Do   string      `json:"do"`
		Tool *craft.Tool `json:"tool"`
		I    int         `json:"i"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	s := a.craftSim()
	if s == nil {
		return map[string]any{"none": true}
	}
	defer s.mu.Unlock()
	dice, x := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), s.now()
	switch in.Do {
	case "tool": // chosen, with its omens
		if in.Tool == nil || !slices.ContainsFunc(s.kit.ToolBox(), func(t craft.Tool) bool { return t.Do == in.Tool.Do && t.ID == in.Tool.ID }) {
			return map[string]string{"error": "input.invalid"}
		}
		s.pick(*in.Tool)
	case "use", "until":
		if x.p.Why(s.tool) != "" {
			break // the item is another one by now: the page is shown how it is
		}
		s.use(dice, s.tool)
		for n := 1; in.Do == "until" && n < simClicks; n++ { // until something wanted comes or goes, or it cannot be used again
			now := s.now()
			hit := func(l []craft.Piece) bool {
				return slices.ContainsFunc(l, func(m craft.Piece) bool { return s.kit.Goal(m.Mod) >= 0 })
			}
			if hit(now.change.Come) || hit(now.change.Gone) || now.p.Why(s.tool) != "" {
				break
			}
			spent, clicks, times := now.spent, now.clicks, now.times
			s.turns = s.turns[:len(s.turns)-1]
			next := simTurn{spent: spent + s.price(&s.tool), clicks: clicks + 1, tool: now.tool, times: times + 1, best: x.best, of: x.of, plain: x.plain}
			next.p, next.change = now.p.Use(dice, s.tool)
			s.turns = append(s.turns, next)
		}
	case "take": // one of those at the Well of Souls
		if in.I < 0 || in.I >= len(x.p.Well) {
			break
		}
		var c craft.Change
		x.p, c = x.p.Take(dice, in.I)
		x.change.Come = append(x.change.Come, c.Come...)
		x.luck(s)
	case "others":
		if x.p.Echo {
			x.p = x.p.Others(dice)
		}
	case "new":
		s.use(dice, craft.Tool{Do: "new"})
	case "undo":
		if len(s.turns) > 1 {
			s.turns = s.turns[:len(s.turns)-1]
		}
	case "again", "white":
		s.again(in.Do == "white")
	case "crew": // the click Crew would do now
		if s.guide == nil {
			break
		}
		if _, next, ok := s.guide.At(x.p, x.first); ok && next != nil {
			if next.Do != "new" {
				s.pick(*next)
				break
			}
			s.use(dice, *next)
		}
	}
	a.simAim(s)
	return s.view(a.itemLang())
}

// pick chooses a currency; of the omens for a side only one can be active, and no lord's beside another's.
func (s *simState) pick(t craft.Tool) {
	may, have := s.kit.OmensFor(t.Do), map[string]bool{}
	var omens []string
	for i := len(t.Omens) - 1; i >= 0; i-- { // the one chosen last counts
		id := t.Omens[i]
		kind := craft.OmenDoes(id)
		if kind == "suffix" {
			kind = "prefix"
		}
		if slices.Contains(may, id) && !have[kind] {
			have[kind] = true
			omens = append(omens, id)
		}
	}
	slices.Reverse(omens)
	t.Omens = omens
	s.tool = t
	if (t.Do == "forge" || t.Do == "blood") && len(t.Marks) == 0 {
		s.tool.Marks = nil
		s.tool.Marks = s.marks(t.Do)
	}
}

// handleSimRun plays Crew's way to its end from here on, a thousand times.
func (a *app) handleSimRun(w http.ResponseWriter, r *http.Request) any {
	s := a.craftSim()
	if s == nil {
		return map[string]any{"none": true}
	}
	g, x := s.guide, *s.now()
	var said float64
	if g != nil {
		said, _, _ = g.At(x.p, x.first)
	}
	s.mu.Unlock()
	if g == nil || !(said > 0) {
		return map[string]any{"none": true}
	}
	t := g.Run(x.p, x.first, simTries, simTime, rand.Uint64())
	if len(t.Costs) == 0 {
		return map[string]any{"none": true}
	}
	costs, n := []float64{}, len(t.Costs)-1
	for i := range 51 {
		costs = append(costs, math.Round(t.Costs[n*i/50]*100)/100)
	}
	return map[string]any{"n": len(t.Costs), "clicks": t.Clicks, "mean": t.Mean(), "said": said, "costs": costs, "half": t.Costs[n/2], "bad": t.Costs[n*9/10]}
}

// ── Buying one that has something already ──

// handleBought is from which price on an item that has one of the goals already is the better beginning (nixny, 31.12.: "eine Base kaufen
// ist vielleicht manchmal der bessere Weg"): what is left to pay with it, against the item at hand or new, plain
// ones, whichever is cheaper. With something fractured on it new ones count here as well: whoever buys is free to.
func (a *app) handleBought(w http.ResponseWriter, r *http.Request) any {
	type row struct {
		Goal  craftGoal `json:"goal"`
		Magic *rung     `json:"magic,omitempty"` // a magic one with nothing else on it
		Fixed *rung     `json:"fixed,omitempty"` // a rare one that has it fractured
	}
	st, out, wait := &a.tools.craft, []row{}, false
	ask := func(it *craft.Item, goals []craft.Goal, plan core.CraftPlan) *rung {
		c := a.gearAsked(gearAsk{item: it, goals: goals, new: craftFreshPrice(plan), way: plan.Way, less: true})
		wait = wait || c == nil
		return c
	}
	st.mu.Lock()
	f := st.item
	st.mu.Unlock()
	if f == nil {
		return map[string]any{"rows": out}
	}
	plan := a.planNow(f.Base)
	goals := craftGoals(plan, f.Base)
	a.gearFresh()
	for _, g := range goals {
		if craftReached(f, g) || g.Mod.Crafted || g.Mod.Desecrated {
			continue
		}
		x := row{Goal: gearGoalOf(g, f.Base, f, a.itemLang())}
		for _, fixed := range []bool{false, true} {
			c := ask(simBought(f.Base, max(f.Level, g.Mod.Level), g, fixed), goals, plan)
			if fixed {
				x.Fixed = c
			} else {
				x.Magic = c
			}
		}
		out = append(out, x)
	}
	res := map[string]any{"rows": out}
	if len(out) > 0 {
		res["white"] = ask(&craft.Item{Base: f.Base, Level: f.Level}, goals, plan)
	}
	res["wait"] = wait
	return res
}

func simBought(b *craft.Base, level int, g craft.Goal, fixed bool) *craft.Item {
	it := &craft.Item{Base: b, Level: level, Rarity: craft.Magic, Mods: []craft.Have{{Mod: g.Mod}}}
	if fixed {
		it.Rarity, it.Mods[0].Fractured = craft.Rare, true
	}
	return it
}
