package main

// Following the game log and sending what happens to the crew's server.
//
// The first time a log is found, the app starts at its end: old history is not replayed into the feed. What the
// crew wants of it (deaths and level-ups) a second reader brings quietly: logread.go. After that the app remembers
// how far it read, so nothing is lost while it was closed. Events wait in a queue while the server cannot be reached, also across a restart (sendQueued).

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"poecrew/app/core"
)

// sentKinds are the events the server uses today.
var sentKinds = map[string]bool{"level": true, "death": true, "area_gen": true, "area_name": true, "session_start": true,
	"session_end": true, "played": true, "act": true, "map": true, "crash": true, "counters": true, "deaths": true, "login": true}

// The game's own count of deaths (nixny, 26.12.: "Ja, einbauen").
//
// The player types /deaths into the game's chat, the game answers with the deaths of the character that is played,
// and the app passes the number on ("deaths"). The crew's count of that character is raised to it when it is lower:
// a death the app missed (it was closed hard, the log was moved) is made up for. The app never types into the game.
//
// The answer names no character. Whose number it is, the crew's rules decide (package crewstate): the last of the
// player's characters a line named. That is only sure while the player has not been back at the choice of
// characters, so the app also tells when the game reached its login server ("login"); it does so many times in a
// row, and once is enough until something else was told. Until a line names a character again the crew keeps the
// number, and a wrong character could not be given its deaths back: so the app says "login" by itself whenever
// the crew did not hear every line before (withLogins).

const queueMax = 5000

// readLine returns what a line of the game log means for the crew: itself, if it is one of sentKinds, and the acts, map
// runs and crashes it completes. Call with a.mu held.
func (a *app) readLine(parser *core.LogParser, line string) []*core.LogEvent {
	if strings.Contains(line, joinedWords) { // somebody else came into the area: not one of the player's own (fellows)
		if e := parser.Parse(line); e != nil && e.Kind == "joined" {
			fellows.Store(strings.ToLower(e.Character), true)
		}
	}
	e := parser.Parse(line)
	if e != nil && e.Kind == "count" { // small things that only count (counters.go)
		a.countLog(e)
		e = nil
	}
	if e == nil {
		// Every line tells that the game is running: without them a map in which nobody dies or levels up looks like a
		// silent log after five minutes, and the run would end where it began.
		if e = core.OtherLine(line); e == nil {
			return nil
		}
	}
	a.statusSeen(e) // the status in Discord (status.go)
	a.actSeen(e)    // the act the overview shows of a build (glance.go)
	a.playedSeen(e) // whose build it shows (player.go)
	found := a.track(e)
	if !sentKinds[e.Kind] {
		return found
	}
	return append([]*core.LogEvent{e}, found...)
}

