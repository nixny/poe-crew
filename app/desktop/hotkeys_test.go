package main

import (
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHotkeysParseAndChoose(t *testing.T) {
	for in, want := range map[string]string{"shift+f8": "Shift+F8", "Alt + Ctrl + K": "Ctrl+Alt+K", "F12": "F12", "Ctrl+Shift+7": "Ctrl+Shift+7", "insert": "Insert", "ctrl+numadd": "Ctrl+NumAdd", "Num5": "Num5"} {
		k, err := parseHotkey(in)
		if err != nil || k.String() != want {
			t.Errorf("%q: %v %v, want %s", in, k, err, want)
		}
	}
	for _, bad := range []string{"", "Shift+", "Hyper+K", "Ctrl+F25", "Ctrl+Space", "Mouse1", "Mouse2", "Left"} {
		if _, err := parseHotkey(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	for _, s := range []string{"K", "7"} { // a Mac would take it from every program
		if k, err := parseHotkey(s); (err == nil) != (runtime.GOOS != "darwin") || err == nil && !k.plain() {
			t.Errorf("%s alone: %v", s, err)
		}
	}
	for s, want := range map[string]bool{"Shift+K": false, "Ctrl+K": false, "Ctrl+Shift+7": false, "F8": false, "Num5": false, "Insert": false} {
		if k, _ := parseHotkey(s); k.plain() != want {
			t.Errorf("%s: plain %v", s, k.plain())
		}
	}
	if _, err := parseHotkey("Ctrl+Alt+Cmd+K"); (err == nil) != (runtime.GOOS == "darwin") {
		t.Error("Cmd is for the Mac only")
	}
	if _, err := parseHotkey("Mouse4"); (err == nil) != (runtime.GOOS != "darwin") {
		t.Error("the mouse's side buttons are for Windows only")
	}
	if _, err := parseHotkey("Cmd+K"); err == nil {
		t.Error("Cmd with a key alone taken (the Mac's menus use it)")
	}

	a := testApp(t)
	if err := a.setHotkeys(map[string]string{"show": "Ctrl+Shift+O"}); err != nil {
		t.Fatal(err)
	}
	if got := a.hotkeysNow()["show"]; got != "Ctrl+Shift+O" {
		t.Fatalf("show = %s", got)
	}
	def := defaultHotkeys()
	if err := a.setHotkeys(map[string]string{"sound": "Ctrl+Shift+O"}); err == nil || err.Error() != "hotkey.same" {
		t.Fatalf("one key for two things: %v", err)
	}
	if err := a.setHotkeys(map[string]string{"show": ""}); err != nil || a.hotkeysNow()["show"] != def["show"] || a.set.Hotkeys != nil {
		t.Fatalf("back to the default: %v %v", err, a.set.Hotkeys)
	}
	if err := a.setHotkeys(map[string]string{"jump": "F5"}); err == nil {
		t.Fatal("unknown function taken")
	}
	// A key chosen before another function came with it as its default: the choice stays, and other keys can be changed.
	a.set.Hotkeys = map[string]string{"sound": def["glance"]}
	if now := a.hotkeysNow(); now["sound"] != def["glance"] || now["glance"] != "" {
		t.Fatalf("taken default: %v", now)
	}
	if err := a.setHotkeys(map[string]string{"menu": "Ctrl+Shift+M"}); err != nil {
		t.Fatalf("another key: %v", err)
	}
	if err := a.setHotkeys(map[string]string{"glance": ""}); err == nil {
		t.Fatal("two functions on one key")
	}
	if def["item"] != "" || def["craft"] != "" {
		t.Error("the card of an item needs no key (nixny, 30.12.)")
	}
	if err := a.setHotkeys(map[string]string{"item": "Ctrl+Shift+I"}); err != nil || a.hotkeysNow()["item"] != "Ctrl+Shift+I" {
		t.Fatalf("a key of its own: %v", err)
	}
	if err := a.setHotkeys(map[string]string{"item": ""}); err != nil || a.hotkeysNow()["item"] != "" {
		t.Fatalf("none again: %v", err)
	}
}

// While a key is chosen the app holds none: the system would keep them from the page, which could not say "taken".
func TestKeysFreeWhileChoosing(t *testing.T) {
	a, was := testApp(t), hotkeysChanged
	var again atomic.Int32
	hotkeysChanged = func(*app) { again.Add(1) }
	t.Cleanup(func() { hotkeysChanged = was })
	say := func(on string) {
		a.handleKeysFree(nil, httptest.NewRequest("POST", "/api/overlay/keys", strings.NewReader(`{"on":`+on+`}`)))
	}
	if say("true"); len(a.hotkeysHeld()) != 0 || a.hotkeysNow()["menu"] == "" || again.Load() != 1 {
		t.Errorf("chosen: held %v, again %d", a.hotkeysHeld(), again.Load())
	}
	say("true") // another field: the first one's end does not count any more
	if say("false"); a.hotkeysHeld()["menu"] == "" || again.Load() != 3 || a.keysBack != nil {
		t.Errorf("done: held %v, again %d", a.hotkeysHeld(), again.Load())
	}
	say("true") // chosen: the settings take the keys again, also when the choice is refused
	r := httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"hotkeys":{"menu":"Ctrl+Space"}}`))
	if d, _ := a.handleSettings(httptest.NewRecorder(), r).(map[string]string); d["error"] == "" || a.hotkeysHeld()["menu"] == "" || a.keysBack != nil {
		t.Errorf("refused: %v, held %v", d, a.hotkeysHeld())
	}
	time.Sleep(50 * time.Millisecond) // its hotkeysChanged runs beside
	n := len(a.cards.items)
	a.keyTaken("Shift+F8", "taken")
	if a.keyTaken("Shift+F8", "taken"); len(a.cards.items) != n+1 {
		t.Errorf("said %d times", len(a.cards.items)-n)
	}
}
