package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// The characters are looked for in the whole log, not only at its end: one of long ago is found behind many megabytes
// of other lines. Of more than twenty the player's own stay, the ones the log names level after level, and whoever
// levelled last; the next question reads only what the game wrote since.
func TestLogCharsFromTheWholeLog(t *testing.T) {
	line := func(n int, text string) string {
		return fmt.Sprintf("2026/11/%02d %02d:%02d:%02d %d abc [INFO Client 4242] %s\r\n", 1+n/86400%28, n/3600%24, n/60%60, n%60, n, text)
	}
	var b strings.Builder
	n := 0
	add := func(text string) { n++; b.WriteString(line(n, text)) }
	for lv := 2; lv <= 95; lv++ { // a character of long ago
		add(fmt.Sprintf(": AlterHeld (Titan) is now level %d", lv))
	}
	for b.Len() < 9<<20 { // more than the 8 MB that were read before
		add("[SHADER] something the game says all the time, with the words is now level nowhere near a name")
	}
	for i := range 40 { // people who stood nearby, each seen once
		add(fmt.Sprintf(": Fremder%02d (Witch) is now level %d", i, 20+i))
	}
	for lv := 2; lv <= 30; lv++ {
		add(fmt.Sprintf(": NeuerHeld (Ranger) is now level %d", lv))
	}
	add(": Fremder99 (Monk) is now level 3")
	path := filepath.Join(t.TempDir(), "Client.txt")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	chars, ok := scanLogChars(path)
	if took := time.Since(start); took > 20*time.Second { // usually well under a second
		t.Errorf("reading 9 MB took %v", took)
	}
	if !ok || len(chars) != 20 {
		t.Fatalf("%v, %d characters", ok, len(chars))
	}
	has := func(name string, level int) bool {
		return slices.ContainsFunc(chars, func(c logChar) bool { return c.Name == name && c.Level == level })
	}
	if !has("AlterHeld", 95) || !has("NeuerHeld", 30) {
		t.Errorf("the player's own are missing: %v", chars)
	}
	if chars[0].Name != "Fremder99" || chars[1].Name != "NeuerHeld" || chars[len(chars)-1].Name != "AlterHeld" {
		t.Errorf("order: %v", chars)
	}
	// Written since: only that is read, and an unfinished last line waits.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(line(n+1, ": AlterHeld (Titan) is now level 96") + strings.TrimRight(line(n+2, ": NeuerHeld (Ranger) is now level 31"), "\r\n"))
	f.Close()
	was := logChars.off
	if chars, _ = scanLogChars(path); chars[0].Name != "AlterHeld" || chars[0].Level != 96 || !has("NeuerHeld", 30) || logChars.off <= was {
		t.Errorf("after more lines: %v", chars[:3])
	}
	// Who the log saw joining the area is somebody else: left out of the list, and not the banner's character.
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("\r\n" + line(n+3, ": Fremder99 has joined the area."))
	f.Close()
	if chars, _ = scanLogChars(path); has("Fremder99", 3) || !has("AlterHeld", 96) || !isFellow("fremder99") || isFellow("AlterHeld") {
		t.Errorf("a fellow player is offered: %v", chars[:3])
	}
	a := testApp(t)
	parser, _ := core.NewLogParser(core.EnglishLogPatterns)
	a.readLine(parser, strings.TrimSpace(line(n+4, ": Mitläufer has joined the area.")))
	if !isFellow("Mitläufer") {
		t.Error("joined while the game runs, and not known as a fellow")
	}
	me := &core.Me{Suggested: []core.Found{{Name: "Mitläufer"}, {Name: "AlterHeld"}}}
	if got := withoutFellows(me); len(got.Suggested) != 1 || got.Suggested[0].Name != "AlterHeld" || len(me.Suggested) != 2 {
		t.Errorf("the profile for the page: %+v", got.Suggested)
	}
	os.WriteFile(path, []byte(line(1, ": Ganzneu (Monk) is now level 2")), 0o600) // the game began a new file
	if chars, _ = scanLogChars(path); len(chars) != 1 || chars[0].Name != "Ganzneu" {
		t.Errorf("a new, shorter file: %v", chars)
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
