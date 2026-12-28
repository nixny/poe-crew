package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/tailnet"
)

// What a server or a way to play left behind must not say anything about the next one.

// "No connection", "sign in again" and "access code has expired" go with the server they are about: on signing out, when
// another server answers, and when a new sign-in starts at one that answers. Signed out, nobody else took them away.
func TestServerErrorGoesWithTheServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"api":2,"discord":true}`))
	}))
	defer srv.Close()
	old := openBrowser
	openBrowser = func(string) error { return nil }
	defer func() { openBrowser = old }()
	do := map[string]func(a *app) any{
		"sign out": func(a *app) any { return a.handleLogout(httptest.NewRecorder(), postJSON("/api/logout", `{}`)) },
		"another server": func(a *app) any {
			return a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+srv.URL+`"}`))
		},
		"sign in": func(a *app) any {
			a.set.Server = srv.URL
			return a.handleLogin(httptest.NewRecorder(), postJSON("/api/login", `{}`))
		},
	}
	for what, act := range do {
		for _, code := range []string{"network", "server.access_expired", "settings.save"} {
			a := testApp(t)
			a.set.Server, a.lastErr = "http://127.0.0.1:1", code
			n := a.changes.Load()
			if m, _ := act(a).(map[string]string); m["error"] != "" {
				t.Fatalf("%s: %v", what, m)
			}
			a.mu.Lock()
			got := a.lastErr
			a.endLogin()
			a.mu.Unlock()
			want := ""
			if code == "settings.save" { // not about a server; the next save that works takes it back
				a.mu.Lock()
				a.lastErr = code
				a.save()
				got = a.lastErr
				a.mu.Unlock()
			}
			if got != want || a.changes.Load() == n {
				t.Errorf("%s with %q: %q stands, page told: %v", what, code, got, a.changes.Load() != n)
			}
		}
	}
}

// An app that is too old for the server says so: "no crew server answers at this address" sent the player looking for a
// typing mistake.
func TestTooOldForTheServerIsSaid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUpgradeRequired) }))
	defer srv.Close()
	a := testApp(t)
	if m, _ := a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+srv.URL+`"}`)).(map[string]string); m["error"] != "app.outdated" {
		t.Errorf("entering the address: %v", m)
	}
	a.set.Server = srv.URL
	if m, _ := a.handleLogin(httptest.NewRecorder(), postJSON("/api/login", `{}`)).(map[string]string); m["error"] != "app.outdated" {
		t.Errorf("signing in: %v", m)
	}
}

// A second "sign in" while the first one waits for the browser is not "enter the server first".
func TestSignInTwiceWaitsOnce(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.loggingIn = "http://127.0.0.1:1", true
	if m, _ := a.handleLogin(httptest.NewRecorder(), postJSON("/api/login", `{}`)).(map[string]string); m["error"] != "" {
		t.Fatalf("answer: %v", m)
	}
}

// Beside a crew without a server the old crew's server is left alone: it went on being asked, and its "no connection"
// stood over the new crew for good. The sign-in stays, and leaving the crew brings the old one back.
func TestCrewWithoutServerLeavesTheServerAlone(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	var asked atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token, a.set.Onboarded, a.lastErr = srv.URL, "tok", true, "network"
	a.me = &core.Me{ID: "old"}
	r := postJSON("/api/p2p/create", `{"crew":"Ohne Server","name":"Anna","consent":true}`)
	r.SetPathValue("action", "create")
	got := a.handleP2PLeavingSolo(httptest.NewRecorder(), r)
	t.Cleanup(a.p2pStop)
	if m, _ := got.(map[string]string); m["error"] != "" {
		t.Fatalf("create: %v", m)
	}
	state := func() map[string]any {
		return a.handleState(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil)).(map[string]any)
	}
	a.gate.seen(&a.gate.asked) // awake
	st := state()
	a.feedOnce(&feedState{})
	if st["error"] != "" || a.me != nil || a.online() || asked.Load() != 0 {
		t.Fatalf("error %q, profile %v, asked %d times", st["error"], a.me, asked.Load())
	}
	if a.set.Token != "tok" || a.set.Server != srv.URL {
		t.Fatalf("signed out: token %q, server %q", a.set.Token, a.set.Server)
	}
	a.p2pLeave(a.p2pNow(), "")
	state()
	if !a.online() || asked.Load() == 0 {
		t.Fatal("after leaving the crew the old server is not asked")
	}
}

