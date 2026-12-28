// Lines of the game log from before the app was there ("read the log again", nixny, 28.12.): the app reads the whole
// log once more and sends the deaths and level-ups of the player's characters in it, as often as the player likes.
// Package crewstate counts them quietly (Game.Past). Here is what keeps a line from counting twice: which ones were
// counted, per character, live or from an earlier reading.
package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"poecrew/crewstate"
)

// CharLines is what of the game log is in a character's numbers. It goes with them: a character taken out of the profile
// starts anew, and a new reading of the log brings everything back.
type CharLines struct {
	// Marks are the lines counted, markLen characters of each mark (app/core: LineMark).
	Marks string `json:"m,omitempty"`
	// Deaths and level-ups between From and To were counted without a mark (by an app until test.11, or by version 1).
	From int64 `json:"f,omitempty"`
	To   int64 `json:"t,omitempty"`
}

const (
	markLen     = 8      // 48 bits: enough to tell one character's lines apart
	maxMarks    = 10_000 // lines per character: nobody dies that often
	maxPast     = 500    // lines in one request
	unmarkedLag = 120    // seconds: a line counted without its mark was written up to so long before it arrived
)

var lineMark = regexp.MustCompile(`^[A-Za-z0-9_-]{12}$`)

func (l *CharLines) has(mark string) bool {
	for i := 0; i+markLen <= len(l.Marks); i += markLen {
		if l.Marks[i:i+markLen] == mark[:markLen] {
			return true
		}
	}
	return false
}

func (l *CharLines) add(mark string) { l.Marks += mark[:markLen] }

// unmarked notes that what happened between these times is counted, without marks.
func (l *CharLines) unmarked(from, to int64) {
	if l.To == 0 || from < l.From {
		l.From = from
	}
	l.To = max(l.To, to)
}

func (l *CharLines) covers(at int64) bool { return l.To > 0 && at >= l.From-unmarkedLag && at <= l.To }

// linesOf is what was counted for the character of this name.
func (a *Account) linesOf(name string) *CharLines {
	if a.Lines == nil {
		a.Lines = map[string]*CharLines{}
	}
	key := strings.ToLower(clip(name, 32))
	if a.Lines[key] == nil {
		a.Lines[key] = &CharLines{}
	}
	return a.Lines[key]
}

// knownLine tells whether a live event comes from a line that was counted already: the app read it again.
func (a *Account) knownLine(e appEvent) bool {
	if !lineMark.MatchString(e.Line) {
		return false
	}
	l := a.Lines[strings.ToLower(clip(e.Character, 32))]
	return l != nil && l.has(e.Line)
}

// noteLine remembers a death or level-up that was just counted, also for a character that is only suggested so far.
func (a *Account) noteLine(e appEvent, at int64) {
	suggested := false
	for _, ch := range a.Suggested {
		suggested = suggested || strings.EqualFold(ch.Name, clip(e.Character, 32))
	}
	if !suggested && a.character(clip(e.Character, 32)) == nil {
		return // it counted for nobody
	}
	l := a.linesOf(e.Character)
	if lineMark.MatchString(e.Line) && len(l.Marks) < maxMarks*markLen {
		l.add(e.Line)
	} else {
		l.unmarked(at, at)
	}
	if len(a.Lines) > len(a.Characters)+len(a.Suggested) { // of suggestions that made room for newer ones
		keep := map[string]*CharLines{}
		for _, list := range [][]*Character{a.Characters, a.Suggested} {
			for _, ch := range list {
				if l := a.Lines[strings.ToLower(ch.Name)]; l != nil {
					keep[strings.ToLower(ch.Name)] = l
				}
			}
		}
		a.Lines = keep
	}
}

// renameLines: the numbers of a character that got another name stay, and so does what is in them.
func (a *Account) renameLines(names map[string]string) {
	moved := map[string]*CharLines{}
	for from, to := range names {
		if l := a.Lines[from]; l != nil {
			moved[to] = l
		}
		delete(a.Lines, from)
	}
	for to, l := range moved {
		a.Lines[to] = l
	}
}

// settleLines: what an account from before 28.12. has was counted without marks.
func (a *Account) settleLines(now int64) {
	if a.Lines != nil || a.EventEpoch == "" && a.V1 == nil {
		return
	}
	a.Lines = map[string]*CharLines{}
	from := a.Created
	if a.V1 != nil {
		from = 1
	}
	for _, list := range [][]*Character{a.Characters, a.Suggested} {
		for _, ch := range list {
			if ch.Deaths > 0 || len(ch.LevelAt) > 0 {
				a.linesOf(ch.Name).unmarked(from, now)
			}
			if ch.DeathsWhole && ch.WholeAt == 0 { // when the game answered was not kept
				ch.WholeAt = now
			}
		}
	}
}

// handlePast counts a part of the log that was read again. The parts may come in any order and more than once; the answer
// says what was new in this one.
func (s *Server) handlePast(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Now    int64      `json:"now"` // the app's clock at sending (handleEvents)
		Events []appEvent `json:"events"`
	}
	if s.soloKey == "" && !s.rl.allow("past|"+c.acc.ID, 300, 5*time.Minute) {
		return errTooMany
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Events) > maxPast || in.Now <= 0 {
		return errBadInput
	}
	a, now := c.acc, s.now().Unix()
	cr := s.st.crewOf(a)
	if cr != nil && (cr.DeletedAt != 0 || cr.Blocked) { // as in handleEvents
		cr = nil
	}
	var lines []crewstate.Past
	for _, e := range in.Events {
		if e.Kind != "death" && e.Kind != "level" || e.At <= 0 || !lineMark.MatchString(e.Line) || a.character(clip(e.Character, 32)) == nil {
			continue
		}
		l, at := a.linesOf(e.Character), min(e.At+now-in.Now, now)
		if l.covers(at) || l.has(e.Line) || len(l.Marks) >= maxMarks*markLen {
			continue
		}
		l.add(e.Line)
		lines = append(lines, crewstate.Past{Kind: e.Kind, Character: e.Character, Class: e.Class, Level: e.Level,
			AreaID: e.AreaID, Area: e.Area, At: at})
	}
	deaths, levels := 0, 0
	if len(lines) > 0 {
		g := s.game(cr, a)
		deaths, levels = g.Past(g.Member(a.ID), lines, now)
		if cr != nil {
			cr.Edits++ // open pages show the new numbers (crewRev)
		}
		s.dirty = true
		s.saveSoon()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deaths": deaths, "levels": levels})
	return nil
}
