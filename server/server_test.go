package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"poecrew/tailnet"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"poecrew/media"
	"poecrew/server/discordtest"
	"poecrew/triggers"
)

// ── Test harness ─────────────────────────────────────────────────────────────

type tserver struct {
	t   *testing.T
	s   *Server
	ts  *httptest.Server
	now time.Time
}

var realDiscord = DiscordURL

// discordStandIn is there for all tests.
var discordStandIn = sync.OnceFunc(func() { DiscordURL = httptest.NewServer(discordtest.Handler()).URL })

func newTestServer(t *testing.T) *tserver {
	t.Helper()
	discordStandIn()
	cfg := Config{Addr: "127.0.0.1:0", DataDir: t.TempDir(), Operators: map[string]bool{}, DiscordID: "1", DiscordSecret: "2",
		InactiveDays: 90, MaxCrews: 1000, MinApp: "2.0.0", SourceURL: "https://example.org/src", OpenCrews: true}
	s, err := newServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := &tserver{t: t, s: s, now: time.Unix(1_800_000_000, 0)}
	s.now = func() time.Time { return ts.now }
	ts.ts = httptest.NewServer(s.routes())
	s.cfg.PublicURL = ts.ts.URL
	t.Cleanup(func() {
		ts.ts.Close()
		s.mu.Lock()
		s.dirty = false // a planned save (saveSoon) finds nothing to do any more
		s.mu.Unlock()
	})
	return ts
}

// user is a browser with its own cookies.
type user struct {
	t    *testing.T
	ts   *tserver
	c    *http.Client
	id   string
	name string
}

func (ts *tserver) login(name string) *user {
	jar, _ := cookiejar.New(nil)
	u := &user{t: ts.t, ts: ts, c: &http.Client{Jar: jar}, name: name}
	u.login()
	_, me := u.get("/api/v2/me")
	u.id = me["id"].(string)
	return u
}

func (u *user) login() {
	u.t.Helper()
	if err := discordtest.Browser(u.c, u.ts.ts.URL, u.name); err != nil {
		u.t.Fatalf("login %s: %v", u.name, err)
	}
}

func (u *user) do(method, path string, body io.Reader, hdr map[string]string) (int, map[string]any) {
	u.t.Helper()
	req, _ := http.NewRequest(method, u.ts.ts.URL+path, body)
	if method != "GET" {
		req.Header.Set("X-PoeCrew", "1")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := u.c.Do(req)
	if err != nil {
		u.t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	b, _ := io.ReadAll(resp.Body)
	json.Unmarshal(b, &m)
	return resp.StatusCode, m
}

func (u *user) get(path string) (int, map[string]any) { return u.do("GET", path, nil, nil) }

func (u *user) post(path string, v any) (int, map[string]any) {
	b, _ := json.Marshal(v)
	return u.do("POST", path, bytes.NewReader(b), map[string]string{"Content-Type": "application/json"})
}

// must fails the test unless the call returned 200.
func (u *user) must(path string, v any) map[string]any {
	u.t.Helper()
	st, m := u.post(path, v)
	if st != 200 {
		u.t.Fatalf("%s %s: %d %v", u.name, path, st, m)
	}
	return m
}

// wantErr fails unless the call returned the given error code.
func (u *user) wantErr(path string, v any, code string) {
	u.t.Helper()
	st, m := u.post(path, v)
	if st == 200 || m["error"] != code {
		u.t.Fatalf("%s %s: want %s, got %d %v", u.name, path, code, st, m)
	}
}

// crewWith creates a crew by the first user and lets the others join with an invite.
func (ts *tserver) crewWith(names ...string) []*user {
	var us []*user
	for _, n := range names {
		us = append(us, ts.login(n))
	}
	us[0].must("/api/v2/crews", map[string]any{"name": names[0] + "s Crew"})
	_, code := us[0].get("/api/v2/crew/code")
	for _, u := range us[1:] {
		u.must("/api/v2/crew/join", map[string]any{"code": code["code"]})
	}
	return us
}

func crewOf(u *user) map[string]any {
	_, m := u.get("/api/v2/crew")
	c, _ := m["crew"].(map[string]any)
	return c
}

func roleIn(u *user, who *user) string {
	for _, x := range crewOf(u)["members"].([]any) {
		m := x.(map[string]any)
		if m["id"] == who.id {
			return m["role"].(string)
		}
	}
	return ""
}

// ── Tests ────────────────────────────────────────────────────────────────────

func TestCreateJoinAndMemberList(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	c := crewOf(us[2])
	if c["name"] != "Annas Crew" || len(c["members"].([]any)) != 3 {
		t.Fatalf("crew: %v", c)
	}
	if roleIn(us[1], us[0]) != RoleCreator || roleIn(us[0], us[1]) != RoleMember {
		t.Fatal("roles wrong")
	}
	// One crew per account.
	_, code := us[0].get("/api/v2/crew/code")
	us[1].wantErr("/api/v2/crew/join", map[string]any{"code": code["code"]}, "crew.already")
	us[1].wantErr("/api/v2/crews", map[string]any{"name": "Second"}, "crew.already")
}

func TestCrewIsolation(t *testing.T) {
	ts := newTestServer(t)
	a := ts.crewWith("Anna", "Ben")
	b := ts.crewWith("Xena")
	// Xena never sees Anna's crew or its invites, whatever she sends.
	if crewOf(b[0])["name"] != "Xenas Crew" {
		t.Fatal("wrong crew")
	}
	_, mine := b[0].get("/api/v2/crew/code")
	_, theirs := a[0].get("/api/v2/crew/code")
	if mine["code"] == theirs["code"] {
		t.Fatal("crews share a join code")
	}
	// Kicking someone of another crew fails.
	b[0].wantErr("/api/v2/crew/kick", map[string]any{"account": a[1].id}, "not_found")

}

// Only the creator manages (decided 21.12.: no admins, the same with and without a server); admins in an old data
// file become members.
func TestRoles(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	anna, ben, cleo := us[0], us[1], us[2]
	if st, _ := ben.get("/api/v2/crew/code"); st != 403 {
		t.Fatal("member sees the join code")
	}
	ben.wantErr("/api/v2/crew/kick", map[string]any{"account": cleo.id}, "auth.forbidden")
	ben.wantErr("/api/v2/crew/code/renew", map[string]any{}, "auth.forbidden")
	if st, _ := anna.post("/api/v2/crew/role", map[string]any{"account": ben.id, "role": "admin"}); st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
		t.Fatalf("roles can still be given: %d", st)
	}
	anna.must("/api/v2/crew/kick", map[string]any{"account": cleo.id})
	if crewOf(cleo) != nil {
		t.Fatal("cleo still in crew")
	}
	anna.wantErr("/api/v2/crew/kick", map[string]any{"account": anna.id}, "member.self")
	ts.s.mu.Lock()
	ts.s.st.crewOf(ts.s.st.Accounts[anna.id]).Members[ben.id].Role = RoleAdmin
	ts.s.settleOld()
	ts.s.mu.Unlock()
	if roleIn(anna, ben) != RoleMember {
		t.Fatal("an old admin did not become a member")
	}
}

func TestTransferAndLeave(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.wantErr("/api/v2/crew/leave", map[string]any{}, "crew.creator_must_transfer")
	ben.wantErr("/api/v2/crew/transfer", map[string]any{"account": anna.id}, "auth.forbidden")
	anna.must("/api/v2/crew/transfer", map[string]any{"account": ben.id})
	if roleIn(ben, ben) != RoleCreator || roleIn(ben, anna) != RoleMember {
		t.Fatal("transfer roles wrong")
	}
	anna.must("/api/v2/crew/leave", map[string]any{})
	if crewOf(anna) != nil || len(crewOf(ben)["members"].([]any)) != 1 {
		t.Fatal("leave failed")
	}
	// Last member leaving as creator deletes (softly).
	st, m := ben.post("/api/v2/crew/leave", map[string]any{})
	if st != 200 || m["deleted"] != true {
		t.Fatalf("last leave: %d %v", st, m)
	}
}

// Deleting a crew is final, at once (decided 21.12.): no restoring, the members are free, the code stops working.
func TestDeleteIsFinal(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	_, code := anna.get("/api/v2/crew/code")
	anna.wantErr("/api/v2/crew/delete", map[string]any{"confirm": "wrong"}, "crew.confirm_name")
	ben.wantErr("/api/v2/crew/delete", map[string]any{"confirm": "Annas Crew"}, "auth.forbidden")
	anna.must("/api/v2/crew/delete", map[string]any{"confirm": "Annas Crew"})
	if crewOf(anna) != nil || crewOf(ben) != nil || len(ts.s.st.Crews) != 0 {
		t.Fatal("not gone at once")
	}
	carl := ts.login("Carl")
	carl.wantErr("/api/v2/crew/join", map[string]any{"code": code["code"]}, "crew.code_invalid")
	if st, _ := anna.post("/api/v2/crew/restore", map[string]any{}); st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
		t.Fatalf("restore still there: %d", st)
	}
	ben.must("/api/v2/crews", map[string]any{"name": "Neu"})
	// A crew an old data file still kept for restoring is gone at start.
	ts.s.mu.Lock()
	cr := ts.s.st.crewOf(ts.s.st.Accounts[ben.id])
	cr.DeletedAt = ts.now.Unix()
	ts.s.settleOld()
	ts.s.mu.Unlock()
	if crewOf(ben) != nil {
		t.Fatal("old pending deletion kept")
	}
}

