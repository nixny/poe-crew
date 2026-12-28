// Package crewstate is the one place that turns a player's game events into numbers and cards. A crew with a server
// and a crew without one (package p2p) use it the same way, so both show the same statistics and decide the same
// cards:
//
//   - the server keeps the state (Player, Character, Crew) in its data file and applies each new event once;
//   - an app without a server keeps only the signed events and applies all of them again, in time order, whenever
//     it needs the numbers (a replay). The cards a replay meets were decided back then by the player's own app and
//     travel inside the event; a replay only takes over what they changed (which roast lines were heard, which
//     playlist a streak plays, which songs played last).
//
// Everything a replay needs comes from the events themselves, so every copy with the same events shows the same.
// The JSON names of the stored types are those of the server's data file: changing one breaks existing data.
package crewstate

import (
	"maps"
	"slices"
	"strings"

	"poecrew/triggers"
)

// Player is what the game log told about one player, kept from one event to the next.
type Player struct {
	LastArea       string   `json:"last_area,omitempty"`        // where the player last was in the game
	LastAreaID     string   `json:"last_area_id,omitempty"`     // the game's id of that area (says which act)
	LastChar       string   `json:"last_char,omitempty"`        // own character last seen in the log
	CharSure       bool     `json:"char_sure,omitempty"`        // it plays right now: not back at the choice of characters since
	DeathsTold     int      `json:"deaths_told,omitempty"`      // the game's answer to /deaths, until it is sure whose it is (told)
	DeathsToldAt   int64    `json:"deaths_told_at,omitempty"`   // when it answered
	PlayedTold     int64    `json:"played_told,omitempty"`      // likewise to /played, in seconds
	StreakN        int      `json:"streak_n,omitempty"`         // current death streak (package triggers)
	StreakAt       int64    `json:"streak_at,omitempty"`        // time of its last death
	StreakList     bool     `json:"streak_list,omitempty"`      // its announcer playlist came up (rolled at its 2nd death)
	StreakListName string   `json:"streak_list_name,omitempty"` // which playlist it plays
	ActBest        int      `json:"act_best,omitempty"`         // furthest place in the campaign (package gameplay: rank)
	ActNow         int      `json:"act_now,omitempty"`          // where in it they were before the last area (rank): see Place
	Ascended       []string `json:"ascended,omitempty"`         // ascendancy classes reached
	Maps           MapStats `json:"maps,omitempty"`             // endgame map runs
	LastRun        *LastRun `json:"last_run,omitempty"`         // the latest of them, for when the player goes back into that map
	CrashAt        int64    `json:"crash_at,omitempty"`         // last crash and the crash streak (15 minutes)
	CrashN         int      `json:"crash_n,omitempty"`
	// For the titles (package titles): numbers version 1 counted, and when each title was first reached (negative:
	// at the latest then, as version 1 kept it for titles from before it recorded them).
	Titles       map[string]int64 `json:"titles,omitempty"`
	TitleChosen  string           `json:"title_chosen,omitempty"`  // the title the player picked to show (else the rarest)
	StreakBest   int              `json:"streak_best,omitempty"`   // longest death streak
	AreaDeaths   map[string]int   `json:"area_deaths,omitempty"`   // deaths per area (at most maxAreas areas)
	Crashes      int              `json:"crashes,omitempty"`       // all crashes
	CrashReasons map[string]int   `json:"crash_reasons,omitempty"` // per reason (package gameplay: CrashReason)
	CrashHour    []int64          `json:"crash_hour,omitempty"`    // crash times of the last hour
	CrashHourMax int              `json:"crash_hour_max,omitempty"`
	CrashParts   map[string]int   `json:"crash_parts,omitempty"`  // crashes in the campaign and the endgame
	FunGot       []string         `json:"fun_got,omitempty"`      // sorts of random fun sounds they got
	StreakLists  int              `json:"streak_lists,omitempty"` // death streaks with an announcer playlist
	ListsGot     []string         `json:"lists_got,omitempty"`    // which ones
	AllLists     bool             `json:"all_lists,omitempty"`    // all the crew had
	MapLists     int              `json:"map_lists,omitempty"`    // clean map streaks with a playlist
	// Playing together (together.go). Seen: when their newest event happened; In: where they are now; ActStay: the last
	// instance they were in per act; Together: seconds with each other player; Helped: others' act bosses.
	Seen     int64            `json:"seen,omitempty"`
	In       Stay             `json:"in,omitzero"`
	ActStay  map[int]Stay     `json:"act_stay,omitempty"`
	Together map[string]int64 `json:"together,omitempty"`
	Bosses   map[int]Boss     `json:"bosses,omitempty"` // per act
	Helped   int              `json:"helped,omitempty"`
	// Counters the app reports ("counters" events, version 1\'s companion names): play_s, afk_s, afk_max_s, …
	Counters map[string]int64 `json:"counters,omitempty"`
}

