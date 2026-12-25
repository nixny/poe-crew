package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/p2p"
	"poecrew/tailnet/apitest"
)

// atOnce runs the same action twice at the same moment: a page loaded anew in the middle of it, or a second window.
func (a *app) atOnce(t *testing.T, action string, in p2pIn) {
	t.Helper()
	var outs [2]any
	var errs [2]error
	var wg, there sync.WaitGroup
	there.Add(len(outs))
	a.turn.mu.Lock() // both wait for their turn before one gets it: on one core the first was done before the second asked
	for i := range outs {
		wg.Go(func() { there.Done(); outs[i], errs[i] = a.p2pAction(action, in) })
	}
	there.Wait()
	time.Sleep(50 * time.Millisecond)
	a.turn.mu.Unlock()
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Errorf("%s twice at once: %v / %v", action, errs[0], errs[1])
	} else if !reflect.DeepEqual(outs[0], outs[1]) {
		t.Errorf("%s twice at once: two answers, %v and %v", action, outs[0], outs[1])
	}
}

// slowTailscale is a tailnet to set up with an access token, its API as far away as the real one. asked gets a value
// with each request.
func slowTailscale(t *testing.T) (api *apitest.API, control *testcontrol.Server, asked chan string) {
	t.Helper()
	control = &testcontrol.Server{DERPMap: integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1"), AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	api = apitest.New("tskey-client-unused-x", "")
	t.Cleanup(api.Close)
	api.APIToken, api.Policy = setupToken, `{"grants": [{"src": ["*"], "dst": ["*"], "ip": ["*"]}]}`
	to, _ := url.Parse(api.URL)
	proxy := httputil.NewSingleHostReverseProxy(to)
	asked = make(chan string, 1000)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		time.Sleep(200 * time.Millisecond)
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(slow.Close)
	tsAPIBase, tsControlURL = slow.URL, control.HTTPTestServer.URL
	t.Cleanup(func() { tsAPIBase, tsControlURL = "", "" })
	return api, control, asked
}

const setupToken = "tskey-api-kSETUP-geheim"

// The guide's setup sent twice made two OAuth clients in the player's Tailscale, one of which nobody knows of and
// nobody removes, and two devices.
func TestSetupTwiceAtOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	anna := crewOf(t, "Anna")[0]
	api, control, _ := slowTailscale(t)
	anna.atOnce(t, "tailnet", p2pIn{Token: setupToken})
	if len(api.Clients) != 1 {
		t.Errorf("%d OAuth clients instead of one", len(api.Clients))
	}
	if n := control.NumNodes(); n != 1 {
		t.Errorf("%d devices in the tailnet instead of one", n)
	}
	if st := anna.p2pState(); st["running"] != true || st["builtin_tailscale"] != true || st["tailnet_auto"] != true {
		t.Errorf("the crew's network does not stand: %v", st)
	}
}

// Leaving or deleting the crew in the middle of the setup: the setup then started the crew just left again.
func TestLeaveDuringTheSetup(t *testing.T) {
	if testing.Short() {
		t.Skip("starts local Tailscale control servers")
	}
	for action, in := range map[string]p2pIn{"leave": {}, "end": {Name: "Funk"}} {
		t.Run(action, func(t *testing.T) {
			withHooks(t)
			anna := player(t)
			anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true})
			_, _, asked := slowTailscale(t)
			done := make(chan error)
			go func() { _, err := anna.p2pAction("tailnet", p2pIn{Token: setupToken}); done <- err }()
			<-asked
			anna.do(t, action, in)
			if err := <-done; err != nil {
				t.Errorf("the setup: %v", err)
			}
			if anna.p2pNow() != nil || anna.set.P2P {
				t.Errorf("not out of the crew: running %v, in the settings %v", anna.p2pNow() != nil, anna.set.P2P)
			}
		})
	}
}

// "Leave" pressed again later in a window that still shows the crew: the crew is still to be told, and for that the app
// needs its device in the crew's tailnet and its place at the meeting point.
func TestLeaveAgainKeepsTheGhost(t *testing.T) {
	withHooks(t)
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	anna.p2pStop()
	if out := ben.do(t, "leave", p2pIn{}); out["untold"] != true {
		t.Fatalf("nobody was there to hear it: %v", out)
	}
	device := filepath.Join(ben.p2pDir(), "tailnet")
	os.MkdirAll(device, 0o700)
	os.WriteFile(ben.meetPath(), []byte("{}"), 0o600)
	ben.do(t, "leave", p2pIn{})
	if _, err := os.Stat(ben.meetPath()); err != nil || !dirExists(device) {
		t.Fatalf("the ghost lost its device (%v) or its place (%v)", !dirExists(device), err)
	}
}

// The creator deleted the crew, and before this app got to leaving it the player did, and made one of their own.
func TestDeletedCrewLeavesTheNewOneAlone(t *testing.T) {
	ben := crewOf(t, "Anna", "Ben")[1]
	old := ben.p2pNow()
	ben.do(t, "leave", p2pIn{})
	ben.do(t, "create", p2pIn{Crew: "Neu", Name: "Ben", Consent: true})
	ben.p2pEnded(old)
	if ben.p2pNow() == nil || !ben.set.P2P || ben.lastErr != "" {
		t.Fatalf("the new crew is gone with the old one (%q)", ben.lastErr)
	}
}

// A crew made or joined twice at once: the second attempt could not open the port the first one had, and took "crew on"
// out of the settings on its way out. The crew ran on, and was gone with the next start of the app.
func TestCrewTwiceAtOnce(t *testing.T) {
	anna, ben := player(t), player(t)
	t.Setenv("POECREW_P2P_LISTEN", freeAddr(t)) // a port of its own, as in real life
	anna.atOnce(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true})
	anna.stays(t)
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true}); !errors.Is(err, errAlreadyInCrew) {
		t.Errorf("the same once more, later: %v", err) // not the answer from before
	}
	code := anna.code(t)
	t.Setenv("POECREW_P2P_LISTEN", freeAddr(t))
	ben.atOnce(t, "join", p2pIn{Code: code, Name: "Ben", Consent: true})
	ben.stays(t)
	waitFor(t, "both are there", func() bool { return anna.members() == 2 && ben.members() == 2 })
}

// stays checks that the crew that runs is the one on disk, and that the next start opens it.
func (a *app) stays(t *testing.T) {
	t.Helper()
	if a.p2pNow() == nil || !a.set.P2P {
		t.Fatalf("running %v, in the settings %v", a.p2pNow() != nil, a.set.P2P)
	}
	_, storePath, _ := a.p2pPaths()
	waitFor(t, "the copy is on disk", func() bool {
		st, err := p2p.LoadStore(storePath)
		return err == nil && st.CrewID() == a.p2pNow().node.Store.CrewID()
	})
}

func freeAddr(t *testing.T) string {
	t.Helper()
	s := httptest.NewServer(nil)
	defer s.Close()
	u, _ := url.Parse(s.URL)
	return "127.0.0.1:" + u.Port()
}
