package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/p2p"
)

// ghostApp is the app of a player who has just created the crew "Weg".
func ghostApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	a.set.Onboarded = true
	a.gate.seen(&a.gate.asked)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Weg", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	t.Cleanup(a.ghostStop)
	return a
}

func (a *app) restarted(t *testing.T) *app {
	a.mu.Lock()
	set := *a.set // the new app has settings of its own, read from the file; the old one's last round may still end
	a.mu.Unlock()
	b := &app{settingsPath: a.settingsPath, set: &set, wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	t.Cleanup(b.p2pStop)
	t.Cleanup(b.ghostStop)
	b.gate.seen(&b.gate.asked)
	b.resumeP2P()
	return b
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

// A new crew right after deleting one: the ghost's last round may still wait for a member who does not answer. When
// it is over, it must not write the deleted crew over the new one.
func TestGhostLeavesNewCrewAlone(t *testing.T) {
	a := ghostApp(t)
	hold, in := make(chan struct{}), make(chan struct{}, 100)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in <- struct{}{}
		<-hold
		http.Error(w, "x", http.StatusInternalServerError)
	}))
	defer slow.Close()
	a.mu.Lock()
	a.set.P2PPeers = []string{slow.URL}
	a.mu.Unlock()
	if _, err := a.p2pAction("end", p2pIn{Name: "Weg"}); err != nil {
		t.Fatal(err)
	}
	<-in
	if _, err := a.p2pAction("create", p2pIn{Crew: "Neu", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	_, path, _ := a.p2pPaths()
	name := func() string {
		s, err := p2p.LoadStore(path)
		if err != nil {
			return err.Error()
		}
		d, _ := s.Doc()
		return d.Name
	}
	a.mu.Lock()
	a.set.P2PPeers = nil
	a.mu.Unlock()
	close(hold)
	waitFor(t, "the new crew is on disk", func() bool { return name() == "Neu" })
	time.Sleep(1500 * time.Millisecond) // the old round ends
	if got := name(); got != "Neu" {
		t.Fatalf("on disk is %q again", got)
	}
}

// Creating or joining that is refused at once (no name, no consent, a code nobody can read) leaves the ghost alone.
func TestRefusedCreateKeepsGhost(t *testing.T) {
	a := ghostApp(t)
	a.mu.Lock()
	a.lastErr = "p2p.start" // the crew's way was not open
	a.mu.Unlock()
	if _, err := a.p2pAction("end", p2pIn{Name: "Weg"}); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	says := a.lastErr
	a.mu.Unlock()
	if says != "" {
		t.Fatalf("the crew is over, and the page still says %q", says)
	}
	for _, x := range []struct {
		do string
		in p2pIn
	}{{"create", p2pIn{Crew: "Neu", Consent: true}}, {"create", p2pIn{Name: "Anna", Consent: true}},
		{"create", p2pIn{Crew: "Neu", Name: "Anna"}}, {"join", p2pIn{Code: "x", Name: "Anna", Consent: true}}} {
		if _, err := a.p2pAction(x.do, x.in); err == nil {
			t.Fatalf("%s %+v was accepted", x.do, x.in)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ghost == nil || a.set.P2PEndedAt == 0 {
		t.Fatal("a refused try ended the ghost")
	}
}

// The app ends in the middle of deleting: the crew is marked as deleted, but the settings still have it on. The next
// start finishes the deletion instead of showing the crew as alive.
func TestDeletionFinishesAfterRestart(t *testing.T) {
	a := ghostApp(t)
	if _, err := a.p2pNow().node.UpdateCrew(func(d *p2p.CrewDoc) error { d.Ended = true; return nil }); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	run := a.p2p
	a.p2p = nil
	a.mu.Unlock()
	a.p2pDown(run)
	_, path, _ := a.p2pPaths()
	if err := run.node.Store.Save(path); err != nil {
		t.Fatal(err)
	}
	b := a.restarted(t)
	waitFor(t, "the deletion is finished", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.p2p == nil && b.ghost != nil && !b.set.P2P && b.set.P2PEndedAt != 0
	})
}

// A crew over Discord is deleted while the friend's app rests: the friend hears of it at the next start, also when the
// creator's app was restarted in between. Its last round and its ghost never use the meeting point at the same time,
// and a new crew at the same webhook has nothing of the old one.
func TestGhostAtMeetingPoint(t *testing.T) {
	f := withHooks(t)
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Weg", Name: "Anna", Consent: true, Channel: testHook})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	ben.rests()
	waitFor(t, "Ben rests", func() bool { return ben.p2pState()["resting"] == true })
	time.Sleep(time.Second)
	f.mu.Lock()
	f.most = 0
	f.mu.Unlock()
	anna.do(t, "end", p2pIn{Name: "Weg"})
	time.Sleep(3 * time.Second)
	if _, most := f.count(); most > 1 {
		t.Fatal("two exchanges at once")
	}
	anna.ghostStop()
	anna = anna.restarted(t)
	ben.wakes()
	waitFor(t, "Ben's app left the crew", func() bool { return ben.p2pNow() == nil })
	anna.do(t, "create", p2pIn{Crew: "Neu", Name: "Anna", Consent: true, Channel: testHook})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	ben.dies()
	waitFor(t, "the new crew works", func() bool { return anna.deathsOf(ben) == 1 })
}

// The ghost over the built-in Tailscale: the key is gone from the settings, the app restarts, and the member who
// rested still hears of it at the address they know. A private control server stands in for Tailscale's.
func TestGhostOverBuiltInTailscaleAfterRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)

	anna, ben := testApp(t), testApp(t)
	for _, a := range []*app{anna, ben} {
		a.set.Onboarded = true
		a.gate.seen(&a.gate.asked)
		t.Cleanup(a.p2pStop)
	}
	anna.set.P2PTSKey, anna.set.P2PTSControl = "tskey-auth-test", control.HTTPTestServer.URL
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Weg", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	out, err := anna.p2pAction("invite", p2pIn{Name: "Ben", Days: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ben.p2pAction("join", p2pIn{Code: out.(map[string]any)["code"].(string), Name: "Ben", Consent: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "Ben knows Anna's address", func() bool { return len(ben.p2pNow().node.Store.Addrs(ben.p2pNow().node.ID.ID())) > 0 })
	run := ben.p2pNow()
	ben.gate.asked.Store(time.Now().Add(-time.Hour).UnixNano())
	ben.p2pNudge()
	waitFor(t, "Ben rests", func() bool { run.mu.Lock(); defer run.mu.Unlock(); return !run.up })

	addr := anna.p2pNow().addr
	if _, err := anna.p2pAction("end", p2pIn{Name: "Weg"}); err != nil {
		t.Fatal(err)
	}
	anna.ghostStop() // the app ends
	if anna.set.P2PTSKey != "" || !dirExists(filepath.Join(anna.p2pDir(), "tailnet")) {
		t.Fatal("the key should be gone and the device's folder still there")
	}
	again := anna.restarted(t)
	again.mu.Lock()
	g := again.ghost
	again.mu.Unlock()
	if g == nil {
		t.Fatal("no ghost after the restart")
	}
	waitFor(t, "the ghost's way opens without a key", func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.up && g.tn != nil })
	if g.addr != addr {
		t.Fatalf("the ghost has another address: %s, before %s", g.addr, addr)
	}
	ben.gate.seen(&ben.gate.asked)
	ben.p2pNudge()
	waitFor(t, "Ben hears of it and leaves", func() bool { return ben.p2pNow() == nil })
	again.ghostEnd()
	if dirExists(filepath.Join(anna.p2pDir(), "tailnet")) {
		t.Fatal("the device's folder should be gone after the ghost's end")
	}
}
