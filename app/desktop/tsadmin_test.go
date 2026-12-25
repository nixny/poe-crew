package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/p2p"
	"poecrew/tailnet"
	"poecrew/tailnet/apitest"
)

// TestTailnetRunsItself plays the automatic mode: the creator's app has the tailnet owner's OAuth client, makes a
// fresh key for an invitation, and when the friend is removed, their device leaves the tailnet and the open
// invitation keys are withdrawn. A stand-in for Tailscale's API and a private control server are used.
func TestTailnetRunsItself(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	const secret = "tskey-client-kCREW-geheim"
	api := apitest.New(secret, tailnet.DefaultTag)
	defer api.Close()
	tsAPIBase = api.URL
	t.Cleanup(func() { tsAPIBase, tsControlURL = "", "" })

	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	tsControlURL = control.HTTPTestServer.URL

	anna := testApp(t)
	own, err := ownDeviceKey(secret, "Anna")
	if err != nil || !api.HasKey(own) || api.Keys["k1"].Reusable {
		t.Fatalf("own device key: %v (must be single use)", err)
	}
	anna.set.P2PTSOAuth, anna.set.P2PTSKey, anna.set.P2PTSControl = secret, own, control.HTTPTestServer.URL
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Autocrew", Name: "Anna", Consent: true}); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(anna.p2pStop)
	if st := anna.p2pState(); st["tailnet_auto"] != true {
		t.Fatal("state does not say the tailnet runs itself")
	}

	out, err := anna.p2pAction("invite", p2pIn{Name: "Ben", Days: 3})
	if err != nil {
		t.Fatal(err)
	}
	code := out.(map[string]any)["code"].(string)
	c, _, err := p2p.DecodeInvite(code)
	if err != nil || c.Tailnet == nil || c.Tailnet.Key == own || !api.HasKey(c.Tailnet.Key) {
		t.Fatalf("invitation must carry a fresh key of its own: %v", err)
	}
	if strings.Contains(code, "geheim") {
		t.Fatal("the OAuth secret went into the invitation")
	}
	if k := api.Keys[anna.set.P2PTSKeyIDs[0]]; !k.Reusable || k.Seconds != 3*86400 {
		t.Fatalf("invitation key %+v", k)
	}

	ben := testApp(t)
	if _, err := ben.p2pAction("join", p2pIn{Code: code, Name: "Ben", Consent: true}); err != nil {
		t.Fatalf("join: %v", err)
	}
	t.Cleanup(ben.p2pStop)
	benID := ben.p2p.node.ID.ID()

	// Anna has to know Ben's address before she can remove his device.
	deadline := time.Now().Add(20 * time.Second)
	for {
		if p, ok := anna.p2p.node.Store.Profile(benID); ok && len(p.Addrs) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Ben's address did not reach Anna")
		}
		anna.p2pAction("sync", p2pIn{})
		time.Sleep(200 * time.Millisecond)
	}
	ip := func(addr string) string {
		s := strings.TrimPrefix(addr, "http://")
		return s[:strings.LastIndexByte(s, ':')]
	}
	api.AddDevice(apitest.Device{NodeID: "ben", Name: deviceName("Ben", benID) + ".tail.ts.net", Addresses: []string{ip(ben.p2p.addr)}, Tags: []string{tailnet.DefaultTag}})
	api.AddDevice(apitest.Device{NodeID: "anna", Name: deviceName("Anna", anna.p2p.node.ID.ID()) + ".tail.ts.net", Addresses: []string{ip(anna.p2p.addr)}, Tags: []string{tailnet.DefaultTag}})

	// As at Tailscale: from that moment on Ben's device is shut out, also with the key it came with. Nobody can tell
	// him any more, so his app has to know it by then; before, it only said that the way over Tailscale was gone.
	var toldBefore bool
	benIP := ip(ben.p2p.addr)
	api.OnDelete = func(string) {
		toldBefore = ben.p2pState()["refused"] == 1
		for _, n := range control.AllNodes() {
			if n.Addresses[0].Addr().String() == benIP {
				n.KeyExpiry = time.Now().Add(-time.Minute)
				control.UpdateNode(n)
			}
		}
	}
	out, err = anna.p2pAction("remove", p2pIn{ID: benID})
	if err != nil {
		t.Fatal(err)
	}
	res := out.(map[string]any)
	if res["tailnet_removed"] != 1 || res["warning"] != "" {
		t.Fatalf("remove: %v", res)
	}
	if r := api.Removed(); len(r) != 1 || r[0] != "ben" {
		t.Fatalf("devices removed: %v", r)
	}
	if api.HasKey(c.Tailnet.Key) || len(anna.set.P2PTSKeyIDs) != 0 {
		t.Fatal("the invitation key still opens the tailnet")
	}
	if !toldBefore {
		t.Fatal("Ben's device was shut out before his app knew why")
	}
	// His app starts anew: the network refuses its device and the key. That says the same, and is no trouble of its own.
	ben.p2pStop()
	control.RequireAuthKey = "withdrawn"
	ben = ben.restarted(t)
	waitFor(t, "Ben's page still says so", func() bool { st := ben.p2pState(); return st["refused"] == 1 && st["tried"] == 1 })
	ben.mu.Lock()
	lastErr := ben.lastErr
	ben.mu.Unlock()
	if lastErr != "" || ben.p2pState()["addr"] == "" || ben.crewNet() != "" {
		t.Fatalf("Ben's page: error %q, %v", lastErr, ben.p2pState())
	}

	// He comes back with a new code. His app does not wait for its old device first, to take it out of the network:
	// the network refuses that device for good. It waited half a minute, with "is being taken over" on the page
	// (found by the Mac session, 24.12.).
	out, err = anna.p2pAction("invite", p2pIn{Name: "Ben", Days: 3})
	if err != nil {
		t.Fatal(err)
	}
	again := out.(map[string]any)["code"].(string)
	c2, _, err := p2p.DecodeInvite(again)
	if err != nil || c2.Tailnet == nil {
		t.Fatalf("the new invitation: %v", err)
	}
	control.RequireAuthKey = c2.Tailnet.Key
	t0 := time.Now()
	if _, err := ben.p2pAction("join", p2pIn{Code: again, Consent: true}); err != nil {
		t.Fatalf("back with the new code: %v", err)
	}
	if took := time.Since(t0); took > 15*time.Second {
		t.Fatalf("back with the new code after %v", took.Round(time.Second))
	}
	if ben.p2pNow() == nil || ben.id() != benID {
		t.Fatal("Ben is not back as himself")
	}

	// Removed again, in every way it can go on. Nothing waits for the network that shut his device out, and nobody has
	// to be told that he leaves: it is the crew that removed him.
	invite := func() string {
		code := anna.do(t, "invite", p2pIn{Name: "Ben", Days: 3})["code"].(string)
		c, _, _ := p2p.DecodeInvite(code)
		control.RequireAuthKey = c.Tailnet.Key
		return code
	}
	remove := func() {
		t.Helper()
		addr := ben.p2pState()["addr"].(string)
		waitFor(t, "Anna knows Ben's new address", func() bool {
			anna.p2pNudge()
			p, _ := anna.p2pNow().node.Store.Profile(benID)
			return !p.Left && len(p.Addrs) == 1 && p.Addrs[0] == addr
		})
		benIP = ip(addr)
		api.AddDevice(apitest.Device{NodeID: "ben", Name: deviceName("Ben", benID) + ".tail.ts.net", Addresses: []string{benIP}, Tags: []string{tailnet.DefaultTag}})
		if res := anna.do(t, "remove", p2pIn{ID: benID}); res["tailnet_removed"] != 1 {
			t.Fatalf("remove: %v", res)
		}
		waitFor(t, "Ben's app says so", func() bool { return ben.p2pState()["refused"] == 1 })
	}
	quick := func(what, action string, in p2pIn) {
		t.Helper()
		t0 := time.Now()
		out, err := ben.p2pAction(action, in)
		took := time.Since(t0)
		if res, _ := out.(map[string]any); err != nil || res["untold"] != nil || res["warning"] != nil && res["warning"] != "" {
			t.Fatalf("%s: %v, %v", what, out, err)
		}
		if took > 5*time.Second {
			t.Errorf("%s took %v", what, took.Round(time.Second))
		}
	}
	remove()
	quick("back, the app was on", "join", p2pIn{Code: invite(), Consent: true})
	remove()
	quick("leaving, the app was on", "leave", p2pIn{})
	quick("back after leaving", "join", p2pIn{Code: invite(), Name: "Ben", Consent: true})
	remove()
	ben.p2pStop()
	control.RequireAuthKey = "withdrawn"
	ben = ben.restarted(t)
	waitFor(t, "Ben's page says so after the start", func() bool { return ben.p2pState()["refused"] == 1 })
	quick("leaving, the app was off", "leave", p2pIn{})
	if st := ben.p2pState(); st["on"] != false || st["leaving"] == true {
		t.Fatalf("Ben left: %v", st)
	}

	// A wrong OAuth client is refused before anything changes.
	_, err = anna.p2pAction("tailnet", p2pIn{Token: "tskey-client-kCREW-falsch"})
	if p2pErrCode(err) != "p2p.tailnet_admin_refused" || anna.set.P2PTSOAuth != secret {
		t.Fatalf("wrong client: %v", err)
	}
	// Headscale has no OAuth clients.
	if _, err = anna.p2pAction("tailnet", p2pIn{Token: secret, Channel: "https://headscale.example"}); p2pErrCode(err) != "p2p.tailnet_key" {
		t.Fatalf("OAuth with own control server: %v", err)
	}
}

