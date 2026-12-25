package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The app page reaches the dashboard's crew API through /api/crew/…, with the page secret, for a crew without a
// server as for the others: reading the profile and saving characters.
func TestCrewBridge(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Ohne Server", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	// Through the app page's real routes (startUI), so a clash between its patterns fails here too.
	page, err := a.startUI()
	if err != nil {
		t.Fatal(err)
	}
	base := page[:strings.Index(page, "/#")]
	type answer struct {
		Code int
		Body []byte
	}
	do := func(method, target, body string, secret bool) answer {
		t.Helper()
		r, _ := http.NewRequest(method, base+target, strings.NewReader(body))
		if secret {
			r.Header.Set("X-PoeCrew-UI", a.secret)
		}
		r.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return answer{res.StatusCode, b}
	}
	if w := do("GET", "/api/crew/v2/me", "", false); w.Code != http.StatusForbidden {
		t.Fatalf("without the secret: %d", w.Code)
	}
	if w := do("GET", "/api/crew/open", "", true); w.Code != http.StatusNotFound {
		t.Fatalf("outside the crew API: %d", w.Code)
	}
	w := do("POST", "/api/crew/v2/me/characters", `{"characters":[{"name":"Ronin","class":"Invoker","main":true}]}`, true)
	if w.Code != http.StatusOK {
		t.Fatalf("save characters: %d %s", w.Code, w.Body)
	}
	w = do("GET", "/api/crew/v2/me", "", true)
	var me struct {
		Name       string `json:"name"`
		Characters []struct {
			Name string `json:"name"`
			Main bool   `json:"main"`
		} `json:"characters"`
	}
	if err := json.Unmarshal(w.Body, &me); err != nil || me.Name != "Anna" || len(me.Characters) != 1 || me.Characters[0].Name != "Ronin" || !me.Characters[0].Main {
		t.Fatalf("me %d %s", w.Code, w.Body)
	}
}

// The page looks at the profile itself when the crew page opens. What the server answers is the app's profile too:
// someone the creator removed read "Mitglied" there for a minute while the list beside it had no crew any more
// (found by the Mac session, 23.12.). The app does not ask a second time for it.
func TestPagesLookAtTheProfileIsTheApps(t *testing.T) {
	var mu sync.Mutex
	asked, out := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/api/v2/me" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		asked++
		me := map[string]any{"id": "acc-me", "name": "nixny"}
		if out {
			me["crew_out"] = map[string]any{"name": "Testcrew", "why": "removed", "at": 1}
		} else {
			me["crew"] = map[string]any{"id": "crew-1", "name": "Testcrew", "role": "member", "rev": "a"}
		}
		json.NewEncoder(w).Encode(me)
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token, a.set.Onboarded = srv.URL, "token", true
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	a.fetchMe(c)
	if a.me == nil || a.me.Crew == nil || a.me.Crew.Role != "member" {
		t.Fatalf("the profile at the start: %+v", a.me)
	}
	mu.Lock()
	out = true
	mu.Unlock()
	w := httptest.NewRecorder()
	a.handleCrewBridge(w, httptest.NewRequest("GET", "/api/crew/v2/me", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "crew_out") {
		t.Fatalf("the page's answer: %d %s", w.Code, w.Body)
	}
	a.mu.Lock()
	me := a.me
	a.mu.Unlock()
	if me == nil || me.Crew != nil || me.CrewOut == nil || me.CrewOut.Why != "removed" {
		t.Fatalf("the app's profile after the page looked: %+v", me)
	}
	mu.Lock()
	n := asked
	mu.Unlock()
	if n != 2 {
		t.Fatalf("the server was asked %d times, the app's own look and the page's make 2", n)
	}

	// An answer for another account (it arrives while the account changes) is not the app's profile.
	a.mu.Lock()
	a.me.ID = "acc-other"
	a.mu.Unlock()
	mu.Lock()
	out = false
	mu.Unlock()
	a.mirror().changed() // so the page's look goes to the server again
	a.handleCrewBridge(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/crew/v2/me", nil))
	mu.Lock()
	n = asked
	mu.Unlock()
	if n != 3 {
		t.Fatalf("the page's second look did not reach the server (asked %d times)", n)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.me.ID != "acc-other" || a.me.Crew != nil {
		t.Fatalf("another account's answer became the app's profile: %+v", a.me)
	}
}

// The local dashboard keeps what the server answered for a quarter of a minute. A kept profile is not the app's:
// after a crew was handed over the app knew the new role within seconds, the page loaded the kept answer from before
// and the app took "member" back from it, for as long as one watched (found by the Mac session, 23.12.). And when the
// feed says that the crew changed, the kept copy is void: the page that loads the crew again gets it from the server.
func TestKeptProfileDoesNotComeBack(t *testing.T) {
	var mu sync.Mutex
	asked, role, rev := 0, "member", "a"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/me":
			asked++
			json.NewEncoder(w).Encode(map[string]any{"id": "acc-me", "name": "nixny",
				"crew": map[string]any{"id": "crew-1", "name": "Testcrew", "role": role, "rev": rev}})
		case "/api/v2/crew/feed":
			json.NewEncoder(w).Encode(map[string]any{"feed": []any{}, "rev": rev})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token, a.set.Onboarded = srv.URL, "token", true
	a.set.Overlay, a.set.OverlayAnyTime = true, true // awake without the game (live.go)
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	page := func() string {
		w := httptest.NewRecorder()
		a.handleCrewBridge(w, httptest.NewRequest("GET", "/api/crew/v2/me", nil))
		return w.Body.String()
	}
	mine := func() string {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.me == nil || a.me.Crew == nil {
			return ""
		}
		return a.me.Crew.Role
	}
	change := func(newRole, newRev string) {
		mu.Lock()
		role, rev = newRole, newRev
		mu.Unlock()
	}
	a.fetchMe(c)
	page() // the crew page is open: the dashboard keeps this answer

	// The crew is handed to this player; the app learns it by itself.
	change("creator", "b")
	a.fetchMe(c)
	if got := page(); !strings.Contains(got, `"member"`) {
		t.Fatalf("the page's look was expected to come from the kept copy: %s", got)
	}
	if got := mine(); got != "creator" {
		t.Fatalf("the kept answer came back as the app's profile: role %q", got)
	}

	// The feed says that the crew changed: the page gets the new state from the server.
	change("member", "c")
	st := feedState{last: -1, seen: map[string]bool{}}
	a.feedOnce(&st)
	if got := page(); !strings.Contains(got, `"rev":"c"`) {
		t.Fatalf("after the crew changed the page still got the kept copy: %s", got)
	}
	if got := mine(); got != "member" {
		t.Fatalf("role %q after the change", got)
	}
}
