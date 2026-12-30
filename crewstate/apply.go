package crewstate

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"poecrew/gameplay"
	"poecrew/triggers"
)

// Event is one line the app recognised in the player's game log (app/core/gamelog.go).
type Event struct {
	Kind      string         // area_gen, area_name, played, deaths, login, level, death, act, map, crash, session_start, session_end
	Character string         // level, death
	Class     string         // level
	Level     int            // level
	AreaID    string         // area_gen, act, map; death: where it happened, if the event knows (else the last area)
	Seed      string         // area_gen: with the area the instance, the same for everybody in it
	AreaLevel int            // map
	CharLevel int            // map: the character's level, if the event knows it (else that of the one last seen)
	Area      string         // area_name, map; death: where it happened, if the event knows (else the last area)
	Value     int64          // played: seconds; deaths: the game's number; map: the run's seconds
	Part      string         // act (found by the app, package gameplay)
	N         int            // act
	Deaths    int            // map: the player's own deaths, when the event knows them (version 1's runs)
	Lost      bool           // map: died and left right after, likewise
	Died      map[string]int // map: deaths by character, as the log has them: also of those who played along
	LostBy    []string       // map: the characters who died right before the end
	Boss      string         // map: the boss who spoke in it, by name
	BossDied  []string       // map: the characters who died when it spoke last: for them it is not beaten
	Continued bool           // map: back into the map of the run before (goOn)
	Reason    string         // crash
	// counters: what grew since the app's last report (Add), and highest values (Max), by version 1's names.
	Add map[string]int64
	Max map[string]int64
}

// Apply takes one event of player m at time at (unix seconds) and returns its entry for the crew's history, or nil
// when it is none (an area, /played, a line about a character the player does not have, an act not further than
// before, a map run that does not count, anything while the player is in no crew).
//
// roll: decide the cards now (the event just happened), with their files. Otherwise cards are the ones decided back
// then (a replay), and only what they changed is taken over. Either way the numbers change the same.
func (g *Game) Apply(m *Member, e Event, at int64, roll bool, cards []triggers.Card) *FeedItem {
	it := g.apply(m, e, at, roll, cards)
	m.P.Seen = max(m.P.Seen, at)
	switch e.Kind {
	case "level", "death", "map", "crash", "played", "deaths", "counters":
		g.settle(m, at)
		got := m.Award(at)
		if roll && it != nil && len(got) > 0 { // live only: one card for the rarest new title
			it.Cards = append(it.Cards, titleCard(m, got))
		}
		if it == nil && len(got) > 0 && g.Crew != nil { // reached with a counter: news without a card
			it = &FeedItem{At: at, Account: m.ID, Character: m.P.LastChar, Kind: "title", Level: m.LastLevel()}
		}
		for _, id := range got {
			if it != nil {
				it.News = append(it.News, News{Kind: "title", ID: id})
			}
		}
	}
	if g.Solo && roll && it != nil {
		for i := range it.Cards {
			it.Cards[i].Solo = true
		}
	}
	return it
}

// lines is the choice of lines that counts.
func (g *Game) lines() *triggers.LineSet {
	if g.Solo {
		return g.Lines.Alone()
	}
	return g.Lines
}

func (g *Game) apply(m *Member, e Event, at int64, roll bool, cards []triggers.Card) *FeedItem {
	p := m.P
	switch e.Kind {
	case "area_gen":
		_, p.ActNow = m.Place() // where they come from, for when the new area says nothing
		area := clip(e.AreaID, 60)
		g.enter(m, area, clip(e.Seed, 24), at) // ends the stay before, where the player still is until the next line
		p.LastAreaID = area
		return nil
	case "session_start", "session_end", "login":
		if e.Kind != "login" {
			g.leave(m, at)
		}
		// Back at the choice of characters: whoever plays next, no line has named them yet.
		p.CharSure, p.DeathsTold, p.DeathsToldAt, p.PlayedTold = false, 0, 0, 0
		return nil
	case "area_name":
		if gameplay.Place(e.Area) { // an app until test.11 passes on what is none
			p.LastArea = clip(e.Area, 60)
		}
		return nil
	case "played":
		if e.Value > 0 && e.Value < 100*365*86400 {
			p.PlayedTold = e.Value
			m.told()
		}
	case "deaths":
		if e.Value > 0 && e.Value <= maxDeathsTold {
			p.DeathsTold, p.DeathsToldAt = int(e.Value), at
			m.told()
		}
	case "counters":
		p.count(e.Add, e.Max)
		return nil
	case "level", "death":
		return g.own(m, e, at, roll, cards)
	case "act", "map", "crash":
		if g.Crew == nil {
			return nil
		}
		return g.found(m, e, at, roll, cards)
	}
	return nil
}

