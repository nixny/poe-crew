package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"poecrew/app/core"
)

// OBS for a crew without a server: links made in the dashboard are kept on this PC, the OBS page's data and
// pictures come from the app's copy without the dashboard's key, a revoked or wrong link gets nothing, and viewer
// links (other devices) are refused.
func TestLocalObsP2P(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Ohne Server", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	a.plays("Hero")
	a.p2pEvent(&core.LogEvent{Kind: "level", Character: "Hero", Class: "Monk", Level: 12})
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "Hero"})
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string, withKey bool) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		if withKey {
			r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := do("POST", "/api/v2/crew/obs", `{}`, true)
	var made struct {
		OK  bool
		URL string
	}
	if json.Unmarshal(w.Body.Bytes(), &made); w.Code != 200 || !strings.HasPrefix(made.URL, dashURL()+"/obs/") {
		t.Fatalf("make: %d %s", w.Code, w.Body)
	}
	tok := made.URL[strings.LastIndex(made.URL, "/")+1:]
	if w := do("POST", "/api/v2/crew/obs", `{"kind":"viewer"}`, true); w.Code != http.StatusForbidden {
		t.Fatalf("viewer link without a server: %d", w.Code)
	}
	// OBS has no key: the link's token is enough, for the data and the page.
	w = do("GET", "/api/v2/obs/"+tok, "", false)
	var d struct {
		Crew    string
		Players []map[string]any
		Feed    []map[string]any
	}
	if json.Unmarshal(w.Body.Bytes(), &d); w.Code != 200 || d.Crew != "Ohne Server" || len(d.Players) != 1 || len(d.Feed) != 2 {
		t.Fatalf("obs data: %d %s", w.Code, w.Body)
	}
	if p := d.Players[0]; p["name"] != "Anna" || p["deaths"].(float64) != 1 {
		t.Fatalf("player: %v", p)
	}
	if w := do("GET", "/obs/"+tok, "", false); w.Code != 200 {
		t.Fatalf("obs page: %d", w.Code)
	}
	if w := do("GET", "/api/v2/obs/wrong", "", false); w.Code != 404 {
		t.Fatalf("wrong token: %d", w.Code)
	}
	// "Only me": only this player, and no other picture.
	w = do("POST", "/api/v2/crew/obs", `{"only_me":true}`, true)
	made.URL = ""
	json.Unmarshal(w.Body.Bytes(), &made)
	mine := made.URL[strings.LastIndex(made.URL, "/")+1:]
	var only struct {
		OnlyMe  bool `json:"only_me"`
		Players []map[string]any
		Feed    []map[string]any
	}
	w = do("GET", "/api/v2/obs/"+mine, "", false)
	if json.Unmarshal(w.Body.Bytes(), &only); w.Code != 200 || !only.OnlyMe || len(only.Players) != 1 || only.Players[0]["name"] != "Anna" || len(only.Feed) != 2 {
		t.Fatalf("only me: %d %s", w.Code, w.Body)
	}
	if a.set.P2PObs[1].Hash == obsHash(mine) {
		t.Fatal("an older app would show the whole crew")
	}
	a.set.P2PObs[1].OnlyMe = false // an older app saved the settings
	if w := do("GET", "/api/v2/obs/"+mine, "", false); !strings.Contains(w.Body.String(), `"only_me":true`) {
		t.Fatalf("after an older app: %s", w.Body)
	}
	if n := len(a.set.P2PObs); n != 2 || !a.set.P2PObs[1].OnlyMe || a.set.P2PObs[0].OnlyMe {
		t.Fatalf("links kept: %+v", a.set.P2PObs)
	}
	if w := do("POST", "/api/v2/crew/obs/revoke", `{"id":"`+a.set.P2PObs[1].ID+`"}`, true); w.Code != 200 {
		t.Fatalf("revoke only me: %d", w.Code)
	}
	var list struct{ Links []map[string]any }
	w = do("GET", "/api/v2/crew/obs", "", true)
	if json.Unmarshal(w.Body.Bytes(), &list); len(list.Links) != 1 || list.Links[0]["kind"] != "obs" {
		t.Fatalf("list: %s", w.Body)
	}
	if strings.Contains(w.Body.String(), tok) || strings.Contains(string(mustJSON(t, a.set)), tok) {
		t.Fatal("the token itself is kept")
	}
	if w := do("POST", "/api/v2/crew/obs/revoke", `{"id":"`+list.Links[0]["id"].(string)+`"}`, true); w.Code != 200 {
		t.Fatalf("revoke: %d", w.Code)
	}
	if w := do("GET", "/api/v2/obs/"+tok, "", false); w.Code != 404 {
		t.Fatalf("revoked link: %d", w.Code)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A link made here can be copied again: the app keeps it whole until it is withdrawn, the newest forty.
func TestObsLinksKept(t *testing.T) {
	a := testApp(t)
	post := func(body string) { a.handleObsKeep(httptest.NewRecorder(), postJSON("/api/obs-links", body)) }
	for i := range obsKeep + 2 {
		post(fmt.Sprintf(`{"id":"l%d","url":"http://127.0.0.1/obs/%d?show=feed"}`, i, i))
	}
	post(`{"id":"l5"}`)
	post(`{"url":"http://127.0.0.1/obs/x"}`)
	set, err := core.LoadSettings(a.settingsPath)
	if err != nil || len(set.ObsKept) != obsKeep-1 || set.ObsKept[0].ID != "l2" || set.ObsKept[3].ID != "l6" || set.ObsKept[0].URL != "http://127.0.0.1/obs/2?show=feed" {
		t.Fatalf("%v: %d kept, %+v", err, len(set.ObsKept), set.ObsKept[:4])
	}
}
