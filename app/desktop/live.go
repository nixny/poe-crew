package main

// The app rests until the game starts (the user, 23.12.: as few background processes and as little load as
// possible; "würde das rein auf spielstart beschränken", "oder wenn man das overlay per hand startet dann
// natürlich auch an machen", "das app fenster offen ist kein grund, das dashboard öffnen, dann auch"; and for a
// crew without a server: it "widerspricht unseren bestreben das die app nicht im hintergrund die ganze zeit
// kommuniziert"). At rest the app asks no server and no other PC, every built-in Tailscale is off and no overlay
// window runs. What stays is local: a look every 15 seconds whether the game runs, and the game's log.
//
// The app is awake while
//   - the game runs, and two minutes longer (what its end still sends; a restart of the game keeps the connection),
//   - the player started the overlay by hand (cards without the game) or only watches,
//   - the dashboard on this PC, an OBS or viewer link, or the app window asked for the crew's data a moment ago
//     (an open window alone asks for nothing: it loads when the player goes to a page, and does not keep on),
//   - an invitation to a crew without a server was just made (the friend's app has to reach this one to join),
//   - the assistant is not finished or a login runs.

import (
	"log"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"poecrew/app/core"
)

const (
	liveAfterGame   = 2 * time.Minute
	liveAfterAsk    = 2 * time.Minute  // the dashboard asks every 30 seconds while it is seen, OBS every 4
	liveAfterInvite = 15 * time.Minute // time for the friend to paste the code
	liveAfterShow   = 90 * time.Second // the overlay window after an example card or a hotkey
	netRetry        = 15 * time.Second // first pause before the built-in Tailscale is tried again; it doubles up to 5 minutes
	serverWake      = 8 * time.Second  // how long a read waits for the built-in Tailscale after a rest
)

// liveGate is what the app knows about being needed. The times are unix nanoseconds, 0 for never.
type liveGate struct {
	game           atomic.Int64  // the game last seen running
	asked          atomic.Int64  // the crew's data last asked for: dashboard, OBS, the app window's pages
	invite         atomic.Int64  // an invitation to a crew without a server last made
	show           atomic.Int64  // the overlay window last asked for outside the game: an example card, a hotkey
	polled         atomic.Int64  // the overlay page last asked for cards (it runs)
	checked        atomic.Int64  // when the game was last looked for
	running, known atomic.Bool   // what that look found
	on             atomic.Bool   // awake, as netLoop last found
	woke           atomic.Int64  // when it last found the app newly awake
	starting       atomic.Bool   // the built-in Tailscale to the server is being started
	wake           chan struct{} // makes netLoop look now
}

// seen notes that something was asked for; the app wakes for it at once.
func (g *liveGate) seen(at *atomic.Int64) {
	at.Store(time.Now().UnixNano())
	if !g.on.Load() {
		g.poke()
	}
}

func (g *liveGate) poke() {
	select {
	case g.wake <- struct{}{}:
	default:
	}
}

func gateTime(v *atomic.Int64) time.Time {
	if n := v.Load(); n != 0 {
		return time.Unix(0, n)
	}
	return time.Time{}
}

// liveIn is everything that keeps the app awake.
type liveIn struct {
	free                      bool // the overlay was started by hand, or the player only watches
	busy                      bool // the assistant or a login runs
	game, asked, invite, show time.Time
}

func within(now, at time.Time, d time.Duration) bool { return !at.IsZero() && now.Sub(at) < d }

// liveNow tells whether the app holds its connections.
func liveNow(now time.Time, in liveIn) bool {
	return in.free || in.busy || within(now, in.game, liveAfterGame) || within(now, in.asked, liveAfterAsk) ||
		within(now, in.invite, liveAfterInvite)
}

// overlayNow tells whether the overlay window runs: for the game, for cards without it, and for a moment after
// an example card or a hotkey. Neither the dashboard nor the app window needs it.
func overlayNow(now time.Time, in liveIn) bool {
	return in.free || within(now, in.game, liveAfterGame) || within(now, in.show, liveAfterShow)
}