// ahead tells which of two players in the same place of the campaign (gameplay: rank) leads, as in version 1: who
// got there first (not known counts as late), then the higher level.
func (g *Game) ahead(a, b *Member, rank int) bool {
	at := func(m *Member) int64 {
		for _, r := range g.Crew.History.Acts {
			if r.Acc == m.ID && r.Rank == rank {
				return r.At
			}
		}
		return math.MaxInt64
	}
	if x, y := at(a), at(b); x != y {
		return x < y
	}
	return MainLevel(a.Chars) > MainLevel(b.Chars)
}

// own: a level-up or death of one of the player's characters.
func (g *Game) own(m *Member, e Event, at int64, roll bool, cards []triggers.Card) *FeedItem {
	if e.Kind == "level" && (e.Level < 1 || e.Level > 100) {
		return nil // the game has no such level: whoever sends it made it up
	}
	p := m.P
	areaID := p.LastAreaID
	if e.AreaID != "" {
		areaID = clip(e.AreaID, 60)
	}
	name := clip(e.Character, 32)
	ch := m.Char(name)
	if ch == nil {
		m.suggest(name, e, at, areaID)
		return nil
	}
	p.LastChar, p.CharSure = ch.Name, true
	m.told() // what the game told before this line counts before it
	oldClass := ch.Class
	ch.note(e, at, areaID)
	if e.Kind == "death" {
		area := p.LastArea
		if gameplay.Place(e.Area) {
			area = clip(e.Area, 60)
		}
		if g.Crew != nil {
			g.Crew.History.death(DeathRec{At: at, Acc: m.ID, Part: PartOf(areaID, p.ActBest), Act: GamePart(areaID), Area: area})
		}
		p.diedIn(area)
	}
	if g.Crew == nil {
		return nil
	}
	var news []News
	ascended := e.Kind == "level" && triggers.Ascended(oldClass, ch.Class) && !slices.Contains(p.Ascended, ch.Class) &&
		len(p.Ascended) < maxNames
	if ascended {
		p.Ascended = append(p.Ascended, ch.Class)
		news = append(news, News{Kind: "ascend", ID: ch.Class})
	}
	if e.Kind == "death" {
		d := g.death(m, at)
		if d.CrewDeaths%triggers.CrewEvery == 0 {
			news = append(news, News{Kind: "crew", N: d.CrewDeaths})
		}
		if roll {
			d.Rand, d.Lines, d.Solo = g.Rand, g.lines(), g.Solo
			cards = triggers.ForDeath(d)
		}
		if len(cards) > 0 {
			p.StreakList = cards[0].Playlist
			if l := cards[0].Line; l != nil && l.Pot == "roast" {
				g.Crew.roasted(l.Idx, triggers.RoastPool(g.lines()))
			}
		}
	} else if roll {
		cards = nil
		if c, ok := triggers.ForLevelWith(m.Name, ch.Level, g.Rand, g.lines()); ok {
			cards = []triggers.Card{c}
		}
		if ascended {
			cards = append(cards, triggers.ForAscend(ch.Class))
		}
	}
	g.pick(m, cards, ch.Level, roll)
	if e.Kind == "death" { // every death in a crew is a roll for the fun sound (version 1: fun_rolls), a card with it a hit
		p.count(map[string]int64{"fun_rolls": 1, "fun_hits": int64(funHit(cards))}, nil)
	}
	area := p.LastArea
	if gameplay.Place(e.Area) {
		area = clip(e.Area, 60)
	}
	level := ch.Level
	if ch.Hidden && e.Kind == "death" { // a level-up says it anyway
		level = 0
	}
	return &FeedItem{At: at, Account: m.ID, Character: ch.Name, Kind: e.Kind, Level: level, Class: ch.Class,
		Area: area, Cards: cards, News: news}
}

