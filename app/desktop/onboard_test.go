package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"poecrew/app/core"
)

// After the assistant the app reads the game log once: the character played last is in the banner with its class
// and level at once, not only after the next level-up.
func TestCharFromLog(t *testing.T) {
	a := testApp(t)
	const pre = "2026/12/22 10:00:00 123456 abc [INFO Client 4242] "
	log := filepath.Join(t.TempDir(), "Client.txt")
	lines := pre + ": NixnyFrost (Sorceress) is now level 30\n" +
		pre + ": NixnyRonin (Invoker) is now level 91\n" +
		pre + ": NixnyFrost (Sorceress) is now level 31\n" +
		pre + ": NixnyRonin (Invoker) is now level 92\n"
	if err := os.WriteFile(log, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	a.set.LogPath = log
	chars, ok := scanLogChars(log)
	if !ok || len(chars) != 2 || chars[0].Name != "NixnyRonin" || chars[0].Level != 92 || chars[1].Level != 31 {
		t.Fatalf("scan %v %v", ok, chars)
	}
	a.charFromLog()
	if c := a.set.LastChar; c == nil || c.Name != "NixnyRonin" || c.Class != "Invoker" || c.Level != 92 {
		t.Fatalf("banner character %+v", c)
	}
}

// The notice of a character found in the game log is closed once and for all: the app keeps the name, the page's
// state carries it, and the same name in other letters is the same character.
func TestCharSeenIsKept(t *testing.T) {
	a := testApp(t)
	call := func(body string) map[string]any {
		t.Helper()
		out, _ := json.Marshal(a.handleCharSeen(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/chars/seen", strings.NewReader(body))))
		var m map[string]any
		json.Unmarshal(out, &m)
		return m
	}
	if r := call(`{"name":"  NixnyRonin "}`); r["ok"] != true {
		t.Fatalf("closing a notice: %v", r)
	}
	call(`{"name":"nixnyronin"}`)
	if r := call(`{"name":""}`); r["error"] != "input.invalid" {
		t.Fatalf("no name: %v", r)
	}
	set, err := core.LoadSettings(a.settingsPath)
	if err != nil || !slices.Equal(set.CharSeen, []string{"nixnyronin"}) {
		t.Fatalf("on disk: %v %v", set.CharSeen, err)
	}
}
