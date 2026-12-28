package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
)

// Reset brings the first start back but deletes nothing: the old settings and folders are kept beside them, and
// what belongs to the PC (language, dashboard key, autostart) stays.
func TestResetKeepsOldSetupAside(t *testing.T) {
	a := testApp(t)
	dir := filepath.Dir(a.settingsPath)
	a.set.Lang, a.set.DashKey, a.set.Autostart, a.set.WelcomeSeen = "de", "dk", true, true
	a.set.Server, a.set.Token, a.set.Onboarded, a.set.P2PName, a.set.LogFile = "", "", true, "Alex", "/x/Client.txt"
	a.set.LogOffset, a.set.SkipUpdate, a.set.Hotkeys = 4711, "2.0.9", map[string]string{"menu": "F9"}
	a.save()
	keys := make(chan string, 1)
	old := hotkeysChanged
	hotkeysChanged = func(a *app) { a.mu.Lock(); defer a.mu.Unlock(); keys <- a.set.Hotkeys["menu"] }
	t.Cleanup(func() { hotkeysChanged = old })
	os.MkdirAll(filepath.Join(dir, "p2p"), 0o700)
	os.WriteFile(filepath.Join(dir, "p2p", "crew.json"), []byte("{}"), 0o600)
	os.MkdirAll(filepath.Join(dir, "webview2"), 0o700)

	got, _ := a.handleReset(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/reset", nil)).(map[string]any)
	kept, _ := got["kept"].(string)
	if got["ok"] != true || !strings.HasPrefix(filepath.Base(kept), "reset-") {
		t.Fatalf("reset: %v", got)
	}
	if _, err := os.Stat(filepath.Join(kept, "p2p", "crew.json")); err != nil {
		t.Fatalf("crew without a server not kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "p2p")); !os.IsNotExist(err) {
		t.Fatal("p2p folder still in place")
	}
	if _, err := os.Stat(filepath.Join(dir, "webview2")); err != nil {
		t.Fatal("the PC's WebView2 folder was moved")
	}
	if b, _ := os.ReadFile(filepath.Join(kept, "settings.json")); !strings.Contains(string(b), "Alex") {
		t.Fatal("old settings not kept")
	}
	s, err := core.LoadSettings(a.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if s.Onboarded || s.P2PName != "" {
		t.Fatalf("setup not reset: %+v", s)
	}
	if s.Lang != "de" || s.DashKey != "dk" || !s.Autostart || !s.WelcomeSeen || !s.Overlay {
		t.Fatalf("PC settings lost: %+v", s)
	}
	// The app reads on in the same log: without its name the next start took it for a new one and skipped what the game
	// wrote in between. And a version that did not start on this computer is not fetched again.
	if s.LogFile != "/x/Client.txt" || s.LogOffset != 4711 || s.SkipUpdate != "2.0.9" {
		t.Fatalf("log %q at %d, skipped version %q", s.LogFile, s.LogOffset, s.SkipUpdate)
	}
	select { // the keys the page shows are the ones that work
	case k := <-keys:
		if k != "" {
			t.Fatalf("the old key %q is still registered", k)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the keys were not registered anew")
	}
}