// TestTailnetSetupGuide plays the creator's setup guide: a crew made with nothing set up, then the one-time
// access token pasted in. The app adds the crew rule, makes and keeps its OAuth client, joins the tailnet, deletes
// the token and never stores it; invitations then carry fresh keys.
func TestTailnetSetupGuide(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	const token = "tskey-api-kSETUP-geheim"
	api := apitest.New("tskey-client-unused-x", "")
	api.APIToken = token
	api.Policy = `{"grants": [{"src": ["*"], "dst": ["*"], "ip": ["*"]}]}`
	defer api.Close()

	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	tsAPIBase, tsControlURL = api.URL, control.HTTPTestServer.URL
	t.Cleanup(func() { tsAPIBase, tsControlURL = "", "" })

	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0") // the crew starts without any Tailscale
	anna := testApp(t)
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Leitcrew", Name: "Anna", Consent: true}); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(anna.p2pStop)
	if anna.p2pState()["builtin_tailscale"] == true {
		t.Fatal("tailnet set up before the guide ran")
	}

	// A wrong token changes nothing.
	if _, err := anna.p2pAction("tailnet", p2pIn{Token: "tskey-api-kSETUP-falsch"}); p2pErrCode(err) != "p2p.setup_token" {
		t.Fatalf("wrong token: %v", err)
	}
	if !strings.Contains(api.PolicyText(), `"*"]`) || strings.Contains(api.PolicyText(), tailnet.DefaultTag) {
		t.Fatal("policy changed by a wrong token")
	}

	out, err := anna.p2pAction("tailnet", p2pIn{Token: token})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	res := out.(map[string]any)
	if res["setup"] != true || res["restricted"] != true || res["token_deleted"] != true {
		t.Fatalf("setup result %v", res)
	}
	if !tailnet.IsOAuthSecret(anna.set.P2PTSOAuth) || anna.set.P2PTSKey == token || api.APIToken != "" {
		t.Fatal("app must keep the OAuth client, not the token, and the token must be gone")
	}
	if b, _ := os.ReadFile(anna.settingsPath); strings.Contains(string(b), "tskey-api-") {
		t.Fatal("the access token was stored")
	}
	if st := anna.p2pState(); st["builtin_tailscale"] != true || st["tailnet_auto"] != true {
		t.Fatalf("state after the setup: %v", st)
	}
	if !strings.Contains(api.PolicyText(), tailnet.DefaultTag) {
		t.Fatal("crew rule missing")
	}

	out, err = anna.p2pAction("invite", p2pIn{Name: "Ben", Days: 2})
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := p2p.DecodeInvite(out.(map[string]any)["code"].(string))
	if err != nil || c.Tailnet == nil || !api.HasKey(c.Tailnet.Key) {
		t.Fatalf("invitation must carry a fresh key: %v", err)
	}

	// Leaving takes the device out of the tailnet and withdraws the open invitation; the OAuth client stays, so a
	// new crew joins the tailnet again without another setup.
	out, err = anna.p2pAction("leave", p2pIn{})
	if err != nil || out.(map[string]any)["warning"] != "" {
		t.Fatalf("leave: %v %v", out, err)
	}
	if api.HasKey(c.Tailnet.Key) || anna.set.P2PTSKey != "" || dirExists(filepath.Join(anna.p2pDir(), "tailnet")) {
		t.Fatal("leaving left the invitation key, the device key or the device's state behind")
	}
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Zweite", Name: "Anna", Consent: true}); err != nil {
		t.Fatalf("second crew: %v", err)
	}
	if st := anna.p2pState(); st["builtin_tailscale"] != true || st["tailnet_auto"] != true {
		t.Fatalf("second crew not in the tailnet: %v", st)
	}
}