func TestInactiveCleanup(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna")
	lonely := ts.login("Lonely")
	// Looking at the dashboard does not count, only playing does.
	ts.now = ts.now.Add(80 * 24 * time.Hour)
	us[0].login() // the 60-day session ran out meanwhile
	if crewOf(us[0])["inactive_delete_at"] == nil {
		t.Fatal("no warning after 80 days without playing")
	}
	us[0].must("/api/v2/app/heartbeat", map[string]any{"playing": true})
	if crewOf(us[0])["inactive_delete_at"] != nil {
		t.Fatal("warning although someone plays")
	}
	ts.now = ts.now.Add(89 * 24 * time.Hour)
	ts.s.cleanup()
	if len(ts.s.st.Crews) != 1 {
		t.Fatal("deleted although played 89 days ago")
	}
	ts.now = ts.now.Add(2 * 24 * time.Hour)
	ts.s.cleanup()
	if len(ts.s.st.Crews) != 0 {
		t.Fatal("inactive crew kept")
	}
	if ts.s.st.Accounts[lonely.id] != nil {
		t.Fatal("crewless inactive account kept")
	}
}
func TestJoinCode(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.login("Anna")
	anna.must("/api/v2/crews", map[string]any{"name": "Annas Crew"})
	_, c := anna.get("/api/v2/crew/code")
	code := c["code"].(string)
	if len(normCode(code)) != 16 {
		t.Fatalf("code too short: %q", code)
	}
	// Case and dashes do not matter.
	ben := ts.login("Ben")
	ben.must("/api/v2/crew/join", map[string]any{"code": strings.ToLower(normCode(code))})
	// Renewing makes the old code useless.
	newCode := anna.must("/api/v2/crew/code/renew", map[string]any{})["code"].(string)
	cleo := ts.login("Cleo")
	cleo.wantErr("/api/v2/crew/join", map[string]any{"code": code}, "crew.code_invalid")
	// Guessing is cut off after 10 wrong tries, even with the right code afterwards.
	for i := 0; i < 9; i++ {
		cleo.wantErr("/api/v2/crew/join", map[string]any{"code": "AAAA-BBBB-CCCC-DDDD"}, "crew.code_invalid")
	}
	cleo.wantErr("/api/v2/crew/join", map[string]any{"code": newCode}, "rate.limited")
	// A full crew takes nobody else.
	ts.s.lim.MaxMembers = 2
	ts.s.rl = newLimiter() // all test users share one IP; start fresh so only the crew size counts
	dave := ts.login("Dave")
	dave.wantErr("/api/v2/crew/join", map[string]any{"code": newCode}, "crew.full")
}

func TestServerCrewLimit(t *testing.T) {
	ts := newTestServer(t)
	ts.s.cfg.MaxCrews = 1
	ts.login("Anna").must("/api/v2/crews", map[string]any{"name": "One"})
	ts.login("Ben").wantErr("/api/v2/crews", map[string]any{"name": "Two"}, "server.full")
}

// A closed server (the default without dev login): only operators found crews, everyone may still join one.
func TestClosedServer(t *testing.T) {
	ts := newTestServer(t)
	ts.s.cfg.OpenCrews = false
	anna := ts.login("Anna")
	if _, me := anna.get("/api/v2/me"); me["can_create_crew"] != false {
		t.Fatalf("closed server: can_create_crew = %v", me["can_create_crew"])
	}
	anna.wantErr("/api/v2/crews", map[string]any{"name": "Nope"}, "crew.create_closed")
	ts.s.cfg.Operators[anna.id] = true
	if _, me := anna.get("/api/v2/me"); me["can_create_crew"] != true {
		t.Fatalf("operator: can_create_crew = %v", me["can_create_crew"])
	}
	anna.must("/api/v2/crews", map[string]any{"name": "Ours"})
	_, code := anna.get("/api/v2/crew/code")
	ben := ts.login("Ben")
	ben.must("/api/v2/crew/join", map[string]any{"code": code["code"]})
	if _, info := ben.get("/api/v2/info"); info["open_crews"] != false {
		t.Fatalf("info open_crews = %v", info["open_crews"])
	}
}

func TestCrewCreateConfig(t *testing.T) {
	for _, tc := range []struct {
		create string
		open   bool
	}{
		{"", false}, {"anyone", true}, {"operators", false}, {"bogus", false},
	} {
		t.Setenv("POECREW_CREW_CREATE", tc.create)
		if got := loadConfig().OpenCrews; got != tc.open {
			t.Errorf("create=%q: open=%v, want %v", tc.create, got, tc.open)
		}
	}
}

