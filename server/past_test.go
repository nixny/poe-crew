package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// line is an event from the game log as the app sends it, with its mark.
func line(kind, char, mark string, at time.Time, more map[string]any) map[string]any {
	e := map[string]any{"kind": kind, "character": char, "line": mark + strings.Repeat("0", 12-len(mark)), "at": at.Unix()}
	for k, v := range more {
		e[k] = v
	}
	return e
}

func (u *user) history(ts *tserver, lines ...map[string]any) string {
	u.t.Helper()
	m := u.must("/api/v2/app/events/history", map[string]any{"now": ts.now.Unix(), "events": lines})
	return fmt.Sprintf("%v deaths %v levels", m["deaths"], m["levels"])
}

func (ts *tserver) char(player, name string) *Character {
	for _, a := range ts.s.st.Accounts {
		if a.Name == player {
			return a.character(name)
		}
	}
	return nil
}

// The log is read again: what was before the app counts once, quietly, as often as it is read; what was counted live is
// in it too and does not count again. Lines of others who played along count for nobody.
func TestLogReadAgain(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "class": "Witch", "level": 90}}})
	old := ts.now.Add(-200 * 24 * time.Hour)
	live := func(seq int, e map[string]any) {
		t.Helper()
		e["seq"] = seq
		anna.must("/api/v2/app/events", map[string]any{"epoch": "a", "now": ts.now.Unix(), "events": []map[string]any{e}})
	}
	ts.now = ts.now.Add(time.Hour)
	died := line("death", "IceAnna", "live1", ts.now, map[string]any{"area": "The Riverbank"})
	live(1, map[string]any{"kind": "area_name", "area": "The Riverbank"})
	live(2, died)
	_, before := ben.get("/api/v2/crew/feed")

	lines := []map[string]any{
		line("level", "IceAnna", "a", old, map[string]any{"level": 2, "class": "Witch"}),
		line("death", "IceAnna", "b", old.Add(time.Minute), map[string]any{"area_id": "G1_2", "area": "Clearfell"}),
		line("death", "IceAnna", "c", old.Add(2*time.Minute), map[string]any{"area_id": "G1_2", "area": "Clearfell"}),
		line("death", "iceanna", "d", old.Add(3*time.Minute), map[string]any{"area_id": "G1_2", "area": "Clearfell"}),
		line("level", "IceAnna", "e", old.Add(time.Hour), map[string]any{"level": 91, "class": "Infernalist"}),
		line("death", "Fremder", "f", old, nil),
		line("level", "Fremder", "g", old, map[string]any{"level": 5}),
		line("level", "IceAnna", "h", old, map[string]any{"level": 101}),
		line("crash", "IceAnna", "i", old, nil),
		died, // read again with everything else
	}
	if got := anna.history(ts, lines...); got != "3 deaths 2 levels" {
		t.Fatal(got)
	}
	if got := anna.history(ts, lines...); got != "0 deaths 0 levels" {
		t.Fatalf("the second time: %s", got)
	}
	ch := ts.char("Anna", "IceAnna")
	if ch.Deaths != 4 || ch.Level != 91 || ch.Class != "Infernalist" || ch.LevelAt[1] != old.Unix() || ch.DeathsBy["a1"] != 3 {
		t.Fatalf("%+v", ch.Char)
	}
	_, after := ben.get("/api/v2/crew/feed")
	if a, b := len(before["feed"].([]any)), len(after["feed"].([]any)); a != b {
		t.Errorf("the crew's feed: %d entries, then %d", a, b)
	}
	if before["rev"] == after["rev"] {
		t.Error("an open page does not learn of the new numbers")
	}
	for _, a := range ts.s.st.Accounts {
		if a.Name == "Anna" && (a.LastArea != "The Riverbank" || a.StreakN != 1 || a.StreakBest != 3 || len(a.Suggested) != 0) {
			t.Errorf("area %q, streak %d, longest %d, suggested %d", a.LastArea, a.StreakN, a.StreakBest, len(a.Suggested))
		}
	}

	// A line the live reading comes across again (the app ended hard) has new numbers there, but counted already.
	live(3, line("death", "IceAnna", "d", old, nil))
	if ch := ts.char("Anna", "IceAnna"); ch.Deaths != 4 {
		t.Errorf("%d deaths, want 4", ch.Deaths)
	}

	// The marks are kept over a restart, and nobody gets to see them.
	b, _ := json.Marshal(ts.s.st)
	var again State
	if err := json.Unmarshal(b, &again); err != nil {
		t.Fatal(err)
	}
	for _, a := range again.Accounts {
		if a.Name == "Anna" && !a.linesOf("IceAnna").has("b00000000000") {
			t.Error("the marks are gone after a restart")
		}
	}
	if _, me := anna.get("/api/v2/me"); me["lines"] != nil {
		t.Error("the marks are in the profile's answer")
	}

	anna.wantErr("/api/v2/app/events/history", map[string]any{"now": 0, "events": lines}, "input.invalid")
	anna.wantErr("/api/v2/app/events/history", map[string]any{"now": 1, "events": make([]map[string]any, maxPast+1)}, "input.invalid")
}

