package main

// A crew server that is only in the tailnet (TECHNIK-PLAN.md §7). The player pastes the operator's access code
// (POECREWSRV1.…) instead of a web address; the app joins the tailnet with Tailscale built in, talks to the server
// through it. The dashboard is the app's own at http://127.0.0.1:47822 (dash.go), so the browser needs no
// Tailscale. The server's POECREW_PUBLIC_URL is that local address, so the app's Discord login comes back to it
// and dash.go passes it on.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"poecrew/tailnet"
)

// dashPort is the fixed local port of the dashboard for a tailnet-only server; Discord's redirect is registered
// for it, so it is the same on every PC (tailnet.LocalDashboard, which the server uses as its address).
var dashPort = sidePort(47822)

func dashURL() string {
	if sideName != "" {
		return "http://127.0.0.1:" + itoa(dashPort)
	}
	return tailnet.LocalDashboard
}

func itoa(n int) string { return (&net.TCPAddr{Port: n}).String()[1:] }

// hostTailnet is the running connection to a tailnet-only server.
type hostTailnet struct {
	tn *tailnet.Node
}

// tailnetStart is tailnet.Start; a test looks at what happens while it runs.
var tailnetStart = tailnet.Start

// startHostTailnet joins the server's tailnet. Safe to call again. The dashboard is the app's own on this PC
// (dash.go), as for every crew with a server.
func (a *app) startHostTailnet() error {
	a.hostMu.Lock() // one at a time: the assistant and netLoop (live.go) may both ask
	defer a.hostMu.Unlock()
	return a.startHostTailnetLocked()
}