// The way of an app: Discord, a code shown in the browser, a token for it. Once.
func TestAppLogin(t *testing.T) {
	ts := newTestServer(t)
	tok, err := discordtest.Token(http.DefaultClient, ts.ts.URL, "Anna")
	if err != nil {
		t.Fatal(err)
	}
	app := &user{t: t, ts: ts, c: &http.Client{}}
	if st, me := app.do("GET", "/api/v2/me", nil, map[string]string{"Authorization": "Bearer " + tok}); st != 200 || me["name"] != "Anna" || me["discord"] != false {
		t.Fatalf("%d %v", st, me)
	}
	code, err := discordtest.Code(http.DefaultClient, ts.ts.URL, " anna ") // the same person
	if err != nil || len(ts.s.st.Accounts) != 1 {
		t.Fatalf("%v, %d accounts", err, len(ts.s.st.Accounts))
	}
	app.must("/api/v2/app/exchange", map[string]any{"code": code})
	app.wantErr("/api/v2/app/exchange", map[string]any{"code": code}, "code.invalid")
	if st, m := app.post("/auth/dev", map[string]any{"name": "Anna", "for": "app"}); st != 405 || m != nil { // by name alone: once, for tests
		t.Fatalf("%d %v", st, m)
	}
}

func TestDiscordIDOf(t *testing.T) {
	for id, want := range map[string]string{"123456789012345678": "123456789012345678", "dev:anna": "", "solo": "", "": ""} {
		if got := discordIDOf(&Account{DiscordID: id}); got != want {
			t.Errorf("%q: %q", id, got)
		}
	}
}

func TestCSRFAndAppVersion(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.login("Anna")
	req, _ := http.NewRequest("POST", ts.ts.URL+"/api/v2/crews", strings.NewReader(`{"name":"Evil"}`))
	resp, err := anna.c.Do(req) // no X-PoeCrew header, like a forged form from another site
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf: %d", resp.StatusCode)
	}
	st, m := anna.do("GET", "/api/v2/me", nil, map[string]string{"X-PoeCrew-App": "1.9.9"})
	if st != http.StatusUpgradeRequired || m["error"] != "app.outdated" {
		t.Fatalf("outdated app: %d %v", st, m)
	}
	if st, _ := anna.do("GET", "/api/v2/me", nil, map[string]string{"X-PoeCrew-App": "2.0.1"}); st != 200 {
		t.Fatal("current app refused")
	}
}

func TestAccountDeleteHandsOver(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	anna, ben, cleo := us[0], us[1], us[2]
	anna.wantErr("/api/v2/me/delete", map[string]any{"confirm": "nope"}, "account.confirm_name")
	anna.must("/api/v2/me/delete", map[string]any{"confirm": "Anna"})
	// The longest-standing member takes over (here both joined at once: one of them).
	if (roleIn(ben, ben) == RoleCreator) == (roleIn(ben, cleo) == RoleCreator) {
		t.Fatalf("successor wrong: %v", crewOf(ben))
	}
	if st, _ := anna.get("/api/v2/me"); st != http.StatusUnauthorized {
		t.Fatal("deleted account still logged in")
	}
}

// Deleting an account takes the name out of everything, also out of what the others' entries say (the privacy notice
// promises it). What stays in the crew's numbers has no name.
func TestAccountDeleteLeavesNoName(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Ben", "Anna", "Cleo")
	ben, anna, cleo := us[0], us[1], us[2]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "Eisanna"}}})
	seq := 0
	send := func(u *user, ev map[string]any) {
		seq++
		ev["seq"] = seq
		u.must("/api/v2/app/events", map[string]any{"epoch": u.name, "events": []map[string]any{ev}})
	}
	act := func(u *user, n int) {
		send(u, map[string]any{"kind": "act", "area_id": fmt.Sprintf("G%d_1", n), "part": "act", "n": n})
	}
	run := func(u *user) {
		send(u, map[string]any{"kind": "map", "area_id": "MapBog", "area": "Bog", "area_level": 70, "value": 200, "deaths": 0})
	}
	send(anna, map[string]any{"kind": "death", "character": "Eisanna"})
	act(ben, 1)
	act(anna, 2)
	act(cleo, 2)
	act(ben, 3) // passes Anna and Cleo
	run(anna)
	// The same time as Anna's, and as many runs: her crown is his too. And his log has her character.
	run(ben)
	send(ben, map[string]any{"kind": "level", "character": "Eisanna", "class": "Witch", "level": 12})
	state := func() string {
		ts.s.mu.Lock()
		defer ts.s.mu.Unlock()
		b, err := json.Marshal(ts.s.st)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	before := state()
	for _, want := range []string{`"area":"Anna, Cleo"`, `"with":"Anna"`, `"msg":"crown_tie","area":"Anna"`, `"for":"` + anna.id, `"suggested":[{"id":"Eisanna"`} {
		if !strings.Contains(before, want) {
			t.Fatalf("the test needs an entry with %s: %s", want, before)
		}
	}
	anna.must("/api/v2/me/delete", map[string]any{"confirm": "Anna"})
	after := state()
	if strings.Contains(strings.ToLower(after), "anna") || strings.Contains(after, `"for":"`+anna.id) {
		t.Fatalf("still named: %s", after)
	}
	if !strings.Contains(after, `"area":"Cleo"`) {
		t.Fatalf("the other one passed has to stay: %s", after)
	}
	cleo.must("/api/v2/me/delete", map[string]any{"confirm": "Cleo"})
	if last := state(); strings.Contains(last, "overtook") || strings.Contains(strings.ToLower(last), "cleo") {
		t.Fatalf("passed nobody that is left: %s", last)
	}
}

