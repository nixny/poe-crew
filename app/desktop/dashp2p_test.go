package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"poecrew/app/core"
	"poecrew/crewstate"
)

// The dashboard on this PC for a crew without a server: the same pages as with a server, answered from the app's
// own copy with the crew's rules (package crewstate); changes go to the crew's own actions; what only a server has
// is refused; nothing goes to a server, even one still in the settings.
func TestLocalDashboardP2P(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer srv.Close()

	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok" // an old server login must not be used
	if _, err := a.p2pAction("create", p2pIn{Crew: "Ohne Server", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	get := func(target string, v any) {
		t.Helper()
		w := do("GET", target, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatalf("%s: %v", target, err)
		}
	}

	// Without the key nothing, as with a server.
	r := httptest.NewRequest("GET", "/api/v2/me", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("without the key: %d", w.Code)
	}

	var info map[string]any
	get("/api/v2/info", &info)
	if info["p2p"] != true || info["local"] != true || info["discord"] != false {
		t.Fatalf("info %v", info)
	}
	var langs struct{ Langs []map[string]string }
	get("/api/v2/langs", &langs)
	if len(langs.Langs) < 2 {
		t.Fatalf("langs %v", langs)
	}

	// Characters from the dashboard, then the game: the pages count like a server.
	if w := do("POST", "/api/v2/me/characters", `{"characters":[{"name":"Hero","class":"Monk","main":true,"build_url":"https://example.org/b"}]}`); w.Code != 200 {
		t.Fatalf("characters: %d %s", w.Code, w.Body)
	}
	a.p2pEvent(&core.LogEvent{Kind: "area_gen", AreaID: "G1_2"})
	a.p2pEvent(&core.LogEvent{Kind: "area_name", Area: "Clearfell"})
	a.p2pEvent(&core.LogEvent{Kind: "level", Character: "Hero", Class: "Monk", Level: 5})
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "Hero"})

	var me crewstate.Me
	get("/api/v2/me", &me)
	if me.Name != "Anna" || me.Crew == nil || me.Crew.Role != "creator" || me.Level != 5 || len(me.Characters) != 1 || me.Characters[0].BuildURL != "https://example.org/b" {
		t.Fatalf("me %+v", me)
	}
	var crew struct{ Crew *crewstate.CrewInfo }
	get("/api/v2/crew", &crew)
	if crew.Crew == nil || crew.Crew.Name != "Ohne Server" || len(crew.Crew.Members) != 1 || crew.Crew.Members[0].Status != "live" || crew.Crew.Members[0].Area != "Clearfell" {
		t.Fatalf("crew %+v", crew.Crew)
	}
	var stats crewstate.Stats
	get("/api/v2/crew/stats", &stats)
	if len(stats.Characters) != 1 || stats.Characters[0].Deaths != 1 || stats.Characters[0].DeathsBy["a1"] != 1 || len(stats.Characters[0].LevelAt) != 5 {
		t.Fatalf("stats %+v", stats.Characters)
	}
	var feed struct{ Feed []crewstate.FeedEntry }
	get("/api/v2/crew/feed", &feed)
	if len(feed.Feed) != 2 || feed.Feed[1].Kind != "death" || feed.Feed[1].Name != "Anna" {
		t.Fatalf("feed %+v", feed.Feed)
	}

	// Name and crew name go to the crew's own actions.
	if w := do("POST", "/api/v2/me", `{"name":"Anni"}`); w.Code != 200 {
		t.Fatalf("name: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v2/me", `{"name":"  "}`); w.Code != 400 || !strings.Contains(w.Body.String(), "name.invalid") {
		t.Fatalf("empty name: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v2/crew/rename", `{"name":"Neuer Name"}`); w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body)
	}
	get("/api/v2/me", &me)
	get("/api/v2/crew", &crew)
	if me.Name != "Anni" || len(me.Characters) != 1 || crew.Crew.Name != "Neuer Name" {
		t.Fatalf("after changes: %+v %+v", me, crew.Crew)
	}

	// A file for the crew, then on this address by its content.
	gif := []byte("GIF89a-test-content")
	if w := do("POST", "/api/v2/crew/media?kind=gif&slot=gif:tod400&name=Boom", string(gif)); w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var ml crewstate.MediaList
	get("/api/v2/crew/media", &ml)
	if len(ml.Media) != 1 || !strings.HasPrefix(ml.Media[0].URL, "/media/p2p/") {
		t.Fatalf("media %+v", ml)
	}
	if w := do("GET", ml.Media[0].URL, ""); w.Code != 200 || w.Body.String() != string(gif) || w.Header().Get("Content-Type") != "image/gif" {
		t.Fatalf("file: %d %v", w.Code, w.Header())
	}
	if w := do("POST", "/api/v2/crew/media/delete", `{"id":"`+ml.Media[0].ID+`"}`); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}

	// What only a server has: refused, in the dashboard's words.
	for _, c := range [][2]string{{"POST", "/api/v2/crew/role"}, {"POST", "/api/v2/me/delete"}} {
		if w := do(c[0], c[1], `{}`); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "local.p2p") {
			t.Fatalf("%s %s: %d %s", c[0], c[1], w.Code, w.Body)
		}
	}
	if w := do("POST", "/auth/logout", `{}`); w.Code != http.StatusForbidden {
		t.Fatalf("logout: %d", w.Code)
	}
	if hit {
		t.Fatal("the crew without a server talked to the old server")
	}
}

// TestDashP2PCodeSaysWhy: why a new invitation code could not be made reaches the app's page as it is, and the page
// has a text for each of these in both languages. Everything else of the app stays the general "did not work".
func TestDashP2PCodeSaysWhy(t *testing.T) {
	for code, want := range map[string]string{"p2p.invite_tailnet": "", "p2p.setup_offline": "", "p2p.tailnet_admin_refused": "",
		"p2p.meet_gone": "", "p2p.meet_failed": "p2p.meet_failed_now"} { // a silent Discord: "try again", not "the app keeps trying"
		if want == "" {
			want = code
		}
		got := dashP2PCode(code)
		if got != want {
			t.Errorf("%s became %s, not %s", code, got, want)
		}
		code = got
		for _, lang := range []string{"de", "en"} {
			raw, err := webFS.ReadFile("web/lang/" + lang + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var dict map[string]string
			if err := json.Unmarshal(raw, &dict); err != nil {
				t.Fatal(err)
			}
			if dict["err."+code] == "" {
				t.Errorf("%s: no text for err.%s", lang, code)
			}
		}
	}
	for _, code := range []string{"p2p.unreachable", "p2p.tailnet_admin", "p2p.setup_token", "p2p.anything"} {
		if got := dashP2PCode(code); got != "local.p2p_failed" {
			t.Errorf("%s became %s, not the general text", code, got)
		}
	}
}