// MapStats sums up a player's endgame map runs.
type MapStats struct {
	Total     int      `json:"total,omitempty"`
	Secs      int      `json:"secs,omitempty"`       // in all of them together (kept since 24.12.)
	Bosses    int      `json:"bosses,omitempty"`     // runs with their boss beaten, as far as the game log tells
	Clean     int      `json:"clean,omitempty"`      // runs without dying in a row, up to now
	CleanRuns int      `json:"clean_runs,omitempty"` // all runs without dying (and not lost)
	Deaths    int      `json:"deaths,omitempty"`
	FastRuns  int      `json:"fast_runs,omitempty"` // runs that count for speed (≥ 60 s, no death, not lost)
	FastSecs  int      `json:"fast_secs,omitempty"`
	ListName  string   `json:"list_name,omitempty"` // the map playlist the current clean streak plays
	BestTier  int      `json:"best_tier,omitempty"`
	Uniques   []string `json:"uniques,omitempty"` // unique maps played
	// For the titles: the longest streaks, lost runs, the fastest clean run, the longest run, the most area levels
	// above the character in a clean run.
	CleanBest int `json:"clean_best,omitempty"`
	DeathN    int `json:"death_n,omitempty"` // runs with a death in a row, up to now
	DeathBest int `json:"death_best,omitempty"`
	Lost      int `json:"lost,omitempty"`
	LostN     int `json:"lost_n,omitempty"`
	LostBest  int `json:"lost_best,omitempty"`
	Fastest   int `json:"fastest,omitempty"`
	Slowest   int `json:"slowest,omitempty"`
	AheadBest int `json:"ahead_best,omitempty"`
}

// LastRun is a player's latest map run and the numbers as they were without it. Whoever goes back into the same map goes
// on with the same run: it is taken out and counted again as a whole (Game.goOn). Never changed, only replaced.
type LastRun struct {
	AreaID string   `json:"id"`
	Seed   string   `json:"seed,omitempty"`
	Rec    RunRec   `json:"rec"` // as it is counted now
	Before MapStats `json:"before"`
	Best   int      `json:"best,omitempty"` // the crew's best time on this map without it, and whose
	BestBy string   `json:"best_by,omitempty"`
}

// Character is one in-game character of a player: what the player set in the profile and what the game log told.
type Character struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Main     bool   `json:"main,omitempty"`
	Hidden   bool   `json:"hidden,omitempty"`
	BuildURL string `json:"build_url,omitempty"`
	Char
}

// Char is what the game log tells about a character.
type Char struct {
	Class  string `json:"class,omitempty"`
	Level  int    `json:"level,omitempty"`
	Deaths int    `json:"deaths,omitempty"`
	// History for the comparison page: when each level was first reached (index = level-1, 0 = before it was
	// recorded), deaths per part of the game (GamePart), play time from /played.
	LevelAt  []int64        `json:"level_at,omitempty"`
	DeathsBy map[string]int `json:"deaths_by,omitempty"`
	Played   int64          `json:"played,omitempty"`
	// DeathsWhole: Deaths went by the game's own number once (/deaths), so none from before is missing in it.
	// WholeAt: when that was, 0 if not known (from before 28.12.).
	DeathsWhole bool  `json:"deaths_whole,omitempty"`
	WholeAt     int64 `json:"whole_at,omitempty"`
}

// Crew is what the crew as a whole remembers between events.
type Crew struct {
	RoastsUsed []int              `json:"roasts_used,omitempty"` // roast lines heard, in order (package triggers: in turn)
	MapBest    map[string]int     `json:"map_best,omitempty"`    // the crew's best time per map (≥ 60 s, no death, not lost)
	MapBestBy  map[string]string  `json:"map_best_by,omitempty"` // who holds each best time (player ID)
	Miles      []string           `json:"miles,omitempty"`       // endgame milestones the crew already had (package triggers)
	Pick       triggers.PickState `json:"pick,omitempty"`        // songs played last, fun sorts used (package triggers)
	History    History            `json:"history,omitempty"`     // deaths, runs, campaign, crowns, milestones with times
	Stays      map[string][]Stay  `json:"stays,omitempty"`       // per instance: who was there in the last day (together.go)
	StaysCut   int64              `json:"stays_cut,omitempty"`   // when the older ones went
}

