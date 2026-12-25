package core

import "time"

// AFKAfter: a player whose game runs and who has not given any input this long counts as away (AFK); 90 seconds,
// as in version 1 (decided again 22.12.).
const AFKAfter = 90 * time.Second

// What the system tells about input. Each system sets its own (idle_windows.go; the Mac's in its own files);
// ok is false where it cannot say. All are cheap enough to ask every 15 seconds.
var (
	// IdleSeconds: how long mouse and keyboard have not been touched on this computer.
	IdleSeconds = func() (secs float64, ok bool) { return 0, false }
	// GameFocused: whether Path of Exile is the window in front (input elsewhere does not count, version 1).
	GameFocused = func() (focused, ok bool) { return false, false }
	// PadActive: whether a game controller was used since the last call.
	PadActive = func() (active, ok bool) { return false, false }
)

// Away tells whether the player counts as AFK by mouse and keyboard alone (no focus, no controller): the game
// runs and nothing was touched for AFKAfter. The app uses AFK below, which follows version 1 in full.
func Away(playing bool) bool {
	if !playing {
		return false
	}
	secs, ok := IdleSeconds()
	return ok && secs >= AFKAfter.Seconds()
}

// AFK follows the player's input the way version 1's companion did:
//   - only input while the game is in front counts (an unknown front counts as the game); tabbed out, the time
//     runs on, so 90 s in a browser or video is away, typing or not;
//   - a controller in use counts as input;
//   - going away counts all the time since the last input (the 90 s too), then each step;
//   - the first input is back; a closed game starts afresh as active.
//
// Total and Max (the longest pause) add up the time away; KBM and Pad the time with mouse and keyboard or with a
// controller while the game is in front (version 1's input_kbm_s and input_pad_s).
type AFK struct {
	lastIn     time.Time
	away       bool
	cur        time.Duration
	Total, Max time.Duration
	KBM, Pad   time.Duration
}

// Step is one look while the game runs, every step. It returns whether the player is away and how much time away
// to add now (for the map in progress). Without the idle time of mouse and keyboard nothing is known: not away.
func (a *AFK) Step(now time.Time, step time.Duration) (away bool, add time.Duration) {
	secs, ok := IdleSeconds()
	if !ok {
		a.lastIn, a.away, a.cur = time.Time{}, false, 0
		return false, 0
	}
	pad, _ := PadActive()
	foc, fok := GameFocused()
	return a.step(now, time.Duration(secs*float64(time.Second)), pad, foc || !fok, step)
}

func (a *AFK) step(now time.Time, idle time.Duration, pad, focused bool, step time.Duration) (bool, time.Duration) {
	if a.lastIn.IsZero() {
		a.lastIn = now // the start counts as active
	}
	if focused {
		if li := now.Add(-idle); li.After(a.lastIn) {
			a.lastIn = li
		}
		if pad {
			a.lastIn = now
			a.Pad += step
		}
		if idle < step {
			a.KBM += step
		}
	}
	since := now.Sub(a.lastIn)
	if since < AFKAfter {
		a.away, a.cur = false, 0
		return false, 0
	}
	add := step
	if !a.away {
		add, a.away, a.cur = min(since, 24*time.Hour), true, 0
	}
	a.cur += add
	a.Total += add
	a.Max = max(a.Max, a.cur)
	return true, add
}

// Closed: the game is gone; the next start begins as active.
func (a *AFK) Closed() {
	a.lastIn, a.away, a.cur = time.Time{}, false, 0
}
