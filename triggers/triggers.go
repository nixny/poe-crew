// Package triggers decides what the crew sees and hears for a game event: which card, which sound or song, which
// line (FUNKTIONSPLAN §6 and „Zufall wie in 1.0“). The rules stay fixed in code, in one place, and follow version 1
// (its server/main.go).
//
// Whoever the event happens to decides (nixny, 21.12.): on a crew server the server rolls, in a crew without a
// server the app of the player who died rolls at that moment and sends the result with the event; everybody else
// plays exactly that. The dice are real random numbers.
//
// Lines are not sent as text but as a reference (pot, key, index): every app shows and reads them in its own
// language (lines/de.json, lines/en.json, same keys and sizes).
package triggers

import (
	crand "crypto/rand"
	"embed"
	"encoding/binary"
	"encoding/json"
	"strconv"
)

// Lines holds the crew lines per language (written by the crew's founder, version 1; English rewritten for 2.0).
//
//go:embed lines/*.json
var Lines embed.FS

// StreakWindow: a death within this many seconds of the player's last one continues a death streak (version 1).
const StreakWindow = 150

// Chance of the rare variants (a song instead of the 35th-death announcement, a random fun sound): 12 %.
const Chance = 0.12

// The crew's deaths and a player's runs in a row without dying are news every so many.
const (
	CrewEvery  = 250
	CleanEvery = 25
)

// Line points to a line in the language files; the app fills in Name and N ({Name}, {Zahl}).
type Line struct {
	Pot    string `json:"pot"`              // roast, death, gen, fix, crew, crew_solo, level, streak
	Key    string `json:"key,omitempty"`    // death, fix, level: the number
	Idx    int    `json:"idx"`              // place in the pot or variant
	Prefix bool   `json:"prefix,omitempty"` // roast: "{Name}, {Zahl} deaths." before it
	Name   string `json:"name,omitempty"`
	N      int    `json:"n,omitempty"`
	// Text: an own line of the crew (Idx is OwnBase+its number), the same in every language, {Name} and {Zahl} as
	// usual. Empty: a standard line, looked up in the app's language.
	Text string `json:"text,omitempty"`
}

