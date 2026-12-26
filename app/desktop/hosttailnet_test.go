package main

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"poecrew/server/discordtest"
	"poecrew/tailnet"
	"strings"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
)

// TestServerOnlyInTailnet runs the real server with Tailscale built in and no public address, and an app that
// connects with nothing but the operator's access code: the app reaches the server through the tailnet, logs in,
// and shows the dashboard on 127.0.0.1 with its own login, so the browser needs neither Tailscale nor a login.
func TestServerOnlyInTailnet(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the server and starts a local Tailscale control server")
	}
	// The local dashboard has a fixed port: an installed app running on this computer holds it.
	if ln, err := net.Listen("tcp", "127.0.0.1:"+itoa(dashPort)); err != nil {
		t.Skipf("port %d in use: an installed app runs", dashPort)
	} else {
		ln.Close()
	}
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)

	dir := t.TempDir()
	bin := filepath.Join(dir, "poecrew-server")
	if out, err := exec.Command("go", "build", "-o", bin, "../../tools/testserver").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	data := filepath.Join(dir, "data")
	srv := exec.Command(bin)
	srv.Env = append(os.Environ(), "POECREW_LISTEN=127.0.0.1:0", "POECREW_DATA="+data,
		"POECREW_TAILNET_KEY=tskey-auth-test", "POECREW_TAILNET_CONTROL="+control.HTTPTestServer.URL,
		"POECREW_PUBLIC_URL="+dashURL())
	srv.Stdout, srv.Stderr = os.Stderr, os.Stderr
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Process.Kill(); srv.Wait() })
	var code string
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if b, err := os.ReadFile(filepath.Join(data, "app-access.txt")); err == nil {
			code = strings.TrimSpace(string(b))
			break
		}
	}
	if code == "" {
		t.Fatal("server wrote no access code")
	}

	a := testApp(t)
	if err := a.useAccessCode(code); err != nil {
		t.Fatalf("app connects with the access code: %v", err)
	}
	t.Cleanup(a.stopHostTailnet)
	device := a.set.ServerTSDevice // after a rest the app comes back as the same device
	a.stopHostTailnet()
	if err := a.startHostTailnet(); err != nil {
		t.Fatalf("again after a rest: %v", err)
	}
	if device == "" || a.set.ServerTSDevice != device {
		t.Fatalf("device name %q, after a rest %q", device, a.set.ServerTSDevice)
	}
	c := a.client()
	if _, err := c.Info(); err != nil {
		t.Fatalf("server info through the tailnet: %v", err)
	}
	tok, err := discordtest.Token(c.HTTP, c.Server, "Anna")
	if err != nil {
		t.Fatalf("login through the tailnet: %v", err)
	}
	c.Token = tok
	if me, err := c.Me(); err != nil || me.Name != "Anna" {
		t.Fatalf("me: %v %+v", err, me)
	}
	a.mu.Lock()
	a.set.Token = tok
	a.mu.Unlock()
	// The browser's view: the app's own dashboard on 127.0.0.1; only the app talks to the server.
	if err := a.ensureDash(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.stopDash)
	jar, _ := cookiejar.New(nil)
	br := &http.Client{Jar: jar}
	if resp, err := br.Get(dashURL() + "/api/v2/me"); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("without the app's key: %v %v", err, resp)
	}
	resp, err := br.Get(a.dashOpenURL())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(page), "<html") {
		t.Fatalf("dashboard: %d %.200s", resp.StatusCode, page)
	}
	resp, err = br.Get(dashURL() + "/api/v2/me")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"Anna"`) {
		t.Fatalf("me through the app: %d %.200s", resp.StatusCode, body)
	}
	req, _ := http.NewRequest("GET", dashURL()+"/api/v2/info", nil)
	req.Host = "evil.example:47822" // a website pointing its name at 127.0.0.1
	if resp, err := br.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign host not refused: %v %v", err, resp)
	}
	t.Logf("server only in the tailnet: app and dashboard work with the access code alone")
}

// The server takes tailnet.LocalDashboard as its address (Discord redirect); the app must listen exactly there.
func TestDashboardPortMatchesServer(t *testing.T) {
	if want := "http://127.0.0.1:" + itoa(dashPort); tailnet.LocalDashboard != want {
		t.Fatalf("server expects %s, app listens on %s", tailnet.LocalDashboard, want)
	}
}
