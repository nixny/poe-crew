package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/app/core"
	"poecrew/crewstate"
	"poecrew/p2p"
	"poecrew/tailnet"
	"poecrew/tailnet/apitest"
)

// Managing a crew without a server in the app, case by case (the final acceptance of 23.12.). The rules themselves:
// p2p/manage_test.go.

func (a *app) id() string { return a.p2pNow().node.ID.ID() }

// members is how many players the app shows in the crew, -1 without one.
func (a *app) members() int {
	if run := a.p2pNow(); run != nil {
		return len(run.node.Store.MemberIDs())
	}
	return -1
}

func (a *app) isCreator() bool { return a.p2pNow() != nil && a.p2pState()["creator"] == true }

// resting: the app says so, and its listener is closed too (p2pDown does that a moment later, and until then the app can
// still be reached).
func resting(a *app) func() bool {
	return func() bool {
		if a.p2pState()["resting"] != true {
			return false
		}
		run := a.p2pNow()
		run.upMu.Lock()
		defer run.upMu.Unlock()
		return true
	}
}

// crewOf is a crew of apps that reach each other on this PC (an installed Tailscale's place), the first its creator.
func crewOf(t *testing.T, names ...string) []*app {
	t.Helper()
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	var as []*app
	for i, n := range names {
		a := player(t)
		if i == 0 {
			a.do(t, "create", p2pIn{Crew: "Funk", Name: n, Consent: true})
			waitFor(t, "the creator's way is open", func() bool { return a.p2pState()["addr"] != "" })
		} else {
			a.do(t, "join", p2pIn{Code: as[0].code(t), Name: n, Consent: true})
		}
		as = append(as, a)
	}
	for _, a := range as {
		waitFor(t, "everyone knows everyone", func() bool { return a.members() == len(as) && len(a.p2pPeers(a.p2pNow())) == len(as)-1 })
	}
	return as
}

// The creator cannot leave the others without anyone who manages the crew, neither in the app nor in the dashboard.
// After handing it over they can.
func TestCreatorHandsOverAndLeaves(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo")
	anna, ben, cleo := as[0], as[1], as[2]
	if _, err := anna.p2pAction("leave", p2pIn{}); p2pErrCode(err) != "crew.creator_must_transfer" || anna.p2pNow() == nil {
		t.Fatalf("the creator left: %v", err)
	}
	if _, err := ben.p2pAction("handover", p2pIn{ID: ben.id()}); err == nil {
		t.Fatal("a member took the crew")
	}
	benID := ben.id()
	anna.do(t, "handover", p2pIn{ID: benID})
	waitFor(t, "Ben manages the crew", ben.isCreator)
	if _, err := anna.p2pAction("remove", p2pIn{ID: cleo.id()}); p2pErrCode(err) != "p2p.not_creator" {
		t.Fatalf("the old creator still manages: %v", err)
	}
	if _, err := anna.p2pAction("invite", p2pIn{Days: 1}); p2pErrCode(err) != "p2p.not_creator" {
		t.Fatalf("the old creator still invites: %v", err)
	}
	if out := anna.do(t, "leave", p2pIn{}); out["untold"] != nil {
		t.Fatalf("both were there: %v", out)
	}
	for _, a := range []*app{ben, cleo} {
		waitFor(t, "Anna is gone for the others", func() bool { return a.members() == 2 && len(a.p2pPeers(a.p2pNow())) == 1 })
	}
	ben.do(t, "remove", p2pIn{ID: cleo.id()})
	waitFor(t, "Cleo is out", func() bool { return cleo.p2pState()["refused"] == 1 && ben.members() == 1 })
	if out := ben.do(t, "leave", p2pIn{}); out["untold"] != nil || ben.p2pNow() != nil { // the last one
		t.Fatalf("the last one leaves: %v", out)
	}
}