// LastLevel is the level of the character the player was last seen with, for the picture on the cards (nixny, 30.12.);
// 0 while it is not known, or for a hidden character: what it is at is not for the crew.
func (m *Member) LastLevel() int {
	if ch := m.find(m.P.LastChar); ch != nil && !ch.Hidden {
		return ch.Level
	}
	return 0
}

// diedIn counts a death in an area.
func (p *Player) diedIn(area string) {
	if _, ok := p.AreaDeaths[area]; area != "" && (ok || len(p.AreaDeaths) < maxAreas) {
		if p.AreaDeaths == nil {
			p.AreaDeaths = map[string]int{}
		}
		p.AreaDeaths[area]++
	}
}

// roasted notes a roast of the current round, once: only that round is kept.
func (cr *Crew) roasted(idx int, pool []int) {
	over := func() bool { return len(triggers.RoastsLeftIn(pool, cr.RoastsUsed)) == len(pool) }
	if over() { // the lines were changed since, and what was left of the round went with them
		cr.RoastsUsed = nil
	}
	if slices.Contains(pool, idx) && !slices.Contains(cr.RoastsUsed, idx) {
		cr.RoastsUsed = append(cr.RoastsUsed, idx)
	}
	if over() {
		cr.RoastsUsed = nil
	}
}

// death counts a death into the player's streak and gathers what the dice need (the server rolls as in version 1):
// the player's and the crew's death counts, the streak (deaths at most triggers.StreakWindow seconds apart) with
// its playlist roll, and the roast lines the crew already heard.
func (g *Game) death(m *Member, at int64) triggers.Death {
	p := m.P
	d := triggers.Death{Name: m.Name, Deaths: m.Deaths(), Streak: 1, RoastsUsed: g.Crew.RoastsUsed}
	if p.StreakAt > 0 && at-p.StreakAt <= triggers.StreakWindow && at >= p.StreakAt {
		p.StreakN++
		d.Streak = p.StreakN
		if p.StreakN > 2 {
			list := p.StreakList
			d.StreakList = &list
		}
	} else {
		p.StreakN = 1
	}
	p.StreakBest = max(p.StreakBest, p.StreakN)
	p.StreakAt = at
	for _, o := range g.Members {
		d.CrewDeaths += o.Deaths()
	}
	return d
}

