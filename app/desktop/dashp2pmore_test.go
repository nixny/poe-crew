package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"poecrew/app/core"
	"poecrew/crewstate"
	"poecrew/media"
	"poecrew/p2p"
)

// The dashboard of a crew without a server offers what a server crew's does, through the same addresses: join
// code, own picture, the weekly name rule, hidden characters, app versions, trying a file, leaving.
func TestLocalDashboardP2PSameAsServer(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Gleich", Name: "Anna", Consent: true}); err != nil {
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
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), v) != nil {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
	}

	// Join code: a standing invitation, the same until renewed.
	var c1, c2, c3 struct{ Code string }
	get("/api/v2/crew/code", &c1)
	get("/api/v2/crew/code", &c2)
	if c1.Code == "" || c1.Code != c2.Code {
		t.Fatalf("join code: %q / %q", c1.Code, c2.Code)
	}
	if _, _, err := p2p.DecodeInvite(c1.Code); err != nil {
		t.Fatalf("join code is no invitation: %v", err)
	}
	w := do("POST", "/api/v2/crew/code/renew", `{}`)
	json.Unmarshal(w.Body.Bytes(), &c3)
	if w.Code != 200 || c3.Code == "" || c3.Code == c1.Code {
		t.Fatalf("renew: %d %s", w.Code, w.Body)
	}

	// Own picture, then none again.
	note := "\x00\x00\x00\x07tEXtGPS\x0048\x00\x00\x00\x00\x00"
	if w := do("POST", "/api/v2/me/avatar", string(pngPixel[:33])+note[:19]+string(pngPixel[33:])); w.Code != 200 {
		t.Fatalf("picture: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v2/me/avatar", "not a picture"); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("not a picture: %d", w.Code)
	}
	var me crewstate.Me
	get("/api/v2/me", &me)
	if !me.OwnAvatar || !strings.HasPrefix(me.Avatar, "/media/p2p/") {
		t.Fatalf("own picture: %+v", me)
	}
	if w := do("GET", me.Avatar, ""); w.Body.String() != string(pngPixel) { // without the note
		t.Fatalf("the crew gets: %d %q", w.Code, w.Body)
	}
	do("POST", "/api/v2/me/avatar/delete", `{}`)
	get("/api/v2/me", &me)
	if me.OwnAvatar || me.Avatar != "" {
		t.Fatalf("picture removed: %+v", me)
	}

	// A new name once a week.
	if w := do("POST", "/api/v2/me", `{"name":"Anna Neu"}`); w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v2/me", `{"name":"Anna Neuer"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "name.too_soon") {
		t.Fatalf("second rename: %d %s", w.Code, w.Body)
	}
	get("/api/v2/me", &me)
	if me.Name != "Anna Neu" || me.NameChangeFrom == 0 {
		t.Fatalf("name rule: %+v", me)
	}

	// A hidden character: in the profile, not in the crew's pages.
	if w := do("POST", "/api/v2/me/characters", `{"characters":[{"name":"Hero","main":true},{"name":"Alt","hidden":true}]}`); w.Code != 200 {
		t.Fatalf("characters: %d %s", w.Code, w.Body)
	}
	get("/api/v2/me", &me)
	var st crewstate.Stats
	get("/api/v2/crew/stats", &st)
	if len(me.Characters) != 2 || !me.Characters[1].Hidden || len(st.Characters) != 1 || st.Characters[0].Name != "Hero" {
		t.Fatalf("hidden character: me %+v, stats %+v", me.Characters, st.Characters)
	}

	// The creator sees the app versions (diagnosis).
	a.p2pAnnounce()
	var cr struct{ Crew crewstate.CrewInfo }
	get("/api/v2/crew", &cr)
	if cr.Crew.Members[0].AppVersion != version {
		t.Fatalf("app version: %+v", cr.Crew.Members[0])
	}

	// Trying a file plays it on everyone's overlay: an entry in the history, counting nowhere.
	if w := do("POST", "/api/v2/crew/media?kind=gif&slot=gif:tod400&name=Boom", "GIF89a-test-content"); w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var ml crewstate.MediaList
	get("/api/v2/crew/media", &ml)
	if w := do("POST", "/api/v2/crew/media/test", `{"id":"`+ml.Media[0].ID+`"}`); w.Code != 200 {
		t.Fatalf("test: %d %s", w.Code, w.Body)
	}
	var feed struct{ Feed []crewstate.FeedEntry }
	get("/api/v2/crew/feed", &feed)
	if n := len(feed.Feed); n == 0 || feed.Feed[n-1].Kind != "test" || feed.Feed[n-1].Cards[0].Gif == "" {
		t.Fatalf("test entry: %+v", feed.Feed)
	}

	// Leaving: the creator alone may; the crew ends with it.
	if w := do("POST", "/api/v2/crew/leave", `{}`); w.Code != 200 || a.p2pNow() != nil {
		t.Fatalf("leave: %d %s", w.Code, w.Body)
	}
}

