package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/crewstate"
)

// The game's answer to /deaths goes to the crew with its number, and the game reaching its login server is told once
// until a line names a character again (the game connects many times in a row).
func TestGameDeathsAndLoginAreSent(t *testing.T) {
	e := newEventServer(t)
	e.set(func() { e.down = true }) // what is read stays in the queue, where the test sees it
	a := queueApp(t, e)
	a.me = &core.Me{ID: "acc-1"} // whose queue it is: known, as after the first contact
	gameLog := filepath.Join(filepath.Dir(a.settingsPath), "Client.txt")
	if err := os.WriteFile(gameLog, []byte("2026/12/26 10:00:00 1000 abc [INFO Client 1] : hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(gameLog)
	a.set.LogPath, a.set.LogFile, a.set.LogOffset = gameLog, gameLog, st.Size()
	a.save()
	go a.eventLoop()
	n := 0
	line := func(text string) {
		n++
		addTo(t, gameLog, fmt.Sprintf("2026/12/26 10:00:%02d %d abc [INFO Client 1] %s\n", n, 2000+n, text))
	}
	login := "Connected to fra.login.pathofexile2.com in 16ms."
	for _, l := range []string{login, login, login, ": You have died 37 times.", ": Hero has been slain.", login, login,
		"#Troll: You have died 9999 times.", ": Hero (Titan) is now level 12", ": You have died 38 times.", login} {
		line(l)
	}
	want := []string{"login", "deaths:37", "death", "login", "level", "deaths:38", "login"}
	var got []string
	for i := 0; i < 80 && len(got) < len(want); i++ {
		time.Sleep(100 * time.Millisecond)
		got = got[:0]
		a.mu.Lock()
		for _, q := range a.set.EventQueue {
			switch q.Kind {
			case "deaths":
				got = append(got, fmt.Sprintf("deaths:%d", q.Value))
			case "login", "death", "level":
				got = append(got, q.Kind)
			}
		}
		a.mu.Unlock()
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

// Whose number the game's answer to /deaths is, the crew decides by the last line that named a character, and a "login"
// makes it wait for the next one. The app says "login" by itself wherever the crew may not have heard everything since
// then: a wrong character could not be given its deaths back (both gaps found by the infrastructure session, 26.12.).
func TestLoginBeforeTheGamesDeaths(t *testing.T) {
	ev := func(kinds ...string) (out []*core.LogEvent) {
		for _, k := range kinds {
			e := &core.LogEvent{Kind: k, Line: "mark"}
			if k == "deaths" || k == "played" {
				e.Value = 37
			} else if k == "deaths0" {
				e.Kind = "deaths"
			}
			out = append(out, e)
		}
		return out
	}
	kinds := func(es []*core.LogEvent) (out []string) {
		for _, e := range es {
			out = append(out, e.Kind)
		}
		return out
	}
	cases := []struct {
		name   string
		before func(a *app) // after "level" was told
		in     []string
		want   []string
	}{
		{"a character was named", nil, []string{"deaths"}, []string{"deaths"}},
		{"the game knocks many times", nil, []string{"login", "login", "login", "area_name", "login"}, []string{"login", "area_name"}},
		// The first gap: the number waits, the player goes back and takes another character. Without the second
		// "login" the crew would give the number to that one.
		{"back to the choice after a number", nil, []string{"login", "deaths", "login", "level"}, []string{"login", "deaths", "login", "level"}},
		{"a number that lifts nothing", nil, []string{"login", "deaths0", "login"}, []string{"login"}},
		// The second gap: the crew did not hear everything since the character was named.
		{"the app was started", func(a *app) { a.heardAll, a.loginTold = false, false }, []string{"deaths"}, []string{"login", "deaths"}},
		// The third gap: a line names somebody who plays along. The crew stays with the character it had, so that
		// line must not count as "the crew knows who plays".
		{"somebody else is named after the start", func(a *app) { a.heardAll, a.loginTold = false, false }, []string{"level", "deaths", "level"}, []string{"login", "level", "deaths", "level"}},
		// The game's play time (/played) names no character either and goes the same way.
		{"play time after the start", func(a *app) { a.heardAll, a.loginTold = false, false }, []string{"played", "level"}, []string{"login", "played", "level"}},
		{"back to the choice after the play time", nil, []string{"login", "played", "login", "level"}, []string{"login", "played", "login", "level"}},
		{"waiting events were dropped", func(a *app) {
			a.set.EventQueue, a.set.EventQueueFor = []core.SeqEvent{{Seq: 1}}, "somebody else"
			a.queueAdd(core.SeqEvent{Seq: 2})
		}, []string{"deaths"}, []string{"login", "deaths"}},
		{"another account", func(a *app) { a.me = &core.Me{ID: "acc-2"} }, []string{"deaths"}, []string{"login", "deaths"}},
		{"the profile is not known", func(a *app) { a.me = nil }, []string{"deaths"}, []string{"login", "deaths"}},
		{"another crew without a server", func(a *app) { a.p2p = &p2pRun{} }, []string{"deaths", "level", "deaths"}, []string{"login", "deaths", "level", "deaths"}},
	}
	for _, c := range cases {
		a := testApp(t)
		a.me = &core.Me{ID: "acc-1"}
		a.mu.Lock()
		a.withLogins(ev("level"))
		if c.before != nil {
			c.before(a)
		}
		got := a.withLogins(ev(c.in...))
		a.mu.Unlock()
		if !slices.Equal(kinds(got), c.want) {
			t.Errorf("%s: told %v, want %v", c.name, kinds(got), c.want)
		}
		// The app's own "login" has a mark of its own: a crew without a server takes one event of a kind per line.
		if len(got) > len(c.in) && !slices.ContainsFunc(got, func(e *core.LogEvent) bool { return e.Kind == "login" && e.Line == "mark+" }) {
			t.Errorf("%s: the app's own login has no mark of its own", c.name)
		}
	}
}

// From the lines of the game log to the number on the pages, in a crew without a server: the game's answer lifts the
// character's deaths, waits after a "login" for the line that names the character, and is forgotten when the player
// goes back to the choice of characters before that.
func TestGameDeathsLiftTheCharacter(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Ohne Server", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	a.plays("Hero", "Twink")
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	deaths := func() map[string]int {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v2/crew/stats", nil)
		r.Header.Set("X-PoeCrew", "1")
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var stats crewstate.Stats
		if err := json.Unmarshal(w.Body.Bytes(), &stats); w.Code != 200 || err != nil {
			t.Fatalf("stats: %d %v %s", w.Code, err, w.Body)
		}
		out := map[string]int{}
		for _, c := range stats.Characters {
			out[c.Name] = c.Deaths
		}
		return out
	}
	n := 0
	read := func(es ...*core.LogEvent) { // as the log loop does it
		for _, e := range es {
			n++
			e.Line = fmt.Sprint("line", n)
		}
		a.mu.Lock()
		es = a.withLogins(es)
		a.mu.Unlock()
		for _, e := range es {
			a.p2pEvent(e)
		}
	}
	is := func(what string, hero, twink int) {
		t.Helper()
		if d := deaths(); d["Hero"] != hero || d["Twink"] != twink {
			t.Fatalf("%s: Hero %d, Twink %d; want %d and %d", what, d["Hero"], d["Twink"], hero, twink)
		}
	}
	level := func(name string, l int) *core.LogEvent {
		return &core.LogEvent{Kind: "level", Character: name, Class: "Monk", Level: l}
	}
	told := func(v int64) *core.LogEvent { return &core.LogEvent{Kind: "deaths", Value: v} }
	login := func() *core.LogEvent { return &core.LogEvent{Kind: "login"} }

	read(level("Hero", 5), &core.LogEvent{Kind: "death", Character: "Hero"})
	is("one death", 1, 0)
	read(told(37))
	is("the game knows more", 37, 0)
	read(told(12))
	is("never down", 37, 0)
	read(login(), login(), told(4))
	is("after the login it waits", 37, 0)
	read(level("Twink", 2))
	is("the line names the other character", 37, 4)
	read(login(), told(90), login(), level("Hero", 6))
	is("back at the choice before a line named anybody: forgotten", 37, 4)
	read(told(40), &core.LogEvent{Kind: "death", Character: "Hero"})
	is("lifted, then the death", 41, 4)

	// The app is started again while the player has changed to the other character, and the first line it reads names
	// somebody who plays along: the crew was still sure of Hero, and the number must not go there.
	a.mu.Lock()
	a.heardAll, a.loginTold = false, false
	a.mu.Unlock()
	read(level("Buddy", 3), told(300), level("Twink", 5))
	is("after a start, with somebody else named first", 41, 300)
}
