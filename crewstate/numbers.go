package crewstate

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"

	"poecrew/triggers"
)

// More of the pages' numbers (StatsFor), each at one place only: what a player's maps bring, today, who was where with
// whom, and the crew's log of map runs.

// rateMin is the time in the endgame that maps per hour need (seconds, as in version 1).
const rateMin = 600

// perHour is n per hour, 0 while there is too little time to tell.
func perHour(n int, secs int64) float64 {
	if secs < rateMin {
		return 0
	}
	return math.Round(float64(n)*360000/float64(secs)) / 100
}

// levelAt is the character's level at a time, 0 if nothing tells: the one below the next one noted (LevelAt has a 0 for
// levels nobody saw, and the last one noted before such a gap may be long past, as in ImportV1), else the last.
func (ch *Char) levelAt(t int64) int {
	level := 0
	for i, at := range ch.LevelAt {
		if at > t {
			return i
		}
		if at > 0 {
			level = i + 1
		}
	}
	return level
}

// Span is a character's way over some map runs: its level before them and now.
type Span struct {
	From int `json:"from"`
	To   int `json:"to"`
	Maps int `json:"maps"`
}

// MapLevels is how many levels the maps bring: since the player's first one, and over the last ten.
type MapLevels struct {
	Span
	Last Span `json:"last"`
}

const lastMaps = 10

// mapLevels takes the runs of the character that stands for the player (ShownChar), in order: those at its level.
func mapLevels(ch *Character, runs []RunRec) *MapLevels {
	if ch == nil {
		return nil
	}
	var mine []RunRec
	for _, r := range runs {
		if r.Char == 0 || r.Char == ch.levelAt(r.At) {
			mine = append(mine, r)
		}
	}
	span := func(rs []RunRec) Span {
		if len(rs) == 0 {
			return Span{}
		}
		from := ch.levelAt(rs[0].At - int64(rs[0].Secs))
		return Span{From: cmp.Or(from, ch.levelAt(rs[0].At)), To: ch.Level, Maps: len(rs)}
	}
	all := span(mine)
	if all.From == 0 || all.To < all.From {
		return nil
	}
	return &MapLevels{Span: all, Last: span(mine[max(0, len(mine)-lastMaps):])}
}

// DayPlayer is what a player did today: maps, deaths, the level this morning (0: not known) and now.
type DayPlayer struct {
	Maps   int `json:"maps"`
	Deaths int `json:"deaths"`
	From   int `json:"level_from"`
	To     int `json:"level_to"`
}

// dayStart is the beginning of t's day.
func dayStart(t int64, zone *time.Location) int64 {
	d := time.Unix(t, 0).In(zone)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, zone).Unix()
}

// By is a player's share of a number.
type By struct {
	Account string `json:"account"`
	N       int    `json:"n"`
}

// topBy are the up to three players with the most, the most first.
func topBy(m map[string]int) []By {
	out := []By{}
	for id, n := range m {
		if n > 0 {
			out = append(out, By{id, n})
		}
	}
	slices.SortFunc(out, func(a, b By) int { return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(a.Account, b.Account)) })
	return out[:min(len(out), 3)]
}

func inc(m map[string]map[string]int, k, id string, n int) {
	if m[k] == nil {
		m[k] = map[string]int{}
	}
	m[k][id] += n
}

// worstArea is where the player died most (nil: nowhere yet).
func (p *Player) worstArea() *AreaCount {
	var out *AreaCount
	for _, a := range slices.Sorted(maps.Keys(p.AreaDeaths)) {
		if n := p.AreaDeaths[a]; out == nil || n > out.N {
			out = &AreaCount{Area: a, N: n}
		}
	}
	return out
}

// ActBoss is how a player beat the boss at the end of an act: alone, together (with others who beat it for the first
// time too), help (somebody had beaten it before), or "" while not everybody has told yet where they were.
type ActBoss struct {
	How string   `json:"how"`
	Who []string `json:"who,omitempty"` // together, help: with whom
}

func (p *Player) actBosses() map[string]ActBoss {
	out := map[string]ActBoss{}
	for act, b := range p.Bosses {
		x := ActBoss{How: "alone"}
		switch {
		case len(b.Help) > 0:
			x = ActBoss{"help", b.Help}
		case len(b.With) > 0:
			x = ActBoss{"together", b.With}
		case b.Crew && !b.Known:
			x.How = ""
		}
		out[strconv.Itoa(act)] = x
	}
	return out
}