// What the game answered to /deaths has every death until then in it: reading them from the log does not add to it,
// before or after.
func TestLogReadAgainAndTheGamesCount(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna"}}})
	seq := 0
	live := func(e map[string]any) {
		t.Helper()
		seq++
		e["seq"] = seq
		anna.must("/api/v2/app/events", map[string]any{"epoch": "a", "now": ts.now.Unix(), "events": []map[string]any{e}})
	}
	want := func(what string, n, listed int) {
		t.Helper()
		ch := ts.char("Anna", "IceAnna")
		sum := 0
		for _, k := range ch.DeathsBy {
			sum += k
		}
		if ch.Deaths != n || sum != listed {
			t.Fatalf("%s: %d deaths, %d of them with a place; want %d, %d", what, ch.Deaths, sum, n, listed)
		}
	}
	old := ts.now.Add(-100 * 24 * time.Hour)
	ts.now = ts.now.Add(time.Hour)
	live(line("death", "IceAnna", "l1", ts.now, nil))
	live(map[string]any{"kind": "deaths", "value": 5})
	want("the game says five", 5, 1)
	ts.now = ts.now.Add(time.Hour)
	live(line("death", "IceAnna", "l2", ts.now, nil))
	want("one more", 6, 2)
	for i := range 6 { // the log has two more of that name than the game knows
		anna.history(ts, line("death", "IceAnna", fmt.Sprint("p", i), old.Add(time.Duration(i)*time.Hour), nil))
	}
	want("the old ones", 6, 6)
	// Missed by the app after the game's answer: that one was not in its number.
	anna.history(ts, line("death", "IceAnna", "missed", ts.now.Add(-30*time.Minute), nil))
	want("one the app missed", 7, 7)
	live(map[string]any{"kind": "deaths", "value": 7})
	want("the game agrees", 7, 7)
}