// The app page can only open the guide's Tailscale pages, never an address it names itself.
func TestOpenTailscaleOnlyKnownPages(t *testing.T) {
	a := testApp(t)
	for _, body := range []string{`{"page":"https://evil.example"}`, `{"page":"file:///C:/x"}`, `{"page":""}`, `nope`} {
		r := httptest.NewRequest("POST", "/api/open-tailscale", strings.NewReader(body))
		out, _ := a.handleOpenTailscale(httptest.NewRecorder(), r).(map[string]string)
		if out["error"] != "input.invalid" {
			t.Errorf("%s: opened (%v)", body, out)
		}
	}
	for page, u := range tailnet.ConsoleURL {
		if !strings.HasPrefix(u, "https://login.tailscale.com/") && !strings.HasPrefix(u, "https://console.tailscale.com/admin/") {
			t.Errorf("%s: %s is not a Tailscale page", page, u)
		}
	}
}

// Without the player's confirmation the app neither makes nor joins a crew nor takes an access code: the
// built-in Tailscale is never switched on unasked.
func TestTailnetNeedsConsent(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	for _, act := range []string{"create", "join"} {
		if _, err := a.p2pAction(act, p2pIn{Crew: "Ohne", Name: "Anna", Code: "POECREW1.x"}); p2pErrCode(err) != "tailnet.consent" {
			t.Errorf("%s without consent: %v", act, err)
		}
	}
	if a.p2p != nil || a.set.P2P {
		t.Fatal("crew started without consent")
	}
	code := tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: "http://100.64.0.9", Key: "tskey-auth-x"})
	r := httptest.NewRequest("POST", "/api/server", strings.NewReader(`{"server":"`+code+`"}`))
	if out, _ := a.handleServer(httptest.NewRecorder(), r).(map[string]string); out["error"] != "tailnet.consent" {
		t.Fatalf("access code without consent: %v", out)
	}
	if a.set.Server != "" || a.set.ServerTSKey != "" {
		t.Fatal("access code taken without consent")
	}
}

