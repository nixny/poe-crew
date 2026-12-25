package main

// Counters for the titles and the design's pages, as version 1's companion counted them (same names, so its import
// fits): small things from the game log (identified items, trades, loading screens, achievements …) and times
// (play, away, input, the endgame's places between maps). They add up in the settings, so a restart loses
// nothing, and go out every few minutes as one "counters" event holding only what is new since the last one: to
// the crew's server like any event, or into the crew's copy without a server. No feed entry, no card.

import (
	"time"

	"poecrew/app/core"
)

const countersEvery = 3 * time.Minute

// count adds n to a counter. Call with a.mu held.
func (a *app) count(name string, n int64) {
	if n <= 0 {
		return
	}
	if a.set.Counters == nil {
		a.set.Counters = map[string]int64{}
	}
	a.set.Counters[name] += n
}

// countLog adds a counted log line (core.LogEvent kind "count"). Call with a.mu held.
func (a *app) countLog(e *core.LogEvent) {
	a.count(e.Text, e.Value)
	if e.Text == "loading_ms" {
		a.count("loading_n", 1)
	}
}

// playTimes adds one look of the heartbeat while the game runs: play time without the time away (going away
// counts the whole pause, which the looks before took as play), time away, input by kind, the longest pause.
// Call with a.mu held.
func (a *app) playTimes(step time.Duration, away bool, add, kbm, pad, longest time.Duration) {
	secs := func(d time.Duration) int64 { return int64(d / time.Second) }
	if !away {
		a.count("play_s", secs(step))
	} else if back := secs(add - step); back > 0 && a.set.Counters != nil {
		a.set.Counters["play_s"] = max(0, a.set.Counters["play_s"]-back)
	}
	a.count("afk_s", secs(add))
	a.count("input_kbm_s", secs(kbm))
	a.count("input_pad_s", secs(pad))
	a.afkMax = max(a.afkMax, secs(longest))
}

// takeCounters returns the "counters" event with what is new and starts afresh, or nil if nothing is. Call with
// a.mu held.
func (a *app) takeCounters() *core.LogEvent {
	add := map[string]int64{}
	for k, v := range a.set.Counters {
		if v > 0 {
			add[k] = v
		}
	}
	a.set.Counters = nil
	e := &core.LogEvent{Kind: "counters", Time: time.Now().Format("2006/01/02 15:04:05")}
	if len(add) > 0 {
		e.Add = add
	}
	if a.afkMax > a.afkSent { // the server keeps the largest
		e.Max, a.afkSent = map[string]int64{"afk_max_s": a.afkMax}, a.afkMax
	}
	if e.Add == nil && e.Max == nil {
		return nil
	}
	a.save()
	return e
}
