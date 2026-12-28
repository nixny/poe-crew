package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
)

// The assistant creates nothing for good before its last step: picking another way to play undoes what it set up
// (keeping language and Discord), skipping undoes everything, and an assistant left in the middle is undone at the
// next start.
func TestWizardUndoesItsSteps(t *testing.T) {
	a := testApp(t)
	dir := filepath.Dir(a.settingsPath)
	a.set.Lang, a.set.Server = "de", "https://old.example"
	a.save()
	post := func(path, body string) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		switch path {
		case "/api/wizard/begin":
			a.handleWizardBegin(httptest.NewRecorder(), req)
		case "/api/wizard/undo":
			a.handleWizardUndo(httptest.NewRecorder(), req)
		case "/api/wizard/done":
			a.handleWizardDone(httptest.NewRecorder(), req)
		}
	}
	post("/api/wizard/begin", "{}")

	// The player picks solo: the app starts a solo server (here only its traces) and connects Discord.
	os.MkdirAll(filepath.Join(dir, "solo", "data"), 0o700)
	os.MkdirAll(filepath.Join(dir, "p2p", "files"), 0o700)
	os.WriteFile(filepath.Join(dir, "p2p", "files", "pic"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, "p2p", "crew.json"), []byte("{}"), 0o600)
	a.mu.Lock()
	a.set.Solo, a.set.Server, a.set.Token = true, "http://127.0.0.1:47823", "solotoken"
	a.set.DiscordID, a.set.DiscordName, a.set.Lang = "1", "nixny", "en"
	a.set.WelcomeSeen = true // the welcome animation ran at this first start: it never runs by itself again
	a.save()
	a.mu.Unlock()

	// Back to step 2, another way to play.
	post("/api/wizard/undo", `{"keep_identity":true}`)
	if a.set.Solo || a.set.Server != "https://old.example" || a.set.Token != "" {
		t.Fatalf("solo choice left behind: %+v", a.set)
	}
	if a.set.DiscordName != "nixny" || a.set.Lang != "en" || !a.set.WelcomeSeen {
		t.Fatalf("identity lost: %+v", a.set)
	}
	if _, err := os.Stat(filepath.Join(dir, "solo")); !os.IsNotExist(err) {
		t.Fatal("solo data of the assistant still there")
	}
	if _, err := os.Stat(filepath.Join(dir, "p2p", "crew.json")); !os.IsNotExist(err) {
		t.Fatal("crew of the assistant still there")
	}
	if _, err := os.Stat(filepath.Join(dir, "p2p", "files", "pic")); err != nil {
		t.Fatal("the Discord picture went too")
	}
	if a.loadWizardBegin() == nil {
		t.Fatal("starting point forgotten while the assistant goes on")
	}

	// The app closes in the middle: the next start undoes it all.
	a.mu.Lock()
	a.set.P2P, a.set.Onboarded = true, true
	a.save()
	a.mu.Unlock()
	b := testApp(t)
	b.settingsPath = a.settingsPath
	s, _ := core.LoadSettings(a.settingsPath)
	b.set = s
	b.wizardRecover()
	if b.set.P2P || b.set.Onboarded || b.set.DiscordName != "" || b.set.Lang != "de" || !b.set.WelcomeSeen {
		t.Fatalf("unfinished assistant not undone: %+v", b.set)
	}
	if b.loadWizardBegin() != nil {
		t.Fatal("starting point kept after undoing")
	}

	// A finished assistant keeps everything.
	post("/api/wizard/begin", "{}")
	b.mu.Lock()
	b.set.Server = "https://new.example"
	b.save()
	b.mu.Unlock()
	a.set = b.set
	post("/api/wizard/done", "{}")
	if a.loadWizardBegin() != nil || a.set.Server != "https://new.example" {
		t.Fatal("finishing did not keep the setup")
	}
}