// FeedItem is one entry of a crew's history: what happened, and the cards the crew saw and heard for it.
type FeedItem struct {
	At        int64  `json:"at"`
	Account   string `json:"account"` // the player's ID
	Character string `json:"character"`
	Kind      string `json:"kind"` // death, level, act, map, crash (test: a sound tried on the media page)
	Level     int    `json:"level,omitempty"`
	Class     string `json:"class,omitempty"`
	Area      string `json:"area,omitempty"`
	// Cards: the player's card and, e.g. when the crew passes a multiple of 250 deaths, the crew card. None: no
	// card (e.g. level 23), the entry is history only.
	Cards []triggers.Card `json:"cards,omitempty"`
	// News is what was new with it, for the list of messages: all of it, while the overlay shows only a few cards.
	News []News `json:"news,omitempty"`
}

// News is one new thing of a history entry.
type News struct {
	// title (ID; several at once are several), overtook (Who: the players passed), ascend (ID: the class), tier (N: the
	// player's new highest waystone tier), unique (first run of this unique map), best (N: seconds, the crew's best time on
	// the map; Was: the one before), clean (N: runs in a row without dying, every 25), lost,
	// boss (ID: the map's boss, beaten), mile (ID: a milestone of the crew in
	// the endgame), crew (N: deaths of the crew, every 250).
	Kind string   `json:"k"`
	ID   string   `json:"id,omitempty"`
	N    int      `json:"n,omitempty"`
	Was  int      `json:"was,omitempty"`
	Who  []string `json:"who,omitempty"`
}

// Forget takes a player out of another one's entry: their account was deleted, and the cards of the others name them
// (overtaken, a crown or a best time that was theirs).
func (f *FeedItem) Forget(id, name string) {
	without := func(names string) string {
		return strings.Join(slices.DeleteFunc(strings.Split(names, ", "), func(n string) bool { return n == name }), ", ")
	}
	cards := []triggers.Card{}
	for _, c := range f.Cards {
		if c.For == id {
			continue
		}
		c.With = without(c.With)
		switch c.Msg {
		case "overtook", "crown", "crown_tie": // Area: the names of the others
			if c.Area = without(c.Area); c.Area == "" {
				continue
			}
		}
		cards = append(cards, c)
	}
	f.Cards = cards
	news := []News{}
	for _, n := range f.News {
		n.Who = slices.DeleteFunc(slices.Clone(n.Who), func(w string) bool { return w == id })
		if n.Kind == "overtook" && len(n.Who) == 0 { // nobody left to name
			continue
		}
		news = append(news, n)
	}
	f.News = news
}

// Member is one player of the crew as the rules see them. The pointers lead into the caller's own data, so applying
// an event changes it there.
type Member struct {
	ID    string
	Name  string
	P     *Player
	Chars []*Character
	// Gone: no longer in the crew (crew without a server: removed). Their deaths still count for the crew's total,
	// nothing else does.
	Gone bool
	// Unclaimed: taken over from version 1 and not claimed by its player yet; does not hold up "all in the endgame".
	Unclaimed bool
	// Suggested: characters the game log named that the player does not list (suggest).
	Suggested []*Character
}

// Char finds one of the member's characters by name (case does not matter).
func (m *Member) Char(name string) *Character {
	for _, ch := range m.Chars {
		if strings.EqualFold(ch.Name, name) {
			return ch
		}
	}
	return nil
}

// maxSuggested is how many characters are suggested at most, the latest ones.
const maxSuggested = 10