func TestProfileAndCharacters(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.login("Anna")
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{
		{"name": "IceShotAnna", "class": "Deadeye", "build_url": "https://mobalytics.gg/x"},
		{"name": "AltAnna", "main": true},
	}})
	_, me := anna.get("/api/v2/me")
	ch := me["characters"].([]any)
	if len(ch) != 2 || ch[1].(map[string]any)["main"] != true || ch[0].(map[string]any)["main"] == true {
		t.Fatalf("characters: %v", ch)
	}
	anna.wantErr("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "X1", "build_url": "javascript:alert(1)"}}}, "character.build_url")
	anna.wantErr("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "Dup"}, {"name": "dup"}}}, "character.duplicate")
	// Name change once a week.
	anna.must("/api/v2/me", map[string]any{"name": "Anna B"})
	anna.wantErr("/api/v2/me", map[string]any{"name": "Anna C"}, "name.too_soon")
	ts.now = ts.now.Add(8 * 24 * time.Hour)
	anna.must("/api/v2/me", map[string]any{"name": "Anna C"})
	anna.must("/api/v2/me", map[string]any{"lang": "de"})
	anna.wantErr("/api/v2/me", map[string]any{"lang": "xx"}, "input.invalid")
}

// fakeMP3 builds n MPEG-1 Layer III frames at 128 kbit/s, 44.1 kHz (each 417 bytes, 1152 samples).
func fakeMP3(n int) []byte {
	var b bytes.Buffer
	b.WriteString("ID3\x03\x00\x00\x00\x00\x00\x00") // empty ID3 tag
	frame := make([]byte, 417)
	binary.BigEndian.PutUint32(frame, 0xFFFB9000)
	for i := 0; i < n; i++ {
		b.Write(frame)
	}
	return b.Bytes()
}

func TestMP3Length(t *testing.T) {
	ext, secs := audioInfo(fakeMP3(383)) // 383 * 1152 / 44100 ≈ 10.0 s
	if ext != "mp3" || secs < 9.9 || secs > 10.1 {
		t.Fatalf("mp3: %s %.2f", ext, secs)
	}
	if ext, _ := audioInfo([]byte("not audio at all")); ext != "" {
		t.Fatal("text taken for audio")
	}
}

func TestMediaUploadAndAccess(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	outsider := ts.crewWith("Xena")[0]
	upload := func(u *user, q string, body []byte) (int, map[string]any) {
		return u.do("POST", "/api/v2/crew/media?"+q, bytes.NewReader(body), map[string]string{"Content-Type": "audio/mpeg"})
	}
	if st, m := upload(ben, "kind=sound&slot=death_random&name=Boom", fakeMP3(100)); st != 403 {
		t.Fatalf("member upload: %d %v", st, m)
	}
	if st, m := upload(anna, "kind=sound&slot=nope&name=Boom", fakeMP3(100)); m["error"] != "media.slot" {
		t.Fatalf("bad slot: %d %v", st, m)
	}
	if st, m := upload(anna, "kind=sound&slot=death_random&name=Long", fakeMP3(1750)); m["error"] != "media.too_long" { // ~46 s
		t.Fatalf("too long: %d %v", st, m)
	}
	st, m := upload(anna, "kind=sound&slot=death_random&name=Boom", fakeMP3(100))
	if st != 200 {
		t.Fatalf("upload: %d %v", st, m)
	}
	if st, m := upload(anna, "kind=sound&slot=death_random&name=Again", fakeMP3(100)); m["error"] != "media.duplicate" {
		t.Fatalf("duplicate: %d %v", st, m)
	}
	// The same file in another list is fine (stored once); deleting it there keeps the file for the first list.
	st, m2 := upload(anna, "kind=sound&slot=streak:CS&name=Again", fakeMP3(100))
	if st != 200 || m2["id"] == m["id"] {
		t.Fatalf("same file in another list: %d %v", st, m2)
	}
	anna.wantErr("/api/v2/crew/media/update", map[string]any{"id": m2["id"], "slot": "death_random"}, "media.duplicate") // nor moved there
	anna.must("/api/v2/crew/media/update", map[string]any{"id": m2["id"], "slot": "streak:CS"})
	quota := ts.s.lim.MediaQuotaBytes
	ts.s.lim.MediaQuotaBytes = 1
	if _, m := upload(anna, "kind=sound&slot=death_random&name=Again", fakeMP3(100)); m["error"] != "media.duplicate" {
		t.Fatalf("duplicate in a full store: %v", m)
	}
	ts.s.lim.MediaQuotaBytes = quota
	anna.must("/api/v2/crew/media/delete", map[string]any{"id": m2["id"]})
	_, list := ben.get("/api/v2/crew/media")
	items := list["media"].([]any)
	if len(items) != 1 || list["used"].(float64) != float64(len(fakeMP3(100))) {
		t.Fatalf("list: %v", list)
	}
	url := items[0].(map[string]any)["url"].(string)
	// Members can download it, others cannot (and get the same answer as for a missing file).
	if st, _ := ben.do("GET", url, nil, nil); st != 200 {
		t.Fatalf("member download: %d", st)
	}
	if st, _ := outsider.do("GET", url, nil, nil); st != 404 {
		t.Fatalf("outsider download: %d", st)
	}
	// The server names the type itself: the system may know another one for .mp3, or none.
	mime.AddExtensionType(".mp3", "application/x-other")
	resp, err := ben.c.Get(ts.ts.URL + url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Content-Type"); got != "audio/mpeg" {
		t.Fatalf("type of a sound: %q", got)
	}
	// Reports reach the operator; outsiders cannot report foreign media.
	id := items[0].(map[string]any)["id"].(string)
	ben.must("/api/v2/media/report", map[string]any{"id": id, "reason": "too loud"})
	outsider.wantErr("/api/v2/media/report", map[string]any{"id": id, "reason": "x"}, "not_found")
	ts.s.cfg.Operators[outsider.id] = true
	_, ov := outsider.get("/api/v2/op/overview")
	if len(ov["reports"].([]any)) != 1 {
		t.Fatalf("operator reports: %v", ov["reports"])
	}
	// Deleting frees the space.
	anna.must("/api/v2/crew/media/delete", map[string]any{"id": id})
	_, list = ben.get("/api/v2/crew/media")
	if list["used"].(float64) != 0 {
		t.Fatal("space not freed")
	}
}

// Every stage has room for three GIFs, the standard ones and the crew's own together; what is taken out goes to "without a
// place" and can be put in again.
func TestMediaPlaces(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	const std, update, stage = "/api/v2/crew/media/standard", "/api/v2/crew/media/update", "gif:tod400"
	put := func(slot, more, query, want string) string {
		t.Helper()
		_, m := anna.do("POST", "/api/v2/crew/media?kind=gif&name=x&slot="+slot+query, strings.NewReader("GIF89a\x01\x00\x01\x00\x00\x00\x00;"+more), nil)
		if e, _ := m["error"].(string); e != want {
			t.Fatalf("%s into %s: %v, want %q", more, slot, m, want)
		}
		id, _ := m["id"].(string)
		return id
	}
	changed := func() map[string]any {
		_, l := ben.get("/api/v2/crew/media")
		return l["standard"].(map[string]any)
	}
	if n := len(changed()); n != 0 {
		t.Fatalf("a new crew changed %d", n)
	}
	a := put(stage, "a", "", "") // two standard ones are there
	put(stage, "b", "", "media.list_full")
	b := put(stage, "b", "&replaces="+a, "")
	anna.wantErr("/api/v2/crew/media/giphy", map[string]any{"slot": stage, "items": []map[string]any{{"giphy": "o14YPU6vooy0o"}}}, "media.list_full")
	var ids []string
	for slot, it := range media.StdIn(nil) {
		if slot == stage {
			ids = append(ids, it.ID)
		}
	}
	ben.wantErr(std, map[string]any{"ids": ids, "out": true}, "auth.forbidden")
	anna.wantErr(std, map[string]any{"ids": []string{"nope"}, "out": true}, "input.invalid")
	anna.must(std, map[string]any{"ids": ids, "out": true})
	if c := changed(); len(c) != 2 || c[ids[0]] != "" {
		t.Fatalf("taken out: %v", c)
	}
	put(stage, "c", "", "")
	anna.must("/api/v2/crew/media/giphy", map[string]any{"slot": stage, "items": []map[string]any{{"giphy": "o14YPU6vooy0o"}}})
	anna.wantErr(std, map[string]any{"ids": ids[:1]}, "media.list_full")
	anna.must(update, map[string]any{"id": b, "slot": media.NoPlace}) // out: it stays, but plays nowhere
	anna.must(std, map[string]any{"ids": ids[:1]})
	anna.wantErr(update, map[string]any{"id": b, "slot": stage}, "media.list_full")
	anna.wantErr(update, map[string]any{"id": b, "slot": "song_good"}, "media.slot")
	anna.must(update, map[string]any{"id": "giphy:" + stage + ":o14YPU6vooy0o", "slot": media.NoPlace})
	anna.must(update, map[string]any{"id": b, "slot": stage})
	anna.wantErr(update, map[string]any{"id": "giphy:" + media.NoPlace + ":o14YPU6vooy0o", "slot": stage}, "media.list_full")
	// Out of a second list too: it is without a place once.
	twin := put(media.NoPlace, "b", "", "")
	anna.must(update, map[string]any{"id": b, "slot": media.NoPlace})
	if _, l := anna.get("/api/v2/crew/media"); len(l["media"].([]any)) != 3 || twin == b {
		t.Fatalf("list: %v", l["media"])
	}
	// Switched off the standard ones take no room; back on they give way to the crew's own.
	const full = "gif:tod100"
	put(full, "d", "", "media.list_full")
	anna.must("/api/v2/crew/standard", map[string]any{"off": true})
	put(full, "d", "", "")
	put(full, "e", "", "")
	ts.s.mu.Lock()
	for _, f := range ts.s.game(ts.s.st.crewOf(ts.s.st.Accounts[anna.id]), nil).Files {
		if media.StdOf(f.Sum) != nil {
			t.Errorf("switched off, and %s plays", f.Name)
		}
	}
	ts.s.mu.Unlock()
	anna.must("/api/v2/crew/standard", map[string]any{"off": false})
	if c := changed(); len(c) != 1+2 {
		t.Fatalf("back on: %v", c)
	}
	put(full, "f", "", "media.list_full")
	var song string
	for slot, it := range media.StdIn(nil) {
		if slot == "song_milestone" {
			song = it.ID
		}
	}
	anna.must("/api/v2/crew/media/test", map[string]any{"id": "std:" + song})
	_, f := ben.get("/api/v2/crew/feed")
	feed := f["feed"].([]any)
	if c := feed[len(feed)-1].(map[string]any)["cards"].([]any)[0].(map[string]any); c["kind"] != "test" || c["file"] != "std:"+song || c["area"] != media.StdOf("std:" + song).Title["en"] {
		t.Fatalf("test card: %v", c)
	}
	if _, m := anna.do("POST", "/api/v2/crew/media?kind=song&name=x&slot=song_milestone", bytes.NewReader(fakeMP3(120)), nil); m["ok"] != true {
		t.Fatalf("own song: %v", m)
	}
	if _, out := changed()[song]; out {
		t.Fatal("an own song for the 69th takes the standard one out: it has to come back when the own one goes")
	}
}

// A crew from before 28.12. has its GIFs in two pools: at the server's start each finds a stage or stays without a place,
// none is deleted, and a second start changes nothing.
func TestSettleGifPools(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	s := ts.s
	s.mu.Lock()
	defer s.mu.Unlock()
	cr := s.st.crewOf(s.st.Accounts[anna.id])
	for i := range 47 {
		slot := "gif_bad"
		if i >= 29 {
			slot = "gif_good"
		}
		id := fmt.Sprintf("m%02d", i)
		s.st.Media[id] = &Media{ID: id, CrewID: cr.ID, Hash: hashSecret(id), Ext: "webp", Kind: "gif", Slot: slot, Name: id, Size: 10, Created: int64(i)}
	}
	s.st.Media["twin"] = &Media{ID: "twin", CrewID: cr.ID, Hash: hashSecret("m28"), Ext: "webp", Kind: "gif", Slot: "gif_good", Name: "twin", Size: 10, Created: 99}
	cr.Giphy = []media.Giphy{{GIF: "o14YPU6vooy0o", Slot: "gif_good", Name: "x", Created: 3}}
	cr.MediaBytes = 480
	s.st.Media["later"] = &Media{ID: "later", CrewID: "nobody", Hash: hashSecret("later"), Ext: "webp", Kind: "gif", Slot: "gif:later", Name: "later", Size: 10}
	s.settleOld()
	if m := s.st.Media["later"]; m == nil || m.Slot != "gif:later" {
		t.Fatalf("a file of a newer version's list: %+v", m)
	}
	delete(s.st.Media, "later")
	at := func() (n map[string]int, all string) {
		n = map[string]int{}
		for _, id := range slices.Sorted(maps.Keys(s.st.Media)) {
			n[s.st.Media[id].Slot]++
			all += id + s.st.Media[id].Slot + " "
		}
		return n, all + cr.Giphy[0].Slot + fmt.Sprint(cr.Std)
	}
	n, first := at()
	if len(n) != 13 || n[media.NoPlace] != 11+1 || cr.MediaBytes != 470 || cr.Giphy[0].Slot != "gif:level15" || n["gif:level15"] != 2 || n["gif:tod700"] != 3 {
		t.Fatalf("%v, %d bytes, Giphy in %s", n, cr.MediaBytes, cr.Giphy[0].Slot)
	}
	for slot := range media.StdIn(cr.Std) {
		if strings.HasPrefix(slot, "gif:") {
			t.Errorf("a standard GIF is in %s beside three of the crew's own", slot)
		}
	}
	s.settleOld()
	if _, again := at(); again != first {
		t.Fatalf("the second start changes something:\n%s\n%s", first, again)
	}
}

// GIFs the crew keeps by their id on Giphy: only the creator adds them, they are listed with the files, a song brings one,
// they can be tested and deleted like a file, and take no space.
func TestMediaGiphy(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	outsider := ts.crewWith("Xena")[0]
	const path = "/api/v2/crew/media/giphy"
	in := map[string]any{"slot": "gif:tod400", "items": []map[string]any{{"giphy": "o14YPU6vooy0o", "name": "Facepalm"}, {"giphy": "o14YPU6vooy0o"}}}
	ben.wantErr(path, in, "auth.forbidden")
	if m := anna.must(path, in); m["added"] != 1.0 {
		t.Fatalf("added: %v", m)
	}
	if m := anna.must(path, in); m["added"] != 0.0 {
		t.Fatalf("added again: %v", m)
	}
	anna.wantErr(path, map[string]any{"slot": "song_good", "items": in["items"]}, "media.slot")
	anna.wantErr(path, map[string]any{"slot": "gif:tod400", "items": []map[string]any{{"giphy": "https://x"}}}, "input.invalid")
	_, l := ben.get("/api/v2/crew/media")
	e := l["media"].([]any)[0].(map[string]any)
	if len(l["media"].([]any)) != 1 || e["giphy"] != "o14YPU6vooy0o" || e["kind"] != "gif" || e["slot"] != "gif:tod400" || e["name"] != "Facepalm" ||
		e["by"] != "Anna" || e["url"] != "" || l["used"] != 0.0 || l["usage"].(map[string]any)["gif"].(map[string]any)["count"] != 1.0 {
		t.Fatalf("list: %v", l)
	}
	ts.s.mu.Lock()
	b, _ := json.Marshal(ts.s.st.crewOf(ts.s.st.Accounts[anna.id]))
	var cr Crew
	err := json.Unmarshal(b, &cr) // as after a restart
	files := ts.s.game(&cr, nil).Files
	ts.s.mu.Unlock()
	drawn := false
	for range 400 { // one of three: the other two are standard ones
		cards := []triggers.Card{{Kind: "death", Milestone: 500, Song: "death"}, {Kind: "level", Song: "level"}}
		triggers.Pick(cards, files, &triggers.PickState{}, "", "", 15, nil)
		if cards[0].Gif == "giphy:o14YPU6vooy0o" {
			if it := media.StdOf(cards[0].GifAlt); it == nil || it.List != "gif:tod400" {
				t.Fatalf("behind it: %+v", cards[0])
			}
			drawn = true
		}
		if it := media.StdOf(cards[1].Gif); err != nil || it == nil || it.List != "gif:level15" || media.StdOf(cards[1].File) == nil {
			t.Fatalf("songs: %v %+v", err, cards)
		}
	}
	if !drawn {
		t.Fatal("the crew's own never comes")
	}
	anna.must("/api/v2/crew/media/test", map[string]any{"id": e["id"]})
	_, f := ben.get("/api/v2/crew/feed")
	feed := f["feed"].([]any)
	last := feed[len(feed)-1].(map[string]any)
	if c := last["cards"].([]any)[0].(map[string]any); last["area"] != "Facepalm" || c["kind"] != "test" || c["gif"] != "giphy:o14YPU6vooy0o" || c["file"] != nil {
		t.Fatalf("test card: %v", last)
	}
	outsider.wantErr("/api/v2/crew/media/delete", map[string]any{"id": e["id"]}, "not_found")
	anna.must("/api/v2/crew/media/delete", map[string]any{"id": e["id"]})
	if _, l := ben.get("/api/v2/crew/media"); len(l["media"].([]any)) != 0 {
		t.Fatalf("still there: %v", l["media"])
	}
	anna.wantErr("/api/v2/crew/media/delete", map[string]any{"id": e["id"]}, "not_found")
}

// Problem reports go to the developer from the app (app/desktop/report.go); the server keeps none, and old ones
// with their logs go at start.
func TestNoReportsOnTheServer(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	if st, _ := anna.post("/api/v2/bug", map[string]any{"text": "Ton fehlt seit dem Update komplett"}); st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
		t.Fatalf("the server still takes reports: %d", st)
	}
	dir := filepath.Join(ts.s.cfg.DataDir, "bugs")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "x.log"), []byte("old"), 0o600)
	ts.s.mu.Lock()
	ts.s.settleOld()
	ts.s.mu.Unlock()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("old report logs kept")
	}
}