// TestTailscaleNotReachable: with no way to Tailscale's API the page says that, not that nobody of the crew is there or
// that the crew was changed, and nothing is changed. The same for what Tailscale answers when the access lacks the tag.
func TestTailscaleNotReachable(t *testing.T) {
	const secret, token = "tskey-client-kNEU-geheim", "tskey-api-kSETUP-geheim"
	anna := crewOf(t, "Anna", "Ben")[0]
	old := tsAPIBase
	t.Cleanup(func() { tsAPIBase = old })
	gone := httptest.NewServer(nil)
	gone.Close()
	noTag := apitest.New(secret, "tag:other")
	defer noTag.Close()
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer busy.Close()
	run := anna.p2pNow()
	for _, c := range []struct {
		what, base, token, want string
	}{
		{"by hand, no way", gone.URL, secret, "p2p.setup_offline"},
		{"guided, no way", gone.URL, token, "p2p.setup_offline"},
		{"by hand, Tailscale has trouble", busy.URL, secret, "p2p.setup_offline"},
		{"guided, Tailscale has trouble", busy.URL, token, "p2p.setup_offline"},
		{"by hand, without the tag", noTag.URL, secret, "p2p.tailnet_admin_refused"},
	} {
		tsAPIBase = c.base
		_, err := anna.p2pAction("tailnet", p2pIn{Token: c.token})
		if err == nil || p2pErrCode(err) != c.want {
			t.Errorf("%s: %v, want %s", c.what, err, c.want)
		}
		if anna.p2pNow() != run || anna.set.P2PTSOAuth != "" || anna.set.P2PTSKey != "" {
			t.Fatalf("%s: something was changed", c.what)
		}
	}
	// An invitation needs a key too.
	tsAPIBase, anna.set.P2PTSOAuth = gone.URL, secret
	if _, err := anna.p2pAction("invite", p2pIn{Days: 1}); err == nil || p2pErrCode(err) != "p2p.setup_offline" {
		t.Errorf("invitation: %v", err)
	}
}

