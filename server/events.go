// Game events from the app: the lines the app recognised in the game log (app/core/gamelog.go).
//
// What the server does with them:
//   - the numbers and the cards come from package crewstate, the same rules a crew without a server replays
//     (levels, deaths, streaks, acts, map runs, crashes, best times, milestones, the crew's files for the cards);
//   - only the caller's own characters count: names the account does not list are suggested to the player, in solo mode
//     too (crewstate: suggest);
//   - any game activity counts as "the crew plays" for the cleanup;
//   - the crew's history keeps its latest 200 entries (overlay, OBS, dashboard).
//
// Events are numbered by the app (seq, together with a random epoch per installation), so a batch that is sent
// twice after a network error is not counted twice, also when another PC of the player reported in between.
//
// An event that waited (the app was started after playing, or could not reach the server) says when it happened. It
// counts at that time: deaths hours apart are no streak, and nobody hears of yesterday's as if it was now.
package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"poecrew/crewstate"
	"poecrew/media"
	"poecrew/triggers"
)

// FeedItem is one entry of a crew's feed, with the cards the crew saw and heard for it (package crewstate).
type FeedItem = crewstate.FeedItem

const feedMax = crewstate.FeedMax

func (s *Server) eventRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v2/app/events", s.wrapMax(auth, maxEvents, s.handleEvents))
	mux.HandleFunc("POST /api/v2/app/events/history", s.wrapMax(auth, maxEvents, s.handlePast)) // past.go
	mux.HandleFunc("GET /api/v2/crew/feed", s.wrap(inCrew, s.handleFeed))
	mux.HandleFunc("GET /api/v2/crew/stats", s.wrap(inCrew, s.handleStats))
	mux.HandleFunc("GET /api/v2/crew/maps", s.wrap(inCrew, s.handleMaps))
}

// EventCount is how far the events of one installation of the app were counted.
type EventCount struct {
	Epoch string `json:"e"`
	Seq   int64  `json:"n"`
}

const eventPastMax = 4

// eventLate: an event younger than this (seconds) counts at the time it arrives, so what happens live has one clock,
// the server's.
const eventLate = 60

// installation goes on counting the events of another installation of the app, where it was if it is remembered.
func (a *Account) installation(epoch string) {
	if a.EventEpoch != "" {
		a.EventPast = append(a.EventPast, EventCount{a.EventEpoch, a.EventSeq})
	}
	a.EventEpoch, a.EventSeq = epoch, 0
	a.EventPast = slices.DeleteFunc(a.EventPast, func(c EventCount) bool {
		if c.Epoch == epoch {
			a.EventSeq = c.Seq
		}
		return c.Epoch == epoch
	})
	if n := len(a.EventPast) - eventPastMax; n > 0 {
		a.EventPast = slices.Delete(a.EventPast, 0, n)
	}
}

type appEvent struct {
	Seq       int64          `json:"seq"`
	At        int64          `json:"at"` // when it happened, by the app's clock (compared with "now" of the same message); 0: now
	Kind      string         `json:"kind"`
	Line      string         `json:"line"` // the mark of the log line (past.go); none from apps until test.11
	Character string         `json:"character"`
	Class     string         `json:"class"`
	Level     int            `json:"level"`
	AreaID    string         `json:"area_id"`
	AreaLevel int            `json:"area_level"`
	Area      string         `json:"area"`
	Value     int64          `json:"value"` // played: seconds; deaths: the game's number; map: the run's seconds
	Part      string         `json:"part"`  // act (found by the app, package gameplay)
	N         int            `json:"n"`
	Seed      string         `json:"seed"`
	Deaths    int            `json:"deaths"` // map: deaths and lost of the player, from apps before died and lost_by (crewstate.Event)
	Lost      bool           `json:"lost"`
	Died      map[string]int `json:"died"`
	LostBy    []string       `json:"lost_by"`
	Boss      string         `json:"boss"` // map: crewstate.Event
	BossDied  []string       `json:"boss_died"`
	Continued bool           `json:"continued"`
	Reason    string         `json:"reason"` // crash
	// counters: grown since the app's last report, and highest values (package crewstate: count)
	Add map[string]int64 `json:"add"`
	Max map[string]int64 `json:"max"`
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Epoch  string     `json:"epoch"`
		Now    int64      `json:"now"` // the app's clock at sending: only the difference counts, it may be wrong
		Events []appEvent `json:"events"`
	}
	// The app reports every ten seconds and what is urgent at once: this is far more, and still too little to keep the
	// server busy.
	if s.soloKey == "" && !s.rl.allow("events|"+c.acc.ID, 300, 5*time.Minute) {
		return errTooMany
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&in); err != nil || len(in.Events) > 1000 || in.Epoch == "" || len(in.Epoch) > 40 {
		return errBadInput
	}
	a := c.acc
	if a.Lines == nil {
		a.Lines = map[string]*CharLines{} // from the first event on every line is noted (settleLines)
	}
	if a.EventEpoch != in.Epoch { // new installation, reset settings or another PC
		a.installation(in.Epoch)
	}
	now := s.now().Unix()
	cr := s.st.crewOf(a)
	if cr != nil && cr.DeletedAt != 0 {
		cr = nil
	}
	// A crew the operator blocked collects nothing (feed, crew numbers), as if the player had no crew: their own
	// numbers still count. Playing still keeps it alive, so blocking alone never lets it expire.
	counts := cr
	if cr != nil && cr.Blocked {
		counts = nil
	}
	accepted, keep := 0, false
	var g *crewstate.Game // the crew as the rules see it, made once for the batch
	for _, e := range in.Events {
		if e.Seq <= a.EventSeq {
			continue // already counted
		}
		a.EventSeq = e.Seq
		accepted++
		switch e.Kind {
		case "death", "level", "act", "map", "crash", "deaths", "played", "login":
			keep = true
		}
		at := now
		if late := in.Now - e.At; e.At > 0 && late > eventLate {
			at = max(now-late, a.Created)
		}
		at = min(max(at, a.EventAt), now)
		a.EventAt = at
		if cr != nil {
			cr.LastPlayed = now
		}
		if e.Kind == "level" || e.Kind == "death" {
			if _, ok := cleanName(e.Character, 32); !ok || a.knownLine(e) {
				continue
			}
		}
		if g == nil {
			g = s.game(counts, a)
		}
		m := g.Member(a.ID)
		it := g.Apply(m, e.event(), at, true, nil)
		a.Suggested = m.Suggested
		if e.Kind == "level" || e.Kind == "death" {
			a.noteLine(e, at)
		}
		if it != nil && counts != nil {
			i := len(counts.Feed)
			for i > 0 && counts.Feed[i-1].At > it.At { // a late one goes where it belongs
				i--
			}
			counts.Feed = slices.Insert(counts.Feed, i, *it)
			if len(counts.Feed) > feedMax {
				counts.Feed = counts.Feed[len(counts.Feed)-feedMax:]
			}
		}
	}
	if keep { // the app does not send again what was accepted: it has to outlive a power cut from here on
		s.dirty = true
		s.saveSoon()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accepted": accepted, "seq": a.EventSeq})
	return nil
}

