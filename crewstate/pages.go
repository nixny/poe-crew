package crewstate

import (
	"cmp"
	"maps"
	"slices"
	"sort"
	"strconv"
	"time"

	"poecrew/triggers"
)

// The numbers of the design's pages Kampagne, Endgame and Könige (design/KONZEPT-SEITEN.md), from the history.
// Every value belongs to one part of the game: "campaign" or "endgame", by the area it happened in.

// StatsQuery narrows the stats: Since (unix seconds, 0 = all) for the values with a time; TZ is the viewer's
// offset to UTC in minutes (for days, hours and "today"); Now is the current time.
type StatsQuery struct {
	Since int64
	TZ    int
	Now   int64
}

// Parts counts something per part of the game.
type Parts struct {
	Campaign int `json:"campaign"`
	Endgame  int `json:"endgame"`
}

// Camp is a player's campaign: play time (without AFK) until the endgame or until now, and per place reached the
// time it took (key: the rank of package gameplay, "1" … for acts).
type Camp struct {
	Secs int64            `json:"secs"`
	Done bool             `json:"done"`
	Acts map[string]int64 `json:"acts"`
	// Level: the highest of the player's characters when the campaign was done (0: not done or not known).
	Level int `json:"level,omitempty"`
	// Deaths: the campaign deaths the app was there for, for a rate over Secs (of all time, whatever the page asks for).
	Deaths int `json:"deaths"`
}

// Streak is a death streak: deaths at most triggers.StreakWindow apart.
type Streak struct {
	Account string `json:"account,omitempty"`
	N       int    `json:"n"`
	Area    string `json:"area"`
	At      int64  `json:"ts"`
	Part    string `json:"part,omitempty"`
}

// StreakTotal is how many death streaks (from 3 deaths) there were, and their deaths.
type StreakTotal struct {
	N      int `json:"n"`
	Deaths int `json:"deaths"`
}

// LastDeath is a player's newest death.
type LastDeath struct {
	Area string `json:"area"`
	At   int64  `json:"ts"`
	Part string `json:"part"`
}

// PagePlayer is what the pages show per player.
type PagePlayer struct {
	Camp        Camp              `json:"camp"`
	PlaySecs    int64             `json:"play_secs"`
	AfkSecs     int64             `json:"afk_secs"`
	AfkMaxSecs  int64             `json:"afk_max_secs"`
	EndgameSecs int64             `json:"endgame_secs"` // in maps and between them
	Input       map[string]int64  `json:"input"`        // kbm, pad: seconds
	DeathsPart  Parts             `json:"deaths_part"`
	DeathsBy    map[string]int    `json:"deaths_by"` // per act (GamePart), of all characters
	StreakBest  map[string]Streak `json:"death_streak_best"`
	LastDeath   *LastDeath        `json:"last_death"`
	Crashes     Parts             `json:"crashes"`
	Fun         map[string]int64  `json:"fun"` // hits, rolls
	MapBosses   int64             `json:"map_bosses"`
	MapBestMine map[string]int    `json:"map_best_mine"`
	// MapsPerHour: all runs by the whole time in the endgame, in maps and between them, as in version 1 (0: under ten
	// minutes of it).
	MapsPerHour  float64            `json:"maps_per_hour"`
	MapsDistinct int                `json:"maps_distinct"` // different maps
	MapsByLevel  map[string]int     `json:"maps_by_level"`
	MapLevels    *MapLevels         `json:"map_levels"` // null: not known
	Today        DayPlayer          `json:"today"`
	WorstArea    *AreaCount         `json:"worst_area"` // null: never died
	ActBosses    map[string]ActBoss `json:"act_bosses"` // per act
	// All of these over all the time, whatever the time asked for.
	EndTime  EndTime          `json:"end_time"`
	Counters map[string]int64 `json:"counters"` // oddCounters, each of them
	Crash    CrashInfo        `json:"crash"`
	Hours    Hours            `json:"hours"`
}

// oddCounters are the counters of the page "Kurioses".
var oddCounters = []string{"craftfail", "invfull", "locked", "respawnerr", "omens", "achievements", "identified", "trades",
	"alttab", "loading_n", "loading_ms"}

