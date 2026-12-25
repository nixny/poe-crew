package main

import (
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// Uninstalling hands the data folder and the program to the system's part, then ends the app; where there is no
// such part, the app says so and keeps running.
func TestUninstall(t *testing.T) {
	a := testApp(t)
	var gotDir, gotExe string
	ended := make(chan bool, 1)
	oldU, oldE := uninstallApp, exitApp
	defer func() { uninstallApp, exitApp = oldU, oldE }()
	exitApp = func() { uninstallDone.Store(false); ended <- true } // the tests uninstall more than once

	uninstallApp = func(dataDir, exe string) error { return errNoUninstall }
	got, _ := a.handleUninstall(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/uninstall", nil)).(map[string]string)
	if got["error"] != "uninstall.unavailable" {
		t.Fatalf("without a system part: %v", got)
	}

	uninstallApp = func(dataDir, exe string) error { gotDir, gotExe = dataDir, exe; return nil }
	a.handleUninstall(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/uninstall", nil))
	if gotDir != "" || gotExe == "" { // the test's settings folder is not called "PoE Crew": not ours to remove
		t.Fatalf("handed over %q %q", gotDir, gotExe)
	}
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("the app did not end")
	}

	// The app's own folder ("PoE Crew") is handed over for removal.
	a.settingsPath = filepath.Join(t.TempDir(), "PoE Crew", "settings.json")
	a.handleUninstall(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/uninstall", nil))
	if gotDir != filepath.Dir(a.settingsPath) {
		t.Fatalf("own folder not handed over: %q", gotDir)
	}
	<-ended
}

// Uninstalling takes the app's devices out of the crew's network first (nixny, 25.12.), waits for that only so long,
// and leaves them where they are on a system that cannot remove the app.
func TestUninstallLeavesTheTailnet(t *testing.T) {
	a := testApp(t)
	oldU, oldE, oldQ, oldH, oldL := uninstallApp, exitApp, quitTailnets, uninstallHere, uninstallNetLimit
	defer func() {
		uninstallApp, exitApp, quitTailnets, uninstallHere, uninstallNetLimit = oldU, oldE, oldQ, oldH, oldL
	}()
	ended := make(chan bool, 3)
	exitApp = func() { uninstallDone.Store(false); ended <- true } // the tests uninstall more than once
	var order []string
	uninstallApp = func(dataDir, exe string) error { order = append(order, "remove"); return nil }
	quitTailnets = func(*app) { order = append(order, "quit") }
	post := func() any {
		return a.handleUninstall(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/uninstall", nil))
	}

	uninstallHere = true
	if got, _ := post().(map[string]bool); !got["ok"] || len(order) != 2 || order[0] != "quit" || order[1] != "remove" {
		t.Fatalf("answer %v, order %v", got, order)
	}
	<-ended

	// No connection: the devices never leave. Uninstalling goes through all the same.
	hang := make(chan bool)
	defer close(hang)
	quitTailnets = func(*app) { <-hang }
	uninstallNetLimit = 50 * time.Millisecond
	t0 := time.Now()
	if got, _ := post().(map[string]bool); !got["ok"] || time.Since(t0) > 2*time.Second {
		t.Fatalf("answer %v after %v", got, time.Since(t0))
	}
	<-ended

	// Asked again while the first run still waits for the network, and again after it went through: one run.
	order = nil
	wait, in := make(chan bool), make(chan bool, 1)
	quitTailnets = func(*app) { order = append(order, "quit"); in <- true; <-wait }
	uninstallNetLimit = 5 * time.Second
	first := make(chan any, 1)
	go func() { first <- post() }()
	<-in
	if got, _ := post().(map[string]bool); !got["ok"] {
		t.Fatalf("second call meanwhile: %v", got)
	}
	exitApp = func() { ended <- true } // this once the app stays "ended"
	close(wait)
	if got, _ := (<-first).(map[string]bool); !got["ok"] {
		t.Fatalf("first call: %v", got)
	}
	if got, _ := post().(map[string]bool); !got["ok"] || len(order) != 2 {
		t.Fatalf("a call afterwards: %v, order %v (want one quit and one remove)", got, order)
	}
	<-ended
	uninstallDone.Store(false)
	exitApp = func() { uninstallDone.Store(false); ended <- true }

	// A system without a part that removes the app: the app stays, and so do its devices.
	order = nil
	quitTailnets = func(*app) { order = append(order, "quit") }
	uninstallHere = false
	uninstallApp = func(dataDir, exe string) error { return errNoUninstall }
	if got, _ := post().(map[string]string); got["error"] != "uninstall.unavailable" || len(order) != 0 {
		t.Fatalf("answer %v, order %v", got, order)
	}
}