// found: an act, map run or crash the app found in the player's log (package gameplay), decided with what is known
// of the player and the crew (version 1's rules, package triggers).
func (g *Game) found(m *Member, e Event, at int64, roll bool, cards []triggers.Card) *FeedItem {
	p, cr := m.P, g.Crew
	it := &FeedItem{At: at, Account: m.ID, Character: p.LastChar, Kind: e.Kind, Level: m.LastLevel(), Area: clip(e.Area, 60)}
	var out []triggers.Card
	switch e.Kind {
	case "act":
		_, _, rank := gameplay.Part(clip(e.AreaID, 60))
		if rank <= p.ActBest {
			return nil // not further than before
		}
		if rank >= 1000 && m.carried() {
			return nil // a low character in somebody else's map: the campaign is not done (see "map")
		}
		old := max(p.ActBest, p.ActNow) // ActNow: the first act they were seen in was no news
		var passed []*Member
		others, ahead := false, false
		for _, o := range g.Members {
			if o == m || o.Gone {
				continue
			}
			others = true
			best, _ := o.Place()
			if best >= rank {
				ahead = true
			} else if old > 0 && (best > old || best == old && g.ahead(o, m, old)) { // version 1: overtake
				passed = append(passed, o)
			}
		}
		g.beaten(m, old, rank, clip(e.AreaID, 60), at)
		p.ActBest = rank
		cr.History.act(ActRec{At: at, Acc: m.ID, Rank: rank, Play: p.Counters["play_s"]})
		sort.Slice(passed, func(i, j int) bool { return passed[i].Name < passed[j].Name })
		out = []triggers.Card{triggers.ForAct(triggers.Act{Part: clip(e.Part, 12), N: e.N, First: others && !ahead})} // nobody is the first of a crew alone
		if len(passed) > 0 {
			names := make([]string, len(passed))
			for i, o := range passed {
				names[i] = o.Name
			}
			out = append(out, triggers.ForOvertook(strings.Join(names, ", ")))
			who := News{Kind: "overtook"}
			for _, o := range passed {
				out = append(out, triggers.ForOvertaken(o.ID))
				who.Who = append(who.Who, o.ID)
			}
			it.News = append(it.News, who)
		}
		if rank >= 1000 && !slices.Contains(cr.Miles, triggers.MileAll) { // the last of the crew reached the endgame
			all, n := true, 0
			for _, o := range g.Members {
				if o.Gone || o != m && !o.Played() {
					continue
				}
				n++
				if o.P.ActBest < 1000 && !o.Unclaimed {
					all = false
				}
			}
			if all && n > 1 {
				cr.Miles = append(cr.Miles, triggers.MileAll)
				cr.History.mile(MileRec{At: at, Key: triggers.MileAll, Acc: m.ID})
				it.News = append(it.News, News{Kind: "mile", ID: triggers.MileAll})
				out = append(out, triggers.MileAllEnd())
			}
		}
	case "map":
		if len(e.Died) > maxNames || len(e.LostBy) > maxNames || len(e.BossDied) > maxNames {
			return nil // nonsense: a map has room for six
		}
		for name, n := range e.Died { // the log has everybody's deaths, only those of the player's characters are theirs
			if n < 0 || n > 200 {
				return nil
			}
			if name = clip(name, 32); m.Char(name) != nil {
				e.Deaths += n
				e.Lost = e.Lost || slices.ContainsFunc(e.LostBy, func(o string) bool { return strings.EqualFold(clip(o, 32), name) })
			}
		}
		if e.Value <= 0 || e.Value > 6*3600 || e.Deaths < 0 || e.Deaths > 200 {
			return nil // nonsense
		}
		if l := p.LastRun; e.Continued || l != nil && l.Seed != "" && l.Seed == clip(e.Seed, 24) && l.AreaID == clip(e.AreaID, 60) {
			g.goOn(m, e, at)
			return nil // the cards came when the player left the map the first time (version 1)
		}
		if p.ActBest < 1000 && !m.carried() {
			// In the endgame without the app having said so: it reports each place once, and that may have been
			// while the character was too low for it, or before the crew.
			if p.ActBest > 0 {
				cr.History.act(ActRec{At: at, Acc: m.ID, Rank: 1000, Play: p.Counters["play_s"]})
			}
			p.ActBest = 1000
		}
		before := g.Crowns()
		ms := &p.Maps
		area, tier := clip(e.Area, 60), ms.BestTier
		rec := RunRec{At: at, Acc: m.ID, Map: area, Lvl: e.AreaLevel, Secs: int(e.Value), Deaths: e.Deaths, Lost: e.Lost}
		level := e.CharLevel
		if ch := m.find(p.LastChar); level == 0 && ch != nil {
			level = ch.Level
		}
		rec.Char = level
		if level > 0 && e.AreaLevel > level {
			rec.Ahead = e.AreaLevel - level
		}
		if !slices.ContainsFunc(e.BossDied, func(o string) bool { return m.Char(clip(o, 32)) != nil }) {
			rec.Boss = clip(e.Boss, 60)
		}
		last := &LastRun{AreaID: clip(e.AreaID, 60), Seed: clip(e.Seed, 24), Rec: rec, Before: *ms, Best: cr.MapBest[area], BestBy: cr.MapBestBy[area]}
		last.Before.Uniques = slices.Clip(last.Before.Uniques)
		p.LastRun = last
		newUnique := ms.count(rec, gameplay.IsUnique(last.AreaID))
		run := triggers.MapRun{Area: area, AreaLevel: e.AreaLevel, Seconds: int(e.Value), Deaths: e.Deaths, Lost: e.Lost,
			Clean: ms.Clean, Total: ms.Total, BestTier: tier, NewUnique: newUnique, CrewBest: last.Best}
		if last.BestBy != m.ID { // one's own time has no name on the card: "draws level" with whom? (found by the Mac session, 24.12.)
			run.BestBy = g.names([]string{last.BestBy})
		}
		it.News = mapNews(run)
		if rec.Boss != "" {
			it.News = append(it.News, News{Kind: "boss", ID: rec.Boss})
		}
		cr.mapBest(rec)
		cr.History.run(rec)
		after := g.Crowns()
		cr.History.crowns(at, after)
		out = triggers.ForMap(run)
		out = append(out, triggers.ForCrowns(before, after, m.ID, g.names)...)
		var quiet []string
		if g.Solo { // "first of the crew" says nothing new to one player: the streak's and the tier's card come with this run
			quiet = append(quiet, "clean")
			if slices.ContainsFunc(out, func(c triggers.Card) bool { return c.Msg == "tier" }) {
				quiet = append(quiet, "level")
			}
		}
		miles, keys := triggers.ForMiles(e.AreaLevel, ms.Total, ms.Clean, cr.Miles, quiet...)
		cr.Miles = append(cr.Miles, keys...)
		for _, k := range keys {
			cr.History.mile(MileRec{At: at, Key: k, Acc: m.ID})
			it.News = append(it.News, News{Kind: "mile", ID: k})
		}
		out = append(out, miles...)
		if len(out) > 3 {
			out = out[:3]
		}
	case "crash":
		p.Crashes++
		if p.CrashParts == nil {
			p.CrashParts = map[string]int{}
		}
		p.CrashParts[PartOf(p.LastAreaID, p.ActBest)]++
		if r := clip(e.Reason, 12); r != "" {
			if p.CrashReasons == nil {
				p.CrashReasons = map[string]int{}
			}
			if _, ok := p.CrashReasons[r]; ok || len(p.CrashReasons) < 20 {
				p.CrashReasons[r]++
			}
		}
		hour := p.CrashHour[:0]
		for _, t := range p.CrashHour {
			if at-t <= 3600 && t <= at {
				hour = append(hour, t)
			}
		}
		p.CrashHour = append(hour[max(0, len(hour)-maxNames):], at)
		p.CrashHourMax = max(p.CrashHourMax, len(p.CrashHour))
		if p.CrashAt > 0 && at-p.CrashAt <= triggers.CrashSeries && at >= p.CrashAt {
			p.CrashN++
		} else {
			p.CrashN = 1
		}
		p.CrashAt = at
		out = []triggers.Card{triggers.ForCrash(p.CrashN, clip(e.Reason, 12))}
	}
	if roll {
		cards = out
	}
	g.pick(m, cards, 0, roll)
	it.Cards = cards
	return it
}