// Handed over and left while nobody else's app is awake: the old creator's app tells the first one who comes, also
// after a restart. Before, nobody would ever have known who manages the crew.
func TestHandOverWhileAllRest(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo")
	anna, ben, cleo := as[0], as[1], as[2]
	benID := ben.id()
	ben.rests()
	cleo.rests()
	waitFor(t, "Ben rests", resting(ben))
	waitFor(t, "Cleo rests", resting(cleo))
	anna.do(t, "handover", p2pIn{ID: benID})
	if out := anna.do(t, "leave", p2pIn{}); out["untold"] != true || anna.p2pNow() != nil {
		t.Fatalf("nobody heard it, but: %v", out)
	}
	if st := anna.p2pState(); st["on"] != false || st["leaving"] != true || st["passing"] != false {
		t.Fatalf("Anna's page: %v", st)
	}
	anna.ghostStop() // the app ends
	again := anna.restarted(t)
	cleo.wakes()
	waitFor(t, "Cleo heard both", func() bool {
		again.p2pNudge() // its address here is a new one, so Cleo's app cannot ask; in a tailnet it stays the same
		d, _ := cleo.p2pNow().node.Store.Doc()
		return d.Creator == benID && cleo.members() == 2
	})
	ben.wakes()
	waitFor(t, "Ben manages the crew", func() bool { return ben.isCreator() && ben.members() == 2 })
	waitFor(t, "Anna's app has done its part", func() bool { // the creator knows it
		again.p2pNudge() // by itself it looks every 30 seconds, as long as this waits
		again.mu.Lock()
		defer again.mu.Unlock()
		return again.ghost == nil && again.set.P2PEndedAt == 0
	})
}

// Removed while the app rests and in the middle of an event: the player sees it when the app wakes, keeps what the crew
// has of him, and comes back with a new code without losing anything.
func TestRemovedAndInvitedAgain(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo")
	anna, ben, cleo := as[0], as[1], as[2]
	benID := ben.id()
	ben.dies()
	waitFor(t, "Ben's death", func() bool { return anna.deathsOf(ben) == 1 && cleo.deathsOf(ben) == 1 })
	old := anna.code(t)
	if out, err := ben.p2pAction("code", p2pIn{Code: old}); err != nil || out.(map[string]any)["out"] != false {
		t.Fatalf("a member's look at the crew's code: %v %v", out, err)
	}
	ben.dies() // at the same moment
	anna.do(t, "remove", p2pIn{ID: benID})
	if out, err := anna.p2pAction("remove", p2pIn{ID: benID}); p2pErrCode(err) != "p2p.unknown_player" {
		t.Fatalf("removed twice: %v %v", out, err)
	}
	waitFor(t, "Cleo knows it", func() bool { return cleo.members() == 2 })
	waitFor(t, "Ben's app says so", func() bool {
		ben.p2pNudge() // else with its next round, up to 30 seconds later
		st := ben.p2pState()
		return st["refused"] == 2 && st["reached"] == 0
	})
	if a, c := anna.deathsOf(ben), cleo.deathsOf(ben); a != c || a < 1 {
		t.Fatalf("Ben's deaths: %d at Anna, %d at Cleo", a, c)
	}
	kept := anna.deathsOf(ben)
	ben.dies()                          // out: that is his own business
	time.Sleep(1100 * time.Millisecond) // records tell seconds apart, and nobody is out and in again within one

	if _, err := ben.p2pAction("join", p2pIn{Code: old, Consent: true}); err == nil {
		t.Fatal("back with the old code")
	}
	// The page learns that this code is a way back in, and asks: without the yes the app does not join anew.
	if out, err := ben.p2pAction("code", p2pIn{Code: anna.code(t)}); err != nil || out.(map[string]any)["out"] != true || out.(map[string]any)["tailscale"] != true {
		t.Fatalf("a removed player's look at the new code: %v %v", out, err)
	}
	if _, err := ben.p2pAction("join", p2pIn{Code: anna.code(t)}); !errors.Is(err, errNoConsent) || ben.p2pNow() == nil {
		t.Fatalf("without asking: %v", err)
	}
	ben.do(t, "join", p2pIn{Code: anna.code(t), Consent: true}) // his page still shows the crew; he does not leave first
	if ben.id() != benID || ben.deathsOf(ben) != kept {
		t.Fatalf("Ben is back with %d deaths, want %d", ben.deathsOf(ben), kept)
	}
	ben.dies()
	waitFor(t, "together again", func() bool {
		return anna.deathsOf(ben) == kept+1 && cleo.deathsOf(ben) == kept+1 && anna.members() == 3 && ben.p2pState()["reached"] == 2
	})
}