func (a *app) eventLoop() {
	parser, err := core.NewLogParser(core.EnglishLogPatterns)
	if err != nil {
		log.Printf("log patterns: %v", err)
		return
	}
	var tail *core.LogTail
	send := sendState{max: sendMax}
	lastSave, lastCount := time.Now(), time.Now()
	owed := false // crew without a server: something that counts was read, and the place in the log is not written yet
	lastRunCheck, wasRunning := time.Time{}, false
	lastRead := time.Time{} // the last look into the log
	lastPath := ""          // the path the player gave when the log was last looked for
	for {
		time.Sleep(time.Second)
		a.mu.Lock()
		if a.set.EventEpoch == "" {
			b := make([]byte, 8)
			rand.Read(b)
			a.set.EventEpoch = hex.EncodeToString(b)
			a.save()
		}
		userPath, watching := a.set.LogPath, a.set.Watcher
		// The crew without a server takes a moment to start (with the built-in Tailscale several seconds). Lines
		// read before would go nowhere, so the log waits; what happened while the app was closed still counts.
		crewStarting := a.set.P2P && a.p2p == nil
		a.mu.Unlock()
		if watching || crewStarting { // a viewer does not play: nothing to read; the overlay still shows the crew
			continue
		}

		// Find the log (again) when there is none yet, or the game moved to another file.
		// The player chose another file, or went back to "find it": looked for at once. It used to take up to half a minute,
		// in which the settings showed the new path and "read log again" still read the old file (found by the Windows
		// session, 28.12.).
		if tail == nil || userPath != lastPath || time.Now().Second()%30 == 0 {
			lastPath = userPath
			p := core.FindGameLog(userPath)
			a.mu.Lock()
			if !a.logLooked { // from now on a missing log is known to be missing (the page waits for this with its warning)
				a.logLooked = true
				a.bump()
			}
			a.mu.Unlock()
			if p != "" && (tail == nil || p != tail.Path) {
				a.mu.Lock()
				off := a.set.LogOffset
				run := a.p2p
				if a.set.LogFile != p { // a new file: begin at its end, no history replay
					a.heardAll, a.loginTold = false, false // what its lines said before, the crew never heard
					if st, err := os.Stat(p); err == nil {
						off = st.Size()
					}
					a.set.LogFile, a.set.LogOffset = p, off
					a.save()
				} else {
					run = nil
				}
				a.logFile = p
				a.bump() // the page's warning "your game log is missing" goes at once
				a.mu.Unlock()
				if run != nil { // the place the crew's copy remembered belongs to the old file
					run.mu.Lock()
					run.logTo = 0
					run.mu.Unlock()
				}
				tail = &core.LogTail{Path: p, Offset: off}
				go func() { // who only stood nearby is known from the start on (fellows)
					scanLogChars(p)
					a.bump()
				}()
			}
		}
		urgent := false
		if tail != nil && !a.setupDone() {
			a.mu.Lock()
			first := !a.set.Onboarded
			a.mu.Unlock()
			// The first setup: stay at the log's end, read and send nothing; what happened before it does not count.
			// The assistant run again by somebody who is set up: the log waits where it is. What happens meanwhile
			// is read when the assistant ends and counts where the player is then, the new place after "Finish",
			// the old one after "Cancel". It used to be skipped too, and a death in that time was counted nowhere
			// (found by the Windows session, 26.12.; nixny: "das müssen wir fixen").
			if st, err := os.Stat(tail.Path); err == nil && first {
				tail.Offset = st.Size()
				a.mu.Lock()
				a.set.LogOffset = tail.Offset
				a.heardAll, a.loginTold = false, false
				a.mu.Unlock()
			}
			continue
		}
		if tail != nil {
			lines, err := tail.Read()
			if err == nil {
				// Lines from before the app looked (it was started after playing) count when they were written: read
				// all at once, deaths of a whole evening would be one streak, and cards would come up for them.
				live := time.Since(lastRead) < time.Minute
				lastRead = time.Now()
				var forCrew []*core.LogEvent // crew without a server: handled after the lock, in log order
				keep := false                // the settings have something new that should not wait for the quarter minute
				gameOn := false              // the game was just seen running: the log's past is read if it never was (logread.go)
				a.mu.Lock()
				crew := a.p2p
				var events []*core.LogEvent
				for _, l := range lines {
					es := a.readLine(parser, l)
					for _, e := range es {
						e.Line = core.LineMark(l) // a crew without a server records nothing of a line twice (p2p.Event)
						if !live {
							e.At = core.LineTime(l, lastRead).Unix()
						}
					}
					events = append(events, es...)
				}
				if time.Since(lastRunCheck) > 15*time.Second { // the game closed without a clean end: a crash
					lastRunCheck = time.Now()
					running, known := core.GameRunning()
					if known && wasRunning && !running {
						events = append(events, a.trackExit()...)
					}
					wasRunning = known && running
					gameOn = wasRunning
					if !gameOn && os.Getenv("POECREW_DEV_GAME") != "" { // a file stands in for the game (a test copy): asked only then
						on, ok := gameRunning()
						gameOn = ok && on
					}
				}
				// What the counters gathered goes out every few minutes and when a game session ends.
				if time.Since(lastCount) > countersEvery || slices.ContainsFunc(events, func(e *core.LogEvent) bool { return e.Kind == "session_end" }) {
					lastCount = time.Now()
					if c := a.takeCounters(); c != nil {
						events = append(events, c)
					}
				}
				for _, e := range a.withLogins(events) {
					if !sentKinds[e.Kind] {
						continue
					}
					if e.Kind != "area_gen" && e.Kind != "counters" && e.Kind != "login" { // the area's name follows right after; that one is shown
						a.lastEvent = e.Kind
						a.bump()
					}
					if e.Kind == "level" && e.Character != "" && e.Level > 0 && !isFellow(e.Character) { // the profile banner shows it
						if c := a.set.LastChar; c == nil || c.Name != e.Character {
							a.set.ActFrom = nil // noted for the other one (glance.go actSeen)
						}
						a.set.LastChar = &core.CharSeen{Name: e.Character, Class: e.Class, Level: e.Level}
						keep = true // written below, once the numbers and the place fit together again
					}
					if a.p2p != nil { // the event goes into the crew's copy instead of the server queue
						forCrew = append(forCrew, e)
						continue
					}
					a.set.EventSeq++
					if e.At == 0 {
						e.At = lastRead.Unix() // it may have to wait for the server
					}
					a.queueAdd(core.SeqEvent{Seq: a.set.EventSeq, LogEvent: *e})
					if e.Kind == "death" || e.Kind == "level" || e.Kind == "act" || e.Kind == "map" || e.Kind == "crash" {
						urgent = true
					}
				}
				if crew == nil { // with a server the place simply follows: see logRead for why that is safe there
					a.set.LogOffset = tail.Place()
				}
				if n := len(a.set.EventQueue) - queueMax; n > 0 { // a server away for days: the oldest go
					a.set.EventQueue = slices.Clone(a.set.EventQueue[n:])
					a.heardAll, a.loginTold = false, false
				}
				// The settings are written only here, never in the middle of the round: there the events before a
				// level-up had their numbers already while the place still stood at the round's beginning. Ended hard
				// after that, the app read the same lines again and gave them higher numbers, which the server took
				// for new (found by the Mac session: six deaths and a level-up read in one round, killed, ten deaths).
				if keep {
					a.save()
				}
				a.mu.Unlock()
				for _, e := range forCrew {
					a.p2pEvent(e)
					owed = owed || countedKinds[e.Kind]
				}
				if gameOn {
					a.logReadAuto(false)
				}
				if crew != nil {
					a.logPlace(crew, tail.Place(), &owed)
				}
			}
		}
		a.sendQueued(&send, urgent)
		if time.Since(lastSave) > 15*time.Second { // remember position and numbering now and then
			a.mu.Lock()
			a.save()
			a.mu.Unlock()
			lastSave = time.Now()
		}
	}
}

