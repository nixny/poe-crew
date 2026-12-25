package server

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObsLinks(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	ben.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "BenTitan"}}})
	ben.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{
		{"seq": 1, "kind": "level", "character": "BenTitan", "class": "Titan", "level": 50},
		{"seq": 2, "kind": "death", "character": "BenTitan"},
	}})
	anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 1, "kind": "counters", "add": map[string]any{"play_s": 60}}}})
	url := ben.must("/api/v2/crew/obs", map[string]any{})["url"].(string)
	token := url[strings.LastIndex(url, "/")+1:]
	// The link works without any login and shows everyone of the crew who played.
	anon := &user{t: t, ts: ts, c: ts.ts.Client()}
	st, d := anon.get("/api/v2/obs/" + token)
	if st != 200 || d["crew"] != "Annas Crew" || len(d["players"].([]any)) != 2 || len(d["feed"].([]any)) != 2 {
		t.Fatalf("obs data: %d %v", st, d)
	}
	top := d["players"].([]any)[0].(map[string]any)
	if top["name"] != "Ben" || top["deaths"].(float64) != 1 || top["level"].(float64) != 50 {
		t.Fatalf("players: %v", d["players"])
	}
	if st, _ := anon.get("/obs/" + token); st != 200 {
		t.Fatalf("obs page: %d", st)
	}
	// Members see only their own links; admins and the creator see all and may revoke them.
	_, la := anna.get("/api/v2/crew/obs")
	if len(la["links"].([]any)) != 1 {
		t.Fatalf("creator list: %v", la)
	}
	id := la["links"].([]any)[0].(map[string]any)["id"]
	anna.must("/api/v2/crew/obs/revoke", map[string]any{"id": id})
	if st, _ := anon.get("/api/v2/obs/" + token); st != 404 {
		t.Fatalf("revoked link still works: %d", st)
	}
	if st, _ := anon.get("/api/v2/obs/not-a-token"); st != 404 {
		t.Fatal("wrong token answered")
	}
}

func TestViewerLink(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna := us[0]
	url := anna.must("/api/v2/crew/obs", map[string]any{"kind": "viewer"})["url"].(string)
	if !strings.Contains(url, "/view/") {
		t.Fatalf("viewer url: %s", url)
	}
	token := url[strings.LastIndex(url, "/")+1:]
	anon := &user{t: t, ts: ts, c: ts.ts.Client()}
	if st, _ := anon.get("/view/" + token); st != 200 {
		t.Fatalf("viewer page: %d", st)
	}
	if st, d := anon.get("/api/v2/obs/" + token); st != 200 || len(d["players"].([]any)) != 2 {
		t.Fatalf("viewer data: %d %v", st, d)
	}
	_, l := anna.get("/api/v2/crew/obs")
	if k := l["links"].([]any)[0].(map[string]any)["kind"]; k != "viewer" {
		t.Fatalf("kind in list: %v", k)
	}
	anna.wantErr("/api/v2/crew/obs", map[string]any{"kind": "spy"}, "obs.kind")
}