func (a *app) liveIn() liveIn {
	done := a.setupDone()
	a.mu.Lock()
	in := liveIn{free: a.set.Overlay && (a.set.OverlayAnyTime || a.set.Watcher), busy: !done || a.loggingIn}
	a.mu.Unlock()
	g := &a.gate
	in.game, in.asked, in.invite, in.show = gateTime(&g.game), gateTime(&g.asked), gateTime(&g.invite), gateTime(&g.show)
	return in
}

func (a *app) awake() bool         { return liveNow(time.Now(), a.liveIn()) }
func (a *app) overlayWanted() bool { return overlayNow(time.Now(), a.liveIn()) }

// awaitOverlay gives the overlay window the moment it needs to come up after a rest, so a card pushed right now is
// not one of those "queued before this window opened", which its page skips.
func (a *app) awaitOverlay() {
	a.mu.Lock()
	want := a.set.Overlay
	a.mu.Unlock()
	if !want || webView2Version() == "" {
		return
	}
	for t0 := time.Now(); time.Since(t0) < 10*time.Second; time.Sleep(100 * time.Millisecond) {
		a.mu.Lock()
		running := a.overlayCmd != nil
		a.mu.Unlock()
		// Found by the Mac session: a card pushed within 2.5 s after the window had closed was lost, because the
		// closed window's last question still counted. So the window has to run, and stopOverlay forgets the question.
		if running && within(time.Now(), gateTime(&a.gate.polled), 2500*time.Millisecond) {
			return
		}
	}
}

// tailnetServer tells whether the crew's server is reached through the built-in Tailscale (hosttailnet.go).
func (a *app) tailnetServer() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tailnetServerLocked()
}

// tailnetServerLocked is tailnetServer with a.mu held. The access to a server the player has left for solo or a crew
// without a server stays in the settings, but nothing waits for it any more: solo did not talk to its own server until
// the old one's Tailscale was up, and its "access code has expired" stood over both.
func (a *app) tailnetServerLocked() bool {
	if a.set.Solo || a.set.P2P {
		return false
	}
	if u, err := url.Parse(a.set.Server); err != nil || u.Scheme != "http" {
		return false
	}
	return a.set.ServerTSKey != "" || dirExists(a.hostTailnetDir())
}