// The access to a server that is only in the tailnet counts only while the player plays there. Solo waited for it
// before it talked to its own server.
func TestOldTailnetAccessCountsOnlyThere(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.set.ServerTSKey = "http://100.64.0.9:8080", "tskey-auth-x"
	if !a.tailnetServer() {
		t.Fatal("not taken for a tailnet server")
	}
	a.set.Solo, a.set.Server = true, "http://127.0.0.1:47823"
	if a.tailnetServer() || !a.serverReady() {
		t.Fatal("solo waits for the old server's tailnet")
	}
	a.set.Solo, a.set.P2P = false, true
	if a.tailnetServer() {
		t.Fatal("a crew without a server waits for the old server's tailnet")
	}
}

// Another server drops the old one's way through the tailnet. In the assistant the way back is kept until it is done.
func TestAnotherServerDropsTheOldTailnet(t *testing.T) {
	srv := crewServer(t)
	for _, wizard := range []bool{false, true} {
		a := testApp(t)
		a.set.Server, a.set.ServerTSKey, a.set.Token = "http://100.64.0.9:8080", "tskey-auth-x", "tok"
		who := filepath.Join(a.hostTailnetDir(), "tailscaled.state")
		os.MkdirAll(filepath.Dir(who), 0o700)
		os.WriteFile(who, []byte("this device"), 0o600)
		if wizard {
			a.handleWizardBegin(httptest.NewRecorder(), postJSON("/api/wizard/begin", "{}"))
		}
		a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+srv.URL+`"}`))
		if a.set.Server != srv.URL || a.tailnetServer() {
			t.Fatalf("assistant %v: server %q still goes through the tailnet", wizard, a.set.Server)
		}
		if !wizard {
			if dirExists(a.hostTailnetDir() + ".old") {
				t.Fatal("the old device's key is left")
			}
			continue
		}
		a.wizardUndo("", false)
		if b, _ := os.ReadFile(who); string(b) != "this device" || !a.tailnetServer() || a.set.Token != "tok" {
			t.Fatalf("after cancelling the assistant the old server cannot be reached any more: %q", b)
		}
	}
}

// An access code that leads nowhere does not cost the sign-in that worked.
func TestRefusedAccessCodeKeepsTheOldServer(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.set.ServerTSKey, a.set.Token = "http://100.64.0.9:8080", "old", "tok"
	who := filepath.Join(a.hostTailnetDir(), "tailscaled.state")
	os.MkdirAll(filepath.Dir(who), 0o700)
	os.WriteFile(who, []byte("this device"), 0o600)
	a.loggingIn = true
	// In a test the built-in Tailscale does not start without a control server of the test's own.
	if err := a.useAccessCode(tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: "http://100.64.0.7:8080", Key: "tskey-auth-new"})); err == nil {
		t.Fatal("a broken access was taken")
	}
	b, _ := os.ReadFile(who)
	if a.set.Server != "http://100.64.0.9:8080" || a.set.ServerTSKey != "old" || a.set.Token != "tok" || string(b) != "this device" {
		t.Fatalf("server %q, key %q, token %q, device %q", a.set.Server, a.set.ServerTSKey, a.set.Token, b)
	}
}

// The same for a sign-in at a server on the home network: it needs no tailnet, before or after.
func TestRefusedAccessCodeKeepsAPlainServer(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.set.Token = "http://192.168.1.5:8080", "tok"
	if err := a.useAccessCode(tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: "http://100.64.0.7:8080", Key: "tskey-auth-new"})); err == nil {
		t.Fatal("a broken access was taken")
	}
	if a.set.Server != "http://192.168.1.5:8080" || a.set.Token != "tok" || a.tailnetServer() {
		t.Fatalf("server %q, token %q, through the tailnet %v", a.set.Server, a.set.Token, a.tailnetServer())
	}
}

