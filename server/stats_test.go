package server

import (
	"fmt"
	"testing"
	"time"
)

func TestGamePart(t *testing.T) {
	for id, want := range map[string]string{"G1_1": "a1", "G2_town": "a2", "G10_3": "a10", "C_G3_5": "c3",
		"MapCrypt": "maps", "HideoutFelled": "other", "": "other", "G_x": "other"} {
		if got := gamePart(id); got != want {
			t.Errorf("%q: %q, want %q", id, got, want)
		}
	}
}

// TestStats: level times, deaths per act and /played are kept per character, survive editing the character list
// and are shown to the crew for the comparison page.
func TestStats(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "main": true}, {"name": "Secret", "hidden": true}}})
	anna.must("/api/v2/app/events", map[string]any{"epoch": "i", "events": []map[string]any{
		{"seq": 1, "kind": "area_gen", "area_id": "G1_2"},
		{"seq": 2, "kind": "level", "character": "IceAnna", "class": "Deadeye", "level": 2},
		{"seq": 3, "kind": "death", "character": "IceAnna"},
		{"seq": 4, "kind": "area_gen", "area_id": "MapCrypt"},
		{"seq": 5, "kind": "death", "character": "IceAnna"},
		{"seq": 6, "kind": "death", "character": "IceAnna"},
		{"seq": 7, "kind": "level", "character": "IceAnna", "level": 4},
		{"seq": 8, "kind": "played", "value": 7260},
		{"seq": 9, "kind": "level", "character": "Secret", "level": 9},
	}})
	_, me := anna.get("/api/v2/me")
	id := me["characters"].([]any)[0].(map[string]any)["id"]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"id": id, "name": "IceAnna", "main": true}}})

	_, st := ben.get("/api/v2/crew/stats")
	chars := st["characters"].([]any)
	if len(chars) != 1 {
		t.Fatalf("hidden characters must not show: %v", chars)
	}
	c := chars[0].(map[string]any)
	by := c["deaths_by"].(map[string]any)
	at := c["level_at"].([]any)
	if c["player"] != "Anna" || c["deaths"].(float64) != 3 || by["a1"].(float64) != 1 || by["maps"].(float64) != 2 ||
		c["played"].(float64) != 7260 || len(at) != 4 || at[0].(float64) != 0 || at[1].(float64) == 0 || at[3].(float64) == 0 {
		t.Fatalf("stats: %v", c)
	}
	// Every member has a player entry (place in the campaign, maps), and the crowns come along.
	ps := st["players"].([]any)
	if len(ps) != 2 || st["crowns"] == nil {
		t.Fatalf("players %v, crowns %v", ps, st["crowns"])
	}
	if p := ps[0].(map[string]any); p["name"] != "Anna" || p["maps"] == nil {
		t.Fatalf("player: %v", p)
	}
}

// The log of map runs over the server: from the app's events to the page, a part at a time and for one player. Only
// the crew sees it, and a secret title is in nobody else's messages.
func TestMapsRoute(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	ts.now = ts.now.Add(24 * time.Hour) // the runs were since they joined
	now := ts.now.Unix()
	var events []map[string]any
	for i := range 60 {
		events = append(events, map[string]any{"seq": i + 1, "at": now - 60000 + int64(i)*1000, "kind": "map", "area_id": "MapCrypt", "area": "Crypt",
			"area_level": 70, "value": 100 + i, "boss": "The Bodach", "boss_died": []string{"Somebody"}})
	}
	anna.must("/api/v2/app/events", map[string]any{"epoch": "a", "now": now, "events": events})
	rows := func(u *user, query string) ([]any, bool) {
		code, out := u.get("/api/v2/crew/maps" + query)
		if code != 200 {
			t.Fatalf("%s: %d %v", query, code, out)
		}
		return out["maps"].([]any), out["more"].(bool)
	}
	l, more := rows(ben, "")
	first := l[0].(map[string]any)
	if len(l) != 50 || !more || first["secs"].(float64) != 159 || first["boss"] != "The Bodach" || first["map"] != "Crypt" || first["lvl"].(float64) != 70 {
		t.Fatalf("%d runs, more %v, the newest %v", len(l), more, first)
	}
	last := l[49].(map[string]any)["ts"].(float64)
	if l, more := rows(ben, fmt.Sprintf("?before=%d", int64(last))); len(l) != 10 || more {
		t.Errorf("the rest: %d, more %v", len(l), more)
	}
	if l, _ := rows(ben, "?account="+first["account"].(string)+"&n=3"); len(l) != 3 {
		t.Errorf("three of Anna: %d", len(l))
	}
	if l, more := rows(ben, "?account=nobody&before=x&n=-1"); len(l) != 0 || more {
		t.Errorf("of nobody: %d", len(l))
	}
	if code, _ := ts.crewWith("Carl", "Dora")[0].get("/api/v2/crew/maps?account=" + first["account"].(string)); code != 200 {
		t.Errorf("another crew: %d", code)
	} else if l, _ := rows(ben, ""); len(l) != 50 {
		t.Error("the crews are mixed up")
	}
}