// EndTime is where a player's time in the endgame went, in seconds; together it is all of it (EndgameSecs).
type EndTime struct {
	Maps    int64 `json:"maps"`
	Hideout int64 `json:"hideout"`
	Town    int64 `json:"town"`
	Camp    int64 `json:"camp"`
	Other   int64 `json:"other"`
}

// CrashInfo is what else is known about a player's crashes: how many per reason (package gameplay: CrashReason), the
// most within an hour, and how often the connection was lost.
type CrashInfo struct {
	Reasons     map[string]int `json:"reasons"`
	HourMax     int            `json:"hour_max"`
	Disconnects int64          `json:"disconnects"`
}

// Hours is when a player plays: finished maps and deaths (of the campaign too) per hour of the day.
type Hours struct {
	Maps   [24]int `json:"maps"`
	Deaths [24]int `json:"deaths"`
}

// AreaCount is deaths in one area.
type AreaCount struct {
	Area string `json:"area"`
	N    int    `json:"n"`
	By   []By   `json:"by,omitempty"` // whose most (the crew's list)
}

// DayCount is the map runs of one day.
type DayCount struct {
	Day     string `json:"day"`
	N       int    `json:"n"`
	AvgSecs int    `json:"avg_secs"`
}

// MapInfo is one map on the endgame page.
type MapInfo struct {
	Map      string `json:"map"`
	Runs     int    `json:"runs"`
	Deaths   int    `json:"deaths"`
	AvgSecs  int    `json:"avg_secs"`
	BestSecs int    `json:"best_secs,omitempty"`
	BestBy   string `json:"best_by,omitempty"`
	By       []By   `json:"by,omitempty"` // whose deaths most
}

// Milestone is a crew milestone with who and when.
type Milestone struct {
	Key     string `json:"key"`
	Account string `json:"account"`
	At      int64  `json:"ts"`
}

// Pages is the crew-wide part.
type Pages struct {
	AreaDeaths   map[string][]AreaCount `json:"area_deaths"`
	DeathStreaks []Streak               `json:"death_streaks"`       // the 20 longest of each part
	StreakTotals map[string]StreakTotal `json:"death_streak_totals"` // all of them, per part
	MapsByLevel  map[string]int         `json:"maps_by_level"`
	MapsByDay    []DayCount             `json:"maps_by_day"`
	MapCatalog   []MapInfo              `json:"map_catalog"`
	DeathsByHour [24]int                `json:"deaths_by_hour"`
	Milestones   []Milestone            `json:"milestones"` // all there are, whatever the time asked for
	MilesOpen    []triggers.Mile        `json:"milestones_open"`
	MapsPerHour  float64                `json:"maps_per_hour"` // everybody's maps by everybody's time (PagePlayer)
	Together     []Pair                 `json:"together"`
	CrownSince   map[string]int64       `json:"crown_since"`
	Today        map[string]int         `json:"today"`
}