func TestPersistence(t *testing.T) {
	ts := newTestServer(t)
	ts.crewWith("Anna", "Ben")
	ts.s.dirty = true
	ts.s.flush()
	s2, err := newServer(ts.s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.st.Crews) != 1 || len(s2.st.Accounts) != 2 {
		t.Fatalf("reload: %d crews, %d accounts", len(s2.st.Crews), len(s2.st.Accounts))
	}
}

// TestTailnetPublicURL: a tailnet-only server is reached through the app's local dashboard, so that is its address
// (Discord redirect, OBS links) unless one is set.
func TestTailnetPublicURL(t *testing.T) {
	t.Setenv("POECREW_DATA", t.TempDir())
	t.Setenv("POECREW_PUBLIC_URL", "")
	t.Setenv("POECREW_TAILNET_KEY", "")
	if u := loadConfig().PublicURL; u == tailnet.LocalDashboard {
		t.Fatal("ordinary server must not use the dashboard address")
	}
	t.Setenv("POECREW_TAILNET_KEY", "tskey-auth-test")
	if u := loadConfig().PublicURL; u != tailnet.LocalDashboard {
		t.Fatalf("tailnet server address %q", u)
	}
	t.Setenv("POECREW_PUBLIC_URL", "http://example.test")
	if u := loadConfig().PublicURL; u != "http://example.test" {
		t.Fatalf("set address must win: %q", u)
	}
}

