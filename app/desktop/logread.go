package main

// Reading the game log again.
//
// The app follows the log from the moment it is set up; what the game wrote before, it never saw. nixny, 28.12.: "der
// log ist ja immer da … macht es nicht mehr sin einen button der heisst log neu einlesen? und während das passiert so
// ein warte icon", and "jedes mal das spiel startet oder die einrichtung beendet, wird der log einmal gelesen".
//
// A second reader goes through the file from its beginning, in pieces, beside the one that follows the game. It takes
// only what the crew's rules want from the past (the infrastructure session): the deaths and level-ups of the
// characters the player has in the profile, each with its line's mark and time, a death with the area it happened in.
// Other players' lines, areas by themselves, the game's answers to /deaths and /played stay where they are. The crew
// counts what it does not have yet and shows nothing for it: no card, no sound. Reading twice adds nothing twice.
//
// When the setup ends, the page asks for a reading with its "done" (design §145: the player sees it happen). While the
// game runs the app reads by itself, but only if the log was never read for this file, this crew and these characters
// (Settings.LogReadFor): a usual start costs nothing, and who closed the window before "done" is caught up. The
// button always reads.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/gameplay"
)

const (
	historyMax   = 500                   // events in one batch (the server and the crew without one take that many)
	logReadPause = 10 * time.Millisecond // between two pieces of the file: the game keeps its share of the PC
	logReadRetry = 10 * time.Minute      // by itself, after a reading that failed
)

// logReadLead is how long a reading waits before it begins, so that the reader that follows the game has seen every line
// that is in the file by then. A variable for the tests.
var logReadLead = 1500 * time.Millisecond

// logReadSoonWait is how long the app waits after a character was added before it reads: who adds three in a row gets
// one reading. A variable for the tests.
var logReadSoonWait = 4 * time.Second

// logReadState is what the page shows (st.log_read, design §144): busy with the bytes done and to do while it reads,
// then when the last reading ended and what it added, or why it failed.
type logReadState struct {
	Busy   bool   `json:"busy,omitempty"`
	Done   int64  `json:"done"` // always there: the page writes "x of y" from the first answer on
	Total  int64  `json:"total,omitempty"`
	At     int64  `json:"at,omitempty"`
	Deaths int    `json:"deaths,omitempty"`
	Levels int    `json:"levels,omitempty"`
	Error  string `json:"error,omitempty"`
	noCrew bool   // it ended because there was no crew, or nobody could say so: over once there is one (handleState)
}

// handleLogRead starts the reading (the settings' button). While one runs, asking again does nothing.
func (a *app) handleLogRead(w http.ResponseWriter, r *http.Request) any {
	a.wakeForPage()
	if code := a.startLogRead(true); code != "" {
		return map[string]string{"error": code}
	}
	return map[string]bool{"ok": true}
}

// ownCharacters are the names the player has in the profile, with the crew they are in ("" for none): what a reading
// is for. fresh asks the crew's server instead of taking what the app last heard (right after the setup the profile
// it has is the one from before).
func (a *app) ownCharacters(fresh bool) (names []string, crew string) {
	a.mu.Lock()
	run, me, c, server := a.p2p, a.me, a.client(), a.set.Server
	if a.set.Solo { // the solo server is this app's own; its address may differ from one start to the next
		server = "solo"
	}
	a.mu.Unlock()
	if run != nil {
		id := run.node.ID.ID()
		if prof, ok := run.node.Store.Profile(id); ok {
			for _, ch := range prof.Characters {
				names = append(names, ch.Name)
			}
		}
		return names, "p2p|" + id
	}
	if fresh && c != nil && c.Token != "" {
		if m, err := c.Me(); err == nil {
			me = m
		}
	}
	if me == nil || me.Crew == nil {
		return nil, ""
	}
	for _, ch := range me.Characters {
		names = append(names, ch.Name)
	}
	return names, server + "|" + me.ID + "|" + me.Crew.ID
}

// logReadFor is the mark of what a reading covers: the file, the crew and the characters.
func logReadFor(path, crew string, names []string) string {
	names = slices.Clone(names)
	slices.Sort(names)
	h := sha256.Sum256([]byte(path + "\n" + crew + "\n" + strings.Join(names, "\n")))
	return hex.EncodeToString(h[:8])
}

