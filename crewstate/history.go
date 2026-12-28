package crewstate

import (
	"slices"

	"poecrew/gameplay"
	"poecrew/triggers"
)

// History is what the crew's pages need with a time (design: Kampagne, Endgame, Könige): deaths, map runs, the
// campaign progress with the play time, crown and milestone changes. It grows with the events (a crew without a
// server rebuilds it in the replay) and is filled from version 1's data by the import. Each list keeps the newest
// HistoryMax entries.
type History struct {
	Deaths []DeathRec `json:"deaths,omitempty"`
	Runs   []RunRec   `json:"runs,omitempty"`
	Acts   []ActRec   `json:"acts,omitempty"`
	Crowns []CrownRec `json:"crowns,omitempty"`
	Miles  []MileRec  `json:"miles,omitempty"`
}

// HistoryMax bounds each list of the history.
const HistoryMax = 10000

// DeathRec is one death: when, whose, in which part of the game ("campaign" or "endgame"; Act is the finer one of
// GamePart: "a1", …, "maps") and where.
type DeathRec struct {
	At   int64  `json:"t"`
	Acc  string `json:"a"`
	Part string `json:"p"`
	Act  string `json:"g,omitempty"`
	Area string `json:"r,omitempty"`
	Old  bool   `json:"o,omitempty"` // read from the log later (Game.Past): the time played back then is not known
}

// RunRec is one map run.
type RunRec struct {
	At     int64  `json:"t"`
	Acc    string `json:"a"`
	Map    string `json:"m"`
	Lvl    int    `json:"l,omitempty"`
	Secs   int    `json:"s"`
	Deaths int    `json:"d,omitempty"`
	Lost   bool   `json:"x,omitempty"`
	Ahead  int    `json:"h,omitempty"` // area levels above the character
	Char   int    `json:"c,omitempty"` // the character's level at the end of the run
	Boss   string `json:"b,omitempty"` // the map's boss they beat, by its name in the game log
}

// count adds a run to the numbers: all of a player's (Apply) or those of a time span (StatsFor). It tells whether
// it was a unique map not played before.
func (ms *MapStats) count(r RunRec, unique bool) bool {
	ms.Total++
	ms.Secs += r.Secs
	ms.Deaths += r.Deaths
	if r.Boss != "" {
		ms.Bosses++
	}
	if r.Deaths == 0 && !r.Lost {
		ms.Clean++
		ms.CleanRuns++
		if r.Secs >= triggers.BestMin {
			ms.FastRuns++
			ms.FastSecs += r.Secs
		}
		if r.Secs >= fastestMin && (ms.Fastest == 0 || r.Secs < ms.Fastest) {
			ms.Fastest = r.Secs
		}
		ms.AheadBest = max(ms.AheadBest, r.Ahead)
	} else {
		ms.Clean = 0
	}
	ms.CleanBest = max(ms.CleanBest, ms.Clean)
	if r.Deaths > 0 {
		ms.DeathN++
	} else {
		ms.DeathN = 0
	}
	ms.DeathBest = max(ms.DeathBest, ms.DeathN)
	if r.Lost {
		ms.Lost++
		ms.LostN++
	} else {
		ms.LostN = 0
	}
	ms.LostBest = max(ms.LostBest, ms.LostN)
	ms.Slowest = max(ms.Slowest, r.Secs)
	ms.BestTier = max(ms.BestTier, gameplay.Tier(r.Lvl))
	if !unique || slices.Contains(ms.Uniques, r.Map) || len(ms.Uniques) >= maxAreas {
		return false
	}
	ms.Uniques = append(ms.Uniques, r.Map)
	return true
}

// ActRec is a player reaching a further place in the campaign (package gameplay: rank), with their play time then
// (seconds without AFK, Counters["play_s"]; 0 if unknown).
type ActRec struct {
	At   int64  `json:"t"`
	Acc  string `json:"a"`
	Rank int    `json:"r"`
	Play int64  `json:"p,omitempty"`
}

// CrownRec is a crown changing hands: its holders from then on.
type CrownRec struct {
	At    int64    `json:"t"`
	Crown string   `json:"c"`
	Accs  []string `json:"a,omitempty"`
}

// MileRec is a crew milestone reached (package triggers: ForMiles), by whom.
type MileRec struct {
	At  int64  `json:"t"`
	Key string `json:"k"`
	Acc string `json:"a"`
}

func keepLast[T any](l []T) []T {
	if len(l) > HistoryMax {
		return l[len(l)-HistoryMax:] // not a copy: that would be the whole list again with every entry
	}
	return l
}

// PartOf says whether an area belongs to the campaign or the endgame; a town or hideout counts where the player is
// (ActBest).
func PartOf(areaID string, actBest int) string {
	if part, _, _ := gameplay.Part(areaID); part == "endgame" || part == "" && actBest >= 1000 {
		return "endgame"
	}
	return "campaign"
}

// EndgameLevel is the level a character has at least when it comes to the endgame by itself (the campaign ends in
// the sixties). A lower one is only visiting somebody else's map: that is no campaign finished.
const EndgameLevel = 50