// A secret comes from the variable, else from the file it names, else from systemd's credential (install/install.sh).
func TestSecretEnv(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "tailnet_key"), []byte("from systemd\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "other"), []byte("from the file\n"), 0o600)
	os.Mkdir(filepath.Join(dir, "unreadable"), 0o700)
	var said bytes.Buffer
	log.SetOutput(&said)
	defer log.SetOutput(os.Stderr)
	for _, x := range []struct {
		value, file, creds, want string
		logs                     bool // a file named for it that cannot be read
	}{
		{"", "", "", "", false},
		{"", "", dir, "from systemd", false},
		{"", filepath.Join(dir, "other"), dir, "from the file", false},
		{"direct", filepath.Join(dir, "other"), dir, "direct", false},
		{"", "", t.TempDir(), "", false},
		{"", filepath.Join(dir, "unreadable"), "", "", true},
		{"", filepath.Join(dir, "missing"), "", "", true},
	} {
		said.Reset()
		t.Setenv("POECREW_TAILNET_KEY", x.value)
		t.Setenv("POECREW_TAILNET_KEY_FILE", x.file)
		t.Setenv("CREDENTIALS_DIRECTORY", x.creds)
		if got := secretEnv("POECREW_TAILNET_KEY"); got != x.want {
			t.Errorf("%+v: %q", x, got)
		}
		if x.logs != strings.Contains(said.String(), "POECREW_TAILNET_KEY: ") || strings.Contains(said.String(), "from ") {
			t.Errorf("%+v: the log says %q", x, said.String())
		}
	}
}

