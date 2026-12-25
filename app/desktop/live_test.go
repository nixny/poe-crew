package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"poecrew/app/core"
)

func TestLiveNow(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, c := range []struct {
		name          string
		in            liveIn
		live, overlay bool
	}{
		{"nothing", liveIn{}, false, false},
		{"the game runs", liveIn{game: ago(5 * time.Second)}, true, true},
		{"the game ended a minute ago", liveIn{game: ago(time.Minute)}, true, true},
		{"the game ended three minutes ago", liveIn{game: ago(3 * time.Minute)}, false, false},
		{"the dashboard asked", liveIn{asked: ago(40 * time.Second)}, true, false},
		{"the dashboard was closed", liveIn{asked: ago(3 * time.Minute)}, false, false},
		{"an invitation was just made", liveIn{invite: ago(10 * time.Minute)}, true, false},
		{"an invitation from 20 minutes ago", liveIn{invite: ago(20 * time.Minute)}, false, false},
		{"an example card", liveIn{show: ago(30 * time.Second)}, false, true},
		{"an example card two minutes ago", liveIn{show: ago(2 * time.Minute)}, false, false},
		{"overlay started by hand", liveIn{free: true}, true, true},
		{"the assistant runs", liveIn{busy: true}, true, false},
	} {
		if got := liveNow(now, c.in); got != c.live {
			t.Errorf("%s: awake %v, want %v", c.name, got, c.live)
		}
		if got := overlayNow(now, c.in); got != c.overlay {
			t.Errorf("%s: overlay window %v, want %v", c.name, got, c.overlay)
		}
	}
}