// withLogins is what the crew is told of a round's events, as far as the game's count of deaths goes: a "login" only
// once in a row, none of the game's numbers that lifts nothing, and a "login" of the app's own where the crew did not
// hear everything before: the app was started, lines were skipped (a new log file, the first setup), waiting events
// were dropped, the crew, server or account is another one, or the app was updated from a version that told no
// "login". The crew may then still be sure of a character the player has left, so it is told to forget that before
// the first line that counts on it: a number (the game's deaths, and its play time for /played, which names no
// character either), or a line that names a character. Such a line can name somebody who
// plays along, which the app cannot tell and which leaves the crew with the character it had: that is why "a
// character was named" is not what the app remembers, but whether the crew heard everything (all three gaps found by
// the infrastructure session, 26.12.). The caller holds a.mu.
func (a *app) withLogins(events []*core.LogEvent) []*core.LogEvent {
	if len(events) == 0 {
		return nil
	}
	owner := a.eventOwner()
	if a.toldRun != a.p2p || a.p2p == nil && (owner == "" || owner != a.toldOwner) {
		a.heardAll, a.loginTold = false, false
	}
	a.toldRun, a.toldOwner = a.p2p, owner
	out := make([]*core.LogEvent, 0, len(events)+1)
	for _, e := range events {
		switch e.Kind {
		case "login":
			if a.loginTold {
				continue
			}
			a.heardAll, a.loginTold = true, true
		case "level", "death", "deaths", "played":
			if (e.Kind == "deaths" || e.Kind == "played") && e.Value <= 0 {
				continue
			}
			if !a.heardAll {
				a.heardAll = true
				// Its own mark: a crew without a server takes one event of a kind per line (p2p.Event, Line).
				out = append(out, &core.LogEvent{Kind: "login", Time: e.Time, At: e.At, Line: e.Line + "+"})
			}
			a.loginTold = false // a "login" after it has to be told: it takes a waiting number back
		}
		out = append(out, e)
	}
	return out
}

// The queue for the crew's server.
//
// What the game log said waits in the settings' EventQueue until the server has it. It used to wait in memory only:
// when the app ended while the server could not be reached, the place in the log was saved and the events were
// gone (the place had moved past their lines). Now the queue, the numbering and the place are one file, written in
// one go (core.Settings.Save), and the file is written before anything is sent: so after any end the lines are
// either read again and get the same numbers, or their events are in the queue with those numbers. The server
// counts every number once.
const (
	sendMax   = 500              // events in one request (the server takes 1000 and 1 MB)
	sendEvery = 10 * time.Second // unless something urgent waits
)