// logReadAuto reads the log if it was never read for this file, crew and characters. Called now and then while the
// game runs. fresh: the profile is asked for anew (the tests).
func (a *app) logReadAuto(fresh bool) {
	a.mu.Lock()
	path, busy := a.logFile, a.logAgain != nil && a.logAgain.Busy
	wait := !fresh && time.Since(a.logAgainTried) < logReadRetry
	was := a.set.LogReadFor
	a.mu.Unlock()
	if path == "" || busy || wait || !a.setupDone() {
		return
	}
	names, crew := a.ownCharacters(fresh)
	if crew == "" || len(names) == 0 || logReadFor(path, crew, names) == was {
		return
	}
	a.startLogRead(fresh)
}

// logReadSoon reads the log a moment after a character was taken into the profile: one found on this PC has its levels
// and deaths only there, and would stand without them until the game runs the next time (the design session, §147).
// Several added in a row make one reading; while one runs, this one waits for it.
func (a *app) logReadSoon() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.logSoon != nil {
		a.logSoon.Reset(logReadSoonWait)
		return
	}
	a.logSoon = time.AfterFunc(logReadSoonWait, func() {
		a.mu.Lock()
		a.logSoon = nil
		busy := a.logAgain != nil && a.logAgain.Busy
		a.mu.Unlock()
		if busy {
			a.logReadSoon()
			return
		}
		a.logReadAuto(true)
	})
}

// startLogRead begins a reading; "" or why it cannot (an error key of the page). fresh: the profile is asked for anew
// (the button, and the setup's end).
func (a *app) startLogRead(fresh bool) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.logAgain != nil && a.logAgain.Busy {
		return ""
	}
	if a.logFile == "" || a.set.Watcher { // none found, or a viewer, who does not play: nothing is started
		return "log.none"
	}
	path := a.logFile
	if a.set.LogPath != "" { // chosen a moment ago: the reader that follows the game takes it up within a second
		path = a.set.LogPath
	}
	st := &logReadState{Busy: true}
	if info, err := os.Stat(path); err == nil {
		st.Total = info.Size() // from the first answer on: the page shows "x of y" (design §145)
	}
	a.logAgain = st
	a.logAgainTried = time.Now()
	a.bump()
	go a.logReadRun(path, fresh)
	return ""
}

