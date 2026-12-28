package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"poecrew/app/core"
)

// historyServer stands in for a crew's server: it has the player's profile and counts every line of the past once.
type historyServer struct {
	mu      sync.Mutex
	chars   []string
	seen    map[string]bool
	batches [][]core.LogEvent
	status  int // if set, the way for the past answers with it (an older server)
}

func (h *historyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/api/v2/me":
		list := []map[string]any{}
		for _, c := range h.chars {
			list = append(list, map[string]any{"name": c})
		}
		json.NewEncoder(w).Encode(map[string]any{"id": "u1", "name": "Lena", "crew": map[string]any{"id": "c1", "role": "member"}, "characters": list})
	case "/api/v2/app/events/history":
		if h.status != 0 {
			w.WriteHeader(h.status)
			w.Write([]byte(`{"error":"not_found"}`))
			return
		}
		var in struct {
			Now    int64           `json:"now"`
			Events []core.LogEvent `json:"events"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Now == 0 || len(in.Events) > historyMax {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"input.invalid"}`))
			return
		}
		h.batches = append(h.batches, in.Events)
		deaths, levels := 0, 0
		for _, e := range in.Events {
			if key := e.Kind + "|" + e.Line; !h.seen[key] {
				if h.seen[key] = true; e.Kind == "death" {
					deaths++
				} else {
					levels++
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "deaths": deaths, "levels": levels})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// historyApp is an app that is set up, in a crew on srv, with a game log of the given lines.
func historyApp(t *testing.T, srv *httptest.Server, lines []string) *app {
	t.Helper()
	a := testApp(t)
	logPath := filepath.Join(t.TempDir(), "Client.txt")
	if err := os.WriteFile(logPath, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.set.Server, a.set.Token, a.set.Onboarded = srv.URL, "token", true
	logReadLead = 0 // no game writes into this log
	t.Cleanup(func() { logReadLead = 1500 * time.Millisecond })
	a.logFile = logPath
	return a
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func logLine(n int, text string) string {
	return fmt.Sprintf("2026/12/%02d %02d:%02d:%02d %d a1b2c3 [INFO Client 4242] %s", 1+n/86400%28, n/3600%24, n/60%60, n%60, 1000000+n, text)
}

// awaitRead waits for a reading to end and returns what the page is told of it.
func awaitRead(t *testing.T, a *app) logReadState {
	t.Helper()
	for range 600 { // generous: other tests run beside this one (nixny, 27.12.)
		a.mu.Lock()
		st := a.logAgain
		a.mu.Unlock()
		if st != nil && !st.Busy {
			return *st
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the reading did not end")
	return logReadState{}
}

// The log read again brings the deaths and level-ups of the player's own characters, a death with the area it
// happened in, and nothing else: no line of somebody else's, no area by itself, no answer of the game. A second
// reading adds nothing, and by itself the log is read once for a file, a crew and its characters.
func TestLogReadAgain(t *testing.T) {
	h := &historyServer{chars: []string{"Kaikai", "Zweitchar"}, seen: map[string]bool{}}
	srv := httptest.NewServer(h)
	defer srv.Close()
	lines := []string{
		logLine(1, `Generating level 12 area "G1_4" with seed 99`),
		logLine(2, "[SCENE] Set Source [Clearfell]"),
		logLine(2, "[SCENE] Set Source [(null)]"), // the game writes this often: no place, the name before stays
		logLine(2, "[SCENE] Set Source [Act 1]"),  // the world map was opened: no place either
		logLine(3, ": Kaikai (Warrior) is now level 12"),
		logLine(4, ": Fremder (Witch) is now level 40"), // somebody in the same area
		logLine(5, ": Kaikai has been slain."),
		logLine(6, ": Fremder has been slain."),
		logLine(7, ": You have died 37 times."), // the game's answer to /deaths: not from the past
		logLine(8, `Generating level 14 area "G1_5" with seed 7`),
		logLine(9, ": Kaikai has been slain."), // the new area has no name yet
		logLine(10, ": Zweitchar (Ranger) is now level 2"),
		"a line without a time: Kaikai has been slain.",
	}
	a := historyApp(t, srv, lines)
	n0 := a.changes.Load()
	if code := a.startLogRead(true); code != "" {
		t.Fatal(code)
	}
	if code := a.startLogRead(true); code != "" { // asked again while it runs: nothing happens
		t.Fatal(code)
	}
	st := awaitRead(t, a)
	if st.Error != "" || st.Deaths != 2 || st.Levels != 2 || st.At == 0 {
		t.Fatalf("the first reading: %+v", st)
	}
	if n := a.changes.Load() - n0; n != 2 { // the page is told the start and the end, not every step (design 156)
		t.Errorf("%d changes told, want 2", n)
	}
	h.mu.Lock()
	if len(h.batches) != 1 || len(h.batches[0]) != 4 {
		t.Fatalf("sent: %+v", h.batches)
	}
	got := h.batches[0]
	h.mu.Unlock()
	want := []core.LogEvent{
		{Kind: "level", Character: "Kaikai", Class: "Warrior", Level: 12},
		{Kind: "death", Character: "Kaikai", Area: "Clearfell", AreaID: "G1_4"},
		{Kind: "death", Character: "Kaikai", AreaID: "G1_5"},
		{Kind: "level", Character: "Zweitchar", Class: "Ranger", Level: 2},
	}
	for i, w := range want {
		g := got[i]
		if g.Line == "" || g.At == 0 || g.At > time.Now().Unix() {
			t.Errorf("event %d without its line's mark or time: %+v", i, g)
		}
		g.Line, g.At = "", 0
		if gb, _ := json.Marshal(g); string(gb) != string(must(json.Marshal(w))) {
			t.Errorf("event %d: %+v, want %+v", i, g, w)
		}
	}
	if got[1].Line == got[2].Line {
		t.Error("two deaths with the same mark")
	}

	// Again: every line is known, nothing is added.
	a.startLogRead(true)
	if st := awaitRead(t, a); st.Error != "" || st.Deaths != 0 || st.Levels != 0 || st.At == 0 {
		t.Errorf("the second reading: %+v", st)
	}

	// By itself: read for this file, crew and characters already, so nothing is sent. A character more in the profile
	// and it is read once more; after that again not.
	sent := func() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.batches) }
	a.logAgainTried = time.Time{}
	a.logReadAuto(true)
	if awaitRead(t, a); sent() != 2 {
		t.Errorf("read by itself though nothing changed: %d batches", sent())
	}
	h.mu.Lock()
	h.chars = append(h.chars, "Fremder") // taken into the profile later
	h.mu.Unlock()
	a.logReadAuto(true)
	time.Sleep(50 * time.Millisecond)
	if st := awaitRead(t, a); sent() != 3 || st.Deaths != 1 || st.Levels != 1 {
		t.Errorf("a new character: %d batches, %+v", sent(), st)
	}
	a.logReadAuto(true)
	if awaitRead(t, a); sent() != 3 {
		t.Errorf("read again by itself: %d batches", sent())
	}

	// Characters taken into the profile one after another: the app reads a moment later, once for all of them.
	logReadSoonWait = 150 * time.Millisecond
	t.Cleanup(func() { logReadSoonWait = 4 * time.Second })
	h.mu.Lock()
	h.chars = append(h.chars, "Nochwer", "Undnocheiner")
	h.mu.Unlock()
	a.logReadSoon()
	time.Sleep(50 * time.Millisecond)
	a.logReadSoon()
	if sent() != 3 {
		t.Errorf("read before the moment was over: %d batches", sent())
	}
	for range 100 {
		if sent() == 4 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	awaitRead(t, a)
	time.Sleep(400 * time.Millisecond)
	if sent() != 4 {
		t.Errorf("characters added in a row: %d batches, want 4", sent())
	}
}

// A long log goes in batches of at most 500, and the page can follow how far the reading is.
func TestLogReadInBatches(t *testing.T) {
	h := &historyServer{chars: []string{"Kaikai"}, seen: map[string]bool{}}
	srv := httptest.NewServer(h)
	defer srv.Close()
	var lines []string
	for i := range 1203 {
		lines = append(lines, logLine(i*2, ": Kaikai has been slain."), logLine(i*2+1, "[SHADER] something the game says all the time"))
	}
	a := historyApp(t, srv, lines)
	a.startLogRead(true)
	st := awaitRead(t, a)
	if st.Error != "" || st.Deaths != 1203 || st.Levels != 0 {
		t.Fatalf("%+v", st)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.batches) != 3 || len(h.batches[0]) != 500 || len(h.batches[2]) != 203 {
		t.Errorf("%d batches", len(h.batches))
	}
}

// What stands in the way is said, and a reading that failed is not taken for done.
func TestLogReadFails(t *testing.T) {
	h := &historyServer{chars: []string{"Kaikai"}, seen: map[string]bool{}, status: http.StatusNotFound}
	srv := httptest.NewServer(h)
	defer srv.Close()
	a := historyApp(t, srv, []string{logLine(1, ": Kaikai has been slain.")})
	a.startLogRead(true)
	if st := awaitRead(t, a); st.Error != "log.server_old" || st.At != 0 {
		t.Errorf("an older server: %+v", st)
	}
	if a.set.LogReadFor != "" {
		t.Error("a failed reading counts as read")
	}
	h.mu.Lock()
	h.status, h.chars = 0, nil
	h.mu.Unlock()
	a.startLogRead(true)
	if st := awaitRead(t, a); st.Error != "log.no_chars" {
		t.Errorf("no character in the profile: %+v", st)
	}
	a.set.Watcher = true
	if code := a.startLogRead(true); code != "log.none" {
		t.Errorf("a viewer: %q", code)
	}
	a.set.Watcher, a.logFile = false, ""
	if code := a.startLogRead(true); code != "log.none" {
		t.Errorf("no log: %q", code)
	}
	// The state the page gets.
	b, _ := json.Marshal(logReadState{Busy: true, Done: 5, Total: 10})
	if string(b) != `{"busy":true,"done":5,"total":10}` || !strings.Contains(string(must(json.Marshal(logReadState{Busy: true, Total: 9}))), `"done":0`) {
		t.Errorf("%s", b)
	}
}

// The quick look at a line lets through everything the patterns of the kinds read could match: a pattern that got
// other words would otherwise be skipped without a sound.
func TestHistoryWordsCoverThePatterns(t *testing.T) {
	for _, kind := range []string{"death", "level", "area_gen", "area_name"} {
		pats := core.EnglishLogPatterns[kind]
		if len(pats) == 0 {
			t.Fatalf("no pattern for %s", kind)
		}
		for _, p := range pats {
			if !slices.ContainsFunc(historyWords, func(w string) bool { return strings.Contains(strings.ReplaceAll(p, `\[`, "["), w) }) {
				t.Errorf("no word for the pattern %q of %s", p, kind)
			}
		}
	}
	for _, l := range []string{logLine(1, ": Kaikai has been slain."), logLine(2, ": Kaikai has committed suicide."), logLine(3, ": Kaikai (Warrior) is now level 3"),
		logLine(4, `Generating level 3 area "G1_2" with seed 1`), logLine(5, "[SCENE] Set Source [Clearfell]"), logLine(6, ": You have entered Clearfell.")} {
		if !historyLine(l) {
			t.Errorf("skipped: %s", l)
		}
	}
	if historyLine(logLine(7, "[SHADER] Delay: OFF")) {
		t.Error("a line of no interest is parsed")
	}
}

// A file chosen a moment ago is the one that is read, also before the reader that follows the game has taken it up.
func TestLogReadTakesTheChosenFile(t *testing.T) {
	h := &historyServer{chars: []string{"Kaikai"}, seen: map[string]bool{}}
	srv := httptest.NewServer(h)
	defer srv.Close()
	a := historyApp(t, srv, []string{logLine(1, "[SHADER] the old file has nothing")})
	chosen := filepath.Join(t.TempDir(), "Client.txt")
	if err := os.WriteFile(chosen, []byte(logLine(2, ": Kaikai has been slain.")+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.set.LogPath = chosen
	a.startLogRead(true)
	if st := awaitRead(t, a); st.Error != "" || st.Deaths != 1 {
		t.Errorf("%+v", st)
	}
}