// The page tells a removed player (refused == tried) also while a friend's app is off, which can say nothing: before,
// it told them only once every single one had answered, so mostly never.
func TestRemovedWhileAFriendIsAway(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo")
	anna, ben, cleo := as[0], as[1], as[2]
	told := func() bool {
		st := ben.p2pState()
		return st["reached"] == 0 && st["refused"].(int) > 0 && st["refused"] == st["tried"]
	}
	cleo.rests()
	waitFor(t, "Cleo rests", resting(cleo))
	ben.p2pNudge()
	waitFor(t, "Ben reaches Anna alone", func() bool { return ben.p2pState()["reached"] == 1 })
	anna.rests()
	waitFor(t, "Anna rests", resting(anna))
	ben.p2pNudge()
	waitFor(t, "Ben is alone", func() bool { return ben.p2pState()["reached"] == 0 })
	if told() {
		t.Fatal("nobody is there, and Ben's page says he was removed")
	}
	anna.wakes()
	ben.rests() // so Anna's app cannot tell him (TestRemovedHearsAtOnce): he finds out by asking
	waitFor(t, "Ben rests", resting(ben))
	anna.do(t, "remove", p2pIn{ID: ben.id()})
	ben.wakes()
	waitFor(t, "Ben's page says so", func() bool { ben.p2pNudge(); return told() })
	anna.rests()
	waitFor(t, "Anna rests again", resting(anna))
	for range 3 { // nobody is left who could say it: it still holds
		ben.p2pNudge()
		time.Sleep(700 * time.Millisecond)
		if !told() {
			t.Fatal("Ben's page has forgotten it")
		}
	}
}

// The creator's app tells the removed player's at once, and does not wait for its next round.
func TestRemovedHearsAtOnce(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo")
	anna, ben, cleo := as[0], as[1], as[2]
	anna.do(t, "remove", p2pIn{ID: ben.id()})
	t0 := time.Now()
	waitFor(t, "Ben's page says so", func() bool { st := ben.p2pState(); return st["refused"].(int) > 0 && st["refused"] == st["tried"] })
	if d := time.Since(t0); d > 3*time.Second {
		t.Fatalf("after %v", d)
	}
	if st := cleo.p2pState(); st["refused"] != 0 {
		t.Fatalf("Cleo's page: %v", st)
	}
}

// Who leaves and comes back continues where they were, though the last events reached only a friend who is away now.
func TestLeaveAndComeBack(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo")
	anna, ben, cleo := as[0], as[1], as[2]
	anna.rests()
	waitFor(t, "Anna rests", resting(anna))
	ben.dies()
	waitFor(t, "only Cleo has it", func() bool { return cleo.deathsOf(ben) == 1 })
	ben.do(t, "leave", p2pIn{})
	waitFor(t, "Cleo knows it", func() bool { return cleo.members() == 2 })
	cleo.rests()
	waitFor(t, "Cleo rests", resting(cleo))
	anna.wakes()
	waitFor(t, "Anna is back", func() bool { return anna.p2pState()["resting"] == false })
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	ben.dies()
	cleo.wakes()
	for _, a := range as {
		waitFor(t, "all have both", func() bool { return a.deathsOf(ben) == 2 && a.members() == 3 })
	}
}

