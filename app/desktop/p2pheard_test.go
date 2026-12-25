package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
)

// mate is another player's app: its node behind an address, and it can have a newer version of the exchange.
type mate struct {
	n     *p2p.Node
	srv   *httptest.Server
	newer atomic.Bool
}

func newMate(t *testing.T, n *p2p.Node, name string) *mate {
	t.Helper()
	m := &mate{n: n}
	h := n.Handler()
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.newer.Load() {
			w.Header().Set("X-PoeCrew-P2P-Version", "99")
			w.WriteHeader(http.StatusUpgradeRequired)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(m.srv.Close)
	if _, err := n.SetProfile(p2p.Profile{Name: name, Addrs: []string{m.srv.URL}}); err != nil {
		t.Fatal(err)
	}
	return m
}

func mateID(t *testing.T) *p2p.Identity {
	t.Helper()
	id, err := p2p.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mateJoins(t *testing.T, code, name string) *mate {
	t.Helper()
	n, err := p2p.JoinCrew(t.Context(), mateID(t), code, name, &p2p.Blobs{Dir: t.TempDir()}, nil, time.Now())
	if err != nil {
		t.Fatalf("%s joins: %v", name, err)
	}
	return newMate(t, n, name)
}

// quietRun is an app in a crew whose rounds the test makes itself.
func quietRun(t *testing.T, code string) (*app, *p2pRun) {
	t.Helper()
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	n, err := p2p.JoinCrew(t.Context(), mateID(t), code, "Cleo", &p2p.Blobs{Dir: t.TempDir()}, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a := testApp(t)
	run := a.p2pRunOf(n, false)
	if err := a.p2pUp(run, nil); err != nil {
		t.Fatal(err)
	}
	a.p2p, a.set.P2P, a.set.P2PName = run, true, "Cleo"
	t.Cleanup(func() { a.p2pDown(run) })
	a.p2pAnnounce()
	return a, run
}

func mateCrew(t *testing.T) (anna, ben *mate, code string) {
	t.Helper()
	n, err := p2p.CreateCrew(mateID(t), "Testcrew", "Anna", &p2p.Blobs{Dir: t.TempDir()}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	anna = newMate(t, n, "Anna")
	if code, err = n.MakeInvite("", time.Hour, []string{anna.srv.URL}); err != nil {
		t.Fatal(err)
	}
	ben = mateJoins(t, code, "Ben")
	if err := ben.n.Sync(t.Context(), anna.srv.URL); err != nil {
		t.Fatal(err)
	}
	return anna, ben, code
}

// One member's word that this app is too old does not count against the others who still talk to it, and what was believed
// is taken back. The creator's word counts, also while they are away.
func TestWhoSaysOutdated(t *testing.T) {
	anna, ben, code := mateCrew(t)
	cleo, run := quietRun(t, code)
	round := func(what string, reached int, want bool) {
		t.Helper()
		n, _, _ := cleo.syncAll(run, 5*time.Second)
		if got := cleo.p2pState()["outdated"]; n != reached || got != want {
			t.Errorf("%s: reached %d, outdated %v", what, n, got)
		}
	}
	round("all the same", 2, false)
	ben.newer.Store(true)
	round("Ben alone says so", 1, false)
	anna.newer.Store(true)
	round("everybody says so", 0, true)
	ben.newer.Store(false)
	round("the creator says so", 1, true)
	anna.newer.Store(false)
	round("nobody any more", 2, false)

	anna.newer.Store(true)
	round("the creator again", 1, true)
	anna.srv.Close()
	round("the creator is away", 1, true)
	ben.srv.Close()
	round("nobody is there", 0, true)
}

func TestOneMemberSaysOutdated(t *testing.T) {
	anna, ben, code := mateCrew(t)
	cleo, run := quietRun(t, code)
	cleo.syncAll(run, 5*time.Second)
	at := anna.srv.Config.Handler
	var away atomic.Bool
	anna.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if away.Load() {
			http.Error(w, "", http.StatusBadGateway)
			return
		}
		at.ServeHTTP(w, r)
	})
	ben.newer.Store(true)
	away.Store(true)
	if cleo.syncAll(run, 5*time.Second); cleo.p2pState()["outdated"] != true {
		t.Error("nobody else is there: perhaps he is right")
	}
	away.Store(false)
	if cleo.syncAll(run, 5*time.Second); cleo.p2pState()["outdated"] != false {
		t.Error("Anna still talks to this app, and Ben is believed")
	}
}

// The others are there and none of them ever asks this app anything: it cannot be reached. That is known also after a new
// start, until somebody comes through.
func TestHeard(t *testing.T) {
	anna, ben, code := mateCrew(t)
	cleo, run := quietRun(t, code)
	state := func(what string, want any) {
		t.Helper()
		if got := cleo.p2pState()["heard"]; got != want {
			t.Errorf("%s: %v", what, got)
		}
	}
	state("nobody was there yet", "open")
	now := time.Now()
	rounds := func(n int, every time.Duration, who ...string) {
		for range n {
			now = now.Add(every)
			on := map[string]bool{}
			for _, id := range who {
				on[id] = true
			}
			cleo.heardCheck(run, on, now)
		}
	}
	a, b := anna.n.ID.ID(), ben.n.ID.ID()
	rounds(4, 30*time.Second, a)
	state("Anna is there for a minute and a half", "open")
	rounds(3, 30*time.Second)
	rounds(3, 30*time.Second, a)
	rounds(3, 30*time.Second, b)
	state("one after the other, each briefly", "open")
	rounds(1, 9*time.Hour, b)
	state("the PC slept", "open")
	rounds(200, 100*time.Millisecond, b)
	state("many rounds in a moment", "no")

	// It stays through a new start, and is of this crew and this address only.
	set, err := core.LoadSettings(cleo.settingsPath)
	if err != nil || set.P2PHeard == nil || set.P2PHeard.Yes {
		t.Fatalf("saved: %+v %v", set, err)
	}
	was := run.addr
	run.addr = "http://100.64.0.9:47823"
	state("another address", "open")
	run.addr = ""
	state("no address", nil)
	run.addr, run.discord = was, true
	state("only Discord", nil)
	run.discord = false
	state("as before", "no")

	// Ben comes through.
	if err := ben.n.Sync(t.Context(), was); err != nil {
		t.Fatal(err)
	}
	state("Ben was here", "yes")
	rounds(4, 30*time.Second, a, b)
	state("and may come again any moment", "yes")
	rounds(2, 30*time.Second, a, b)
	state("since then nobody", "no")

	// With the built-in Tailscale there is nothing in between.
	cleo.set.P2PHeard, run.builtin = nil, true
	rounds(9, 30*time.Second, a, b)
	state("built in", "open")
}

// The same with the app's own rounds.
func TestHeardInTheLoop(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	was := heardAfter
	heardAfter = time.Second
	t.Cleanup(func() { heardAfter = was })
	_, ben, code := mateCrew(t)
	cleo := player(t)
	cleo.do(t, "join", p2pIn{Code: code, Name: "Cleo", Consent: true})
	waitFor(t, "nobody asks", func() bool { cleo.p2pNudge(); return cleo.p2pState()["heard"] == "no" })
	run := cleo.p2pNow()
	run.mu.Lock()
	addr := run.addr
	run.mu.Unlock()
	if err := ben.n.Sync(t.Context(), addr); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "Ben was here", func() bool { return cleo.p2pState()["heard"] == "yes" })
}

// The first code of a crew leads only to its creator. Shown again it leads to everybody, so that a friend can join while
// the creator is away; the one given away before still counts.
func TestCodeLeadsToEverybody(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna := player(t)
	anna.do(t, "create", p2pIn{Crew: "Testcrew", Name: "Anna", Consent: true})
	run := anna.p2pNow()
	show := func() (string, p2p.InviteCode, p2p.Invite) {
		t.Helper()
		w := httptest.NewRecorder()
		anna.dashP2PJoinCode(w, run, false)
		anna.mu.Lock()
		code := anna.set.P2PCode
		anna.mu.Unlock()
		c, inv, err := p2p.DecodeInvite(code)
		if err != nil || w.Code != 200 {
			t.Fatalf("%d %v", w.Code, err)
		}
		return code, c, inv
	}
	first, c, inv := show()
	if len(c.Peers) != 1 {
		t.Fatalf("%v", c.Peers)
	}
	ben := mateJoins(t, first, "Ben")
	if err := ben.n.Sync(t.Context(), c.Peers[0]); err != nil {
		t.Fatal(err)
	}
	second, c2, inv2 := show()
	if len(c2.Peers) != 2 || !slices.Contains(c2.Peers, ben.srv.URL) || !slices.Contains(c2.Peers, c.Peers[0]) {
		t.Fatalf("%v", c2.Peers)
	}
	if d := inv2.Expires - inv.Expires; d < -2 || d > 2 || inv2.Epoch != inv.Epoch {
		t.Errorf("it runs out %d seconds later, epoch %d after %d", d, inv2.Epoch, inv.Epoch)
	}
	if again, _, _ := show(); again != second {
		t.Error("another code although nothing changed")
	}
	mateJoins(t, first, "Cleo")

	// It lets into the same tailnet: no new key at Tailscale for it.
	c.Tailnet = &p2p.TailnetAccess{Key: "tskey-auth-test", Control: "https://example.org"}
	now := anna.p2pCodeNow(run, c, inv)
	if c3, _, err := p2p.DecodeInvite(now); err != nil || c3.Tailnet == nil || *c3.Tailnet != *c.Tailnet {
		t.Errorf("%+v %v", c3.Tailnet, err)
	}
	inv.Epoch--
	if anna.p2pCodeNow(run, c, inv) != "" {
		t.Error("a withdrawn code comes to life again")
	}

	anna.p2pStop()
	if _, err := p2p.JoinCrew(t.Context(), mateID(t), first, "Dora", nil, nil, time.Now()); err == nil {
		t.Error("the first code leads somewhere without Anna")
	}
	dora := mateJoins(t, second, "Dora")
	if !ben.n.Store.IsMember(dora.n.ID.ID()) {
		t.Error("Ben did not let Dora in")
	}
}
