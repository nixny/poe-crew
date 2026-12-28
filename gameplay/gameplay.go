// Package gameplay reads what happens in the game out of the player's own log events: acts reached, endgame map
// runs and crashes. The rules are version 1's (its companion and server, see FUNKTIONSPLAN „Erkennung“):
//
//   - Acts: the area ID says where the player is. G<n>_ is act n, P<n>_ interlude n, C_G<n>_ act n (cruel), Map…
//     the endgame. Only a new best counts; reaching act n means the boss of act n−1 was beaten.
//   - Map runs: a run starts when a Map… area is generated (not MapHideout) and ends at the next area or log start,
//     or at the last line before a gap of more than 5 minutes (the game was closed). The log
//     also has the deaths of whoever plays along, so a run says who died, and the crew's state counts the player's
//     own (it knows their characters). A run is lost when the player died and left at most 90 s after the last death.
//     The same area and seed again is the same run continued.
//   - Map bosses: many talk, and the log has it ("Name: text"). Who talked most in a run, at least twice, was its boss,
//     and it is beaten for everybody who did not die around its last words. A boss that says nothing stays unknown
//     (about half of the real group's runs have one that talks).
//   - Crashes: a game session (from "LOG FILE OPENING") that generated an area and ended without "Closing game
//     gracefully". Noticed when the game process is gone or at the next start. The reason comes from the last
//     [CRIT / [EXCEPTION] / "Deadlock detected" line.
//
// The app runs one Tracker on its own log; it sends what the Tracker finds like any other event.
package gameplay

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	MapGap    = 5 * time.Minute  // a longer silence in the log ends a map run (the game was closed)
	LostAfter = 90 * time.Second // died and left within this time: the map was lost
)

// EndgameRank is the rank of the endgame (a map); every place in the campaign ranks below it.
const EndgameRank = 1000

var actArea = regexp.MustCompile(`^(C_)?([GP])(\d{1,2})_`)

// Part tells where an area ID belongs: "act", "cruel", "interlude", "endgame" or "" (towns, hideouts, others),
// with the number of the act or interlude and a rank that only grows through the game.
func Part(areaID string) (part string, n, rank int) {
	if IsMap(areaID) {
		return "endgame", 0, EndgameRank
	}
	m := actArea.FindStringSubmatch(areaID)
	if m == nil {
		return "", 0, 0
	}
	n, _ = strconv.Atoi(m[3])
	switch {
	case m[2] == "P":
		return "interlude", n, 100 + n
	case m[1] != "":
		return "cruel", n, 200 + n
	}
	return "act", n, n
}

// IsMap tells whether an area ID is an endgame map (the map hideout is not).
func IsMap(areaID string) bool {
	return strings.HasPrefix(areaID, "Map") && !strings.HasPrefix(areaID, "MapHideout")
}

// IsUnique tells whether a map is a unique map.
func IsUnique(areaID string) bool { return strings.Contains(areaID, "Unique") }

// Event is a raw event from the log (a subset of the app's LogEvent).
type Event struct {
	// area_gen, area_name, death, session_start, session_end, crit, speak (Character: who), line (any other line: the
	// game is running, however quiet the map)
	Kind      string
	Character string
	AreaID    string
	AreaLevel int
	Seed      string
	Area      string
	Text      string
	At        time.Time
}

// Found is what the Tracker found.
type Found struct {
	Kind string // act, map, crash
	At   time.Time
	// act
	Part string
	N    int
	Rank int
	// map
	AreaID    string
	Area      string
	AreaLevel int
	Seed      string
	Seconds   int
	Died      map[string]int // character: deaths in the run
	LostBy    []string       // the characters who died at most LostAfter before the end
	Boss      string         // who talked like a boss in it ("" = nobody)
	BossDied  []string       // the characters who died around its last words: not beaten by them
	Continued bool           // the same map and seed as the run before (back from town): the crew's state adds it to that run
	// crash
	Reason string
}

// Tracker follows one player's log. ActBest is the best rank so far, CampBest the furthest place in the campaign
// alone (both kept by the app across restarts).
//
// The two are apart because a map does not mean the campaign is over: a character taken along into someone's map
// has rank 1000 from then on, and with one number no act after it was news any more, so the player stood still on
// the old act until the endgame (found with the real group, 22.12.). The campaign goes on being reported by its
// own best. An act reported after the endgame sets ActBest back to that act, so the next map is news again (the
// endgame reached by oneself); both numbers are in the settings, so a restart in between loses nothing. The
// crew's state ignores what is not further than it knows, so a report too many does no harm.
type Tracker struct {
	ActBest  int
	CampBest int

	last    time.Time            // time of the last log line seen
	area    string               // current area name
	run     *Found               // the map run in progress
	runAFK  [][2]time.Time       // times away from the keyboard during it (not map time, version 1)
	lastRun string               // area ID and seed of the last run that ended
	lastDie map[string]time.Time // each character's last death in the run
	deaths  []death              // all of them
	speech  map[string]speech    // who talked in the run
	open    bool                 // a game session is open
	endgame bool                 // a map was entered: the time between maps counts by place (version 1)
	outK    string               // the place outside maps now: hideout, town, camp ("" = none)
	outAt   time.Time            // since when
	outside map[string]int64
	played  bool   // it generated an area
	reason  string // its last critical line, classified
}