// mapNews is what is new with a run for the list of messages.
func mapNews(r triggers.MapRun) []News {
	var out []News
	if t := gameplay.Tier(r.AreaLevel); r.BestTier > 0 && t > r.BestTier {
		out = append(out, News{Kind: "tier", N: t})
	}
	if r.NewUnique {
		out = append(out, News{Kind: "unique"})
	}
	if r.Seconds >= triggers.BestMin && r.Deaths == 0 && !r.Lost && r.CrewBest > 0 && r.Seconds < r.CrewBest {
		out = append(out, News{Kind: "best", N: r.Seconds, Was: r.CrewBest})
	}
	if r.Clean > 0 && r.Clean%triggers.CleanEvery == 0 {
		out = append(out, News{Kind: "clean", N: r.Clean})
	}
	if r.Lost {
		out = append(out, News{Kind: "lost"})
	}
	return out
}

// mapBest notes a run that is the crew's best time on its map: only one without dying, and not of an empty map.
func (cr *Crew) mapBest(r RunRec) {
	best := cr.MapBest[r.Map]
	if r.Secs < triggers.BestMin || r.Deaths > 0 || r.Lost || r.Map == "" || best > 0 && r.Secs >= best ||
		best == 0 && len(cr.MapBest) >= maxAreas {
		return
	}
	if cr.MapBest == nil {
		cr.MapBest = map[string]int{}
	}
	if cr.MapBestBy == nil {
		cr.MapBestBy = map[string]string{}
	}
	cr.MapBest[r.Map], cr.MapBestBy[r.Map] = r.Secs, r.Acc
}

