package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What somebody can do to the server who wants to harm it (security review, 24.12.).

// listen runs the server as Main does, for tests with bare connections.
func (ts *tserver) listen() string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		ts.t.Fatal(err)
	}
	srv := httpServer(ts.s.routes())
	go srv.Serve(ln)
	ts.t.Cleanup(func() { srv.Close() })
	return ln.Addr().String()
}

func (u *user) cookies() string {
	var out []string
	at, _ := url.Parse(u.ts.ts.URL)
	for _, c := range u.c.Jar.Cookies(at) {
		out = append(out, c.Name+"="+c.Value)
	}
	return strings.Join(out, "; ")
}

// One connection that sends its request slowly, or does not take its answers, stops nobody else.
func TestStalledConnections(t *testing.T) {
	ts := newTestServer(t)
	ben := ts.crewWith("Anna", "Ben")[1]
	var ev []map[string]any
	for i := range 1000 {
		ev = append(ev, map[string]any{"seq": i + 1, "kind": "map", "area": fmt.Sprintf("%s%d", strings.Repeat("x", 50), i), "area_id": "MapA", "seed": fmt.Sprint(i), "value": 100})
	}
	ben.must("/api/v2/app/events", map[string]any{"epoch": "a", "events": ev})
	view := ben.must("/api/v2/crew/obs", map[string]any{"kind": "viewer"})["url"].(string)
	view = view[strings.LastIndexByte(view, '/')+1:]
	addr := ts.listen()
	dial := func() net.Conn {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	post := func(path string, more string) {
		fmt.Fprintf(dial(), "POST %s HTTP/1.1\r\nHost: x\r\nX-PoeCrew: 1\r\n%sContent-Length: 50\r\n\r\n{", path, more)
	}
	post("/api/v2/app/exchange", "")
	post("/api/v2/app/events", "Cookie: "+ben.cookies()+"\r\n")
	for _, path := range []string{"/api/v2/crew/stats", "/api/v2/obs/" + view} {
		c := dial()
		c.(*net.TCPConn).SetReadBuffer(4096)
		go func() {
			for range 3000 {
				if _, err := fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: x\r\nCookie: %s\r\n\r\n", path, ben.cookies()); err != nil {
					return
				}
			}
		}()
	}
	time.Sleep(time.Second)
	cl := &http.Client{Timeout: 5 * time.Second}
	r, err := cl.Get("http://" + addr + "/api/v2/info")
	if err != nil {
		t.Fatalf("the server hangs: %v", err)
	}
	r.Body.Close()
}

// Without a login (or the right to upload) a file is refused before it is read.
func TestUploadRefusedFirst(t *testing.T) {
	ts := newTestServer(t)
	ben := ts.crewWith("Anna", "Ben")[1]
	addr := ts.listen()
	for cookie, want := range map[string]string{"": "401", ben.cookies(): "403"} {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "POST /api/v2/crew/media HTTP/1.1\r\nHost: x\r\nX-PoeCrew: 1\r\nCookie: %s\r\nContent-Length: 1000000\r\n\r\nGIF", cookie)
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, 12)
		if _, err := c.Read(b); err != nil || !strings.Contains(string(b), want) {
			t.Fatalf("%q %v, want %s", b, err, want)
		}
	}
	for path, x := range map[string]struct { // and too much is refused as well
		max  int
		json string
	}{"/api/v2/me": {maxJSON, `{"lang":"en"}`}, "/api/v2/app/events": {maxEvents, `{"epoch":"a","events":[]}`}} {
		for more, want := range map[int]int{0: http.StatusOK, 1: http.StatusBadRequest} {
			body := x.json + strings.Repeat(" ", x.max+more-len(x.json))
			if st, m := ben.do("POST", path, strings.NewReader(body), nil); st != want {
				t.Fatalf("%s with %d bytes more: %d %v", path, more, st, m)
			}
		}
	}
}