// sendState is what the sending keeps from one try to the next.
type sendState struct {
	last time.Time // the last try
	max  int       // how many events the next request carries: halved after a request the server refused
}

// eventOwner says whose events the queue holds: the server, the account and the crew. "" while the profile is not
// known. The caller holds a.mu.
func (a *app) eventOwner() string {
	if a.me == nil {
		return ""
	}
	crew := ""
	if a.me.Crew != nil {
		crew = a.me.Crew.ID
	}
	server := a.set.Server
	if a.set.Solo { // the solo server is this app's own; its address may differ from one start to the next
		server = "solo"
	}
	return server + "|" + a.me.ID + "|" + crew
}

// queueAdd puts an event into the queue. An empty queue belongs to nobody: its first event makes it the queue of who
// plays right now. The mark used to be set only when sending, so after a change of crew or server, with nothing
// waiting, it still named the old one: the first new event came in, the sending saw a queue of "someone else" and
// dropped it with the event (found by the Windows session, 26.12.: the first death after changing from solo to a
// server, and after a new crew on the same server, was not counted). What still waits for another owner goes at
// this moment, not together with the new event when it is sent. "" while the profile is not known: then the sending
// decides, as before. The caller holds a.mu.
func (a *app) queueAdd(e core.SeqEvent) {
	owner := a.eventOwner()
	switch {
	case len(a.set.EventQueue) == 0:
		a.set.EventQueueFor = owner
	case owner != "" && a.set.EventQueueFor != "" && a.set.EventQueueFor != owner:
		log.Printf("events: %d waiting events belong to another server, account or crew: dropped", len(a.set.EventQueue))
		a.set.EventQueue, a.set.EventQueueFor = nil, owner
		a.heardAll, a.loginTold = false, false
	}
	a.set.EventQueue, a.queueNew = append(a.set.EventQueue, e), true
}

// sendQueued sends what waits for the server: right away for deaths, level-ups and the like (urgent), else every
// sendEvery. At rest the queue waits (live.go); what a server that did not answer left over goes out with the next
// game, also after the app was closed in between.
func (a *app) sendQueued(st *sendState, urgent bool) {
	a.mu.Lock()
	waiting := len(a.set.EventQueue)
	a.mu.Unlock()
	if waiting == 0 || !(urgent || time.Since(st.last) > sendEvery) || !a.online() {
		return
	}
	a.mu.Lock()
	c, epoch, known := a.client(), a.set.EventEpoch, a.me != nil
	a.mu.Unlock()
	if c == nil || c.Token == "" {
		return
	}
	st.last = time.Now()
	if !known { // whose queue it is; the app page fetches the profile only while it is open
		a.fetchMe(c)
	}
	a.mu.Lock()
	owner := a.eventOwner()
	if owner == "" || !a.asks(c) { // the server did not say who this is, or another sign-in came meanwhile: the queue waits
		a.mu.Unlock()
		return
	}
	if a.set.EventQueueFor != owner {
		if a.set.EventQueueFor != "" { // another server, account or crew now: those events are not theirs
			log.Printf("events: %d waiting events belong to another server, account or crew: dropped", len(a.set.EventQueue))
			a.set.EventQueue = nil
			a.heardAll, a.loginTold = false, false
		}
		a.set.EventQueueFor, a.queueNew = owner, true
	}
	batch := slices.Clone(a.set.EventQueue[:min(len(a.set.EventQueue), max(st.max, 1))])
	if a.queueNew { // on disk before it is sent: after a restart every event has the number the server saw
		a.save()
	}
	a.mu.Unlock()
	if len(batch) == 0 {
		return
	}
	_, seq, err := c.SendEvents(epoch, batch)
	var refused *core.APIError
	switch {
	case err == nil:
		// The server says how far it has counted; without that (an older server), as far as this batch went.
		seq = max(seq, batch[len(batch)-1].Seq)
		a.mu.Lock()
		a.set.EventQueue = slices.DeleteFunc(a.set.EventQueue, func(e core.SeqEvent) bool { return e.Seq <= seq })
		// The server has counted further than this app has numbered: an older settings file was put back. The
		// app goes on after the server's number, or it would take what happens next for events it knows already
		// and drop them without a word (found by the infrastructure session, 23.12.).
		a.set.EventSeq = max(a.set.EventSeq, seq)
		a.queueNew = true
		a.lastBeat = time.Now() // "last reported to the server" means any contact, not only the heartbeat
		a.mu.Unlock()
		// A level changes the profile (a character's level, a newly found character): fetch it again, for the overview
		// also while the app's window is closed (player.go).
		if slices.ContainsFunc(batch, func(e core.SeqEvent) bool { return e.Kind == "level" }) {
			a.fetchMe(c)
		}
		st.max = sendMax
		a.bump()
	case errors.As(err, &refused) && refused.Status == http.StatusBadRequest:
		// The server cannot read the request (too big, or one event it cannot take). It must not block what comes
		// after it for ever: half as many next time, and an event that is refused all alone is dropped.
		if len(batch) == 1 {
			log.Printf("events: the server refuses event %d (%s): dropped", batch[0].Seq, batch[0].Kind)
			a.mu.Lock()
			a.set.EventQueue = slices.DeleteFunc(a.set.EventQueue, func(e core.SeqEvent) bool { return e.Seq == batch[0].Seq })
			a.queueNew = true
			a.mu.Unlock()
			st.max = sendMax
		} else {
			st.max = len(batch) / 2
		}
		st.last = time.Time{} // try again with the next look, not in ten seconds
	default:
		a.mu.Lock()
		if a.serverSaid(c, err) && err == core.ErrAuth {
			// The session ran out. The token is not forgotten here: a late answer to the old one could delete a fresh
			// login. The profile is asked for at once instead, and that forgets it (fetchMe); until then the page
			// would say "sign in again" without offering it (found by the Mac session, 26.12.).
			a.meAt = time.Time{}
		}
		a.mu.Unlock()
	}
}

