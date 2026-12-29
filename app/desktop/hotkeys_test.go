package main

import (
	"runtime"
	"testing"
)

func TestHotkeysParseAndChoose(t *testing.T) {
	for in, want := range map[string]string{"shift+f8": "Shift+F8", "Alt + Ctrl + K": "Ctrl+Alt+K", "F12": "F12", "Ctrl+Shift+7": "Ctrl+Shift+7", "insert": "Insert", "ctrl+numadd": "Ctrl+NumAdd", "Num5": "Num5"} {
		k, err := parseHotkey(in)
		if err != nil || k.String() != want {
			t.Errorf("%q: %v %v, want %s", in, k, err, want)
		}
	}
	for _, bad := range []string{"", "K", "7", "Shift+", "Hyper+K", "Ctrl+F25", "Ctrl+Space", "Mouse1", "Mouse2", "Left"} {
		if _, err := parseHotkey(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	if _, err := parseHotkey("Alt+Cmd+K"); (err == nil) != (runtime.GOOS == "darwin") {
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
	a.set.Hotkeys = map[string]string{"sound": def["item"]}
	if now := a.hotkeysNow(); now["sound"] != def["item"] || now["item"] != "" {
		t.Fatalf("taken default: %v", now)
	}
	if err := a.setHotkeys(map[string]string{"menu": "Ctrl+Shift+M"}); err != nil {
		t.Fatalf("another key: %v", err)
	}
	if err := a.setHotkeys(map[string]string{"item": ""}); err == nil {
		t.Fatal("two functions on one key")
	}
	if err := a.setHotkeys(map[string]string{"item": "Ctrl+Shift+I"}); err != nil || a.hotkeysNow()["item"] != "Ctrl+Shift+I" {
		t.Fatalf("a key of its own: %v", err)
	}
}