// The crew of a creator whose app runs the tailnet by itself is handed over. The new creator's app cannot let anyone
// into that tailnet: it says so instead of giving away a key that opens nothing, and invites over Discord if the crew
// meets there. With a Tailscale of their own the crew moves over, each friend with a new code.
func TestHandOverOfABuiltInTailnet(t *testing.T) {
	if testing.Short() {
		t.Skip("starts local Tailscale control servers")
	}
	withHooks(t)
	const secret = "tskey-client-kCREW-geheim"
	api := apitest.New(secret, tailnet.DefaultTag)
	defer api.Close()
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := func() string {
		c := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
		c.HTTPTestServer = httptest.NewUnstartedServer(c)
		c.HTTPTestServer.Start()
		t.Cleanup(c.HTTPTestServer.Close)
		return c.HTTPTestServer.URL
	}
	first, second := control(), control()
	tsAPIBase, tsControlURL = api.URL, first
	t.Cleanup(func() { tsAPIBase, tsControlURL = "", "" })

	anna, ben, cleo := player(t), player(t), player(t)
	anna.set.P2PTSOAuth = secret
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true})
	for _, a := range []*app{ben, cleo} {
		a.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	}
	waitFor(t, "all are there", func() bool { return anna.members() == 3 && ben.members() == 3 && cleo.members() == 3 })
	anna.do(t, "handover", p2pIn{ID: ben.id()})
	waitFor(t, "Ben manages the crew", ben.isCreator)
	if anna.p2pState()["tailnet_lent"] == true || ben.p2pState()["tailnet_lent"] != true {
		t.Fatal("Ben's page has to say that he cannot let anyone in")
	}
	if _, err := ben.p2pAction("invite", p2pIn{Days: 1}); p2pErrCode(err) != "p2p.invite_tailnet" {
		t.Fatalf("Ben gives away a code that leads nowhere: %v", err)
	}
	ben.do(t, "meet", p2pIn{Channel: testHook})
	if need := ben.do(t, "code", p2pIn{Code: ben.code(t)}); need["tailscale"] != false || need["discord"] != true {
		t.Fatalf("Ben's code needs %v", need)
	}
	ben.do(t, "meet_off", p2pIn{})
	ben.dies()
	waitFor(t, "the crew goes on in the old tailnet", func() bool { return anna.deathsOf(ben) == 1 && cleo.deathsOf(ben) == 1 })

	// Ben's own Tailscale, set up with the guide: another tailnet.
	const token = "tskey-api-kSETUP-geheim"
	own := apitest.New("tskey-client-unused-x", "")
	defer own.Close()
	own.APIToken, own.Policy = token, `{"grants": [{"src": ["*"], "dst": ["*"], "ip": ["*"]}]}`
	tsAPIBase, tsControlURL = own.URL, second
	ben.do(t, "tailnet", p2pIn{Token: token})
	if ben.p2pState()["tailnet_lent"] == true {
		t.Fatal("Ben has his own access now")
	}
	code := "" // the one Cleo moves with
	for _, a := range []*app{anna, cleo} {
		if a == anna { // in the middle of a round: Cleo answers, Ben's old address does not any more
			a.p2pNudge()
			time.Sleep(3 * time.Second)
		}
		code = ben.code(t)
		a.do(t, "join", p2pIn{Code: code, Consent: true})
		waitFor(t, "moved over", func() bool { return a.p2pState()["reached"].(int) >= 1 && a.deathsOf(ben) == 1 })
		waitFor(t, "the old device is forgotten", func() bool { return !dirExists(filepath.Join(a.p2pDir(), "tailnet.old")) })
	}
	ben.dies()
	waitFor(t, "all are together again", func() bool { return anna.deathsOf(ben) == 2 && cleo.deathsOf(ben) == 2 && anna.members() == 3 })

	// The same code once more while the creator is away: the app is in that network with that very access, so it
	// stays as it is and says that the creator cannot be reached. It moved, got a new device there and said "taken
	// over" (found by the Mac session, 23.12.).
	ben.p2pStop()
	was := cleo.p2pNow()
	if _, err := cleo.p2pAction("join", p2pIn{Code: code, Consent: true}); err == nil || p2pErrCode(err) != "p2p.code_no_answer" {
		t.Fatalf("the same code while Ben is away: %v", err)
	}
	if cleo.p2pNow() != was || dirExists(filepath.Join(cleo.p2pDir(), "tailnet.old")) {
		t.Fatal("Cleo's app moved although it was where the code leads")
	}
}

// Codes that let nobody in, and joining while nobody can answer. Whatever went wrong, the app is as before: no crew, and
// the next good code works.
func TestCodesThatDoNotCount(t *testing.T) {
	as := crewOf(t, "Anna", "Ben")
	anna, ben := as[0], as[1]
	cleo := player(t)
	try := func(what, code, want string) {
		t.Helper()
		_, err := cleo.p2pAction("join", p2pIn{Code: code, Name: "Cleo", Consent: true})
		if got := p2pErrCode(err); err == nil || got != want || cleo.p2pNow() != nil || cleo.p2pState()["on"] != false {
			t.Errorf("%s: %s (%v), want %s; in a crew: %v", what, got, err, want, cleo.p2pNow() != nil)
		}
	}
	good := anna.code(t)
	try("nonsense", "hello", "p2p.invite_bad")
	try("cut off", good[:len(good)-9], "p2p.invite_bad")
	addr := anna.p2pState()["addr"].(string)
	expired, err := anna.p2pNow().node.MakeInvite("", -time.Minute, []string{addr})
	if err != nil {
		t.Fatal(err)
	}
	try("expired", expired, "p2p.invite_expired")
	anna.do(t, "renew_invite", p2pIn{Days: 7})
	// Whose address comes first in the code is chance, and until Ben has heard of it he still lets Cleo in (see p2p.Store).
	waitFor(t, "Ben knows too", func() bool {
		here, _ := anna.p2pNow().node.Store.Doc()
		there, _ := ben.p2pNow().node.Store.Doc()
		return there.InviteEpoch == here.InviteEpoch
	})
	try("withdrawn", good, "p2p.invite_withdrawn")

	good = anna.code(t)
	// The own crew's code once more: the player is in and stays, and that is no error (p2prejoin_test.go).
	if _, err := ben.p2pAction("join", p2pIn{Code: good, Name: "Ben", Consent: true}); err != nil || ben.members() != 2 {
		t.Errorf("the own crew's code once more: %v", err)
	}
	other := crewOf(t, "Dina")[0]
	if _, err := ben.p2pAction("join", p2pIn{Code: other.code(t), Name: "Ben", Consent: true}); p2pErrCode(err) != "p2p.already_in_crew" || ben.members() != 2 {
		t.Errorf("a second crew: %v", err)
	}
	anna.rests()
	ben.rests()
	waitFor(t, "Anna rests", resting(anna))
	waitFor(t, "Ben rests", resting(ben))
	try("nobody is awake", good, "p2p.unreachable")
	anna.wakes()
	waitFor(t, "Anna is back", func() bool { return anna.p2pState()["resting"] == false })
	cleo.do(t, "join", p2pIn{Code: good, Name: "Cleo", Consent: true})
	waitFor(t, "Cleo is in", func() bool { return anna.members() == 3 && cleo.members() == 3 })
}