// Deleting a crew without a server: the creator repeats its name; it ends for everyone (the others' apps leave
// when the crew's document reaches them), with no way back.
func TestLocalDashboardP2PDelete(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Weg", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	run := a.p2pNow()
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/v2/crew/delete", strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do(`{"confirm":"Falsch"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "crew.confirm_name") {
		t.Fatalf("wrong name: %d %s", w.Code, w.Body)
	}
	t.Cleanup(a.ghostStop) // the deleted crew stays behind as a ghost that tells the others (p2pghost.go)
	if w := do(`{"confirm":"Weg"}`); w.Code != 200 || a.p2pNow() != nil {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if doc, _ := run.node.Store.Doc(); !doc.Ended {
		t.Fatal("the crew's document does not say it ended")
	}
}

// GIFs by their id on Giphy, without a server: the same address, the same answers and the same cards as a server.
func TestLocalDashboardP2PGiphy(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "GIFs", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	run := a.p2pNow()
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body, want string) string {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s %s: %d %s, want %s", target, body, w.Code, w.Body, want)
		}
		return w.Body.String()
	}
	const path = "/api/v2/crew/media/giphy"
	var std []string // out of the first stage, so the crew's own is alone there
	for slot, it := range media.StdIn(nil) {
		if slot == "gif:tod100" {
			std = append(std, `"`+it.ID+`"`)
		}
	}
	do("POST", path, `{"slot":"gif:tod100","items":[{"giphy":"o14YPU6vooy0o"}]}`, "media.list_full")
	do("POST", "/api/v2/crew/media/standard", `{"ids":["nope"],"out":true}`, "input.invalid")
	do("POST", "/api/v2/crew/media/standard", `{"ids":[`+strings.Join(std, ",")+`],"out":true}`, `"ok":true`)
	in := `{"slot":"gif:tod100","items":[{"giphy":"o14YPU6vooy0o","name":"Facepalm"},{"giphy":"o14YPU6vooy0o"}]}`
	do("POST", path, in, `"added":1`)
	do("POST", path, in, `"added":0`)
	do("POST", path, `{"slot":"song_good","items":[{"giphy":"o14YPU6vooy0o"}]}`, "media.slot")
	do("POST", path, `{"slot":"gif:tod100","items":[{"giphy":"https://x"}]}`, "input.invalid")
	var many []string
	for i := range media.GifMax {
		many = append(many, `{"giphy":"many`+strconv.Itoa(i)+`"}`)
	}
	do("POST", path, `{"slot":"gif:tod100","items":[`+strings.Join(many, ",")+`]}`, "media.list_full")
	var l crewstate.MediaList
	json.Unmarshal([]byte(do("GET", "/api/v2/crew/media", "", `"giphy":"o14YPU6vooy0o"`)), &l)
	if e := l.Media[0]; len(l.Media) != 1 || e.Kind != "gif" || e.Slot != "gif:tod100" || e.Name != "Facepalm" || e.By != "Anna" || e.URL != "" || l.Usage["gif"]["count"] != 1 {
		t.Fatalf("list: %+v", l)
	}
	do("POST", "/api/v2/crew/media/test", `{"id":"`+l.Media[0].ID+`"}`, `"ok":true`)
	a.plays("Hero")
	var card p2p.Event
	for range 100 { // the hundredth death has a song, and with it a GIF
		r, err := run.node.AddEvent(p2p.Event{Type: "death", Character: "Hero"})
		if err != nil {
			t.Fatal(err)
		}
		card = p2p.Event{}
		r.Decode(&card)
	}
	if len(card.Cards) == 0 || card.Cards[0].Gif != "giphy:o14YPU6vooy0o" {
		t.Fatalf("100th death: %+v", card.Cards)
	}
	var tested bool
	for _, e := range run.node.Store.Feed(1000) {
		tested = tested || e.Type == "test" && e.Area == "Facepalm" && e.Cards[0].Gif == "giphy:o14YPU6vooy0o" && e.Cards[0].File == ""
	}
	if !tested {
		t.Fatal("no test card")
	}
	// Out of its stage and in again, as a server does it; a standard file is tried the same way as the crew's own.
	const update = "/api/v2/crew/media/update"
	do("POST", update, `{"id":"`+l.Media[0].ID+`","slot":"gif:none"}`, `"ok":true`)
	do("POST", update, `{"id":"`+l.Media[0].ID+`","slot":"gif:none"}`, "not_found")
	do("POST", update, `{"id":"giphy:gif:none:o14YPU6vooy0o","slot":"gif:serie"}`, "media.list_full")
	do("POST", update, `{"id":"giphy:gif:none:o14YPU6vooy0o","slot":"gif:tod400"}`, `"ok":true`)
	do("POST", "/api/v2/crew/media?kind=gif&slot=gif:tod100&name=Own", "GIF89a-test-content", `"ok":true`)
	var l2 crewstate.MediaList
	json.Unmarshal([]byte(do("GET", "/api/v2/crew/media", "", `"standard":{"`)), &l2)
	for _, m := range l2.Media {
		if m.Giphy == "" {
			do("POST", update, `{"id":"`+m.ID+`","slot":"song_good"}`, "media.slot")
			do("POST", update, `{"id":"`+m.ID+`","slot":"gif:serie"}`, "media.list_full")
			do("POST", update, `{"id":"`+m.ID+`","slot":"gif:none"}`, `"ok":true`)
		}
	}
	if len(l2.Media) != 2 || len(l2.Standard) != 3 {
		t.Fatalf("moved: %+v", l2)
	}
	do("POST", "/api/v2/crew/media/test", `{"id":"std:`+strings.Trim(std[0], `"`)+`"}`, `"ok":true`)
	do("GET", "/api/v2/crew/feed", "", `"gif":"std:`+strings.Trim(std[0], `"`)+`"`)
	do("POST", "/api/v2/crew/media/delete", `{"id":"giphy:gif:tod400:o14YPU6vooy0o"}`, `"ok":true`)
	do("GET", "/api/v2/crew/media", "", `"slot":"gif:none"`)
	own := sha256.Sum256([]byte("GIF89a-test-content"))
	do("POST", "/api/v2/crew/media/delete", `{"id":"gif:none#`+hex.EncodeToString(own[:6])+`"}`, `"ok":true`)
	do("GET", "/api/v2/crew/media", "", `"media":[]`)
}

