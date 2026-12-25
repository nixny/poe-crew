package main

// Do the others reach this app? A firewall that keeps them out is not noticed from inside: the listener is open, the
// address is right and this app reaches everybody. But every app of the crew asks all the others twice a minute. So one
// that this app has been reaching for a while and that never asked anything here cannot get in.

import (
	"time"

	"poecrew/app/core"
)

var heardAfter = 2 * time.Minute // that while: four rounds of theirs

const heardRound = 40 * time.Second // a round counts for at most this much: the PC may have slept since the last one

// heardState is what the page shows: "yes", "no" or "open" (nobody was there to try), "" without a way of its own. What
// was found out counts for the crew and the address it was found out with, also after a rest and a new start. The caller
// holds r.mu.
func (r *p2pRun) heardState(h *core.Heard) string {
	switch {
	case r.discord || r.addr == "":
		return ""
	case h == nil || h.Crew != r.node.Store.CrewID() || h.Addr != r.addr:
		return "open"
	case h.Yes:
		return "yes"
	}
	return "no"
}

// heardFrom notes that a member reached this app.
func (a *app) heardFrom(run *p2pRun) {
	run.mu.Lock()
	run.unheard = nil
	run.mu.Unlock()
	a.heardSet(run, true)
}

// heardCheck looks after a round, at now, whether one of those it reached (who) should have been here by now. With the
// built-in Tailscale the app listens inside its own process, where no firewall comes in between: there nothing is wrong
// on this PC, whoever does not ask.
func (a *app) heardCheck(run *p2pRun, who map[string]bool, now time.Time) {
	run.mu.Lock()
	was, since := run.unheard, now.Sub(run.unheardAt)
	run.unheard, run.unheardAt = map[string]time.Duration{}, now
	never := false
	for id := range who {
		d, known := was[id]
		if known {
			d += min(since, heardRound)
		}
		run.unheard[id] = d
		never = never || d >= heardAfter
	}
	never = never && !run.builtin && !run.discord && run.addr != ""
	run.mu.Unlock()
	if never {
		a.heardSet(run, false)
	}
}

func (a *app) heardSet(run *p2pRun, yes bool) {
	run.mu.Lock()
	h := core.Heard{Crew: run.node.Store.CrewID(), Addr: run.addr, Yes: yes}
	run.mu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.p2p != run || h.Addr == "" || a.set.P2PHeard != nil && *a.set.P2PHeard == h {
		return
	}
	a.set.P2PHeard = &h
	a.save()
	a.bump()
}