// Media changes play at once (no drafts, decided 21.12.): a new file plays, a replacement takes over, a removal counts
// right away; the cards pick the live files. Drafts in an old data file are put live at start.
func TestMediaAtOnce(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna := us[0]
	upload := func(q string, body []byte) map[string]any {
		_, m := anna.do("POST", "/api/v2/crew/media?"+q, bytes.NewReader(body), map[string]string{"Content-Type": "audio/mpeg"})
		return m
	}
	list := func() map[string]any { _, l := anna.get("/api/v2/crew/media"); return l }
	pick := func() string {
		ts.s.mu.Lock()
		defer ts.s.mu.Unlock()
		a := ts.s.st.Accounts[anna.id]
		cr := ts.s.st.crewOf(a)
		cards := []triggers.Card{{Kind: "death", Song: "nice"}}
		g := ts.s.game(cr, a)
		triggers.Pick(cards, g.Files, &cr.Pick, "", "", 0, nil)
		return cards[0].File
	}
	first := upload("kind=song&slot=song_milestone&name=Boom", fakeMP3(100))["id"].(string)
	if l := list(); l["changes"] != nil || pick() != ts.s.st.Media[first].Hash {
		t.Fatalf("a new file plays at once: %v", l)
	}
	second := upload("kind=song&slot=song_milestone&name=Bang&replaces="+first, fakeMP3(101))["id"].(string)
	if ts.s.st.Media[first] != nil || pick() != ts.s.st.Media[second].Hash {
		t.Fatal("the replacement did not take over at once")
	}
	// Data from before may have two songs there, and the page replaces the newest only: the list holds one all the same,
	// also when a file is moved into it.
	ts.s.mu.Lock()
	crewID := ts.s.st.Accounts[anna.id].CrewID
	ts.s.st.Media["x-old"] = &Media{ID: "x-old", CrewID: crewID, Hash: "o", Ext: "mp3", Kind: "song", Slot: "song_milestone", Created: 1}
	ts.s.st.Media["x-else"] = &Media{ID: "x-else", CrewID: "another", Hash: "o", Ext: "mp3", Kind: "song", Slot: "song_milestone", Created: 1}
	ts.s.mu.Unlock()
	third := upload("kind=song&slot=song_milestone&name=1&replaces="+second, fakeMP3(102))["id"].(string)
	if l := list(); len(l["media"].([]any)) != 1 || pick() != ts.s.st.Media[third].Hash || ts.s.st.Media[third].Name != "1" {
		t.Fatalf("one song for the 69th death: %v", l["media"])
	}
	upload("kind=song&slot=song_good&name=A", fakeMP3(103))
	second = upload("kind=song&slot=song_good&name=B", fakeMP3(104))["id"].(string)
	anna.must("/api/v2/crew/media/update", map[string]any{"id": second, "slot": "song_milestone", "name": strings.Repeat("ä", 70)})
	if l := list(); len(l["media"].([]any)) != 2 || pick() != ts.s.st.Media[second].Hash || ts.s.st.Media[second].Name != strings.Repeat("ä", 60) {
		t.Fatalf("moved there: %v", l["media"])
	}
	if ts.s.st.Media["x-else"] == nil {
		t.Fatal("another crew's song went")
	}
	if m := upload("kind=song&slot=song_good&name=%3C%3E", fakeMP3(105)); m["error"] != "input.invalid" {
		t.Fatalf("a file without a name: %v", m)
	}
	for _, m := range list()["media"].([]any) {
		if id := m.(map[string]any)["id"]; id != second {
			anna.must("/api/v2/crew/media/delete", map[string]any{"id": id})
		}
	}
	anna.must("/api/v2/crew/media/delete", map[string]any{"id": second})
	if l := list(); len(l["media"].([]any)) != 0 || media.StdOf(pick()) == nil || media.StdOf(pick()).List != "song_milestone" {
		t.Fatalf("removed at once, and the app's own song plays again: %v", l["media"])
	}
	for _, p := range []string{"/api/v2/crew/media/release", "/api/v2/crew/media/undo", "/api/v2/crew/media/switch"} {
		if st, _ := anna.post(p, map[string]any{}); st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
			t.Fatalf("%s still there: %d", p, st)
		}
	}
	// An old data file with drafts: they go live, as a release did.
	ts.s.mu.Lock()
	cr := ts.s.st.crewOf(ts.s.st.Accounts[anna.id])
	ts.s.st.Media["x-new"] = &Media{ID: "x-new", CrewID: cr.ID, Hash: "n", Ext: "mp3", Kind: "sound", Slot: "death_random", State: "new"}
	ts.s.st.Media["x-del"] = &Media{ID: "x-del", CrewID: cr.ID, Hash: "d", Ext: "mp3", Kind: "sound", Slot: "death_random", State: "del"}
	ts.s.settleOld()
	if m := ts.s.st.Media["x-new"]; m == nil || m.State != "" || ts.s.st.Media["x-del"] != nil {
		t.Fatalf("settled: %+v", ts.s.st.Media["x-new"])
	}
	ts.s.mu.Unlock()
}

// Files in the lists until 24.12.: they go into the pools, a song that was in two of them once, and the crew's own
// sounds of single occasions go for good, with their space.
func TestMediaListsBefore(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	ids := map[string]string{}
	upload := func(kind, slot string, n int) string {
		_, m := anna.do("POST", "/api/v2/crew/media?name=Song&kind="+kind+"&slot="+slot, bytes.NewReader(fakeMP3(n)), map[string]string{"Content-Type": "audio/mpeg"})
		id, _ := m["id"].(string)
		if id == "" {
			t.Fatalf("%s: %v", slot, m)
		}
		return id
	}
	for i, slot := range []string{"song_death", "song_milestone", "song_good"} {
		ids[slot] = upload("song", slot, 100+i)
	}
	ids["death"] = upload("sound", "death_random", 90)
	ts.s.mu.Lock()
	defer ts.s.mu.Unlock()
	st := ts.s.st
	cr := st.crewOf(st.Accounts[anna.id])
	good, death := st.Media[ids["song_good"]], st.Media[ids["death"]]
	size := cr.MediaBytes - death.Size
	good.Slot, death.Slot = "song_level", "death"
	twice := *good // the same song in a second list
	twice.ID, twice.Slot, twice.Blocked = good.ID+"-x", "song_act", true
	st.Media[twice.ID] = &twice
	cr.MediaBytes += twice.Size
	file := filepath.Join(ts.s.cfg.DataDir, "crews", cr.ID, "media", death.Hash+".mp3")
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	ts.s.settleOld()
	slots := map[string]int{}
	for _, m := range st.Media {
		slots[m.Slot]++
	}
	if !reflect.DeepEqual(slots, map[string]int{"song_death": 1, "song_milestone": 1, "song_good": 1}) || cr.MediaBytes != size {
		t.Fatalf("lists %v, %d bytes (want %d)", slots, cr.MediaBytes, size)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("the file of a list that is gone is still there")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), good.Hash+".mp3")); err != nil {
		t.Fatalf("the song that was in two lists: %v", err)
	}
	if m := st.inList(cr.ID, good.Hash, "song_good"); m == nil || !m.Blocked {
		t.Fatalf("one of the two was blocked: %+v", m)
	}
	if id := mediaID(st, cr.ID, good.Hash, "song_good"); id != "" {
		t.Fatal("the same song goes into its list a second time")
	}
}

// The crew's lines: only the creator changes them, at once; the cards follow.
func TestCrewLines(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	ben.wantErr("/api/v2/crew/lines/add", map[string]any{"group": "roast", "text": "Na, {Name}?"}, "auth.forbidden")
	add := anna.must("/api/v2/crew/lines/add", map[string]any{"group": "roast", "text": "Na, {Name}?"})
	anna.wantErr("/api/v2/crew/lines/add", map[string]any{"group": "fix", "text": "x"}, "lines.group")
	anna.wantErr("/api/v2/crew/lines/add", map[string]any{"group": "roast", "text": "{Wer}"}, "lines.text")
	anna.must("/api/v2/crew/lines/off", map[string]any{"id": "roast/0", "off": true})
	anna.wantErr("/api/v2/crew/lines/off", map[string]any{"id": "roast/999", "off": true}, "not_found")
	_, l := ben.get("/api/v2/crew/lines?lang=de")
	ms := l["themes"].(map[string]any)["deaths"].([]any)
	roast := ms[0].(map[string]any)
	items := roast["items"].([]any)
	first, last := items[0].(map[string]any), items[len(items)-1].(map[string]any)
	if roast["group"] != "roast" || first["id"] != "roast/0" || first["off"] != true || first["mark"].(float64) != 35 ||
		last["id"] != add["id"] || last["own"] != true || last["text"] != "Na, {Name}?" {
		t.Fatalf("lines: %v / %v / %v", roast["group"], first, last)
	}
	if _, en := ben.get("/api/v2/crew/lines?lang=en"); en["themes"].(map[string]any)["deaths"].([]any)[0].(map[string]any)["items"].([]any)[1].(map[string]any)["text"] == items[1].(map[string]any)["text"] {
		t.Fatal("the language changed nothing")
	}
	ts.s.mu.Lock()
	cr := ts.s.st.crewOf(ts.s.st.Accounts[anna.id])
	g := ts.s.game(cr, ts.s.st.Accounts[anna.id])
	ts.s.mu.Unlock()
	if g.Lines == nil || len(g.Lines.Own) != 1 || g.Lines.Off[0] != "roast/0" {
		t.Fatalf("the rules do not see the crew's lines: %+v", g.Lines)
	}
	anna.must("/api/v2/crew/lines/delete", map[string]any{"id": add["id"]})
	anna.wantErr("/api/v2/crew/lines/delete", map[string]any{"id": add["id"]}, "not_found")
}