// While an access code is tried, netLoop wants to connect too and waits. It must not go on with the refused code: its
// "access code has expired" then stood over the old server that works, and its Tailscale worked in that one's folder.
func TestRefusedAccessCodeIsNotTriedByNetLoop(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.set.Token = "http://192.168.1.5:8080", "tok"
	over := make(chan bool)
	go func() {
		defer close(over)
		for i := 0; i < 300; i++ {
			a.useAccessCode(tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: "http://100.64.0.7:8080", Key: "tskey-auth-new"}))
		}
	}()
	for done := false; !done; {
		select {
		case <-over:
			done = true
		default:
			a.resumeHostTailnet()
		}
		a.mu.Lock()
		e := a.lastErr
		a.mu.Unlock()
		if e != "" {
			<-over
			t.Fatalf("said over the old server: %q", e)
		}
	}
}

// "Cancel" while an access code is tried brings the old server back at once; the code's refusal afterwards takes
// nothing away again.
func TestRefusalAfterCancelTakesNothing(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.set.ServerTSKey, a.set.Token = "http://100.64.0.9:8080", "old", "tok"
	who := filepath.Join(a.hostTailnetDir(), "tailscaled.state")
	os.MkdirAll(filepath.Dir(who), 0o700)
	os.WriteFile(who, []byte("this device"), 0o600)
	undone := false
	tailnetStart = func(context.Context, tailnet.Options) (*tailnet.Node, error) {
		undone = true
		a.hostTailnetBack()
		a.mu.Lock()
		a.set.Server, a.set.ServerTSKey = "http://100.64.0.9:8080", "old"
		a.mu.Unlock()
		return nil, errors.New("refused")
	}
	defer func() { tailnetStart = tailnet.Start }()
	a.useAccessCode(tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: "http://100.64.0.7:8080", Key: "tskey-auth-new"}))
	if b, _ := os.ReadFile(who); !undone || string(b) != "this device" || a.set.Server != "http://100.64.0.9:8080" {
		t.Fatalf("server %q, device %q", a.set.Server, b)
	}
}

// An access code that has to wait (the old server's connection is just being tried) does not undo what the player chose
// in the meantime: it ended the solo mode that had just begun.
func TestWaitingAccessCodeLeavesALaterChoice(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.set.ServerTSKey = "http://100.64.0.9:8080", "old"
	tried := false
	tailnetStart = func(context.Context, tailnet.Options) (*tailnet.Node, error) {
		tried = true
		return nil, errors.New("refused")
	}
	defer func() { tailnetStart = tailnet.Start }()
	a.hostMu.Lock()
	done := make(chan error, 1)
	go func() {
		done <- a.useAccessCode(tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: "http://100.64.0.7:8080", Key: "tskey-auth-new"}))
	}()
	time.Sleep(300 * time.Millisecond) // it waits now
	a.mu.Lock()
	a.set.Solo, a.set.Server, a.set.Token = true, "http://127.0.0.1:1", "solotoken"
	a.mu.Unlock()
	a.hostMu.Unlock()
	if err := <-done; err == nil || tried || !a.set.Solo || a.set.Server != "http://127.0.0.1:1" || a.set.Token != "solotoken" {
		t.Fatalf("%v, tried %v, solo %v, server %q, token %q", err, tried, a.set.Solo, a.set.Server, a.set.Token)
	}
}

// fakeSolo makes the test program stand in for the solo server: "wait" holds its start back until the file goes.
func fakeSolo(t *testing.T) (wait string) {
	if runtime.GOOS == "windows" {
		t.Skip("starts through a shell script")
	}
	dir := t.TempDir()
	wait = filepath.Join(dir, "wait")
	script := filepath.Join(dir, "solo.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec '"+os.Args[0]+"' '-test.run=^TestFakeSoloServer$'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POECREW_SOLO_BINARY", script)
	t.Setenv("ZZ_FAKE_SOLO", wait)
	return wait
}

