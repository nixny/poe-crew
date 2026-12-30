package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The dashboard on this PC for a crew with a server: the browser needs the app's key, reads come through the app
// with the app's own login and are kept, the kept copy shows while the server is down, changes go through,
// logging out stays with the app, the crew's files are kept by content, and another login starts a fresh copy.
func TestLocalDashboard(t *testing.T) {
	gif := []byte("GIF89a-test-content")
	sum := sha256.Sum256(gif)
	gifPath := "/media/c1/" + hex.EncodeToString(sum[:]) + ".gif"

	var down atomic.Bool
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, `{"error":"auth"}`, http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/info":
			w.Write([]byte(`{"name":"Crew","api":2}`))
		case "GET /api/v2/me":
			w.Write([]byte(`{"name":"Lena"}`))
		case "POST /api/v2/me":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "Nikolai") || r.Header.Get("X-PoeCrew") != "1" {
				http.Error(w, `{"error":"input"}`, http.StatusBadRequest)
				return
			}
			w.Write([]byte(`{"ok":true}`))
		case "GET " + gifPath:
			w.Write(gif)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, cookie, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: dashCookie, Value: cookie})
		}
		if method != "GET" {
			r.Header.Set("X-PoeCrew", "1")
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := do("GET", "/api/v2/me", "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("without the key: %d", w.Code)
	}
	if w := do("GET", "/", "wrong", ""); w.Code != http.StatusForbidden {
		t.Fatalf("wrong key: %d", w.Code)
	}
	if w := do("GET", "/open?key=wrong", "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("open with a wrong key: %d", w.Code)
	}
	w := do("GET", "/open?key="+key, "", "")
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Set-Cookie"), "SameSite=Strict") {
		t.Fatalf("open: %d %v", w.Code, w.Header())
	}
	if w := do("GET", "/open?key="+key+"&to=profile", "", ""); w.Header().Get("Location") != "/#/profile" {
		t.Fatalf("open on a page: %v", w.Header())
	}
	if w := do("GET", "/open?key="+key+"&to=//evil.example", "", ""); w.Header().Get("Location") != "/#/profile" {
		t.Fatalf("open on an unknown page: %v", w.Header())
	}
	if w := do("GET", "/", key, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("page: %d", w.Code)
	}
	if w := do("GET", "/api/v2/me", key, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Lena") {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/api/v2/info", key, ""); !strings.Contains(w.Body.String(), `"local":true`) {
		t.Fatalf("info does not say local: %s", w.Body)
	}

	// The server goes away: the kept copy shows, marked as a copy; what was never read cannot be shown.
	down.Store(true)
	dashFresh = 0
	defer func() { dashFresh = 15 * time.Second }()
	w = do("GET", "/api/v2/me", key, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Lena") || w.Header().Get("X-PoeCrew-Copy") == "" {
		t.Fatalf("kept copy: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := do("GET", "/api/v2/crew/stats", key, ""); w.Code != http.StatusBadGateway {
		t.Fatalf("never read, server down: %d", w.Code)
	}
	down.Store(false)

	// A change goes through with the app's login.
	if w := do("POST", "/api/v2/me", key, `{"name":"Nikolai"}`); w.Code != 200 {
		t.Fatalf("change: %d %s", w.Code, w.Body)
	}
	// Logging out belongs to the app: the dashboard cannot end the app's login.
	before := len(seen)
	if w := do("POST", "/auth/logout", key, `{}`); w.Code != http.StatusForbidden {
		t.Fatalf("logout from the dashboard: %d", w.Code)
	}
	if len(seen) != before {
		t.Fatal("logout reached the server")
	}

	// The crew's files: fetched once, kept by content, shown while the server is down.
	if w := do("GET", gifPath, key, ""); w.Code != 200 || w.Body.String() != string(gif) || w.Header().Get("Content-Type") != "image/gif" {
		t.Fatalf("file: %d %v", w.Code, w.Header())
	}
	down.Store(true)
	if w := do("GET", gifPath, key, ""); w.Code != 200 || w.Body.String() != string(gif) {
		t.Fatalf("kept file: %d", w.Code)
	}
	// A crew's file is never handed out as a page, whatever ending the address asks for: files are checked by their
	// first bytes only, and one that also reads as a page would run as the player ("<sum>.html", review 24.12.).
	for _, end := range []string{".html", ".svg", ".js", ".xhtml"} {
		if w := do("GET", strings.TrimSuffix(gifPath, ".gif")+end, key, ""); w.Code != http.StatusNotFound {
			t.Fatalf("file handed out as %s: %d %s", end, w.Code, w.Header().Get("Content-Type"))
		}
	}
	if w := do("GET", gifPath, key, ""); w.Header().Get("Content-Security-Policy") != dashDataCSP || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("file without the rule against running it: %v", w.Header())
	}
	// What changes something needs the page's own mark; the cookie alone is not enough (any page on 127.0.0.1 has it).
	for _, target := range []string{"/api/v2/me", "/local/sync", "/local/open", "/api/v2/bug"} {
		r := httptest.NewRequest("POST", target, strings.NewReader(`{"name":"Nikolai","url":"https://example.org"}`))
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "csrf") {
			t.Fatalf("POST %s without the page's mark: %d %s", target, w.Code, w.Body)
		}
	}
	if w := do("GET", "/media/c1/../../settings.json", key, ""); w.Code != http.StatusNotFound {
		t.Fatalf("odd file name: %d", w.Code)
	}

	// Every request reached the server with the app's login, never without.
	for _, s := range seen {
		if !strings.HasSuffix(s, "Bearer tok") {
			t.Fatalf("request without the app's login: %s", s)
		}
	}

	// Another login: the old copy is gone.
	a.mu.Lock()
	a.set.Token = "other"
	a.mu.Unlock()
	if w := do("GET", "/api/v2/me", key, ""); w.Code == 200 {
		t.Fatalf("another login sees the old copy: %s", w.Body)
	}
}