// What the app brings along, off for the whole crew: only the creator switches it, every open page and app learns of it
// with the feed, and it is the crew's own setting, kept over a restart.
func TestCrewStandard(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	rev := ""
	sees := func(off bool) {
		t.Helper()
		_, f := ben.get("/api/v2/crew/feed")
		if c := crewOf(ben); c["no_standard"] != off || f["no_standard"] != off {
			t.Fatalf("crew %v, feed %v, want %v", c["no_standard"], f["no_standard"], off)
		}
		if f["rev"] == rev {
			t.Fatal("the same rev: an open page does not load the crew again")
		}
		rev = f["rev"].(string)
	}
	sees(false)
	ben.wantErr("/api/v2/crew/standard", map[string]any{"off": true}, "auth.forbidden")
	anna.must("/api/v2/crew/standard", map[string]any{"off": true})
	sees(true)
	ts.s.mu.Lock()
	b, err := json.Marshal(ts.s.st.crewOf(ts.s.st.Accounts[anna.id]))
	ts.s.mu.Unlock()
	var cr Crew
	if err != nil || json.Unmarshal(b, &cr) != nil || !cr.NoStandard {
		t.Fatalf("not in the data file: %v", err)
	}
	anna.must("/api/v2/crew/standard", map[string]any{"off": false})
	sees(false)
	// One switch each for the sounds, the GIFs and the lines (nixny, 28.12.).
	rules := func() (gifs, sounds, lines bool) {
		ts.s.mu.Lock()
		defer ts.s.mu.Unlock()
		g := ts.s.game(ts.s.st.crewOf(ts.s.st.Accounts[anna.id]), nil)
		for _, f := range g.Files {
			if strings.HasPrefix(f.List, "gif:") {
				gifs = true
			} else {
				sounds = true
			}
		}
		return gifs, sounds, len(triggers.RoastPool(g.Lines)) > 0
	}
	off := map[string]bool{}
	for _, s := range []struct {
		part string
		off  bool
	}{{"sounds", true}, {"lines", true}, {"sounds", false}, {"gifs", true}, {"sounds", true}, {"gifs", false}, {"lines", false}, {"sounds", false}} {
		anna.must("/api/v2/crew/standard", map[string]any{"part": s.part, "off": s.off})
		off[s.part] = s.off
		sees(off["sounds"] && off["gifs"] && off["lines"])
		var want []any
		for _, p := range []string{"gifs", "lines", "sounds"} {
			if off[p] {
				want = append(want, p)
			}
		}
		_, f := ben.get("/api/v2/crew/feed")
		if got := crewOf(ben)["std_off"]; fmt.Sprint(got) != fmt.Sprint(want) || fmt.Sprint(f["std_off"]) != fmt.Sprint(want) {
			t.Fatalf("%+v: crew %v, feed %v, want %v", s, got, f["std_off"], want)
		}
		if gifs, sounds, lines := rules(); gifs == off["gifs"] || sounds == off["sounds"] || lines == off["lines"] {
			t.Fatalf("%+v: drawn from GIFs %v, sounds %v, lines %v", s, gifs, sounds, lines)
		}
	}
	anna.wantErr("/api/v2/crew/standard", map[string]any{"part": "titles", "off": true}, "input.invalid")
	// Only the GIFs take a place: with the sounds off a full stage stays full.
	gif := func() string {
		_, out := anna.do("POST", "/api/v2/crew/media?kind=gif&slot=gif:tod100&name=x", bytes.NewReader([]byte("GIF89a-own-test-content")), nil)
		code, _ := out["error"].(string)
		return code
	}
	anna.must("/api/v2/crew/standard", map[string]any{"part": "sounds", "off": true})
	if code := gif(); code != "media.list_full" {
		t.Fatalf("sounds off: %q", code)
	}
	anna.must("/api/v2/crew/standard", map[string]any{"part": "gifs", "off": true})
	if code := gif(); code != "" {
		t.Fatalf("GIFs off: %q", code)
	}
	// A data file from before knows one switch.
	ts.s.mu.Lock()
	old := ts.s.st.crewOf(ts.s.st.Accounts[anna.id])
	old.StdOff, old.NoStandard = nil, true
	ts.s.settleOld()
	all := old.StdOff.All() && old.NoStandard
	ts.s.mu.Unlock()
	if !all {
		t.Fatalf("from before: %v", old.StdOff)
	}
}

// The app asks only while the game runs, so its login must outlast a break between leagues; a browser's does not.
func TestAppSessionOutlastsABreak(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.login("Anna")
	ts.s.mu.Lock()
	app := ts.s.newSession(anna.id, "app")
	web := ts.s.newSession(anna.id, "web")
	ts.s.mu.Unlock()
	ok := func(tok string) bool {
		r := httptest.NewRequest("GET", "/api/v2/me", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		ts.s.mu.Lock()
		defer ts.s.mu.Unlock()
		return ts.s.session(r).acc != nil
	}
	ts.now = ts.now.Add(100 * 24 * time.Hour)
	if !ok(app) || ok(web) {
		t.Fatalf("after 100 days: app %v, browser %v", ok(app), ok(web))
	}
	ts.now = ts.now.Add(170 * 24 * time.Hour) // used in between: it counts anew
	if !ok(app) {
		t.Fatal("a used app session ran out")
	}
	ts.now = ts.now.Add(181 * 24 * time.Hour)
	if ok(app) {
		t.Fatal("an unused app session never runs out")
	}
}

// Only a real Discord login counts as one: the pages say "from your Discord login" next to the name and the picture.
func TestDiscordOnlyWithDiscordLogin(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	for id, real := range map[string]bool{"123456789012345678": true, "solo": false, "v1:anna": false, "dev:anna": false, "": false} {
		ts.s.mu.Lock()
		for _, a := range ts.s.st.Accounts {
			a.DiscordID, a.DiscordPic = id, "abc"
		}
		ts.s.mu.Unlock()
		_, me := anna.get("/api/v2/me")
		pic, _ := me["avatar"].(string)
		if me["discord"] != real || (pic != "") != real {
			t.Errorf("%q: discord %v, picture %q", id, me["discord"], pic)
		}
	}
}