// event is the app's event as the rules take it (package crewstate).
func (e appEvent) event() crewstate.Event {
	return crewstate.Event{Kind: e.Kind, Character: e.Character, Class: e.Class, Level: e.Level, AreaID: e.AreaID,
		AreaLevel: e.AreaLevel, Area: e.Area, Value: e.Value, Part: e.Part, N: e.N, Deaths: e.Deaths, Lost: e.Lost,
		Died: e.Died, LostBy: e.LostBy, Boss: e.Boss, BossDied: e.BossDied, Continued: e.Continued, Reason: e.Reason,
		Seed: e.Seed, Add: e.Add, Max: e.Max}
}

// game returns the crew as the rules see it (package crewstate): its members with their characters, its released
// files. Without a crew (cr nil) only the account a, whose own numbers still count.
func (s *Server) game(cr *Crew, a *Account) *crewstate.Game {
	g := &crewstate.Game{Solo: s.soloKey != ""}
	add := func(a *Account) {
		if a == nil {
			return
		}
		g.Members = append(g.Members, &crewstate.Member{ID: a.ID, Name: a.Name, P: &a.Player, Chars: a.Characters,
			Unclaimed: a.unclaimed(), Suggested: a.Suggested})
	}
	if cr == nil {
		add(a)
		return g
	}
	g.Crew, g.Lines = &cr.Crew, &cr.Lines
	if cr.StdOff.Has(media.StdLines) {
		g.Lines = cr.Lines.OwnOnly()
	}
	ids := make([]string, 0, len(cr.Members))
	for id := range cr.Members {
		if s.st.Accounts[id] != nil {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		add(s.st.Accounts[id])
	}
	for _, m := range s.st.Media {
		if m.CrewID == cr.ID && !m.Blocked {
			g.Files = append(g.Files, triggers.File{Sum: m.Hash, Name: m.Name, List: m.Slot, Created: m.Created})
		}
	}
	g.Files = append(g.Files, crewstate.GiphyFiles(cr.Giphy)...)
	g.Files = append(g.Files, crewstate.StdFiles(cr.Std, cr.StdOff)...)
	return g
}

// character finds one of the account's characters by name (case does not matter).
func (a *Account) character(name string) *Character {
	for _, ch := range a.Characters {
		if strings.EqualFold(ch.Name, name) {
			return ch
		}
	}
	return nil
}

// handleFeed returns the crew's latest events with display names. Used by the overlay and OBS later.
func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr := s.st.crewOf(c.acc)
	type item struct {
		FeedItem
		Name string `json:"name"`
	}
	out := []item{}
	only := r.URL.Query().Get("account") // one player's entries (profile: "Zuletzt passiert")
	for _, f := range cr.Feed {
		if only != "" && f.Account != only {
			continue
		}
		n := ""
		if a := s.st.Accounts[f.Account]; a != nil {
			n = a.Name
		}
		if f, ok := f.For(c.acc.ID); ok {
			out = append(out, item{f, n})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"feed": out, "rev": s.crewRev(cr), "std_off": cr.StdOff.List(), "no_standard": cr.StdOff.All(),
		"levels": true}) // hidden characters' levels are left out (crewstate); the app shows a death's only then
	return nil
}