// Deaths counted without a mark (an app until test.11, version 1) do not count again; a character that comes into the
// profile later gets its lines with the next reading, and so does one that was taken out and is back.
func TestLogReadAgainKnowsWhatWasCounted(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	chars := func(names ...string) {
		t.Helper()
		rows := []map[string]any{}
		for _, n := range names {
			rows = append(rows, map[string]any{"name": n})
		}
		anna.must("/api/v2/me/characters", map[string]any{"characters": rows})
	}
	chars("IceAnna")
	start := ts.now
	at := func(h int) time.Time { return start.Add(time.Duration(h) * time.Hour) }
	seq := 0
	live := func(e map[string]any) {
		t.Helper()
		seq++
		e["seq"] = seq
		anna.must("/api/v2/app/events", map[string]any{"epoch": "a", "now": ts.now.Unix(), "events": []map[string]any{e}})
	}
	for _, h := range []int{10, 12} { // the old app: no marks
		ts.now = at(h).Add(5 * time.Second)
		live(map[string]any{"kind": "death", "character": "IceAnna", "at": at(h).Unix()})
	}
	ts.now = at(20)
	live(line("level", "NeueAnna", "n0", at(20), map[string]any{"level": 3, "class": "Monk"})) // suggested
	live(line("death", "NeueAnna", "n1", at(20), nil))
	log := []map[string]any{
		line("death", "IceAnna", "i1", at(-50), nil),
		line("death", "IceAnna", "i2", at(10), nil), line("death", "IceAnna", "i3", at(12), nil),
		line("death", "IceAnna", "i4", at(15), nil), // the app was closed
		line("level", "NeueAnna", "n9", at(19), map[string]any{"level": 2, "class": "Monk"}),
		line("level", "NeueAnna", "n0", at(20), map[string]any{"level": 3, "class": "Monk"}), line("death", "NeueAnna", "n1", at(20), nil),
	}
	if got := anna.history(ts, log...); got != "2 deaths 0 levels" {
		t.Fatal(got)
	}
	if n := ts.char("Anna", "IceAnna").Deaths; n != 4 {
		t.Fatalf("%d deaths, want 4", n)
	}
	chars("IceAnna", "NeueAnna")
	if got := anna.history(ts, log...); got != "0 deaths 1 levels" {
		t.Fatalf("a character that came later: %s", got)
	}
	if ch := ts.char("Anna", "NeueAnna"); ch.Deaths != 1 || ch.Level != 3 {
		t.Fatalf("%+v", ch.Char)
	}
	listed := func() (n int) {
		for _, cr := range ts.s.st.Crews {
			n = len(cr.History.Deaths)
		}
		return n
	}
	before := listed()
	anna.must("/api/v2/me/characters/remove", map[string]any{"name": "IceAnna"})
	chars("NeueAnna", "IceAnna")
	if got := anna.history(ts, log...); got != "4 deaths 0 levels" {
		t.Fatalf("a character that is back: %s", got)
	}
	if n := listed(); n != before {
		t.Errorf("the crew's list of deaths: %d, before %d", n, before)
	}

	// Another name for it (by its id) changes nothing about what was counted.
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{
		{"id": ts.char("Anna", "NeueAnna").ID, "name": "NeueAnna"}, {"id": ts.char("Anna", "IceAnna").ID, "name": "FireAnna"}}})
	if got := anna.history(ts, line("death", "FireAnna", "i1", at(-50), nil), line("death", "FireAnna", "i5", at(-51), nil)); got != "1 deaths 0 levels" {
		t.Errorf("under another name: %s", got)
	}
	chars("NeueAnna", "IceAnna")
	anna.history(ts, log...)

	// The same for an account from before 28.12., and for one from version 1.
	for _, a := range ts.s.st.Accounts {
		a.Lines = nil
		a.settleLines(ts.now.Unix())
		if got := anna.history(ts, line("death", "IceAnna", "x1", at(16), nil), line("death", "IceAnna", "x2", start.Add(-time.Hour), nil)); got != "1 deaths 0 levels" {
			t.Errorf("an old account: %s", got)
		}
		a.Lines, a.V1 = nil, &V1Claim{}
		a.settleLines(ts.now.Unix())
	}
	if got := anna.history(ts, line("death", "IceAnna", "x3", start.Add(-2*time.Hour), nil)); got != "0 deaths 0 levels" {
		t.Errorf("a player from version 1: %s", got)
	}
}

// Alone the log is read again too, and a long one is not slowed down: that server runs on the player's own computer.
func TestLogReadAgainAlone(t *testing.T) {
	ts := newTestServer(t)
	ts.s.cfg.Solo, ts.s.cfg.Addr = true, "127.0.0.1:9999"
	if err := ts.s.soloSetup(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(ts.s.cfg.DataDir, "solo.key"))
	anon := &user{t: t, ts: ts, c: &http.Client{}}
	_, m := anon.post("/auth/solo", map[string]any{"key": strings.TrimSpace(string(b)), "for": "app", "name": "Anna"})
	bearer := map[string]string{"Authorization": "Bearer " + m["token"].(string), "Content-Type": "application/json"}
	send := func(path string, in any) map[string]any {
		t.Helper()
		body, _ := json.Marshal(in)
		st, r := anon.do("POST", path, bytes.NewReader(body), bearer)
		if st != 200 {
			t.Fatalf("%s: %d %v", path, st, r)
		}
		return r
	}
	send("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "SoloHero"}}})
	n := 0
	for i := range 320 { // more parts than a crew's server takes in five minutes
		r := send("/api/v2/app/events/history", map[string]any{"now": ts.now.Unix(), "events": []map[string]any{
			line("death", "SoloHero", fmt.Sprintf("s%03d", i%300), ts.now.Add(time.Duration(i%300-1000)*time.Hour), nil)}})
		n += int(r["deaths"].(float64))
	}
	if n != 300 || ts.char("Anna", "SoloHero").Deaths != 300 {
		t.Errorf("%d deaths counted, %d in the profile, want 300", n, ts.char("Anna", "SoloHero").Deaths)
	}
}
