package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poecrew/app/core"
)

// TestAppReadsFakeLog: every line the test game writes is one the app recognises, as the right kind.
func TestAppReadsFakeLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Client.txt")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	g := &game{f: f, name: "TestHeld", class: "Mercenary", level: 1, others: []string{"Ben"}}
	g.enter(6) // MapCrypt
	for _, k := range []string{"1", "2", "4", "5", "6"} {
		g.do(k)
	}
	f.Close()
	parser, err := core.NewLogParser(core.EnglishLogPatterns)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	var kinds []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\r\n") {
		e := parser.Parse(l)
		if e == nil {
			t.Fatalf("app does not recognise %q", l)
		}
		kinds = append(kinds, e.Kind)
		if e.Kind == "played" && e.Value <= 0 {
			t.Fatalf("played without seconds: %q", l)
		}
	}
	want := "area_gen area_name death level played joined session_end"
	if got := strings.Join(kinds, " "); got != want {
		t.Fatalf("kinds %q, want %q", got, want)
	}
}