// Nothing is live before the assistant's last step: not before "Finish", and not while it runs again.
func TestSetupDone(t *testing.T) {
	a := testApp(t)
	if a.setupDone() {
		t.Fatal("live before the assistant finished")
	}
	a.set.Onboarded = true
	if !a.setupDone() {
		t.Fatal("not live after finishing")
	}
	if err := os.WriteFile(a.wizardBeginPath(), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if a.setupDone() {
		t.Fatal("live while the assistant runs again")
	}
}

// Going back from the sign-in step takes the sign-ins back (nixny, 23.12.: "jedes zurück resetten das wovon es
// zurück geht"): the one at the server and the one at Discord are gone, only the language stays, and the assistant
// goes on (its starting point stays noted). What the player had before the assistant began is not touched.
func TestWizardBackFromSignIn(t *testing.T) {
	a := testApp(t)
	a.set.Lang = "en"
	a.save()
	a.handleWizardBegin(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/wizard/begin", strings.NewReader("{}")))
	undo := func() {
		a.handleWizardUndo(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/wizard/undo", strings.NewReader(`{"keep_lang":true}`)))
	}

	// Step 1 German, step 2 an own server, step 3 signed in there; Discord was connected on the way.
	a.mu.Lock()
	a.set.Lang, a.set.Server, a.set.Token = "de", "http://127.0.0.1:1", "token"
	a.set.DiscordID, a.set.DiscordName, a.set.DiscordPic, a.set.P2PName = "1", "nixny", "pic", "nixny"
	a.save()
	a.mu.Unlock()
	undo()
	if a.set.Token != "" || a.set.Server != "" || a.set.DiscordID != "" || a.set.DiscordName != "" || a.set.DiscordPic != "" || a.set.P2PName != "" {
		t.Fatalf("a sign-in is left: %+v", a.set)
	}
	if a.set.Lang != "de" {
		t.Fatalf("language %q, want the one chosen in step 1", a.set.Lang)
	}
	if a.loadWizardBegin() == nil {
		t.Fatal("the assistant goes on: its starting point has to stay noted")
	}

	// Set up again by someone who was connected to Discord before: that is where the app stood, it stays.
	b := testApp(t)
	b.set.DiscordID, b.set.DiscordName = "2", "before"
	b.save()
	b.handleWizardBegin(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/wizard/begin", strings.NewReader("{}")))
	b.mu.Lock()
	b.set.DiscordID, b.set.DiscordName = "3", "other"
	b.save()
	b.mu.Unlock()
	b.handleWizardUndo(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/wizard/undo", strings.NewReader(`{"keep_lang":true}`)))
	if b.set.DiscordID != "2" || b.set.DiscordName != "before" {
		t.Fatalf("what was there before the assistant: %+v", b.set)
	}
}

// The assistant run again and left in the middle: at the next start the app is set up as before, not "new" with its
// crew (it showed the overview then and counted nothing). And who stands like that already is marked as set up.
func TestWizardRunAgainAndLeft(t *testing.T) {
	a := testApp(t)
	a.mu.Lock()
	a.set.P2P, a.set.Onboarded, a.set.Lang = true, true, "de"
	a.save()
	a.mu.Unlock()
	a.handleWizardBegin(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/wizard/begin", nil))
	a.mu.Lock()
	a.set.Lang, a.set.Onboarded = "en", false // what an older page did before it began, and a change made in the assistant
	a.save()
	a.mu.Unlock()

	b := testApp(t)
	b.settingsPath = a.settingsPath
	s, _ := core.LoadSettings(a.settingsPath)
	b.set = s
	b.wizardRecover()
	if !b.set.Onboarded || !b.set.P2P || b.set.Lang != "de" || b.loadWizardBegin() != nil {
		t.Fatalf("after an assistant run again and left: %+v", b.set)
	}

	// Left "not set up" with a crew by an older version, no assistant open: healed at the start.
	b.mu.Lock()
	b.set.Onboarded = false
	b.mu.Unlock()
	b.wizardRecover()
	if !b.set.Onboarded {
		t.Fatal("a crew without the mark stayed unmarked")
	}
	// Nothing set up: the first assistant is still due.
	c := testApp(t)
	c.wizardRecover()
	if c.set.Onboarded {
		t.Fatal("an app with nothing in it counts as set up")
	}
}

// Cancelling the assistant puts the settings back, but not what is no step of it: the key the dashboard runs with (with
// the old one the browser was refused the app's own link until the next start) and a version that did not start on this
// computer. The overlay keys put back are the ones that work again.
func TestWizardUndoKeepsWhatIsNoStep(t *testing.T) {
	a := testApp(t)
	keys := make(chan string, 1)
	old := hotkeysChanged
	hotkeysChanged = func(a *app) { a.mu.Lock(); defer a.mu.Unlock(); keys <- a.set.Hotkeys["menu"] }
	t.Cleanup(func() { hotkeysChanged = old })
	a.set.Hotkeys = map[string]string{"menu": "F9"}
	a.save()
	a.handleWizardBegin(httptest.NewRecorder(), postJSON("/api/wizard/begin", "{}"))
	a.mu.Lock()
	a.set.DashKey, a.set.SkipUpdate, a.set.JustUpdated = "made in the assistant", "2.0.9", "2.1.0"
	a.set.InstalledFrom = "download.exe"
	a.set.Hotkeys = map[string]string{"menu": "F10"}
	a.mu.Unlock()
	n := a.changes.Load()
	a.handleWizardUndo(httptest.NewRecorder(), postJSON("/api/wizard/undo", "{}"))
	a.mu.Lock()
	dash, skip, just, from := a.set.DashKey, a.set.SkipUpdate, a.set.JustUpdated, a.set.InstalledFrom
	a.mu.Unlock()
	if dash != "made in the assistant" || skip != "2.0.9" || just != "2.1.0" || from != "download.exe" || a.changes.Load() == n {
		t.Fatalf("dashboard key %q, skipped %q, updated %q, installed from %q, page told %v", dash, skip, just, from, a.changes.Load() != n)
	}
	select {
	case k := <-keys:
		if k != "F9" {
			t.Fatalf("the key %q is registered", k)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the keys were not registered anew")
	}
}

// An assistant left in the middle is undone before the app's window comes up: a server that does not answer must not
// hold that up (it took 20 seconds, in which the window went on with the assistant).
func TestStartDoesNotWaitForAnOldSignIn(t *testing.T) {
	out, gate := make(chan bool, 1), make(chan bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out <- r.URL.Path == "/auth/logout"
		<-gate
	}))
	defer srv.Close()
	defer close(gate)
	a := testApp(t)
	a.handleWizardBegin(httptest.NewRecorder(), postJSON("/api/wizard/begin", "{}"))
	a.set.Server, a.set.Token = srv.URL, "tok"
	a.save()
	t0 := time.Now()
	a.wizardRecover()
	if took := time.Since(t0); took > 10*time.Second || a.set.Token != "" || a.set.Server != "" {
		t.Fatalf("after %v: server %q, token %q", took, a.set.Server, a.set.Token)
	}
	select {
	case ok := <-out:
		if !ok {
			t.Fatal("the server was asked something else")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the sign-in of the assistant stays at the server")
	}
}