// goOn: the player went back into the map they were in last, which is one run (version 1; every fourth of the real
// group's runs has more than one part). Times and deaths add up, and it is lost only if the last part was.
func (g *Game) goOn(m *Member, e Event, at int64) {
	p, cr, l := m.P, g.Crew, m.P.LastRun
	if l == nil || l.AreaID != clip(e.AreaID, 60) || l.Seed != "" && e.Seed != "" && l.Seed != clip(e.Seed, 24) {
		return // begun before the crew
	}
	was, next := l.Rec, *l
	next.Rec.Secs += int(e.Value)
	next.Rec.Deaths += e.Deaths
	next.Rec.Lost = e.Lost
	if next.Rec.Boss == "" && !slices.ContainsFunc(e.BossDied, func(o string) bool { return m.Char(clip(o, 32)) != nil }) {
		next.Rec.Boss = clip(e.Boss, 60)
	}
	p.LastRun = &next
	list := p.Maps.ListName
	p.Maps = l.Before
	p.Maps.count(next.Rec, gameplay.IsUnique(l.AreaID))
	p.Maps.ListName = list
	if was.Secs == cr.MapBest[was.Map] && cr.MapBestBy[was.Map] == m.ID { // the time of the first part alone is no best time
		if l.Best > 0 {
			cr.MapBest[was.Map], cr.MapBestBy[was.Map] = l.Best, l.BestBy
		} else {
			delete(cr.MapBest, was.Map)
			delete(cr.MapBestBy, was.Map)
		}
	}
	runs := cr.History.Runs
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i] == was {
			runs[i] = next.Rec
			for _, r := range runs[i:] { // somebody may have been faster than the crew's best time before
				cr.mapBest(r)
			}
			break
		}
	}
	cr.History.crowns(at, g.Crowns())
}

// pick fills in the crew's own files for the cards (package triggers): released files only, the songs played last and
// the fun sorts in turn; a streak keeps its playlist. In a replay the files were picked back then: only the crew's
// memory of them is brought up to date. level is the character's, for a card with a level song.
func (g *Game) pick(m *Member, cards []triggers.Card, level int, roll bool) {
	if len(cards) == 0 {
		return
	}
	p := m.P
	if p.StreakN < 2 {
		p.StreakListName = ""
	}
	if p.Maps.Clean < 5 { // a new streak (until 24.12. a playlist came up from here, and such streaks are in the history)
		p.Maps.ListName = ""
	}
	if roll {
		triggers.Pick(cards, g.Files, &g.Crew.Pick, p.StreakListName, p.Maps.ListName, level, g.Rand)
	} else {
		triggers.Picked(cards, g.Files, &g.Crew.Pick)
	}
	for i := range cards {
		c := &cards[i]
		switch {
		case c.Kind == "streak" && c.ListName != "":
			if c.ListName != p.StreakListName { // it came up in this streak
				p.StreakLists++
				p.ListsGot = addNew(p.ListsGot, c.ListName)
				if roll { // the crew's playlists of now: a new one later does not take it back
					c.ListAll = g.allLists(p.ListsGot)
				}
				p.AllLists = p.AllLists || c.ListAll
			}
			p.StreakListName = c.ListName
		case c.Kind == "map" && c.ListName != "":
			if c.ListName != p.Maps.ListName {
				p.MapLists++
			}
			p.Maps.ListName = c.ListName
		}
		if c.Fun && c.FunSort != "" {
			p.FunGot = addNew(p.FunGot, c.FunSort)
		}
	}
}

// addNew adds s to a list of different names (at most 300 are kept).
func addNew(l []string, s string) []string {
	if slices.Contains(l, s) || len(l) >= 300 {
		return l
	}
	return append(l, s)
}