// suggest notes a level-up or death of a character the player does not list. The game log also has those of whoever plays
// with them, and nothing in a line says whose it is. So it counts for nobody until the player says that the character is
// theirs (nixny, 23.12.: always asked, never added by itself). What it did since its first level-up here is kept with
// it, so nothing is lost by then. A death alone suggests nobody.
func (m *Member) suggest(name string, e Event, at int64, areaID string) {
	i := slices.IndexFunc(m.Suggested, func(ch *Character) bool { return strings.EqualFold(ch.Name, name) })
	if i < 0 {
		if e.Kind != "level" || name == "" {
			return
		}
		if i = len(m.Suggested); i == maxSuggested {
			m.Suggested, i = slices.Delete(m.Suggested, 0, 1), i-1
		}
		m.Suggested = append(m.Suggested, &Character{ID: name, Name: name})
	}
	m.Suggested[i].note(e, at, areaID)
}

// SuggestedTo are the characters to ask the player about, the latest found first: not those another player of the crew lists.
func (g *Game) SuggestedTo(m *Member) []*Character {
	out := []*Character{}
	for _, ch := range slices.Backward(m.Suggested) {
		if !slices.ContainsFunc(g.Members, func(o *Member) bool { return o.Char(ch.Name) != nil }) {
			out = append(out, ch)
		}
	}
	return out
}

// Deaths counts the deaths of all the member's characters.
func (m *Member) Deaths() int {
	n := 0
	for _, ch := range m.Chars {
		n += ch.Deaths
	}
	return n
}

// Game is a crew at the moment of an event: its state, its players and its files.
type Game struct {
	Crew    *Crew // nil: the player is in no crew; only their own numbers change
	Members []*Member
	Files   []triggers.File   // the crew's released files (for the cards' sounds, songs and GIFs)
	Lines   *triggers.LineSet // the crew's choice of lines (nil: version 1's)
	Solo    bool              // solo mode: the crew is only the place where the player's numbers are; no card speaks of it
	Rand    triggers.Rand     // nil: real random numbers
}

// Member returns the player with this ID, or nil.
func (g *Game) Member(id string) *Member {
	for _, m := range g.Members {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// clip trims s and cuts it to n characters (as the server does with everything it gets).
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// Clone returns a copy of the game whose state can change without touching g (to decide an event on a kept
// replay). Files are shared: nothing changes them.
func (g *Game) Clone() *Game {
	c := *g
	if g.Crew != nil {
		cr := *g.Crew
		cr.RoastsUsed = slices.Clone(cr.RoastsUsed)
		cr.MapBest = maps.Clone(cr.MapBest)
		cr.MapBestBy = maps.Clone(cr.MapBestBy)
		cr.Miles = slices.Clone(cr.Miles)
		h := &cr.History
		h.Deaths, h.Runs, h.Acts = slices.Clone(h.Deaths), slices.Clone(h.Runs), slices.Clone(h.Acts)
		h.Crowns, h.Miles = slices.Clone(h.Crowns), slices.Clone(h.Miles)
		cr.Stays = maps.Clone(cr.Stays)
		cr.Pick.FunUsed = slices.Clone(cr.Pick.FunUsed)
		if cr.Pick.SongLast != nil {
			sl := make(map[string][]string, len(cr.Pick.SongLast))
			for k, v := range cr.Pick.SongLast {
				sl[k] = slices.Clone(v)
			}
			cr.Pick.SongLast = sl
		}
		c.Crew = &cr
	}
	c.Members = make([]*Member, len(g.Members))
	for i, m := range g.Members {
		mc := *m
		p := *m.P
		p.Ascended = slices.Clone(p.Ascended)
		p.Maps.Uniques = slices.Clone(p.Maps.Uniques)
		p.Titles = maps.Clone(p.Titles)
		p.AreaDeaths = maps.Clone(p.AreaDeaths)
		p.CrashReasons = maps.Clone(p.CrashReasons)
		p.CrashHour = slices.Clone(p.CrashHour)
		p.Counters = maps.Clone(p.Counters)
		p.CrashParts = maps.Clone(p.CrashParts)
		p.FunGot, p.ListsGot = slices.Clone(p.FunGot), slices.Clone(p.ListsGot)
		p.cloneTogether()
		mc.P = &p
		mc.Chars, mc.Suggested = CloneChars(m.Chars), CloneChars(m.Suggested)
		c.Members[i] = &mc
	}
	return &c
}

// CloneChars copies characters, for a reader who goes on while the game changes them.
func CloneChars(chars []*Character) []*Character {
	out := make([]*Character, len(chars))
	for i, ch := range chars {
		c := *ch
		c.LevelAt = slices.Clone(c.LevelAt)
		c.DeathsBy = maps.Clone(c.DeathsBy)
		out[i] = &c
	}
	return out
}
