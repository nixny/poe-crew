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
)

func TestSoloMode(t *testing.T) {
	ts := newTestServer(t)
	ts.s.cfg.Addr = "0.0.0.0:9999"
	if err := ts.s.soloSetup(); err == nil {
		t.Fatal("solo mode accepted a public address")
	}
	ts.s.cfg.Addr = "127.0.0.1:9999"
	if err := ts.s.soloSetup(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(ts.s.cfg.DataDir, "solo.key"))
	key := strings.TrimSpace(string(b))
	if len(key) < 32 || ts.s.cfg.DevLogin || ts.s.cfg.InactiveDays != 0 {
		t.Fatalf("solo setup: key %d, dev %v, inactive %d", len(key), ts.s.cfg.DevLogin, ts.s.cfg.InactiveDays)
	}
	anon := &user{t: t, ts: ts, c: &http.Client{}}
	anon.wantErr("/auth/solo", map[string]any{"key": "wrong", "for": "app"}, "auth.forbidden")
	st, m := anon.post("/auth/solo", map[string]any{"key": key, "for": "app", "name": "Anna"})
	if st != 200 || m["token"] == nil {
		t.Fatalf("solo login: %d %v", st, m)
	}
	// The app's token works and the solo crew exists with the player as creator.
	_, me := anon.do("GET", "/api/v2/me", nil, map[string]string{"Authorization": "Bearer " + m["token"].(string)})
	crew := me["crew"].(map[string]any)
	if me["name"] != "Anna" || crew["name"] != "Solo" || crew["role"] != RoleCreator {
		t.Fatalf("solo account: %v", me)
	}
	// Logging in again gives the same account; nobody can create a second crew.
	anon.post("/auth/solo", map[string]any{"key": key, "for": "app"})
	if len(ts.s.st.Accounts) != 1 || len(ts.s.st.Crews) != 1 {
		t.Fatalf("accounts %d, crews %d", len(ts.s.st.Accounts), len(ts.s.st.Crews))
	}
	// A browser gets in with the key link and lands on the dashboard.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Get(ts.ts.URL + "/auth/solo?key=" + key)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || len(resp.Cookies()) == 0 {
		t.Fatalf("browser solo login: %d", resp.StatusCode)
	}
}

// In solo mode too, characters from the game log are suggested and never added by themselves. One the player takes over
// brings along what it did since its first level-up.
func TestSoloSuggests(t *testing.T) {
	ts := newTestServer(t)
	ts.s.cfg.Solo = true // set from POECREW_SOLO before soloSetup runs
	ts.s.cfg.Addr = "127.0.0.1:9999"
	if err := ts.s.soloSetup(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(ts.s.cfg.DataDir, "solo.key"))
	anon := &user{t: t, ts: ts, c: &http.Client{}}
	_, m := anon.post("/auth/solo", map[string]any{"key": strings.TrimSpace(string(b)), "for": "app", "name": "Anna"})
	bearer := map[string]string{"Authorization": "Bearer " + m["token"].(string), "Content-Type": "application/json"}
	send := func(path string, in map[string]any) {
		t.Helper()
		body, _ := json.Marshal(in)
		if st, r := anon.do("POST", path, bytes.NewReader(body), bearer); st != 200 {
			t.Fatalf("%s: %d %v", path, st, r)
		}
	}
	lists := func() (chars, sugg []any) {
		_, me := anon.do("GET", "/api/v2/me", nil, bearer)
		return me["characters"].([]any), me["suggested"].([]any)
	}
	send("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{
		{"seq": 1, "kind": "death", "character": "Stranger"},
		{"seq": 2, "kind": "level", "character": "SoloHero", "class": "Monk", "level": 2},
		{"seq": 3, "kind": "death", "character": "SoloHero"},
		{"seq": 4, "kind": "level", "character": "SecondHero", "class": "Witch", "level": 5}}})
	chars, sugg := lists()
	if len(chars) != 0 || len(sugg) != 2 {
		t.Fatalf("characters %v, suggested %v", chars, sugg)
	}
	if sg := sugg[1].(map[string]any); sg["name"] != "SoloHero" || sg["class"] != "Monk" || sg["level"].(float64) != 2 || sg["deaths"].(float64) != 1 {
		t.Fatalf("suggested: %v", sg)
	}
	send("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "SoloHero", "class": "Monk"}}})
	chars, sugg = lists()
	if len(chars) != 1 || len(sugg) != 1 {
		t.Fatalf("after taking one over: characters %v, suggested %v", chars, sugg)
	}
	if ch := chars[0].(map[string]any); ch["main"] != true || ch["level"].(float64) != 2 || ch["deaths"].(float64) != 1 {
		t.Fatalf("taken over: %v", ch)
	}
	// Alone no card speaks of a crew: the 250th death (with a title, too) has the lines of solo mode, and the page lists them.
	ts.s.mu.Lock()
	for _, ac := range ts.s.st.Accounts {
		ac.Characters[0].Deaths = 249
	}
	ts.s.mu.Unlock()
	body, _ := json.Marshal(map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 5, "kind": "death", "character": "SoloHero"}}})
	if st, r := anon.do("POST", "/api/v2/app/events", bytes.NewReader(body), bearer); st != 200 {
		t.Fatalf("events: %d %v", st, r)
	}
	_, feed := anon.do("GET", "/api/v2/crew/feed", nil, bearer)
	raw, _ := json.Marshal(feed)
	if n := strings.Count(string(raw), `"solo":true`); n != 3 || !strings.Contains(string(raw), `"pot":"crew_solo"`) {
		t.Fatalf("the 250th death alone: %s", raw)
	}
	if _, l := anon.do("GET", "/api/v2/crew/lines?lang=de", nil, bearer); !strings.Contains(fmt.Sprint(l), "crew_solo/0") {
		t.Fatalf("lines: %v", l)
	}
}

// A solo player has OBS too: the link works on the solo server (the app's dashboard passes its data on).
func TestSoloObs(t *testing.T) {
	ts := newTestServer(t)
	ts.s.cfg.Solo = true
	ts.s.cfg.Addr = "127.0.0.1:9999"
	if err := ts.s.soloSetup(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(ts.s.cfg.DataDir, "solo.key"))
	anon := &user{t: t, ts: ts, c: &http.Client{}}
	_, m := anon.post("/auth/solo", map[string]any{"key": strings.TrimSpace(string(b)), "for": "app", "name": "Anna"})
	auth := map[string]string{"Authorization": "Bearer " + m["token"].(string), "Content-Type": "application/json"}
	anon.do("POST", "/api/v2/me/characters", bytes.NewReader([]byte(`{"characters":[{"name":"Hero"}]}`)), auth)
	anon.do("POST", "/api/v2/app/events", bytes.NewReader([]byte(`{"epoch":"e","events":[{"seq":1,"kind":"level","character":"Hero","class":"Monk","level":5}]}`)), auth)
	st, link := anon.do("POST", "/api/v2/crew/obs", bytes.NewReader([]byte(`{}`)), auth)
	if st != 200 {
		t.Fatalf("solo obs link: %d %v", st, link)
	}
	u := link["url"].(string)
	st, d := anon.get("/api/v2/obs/" + u[strings.LastIndex(u, "/")+1:])
	if st != 200 || d["crew"] != "Solo" || len(d["players"].([]any)) != 1 || len(d["feed"].([]any)) != 1 {
		t.Fatalf("solo obs data: %d %v", st, d)
	}
}
