package main

import (
	"context"
	"os"
	"sync"
	"time"
)

// The overlay's notice that the crew's way over Tailscale is gone (nixny, 23.12.: "eindringliche meldung … im
// overlay … die auch bleibt", "das man bescheid weiß probleme tailscale läuft nicht und deswegen sync nicht
// möglich"). The app page has its big warning for that, but who plays sees the overlay, not the app page.
//
// Only this app's own side counts: that nobody can be reached is how it should be while the friends' apps rest.
// The overlay asks every second anyway (handleOverlayEvents), so the look hangs on that question: no loop of its
// own, and nothing while the app rests. The look itself runs beside the answer, so a Tailscale that is slow to say
// how it is never holds up the cards.

const (
	netEvery = 10 * time.Second // how often the state is looked at
	netGrace = 45 * time.Second // it has to last this long: after a rest the way needs a moment to open
	netPause = 30 * time.Second // nobody asked for this long (the overlay was closed): what was before does not count
)

// netState says what the overlay is told: "" (all is well, or it is none of the overlay's business), "gone" (no
// exchange with the crew is possible) or "slow" (the crew's meeting point on Discord still carries it, late).
// awake: the app is needed now, so the way should be open. onlyDiscord: this app has no way but Discord anyway.
// up, addr: the way is open and others can reach this app. system: the installed Tailscale has an address now,
// asked only where the crew does not use the built-in one. offline: the built-in Tailscale says it is not in the
// tailnet and the last exchange reached nobody; one of the two alone is no fault (devices that know each other may
// still reach one another without the control server, and nobody is reached when nobody else plays).
func netState(awake, crew, onlyDiscord, up bool, addr string, builtin, system, offline, meet bool) string {
	if !awake || !crew || onlyDiscord {
		return ""
	}
	if up && addr != "" && (builtin || system) && !offline {
		return ""
	}
	if meet {
		return "slow"
	}
	return "gone"
}

// crewNet looks at the crew without a server this app is in.
func (a *app) crewNet() string {
	awake := a.awake()
	a.mu.Lock()
	run := a.p2p
	a.mu.Unlock()
	if !awake || run == nil { // no crew without a server, or the player stopped it
		return ""
	}
	doc, _ := run.node.Store.Doc()
	run.mu.Lock()
	only, up, addr, builtin := run.onlyDiscord(doc), run.up, run.addr, run.builtin
	tn, reached, out := run.tn, run.reached, run.isOut()
	run.mu.Unlock()
	if out { // the creator removed this player: nothing is wrong with Tailscale, and the app page says what it is
		return ""
	}
	// A listener set by hand (development: two apps on one PC) needs no Tailscale on this PC.
	system := builtin || tailnetIPv4() != "" || os.Getenv("POECREW_P2P_LISTEN") != ""
	// The built-in Tailscale is asked only when nobody was reached, and outside every lock (tailnet.Node.Online:
	// about 13 ms, false at once when the line is cut or the key ran out, after Tailscale's own two minutes when
	// the network just goes silent). The way is not closed for it: Tailscale finds back by itself.
	offline := false
	if up && tn != nil && reached == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		offline = !tn.Online(ctx)
		cancel()
	}
	return netState(awake, true, only, up, addr, builtin, system, offline, doc.Meet != nil)
}

// netWatch remembers since when the way is missing.
type netWatch struct {
	mu    sync.Mutex
	asked time.Time // when the last look began
	busy  bool      // a look is under way
	at    time.Time // when the last look was noted
	state string    // what it found
	since time.Time // since when it is not ""
}

// note takes a look's result and says what the overlay shows: nothing until the state has lasted netGrace.
func (w *netWatch) note(now time.Time, state string) string {
	if now.Sub(w.at) > netPause {
		w.state, w.since = "", time.Time{}
	}
	if state == "" {
		w.since = time.Time{}
	} else if w.since.IsZero() {
		w.since = now
	}
	w.at, w.state = now, state
	return w.shown(now)
}

func (w *netWatch) shown(now time.Time) string {
	if w.state == "" || now.Sub(w.since) < netGrace {
		return ""
	}
	return w.state
}

// overlayNet is the state for the overlay's answer. It starts a look at most every netEvery and does not wait for
// it: the answer says what the last look found.
func (a *app) overlayNet(now time.Time) string {
	w := &a.netw
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.busy && now.Sub(w.asked) >= netEvery {
		w.asked, w.busy = now, true
		go func() {
			state := a.crewNet()
			w.mu.Lock()
			w.note(time.Now(), state)
			w.busy = false
			w.mu.Unlock()
		}()
	}
	return w.shown(now)
}