// Playing together in a crew without a server: the game log's lines alone tell who was in the same instance.
func TestTogetherWithoutAServer(t *testing.T) {
	as := crewOf(t, "Anna", "Ben")
	anna, ben := as[0], as[1]
	now := time.Now().Unix()
	log := func(a *app, at int64, area, seed string) {
		a.p2pEvent(&core.LogEvent{Kind: "area_gen", AreaID: area, Seed: seed, At: at})
		a.p2pEvent(&core.LogEvent{Kind: "area_name", Area: area, At: at})
	}
	for i := range int64(10) { // both in one map after the other, ten minutes each
		at := now - 7200 + i*600
		log(anna, at, "MapHive", fmt.Sprint(100+i))
		log(ben, at+60, "MapHive", fmt.Sprint(100+i))
	}
	anna.p2pEvent(&core.LogEvent{Kind: "session_end", At: now - 7200 + 6000})
	ben.p2pEvent(&core.LogEvent{Kind: "session_end", At: now - 7200 + 6000})
	hours := func(a *app, id string) int {
		for _, p := range a.p2pNow().node.Store.APIStats(crewstate.StatsQuery{}).Players {
			if p.Account == id {
				return p.Values["together_h"]
			}
		}
		return -1
	}
	waitFor(t, "both apps show an hour together for both", func() bool { // 10 × 9 minutes
		return hours(anna, anna.id()) == 1 && hours(anna, ben.id()) == 1 && hours(ben, anna.id()) == 1 && hours(ben, ben.id()) == 1
	})
}

// A round of the old way that ends after the crew moved with a new code leaves the code's address alone.
func TestOldRoundKeepsTheNewAddress(t *testing.T) {
	ben := crewOf(t, "Anna", "Ben")[1]
	old := ben.p2pNow()
	ben.p2pStop()
	ben.mu.Lock()
	ben.set.P2PPeers = []string{"100.64.0.9:47823"}
	ben.mu.Unlock()
	ben.dropInvitePeers(old)
	ben.mu.Lock()
	defer ben.mu.Unlock()
	if len(ben.set.P2PPeers) != 1 {
		t.Fatal("the new address is gone")
	}
}

