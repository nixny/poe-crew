package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"poecrew/tailnet"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
)

// The access code of a server that is only in the tailnet leaves the server's address in the field. A second try to
// sign in hands that address back, and the server is asked through the built-in Tailscale again: past it nothing
// answers there, and the player read "no crew server answers at this address".
func TestKnownTailnetServerIsAskedThroughTailscale(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	node, err := tailnet.Start(ctx, tailnet.Options{Dir: t.TempDir(), Hostname: "crewserver", AuthKey: "tskey-auth-test", ControlURL: control.HTTPTestServer.URL, Logf: tailnetLog()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	ln, err := node.Listen(8080)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"api":2,"discord":true}`))
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	a := testApp(t)
	t.Cleanup(a.stopDash)
	t.Cleanup(a.stopHostTailnet)
	set := func(what, body string) {
		t.Helper()
		got := a.handleServer(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/server", strings.NewReader(body)))
		if m, ok := got.(map[string]any); !ok || m["discord"] != true {
			t.Fatalf("%s: %v", what, got)
		}
	}
	code := tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: node.Addr(8080), Key: "tskey-auth-test", Control: control.HTTPTestServer.URL})
	set("the access code", `{"consent":true,"server":"`+code+`"}`)
	set("the address it left in the field", `{"server":"`+a.set.Server+`"}`)

	// Moved on to a crew without a server, the access stays for the way back. Uninstalling then still connects, to log
	// this device out of the operator's network.
	a.stopHostTailnet()
	a.set.P2P = true
	a.quitHostTailnet()
	if a.host2 == nil {
		t.Fatal("not connected for the logout")
	}

	// Playing alone, an access code is taken like any other address and ends solo. It was refused every time: the
	// connection just made counted as one nobody wants any more.
	b := testApp(t)
	t.Cleanup(b.stopDash)
	t.Cleanup(b.stopHostTailnet)
	b.set.Solo, b.set.Server, b.set.Token = true, "http://127.0.0.1:1", "solotoken"
	a = b
	set("the access code while playing alone", `{"consent":true,"server":"`+code+`"}`)
	if b.set.Solo || b.set.Server != node.Addr(8080) || b.set.Token != "" {
		t.Fatalf("solo %v, server %q, token %q", b.set.Solo, b.set.Server, b.set.Token)
	}
}