// What the app brings along, off for the whole crew, without a server: the same address and the same answers as a server.
func TestLocalDashboardP2PStandard(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Still", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	parts := func() string {
		var c struct{ Crew map[string]any }
		var f map[string]any
		json.Unmarshal(do("GET", "/api/v2/crew", "").Body.Bytes(), &c)
		json.Unmarshal(do("GET", "/api/v2/crew/feed", "").Body.Bytes(), &f)
		crew, feed := fmt.Sprint(c.Crew["std_off"]), fmt.Sprint(f["std_off"])
		if crew != feed {
			t.Fatalf("crew %s, feed %s", crew, feed)
		}
		return crew
	}
	sees := func(off bool) {
		t.Helper()
		var c struct{ Crew map[string]any }
		var f map[string]any
		json.Unmarshal(do("GET", "/api/v2/crew", "").Body.Bytes(), &c)
		json.Unmarshal(do("GET", "/api/v2/crew/feed", "").Body.Bytes(), &f)
		if c.Crew["no_standard"] != off || f["no_standard"] != off {
			t.Fatalf("crew %v, feed %v, want %v", c.Crew["no_standard"], f["no_standard"], off)
		}
	}
	sees(false)
	rev, _ := a.p2pState()["rev"].(int64)
	for _, off := range []bool{true, false} {
		if a.p2pState()["rev"] != rev { // an open page loads the lists again when it is another one
			t.Fatalf("rev %v without a change, want %d", a.p2pState()["rev"], rev)
		}
		if w := do("POST", "/api/v2/crew/standard", `{"off":`+strconv.FormatBool(off)+`}`); w.Code != 200 {
			t.Fatalf("off %v: %d %s", off, w.Code, w.Body)
		}
		sees(off)
		if now, _ := a.p2pState()["rev"].(int64); now <= rev {
			t.Fatalf("off %v: rev %d after %d", off, now, rev)
		} else {
			rev = now
		}
	}
	for _, s := range [][2]string{{`{"part":"gifs","off":true}`, "[gifs]"}, {`{"part":"lines","off":true}`, "[gifs lines]"}, {`{"part":"gifs","off":false}`, "[lines]"}, {`{"off":false}`, "[]"}} {
		if w := do("POST", "/api/v2/crew/standard", s[0]); w.Code != 200 || parts() != s[1] {
			t.Fatalf("%s: %d, off %s, want %s", s[0], w.Code, parts(), s[1])
		}
		sees(false)
	}
	if w := do("POST", "/api/v2/crew/standard", `{"part":"titles","off":true}`); w.Code != 400 || !strings.Contains(w.Body.String(), "input.invalid") || parts() != "[]" {
		t.Fatalf("an unknown part: %d %s, off %s", w.Code, w.Body, parts())
	}
}