// Made-up events do not make the state grow without end, nor keep the server busy.
func TestMadeUpEvents(t *testing.T) {
	ts := newTestServer(t)
	ben := ts.crewWith("Anna", "Ben")[1]
	ben.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "BenHero"}}})
	seq := 0
	send := func(kind string, class bool) {
		var ev []map[string]any
		for range 1000 {
			seq++
			e := map[string]any{"seq": seq, "kind": kind, "area": fmt.Sprintf("Area%d", seq), "area_id": "MapUniqueX", "seed": fmt.Sprint(seq), "value": 100, "area_level": 80}
			if class {
				e["character"], e["level"], e["class"] = "BenHero", 50, "Monk"
				if seq%2 == 0 {
					e["class"] = fmt.Sprint("Class", seq)
				}
			}
			ev = append(ev, e)
		}
		ben.must("/api/v2/app/events", map[string]any{"epoch": "a", "events": ev})
	}
	send("map", false)
	send("crash", false)
	send("level", true)
	ts.s.mu.Lock()
	a := ts.s.st.Accounts[ben.id]
	cr := ts.s.st.crewOf(a)
	if n := len(cr.MapBest); n < 100 || n > 400 {
		t.Errorf("best times of %d maps", n)
	}
	if n := len(a.Maps.Uniques); n > 400 {
		t.Errorf("%d unique maps", n)
	}
	if n := len(a.CrashHour); n > 51 {
		t.Errorf("%d crashes kept", n)
	}
	if n := len(a.Ascended); n == 0 || n > 50 {
		t.Errorf("%d ascendancies", n)
	}
	total := a.Maps.Total
	ts.s.mu.Unlock()

	many := map[string]int{}
	for i := range 51 {
		many[fmt.Sprint("Other", i)] = 0
	}
	list := strings.Split(strings.Repeat("x,", 50), ",")
	for _, x := range []map[string]any{{"died": many}, {"lost_by": list}, {"boss_died": list}} {
		seq++
		x["seq"], x["kind"], x["area"], x["area_id"], x["seed"], x["value"] = seq, "map", "Augury", "MapAugury", fmt.Sprint(seq), 100
		ben.must("/api/v2/app/events", map[string]any{"epoch": "a", "events": []any{x}})
	}
	ts.s.mu.Lock()
	if a.Maps.Total != total {
		t.Errorf("counted %d runs with endless lists of names", a.Maps.Total-total)
	}
	ts.s.mu.Unlock()

	last := 0
	for range 320 {
		if last, _ = ben.post("/api/v2/app/events", map[string]any{"epoch": "a", "events": []any{}}); last != 200 {
			break
		}
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("hundreds of reports in a row: %d", last)
	}
}

