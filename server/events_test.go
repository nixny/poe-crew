package server

import (
	"slices"
	"testing"
)

func TestGameEvents(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna"}}})
	batch := map[string]any{"epoch": "inst1", "events": []map[string]any{
		{"seq": 1, "kind": "area_name", "area": "Canal Hideout"},
		{"seq": 2, "kind": "level", "character": "iceanna", "class": "Deadeye", "level": 82},
		{"seq": 3, "kind": "death", "character": "IceAnna"},
		{"seq": 4, "kind": "level", "character": "AltAnna", "class": "Monk", "level": 12},
		{"seq": 5, "kind": "death", "character": "SomeoneElse"},
	}}
	if m := anna.must("/api/v2/app/events", batch); m["accepted"].(float64) != 5 {
		t.Fatalf("accepted: %v", m)
	}
	// Sending the same batch again (network retry) changes nothing.
	if m := anna.must("/api/v2/app/events", batch); m["accepted"].(float64) != 0 {
		t.Fatalf("duplicates accepted: %v", m)
	}
	_, me := anna.get("/api/v2/me")
	ch := me["characters"].([]any)[0].(map[string]any)
	if ch["level"].(float64) != 82 || ch["class"] != "Deadeye" || ch["deaths"].(float64) != 1 {
		t.Fatalf("character: %v", ch)
	}
	sg := me["suggested"].([]any)
	if len(sg) != 1 || sg[0].(map[string]any)["name"] != "AltAnna" {
		t.Fatalf("suggestions: %v", sg)
	}
	// Adding the suggestion clears it; level and deaths survive editing the list.
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"id": ch["id"], "name": "IceAnna", "build_url": "https://x.y/z"}, {"name": "AltAnna"}}})
	_, me = anna.get("/api/v2/me")
	if len(me["suggested"].([]any)) != 0 || me["characters"].([]any)[0].(map[string]any)["level"].(float64) != 82 {
		t.Fatalf("after adding: %v", me)
	}
	// The crew sees the feed (level and death of IceAnna, nothing for unknown characters).
	_, feed := ben.get("/api/v2/crew/feed")
	if f := feed["feed"].([]any); len(f) != 2 || f[1].(map[string]any)["kind"] != "death" || f[1].(map[string]any)["area"] != "Canal Hideout" {
		t.Fatalf("feed: %v", feed)
	}
	// A new installation (other epoch) starts counting again.
	if m := anna.must("/api/v2/app/events", map[string]any{"epoch": "inst2", "events": []map[string]any{{"seq": 1, "kind": "death", "character": "IceAnna"}}}); m["accepted"].(float64) != 1 {
		t.Fatalf("new epoch: %v", m)
	}
	// Playing keeps the crew alive.
	for _, c := range ts.s.st.Crews {
		if c.LastPlayed == 0 {
			t.Fatal("LastPlayed not set by events")
		}
	}
}

// The crew feed carries the decided cards: a streak for deaths close together, the 35th death's milestone with a line
// in turn, the crew card at 250, and no card for a level-up between the 5s.
func TestFeedCards(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna"}}})
	send := func(seq int, kind string, level int) {
		anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": seq, "kind": kind, "character": "IceAnna", "level": level}}})
	}
	last := func() map[string]any {
		_, feed := ben.get("/api/v2/crew/feed")
		f := feed["feed"].([]any)
		return f[len(f)-1].(map[string]any)
	}
	card := func(it map[string]any, i int) map[string]any {
		cs, _ := it["cards"].([]any)
		if len(cs) <= i {
			return nil
		}
		return cs[i].(map[string]any)
	}
	send(1, "death", 0)
	if c := card(last(), 0); c["kind"] != "death" || c["count"] != nil {
		t.Fatalf("first death: %v", c)
	}
	send(2, "death", 0) // same clock: within the streak window
	if c := card(last(), 0); c["kind"] != "streak" || c["count"].(float64) != 2 || c["line"].(map[string]any)["pot"] != "streak" {
		t.Fatalf("streak: %v", c)
	}
	ts.now = ts.now.Add(10 * 60e9) // ten minutes later the streak is over
	for i := 3; i <= 35; i++ {
		send(i, "death", 0)
		ts.now = ts.now.Add(5 * 60e9)
	}
	c := card(last(), 0)
	if c["milestone"].(float64) != 35 || c["line"].(map[string]any)["pot"] != "roast" || c["line"].(map[string]any)["name"] != "Anna" {
		t.Fatalf("35th: %v", c)
	}
	send(36, "level", 23)
	if cs := last()["cards"]; cs != nil {
		t.Fatalf("level 23 got a card: %v", cs)
	}
	send(37, "level", 60)
	if c := card(last(), 0); c["song"] != "level" || c["line"].(map[string]any)["key"] != "60" {
		t.Fatalf("level 60: %v", c)
	}
	// The crew's 250th death: the second card.
	ts.s.mu.Lock()
	for _, a := range ts.s.st.Accounts {
		if a.Name == "Ben" {
			a.Characters = []*Character{{ID: "x", Name: "BenChar", Deaths: 249 - 35}}
		}
	}
	ts.s.mu.Unlock()
	ts.now = ts.now.Add(10 * 60e9)
	send(38, "death", 0)
	if c := card(last(), 1); c == nil || c["kind"] != "crew" || c["count"].(float64) != 250 {
		t.Fatalf("crew 250: %v", last())
	}
}

