package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"poecrew/app/core"
)

// soloApp is an app in solo mode as the settings hold it (the solo server itself is not started here).
func soloApp(t *testing.T) *app {
	t.Helper()
	a := testApp(t)
	a.set.Solo, a.set.Server, a.set.Token, a.set.Onboarded = true, "http://127.0.0.1:47823", "solotoken", true
	a.save()
	return a
}

func crewServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"api": 2, "dev_login": true})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func postJSON(path, body string) *http.Request {
	return httptest.NewRequest("POST", path, strings.NewReader(body))
}

func savedSettings(t *testing.T, a *app) core.Settings {
	t.Helper()
	b, err := os.ReadFile(a.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var s core.Settings
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// Who started alone and enters a crew server's address is out of solo mode: the address stays, the solo sign-in
// goes, and the next start of the app does not go back to the solo server (found by the Windows session, 24.12.:
// solo stayed on, and after a restart the crew server's address and sign-in were overwritten).
func TestCrewServerEndsSolo(t *testing.T) {
	srv := crewServer(t)
	a := soloApp(t)
	out, _ := a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+srv.URL+`"}`)).(map[string]any)
	if out["ok"] != true {
		t.Fatalf("server not taken: %v", out)
	}
	if a.set.Solo || a.set.Server != srv.URL || a.set.Token != "" {
		t.Fatalf("after a crew server: solo=%v server=%q token=%q", a.set.Solo, a.set.Server, a.set.Token)
	}
	if s := savedSettings(t, a); s.Solo || s.Server != srv.URL {
		t.Fatalf("saved: solo=%v server=%q", s.Solo, s.Server)
	}
	// The next start: nothing to resume, the address is still the crew's.
	a.resumeSolo()
	if a.set.Server != srv.URL || a.solo != nil {
		t.Fatalf("the next start went back to solo: server=%q", a.set.Server)
	}
}

// The solo server's own address entered again changes nothing.
func TestSoloAddressKeepsSolo(t *testing.T) {
	srv := crewServer(t) // stands in for the solo server
	a := soloApp(t)
	a.set.Server = srv.URL
	a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+srv.URL+`"}`))
	if !a.set.Solo || a.set.Token != "solotoken" {
		t.Fatalf("solo ended by its own address: solo=%v token=%q", a.set.Solo, a.set.Token)
	}
}

// An address that does not answer leaves solo as it is.
func TestUnreachableServerKeepsSolo(t *testing.T) {
	srv := crewServer(t)
	u := srv.URL
	srv.Close()
	a := soloApp(t)
	out, _ := a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+u+`"}`)).(map[string]string)
	if out["error"] != "server.unreachable" {
		t.Fatalf("answer: %v", out)
	}
	if !a.set.Solo || a.set.Server != "http://127.0.0.1:47823" || a.set.Token != "solotoken" {
		t.Fatalf("solo touched: solo=%v server=%q", a.set.Solo, a.set.Server)
	}
}

// A crew made without a server ends solo mode, with the solo server's address and sign-in; a join that fails
// leaves solo as it is.
func TestCrewWithoutServerEndsSolo(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := soloApp(t)
	r := postJSON("/api/p2p/join", `{"code":"not a code","name":"Anna","consent":true}`)
	r.SetPathValue("action", "join")
	if out, _ := a.handleP2PLeavingSolo(httptest.NewRecorder(), r).(map[string]string); out["error"] == "" {
		t.Fatalf("a bad code was taken: %v", out)
	}
	if !a.set.Solo || a.set.Token != "solotoken" {
		t.Fatalf("a failed join ended solo: solo=%v token=%q", a.set.Solo, a.set.Token)
	}

	r = postJSON("/api/p2p/create", `{"crew":"Ohne Server","name":"Anna","consent":true}`)
	r.SetPathValue("action", "create")
	out := a.handleP2PLeavingSolo(httptest.NewRecorder(), r)
	t.Cleanup(a.p2pStop)
	if m, _ := out.(map[string]string); m["error"] != "" {
		t.Fatalf("create: %v", m)
	}
	if a.p2pNow() == nil {
		t.Fatal("no crew")
	}
	if a.set.Solo || a.set.Server != "" || a.set.Token != "" {
		t.Fatalf("after a crew: solo=%v server=%q token=%q", a.set.Solo, a.set.Server, a.set.Token)
	}
	if s := savedSettings(t, a); s.Solo {
		t.Fatal("saved settings still say solo")
	}
}

// Inside the assistant the switch is undone like its other steps: who skips it is back in solo mode, with the
// solo server's address and sign-in.
func TestAssistantUndoBringsSoloBack(t *testing.T) {
	srv := crewServer(t)
	a := soloApp(t)
	a.handleWizardBegin(httptest.NewRecorder(), postJSON("/api/wizard/begin", "{}"))
	a.handleServer(httptest.NewRecorder(), postJSON("/api/server", `{"server":"`+srv.URL+`"}`))
	if a.set.Solo {
		t.Fatal("solo still on beside the crew server")
	}
	a.wizardUndo("", false) // the app's parts are not started here (the solo server would be)
	if !a.set.Solo || a.set.Server != "http://127.0.0.1:47823" || a.set.Token != "solotoken" {
		t.Fatalf("after undo: solo=%v server=%q token=%q", a.set.Solo, a.set.Server, a.set.Token)
	}
}