// The crew's lines without a server: changed in the dashboard, kept in the crew document, used for the cards.
func TestLocalDashboardP2PLines(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Sprüche", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	run := a.p2pNow()
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for i := 0; i < 65; i++ { // every standard 35th-death line off
		if w := do("POST", "/api/v2/crew/lines/off", `{"id":"roast/`+strconv.Itoa(i)+`","off":true}`); w.Code != 200 {
			t.Fatalf("off %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := do("POST", "/api/v2/crew/lines/add", `{"group":"roast","text":"{Name}, schon wieder?"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"own:1"`) {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v2/crew/lines/add", `{"group":"roast","text":"{Grund}"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "lines.text") {
		t.Fatalf("bad placeholder: %d %s", w.Code, w.Body)
	}
	var lv crewstate.LinesView
	json.Unmarshal(do("GET", "/api/v2/crew/lines?lang=en", "").Body.Bytes(), &lv)
	if g := lv.Themes["deaths"][0]; g.Group != "roast" || !g.Items[0].Off || g.Items[len(g.Items)-1].Text != "{Name}, schon wieder?" {
		t.Fatalf("lines: %+v", lv.Themes["deaths"][0].Items[:2])
	}
	a.plays("Hero")
	var card p2p.Event
	for i := 0; i < 35; i++ {
		r, err := run.node.AddEvent(p2p.Event{Type: "death", Character: "Hero"})
		if err != nil {
			t.Fatal(err)
		}
		r.Decode(&card)
	}
	if len(card.Cards) == 0 || card.Cards[0].Line == nil || card.Cards[0].Line.Text != "{Name}, schon wieder?" {
		t.Fatalf("35th death: %+v", card.Cards)
	}
}

// The quiet start level without a server, as on a server: taken once, no feed entry, kept when the list is edited,
// and level events count over it.
func TestLocalDashboardP2PStartLevel(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Start", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	level := func() int {
		var me crewstate.Me
		json.Unmarshal(do("GET", "/api/v2/me", "").Body.Bytes(), &me)
		if len(me.Characters) == 0 {
			t.Fatal("no characters")
		}
		return me.Characters[0].Level
	}
	if w := do("POST", "/api/v2/me/characters", `{"characters":[{"name":"Hero","class":"Monk","main":true,"level":40}]}`); w.Code != 200 {
		t.Fatalf("characters: %d %s", w.Code, w.Body)
	}
	if l := level(); l != 40 {
		t.Fatalf("start level: %d", l)
	}
	var feed struct{ Feed []crewstate.FeedEntry }
	json.Unmarshal(do("GET", "/api/v2/crew/feed", "").Body.Bytes(), &feed)
	if len(feed.Feed) != 0 {
		t.Fatalf("feed: %+v", feed.Feed)
	}
	do("POST", "/api/v2/me/characters", `{"characters":[{"name":"Hero","main":true,"level":12}]}`)
	do("POST", "/api/v2/me/characters", `{"characters":[{"name":"Hero","main":true,"build_url":"https://x.y/z"}]}`)
	if l := level(); l != 40 {
		t.Fatalf("start level replaced: %d", l)
	}
	a.p2pEvent(&core.LogEvent{Kind: "level", Character: "Hero", Class: "Monk", Level: 41})
	if l := level(); l != 41 {
		t.Fatalf("after the level event: %d", l)
	}
}

// Without a server too, saving characters only adds and updates; removing is its own call.
func TestLocalDashboardP2PCharactersOnlyAdd(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Nur dazu", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	names := func() string {
		var me crewstate.Me
		json.Unmarshal(do("GET", "/api/v2/me", "").Body.Bytes(), &me)
		var out []string
		for _, c := range me.Characters {
			n := c.Name
			if c.Main {
				n += "*"
			}
			if c.BuildURL != "" {
				n += "+b"
			}
			out = append(out, n)
		}
		return strings.Join(out, ",")
	}
	do("POST", "/api/v2/me/characters", `{"characters":[{"name":"Hero","main":true,"build_url":"https://x.y/b"}]}`)
	do("POST", "/api/v2/me/characters", `{"characters":[{"name":"New","level":12}]}`) // the assistant: only what it found
	if n := names(); n != "Hero*+b,New" {
		t.Fatalf("after adding: %s", n)
	}
	// The app page's own save (whole rows) adds too.
	if _, err := a.p2pAction("profile", p2pIn{Name: "Anna", Characters: []p2p.Character{{Name: "Third", Main: true}}}); err != nil {
		t.Fatal(err)
	}
	if n := names(); n != "Hero+b,New,Third*" {
		t.Fatalf("after the app page: %s", n)
	}
	if w := do("POST", "/api/v2/me/characters/remove", `{"id":"third"}`); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if n := names(); n != "Hero*+b,New" {
		t.Fatalf("after removing: %s", n)
	}
	if w := do("POST", "/api/v2/me/characters/remove", `{"id":"nobody"}`); w.Code == 200 {
		t.Fatal("removed a character that is not there")
	}
}

// Without a server, "afk" travels as an event when it changes; anything else the player does means they are back.
func TestLocalDashboardP2PAFK(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Weg", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	status := func() string {
		r := httptest.NewRequest("GET", "/api/v2/crew", nil)
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var crew struct{ Crew *crewstate.CrewInfo }
		json.Unmarshal(w.Body.Bytes(), &crew)
		return crew.Crew.Members[0].Status
	}
	a.p2pEvent(&core.LogEvent{Kind: "area_name", Area: "Clearfell"})
	a.p2pEvent(&core.LogEvent{Kind: "afk", Value: 1})
	if s := status(); s != "afk" {
		t.Fatalf("away: %s", s)
	}
	a.p2pEvent(&core.LogEvent{Kind: "afk", Value: 0})
	if s := status(); s != "live" {
		t.Fatalf("back: %s", s)
	}
}