// Pair is how long two players were in the same place together, in seconds.
type Pair struct {
	A    string `json:"a"`
	B    string `json:"b"`
	Secs int64  `json:"secs"`
}

const pairMin = 60

// pairs are the players who play together, the longest first.
func pairs(ms []*Member) []Pair {
	out := []Pair{}
	for i, a := range ms {
		for _, b := range ms[i+1:] {
			if s := max(a.P.Together[b.ID], b.P.Together[a.ID]); s >= pairMin {
				out = append(out, Pair{a.ID, b.ID, s})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Pair) int { return cmp.Compare(b.Secs, a.Secs) })
	return out
}

// ── /api/v2/crew/maps ────────────────────────────────────────────────────────

// MapLog is the answer of /api/v2/crew/maps: the crew's map runs, the newest first. More: there are older ones, to ask
// for with before = the last one's ts.
type MapLog struct {
	Maps []MapRow `json:"maps"`
	More bool     `json:"more"`
}

// MapRow is one map run.
type MapRow struct {
	At      int64  `json:"ts"`
	Account string `json:"account"`
	Map     string `json:"map"`
	Unique  bool   `json:"unique,omitempty"`
	Lvl     int    `json:"lvl"` // the area's level
	Secs    int    `json:"secs"`
	Deaths  int    `json:"deaths"`
	Lost    bool   `json:"lost,omitempty"`
	Level   int    `json:"level,omitempty"` // the character's level
	Boss    string `json:"boss,omitempty"`
}

// MapQuery asks for a part of the log: of one player ("" = everybody), before a time (0 = the newest), N of them.
type MapQuery struct {
	Account string
	Before  int64
	N       int
}

// MapLogMax is the most runs one answer has (but for those of the same second as its last one).
const MapLogMax = 200

// MapLog is a part of the crew's log of map runs.
func (g *Game) MapLog(q MapQuery) MapLog {
	out := MapLog{Maps: []MapRow{}}
	if g.Crew == nil {
		return out
	}
	unique := map[string][]string{}
	for _, m := range g.current() {
		if q.Account == "" || q.Account == m.ID {
			unique[m.ID] = m.P.Maps.Uniques
		}
	}
	var runs []RunRec
	for _, r := range slices.Backward(g.Crew.History.Runs) {
		if _, in := unique[r.Acc]; in && (q.Before == 0 || r.At < q.Before) {
			runs = append(runs, r)
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].At > runs[j].At }) // one told late is not at its place
	n := min(len(runs), max(1, min(q.N, MapLogMax)))
	for n > 0 && n < len(runs) && runs[n].At == runs[n-1].At {
		n++
	}
	for _, r := range runs[:n] {
		out.Maps = append(out.Maps, MapRow{At: r.At, Account: r.Acc, Map: r.Map, Unique: slices.Contains(unique[r.Acc], r.Map),
			Lvl: r.Lvl, Secs: r.Secs, Deaths: r.Deaths, Lost: r.Lost, Level: r.Char, Boss: r.Boss})
	}
	out.More = n < len(runs)
	return out
}

// miles are the crew's milestones: those it has, and what is left. deepest, most, clean: the best of any player.
func (g *Game) miles(deepest, most, clean int) ([]Milestone, []triggers.Mile) {
	have, open := []Milestone{}, triggers.MilesOpen(deepest, most, clean, g.Crew.Miles)
	noted := false
	for _, ml := range g.Crew.History.Miles {
		have = append(have, Milestone{Key: ml.Key, Account: ml.Acc, At: ml.At})
		noted = noted || ml.Key == triggers.MileAll
	}
	if noted {
		return have, open
	}
	// Everybody in the endgame. Not noted for those who were there before the crew was: then it is when the last one came.
	last, all := Milestone{Key: triggers.MileAll}, triggers.Mile{Key: triggers.MileAll}
	for _, m := range g.current() {
		if m.Unclaimed || !m.Played() {
			continue
		}
		all.Need++
		if m.P.ActBest < 1000 {
			continue
		}
		all.Have++
		if i := slices.IndexFunc(g.Crew.History.Acts, func(a ActRec) bool { return a.Acc == m.ID && a.Rank >= 1000 }); i >= 0 && g.Crew.History.Acts[i].At > last.At {
			last.Account, last.At = m.ID, g.Crew.History.Acts[i].At
		}
	}
	switch {
	case slices.Contains(g.Crew.Miles, triggers.MileAll), all.Need > 1 && all.Have == all.Need:
		have = append(have, last)
	case all.Need > 1:
		open = append(open, all)
	}
	return have, open
}
