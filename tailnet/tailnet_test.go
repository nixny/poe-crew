package tailnet

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/p2p"
)

// startControl runs a private Tailscale control server with its own relay (DERP) on this machine, so the test
// needs no Tailscale account and no internet.
func startControl(t *testing.T) string { return runControl(t).HTTPTestServer.URL }

func runControl(t *testing.T) *testcontrol.Server {
	t.Helper()
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	return control
}

func startNode(t *testing.T, ctx context.Context, controlURL, name string) *Node {
	t.Helper()
	n, err := Start(ctx, Options{Dir: filepath.Join(t.TempDir(), name), Hostname: name, ControlURL: controlURL, AuthKey: "test-key"})
	if err != nil {
		t.Fatalf("%s joins the tailnet: %v", name, err)
	}
	t.Cleanup(func() { n.Close() })
	return n
}

// TestCrewOverTailnet runs the crew exchange the way the app will: each app is its own device in a tailnet,
// listens only there, and reaches the others through Tailscale.
func TestCrewOverTailnet(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	controlURL := startControl(t)
	ta := startNode(t, ctx, controlURL, "poecrew-anna")
	tb := startNode(t, ctx, controlURL, "poecrew-ben")

	const port = 47821
	serve := func(tn *Node, n *p2p.Node) {
		ln, err := tn.Listen(port)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: n.Handler()}
		go srv.Serve(ln)
		t.Cleanup(func() { srv.Close() })
	}

	idA, _ := p2p.NewIdentity()
	anna, err := p2p.CreateCrew(idA, "Tailnet-Crew", "Anna", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	anna.HTTP = ta.HTTPClient(20 * time.Second)
	serve(ta, anna)
	addrA := ta.Addr(port)
	if addrA == "" {
		t.Fatal("no tailnet address")
	}
	code, err := anna.MakeInvite("Ben", time.Hour, []string{addrA})
	if err != nil {
		t.Fatal(err)
	}
	idB, _ := p2p.NewIdentity()
	ben, err := p2p.JoinCrew(ctx, idB, code, "Ben", nil, tb.HTTPClient(20*time.Second), time.Now())
	if err != nil {
		t.Fatalf("Ben joins over the tailnet: %v", err)
	}
	serve(tb, ben)
	if _, err := ben.SetProfile(p2p.Profile{Name: "Ben", Characters: []p2p.Character{{Name: "BenTheTitan"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ben.AddEvent(p2p.Event{Type: "death", Character: "BenTheTitan", Area: "Clearfell"}); err != nil {
		t.Fatal(err)
	}
	ben.Publish(ctx, []string{addrA}, mustLast(t, ben))
	// Anna syncs back with Ben's tailnet address as well.
	if err := anna.Sync(ctx, tb.Addr(port)); err != nil {
		t.Fatalf("Anna syncs with Ben over the tailnet: %v", err)
	}
	for _, p := range anna.Store.Players() {
		if p.Name == "Ben" && p.Deaths != 1 {
			t.Fatalf("Anna sees %d deaths of Ben", p.Deaths)
		}
	}
	t.Logf("crew exchange over Tailscale works: %s ↔ %s", addrA, tb.Addr(port))
}

func mustLast(t *testing.T, n *p2p.Node) p2p.Record {
	recs, _ := n.Store.Missing(p2p.Summary{CrewID: n.Store.CrewID()}, 1000)
	if len(recs) == 0 {
		t.Fatal("no records")
	}
	return recs[len(recs)-1]
}

// Traffic counts what goes over the network between the devices, and keeps it when one closes.
func TestTraffic(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	controlURL := startControl(t)
	ta, tb := startNode(t, ctx, controlURL, "poecrew-anna"), startNode(t, ctx, controlURL, "poecrew-ben")
	ln, err := ta.Listen(47821)
	if err != nil {
		t.Fatal(err)
	}
	const size = 1 << 20
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, size)) })}
	go srv.Serve(ln)
	defer srv.Close()
	down0, up0 := Traffic()
	resp, err := tb.HTTPClient(20 * time.Second).Get(ta.Addr(47821))
	if err != nil {
		t.Fatal(err)
	}
	n, err := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if err != nil || n != size {
		t.Fatalf("%d bytes, %v", n, err)
	}
	down, up := Traffic() // both devices are in this process: one sends it, the other receives it
	for what, v := range map[string]int64{"received": down - down0, "sent": up - up0} {
		if v < size || v > size*5/4 {
			t.Errorf("%s: %d bytes for a file of %d", what, v, size)
		}
	}
	t0 := time.Now()
	for range 100 {
		Traffic()
	}
	t.Logf("1 MB: %d received, %d sent; asking takes %v", down-down0, up-up0, time.Since(t0)/100)
	tb.Close()
	if d, u := Traffic(); d < down || u < up {
		t.Errorf("a device closed, and the count went back: %d → %d, %d → %d", down, d, up, u)
	}
}