// notPlaces are what the game writes where an area's name belongs, but is none: "(null)" and "(unknown)" while it loads,
// "Act 3" and "Atlas" when the player opens the world map (known from version 1).
var notPlaces = regexp.MustCompile(`^(\(.*|Act \d+|Atlas)?$`)

// Place tells whether the name the game wrote is an area's. If not, the player still is where they were.
func Place(name string) bool { return !notPlaces.MatchString(strings.TrimSpace(name)) }

// Feed takes one log event and returns what it completes.
func (t *Tracker) Feed(e Event) []Found {
	var out []Found
	if !t.last.IsZero() && !e.At.IsZero() && e.At.Sub(t.last) > MapGap {
		if t.run != nil {
			out = append(out, t.endRun(t.last)...) // the game was closed in between
		}
		t.leave(t.last)
	}
	switch e.Kind {
	case "session_start":
		t.leave(t.last)
		if f := t.endRun(t.last); f != nil {
			out = append(out, f...)
		}
		if t.open && t.played {
			out = append(out, Found{Kind: "crash", At: t.last, Area: t.area, Reason: t.reason})
		}
		t.open, t.played, t.reason = true, false, ""
	case "session_end":
		t.leave(e.At)
		out = append(out, t.endRun(e.At)...)
		t.open, t.played = false, false
	case "crit":
		if r := CrashReason(e.Text); r != "" {
			t.reason = r
		}
	case "area_name":
		if !Place(e.Area) {
			break
		}
		t.area = e.Area
		if t.run != nil && t.run.Area == "" {
			t.run.Area = e.Area
		}
	case "area_gen":
		t.played = true
		t.leave(e.At)
		out = append(out, t.endRun(e.At)...)
		if part, n, rank := Part(e.AreaID); rank >= EndgameRank {
			if rank > t.ActBest {
				if t.ActBest > 0 { // the very first known place is not news
					out = append(out, Found{Kind: "act", At: e.At, Part: part, N: n, Rank: rank, AreaID: e.AreaID})
				}
				t.ActBest = rank
			}
		} else if rank > t.CampBest {
			if t.ActBest > 0 {
				out = append(out, Found{Kind: "act", At: e.At, Part: part, N: n, Rank: rank, AreaID: e.AreaID})
			}
			t.CampBest = rank
			if t.ActBest < rank || t.ActBest >= EndgameRank {
				t.ActBest = rank // also back from 1000: the next map is the endgame reached anew
			}
		}
		if IsMap(e.AreaID) {
			t.endgame = true
		} else if t.endgame && !e.At.IsZero() {
			t.outK, t.outAt = placeKind(e.AreaID), e.At
		}
		if IsMap(e.AreaID) {
			t.run = &Found{Kind: "map", At: e.At, AreaID: e.AreaID, AreaLevel: e.AreaLevel, Seed: e.Seed}
			t.runAFK = nil
			t.run.Continued = e.Seed != "" && t.lastRun == e.AreaID+"/"+e.Seed // back from town into the same map
			t.lastDie, t.deaths, t.speech = map[string]time.Time{}, nil, nil
		}
	case "speak":
		if t.run != nil && bossName(e.Character) {
			if t.speech == nil {
				t.speech = map[string]speech{}
			}
			if s, ok := t.speech[e.Character]; ok || len(t.speech) < maxSpeakers {
				t.speech[e.Character] = speech{s.n + 1, e.At}
			}
		}
	case "death":
		if t.run != nil {
			if t.run.Died == nil {
				t.run.Died = map[string]int{}
			}
			t.run.Died[e.Character]++
			t.lastDie[e.Character] = e.At
			t.deaths = append(t.deaths, death{e.Character, e.At})
		}
	}
	if !e.At.IsZero() {
		t.last = e.At
	}
	return out
}

// AFK notes a time the player was away from the keyboard (from, to) during the map run in progress: it does not
// count as map time (version 1). Outside a map nothing is noted: town, hideout and stash are not map time anyway.
func (t *Tracker) AFK(from, to time.Time) {
	if t.run == nil || !to.After(from) {
		return
	}
	if n := len(t.runAFK); n > 0 && !from.After(t.runAFK[n-1][1]) { // goes on from the pause before
		if to.After(t.runAFK[n-1][1]) {
			t.runAFK[n-1][1] = to
		}
		return
	}
	t.runAFK = append(t.runAFK, [2]time.Time{from, to})
}