// Acts, map runs and crashes the app found get their cards: first in an act, the clean streak, a crew best time
// (only from 60 s), a continued run counts once, and a crash streak.
func TestFoundCards(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	seq := 0
	send := func(u *user, ev map[string]any) map[string]any {
		seq++
		ev["seq"] = seq
		u.must("/api/v2/app/events", map[string]any{"epoch": u.name, "events": []map[string]any{ev}})
		_, feed := ben.get("/api/v2/crew/feed")
		f := feed["feed"].([]any)
		it := f[len(f)-1].(map[string]any)
		cs, _ := it["cards"].([]any)
		var keep []any // title cards are checked in TestTitlesSecret
		for _, c := range cs {
			if c.(map[string]any)["kind"] != "title" {
				keep = append(keep, c)
			}
		}
		it["cards"] = keep
		return it
	}
	card := func(it map[string]any) map[string]any {
		cs, _ := it["cards"].([]any)
		if len(cs) == 0 {
			return nil
		}
		return cs[0].(map[string]any)
	}
	if c := card(send(anna, map[string]any{"kind": "act", "area_id": "G2_1", "part": "act", "n": 2})); c["first"] != true || c["song"] != "act" {
		t.Fatalf("first in act 2: %v", c)
	}
	if c := card(send(ben, map[string]any{"kind": "act", "area_id": "G2_3", "part": "act", "n": 2})); c["first"] != nil {
		t.Fatalf("second in act 2: %v", c)
	}
	run := func(u *user, area string, secs, deaths int, cont bool) map[string]any {
		return send(u, map[string]any{"kind": "map", "area_id": "Map" + area, "area": area, "area_level": 70, "value": secs, "deaths": deaths, "continued": cont})
	}
	if c := card(run(anna, "Crypt", 120, 0, false)); c["count"].(float64) != 1 || c["own"] != true {
		t.Fatalf("first clean run: %v", c)
	}
	run(anna, "Crypt", 30, 0, true) // back into the same map: the same run, now of 150 s
	for i := 0; i < 3; i++ {
		run(anna, "Bog", 200, 0, false)
	}
	it := run(ben, "Crypt", 90, 0, false)
	cs := it["cards"].([]any)
	if last := cs[len(cs)-1].(map[string]any); last["kind"] != "record" || last["num"].(float64) != 90 || last["was"].(float64) != 150 {
		t.Fatalf("crew best time: %v", cs)
	}
	if c := card(run(anna, "Crypt", 400, 0, false)); c["count"].(float64) != 5 || c["own"] != nil {
		t.Fatalf("five clean in a row: %v", c)
	}
	send(anna, map[string]any{"kind": "crash", "reason": "graphics"})
	if c := card(send(anna, map[string]any{"kind": "crash"})); c["count"].(float64) != 2 || c["tone"] != "crashstreak" {
		t.Fatalf("crash streak: %v", c)
	}
}