// A crew over the Tailscale its members installed themselves: the new creator sets up the app's own with the guide, and
// the others move over with a code.
func TestMoveFromAnInstalledTailscale(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	as := crewOf(t, "Anna", "Ben", "Cleo") // this PC stands in for the installed Tailscale
	anna, ben, cleo := as[0], as[1], as[2]
	anna.do(t, "handover", p2pIn{ID: ben.id()})
	waitFor(t, "all know that Ben manages the crew", func() bool {
		a, _ := anna.p2pNow().node.Store.Doc()
		c, _ := cleo.p2pNow().node.Store.Doc()
		return ben.isCreator() && a.Creator == ben.id() && c.Creator == ben.id()
	})
	control := &testcontrol.Server{DERPMap: integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1"), AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	const token = "tskey-api-kSETUP-geheim"
	api := apitest.New("tskey-client-unused-x", "")
	defer api.Close()
	api.APIToken, api.Policy = token, `{"grants": [{"src": ["*"], "dst": ["*"], "ip": ["*"]}]}`
	tsAPIBase, tsControlURL = api.URL, control.HTTPTestServer.URL
	t.Cleanup(func() { tsAPIBase, tsControlURL = "", "" })

	ben.do(t, "tailnet", p2pIn{Token: token})
	code := ben.code(t)
	if _, err := anna.p2pAction("join", p2pIn{Code: code}); !errors.Is(err, errNoConsent) {
		t.Fatalf("the app's Tailscale unasked: %v", err)
	}
	for _, a := range []*app{anna, cleo} {
		a.do(t, "join", p2pIn{Code: code, Consent: true})
	}
	ben.dies()
	waitFor(t, "all are together in the new tailnet", func() bool {
		return anna.deathsOf(ben) == 1 && cleo.deathsOf(ben) == 1 && anna.p2pState()["builtin_tailscale"] == true && anna.members() == 3
	})
}

// A code that another member made up, into a tailnet of hers, leads nowhere: the app goes back to where it was.
func TestCodeOfAnotherMember(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	as := crewOf(t, "Anna", "Ben", "Cleo")
	ben, anna, cleo := as[0], as[1], as[2]
	control := &testcontrol.Server{DERPMap: integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1"), AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	run := cleo.p2pNow()
	c := p2p.InviteCode{Peers: []string{"http://100.64.0.66:47823"}, Tailnet: &p2p.TailnetAccess{Key: "tskey-auth-cleo", Control: control.HTTPTestServer.URL}}
	b, _ := json.Marshal(c)
	way := sha256.Sum256(b)
	doc, _ := run.node.Store.Doc()
	inv, err := p2p.NewRecord(run.node.ID, p2p.KindInvite, 1, time.Now().Unix(), p2p.Invite{CrewID: run.node.Store.CrewID(), Root: run.node.Store.Root(),
		ID: "x", Expires: time.Now().Unix() + 3600, Epoch: doc.InviteEpoch, Way: base64.RawURLEncoding.EncodeToString(way[:])})
	if err != nil {
		t.Fatal(err)
	}
	c.Invite = inv
	forged, _ := p2p.EncodeInvite(c)
	if _, _, err := p2p.DecodeInvite(forged); err != nil {
		t.Fatal(err)
	}
	if _, err := anna.p2pAction("join", p2pIn{Code: forged, Consent: true}); p2pErrCode(err) != "p2p.invite_author" {
		t.Fatalf("Cleo's code: %v", err)
	}
	if st := anna.p2pState(); st["builtin_tailscale"] == true || dirExists(filepath.Join(anna.p2pDir(), "tailnet")) {
		t.Fatalf("Anna is not back where she was: %v", st)
	}
	ben.dies()
	waitFor(t, "Anna hears of Ben as before", func() bool { return anna.deathsOf(ben) == 1 })
}

// The others rest, and at the address of one of them is an app of another crew by now. It does not know the player who
// leaves, but that does not mean that their crew heard it: before, the crew just handed over would have been lost.
func TestStrangerDoesNotHearTheFarewell(t *testing.T) {
	as := crewOf(t, "Anna", "Ben", "Cleo")
	anna, ben, cleo := as[0], as[1], as[2]
	addr := strings.TrimPrefix(ben.p2pState()["addr"].(string), "http://")
	ben.rests()
	cleo.rests()
	waitFor(t, "Ben rests", resting(ben))
	waitFor(t, "Cleo rests", resting(cleo))
	t.Setenv("POECREW_P2P_LISTEN", addr)
	other := player(t)
	other.do(t, "create", p2pIn{Crew: "Andere", Name: "Dora", Consent: true})
	waitFor(t, "another crew is at Ben's address", func() bool { return other.p2pState()["addr"] == "http://"+addr })

	anna.p2pNudge()
	waitFor(t, "Anna's app looked", func() bool { return anna.p2pState()["reached"] == 0 })
	if st := anna.p2pState(); st["refused"] != 0 {
		t.Errorf("Anna's page says that she was removed: %v of %v", st["refused"], st["tried"])
	}
	anna.do(t, "handover", p2pIn{ID: ben.id()})
	if out := anna.do(t, "leave", p2pIn{}); out["untold"] != true {
		t.Fatalf("nobody of the crew heard it, but: %v", out)
	}
}