// Outside returns the seconds spent outside maps in the endgame since the last call, by place (hideout, town,
// camp), and starts counting afresh.
func (t *Tracker) Outside() map[string]int64 {
	o := t.outside
	t.outside = nil
	return o
}

// leave ends the stay outside maps at the given time.
func (t *Tracker) leave(at time.Time) {
	if t.outK != "" && at.After(t.outAt) {
		if t.outside == nil {
			t.outside = map[string]int64{}
		}
		t.outside[t.outK] += int64(at.Sub(t.outAt) / time.Second)
	}
	t.outK = ""
}

// placeKind is the kind of a place between maps (version 1's zoneKind): hideout, town, or camp for the rest.
func placeKind(areaID string) string {
	l := strings.ToLower(areaID)
	switch {
	case strings.Contains(l, "hideout"):
		return "hideout"
	case strings.Contains(l, "town"):
		return "town"
	}
	return "camp"
}

// Exit is called when the game process is gone: an open session without a clean end was a crash.
func (t *Tracker) Exit(at time.Time) []Found {
	t.leave(t.last)
	out := t.endRun(t.last)
	if t.open && t.played {
		out = append(out, Found{Kind: "crash", At: at, Area: t.area, Reason: t.reason})
	}
	t.open, t.played = false, false
	return out
}

// endRun finishes the map run in progress at the given time.
func (t *Tracker) endRun(at time.Time) []Found {
	r := t.run
	if r == nil {
		return nil
	}
	t.run = nil
	t.lastRun = r.AreaID + "/" + r.Seed
	if at.Before(r.At) {
		at = r.At
	}
	// Time away does not count (best times, fast maps): the part of each pause inside the run. A long pause leaves
	// the log silent, and the run then ends at its last line, so only what lies before the end is taken off.
	var away time.Duration
	for _, p := range t.runAFK {
		from, to := p[0], p[1]
		if from.Before(r.At) {
			from = r.At
		}
		if to.After(at) {
			to = at
		}
		if to.After(from) {
			away += to.Sub(from)
		}
	}
	t.runAFK = nil
	r.Seconds = max(1, int((at.Sub(r.At) - away).Seconds()))
	for _, name := range slices.Sorted(maps.Keys(t.lastDie)) {
		if die := t.lastDie[name]; !die.IsZero() && at.Sub(die) <= LostAfter {
			r.LostBy = append(r.LostBy, name)
		}
	}
	r.Boss, r.BossDied = t.boss()
	return []Found{*r}
}

type death struct {
	who string
	at  time.Time
}

type speech struct {
	n    int
	last time.Time
}

const (
	maxSpeakers = 50
	bossLines   = 2 // who says less is no boss
	// Dying this long before or after the boss's last words means it won (version 1).
	bossFell = 5 * time.Second
	bossWon  = 30 * time.Second
)

// bossName leaves out who talks in maps without being the boss of one (version 1).
func bossName(name string) bool {
	return name != "" && !strings.EqualFold(name, "The King in the Mists")
}

// boss is who talked most in the run that ends, the last one on a tie, and who died to it.
func (t *Tracker) boss() (name string, died []string) {
	var b speech
	for _, who := range slices.Sorted(maps.Keys(t.speech)) {
		if s := t.speech[who]; s.n >= bossLines && (s.n > b.n || s.n == b.n && s.last.After(b.last)) {
			name, b = who, s
		}
	}
	if name == "" {
		return "", nil
	}
	for _, d := range t.deaths {
		if d.at.Sub(b.last) >= -bossFell && d.at.Sub(b.last) <= bossWon && !slices.Contains(died, d.who) {
			died = append(died, d.who)
		}
	}
	return name, died
}

// CrashReason classifies a critical log line as version 1 did ("" when the line is not a critical one).
func CrashReason(line string) string {
	if !strings.Contains(line, "[CRIT") && !strings.Contains(line, "[EXCEPTION]") && !strings.Contains(line, "Deadlock detected") {
		return ""
	}
	l := strings.ToLower(line)
	switch {
	case strings.Contains(l, "desync"):
		return "desync"
	case strings.Contains(l, "deadlock"):
		return "hang"
	case strings.Contains(l, "bad allocation"), strings.Contains(l, "out of memory"):
		return "memory"
	case strings.Contains(l, "swapchain"), strings.Contains(l, "vulkan"), strings.Contains(l, "d3d12"),
		strings.Contains(l, "pipeline"), strings.Contains(l, "gpu"), strings.Contains(l, "shader"):
		return "graphics"
	case strings.Contains(l, "file not found"):
		return "file"
	}
	return "error"
}

// Tier is the waystone tier of a map's area level (version 1: above 80 "16+").
func Tier(areaLevel int) int {
	if areaLevel > 80 {
		return 16
	}
	return max(1, areaLevel-64)
}
