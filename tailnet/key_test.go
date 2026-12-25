package tailnet

import (
	"context"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tailscale.com/tailcfg"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
)

// TestBadKeyAndRestart: a wrong or revoked key gives an error the app can recognise (ErrKeyRefused), and a
// device that once joined comes back after a restart without any key (its state is kept in Dir).
func TestBadKeyAndRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true, RequireAuthKey: "tskey-auth-right"}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	url := control.HTTPTestServer.URL

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := Start(ctx, Options{Dir: filepath.Join(t.TempDir(), "bad"), Hostname: "bad", AuthKey: "tskey-auth-wrong", ControlURL: url})
	if err == nil {
		t.Fatal("wrong key accepted")
	}
	if !IsKeyRefused(err) {
		t.Fatalf("wrong key not recognised as such: %v", err)
	}
	// Restart: a second control server without a key requirement, as tests cannot model the real one's
	// "known device" check together with RequireAuthKey.
	control2 := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control2.HTTPTestServer = httptest.NewUnstartedServer(control2)
	control2.HTTPTestServer.Start()
	t.Cleanup(control2.HTTPTestServer.Close)
	url = control2.HTTPTestServer.URL
	dir := filepath.Join(t.TempDir(), "good")
	n, err := Start(ctx, Options{Dir: dir, Hostname: "good", AuthKey: "tskey-auth-right", ControlURL: url})
	if err != nil {
		t.Fatal(err)
	}
	before := n.Addr(1)
	n.Close()
	other, _ := Start(ctx, Options{Dir: filepath.Join(t.TempDir(), "other"), Hostname: "other", AuthKey: "tskey-auth-right", ControlURL: url})
	other.Close()                                                               // a second device in between, so a re-registration would get a new address
	n2, err := Start(ctx, Options{Dir: dir, Hostname: "good", ControlURL: url}) // no key: the saved device state is enough
	if err != nil {
		t.Fatalf("restart without key: %v", err)
	}
	if after := n2.Addr(1); after != before {
		t.Fatalf("restart made a new device: %s → %s", before, after)
	}
	n2.Close()
}

// TestShutOutWithoutKey: a device that was taken out of the tailnet starts without a key. Tailscale then waits for
// somebody to log in on a web page, which nobody ever sees here. That is the same refusal, and known at once.
func TestShutOutWithoutKey(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	o := Options{Dir: filepath.Join(t.TempDir(), "out"), Hostname: "out", AuthKey: "tskey-auth-right", ControlURL: control.HTTPTestServer.URL}
	n, err := Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	n.Close()
	control.RequireAuth = true
	for _, d := range control.AllNodes() {
		d.KeyExpiry = time.Now().Add(-time.Minute)
		control.UpdateNode(d)
	}
	o.AuthKey = ""
	t0 := time.Now()
	n, err = Start(ctx, o)
	if err == nil {
		n.Close()
		t.Fatal("the device came in again")
	}
	if took := time.Since(t0); !IsKeyRefused(err) || took > 10*time.Second {
		t.Fatalf("after %v: %v", took.Round(time.Millisecond), err)
	}
}

// TestKeyOnlyForNewDevice: the key brings a device in, and it is shown again only when the tailnet does not take the
// device any more. A member's invitation key expires after days, and the app is started for months.
func TestKeyOnlyForNewDevice(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	var mu sync.Mutex
	var said strings.Builder
	log.SetOutput(writerFunc(func(b []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return said.Write(b) }))
	defer log.SetOutput(os.Stderr)
	shown := func() (n int) { // how often the control server was shown the key since the last time
		mu.Lock()
		defer mu.Unlock()
		n = strings.Count(said.String(), "tskey-auth-invite")
		said.Reset()
		return n
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true, Verbose: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	o := Options{Dir: filepath.Join(t.TempDir(), "ben"), Hostname: "ben", AuthKey: "tskey-auth-invite", ControlURL: control.HTTPTestServer.URL}
	start := func(what string) string {
		t.Helper()
		n, err := Start(ctx, o)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		defer n.Close()
		return n.Addr(1)
	}
	addr := start("new")
	if shown() == 0 {
		t.Fatal("came in without the key")
	}
	if again := start("known"); again != addr || shown() != 0 {
		t.Fatalf("known: %s, was %s, or the key was shown again", again, addr)
	}
	control.RequireAuthKey = o.AuthKey // the device alone does not count any more, but the key still does
	start("shut out")
	if shown() == 0 {
		t.Fatal("came back without the key")
	}
}

// TestPageForDeviceThatIsIn: Tailscale may send a web page to a device that is in the tailnet. That is no request to log
// in, so the device does not count as shut out.
func TestPageForDeviceThatIsIn(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	n, err := Start(ctx, Options{Dir: filepath.Join(t.TempDir(), "in"), Hostname: "in", ControlURL: control.HTTPTestServer.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	lc, err := n.srv.LocalClient()
	if err != nil {
		t.Fatal(err)
	}
	w, err := lc.WatchIPNBus(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	watch, stop := context.WithCancel(ctx)
	asked := make(chan bool, 1)
	go func() { asked <- asksLogin(watch, n.srv) }()
	time.Sleep(300 * time.Millisecond)
	page := control.HTTPTestServer.URL + "/news"
	if !control.AddRawMapResponse(control.AllNodes()[0].Key, &tailcfg.MapResponse{PopBrowserURL: page}) {
		t.Fatal("the page was not sent")
	}
	for {
		m, err := w.Next()
		if err != nil {
			t.Fatalf("the page did not arrive: %v", err)
		}
		if m.BrowseToURL != nil && *m.BrowseToURL == page {
			break
		}
	}
	select {
	case yes := <-asked:
		t.Fatalf("the watch ended: %v", yes)
	case <-time.After(500 * time.Millisecond):
	}
	stop()
	if <-asked {
		t.Fatal("a page for a device that is in counted as shut out")
	}
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(b []byte) (int, error) { return w(b) }
