package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/p2p"
	"poecrew/tailnet"
	"poecrew/tailnet/apitest"
)

func testControl(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	return control.HTTPTestServer.URL
}

// A join that fails after the app was already in the crew's tailnet (nobody of the crew is awake) leaves nothing of
// that tailnet behind. Tailscale ignores a new key while a device is logged in: the next crew, joined or made here,
// would otherwise sit in the first one's tailnet, where nobody finds it.
func TestFailedJoinLeavesNoTailnet(t *testing.T) {
	url := testControl(t)
	id, err := p2p.LoadIdentity(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := p2p.CreateCrew(id, "Schläft", "Anna", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	code, err := n.MakeInviteWith("Ben", time.Hour, []string{"http://127.0.0.1:1"}, &p2p.TailnetAccess{Key: "tskey-auth-anna", Control: url})
	if err != nil {
		t.Fatal(err)
	}
	ben := testApp(t)
	if _, err := ben.p2pAction("join", p2pIn{Code: code, Name: "Ben", Consent: true}); err == nil {
		t.Fatal("joined a crew nobody of which is there")
	}
	if dirExists(filepath.Join(ben.p2pDir(), "tailnet")) || ben.set.P2PTSKey != "" || ben.set.P2PTSControl != "" || ben.p2pBuiltin() {
		t.Fatalf("left behind: folder %v, key %q, control %q", dirExists(filepath.Join(ben.p2pDir(), "tailnet")), ben.set.P2PTSKey, ben.set.P2PTSControl)
	}
}

// The setup guide run again with another Tailscale account (the first one was the wrong one): the app's device moves
// to the new tailnet. Run again with the same account it stays the device it is. Either way the standing invitation
// is made anew, since it carries the old access.
func TestSetupWithAnotherAccount(t *testing.T) {
	url := testControl(t)
	const token = "tskey-api-kSETUP-geheim"
	first, second := apitest.New("tskey-client-unused-x", ""), apitest.New("tskey-client-unused-y", "")
	for _, api := range []*apitest.API{first, second} {
		defer api.Close()
		api.APIToken = token
		api.Policy = `{}`
	}
	tsControlURL = url
	t.Cleanup(func() { tsAPIBase, tsControlURL = "", "" })
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna := testApp(t)
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Umzug", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(anna.p2pStop)
	setup := func(api *apitest.API) string {
		t.Helper()
		tsAPIBase, api.APIToken = api.URL, token
		anna.set.P2PCode = "alt"
		if _, err := anna.p2pAction("tailnet", p2pIn{Token: token}); err != nil {
			t.Fatal(err)
		}
		if anna.set.P2PCode != "" {
			t.Fatal("the standing invitation still carries the old access")
		}
		return anna.p2pNow().addr
	}
	a1 := setup(first)
	ip := strings.TrimPrefix(a1[:strings.LastIndexByte(a1, ':')], "http://")
	name := deviceName("Anna", anna.p2pNow().node.ID.ID()) + ".tail.ts.net"
	first.AddDevice(apitest.Device{NodeID: "anna", Name: name, Addresses: []string{ip}, Tags: []string{tailnet.DefaultTag}})
	if a2 := setup(first); a2 != a1 {
		t.Fatalf("the same account again: the device changed from %s to %s", a1, a2)
	}
	if a3 := setup(second); a3 == a1 {
		t.Fatal("another account: the device is still the one in the first tailnet")
	}
	if !dirExists(filepath.Join(anna.p2pDir(), "tailnet")) {
		t.Fatal("no device after the move")
	}
}

// A new crew after a deleted one has a standing invitation of its own, not still the old crew's.
func TestStandingInvitationOfNewCrew(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	t.Cleanup(a.p2pStop)
	t.Cleanup(a.ghostStop)
	code := func(crew string) string {
		t.Helper()
		if _, err := a.p2pAction("create", p2pIn{Crew: crew, Name: "Anna", Consent: true}); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		a.dashP2PJoinCode(w, a.p2pNow(), false)
		var out struct{ Code string }
		if json.Unmarshal(w.Body.Bytes(), &out); out.Code == "" {
			t.Fatalf("no code: %s", w.Body)
		}
		if _, inv, err := p2p.DecodeInvite(out.Code); err != nil || inv.CrewID != a.p2pNow().node.Store.CrewID() {
			t.Fatalf("the invitation shown for %q is another crew's (%v)", crew, err)
		}
		return out.Code
	}
	code("Alt")
	if _, err := a.p2pAction("end", p2pIn{Name: "Alt"}); err != nil {
		t.Fatal(err)
	}
	code("Neu")
}

// Left while nobody was there, and then the crew's network shuts this app's device out: what was to be passed on can
// reach nobody any more. The app gives up at once instead of trying the network for weeks, up to a minute each time.
func TestGhostGivesUpWhenShutOut(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	control := &testcontrol.Server{DERPMap: integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1"), AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	anna, ben := player(t), player(t)
	anna.set.P2PTSKey, anna.set.P2PTSControl = "tskey-auth-test", control.HTTPTestServer.URL
	anna.do(t, "create", p2pIn{Crew: "Netzcrew", Name: "Anna", Consent: true})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	waitFor(t, "they know each other", func() bool { return anna.members() == 2 && ben.members() == 2 })
	anna.rests()
	waitFor(t, "Anna rests", resting(anna))
	if out := ben.do(t, "leave", p2pIn{}); out["untold"] != true {
		t.Fatalf("nobody heard it, but: %v", out)
	}
	ben.ghostStop() // the app ends
	control.RequireAuth = true
	for _, d := range control.AllNodes() {
		d.KeyExpiry = time.Now().Add(-time.Minute)
		control.UpdateNode(d)
	}
	t0 := time.Now()
	again := ben.restarted(t)
	waitFor(t, "Ben's app gives up", func() bool {
		again.mu.Lock()
		defer again.mu.Unlock()
		return again.ghost == nil && again.set.P2PEndedAt == 0
	})
	if took := time.Since(t0); took > 10*time.Second {
		t.Errorf("gave up after %v", took.Round(time.Second))
	}
	waitFor(t, "its device is gone too", func() bool { return !dirExists(filepath.Join(again.p2pDir(), "tailnet")) }) // right after that
}

// Only the network shut the device out, nobody said that the player was removed: perhaps the access has run out. The
// crew's meeting point still takes the farewell, so it is told there.
func TestShutOutLeavesOverTheMeetingPoint(t *testing.T) {
	withHooks(t)
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true, Channel: testHook})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	waitFor(t, "Anna knows Ben", func() bool { return anna.members() == 2 })
	run := ben.p2pNow()
	run.mu.Lock()
	run.removed, run.shut = true, true // as p2pLoop notes it
	run.mu.Unlock()
	if out := ben.do(t, "leave", p2pIn{}); out["untold"] != nil {
		t.Fatalf("it is at the meeting point, but: %v", out)
	}
	waitFor(t, "Anna knows that Ben left", func() bool { anna.p2pNudge(); return anna.members() == 1 })
}

// Without a connection the built-in Tailscale tries for a minute. Whoever ends the crew here meanwhile, to leave, to
// uninstall or to quit the app, waited for that: uninstalling took a minute instead of its twenty seconds.
func TestEndingDoesNotWaitForTheWay(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	anna := crewOf(t, "Anna")[0]
	_, control, _ := slowTailscale(t)
	anna.do(t, "tailnet", p2pIn{Token: setupToken})
	run := anna.p2pNow()
	anna.rests()
	waitFor(t, "at rest", func() bool { run.mu.Lock(); defer run.mu.Unlock(); return !run.up })
	control.HTTPTestServer.Listener.Close() // no connection any more
	anna.wakes()
	waitFor(t, "the way is being opened", func() bool {
		if run.upMu.TryLock() {
			run.upMu.Unlock()
			return false
		}
		return true
	})
	began := time.Now()
	anna.p2pStop()
	if d := time.Since(began); d > 10*time.Second {
		t.Fatalf("ending the crew here took %v", d.Round(time.Second))
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.up || run.tn != nil {
		t.Fatal("the way is open after the end")
	}
}

// The creator's app goes from the crew's network for good (it leaves or is uninstalled): nobody tidies up there after
// that, so it does so once more. Only what is logged out and belongs to a player of this crew.
func TestLastOneTidiesUp(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	as := crewOf(t, "Anna", "Ben")
	anna, ben := as[0], as[1]
	benID := ben.p2pNow().node.ID.ID()
	ben.do(t, "leave", p2pIn{})
	api, _, _ := slowTailscale(t)
	anna.do(t, "tailnet", p2pIn{Token: setupToken})
	run := anna.p2pNow()
	past, never := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), "0001-01-01T00:00:00Z"
	add := func(id, name, expires string, addrs ...string) {
		api.AddDevice(apitest.Device{NodeID: id, Name: name, Tags: []string{tailnet.DefaultTag}, Expires: expires, Addresses: addrs})
	}
	run.mu.Lock()
	own := strings.TrimPrefix(run.addr, "http://")
	run.mu.Unlock()
	add("anna", deviceName("Anna", run.node.ID.ID()), never, own[:strings.LastIndexByte(own, ':')])
	add("ben", deviceName("Ben", benID), past)
	add("ben-again", deviceName("Ben", benID), never) // still connected
	add("server", "poecrew-server", past)
	add("eve", "poecrew-eve-zzzzzz", past) // another crew
	anna.p2pQuitTailnet(run, true)
	got := api.Removed()
	slices.Sort(got)
	if want := []string{"anna", "ben"}; !slices.Equal(got, want) {
		t.Fatalf("removed %v, want %v", got, want)
	}
}
