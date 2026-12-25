package main

import (
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/app/core"
	"poecrew/p2p"
	"poecrew/tailnet"
)

func testApp(t *testing.T) *app {
	t.Helper()
	dir := t.TempDir()
	set := &core.Settings{}
	return &app{settingsPath: filepath.Join(dir, "settings.json"), set: set, wake: make(chan struct{}, 1), cards: &overlayQueue{}}
}

// TestAppsJoinOverBuiltInTailscale runs two app instances the way two friends would: the creator's app joins the
// crew's tailnet with a key, its invitation carries that access, and the friend's app joins the tailnet and the
// crew from the code alone. A private control server stands in for Tailscale's.
func TestAppsJoinOverBuiltInTailscale(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)

	down0, up0 := tailnet.Traffic()
	innerDown0, innerUp0 := netInner.down.Load(), netInner.up.Load()
	anna := testApp(t)
	anna.set.P2PTSKey, anna.set.P2PTSControl = "tskey-auth-test", control.HTTPTestServer.URL
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Netzcrew", Name: "Anna", Consent: true}); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(anna.p2pStop)
	if anna.p2p.tn == nil || anna.p2p.addr == "" {
		t.Fatal("creator's app did not use the built-in Tailscale")
	}
	out, err := anna.p2pAction("invite", p2pIn{Name: "Ben", Days: 1})
	if err != nil {
		t.Fatal(err)
	}
	code := out.(map[string]any)["code"].(string)
	if c, _, err := p2p.DecodeInvite(code); err != nil || c.Tailnet == nil || c.Tailnet.Key != "tskey-auth-test" {
		t.Fatalf("invitation without tailnet access: %v", err)
	}

	ben := testApp(t)
	if _, err := ben.p2pAction("join", p2pIn{Code: code, Name: "Ben", Consent: true}); err != nil {
		t.Fatalf("join from the code alone: %v", err)
	}
	t.Cleanup(ben.p2pStop)
	if ben.p2p.tn == nil {
		t.Fatal("friend's app did not use the built-in Tailscale")
	}
	ben.plays("BenTheTitan")
	ben.p2pEvent(&core.LogEvent{Kind: "death", Character: "BenTheTitan", Area: "Clearfell"})
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range anna.p2p.node.Store.Players() {
			if p.Name == "Ben" && p.Deaths == 1 {
				t.Logf("Ben's death reached Anna over the built-in Tailscale (%s → %s)", ben.p2p.addr, anna.p2p.addr)
				// The page "Performance": what the app sent through it is part of what Tailscale counts, joining included.
				innerDown, innerUp := netInner.down.Load()-innerDown0, netInner.up.Load()-innerUp0
				down, up := tailnet.Traffic()
				down, up = down-down0, up-up0
				t.Logf("Tailscale: %d in, %d out; the app's own part: %d in, %d out", down, up, innerDown, innerUp)
				if innerDown < 1000 || innerUp < 1000 || down <= innerDown || up <= innerUp || down > 4*innerDown || up > 4*innerUp {
					t.Error("the two counts do not fit together")
				}
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("Ben's death did not reach Anna")
}