// A login is finished by the browser it began in: with somebody else's way back from Discord nobody lands in their
// account.
func TestLoginStaysInItsBrowser(t *testing.T) {
	ts := newTestServer(t)
	h := ts.s.routes()
	get := func(h http.Handler, path, cookie string) *http.Response {
		r := httptest.NewRequest("GET", ts.ts.URL+path, nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: loginCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result()
	}
	start := func(h http.Handler, cookie string) (state, browser string) {
		r := get(h, "/auth/discord", cookie)
		u, err := url.Parse(r.Header.Get("Location"))
		if err != nil || !strings.HasPrefix(u.String(), DiscordURL+"/oauth2/authorize?") || realDiscord != "https://discord.com" {
			t.Fatalf("sent to %v, without a stand-in to %s", r.Header.Get("Location"), realDiscord)
		}
		for _, c := range r.Cookies() {
			if c.Name == loginCookie {
				if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
					t.Fatalf("cookie %+v", c)
				}
				browser = c.Value
			}
		}
		return u.Query().Get("state"), browser
	}
	end := func(state, browser string) string { // without a code: "cancelled" is what comes after the check
		return strings.TrimPrefix(get(h, "/auth/callback?state="+state, browser).Header.Get("Location"), "/#/login?error=auth.")
	}
	st, own := start(h, "")
	if own == "" {
		t.Fatal("no cookie")
	}
	if got := end(st, ""); got != "expired" {
		t.Errorf("a browser that began no login: %s", got)
	}
	st, own = start(h, "")
	_, other := start(h, "")
	if got := end(st, other); got != "expired" {
		t.Errorf("the login of another browser: %s", got)
	}
	st1, _ := start(h, own) // two tabs
	st2, same := start(h, own)
	if a, b := end(st1, own), end(st2, own); a != "cancelled" || b != "cancelled" || same != own {
		t.Errorf("two tabs: %s, %s (%s, %s)", a, b, own, same)
	}
	if st, b := start(viaTailnet(h), ""); b != "" || end(st, "") != "cancelled" { // through the app
		t.Error("from inside the tailnet")
	}
	// The app knows its own login by the mark it sent along.
	for mark, want := range map[string]string{"": "http://127.0.0.1:5000/callback?code=c", "a&b": "http://127.0.0.1:5000/callback?code=c&state=a%26b",
		strings.Repeat("x", 101): "http://127.0.0.1:5000/callback?code=c"} {
		u, _ := url.Parse(get(h, "/auth/discord?for=app&port=5000&state="+url.QueryEscape(mark), "").Header.Get("Location"))
		if st, ok := ts.s.oauth.take(u.Query().Get("state")); !ok || st.appReturn("code=c") != want {
			t.Errorf("mark %.10q: %v %s", mark, ok, st.appReturn("code=c"))
		}
	}
	// It hears of a login that came to nothing too. Without a port it is the browser that shows it.
	for port, want := range map[string]string{"&port=5000": "http://127.0.0.1:5000/callback?error=auth.%s&state=m1", "": "/#/login?error=auth.%s"} {
		for answer, why := range map[string]string{"error=access_denied": "cancelled", "code=%3F": "discord"} {
			r := get(h, "/auth/discord?for=app&state=m1"+port, own)
			u, _ := url.Parse(r.Header.Get("Location"))
			got := get(h, "/auth/callback?"+answer+"&state="+u.Query().Get("state"), own).Header.Get("Location")
			if got != fmt.Sprintf(want, why) {
				t.Errorf("%s%s: %s", answer, port, got)
			}
		}
	}
	ts.s.cfg.PublicURL = "https://crew.example"
	loc := get(h, "/auth/discord?for=app&port=5000", "").Header.Get("Location")
	if loc != "https://crew.example/auth/discord?for=app&moved=1&port=5000" {
		t.Errorf("begun at another address: %s", loc)
	}
	if loc = get(h, "/auth/discord?moved=1", "").Header.Get("Location"); !strings.HasPrefix(loc, DiscordURL) {
		t.Errorf("moved twice: %s", loc)
	}
}

// The PINs of version 1 are kept for the one time they are good for, and nobody can go on guessing.
func TestV1Pins(t *testing.T) {
	ts := newTestServer(t)
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "state.json"), []byte(`{"players":{
		"anna":{"name":"anna","pin_hash":"AAHASH","pin_salt":"AASALT","deaths":9007199254740993},
		"ben":{"name":"ben","pin_hash":"BBHASH","pin_salt":"BBSALT"}}}`), 0o600)
	res, err := ImportV1(src, ts.s.st, "C", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	u := ts.login("Neu")
	u.must("/api/v2/me/claim-v1", map[string]any{"code": res.Codes["anna"]})
	b, _ := json.Marshal(ts.s.st)
	if bytes.Contains(b, []byte("AAHASH")) || bytes.Contains(b, []byte("AASALT")) || !bytes.Contains(b, []byte("9007199254740993")) {
		t.Errorf("after taking over: %s", b)
	}
	if n := bytes.Count(b, []byte("BBHASH")); n != 1 {
		t.Errorf("the PIN that is still open is there %d times", n)
	}
	old := ts.s.st.Accounts[u.id]
	old.V1.Raw = json.RawMessage(`{"player":{"pin_hash":"X","pin_salt":"Y","level":3},"alts":[{"pin_hash":"Z"}]}`) // an import of before
	ts.s.settleOld()
	if got := string(old.V1.Raw); got != `{"alts":[{}],"player":{"level":3}}` {
		t.Errorf("kept %s", got)
	}

	x := ts.login("Xaver")
	guess := func() (int, map[string]any) {
		return x.post("/api/v2/me/claim-v1", map[string]any{"name": "ben", "pin": "0000"})
	}
	wrong := 0
	for range 10 {
		for range 6 {
			if st, _ := guess(); st == http.StatusForbidden {
				wrong++
			}
		}
		ts.now = ts.now.Add(2 * time.Hour)
		ts.s.rl = newLimiter()
	}
	if wrong != 20 {
		t.Errorf("%d guesses", wrong)
	}
	x.must("/api/v2/me/claim-v1", map[string]any{"code": res.Codes["ben"]})
}