// TestFakeSoloServer is no test: it is the solo server of fakeSolo, in its own process.
func TestFakeSoloServer(t *testing.T) {
	wait := os.Getenv("ZZ_FAKE_SOLO")
	if wait == "" || os.Getenv("POECREW_SOLO") == "" {
		t.Skip("only as the solo server of another test")
	}
	os.WriteFile(filepath.Join(os.Getenv("POECREW_DATA"), "solo.key"), []byte("key"), 0o600)
	go http.ListenAndServe(os.Getenv("POECREW_LISTEN"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := os.Stat(wait); err == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"token": "solotoken", "api": 2})
	}))
	bufio.NewReader(os.Stdin).ReadByte() // the app closes it to end the server
}

// Solo and a sign-in that still waits at a crew's server: solo's own sign-in stays. The other way round, a solo server
// that is still starting when the player goes to a crew's server leaves that address alone.
func TestSoloStartAndAnotherWay(t *testing.T) {
	wait := fakeSolo(t)
	srv := crewServer(t)
	a := testApp(t)
	t.Cleanup(a.stopSolo)
	a.set.Server, a.loggingIn, a.lastErr = srv.URL, true, "solo.start"
	run := a.loginRun
	if err := a.startSolo(); err != nil {
		t.Fatal(err)
	}
	if a.loginRun == run || a.loggingIn || a.lastErr != "" || a.set.Token != "solotoken" {
		t.Fatalf("waiting %v, error %q, token %q", a.loggingIn, a.lastErr, a.set.Token)
	}
	a.stopSolo()

	os.WriteFile(wait, nil, 0o600)
	a.set.Solo = true
	done := make(chan error, 1)
	go func() { done <- a.startSolo() }()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		a.mu.Lock()
		busy := a.soloBusy
		a.mu.Unlock()
		if busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("solo does not start")
		}
	}
	a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+srv.URL+`"}`))
	os.Remove(wait)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if a.set.Solo || a.solo != nil || a.set.Server != srv.URL {
		t.Fatalf("solo came back over the crew's server: solo %v, server %q", a.set.Solo, a.set.Server)
	}
}

// A solo server that does not come up at the start of the app is tried again, and the error goes when it runs.
func TestSoloIsTriedAgain(t *testing.T) {
	fakeSolo(t)
	good := os.Getenv("POECREW_SOLO_BINARY")
	t.Setenv("POECREW_SOLO_BINARY", filepath.Join(t.TempDir(), "not there"))
	old := soloRetry
	soloRetry = 50 * time.Millisecond
	defer func() { soloRetry = old }()
	a := testApp(t)
	t.Cleanup(a.stopSolo)
	a.set.Solo = true
	var over atomic.Bool
	go func() { a.resumeSolo(); over.Store(true) }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			a.mu.Lock()
			yes := ok()
			a.mu.Unlock()
			if yes {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	until("the failed start is not said", func() bool { return a.lastErr == "solo.start" })
	os.Setenv("POECREW_SOLO_BINARY", good)
	until("solo is not tried again", func() bool { return a.solo != nil && a.lastErr == "" })
	until("it goes on trying although it runs", over.Load)

	// Ended by something else, it comes back.
	a.mu.Lock()
	first := a.solo
	a.mu.Unlock()
	if p, err := os.FindProcess(first.PID()); err != nil || p.Kill() != nil {
		t.Fatal("the server cannot be ended")
	}
	until("solo does not come back after its server ended", func() bool { return a.solo != nil && a.solo != first })
	if a.soloWait != time.Second {
		t.Fatalf("waited %v", a.soloWait)
	}
	// One that does not last is started ever more rarely.
	a.mu.Lock()
	second := a.solo
	a.mu.Unlock()
	if p, err := os.FindProcess(second.PID()); err != nil || p.Kill() != nil {
		t.Fatal("the second server cannot be ended")
	}
	until("the pause does not grow", func() bool { return a.soloWait == 2*time.Second })
}

// The crew's creator deleted it, and an old sign-in rests beside it: the first answer of its server does not wipe the
// message before the player has read it. A minute later it does.
func TestCrewEndedIsSaid(t *testing.T) {
	srv := crewServer(t)
	a := testApp(t)
	a.set.Server, a.set.Token, a.lastErr = srv.URL, "tok", "p2p.crew_ended"
	state := func() any {
		return a.handleState(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil)).(map[string]any)["error"]
	}
	if e := state(); e != "p2p.crew_ended" {
		t.Fatalf("the page reads %q", e)
	}
	a.endedAt = a.endedAt.Add(-2 * time.Minute)
	a.fetchMe(a.client())
	if a.lastErr != "" {
		t.Fatalf("for ever: %q", a.lastErr)
	}
}