// StatsFor is Stats with the pages' numbers.
func (g *Game) StatsFor(q StatsQuery) Stats {
	out := g.Stats()
	if q.Now == 0 {
		q.Now = time.Now().Unix()
	}
	var h History
	if g.Crew != nil {
		h = g.Crew.History
	}
	in := map[string]bool{}
	for _, m := range g.current() {
		in[m.ID] = true
	}
	zone := time.FixedZone("", q.TZ*60)
	day := func(t int64) string { return time.Unix(t, 0).In(zone).Format("2006-01-02") }
	hour := func(t int64) int { return time.Unix(t, 0).In(zone).Hour() }
	today := dayStart(q.Now, zone)

	pg := Pages{AreaDeaths: map[string][]AreaCount{"campaign": {}, "endgame": {}}, DeathStreaks: []Streak{},
		StreakTotals: map[string]StreakTotal{"campaign": {}, "endgame": {}},
		MapsByLevel:  map[string]int{}, MapsByDay: []DayCount{}, MapCatalog: []MapInfo{}, Milestones: []Milestone{}, Together: pairs(g.current()),
		CrownSince: map[string]int64{}, Today: map[string]int{"maps": 0, "deaths_campaign": 0}}
	pp := map[string]*PagePlayer{}
	for _, m := range g.current() {
		p := m.P
		c := p.Counters
		x := &PagePlayer{Camp: campOf(h.Acts, m.ID, c["play_s"]), PlaySecs: c["play_s"], AfkSecs: c["afk_s"],
			AfkMaxSecs: c["afk_max_s"], Input: map[string]int64{"kbm": c["input_kbm_s"], "pad": c["input_pad_s"]},
			EndgameSecs: c["endgame_other_s"], // all the time between maps; hideout, town and camp are parts of it
			StreakBest:  map[string]Streak{}, Crashes: Parts{p.CrashParts["campaign"], p.CrashParts["endgame"]},
			Fun: map[string]int64{"hits": c["fun_hits"], "rolls": c["fun_rolls"]}, MapBosses: c["map_bosses"] + int64(p.Maps.Bosses),
			MapBestMine: map[string]int{}, DeathsBy: map[string]int{}, MapsByLevel: map[string]int{},
			WorstArea: p.worstArea(), ActBosses: p.actBosses(),
			EndTime:  EndTime{Hideout: c["endgame_hideout_s"], Town: c["endgame_town_s"], Camp: c["endgame_camp_s"]},
			Counters: map[string]int64{}, Crash: CrashInfo{Reasons: map[string]int{}, HourMax: p.CrashHourMax, Disconnects: c["disconnects"]}}
		for _, k := range oddCounters {
			x.Counters[k] = c[k]
		}
		maps.Copy(x.Crash.Reasons, p.CrashReasons)
		if ch := ShownChar(m.Chars); ch != nil {
			x.Today.From, x.Today.To = ch.levelAt(today), ch.Level
		}
		pp[m.ID] = x
	}

	// Deaths: per part, per area, streaks, the clock, the newest.
	area := map[string]map[string]map[string]int{"campaign": {}, "endgame": {}} // part, area, player
	type run struct {
		s     Streak
		last  int64
		areas map[string]int
	}
	cur := map[string]*run{}
	var streaks []Streak
	closeRun := func(acc string) {
		r := cur[acc]
		if r == nil || r.s.N < 1 {
			return
		}
		best, top := "", 0
		for a, n := range r.areas {
			if n > top || n == top && a < best {
				best, top = a, n
			}
		}
		r.s.Area = best
		if x := pp[acc]; x != nil && r.s.N > x.StreakBest[r.s.Part].N {
			x.StreakBest[r.s.Part] = Streak{N: r.s.N, Area: best, At: r.s.At}
		}
		if r.s.N >= 3 {
			streaks = append(streaks, r.s)
			tot := pg.StreakTotals[r.s.Part]
			pg.StreakTotals[r.s.Part] = StreakTotal{tot.N + 1, tot.Deaths + r.s.N}
		}
		delete(cur, acc)
	}
	for _, d := range h.Deaths {
		x := pp[d.Acc]
		if x == nil {
			continue
		}
		x.LastDeath = &LastDeath{Area: d.Area, At: d.At, Part: d.Part}
		x.Hours.Deaths[hour(d.At)]++
		if d.At >= today {
			x.Today.Deaths++
		}
		if d.Part != "endgame" && !d.Old {
			x.Camp.Deaths++
		}
		if d.At < q.Since {
			continue
		}
		if d.Part == "endgame" {
			x.DeathsPart.Endgame++
			pg.DeathsByHour[hour(d.At)]++
		} else {
			x.DeathsPart.Campaign++
			if d.At >= today {
				pg.Today["deaths_campaign"]++
			}
		}
		if d.Act == "" { // noted before the history knew the act
			d.Act = "other"
		}
		x.DeathsBy[d.Act]++
		if d.Area != "" {
			inc(area[d.Part], d.Area, d.Acc, 1)
		}
		r := cur[d.Acc]
		if r != nil && d.At-r.last > triggers.StreakWindow {
			closeRun(d.Acc)
			r = nil
		}
		if r == nil {
			r = &run{s: Streak{Account: d.Acc, At: d.At, Part: d.Part}, areas: map[string]int{}}
			cur[d.Acc] = r
		}
		r.s.N++
		r.last = d.At
		r.areas[d.Area]++
	}
	for acc := range cur {
		closeRun(acc)
	}
	for part, by := range area {
		l := []AreaCount{}
		for a, who := range by {
			n := 0
			for _, k := range who {
				n += k
			}
			l = append(l, AreaCount{Area: a, N: n, By: topBy(who)})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].N > l[j].N || l[i].N == l[j].N && l[i].Area < l[j].Area })
		pg.AreaDeaths[part] = l[:min(len(l), 10)]
	}
	slices.SortFunc(streaks, func(a, b Streak) int { // the same for everybody, also when two began in the same second
		return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(a.At, b.At), cmp.Compare(a.Account, b.Account))
	})
	left := map[string]int{"campaign": 20, "endgame": 20}
	for _, s := range streaks {
		if left[s.Part]--; left[s.Part] >= 0 {
			pg.DeathStreaks = append(pg.DeathStreaks, s)
		}
	}

	// Map runs: per level, per day (the last 7), per map, the player's best times, today.
	type mapAcc struct {
		MapInfo
		secs int
		by   map[string]int
	}
	maps := map[string]*mapAcc{}
	days := map[string]*DayCount{}
	daySecs := map[string]int{}
	weekFrom := q.Now - 7*86400
	span := map[string]*MapStats{} // with Since: each player's runs from then on, counted like all of them
	uniques := map[string][]string{}
	runs, mapSecs, deepest := map[string][]RunRec{}, map[string]int64{}, 0
	distinct := map[string]map[string]int{}
	for _, m := range g.current() {
		span[m.ID], uniques[m.ID] = &MapStats{}, m.P.Maps.Uniques
	}
	for _, r := range h.Runs {
		if !in[r.Acc] {
			continue
		}
		x := pp[r.Acc]
		runs[r.Acc], deepest = append(runs[r.Acc], r), max(deepest, r.Lvl)
		mapSecs[r.Acc] += int64(r.Secs)
		x.Hours.Maps[hour(r.At)]++
		if r.At >= weekFrom {
			d := day(r.At)
			if days[d] == nil {
				days[d] = &DayCount{Day: d}
			}
			days[d].N++
			daySecs[d] += r.Secs
		}
		if r.At >= today {
			pg.Today["maps"]++
			x.Today.Maps++
		}
		if r.At < q.Since {
			continue
		}
		span[r.Acc].count(r, slices.Contains(uniques[r.Acc], r.Map))
		if r.Lvl > 0 {
			pg.MapsByLevel[strconv.Itoa(r.Lvl)]++
			x.MapsByLevel[strconv.Itoa(r.Lvl)]++
		}
		inc(distinct, r.Acc, r.Map, 1)
		mi := maps[r.Map]
		if mi == nil {
			mi = &mapAcc{MapInfo: MapInfo{Map: r.Map}, by: map[string]int{}}
			maps[r.Map] = mi
		}
		mi.Runs++
		mi.Deaths += r.Deaths
		mi.by[r.Acc] += r.Deaths
		mi.secs += r.Secs
		if r.Deaths == 0 && !r.Lost && r.Secs >= triggers.BestMin {
			if mi.BestSecs == 0 || r.Secs < mi.BestSecs {
				mi.BestSecs, mi.BestBy = r.Secs, r.Acc
			}
			if x.MapBestMine[r.Map] == 0 || r.Secs < x.MapBestMine[r.Map] {
				x.MapBestMine[r.Map] = r.Secs
			}
		}
	}
	for d, c := range days {
		c.AvgSecs = daySecs[d] / max(c.N, 1)
		pg.MapsByDay = append(pg.MapsByDay, *c)
	}
	sort.Slice(pg.MapsByDay, func(i, j int) bool { return pg.MapsByDay[i].Day < pg.MapsByDay[j].Day })
	for _, mi := range maps {
		mi.AvgSecs, mi.By = mi.secs/max(mi.Runs, 1), topBy(mi.by)
		pg.MapCatalog = append(pg.MapCatalog, mi.MapInfo)
	}
	sort.Slice(pg.MapCatalog, func(i, j int) bool {
		a, b := pg.MapCatalog[i], pg.MapCatalog[j]
		return a.Runs > b.Runs || a.Runs == b.Runs && a.Map < b.Map
	})

	// Each player over all the time: maps per hour, what the maps bring, the end of the campaign.
	allRuns, allSecs, most, clean := 0, int64(0), 0, 0
	for _, m := range g.current() {
		x, ms := pp[m.ID], m.P.Maps
		e := &x.EndTime
		e.Other = max(0, x.EndgameSecs-e.Hideout-e.Town-e.Camp)
		e.Maps = max(mapSecs[m.ID], int64(ms.Secs)) // the history keeps only the last runs, older data no sum
		x.EndgameSecs += e.Maps
		x.MapsDistinct = len(distinct[m.ID])
		x.MapLevels = mapLevels(ShownChar(m.Chars), runs[m.ID])
		most, clean = max(most, ms.Total), max(clean, ms.Clean)
		if x.MapsPerHour = perHour(ms.Total, x.EndgameSecs); ms.Total > 0 && x.MapsPerHour > 0 {
			allRuns, allSecs = allRuns+ms.Total, allSecs+x.EndgameSecs
		}
		for _, a := range h.Acts {
			if a.Acc != m.ID || a.Rank < 1000 {
				continue
			}
			for _, ch := range m.Chars {
				if l := ch.levelAt(a.At); !ch.Hidden && l >= EndgameLevel {
					x.Camp.Level = max(x.Camp.Level, l)
				}
			}
			break
		}
	}
	pg.MapsPerHour = perHour(allRuns, allSecs)

	pg.MilesOpen = []triggers.Mile{}
	if g.Crew != nil {
		pg.Milestones, pg.MilesOpen = g.miles(deepest, most, clean)
	}
	// Since when the current holders hold each crown without a break (someone joining or leaving a tie beside them
	// is no change for them). Nothing when the last ones noted are not the holders any more: see crowns.
	for _, crown := range crownNames {
		var recs []CrownRec
		for _, c := range h.Crowns {
			if c.Crown == crown {
				recs = append(recs, c)
			}
		}
		holders := out.Crowns[crown]
		if len(holders) == 0 || !sameIDs(h.crown(crown), holders) {
			continue
		}
		since := recs[len(recs)-1].At
		for i := len(recs) - 1; i >= 0 && containsAll(recs[i].Accs, holders); i-- {
			since = recs[i].At
		}
		pg.CrownSince[crown] = since
	}
	out.Pages = &pg
	for i := range out.Players {
		if q.Since > 0 {
			out.Players[i].Maps = *span[out.Players[i].Account]
		}
		out.Players[i].PagePlayer = pp[out.Players[i].Account]
	}
	return out
}