// allLists tells whether got has every announcer playlist of the crew (at least two, as in version 1).
func (g *Game) allLists(got []string) bool {
	all := map[string]bool{}
	for _, f := range g.Files {
		if strings.HasPrefix(f.List, "streak:") {
			all[f.List] = true
		}
	}
	for l := range all {
		if !slices.Contains(got, l) {
			return false
		}
	}
	return len(all) >= 2
}

// Crowns returns who holds the crew's map crowns now.
func (g *Game) Crowns() map[string][]string {
	var ps []triggers.MapPlayer
	for _, o := range g.Members {
		if !o.Gone && o.P.Maps.Total > 0 {
			ms := o.P.Maps
			ps = append(ps, triggers.MapPlayer{ID: o.ID, Runs: ms.Total, Clean: ms.CleanRuns, Deaths: ms.Deaths,
				FastRuns: ms.FastRuns, FastSecs: ms.FastSecs})
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].ID < ps[j].ID })
	return triggers.Crowns(ps)
}

// names joins the names of players.
func (g *Game) names(ids []string) string {
	var n []string
	for _, id := range ids {
		if o := g.Member(id); o != nil {
			n = append(n, o.Name)
		}
	}
	return strings.Join(n, ", ")
}

// maxDeathsTold is the most deaths taken from /deaths: far above what anybody reaches.
const maxDeathsTold = 1_000_000

// told gives the character that is played what the game answered to /deaths and /played.
//
// The game does not say whose numbers these are, and a wrong one would spoil another character's. So they wait until a
// line names one of the player's characters and are forgotten when they go back to choose one.
//
// The deaths go up to the game's number: those the app missed are made up for. When and where they happened nobody
// knows, so they are in no list, streak or part of the game, and bring no card. Never down: a name can have been another
// character's before. The play time is simply the game's.
func (m *Member) told() {
	p := m.P
	ch := m.Char(p.LastChar)
	if !p.CharSure || ch == nil {
		return
	}
	if p.DeathsTold > 0 {
		ch.Deaths, ch.DeathsWhole, ch.WholeAt = max(ch.Deaths, p.DeathsTold), true, p.DeathsToldAt
	}
	if p.PlayedTold > 0 {
		ch.Played = p.PlayedTold
	}
	p.DeathsTold, p.DeathsToldAt, p.PlayedTold = 0, 0, 0
}

// note takes over what a level-up or death says about the character.
func (ch *Char) note(e Event, at int64, areaID string) {
	if e.Kind == "death" {
		ch.Deaths++
		ch.Died(GamePart(areaID))
		return
	}
	ch.Level = e.Level
	ch.Reached(e.Level, at)
	if e.Class != "" {
		ch.Class = clip(e.Class, 32)
	}
}

// Reached remembers when level was first reached, and tells whether nothing said so before.
func (ch *Char) Reached(level int, at int64) bool {
	for len(ch.LevelAt) < level {
		ch.LevelAt = append(ch.LevelAt, 0)
	}
	was := ch.LevelAt[level-1]
	if was == 0 || at < was {
		ch.LevelAt[level-1] = at
	}
	return was == 0
}

// Died counts a death in a part of the game.
func (ch *Char) Died(part string) {
	if ch.DeathsBy == nil {
		ch.DeathsBy = map[string]int{}
	}
	if _, known := ch.DeathsBy[part]; !known && len(ch.DeathsBy) >= 30 {
		part = "other"
	}
	ch.DeathsBy[part]++
}

var actArea = regexp.MustCompile(`^(C_)?G(\d{1,2})_`)

// GamePart sorts the game's area id into a part of the game: "a1", "a2", … for the acts, "c1", … for the acts
// on cruel difficulty, "maps" for the endgame and "other" for the rest (hideouts, interludes, unknown ids).
func GamePart(areaID string) string {
	if m := actArea.FindStringSubmatch(areaID); m != nil {
		n, _ := strconv.Atoi(m[2])
		if m[1] != "" {
			return "c" + strconv.Itoa(n)
		}
		return "a" + strconv.Itoa(n)
	}
	if strings.HasPrefix(areaID, "Map") {
		return "maps"
	}
	return "other"
}

func funHit(cards []triggers.Card) int {
	for _, c := range cards {
		if c.Fun {
			return 1
		}
	}
	return 0
}