// Ascendancy once per class; passing someone in the campaign tells the player and, only them, the one passed.
func TestAscendAndOvertake(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "Hexe"}}})
	seq := 0
	send := func(u *user, ev map[string]any) []any {
		seq++
		ev["seq"] = seq
		u.must("/api/v2/app/events", map[string]any{"epoch": u.name, "events": []map[string]any{ev}})
		_, feed := ben.get("/api/v2/crew/feed")
		f := feed["feed"].([]any)
		cs, _ := f[len(f)-1].(map[string]any)["cards"].([]any)
		return cs
	}
	send(anna, map[string]any{"kind": "level", "character": "Hexe", "class": "Witch", "level": 31})
	cs := send(anna, map[string]any{"kind": "level", "character": "Hexe", "class": "Infernalist", "level": 32})
	if len(cs) != 1 || cs[0].(map[string]any)["kind"] != "ascend" || cs[0].(map[string]any)["area"] != "Infernalist" {
		t.Fatalf("ascendancy: %v", cs)
	}
	send(anna, map[string]any{"kind": "act", "area_id": "G1_2", "part": "act", "n": 1})
	send(ben, map[string]any{"kind": "act", "area_id": "G2_2", "part": "act", "n": 2})
	cs = send(anna, map[string]any{"kind": "act", "area_id": "G3_1", "part": "act", "n": 3})
	if len(cs) != 3 || cs[1].(map[string]any)["msg"] != "overtook" || cs[1].(map[string]any)["own"] != true ||
		cs[2].(map[string]any)["msg"] != "overtaken" || cs[2].(map[string]any)["for"] == "" {
		t.Fatalf("overtake: %v", cs)
	}
}

// A blocked crew collects nothing while blocked: no feed entries, nothing to find after unblocking. The player's own
// numbers still count, and playing keeps the crew alive.
func TestBlockedCrewCollectsNothing(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna"}}})
	block := func(on bool) {
		ts.s.mu.Lock()
		for _, c := range ts.s.st.Crews {
			c.Blocked = on
		}
		ts.s.mu.Unlock()
	}
	block(true)
	anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{
		{"seq": 1, "kind": "level", "character": "IceAnna", "class": "Monk", "level": 20},
		{"seq": 2, "kind": "death", "character": "IceAnna"},
	}})
	for _, c := range ts.s.st.Crews {
		if c.LastPlayed == 0 {
			t.Fatal("playing in a blocked crew does not keep it alive")
		}
	}
	block(false)
	if _, feed := ben.get("/api/v2/crew/feed"); len(feed["feed"].([]any)) != 0 {
		t.Fatalf("feed from the blocked time: %v", feed["feed"])
	}
	_, me := anna.get("/api/v2/me")
	if ch := me["characters"].([]any)[0].(map[string]any); ch["level"].(float64) != 20 || ch["deaths"].(float64) != 1 {
		t.Fatalf("own numbers: %v", ch)
	}
	// Unblocked, the crew collects again.
	anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 3, "kind": "death", "character": "IceAnna"}}})
	if _, feed := ben.get("/api/v2/crew/feed"); len(feed["feed"].([]any)) != 1 {
		t.Fatalf("feed after unblocking: %v", feed["feed"])
	}
}

// A level sent with the character list is a quiet start value: taken once for a character with no level, with no
// feed entry and no level history; a later list never replaces it, and level events count over it.
func TestStartLevel(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "class": "Monk", "level": 40}, {"name": "Alt", "level": 101}}})
	level := func() (float64, any) {
		_, me := anna.get("/api/v2/me")
		ch := me["characters"].([]any)[0].(map[string]any)
		return ch["level"].(float64), ch["level_at"]
	}
	if l, at := level(); l != 40 || at != nil {
		t.Fatalf("start level: %v %v", l, at)
	}
	if _, feed := ben.get("/api/v2/crew/feed"); len(feed["feed"].([]any)) != 0 {
		t.Fatalf("the start level made a feed entry: %v", feed["feed"])
	}
	_, me := anna.get("/api/v2/me")
	if alt := me["characters"].([]any)[1].(map[string]any); alt["level"] != nil {
		t.Fatalf("level 101 taken: %v", alt)
	}
	// Sent again (assistant run twice) or edited in the dashboard: the level stays.
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "level": 12}}})
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "build_url": "https://x.y/z"}}})
	if l, _ := level(); l != 40 {
		t.Fatalf("start level replaced: %v", l)
	}
	anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 1, "kind": "level", "character": "IceAnna", "level": 41}}})
	if l, _ := level(); l != 41 {
		t.Fatalf("after the level event: %v", l)
	}
	if _, feed := ben.get("/api/v2/crew/feed"); len(feed["feed"].([]any)) != 1 {
		t.Fatalf("feed: %v", feed["feed"])
	}
}