// Card is the decision for one event. Kind is what the overlay shows: death, streak, level or crew.
type Card struct {
	Kind      string `json:"kind"`
	Count     int    `json:"count,omitempty"`     // streak length, crew deaths
	Milestone int    `json:"milestone,omitempty"` // badge "#35", "#100"
	Tone      string `json:"tone,omitempty"`      // built-in sound instead of the kind's own, e.g. "gong"
	Song      string `json:"song,omitempty"`      // death, nice, level, crew: a song (Pick: with the GIF of the occasion)
	Fun       bool   `json:"fun,omitempty"`       // the crew's random fun sound, if it has one
	Playlist  bool   `json:"playlist,omitempty"`  // streak: one of the crew's announcer playlists (rolled per streak)
	Part      string `json:"part,omitempty"`      // act card: act, cruel, interlude, endgame
	First     bool   `json:"first,omitempty"`     // act card: first of the crew there
	Msg       string `json:"msg,omitempty"`       // map card: deadly, tier, unique, maps, best; crash card: the reason
	Num       int    `json:"num,omitempty"`       // the number the message names (tier, maps, deaths, seconds)
	Was       int    `json:"was,omitempty"`       // best time: the crew's time before
	Area      string `json:"area,omitempty"`      // the map's name (unique map, best time)
	With      string `json:"with,omitempty"`      // best time equalled: whose it is, if somebody else's (design §92)
	Own       bool   `json:"own,omitempty"`       // only the player's own overlay shows it (the map chime)
	For       string `json:"for,omitempty"`       // only this player's overlay shows it (you were overtaken)
	// Picked from the crew's own files (Pick): what plays and shows instead of the app's built-in sound and GIF.
	File     string `json:"file,omitempty"`      // fingerprint of the sound or song
	Gif      string `json:"gif,omitempty"`       // fingerprint of the GIF
	GifAlt   string `json:"gif_alt,omitempty"`   // with a GIF from Giphy: the standard one shown if that does not come
	ListName string `json:"list_name,omitempty"` // the playlist a streak plays (kept for its next steps)
	ListAll  bool   `json:"list_all,omitempty"`  // with it the player has had every one of the crew's (package crewstate)
	FunSort  string `json:"fun_sort,omitempty"`  // the sort of the fun sound
	Silent   bool   `json:"silent,omitempty"`    // the card without sound (the player's own choice; until 24.12. also the crew's)
	// Title card: the title's id (the apps translate it), its version 1 name as a fallback, rarity and icon.
	TitleID string `json:"title_id,omitempty"`
	Title   string `json:"title,omitempty"`
	Rarity  string `json:"rarity,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Line    *Line  `json:"line,omitempty"`
	// Solo: of somebody who plays alone (solo mode). The apps' words for such a card do not speak of a crew.
	Solo bool `json:"solo,omitempty"`
}

// pots are the sizes of the language files' pots (checked against the files in the tests).
var pots = func() map[string]int {
	var f struct {
		Roast  []string            `json:"roast"`
		Gen    []string            `json:"gen"`
		Crew   []string            `json:"crew"`
		Solo   []string            `json:"crew_solo"`
		Streak []string            `json:"streak"`
		Death  map[string][]string `json:"death"`
		Level  map[string][]string `json:"level"`
		Fix    map[string]string   `json:"fix"`
	}
	b, err := Lines.ReadFile("lines/en.json")
	if err != nil || json.Unmarshal(b, &f) != nil {
		panic("triggers: lines/en.json unreadable")
	}
	m := map[string]int{"roast": len(f.Roast), "gen": len(f.Gen), "crew": len(f.Crew), "crew_solo": len(f.Solo), "streak": len(f.Streak)}
	for k, v := range f.Death {
		m["death/"+k] = len(v)
	}
	for k, v := range f.Level {
		m["level/"+k] = len(v)
	}
	for k := range f.Fix {
		m["fix/"+k] = 1
	}
	return m
}()

// Rand is a source of random numbers in [0, 1). Real randomness by default; tests set their own.
type Rand func() float64

// Real is the default source: the system's random numbers.
func Real() float64 {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		panic(err)
	}
	return float64(binary.BigEndian.Uint64(b[:])>>11) / (1 << 53)
}

func (r Rand) or() Rand {
	if r == nil {
		return Real
	}
	return r
}

// pick returns a random index below n.
func (r Rand) pick(n int) int {
	if n <= 1 {
		return 0
	}
	return min(int(r()*float64(n)), n-1)
}

// RoastsLeft returns version 1's roast lines not used in the current round (RoastsLeftIn with all of them).
func RoastsLeft(used []int) []int { return RoastsLeftIn(RoastPool(nil), used) }

// Death is a player's death, with what is needed to decide it.
type Death struct {
	Name       string   // player
	Deaths     int      // the player's deaths, this one included
	CrewDeaths int      // the crew's deaths, this one included
	Streak     int      // deaths in a row (each within StreakWindow), this one included; 1 = none
	StreakList *bool    // the streak's playlist roll so far; nil at its second death (rolled now)
	RoastsUsed []int    // every roast line used in the crew so far, in order (for "in turn")
	Lines      *LineSet // the crew's choice of lines (nil: version 1's)
	Solo       bool     // solo mode: there is no crew, both numbers of deaths are the same (Lines: Alone)
	Rand       Rand     // nil: real random numbers
}

// ForDeath decides a death as version 1 did: the 69th and every 100th get a song and a line, every 35th the
// announcement with a line in turn (12 %: a death song instead), any other death rolls the random fun sound (12 %).
// A streak runs alongside: its playlist (12 %) is rolled once, at its second death. The overlay shows
// 100th › 69th › 35th › streak › plain. When the crew passes a multiple of 250, the player gets a second card; alone
// only if the first one does not name that number already (500, 1000, 1750: a hundred or a 35th death).
func ForDeath(d Death) []Card {
	r := d.Rand.or()
	ls := d.Lines
	c := Card{Kind: "death"}
	n := d.Deaths
	if d.Streak >= 2 {
		c.Count = d.Streak
		if d.StreakList != nil {
			c.Playlist = *d.StreakList
		} else {
			c.Playlist = r() < Chance
		}
	}
	switch {
	case n > 0 && n%100 == 0:
		c.Milestone, c.Song = n, "death"
		if key := strconv.Itoa(n); pots["death/"+key] > 0 {
			if pool := ls.pool("death", key, "death"); len(pool) > 0 {
				c.Line = ls.line("death", key, pool[r.pick(len(pool))])
			}
		} else if pool := ls.pool("gen", "", "gen"); len(pool) > 0 {
			c.Line = ls.line("gen", "", pool[(n/100)%len(pool)])
		}
	case n == 69:
		c.Milestone, c.Song = n, "nice"
		if pool := ls.pool("death", "69", "death"); len(pool) > 0 {
			c.Line = ls.line("death", "69", pool[r.pick(len(pool))])
		}
	case n > 0 && n%35 == 0:
		c.Milestone, c.Tone = n, "gong"
		if free := RoastsLeftIn(RoastPool(ls), d.RoastsUsed); len(free) > 0 {
			c.Line = ls.line("roast", "", free[r.pick(len(free))])
			c.Line.Prefix = true
		}
		// Alone, every 250th death has its song for sure; at 1750 this card is the only one (design §92).
		if r() < Chance || d.Solo && d.CrewDeaths > 0 && d.CrewDeaths%CrewEvery == 0 {
			c.Tone, c.Song = "", "death"
		}
	default:
		c.Fun = r() < Chance
		if d.Streak >= 2 {
			c.Kind = "streak"
			own := ls.own("streak")
			switch i := d.Streak - 2; {
			case i < pots["streak"] && !ls.isOff(LineID("streak", "", i)):
				c.Line = &Line{Pot: "streak", Idx: i}
			case len(own) > 0: // where the length has no line (from 21, or switched off): the crew's own in turn
				c.Line = ls.line("streak", "", OwnBase+own[i%len(own)].N)
			default:
				c.Line = ls.general(&Line{Pot: "streak", Idx: -1}) // the general "{Zahl} in a row!"
			}
		} else if key := strconv.Itoa(n); pots["fix/"+key] > 0 && !ls.isOff(LineID("fix", key, 0)) { // 42, 67
			c.Line = &Line{Pot: "fix", Key: key}
		}
	}
	if c.Line != nil {
		c.Line.Name, c.Line.N = d.Name, n
		if c.Kind == "streak" {
			c.Line.N = d.Streak
		}
	}
	out := []Card{c}
	if m := d.CrewDeaths; m > 0 && m%CrewEvery == 0 && !(d.Solo && c.Milestone > 0) {
		cc := Card{Kind: "crew", Count: m, Milestone: m, Song: "crew"}
		pot, turn := "crew", m/CrewEvery-1
		if d.Solo { // every second mark is a hundred and has no such card: the lines go on with the others
			pot, turn = "crew_solo", m/(2*CrewEvery)
		}
		if pool := ls.pool(pot, "", "crew"); len(pool) > 0 {
			cc.Line = ls.line(pot, "", pool[turn%len(pool)])
			cc.Line.Name, cc.Line.N = d.Name, m
		}
		out = append(out, cc)
	}
	return out
}

// ForLevel decides a level-up; ok is false when it gets no card (below 70 only every 5th level, as in version 1).
// Song levels get a song and a line: 15, 30, 40, 50, 60, 70, 75, from 80 every 2nd, from 90 every one (nixny, 21.12.).
func ForLevel(name string, level int, rnd Rand) (c Card, ok bool) {
	return ForLevelWith(name, level, rnd, nil)
}

// ForLevelWith is ForLevel with the crew's choice of lines: a song level draws from its variants that are on and
// the crew's own level lines; with none, the general line.
func ForLevelWith(name string, level int, rnd Rand, ls *LineSet) (c Card, ok bool) {
	c = Card{Kind: "level"}
	song := level == 15 || (level >= 30 && level <= 70 && level%10 == 0) || level == 75 ||
		(level >= 80 && level < 90 && level%2 == 0) || level >= 90
	if song {
		key := strconv.Itoa(level)
		c.Song = "level"
		if pool := ls.pool("level", key, "level"); len(pool) > 0 {
			c.Line = ls.line("level", key, pool[rnd.or().pick(len(pool))])
			c.Line.Name, c.Line.N = name, level
		} else {
			c.Line = ls.general(&Line{Pot: "level", Idx: -1, Name: name, N: level}) // the general "Level {Zahl}!"
		}
		return c, true
	}
	if level < 70 && level%5 != 0 {
		return c, false
	}
	return c, true
}

// Act is a new best place in the campaign (package gameplay).
type Act struct {
	Part  string // act, cruel, interlude, endgame
	N     int
	First bool // nobody of the crew was this far before
}

// ForAct: reaching act n means the boss of act n−1 was beaten (version 1); that and the end of the campaign come
// with the act song.
func ForAct(a Act) Card {
	c := Card{Kind: "act", Part: a.Part, Count: a.N, First: a.First}
	if (a.Part == "act" && a.N >= 2) || a.Part == "endgame" {
		c.Song = "act"
	}
	return c
}

// MapRun is a finished endgame map run with what the history says about it.
type MapRun struct {
	Area      string
	AreaLevel int
	Seconds   int
	Deaths    int
	Lost      bool
	Clean     int    // runs without dying in a row, this one included (0 when this one had a death)
	Total     int    // the player's runs, this one included
	BestTier  int    // the player's highest tier before (0: none yet)
	NewUnique bool   // the first run of this unique map
	CrewBest  int    // the crew's best time on this map before (0: none); only runs ≥ BestMin s, no death, not lost
	BestBy    string // whose time that is, if somebody else's (a name; empty: the player's own, or nobody knows)
}

// BestMin: best times count only runs of at least this many seconds (nixny, 21.12.: empty maps do not count).
const BestMin = 60

// ForMap decides a map run (version 1's dashboard events): 5+ deaths in one map; a clean streak from 5 that grows
// louder, with a song at 25, 50, 75 … (nixny, 22.12.; version 1: every 10); below 5 only the small chime on the player's own overlay; a new crew best
// time; a new highest tier; the first time of a unique map. At most two cards (milestones come from ForMiles).
func ForMap(m MapRun) []Card {
	var out []Card
	switch {
	case m.Deaths >= 5:
		out = append(out, Card{Kind: "map", Msg: "deadly", Num: m.Deaths, Tone: "deadly"})
	case m.Clean >= 5:
		c := Card{Kind: "map", Count: m.Clean}
		if m.Clean%CleanEvery == 0 {
			c.Song = "map"
		}
		out = append(out, c)
	case m.Clean >= 1:
		out = append(out, Card{Kind: "map", Count: m.Clean, Own: true})
	}
	if m.Seconds >= BestMin && m.Deaths == 0 && !m.Lost && m.CrewBest > 0 && m.Seconds <= m.CrewBest {
		c := Card{Kind: "record", Msg: "best", Num: m.Seconds, Was: m.CrewBest, Area: m.Area}
		if m.Seconds == m.CrewBest { // equalling is not a new record (decided 21.12.)
			c.Msg, c.With = "best_tie", m.BestBy
		}
		out = append(out, c)
	}
	if t := tierOf(m.AreaLevel); m.BestTier > 0 && t > m.BestTier {
		out = append(out, Card{Kind: "map", Msg: "tier", Num: t, Tone: "tier"})
	}
	if m.NewUnique {
		out = append(out, Card{Kind: "map", Msg: "unique", Area: m.Area, Tone: "unique"})
	}
	if len(out) > 2 {
		out = out[:2]
	}
	return out
}

// tierOf is the waystone tier of an area level (as gameplay.Tier; kept here so triggers needs no other package).
func tierOf(level int) int {
	if level > 80 {
		return 16
	}
	return max(1, level-64)
}

// ForCrash: a crash, and from the second within 15 minutes a crash streak (version 1).
func ForCrash(series int, reason string) Card {
	c := Card{Kind: "crash", Msg: reason, Tone: "crash"}
	if series >= 2 {
		c.Count, c.Tone = series, "crashstreak"
	}
	return c
}

// CrashSeries is the time within which the next crash continues a crash streak.
const CrashSeries = 15 * 60

// ── Ascendancy, overtaking, crowns, crew milestones (version 1) ─────────────────────────────────────────────────

var baseClasses = map[string]bool{"Warrior": true, "Ranger": true, "Witch": true, "Sorceress": true, "Mercenary": true,
	"Monk": true, "Huntress": true, "Druid": true, "Marauder": true, "Duelist": true, "Shadow": true, "Templar": true}

// Ascended tells whether a character went from a base class to an ascendancy (version 1: the level line's class).
func Ascended(oldClass, newClass string) bool {
	return baseClasses[oldClass] && Ascendancy(newClass)
}

// Ascendancy tells whether a class is one a character ascends to.
func Ascendancy(class string) bool { return class != "" && !baseClasses[class] }

// ForAscend is the card for an ascendancy.
func ForAscend(class string) Card { return Card{Kind: "ascend", Area: class, Tone: "progress"} }

// ForOvertook: the player passed others in the campaign (only the player's own overlay).
func ForOvertook(names string) Card {
	return Card{Kind: "overtake", Msg: "overtook", Area: names, Own: true, Tone: "overtook"}
}

// ForOvertaken: shown only to the one who was passed (version 1: "Du wirst überholt").
func ForOvertaken(player string) Card {
	return Card{Kind: "overtake", Msg: "overtaken", For: player, Tone: "overtaken"}
}

// MapPlayer is what the crowns compare of one player's map runs.
type MapPlayer struct {
	ID       string
	Runs     int // all runs
	Clean    int // runs without dying and not lost
	Deaths   int
	FastRuns int // runs that count for speed: at least BestMin seconds, no death, not lost (decided 21.12.)
	FastSecs int
}

// CrownMin: the speed, safety and clean-ratio crowns need at least this many of the runs they are made of (decided
// 22.12.: a few runs would lead every average; version 1 had 5). Every run counts, also those of a low character in
// somebody else's map (decided 22.12.: as in version 1). The most runs (king) are open to everyone.
const CrownMin = 25

// Crowns returns the holders of each crown (several on a tie, decided 21.12.): king = most runs, fast = lowest
// average time, safe = fewest deaths per run, clean = highest share of runs without dying.
func Crowns(ps []MapPlayer) map[string][]string {
	type score struct {
		id string
		v  float64
	}
	best := func(name string, ok func(MapPlayer) bool, val func(MapPlayer) float64, low bool) []string {
		var sc []score
		for _, p := range ps {
			if ok(p) {
				sc = append(sc, score{p.ID, val(p)})
			}
		}
		if len(sc) == 0 {
			return nil
		}
		top := sc[0].v
		for _, x := range sc {
			if (low && x.v < top) || (!low && x.v > top) {
				top = x.v
			}
		}
		var out []string
		for _, x := range sc {
			if x.v == top {
				out = append(out, x.id)
			}
		}
		return out
	}
	round := func(v float64) float64 { return float64(int(v + 0.5)) }
	return map[string][]string{
		"king":  best("king", func(p MapPlayer) bool { return p.Runs > 0 }, func(p MapPlayer) float64 { return float64(p.Runs) }, false),
		"fast":  best("fast", func(p MapPlayer) bool { return p.FastRuns >= CrownMin }, func(p MapPlayer) float64 { return round(float64(p.FastSecs) / float64(p.FastRuns)) }, true),
		"safe":  best("safe", func(p MapPlayer) bool { return p.Runs >= CrownMin }, func(p MapPlayer) float64 { return round(100*float64(p.Deaths)/float64(p.Runs)) / 100 }, true),
		"clean": best("clean", func(p MapPlayer) bool { return p.Runs >= CrownMin }, func(p MapPlayer) float64 { return round(1000*float64(p.Clean)/float64(p.Runs)) / 1000 }, false),
	}
}

// ForCrowns gives the cards for crowns the player won with a run: a new holder (when there was one before), or a
// shared crown on a tie. names: the previous holders' names, per crown.
func ForCrowns(before, after map[string][]string, player string, names func(ids []string) string) []Card {
	var out []Card
	for _, crown := range []string{"king", "fast", "safe", "clean"} {
		was, now := before[crown], after[crown]
		if len(was) == 0 || contains(was, player) || !contains(now, player) {
			continue
		}
		c := Card{Kind: "record", Msg: "crown", Part: crown, Area: names(was)}
		if len(now) > 1 {
			c.Msg = "crown_tie"
			c.Area = names(without(now, player))
		}
		out = append(out, c)
	}
	return out
}

func contains(l []string, x string) bool {
	for _, y := range l {
		if y == x {
			return true
		}
	}
	return false
}

func without(l []string, x string) []string {
	var out []string
	for _, y := range l {
		if y != x {
			out = append(out, y)
		}
	}
	return out
}

// Miles are the crew's endgame milestones (version 1): each comes once per crew, to the first who reaches it.
var mileLevels = []int{68, 70, 75, 78, 80, 82, 83}
var mileMaps = []int{50, 100, 250, 500, 1000}

// ForMiles returns the card for the milestones the player reached with this run that the crew had not yet (area
// level, number of runs, 15 runs in a row without dying: raised from 10, nixny, 22.12.) and every such key, to remember all of them as done.
// done: the milestones the crew already had. Several at once: only the biggest gets a card. quiet: the parts (level,
// maps, clean) that count but get no card, because another card of this run says the same.
func ForMiles(areaLevel, runs, clean int, done []string, quiet ...string) (cards []Card, keys []string) {
	var out []Card
	add := func(key, part string, n int) {
		if contains(done, key) {
			return
		}
		keys = append(keys, key)
		if !contains(quiet, part) {
			out = append(out, Card{Kind: "map", Msg: "mile", Part: part, Num: n, Area: key, Tone: "mile"})
		}
	}
	for _, l := range mileLevels {
		if areaLevel >= l {
			add("lvl"+strconv.Itoa(l), "level", l)
		}
	}
	for _, m := range mileMaps {
		if runs >= m {
			add("maps"+strconv.Itoa(m), "maps", m)
		}
	}
	if clean >= 15 {
		add("clean15", "clean", 15)
	}
	if len(out) > 1 {
		out = out[len(out)-1:]
	}
	return out, keys
}

// Mile is a milestone of the crew: what it needs and how far the crew is.
type Mile struct {
	Key  string `json:"key"`
	Have int    `json:"have"`
	Need int    `json:"need"`
}

// MilesOpen are the milestones the crew does not have yet, in order. areaLevel, runs, clean: the best of any player.
func MilesOpen(areaLevel, runs, clean int, done []string) []Mile {
	out := []Mile{}
	add := func(key string, have, need int) {
		if !contains(done, key) {
			out = append(out, Mile{key, min(have, need), need})
		}
	}
	for _, l := range mileLevels {
		add("lvl"+strconv.Itoa(l), areaLevel, l)
	}
	for _, m := range mileMaps {
		add("maps"+strconv.Itoa(m), runs, m)
	}
	add("clean15", clean, 15)
	return out
}

// MileKeys are the milestones a player has reached with a run (area level, runs, clean in a row).
func MileKeys(areaLevel, runs, clean int) []string {
	_, keys := ForMiles(areaLevel, runs, clean, nil)
	return keys
}

// MileAll is the milestone when the last of the crew reaches the endgame; MileAllEnd is its card.
const MileAll = "endall"

func MileAllEnd() Card {
	return Card{Kind: "map", Msg: "mile", Part: "all", Area: MileAll, Tone: "mile"}
}