// TestRenewKeepsTheOldCode: "make a new code" with no way to Tailscale leaves the old invitation as it is, for the page
// and for a friend who has it. Only when the new one stands is the old one withdrawn, with its key, and not the new key.
func TestRenewKeepsTheOldCode(t *testing.T) {
	const secret = "tskey-client-kNEU-geheim"
	anna := crewOf(t, "Anna", "Ben")[0]
	old := tsAPIBase
	t.Cleanup(func() { tsAPIBase = old })
	api := apitest.New(secret, tailnet.DefaultTag)
	defer api.Close()
	gone := httptest.NewServer(nil)
	gone.Close()
	tsAPIBase, anna.set.P2PTSOAuth = api.URL, secret
	run := anna.p2pNow()
	ask := func(renew bool) (code, key, fault string) {
		t.Helper()
		w := httptest.NewRecorder()
		anna.dashP2PJoinCode(w, run, renew)
		var out struct{ Code, Error string }
		json.Unmarshal(w.Body.Bytes(), &out)
		if out.Error != "" {
			return "", "", out.Error
		}
		c, inv, err := p2p.DecodeInvite(out.Code)
		if doc, _ := run.node.Store.Doc(); err != nil || c.Tailnet == nil || inv.Epoch != doc.InviteEpoch {
			t.Fatalf("a code that does not count: %v", err)
		}
		return out.Code, c.Tailnet.Key, ""
	}
	first, firstKey, _ := ask(false)
	tsAPIBase = gone.URL
	if _, _, fault := ask(true); fault != "p2p.setup_offline" {
		t.Fatalf("renewed with no way to Tailscale: %q", fault)
	}
	if code, _, fault := ask(false); code != first || !api.HasKey(firstKey) {
		t.Fatalf("the old invitation is gone, and there is no new one: %q", fault)
	}
	tsAPIBase = api.URL
	second, secondKey, fault := ask(true)
	if second == first || api.HasKey(firstKey) || !api.HasKey(secondKey) {
		t.Fatalf("renewed: %q, old key there %v, new key there %v", fault, api.HasKey(firstKey), api.HasKey(secondKey))
	}
	if code, _, _ := ask(false); code != second {
		t.Fatal("the page does not show the new code")
	}
	// Two at once (a second window): the later one counts, and its key is not taken back by the other.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := anna.p2pAction("renew_invite", p2pIn{Days: 7}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if ids := anna.set.P2PTSKeyIDs; len(ids) != 1 || len(api.Keys) != 1 {
		t.Fatalf("keys after renewing at once: %v noted, %d there", ids, len(api.Keys))
	}
	if _, err := crewOf(t, "Cleo", "Dina")[1].p2pAction("renew_invite", p2pIn{Days: 7}); p2pErrCode(err) != "p2p.not_creator" {
		t.Fatalf("a member renewed: %v", err)
	}
}
