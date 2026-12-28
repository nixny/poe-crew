package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"poecrew/app/core"
)

// A download that breaks off is no refused signature, and the page can start it again: the bar stood where it had
// stopped, without a button, and the player read that the update was not genuine.
func TestBrokenUpdateDownload(t *testing.T) {
	broken := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sig" {
			w.Write([]byte("no signature of the project"))
			return
		}
		body := make([]byte, 256<<10)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		if broken {
			w.Write(body[:100<<10])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Write(body)
	}))
	defer srv.Close()
	a := testApp(t)
	u := &core.Update{Version: "2.1.0", FileName: "app.exe", AssetURL: srv.URL + "/app", SigURL: srv.URL + "/sig"}
	n := a.changes.Load()
	if err := a.download(srv.Client(), u); err == nil {
		t.Fatal("half a file taken")
	}
	if a.updateErr != "update.check" || a.updateBusy || a.updateDone != 0 || a.updateTotal != 0 || a.changes.Load() < n+2 {
		t.Fatalf("broken off: error %q, busy %v, %d of %d, page told %d times", a.updateErr, a.updateBusy, a.updateDone, a.updateTotal, a.changes.Load()-n)
	}
	broken = false
	if err := a.download(srv.Client(), u); !errors.Is(err, core.ErrSignature) || a.updateErr != "update.verify" {
		t.Fatalf("a file that is not the project's: %v, %q", err, a.updateErr)
	}
	// It waits already: the error of the try before goes.
	os.MkdirAll(a.stagingDir(), 0o700)
	p := core.StagedPath(a.stagingDir(), u.FileName)
	os.WriteFile(p, []byte("x"), 0o755)
	os.WriteFile(p+".version", []byte("2.1.0"), 0o600)
	if err := a.download(srv.Client(), u); err != nil || a.updateErr != "" || a.updateReady != "2.1.0" {
		t.Fatalf("%v, error %q beside ready %q", err, a.updateErr, a.updateReady)
	}
}

// The first look fails when the app starts with the computer, before the network is there: it is tried again soon, not
// in 6 hours. A later one that fails does not take back the version found before.
func TestUpdateIsLookedForAgain(t *testing.T) {
	oldAsset, oldCheck, oldRetry := updateAsset, checkForUpdate, updateRetry
	t.Cleanup(func() { updateAsset, checkForUpdate, updateRetry = oldAsset, oldCheck, oldRetry })
	updateAsset = func() string { return "app.exe" }
	updateRetry = 5 * time.Millisecond
	a := testApp(t)
	a.set.UpdateMode = "notify"
	a.gate.seen(&a.gate.asked) // awake
	looks := make(chan int)
	n := 0
	checkForUpdate = func(*http.Client, string, string, string) (*core.Update, error) {
		n++
		looks <- n
		if n == 1 {
			return nil, errors.New("no network")
		}
		select {} // the test ends here
	}
	a.update = &core.Update{Version: "2.1.0"} // from a look before
	go a.updateLoop()
	for want := 1; want <= 2; want++ {
		select {
		case <-looks:
		case <-time.After(20 * time.Second):
			t.Fatalf("look %d does not come", want)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.update == nil || a.updateErr != "update.check" {
		t.Fatalf("found before: %v, error %q", a.update, a.updateErr)
	}
}

// "Automatic" chosen while a version is on offer downloads it: the button went, and nothing came for 6 hours.
func TestAutomaticDownloadsWhatIsFound(t *testing.T) {
	asked := make(chan bool, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- true
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.UpdateMode = "notify"
	a.update = &core.Update{Version: "2.1.0", FileName: "app.exe", AssetURL: srv.URL + "/app", SigURL: srv.URL + "/sig"}
	a.handleSettings(httptest.NewRecorder(), postJSON("/api/settings", `{"update_mode":"auto"}`))
	select {
	case <-asked:
	case <-time.After(20 * time.Second):
		t.Fatal("not downloaded")
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) { // the folder of the test goes with it
		a.mu.Lock()
		done := !a.updateBusy && a.updateErr != ""
		a.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the download does not end")
		}
	}
}

// Opening the window looks for an update, but not over and over; the button always does and says what came of it.
func TestLookForUpdateNow(t *testing.T) {
	oldAsset, oldCheck := updateAsset, checkForUpdate
	t.Cleanup(func() { updateAsset, checkForUpdate = oldAsset, oldCheck })
	updateAsset = func() string { return "app.exe" }
	var n atomic.Int32
	end := make(chan struct{})
	t.Cleanup(func() { close(end) })
	checkForUpdate = func(*http.Client, string, string, string) (*core.Update, error) {
		switch n.Add(1) {
		case 1:
			return nil, nil
		case 2:
			return &core.Update{Version: "2.1.0"}, nil
		}
		<-end
		select {} // the test is over: its loop looks no more
	}
	a := testApp(t)
	a.set.UpdateMode = "notify"
	a.updateLook = make(chan struct{}, 1)
	look := func(body string) string {
		b, _ := json.Marshal(a.handleUpdateLook(httptest.NewRecorder(), postJSON("/api/update/look", body)))
		return string(b)
	}
	go a.updateLoop() // at rest
	for t0 := time.Now(); n.Load() < 1 && time.Since(t0) < 20*time.Second; time.Sleep(5 * time.Millisecond) {
	}
	time.Sleep(50 * time.Millisecond)
	if got := look(`{}`); got != `{"ok":true}` || len(a.updateLook) != 0 {
		t.Fatalf("opened again at once: %s, %d waiting", got, len(a.updateLook))
	}
	if got := look(`{"now":true}`); got != `{"found":true,"ok":true}` || n.Load() != 2 {
		t.Fatalf("the button: %s after %d looks", got, n.Load())
	}
	a.mu.Lock()
	a.updateLooked = time.Now().Add(-time.Hour)
	a.mu.Unlock()
	look(`{}`)
	for t0 := time.Now(); n.Load() < 3; time.Sleep(5 * time.Millisecond) {
		if time.Since(t0) > 20*time.Second {
			t.Fatal("opened after an hour: not looked")
		}
	}
}