// startHostTailnetLocked is startHostTailnet with a.hostMu held.
func (a *app) startHostTailnetLocked() error {
	a.mu.Lock()
	if a.host2 != nil {
		a.mu.Unlock()
		return nil
	}
	key, control, server, name := a.set.ServerTSKey, a.set.ServerTSControl, a.set.Server, a.set.P2PName
	solo, crew := a.set.Solo, a.set.P2P // an access code is taken, and uninstalling logs out, beside solo too
	a.mu.Unlock()
	dir := a.hostTailnetDir()
	if key == "" && !dirExists(dir) {
		return nil
	}
	// Only now, for an app that has such a server: before, every app wrote its settings here once, also beside
	// other work (after the assistant's undo, where a test's folder was sometimes written to after its end).
	a.mu.Lock()
	if a.set.ServerTSDevice == "" { // kept: the app connects anew after every rest and must stay one name in the device list
		a.set.ServerTSDevice = randHex(3)
		a.save()
	}
	device := deviceName(name, a.set.ServerTSDevice)
	a.mu.Unlock()
	if target, err := url.Parse(server); err != nil || target.Scheme != "http" {
		return errors.New("tailnet: server address")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tn, err := tailnetStart(ctx, tailnet.Options{Dir: dir, Hostname: device, AuthKey: key, ControlURL: control, Logf: tailnetLog()})
	if err != nil {
		return err
	}
	a.mu.Lock()
	if a.set.Server != server || a.set.ServerTSKey != key || a.set.Solo != solo || a.set.P2P != crew { // another way to play since this began: up to a minute ago
		a.mu.Unlock()
		tn.Close()
		return errors.New("tailnet: the server changed while connecting")
	}
	a.host2 = &hostTailnet{tn: tn}
	a.mu.Unlock()
	log.Printf("tailnet server: connected")
	if err := a.ensureDash(); err != nil { // its OBS links and the app's Discord login point to this address
		log.Printf("dashboard: %v", err)
	}
	a.nudge()
	return nil
}

// hostTailnetDir is where the built-in Tailscale to a tailnet-only server keeps who it is there.
func (a *app) hostTailnetDir() string {
	return filepath.Join(filepath.Dir(a.settingsPath), "tailnet-server")
}

// hostTailnetAside puts who the app is in a server's tailnet aside when another server takes its place: an access code
// the tailnet refuses would otherwise cost the connection that still worked, and "Cancel" in the assistant could not
// bring the old server back. While the assistant runs the first one put aside stays there, the one from before it.
func (a *app) hostTailnetAside() {
	dir := a.hostTailnetDir()
	if a.loadWizardBegin() == nil {
		os.RemoveAll(dir + ".old")
	}
	if dirExists(dir + ".old") {
		os.RemoveAll(dir)
	} else {
		os.Rename(dir, dir+".old")
	}
}

// hostTailnetBack takes back what hostTailnetAside put aside, if anything.
func (a *app) hostTailnetBack() {
	if dir := a.hostTailnetDir(); dirExists(dir + ".old") {
		os.RemoveAll(dir)
		os.Rename(dir+".old", dir)
	}
}

// hostTailnetDone: the new server is here to stay, what was put aside goes. The assistant keeps it until it is done.
func (a *app) hostTailnetDone() {
	if a.loadWizardBegin() == nil {
		os.RemoveAll(a.hostTailnetDir() + ".old")
	}
}

// localOnly refuses requests that were not addressed to the local dashboard (DNS rebinding from websites).
func localOnly(next http.Handler) http.Handler {
	ok := map[string]bool{"127.0.0.1:" + itoa(dashPort): true, "localhost:" + itoa(dashPort): true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok[r.Host] {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *app) stopHostTailnet() {
	a.mu.Lock()
	h := a.host2
	a.host2 = nil
	a.mu.Unlock()
	if h != nil {
		h.tn.Close()
	}
}

// quitHostTailnet logs the app's device out of the tailnet of a server reached only through Tailscale (uninstalling):
// it cannot get in any more. It stays in the operator's list of machines until they remove it, since the access keys
// are not ephemeral on purpose (docs: "Wenn jemand aufhört"). At rest the connection is closed, so it is opened once
// more for that. The caller limits the time (uninstall.go) and closes afterwards (stopHostTailnet).
func (a *app) quitHostTailnet() {
	if err := a.startHostTailnet(); err != nil {
		log.Printf("tailnet server: %v", err)
	}
	a.mu.Lock()
	h := a.host2
	a.mu.Unlock()
	if h == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := h.tn.Logout(ctx); err != nil {
		log.Printf("tailnet server: logout: %v", err)
	}
}

// resumeHostTailnet connects if the app uses a tailnet-only server: whenever the app wakes (live.go netLoop).
func (a *app) resumeHostTailnet() {
	a.hostMu.Lock() // first: an access code just being tried may be refused, and then the old server counts again
	defer a.hostMu.Unlock()
	if !a.tailnetServer() {
		return
	}
	a.mu.Lock()
	server, key := a.set.Server, a.set.ServerTSKey
	a.mu.Unlock()
	if err := a.startHostTailnetLocked(); err != nil {
		log.Printf("tailnet server: %v", err)
		a.mu.Lock()
		if a.tailnetServerLocked() && a.set.Server == server && a.set.ServerTSKey == key { // still that way to play
			a.lastErr = "server.tailnet"
			if tailnet.IsKeyRefused(err) {
				a.lastErr = "server.access_expired"
			}
			a.bump()
		}
		a.mu.Unlock()
	}
}

// useAccessCode takes an operator's access code: remembers server and key and connects. Until a refused one is taken
// back nobody else starts the connection (hostMu): netLoop's start went on with the refused key in the old folder.
func (a *app) useAccessCode(code string) error {
	acc, err := tailnet.DecodeServerAccess(code)
	if err != nil {
		return err
	}
	way := func() [3]bool {
		done := a.setupDone()
		a.mu.Lock()
		defer a.mu.Unlock()
		return [3]bool{done, a.set.Solo, a.set.P2P}
	}
	before := way()
	a.hostMu.Lock() // up to a minute, when the old server's connection is just being tried
	defer a.hostMu.Unlock()
	if way() != before {
		return errors.New("tailnet: another way to play was chosen meanwhile")
	}
	a.stopHostTailnet()
	a.hostTailnetAside() // a new code is a fresh start
	a.mu.Lock()
	was := *a.set
	keep := was.Token != "" || dirExists(a.hostTailnetDir()+".old")
	a.endLogin() // one that still waits went through the connection just closed
	a.serverErrOver()
	if a.set.Server != acc.Server {
		a.set.Token, a.me = "", nil
	}
	a.set.Server, a.set.ServerTSKey, a.set.ServerTSControl = acc.Server, acc.Key, acc.Control
	a.save()
	a.mu.Unlock()
	err = a.startHostTailnetLocked()
	if err == nil {
		a.hostTailnetDone()
		return nil
	}
	a.mu.Lock()
	if keep && a.set.Server == acc.Server && a.set.ServerTSKey == acc.Key { // back to what worked until now, unless "Cancel" did that already
		os.RemoveAll(a.hostTailnetDir()) // what the refused code left; a server on the home network has none
		a.hostTailnetBack()
		a.set.Server, a.set.Token, a.set.ServerTSKey, a.set.ServerTSControl = was.Server, was.Token, was.ServerTSKey, was.ServerTSControl
		a.save()
		a.bump() // signed in again: the page may have looked while it was tried
	}
	a.mu.Unlock()
	a.gate.poke()
	return err
}

// randHex returns n random bytes as hex text (for device names).
func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