func TestClientIP(t *testing.T) {
	ts := newTestServer(t)
	for _, x := range []struct {
		trust            bool
		from, says, want string
	}{
		{false, "127.0.0.1:5", "9.9.9.9", "127.0.0.1"},
		{true, "127.0.0.1:5", "1.1.1.1, 9.9.9.9", "9.9.9.9"},
		{true, "172.18.0.2:5", "9.9.9.9", "9.9.9.9"},
		{true, "8.8.8.8:5", "9.9.9.9", "8.8.8.8"}, // straight from the internet
		{true, "8.8.8.8:5", "", "8.8.8.8"},
		{true, "127.0.0.1:5", "junk", "junk"},
		{false, "[2001:db8:1:2:3:4:5:6]:5", "", "2001:db8:1:2::/64"},
		{true, "[::1]:5", "2001:db8:1:2:ffff::1", "2001:db8:1:2::/64"},
		{false, "[::ffff:8.8.8.8]:5", "", "8.8.8.8"},
	} {
		ts.s.cfg.TrustProxy = x.trust
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = x.from
		if x.says != "" {
			r.Header.Set("X-Forwarded-For", x.says)
		}
		if got := ts.s.clientIP(r); got != x.want {
			t.Errorf("%+v: %s", x, got)
		}
	}
}

// Files of a crew the operator blocked are not handed out, and a deleted account leaves no names behind.
func TestBlockedAndDeleted(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	anna.do("POST", "/api/v2/crew/media?kind=gif&slot=gif:tod400&name=x", strings.NewReader("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), nil)
	_, l := ben.get("/api/v2/crew/media")
	file := ts.ts.URL + l["media"].([]any)[0].(map[string]any)["url"].(string)
	cr := ts.s.st.crewOf(ts.s.st.Accounts[ben.id])
	for _, x := range []struct {
		blocked bool
		want    int
	}{{false, 200}, {true, 404}} {
		cr.Blocked = x.blocked
		r, err := ben.c.Get(file)
		if err != nil || r.StatusCode != x.want {
			t.Errorf("blocked %v: %v %v", x.blocked, r, err)
		}
		r.Body.Close()
	}
	cr.Blocked = false
	ben.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "BenHero"}}})
	ben.must("/api/v2/app/events", map[string]any{"epoch": "a", "events": []map[string]any{{"seq": 1, "kind": "level", "character": "BenHero", "level": 5}}})
	if len(cr.Feed) != 1 {
		t.Fatalf("feed %v", cr.Feed)
	}
	ben.must("/api/v2/me/delete", map[string]any{"confirm": "Ben"})
	if b, _ := json.Marshal(ts.s.st); bytes.Contains(b, []byte("BenHero")) {
		t.Errorf("still there: %s", b)
	}
}

// Looking is no reason to write the whole state at once.
func TestLookingWritesLater(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	is := func(what string, dirty, later bool) {
		t.Helper()
		ts.s.mu.Lock()
		defer ts.s.mu.Unlock()
		if ts.s.dirty != dirty || ts.s.later != later {
			t.Errorf("%s: dirty %v, later %v", what, ts.s.dirty, ts.s.later)
		}
	}
	ts.s.flush()
	is("saved", false, false)
	(&user{t: t, ts: ts, c: &http.Client{}}).get("/api/v2/info")
	is("a stranger looks", false, false)
	anna.get("/api/v2/crew")
	is("a member looks", false, true)
	ts.s.flush()
	is("less than a minute after", false, true)
	ts.s.saved = ts.s.saved.Add(-time.Minute)
	ts.s.flush()
	is("a minute after", false, false)
	anna.must("/api/v2/me", map[string]any{"lang": "en"})
	is("a change", true, false)
}