// logReadRun is one reading, from the file's beginning to where it ends now. What comes after, the reader that follows
// the game has; a line both read counts once (its mark).
func (a *app) logReadRun(path string, fresh bool) {
	names, crew := a.ownCharacters(fresh)
	end := func(st logReadState) {
		a.mu.Lock()
		if st.Error == "" {
			st.At = time.Now().Unix()
			a.set.LogReadFor = logReadFor(path, crew, names)
			a.save()
		}
		a.logAgain = &st
		if st.Deaths+st.Levels > 0 { // the numbers changed: the profile and the local dashboard's kept copy are not fresh any more
			a.meAt = a.meAt.AddDate(-1, 0, 0)
		}
		a.mu.Unlock()
		if st.Deaths+st.Levels > 0 {
			a.mirror().changed()
		}
		a.bump()
	}
	switch {
	case crew == "":
		a.mu.Lock()
		unknown := a.p2p == nil && a.me == nil && a.set.Token != ""
		a.mu.Unlock()
		if unknown { // signed in, but the server has not answered: nobody can say that there is no crew
			end(logReadState{Error: "network", noCrew: true})
			return
		}
		end(logReadState{Error: "log.no_crew", noCrew: true})
		return
	case len(names) == 0:
		end(logReadState{Error: "log.no_chars"})
		return
	}
	info, err := os.Stat(path)
	parser, perr := core.NewLogParser(core.EnglishLogPatterns)
	if err != nil || perr != nil {
		end(logReadState{Error: "log.none"})
		return
	}
	total := info.Size()
	a.mu.Lock()
	a.logAgain.Total = total
	a.mu.Unlock()

	var out logReadState
	var batch []*core.LogEvent
	send := func() bool {
		if len(batch) == 0 {
			return true
		}
		d, l, err := a.sendHistory(batch)
		if err != nil {
			end(logReadState{Error: historyErr(err)})
			return false
		}
		out.Deaths, out.Levels, batch = out.Deaths+d, out.Levels+l, batch[:0]
		return true
	}
	// The reader that follows the game looks once a second. A death written a moment before this began may not be read
	// by it yet: counted from here first it would be quiet, without its card (seen by the Mac session in 3 of 10 tries
	// with a tenth of a second between the death and the button). So it gets its look first.
	time.Sleep(logReadLead)
	// What was just read along and still waits for the crew's server goes first: its line is in the file too, and counted
	// from here it would be quiet, a death without its card (the infrastructure session). The queue is sent every ten
	// seconds while the app is awake; at rest it waits, and so does not this.
	for range 30 {
		a.mu.Lock()
		waits := a.p2p == nil && len(a.set.EventQueue) > 0
		a.mu.Unlock()
		if !waits {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	now := time.Now()
	area, areaID := "", "" // where the player is, as the lines before said
	tail := &core.LogTail{Path: path}
	for tail.Offset < total {
		before := tail.Offset
		lines, err := tail.Read() // at most 8 MB at a time
		if err != nil || tail.Offset <= before {
			end(logReadState{Error: "log.none"}) // gone, or made shorter while it was read
			return
		}
		for _, l := range lines {
			if !historyLine(l) {
				continue
			}
			e := parser.Parse(l)
			if e == nil {
				continue
			}
			switch e.Kind {
			case "area_gen":
				area, areaID = "", e.AreaID // its name follows in the next lines
			case "area_name":
				// The game also names what is no place: "(null)", and "Act 3" or "Atlas" when the world map is opened.
				// The place named before stays (gameplay.Place; found by the Windows session).
				if gameplay.Place(e.Area) {
					area = e.Area
				}
			case "death", "level":
				mark := core.LineMark(l)
				if mark == "" || !slices.Contains(names, e.Character) {
					continue // somebody else in the same area, or a line without a time
				}
				h := &core.LogEvent{Kind: e.Kind, Character: e.Character, Class: e.Class, Level: e.Level,
					At: core.LineTime(l, now).Unix(), Line: mark}
				if e.Kind == "death" {
					h.Area, h.AreaID = area, areaID
				}
				if batch = append(batch, h); len(batch) == historyMax && !send() {
					return
				}
			}
		}
		a.mu.Lock()
		a.logAgain.Done = min(tail.Offset, total) // the page asks for it by itself; no change is told for it (design 156)
		a.mu.Unlock()
		time.Sleep(logReadPause)
	}
	if send() {
		end(out)
	}
}

// historyWords are in every line the reading wants: a death, a level-up, and the area the player went into
// (core.EnglishLogPatterns). Nearly all lines of a log have none of them and need no pattern tried on them: 420 MB
// took up to two minutes of a whole core without this, mostly spent there (measured by the Windows session, 28.12.).
var historyWords = []string{" has been slain", " has committed suicide", " is now level ", "Generating level ", "Set Source [", "You have entered "}

func historyLine(l string) bool {
	for _, w := range historyWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// sendHistory gives a batch to the crew: to its server, or into the crew's own copy where there is none. That one may
// not be up yet right after the app's start and says so; then it is tried again for a while.
func (a *app) sendHistory(events []*core.LogEvent) (deaths, levels int, err error) {
	a.mu.Lock()
	run, c := a.p2p, a.client()
	a.mu.Unlock()
	if run != nil {
		for range 40 {
			if deaths, levels, err = a.p2pHistory(events); !errors.Is(err, errHistoryLater) {
				break
			}
			time.Sleep(5 * time.Second)
		}
		if err != nil {
			err = &core.APIError{Code: p2pErrCode(err)} // the page's word for it (historyErr)
		}
		return deaths, levels, err
	}
	if c == nil || c.Token == "" {
		return 0, 0, core.ErrAuth
	}
	return c.History(time.Now().Unix(), events)
}

// historyErr is the page's word for a reading that failed. A crew server from before this does not know the way.
func historyErr(err error) string {
	var ae *core.APIError
	if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed) {
		return "log.server_old"
	}
	return errText(err)
}