// countedKinds are the events that change what the crew counts: read twice they count twice.
var countedKinds = map[string]bool{"death": true, "level": true, "act": true, "map": true, "crash": true, "counters": true, "played": true, "deaths": true}

// The place in the game log, for a crew without a server.
//
// With a server every event gets a number that is saved together with the place: lines read again after a hard end
// get the same numbers again and count once. A crew without a server has no such numbers. Its copy keeps an event
// as soon as the copy is written (within a moment), while the place in the log was written only every 15 seconds:
// ended hard in between, the app read the lines again at its next start and recorded them a second time (found by
// the Mac session: a death four seconds before a kill counted twice, a level-up came back at every start).
//
// So there the place follows the copy. It moves on only once everything the log said up to it is in the copy on
// disk, and it is written right then: by whoever writes the copy (p2pSave, p2pStop: logKept), or here when the copy
// was written already. Events that wait for their number (p2pRecord) are in the copy too. A line that is read again all
// the same (ended between the two files being written, or the others knew more than the copy on disk) is known by its
// mark and recorded once: p2p.Event, Line.

// logRead notes that the game log was read up to readTo and everything of it handed to the crew's copy. It tells
// whether the place for the next start could move there (the copy on disk has it all).
func (a *app) logRead(run *p2pRun, readTo int64) bool {
	run.mu.Lock()
	run.logTo = readTo
	kept := !run.dirty && !run.saving
	run.mu.Unlock()
	if !kept {
		return false // the copy is being written or about to be: the place moves with it (logKept) or with the next look
	}
	a.mu.Lock()
	a.set.LogOffset = readTo
	a.mu.Unlock()
	return true
}

// logPlace is what the log loop does once a second for a crew without a server: note how far it read, and if the
// place could move there while something that counts is owed, write it now instead of with the next quarter minute.
func (a *app) logPlace(run *p2pRun, readTo int64, owed *bool) {
	if !a.logRead(run, readTo) || !*owed {
		return
	}
	a.mu.Lock()
	a.save()
	a.mu.Unlock()
	*owed = false
}

// logKept: the crew's copy on disk holds everything the game log said up to "to". The place for the next start
// follows and is written at once. 0: nothing was read for this copy yet.
func (a *app) logKept(to int64) {
	if to <= 0 {
		return
	}
	a.mu.Lock()
	if a.set.LogOffset != to {
		a.set.LogOffset = to
		a.save()
	}
	a.mu.Unlock()
}