// Saving the character list only adds and updates (nixny, 22.12.: "maximal zusätzlich, niemals ersetzen");
// removing is its own call.
func TestCharactersOnlyAdd(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "Old", "class": "Monk", "main": true, "build_url": "https://x.y/b"}}})
	anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 1, "kind": "death", "character": "Old"}}})
	// The assistant sends only what it found in the log: Old stays with its death, build and main mark.
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "New", "class": "Witch", "level": 12}}})
	chars := func() []map[string]any {
		_, me := anna.get("/api/v2/me")
		var out []map[string]any
		for _, c := range me["characters"].([]any) {
			out = append(out, c.(map[string]any))
		}
		return out
	}
	cs := chars()
	if len(cs) != 2 || cs[0]["name"] != "Old" || cs[0]["deaths"].(float64) != 1 || cs[0]["build_url"] != "https://x.y/b" || cs[0]["main"] != true || cs[1]["main"] == true {
		t.Fatalf("after adding: %v", cs)
	}
	// Updating: main moves, a rename by id keeps the values, a field left out stays.
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"id": cs[0]["id"], "name": "Older"}, {"name": "new", "main": true}}})
	cs = chars()
	if cs[0]["name"] != "Older" || cs[0]["deaths"].(float64) != 1 || cs[0]["build_url"] != "https://x.y/b" || cs[0]["main"] == true || cs[1]["main"] != true {
		t.Fatalf("after updating: %v", cs)
	}
	anna.wantErr("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"id": cs[0]["id"], "name": "NEW"}}}, "character.duplicate")
	// Removing is explicit; the main mark moves to what is left.
	anna.must("/api/v2/me/characters/remove", map[string]any{"id": cs[1]["id"]})
	cs = chars()
	if len(cs) != 1 || cs[0]["name"] != "Older" || cs[0]["main"] != true {
		t.Fatalf("after removing: %v", cs)
	}
	anna.wantErr("/api/v2/me/characters/remove", map[string]any{"id": "nope"}, "not_found")
}

// Away from the keyboard (as in 1.x: game running, 5 minutes without mouse or keyboard): the crew bar shows "afk".
func TestAFK(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	status := func() string {
		_, crew := ben.get("/api/v2/crew")
		for _, m := range crew["crew"].(map[string]any)["members"].([]any) {
			if m := m.(map[string]any); m["name"] == "Anna" {
				return m["status"].(string)
			}
		}
		return ""
	}
	anna.must("/api/v2/app/heartbeat", map[string]any{"playing": true, "afk": true})
	if s := status(); s != "afk" {
		t.Fatalf("away: %s", s)
	}
	anna.must("/api/v2/app/heartbeat", map[string]any{"playing": true})
	if s := status(); s != "live" {
		t.Fatalf("back: %s", s)
	}
	anna.must("/api/v2/app/heartbeat", map[string]any{"playing": false, "afk": true}) // the game is closed: not afk
	if ts.s.st.Accounts[anna.id].AFK {
		t.Fatal("afk without the game")
	}
}