// The address answers only to its own name: a website pointing its name at 127.0.0.1 is refused.
func TestLocalDashboardHost(t *testing.T) {
	a := testApp(t)
	h := localOnly(a.dashHandler(a.dashKey(), &dashRun{}))
	r := httptest.NewRequest("GET", "/open?key="+a.set.DashKey, nil)
	r.Host = "evil.example:47822"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("foreign host: %d", w.Code)
	}
}

// The background refresh keeps the dashboard's main reads, so a dashboard opened later shows the crew even when
// the server is down.
func TestMirrorSync(t *testing.T) {
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/api/v2/crew/stats":
			w.Write([]byte(`{"characters":[{"name":"Witchy"}]}`))
		case "/api/v2/crew/media":
			w.Write([]byte(`{"media":[]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	a.syncMirror(c)
	down.Store(true)
	dashFresh = 0
	defer func() { dashFresh = 15 * time.Second }()
	key := a.dashKey()
	r := httptest.NewRequest("GET", "/api/v2/crew/stats", nil)
	r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
	w := httptest.NewRecorder()
	a.dashHandler(key, &dashRun{}).ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Witchy") {
		t.Fatalf("kept stats: %d %s", w.Code, w.Body)
	}
}

// OBS and viewer links carry their own token: they work without the app's key and without its login.
func TestLocalDashboardObsPasses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "leaked", http.StatusTeapot)
			return
		}
		w.Header().Set("Set-Cookie", "crew_local=theirs; Path=/")
		w.Header().Set("Service-Worker-Allowed", "/")
		w.Write([]byte("page " + r.URL.Path))
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	for _, p := range []string{"/api/v2/obs/abc", "/api/v2/obs/abc/avatar/acc1"} { // with the players' pictures
		r := httptest.NewRequest("GET", p, nil)
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.String() != "page "+p {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body)
		}
		// What a server answers never becomes a page at this address and sets nothing here.
		if w.Header().Get("Content-Security-Policy") != dashDataCSP || w.Header().Get("Set-Cookie") != "" ||
			w.Header().Get("Service-Worker-Allowed") != "" {
			t.Fatalf("%s: passed on with %v", p, w.Header())
		}
	}
	// The viewer page comes from the app's own copy, not from the server, and its files need no key either.
	for p, want := range map[string]string{"/view/abc": "view-ansicht.js", "/view.js": "api/v2/obs", "/view-ansicht.js": "function", "/view.css": "{"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) || strings.HasPrefix(w.Body.String(), "page ") {
			t.Fatalf("%s: %d %.80s", p, w.Code, w.Body)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") {
			t.Fatalf("%s: the page's own rule is missing: %v", p, w.Header())
		}
	}
	// The OBS page itself comes from the app, without the key (OBS has none), and so do its files, fonts and texts.
	for p, want := range map[string]string{"/obs/abc": "obs-ansicht.js", "/obs.js": "api/v2/obs", "/obs-ansicht.js": "crewObs",
		"/obs.css": "{", "/fonts/OFL-Inter.txt": "SIL", "/lang/de.json": "obs.st_crew"} {
		r := httptest.NewRequest("GET", p, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s: %d %.80s", p, w.Code, w.Body)
		}
	}
	if w := httptest.NewRecorder(); true {
		h.ServeHTTP(w, httptest.NewRequest("GET", "/obs/abc", nil))
		if w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatal("OBS page may leak its token")
		}
	}
	// Other files still need the key.
	if w := httptest.NewRecorder(); true {
		h.ServeHTTP(w, httptest.NewRequest("GET", "/app.js", nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("app.js without the key: %d", w.Code)
		}
	}
	// The app's Discord login passes only for a tailnet-only server.
	r := httptest.NewRequest("GET", "/auth/discord?for=app", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("auth passed for a public server: %d", w.Code)
	}
}

// While the server is down every kept answer counts as a copy, even one fetched moments ago, so the offline line
// does not come and go; "Try again" asks for a refresh.
func TestLocalDashboardDownMarksCopies(t *testing.T) {
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"name":"Lena"}`))
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	get := func(p string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", p, nil)
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	get("/api/v2/me")
	get("/api/v2/crew")
	down.Store(true)
	dashFresh = 0
	if w := get("/api/v2/crew"); w.Header().Get("X-PoeCrew-Copy") == "" {
		t.Fatal("stale copy not marked")
	}
	dashFresh = time.Hour
	defer func() { dashFresh = 15 * time.Second }()
	if w := get("/api/v2/me"); w.Code != 200 || w.Header().Get("X-PoeCrew-Copy") == "" {
		t.Fatalf("young copy while down not marked: %v", w.Header())
	}
	r := httptest.NewRequest("POST", "/local/sync", nil)
	r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
	r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("sync: %d", w.Code)
	}
}