// carried tells whether the player's characters are all too low for the endgame. An unknown level says nothing.
func (m *Member) carried() bool {
	level := 0
	for _, ch := range m.Chars {
		level = max(level, ch.Level)
	}
	return level > 0 && level < EndgameLevel
}

// Place is where the player is in the campaign (package gameplay: rank, 0 unknown): the furthest place, and the one
// they were at last. A hideout says nothing, there it stays the one before; nor does somebody else's map. It is the
// player's, not a character's: the game log names nobody when an area is entered.
func (m *Member) Place() (best, now int) {
	now = m.P.ActNow
	if _, _, rank := gameplay.Part(m.P.LastAreaID); rank > 0 && (rank < gameplay.EndgameRank || !m.carried()) {
		now = rank
	}
	return max(m.P.ActBest, now), now // the first act is no news (package gameplay), so ActBest may not know it yet
}

func (h *History) death(r DeathRec) { h.Deaths = keepLast(append(h.Deaths, r)) }
func (h *History) run(r RunRec)     { h.Runs = keepLast(append(h.Runs, r)) }
func (h *History) act(r ActRec)     { h.Acts = keepLast(append(h.Acts, r)) }
func (h *History) mile(r MileRec)   { h.Miles = keepLast(append(h.Miles, r)) }

// crownNames are the map crowns (package triggers: Crowns).
var crownNames = []string{"king", "fast", "safe", "clean"}

// crowns notes the crowns whose holders are not the ones noted last. That is a run that won one, and also what no
// run did: a player left the crew, or the rule for a crown changed.
func (h *History) crowns(at int64, now map[string][]string) {
	for _, c := range crownNames {
		if !sameIDs(h.crown(c), now[c]) {
			h.Crowns = keepLast(append(h.Crowns, CrownRec{At: at, Crown: c, Accs: slices.Clone(now[c])}))
		}
	}
}

// crown is who held a crown when it was noted last.
func (h *History) crown(name string) []string {
	for i := len(h.Crowns) - 1; i >= 0; i-- {
		if h.Crowns[i].Crown == name {
			return h.Crowns[i].Accs
		}
	}
	return nil
}

// sameIDs compares two lists of players without duplicates, in any order.
func sameIDs(a, b []string) bool { return len(a) == len(b) && containsAll(a, b) }

// Played tells whether the player ever played as far as the crew knows: play time, a death or a map run. Who never
// did counts in no ranking (decided 22.12.).
func (m *Member) Played() bool {
	if m.P.Maps.Total > 0 || m.P.Counters["play_s"] > 0 {
		return true
	}
	for _, ch := range m.Chars {
		if ch.Deaths > 0 || ch.Played > 0 {
			return true
		}
	}
	return false
}

// counterNames are the counters the app may report (version 1's companion names), with the most one report may add.
var counterNames = map[string]int64{
	"play_s": 86400, "afk_s": 86400, "input_kbm_s": 86400, "input_pad_s": 86400,
	"endgame_hideout_s": 86400, "endgame_town_s": 86400, "endgame_camp_s": 86400, "endgame_other_s": 86400,
	"loading_ms": 3_600_000, "loading_n": 10000, "alttab": 10000, "identified": 10000, "trades": 1000,
	"craftfail": 10000, "invfull": 1000, "locked": 1000, "respawnerr": 1000, "omens": 1000, "achievements": 1000,
	"disconnects": 1000, "keys": 1000, "fun_hits": 1000, "fun_rolls": 1000, "passive": 1000,
}

// counterMax are the counters that keep their highest value.
var counterMax = map[string]int64{"afk_max_s": 7 * 86400}

// count adds a counters report: unknown names and nonsense are left out.
func (p *Player) count(add, mx map[string]int64) {
	for k, v := range add {
		if lim, ok := counterNames[k]; ok && v > 0 {
			if p.Counters == nil {
				p.Counters = map[string]int64{}
			}
			p.Counters[k] += min(v, lim)
		}
	}
	for k, v := range mx {
		if lim, ok := counterMax[k]; ok && v > 0 {
			if p.Counters == nil {
				p.Counters = map[string]int64{}
			}
			p.Counters[k] = max(p.Counters[k], min(v, lim))
		}
	}
}

// Rename moves a player's entries to another account (taking over a version 1 player).
func (h *History) Rename(from, to string) {
	for i := range h.Deaths {
		if h.Deaths[i].Acc == from {
			h.Deaths[i].Acc = to
		}
	}
	for i := range h.Runs {
		if h.Runs[i].Acc == from {
			h.Runs[i].Acc = to
		}
	}
	for i := range h.Acts {
		if h.Acts[i].Acc == from {
			h.Acts[i].Acc = to
		}
	}
	for i := range h.Miles {
		if h.Miles[i].Acc == from {
			h.Miles[i].Acc = to
		}
	}
	for i := range h.Crowns {
		for j, a := range h.Crowns[i].Accs {
			if a == from {
				h.Crowns[i].Accs[j] = to
			}
		}
	}
}