// Titles: a card when one is reached; a secret one only for its holder (card, profile), never for the others
// (stats, feed), not choosable to show; the chosen one shows at the name.
func TestTitlesSecret(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna"}}})
	var evs []map[string]any
	for i := 1; i <= 10; i++ {
		evs = append(evs, map[string]any{"seq": i, "kind": "death", "character": "IceAnna"})
	}
	evs = append(evs, map[string]any{"seq": 11, "kind": "crash", "reason": "desync"})
	anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": evs})
	titleCards := func(u *user) map[string]bool {
		_, feed := u.get("/api/v2/crew/feed")
		out := map[string]bool{}
		for _, f := range feed["feed"].([]any) {
			news, _ := f.(map[string]any)["news"].([]any)
			for _, n := range news {
				if n := n.(map[string]any); n["k"] == "title" {
					out["news "+n["id"].(string)] = true
				}
			}
			for _, c := range f.(map[string]any)["cards"].([]any) {
				if c := c.(map[string]any); c["kind"] == "title" {
					out[c["title_id"].(string)] = true
				}
			}
		}
		return out
	}
	// One card per event, for the rarest title it brought (the 10th death: a streak of 10 over 10 deaths).
	if c := titleCards(anna); !c["death_streak_10"] || !c["crash_desync_1"] || !c["news crash_desync_1"] || !c["news crashes_1"] {
		t.Fatalf("Anna's title cards: %v", c)
	}
	if c := titleCards(ben); !c["death_streak_10"] || c["crash_desync_1"] || !c["news deaths_10"] || c["news crash_desync_1"] || c["news crashes_1"] {
		t.Fatalf("Ben sees: %v", c)
	}
	_, stats := ben.get("/api/v2/crew/stats")
	for _, p := range stats["players"].([]any) {
		p := p.(map[string]any)
		if p["name"] != "Anna" {
			continue
		}
		tt, vv := p["titles"].(map[string]any), p["values"].(map[string]any)
		if tt["deaths_10"] == nil || tt["crashes_1"] != nil || vv["crashes"] != nil || vv["deaths"] == nil || p["title"] != "death_streak_10" {
			t.Fatalf("Anna in the stats: %v", p)
		}
	}
	_, me := anna.get("/api/v2/me")
	sec := me["secret_titles"].([]any)
	if me["titles"].(map[string]any)["crashes_1"] == nil || me["title"] != "death_streak_10" || len(sec) == 0 || sec[0].(map[string]any)["v1"] == nil {
		t.Fatalf("Anna's own titles: %v %v", me["titles"], me["title"])
	}
	anna.wantErr("/api/v2/me", map[string]any{"title": "crashes_1"}, "title.secret")
	anna.wantErr("/api/v2/me", map[string]any{"title": "level_100"}, "title.not_reached")
	anna.must("/api/v2/me", map[string]any{"title": "deaths_10"})
	_, crew := ben.get("/api/v2/crew")
	for _, m := range crew["crew"].(map[string]any)["members"].([]any) {
		if m := m.(map[string]any); m["name"] == "Anna" && m["title"] != "deaths_10" {
			t.Fatalf("shown title: %v", m["title"])
		}
	}
	_, cat := ben.get("/api/v2/titles")
	for _, x := range cat["titles"].([]any) {
		if x := x.(map[string]any); x["secret"] == true && (x["v1"] != nil || x["text"] != nil || x["stat"] != nil) {
			t.Fatalf("the public list tells a secret: %v", x)
		}
	}
}

// Two characters: the crew sees which one was played last (nixny, 30.12.), whoever is the main one.
func TestCharacterNow(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "main": true}, {"name": "FireAnna"}}})
	who := func(is string) (out []string) {
		_, crew := ben.get("/api/v2/crew")
		for _, m := range crew["crew"].(map[string]any)["members"].([]any) {
			for _, c := range m.(map[string]any)["characters"].([]any) {
				if c := c.(map[string]any); c[is] == true {
					out = append(out, c["name"].(string))
				}
			}
		}
		return out
	}
	if n := who("last"); len(n) != 0 {
		t.Fatalf("nobody played yet: %v", n)
	}
	for i, name := range []string{"FireAnna", "IceAnna", "fireanna", "Stranger"} {
		anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": i + 1, "kind": "death", "character": name}}})
		if n, l, want := who("now"), who("last"), []string{"FireAnna", "IceAnna", "FireAnna", "FireAnna"}[i]; len(n) != 1 || n[0] != want || !slices.Equal(n, l) {
			t.Fatalf("after %s: %v, last %v, want %s", name, n, l, want)
		}
	}
	// Back at the choice of characters: who comes next, nobody knows yet.
	anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 9, "kind": "login"}}})
	if n, l := who("now"), who("last"); len(n) != 0 || len(l) != 1 || l[0] != "FireAnna" {
		t.Fatalf("after the choice of characters: %v, last %v", n, l)
	}
}
