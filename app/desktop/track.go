package main

// Acts, map runs and crashes found in the player's own log (package gameplay). They travel like the log's own
// events: to the crew's server, or into the crew's copy in a crew without a server.

import (
	"time"

	"poecrew/app/core"
	"poecrew/gameplay"
)

// track feeds one log event to the tracker and returns what it found, as events. Call with a.mu held.
func (a *app) track(e *core.LogEvent) []*core.LogEvent {
	if a.tracker == nil {
		camp := a.set.CampBest
		if camp == 0 && a.set.ActBest < gameplay.EndgameRank {
			camp = a.set.ActBest // settings from before the two were apart: the best was the campaign's
		}
		a.tracker = &gameplay.Tracker{ActBest: a.set.ActBest, CampBest: camp}
	}
	at, _ := time.ParseInLocation("2006/01/02 15:04:05", e.Time, time.Local)
	if e.Time == "" {
		at = time.Now()
	}
	found := a.tracker.Feed(gameplay.Event{Kind: e.Kind, Character: e.Character, AreaID: e.AreaID, AreaLevel: e.AreaLevel,
		Seed: e.Seed, Area: e.Area, Text: e.Text, At: at})
	for place, secs := range a.tracker.Outside() { // the endgame's time between maps, by place
		a.count("endgame_"+place+"_s", secs)
		a.count("endgame_other_s", secs)
	}
	return a.foundEvents(found)
}

// trackExit tells the tracker the game is gone (a session without a clean end was a crash). Call with a.mu held.
func (a *app) trackExit() []*core.LogEvent {
	if a.tracker == nil {
		return nil
	}
	return a.foundEvents(a.tracker.Exit(time.Now()))
}

func (a *app) foundEvents(found []gameplay.Found) []*core.LogEvent {
	if a.tracker.ActBest != a.set.ActBest || a.tracker.CampBest != a.set.CampBest {
		a.set.ActBest, a.set.CampBest = a.tracker.ActBest, a.tracker.CampBest // kept across restarts: only a new best is news
	}
	var out []*core.LogEvent
	for _, f := range found {
		e := &core.LogEvent{Kind: f.Kind, Time: f.At.Format("2006/01/02 15:04:05"), AreaID: f.AreaID, Area: f.Area}
		switch f.Kind {
		case "act":
			e.Part, e.N = f.Part, f.N
		case "map":
			e.AreaLevel, e.Seed, e.Value, e.Died, e.LostBy, e.Continued = f.AreaLevel, f.Seed, int64(f.Seconds), f.Died, f.LostBy, f.Continued
			e.Boss, e.BossDied = f.Boss, f.BossDied
		case "crash":
			e.Reason = f.Reason
		}
		out = append(out, e)
	}
	return out
}