func liveApp(t *testing.T, set *core.Settings) *app {
	set.Onboarded = true
	a := &app{settingsPath: filepath.Join(t.TempDir(), "settings.json"), set: set, wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	a.gate.wake = make(chan struct{}, 1)
	return a
}

func woken(a *app) bool {
	select {
	case <-a.gate.wake:
		return true
	default:
		return false
	}
}

// What keeps the app awake comes from the settings and from who asked last.
func TestAwake(t *testing.T) {
	a := liveApp(t, &core.Settings{})
	if a.awake() || a.overlayWanted() {
		t.Fatal("nothing asked and no game: the app should rest")
	}
	a.gate.seen(&a.gate.asked)
	if !a.awake() || a.overlayWanted() || !woken(a) {
		t.Fatal("the dashboard asked: awake at once, but no overlay window for it")
	}
	a = liveApp(t, &core.Settings{})
	a.gate.seen(&a.gate.show)
	if a.awake() || !a.overlayWanted() {
		t.Fatal("an example card: the overlay window, and no connection for it")
	}
	// Started by hand counts only while the overlay is switched on at all.
	a = liveApp(t, &core.Settings{OverlayAnyTime: true})
	if a.awake() {
		t.Fatal("cards without the game, but the overlay is off: rest")
	}
	a = liveApp(t, &core.Settings{Overlay: true, OverlayAnyTime: true})
	if !a.awake() || !a.overlayWanted() {
		t.Fatal("the overlay started by hand keeps the app awake")
	}
	a = liveApp(t, &core.Settings{Overlay: true, Watcher: true})
	if !a.awake() {
		t.Fatal("a viewer's overlay keeps the app awake")
	}
	a = liveApp(t, &core.Settings{})
	a.set.Onboarded = false
	if !a.awake() {
		t.Fatal("the assistant is not finished: awake")
	}
}

// The one look for the game: running wakes the app, not running leaves it at rest, and where it cannot be told the
// app stays awake as before.
func TestLookForGame(t *testing.T) {
	old := gameRunning
	defer func() { gameRunning = old }()
	a := liveApp(t, &core.Settings{})
	gameRunning = func() (bool, bool) { return false, true }
	if r, k := a.gameNow(); r || !k || a.awake() || woken(a) {
		t.Fatal("no game: rest")
	}
	gameRunning = func() (bool, bool) { return true, true }
	if r, _ := a.gameNow(); r {
		t.Fatal("gameNow is the last look, it must not look again")
	}
	if r, _ := a.lookForGame(); !r || !a.awake() || !a.overlayWanted() || !woken(a) {
		t.Fatal("the game runs: awake at once")
	}
	gameRunning = func() (bool, bool) { return false, true }
	a.lookForGame()
	if !a.awake() {
		t.Fatal("the game just ended: still awake for what its end sends")
	}
	a.gate.game.Store(time.Now().Add(-liveAfterGame - time.Second).UnixNano())
	if a.awake() {
		t.Fatal("two minutes after the game: rest")
	}
	b := liveApp(t, &core.Settings{})
	gameRunning = func() (bool, bool) { return false, false }
	b.lookForGame()
	if !b.awake() {
		t.Fatal("the game cannot be looked for: awake, as before")
	}
}

// A tailnet-only server is asked only once the built-in Tailscale is up; every other server right away.
func TestOnline(t *testing.T) {
	a := liveApp(t, &core.Settings{Server: "http://100.64.0.5:8090", ServerTSKey: "k", Token: "t"})
	if a.online() {
		t.Fatal("at rest: not online")
	}
	a.gate.seen(&a.gate.asked)
	if !a.tailnetServer() || a.serverReady() || a.online() {
		t.Fatal("awake, but the built-in Tailscale is not up yet: not online")
	}
	a.host2 = &hostTailnet{}
	if !a.online() {
		t.Fatal("awake and connected: online")
	}
	a.host2 = nil
	a.set.Server = "https://crew.example" // a key left over from an earlier server does not hold this one back
	if a.tailnetServer() || !a.online() {
		t.Fatal("a server on the internet needs no built-in Tailscale")
	}
	a.set.Server, a.set.ServerTSKey = "http://100.64.0.5:8090", ""
	if a.tailnetServer() {
		t.Fatal("no key and no kept connection: not a tailnet-only server")
	}
	os.MkdirAll(filepath.Join(filepath.Dir(a.settingsPath), "tailnet-server"), 0o700)
	if !a.tailnetServer() {
		t.Fatal("the kept connection of a tailnet-only server counts without the key")
	}
}

// One pass of netLoop: it notes the waking for the pages and the loops, and goes back to rest.
func TestNetStep(t *testing.T) {
	a := liveApp(t, &core.Settings{Server: "https://crew.example", Token: "t"})
	n := &netRun{pause: netRetry}
	a.netStep(n)
	if a.gate.on.Load() || a.changes.Load() != 0 {
		t.Fatal("at rest nothing changes")
	}
	a.gate.seen(&a.gate.asked)
	a.netStep(n)
	if !a.gate.on.Load() || a.gate.woke.Load() == 0 || a.changes.Load() != 1 {
		t.Fatal("awake: noted, and the page is told")
	}
	select {
	case <-a.wake:
	default:
		t.Fatal("awake: the heartbeat reports at once")
	}
	a.netStep(n)
	if a.changes.Load() != 1 {
		t.Fatal("still awake: nothing new")
	}
	a.gate.asked.Store(time.Now().Add(-liveAfterAsk - time.Second).UnixNano())
	a.netStep(n)
	if a.gate.on.Load() || a.changes.Load() != 2 {
		t.Fatal("nobody asks any more: back to rest")
	}
	// awaitServer does not hold up a server that needs no built-in Tailscale.
	t0 := time.Now()
	a.awaitServer()
	if time.Since(t0) > 200*time.Millisecond {
		t.Fatal("awaitServer waited without a tailnet-only server")
	}
}

// With a connection that is not being started, a dashboard read is not held up: only the second it gives netLoop
// right after a waking.
func TestAwaitServerGivesUp(t *testing.T) {
	a := liveApp(t, &core.Settings{Server: "http://100.64.0.5:8090", ServerTSKey: "k", Token: "t"})
	a.gate.seen(&a.gate.asked)
	a.gate.on.Store(true) // awake for a while, the start failed: nothing is on its way
	t0 := time.Now()
	a.awaitServer()
	if d := time.Since(t0); d > 300*time.Millisecond {
		t.Fatalf("awaitServer waited %s for a connection nobody is starting", d)
	}
	a.gate.starting.Store(true)
	go func() {
		time.Sleep(300 * time.Millisecond)
		a.mu.Lock()
		a.host2 = &hostTailnet{}
		a.mu.Unlock()
	}()
	t0 = time.Now()
	a.awaitServer()
	if d := time.Since(t0); d < 250*time.Millisecond || d > 2*time.Second {
		t.Fatalf("awaitServer should wait for the start in progress, waited %s", d)
	}
}

// The open page hears when the game comes or goes (it asks for the change counter every two seconds): it kept saying
// "PoE2 läuft nicht" for up to half a minute after the game had started. A look that finds nothing new tells nothing.
func TestGameLookTellsThePage(t *testing.T) {
	old := gameRunning
	defer func() { gameRunning = old }()
	a := testApp(t)
	gameRunning = func() (bool, bool) { return false, true }
	a.lookForGame()
	n := a.changes.Load()
	a.lookForGame()
	if got := a.changes.Load(); got != n {
		t.Fatalf("nothing changed, the page was told %d times", got-n)
	}
	gameRunning = func() (bool, bool) { return true, true }
	a.lookForGame()
	if got := a.changes.Load(); got != n+1 {
		t.Fatalf("the game started, the page was told %d times", got-n)
	}
	a.lookForGame()
	gameRunning = func() (bool, bool) { return false, true }
	a.lookForGame()
	if got := a.changes.Load(); got != n+2 {
		t.Fatalf("the game ended, the page was told %d times in all", got-n)
	}
}