// serverReady tells whether a call to the crew's server can get through: with a tailnet-only server only once the
// built-in Tailscale is up. A try before that would only sit out its timeout.
func (a *app) serverReady() bool {
	if !a.tailnetServer() {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.host2 != nil
}

// online tells whether the app talks to its crew server now. Ask before a.client(), so the client already goes
// through the built-in Tailscale when that is what just came up. With a crew without a server it does not, also if the
// player is still signed in at a server from before (serverGivesWay).
func (a *app) online() bool {
	a.mu.Lock()
	p2p := a.set.P2P
	a.mu.Unlock()
	return !p2p && a.awake() && a.serverReady()
}

// awaitServer lets a dashboard read after a rest wait for the built-in Tailscale, a few seconds, instead of
// showing "server out of reach" first. It waits only while a start runs or is about to (the app woke within the
// last second, netLoop has not got to it yet); with a connection that cannot be made it returns at once.
func (a *app) awaitServer() {
	if !a.tailnetServer() {
		return
	}
	g := &a.gate
	g.poke()
	for t0 := time.Now(); time.Since(t0) < serverWake; time.Sleep(100 * time.Millisecond) {
		a.mu.Lock()
		up := a.host2 != nil
		a.mu.Unlock()
		if up {
			return
		}
		about := time.Since(t0) < time.Second && (!g.on.Load() || within(time.Now(), gateTime(&g.woke), time.Second))
		if !g.starting.Load() && !about {
			return
		}
	}
}

// wakeForPage is called first by what the player does on the app page and what talks to the crew for it: the app
// wakes, and with a tailnet-only server it waits the few seconds the built-in Tailscale takes after a rest, so the
// player's click does not end in "server out of reach".
func (a *app) wakeForPage() {
	a.gate.seen(&a.gate.asked)
	a.awaitServer()
}

// gameRunning is core.GameRunning. In development a file can stand in for the game: POECREW_DEV_GAME names it, and
// the game "runs" while it exists (to try the rest and the waking without the game).
var gameRunning = func() (running, ok bool) {
	if p := os.Getenv("POECREW_DEV_GAME"); p != "" {
		_, err := os.Stat(p)
		return err == nil, true
	}
	return core.GameRunning()
}

// lookForGame looks whether the game runs and keeps the answer. The heartbeat loop does this every 15 seconds; on
// the Mac each look starts ps, so everything else asks gameNow. If it cannot be told, the app stays awake, as
// before.
func (a *app) lookForGame() (running, known bool) {
	running, known = gameRunning()
	g, now := &a.gate, time.Now().UnixNano()
	// The open page is told when the game came or went: it said "PoE2 läuft nicht" for up to half a minute after the
	// game had started, although the app knew after seven seconds, and what waits for the app to be awake (the
	// profile with a newly found character) came as late (found by the Mac session, 23.12.).
	changed := g.running.Swap(running) != running
	changed = g.known.Swap(known) != known || changed
	g.checked.Store(now)
	if changed {
		a.bump()
	}
	if running || !known {
		g.game.Store(now)
		if !g.on.Load() {
			g.poke()
		}
	}
	return running, known
}

// gameNow is the last look for the game.
func (a *app) gameNow() (running, known bool) {
	if a.gate.checked.Load() == 0 {
		return a.lookForGame()
	}
	return a.gate.running.Load(), a.gate.known.Load()
}

// netLoop opens and closes what only runs while the app is awake: the built-in Tailscale to a tailnet-only server
// and the overlay window (a crew without a server does the same for itself in p2pLoop, told from here). It compares what should be with what is every two seconds, so a start that finishes after
// the app went back to rest is closed again, and a start that failed is tried again (with growing pauses).
func (a *app) netLoop() {
	n := &netRun{pause: netRetry}
	for {
		a.netStep(n)
		select {
		case <-a.gate.wake:
		case <-time.After(2 * time.Second):
		}
	}
}

type netRun struct {
	tried time.Time     // the last start of the built-in Tailscale
	pause time.Duration // before the next one, if that failed
	wasUp bool
}

func (a *app) netStep(n *netRun) {
	g := &a.gate
	on := a.awake()
	if on && !g.on.Load() {
		g.woke.Store(time.Now().UnixNano()) // before "on": awaitServer reads both
	}
	changed := g.on.Swap(on) != on
	a.mu.Lock()
	up := a.host2 != nil
	if changed && !on && a.lastErr == "network" { // at rest nobody asks the server: whether it answers now is not known
		a.lastErr = ""
	}
	a.mu.Unlock()
	switch {
	case !on && up:
		a.stopHostTailnet()
		log.Printf("tailnet server: at rest")
		up = false
	case on && !up && !g.starting.Load() && (changed || time.Since(n.tried) >= n.pause) && a.tailnetServer():
		if changed {
			n.pause = netRetry
		} else if n.pause < 5*time.Minute {
			n.pause *= 2
		}
		n.tried = time.Now()
		g.starting.Store(true)
		go func() {
			defer g.starting.Store(false)
			a.resumeHostTailnet()
			g.poke()
		}()
	}
	want := a.overlayWanted()
	if !want {
		a.stopOverlay() // does nothing when no window runs
	}
	a.mu.Lock()
	want = want && a.set.Overlay
	a.mu.Unlock()
	if !want {
		a.menuOver()
		a.cardsClose()
		a.windowStop(cardKind)
	} else if a.craftPinned() { // pinned before the game was there, or its window is gone
		a.cardWindow()
		a.pinBack()
	}
	if changed || up != n.wasUp {
		if on {
			a.mirror().soon() // the dashboard's copy: fresh at once
			a.nudge()         // the heartbeat: reports at once
		}
		a.p2pNudge() // a crew without a server opens or closes its way to the others (p2p.go p2pLoop)
		a.bump()
	}
	n.wasUp = up
}