// campOf is a player's campaign from their progress records: the play time from the first place to the endgame
// (or to now), and per finished place the time until the next one. The first place noted is the second act (in
// version 1 and in the app: the first one is no news), so the time before it is the first act's. A player first
// noted further on was not timed from the beginning: no total, no first act. A place counts only when the one
// before and the one after are known too; with one missing in between, nobody knows whose time it was.
func campOf(acts []ActRec, acc string, playNow int64) Camp {
	c := Camp{Acts: map[string]int64{}}
	var mine []ActRec
	for _, a := range acts {
		if a.Acc == acc && (len(mine) == 0 || a.Rank > mine[len(mine)-1].Rank) {
			mine = append(mine, a)
		}
	}
	if len(mine) == 0 {
		return c
	}
	timed := mine[0].Rank <= 2
	start := int64(0)
	if mine[0].Rank == 1 {
		start = mine[0].Play
	}
	if mine[0].Rank == 2 && mine[0].Play > 0 {
		c.Acts["1"] = mine[0].Play
	}
	for i, a := range mine {
		if a.Rank >= 1000 {
			c.Done = true
			if timed && a.Play > start {
				c.Secs = a.Play - start
			}
			return c
		}
		if i+1 == len(mine) {
			break // still there: not a time yet
		}
		next := mine[i+1]
		known := i == 0 && timed || i > 0 && follows(mine[i-1].Rank, a.Rank)
		if known && follows(a.Rank, next.Rank) && next.Play > a.Play {
			c.Acts[strconv.Itoa(a.Rank)] = next.Play - a.Play
		}
	}
	if timed && playNow > start {
		c.Secs = playNow - start
	}
	return c
}

// follows tells whether place b comes right after a (package gameplay: ranks). After the acts come the interludes,
// the cruel acts or the endgame, whatever the game has at the time; it always had at least four acts.
func follows(a, b int) bool {
	return b == a+1 || b >= 100 && a >= 4 && b/100 != a/100
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		found := false
		for _, h := range have {
			if h == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