// The welcome tune in the local dashboard follows the app's sound switch and volume.
func TestLocalDashboardSound(t *testing.T) {
	a := testApp(t)
	a.set.OverlayVolume, a.set.OverlayMuted = 40, false
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	get := func() string {
		r := httptest.NewRequest("GET", "/local/sound", nil)
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return strings.TrimSpace(w.Body.String())
	}
	// "ui" and "haptic" are the app's click sounds and trackpad pulses (klick.js), on unless switched off.
	if got := get(); got != `{"haptic":true,"on":true,"ui":true,"ui_volume":70,"volume":40}` {
		t.Fatalf("sound on: %s", got)
	}
	a.set.OverlayMuted, a.set.UISoundOff = true, true
	if got := get(); !strings.Contains(got, `"on":false`) || !strings.Contains(got, `"ui":false`) || !strings.Contains(got, `"haptic":true`) {
		t.Fatalf("sound off: %s", got)
	}
}

// The local dashboard speaks the app's language (English while none is chosen), only with the key.
func TestLocalDashboardLang(t *testing.T) {
	a := testApp(t)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	get := func(withKey bool) (int, string) {
		r := httptest.NewRequest("GET", "/local/lang", nil)
		if withKey {
			r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if _, got := get(true); got != `{"lang":"en"}` {
		t.Fatalf("no choice: %s", got)
	}
	a.set.Lang = "de"
	if _, got := get(true); got != `{"lang":"de"}` {
		t.Fatalf("de: %s", got)
	}
	if code, _ := get(false); code == http.StatusOK {
		t.Fatal("answered without the key")
	}
}

// The dashboard window hands https links that open a new tab to the default browser; nothing else, and only with
// the key.
func TestLocalDashboardOpensLinks(t *testing.T) {
	a := testApp(t)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	var opened []string
	old := openBrowser
	openBrowser = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openBrowser = old })
	post := func(body string, withKey bool) int {
		r := httptest.NewRequest("POST", "/local/open", strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		if withKey {
			r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := post(`{"url":"https://pobb.in/abc"}`, true); c != http.StatusNoContent {
		t.Fatalf("https link: %d", c)
	}
	for _, bad := range []string{`{"url":"http://example.org"}`, `{"url":"javascript:alert(1)"}`, `{"url":"file:///etc/passwd"}`, `{"url":"https://"}`} {
		if c := post(bad, true); c != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, c)
		}
	}
	if c := post(`{"url":"https://example.org"}`, false); c != http.StatusForbidden {
		t.Fatalf("without the key: %d", c)
	}
	if len(opened) != 1 || opened[0] != "https://pobb.in/abc" {
		t.Fatalf("opened %v", opened)
	}
}

// After a change went through, the next read asks the server again instead of the kept answer from before it (a new
// OBS link must show in the list at once, not after dashFresh).
func TestLocalDashboardReadsAfterChange(t *testing.T) {
	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/crew/obs":
			gets.Add(1)
			w.Write([]byte(`{"links":[]}`))
		case "POST /api/v2/crew/obs":
			w.Write([]byte(`{"url":"https://x/obs/t"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method string) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v2/crew/obs", strings.NewReader(`{}`))
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		r.Header.Set("X-PoeCrew", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body)
		}
	}
	do("GET")
	do("GET")
	if n := gets.Load(); n != 1 {
		t.Fatalf("a young kept read is shown: %d reads", n)
	}
	do("POST")
	do("GET")
	if n := gets.Load(); n != 2 {
		t.Fatalf("after a change the server is asked again: %d reads", n)
	}
}

// A file the crew removed leaves this computer's cache at the next sync, once it is older than mediaCacheKeep; the
// crew's files and a fresh one stay. Further pages of a list (before=…) are answered but not kept.
func TestMirrorTidiesAndKeepsNoPages(t *testing.T) {
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	sum := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	keep := sum(gif)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/crew/media":
			w.Write([]byte(`{"media":[{"id":"1","kind":"gif","slot":"gif:akt","name":"a","url":"/media/c/` + keep + `.gif"}]}`))
		case strings.HasPrefix(r.URL.Path, "/media/c/"):
			w.Write(gif)
		case r.URL.Path == "/api/v2/crew/maps":
			w.Write([]byte(`{"maps":[],"more":false}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	sc := a.mediaCache()
	old, fresh := append([]byte("old"), gif...), append([]byte("new"), gif...)
	for _, b := range [][]byte{old, fresh} {
		if _, err := sc.blobs.PutExpect(b, sum(b)); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-2 * mediaCacheKeep)
	if err := os.Chtimes(filepath.Join(sc.blobs.Dir, sum(old)), long, long); err != nil {
		t.Fatal(err)
	}
	a.syncMirror(c)
	if !sc.blobs.Has(keep) || !sc.blobs.Has(sum(fresh)) || sc.blobs.Has(sum(old)) {
		t.Fatalf("cache after the sync: crew's %v, fresh %v, removed one %v", sc.blobs.Has(keep), sc.blobs.Has(sum(fresh)), sc.blobs.Has(sum(old)))
	}

	key := a.dashKey()
	get := func(uri string) {
		r := httptest.NewRequest("GET", uri, nil)
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		a.dashHandler(key, &dashRun{}).ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", uri, w.Code, w.Body)
		}
	}
	get("/api/v2/crew/maps?n=50")
	get("/api/v2/crew/maps?n=50&before=123")
	m := a.mirror()
	if m.get("/api/v2/crew/maps?n=50") == nil || m.get("/api/v2/crew/maps?n=50&before=123") != nil {
		t.Fatal("the first page is kept, a further page is not")
	}
}

// An app that starts while its server is out of reach takes the profile from the copy it kept: without it the pages
// said the player is in no crew. The error still tells that the server does not answer, and nothing is taken from
// another login's copy.
func TestProfileFromKeptCopyWhenServerIsAway(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "tok"
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	if a.fetchMe(c); a.me != nil {
		t.Fatalf("no copy kept, yet a profile: %+v", a.me)
	}
	m := a.mirror()
	m.use(mirrorOwner(c.Server, c.Token))
	m.put("/api/v2/me", &mirrorItem{Status: 200, Body: []byte(`{"id":"acc1","name":"Lena","crew":{"id":"c1","name":"Test"}}`)})
	if !a.fetchMe(c) || a.me == nil || a.me.ID != "acc1" || a.me.Crew == nil {
		t.Fatalf("the kept profile was not taken: %+v", a.me)
	}
	if a.lastErr == "" {
		t.Fatal("the error that the server does not answer is gone")
	}
}