// At rest nobody asks the server, so "no connection" from before says nothing any more.
func TestRestForgetsNoConnection(t *testing.T) {
	a := liveApp(t, &core.Settings{Server: "http://127.0.0.1:1", Token: "tok"})
	a.gate.seen(&a.gate.asked)
	n := &netRun{}
	a.netStep(n)
	a.lastErr = "network"
	a.netStep(n)
	if a.lastErr != "network" {
		t.Fatal("forgotten while awake")
	}
	a.gate.asked.Store(0)
	told := a.changes.Load()
	a.netStep(n)
	if a.lastErr != "" || a.changes.Load() == told {
		t.Fatalf("at rest: %q", a.lastErr)
	}
}

// Notes that are over are not shown any more: a reading of the game's log that found no crew once there is one, and the
// damaged settings once the app is set up anew.
func TestNotesThatAreOver(t *testing.T) {
	a := testApp(t)
	a.logAgain = &logReadState{Error: "log.no_crew", noCrew: true}
	state := func() *logReadState {
		m := a.handleState(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil)).(map[string]any)
		return m["log_read"].(*logReadState)
	}
	if state() == nil {
		t.Fatal("not said without a crew")
	}
	a.me = &core.Me{ID: "me"}
	json.Unmarshal([]byte(`{"id":"me","crew":{"id":"c","name":"Crew"}}`), a.me)
	if l := state(); l != nil {
		t.Fatalf("still there in a crew: %+v", l)
	}
	a.logAgain = &logReadState{Error: "network", noCrew: true}
	if l := state(); l != nil {
		t.Fatalf("the server has answered: %+v", l)
	}
	a.logAgain = &logReadState{Error: "network"} // broken off while sending: the player has to read that
	if l := state(); l == nil {
		t.Fatal("a reading that broke off is not said")
	}
	a.lastErr = "settings.reset"
	a.handleWizardDone(httptest.NewRecorder(), postJSON("/api/wizard/done", "{}"))
	if a.lastErr != "" {
		t.Fatalf("after the assistant: %q", a.lastErr)
	}
}

// Signed in, but the server does not answer: the reading of the game's log does not claim that there is no crew.
func TestLogReadWithoutAnswer(t *testing.T) {
	a := testApp(t)
	a.set.Server, a.set.Token = "http://127.0.0.1:1", "tok"
	a.logAgain = &logReadState{Busy: true}
	a.logReadRun(filepath.Join(t.TempDir(), "Client.txt"), false)
	if a.logAgain.Error != "network" {
		t.Fatalf("no answer: %q", a.logAgain.Error)
	}
	a.set.Server, a.set.Token = "", ""
	a.logReadRun(filepath.Join(t.TempDir(), "Client.txt"), false)
	if a.logAgain.Error != "log.no_crew" {
		t.Fatalf("no crew: %q", a.logAgain.Error)
	}
}

// Solo started again without a name (the assistant run once more) keeps the one it had.
func TestSoloKeepsItsName(t *testing.T) {
	a := testApp(t)
	a.soloBusy = true // nothing is really started here
	for _, c := range [][2]string{{"Anna", "Anna"}, {"", "Anna"}, {"Bert", "Bert"}} {
		a.handleSolo(httptest.NewRecorder(), postJSON("/api/solo", `{"on":true,"name":"`+c[0]+`"}`))
		a.mu.Lock()
		name := a.set.SoloName
		a.mu.Unlock()
		if name != c[1] {
			t.Fatalf("started as %q: %q", c[0], name)
		}
	}
}