// OBS has no login: it gets the players' own pictures through its link, only those of its own crew.
func TestObsAvatars(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	ben := us[1]
	ts.crewWith("Cleo")
	link := ben.must("/api/v2/crew/obs", map[string]any{})["url"].(string)
	token := link[strings.LastIndex(link, "/")+1:]
	ts.s.mu.Lock()
	var benID, cleoID string
	for id, a := range ts.s.st.Accounts {
		switch a.Name {
		case "Ben":
			benID, a.Avatar = id, "ben.png"
		case "Cleo":
			cleoID, a.Avatar = id, "cleo.png"
		}
	}
	dir := filepath.Join(ts.s.cfg.DataDir, "avatars")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "ben.png"), []byte("\x89PNG\r\n\x1a\nben"), 0o600)
	os.WriteFile(filepath.Join(dir, "cleo.png"), []byte("\x89PNG\r\n\x1a\ncleo"), 0o600)
	ts.s.mu.Unlock()
	anon := &user{t: t, ts: ts, c: ts.ts.Client()}
	_, d := anon.get("/api/v2/obs/" + token)
	var pic string
	for _, p := range d["players"].([]any) {
		if p := p.(map[string]any); p["name"] == "Ben" {
			pic, _ = p["avatar"].(string)
		}
	}
	if pic != "/api/v2/obs/"+token+"/avatar/"+benID {
		t.Fatalf("avatar url: %q", pic)
	}
	get := func(path string) int {
		resp, err := anon.c.Get(ts.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if st := get(pic); st != 200 {
		t.Fatalf("own picture through the link: %d", st)
	}
	if st := get("/api/v2/obs/" + token + "/avatar/" + cleoID); st != 404 {
		t.Fatalf("another crew's picture: %d", st)
	}
	if st := get("/api/v2/obs/wrong/avatar/" + benID); st != 404 {
		t.Fatalf("wrong token: %d", st)
	}
	if st := get("/avatars/ben.png"); st != 401 {
		t.Fatalf("pictures stay behind the login: %d", st)
	}
}

// "Only me": the link gives nothing of the others, not their names, entries or pictures, and ends when its maker
// leaves the crew.
func TestObsOnlyMe(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	for i, u := range us {
		name := []string{"AnnaMonk", "BenTitan"}[i]
		u.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": name}}})
		u.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 1, "kind": "death", "character": name}}})
	}
	token := func(u *user, body map[string]any) string {
		link := u.must("/api/v2/crew/obs", body)["url"].(string)
		return link[strings.LastIndex(link, "/")+1:]
	}
	mine, all := token(ben, map[string]any{"only_me": true}), token(ben, map[string]any{})
	ben.wantErr("/api/v2/crew/obs", map[string]any{"kind": "viewer", "only_me": true}, "input.invalid")
	ts.s.mu.Lock()
	dir := filepath.Join(ts.s.cfg.DataDir, "avatars")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "x.png"), []byte("\x89PNG\r\n\x1a\nx"), 0o600)
	ts.s.st.Accounts[anna.id].Avatar, ts.s.st.Accounts[ben.id].Avatar = "x.png", "x.png"
	ts.s.mu.Unlock()
	anon := &user{t: t, ts: ts, c: ts.ts.Client()}
	resp, err := anon.c.Get(ts.ts.URL + "/api/v2/obs/" + mine)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var d map[string]any
	json.Unmarshal(b, &d)
	if resp.StatusCode != 200 || d["only_me"] != true || len(d["players"].([]any)) != 1 || len(d["feed"].([]any)) != 1 || strings.Contains(string(b), "AnnaMonk") || strings.Contains(string(b), anna.id) {
		t.Fatalf("only me: %d %s", resp.StatusCode, b)
	}
	if st, d := anon.get("/api/v2/obs/" + all); st != 200 || d["only_me"] != nil || len(d["players"].([]any)) != 2 || len(d["feed"].([]any)) != 2 {
		t.Fatalf("whole crew: %d %v", st, d)
	}
	pic := func(tok, id string) int {
		resp, err := anon.c.Get(ts.ts.URL + "/api/v2/obs/" + tok + "/avatar/" + id)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if a, b, c := pic(mine, ben.id), pic(mine, anna.id), pic(all, anna.id); a != 200 || b != 404 || c != 200 {
		t.Fatalf("pictures: own %d, other's %d, other's through the crew's link %d", a, b, c)
	}
	_, l := ben.get("/api/v2/crew/obs")
	flags := map[any]int{}
	for _, x := range l["links"].([]any) {
		flags[x.(map[string]any)["only_me"]]++
	}
	if flags[true] != 1 || flags[false] != 1 {
		t.Fatalf("list: %v", l)
	}
	// An older server saves the links without only_me: for it the secret is unknown, and back here the link still
	// shows only Ben.
	ts.s.mu.Lock()
	var cr *Crew
	for _, c := range ts.s.st.Crews {
		cr = c
	}
	for _, l := range cr.Obs {
		if l.OnlyMe && l.Hash == hashSecret(mine) {
			t.Error("an older server would show the whole crew")
		}
		l.OnlyMe = false
	}
	ts.s.mu.Unlock()
	if _, d := anon.get("/api/v2/obs/" + mine); d["only_me"] != true || len(d["players"].([]any)) != 1 {
		t.Fatalf("after an older server: %v", d)
	}
	if _, d := anon.get("/api/v2/obs/" + all); d["only_me"] != nil || len(d["players"].([]any)) != 2 {
		t.Fatalf("the crew's link after an older server: %v", d)
	}
	ben.must("/api/v2/crew/leave", map[string]any{})
	if st, _ := anon.get("/api/v2/obs/" + mine); st != 404 {
		t.Fatalf("after leaving: %d", st)
	}
}

// Every link of a member ends when they leave, are removed or delete their account; the others' links stay.
func TestObsLinksEndWithTheirMaker(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo", "Dina")
	anna := us[0]
	links := map[*user][]string{}
	for _, u := range us {
		for _, body := range []map[string]any{{}, {"kind": "viewer"}, {"only_me": true}} {
			link := u.must("/api/v2/crew/obs", body)["url"].(string)
			links[u] = append(links[u], link[strings.LastIndex(link, "/")+1:])
		}
	}
	us[1].must("/api/v2/crew/leave", map[string]any{})
	anna.must("/api/v2/crew/kick", map[string]any{"account": us[2].id})
	us[3].must("/api/v2/me/delete", map[string]any{"confirm": "Dina"})
	anon := &user{t: t, ts: ts, c: ts.ts.Client()}
	for i, u := range us {
		want := 404
		if u == anna {
			want = 200
		}
		for k, tok := range links[u] {
			if st, _ := anon.get("/api/v2/obs/" + tok); st != want {
				t.Errorf("player %d, link %d: %d, want %d", i, k, st, want)
			}
		}
	}
	if _, l := anna.get("/api/v2/crew/obs"); len(l["links"].([]any)) != 3 {
		t.Errorf("links left: %v", l)
	}
}
